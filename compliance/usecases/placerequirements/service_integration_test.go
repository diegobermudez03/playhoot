package placerequirements

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/diegobermudez03/playhoot/compliance"
	rules "github.com/diegobermudez03/playhoot/compliance/internal/business/marketaccess"
	"github.com/diegobermudez03/playhoot/compliance/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// offered reports whether one function is offered in an answer.
func offered(t *testing.T, answer compliance.PlaceRequirements, function compliance.Function) compliance.PlaceRequirement {
	t.Helper()
	for _, requirement := range answer.Functions {
		if requirement.Function == function {
			return requirement
		}
	}
	t.Fatalf("the answer says nothing about %s", function)
	return compliance.PlaceRequirement{}
}

func TestReadPlaceRequirements(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenComplianceDB(t)
	service := New(db)

	t.Run("an open country answers its functions and its age", func(t *testing.T) {
		answer, err := service.ReadPlaceRequirements(ctx, "co", "")
		require.NoError(t, err)
		require.True(t, answer.Covered)
		require.False(t, answer.SubdivisionRequired)
		require.True(t, offered(t, answer, compliance.FunctionPublishGames).Offered)
		require.Positive(t, answer.ThresholdAge)
		require.Len(t, answer.Functions, len(compliance.Functions))
	})

	t.Run("a per-state country says a state is needed before answering", func(t *testing.T) {
		answer, err := service.ReadPlaceRequirements(ctx, "US", "")
		require.NoError(t, err)
		require.True(t, answer.Covered)
		require.True(t, answer.SubdivisionRequired)
		require.Empty(t, answer.Functions, "promising the country's rules could promise what a state does not offer")
	})

	t.Run("the same country with its state answers in full", func(t *testing.T) {
		withState, err := service.ReadPlaceRequirements(ctx, "US", "CA")
		require.NoError(t, err)
		require.True(t, withState.SubdivisionRequired)
		require.Len(t, withState.Functions, len(compliance.Functions))
	})

	t.Run("a place the matrix does not cover answers the default", func(t *testing.T) {
		answer, err := service.ReadPlaceRequirements(ctx, "ZZ", "")
		require.NoError(t, err)
		require.False(t, answer.Covered)
		require.Equal(t, rules.DefaultThreshold, answer.ThresholdAge)
		for _, requirement := range answer.Functions {
			require.False(t, requirement.Offered, string(requirement.Function)+" is not offered where nothing is")
		}
	})

	t.Run("a malformed place answers the default without reading anything", func(t *testing.T) {
		answer, err := service.ReadPlaceRequirements(ctx, "not a country", "")
		require.NoError(t, err)
		require.False(t, answer.Covered)
		require.Empty(t, answer.Functions)
		require.Equal(t, rules.DefaultThreshold, answer.ThresholdAge)
	})
}
