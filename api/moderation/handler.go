// Package moderation is the administrator's route group for the
// publication review queue and the measures taken on a game.
package moderation

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/diegobermudez03/playhoot/api/internal/auth"
	"github.com/diegobermudez03/playhoot/api/internal/httpx"
	"github.com/diegobermudez03/playhoot/api/internal/routing"
	composerreviewqueue "github.com/diegobermudez03/playhoot/composer/reviewqueue"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/identity"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
)

//go:generate mockgen -package=moderation -destination=handler_mock_test.go . queueReader,reviewDecider,gameAdmin

// authorizer is Identity's coarse authorization.
type authorizer interface {
	Authorize(ctx context.Context, token string, operation identity.Operation) (identity.User, identity.AccessDecision, error)
}

// queueReader is the composed read of the review queue.
type queueReader interface {
	ReadQueue(ctx context.Context, decided bool, before int64, limit int) (composerreviewqueue.Page, error)
}

// reviewDecider decides one review and blocks or unblocks a game.
type reviewDecider interface {
	ReviewPublication(ctx context.Context, adminUUID string, reviewUUID string, approve bool, note string) (gamepublication.ReviewResult, error)
	BlockGame(ctx context.Context, request gamepublication.BlockRequest) (gamepublication.BlockResult, error)
}

// gameAdmin finds any game, private and deleted ones included.
type gameAdmin interface {
	SearchGamesForAdmin(ctx context.Context, text string, ownerUUID string) ([]game.AdminGame, error)
}

// Handler exposes the administrative moderation endpoints.
type Handler struct {
	authorizer authorizer
	queue      queueReader
	decider    reviewDecider
	games      gameAdmin
}

// NewHandler constructs a Handler.
func NewHandler(authorizer authorizer, queue queueReader, decider reviewDecider, games gameAdmin) *Handler {
	return &Handler{authorizer: authorizer, queue: queue, decider: decider, games: games}
}

const (
	maxBodyBytes          = 8 << 10
	maxIdempotencyKeyLen  = 128
	maxNoteRunes          = 2000
	codeInvalidRequest    = "invalid_request"
	codeReviewConflict    = "review_conflict"
	codeReviewMoot        = "review_moot"
	codeNoteRequired      = "note_required"
	codeIdempotencyNeeded = "idempotency_key_required"
)

// RESTRoutes returns this group's endpoints.
func (h *Handler) RESTRoutes() []routing.Route {
	reviews := auth.Require(h.authorizer, identity.OperationReviewPublications)
	blocks := auth.Require(h.authorizer, identity.OperationManageGameBlocks)
	return []routing.Route{
		{Pattern: "GET /admin/v1/reviews", Handler: h.handleListReviews, Authorization: reviews},
		{Pattern: "POST /admin/v1/reviews/{reviewUUID}/decide", Handler: h.handleDecideReview, Authorization: reviews},
		{Pattern: "GET /admin/v1/games", Handler: h.handleFindGames, Authorization: blocks},
		{Pattern: "POST /admin/v1/games/{gameUUID}/block", Handler: h.handleBlockGame, Authorization: blocks},
		{Pattern: "POST /admin/v1/games/{gameUUID}/unblock", Handler: h.handleUnblockGame, Authorization: blocks},
	}
}

// WebSocketRoutes returns none: moderation has no live endpoint.
func (h *Handler) WebSocketRoutes() []routing.Route {
	return nil
}

type reviewEntryResponse struct {
	ReviewUUID      string         `json:"review_uuid"`
	Kind            string         `json:"kind"`
	Status          string         `json:"status"`
	GameUUID        string         `json:"game_uuid"`
	PublicationUUID string         `json:"publication_uuid"`
	Note            string         `json:"note,omitempty"`
	CreatedAt       string         `json:"created_at"`
	Moot            bool           `json:"moot"`
	Snapshot        *snapshotBody  `json:"snapshot"`
	Game            *adminGameBody `json:"game"`
}

