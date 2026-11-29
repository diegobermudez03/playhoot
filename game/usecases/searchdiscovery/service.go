// Package searchdiscovery is the public catalog: the default sections, the
// filtered search and the address feed the dynamic sitemap section reads.
// Everything it answers comes from an approved snapshot of a game its owner
// currently offers; the working card never reaches it.
package searchdiscovery

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/classification"
	"github.com/diegobermudez03/playhoot/game/internal/storage/catalog"
	internaltaxonomy "github.com/diegobermudez03/playhoot/game/internal/storage/taxonomy"
	"github.com/diegobermudez03/playhoot/logging"
)

// imageStore signs the short-lived links a card's images are read through;
// the browser downloads them directly, the backend never reads the bytes.
type imageStore interface {
	PresignGet(ctx context.Context, key string, expiresAt time.Time) (string, error)
}

// imageLinkTTL is how long a listed card's image link works.
const imageLinkTTL = 15 * time.Minute

// Service answers the catalog.
type Service struct {
	catalog  *catalog.Repo
	taxonomy *internaltaxonomy.Repo
	images   imageStore
	now      func() time.Time
}

// New constructs a Service reading db and signing image links through
// images.
func New(db *gorm.DB, images imageStore) *Service {
	return &Service{catalog: catalog.New(db), taxonomy: internaltaxonomy.New(db), images: images, now: time.Now}
}

// Sections answers the default Discovery view: the most popular games and
// each live category with a sample of its own.
func (s *Service) Sections(ctx context.Context) (game.DiscoverySections, error) {
	defer logging.Step(ctx, "game.discovery_sections").Close()

	sections := game.DiscoverySections{Popular: []game.DiscoveryCard{}, Categories: []game.CategorySection{}}
	popular, _, err := s.page(ctx, catalog.Filter{Limit: game.DiscoveryPopularSize})
	if err != nil {
		return game.DiscoverySections{}, err
	}
	sections.Popular = popular
	categories, err := s.taxonomy.Entries(ctx, s.catalog.GetDB(), internaltaxonomy.KindCategory, false)
	if err != nil {
		return game.DiscoverySections{}, err
	}
	for _, category := range categories {
		id := category.ID
		cards, _, err := s.page(ctx, catalog.Filter{CategoryID: &id, Limit: game.DiscoveryCategorySample})
		if err != nil {
			return game.DiscoverySections{}, err
		}
		// A category nobody has published anything in is left out rather
		// than shown empty.
		if len(cards) == 0 {
			continue
		}
		names := map[string]string{}
		if len(category.Names) > 0 {
			_ = json.Unmarshal(category.Names, &names)
		}
		sections.Categories = append(sections.Categories, game.CategorySection{Slug: category.Slug, Names: names, Cards: cards})
	}
	logging.LogFields(ctx, logging.Field("discovery_popular", len(sections.Popular)), logging.Field("discovery_categories", len(sections.Categories)))
	return sections, nil
}

