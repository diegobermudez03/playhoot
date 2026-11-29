package gamepublication

import (
	"context"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
)

// WithdrawOutcome is what unpublishing, republishing or deleting decided.
type WithdrawOutcome string

const (
	// WithdrawDone means the act happened, or had already happened.
	WithdrawDone WithdrawOutcome = "done"
	// WithdrawNotFound means the caller owns no game with that uuid.
	WithdrawNotFound WithdrawOutcome = "not_found"
	// WithdrawNoApproval means there is nothing approved to offer again.
	WithdrawNoApproval WithdrawOutcome = "no_approval"
	// WithdrawBlocked means an administrative block is in force, so the
	// game cannot be offered again until it is lifted.
	WithdrawBlocked WithdrawOutcome = "blocked"
)

// Withdrawal is what one of the three ways out decided.
type Withdrawal struct {
	Outcome WithdrawOutcome
	// Offered is whether Discovery shows the game afterwards.
	Offered bool
}

// SetGameOffering takes userUUID's game out of Discovery, or offers the
// approved combination there again. Neither touches the approval record, so
// putting back an unchanged, already approved combination needs no new
// review; private use and the Sessions already running carry on either way.
func (m *Manager) SetGameOffering(ctx context.Context, userUUID string, gameUUID string, offered bool) (Withdrawal, error) {
	defer logging.Step(ctx, "orchestrator.set_game_offering").Close()

	decided, err := m.games.SetOffering(ctx, userUUID, gameUUID, offered)
	if err != nil {
		return Withdrawal{}, fmt.Errorf("changing what the game offers: %s", err)
	}
	switch decided.Outcome {
	case game.OfferingChanged, game.OfferingUnchanged:
	case game.OfferingNotFound:
		return Withdrawal{Outcome: WithdrawNotFound}, nil
	case game.OfferingNoApproval:
		return Withdrawal{Outcome: WithdrawNoApproval}, nil
	case game.OfferingBlocked:
		return Withdrawal{Outcome: WithdrawBlocked}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown offering outcome")
		return Withdrawal{}, fmt.Errorf("unknown offering outcome %q", decided.Outcome)
	}
	// Taking the game out of Discovery withdraws a request still waiting
	// with it; there is nothing left for a reviewer to decide.
	if !offered {
		if _, err := m.reviews.CancelReview(ctx, gameUUID); err != nil {
			return Withdrawal{}, fmt.Errorf("cancelling the pending review: %s", err)
		}
	}
	return Withdrawal{Outcome: WithdrawDone, Offered: decided.Offered}, nil
}

// DeleteGame deletes one game of userUUID's. It is neither a withdrawal nor
// a block: the game leaves every list, while the Sessions already running,
// other people's replays and the copies made from it are untouched.
func (m *Manager) DeleteGame(ctx context.Context, userUUID string, gameUUID string) (Withdrawal, error) {
	defer logging.Step(ctx, "orchestrator.delete_game").Close()

	deleted, err := m.games.DeleteGame(ctx, userUUID, gameUUID)
	if err != nil {
		return Withdrawal{}, fmt.Errorf("deleting the game: %s", err)
	}
	switch deleted.Outcome {
	case game.GameDeleted, game.GameAlreadyDeleted:
	case game.GameDeletionNotFound:
		return Withdrawal{Outcome: WithdrawNotFound}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown deletion outcome")
		return Withdrawal{}, fmt.Errorf("unknown deletion outcome %q", deleted.Outcome)
	}
	if _, err := m.reviews.CancelReview(ctx, gameUUID); err != nil {
		return Withdrawal{}, fmt.Errorf("cancelling the pending review: %s", err)
	}
	return Withdrawal{Outcome: WithdrawDone}, nil
}
