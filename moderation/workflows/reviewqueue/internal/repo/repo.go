// Package repo is the review queue's persistence: the tasks and the
// append-only history of every status each one went through.
package repo

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Repo reads and writes the review queue.
type Repo struct {
	db *gorm.DB
}

// New constructs a Repo on db.
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetDB hands the handle transactions are opened on.
func (r *Repo) GetDB() *gorm.DB { return r.db }

// Task is one review task as the queue reads it.
type Task struct {
	ID                uint
	UUID              string
	Kind              string
	GameUUID          string
	PublicationUUID   string
	OwnerUUID         string
	Status            string
	Note              *string
	DecidedByUserUUID *string
	DecidedAt         *time.Time
	CreatedAt         time.Time
}

type taskRow struct {
	ID              uint `gorm:"primaryKey"`
	UUID            string
	Kind            string
	GameUUID        string
	PublicationUUID string
	OwnerUUID       string
	Status          string
	CreatedAt       time.Time
}

func (taskRow) TableName() string { return "moderation_review_tasks" }

type statusChangeRow struct {
	ID           uint `gorm:"primaryKey"`
	ReviewTaskID uint
	FromStatus   *string
	ToStatus     string
	CreatedAt    time.Time
}

func (statusChangeRow) TableName() string { return "moderation_review_status_changes" }

const taskColumns = `id, uuid, kind, game_uuid, publication_uuid, owner_uuid, status, note,
	decided_by_user_uuid, decided_at, created_at`

// FindByPublication returns the task of publicationUUID, or nil.
func (r *Repo) FindByPublication(ctx context.Context, tx *gorm.DB, publicationUUID string) (*Task, error) {
	return r.first(ctx, tx, `SELECT `+taskColumns+` FROM moderation_review_tasks WHERE publication_uuid = ?`, publicationUUID)
}

// FindByUUID returns taskUUID without locking it, or nil.
func (r *Repo) FindByUUID(ctx context.Context, tx *gorm.DB, taskUUID string) (*Task, error) {
	return r.first(ctx, tx, `SELECT `+taskColumns+` FROM moderation_review_tasks WHERE uuid = ?`, taskUUID)
}

// LockByUUID locks taskUUID for a decision and returns it, or nil.
func (r *Repo) LockByUUID(ctx context.Context, tx *gorm.DB, taskUUID string) (*Task, error) {
	return r.first(ctx, tx, `SELECT `+taskColumns+` FROM moderation_review_tasks WHERE uuid = ? FOR UPDATE`, taskUUID)
}

// LockPendingOfGame locks the task gameUUID has waiting for a decision, or
// returns nil when it has none.
func (r *Repo) LockPendingOfGame(ctx context.Context, tx *gorm.DB, gameUUID string, pending string) (*Task, error) {
	return r.first(ctx, tx, `
		SELECT `+taskColumns+` FROM moderation_review_tasks WHERE game_uuid = ? AND status = ? FOR UPDATE
	`, gameUUID, pending)
}

func (r *Repo) first(ctx context.Context, tx *gorm.DB, query string, args ...any) (*Task, error) {
	var found []Task
	if err := tx.WithContext(ctx).Raw(query, args...).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the review task: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// NewTask is a task as the queue opens it.
type NewTask struct {
	UUID            string
	Kind            string
	GameUUID        string
	PublicationUUID string
	OwnerUUID       string
	Status          string
	CreatedAt       time.Time
}

// Create opens a task and returns its id.
func (r *Repo) Create(ctx context.Context, tx *gorm.DB, task NewTask) (uint, error) {
	row := taskRow{
		UUID: task.UUID, Kind: task.Kind, GameUUID: task.GameUUID, PublicationUUID: task.PublicationUUID,
		OwnerUUID: task.OwnerUUID, Status: task.Status, CreatedAt: task.CreatedAt,
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return 0, fmt.Errorf("opening the review task: %s", err)
	}
	return row.ID, nil
}

// Decide writes taskID's decision once; false means it was not pending any
// more.
func (r *Repo) Decide(ctx context.Context, tx *gorm.DB, taskID uint, from string, to string, note string, byUserUUID string, at time.Time) (bool, error) {
	result := tx.WithContext(ctx).Exec(`
		UPDATE moderation_review_tasks
		SET status = ?, note = ?, decided_by_user_uuid = ?, decided_at = ?
		WHERE id = ? AND status = ?
	`, to, note, byUserUUID, at, taskID, from)
	if result.Error != nil {
		return false, fmt.Errorf("recording the review decision: %s", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// Cancel moves taskID out of from without a decider; false means it was not
// in from any more.
func (r *Repo) Cancel(ctx context.Context, tx *gorm.DB, taskID uint, from string, to string, at time.Time) (bool, error) {
	result := tx.WithContext(ctx).Exec(`
		UPDATE moderation_review_tasks SET status = ?, decided_at = ? WHERE id = ? AND status = ?
	`, to, at, taskID, from)
	if result.Error != nil {
		return false, fmt.Errorf("cancelling the review task: %s", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// RecordStatusChange appends one status a task went through.
func (r *Repo) RecordStatusChange(ctx context.Context, tx *gorm.DB, taskID uint, from string, to string, at time.Time) error {
	row := statusChangeRow{ReviewTaskID: taskID, ToStatus: to, CreatedAt: at}
	if from != "" {
		row.FromStatus = &from
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the review status change: %s", err)
	}
	return nil
}

// ListPending returns the tasks waiting for a decision, oldest first.
func (r *Repo) ListPending(ctx context.Context, pending string, limit int) ([]Task, error) {
	var tasks []Task
	if err := r.db.WithContext(ctx).Raw(`
		SELECT `+taskColumns+` FROM moderation_review_tasks WHERE status = ? ORDER BY created_at, id LIMIT ?
	`, pending, limit).Scan(&tasks).Error; err != nil {
		return nil, fmt.Errorf("listing the pending reviews: %s", err)
	}
	return tasks, nil
}

// ListDecided returns the tasks already decided, newest first, starting
// below before when it is above zero.
func (r *Repo) ListDecided(ctx context.Context, pending string, before int64, limit int) ([]Task, error) {
	var tasks []Task
	if err := r.db.WithContext(ctx).Raw(`
		SELECT `+taskColumns+` FROM moderation_review_tasks
		WHERE status <> ? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?
	`, pending, before, before, limit).Scan(&tasks).Error; err != nil {
		return nil, fmt.Errorf("listing the decided reviews: %s", err)
	}
	return tasks, nil
}
