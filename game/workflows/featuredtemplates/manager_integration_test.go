package featuredtemplates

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

func reset(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`
		TRUNCATE game_featured_templates, game_template_grants, game_publications, games RESTART IDENTITY
	`).Error)
}

// seedTemplate inserts a game offering an approved combination and, when
// enabled, a standing grant letting others copy it.
func seedTemplate(t *testing.T, db *gorm.DB, name string, enabled bool) string {
	t.Helper()
	gameUUID := uuid.NewString()
	at := time.Now().UTC()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, ?, '', ?)
	`, gameUUID, name, uuid.NewString()).Error)
	publicationUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO game_publications (uuid, game_id, version_uuid, status, card, submitted_at, decided_at, idempotency_key, created_at)
		VALUES (?, (SELECT id FROM games WHERE uuid = ?), ?, 'APPROVED', '{}', ?, ?, ?, ?)
	`, publicationUUID, gameUUID, uuid.NewString(), at, at, uuid.NewString(), at).Error)
	require.NoError(t, db.Exec(`
		UPDATE games SET offered_publication_id = (SELECT id FROM game_publications WHERE uuid = ?) WHERE uuid = ?
	`, publicationUUID, gameUUID).Error)
	if enabled {
		require.NoError(t, db.Exec(`
			INSERT INTO game_template_grants (game_id, action, permission_text_version, assets_confirmed, created_at)
			VALUES ((SELECT id FROM games WHERE uuid = ?), 'enable', 1, TRUE, ?)
		`, gameUUID, at).Error)
	}
	return gameUUID
}

// disable stops new copies from a game, as its owner would.
func disable(t *testing.T, db *gorm.DB, gameUUID string) {
	t.Helper()
	require.NoError(t, db.Exec(`
		INSERT INTO game_template_grants (game_id, action, assets_confirmed, created_at)
		VALUES ((SELECT id FROM games WHERE uuid = ?), 'disable', FALSE, ?)
	`, gameUUID, time.Now().UTC()).Error)
}

func TestOnlyATemplateCanBeFeatured(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	manager := New(db)
	admin := uuid.NewString()

	notATemplate := seedTemplate(t, db, "Plain", false)
	result, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureAdd, GameUUID: notATemplate, ByUserUUID: admin, Reason: "looks good",
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedNotTemplate, result.Outcome, "featuring never grants a permission its owner did not give")

	result, err = manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureAdd, GameUUID: uuid.NewString(), ByUserUUID: admin, Reason: "looks good",
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedNotFound, result.Outcome)

	result, err = manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureAdd, GameUUID: notATemplate, ByUserUUID: admin,
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedInvalid, result.Outcome, "every change carries its reason")
}

// A grant that lapses hides the row from what is shown, without deleting
// who chose it and why.
func TestALapsedGrantHidesItsFeaturedRow(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	manager := New(db)
	admin := uuid.NewString()
	first := seedTemplate(t, db, "Quiz", true)
	second := seedTemplate(t, db, "Memory", true)

	for _, gameUUID := range []string{first, second} {
		result, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
			Kind: game.FeatureAdd, GameUUID: gameUUID, ByUserUUID: admin, Reason: "starter set",
		})
		require.NoError(t, err)
		require.Equal(t, game.FeaturedChanged, result.Outcome)
	}
	repeated, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureAdd, GameUUID: first, ByUserUUID: admin, Reason: "starter set",
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedUnchanged, repeated.Outcome)

	disable(t, db, second)

	selection, err := manager.ReadFeaturedTemplates(ctx)
	require.NoError(t, err)
	require.Len(t, selection.Current, 2, "the row stays, with who chose it and why")
	require.True(t, selection.Current[0].Live)
	require.False(t, selection.Current[1].Live, "a lapsed grant is simply not shown any more")
	require.Equal(t, "starter set", selection.Current[1].Reason)
}

func TestReorderAndRemove(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	manager := New(db)
	admin := uuid.NewString()
	first := seedTemplate(t, db, "Quiz", true)
	second := seedTemplate(t, db, "Memory", true)
	for _, gameUUID := range []string{first, second} {
		_, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
			Kind: game.FeatureAdd, GameUUID: gameUUID, ByUserUUID: admin, Reason: "starter set",
		})
		require.NoError(t, err)
	}

	partial, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureReorder, GameUUIDs: []string{second}, ByUserUUID: admin, Reason: "order",
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedInvalid, partial.Outcome, "a partial order would leave rows where nobody put them")

	reordered, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureReorder, GameUUIDs: []string{second, first}, ByUserUUID: admin, Reason: "order",
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedChanged, reordered.Outcome)

	selection, err := manager.ReadFeaturedTemplates(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{second, first}, []string{selection.Current[0].GameUUID, selection.Current[1].GameUUID})

	removed, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureRemove, GameUUID: second, ByUserUUID: admin, Reason: "replaced",
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedChanged, removed.Outcome)

	again, err := manager.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeatureRemove, GameUUID: second, ByUserUUID: admin, Reason: "replaced",
	})
	require.NoError(t, err)
	require.Equal(t, game.FeaturedUnchanged, again.Outcome)

	selection, err = manager.ReadFeaturedTemplates(ctx)
	require.NoError(t, err)
	require.Len(t, selection.Current, 1)
	require.Len(t, selection.Removed, 1, "removed rows are the history, not a deletion")
	require.Equal(t, "replaced", selection.Removed[0].Reason)
	require.NotNil(t, selection.Removed[0].RemovedAt)
}
