package publication

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/utils"
)

// DeleteGame deletes one game its owner asks to be rid of. It is not a
// withdrawal and not a block: the game leaves every list, while the
// Sessions already running and other people's replays carry on, and copies
// made from it stay independent. A combination still waiting is cancelled
// with it.
func (m *Manager) DeleteGame(ctx context.Context, ownerUUID string, gameUUID string) (game.Deletion, error) {
	defer logging.Step(ctx, "game.delete_game").Close()

	owner, err := uuid.Parse(ownerUUID)
	if err != nil {
		return game.Deletion{Outcome: game.GameDeletionNotFound}, nil
	}
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return game.Deletion{Outcome: game.GameDeletionNotFound}, nil
	}
	deleted, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (game.Deletion, error) {
		owned, err := m.repo.LockGame(ctx, tx, parsedGame.String())
		if err != nil {
			return game.Deletion{}, err
		}
		if owned == nil || owned.OwnerUUID != owner.String() {
			return game.Deletion{Outcome: game.GameDeletionNotFound}, nil
		}
		if owned.DeletedAt != nil {
			return game.Deletion{Outcome: game.GameAlreadyDeleted}, nil
		}
		at := m.now().UTC().Truncate(time.Microsecond)
		if _, err := m.repo.DeleteGame(ctx, tx, owned.ID, at); err != nil {
			return game.Deletion{}, err
		}
		waiting, err := m.repo.FindSubmitted(ctx, tx, owned.ID, string(game.PublicationSubmitted))
		if err != nil {
			return game.Deletion{}, err
		}
		if waiting != nil {
			if err := m.movePublication(ctx, tx, waiting.ID, game.PublicationSubmitted, game.PublicationCancelled, "", "", at); err != nil {
				return game.Deletion{}, err
			}
		}
		return game.Deletion{Outcome: game.GameDeleted}, nil
	})
	if err != nil {
		return game.Deletion{}, err
	}
	logging.LogFields(ctx, logging.Field("game_deletion_outcome", string(deleted.Outcome)))
	return deleted, nil
}
