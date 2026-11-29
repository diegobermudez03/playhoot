package gameauthoring

import (
	"context"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/plan"
)

// gameLister is Game Management's list of the games one person owns.
type gameLister interface {
	ListGames(ctx context.Context, ownerUUID string, filter game.MyGamesFilter) ([]game.GameSummary, error)
}

// userLimitReader is Plan's answer to what one account is entitled to.
type userLimitReader interface {
	GetUserLimits(ctx context.Context, userUUID string) (plan.Limits, error)
}

// MyGames is the account's own games next to what its plan allows, so the
// screen can say "X of Y games" without a second request. CapacitiesKnown
// is false when Plan could not answer: the list is still the truth, the
// capacity line is simply left out rather than guessed.
type MyGames struct {
	Games            []game.GameSummary
	CapacitiesKnown  bool
	SavedGames       int
	CreationsAllowed int
	WindowDays       int
}

// ReadMyGames answers userUUID's games that match filter, with the holding
// capacity of their plan.
func (m *Manager) ReadMyGames(ctx context.Context, userUUID string, filter game.MyGamesFilter) (MyGames, error) {
	defer logging.Step(ctx, "composer.my_games").Close()

	listed, err := m.games.ListGames(ctx, userUUID, filter)
	if err != nil {
		return MyGames{}, fmt.Errorf("listing the games: %s", err)
	}
	answer := MyGames{Games: listed}
	limits, err := m.limits.GetUserLimits(ctx, userUUID)
	if err != nil {
		// The games are what was asked for; the capacity line is the extra.
		logging.LogError(ctx, err)
		return answer, nil
	}
	answer.CapacitiesKnown = true
	answer.SavedGames, answer.CreationsAllowed, answer.WindowDays = limits.SavedGames, limits.CreationsPerWindow, limits.WindowDays
	logging.LogFields(ctx, logging.Field("games", len(listed)), logging.Field("capacity_games", answer.SavedGames))
	return answer, nil
}
