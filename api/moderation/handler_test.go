package moderation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	composerreviewqueue "github.com/diegobermudez03/playhoot/composer/reviewqueue"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/identity"
	moderationdomain "github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
)

const adminUUID = "7c9e6679-7425-40de-944b-e07fc1f90ae7"

// stubAuthorizer: "admin" is the administrator, anything else an account.
type stubAuthorizer struct{}

func (stubAuthorizer) Authorize(_ context.Context, token string, _ identity.Operation) (identity.User, identity.AccessDecision, error) {
	switch token {
	case "admin":
		return identity.User{UUID: adminUUID, Level: identity.LevelAdmin}, identity.AccessAllowed, nil
	case "":
		return identity.User{}, identity.AccessUnauthenticated, nil
	default:
		return identity.User{}, identity.AccessForbidden, nil
	}
}

type dependencies struct {
	queue   *MockqueueReader
	decider *MockreviewDecider
	games   *MockgameAdmin
}

func newHandler(t *testing.T) (*Handler, dependencies) {
	t.Helper()
	ctrl := gomock.NewController(t)
	deps := dependencies{queue: NewMockqueueReader(ctrl), decider: NewMockreviewDecider(ctrl), games: NewMockgameAdmin(ctrl)}
	return NewHandler(stubAuthorizer{}, deps.queue, deps.decider, deps.games), deps
}

// serve runs one request through this group's real routes.
func serve(t *testing.T, h *Handler, method string, path string, token string, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for _, route := range h.RESTRoutes() {
		mux.HandleFunc(route.Pattern, route.Authorization(route.Handler))
	}
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	return recorder
}

func TestReviewQueueRoutes(t *testing.T) {
	t.Run("only_an_administrator_reads_the_queue", func(t *testing.T) {
		h, _ := newHandler(t)
		require.Equal(t, http.StatusForbidden, serve(t, h, http.MethodGet, "/admin/v1/reviews", "account", "", nil).Code)
		require.Equal(t, http.StatusUnauthorized, serve(t, h, http.MethodGet, "/admin/v1/reviews", "", "", nil).Code)
		require.Equal(t, http.StatusForbidden, serve(t, h, http.MethodGet, "/admin/v1/games", "account", "", nil).Code)
	})

	t.Run("each_task_carries_the_combination_submitted", func(t *testing.T) {
		h, deps := newHandler(t)
		task := moderationdomain.ReviewTask{
			UUID: uuid.NewString(), Kind: moderationdomain.ReviewPublication, GameUUID: uuid.NewString(),
			PublicationUUID: uuid.NewString(), Status: moderationdomain.ReviewPending, CreatedAt: time.Now().UTC(),
		}
		deps.queue.EXPECT().ReadQueue(gomock.Any(), false, int64(0), 0).Return(composerreviewqueue.Page{
			Entries: []composerreviewqueue.Entry{{
				Task:     task,
				Snapshot: &game.PublicationSnapshot{UUID: task.PublicationUUID, Name: "Memoria", CategorySlug: "memory"},
				Game:     &game.AdminGame{UUID: task.GameUUID, Name: "Memoria"},
			}},
		}, nil)

		response := serve(t, h, http.MethodGet, "/admin/v1/reviews", "admin", "", nil)
		require.Equal(t, http.StatusOK, response.Code)
		require.Contains(t, response.Body.String(), `"name":"Memoria"`)
		require.Contains(t, response.Body.String(), `"category":"memory"`)
		require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	})
}

func TestDecideReviewRoute(t *testing.T) {
	reviewUUID := uuid.NewString()

	t.Run("a_denial_without_a_note_is_refused", func(t *testing.T) {
		h, _ := newHandler(t)
		response := serve(t, h, http.MethodPost, "/admin/v1/reviews/"+reviewUUID+"/decide", "admin",
			`{"decision":"deny"}`, nil)
		require.Equal(t, http.StatusBadRequest, response.Code)
		require.Contains(t, response.Body.String(), codeNoteRequired)
	})

	t.Run("an_approval_is_recorded", func(t *testing.T) {
		h, deps := newHandler(t)
		deps.decider.EXPECT().ReviewPublication(gomock.Any(), adminUUID, reviewUUID, true, "").
			Return(gamepublication.ReviewResult{Outcome: gamepublication.ReviewRecorded, Offered: true}, nil)

		response := serve(t, h, http.MethodPost, "/admin/v1/reviews/"+reviewUUID+"/decide", "admin",
			`{"decision":"approve"}`, nil)
		require.Equal(t, http.StatusOK, response.Code)
		require.Contains(t, response.Body.String(), `"offered":true`)
	})

	t.Run("a_game_that_died_meanwhile_answers_moot", func(t *testing.T) {
		h, deps := newHandler(t)
		deps.decider.EXPECT().ReviewPublication(gomock.Any(), adminUUID, reviewUUID, true, "").
			Return(gamepublication.ReviewResult{Outcome: gamepublication.ReviewMoot}, nil)

		response := serve(t, h, http.MethodPost, "/admin/v1/reviews/"+reviewUUID+"/decide", "admin",
			`{"decision":"approve"}`, nil)
		require.Equal(t, http.StatusConflict, response.Code)
		require.Contains(t, response.Body.String(), codeReviewMoot)
	})
}

func TestBlockRoutes(t *testing.T) {
	gameUUID := uuid.NewString()

	t.Run("a_block_needs_a_reason_and_an_idempotency_key", func(t *testing.T) {
		h, _ := newHandler(t)
		noKey := serve(t, h, http.MethodPost, "/admin/v1/games/"+gameUUID+"/block", "admin", `{"reason_code":"unsafe_content"}`, nil)
		require.Equal(t, http.StatusBadRequest, noKey.Code)

		noReason := serve(t, h, http.MethodPost, "/admin/v1/games/"+gameUUID+"/block", "admin", `{}`, map[string]string{"Idempotency-Key": "k1"})
		require.Equal(t, http.StatusBadRequest, noReason.Code)
	})

	t.Run("blocking_answers_the_measure_it_recorded", func(t *testing.T) {
		h, deps := newHandler(t)
		measureUUID := uuid.NewString()
		deps.decider.EXPECT().BlockGame(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, request gamepublication.BlockRequest) (gamepublication.BlockResult, error) {
				require.True(t, request.Blocked)
				require.Equal(t, "unsafe_content", request.ReasonCode)
				require.Equal(t, "k1", request.IdempotencyKey)
				return gamepublication.BlockResult{Outcome: gamepublication.BlockDone, MeasureUUID: measureUUID}, nil
			})

		response := serve(t, h, http.MethodPost, "/admin/v1/games/"+gameUUID+"/block", "admin",
			`{"reason_code":"unsafe_content","note":"internal"}`, map[string]string{"Idempotency-Key": "k1"})
		require.Equal(t, http.StatusOK, response.Code)
		require.Contains(t, response.Body.String(), measureUUID)
	})

	t.Run("finding_games_reaches_deleted_ones", func(t *testing.T) {
		h, deps := newHandler(t)
		deleted := time.Now().UTC()
		deps.games.EXPECT().SearchGamesForAdmin(gomock.Any(), "mem", "").
			Return([]game.AdminGame{{UUID: gameUUID, Name: "Memoria", DeletedAt: &deleted}}, nil)

		response := serve(t, h, http.MethodGet, "/admin/v1/games?q=mem", "admin", "", nil)
		require.Equal(t, http.StatusOK, response.Code)
		require.Contains(t, response.Body.String(), `"deleted":true`)
	})
}
