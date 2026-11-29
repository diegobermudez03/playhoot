// Package reviewqueue is the publication review queue: a combination is
// submitted, waits, and is approved, denied or cancelled. Nothing is ever
// decided automatically, however long the queue grows.
package reviewqueue

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	internalrepo "github.com/diegobermudez03/playhoot/moderation/workflows/reviewqueue/internal/repo"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

//go:generate mockgen -package=reviewqueue -destination=manager_mock_test.go . queueRepo,enqueuer

// queueRepo is the review queue's persistence contract.
type queueRepo interface {
	GetDB() *gorm.DB
	FindByUUID(ctx context.Context, tx *gorm.DB, taskUUID string) (*internalrepo.Task, error)
	FindByPublication(ctx context.Context, tx *gorm.DB, publicationUUID string) (*internalrepo.Task, error)
	LockByUUID(ctx context.Context, tx *gorm.DB, taskUUID string) (*internalrepo.Task, error)
	LockPendingOfGame(ctx context.Context, tx *gorm.DB, gameUUID string, pending string) (*internalrepo.Task, error)
	Create(ctx context.Context, tx *gorm.DB, task internalrepo.NewTask) (uint, error)
	Decide(ctx context.Context, tx *gorm.DB, taskID uint, from string, to string, note string, byUserUUID string, at time.Time) (bool, error)
	Cancel(ctx context.Context, tx *gorm.DB, taskID uint, from string, to string, at time.Time) (bool, error)
	RecordStatusChange(ctx context.Context, tx *gorm.DB, taskID uint, from string, to string, at time.Time) error
	ListPending(ctx context.Context, pending string, limit int) ([]internalrepo.Task, error)
	ListDecided(ctx context.Context, pending string, before int64, limit int) ([]internalrepo.Task, error)
}

// enqueuer leaves a task on Moderation's queue inside the transaction that
// caused it.
type enqueuer interface {
	Enqueue(tx *gorm.DB, taskType string, payload any, runAt time.Time, idempotencyKey string) error
}

// Notification is the notify task Moderation leaves for the creator.
type Notification struct {
	Recipient      string         `json:"recipient"`
	Type           string         `json:"type"`
	IdempotencyKey string         `json:"idempotency_key"`
	ExternalToken  string         `json:"external_token"`
	Skeleton       map[string]any `json:"skeleton"`
}

// DefaultPageSize is how many tasks one page of the queue holds.
const DefaultPageSize = 50

var (
	submitOutcomeLabel = metrics.NewLabel("outcome", "opened", "already_open")
	decideOutcomeLabel = metrics.NewLabel("outcome", "decided", "already_decided", "conflict", "not_found")

	reviewsSubmittedTotal = metrics.NewCounter(
		"moderation_reviews_submitted_total",
		"Combinations submitted for review, by outcome.",
		submitOutcomeLabel,
	)
	reviewsDecidedTotal = metrics.NewCounter(
		"moderation_reviews_decided_total",
		"Review decisions recorded, by outcome.",
		decideOutcomeLabel,
	)
)

// Manager runs the review queue.
type Manager struct {
	repo    queueRepo
	queue   enqueuer
	now     func() time.Time
	newUUID func() string
}

// New constructs a Manager writing to db and leaving its notify tasks on
// queue.
func New(db *gorm.DB, queue enqueuer) *Manager {
	return &Manager{repo: internalrepo.New(db), queue: queue, now: time.Now, newUUID: uuid.NewString}
}

// taskTypeNotify is the delivery type a notify task carries.
const taskTypeNotify = txqueue.TypeNotify
