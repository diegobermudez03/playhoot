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

// Playable is what deciding the playable version reads: whom the Game
// belongs to, the version its owner chose, the version of the approved
// combination everyone else gets, and whether a block is in force.
type Playable struct {
	OwnerUUID            string
	ChosenVersionUUID    *string
	OfferedVersionUUID   *string
	DiscoveryWithdrawnAt *time.Time
	BlockedAt            *time.Time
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
// gameUUID pins: its owner plays the version they chose, everyone else the
// approved combination the Game offers, and a block refuses them both.
// Unknown, deleted, unchosen and not offered are deliberately alike.
func (s *Service) ResolvePlayableVersion(ctx context.Context, gameUUID string, userUUID string) (game.PlayableVersion, error) {
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return unavailable(ctx), nil
	}
	found, err := s.repo.FindPlayable(ctx, parsedGame.String())
	if err != nil {
		return game.PlayableVersion{}, err
	}
	if found == nil || found.BlockedAt != nil {
		return unavailable(ctx), nil
	}
	playable := found.ChosenVersionUUID
	if !ownedBy(found.OwnerUUID, userUUID) {
		playable = found.OfferedVersionUUID
		if found.DiscoveryWithdrawnAt != nil {
			playable = nil
		}
	}
	if playable == nil || *playable == "" {
		return unavailable(ctx), nil
	}
	logging.LogFields(ctx, logging.Field("playable_version_uuid", *playable))
	return game.PlayableVersion{Outcome: game.PlayableFound, VersionUUID: *playable}, nil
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
		SELECT g.owner_uuid, g.chosen_version_uuid, p.version_uuid AS offered_version_uuid,
			g.discovery_withdrawn_at, g.blocked_at
		FROM games g LEFT JOIN game_publications p ON p.id = g.offered_publication_id
		WHERE g.uuid = ? AND g.deleted_at IS NULL
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the game's playable version: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}
