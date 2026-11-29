// Package publication is how a game becomes public and stops being
// public: freezing a combination of version, card and assets for review,
// landing the decision, the owner's withdrawal and return, deleting one
// game, and executing the administrative block.
package publication

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/publication/internal/repo"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
)

//go:generate mockgen -package=publication -destination=manager_mock_test.go . publicationRepo,enqueuer

// publicationRepo is the persistence contract of making a game public.
type publicationRepo interface {
	GetDB() *gorm.DB
	LockGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*internalrepo.Game, error)
	LockGameByID(ctx context.Context, tx *gorm.DB, gameID uint) (*internalrepo.Game, error)
	FindGame(ctx context.Context, gameUUID string) (*internalrepo.Game, error)
	SearchGames(ctx context.Context, text string, ownerUUID string, limit int) ([]internalrepo.Game, error)
	FindPublicationByKey(ctx context.Context, tx *gorm.DB, gameID uint, idempotencyKey string) (*internalrepo.Publication, error)
	LockPublication(ctx context.Context, tx *gorm.DB, publicationUUID string) (*internalrepo.Publication, error)
	FindSubmitted(ctx context.Context, tx *gorm.DB, gameID uint, submitted string) (*internalrepo.Publication, error)
	CreatePublication(ctx context.Context, tx *gorm.DB, publication internalrepo.NewPublication) (uint, error)
	CopyWorkingTags(ctx context.Context, tx *gorm.DB, gameID uint, publicationID uint) error
	ChangePublicationStatus(ctx context.Context, tx *gorm.DB, publicationID uint, from string, to string, note string, decidedBy string, at time.Time) (bool, error)
	RecordPublicationStatusChange(ctx context.Context, tx *gorm.DB, publicationID uint, from string, to string, byUserUUID string, at time.Time) error
	ApplyApprovedCard(ctx context.Context, tx *gorm.DB, gameID uint, categoryID *uint, academic bool, at time.Time) error
	MarkFirstPublication(ctx context.Context, tx *gorm.DB, gameID uint, at time.Time) error
	SetWithdrawn(ctx context.Context, tx *gorm.DB, gameID uint, withdrawnAt *time.Time, at time.Time) error
	RecordOfferingChange(ctx context.Context, tx *gorm.DB, gameID uint, offered bool, byUserUUID string, at time.Time) error
	DeleteGame(ctx context.Context, tx *gorm.DB, gameID uint, at time.Time) (bool, error)
	SetBlocked(ctx context.Context, tx *gorm.DB, gameID uint, blockedAt *time.Time, reasonCode *string, at time.Time) error
	FindBlockByMeasure(ctx context.Context, tx *gorm.DB, measureUUID string) (bool, error)
	RecordBlock(ctx context.Context, tx *gorm.DB, gameID uint, action string, reasonCode string, measureUUID string, at time.Time) error
	FindSnapshots(ctx context.Context, uuids []string) ([]internalrepo.Snapshot, error)
	FindActiveImages(ctx context.Context, tx *gorm.DB, gameID uint) ([]internalrepo.Image, error)
}

// enqueuer leaves a task on Game's queue inside the transaction that caused
// it.
type enqueuer interface {
	Enqueue(tx *gorm.DB, taskType string, payload any, runAt time.Time, idempotencyKey string) error
}

var (
	requestOutcomeLabel = metrics.NewLabel("outcome",
		"requested", "repeated", "not_found", "private_content", "category_required", "blocked")
	decisionOutcomeLabel = metrics.NewLabel("outcome", "applied", "repeated", "moot", "not_found")
	offeringOutcomeLabel = metrics.NewLabel("outcome", "offered", "withdrawn", "unchanged", "not_found", "no_approval", "blocked")
	blockOutcomeLabel    = metrics.NewLabel("outcome", "applied", "unchanged", "not_found")

	publicationRequestsTotal = metrics.NewCounter(
		"game_publication_requests_total",
		"Requests to show a combination in Discovery, by outcome.",
		requestOutcomeLabel,
	)
	publicationDecisionsTotal = metrics.NewCounter(
		"game_publication_decisions_total",
		"Review decisions landed on a combination, by outcome.",
		decisionOutcomeLabel,
	)
	offeringChangesTotal = metrics.NewCounter(
		"game_offering_changes_total",
		"Requests to withdraw a game from Discovery or offer it again, by outcome.",
		offeringOutcomeLabel,
	)
	blocksAppliedTotal = metrics.NewCounter(
		"game_blocks_applied_total",
		"Administrative block measures executed on a game, by outcome.",
		blockOutcomeLabel,
	)
)

// Manager makes games public and stops them being public.
type Manager struct {
	repo    publicationRepo
	queue   enqueuer
	now     func() time.Time
	newUUID func() string
}

// New constructs a Manager writing to db and leaving its tasks on queue.
func New(db *gorm.DB, queue enqueuer) *Manager {
	return &Manager{repo: internalrepo.New(db), queue: queue, now: time.Now, newUUID: uuid.NewString}
}
