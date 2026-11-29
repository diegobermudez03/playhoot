// Package discovery is the route group of the public catalog and of the
// administrative vocabularies and featured-template selection behind it.
// Every public endpoint here answers a caller with no identity at all; a
// signed one is recognized so their recently played games can be shown.
package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/diegobermudez03/playhoot/api/internal/auth"
	"github.com/diegobermudez03/playhoot/api/internal/httpx"
	"github.com/diegobermudez03/playhoot/api/internal/routing"
	composerdiscovery "github.com/diegobermudez03/playhoot/composer/discovery"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/identity"
	"github.com/diegobermudez03/playhoot/logging"
)

//go:generate mockgen -package=discovery -destination=handler_mock_test.go . catalogReader,taxonomyReader,taxonomyChanger,featuredTemplates

// authorizer resolves the caller of a request.
type authorizer interface {
	Authorize(ctx context.Context, token string, operation identity.Operation) (identity.User, identity.AccessDecision, error)
}

// catalogReader is the composed public catalog.
type catalogReader interface {
	Browse(ctx context.Context, userUUID string) (composerdiscovery.Browse, error)
	Search(ctx context.Context, query game.DiscoveryQuery) (game.DiscoveryPage, error)
	Taxonomy(ctx context.Context) (game.Taxonomy, error)
	Card(ctx context.Context, gameUUID string) (game.PublicCard, error)
	Sitemap(ctx context.Context, page int) (game.SitemapPage, error)
}

// taxonomyReader reads the vocabularies; the administrative read adds the
// retired entries and the change history.
type taxonomyReader interface {
	ReadTaxonomy(ctx context.Context, forAdmin bool) (game.Taxonomy, error)
}

// taxonomyChanger applies one administrative change to them.
type taxonomyChanger interface {
	ChangeTaxonomy(ctx context.Context, command game.TaxonomyCommand) (game.TaxonomyResult, error)
}

// maxBodyBytes bounds an administrative change; the public endpoints take
// no body at all.
const maxBodyBytes = 8 << 10

// publicCacheSeconds is how long a shared cache may keep a public answer.
// The catalog changes only when a review decides something, so a short
// window costs nothing and absorbs the crawler traffic the public pages
// bring.
const publicCacheSeconds = 60

// Handler exposes the Discovery endpoints.
type Handler struct {
	authorizer authorizer
	catalog    catalogReader
	taxonomy   taxonomyReader
	changes    taxonomyChanger
	featured   featuredTemplates
}

// NewHandler constructs a Handler.
func NewHandler(authorizer authorizer, catalog catalogReader, taxonomy taxonomyReader, changes taxonomyChanger, featured featuredTemplates) *Handler {
	return &Handler{authorizer: authorizer, catalog: catalog, taxonomy: taxonomy, changes: changes, featured: featured}
}

// RESTRoutes returns this group's endpoints.
func (h *Handler) RESTRoutes() []routing.Route {
	// A caller with no token is nobody here; one that sends a token must
	// send a valid one, so a client renews it instead of quietly losing
	// its recently played games.
	public := auth.Optional(h.authorizer, identity.OperationBrowseDiscovery)
	admin := auth.Require(h.authorizer, identity.OperationManageTaxonomy)
	featuring := auth.Require(h.authorizer, identity.OperationManageFeaturedTemplates)
	return []routing.Route{
		{Pattern: "GET /v1/discovery", Handler: h.handleBrowse, Authorization: public},
		{Pattern: "GET /v1/discovery/search", Handler: h.handleSearch, Authorization: public},
		{Pattern: "GET /v1/discovery/taxonomy", Handler: h.handleTaxonomy, Authorization: public},
		{Pattern: "GET /v1/discovery/games/{gameUUID}", Handler: h.handleCard, Authorization: public},
		{Pattern: "GET /v1/discovery/sitemap", Handler: h.handleSitemap, Authorization: public},
		{Pattern: "GET /admin/v1/taxonomy", Handler: h.handleAdminTaxonomy, Authorization: admin},
		{Pattern: "POST /admin/v1/taxonomy", Handler: h.handleChangeTaxonomy, Authorization: admin},
		{Pattern: "GET /admin/v1/featured-templates", Handler: h.handleFeaturedTemplates, Authorization: featuring},
		{Pattern: "POST /admin/v1/featured-templates", Handler: h.handleChangeFeaturedTemplates, Authorization: featuring},
	}
}

