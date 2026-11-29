package games

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	composergameauthoring "github.com/diegobermudez03/playhoot/composer/gameauthoring"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/orchestrator/gameauthoring"
)

func TestApplyChangesActsForTheCallerFromItsOrigin(t *testing.T) {
	h, deps := newTestHandler(gomock.NewController(t))
	base := int64(1)
	change := versions.DraftChange{
		BaseRevision: 1, Files: []versions.DraftFileContent{{Path: "notes.md", Content: "hi"}},
		Delete: []string{}, IdempotencyKey: "key-1", Origin: versions.DraftOriginMCP,
	}
	deps.editor.EXPECT().ApplyDraftChanges(gomock.Any(), callerUUID, gameUUID, change).
		Return(gameauthoring.DraftEdit{Access: game.EditableVersionFound, Result: versions.DraftChangeResult{Outcome: versions.DraftChangeApplied, Revision: 2}}, nil)

	answered, refusal := h.ApplyChanges(context.Background(), Caller{UserUUID: callerUUID, Origin: versions.DraftOriginMCP}, gameUUID, ChangeRequest{
		Format: changeFormat, BaseRevision: &base, Files: []ChangeFile{{Path: "notes.md", Content: "hi"}}, Delete: []string{}, IdempotencyKey: "key-1",
	})
	require.Nil(t, refusal)
	require.Equal(t, ChangeResponse{Outcome: "applied", Revision: 2}, answered)

	_, refusal = h.ApplyChanges(context.Background(), Caller{UserUUID: callerUUID}, "not-a-uuid", ChangeRequest{})
	require.Equal(t, http.StatusNotFound, refusal.Status, "a game nobody can have is refused before any domain is called")
}

func TestHandleListGames(t *testing.T) {
	updated := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"the_callers_games_with_the_capacity_line": func(t *testing.T, deps dependencies) test {
			deps.myGames.EXPECT().ReadMyGames(gomock.Any(), callerUUID, gomock.Any()).Return(composergameauthoring.MyGames{
				Games: []game.GameSummary{
					{GameUUID: gameUUID, Name: "Quiz", CategorySlug: "memory", TagSlugs: []string{"kids"}, Published: true, Offered: true, UpdatedAt: updated},
				},
				CapacitiesKnown: true, SavedGames: 3, CreationsAllowed: 2, WindowDays: 30,
			}, nil)
			return test{
				method: http.MethodGet, target: "/v1/games", expectedCode: http.StatusOK, noStore: true,
				expectedBody: `{"games":[{"game_uuid":"` + gameUUID + `","name":"Quiz","category":"memory","tags":["kids"],"published":true,"offered":true,"withdrawn":false,"blocked":false,"editing":false,"publishing":false,"updated_at":"2026-11-03T09:00:00Z"}],"capacities":{"games_held":1,"saved_games":3,"creations_allowed":2,"window_days":30}}`,
			}
		},
		"plan_silent_leaves_the_capacity_line_out": func(t *testing.T, deps dependencies) test {
			deps.myGames.EXPECT().ReadMyGames(gomock.Any(), callerUUID, gomock.Any()).Return(composergameauthoring.MyGames{
				Games: []game.GameSummary{},
			}, nil)
			return test{
				method: http.MethodGet, target: "/v1/games", expectedCode: http.StatusOK, noStore: true,
				expectedBody: `{"games":[]}`,
			}
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleListGames })
}
