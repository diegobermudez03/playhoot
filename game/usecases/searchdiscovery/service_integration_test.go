package searchdiscovery

import (
	"context"
	"encoding/json"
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

// noImages signs nothing: the catalog tests are about what is listed, and
// a card without its cover is still a card.
type noImages struct{}

func (noImages) PresignGet(context.Context, string, time.Time) (string, error) {
	return "", nil
}

// reset empties what the catalog reads, so each test sees only its own
// games: the package shares one database.
func reset(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`
		TRUNCATE game_publication_tags, game_publications, game_game_tags, game_usage_days, games RESTART IDENTITY
	`).Error)
}

// published is one game as the tests set it up: its approved snapshot and
// everything that decides whether Discovery may show it.
type published struct {
	name       string
	category   string
	tags       []string
	languages  []string
	popularity int
	// withdrawn, blocked and deleted each take the game out of Discovery;
	// offered false leaves it with an approved combination nobody offers.
	withdrawn bool
	blocked   bool
	deleted   bool
	offered   bool
	// approvedAt orders games of equal popularity.
	approvedAt time.Time
}

// seed inserts a game with one approved combination and points the game at
// it unless the case says otherwise.
func seed(t *testing.T, db *gorm.DB, spec published) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid, popularity_score)
		VALUES (?, ?, '', ?, ?)
	`, gameUUID, spec.name, uuid.NewString(), spec.popularity).Error)

	card, err := json.Marshal(CardSnapshot{Name: spec.name, Description: "About " + spec.name, Photos: []string{}})
	require.NoError(t, err)
	languages, err := json.Marshal(spec.languages)
	require.NoError(t, err)
	publicationUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO game_publications (uuid, game_id, version_uuid, status, card, category_id, languages,
			players_min, players_max, devices, submitted_at, decided_at, idempotency_key, created_at)
		VALUES (?, (SELECT id FROM games WHERE uuid = ?), ?, 'APPROVED', ?,
			(SELECT id FROM game_categories WHERE slug = ?), ?, 1, 8, 'both', ?, ?, ?, ?)
	`, publicationUUID, gameUUID, uuid.NewString(), card, spec.category, languages,
		spec.approvedAt, spec.approvedAt, uuid.NewString(), spec.approvedAt).Error)

	for _, slug := range spec.tags {
		require.NoError(t, db.Exec(`
			INSERT INTO game_publication_tags (publication_id, tag_id)
			VALUES ((SELECT id FROM game_publications WHERE uuid = ?), (SELECT id FROM game_tags WHERE slug = ?))
		`, publicationUUID, slug).Error)
	}
	if spec.offered {
		require.NoError(t, db.Exec(`
			UPDATE games SET offered_publication_id = (SELECT id FROM game_publications WHERE uuid = ?)
			WHERE uuid = ?
		`, publicationUUID, gameUUID).Error)
	}
	if spec.withdrawn {
		require.NoError(t, db.Exec(`UPDATE games SET discovery_withdrawn_at = ? WHERE uuid = ?`, spec.approvedAt, gameUUID).Error)
	}
	if spec.blocked {
		require.NoError(t, db.Exec(`UPDATE games SET blocked_at = ? WHERE uuid = ?`, spec.approvedAt, gameUUID).Error)
	}
	if spec.deleted {
		require.NoError(t, db.Exec(`UPDATE games SET deleted_at = ? WHERE uuid = ?`, spec.approvedAt, gameUUID).Error)
	}
	return gameUUID
}

// names is the game names one page answers, in the order it answered them.
func names(page []game.DiscoveryCard) []string {
	found := make([]string, 0, len(page))
	for _, card := range page {
		found = append(found, card.Name)
	}
	return found
}

