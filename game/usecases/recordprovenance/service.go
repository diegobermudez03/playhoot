// Package recordprovenance appends the credits a game owes when a template
// is applied to a draft it already has. A creation from a template records
// its own provenance inside the creating transaction; this is the other
// way a game acquires a source, and combining several templates keeps every
// one of them (P05§3).
package recordprovenance

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/storage/provenance"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils"
)

var (
	outcomeLabel = metrics.NewLabel("outcome",
		string(game.ProvenanceRecorded), string(game.ProvenanceRepeated), string(game.ProvenanceGameNotFound))

	provenancesTotal = metrics.NewCounter(
		"game_provenances_total",
		"Credits recorded when a template is applied to a game, by outcome.",
		outcomeLabel,
	)
)

// Service is the record-provenance use case.
type Service struct {
	db  *gorm.DB
	now func() time.Time
}

// New constructs a Service on db.
func New(db *gorm.DB) *Service {
	return &Service{db: db, now: time.Now}
}

// GetDB hands the handle transactions are opened on.
func (s *Service) GetDB() *gorm.DB { return s.db }

// RecordProvenance credits record to gameUUID. Nothing of the source's
// private side travels with it: a provenance row is a name, a version and
// the permission in force, never content.
func (s *Service) RecordProvenance(ctx context.Context, gameUUID string, record game.ProvenanceRecord) (game.ProvenanceOutcome, error) {
	defer logging.Step(ctx, "game.record_provenance").Close()

	parsed, err := uuid.Parse(gameUUID)
	if err != nil {
		return s.answer(ctx, game.ProvenanceGameNotFound), nil
	}
	if _, err := uuid.Parse(record.SourceGameUUID); err != nil {
		return s.answer(ctx, game.ProvenanceGameNotFound), nil
	}
	outcome, err := utils.RunInDBTransaction(ctx, s, func(ctx context.Context, tx *gorm.DB) (game.ProvenanceOutcome, error) {
		var ids []uint
		if err := tx.WithContext(ctx).Raw(`
			SELECT id FROM games WHERE uuid = ? AND deleted_at IS NULL
		`, parsed.String()).Scan(&ids).Error; err != nil {
			return "", err
		}
		if len(ids) == 0 {
			return game.ProvenanceGameNotFound, nil
		}
		written, err := provenance.Append(ctx, tx, ids[0], provenance.Record{
			SourceGameUUID: record.SourceGameUUID, SourceVersionUUID: record.SourceVersionUUID,
			SourceName: record.SourceName, PermissionTextVersion: record.PermissionTextVersion,
		}, s.now().UTC().Truncate(time.Microsecond))
		if err != nil {
			return "", err
		}
		if !written {
			return game.ProvenanceRepeated, nil
		}
		return game.ProvenanceRecorded, nil
	})
	if err != nil {
		return "", err
	}
	return s.answer(ctx, outcome), nil
}

func (s *Service) answer(ctx context.Context, outcome game.ProvenanceOutcome) game.ProvenanceOutcome {
	provenancesTotal.Inc(ctx, outcomeLabel.Value(string(outcome)))
	logging.LogFields(ctx, logging.Field("provenance_outcome", string(outcome)))
	return outcome
}
