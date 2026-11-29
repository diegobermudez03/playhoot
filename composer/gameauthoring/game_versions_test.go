package gameauthoring

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/play/versions"
)

func TestListGameVersions(t *testing.T) {
	ctx := context.Background()
	const previousVersionUUID = "33333333-0000-4000-8000-000000000003"
	createdAt := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	history := []versions.Version{
		{UUID: testVersionUUID, Status: versions.VersionDraft, Revision: 4, CreatedAt: createdAt},
		{UUID: previousVersionUUID, Status: versions.VersionExecutable, Revision: 3, Languages: []string{"es"}, CreatedAt: createdAt, ExecutableAt: createdAt},
	}

	t.Run("the owner sees every version and which one new sessions use", func(t *testing.T) {
		m, deps := newTestManager(t)
		gomock.InOrder(
			deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(game.Ownership{Outcome: game.OwnershipFound, ChosenVersionUUID: previousVersionUUID}, nil),
			deps.versions.EXPECT().ListVersions(ctx, testGameUUID).Return(history, nil),
		)

		read, err := m.ListGameVersions(ctx, testUserUUID, testGameUUID)

		require.NoError(t, err)
		require.Equal(t, GameVersionsRead, read.Outcome)
		require.Equal(t, previousVersionUUID, read.ChosenVersionUUID)
		require.Len(t, read.Versions, 2)
		require.False(t, read.Versions[0].ChosenForNewSessions)
		require.True(t, read.Versions[1].ChosenForNewSessions)
	})

	t.Run("an unavailable game marks no version as chosen", func(t *testing.T) {
		m, deps := newTestManager(t)
		deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(game.Ownership{Outcome: game.OwnershipFound}, nil)
		deps.versions.EXPECT().ListVersions(ctx, testGameUUID).Return(history, nil)

		read, err := m.ListGameVersions(ctx, testUserUUID, testGameUUID)

		require.NoError(t, err)
		require.Empty(t, read.ChosenVersionUUID)
		for _, version := range read.Versions {
			require.False(t, version.ChosenForNewSessions)
		}
	})

	t.Run("only the owner sees the history", func(t *testing.T) {
		m, deps := newTestManager(t)
		deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(game.Ownership{Outcome: game.OwnershipNotFound}, nil)

		read, err := m.ListGameVersions(ctx, testUserUUID, testGameUUID)

		require.NoError(t, err)
		require.Equal(t, GameVersionsReadResult{Outcome: GameVersionsNotFound}, read)
	})

	t.Run("a failing read propagates", func(t *testing.T) {
		m, deps := newTestManager(t)
		deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(game.Ownership{Outcome: game.OwnershipFound}, nil)
		deps.versions.EXPECT().ListVersions(ctx, testGameUUID).Return(nil, errors.New("database down"))

		_, err := m.ListGameVersions(ctx, testUserUUID, testGameUUID)

		require.Error(t, err)
	})
}
