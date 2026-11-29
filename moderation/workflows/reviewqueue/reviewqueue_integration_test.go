package reviewqueue

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/moderation/internal/testdb"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// fakeQueue keeps the notices a decision leaves behind.
type fakeQueue struct {
	keys []string
}

func (q *fakeQueue) Enqueue(_ *gorm.DB, taskType string, _ any, _ time.Time, key string) error {
	if taskType == txqueue.TypeNotify {
		q.keys = append(q.keys, key)
	}
	return nil
}

func newManager(t *testing.T) (*Manager, *fakeQueue, *gorm.DB) {
	t.Helper()
	db := testdb.OpenModerationDB(t)
	queue := &fakeQueue{}
	manager := New(db, queue)
	manager.now = func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }
	return manager, queue, db
}

func submission(gameUUID string, owner string) moderation.Submission {
	return moderation.Submission{
		Kind: moderation.ReviewPublication, GameUUID: gameUUID,
		PublicationUUID: uuid.NewString(), OwnerUUID: owner,
	}
}

func TestReviewQueueIntegration(t *testing.T) {
	ctx := context.Background()

	t.Run("a_newer_request_cancels_the_one_waiting", func(t *testing.T) {
		manager, _, db := newManager(t)
		gameUUID, owner := uuid.NewString(), uuid.NewString()

		first, err := manager.SubmitReview(ctx, submission(gameUUID, owner))
		require.NoError(t, err)
		require.Equal(t, moderation.ReviewOpened, first.Outcome)

		second, err := manager.SubmitReview(ctx, submission(gameUUID, owner))
		require.NoError(t, err)
		require.Equal(t, first.Task.UUID, second.SupersededUUID)
		require.Equal(t, string(moderation.ReviewCancelled), storedStatus(t, db, first.Task.UUID))
		require.Equal(t, string(moderation.ReviewPending), storedStatus(t, db, second.Task.UUID))
	})

	t.Run("submitting_the_same_combination_opens_one_task", func(t *testing.T) {
		manager, _, _ := newManager(t)
		asked := submission(uuid.NewString(), uuid.NewString())

		first, err := manager.SubmitReview(ctx, asked)
		require.NoError(t, err)
		again, err := manager.SubmitReview(ctx, asked)
		require.NoError(t, err)
		require.Equal(t, moderation.ReviewAlreadyOpen, again.Outcome)
		require.Equal(t, first.Task.UUID, again.Task.UUID)
	})

	t.Run("approving_records_the_decision_and_leaves_one_notice", func(t *testing.T) {
		manager, queue, _ := newManager(t)
		admin := uuid.NewString()
		opened, err := manager.SubmitReview(ctx, submission(uuid.NewString(), uuid.NewString()))
		require.NoError(t, err)

		decided, err := manager.DecideReview(ctx, opened.Task.UUID, moderation.Approve, "", admin)
		require.NoError(t, err)
		require.Equal(t, moderation.ReviewDecided, decided.Outcome)
		require.Equal(t, moderation.ReviewApproved, decided.Task.Status)
		require.Len(t, queue.keys, 1)

		again, err := manager.DecideReview(ctx, opened.Task.UUID, moderation.Approve, "", admin)
		require.NoError(t, err)
		require.Equal(t, moderation.ReviewAlreadyDecided, again.Outcome)
		require.Len(t, queue.keys, 1)
	})

	t.Run("denying_carries_the_note_and_refuses_without_one", func(t *testing.T) {
		manager, _, _ := newManager(t)
		admin := uuid.NewString()
		opened, err := manager.SubmitReview(ctx, submission(uuid.NewString(), uuid.NewString()))
		require.NoError(t, err)

		_, err = manager.DecideReview(ctx, opened.Task.UUID, moderation.Deny, "", admin)
		require.Error(t, err)

		decided, err := manager.DecideReview(ctx, opened.Task.UUID, moderation.Deny, "Not your images", admin)
		require.NoError(t, err)
		require.Equal(t, moderation.ReviewDenied, decided.Task.Status)
		require.Equal(t, "Not your images", decided.Task.Note)
	})

	t.Run("a_second_different_decision_conflicts", func(t *testing.T) {
		manager, _, _ := newManager(t)
		admin := uuid.NewString()
		opened, err := manager.SubmitReview(ctx, submission(uuid.NewString(), uuid.NewString()))
		require.NoError(t, err)
		_, err = manager.DecideReview(ctx, opened.Task.UUID, moderation.Approve, "", admin)
		require.NoError(t, err)

		conflicting, err := manager.DecideReview(ctx, opened.Task.UUID, moderation.Deny, "Too late", admin)
		require.NoError(t, err)
		require.Equal(t, moderation.ReviewConflict, conflicting.Outcome)
	})

	t.Run("cancelling_takes_the_waiting_task_out_of_the_queue", func(t *testing.T) {
		manager, _, db := newManager(t)
		gameUUID := uuid.NewString()
		opened, err := manager.SubmitReview(ctx, submission(gameUUID, uuid.NewString()))
		require.NoError(t, err)

		cancelled, err := manager.CancelReview(ctx, gameUUID)
		require.NoError(t, err)
		require.Equal(t, moderation.ReviewCancelledNow, cancelled.Outcome)
		require.Equal(t, string(moderation.ReviewCancelled), storedStatus(t, db, opened.Task.UUID))

		again, err := manager.CancelReview(ctx, gameUUID)
		require.NoError(t, err)
		require.Equal(t, moderation.NoReviewPending, again.Outcome)
	})

	t.Run("the_queue_lists_what_waits_and_what_was_decided", func(t *testing.T) {
		manager, _, _ := newManager(t)
		admin := uuid.NewString()
		waiting, err := manager.SubmitReview(ctx, submission(uuid.NewString(), uuid.NewString()))
		require.NoError(t, err)
		done, err := manager.SubmitReview(ctx, submission(uuid.NewString(), uuid.NewString()))
		require.NoError(t, err)
		_, err = manager.DecideReview(ctx, done.Task.UUID, moderation.Approve, "", admin)
		require.NoError(t, err)

		pending, err := manager.ListPendingReviews(ctx, 0)
		require.NoError(t, err)
		require.Contains(t, uuidsOf(pending.Tasks), waiting.Task.UUID)
		require.NotContains(t, uuidsOf(pending.Tasks), done.Task.UUID)

		decided, err := manager.ListDecidedReviews(ctx, 0, 0)
		require.NoError(t, err)
		require.Contains(t, uuidsOf(decided.Tasks), done.Task.UUID)
	})
}

func storedStatus(t *testing.T, db *gorm.DB, taskUUID string) string {
	t.Helper()
	var rows []struct{ Status string }
	require.NoError(t, db.Raw(`SELECT status FROM moderation_review_tasks WHERE uuid = ?`, taskUUID).Scan(&rows).Error)
	require.Len(t, rows, 1)
	return rows[0].Status
}

func uuidsOf(tasks []moderation.ReviewTask) []string {
	uuids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		uuids = append(uuids, task.UUID)
	}
	return uuids
}
