package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	composerdiscovery "github.com/diegobermudez03/playhoot/composer/discovery"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/identity"
)

const (
	adminUUID  = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	personUUID = "2f1c9b54-6d0a-4a0e-9c2f-5a9f6b1e0c21"
)

// stubAuthorizer: "admin" is the administrator, "person" a signed caller,
// no token at all is nobody, and anything else is refused.
type stubAuthorizer struct{}

func (stubAuthorizer) Authorize(_ context.Context, token string, operation identity.Operation) (identity.User, identity.AccessDecision, error) {
	switch token {
	case "admin":
		return identity.User{UUID: adminUUID, Level: identity.LevelAdmin}, identity.AccessAllowed, nil
	case "person":
		if operation == identity.OperationManageTaxonomy {
			return identity.User{}, identity.AccessForbidden, nil
		}
		return identity.User{UUID: personUUID, Level: identity.LevelAccount}, identity.AccessAllowed, nil
	case "":
		return identity.User{}, identity.AccessUnauthenticated, nil
	default:
		return identity.User{}, identity.AccessForbidden, nil
	}
}

type dependencies struct {
	catalog  *MockcatalogReader
	taxonomy *MocktaxonomyReader
	changes  *MocktaxonomyChanger
	featured *MockfeaturedTemplates
}

func newHandler(t *testing.T) (*Handler, dependencies) {
	t.Helper()
	ctrl := gomock.NewController(t)
	deps := dependencies{
		catalog: NewMockcatalogReader(ctrl), taxonomy: NewMocktaxonomyReader(ctrl), changes: NewMocktaxonomyChanger(ctrl),
		featured: NewMockfeaturedTemplates(ctrl),
	}
	return NewHandler(stubAuthorizer{}, deps.catalog, deps.taxonomy, deps.changes, deps.featured), deps
}

func serve(t *testing.T, h *Handler, method string, path string, token string, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for _, route := range h.RESTRoutes() {
		mux.HandleFunc(route.Pattern, route.Authorization(route.Handler))
	}
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	return recorder
}

func decoded(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	return body
}

