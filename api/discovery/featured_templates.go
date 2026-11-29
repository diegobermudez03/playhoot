package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/diegobermudez03/playhoot/api/internal/auth"
	"github.com/diegobermudez03/playhoot/api/internal/httpx"
	"github.com/diegobermudez03/playhoot/game"
)

// featuredTemplates is the administrative selection of templates Playhoot
// puts first. It recommends inside the catalog of authorized templates; it
// never grants a permission the creator did not give.
type featuredTemplates interface {
	ReadFeaturedTemplates(ctx context.Context) (game.FeaturedSelection, error)
	ChangeFeaturedTemplates(ctx context.Context, command game.FeaturedCommand) (game.FeaturedResult, error)
}

type featuredEntryResponse struct {
	GameUUID  string     `json:"game_uuid"`
	Name      string     `json:"name"`
	Position  int        `json:"position"`
	Live      bool       `json:"live"`
	Reason    string     `json:"reason,omitempty"`
	AdminUUID string     `json:"admin_uuid,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	RemovedAt *time.Time `json:"removed_at,omitempty"`
}

type featuredResponse struct {
	Current []featuredEntryResponse `json:"current"`
	Removed []featuredEntryResponse `json:"removed"`
}

type featuredRequest struct {
	Action    string   `json:"action"`
	GameUUID  string   `json:"game_uuid,omitempty"`
	GameUUIDs []string `json:"game_uuids,omitempty"`
	Reason    string   `json:"reason"`
}

// handleFeaturedTemplates answers the selection and its history.
func (h *Handler) handleFeaturedTemplates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	selection, err := h.featured.ReadFeaturedTemplates(ctx)
	if failed(w, r, err, "reading the featured templates failed") {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, featuredResponse{
		Current: featuredEntries(selection.Current), Removed: featuredEntries(selection.Removed),
	})
}

// handleChangeFeaturedTemplates adds, reorders or removes one, with reason.
func (h *Handler) handleChangeFeaturedTemplates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	caller, signed := auth.Caller(ctx)
	if !signed {
		httpx.WriteError(w, http.StatusInternalServerError, "changing the featured templates failed")
		return
	}
	var req featuredRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	result, err := h.featured.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
		Kind: game.FeaturedCommandKind(req.Action), GameUUID: req.GameUUID, GameUUIDs: req.GameUUIDs,
		ByUserUUID: caller.UUID, Reason: req.Reason,
	})
	if failed(w, r, err, "changing the featured templates failed") {
		return
	}
	switch result.Outcome {
	case game.FeaturedNotFound:
		httpx.WriteCodedError(w, http.StatusNotFound, string(result.Outcome), "no such game")
	case game.FeaturedNotTemplate:
		httpx.WriteCodedError(w, http.StatusConflict, string(result.Outcome), "only a game offered as a template can be featured")
	case game.FeaturedFull:
		httpx.WriteCodedError(w, http.StatusConflict, string(result.Outcome), "the selection is full")
	case game.FeaturedInvalid:
		httpx.WriteCodedError(w, http.StatusBadRequest, string(result.Outcome), result.Message)
	default:
		httpx.WriteJSON(w, http.StatusOK, changeResponse{Outcome: string(result.Outcome), Message: result.Message})
	}
}

func featuredEntries(entries []game.FeaturedEntry) []featuredEntryResponse {
	answered := make([]featuredEntryResponse, 0, len(entries))
	for _, entry := range entries {
		answered = append(answered, featuredEntryResponse{
			GameUUID: entry.GameUUID, Name: entry.Name, Position: entry.Position, Live: entry.Live,
			Reason: entry.Reason, AdminUUID: entry.CreatedByUserUUID, CreatedAt: entry.CreatedAt,
			RemovedAt: entry.RemovedAt,
		})
	}
	return answered
}
