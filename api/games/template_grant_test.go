package games

import (
	"net/http"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
)

func TestHandleEnableTemplate(t *testing.T) {
	run(t, map[string]func(t *testing.T, deps dependencies) test{
		"the acceptance travels with the language it was read in": func(t *testing.T, deps dependencies) test {
			deps.grant.EXPECT().EnableTemplate(gomock.Any(), callerUUID, gameUUID, true, true, "es", gomock.Any()).
				Return(gamepublication.TemplateDecision{Outcome: gamepublication.TemplateRecorded, Enabled: true, PermissionTextVersion: 3}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: `{"language":"es","assets_confirmed":true}`,
				expectedCode: http.StatusOK, noStore: true, expectedBody: `{"enabled":true,"permission_text_version":3}`,
			}
		},
		"a_game_with_nothing_offered_is_a_conflict": func(t *testing.T, deps dependencies) test {
			deps.grant.EXPECT().EnableTemplate(gomock.Any(), callerUUID, gameUUID, true, true, gomock.Any(), gomock.Any()).
				Return(gamepublication.TemplateDecision{Outcome: gamepublication.TemplateNotOffered}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: `{"assets_confirmed":true}`,
				expectedCode: http.StatusConflict,
			}
		},
		"without_the_asset_confirmation_it_is_refused": func(t *testing.T, deps dependencies) test {
			deps.grant.EXPECT().EnableTemplate(gomock.Any(), callerUUID, gameUUID, true, false, gomock.Any(), gomock.Any()).
				Return(gamepublication.TemplateDecision{Outcome: gamepublication.TemplateAssetsNotConfirmed}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: `{}`,
				expectedCode: http.StatusBadRequest,
			}
		},
		"no_permission_text_is_published_yet": func(t *testing.T, deps dependencies) test {
			deps.grant.EXPECT().EnableTemplate(gomock.Any(), callerUUID, gameUUID, true, true, gomock.Any(), gomock.Any()).
				Return(gamepublication.TemplateDecision{Outcome: gamepublication.TemplatePermissionUnavailable}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: `{"assets_confirmed":true}`,
				expectedCode: http.StatusConflict,
			}
		},
	}, func(h *Handler) http.HandlerFunc { return h.handleEnableTemplate })
}

func TestHandleDisableTemplate(t *testing.T) {
	run(t, map[string]func(t *testing.T, deps dependencies) test{
		"disabling asks for no acceptance at all": func(t *testing.T, deps dependencies) test {
			deps.grant.EXPECT().EnableTemplate(gomock.Any(), callerUUID, gameUUID, false, false, gomock.Any(), gomock.Any()).
				Return(gamepublication.TemplateDecision{Outcome: gamepublication.TemplateRecorded}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID,
				expectedCode: http.StatusOK, noStore: true, expectedBody: `{"enabled":false}`,
			}
		},
		"a_game_the_caller_does_not_own": func(t *testing.T, deps dependencies) test {
			deps.grant.EXPECT().EnableTemplate(gomock.Any(), callerUUID, gameUUID, false, false, gomock.Any(), gomock.Any()).
				Return(gamepublication.TemplateDecision{Outcome: gamepublication.TemplateNotFound}, nil)
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, expectedCode: http.StatusNotFound}
		},
	}, func(h *Handler) http.HandlerFunc { return h.handleDisableTemplate })
}
