// Package recordgameusage lands one started-Session event from play into
// game's own daily counters. It is the only way the usage signal crosses
// into game, so Discovery's popularity and the card statistics are read
// from one table that belongs to this domain.
package recordgameusage

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils"
)

var (
	outcomeLabel = metrics.NewLabel("outcome",
		string(game.UsageRecorded), string(game.UsageRepeated), string(game.UsageUnknownGame))

	usageTotal = metrics.NewCounter(
		"game_usage_events_total",
		"Started-Session events landed in game's daily counters, by outcome.",
		outcomeLabel,
	)
)

// Service records usage.
type Service struct {
	repo *repo
}

// New constructs a Service on db.
func New(db *gorm.DB) *Service { return &Service{repo: &repo{db: db}} }

// RecordGameUsage counts one started Session on its game's day. Repeating
// the same event counts nothing: the source key is the record of what has
// already been counted.
func (s *Service) RecordGameUsage(ctx context.Context, event game.UsageEvent) (game.UsageOutcome, error) {
	defer logging.Step(ctx, "game.record_game_usage").Close()

	parsed, err := uuid.Parse(event.GameUUID)
	if err != nil {
		return game.UsageUnknownGame, nil
	}
	if event.Key == "" {
		return "", fmt.Errorf("a usage event carries no source key")
	}
	day := event.StartedAt.UTC().Truncate(24 * time.Hour)
	outcome, err := utils.RunInDBTransaction(ctx, s.repo, func(ctx context.Context, tx *gorm.DB) (game.UsageOutcome, error) {
		gameID, err := s.repo.FindGameID(ctx, tx, parsed.String())
		if err != nil || gameID == nil {
			return game.UsageUnknownGame, err
		}
		counted, err := s.repo.MarkCounted(ctx, tx, event.Key, *gameID, time.Now().UTC())
		if err != nil {
			return "", err
		}
		if !counted {
			return game.UsageRepeated, nil
		}
		if err := s.repo.CountStart(ctx, tx, *gameID, day); err != nil {
			return "", err
		}
		return game.UsageRecorded, nil
	})
	if err != nil {
		return "", err
	}
	usageTotal.Inc(ctx, outcomeLabel.Value(string(outcome)))
	return outcome, nil
}
