package publication

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/utils"
)

const (
	blockAction   = "block"
	unblockAction = "unblock"
)

// ApplyBlock executes the block an administrator decided, or lifts it.
// While it lasts nobody starts a Session of the game, its owner included,
// nothing is submitted for review and no copy is made; the Sessions already
// running carry on. Lifting it restores exactly what it removed, and the
// same measure executes once however often it is retried.
func (m *Manager) ApplyBlock(ctx context.Context, gameUUID string, blocked bool, reasonCode string, measureUUID string) (game.AppliedBlock, error) {
	defer logging.Step(ctx, "game.apply_block").Close()

	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return notFoundBlock(ctx), nil
	}
	measure, err := uuid.Parse(measureUUID)
	if err != nil {
		return game.AppliedBlock{}, fmt.Errorf("the measure is not a valid UUID")
	}
	if blocked && reasonCode == "" {
		return game.AppliedBlock{}, fmt.Errorf("a block needs the reason its owner is shown")
	}
	applied, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (game.AppliedBlock, error) {
		return m.applyBlockInTx(ctx, tx, parsedGame.String(), blocked, reasonCode, measure.String())
	})
	if err != nil {
		return game.AppliedBlock{}, err
	}
	blocksAppliedTotal.Inc(ctx, blockOutcomeLabel.Value(string(applied.Outcome)))
	logging.LogFields(ctx, logging.Field("game_block_outcome", string(applied.Outcome)))
	return applied, nil
}

func (m *Manager) applyBlockInTx(ctx context.Context, tx *gorm.DB, gameUUID string, blocked bool, reasonCode string, measureUUID string) (game.AppliedBlock, error) {
	owned, err := m.repo.LockGame(ctx, tx, gameUUID)
	if err != nil {
		return game.AppliedBlock{}, err
	}
	if owned == nil {
		return game.AppliedBlock{Outcome: game.BlockNotFound}, nil
	}
	executed, err := m.repo.FindBlockByMeasure(ctx, tx, measureUUID)
	if err != nil {
		return game.AppliedBlock{}, err
	}
	if executed {
		return game.AppliedBlock{Outcome: game.BlockUnchanged, Blocked: owned.BlockedAt != nil, OwnerUUID: owned.OwnerUUID}, nil
	}
	if (owned.BlockedAt != nil) == blocked {
		return game.AppliedBlock{Outcome: game.BlockUnchanged, Blocked: blocked, OwnerUUID: owned.OwnerUUID}, nil
	}
	at := m.now().UTC().Truncate(time.Microsecond)
	var mark *time.Time
	var reason *string
	action := unblockAction
	recorded := reasonCode
	if blocked {
		mark, reason, action = &at, &reasonCode, blockAction
	} else if owned.BlockedReasonCode != nil {
		recorded = *owned.BlockedReasonCode
	}
	if err := m.repo.SetBlocked(ctx, tx, owned.ID, mark, reason, at); err != nil {
		return game.AppliedBlock{}, err
	}
	if err := m.repo.RecordBlock(ctx, tx, owned.ID, action, recorded, measureUUID, at); err != nil {
		return game.AppliedBlock{}, err
	}
	if blocked {
		waiting, err := m.repo.FindSubmitted(ctx, tx, owned.ID, string(game.PublicationSubmitted))
		if err != nil {
			return game.AppliedBlock{}, err
		}
		if waiting != nil {
			if err := m.movePublication(ctx, tx, waiting.ID, game.PublicationSubmitted, game.PublicationCancelled, "", "", at); err != nil {
				return game.AppliedBlock{}, err
			}
		}
	}
	// A blocked game is shown to nobody while the block lasts; the
	// approval record and the owner's own offering are left untouched, so
	// lifting the block puts back exactly what it removed.
	return game.AppliedBlock{Outcome: game.BlockApplied, Blocked: blocked, OwnerUUID: owned.OwnerUUID}, nil
}

func notFoundBlock(ctx context.Context) game.AppliedBlock {
	logging.LogFields(ctx, logging.Field("game_block_outcome", string(game.BlockNotFound)))
	return game.AppliedBlock{Outcome: game.BlockNotFound}
}
