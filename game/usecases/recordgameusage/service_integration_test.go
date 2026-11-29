package recordgameusage

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

func seedGame(t *testing.T, db *gorm.DB) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, 'A game', '', ?)
	`, gameUUID, uuid.NewString()).Error)
	return gameUUID
}

func startsOn(t *testing.T, db *gorm.DB, gameUUID string, day time.Time) int {
	t.Helper()
	var counts []int
	require.NoError(t, db.Raw(`
		SELECT COALESCE(SUM(u.sessions_started), 0) FROM game_usage_days u
		JOIN games g ON g.id = u.game_id WHERE g.uuid = ? AND u.day = ?
	`, gameUUID, day).Scan(&counts).Error)
	require.Len(t, counts, 1)
	return counts[0]
}

func TestRecordGameUsageCountsEachSessionOnce(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)
	gameUUID := seedGame(t, db)
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	session := uuid.NewString()

	first, err := service.RecordGameUsage(ctx, game.UsageEvent{
		GameUUID: gameUUID, Key: session, StartedAt: day.Add(9 * time.Hour),
	})
	require.NoError(t, err)
	require.Equal(t, game.UsageRecorded, first)
	require.Equal(t, 1, startsOn(t, db, gameUUID, day))

	// The task running again after a crash must not count the Session
	// twice, whatever hour of the same day it is delivered at.
	repeated, err := service.RecordGameUsage(ctx, game.UsageEvent{
		GameUUID: gameUUID, Key: session, StartedAt: day.Add(23 * time.Hour),
	})
	require.NoError(t, err)
	require.Equal(t, game.UsageRepeated, repeated)
	require.Equal(t, 1, startsOn(t, db, gameUUID, day))

	another, err := service.RecordGameUsage(ctx, game.UsageEvent{
		GameUUID: gameUUID, Key: uuid.NewString(), StartedAt: day.Add(10 * time.Hour),
	})
	require.NoError(t, err)
	require.Equal(t, game.UsageRecorded, another)
	require.Equal(t, 2, startsOn(t, db, gameUUID, day))

	// A start of the next day lands on its own counter.
	next := day.AddDate(0, 0, 1)
	_, err = service.RecordGameUsage(ctx, game.UsageEvent{
		GameUUID: gameUUID, Key: uuid.NewString(), StartedAt: next.Add(time.Hour),
	})
	require.NoError(t, err)
	require.Equal(t, 1, startsOn(t, db, gameUUID, next))
}

func TestRecordGameUsageOfAnUnknownGameCountsNothing(t *testing.T) {
	db := testdb.OpenGameDB(t)
	service := New(db)

	outcome, err := service.RecordGameUsage(context.Background(), game.UsageEvent{
		GameUUID: uuid.NewString(), Key: uuid.NewString(), StartedAt: time.Now(),
	})
	require.NoError(t, err)
	require.Equal(t, game.UsageUnknownGame, outcome)
}
