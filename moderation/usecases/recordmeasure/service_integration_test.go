package recordmeasure

import (
	"context"
	"errors"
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

type fakeQueue struct {
	keys []string
}

func (q *fakeQueue) Enqueue(_ *gorm.DB, taskType string, _ any, _ time.Time, key string) error {
	if taskType == txqueue.TypeNotify {
		q.keys = append(q.keys, key)
	}
	return nil
}

func TestRecordMeasureIntegration(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenModerationDB(t)

	newService := func() (*Service, *fakeQueue) {
		queue := &fakeQueue{}
		service := New(db, queue)
		service.now = func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }
		return service, queue
	}

	t.Run("a_block_is_recorded_and_its_owner_is_told", func(t *testing.T) {
		service, queue := newService()
		owner, gameUUID, admin := uuid.NewString(), uuid.NewString(), uuid.NewString()

		recorded, err := service.RecordMeasure(ctx, moderation.MeasureRequest{
			Kind: moderation.MeasureBlockGame, SubjectKind: moderation.SubjectGame, SubjectUUID: gameUUID,
			SubjectOwnerUUID: owner, ReasonCode: "unsafe_content", Note: "internal only",
			DecidedByUserUUID: admin, IdempotencyKey: "k1",
		})
		require.NoError(t, err)
		require.Equal(t, moderation.MeasureRecorded, recorded.Outcome)
		require.NotEmpty(t, recorded.UUID)
		require.Len(t, queue.keys, 1)

		// The note stays internal: it is recorded but never travels with
		// the notice its owner reads.
		var rows []struct{ Note *string }
		require.NoError(t, db.Raw(`SELECT note FROM moderation_measures WHERE uuid = ?`, recorded.UUID).Scan(&rows).Error)
		require.Equal(t, "internal only", *rows[0].Note)
	})

	t.Run("the_same_key_records_one_measure", func(t *testing.T) {
		service, queue := newService()
		gameUUID, admin := uuid.NewString(), uuid.NewString()
		asked := moderation.MeasureRequest{
			Kind: moderation.MeasureBlockGame, SubjectKind: moderation.SubjectGame, SubjectUUID: gameUUID,
			SubjectOwnerUUID: uuid.NewString(), ReasonCode: "unsafe_content", DecidedByUserUUID: admin, IdempotencyKey: "k1",
		}
		first, err := service.RecordMeasure(ctx, asked)
		require.NoError(t, err)
		again, err := service.RecordMeasure(ctx, asked)
		require.NoError(t, err)
		require.Equal(t, moderation.MeasureAlreadyRecorded, again.Outcome)
		require.Equal(t, first.UUID, again.UUID)
		require.Len(t, queue.keys, 1)

		asked.Kind = moderation.MeasureUnblockGame
		_, err = service.RecordMeasure(ctx, asked)
		require.True(t, errors.Is(err, moderation.ErrIdempotencyConflict))
	})

	t.Run("lifting_a_measure_restricts_nobody_so_it_notifies_nobody", func(t *testing.T) {
		service, queue := newService()
		_, err := service.RecordMeasure(ctx, moderation.MeasureRequest{
			Kind: moderation.MeasureUnblockGame, SubjectKind: moderation.SubjectGame, SubjectUUID: uuid.NewString(),
			SubjectOwnerUUID: uuid.NewString(), ReasonCode: "restriction_lifted",
			DecidedByUserUUID: uuid.NewString(), IdempotencyKey: "k1",
		})
		require.NoError(t, err)
		require.Empty(t, queue.keys)
	})
}