func TestTheCatalogAnswersACallerWithNoIdentity(t *testing.T) {
	h, deps := newHandler(t)
	deps.catalog.EXPECT().Browse(gomock.Any(), "").Return(composerdiscovery.Browse{
		Sections: game.DiscoverySections{
			Popular:    []game.DiscoveryCard{{GameUUID: uuid.NewString(), Name: "Memoria", CategorySlug: "memory"}},
			Categories: []game.CategorySection{{Slug: "memory", Names: map[string]string{"es": "Memoria"}}},
		},
		Taxonomy: game.Taxonomy{Categories: []game.TaxonomyEntry{{Slug: "memory", Names: map[string]string{"es": "Memoria"}}}},
	}, nil)

	recorder := serve(t, h, http.MethodGet, "/v1/discovery", "", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	body := decoded(t, recorder)
	require.Len(t, body["popular"], 1)
	require.NotNil(t, body["taxonomy"])
	require.Empty(t, body["recently_played"])
	require.Contains(t, recorder.Header().Get("Cache-Control"), "public")
}

func TestASignedCallerGetsTheirOwnRecentlyPlayed(t *testing.T) {
	h, deps := newHandler(t)
	deps.catalog.EXPECT().Browse(gomock.Any(), personUUID).Return(composerdiscovery.Browse{
		RecentlyPlayed: []game.DiscoveryCard{{GameUUID: uuid.NewString(), Name: "Played before"}},
		TaxonomyFailed: true,
	}, nil)

	recorder := serve(t, h, http.MethodGet, "/v1/discovery", "person", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	body := decoded(t, recorder)
	require.Len(t, body["recently_played"], 1)
	require.Equal(t, []any{"taxonomy"}, body["partial"], "a section that could not be read is named, not faked")
	require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"), "the answer carries the caller's own games")
}

func TestSearchReadsItsFiltersFromTheQuery(t *testing.T) {
	h, deps := newHandler(t)
	deps.catalog.EXPECT().Search(gomock.Any(), game.DiscoveryQuery{
		Text: "memo", CategorySlug: "memory", TagSlugs: []string{"kids", "quick"}, TagMode: game.TagsAll,
		Language: "es", TemplatesOnly: true, Page: 2,
	}).Return(game.DiscoveryPage{Cards: []game.DiscoveryCard{}, Page: 2, More: false}, nil)

	recorder := serve(t, h, http.MethodGet,
		"/v1/discovery/search?q=memo&category=memory&tags=kids,%20quick&tag_mode=all&language=es&templates=1&page=2", "", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, float64(2), decoded(t, recorder)["page"])
}

func TestAGameThatIsNotAvailableSaysSoWithoutSayingWhy(t *testing.T) {
	h, deps := newHandler(t)
	gameUUID := uuid.NewString()
	deps.catalog.EXPECT().Card(gomock.Any(), gameUUID).Return(game.PublicCard{Outcome: game.PublicCardNotAvailable}, nil)

	recorder := serve(t, h, http.MethodGet, "/v1/discovery/games/"+gameUUID, "", "")
	require.Equal(t, http.StatusNotFound, recorder.Code)
	require.Equal(t, "not_available", decoded(t, recorder)["code"])
}

func TestThePublicCardCarriesItsStatisticsAndCredits(t *testing.T) {
	h, deps := newHandler(t)
	gameUUID := uuid.NewString()
	deps.catalog.EXPECT().Card(gomock.Any(), gameUUID).Return(game.PublicCard{
		Outcome:    game.PublicCardFound,
		Card:       game.DiscoveryCard{GameUUID: gameUUID, Name: "Memoria", ApprovedAt: time.Now().UTC()},
		PhotoURLs:  []string{"https://signed/photo"},
		Statistics: &game.CardStatistics{SessionsStarted: 42, WindowDays: game.StatisticsWindowDays},
		Credits:    []game.Credit{{SourceGameUUID: uuid.NewString(), SourceName: "A template"}},
	}, nil)

	recorder := serve(t, h, http.MethodGet, "/v1/discovery/games/"+gameUUID, "", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	body := decoded(t, recorder)
	statistics, ok := body["statistics"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(42), statistics["sessions_started"])
	require.Len(t, body["credits"], 1)
	require.Len(t, body["photos"], 1)
}

func TestOnlyAnAdministratorManagesTheVocabularies(t *testing.T) {
	h, _ := newHandler(t)
	require.Equal(t, http.StatusForbidden, serve(t, h, http.MethodGet, "/admin/v1/taxonomy", "person", "").Code)
	require.Equal(t, http.StatusUnauthorized, serve(t, h, http.MethodGet, "/admin/v1/taxonomy", "", "").Code)
	require.Equal(t, http.StatusForbidden, serve(t, h, http.MethodPost, "/admin/v1/taxonomy", "person", `{}`).Code)
}

func TestTheAdministrativeChangesAnswerWhatTheyDecided(t *testing.T) {
	tests := map[string]struct {
		result   game.TaxonomyResult
		expected int
	}{
		"changed":   {game.TaxonomyResult{Outcome: game.TaxonomyChanged, Entry: &game.TaxonomyEntry{Slug: "rhymes"}}, http.StatusOK},
		"unchanged": {game.TaxonomyResult{Outcome: game.TaxonomyUnchanged}, http.StatusOK},
		"not found": {game.TaxonomyResult{Outcome: game.TaxonomyNotFound}, http.StatusNotFound},
		"exists":    {game.TaxonomyResult{Outcome: game.TaxonomyExists}, http.StatusConflict},
		"invalid":   {game.TaxonomyResult{Outcome: game.TaxonomyInvalid, Message: "a reason is required"}, http.StatusBadRequest},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			h, deps := newHandler(t)
			deps.changes.EXPECT().ChangeTaxonomy(gomock.Any(), game.TaxonomyCommand{
				AdminUUID: adminUUID, Kind: game.TaxonomyTag, Action: game.TaxonomyCreate,
				Slug: "rhymes", Names: map[string]string{"es": "Rimas"}, Reason: "asked for",
			}).Return(test.result, nil)

			recorder := serve(t, h, http.MethodPost, "/admin/v1/taxonomy", "admin",
				`{"kind":"tag","action":"create","slug":"rhymes","names":{"es":"Rimas"},"reason":"asked for"}`)
			require.Equal(t, test.expected, recorder.Code)
		})
	}
}

func TestTheAdministrativeReadAsksForTheRetiredEntries(t *testing.T) {
	h, deps := newHandler(t)
	retired := time.Now().UTC()
	deps.taxonomy.EXPECT().ReadTaxonomy(gomock.Any(), true).Return(game.Taxonomy{
		Tags:    []game.TaxonomyEntry{{Slug: "gone", Names: map[string]string{"es": "Ido"}, RetiredAt: &retired}},
		Changes: []game.TaxonomyChange{{Kind: game.TaxonomyTag, Slug: "gone", Action: game.TaxonomyRetire, Reason: "unused"}},
	}, nil)

	recorder := serve(t, h, http.MethodGet, "/admin/v1/taxonomy", "admin", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	body := decoded(t, recorder)
	require.Len(t, body["tags"], 1)
	require.Len(t, body["changes"], 1)
	require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
}
