package gameauthoring

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/plan"
)

//go:generate mockgen -package=gameauthoring -destination=create_game_mock_test.go . gameCreator,editableVersionFinder,draftWriter,userLimitReader

// gameCreator is Game Management's creation of an unpublished game with its
// first edition, idempotent per owner and key.
type gameCreator interface {
	CreateGame(ctx context.Context, request game.CreateGameRequest) (game.CreatedGame, error)
}

// userLimitReader is Plan's answer to what one account is entitled to.
type userLimitReader interface {
	GetUserLimits(ctx context.Context, userUUID string) (plan.Limits, error)
}

// draftWriter is Play's version being built: its creation, under the uuid
// Game Management chose for the edition, and its changes.
type draftWriter interface {
	CreateDraftVersion(ctx context.Context, gameUUID string, versionUUID string, start versions.DraftStart) (versions.DraftVersion, error)
	ApplyChanges(ctx context.Context, versionUUID string, change versions.DraftChange) (versions.DraftChangeResult, error)
	RestoreRevision(ctx context.Context, versionUUID string, revision int64, baseRevision int64, idempotencyKey string, origin string) (versions.DraftChangeResult, error)
	ApplyTemplate(ctx context.Context, versionUUID string, template versions.DraftTemplate, baseRevision int64, idempotencyKey string, origin string) (versions.DraftChangeResult, error)
	UploadAsset(ctx context.Context, versionUUID string, key string, content io.Reader, idempotencyKey string, origin string) (versions.DraftAssetResult, error)
	RemoveAsset(ctx context.Context, versionUUID string, key string, idempotencyKey string, origin string) (versions.DraftAssetResult, error)
}

// CreatedGame is a new game with its version being built, at its first
// revision.
type CreatedGame struct {
	GameUUID    string
	VersionUUID string
	Revision    int64
}

// CreateGame gates the caller on the market matrix (approximateCountry is
// what their address suggests), creates their game in Game Management, then
// its version being built in Play: the starter project, or a copy of
// templateGameUUID. Idempotent per key.
func (m *Manager) CreateGame(ctx context.Context, userUUID string, name string, idempotencyKey string, templateGameUUID string, approximateCountry string) (CreatedGame, error) {
	defer logging.Step(ctx, "orchestrator.create_game").Close()

	if err := m.market.Require(ctx, userUUID, compliance.FunctionCreateGames, approximateCountry); err != nil {
		return CreatedGame{}, err
	}

	// What the plan allows travels with the creation; Game Management
	// counts for itself and applies the stricter of the two.
	limits, err := m.limits.GetUserLimits(ctx, userUUID)
	if err != nil {
		return CreatedGame{}, fmt.Errorf("reading the capacities: %s", err)
	}

	request := game.CreateGameRequest{
		OwnerUUID: userUUID, Name: name, IdempotencyKey: idempotencyKey,
		Capacities: game.Capacities{
			SavedGames: limits.SavedGames, CreationsPerWindow: limits.CreationsPerWindow, WindowDays: limits.WindowDays,
		},
	}
	start := versions.DraftStart{}
	if templateGameUUID != "" {
		source, found, err := m.templateCopy(ctx, templateGameUUID)
		if err != nil {
			return CreatedGame{}, err
		}
		request.Template = &source
		request.Provenance = &found
		start = versions.DraftStart{FromVersionUUID: source.VersionUUID, TemplateGameUUID: source.GameUUID}
	}
	created, err := m.games.CreateGame(ctx, request)
	if err != nil {
		if errors.Is(err, game.ErrInvalidCard) || errors.Is(err, game.ErrIdempotencyConflict) ||
			errors.Is(err, game.ErrGameLimitReached) || errors.Is(err, game.ErrCreationLimitReached) {
			return CreatedGame{}, err
		}
		return CreatedGame{}, fmt.Errorf("creating the game: %s", err)
	}
	logging.LogFields(ctx, logging.Field("game_uuid", created.GameUUID), logging.Field("version_uuid", created.EditionVersionUUID))

	draft, err := m.createDraft(ctx, created.GameUUID, created.EditionVersionUUID, start)
	if err != nil {
		return CreatedGame{}, err
	}
	return CreatedGame{GameUUID: created.GameUUID, VersionUUID: created.EditionVersionUUID, Revision: draft.Revision}, nil
}
