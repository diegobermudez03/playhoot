package publication

import (
	"context"

	"github.com/google/uuid"

	"github.com/diegobermudez03/playhoot/game"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/publication/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
)

// adminSearchLimit bounds how many games one administrative search
// answers.
const adminSearchLimit = 50

// FindGameForAdmin reads one game whoever it belongs to, private and
// deleted ones included: administrative management reaches everything.
func (m *Manager) FindGameForAdmin(ctx context.Context, gameUUID string) (*game.AdminGame, error) {
	defer logging.Step(ctx, "game.admin_find_game").Close()

	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return nil, nil
	}
	found, err := m.repo.FindGame(ctx, parsedGame.String())
	if err != nil || found == nil {
		return nil, err
	}
	answer := adminGame(*found)
	return &answer, nil
}

// SearchGamesForAdmin finds games by name or owner, newest first.
func (m *Manager) SearchGamesForAdmin(ctx context.Context, text string, ownerUUID string) ([]game.AdminGame, error) {
	defer logging.Step(ctx, "game.admin_find_games").Close()

	owner := ""
	if ownerUUID != "" {
		parsedOwner, err := uuid.Parse(ownerUUID)
		if err != nil {
			return nil, nil
		}
		owner = parsedOwner.String()
	}
	// A whole uuid names one game; anything else is a name fragment.
	if parsedGame, err := uuid.Parse(text); err == nil {
		found, err := m.repo.FindGame(ctx, parsedGame.String())
		if err != nil || found == nil {
			return nil, err
		}
		return []game.AdminGame{adminGame(*found)}, nil
	}
	found, err := m.repo.SearchGames(ctx, text, owner, adminSearchLimit)
	if err != nil {
		return nil, err
	}
	answer := make([]game.AdminGame, 0, len(found))
	for _, one := range found {
		answer = append(answer, adminGame(one))
	}
	return answer, nil
}

func adminGame(found internalrepo.Game) game.AdminGame {
	answer := game.AdminGame{
		UUID: found.UUID, Name: found.Name, OwnerUUID: found.OwnerUUID,
		Offered: found.OfferedPublicationID != nil && found.DiscoveryWithdrawnAt == nil &&
			found.BlockedAt == nil && found.DeletedAt == nil,
		DiscoveryWithdrawnAt: found.DiscoveryWithdrawnAt, BlockedAt: found.BlockedAt,
		PublishedAt: found.PublishedAt, DeletedAt: found.DeletedAt, CreatedAt: found.CreatedAt,
	}
	if found.BlockedReasonCode != nil {
		answer.BlockedReasonCode = *found.BlockedReasonCode
	}
	return answer
}
