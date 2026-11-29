package gameauthoring

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"errors"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
)

//go:generate mockgen -package=gameauthoring -destination=template_mock_test.go . templateFinder,provenanceRecorder

// templateFinder is Game Management's decision of whether a game may be
// started from: published and allowed as a template by its owner.
type templateFinder interface {
	FindTemplate(ctx context.Context, gameUUID string) (game.Template, error)
}

// ErrTemplateNotFound is returned for a game that is not a template anyone
// may start from.
var ErrTemplateNotFound = errors.New("template not found")

// templateCopy asks Game Management whether templateGameUUID may be copied
// and answers both the version to copy and the credit the copy owes: the
// source name is kept as a snapshot so the credit survives the source
// disappearing (P05 3).
func (m *Manager) templateCopy(ctx context.Context, templateGameUUID string) (game.TemplateSource, game.ProvenanceRecord, error) {
	found, err := m.templates.FindTemplate(ctx, templateGameUUID)
	if err != nil {
		return game.TemplateSource{}, game.ProvenanceRecord{}, fmt.Errorf("finding the template: %s", err)
	}
	logging.LogFields(ctx, logging.Field("template_game_uuid", templateGameUUID), logging.Field("template_outcome", string(found.Outcome)))
	if found.Outcome != game.TemplateFound {
		return game.TemplateSource{}, game.ProvenanceRecord{}, ErrTemplateNotFound
	}
	source := game.TemplateSource{GameUUID: found.GameUUID, VersionUUID: found.VersionUUID}
	credit := game.ProvenanceRecord{
		SourceGameUUID: found.GameUUID, SourceVersionUUID: found.VersionUUID,
		SourceName: found.Name, PermissionTextVersion: found.PermissionTextVersion,
	}
	return source, credit, nil
}

// provenanceRecorder is Game Management's credits chain: what a game was
// built from, kept whatever later becomes of the source.
type provenanceRecorder interface {
	RecordProvenance(ctx context.Context, gameUUID string, record game.ProvenanceRecord) (game.ProvenanceOutcome, error)
}

// UseTemplate makes the version of gameUUID being built start over from the
// template templateGameUUID as its next revision, over baseRevision: the
// template's code and assets, keeping the draft's notes.md, brief.json and
// the uploads the template still declares. The template is never changed.
func (m *Manager) UseTemplate(ctx context.Context, userUUID string, gameUUID string, templateGameUUID string, baseRevision int64, idempotencyKey string, origin string) (DraftEdit, error) {
	defer logging.Step(ctx, "orchestrator.use_template").Close()

	source, credit, err := m.templateCopy(ctx, templateGameUUID)
	if err != nil {
		return DraftEdit{}, err
	}
	var uncopiable bool
	edit, err := m.editDraft(ctx, userUUID, gameUUID, func(versionUUID string) (versions.DraftChangeResult, error) {
		result, err := m.drafts.ApplyTemplate(ctx, versionUUID, versions.DraftTemplate{GameUUID: source.GameUUID, VersionUUID: source.VersionUUID}, baseRevision, idempotencyKey, origin)
		uncopiable = errors.Is(err, versions.ErrDraftTemplateNotFound)
		return result, err
	})
	if uncopiable {
		// Game Management and Play disagree on the template's version.
		monitoring.Alert(ctx, "play cannot copy the published version game management names for a template")
		return DraftEdit{}, fmt.Errorf("%w: %s", ErrTemplateNotFound, err)
	}
	if err != nil {
		return edit, err
	}
	// Combining templates keeps every source: the credit is appended after
	// the content lands, and recording the same source twice adds nothing.
	outcome, err := m.provenances.RecordProvenance(ctx, gameUUID, credit)
	if err != nil {
		return DraftEdit{}, fmt.Errorf("recording the provenance: %s", err)
	}
	logging.LogFields(ctx, logging.Field("provenance_outcome", string(outcome)))
	return edit, nil
}

// draftStart is what the version Game Management names for editable starts
// from in Play: the template its first edition started from, or the
// published version an edition continues.
func draftStart(editable game.EditableVersion) versions.DraftStart {
	if editable.Template != nil {
		return versions.DraftStart{FromVersionUUID: editable.Template.VersionUUID, TemplateGameUUID: editable.Template.GameUUID}
	}
	return versions.DraftStart{FromVersionUUID: editable.BaseVersionUUID}
}
