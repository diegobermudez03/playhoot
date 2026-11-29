// Package checkownership authorizes the owner of a Game with no further
// condition, unlike findeditableversion, which also needs an open edition.
package checkownership

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
)

//go:generate mockgen -package=checkownership -destination=service_mock_test.go . repoAPI

// repoAPI is the persistence the ownership check reads.
type repoAPI interface {
	FindOwnedGame(ctx context.Context, gameUUID string) (*OwnedGame, error)
}

// OwnedGame is what deciding ownership reads: who owns the Game and the
// version its new Sessions use.
type OwnedGame struct {
	OwnerUUID         string
	ChosenVersionUUID *string
}

// Service is Game Management's ownership-check use case.
type Service struct {
	repo repoAPI
}

// New constructs a Service reading from db.
func New(db *gorm.DB) *Service {
	return &Service{repo: &repo{db: db}}
}

// CheckOwnership answers whether userUUID owns gameUUID, with the version
// the Game's new Sessions use. A Game that does not exist, was deleted or
// belongs to someone else is simply not found.
func (s *Service) CheckOwnership(ctx context.Context, gameUUID string, userUUID string) (game.Ownership, error) {
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return game.Ownership{Outcome: game.OwnershipNotFound}, nil
	}
	owner, err := uuid.Parse(userUUID)
	if err != nil {
		return game.Ownership{Outcome: game.OwnershipNotFound}, nil
	}
	found, err := s.repo.FindOwnedGame(ctx, parsedGame.String())
	if err != nil {
		return game.Ownership{}, err
	}
	if found == nil {
		return game.Ownership{Outcome: game.OwnershipNotFound}, nil
	}
	recorded, err := uuid.Parse(found.OwnerUUID)
	if err != nil || recorded != owner {
		return game.Ownership{Outcome: game.OwnershipNotFound}, nil
	}
	answer := game.Ownership{Outcome: game.OwnershipFound}
	if found.ChosenVersionUUID != nil {
		answer.ChosenVersionUUID = *found.ChosenVersionUUID
	}
	logging.LogFields(ctx, logging.Field("game_owned", true))
	return answer, nil
}

type repo struct {
	db *gorm.DB
}

// FindOwnedGame returns gameUUID's owner and chosen version, or nil when
// there is no such Game or it was deleted.
func (r *repo) FindOwnedGame(ctx context.Context, gameUUID string) (*OwnedGame, error) {
	var found []OwnedGame
	if err := r.db.WithContext(ctx).Raw(`
		SELECT owner_uuid, chosen_version_uuid FROM games WHERE uuid = ? AND deleted_at IS NULL
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the game's owner: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}
