package gameauthoring

import (
	"context"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/play/versions"
)

//go:generate mockgen -package=gameauthoring -destination=game_versions_mock_test.go . gameOwnershipChecker,versionLister

// gameOwnershipChecker is Game Management's decision of whether a user owns
// a game, with the version its new Sessions use.
type gameOwnershipChecker interface {
	CheckOwnership(ctx context.Context, gameUUID string, userUUID string) (game.Ownership, error)
}

// versionLister is Play's history of a game's versions.
type versionLister interface {
	ListVersions(ctx context.Context, gameUUID string) ([]versions.Version, error)
}

// GameVersion is one version of a game as its owner sees it: what Play knows
// of its content, and what Game decided about it.
type GameVersion struct {
	versions.Version
	// ChosenForNewSessions is true for the version new Sessions use.
	ChosenForNewSessions bool
}

// GameVersionsOutcome is what ListGameVersions decided.
type GameVersionsOutcome string

const (
	// GameVersionsRead means the history is the answer.
	GameVersionsRead GameVersionsOutcome = "read"
	// GameVersionsNotFound means the user owns no game with that uuid.
	GameVersionsNotFound GameVersionsOutcome = "not_found"
)

// GameVersionsRead is a game's version history as its owner sees it.
type GameVersionsReadResult struct {
	Outcome  GameVersionsOutcome
	Versions []GameVersion
	// ChosenVersionUUID is the version new Sessions use; empty means the
	// game is unavailable.
	ChosenVersionUUID string
}

// ListGameVersions answers userUUID's game gameUUID's version history, each
// version with the condition it is in, so returning to a previous one is an
// informed choice. Only the owner sees it.
func (m *Manager) ListGameVersions(ctx context.Context, userUUID string, gameUUID string) (GameVersionsReadResult, error) {
	defer logging.Step(ctx, "composer.list_game_versions").Close()

	owned, err := m.owners.CheckOwnership(ctx, gameUUID, userUUID)
	if err != nil {
		return GameVersionsReadResult{}, fmt.Errorf("checking the game's owner: %s", err)
	}
	switch owned.Outcome {
	case game.OwnershipFound:
	case game.OwnershipNotFound:
		return GameVersionsReadResult{Outcome: GameVersionsNotFound}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown ownership outcome")
		return GameVersionsReadResult{}, fmt.Errorf("unknown ownership outcome %q", owned.Outcome)
	}
	listed, err := m.versions.ListVersions(ctx, gameUUID)
	if err != nil {
		return GameVersionsReadResult{}, fmt.Errorf("listing the game's versions: %s", err)
	}
	history := make([]GameVersion, len(listed))
	for i, version := range listed {
		history[i] = GameVersion{
			Version:              version,
			ChosenForNewSessions: owned.ChosenVersionUUID != "" && version.UUID == owned.ChosenVersionUUID,
		}
	}
	return GameVersionsReadResult{Outcome: GameVersionsRead, Versions: history, ChosenVersionUUID: owned.ChosenVersionUUID}, nil
}
