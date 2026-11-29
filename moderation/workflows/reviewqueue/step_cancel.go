package reviewqueue

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/utils"
)

// CancelReview cancels the task gameUUID has waiting, because its request
// was withdrawn or its game was deleted or blocked. A game with nothing
// waiting, and a task already decided, are left as they are.
func (m *Manager) CancelReview(ctx context.Context, gameUUID string) (moderation.Cancellation, error) {
	defer logging.Step(ctx, "moderation.cancel_review").Close()

	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return moderation.Cancellation{Outcome: moderation.NoReviewPending}, nil
	}
	cancelled, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (moderation.Cancellation, error) {
		pending, err := m.repo.LockPendingOfGame(ctx, tx, parsedGame.String(), string(moderation.ReviewPending))
		if err != nil || pending == nil {
			return moderation.Cancellation{Outcome: moderation.NoReviewPending}, err
		}
		at := m.now().UTC().Truncate(time.Microsecond)
		if err := m.cancelTask(ctx, tx, *pending, at); err != nil {
			return moderation.Cancellation{}, err
		}
		return moderation.Cancellation{Outcome: moderation.ReviewCancelledNow, TaskUUID: pending.UUID}, nil
	})
	if err != nil {
		return moderation.Cancellation{}, err
	}
	logging.LogFields(ctx, logging.Field("review_cancel_outcome", string(cancelled.Outcome)))
	return cancelled, nil
}
