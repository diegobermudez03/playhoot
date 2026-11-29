package gamelifecycle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/card"
	"github.com/diegobermudez03/playhoot/game/internal/business/edition"
	"github.com/diegobermudez03/playhoot/game/internal/business/quota"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/gamelifecycle/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

//go:generate mockgen -package=gamelifecycle -destination=step_create_game_mock_test.go . createGameRepo

// createGameRepo is CreateGame's own narrow persistence contract.
type createGameRepo interface {
	ClaimCreateGameRequest(ctx context.Context, tx *gorm.DB, ownerUUID string, idempotencyKey string, name string, templateGameUUID string) (uint, *internalrepo.CreateGameRequest, error)
	CompleteCreateGameRequest(ctx context.Context, tx *gorm.DB, requestID uint, gameID uint) error
	CreateGame(ctx context.Context, tx *gorm.DB, game internalrepo.NewGame) (uint, error)
	CreateEdition(ctx context.Context, tx *gorm.DB, gameID uint, editionUUID string, status string, template *game.TemplateSource, createdAt time.Time) error
	FindCreatedGame(ctx context.Context, tx *gorm.DB, gameID uint) (*internalrepo.CreatedGame, error)
	CountOwnedGames(ctx context.Context, tx *gorm.DB, ownerUUID string) (int, error)
	CountCreationsSince(ctx context.Context, tx *gorm.DB, ownerUUID string, since time.Time) (int, error)
	AppendProvenance(ctx context.Context, tx *gorm.DB, gameID uint, record game.ProvenanceRecord, at time.Time) (bool, error)
}

var (
	createGameOutcomeLabel = metrics.NewLabel("outcome", "created", "replayed", "game_limit_reached", "creation_limit_reached")

	createGameOutcomeCreated  = createGameOutcomeLabel.Value("created")
	createGameOutcomeReplayed = createGameOutcomeLabel.Value("replayed")

	gameCreateTotal = metrics.NewCounter(
		"game_create_total",
		"Completed Game creation requests, by outcome; replayed counts retries answered from a previous request.",
		createGameOutcomeLabel,
	)
)

// createGameAttempt is what one creation transaction decided, and whether it
// was replayed from an earlier request with the same idempotency key.
type createGameAttempt struct {
	created  game.CreatedGame
	replayed bool
}

// CreateGame creates an unpublished, private Game with its first edition
// open, started from request.Template and crediting request.Provenance in
// the same transaction when there is one. It is idempotent per owner and
// key, and refuses with game.ErrGameLimitReached or
// game.ErrCreationLimitReached when the capacities leave no room.
func (m *Manager) CreateGame(ctx context.Context, request game.CreateGameRequest) (game.CreatedGame, error) {
	defer logging.Step(ctx, "gamelifecycle.create_game").Close()

	owner, err := uuid.Parse(request.OwnerUUID)
	if err != nil {
		return game.CreatedGame{}, fmt.Errorf("owner uuid is not a valid UUID")
	}
	if request.IdempotencyKey == "" {
		return game.CreatedGame{}, fmt.Errorf("idempotency key is required")
	}
	normalized, err := card.NormalizeName(request.Name)
	if err != nil || normalized == "" {
		return game.CreatedGame{}, fmt.Errorf("%w: a new game needs a name of 1 to %d characters", game.ErrInvalidCard, card.MaxNameRunes)
	}

	template := request.Template
	if template != nil {
		templateGame, gameErr := uuid.Parse(template.GameUUID)
		templateVersion, versionErr := uuid.Parse(template.VersionUUID)
		if gameErr != nil || versionErr != nil {
			return game.CreatedGame{}, fmt.Errorf("template game and version uuids must be valid UUIDs")
		}
		template = &game.TemplateSource{GameUUID: templateGame.String(), VersionUUID: templateVersion.String()}
	}
	prepared := request
	prepared.OwnerUUID, prepared.Name, prepared.Template = owner.String(), normalized, template

	attempt, err := utils.RunInDBTransaction(ctx, m.dbServicer, func(ctx context.Context, tx *gorm.DB) (createGameAttempt, error) {
		return m.createGameInTx(ctx, tx, prepared)
	})
	if err != nil {
		switch {
		case errors.Is(err, game.ErrGameLimitReached):
			gameCreateTotal.Inc(ctx, createGameOutcomeLabel.Value("game_limit_reached"))
		case errors.Is(err, game.ErrCreationLimitReached):
			gameCreateTotal.Inc(ctx, createGameOutcomeLabel.Value("creation_limit_reached"))
		}
		return game.CreatedGame{}, err
	}

	// Counted only once the transaction committed.
	if attempt.replayed {
		gameCreateTotal.Inc(ctx, createGameOutcomeReplayed)
	} else {
		gameCreateTotal.Inc(ctx, createGameOutcomeCreated)
	}
	logging.LogFields(ctx,
		logging.Field("game_uuid", attempt.created.GameUUID),
		logging.Field("edition_version_uuid", attempt.created.EditionVersionUUID),
		logging.Field("create_game_replayed", attempt.replayed),
	)
	return attempt.created, nil
}

