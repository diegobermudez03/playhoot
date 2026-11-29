package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

func migration20260822000000Games() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "20260822000000_games",
		Migrate: func(tx *gorm.DB) error {
			err := tx.Exec(`
				CREATE TABLE games (
					id BIGSERIAL PRIMARY KEY,
					uuid UUID NOT NULL UNIQUE,
					name TEXT NOT NULL,
					description TEXT NOT NULL,
					owner_uuid UUID NOT NULL,
					published_at TIMESTAMPTZ NULL,
					-- The EXECUTABLE version new Sessions use; empty means the
					-- game is unavailable. Its history is game_version_choices.
					chosen_version_uuid UUID NULL,
					-- Whether its owner lets others start games from it once
					-- published, and whether Playhoot features it to AIs.
					template_allowed BOOLEAN NOT NULL DEFAULT FALSE,
					template_featured BOOLEAN NOT NULL DEFAULT FALSE,
					created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
					updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
					deleted_at TIMESTAMPTZ NULL
				)
			`).Error
			if err != nil {
				return err
			}
			// Reading, and deleting, the games one owner has.
			return tx.Exec(`CREATE INDEX games_owner_idx ON games (owner_uuid) WHERE deleted_at IS NULL`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE games`).Error
		},
	}
}
