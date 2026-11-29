package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// migration20261116000000GameVersionChoices records every change of the
// version a Game's new Sessions use, including making the game unavailable.
// It is the append-only history behind games.chosen_version_uuid.
func migration20261116000000GameVersionChoices() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "20261116000000_game_version_choices",
		Migrate: func(tx *gorm.DB) error {
			statements := []string{
				// version_uuid empty is the game made unavailable;
				// created_by_user_uuid empty is the platform's own choice,
				// the default a finished version records.
				`CREATE TABLE game_version_choices (
					id BIGSERIAL PRIMARY KEY,
					game_id BIGINT NOT NULL,
					version_uuid UUID NULL,
					created_by_user_uuid UUID NULL,
					created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
				)`,
				// Reading one game's choices, newest first.
				`CREATE INDEX game_version_choices_game_idx ON game_version_choices (game_id, id DESC)`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE game_version_choices`).Error
		},
	}
}