// createGameInTx is CreateGame's work inside its transaction; its request
// is already validated and normalized.
func (m *Manager) createGameInTx(ctx context.Context, tx *gorm.DB, request game.CreateGameRequest) (createGameAttempt, error) {
	ownerUUID, name, template := request.OwnerUUID, request.Name, request.Template
	var templateGameUUID string
	if template != nil {
		templateGameUUID = template.GameUUID
	}
	// The capacities are checked before the claim, so a refusal leaves no
	// request row and the person keeps the creation they did not spend.
	if err := m.checkCapacities(ctx, tx, ownerUUID, request.Capacities); err != nil {
		return createGameAttempt{}, err
	}
	requestID, existing, err := m.createGameRepo.ClaimCreateGameRequest(ctx, tx, ownerUUID, request.IdempotencyKey, name, templateGameUUID)
	if err != nil {
		return createGameAttempt{}, err
	}
	if existing != nil {
		var existingTemplate string
		if existing.TemplateGameUUID != nil {
			existingTemplate = *existing.TemplateGameUUID
		}
		if (existing.Name != nil && *existing.Name != name) || existingTemplate != templateGameUUID {
			return createGameAttempt{}, fmt.Errorf("create game key: %w", game.ErrIdempotencyConflict)
		}
		// The claim and the Game it created commit together, so a request
		// read back always has its Game.
		if existing.GameID == nil {
			monitoring.Alert(ctx, "game create request has no game")
			return createGameAttempt{}, fmt.Errorf("create game request %d has no game", existing.ID)
		}
		created, err := m.createGameRepo.FindCreatedGame(ctx, tx, *existing.GameID)
		if err != nil {
			return createGameAttempt{}, err
		}
		if created == nil {
			monitoring.Alert(ctx, "game create request references a game without editions")
			return createGameAttempt{}, fmt.Errorf("create game request %d references game %d, which has no edition", existing.ID, *existing.GameID)
		}
		return createGameAttempt{created: game.CreatedGame(*created), replayed: true}, nil
	}

	now := m.now().UTC().Truncate(time.Microsecond)
	newGame := internalrepo.NewGame{
		UUID:      m.newUUID(),
		OwnerUUID: ownerUUID,
		Name:      name,
		CreatedAt: now,
	}
	gameID, err := m.createGameRepo.CreateGame(ctx, tx, newGame)
	if err != nil {
		return createGameAttempt{}, err
	}
	editionUUID := m.newUUID()
	if err := m.createGameRepo.CreateEdition(ctx, tx, gameID, editionUUID, string(edition.Editing), template, now); err != nil {
		return createGameAttempt{}, err
	}
	if err := m.createGameRepo.CompleteCreateGameRequest(ctx, tx, requestID, gameID); err != nil {
		return createGameAttempt{}, err
	}
	// A copy credits its source in the same transaction, so a game never
	// exists without the provenance it owes (P05 3).
	if request.Provenance != nil {
		if _, err := m.createGameRepo.AppendProvenance(ctx, tx, gameID, *request.Provenance, now); err != nil {
			return createGameAttempt{}, err
		}
	}
	// The event leaves with the creation; delivery is asynchronous.
	event := game.GameCreatedEvent(ownerUUID, newGame.UUID, now)
	if err := m.queue.Enqueue(tx, txqueue.TypeAnalyticsEvent, event, time.Time{}, event.IdempotencyKey); err != nil {
		return createGameAttempt{}, err
	}
	if template != nil {
		copied := game.TemplateCopiedEvent(ownerUUID, newGame.UUID, template.GameUUID, now)
		if err := m.queue.Enqueue(tx, txqueue.TypeAnalyticsEvent, copied, time.Time{}, copied.IdempotencyKey); err != nil {
			return createGameAttempt{}, err
		}
	}
	return createGameAttempt{created: game.CreatedGame{
		GameUUID:           newGame.UUID,
		EditionVersionUUID: editionUUID,
		CreatedAt:          now,
	}}, nil
}

// checkCapacities applies the stricter of the capacities the caller passed
// and Game Management's own, against what the owner already uses.
func (m *Manager) checkCapacities(ctx context.Context, tx *gorm.DB, ownerUUID string, received game.Capacities) error {
	effective := quota.Effective(received)
	held, err := m.createGameRepo.CountOwnedGames(ctx, tx, ownerUUID)
	if err != nil {
		return err
	}
	since := m.now().UTC().AddDate(0, 0, -effective.WindowDays)
	creations, err := m.createGameRepo.CountCreationsSince(ctx, tx, ownerUUID, since)
	if err != nil {
		return err
	}
	logging.LogFields(ctx,
		logging.Field("games_held", held), logging.Field("creations_in_window", creations),
		logging.Field("capacity_games", effective.SavedGames), logging.Field("capacity_creations", effective.CreationsPerWindow),
	)
	return quota.Refusal(effective, held, creations)
}
