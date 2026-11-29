package gameauthoring

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/plan"
)

func TestMyGamesAnswersTheGamesAndTheCapacityLine(t *testing.T) {
	ctx := context.Background()
	manager, deps := newTestManager(t)
	filter := game.MyGamesFilter{Text: "quiz"}
	listed := []game.GameSummary{{GameUUID: testGameUUID, Name: "Quiz", Offered: true}}
	deps.games.EXPECT().ListGames(ctx, testUserUUID, filter).Return(listed, nil)
	deps.limits.EXPECT().GetUserLimits(ctx, testUserUUID).
		Return(plan.Limits{SavedGames: 3, CreationsPerWindow: 2, WindowDays: 30}, nil)

	read, err := manager.ReadMyGames(ctx, testUserUUID, filter)

	require.NoError(t, err)
	require.Equal(t, MyGames{
		Games: listed, CapacitiesKnown: true, SavedGames: 3, CreationsAllowed: 2, WindowDays: 30,
	}, read)
}

// The games are what was asked for; the capacity line is the extra. A plan
// that cannot answer leaves it out rather than inventing a number.
func TestMyGamesAnswersWithoutCapacitiesWhenPlanIsSilent(t *testing.T) {
	ctx := context.Background()
	manager, deps := newTestManager(t)
	listed := []game.GameSummary{{GameUUID: testGameUUID, Name: "Quiz"}}
	deps.games.EXPECT().ListGames(ctx, testUserUUID, game.MyGamesFilter{}).Return(listed, nil)
	deps.limits.EXPECT().GetUserLimits(ctx, testUserUUID).Return(plan.Limits{}, errors.New("plan down"))

	read, err := manager.ReadMyGames(ctx, testUserUUID, game.MyGamesFilter{})

	require.NoError(t, err)
	require.Equal(t, listed, read.Games)
	require.False(t, read.CapacitiesKnown)
}

func TestMyGamesPropagatesAFailedList(t *testing.T) {
	ctx := context.Background()
	manager, deps := newTestManager(t)
	deps.games.EXPECT().ListGames(ctx, testUserUUID, game.MyGamesFilter{}).Return(nil, errors.New("database down"))

	_, err := manager.ReadMyGames(ctx, testUserUUID, game.MyGamesFilter{})

	require.Error(t, err)
}
