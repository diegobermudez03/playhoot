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
					-- The one category of the working card, empty until chosen,
					-- and the academic mark an approved publication writes.
					category_id BIGINT NULL,
					academic BOOLEAN NOT NULL DEFAULT FALSE,
					-- The approved combination Discovery currently offers; empty
					-- means the game is not public. History in game_publications.
					offered_publication_id BIGINT NULL,
					-- The owner withdrew the game from Discovery; cleared by
					-- offering it again. History in game_offering_changes.
					discovery_withdrawn_at TIMESTAMPTZ NULL,
					-- Administrative block in force, with the reason kind its
					-- owner is shown. History in game_blocks.
					blocked_at TIMESTAMPTZ NULL,
					blocked_reason_code TEXT NULL,
					-- Sessions started in the last days, recomputed hourly from
					-- game_usage_days. Derived, so it carries no history.
					popularity_score INT NOT NULL DEFAULT 0,
					created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
					updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
					deleted_at TIMESTAMPTZ NULL
				)
			`).Error
			if err != nil {
				return err
			}
			// Reading, and deleting, the games one owner has.
			if err := tx.Exec(`CREATE INDEX games_owner_idx ON games (owner_uuid) WHERE deleted_at IS NULL`).Error; err != nil {
				return err
			}
			// The games Discovery may show: offered, not withdrawn, not
			// blocked, not deleted.
			if err := tx.Exec(`
				CREATE INDEX games_offered_idx ON games (id)
				WHERE offered_publication_id IS NOT NULL AND discovery_withdrawn_at IS NULL
					AND blocked_at IS NULL AND deleted_at IS NULL
			`).Error; err != nil {
				return err
			}
			// The ordering Discovery pages by, over that same partial scan.
			if err := tx.Exec(`
				CREATE INDEX games_discovery_order_idx ON games (popularity_score DESC, id DESC)
				WHERE offered_publication_id IS NOT NULL AND discovery_withdrawn_at IS NULL
					AND blocked_at IS NULL AND deleted_at IS NULL
			`).Error; err != nil {
				return err
			}
			// Reading the games of one category, and the hourly recomputation
			// of the score, which touches only games with one.
			if err := tx.Exec(`
				CREATE INDEX games_discovery_category_idx ON games (category_id, popularity_score DESC, id DESC)
				WHERE offered_publication_id IS NOT NULL AND discovery_withdrawn_at IS NULL
					AND blocked_at IS NULL AND deleted_at IS NULL
			`).Error; err != nil {
				return err
			}
			return tx.Exec(`CREATE INDEX games_scored_idx ON games (id) WHERE popularity_score > 0`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE games`).Error
		},
	}
}
