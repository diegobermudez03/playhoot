// Package resolveplayableversion decides whether a caller may start a
// Session of a Game and which version that Session pins.
package resolveplayableversion

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
)

//go:generate mockgen -package=resolveplayableversion -destination=service_mock_test.go . repoAPI

// repoAPI is the persistence the resolution reads.
type repoAPI interface {
	FindPlayable(ctx context.Context, gameUUID string) (*Playable, error)
}

// Playable is what deciding the playable version reads.
type Playable struct {
	OwnerUUID         string
	ChosenVersionUUID *string
	PublishedAt       *time.Time
}

// Service is Game Management's playable-version resolution.
type Service struct {
	repo repoAPI
}

// New constructs a Service reading from db.
func New(db *gorm.DB) *Service {
	return &Service{repo: &repo{db: db}}
}

// ResolvePlayableVersion answers the version userUUID's new Session of
// gameUUID pins: the owner plays the version they chose, anyone else only
// while the Game is public. Unknown, deleted and unchosen are all
// unavailable, deliberately not told apart. Being public is still the old
// published mark until the approved publication replaces it.
func (s *Service) ResolvePlayableVersion(ctx context.Context, gameUUID string, userUUID string) (game.PlayableVersion, error) {
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return unavailable(ctx), nil
	}
	found, err := s.repo.FindPlayable(ctx, parsedGame.String())
	if err != nil {
		return game.PlayableVersion{}, err
	}
	if found == nil || found.ChosenVersionUUID == nil || *found.ChosenVersionUUID == "" {
		return unavailable(ctx), nil
	}
	if !ownedBy(found.OwnerUUID, userUUID) && found.PublishedAt == nil {
		return unavailable(ctx), nil
	}
	logging.LogFields(ctx, logging.Field("playable_version_uuid", *found.ChosenVersionUUID))
	return game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: *found.ChosenVersionUUID}, nil
}

func unavailable(ctx context.Context) game.PlayableVersion {
	logging.LogFields(ctx, logging.Field("game_playable", false))
	return game.PlayableVersion{Outcome: game.PlayableUnavailable}
}

func ownedBy(ownerUUID string, userUUID string) bool {
	owner, ownerErr := uuid.Parse(ownerUUID)
	user, userErr := uuid.Parse(userUUID)
	return ownerErr == nil && userErr == nil && owner == user
}

type repo struct {
	db *gorm.DB
}

// FindPlayable returns gameUUID's resolution facts, or nil when there is no
// such Game or it was deleted.
func (r *repo) FindPlayable(ctx context.Context, gameUUID string) (*Playable, error) {
	var found []Playable
	if err := r.db.WithContext(ctx).Raw(`
		SELECT owner_uuid, chosen_version_uuid, published_at FROM games WHERE uuid = ? AND deleted_at IS NULL
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the game's playable version: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}
