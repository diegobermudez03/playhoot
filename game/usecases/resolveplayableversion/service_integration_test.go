package resolveplayableversion

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// seedGame inserts a Game owned by owner, optionally with a chosen version
// and a first publication time.
func seedGame(t *testing.T, db *gorm.DB, owner string, chosenVersion *string, published bool) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid, chosen_version_uuid, published_at)
		VALUES (?, 'A game', '', ?, ?, CASE WHEN ?::boolean THEN now() ELSE NULL END)
	`, gameUUID, owner, chosenVersion, published).Error)
	return gameUUID
}

func TestResolvePlayableVersionIntegration(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)

	t.Run("the_owner_plays_the_version_they_chose", func(t *testing.T) {
		owner, version := uuid.NewString(), uuid.NewString()
		gameUUID := seedGame(t, db, owner, &version, false)

		playable, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)

		require.NoError(t, err)
		require.Equal(t, game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: version}, playable)
	})

	t.Run("anyone_else_plays_it_only_while_the_game_is_public", func(t *testing.T) {
		owner, other, version := uuid.NewString(), uuid.NewString(), uuid.NewString()
		privateGame := seedGame(t, db, owner, &version, false)
		publicGame := seedGame(t, db, owner, &version, true)

		refused, err := service.ResolvePlayableVersion(ctx, privateGame, other)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, refused.Outcome)
		require.Empty(t, refused.VersionUUID)

		allowed, err := service.ResolvePlayableVersion(ctx, publicGame, other)
		require.NoError(t, err)
		require.Equal(t, game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: version}, allowed)
	})

	t.Run("a_game_with_no_version_chosen_is_unavailable_to_everyone", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner, nil, true)

		forOwner, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, forOwner.Outcome)

		forOther, err := service.ResolvePlayableVersion(ctx, gameUUID, uuid.NewString())
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, forOther.Outcome)
	})

	t.Run("a_deleted_or_unknown_game_is_unavailable", func(t *testing.T) {
		owner, version := uuid.NewString(), uuid.NewString()
		gameUUID := seedGame(t, db, owner, &version, true)
		require.NoError(t, db.Exec(`UPDATE games SET deleted_at = now() WHERE uuid = ?`, gameUUID).Error)

		deleted, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, deleted.Outcome)

		unknown, err := service.ResolvePlayableVersion(ctx, uuid.NewString(), owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, unknown.Outcome)
	})
}
