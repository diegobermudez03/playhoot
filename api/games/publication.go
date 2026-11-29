package games

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/diegobermudez03/playhoot/api/internal/httpx"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
	"github.com/diegobermudez03/playhoot/orchestrator/marketgate"
)

// publicationManager is the composed act of making a game public and
// taking it back out.
type publicationManager interface {
	RequestPublication(ctx context.Context, submission gamepublication.Submission) (gamepublication.SubmittedPublication, error)
	SetGameOffering(ctx context.Context, userUUID string, gameUUID string, offered bool) (gamepublication.Withdrawal, error)
	DeleteGame(ctx context.Context, userUUID string, gameUUID string) (gamepublication.Withdrawal, error)
}

const (
	codePrivateContent   = "private_content"
	codeCategoryRequired = "category_required"
	codeGameBlocked      = "game_blocked"
	codeNoApproval       = "no_approval"
	codeVersionNotFound  = "version_not_found"
)

type publicationRequest struct {
	VersionUUID            string `json:"version_uuid"`
	PrivateContentDeclared bool   `json:"private_content"`
	Academic               bool   `json:"academic"`
}

type publicationResponse struct {
	PublicationUUID string `json:"publication_uuid"`
	ReviewUUID      string `json:"review_uuid"`
	Status          string `json:"status"`
}

type offeringResponse struct {
	Offered bool `json:"offered"`
}

// handleRequestPublication submits a version, the card and its assets as
// one combination for review.
func (h *Handler) handleRequestPublication(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userUUID, gameUUID, ok := caller(w, r, "requesting publication")
	if !ok {
		return
	}
	noStore(w)
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" || len(idempotencyKey) > maxIdempotencyKeyLength {
		httpx.WriteError(w, http.StatusBadRequest, "the Idempotency-Key header is required and must be at most 128 characters")
		return
	}
	var req publicationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCardBodyBytes)).Decode(&req); err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.VersionUUID == "" {
		httpx.WriteError(w, http.StatusBadRequest, "a version to publish is required")
		return
	}
	submitted, err := h.cards.Publications.RequestPublication(ctx, gamepublication.Submission{
		UserUUID: userUUID, GameUUID: gameUUID, VersionUUID: req.VersionUUID,
		PrivateContentDeclared: req.PrivateContentDeclared, Academic: req.Academic,
		IdempotencyKey: idempotencyKey, ApproximateCountry: h.geo.Country(ctx),
	})
	if err != nil {
		if writeGateRefusal(w, err) {
			return
		}
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "requesting publication failed")
		return
	}
	switch submitted.Outcome {
	case gamepublication.PublicationSubmitted:
		httpx.WriteJSON(w, http.StatusAccepted, publicationResponse{
			PublicationUUID: submitted.UUID, ReviewUUID: submitted.ReviewUUID, Status: "submitted",
		})
	case gamepublication.PublicationNotFound:
		httpx.WriteError(w, http.StatusNotFound, "game not found")
	case gamepublication.PublicationVersionNotFound:
		httpx.WriteCodedError(w, http.StatusNotFound, codeVersionNotFound, "the game has no such version")
	case gamepublication.PublicationVersionNotReady:
		httpx.WriteCodedError(w, http.StatusConflict, codeVersionNotReady, "that version is not finished yet")
	case gamepublication.PublicationPrivateContent:
		httpx.WriteCodedError(w, http.StatusConflict, codePrivateContent, "a game declared to carry private content cannot be made public")
	case gamepublication.PublicationCategoryRequired:
		httpx.WriteCodedError(w, http.StatusConflict, codeCategoryRequired, "the card needs a category before it can be published")
	case gamepublication.PublicationGameBlocked:
		httpx.WriteCodedError(w, http.StatusConflict, codeGameBlocked, "this game is under a service restriction")
	default:
		logging.LogFields(ctx, logging.Field("unknown_publication_outcome", string(submitted.Outcome)))
		httpx.WriteError(w, http.StatusInternalServerError, "requesting publication failed")
	}
}

func (h *Handler) handleUnpublishGame(w http.ResponseWriter, r *http.Request) {
	h.setOffering(w, r, false)
}

func (h *Handler) handleRepublishGame(w http.ResponseWriter, r *http.Request) {
	h.setOffering(w, r, true)
}

func (h *Handler) setOffering(w http.ResponseWriter, r *http.Request, offered bool) {
	ctx := r.Context()
	userUUID, gameUUID, ok := caller(w, r, "changing what a game offers")
	if !ok {
		return
	}
	noStore(w)
	decided, err := h.cards.Publications.SetGameOffering(ctx, userUUID, gameUUID, offered)
	if err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "changing what the game offers failed")
		return
	}
	writeWithdrawal(ctx, w, decided)
}

func (h *Handler) handleDeleteGame(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userUUID, gameUUID, ok := caller(w, r, "deleting a game")
	if !ok {
		return
	}
	noStore(w)
	deleted, err := h.cards.Publications.DeleteGame(ctx, userUUID, gameUUID)
	if err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "deleting the game failed")
		return
	}
	writeWithdrawal(ctx, w, deleted)
}

func writeWithdrawal(ctx context.Context, w http.ResponseWriter, decided gamepublication.Withdrawal) {
	switch decided.Outcome {
	case gamepublication.WithdrawDone:
		httpx.WriteJSON(w, http.StatusOK, offeringResponse{Offered: decided.Offered})
	case gamepublication.WithdrawNotFound:
		httpx.WriteError(w, http.StatusNotFound, "game not found")
	case gamepublication.WithdrawNoApproval:
		httpx.WriteCodedError(w, http.StatusConflict, codeNoApproval, "this game has no approved publication to offer")
	case gamepublication.WithdrawBlocked:
		httpx.WriteCodedError(w, http.StatusConflict, codeGameBlocked, "this game is under a service restriction")
	default:
		logging.LogFields(ctx, logging.Field("unknown_withdraw_outcome", string(decided.Outcome)))
		httpx.WriteError(w, http.StatusInternalServerError, "the request failed")
	}
}

// writeGateRefusal answers a market-and-age refusal and reports whether it
// did.
func writeGateRefusal(w http.ResponseWriter, err error) bool {
	var owed *marketgate.DeclarationRequiredError
	if errors.As(err, &owed) {
		httpx.WriteCodedError(w, http.StatusForbidden, codeDeclarationRequired, "say where you live and that you have the age it asks for first")
		return true
	}
	var restricted *marketgate.RestrictedError
	if errors.As(err, &restricted) {
		httpx.WriteCodedError(w, http.StatusForbidden, codeMarketRestricted, "publishing games is not offered where you are")
		return true
	}
	return false
}