// SearchDiscovery answers one page of the catalog for query. An unknown
// category or tag matches nothing, which is what the filter asked for.
func (s *Service) SearchDiscovery(ctx context.Context, query game.DiscoveryQuery) (game.DiscoveryPage, error) {
	defer logging.Step(ctx, "game.search_discovery").Close()

	normalized, err := classification.NormalizeQuery(query)
	if err != nil {
		if errors.Is(err, classification.ErrInvalid) {
			return game.DiscoveryPage{Cards: []game.DiscoveryCard{}, Page: 1}, nil
		}
		return game.DiscoveryPage{}, err
	}
	filter := catalog.Filter{
		Text: normalized.Text, Language: normalized.Language, TemplatesOnly: normalized.TemplatesOnly,
		TagsAll: normalized.TagMode == game.TagsAll,
		Limit:   game.DiscoveryPageSize, Offset: (normalized.Page - 1) * game.DiscoveryPageSize,
	}
	db := s.catalog.GetDB()
	if normalized.CategorySlug != "" {
		categories, err := s.taxonomy.IDsBySlug(ctx, db, internaltaxonomy.KindCategory, []string{normalized.CategorySlug})
		if err != nil {
			return game.DiscoveryPage{}, err
		}
		id, known := categories[normalized.CategorySlug]
		if !known {
			return game.DiscoveryPage{Cards: []game.DiscoveryCard{}, Page: normalized.Page}, nil
		}
		filter.CategoryID = &id
	}
	if len(normalized.TagSlugs) > 0 {
		tags, err := s.taxonomy.IDsBySlug(ctx, db, internaltaxonomy.KindTag, normalized.TagSlugs)
		if err != nil {
			return game.DiscoveryPage{}, err
		}
		// Asking for every tag of a set that holds an unknown one can match
		// nothing; asking for any of them keeps the known ones.
		if filter.TagsAll && len(tags) < len(normalized.TagSlugs) {
			return game.DiscoveryPage{Cards: []game.DiscoveryCard{}, Page: normalized.Page}, nil
		}
		for _, slug := range normalized.TagSlugs {
			if id, known := tags[slug]; known {
				filter.TagIDs = append(filter.TagIDs, id)
			}
		}
		if len(filter.TagIDs) == 0 {
			return game.DiscoveryPage{Cards: []game.DiscoveryCard{}, Page: normalized.Page}, nil
		}
	}
	cards, more, err := s.page(ctx, filter)
	if err != nil {
		return game.DiscoveryPage{}, err
	}
	logging.LogFields(ctx, logging.Field("discovery_results", len(cards)))
	return game.DiscoveryPage{Cards: cards, More: more, Page: normalized.Page}, nil
}

// Sitemap answers one page of the offered games' public addresses.
func (s *Service) Sitemap(ctx context.Context, page int) (game.SitemapPage, error) {
	defer logging.Step(ctx, "game.discovery_sitemap").Close()

	if page < 1 {
		page = 1
	}
	found, more, err := s.catalog.OfferedAddresses(ctx, game.DiscoverySitemapPage, (page-1)*game.DiscoverySitemapPage)
	if err != nil {
		return game.SitemapPage{}, err
	}
	answer := game.SitemapPage{Entries: make([]game.SitemapEntry, 0, len(found)), More: more, Page: page}
	for _, entry := range found {
		answer.Entries = append(answer.Entries, game.SitemapEntry{GameUUID: entry.GameUUID, LastModified: entry.LastModified.UTC()})
	}
	// The category addresses are the same on every page; they ride along
	// with the first one so the feed stays one request for a small site.
	if page == 1 {
		categories, err := s.taxonomy.Entries(ctx, s.catalog.GetDB(), internaltaxonomy.KindCategory, false)
		if err != nil {
			return game.SitemapPage{}, err
		}
		for _, category := range categories {
			answer.Entries = append(answer.Entries, game.SitemapEntry{CategorySlug: category.Slug, LastModified: s.now().UTC()})
		}
	}
	return answer, nil
}

// page runs one filter and builds the cards it answers, with their frozen
// tags, their template mark and a signed link to the snapshot's cover.
func (s *Service) page(ctx context.Context, filter catalog.Filter) ([]game.DiscoveryCard, bool, error) {
	found, more, err := s.catalog.Search(ctx, filter)
	if err != nil {
		return nil, false, err
	}
	cards, err := s.Cards(ctx, found)
	if err != nil {
		return nil, false, err
	}
	return cards, more, nil
}

