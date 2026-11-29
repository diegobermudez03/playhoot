package versiondrafting

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/play/internal/business/draftsources"
	"github.com/diegobermudez03/playhoot/play/internal/business/gameversion"
	"github.com/diegobermudez03/playhoot/play/versions/workflows/versiondrafting/internal/changeattempt"
	internalrepo "github.com/diegobermudez03/playhoot/play/versions/workflows/versiondrafting/internal/repo"
	"github.com/diegobermudez03/playhoot/utils"
)

//go:generate mockgen -package=versiondrafting -destination=step_restore_revision_mock_test.go . restoreRevisionRepo

// restoreRevisionRepo is RestoreRevision's own narrow persistence contract.
type restoreRevisionRepo interface {
	FindVersion(ctx context.Context, tx *gorm.DB, versionUUID string) (*internalrepo.Version, error)
	ClaimChangeAttempt(ctx context.Context, tx *gorm.DB, versionID uint, kind string, idempotencyKey string, requestSHA256 string, baseRevision int64, origin string) (uint, *internalrepo.ChangeAttempt, error)
	FindRevision(ctx context.Context, tx *gorm.DB, versionID uint, number int64) (draftsources.Revision, bool, error)
	AdvanceRevision(ctx context.Context, tx *gorm.DB, versionID uint, status string, base int64) (bool, error)
	CreateRevision(ctx context.Context, tx *gorm.DB, versionID uint, number int64, revision draftsources.Revision, provenance internalrepo.Provenance) error
	QueueBuild(ctx context.Context, tx *gorm.DB, versionID uint, revision int64, buildUUID string, queued string, superseded string) (int, error)
	CompleteChangeAttempt(ctx context.Context, tx *gorm.DB, attemptID uint, outcome string, revision *int64, diagnostics []draftsources.Diagnostic) error
}

// codeRevisionNotFound refuses a restore of a revision the version lacks.
const codeRevisionNotFound = "revision_not_found"

var (
	restoreOutcomeLabel = metrics.NewLabel("outcome", "applied", "unchanged", "conflict", "invalid", "not_editable", "replayed")

	draftRestoresTotal = metrics.NewCounter(
		"play_draft_restores_total",
		"Completed restores of an earlier DRAFT revision, by outcome; replayed counts retries answered from an earlier attempt.",
		restoreOutcomeLabel,
	)
)

// restoreRequest is what makes two restores the same request.
type restoreRequest struct {
	Kind         string `json:"kind"`
	Revision     int64  `json:"revision"`
	BaseRevision int64  `json:"base_revision"`
}

// RestoreRevision makes the DRAFT versionUUID's next revision hold exactly
// the files of its earlier revision, over baseRevision like any change and
// recorded as an attempt. History is never rewritten.
func (m *Manager) RestoreRevision(ctx context.Context, versionUUID string, revision int64, baseRevision int64, idempotencyKey string, origin string) (versions.DraftChangeResult, error) {
	defer logging.Step(ctx, "versiondrafting.restore_revision").Close()

	parsed, err := uuid.Parse(versionUUID)
	if err != nil {
		return versions.DraftChangeResult{}, fmt.Errorf("version uuid is not a valid UUID")
	}
	if idempotencyKey == "" {
		return versions.DraftChangeResult{}, fmt.Errorf("idempotency key is required")
	}
	if !changeattempt.ValidOrigin(origin) {
		return versions.DraftChangeResult{}, fmt.Errorf("unknown change origin %q", origin)
	}
	if revision < 1 || baseRevision < 1 {
		return versions.DraftChangeResult{}, fmt.Errorf("revisions start at 1")
	}
	fingerprint, err := changeattempt.Fingerprint(restoreRequest{Kind: "restore", Revision: revision, BaseRevision: baseRevision})
	if err != nil {
		return versions.DraftChangeResult{}, err
	}

	done, err := utils.RunInDBTransaction(ctx, m.dbServicer, func(ctx context.Context, tx *gorm.DB) (committed[versions.DraftChangeResult], error) {
		return m.restoreRevisionInTx(ctx, tx, parsed.String(), revision, baseRevision, idempotencyKey, origin, fingerprint)
	})
	if err != nil {
		return versions.DraftChangeResult{}, err
	}
	countSuperseded(ctx, done.superseded)
	result := done.result
	outcome := string(result.Outcome)
	if result.Replayed {
		outcome = "replayed"
	}
	draftRestoresTotal.Inc(ctx, restoreOutcomeLabel.Value(outcome))
	if result.Outcome == versions.DraftChangeApplied {
		if result.Build, err = m.builtRevision(ctx, parsed.String(), result.Revision, result.Replayed); err != nil {
			return versions.DraftChangeResult{}, err
		}
	}
	if result.Outcome == versions.DraftChangeApplied || result.Outcome == versions.DraftChangeUnchanged {
		made := result.Outcome == versions.DraftChangeApplied
		if result.Changes, err = m.writtenChanges(ctx, parsed.String(), result.Revision, made); err != nil {
			return versions.DraftChangeResult{}, err
		}
	}
	logging.LogFields(ctx, logging.Field("restore_outcome", string(result.Outcome)), logging.Field("revision", result.Revision))
	return result, nil
}

