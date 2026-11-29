package reviewqueue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/moderation"
	internalrepo "github.com/diegobermudez03/playhoot/moderation/workflows/reviewqueue/internal/repo"
	"github.com/diegobermudez03/playhoot/utils"
)

// SubmitReview opens a task for the combination submission names. A game
// has one task waiting at a time: a newer request cancels the previous one,
// whose combination the owning domain already superseded. Submitting the
// same combination again changes nothing.
func (m *Manager) SubmitReview(ctx context.Context, submission moderation.Submission) (moderation.Submitted, error) {
	defer logging.Step(ctx, "moderation.submit_review").Close()

	gameUUID, err := uuid.Parse(submission.GameUUID)
	if err != nil {
		return moderation.Submitted{}, fmt.Errorf("the game is not a valid UUID")
	}
	publicationUUID, err := uuid.Parse(submission.PublicationUUID)
	if err != nil {
		return moderation.Submitted{}, fmt.Errorf("the publication is not a valid UUID")
	}
	ownerUUID, err := uuid.Parse(submission.OwnerUUID)
	if err != nil {
		return moderation.Submitted{}, fmt.Errorf("the owner is not a valid UUID")
	}
	kind := submission.Kind
	if kind == "" {
		kind = moderation.ReviewPublication
	}
	submitted, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (moderation.Submitted, error) {
		return m.submitInTx(ctx, tx, kind, gameUUID.String(), publicationUUID.String(), ownerUUID.String())
	})
	if err != nil {
		return moderation.Submitted{}, err
	}
	reviewsSubmittedTotal.Inc(ctx, submitOutcomeLabel.Value(string(submitted.Outcome)))
	logging.LogFields(ctx, logging.Field("review_submit_outcome", string(submitted.Outcome)))
	return submitted, nil
}

func (m *Manager) submitInTx(ctx context.Context, tx *gorm.DB, kind moderation.ReviewKind, gameUUID string, publicationUUID string, ownerUUID string) (moderation.Submitted, error) {
	existing, err := m.repo.FindByPublication(ctx, tx, publicationUUID)
	if err != nil {
		return moderation.Submitted{}, err
	}
	if existing != nil {
		return moderation.Submitted{Outcome: moderation.ReviewAlreadyOpen, Task: publicTask(*existing)}, nil
	}
	at := m.now().UTC().Truncate(time.Microsecond)
	superseded := ""
	pending, err := m.repo.LockPendingOfGame(ctx, tx, gameUUID, string(moderation.ReviewPending))
	if err != nil {
		return moderation.Submitted{}, err
	}
	if pending != nil {
		if err := m.cancelTask(ctx, tx, *pending, at); err != nil {
			return moderation.Submitted{}, err
		}
		superseded = pending.UUID
	}
	opened := internalrepo.NewTask{
		UUID: m.newUUID(), Kind: string(kind), GameUUID: gameUUID, PublicationUUID: publicationUUID,
		OwnerUUID: ownerUUID, Status: string(moderation.ReviewPending), CreatedAt: at,
	}
	id, err := m.repo.Create(ctx, tx, opened)
	if err != nil {
		return moderation.Submitted{}, err
	}
	if err := m.repo.RecordStatusChange(ctx, tx, id, "", string(moderation.ReviewPending), at); err != nil {
		return moderation.Submitted{}, err
	}
	task := moderation.ReviewTask{
		UUID: opened.UUID, Kind: kind, GameUUID: gameUUID, PublicationUUID: publicationUUID,
		OwnerUUID: ownerUUID, Status: moderation.ReviewPending, CreatedAt: at,
	}
	return moderation.Submitted{Outcome: moderation.ReviewOpened, Task: task, SupersededUUID: superseded}, nil
}

// cancelTask moves a pending task to cancelled and records the change.
func (m *Manager) cancelTask(ctx context.Context, tx *gorm.DB, task internalrepo.Task, at time.Time) error {
	moved, err := m.repo.Cancel(ctx, tx, task.ID, string(moderation.ReviewPending), string(moderation.ReviewCancelled), at)
	if err != nil {
		return err
	}
	if !moved {
		return nil
	}
	return m.repo.RecordStatusChange(ctx, tx, task.ID, string(moderation.ReviewPending), string(moderation.ReviewCancelled), at)
}

// publicTask is one stored task as the rest of the system sees it.
func publicTask(task internalrepo.Task) moderation.ReviewTask {
	answer := moderation.ReviewTask{
		UUID: task.UUID, Kind: moderation.ReviewKind(task.Kind), GameUUID: task.GameUUID,
		PublicationUUID: task.PublicationUUID, OwnerUUID: task.OwnerUUID,
		Status: moderation.ReviewStatus(task.Status), DecidedAt: task.DecidedAt, CreatedAt: task.CreatedAt,
	}
	if task.Note != nil {
		answer.Note = *task.Note
	}
	if task.DecidedByUserUUID != nil {
		answer.DecidedByUserUUID = *task.DecidedByUserUUID
	}
	return answer
}