// Cards turns snapshots into answered cards. It is shared with the public
// card read, so both say the same thing about the same game.
func (s *Service) Cards(ctx context.Context, found []catalog.Snapshot) ([]game.DiscoveryCard, error) {
	cards := make([]game.DiscoveryCard, 0, len(found))
	if len(found) == 0 {
		return cards, nil
	}
	publicationIDs := make([]uint, 0, len(found))
	gameUUIDs := make([]string, 0, len(found))
	for _, snapshot := range found {
		publicationIDs = append(publicationIDs, snapshot.PublicationID)
		gameUUIDs = append(gameUUIDs, snapshot.GameUUID)
	}
	tags, err := s.catalog.PublicationTags(ctx, publicationIDs)
	if err != nil {
		return nil, err
	}
	templates, err := s.catalog.TemplateGames(ctx, gameUUIDs)
	if err != nil {
		return nil, err
	}
	expiresAt := s.now().UTC().Add(imageLinkTTL)
	for _, snapshot := range found {
		card := game.DiscoveryCard{
			GameUUID: snapshot.GameUUID, Academic: snapshot.Academic,
			PlayersMin: snapshot.PlayersMin, PlayersMax: snapshot.PlayersMax,
			Devices: snapshot.Devices, GradeSupport: snapshot.GradeSupport,
			Template: templates[snapshot.GameUUID], TagSlugs: tags[snapshot.PublicationID],
			Languages: []string{},
		}
		if card.TagSlugs == nil {
			card.TagSlugs = []string{}
		}
		if snapshot.CategorySlug != nil {
			card.CategorySlug = *snapshot.CategorySlug
		}
		if snapshot.DecidedAt != nil {
			card.ApprovedAt = snapshot.DecidedAt.UTC()
		}
		if len(snapshot.Languages) > 0 {
			_ = json.Unmarshal(snapshot.Languages, &card.Languages)
		}
		var frozen CardSnapshot
		if len(snapshot.Card) > 0 {
			_ = json.Unmarshal(snapshot.Card, &frozen)
		}
		card.Name, card.Description = frozen.Name, frozen.Description
		if frozen.Logo != "" {
			url, err := s.images.PresignGet(ctx, frozen.Logo, expiresAt)
			if err != nil {
				// A card without its cover is better than no card.
				logging.LogError(ctx, err)
			} else {
				card.LogoURL, card.URLExpiresAt = url, expiresAt
			}
		}
		cards = append(cards, card)
	}
	return cards, nil
}

// CardSnapshot is the public card exactly as it was frozen at submission;
// its images are kept by object key.
type CardSnapshot struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Logo        string   `json:"logo"`
	Photos      []string `json:"photos"`
}

// SignPhotos signs the links a snapshot's screenshots are read through.
func (s *Service) SignPhotos(ctx context.Context, keys []string) []string {
	expiresAt := s.now().UTC().Add(imageLinkTTL)
	urls := make([]string, 0, len(keys))
	for _, key := range keys {
		url, err := s.images.PresignGet(ctx, key, expiresAt)
		if err != nil {
			logging.LogError(ctx, err)
			continue
		}
		urls = append(urls, url)
	}
	return urls
}

// FeaturedTemplates answers the administrative selection, in its order:
// only the games still offered and still enabled as templates, so a lapsed
// row simply stops being shown.
func (s *Service) FeaturedTemplates(ctx context.Context) ([]game.DiscoveryCard, error) {
	defer logging.Step(ctx, "game.featured_templates").Close()

	found, err := s.catalog.Featured(ctx, game.MaxFeaturedShown)
	if err != nil {
		return nil, err
	}
	cards, err := s.Cards(ctx, found)
	if err != nil {
		return nil, err
	}
	logging.LogFields(ctx, logging.Field("featured_templates", len(cards)))
	return cards, nil
}

// TemplateCategories answers the live categories that hold at least one
// template, with how many each holds: where looking for a template starts.
func (s *Service) TemplateCategories(ctx context.Context) ([]game.TemplateCategory, error) {
	defer logging.Step(ctx, "game.template_categories").Close()

	counts, err := s.catalog.TemplateCategoryCounts(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uint]int{}
	for _, count := range counts {
		byID[count.CategoryID] = count.Templates
	}
	entries, err := s.taxonomy.Entries(ctx, s.catalog.GetDB(), internaltaxonomy.KindCategory, false)
	if err != nil {
		return nil, err
	}
	categories := make([]game.TemplateCategory, 0, len(entries))
	for _, entry := range entries {
		templates := byID[entry.ID]
		// A category holding no template is left out rather than offered
		// as a place to look.
		if templates == 0 {
			continue
		}
		names := map[string]string{}
		if len(entry.Names) > 0 {
			_ = json.Unmarshal(entry.Names, &names)
		}
		categories = append(categories, game.TemplateCategory{Slug: entry.Slug, Names: names, Templates: templates})
	}
	return categories, nil
}
