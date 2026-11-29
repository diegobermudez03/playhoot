package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// migration20261128000003GameTemplates adds the three tables reuse needs:
// whether a game is currently offered as a template, where a game came from,
// which the credits on its public card name, and the bounded selection of
// templates Playhoot puts first.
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
				// The same source version is recorded once per derived game,
				// so applying a template twice adds no second credit.
				`CREATE UNIQUE INDEX game_provenances_once_idx ON game_provenances (game_id, source_game_uuid, source_version_uuid)`,

				// The administrative selection of templates shown first. A
				// row is removed by marking it, never deleted, so who chose
				// it and why survives.
				`CREATE TABLE game_featured_templates (
					id BIGSERIAL PRIMARY KEY,
					game_id BIGINT NOT NULL,
					position INT NOT NULL DEFAULT 0,
					created_by_user_uuid UUID NULL,
					reason TEXT NOT NULL DEFAULT '',
					removed_at TIMESTAMPTZ NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
				// One game is in the selection at most once at a time.
				`CREATE UNIQUE INDEX game_featured_templates_live_idx ON game_featured_templates (game_id) WHERE removed_at IS NULL`,
				// Reading the selection in its order.
				`CREATE INDEX game_featured_templates_order_idx ON game_featured_templates (position, id) WHERE removed_at IS NULL`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE game_featured_templates, game_provenances, game_template_grants`).Error
		},
	}
}
