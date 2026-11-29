package quota

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/diegobermudez03/playhoot/game"
)

func TestEffectiveTakesTheStricterOfBoth(t *testing.T) {
	tests := map[string]struct {
		received game.Capacities
		expected game.Capacities
	}{
		"a plan stricter than Game's own wins": {
			received: game.Capacities{SavedGames: 3, CreationsPerWindow: 2, WindowDays: 30},
			expected: game.Capacities{SavedGames: 3, CreationsPerWindow: 2, WindowDays: 30},
		},
		"a plan more generous than Game's own does not": {
			received: game.Capacities{SavedGames: 100000, CreationsPerWindow: 100000, WindowDays: 1},
			expected: Own,
		},
		"no plan answer leaves Game Management's own": {
			received: game.Capacities{},
			expected: Own,
		},
		"a longer window counts more creations, so it is the stricter one": {
			received: game.Capacities{SavedGames: 5, CreationsPerWindow: 5, WindowDays: 90},
			expected: game.Capacities{SavedGames: 5, CreationsPerWindow: 5, WindowDays: 90},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.expected, Effective(tc.received))
		})
	}
}

func TestRefusalNamesWhichCapacityRanOut(t *testing.T) {
	free := game.Capacities{SavedGames: 3, CreationsPerWindow: 2, WindowDays: 30}

	require.NoError(t, Refusal(free, 2, 1))
	require.ErrorIs(t, Refusal(free, 3, 0), game.ErrGameLimitReached)
	require.ErrorIs(t, Refusal(free, 0, 2), game.ErrCreationLimitReached)
	// The holding limit is answered first: it is the one a person can free
	// by deleting a game.
	require.ErrorIs(t, Refusal(free, 3, 2), game.ErrGameLimitReached)
}
