package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// migration20261128000002GameUsage adds game's own copy of the usage signal:
// Sessions started per game and day, delivered from play through the queue.
// The popularity ordering and the real card statistics are read here, so
// Discovery never reads another domain's tables.
func migration20261128000002GameUsage() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "20261128000002_game_usage",
		Migrate: func(tx *gorm.DB) error {
			statements := []string{
				`CREATE TABLE game_usage_days (
					game_id BIGINT NOT NULL,
					day DATE NOT NULL,
					sessions_started INT NOT NULL DEFAULT 0,
					PRIMARY KEY (game_id, day)
				)`,
				// The windows both readers scan: the last days for the score
				// and the last month for the card statistics.
				`CREATE INDEX game_usage_days_day_idx ON game_usage_days (day, game_id)`,
				// The events already counted, so a task that runs again after
				// a crash never counts its Session twice.
				`CREATE TABLE game_usage_events (
					source_key TEXT PRIMARY KEY,
					game_id BIGINT NOT NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE game_usage_events, game_usage_days`).Error
		},
	}
}
