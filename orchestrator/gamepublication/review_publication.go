package gamepublication

import (
	"context"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/monitoring"
)

// ReviewOutcome is what ReviewPublication decided.
type ReviewOutcome string

const (
	// ReviewRecorded means the decision is in force and the creator will
	// be told.
	ReviewRecorded ReviewOutcome = "recorded"
	// ReviewMoot means the game was deleted or blocked while the request
	// waited, so there was nothing left to decide: the task and the
	// combination are cancelled, and approving never resurrects anything.
	ReviewMoot ReviewOutcome = "moot"
	// ReviewAlreadyDecided means the same decision was already recorded.
	ReviewAlreadyDecided ReviewOutcome = "already_decided"
	// ReviewConflict means the task holds another decision or was
	// cancelled.
	ReviewConflict ReviewOutcome = "conflict"
	// ReviewNotFound means no task has that uuid.
	ReviewNotFound ReviewOutcome = "not_found"
)

// ReviewResult is what deciding one review decided.
type ReviewResult struct {
	Outcome ReviewOutcome
	// Offered says whether Discovery shows the combination afterwards.
	Offered bool
}

// ReviewPublication records an administrator's decision on one submitted
// combination and lands it on the game: an approval recomputes what
// Discovery offers — the previously approved combination stops being shown
// only now — and a denial changes nothing public. The creator is told
// either way through the notice the decision leaves behind.
func (m *Manager) ReviewPublication(ctx context.Context, adminUUID string, reviewUUID string, approve bool, note string) (ReviewResult, error) {
	defer logging.Step(ctx, "orchestrator.review_publication").Close()

	task, err := m.reviews.FindReview(ctx, reviewUUID)
	if err != nil {
		return ReviewResult{}, fmt.Errorf("reading the review task: %s", err)
	}
	if task == nil {
		return ReviewResult{Outcome: ReviewNotFound}, nil
	}
	// A game that died or was blocked while the request waited leaves
	// nothing to decide, so the task is cancelled instead of decided.
	dead, err := m.gameIsGone(ctx, task.GameUUID)
	if err != nil {
		return ReviewResult{}, err
	}
	if dead {
		if _, err := m.reviews.CancelReview(ctx, task.GameUUID); err != nil {
			return ReviewResult{}, fmt.Errorf("cancelling the moot review: %s", err)
		}
		if _, err := m.games.ApplyReviewDecision(ctx, task.PublicationUUID, approve, note, adminUUID); err != nil {
			return ReviewResult{}, fmt.Errorf("cancelling the moot combination: %s", err)
		}
		return ReviewResult{Outcome: ReviewMoot}, nil
	}

	decision := moderation.Deny
	if approve {
		decision = moderation.Approve
	}
	decided, err := m.reviews.DecideReview(ctx, reviewUUID, decision, note, adminUUID)
	if err != nil {
		return ReviewResult{}, fmt.Errorf("recording the review decision: %s", err)
	}
	switch decided.Outcome {
	case moderation.ReviewDecided, moderation.ReviewAlreadyDecided:
	case moderation.ReviewConflict:
		return ReviewResult{Outcome: ReviewConflict}, nil
	case moderation.ReviewNotFound:
		return ReviewResult{Outcome: ReviewNotFound}, nil
	default:
		monitoring.Alert(ctx, "moderation answered an unknown review decision outcome")
		return ReviewResult{}, fmt.Errorf("unknown review decision outcome %q", decided.Outcome)
	}
	applied, err := m.games.ApplyReviewDecision(ctx, task.PublicationUUID, approve, note, adminUUID)
	if err != nil {
		return ReviewResult{}, fmt.Errorf("landing the review decision: %s", err)
	}
	outcome := ReviewRecorded
	switch applied.Outcome {
	case game.DecisionApplied, game.DecisionRepeated:
	case game.DecisionMoot:
		outcome = ReviewMoot
	case game.DecisionNotFound:
		monitoring.Alert(ctx, "a review task names a combination game management does not have")
		return ReviewResult{}, fmt.Errorf("review %s names an unknown combination", reviewUUID)
	default:
		monitoring.Alert(ctx, "game management answered an unknown review decision outcome")
		return ReviewResult{}, fmt.Errorf("unknown applied decision outcome %q", applied.Outcome)
	}
	if decided.Outcome == moderation.ReviewAlreadyDecided && outcome == ReviewRecorded {
		outcome = ReviewAlreadyDecided
	}
	logging.LogFields(ctx, logging.Field("review_outcome", string(outcome)))
	return ReviewResult{Outcome: outcome, Offered: applied.Offered}, nil
}

// gameIsGone says whether the judged game was deleted or blocked while its
// request waited.
func (m *Manager) gameIsGone(ctx context.Context, gameUUID string) (bool, error) {
	found, err := m.games.FindGameForAdmin(ctx, gameUUID)
	if err != nil {
		return false, fmt.Errorf("reading the judged game: %s", err)
	}
	return found == nil || found.DeletedAt != nil || found.BlockedAt != nil, nil
}