type snapshotBody struct {
	VersionUUID  string   `json:"version_uuid"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Category     string   `json:"category,omitempty"`
	Academic     bool     `json:"academic"`
	Languages    []string `json:"languages"`
	MinPlayers   int      `json:"min_players"`
	MaxPlayers   int      `json:"max_players"`
	Devices      string   `json:"devices"`
	GradeSupport bool     `json:"grade_support"`
	Logo         string   `json:"logo,omitempty"`
	Photos       []string `json:"photos"`
}

type adminGameBody struct {
	UUID              string `json:"uuid"`
	Name              string `json:"name"`
	OwnerUUID         string `json:"owner_uuid"`
	Offered           bool   `json:"offered"`
	Withdrawn         bool   `json:"withdrawn"`
	Blocked           bool   `json:"blocked"`
	BlockedReasonCode string `json:"blocked_reason_code,omitempty"`
	Deleted           bool   `json:"deleted"`
}

type reviewPageResponse struct {
	Entries    []reviewEntryResponse `json:"entries"`
	NextBefore int64                 `json:"next_before,omitempty"`
}

func (h *Handler) handleListReviews(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	noStore(w)
	decided := r.URL.Query().Get("status") == "decided"
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, err := h.queue.ReadQueue(ctx, decided, before, limit)
	if err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "reading the review queue failed")
		return
	}
	entries := make([]reviewEntryResponse, 0, len(page.Entries))
	for _, entry := range page.Entries {
		entries = append(entries, reviewEntry(entry))
	}
	httpx.WriteJSON(w, http.StatusOK, reviewPageResponse{Entries: entries, NextBefore: page.NextBefore})
}

func reviewEntry(entry composerreviewqueue.Entry) reviewEntryResponse {
	answer := reviewEntryResponse{
		ReviewUUID: entry.Task.UUID, Kind: string(entry.Task.Kind), Status: string(entry.Task.Status),
		GameUUID: entry.Task.GameUUID, PublicationUUID: entry.Task.PublicationUUID, Note: entry.Task.Note,
		CreatedAt: entry.Task.CreatedAt.Format(timeLayout), Moot: entry.Moot,
	}
	if entry.Snapshot != nil {
		languages := entry.Snapshot.Facts.Languages
		if languages == nil {
			languages = []string{}
		}
		photos := entry.Snapshot.PhotoObjectKeys
		if photos == nil {
			photos = []string{}
		}
		answer.Snapshot = &snapshotBody{
			VersionUUID: entry.Snapshot.VersionUUID, Name: entry.Snapshot.Name, Description: entry.Snapshot.Description,
			Category: entry.Snapshot.CategorySlug, Academic: entry.Snapshot.Academic, Languages: languages,
			MinPlayers: entry.Snapshot.Facts.MinPlayers, MaxPlayers: entry.Snapshot.Facts.MaxPlayers,
			Devices: entry.Snapshot.Facts.Devices, GradeSupport: entry.Snapshot.Facts.GradesSupported,
			Logo: entry.Snapshot.LogoObjectKey, Photos: photos,
		}
	}
	if entry.Game != nil {
		answer.Game = adminGame(*entry.Game)
	}
	return answer
}

func adminGame(found game.AdminGame) *adminGameBody {
	return &adminGameBody{
		UUID: found.UUID, Name: found.Name, OwnerUUID: found.OwnerUUID, Offered: found.Offered,
		Withdrawn: found.DiscoveryWithdrawnAt != nil, Blocked: found.BlockedAt != nil,
		BlockedReasonCode: found.BlockedReasonCode, Deleted: found.DeletedAt != nil,
	}
}

type decideRequest struct {
	Decision string `json:"decision"`
	Note     string `json:"note"`
}

type decideResponse struct {
	Outcome string `json:"outcome"`
	Offered bool   `json:"offered"`
}

func (h *Handler) handleDecideReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	adminUUID, ok := auth.UserUUID(ctx)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, "deciding the review failed")
		return
	}
	noStore(w)
	reviewUUID, err := uuid.Parse(r.PathValue("reviewUUID"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "review not found")
		return
	}
	var req decideRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	approve := req.Decision == "approve"
	if !approve && req.Decision != "deny" {
		httpx.WriteCodedError(w, http.StatusBadRequest, codeInvalidRequest, "decision must be approve or deny")
		return
	}
	if len([]rune(req.Note)) > maxNoteRunes {
		httpx.WriteCodedError(w, http.StatusBadRequest, codeInvalidRequest, "the note holds at most 2000 characters")
		return
	}
	if !approve && req.Note == "" {
		httpx.WriteCodedError(w, http.StatusBadRequest, codeNoteRequired, "a denial needs a note the creator can read")
		return
	}
	decided, err := h.decider.ReviewPublication(ctx, adminUUID, reviewUUID.String(), approve, req.Note)
	if err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "deciding the review failed")
		return
	}
	switch decided.Outcome {
	case gamepublication.ReviewRecorded, gamepublication.ReviewAlreadyDecided:
		httpx.WriteJSON(w, http.StatusOK, decideResponse{Outcome: string(decided.Outcome), Offered: decided.Offered})
	case gamepublication.ReviewMoot:
		httpx.WriteCodedError(w, http.StatusConflict, codeReviewMoot, "the game was deleted or restricted while this request waited")
	case gamepublication.ReviewConflict:
		httpx.WriteCodedError(w, http.StatusConflict, codeReviewConflict, "this review already holds another decision")
	case gamepublication.ReviewNotFound:
		httpx.WriteError(w, http.StatusNotFound, "review not found")
	default:
		httpx.WriteError(w, http.StatusInternalServerError, "deciding the review failed")
	}
}

type findGamesResponse struct {
	Games []adminGameBody `json:"games"`
}

func (h *Handler) handleFindGames(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	noStore(w)
	found, err := h.games.SearchGamesForAdmin(ctx, r.URL.Query().Get("q"), r.URL.Query().Get("owner"))
	if err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "finding games failed")
		return
	}
	games := make([]adminGameBody, 0, len(found))
	for _, one := range found {
		games = append(games, *adminGame(one))
	}
	httpx.WriteJSON(w, http.StatusOK, findGamesResponse{Games: games})
}

type blockRequestBody struct {
	ReasonCode string `json:"reason_code"`
	Note       string `json:"note"`
}

type blockResponse struct {
	Outcome     string `json:"outcome"`
	MeasureUUID string `json:"measure_uuid"`
}

func (h *Handler) handleBlockGame(w http.ResponseWriter, r *http.Request) {
	h.applyBlock(w, r, true)
}

func (h *Handler) handleUnblockGame(w http.ResponseWriter, r *http.Request) {
	h.applyBlock(w, r, false)
}

func (h *Handler) applyBlock(w http.ResponseWriter, r *http.Request, blocked bool) {
	ctx := r.Context()
	adminUUID, ok := auth.UserUUID(ctx)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, "applying the measure failed")
		return
	}
	noStore(w)
	gameUUID, err := uuid.Parse(r.PathValue("gameUUID"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "game not found")
		return
	}
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" || len(idempotencyKey) > maxIdempotencyKeyLen {
		httpx.WriteCodedError(w, http.StatusBadRequest, codeIdempotencyNeeded, "the Idempotency-Key header is required and must be at most 128 characters")
		return
	}
	var req blockRequestBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if blocked && req.ReasonCode == "" {
		httpx.WriteCodedError(w, http.StatusBadRequest, codeInvalidRequest, "a reason code is required")
		return
	}
	reasonCode := req.ReasonCode
	if !blocked && reasonCode == "" {
		reasonCode = "restriction_lifted"
	}
	applied, err := h.decider.BlockGame(ctx, gamepublication.BlockRequest{
		AdminUUID: adminUUID, GameUUID: gameUUID.String(), Blocked: blocked,
		ReasonCode: reasonCode, Note: req.Note, IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		logging.LogError(ctx, err)
		httpx.WriteError(w, http.StatusInternalServerError, "applying the measure failed")
		return
	}
	switch applied.Outcome {
	case gamepublication.BlockDone, gamepublication.BlockUnchanged:
		httpx.WriteJSON(w, http.StatusOK, blockResponse{Outcome: string(applied.Outcome), MeasureUUID: applied.MeasureUUID})
	case gamepublication.BlockGameNotFound:
		httpx.WriteError(w, http.StatusNotFound, "game not found")
	default:
		httpx.WriteError(w, http.StatusInternalServerError, "applying the measure failed")
	}
}

// timeLayout is how the panel reads a moment.
const timeLayout = "2006-01-02T15:04:05Z07:00"

// noStore marks a response no cache may keep: moderation data is private.
func noStore(w http.ResponseWriter) {
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
}
