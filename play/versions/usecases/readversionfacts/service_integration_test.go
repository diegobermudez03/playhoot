package readversionfacts

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/play/internal/testdb"
	"github.com/diegobermudez03/playhoot/play/versions"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

const testManifest = `{"schema_version":1,"players":{"min":2,"max":6},"inputs":{},"commands":{},"entrypoints":[]}`

// seedVersion inserts a game with one version in status, with the input
// requirements an executable one has.
func seedVersion(t *testing.T, db *gorm.DB, status string) (string, string) {
	t.Helper()
	gameUUID, versionUUID := uuid.NewString(), uuid.NewString()
	var gameID uint
	require.NoError(t, db.Raw(`INSERT INTO play_games (game_uuid) VALUES (?) RETURNING id`, gameUUID).Scan(&gameID).Error)
	var versionID uint
	require.NoError(t, db.Raw(`
		INSERT INTO play_game_versions (uuid, game_id, status, script_profile, manifest, languages, current_revision)
		VALUES (?, ?, ?, 'sdk-v1', ?, '["es","en"]', 1) RETURNING id
	`, versionUUID, gameID, status, testManifest).Scan(&versionID).Error)
	if status == "EXECUTABLE" {
		require.NoError(t, db.Exec(`
			INSERT INTO play_game_version_input_requirements (game_version_id, uses_keyboard, uses_pointer_hover, uses_pointer_press, devices)
			VALUES (?, false, false, true, 'both')
		`, versionID).Error)
	}
	return gameUUID, versionUUID
}

func TestReadVersionFactsIntegration(t *testing.T) {
	db := testdb.OpenSessionDB(t)
	ctx := context.Background()
	service := New(db)

	t.Run("a_finished_version_answers_the_facts_a_snapshot_copies", func(t *testing.T) {
		gameUUID, versionUUID := seedVersion(t, db, "EXECUTABLE")

		facts, err := service.ReadVersionFacts(ctx, gameUUID, versionUUID)

		require.NoError(t, err)
		require.Equal(t, versions.VersionFacts{
			VersionUUID: versionUUID, Languages: []string{"es", "en"},
			MinPlayers: 2, MaxPlayers: 6, Devices: "both",
		}, facts)
		require.False(t, facts.GradesSupported, "games declare no results yet")
	})

	t.Run("a_version_still_being_edited_is_not_executable", func(t *testing.T) {
		gameUUID, versionUUID := seedVersion(t, db, "DRAFT")

		_, err := service.ReadVersionFacts(ctx, gameUUID, versionUUID)

		require.ErrorIs(t, err, versions.ErrVersionNotExecutable)
	})

	t.Run("a_version_of_another_game_is_not_found", func(t *testing.T) {
		gameUUID, _ := seedVersion(t, db, "EXECUTABLE")
		_, otherVersionUUID := seedVersion(t, db, "EXECUTABLE")

		_, err := service.ReadVersionFacts(ctx, gameUUID, otherVersionUUID)

		require.ErrorIs(t, err, versions.ErrVersionNotFound)
	})

	t.Run("an_unknown_version_is_not_found", func(t *testing.T) {
		gameUUID, _ := seedVersion(t, db, "EXECUTABLE")

		_, err := service.ReadVersionFacts(ctx, gameUUID, uuid.NewString())

		require.ErrorIs(t, err, versions.ErrVersionNotFound)
	})
}
