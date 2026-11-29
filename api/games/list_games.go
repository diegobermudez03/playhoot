package games

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/diegobermudez03/playhoot/api/internal/httpx"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
)

// GameSummaryResponse is one of the caller's games in a list.
type GameSummaryResponse struct {
	GameUUID   string    `json:"game_uuid"`
	Name       string    `json:"name"`
	Category   string    `json:"category,omitempty"`
	Tags       []string  `json:"tags"`
	Published  bool      `json:"published"`
	Offered    bool      `json:"offered"`
	Withdrawn  bool      `json:"withdrawn"`
	Blocked    bool      `json:"blocked"`
	Editing    bool      `json:"editing"`
	Publishing bool      `json:"publishing"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// handleListGames answers the caller's games, the most recently changed
// first, narrowed by the name, category, tag and date filters the query
// carries.
func (h *Handler) handleListGames(w http.ResponseWriter, r *http.Request) {
	userUUID, _, ok := caller(w, r, "listing games")
	if !ok {
		return
	}
	noStore(w)
	filter, bad := myGamesFilter(r)
	if bad != "" {
		httpx.WriteCodedError(w, http.StatusBadRequest, codeInvalidRequest, bad)
		return
	}
	games, refusal := h.ListGames(r.Context(), userUUID, filter)
	if refusal != nil {
		writeRefusal(w, refusal)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, games)
}

// myGamesFilter reads the owner's own filters, or names what is malformed.
func myGamesFilter(r *http.Request) (game.MyGamesFilter, string) {
	query := r.URL.Query()
	filter := game.MyGamesFilter{Text: query.Get("q"), CategorySlug: query.Get("category")}
	for _, raw := range strings.Split(query.Get("tags"), ",") {
		if slug := strings.ToLower(strings.TrimSpace(raw)); slug != "" {
			filter.TagSlugs = append(filter.TagSlugs, slug)
		}
	}
	for name, into := range map[string]**time.Time{"updated_from": &filter.UpdatedFrom, "updated_to": &filter.UpdatedTo} {
		raw := query.Get(name)
		if raw == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return game.MyGamesFilter{}, name + " must be RFC 3339"
		}
		*into = &parsed
	}
	return filter, ""
}

// ListGames answers userUUID's games that match filter, the most recently
// changed first.
func (h *Handler) ListGames(ctx context.Context, userUUID string, filter game.MyGamesFilter) ([]GameSummaryResponse, *Refusal) {
	listed, err := h.cards.Card.ListGames(ctx, userUUID, filter)
	if err != nil {
		logging.LogError(ctx, err)
		return nil, refuse(http.StatusInternalServerError, "listing games failed")
	}
	games := make([]GameSummaryResponse, len(listed))
	for i, summary := range listed {
		games[i] = GameSummaryResponse{
			GameUUID: summary.GameUUID, Name: summary.Name, Category: summary.CategorySlug, Tags: summary.TagSlugs,
			Published: summary.Published, Offered: summary.Offered, Withdrawn: summary.Withdrawn, Blocked: summary.Blocked,
			Editing: summary.Editing, Publishing: summary.Publishing, UpdatedAt: summary.UpdatedAt,
		}
		if games[i].Tags == nil {
			games[i].Tags = []string{}
		}
	}
	return games, nil
}
