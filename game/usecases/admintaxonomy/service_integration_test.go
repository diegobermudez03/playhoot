package admintaxonomy

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
	"github.com/diegobermudez03/playhoot/game/usecases/readtaxonomy"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

var names = map[string]string{"es": "Rimas", "en": "Rhymes", "pt": "Rimas"}

// slugs is the slugs of a set of entries, in the order they were answered.
func slugs(entries []game.TaxonomyEntry) []string {
	found := make([]string, 0, len(entries))
	for _, entry := range entries {
		found = append(found, entry.Slug)
	}
	return found
}

func TestTheStarterVocabularyIsSeeded(t *testing.T) {
	db := testdb.OpenGameDB(t)

	taxonomy, err := readtaxonomy.New(db).ReadTaxonomy(context.Background(), false)
	require.NoError(t, err)
	require.Len(t, taxonomy.Categories, 10)
	require.Len(t, taxonomy.Tags, 24)
	require.Equal(t, "trivia-quizzes", taxonomy.Categories[0].Slug, "the categories come in their display order")
	for _, entry := range append(append([]game.TaxonomyEntry{}, taxonomy.Categories...), taxonomy.Tags...) {
		for _, language := range game.TaxonomyLanguages {
			require.NotEmpty(t, entry.Names[language], entry.Slug+" is named in "+language)
		}
	}
}

func TestChangeTaxonomyCreatesRenamesAndReorders(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)
	admin := uuid.NewString()
	slug := "rhymes-" + uuid.NewString()[:8]

	created, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyCreate,
		Slug: slug, Names: names, Reason: "the creators asked for it",
	})
	require.NoError(t, err)
	require.Equal(t, game.TaxonomyChanged, created.Outcome)
	require.Equal(t, "Rhymes", created.Entry.Names["en"])

	again, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyCreate,
		Slug: slug, Names: names, Reason: "again",
	})
	require.NoError(t, err)
	require.Equal(t, game.TaxonomyExists, again.Outcome)

	renamed, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyRename,
		Slug: slug, Names: map[string]string{"es": "Rimas y versos", "en": "Rhymes and verse", "pt": "Rimas e versos"},
		Reason: "clearer",
	})
	require.NoError(t, err)
	require.Equal(t, game.TaxonomyChanged, renamed.Outcome)

	unchanged, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyRename,
		Slug: slug, Names: map[string]string{"es": "Rimas y versos", "en": "Rhymes and verse", "pt": "Rimas e versos"},
		Reason: "clearer",
	})
	require.NoError(t, err)
	require.Equal(t, game.TaxonomyUnchanged, unchanged.Outcome)

	// A tag has no place in the Discovery order; only a category does.
	reordered, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyReorder,
		Slug: slug, Position: 2, Reason: "no",
	})
	require.NoError(t, err)
	require.Equal(t, game.TaxonomyInvalid, reordered.Outcome)
}

func TestRetiringKeepsTheReferencesAndTheHistory(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)
	reads := readtaxonomy.New(db)
	admin := uuid.NewString()
	slug := "retiring-" + uuid.NewString()[:8]

	_, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyCreate,
		Slug: slug, Names: names, Reason: "to retire later",
	})
	require.NoError(t, err)
	// A game already carries it when it is retired.
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, 'A game', '', ?)
	`, gameUUID, uuid.NewString()).Error)
	require.NoError(t, db.Exec(`
		INSERT INTO game_game_tags (game_id, tag_id)
		VALUES ((SELECT id FROM games WHERE uuid = ?), (SELECT id FROM game_tags WHERE slug = ?))
	`, gameUUID, slug).Error)

	retired, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyRetire,
		Slug: slug, Reason: "nobody used it",
	})
	require.NoError(t, err)
	require.Equal(t, game.TaxonomyChanged, retired.Outcome)
	require.NotNil(t, retired.Entry.RetiredAt)

	public, err := reads.ReadTaxonomy(ctx, false)
	require.NoError(t, err)
	require.NotContains(t, slugs(public.Tags), slug, "a retired tag cannot be picked again")

	admins, err := reads.ReadTaxonomy(ctx, true)
	require.NoError(t, err)
	require.Contains(t, slugs(admins.Tags), slug, "the administrator still sees it")

	require.Equal(t, 1, referencesTo(t, db, slug), "the game keeps the tag it was given")

	actions := []game.TaxonomyAction{}
	for _, change := range admins.Changes {
		if change.Slug == slug {
			actions = append(actions, change.Action)
		}
	}
	require.Equal(t, []game.TaxonomyAction{game.TaxonomyRetire, game.TaxonomyCreate}, actions, "newest first")

	// Retiring what is retired changes nothing and records nothing.
	twice, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyRetire,
		Slug: slug, Reason: "again",
	})
	require.NoError(t, err)
	require.Equal(t, game.TaxonomyUnchanged, twice.Outcome)
}

func TestChangeTaxonomyRefusesWhatBreaksAVocabularyRule(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	service := New(db)
	admin := uuid.NewString()

	tests := map[string]game.TaxonomyCommand{
		"no reason":          {Kind: game.TaxonomyTag, Action: game.TaxonomyCreate, Slug: "fine", Names: names},
		"a malformed slug":   {Kind: game.TaxonomyTag, Action: game.TaxonomyCreate, Slug: "Not A Slug", Names: names, Reason: "why"},
		"a missing language": {Kind: game.TaxonomyTag, Action: game.TaxonomyCreate, Slug: "fine", Names: map[string]string{"en": "Only English"}, Reason: "why"},
		"an unknown action":  {Kind: game.TaxonomyTag, Action: "destroy", Slug: "fine", Reason: "why"},
		"an unknown kind":    {Kind: "colour", Action: game.TaxonomyCreate, Slug: "fine", Names: names, Reason: "why"},
	}
	for name, command := range tests {
		t.Run(name, func(t *testing.T) {
			command.AdminUUID = admin
			result, err := service.ChangeTaxonomy(ctx, command)
			require.NoError(t, err)
			require.Equal(t, game.TaxonomyInvalid, result.Outcome)
			require.NotEmpty(t, result.Message)
		})
	}

	t.Run("an entry nobody has", func(t *testing.T) {
		result, err := service.ChangeTaxonomy(ctx, game.TaxonomyCommand{
			AdminUUID: admin, Kind: game.TaxonomyTag, Action: game.TaxonomyRename,
			Slug: "nothing-like-this", Names: names, Reason: "why",
		})
		require.NoError(t, err)
		require.Equal(t, game.TaxonomyNotFound, result.Outcome)
	})
}

func referencesTo(t *testing.T, db *gorm.DB, slug string) int {
	t.Helper()
	var counts []int
	require.NoError(t, db.Raw(`
		SELECT COUNT(*) FROM game_game_tags w JOIN game_tags t ON t.id = w.tag_id WHERE t.slug = ?
	`, slug).Scan(&counts).Error)
	require.Len(t, counts, 1)
	return counts[0]
}