// restoreRevisionInTx is RestoreRevision's work inside its transaction.
func (m *Manager) restoreRevisionInTx(ctx context.Context, tx *gorm.DB, versionUUID string, revision int64, baseRevision int64, idempotencyKey string, origin string, fingerprint string) (committed[versions.DraftChangeResult], error) {
	version, err := m.restoreRevisionRepo.FindVersion(ctx, tx, versionUUID)
	if err != nil {
		return committed[versions.DraftChangeResult]{}, err
	}
	if version == nil {
		return committed[versions.DraftChangeResult]{}, fmt.Errorf("version %s: %w", versionUUID, versions.ErrDraftNotFound)
	}
	attemptID, existing, err := m.restoreRevisionRepo.ClaimChangeAttempt(ctx, tx, version.ID, string(versions.DraftAttemptRestore), idempotencyKey, fingerprint, baseRevision, origin)
	if err != nil {
		return committed[versions.DraftChangeResult]{}, err
	}
	if existing != nil {
		replayed, err := changeattempt.Replay(ctx, existing, fingerprint)
		return committed[versions.DraftChangeResult]{result: replayed}, err
	}

	decided, diagnostics, err := m.decideRestore(ctx, tx, version, revision, baseRevision, origin)
	if err != nil {
		return committed[versions.DraftChangeResult]{}, err
	}
	var superseded int
	if decided.Outcome == versions.DraftChangeApplied {
		if superseded, err = m.queueBuild(ctx, tx, m.restoreRevisionRepo, version.ID, version.UUID, decided.Revision); err != nil {
			return committed[versions.DraftChangeResult]{}, err
		}
	}
	completed := decided.Revision
	if err := m.restoreRevisionRepo.CompleteChangeAttempt(ctx, tx, attemptID, string(decided.Outcome), &completed, diagnostics); err != nil {
		return committed[versions.DraftChangeResult]{}, err
	}
	return committed[versions.DraftChangeResult]{result: decided, superseded: superseded}, nil
}

// decideRestore decides the restore against the version's current revision
// and, when it applies, writes the new revision.
func (m *Manager) decideRestore(ctx context.Context, tx *gorm.DB, version *internalrepo.Version, revision int64, baseRevision int64, origin string) (versions.DraftChangeResult, []draftsources.Diagnostic, error) {
	var current int64
	if version.CurrentRevision != nil {
		current = *version.CurrentRevision
	}
	if gameversion.Status(version.Status) != gameversion.Draft || version.CurrentRevision == nil {
		return versions.DraftChangeResult{Outcome: versions.DraftChangeNotEditable, Revision: current}, nil, nil
	}
	if baseRevision != current {
		return versions.DraftChangeResult{Outcome: versions.DraftChangeConflict, Revision: current}, nil, nil
	}
	restored, found, err := m.restoreRevisionRepo.FindRevision(ctx, tx, version.ID, revision)
	if err != nil {
		return versions.DraftChangeResult{}, nil, err
	}
	if !found {
		diagnostics := []draftsources.Diagnostic{{Code: codeRevisionNotFound, Message: fmt.Sprintf("the version has no revision %d", revision)}}
		return versions.DraftChangeResult{Outcome: versions.DraftChangeInvalid, Revision: current, Diagnostics: changeattempt.Public(diagnostics)}, diagnostics, nil
	}
	currentRevision, found, err := m.restoreRevisionRepo.FindRevision(ctx, tx, version.ID, current)
	if err != nil {
		return versions.DraftChangeResult{}, nil, err
	}
	if !found {
		monitoring.Alert(ctx, "play draft version is missing its current revision")
		return versions.DraftChangeResult{}, nil, fmt.Errorf("version %s has no revision %d", version.UUID, current)
	}
	if draftsources.SameRevision(currentRevision, restored) {
		return versions.DraftChangeResult{Outcome: versions.DraftChangeUnchanged, Revision: current}, nil, nil
	}

	advanced, err := m.restoreRevisionRepo.AdvanceRevision(ctx, tx, version.ID, string(gameversion.Draft), current)
	if err != nil {
		return versions.DraftChangeResult{}, nil, err
	}
	if !advanced {
		// Another change committed over the same base since this one read it.
		return versions.DraftChangeResult{Outcome: versions.DraftChangeConflict, Revision: current}, nil, nil
	}
	next := current + 1
	// The restored revision's contents and assets are already stored:
	// nothing is new but the revision.
	if err := m.restoreRevisionRepo.CreateRevision(ctx, tx, version.ID, next, restored, restoreProvenance(version, current, revision, origin)); err != nil {
		return versions.DraftChangeResult{}, nil, err
	}
	return versions.DraftChangeResult{Outcome: versions.DraftChangeApplied, Revision: next}, nil, nil
}
