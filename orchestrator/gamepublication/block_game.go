package gamepublication

import (
	"context"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/monitoring"
)

// BlockOutcome is what blocking or unblocking a game decided.
type BlockOutcome string

const (
	// BlockDone means the game is blocked, or the block was lifted.
	BlockDone BlockOutcome = "done"
	// BlockUnchanged means it was already in that state.
	BlockUnchanged BlockOutcome = "unchanged"
	// BlockGameNotFound means no game has that uuid.
	BlockGameNotFound BlockOutcome = "not_found"
)

// BlockRequest is the measure an administrator asks for. ReasonCode is the
// kind the owner is shown, worded as a restriction of the service; Note is
// internal and never shown to anyone outside.
type BlockRequest struct {
	AdminUUID      string
	GameUUID       string
	Blocked        bool
	ReasonCode     string
	Note           string
	IdempotencyKey string
}

// BlockResult is what the measure decided.
type BlockResult struct {
	Outcome BlockOutcome
	// MeasureUUID is the decision on record.
	MeasureUUID string
}

// BlockGame records the measure and executes it on the game: while a block
// lasts nobody starts a Session of it, its owner included, nothing can be
// submitted for review and no copy can be made, and the Sessions already
// running are not interrupted. The owner is told, as a restriction of the
// service. Lifting a block is a new measure, never an erasure of the first.
func (m *Manager) BlockGame(ctx context.Context, request BlockRequest) (BlockResult, error) {
	defer logging.Step(ctx, "orchestrator.block_game").Close()

	found, err := m.games.FindGameForAdmin(ctx, request.GameUUID)
	if err != nil {
		return BlockResult{}, fmt.Errorf("reading the game: %s", err)
	}
	if found == nil {
		return BlockResult{Outcome: BlockGameNotFound}, nil
	}
	kind := moderation.MeasureUnblockGame
	if request.Blocked {
		kind = moderation.MeasureBlockGame
	}
	measure, err := m.measures.RecordMeasure(ctx, moderation.MeasureRequest{
		Kind: kind, SubjectKind: moderation.SubjectGame, SubjectUUID: request.GameUUID,
		SubjectOwnerUUID: found.OwnerUUID, ReasonCode: request.ReasonCode, Note: request.Note,
		DecidedByUserUUID: request.AdminUUID, IdempotencyKey: request.IdempotencyKey,
	})
	if err != nil {
		return BlockResult{}, fmt.Errorf("recording the measure: %s", err)
	}
	applied, err := m.games.ApplyBlock(ctx, request.GameUUID, request.Blocked, request.ReasonCode, measure.UUID)
	if err != nil {
		return BlockResult{}, fmt.Errorf("executing the measure: %s", err)
	}
	outcome := BlockDone
	switch applied.Outcome {
	case game.BlockApplied:
	case game.BlockUnchanged:
		outcome = BlockUnchanged
	case game.BlockNotFound:
		return BlockResult{Outcome: BlockGameNotFound, MeasureUUID: measure.UUID}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown block outcome")
		return BlockResult{}, fmt.Errorf("unknown block outcome %q", applied.Outcome)
	}
	if request.Blocked {
		if _, err := m.reviews.CancelReview(ctx, request.GameUUID); err != nil {
			return BlockResult{}, fmt.Errorf("cancelling the pending review: %s", err)
		}
	}
	logging.LogFields(ctx, logging.Field("measure_uuid", measure.UUID), logging.Field("block_outcome", string(outcome)))
	return BlockResult{Outcome: outcome, MeasureUUID: measure.UUID}, nil
}
