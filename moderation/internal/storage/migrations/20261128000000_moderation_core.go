package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// migration20261128000000ModerationCore creates the publication review
// queue and the record of the measures an administrator takes. Both are
// append-only: a decision is never erased, and lifting a measure is a new
// measure.
func migration20261128000000ModerationCore() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "20261128000000_moderation_core",
		Migrate: func(tx *gorm.DB) error {
			statements := []string{
				// One task per submitted combination. The decision columns
				// are written once, by the administrator who decides.
				`CREATE TABLE moderation_review_tasks (
					id BIGSERIAL PRIMARY KEY,
					uuid UUID NOT NULL UNIQUE,
					kind TEXT NOT NULL,
					game_uuid UUID NOT NULL,
					publication_uuid UUID NOT NULL UNIQUE,
					owner_uuid UUID NOT NULL,
					status TEXT NOT NULL,
					note TEXT NULL,
					decided_by_user_uuid UUID NULL,
					decided_at TIMESTAMPTZ NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
				// The queue itself: the oldest waiting task first.
				`CREATE INDEX moderation_review_tasks_pending_idx ON moderation_review_tasks (created_at, id) WHERE status = 'PENDING'`,
				`CREATE INDEX moderation_review_tasks_game_idx ON moderation_review_tasks (game_uuid, id DESC)`,
				`CREATE INDEX moderation_review_tasks_decided_idx ON moderation_review_tasks (id DESC) WHERE status <> 'PENDING'`,

				`CREATE TABLE moderation_review_status_changes (
					id BIGSERIAL PRIMARY KEY,
					review_task_id BIGINT NOT NULL,
					from_status TEXT NULL,
					to_status TEXT NOT NULL,
					created_at TIMESTAMPTZ NOT NULL
				)`,
				`CREATE INDEX moderation_review_status_changes_task_idx ON moderation_review_status_changes (review_task_id)`,

				// Every measure decided, with the reason its subject is
				// shown and the internal note nobody outside reads.
				`CREATE TABLE moderation_measures (
					id BIGSERIAL PRIMARY KEY,
					uuid UUID NOT NULL UNIQUE,
					kind TEXT NOT NULL,
					subject_kind TEXT NOT NULL,
					subject_uuid UUID NOT NULL,
					subject_owner_uuid UUID NULL,
					reason_code TEXT NOT NULL,
					note TEXT NULL,
					decided_by_user_uuid UUID NOT NULL,
					idempotency_key TEXT NOT NULL,
					created_at TIMESTAMPTZ NOT NULL,
					UNIQUE (subject_kind, subject_uuid, idempotency_key)
				)`,
				`CREATE INDEX moderation_measures_subject_idx ON moderation_measures (subject_kind, subject_uuid, id DESC)`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE moderation_measures, moderation_review_status_changes, moderation_review_tasks`).Error
		},
	}
}
