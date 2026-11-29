package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// migration20261128000000GamePublication adds what making a game public
// needs: the frozen version + card + assets combinations that are submitted
// for review, the offering the owner turns on and off, and the
// administrative block.
func migration20261128000000GamePublication() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "20261128000000_game_publication",
		Migrate: func(tx *gorm.DB) error {
			statements := []string{
				// One submitted combination. An APPROVED row is exactly what
				// Discovery may show: approving one approves nothing later.
				// decided_at, decided_by_user_uuid and note are written once,
				// by the decision.
				`CREATE TABLE game_publications (
					id BIGSERIAL PRIMARY KEY,
					uuid UUID NOT NULL UNIQUE,
					game_id BIGINT NOT NULL,
					version_uuid UUID NOT NULL,
					status TEXT NOT NULL,
					card JSONB NOT NULL,
					category_id BIGINT NULL,
					academic BOOLEAN NOT NULL DEFAULT FALSE,
					private_content_declared BOOLEAN NOT NULL DEFAULT FALSE,
					languages JSONB NULL,
					players_min INT NOT NULL DEFAULT 0,
					players_max INT NOT NULL DEFAULT 0,
					devices TEXT NOT NULL DEFAULT '',
					grade_support BOOLEAN NOT NULL DEFAULT FALSE,
					note TEXT NULL,
					decided_by_user_uuid UUID NULL,
					submitted_at TIMESTAMPTZ NOT NULL,
					decided_at TIMESTAMPTZ NULL,
					idempotency_key TEXT NOT NULL,
					created_at TIMESTAMPTZ NOT NULL,
					UNIQUE (game_id, idempotency_key)
				)`,
				// A game has at most one combination waiting for a decision.
				`CREATE UNIQUE INDEX game_publications_one_submitted_idx ON game_publications (game_id) WHERE status = 'SUBMITTED'`,
				// Finding a game's latest approved combination.
				`CREATE INDEX game_publications_game_status_idx ON game_publications (game_id, status, decided_at DESC)`,
				// What the Discovery filters scan over the approved snapshots:
				// the text search on the snapshot name, the one category and
				// the languages the version is written in.
				`CREATE EXTENSION IF NOT EXISTS pg_trgm`,
				`CREATE INDEX game_publications_name_trgm_idx ON game_publications USING GIN ((card->>'name') gin_trgm_ops)`,
				`CREATE INDEX game_publications_category_idx ON game_publications (category_id) WHERE status = 'APPROVED'`,
				`CREATE INDEX game_publications_languages_idx ON game_publications USING GIN (languages jsonb_path_ops)`,

				`CREATE TABLE game_publication_status_changes (
					id BIGSERIAL PRIMARY KEY,
					publication_id BIGINT NOT NULL,
					from_status TEXT NULL,
					to_status TEXT NOT NULL,
					changed_by_user_uuid UUID NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
				`CREATE INDEX game_publication_status_changes_publication_idx ON game_publication_status_changes (publication_id)`,

				// The tags frozen into a snapshot; never edited after.
				`CREATE TABLE game_publication_tags (
					publication_id BIGINT NOT NULL,
					tag_id BIGINT NOT NULL,
					PRIMARY KEY (publication_id, tag_id)
				)`,
				`CREATE INDEX game_publication_tags_tag_idx ON game_publication_tags (tag_id, publication_id)`,

				// Every withdrawal from Discovery and every offer again. The
				// approval record is never touched by either.
				`CREATE TABLE game_offering_changes (
					id BIGSERIAL PRIMARY KEY,
					game_id BIGINT NOT NULL,
					offered BOOLEAN NOT NULL,
					created_by_user_uuid UUID NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
				`CREATE INDEX game_offering_changes_game_idx ON game_offering_changes (game_id, id DESC)`,

				// Every administrative block or unblock, with the measure
				// that ordered it. An unblock is a new row, never an erasure.
				`CREATE TABLE game_blocks (
					id BIGSERIAL PRIMARY KEY,
					game_id BIGINT NOT NULL,
					action TEXT NOT NULL,
					reason_code TEXT NOT NULL,
					measure_uuid UUID NOT NULL,
					created_at TIMESTAMPTZ NOT NULL,
					UNIQUE (measure_uuid)
				)`,
				`CREATE INDEX game_blocks_game_idx ON game_blocks (game_id, id DESC)`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				DROP TABLE game_blocks, game_offering_changes, game_publication_tags,
					game_publication_status_changes, game_publications
			`).Error
		},
	}
}
