package chooseversion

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

// seedGame inserts a Game owned by owner with no version chosen.
func seedGame(t *testing.T, db *gorm.DB, owner string) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, 'A game', '', ?)
	`, gameUUID, owner).Error)
	return gameUUID
}

// chosenVersion reads the version a Game's new Sessions use.
func chosenVersion(t *testing.T, db *gorm.DB, gameUUID string) *string {
	t.Helper()
	var found []struct{ ChosenVersionUUID *string }
	require.NoError(t, db.Raw(`SELECT chosen_version_uuid FROM games WHERE uuid = ?`, gameUUID).Scan(&found).Error)
	require.Len(t, found, 1)
	return found[0].ChosenVersionUUID
}

// choices reads the Game's choice history, oldest first.
func choices(t *testing.T, db *gorm.DB, gameUUID string) []struct {
	VersionUUID       *string
	CreatedByUserUUID *string
} {
	t.Helper()
	var rows []struct {
		VersionUUID       *string
		CreatedByUserUUID *string
	}
	require.NoError(t, db.Raw(`
		SELECT c.version_uuid, c.created_by_user_uuid
		FROM game_version_choices c JOIN games g ON g.id = c.game_id
		WHERE g.uuid = ? ORDER BY c.id
	`, gameUUID).Scan(&rows).Error)
	return rows
}

func TestChooseVersionIntegration(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)
	service.now = func() time.Time { return time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC) }

	t.Run("choosing_a_version_records_it_and_its_history", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner)
		first, second := uuid.NewString(), uuid.NewString()

		chosen, err := service.ChooseVersion(ctx, owner, gameUUID, first, "")
		require.NoError(t, err)
		require.Equal(t, game.VersionChosen, chosen.Outcome)
		require.Equal(t, first, chosen.ChosenVersionUUID)
		require.Equal(t, &first, chosenVersion(t, db, gameUUID))

		// The platform's default choice records no user; the owner's own
		// change records them.
		switched, err := service.ChooseVersion(ctx, owner, gameUUID, second, owner)
		require.NoError(t, err)
		require.Equal(t, game.VersionChosen, switched.Outcome)
		require.Equal(t, &second, chosenVersion(t, db, gameUUID))

		history := choices(t, db, gameUUID)
		require.Len(t, history, 2)
		require.Equal(t, &first, history[0].VersionUUID)
		require.Nil(t, history[0].CreatedByUserUUID)
		require.Equal(t, &second, history[1].VersionUUID)
		require.Equal(t, &owner, history[1].CreatedByUserUUID)
	})

	t.Run("returning_to_a_previous_version_is_an_ordinary_choice", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner)
		first, second := uuid.NewString(), uuid.NewString()
		_, err := service.ChooseVersion(ctx, owner, gameUUID, first, owner)
		require.NoError(t, err)
		_, err = service.ChooseVersion(ctx, owner, gameUUID, second, owner)
		require.NoError(t, err)

		back, err := service.ChooseVersion(ctx, owner, gameUUID, first, owner)
		require.NoError(t, err)

		require.Equal(t, game.VersionChosen, back.Outcome)
		require.Equal(t, &first, chosenVersion(t, db, gameUUID))
		require.Len(t, choices(t, db, gameUUID), 3)
	})

	t.Run("choosing_the_version_already_chosen_records_nothing", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner)
		version := uuid.NewString()
		_, err := service.ChooseVersion(ctx, owner, gameUUID, version, owner)
		require.NoError(t, err)

		again, err := service.ChooseVersion(ctx, owner, gameUUID, version, owner)
		require.NoError(t, err)

		require.Equal(t, game.VersionChoiceUnchanged, again.Outcome)
		require.Equal(t, version, again.ChosenVersionUUID)
		require.Len(t, choices(t, db, gameUUID), 1)
	})

	t.Run("clearing_the_choice_makes_the_game_unavailable", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner)
		version := uuid.NewString()
		_, err := service.ChooseVersion(ctx, owner, gameUUID, version, owner)
		require.NoError(t, err)

		cleared, err := service.ClearChosenVersion(ctx, owner, gameUUID, owner)
		require.NoError(t, err)

		require.Equal(t, game.VersionChosen, cleared.Outcome)
		require.Empty(t, cleared.ChosenVersionUUID)
		require.Nil(t, chosenVersion(t, db, gameUUID))
		history := choices(t, db, gameUUID)
		require.Len(t, history, 2)
		require.Nil(t, history[1].VersionUUID)

		// Clearing an already unavailable game records nothing more.
		again, err := service.ClearChosenVersion(ctx, owner, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.VersionChoiceUnchanged, again.Outcome)
		require.Len(t, choices(t, db, gameUUID), 2)
	})

	t.Run("another_persons_game_is_not_found", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner)

		chosen, err := service.ChooseVersion(ctx, uuid.NewString(), gameUUID, uuid.NewString(), owner)

		require.NoError(t, err)
		require.Equal(t, game.VersionChoiceNotFound, chosen.Outcome)
		require.Nil(t, chosenVersion(t, db, gameUUID))
	})

	t.Run("a_deleted_game_is_not_found", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner)
		require.NoError(t, db.Exec(`UPDATE games SET deleted_at = now() WHERE uuid = ?`, gameUUID).Error)

		chosen, err := service.ChooseVersion(ctx, owner, gameUUID, uuid.NewString(), owner)

		require.NoError(t, err)
		require.Equal(t, game.VersionChoiceNotFound, chosen.Outcome)
	})
}
