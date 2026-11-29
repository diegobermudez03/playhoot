package publication

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/storage/offering"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/publication/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/utils"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// ApplyReviewDecision lands a review decision on the combination it was
// made about. An approval writes the game's first public moment, puts the
// reviewed classification on the game and recomputes what Discovery offers;
// a denial changes nothing public. A game deleted or blocked meanwhile is
// moot: the combination lands cancelled, so approving never resurrects it.
func (m *Manager) ApplyReviewDecision(ctx context.Context, publicationUUID string, approved bool, note string, byUserUUID string) (game.AppliedDecision, error) {
	defer logging.Step(ctx, "game.apply_review_decision").Close()

	parsedPublication, err := uuid.Parse(publicationUUID)
	if err != nil {
		return notFoundDecision(ctx), nil
	}
	admin, err := uuid.Parse(byUserUUID)
	if err != nil {
		return game.AppliedDecision{}, fmt.Errorf("the deciding administrator is not a valid UUID")
	}
	applied, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (game.AppliedDecision, error) {
		return m.applyInTx(ctx, tx, parsedPublication.String(), approved, note, admin.String())
	})
	if err != nil {
		return game.AppliedDecision{}, err
	}
	publicationDecisionsTotal.Inc(ctx, decisionOutcomeLabel.Value(string(applied.Outcome)))
	logging.LogFields(ctx, logging.Field("publication_decision_outcome", string(applied.Outcome)))
	return applied, nil
}

func (m *Manager) applyInTx(ctx context.Context, tx *gorm.DB, publicationUUID string, approved bool, note string, admin string) (game.AppliedDecision, error) {
	frozen, err := m.repo.LockPublication(ctx, tx, publicationUUID)
	if err != nil {
		return game.AppliedDecision{}, err
	}
	if frozen == nil {
		return game.AppliedDecision{Outcome: game.DecisionNotFound}, nil
	}
	owned, err := m.repo.LockGameByID(ctx, tx, frozen.GameID)
	if err != nil {
		return game.AppliedDecision{}, err
	}
	if owned == nil {
		return game.AppliedDecision{Outcome: game.DecisionNotFound}, nil
	}
	target := game.PublicationDenied
	if approved {
		target = game.PublicationApproved
	}
	if frozen.Status != string(game.PublicationSubmitted) {
		outcome := game.DecisionRepeated
		if frozen.Status != string(target) {
			outcome = game.DecisionMoot
		}
		return game.AppliedDecision{Outcome: outcome, GameUUID: owned.UUID, Offered: m.isOffered(*owned, frozen.ID)}, nil
	}

	at := m.now().UTC().Truncate(time.Microsecond)
	// A game that died or was blocked while waiting has nothing left to
	// decide: the combination is cancelled, never approved.
	if owned.DeletedAt != nil || owned.BlockedAt != nil {
		if err := m.movePublication(ctx, tx, frozen.ID, game.PublicationSubmitted, game.PublicationCancelled, "", admin, at); err != nil {
			return game.AppliedDecision{}, err
		}
		return game.AppliedDecision{Outcome: game.DecisionMoot, GameUUID: owned.UUID}, nil
	}
	if err := m.movePublication(ctx, tx, frozen.ID, game.PublicationSubmitted, target, note, admin, at); err != nil {
		return game.AppliedDecision{}, err
	}
	offered := false
	if approved {
		if err := m.repo.MarkFirstPublication(ctx, tx, owned.ID, at); err != nil {
			return game.AppliedDecision{}, err
		}
		if err := m.repo.ApplyApprovedCard(ctx, tx, owned.ID, frozen.CategoryID, frozen.Academic, at); err != nil {
			return game.AppliedDecision{}, err
		}
		shown, err := offering.Recompute(ctx, tx, owned.ID, owned.ChosenVersionUUID, at)
		if err != nil {
			return game.AppliedDecision{}, err
		}
		offered = shown != nil && owned.DiscoveryWithdrawnAt == nil
	}
	event := game.PublicationDecidedEvent(owned.OwnerUUID, owned.UUID, frozen.UUID, string(target), at)
	if err := m.queue.Enqueue(tx, txqueue.TypeAnalyticsEvent, event, time.Time{}, event.IdempotencyKey); err != nil {
		return game.AppliedDecision{}, fmt.Errorf("leaving the publication decision event: %s", err)
	}
	return game.AppliedDecision{Outcome: game.DecisionApplied, Offered: offered, GameUUID: owned.UUID}, nil
}

// isOffered says whether publicationID is the combination Discovery shows.
func (m *Manager) isOffered(owned internalrepo.Game, publicationID uint) bool {
	return owned.OfferedPublicationID != nil && *owned.OfferedPublicationID == publicationID &&
		owned.DiscoveryWithdrawnAt == nil && owned.BlockedAt == nil && owned.DeletedAt == nil
}

func notFoundDecision(ctx context.Context) game.AppliedDecision {
	logging.LogFields(ctx, logging.Field("publication_decision_outcome", string(game.DecisionNotFound)))
	return game.AppliedDecision{Outcome: game.DecisionNotFound}
}
