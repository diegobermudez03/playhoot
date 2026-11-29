package games

import (
	"net/http"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
	"github.com/diegobermudez03/playhoot/orchestrator/marketgate"
)

func TestHandleRequestPublication(t *testing.T) {
	body := `{"version_uuid":"` + versionUUID + `"}`
	key := map[string]string{"Idempotency-Key": "k1"}
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"a_combination_is_submitted": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().RequestPublication(gomock.Any(), gomock.Any()).
				Return(gamepublication.SubmittedPublication{
					Outcome: gamepublication.PublicationSubmitted, UUID: "p-1", ReviewUUID: "r-1",
				}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: body, headers: key, noStore: true,
				expectedCode: http.StatusAccepted,
				expectedBody: `{"publication_uuid":"p-1","review_uuid":"r-1","status":"submitted"}`,
			}
		},
		"without_an_idempotency_key": func(t *testing.T, deps dependencies) test {
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, body: body, expectedCode: http.StatusBadRequest}
		},
		"without_a_version": func(t *testing.T, deps dependencies) test {
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, body: `{}`, headers: key, expectedCode: http.StatusBadRequest}
		},
		"the_person_still_owes_a_declaration": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().RequestPublication(gomock.Any(), gomock.Any()).
				Return(gamepublication.SubmittedPublication{}, &marketgate.DeclarationRequiredError{Function: compliance.FunctionPublishGames})
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: body, headers: key,
				expectedCode: http.StatusForbidden,
				expectedBody: `{"code":"declaration_required","message":"say where you live and that you have the age it asks for first"}`,
			}
		},
		"the_market_does_not_offer_publishing": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().RequestPublication(gomock.Any(), gomock.Any()).
				Return(gamepublication.SubmittedPublication{}, &marketgate.RestrictedError{Function: compliance.FunctionPublishGames})
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: body, headers: key,
				expectedCode: http.StatusForbidden,
			}
		},
		"a_card_without_a_category": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().RequestPublication(gomock.Any(), gomock.Any()).
				Return(gamepublication.SubmittedPublication{Outcome: gamepublication.PublicationCategoryRequired}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: body, headers: key,
				expectedCode: http.StatusConflict,
				expectedBody: `{"code":"category_required","message":"the card needs a category before it can be published"}`,
			}
		},
		"a_game_declared_to_carry_private_content": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().RequestPublication(gomock.Any(), gomock.Any()).
				Return(gamepublication.SubmittedPublication{Outcome: gamepublication.PublicationPrivateContent}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, body: body, headers: key,
				expectedCode: http.StatusConflict,
			}
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleRequestPublication })
}

func TestHandleWithdrawGame(t *testing.T) {
	tests := map[string]func(t *testing.T, deps dependencies) test{
		"unpublishing_answers_what_is_offered_now": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().SetGameOffering(gomock.Any(), callerUUID, gameUUID, false).
				Return(gamepublication.Withdrawal{Outcome: gamepublication.WithdrawDone}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID, noStore: true,
				expectedCode: http.StatusOK, expectedBody: `{"offered":false}`,
			}
		},
		"a_game_nobody_owns": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().SetGameOffering(gomock.Any(), callerUUID, gameUUID, false).
				Return(gamepublication.Withdrawal{Outcome: gamepublication.WithdrawNotFound}, nil)
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, expectedCode: http.StatusNotFound}
		},
	}
	run(t, tests, func(h *Handler) http.HandlerFunc { return h.handleUnpublishGame })
}

func TestHandleRepublishAndDelete(t *testing.T) {
	republish := map[string]func(t *testing.T, deps dependencies) test{
		"an_approved_combination_goes_back_without_a_review": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().SetGameOffering(gomock.Any(), callerUUID, gameUUID, true).
				Return(gamepublication.Withdrawal{Outcome: gamepublication.WithdrawDone, Offered: true}, nil)
			return test{
				method: http.MethodPost, target: "/", gameUUID: gameUUID,
				expectedCode: http.StatusOK, expectedBody: `{"offered":true}`,
			}
		},
		"nothing_approved_to_offer": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().SetGameOffering(gomock.Any(), callerUUID, gameUUID, true).
				Return(gamepublication.Withdrawal{Outcome: gamepublication.WithdrawNoApproval}, nil)
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, expectedCode: http.StatusConflict}
		},
	}
	run(t, republish, func(h *Handler) http.HandlerFunc { return h.handleRepublishGame })

	deletion := map[string]func(t *testing.T, deps dependencies) test{
		"one_game_is_deleted": func(t *testing.T, deps dependencies) test {
			deps.publish.EXPECT().DeleteGame(gomock.Any(), callerUUID, gameUUID).
				Return(gamepublication.Withdrawal{Outcome: gamepublication.WithdrawDone}, nil)
			return test{method: http.MethodPost, target: "/", gameUUID: gameUUID, expectedCode: http.StatusOK}
		},
	}
	run(t, deletion, func(h *Handler) http.HandlerFunc { return h.handleDeleteGame })
}
