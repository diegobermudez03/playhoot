package playlifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	sessionpkg "github.com/diegobermudez03/playhoot/play/session"
)

//go:generate mockgen -package=playlifecycle -destination=create_session_mock_test.go . playableVersionResolver,sessionCreator

// playableVersionResolver is this operation's narrow dependency on Game
// Management: whether a Game can be played by a given user and, when it
// can, which version their Session pins. A Game that does not exist and one
// that is not available to the user are both simply unavailable.
type playableVersionResolver interface {
	ResolvePlayableVersion(ctx context.Context, gameUUID string, userUUID string) (game.PlayableVersion, error)
}

// sessionCreator is this operation's narrow dependency on the Session
// domain: the durable creation of a Session in LOBBY pinned to the version
// Game Management resolved. The Session domain owns idempotency, so it
// receives the key and reports a reused key with a different request as
// sessionpkg.ErrIdempotencyConflict.
type sessionCreator interface {
	CreateSession(ctx context.Context, userUUID string, gameUUID string, versionUUID string, idempotencyKey string) (sessionpkg.CreateSessionResult, error)
}

// CreateSession creates a Session for userUUID from gameUUID on the version
// Game Management says they play: the owner's chosen version, or the one
// offered publicly to anyone else. A Game nobody may play now is reported
// as unavailable.
func (m *Manager) CreateSession(ctx context.Context, userUUID string, gameUUID string, idempotencyKey string) (sessionpkg.CreateSessionResult, error) {
	step := logging.Step(ctx, "orchestrator.create_session")
	defer step.Close()

	playable, err := m.games.ResolvePlayableVersion(ctx, gameUUID, userUUID)
	if err != nil {
		return sessionpkg.CreateSessionResult{}, fmt.Errorf("resolving the playable version: %s", err)
	}
	logging.LogFields(ctx, logging.Field("playable_outcome", string(playable.Outcome)))
	switch playable.Outcome {
	case game.PlayableFound:
		if playable.VersionUUID == "" {
			monitoring.Alert(ctx, "game management resolved a playable game without its version")
			return sessionpkg.CreateSessionResult{}, fmt.Errorf("game %s is playable without a version", gameUUID)
		}
	case game.PlayableUnavailable:
		return sessionpkg.CreateSessionResult{Outcome: sessionpkg.CreateSessionGameUnavailable}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown playable outcome")
		return sessionpkg.CreateSessionResult{}, fmt.Errorf("unknown playable outcome %q", playable.Outcome)
	}

	created, err := m.sessions.CreateSession(ctx, userUUID, gameUUID, playable.VersionUUID, idempotencyKey)
	if err != nil {
		if errors.Is(err, sessionpkg.ErrIdempotencyConflict) {
			return sessionpkg.CreateSessionResult{}, err
		}
		return sessionpkg.CreateSessionResult{}, fmt.Errorf("creating session: %s", err)
	}
	return created, nil
}
