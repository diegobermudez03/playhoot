package playlifecycle

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/game"
	sessionpkg "github.com/diegobermudez03/playhoot/play/session"
)

func TestCreateSession(t *testing.T) {
	type dependencies struct {
		games    *MockplayableVersionResolver
		sessions *MocksessionCreator
	}
	type test struct {
		ctx            context.Context
		userUUID       string
		gameUUID       string
		idempotencyKey string

		expectedResult  sessionpkg.CreateSessionResult
		expectErr       bool
		expectedErrorIs error
	}

	const (
		userUUID = "0f8fad5b-d9cb-469f-a165-70867728950e"
		gameUUID = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
		key      = "key-1"
	)
	const versionUUID = "8ab1f3c2-7f22-4c6f-9d5e-2c1a0b4f6e11"
	playable := game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: versionUUID}
	unavailable := game.PlayableVersion{Outcome: game.PlayableUnavailable}
	expiresAt := time.Date(2026, 10, 15, 12, 30, 0, 0, time.UTC)
	created := sessionpkg.CreateSessionResult{
		Outcome:     sessionpkg.CreateSessionCreated,
		SessionUUID: "session-1",
		JoinCode:    "ABC123",
		ExpiresAt:   expiresAt,
	}

	tests := map[string]func(t *testing.T, deps dependencies) test{
		"session_created_when_game_is_playable": func(t *testing.T, deps dependencies) test {
			ctx := context.Background()
			deps.games.EXPECT().ResolvePlayableVersion(ctx, gameUUID, userUUID).Return(playable, nil)
			deps.sessions.EXPECT().CreateSession(ctx, userUUID, gameUUID, versionUUID, key).Return(created, nil)
			return test{
				ctx: ctx, userUUID: userUUID, gameUUID: gameUUID, idempotencyKey: key,
				expectedResult: created,
			}
		},
		"an_unavailable_game_does_not_create_a_session": func(t *testing.T, deps dependencies) test {
			ctx := context.Background()
			deps.games.EXPECT().ResolvePlayableVersion(ctx, gameUUID, userUUID).Return(unavailable, nil)
			return test{
				ctx: ctx, userUUID: userUUID, gameUUID: gameUUID, idempotencyKey: key,
				expectedResult: sessionpkg.CreateSessionResult{Outcome: sessionpkg.CreateSessionGameUnavailable},
			}
		},
		"resolving_the_playable_version_fails": func(t *testing.T, deps dependencies) test {
			ctx := context.Background()
			deps.games.EXPECT().ResolvePlayableVersion(ctx, gameUUID, userUUID).Return(game.PlayableVersion{}, errors.New("game store down"))
			return test{
				ctx: ctx, userUUID: userUUID, gameUUID: gameUUID, idempotencyKey: key,
				expectErr: true,
			}
		},
		"session_declines_the_game": func(t *testing.T, deps dependencies) test {
			ctx := context.Background()
			declined := sessionpkg.CreateSessionResult{Outcome: sessionpkg.CreateSessionGameUnavailable}
			deps.games.EXPECT().ResolvePlayableVersion(ctx, gameUUID, userUUID).Return(playable, nil)
			deps.sessions.EXPECT().CreateSession(ctx, userUUID, gameUUID, versionUUID, key).Return(declined, nil)
			return test{
				ctx: ctx, userUUID: userUUID, gameUUID: gameUUID, idempotencyKey: key,
				expectedResult: declined,
			}
		},
		"session_reports_idempotency_conflict": func(t *testing.T, deps dependencies) test {
			ctx := context.Background()
			deps.games.EXPECT().ResolvePlayableVersion(ctx, gameUUID, userUUID).Return(playable, nil)
			deps.sessions.EXPECT().CreateSession(ctx, userUUID, gameUUID, versionUUID, key).Return(sessionpkg.CreateSessionResult{}, sessionpkg.ErrIdempotencyConflict)
			return test{
				ctx: ctx, userUUID: userUUID, gameUUID: gameUUID, idempotencyKey: key,
				expectErr: true, expectedErrorIs: sessionpkg.ErrIdempotencyConflict,
			}
		},
		"session_creation_fails": func(t *testing.T, deps dependencies) test {
			ctx := context.Background()
			deps.games.EXPECT().ResolvePlayableVersion(ctx, gameUUID, userUUID).Return(playable, nil)
			deps.sessions.EXPECT().CreateSession(ctx, userUUID, gameUUID, versionUUID, key).Return(sessionpkg.CreateSessionResult{}, errors.New("database down"))
			return test{
				ctx: ctx, userUUID: userUUID, gameUUID: gameUUID, idempotencyKey: key,
				expectErr: true,
			}
		},
	}

	for name, setup := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			deps := dependencies{
				games:    NewMockplayableVersionResolver(ctrl),
				sessions: NewMocksessionCreator(ctrl),
			}
			tc := setup(t, deps)

			result, err := New(deps.games, deps.sessions).CreateSession(tc.ctx, tc.userUUID, tc.gameUUID, tc.idempotencyKey)

			if tc.expectErr {
				require.Error(t, err)
				if tc.expectedErrorIs != nil {
					require.ErrorIs(t, err, tc.expectedErrorIs)
				}
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.expectedResult, result)
		})
	}
}
