package listrecentgames

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/play/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// playedGame inserts a game with one executable version and returns both
// identifiers.
func playedGame(t *testing.T, db *gorm.DB) (gameUUID string, versionID uint) {
	t.Helper()
	gameUUID = uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO play_games (game_uuid) VALUES (?)`, gameUUID).Error)
	var ids []uint
	require.NoError(t, db.Raw(`
		INSERT INTO play_game_versions (uuid, game_id, status, script_profile)
		VALUES (?, (SELECT id FROM play_games WHERE game_uuid = ?), 'EXECUTABLE', 'strict')
		RETURNING id
	`, uuid.NewString(), gameUUID).Scan(&ids).Error)
	require.Len(t, ids, 1)
	return gameUUID, ids[0]
}

// playedBy records a finished Session of versionID with players in it.
func playedBy(t *testing.T, db *gorm.DB, versionID uint, players ...string) {
	t.Helper()
	sessionUUID := uuid.NewString()
	at := time.Now().UTC()
	require.NoError(t, db.Exec(`
		INSERT INTO play_sessions (uuid, game_version_id, created_by_user_uuid, status, lobby_expires_at, expires_at)
		VALUES (?, ?, ?, 'ENDED', ?, ?)
	`, sessionUUID, versionID, players[0], at, at).Error)
	for i, player := range players {
		require.NoError(t, db.Exec(`
			INSERT INTO play_session_participants (session_id, user_uuid, participant_id, display_name)
			VALUES ((SELECT id FROM play_sessions WHERE uuid = ?), ?, ?, 'Someone')
		`, sessionUUID, player, uuid.NewString()[:8]+string(rune('a'+i))).Error)
	}
}

func TestListRecentGamesAnswersEachCallersOwn(t *testing.T) {
	db := testdb.OpenSessionDB(t)
	ctx := context.Background()
	service := New(db)

	firstGame, firstVersion := playedGame(t, db)
	secondGame, secondVersion := playedGame(t, db)
	host := uuid.NewString()
	// A guest is a signed identity like any other and gets its own list.
	guest := uuid.NewString()
	stranger := uuid.NewString()

	playedBy(t, db, firstVersion, host, guest)
	// Played twice: it is still one entry, and the newest Session orders it.
	playedBy(t, db, firstVersion, host)
	playedBy(t, db, secondVersion, host)

	forHost, err := service.ListRecentGames(ctx, host)
	require.NoError(t, err)
	require.Equal(t, []string{secondGame, firstGame}, forHost, "newest first, each game once")

	forGuest, err := service.ListRecentGames(ctx, guest)
	require.NoError(t, err)
	require.Equal(t, []string{firstGame}, forGuest)

	forStranger, err := service.ListRecentGames(ctx, stranger)
	require.NoError(t, err)
	require.Empty(t, forStranger)
}

func TestListRecentGamesAnswersNobodyNothing(t *testing.T) {
	db := testdb.OpenSessionDB(t)

	found, err := New(db).ListRecentGames(context.Background(), "not a uuid")
	require.NoError(t, err)
	require.Empty(t, found)
}
