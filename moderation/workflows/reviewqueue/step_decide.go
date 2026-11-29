package reviewqueue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/notifications"
	"github.com/diegobermudez03/playhoot/utils"
)

// notifyKeyReviewPrefix keys the outcome notice by its review task, so a
// retried decision never notifies the creator twice.
const notifyKeyReviewPrefix = "review-decided:"

// DecideReview records an administrator's decision on taskUUID: approving
// exactly the combination submitted, or denying it with a note the creator
// reads. Deciding the same way again changes nothing; a task already
// decided otherwise, or cancelled, refuses. The creator's notice is left on
// Moderation's queue inside the same transaction.
func (m *Manager) DecideReview(ctx context.Context, taskUUID string, decision moderation.Decision, note string, byUserUUID string) (moderation.Decided, error) {
	defer logging.Step(ctx, "moderation.decide_review").Close()

	parsedTask, err := uuid.Parse(taskUUID)
	if err != nil {
		return notFound(ctx), nil
	}
	admin, err := uuid.Parse(byUserUUID)
	if err != nil {
		return moderation.Decided{}, fmt.Errorf("the deciding administrator is not a valid UUID")
	}
	target, err := statusOf(decision)
	if err != nil {
		return moderation.Decided{}, err
	}
	if decision == moderation.Deny && note == "" {
		return moderation.Decided{}, fmt.Errorf("a denial needs a note for the creator")
	}
	decided, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (moderation.Decided, error) {
		return m.decideInTx(ctx, tx, parsedTask.String(), target, note, admin.String())
	})
	if err != nil {
		return moderation.Decided{}, err
	}
	reviewsDecidedTotal.Inc(ctx, decideOutcomeLabel.Value(string(decided.Outcome)))
	logging.LogFields(ctx, logging.Field("review_decide_outcome", string(decided.Outcome)))
	return decided, nil
}

func (m *Manager) decideInTx(ctx context.Context, tx *gorm.DB, taskUUID string, target moderation.ReviewStatus, note string, admin string) (moderation.Decided, error) {
	task, err := m.repo.LockByUUID(ctx, tx, taskUUID)
	if err != nil {
		return moderation.Decided{}, err
	}
	if task == nil {
		return moderation.Decided{Outcome: moderation.ReviewNotFound}, nil
	}
	if task.Status != string(moderation.ReviewPending) {
		answer := publicTask(*task)
		if task.Status == string(target) {
			return moderation.Decided{Outcome: moderation.ReviewAlreadyDecided, Task: answer}, nil
		}
		return moderation.Decided{Outcome: moderation.ReviewConflict, Task: answer}, nil
	}
	at := m.now().UTC().Truncate(time.Microsecond)
	moved, err := m.repo.Decide(ctx, tx, task.ID, string(moderation.ReviewPending), string(target), note, admin, at)
	if err != nil {
		return moderation.Decided{}, err
	}
	if !moved {
		return moderation.Decided{Outcome: moderation.ReviewConflict, Task: publicTask(*task)}, nil
	}
	if err := m.repo.RecordStatusChange(ctx, tx, task.ID, string(moderation.ReviewPending), string(target), at); err != nil {
		return moderation.Decided{}, err
	}
	key := notifyKeyReviewPrefix + task.UUID
	notice := Notification{
		Recipient: task.OwnerUUID, Type: string(notifications.TypeDiscoveryReview), IdempotencyKey: key, ExternalToken: key,
		Skeleton: map[string]any{"game": task.GameUUID, "outcome": string(target), "note": note},
	}
	if err := m.queue.Enqueue(tx, taskTypeNotify, notice, time.Time{}, key); err != nil {
		return moderation.Decided{}, fmt.Errorf("leaving the review outcome notice: %s", err)
	}
	task.Status, task.Note, task.DecidedByUserUUID, task.DecidedAt = string(target), &note, &admin, &at
	return moderation.Decided{Outcome: moderation.ReviewDecided, Task: publicTask(*task)}, nil
}

func statusOf(decision moderation.Decision) (moderation.ReviewStatus, error) {
	switch decision {
	case moderation.Approve:
		return moderation.ReviewApproved, nil
	case moderation.Deny:
		return moderation.ReviewDenied, nil
	default:
		return "", fmt.Errorf("unknown review decision %q", decision)
	}
}

func notFound(ctx context.Context) moderation.Decided {
	logging.LogFields(ctx, logging.Field("review_decide_outcome", string(moderation.ReviewNotFound)))
	return moderation.Decided{Outcome: moderation.ReviewNotFound}
}
