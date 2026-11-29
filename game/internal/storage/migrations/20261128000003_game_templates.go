package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// migration20261128000003GameTemplates adds the two tables Discovery already
// reads about reuse: whether a game is currently offered as a template, and
// where a game came from, which the credits on its public card name. The
// operations that write them arrive with the templates work; the tables ship
// here so the catalog reads one shape from the start.
func migration20261128000003GameTemplates() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "20261128000003_game_templates",
		Migrate: func(tx *gorm.DB) error {
			statements := []string{
				// Every enable or disable of a game as a template; the latest
				// row is the current state, with the permission text version
				// the creator accepted and their asset-rights confirmation.
				`CREATE TABLE game_template_grants (
					id BIGSERIAL PRIMARY KEY,
					game_id BIGINT NOT NULL,
					action TEXT NOT NULL,
					permission_text_version INT NULL,
					assets_confirmed BOOLEAN NOT NULL DEFAULT FALSE,
					created_by_user_uuid UUID NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
				`CREATE INDEX game_template_grants_game_idx ON game_template_grants (game_id, id DESC)`,

				// One write-once row per template version a game was copied
				// from, kept so a credit survives its source going away.
				`CREATE TABLE game_provenances (
					id BIGSERIAL PRIMARY KEY,
					game_id BIGINT NOT NULL,
					source_game_uuid UUID NOT NULL,
					source_version_uuid UUID NULL,
					source_name TEXT NOT NULL,
					permission_text_version INT NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
				`CREATE INDEX game_provenances_game_idx ON game_provenances (game_id, id)`,
				`CREATE INDEX game_provenances_source_idx ON game_provenances (source_game_uuid)`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE game_provenances, game_template_grants`).Error
		},
	}
}
