package publication

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/storage/offering"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/publication/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/utils"
)

// SetOffering withdraws ownerUUID's game from Discovery, or offers the
// approved combination there again. Neither touches the approval record:
// putting back an approved, unchanged combination needs no new review, and
// a withdrawal leaves existing Sessions and other people's replays alone.
func (m *Manager) SetOffering(ctx context.Context, ownerUUID string, gameUUID string, offered bool) (game.Offering, error) {
	defer logging.Step(ctx, "game.set_offering").Close()

	owner, err := uuid.Parse(ownerUUID)
	if err != nil {
		return notFoundOffering(ctx), nil
	}
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return notFoundOffering(ctx), nil
	}
	decided, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (game.Offering, error) {
		return m.setOfferingInTx(ctx, tx, owner.String(), parsedGame.String(), offered)
	})
	if err != nil {
		return game.Offering{}, err
	}
	offeringChangesTotal.Inc(ctx, offeringOutcomeLabel.Value(offeringLabel(decided, offered)))
	logging.LogFields(ctx, logging.Field("offering_outcome", string(decided.Outcome)))
	return decided, nil
}

func (m *Manager) setOfferingInTx(ctx context.Context, tx *gorm.DB, ownerUUID string, gameUUID string, offered bool) (game.Offering, error) {
	owned, err := m.repo.LockGame(ctx, tx, gameUUID)
	if err != nil {
		return game.Offering{}, err
	}
	if owned == nil || owned.DeletedAt != nil || owned.OwnerUUID != ownerUUID {
		return game.Offering{Outcome: game.OfferingNotFound}, nil
	}
	withdrawn := owned.DiscoveryWithdrawnAt != nil
	if withdrawn != offered {
		return game.Offering{Outcome: game.OfferingUnchanged, Offered: m.offeredNow(*owned)}, nil
	}
	if offered {
		if owned.BlockedAt != nil {
			return game.Offering{Outcome: game.OfferingBlocked}, nil
		}
		if owned.OfferedPublicationID == nil {
			// Recomputing first covers a game whose approval arrived while
			// it was withdrawn.
			at := m.now().UTC().Truncate(time.Microsecond)
			shown, err := offering.Recompute(ctx, tx, owned.ID, owned.ChosenVersionUUID, at)
			if err != nil {
				return game.Offering{}, err
			}
			if shown == nil {
				return game.Offering{Outcome: game.OfferingNoApproval}, nil
			}
			owned.OfferedPublicationID = shown
		}
	}
	at := m.now().UTC().Truncate(time.Microsecond)
	var mark *time.Time
	if !offered {
		mark = &at
	}
	if err := m.repo.SetWithdrawn(ctx, tx, owned.ID, mark, at); err != nil {
		return game.Offering{}, err
	}
	if err := m.repo.RecordOfferingChange(ctx, tx, owned.ID, offered, ownerUUID, at); err != nil {
		return game.Offering{}, err
	}
	return game.Offering{Outcome: game.OfferingChanged, Offered: offered && owned.OfferedPublicationID != nil}, nil
}

// offeredNow says whether the game is in Discovery as it stands.
func (m *Manager) offeredNow(owned internalrepo.Game) bool {
	return owned.OfferedPublicationID != nil && owned.DiscoveryWithdrawnAt == nil &&
		owned.BlockedAt == nil && owned.DeletedAt == nil
}

// offeringLabel separates withdrawing from offering again, which the
// outcome alone does not.
func offeringLabel(decided game.Offering, offered bool) string {
	if decided.Outcome != game.OfferingChanged {
		return string(decided.Outcome)
	}
	if offered {
		return "offered"
	}
	return "withdrawn"
}

func notFoundOffering(ctx context.Context) game.Offering {
	logging.LogFields(ctx, logging.Field("offering_outcome", string(game.OfferingNotFound)))
	return game.Offering{Outcome: game.OfferingNotFound}
}
