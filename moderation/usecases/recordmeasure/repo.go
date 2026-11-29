package recordmeasure

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// repo is the measures' persistence: an append-only table where lifting a
// measure is a new row, never an erasure.
type repo struct {
	db *gorm.DB
}

// GetDB hands the handle transactions are opened on.
func (r *repo) GetDB() *gorm.DB { return r.db }

type measureRow struct {
	ID                uint `gorm:"primaryKey"`
	UUID              string
	Kind              string
	SubjectKind       string
	SubjectUUID       string
	SubjectOwnerUUID  *string
	ReasonCode        string
	Note              *string
	DecidedByUserUUID string
	IdempotencyKey    string
	CreatedAt         time.Time
}

func (measureRow) TableName() string { return "moderation_measures" }

// FindByKey returns the measure already recorded under idempotencyKey for
// that subject, or nil.
func (r *repo) FindByKey(ctx context.Context, tx *gorm.DB, subjectKind string, subjectUUID string, idempotencyKey string) (*Measure, error) {
	var found []Measure
	if err := tx.WithContext(ctx).Raw(`
		SELECT uuid, kind, subject_kind, subject_uuid, subject_owner_uuid, reason_code, note,
			decided_by_user_uuid, idempotency_key, created_at
		FROM moderation_measures
		WHERE subject_kind = ? AND subject_uuid = ? AND idempotency_key = ?
	`, subjectKind, subjectUUID, idempotencyKey).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the measure: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// Create records one measure.
func (r *repo) Create(ctx context.Context, tx *gorm.DB, measure Measure) error {
	row := measureRow{
		UUID: measure.UUID, Kind: measure.Kind, SubjectKind: measure.SubjectKind, SubjectUUID: measure.SubjectUUID,
		SubjectOwnerUUID: measure.SubjectOwnerUUID, ReasonCode: measure.ReasonCode, Note: measure.Note,
		DecidedByUserUUID: measure.DecidedByUserUUID, IdempotencyKey: measure.IdempotencyKey, CreatedAt: measure.CreatedAt,
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the measure: %s", err)
	}
	return nil
}
