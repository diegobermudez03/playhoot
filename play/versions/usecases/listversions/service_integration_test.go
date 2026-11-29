package listversions

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/play/internal/testdb"
	"github.com/diegobermudez03/playhoot/play/versions"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// seedGame inserts a game of play's and returns its uuid and row id.
func seedGame(t *testing.T, db *gorm.DB) (string, uint) {
	t.Helper()
	gameUUID := uuid.NewString()
	var id uint
	require.NoError(t, db.Raw(`INSERT INTO play_games (game_uuid) VALUES (?) RETURNING id`, gameUUID).Scan(&id).Error)
	return gameUUID, id
}

// seedVersion inserts one version of gameID and returns its uuid.
func seedVersion(t *testing.T, db *gorm.DB, gameID uint, status string, revision int64, executableAt *time.Time) string {
	t.Helper()
	versionUUID := uuid.NewString()
	languages := any(nil)
	if status == "EXECUTABLE" {
		languages = `["es","en"]`
	}
	require.NoError(t, db.Exec(`
		INSERT INTO play_game_versions (uuid, game_id, status, script_profile, current_revision, languages, executable_at)
		VALUES (?, ?, ?, 'sdk-v1', ?, ?, ?)
	`, versionUUID, gameID, status, revision, languages, executableAt).Error)
	return versionUUID
}

func TestListVersionsIntegration(t *testing.T) {
	db := testdb.OpenSessionDB(t)
	ctx := context.Background()
	service := New(db)

	t.Run("the_history_is_newest_first_with_each_version_condition", func(t *testing.T) {
		gameUUID, gameID := seedGame(t, db)
		frozenAt := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
		finished := seedVersion(t, db, gameID, "EXECUTABLE", 3, &frozenAt)
		editing := seedVersion(t, db, gameID, "DRAFT", 2, nil)

		listed, err := service.ListVersions(ctx, gameUUID)

		require.NoError(t, err)
		require.Len(t, listed, 2)
		require.Equal(t, editing, listed[0].UUID)
		require.Equal(t, versions.VersionDraft, listed[0].Status)
		require.Equal(t, int64(2), listed[0].Revision)
		require.True(t, listed[0].ExecutableAt.IsZero())
		require.Empty(t, listed[0].Languages)
		require.Equal(t, finished, listed[1].UUID)
		require.Equal(t, versions.VersionExecutable, listed[1].Status)
		require.Equal(t, int64(3), listed[1].Revision)
		require.Equal(t, frozenAt, listed[1].ExecutableAt)
		require.Equal(t, []string{"es", "en"}, listed[1].Languages)
	})

	t.Run("a_game_play_does_not_know_has_no_versions", func(t *testing.T) {
		listed, err := service.ListVersions(ctx, uuid.NewString())

		require.NoError(t, err)
		require.Empty(t, listed)
	})

	t.Run("another_games_versions_are_not_listed", func(t *testing.T) {
		gameUUID, gameID := seedGame(t, db)
		seedVersion(t, db, gameID, "DRAFT", 1, nil)
		_, otherID := seedGame(t, db)
		seedVersion(t, db, otherID, "DRAFT", 1, nil)

		listed, err := service.ListVersions(ctx, gameUUID)

		require.NoError(t, err)
		require.Len(t, listed, 1)
	})
}
