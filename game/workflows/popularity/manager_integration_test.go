package popularity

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

var today = time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

func seedGame(t *testing.T, db *gorm.DB, score int) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid, popularity_score) VALUES (?, 'A game', '', ?, ?)
	`, gameUUID, uuid.NewString(), score).Error)
	return gameUUID
}

func countStarts(t *testing.T, db *gorm.DB, gameUUID string, daysAgo int, started int) {
	t.Helper()
	require.NoError(t, db.Exec(`
		INSERT INTO game_usage_days (game_id, day, sessions_started)
		VALUES ((SELECT id FROM games WHERE uuid = ?), ?, ?)
	`, gameUUID, today.AddDate(0, 0, -daysAgo), started).Error)
}

func scoreOf(t *testing.T, db *gorm.DB, gameUUID string) int {
	t.Helper()
	var scores []int
	require.NoError(t, db.Raw(`SELECT popularity_score FROM games WHERE uuid = ?`, gameUUID).Scan(&scores).Error)
	require.Len(t, scores, 1)
	return scores[0]
}

func TestUpdatePopularityCountsOnlyTheWindow(t *testing.T) {
	db := testdb.OpenGameDB(t)
	manager := New(db)
	manager.now = func() time.Time { return today.Add(13 * time.Hour) }

	busy := seedGame(t, db, 0)
	countStarts(t, db, busy, 0, 5)
	countStarts(t, db, busy, game.PopularityWindowDays-1, 7)
	// Just outside the window: it stops counting rather than lingering.
	countStarts(t, db, busy, game.PopularityWindowDays, 100)

	quiet := seedGame(t, db, 0)
	countStarts(t, db, quiet, game.PopularityWindowDays+3, 50)

	_, err := manager.UpdatePopularity(context.Background())
	require.NoError(t, err)
	require.Equal(t, 12, scoreOf(t, db, busy))
	require.Equal(t, 0, scoreOf(t, db, quiet))
}

func TestUpdatePopularityClearsAGameThatWentQuiet(t *testing.T) {
	db := testdb.OpenGameDB(t)
	manager := New(db)
	manager.now = func() time.Time { return today }

	// Its usage is all older than the window, so the score it still carries
	// must fall back to zero rather than stay as it was.
	stale := seedGame(t, db, 42)
	countStarts(t, db, stale, game.PopularityWindowDays+1, 42)

	changed, err := manager.UpdatePopularity(context.Background())
	require.NoError(t, err)
	require.GreaterOrEqual(t, changed, int64(1))
	require.Equal(t, 0, scoreOf(t, db, stale))

	// Running it again changes nothing: the score already says the truth.
	changed, err = manager.UpdatePopularity(context.Background())
	require.NoError(t, err)
	require.Zero(t, changed)
}