// WebSocketRoutes returns no endpoints: this group has no live ones.
func (h *Handler) WebSocketRoutes() []routing.Route { return nil }

type cardResponse struct {
	GameUUID     string     `json:"game_uuid"`
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	LogoURL      string     `json:"logo_url,omitempty"`
	URLExpiresAt *time.Time `json:"url_expires_at,omitempty"`
	Category     string     `json:"category,omitempty"`
	Tags         []string   `json:"tags"`
	Academic     bool       `json:"academic"`
	Languages    []string   `json:"languages"`
	PlayersMin   int        `json:"players_min"`
	PlayersMax   int        `json:"players_max"`
	Devices      string     `json:"devices,omitempty"`
	GradeSupport bool       `json:"grade_support"`
	Template     bool       `json:"template"`
	ApprovedAt   *time.Time `json:"approved_at,omitempty"`
}

type entryResponse struct {
	Slug      string            `json:"slug"`
	Names     map[string]string `json:"names"`
	Position  int               `json:"position,omitempty"`
	RetiredAt *time.Time        `json:"retired_at,omitempty"`
}

type taxonomyResponse struct {
	Categories []entryResponse `json:"categories"`
	Tags       []entryResponse `json:"tags"`
	Changes    []changeJSON    `json:"changes,omitempty"`
}

