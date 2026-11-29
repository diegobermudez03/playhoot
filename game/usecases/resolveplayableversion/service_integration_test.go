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

// seedGame inserts a Game owned by owner, optionally with a chosen version.
func seedGame(t *testing.T, db *gorm.DB, owner string, chosenVersion *string) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid, chosen_version_uuid)
		VALUES (?, 'A game', '', ?, ?)
	`, gameUUID, owner, chosenVersion).Error)
	return gameUUID
}

// offerVersion gives the Game an approved combination of version and makes
// it the one Discovery shows.
func offerVersion(t *testing.T, db *gorm.DB, gameUUID string, version string) {
	t.Helper()
	publicationUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO game_publications (uuid, game_id, version_uuid, status, card, submitted_at, decided_at, idempotency_key, created_at)
		SELECT ?, id, ?, 'APPROVED', '{}'::jsonb, now(), now(), ?, now() FROM games WHERE uuid = ?
	`, publicationUUID, version, uuid.NewString(), gameUUID).Error)
	require.NoError(t, db.Exec(`
		UPDATE games SET offered_publication_id = (SELECT id FROM game_publications WHERE uuid = ?), published_at = now()
		WHERE uuid = ?
	`, publicationUUID, gameUUID).Error)
}

func TestResolvePlayableVersionIntegration(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)

	t.Run("the_owner_plays_the_version_they_chose", func(t *testing.T) {
		owner, version := uuid.NewString(), uuid.NewString()
		gameUUID := seedGame(t, db, owner, &version)

		playable, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)

		require.NoError(t, err)
		require.Equal(t, game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: version}, playable)
	})

	t.Run("anyone_else_plays_the_offered_approved_version", func(t *testing.T) {
		owner, other := uuid.NewString(), uuid.NewString()
		chosen, approved := uuid.NewString(), uuid.NewString()
		privateGame := seedGame(t, db, owner, &chosen)
		publicGame := seedGame(t, db, owner, &chosen)
		offerVersion(t, db, publicGame, approved)

		refused, err := service.ResolvePlayableVersion(ctx, privateGame, other)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, refused.Outcome)
		require.Empty(t, refused.VersionUUID)

		// The owner is working on a newer version; everyone else keeps
		// playing exactly what was reviewed.
		allowed, err := service.ResolvePlayableVersion(ctx, publicGame, other)
		require.NoError(t, err)
		require.Equal(t, game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: approved}, allowed)

		forOwner, err := service.ResolvePlayableVersion(ctx, publicGame, owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: chosen}, forOwner)
	})

	t.Run("a_withdrawn_game_is_private_again", func(t *testing.T) {
		owner, other := uuid.NewString(), uuid.NewString()
		chosen, approved := uuid.NewString(), uuid.NewString()
		gameUUID := seedGame(t, db, owner, &chosen)
		offerVersion(t, db, gameUUID, approved)
		require.NoError(t, db.Exec(`UPDATE games SET discovery_withdrawn_at = now() WHERE uuid = ?`, gameUUID).Error)

		forOther, err := service.ResolvePlayableVersion(ctx, gameUUID, other)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, forOther.Outcome)

		forOwner, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableFound, forOwner.Outcome)
	})

	t.Run("a_block_refuses_the_owner_too", func(t *testing.T) {
		owner, other := uuid.NewString(), uuid.NewString()
		chosen, approved := uuid.NewString(), uuid.NewString()
		gameUUID := seedGame(t, db, owner, &chosen)
		offerVersion(t, db, gameUUID, approved)
		require.NoError(t, db.Exec(`
			UPDATE games SET blocked_at = now(), blocked_reason_code = 'unsafe_content' WHERE uuid = ?
		`, gameUUID).Error)

		forOwner, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, forOwner.Outcome)

		forOther, err := service.ResolvePlayableVersion(ctx, gameUUID, other)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, forOther.Outcome)
	})

	t.Run("a_game_with_no_version_chosen_is_unavailable_to_its_owner", func(t *testing.T) {
		owner := uuid.NewString()
		gameUUID := seedGame(t, db, owner, nil)

		forOwner, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, forOwner.Outcome)

		forOther, err := service.ResolvePlayableVersion(ctx, gameUUID, uuid.NewString())
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, forOther.Outcome)
	})

	t.Run("a_deleted_or_unknown_game_is_unavailable", func(t *testing.T) {
		owner, version := uuid.NewString(), uuid.NewString()
		gameUUID := seedGame(t, db, owner, &version)
		require.NoError(t, db.Exec(`UPDATE games SET deleted_at = now() WHERE uuid = ?`, gameUUID).Error)

		deleted, err := service.ResolvePlayableVersion(ctx, gameUUID, owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, deleted.Outcome)

		unknown, err := service.ResolvePlayableVersion(ctx, uuid.NewString(), owner)
		require.NoError(t, err)
		require.Equal(t, game.PlayableUnavailable, unknown.Outcome)
	})
}