func TestSearchDiscoveryShowsOnlyOfferedApprovedGames(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, noImages{})
	at := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	shown := seed(t, db, published{name: "Shown", category: "memory", languages: []string{"es"}, offered: true, approvedAt: at})
	seed(t, db, published{name: "Withdrawn", category: "memory", languages: []string{"es"}, offered: true, withdrawn: true, approvedAt: at})
	seed(t, db, published{name: "Blocked", category: "memory", languages: []string{"es"}, offered: true, blocked: true, approvedAt: at})
	seed(t, db, published{name: "Deleted", category: "memory", languages: []string{"es"}, offered: true, deleted: true, approvedAt: at})
	// Approved but never offered: the owner's working card alone is not a
	// reason for Discovery to show anything.
	seed(t, db, published{name: "Never offered", category: "memory", languages: []string{"es"}, approvedAt: at})

	page, err := service.SearchDiscovery(ctx, game.DiscoveryQuery{})
	require.NoError(t, err)
	require.Equal(t, []string{"Shown"}, names(page.Cards))
	require.Equal(t, shown, page.Cards[0].GameUUID)
	require.False(t, page.More)
}

func TestSearchDiscoveryFilters(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, noImages{})
	at := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	seed(t, db, published{name: "Memory match", category: "memory", tags: []string{"kids", "quick"}, languages: []string{"es", "en"}, offered: true, approvedAt: at})
	seed(t, db, published{name: "Maths drill", category: "math", tags: []string{"kids"}, languages: []string{"pt"}, offered: true, approvedAt: at})

	tests := map[string]struct {
		query    game.DiscoveryQuery
		expected []string
	}{
		"by text": {game.DiscoveryQuery{Text: "drill"}, []string{"Maths drill"}},
		"by category": {game.DiscoveryQuery{CategorySlug: "math"}, []string{"Maths drill"}},
		"by an unknown category": {game.DiscoveryQuery{CategorySlug: "nothing-like-this"}, []string{}},
		"by language": {game.DiscoveryQuery{Language: "en"}, []string{"Memory match"}},
		"by any tag": {game.DiscoveryQuery{TagSlugs: []string{"kids"}, TagMode: game.TagsAny}, []string{"Memory match", "Maths drill"}},
		"by all tags": {game.DiscoveryQuery{TagSlugs: []string{"kids", "quick"}, TagMode: game.TagsAll}, []string{"Memory match"}},
		// Nothing is a template yet, so the filter honestly answers none.
		"templates only": {game.DiscoveryQuery{TemplatesOnly: true}, []string{}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			page, err := service.SearchDiscovery(ctx, test.query)
			require.NoError(t, err)
			require.ElementsMatch(t, test.expected, names(page.Cards))
		})
	}
}

func TestSearchDiscoveryOrdersByPopularityThenRecency(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, noImages{})
	old := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	recent := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	seed(t, db, published{name: "Quiet old", category: "memory", languages: []string{"es"}, offered: true, approvedAt: old})
	seed(t, db, published{name: "Quiet recent", category: "memory", languages: []string{"es"}, offered: true, approvedAt: recent})
	seed(t, db, published{name: "Busy", category: "memory", languages: []string{"es"}, popularity: 40, offered: true, approvedAt: old})

	page, err := service.SearchDiscovery(ctx, game.DiscoveryQuery{})
	require.NoError(t, err)
	require.Equal(t, []string{"Busy", "Quiet recent", "Quiet old"}, names(page.Cards))
}

func TestSectionsLeaveOutEmptyCategories(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, noImages{})
	at := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	seed(t, db, published{name: "Only one", category: "memory", languages: []string{"es"}, offered: true, approvedAt: at})

	sections, err := service.Sections(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"Only one"}, names(sections.Popular))
	require.Len(t, sections.Categories, 1)
	require.Equal(t, "memory", sections.Categories[0].Slug)
	require.Equal(t, "Memoria", sections.Categories[0].Names["es"])
}

func TestSitemapListsOfferedGamesAndCategories(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, noImages{})
	at := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	offered := seed(t, db, published{name: "Listed", category: "memory", languages: []string{"es"}, offered: true, approvedAt: at})
	seed(t, db, published{name: "Hidden", category: "memory", languages: []string{"es"}, offered: true, blocked: true, approvedAt: at})

	page, err := service.Sitemap(ctx, 1)
	require.NoError(t, err)
	games, categories := 0, 0
	for _, entry := range page.Entries {
		if entry.GameUUID != "" {
			games++
			require.Equal(t, offered, entry.GameUUID)
		} else {
			categories++
		}
	}
	require.Equal(t, 1, games)
	require.Equal(t, 10, categories, "the ten seeded categories are crawlable")
	require.False(t, page.More)
}