type changeJSON struct {
	Kind      string         `json:"kind"`
	Slug      string         `json:"slug"`
	Action    string         `json:"action"`
	Detail    map[string]any `json:"detail,omitempty"`
	AdminUUID string         `json:"admin_uuid,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

type sectionResponse struct {
	Slug  string            `json:"slug"`
	Names map[string]string `json:"names"`
	Games []cardResponse    `json:"games"`
}

type browseResponse struct {
	Popular        []cardResponse    `json:"popular"`
	Categories     []sectionResponse `json:"categories"`
	Taxonomy       *taxonomyResponse `json:"taxonomy,omitempty"`
	RecentlyPlayed []cardResponse    `json:"recently_played"`
	// Partial names the sections that could not be read, so the page says
	// so instead of pretending they are empty.
	Partial []string `json:"partial,omitempty"`
}

func (h *Handler) handleBrowse(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userUUID := ""
	if caller, signed := auth.Caller(ctx); signed {
		userUUID = caller.UUID
	}
	browse, err := h.catalog.Browse(ctx, userUUID)
	if failed(w, r, err, "reading the catalog failed") {
		return
	}
	response := browseResponse{
		Popular: cards(browse.Sections.Popular), Categories: []sectionResponse{},
		RecentlyPlayed: cards(browse.RecentlyPlayed),
	}
	for _, section := range browse.Sections.Categories {
		response.Categories = append(response.Categories, sectionResponse{Slug: section.Slug, Names: section.Names, Games: cards(section.Cards)})
	}
	if !browse.TaxonomyFailed {
		taxonomy := taxonomyJSON(browse.Taxonomy, false)
		response.Taxonomy = &taxonomy
	} else {
		response.Partial = append(response.Partial, "taxonomy")
	}
	if browse.RecentFailed {
		response.Partial = append(response.Partial, "recently_played")
	}
	// A signed caller's answer carries their own games, so it is theirs
	// alone; only the anonymous one may be kept by a shared cache.
	if userUUID == "" {
		publicCache(w)
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

type searchResponse struct {
	Games []cardResponse `json:"games"`
	Page  int            `json:"page"`
	More  bool           `json:"more"`
}

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	asked := game.DiscoveryQuery{
		Text: query.Get("q"), CategorySlug: query.Get("category"),
		TagSlugs: slugs(query.Get("tags")), TagMode: game.TagMode(query.Get("tag_mode")),
		Language: query.Get("language"), TemplatesOnly: query.Get("templates") == "1", Page: page,
	}
	found, err := h.catalog.Search(r.Context(), asked)
	if failed(w, r, err, "searching the catalog failed") {
		return
	}
	publicCache(w)
	httpx.WriteJSON(w, http.StatusOK, searchResponse{Games: cards(found.Cards), Page: found.Page, More: found.More})
}

func (h *Handler) handleTaxonomy(w http.ResponseWriter, r *http.Request) {
	taxonomy, err := h.catalog.Taxonomy(r.Context())
	if failed(w, r, err, "reading the categories and tags failed") {
		return
	}
	publicCache(w)
	httpx.WriteJSON(w, http.StatusOK, taxonomyJSON(taxonomy, false))
}

type publicCardResponse struct {
	Game       cardResponse    `json:"game"`
	Photos     []string        `json:"photos"`
	Statistics *statisticsJSON `json:"statistics,omitempty"`
	Credits    []creditJSON    `json:"credits"`
}

type statisticsJSON struct {
	SessionsStarted int `json:"sessions_started"`
	WindowDays      int `json:"window_days"`
}

type creditJSON struct {
	GameUUID string `json:"game_uuid"`
	Name     string `json:"name"`
}

func (h *Handler) handleCard(w http.ResponseWriter, r *http.Request) {
	read, err := h.catalog.Card(r.Context(), r.PathValue("gameUUID"))
	if failed(w, r, err, "reading the public card failed") {
		return
	}
	if read.Outcome != game.PublicCardFound {
		// Withdrawn, blocked, deleted and never approved answer the same:
		// the catalog never says which of those a game is.
		httpx.WriteCodedError(w, http.StatusNotFound, "not_available", "this game is not available")
		return
	}
	response := publicCardResponse{Game: card(read.Card), Photos: read.PhotoURLs, Credits: []creditJSON{}}
	if response.Photos == nil {
		response.Photos = []string{}
	}
	if read.Statistics != nil {
		response.Statistics = &statisticsJSON{SessionsStarted: read.Statistics.SessionsStarted, WindowDays: read.Statistics.WindowDays}
	}
	for _, credit := range read.Credits {
		response.Credits = append(response.Credits, creditJSON{GameUUID: credit.SourceGameUUID, Name: credit.SourceName})
	}
	publicCache(w)
	httpx.WriteJSON(w, http.StatusOK, response)
}

type sitemapEntryJSON struct {
	GameUUID     string    `json:"game_uuid,omitempty"`
	Category     string    `json:"category,omitempty"`
	LastModified time.Time `json:"last_modified"`
}

type sitemapResponse struct {
	Entries []sitemapEntryJSON `json:"entries"`
	Page    int                `json:"page"`
	More    bool               `json:"more"`
}

func (h *Handler) handleSitemap(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	found, err := h.catalog.Sitemap(r.Context(), page)
	if failed(w, r, err, "reading the sitemap feed failed") {
		return
	}
	response := sitemapResponse{Entries: make([]sitemapEntryJSON, 0, len(found.Entries)), Page: found.Page, More: found.More}
	for _, entry := range found.Entries {
		response.Entries = append(response.Entries, sitemapEntryJSON{GameUUID: entry.GameUUID, Category: entry.CategorySlug, LastModified: entry.LastModified})
	}
	publicCache(w)
	httpx.WriteJSON(w, http.StatusOK, response)
}

func (h *Handler) handleAdminTaxonomy(w http.ResponseWriter, r *http.Request) {
	taxonomy, err := h.taxonomy.ReadTaxonomy(r.Context(), true)
	if failed(w, r, err, "reading the categories and tags failed") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, taxonomyJSON(taxonomy, true))
}

type changeRequest struct {
	Kind     string            `json:"kind"`
	Action   string            `json:"action"`
	Slug     string            `json:"slug"`
	Names    map[string]string `json:"names"`
	Position int               `json:"position"`
	Reason   string            `json:"reason"`
}

type changeResponse struct {
	Outcome string         `json:"outcome"`
	Message string         `json:"message,omitempty"`
	Entry   *entryResponse `json:"entry,omitempty"`
}

func (h *Handler) handleChangeTaxonomy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	caller, signed := auth.Caller(ctx)
	if !signed {
		httpx.WriteError(w, http.StatusInternalServerError, "changing the categories and tags failed")
		return
	}
	var req changeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	result, err := h.changes.ChangeTaxonomy(ctx, game.TaxonomyCommand{
		AdminUUID: caller.UUID, Kind: game.TaxonomyKind(req.Kind), Action: game.TaxonomyAction(req.Action),
		Slug: req.Slug, Names: req.Names, Position: req.Position, Reason: req.Reason,
	})
	if failed(w, r, err, "changing the categories and tags failed") {
		return
	}
	response := changeResponse{Outcome: string(result.Outcome), Message: result.Message}
	if result.Entry != nil {
		entry := entryJSON(*result.Entry)
		response.Entry = &entry
	}
	switch result.Outcome {
	case game.TaxonomyNotFound:
		httpx.WriteCodedError(w, http.StatusNotFound, string(result.Outcome), "no such category or tag")
	case game.TaxonomyExists:
		httpx.WriteCodedError(w, http.StatusConflict, string(result.Outcome), "that slug is already taken")
	case game.TaxonomyInvalid:
		httpx.WriteCodedError(w, http.StatusBadRequest, string(result.Outcome), result.Message)
	default:
		httpx.WriteJSON(w, http.StatusOK, response)
	}
}

func taxonomyJSON(taxonomy game.Taxonomy, withHistory bool) taxonomyResponse {
	response := taxonomyResponse{Categories: entries(taxonomy.Categories), Tags: entries(taxonomy.Tags)}
	if !withHistory {
		return response
	}
	response.Changes = make([]changeJSON, 0, len(taxonomy.Changes))
	for _, change := range taxonomy.Changes {
		response.Changes = append(response.Changes, changeJSON{
			Kind: string(change.Kind), Slug: change.Slug, Action: string(change.Action), Detail: change.Detail,
			AdminUUID: change.CreatedByUserUUID, Reason: change.Reason, CreatedAt: change.CreatedAt.UTC(),
		})
	}
	return response
}

func entries(found []game.TaxonomyEntry) []entryResponse {
	answer := make([]entryResponse, 0, len(found))
	for _, entry := range found {
		answer = append(answer, entryJSON(entry))
	}
	return answer
}

func entryJSON(entry game.TaxonomyEntry) entryResponse {
	answer := entryResponse{Slug: entry.Slug, Names: entry.Names, Position: entry.Position}
	if entry.RetiredAt != nil {
		retired := entry.RetiredAt.UTC()
		answer.RetiredAt = &retired
	}
	return answer
}

func cards(found []game.DiscoveryCard) []cardResponse {
	answer := make([]cardResponse, 0, len(found))
	for _, one := range found {
		answer = append(answer, card(one))
	}
	return answer
}

func card(found game.DiscoveryCard) cardResponse {
	answer := cardResponse{
		GameUUID: found.GameUUID, Name: found.Name, Description: found.Description, LogoURL: found.LogoURL,
		Category: found.CategorySlug, Tags: found.TagSlugs, Academic: found.Academic, Languages: found.Languages,
		PlayersMin: found.PlayersMin, PlayersMax: found.PlayersMax, Devices: found.Devices,
		GradeSupport: found.GradeSupport, Template: found.Template,
	}
	if answer.Tags == nil {
		answer.Tags = []string{}
	}
	if answer.Languages == nil {
		answer.Languages = []string{}
	}
	if !found.URLExpiresAt.IsZero() {
		expires := found.URLExpiresAt.UTC()
		answer.URLExpiresAt = &expires
	}
	if !found.ApprovedAt.IsZero() {
		approved := found.ApprovedAt.UTC()
		answer.ApprovedAt = &approved
	}
	return answer
}

// slugs reads a comma-separated filter value.
func slugs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	found := make([]string, 0, len(parts))
	for _, part := range parts {
		if slug := strings.ToLower(strings.TrimSpace(part)); slug != "" {
			found = append(found, slug)
		}
	}
	return found
}

func publicCache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(publicCacheSeconds))
}

func failed(w http.ResponseWriter, r *http.Request, err error, what string) bool {
	if err == nil {
		return false
	}
	logging.LogError(r.Context(), err)
	httpx.WriteError(w, http.StatusInternalServerError, what)
	return true
}
