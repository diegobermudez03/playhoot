// Package discovery is the composed public catalog read (flows
// browse-discovery and view-game-card): Game Management's catalog and
// vocabularies, plus the games the caller recently took part in, which only
// play knows. The two domains never call each other.
package discovery

import (
	"context"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
)

// catalogReader is Game Management's catalog.
type catalogReader interface {
	Sections(ctx context.Context) (game.DiscoverySections, error)
	SearchDiscovery(ctx context.Context, query game.DiscoveryQuery) (game.DiscoveryPage, error)
	Sitemap(ctx context.Context, page int) (game.SitemapPage, error)
}

// cardReader is Game Management's public card.
type cardReader interface {
	ReadPublicCard(ctx context.Context, gameUUID string) (game.PublicCard, error)
}

// taxonomyReader is Game Management's vocabularies.
type taxonomyReader interface {
	ReadTaxonomy(ctx context.Context, forAdmin bool) (game.Taxonomy, error)
}

// recentGamesReader is play's list of the games a person took part in.
type recentGamesReader interface {
	ListRecentGames(ctx context.Context, userUUID string) ([]string, error)
}

// Browse is the default Discovery view. Taxonomy is empty when the
// vocabularies could not be read, and RecentlyPlayed only when a signed
// caller has games to show: it is personal, never invented.
type Browse struct {
	Sections       game.DiscoverySections
	Taxonomy       game.Taxonomy
	TaxonomyFailed bool
	RecentlyPlayed []game.DiscoveryCard
	RecentFailed   bool
}

// Reader composes the catalog reads.
type Reader struct {
	catalog  catalogReader
	cards    cardReader
	taxonomy taxonomyReader
	recent   recentGamesReader
}

// New constructs a Reader over the domains the catalog is composed from.
func New(catalog catalogReader, cards cardReader, taxonomy taxonomyReader, recent recentGamesReader) *Reader {
	return &Reader{catalog: catalog, cards: cards, taxonomy: taxonomy, recent: recent}
}

// Browse answers the catalog's default view. userUUID is empty for a caller
// who is not signed in; a guest counts like anyone else.
func (r *Reader) Browse(ctx context.Context, userUUID string) (Browse, error) {
	defer logging.Step(ctx, "composer.browse_discovery").Close()

	sections, err := r.catalog.Sections(ctx)
	if err != nil {
		// An empty catalog is answered honestly empty; a failure to read it
		// is a failure, since there is nothing else to show.
		return Browse{}, err
	}
	answer := Browse{Sections: sections, RecentlyPlayed: []game.DiscoveryCard{}}
	taxonomy, err := r.taxonomy.ReadTaxonomy(ctx, false)
	if err != nil {
		logging.LogError(ctx, err)
		answer.TaxonomyFailed = true
	} else {
		answer.Taxonomy = taxonomy
	}
	if userUUID == "" {
		return answer, nil
	}
	recent, err := r.recent.ListRecentGames(ctx, userUUID)
	if err != nil {
		logging.LogError(ctx, err)
		answer.RecentFailed = true
		return answer, nil
	}
	answer.RecentlyPlayed, err = r.recentCards(ctx, recent)
	if err != nil {
		logging.LogError(ctx, err)
		answer.RecentFailed = true
	}
	return answer, nil
}

// recentCards reads the public card of each recently played game and drops
// the ones that may no longer be shown, so the section never leaks a game
// that was withdrawn, blocked or deleted since it was played.
func (r *Reader) recentCards(ctx context.Context, gameUUIDs []string) ([]game.DiscoveryCard, error) {
	cards := make([]game.DiscoveryCard, 0, len(gameUUIDs))
	for _, gameUUID := range gameUUIDs {
		card, err := r.cards.ReadPublicCard(ctx, gameUUID)
		if err != nil {
			return nil, err
		}
		if card.Outcome == game.PublicCardFound {
			cards = append(cards, card.Card)
		}
	}
	return cards, nil
}

// Search answers one page of the filtered catalog.
func (r *Reader) Search(ctx context.Context, query game.DiscoveryQuery) (game.DiscoveryPage, error) {
	defer logging.Step(ctx, "composer.search_discovery").Close()
	return r.catalog.SearchDiscovery(ctx, query)
}

// Taxonomy answers the live categories and tags.
func (r *Reader) Taxonomy(ctx context.Context) (game.Taxonomy, error) {
	defer logging.Step(ctx, "composer.read_taxonomy").Close()
	return r.taxonomy.ReadTaxonomy(ctx, false)
}

// Card answers one offered game's public card.
func (r *Reader) Card(ctx context.Context, gameUUID string) (game.PublicCard, error) {
	defer logging.Step(ctx, "composer.view_game_card").Close()
	return r.cards.ReadPublicCard(ctx, gameUUID)
}

// Sitemap answers one page of the public addresses.
func (r *Reader) Sitemap(ctx context.Context, page int) (game.SitemapPage, error) {
	defer logging.Step(ctx, "composer.discovery_sitemap").Close()
	return r.catalog.Sitemap(ctx, page)
}
