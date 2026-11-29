package checkownership

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

func TestCheckOwnershipIntegration(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)

	seed := func(t *testing.T, owner string, chosen *string) string {
		t.Helper()
		gameUUID := uuid.NewString()
		require.NoError(t, db.Exec(`
			INSERT INTO games (uuid, name, description, owner_uuid, chosen_version_uuid) VALUES (?, 'A game', '', ?, ?)
		`, gameUUID, owner, chosen).Error)
		return gameUUID
	}

	t.Run("the_owner_is_found_with_the_version_new_sessions_use", func(t *testing.T) {
		owner, version := uuid.NewString(), uuid.NewString()
		gameUUID := seed(t, owner, &version)

		owned, err := service.CheckOwnership(ctx, gameUUID, owner)

		require.NoError(t, err)
		require.Equal(t, game.Ownership{Outcome: game.OwnershipFound, ChosenVersionUUID: version}, owned)
	})

	t.Run("an_unavailable_game_is_still_owned", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seed(t, owner, nil)

		owned, err := service.CheckOwnership(ctx, gameUUID, owner)

		require.NoError(t, err)
		require.Equal(t, game.Ownership{Outcome: game.OwnershipFound}, owned)
	})

	t.Run("another_persons_deleted_or_unknown_game_is_not_found", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seed(t, owner, nil)

		someoneElse, err := service.CheckOwnership(ctx, gameUUID, uuid.NewString())
		require.NoError(t, err)
		require.Equal(t, game.OwnershipNotFound, someoneElse.Outcome)

		unknown, err := service.CheckOwnership(ctx, uuid.NewString(), owner)
		require.NoError(t, err)
		require.Equal(t, game.OwnershipNotFound, unknown.Outcome)

		require.NoError(t, db.Exec(`UPDATE games SET deleted_at = now() WHERE uuid = ?`, gameUUID).Error)
		deleted, err := service.CheckOwnership(ctx, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.OwnershipNotFound, deleted.Outcome)
	})
}
