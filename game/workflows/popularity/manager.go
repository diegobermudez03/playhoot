// Package popularity keeps games.popularity_score, the order Discovery
// lists games in. It is the hourly periodic task on game's queue: the score
// is derived from the daily usage counters, so it carries no history and is
// recomputed rather than adjusted.
package popularity

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// TaskType is the periodic task that recomputes the score.
const TaskType = "update-popularity"

// Every is how often it runs.
const Every = time.Hour

var scoredGames = metrics.NewGauge(
	"game_popularity_scored_games",
	"Games whose popularity score is above zero after the last recomputation.",
)

// Manager recomputes the popularity score.
type Manager struct {
	db  *gorm.DB
	now func() time.Time
}

// New constructs a Manager on db.
func New(db *gorm.DB) *Manager { return &Manager{db: db, now: time.Now} }

// Register runs the recomputation hourly on game's queue.
func (m *Manager) Register(queue *txqueue.Queue) {
	queue.HandlePeriodic(TaskType, Every, func(ctx context.Context, _ txqueue.Task) error {
		_, err := m.UpdatePopularity(ctx)
		return err
	})
}

// UpdatePopularity rewrites the score of every game with usage in the
// window or a score still above zero, and returns how many games ended up
// scored. A game nothing names in either set is already at zero.
func (m *Manager) UpdatePopularity(ctx context.Context) (int64, error) {
	defer logging.Step(ctx, "game.update_popularity").Close()

	since := m.now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -(game.PopularityWindowDays - 1))
	result := m.db.WithContext(ctx).Exec(`
		UPDATE games g SET popularity_score = COALESCE(recent.started, 0)
		FROM (
			SELECT candidates.game_id,
				(SELECT SUM(u.sessions_started) FROM game_usage_days u
					WHERE u.game_id = candidates.game_id AND u.day >= ?) AS started
			FROM (
				SELECT DISTINCT game_id FROM game_usage_days WHERE day >= ?
				UNION
				SELECT id AS game_id FROM games WHERE popularity_score > 0
			) candidates
		) recent
		WHERE g.id = recent.game_id AND g.popularity_score IS DISTINCT FROM COALESCE(recent.started, 0)
	`, since, since)
	if result.Error != nil {
		return 0, fmt.Errorf("recomputing the popularity scores: %s", result.Error)
	}
	var scored []int64
	if err := m.db.WithContext(ctx).Raw(`SELECT COUNT(*) FROM games WHERE popularity_score > 0`).Scan(&scored).Error; err != nil {
		return 0, fmt.Errorf("counting the scored games: %s", err)
	}
	if len(scored) == 1 {
		scoredGames.Set(ctx, float64(scored[0]))
	}
	logging.LogFields(ctx, logging.Field("popularity_games_changed", result.RowsAffected))
	return result.RowsAffected, nil
}
