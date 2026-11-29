package games

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/diegobermudez03/playhoot/api/internal/httpx"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
)

// templateGranter is the composed act of letting others reuse a game, or
// stopping new copies.
type templateGranter interface {
	EnableTemplate(ctx context.Context, ownerUUID string, gameUUID string, enable bool, assetsConfirmed bool, language string, approximateCountry string) (gamepublication.TemplateDecision, error)
}

const (
	// codeAssetsNotConfirmed means the creator did not confirm that every
	// included asset may be reused, which the permission requires.
	codeAssetsNotConfirmed = "assets_not_confirmed"
	// codeNotOffered means nothing approved is in Discovery, so there is no
	// reviewed version a copy could start from.
	codeNotOffered = "not_offered"
	// codePermissionUnavailable means no standard permission text is
	// published yet.
	codePermissionUnavailable = "permission_unavailable"
)

// enableTemplateRequest is the creator's acceptance: the language of the
// permission text they were shown and their confirmation about the assets.
type enableTemplateRequest struct {
	Language        string `json:"language"`
	AssetsConfirmed bool   `json:"assets_confirmed"`
}

// templateGrantResponse is what the game's reuse permission holds now.
type templateGrantResponse struct {
	Enabled               bool `json:"enabled"`
	PermissionTextVersion int  `json:"permission_text_version,omitempty"`
}

// handleEnableTemplate records the creator letting others reuse the game.
func (h *Handler) handleEnableTemplate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userUUID, gameUUID, ok := caller(w, r, "enabling the template")
	if !ok {
		return
	}
	noStore(w)
	var req enableTemplateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCardBodyBytes)).Decode(&req); err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	language := req.Language
	if language == "" {
		language = defaultTextLanguage
	}
	h.writeTemplateDecision(w, r, userUUID, gameUUID, true, req.AssetsConfirmed, language)
}

// handleDisableTemplate stops new copies; the derivations already made keep
// what they were given.
func (h *Handler) handleDisableTemplate(w http.ResponseWriter, r *http.Request) {
	userUUID, gameUUID, ok := caller(w, r, "disabling the template")
	if !ok {
		return
	}
	noStore(w)
	h.writeTemplateDecision(w, r, userUUID, gameUUID, false, false, defaultTextLanguage)
}

// defaultTextLanguage is the language a permission text is read in when the
// request names none.
const defaultTextLanguage = "en"

func (h *Handler) writeTemplateDecision(w http.ResponseWriter, r *http.Request, userUUID string, gameUUID string, enable bool, assetsConfirmed bool, language string) {
	ctx := r.Context()
	decided, err := h.cards.Templates.EnableTemplate(ctx, userUUID, gameUUID, enable, assetsConfirmed, language, h.geo.Country(ctx))
	if err != nil {
		if writeGateRefusal(w, err) {
			return
		}
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "changing the template permission failed")
		return
	}
	switch decided.Outcome {
	case gamepublication.TemplateRecorded, gamepublication.TemplateUnchanged:
		httpx.WriteJSON(w, http.StatusOK, templateGrantResponse{
			Enabled: decided.Enabled, PermissionTextVersion: decided.PermissionTextVersion,
		})
	case gamepublication.TemplateNotOffered:
		httpx.WriteCodedError(w, http.StatusConflict, codeNotOffered, "publish the game in Discovery before offering it as a template")
	case gamepublication.TemplateGameBlocked:
		httpx.WriteCodedError(w, http.StatusConflict, codeGameBlocked, "the game is blocked")
	case gamepublication.TemplateAssetsNotConfirmed:
		httpx.WriteCodedError(w, http.StatusBadRequest, codeAssetsNotConfirmed, "confirm that every asset included may be reused")
	case gamepublication.TemplatePermissionUnavailable:
		httpx.WriteCodedError(w, http.StatusConflict, codePermissionUnavailable, "the standard permission text is not published yet")
	default:
		httpx.WriteError(w, http.StatusNotFound, "game not found")
	}
}
