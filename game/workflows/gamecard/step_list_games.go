package gamecard

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/edition"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/gamecard/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
)

//go:generate mockgen -package=gamecard -destination=step_list_games_mock_test.go . listGamesRepo

// listGamesRepo is ListGames' own narrow persistence contract.
type listGamesRepo interface {
	ListOwnedGames(ctx context.Context, tx *gorm.DB, ownerUUID string, editingStatus string, filter internalrepo.OwnedGamesFilter) ([]internalrepo.OwnedGame, error)
	FindLiveCategory(ctx context.Context, tx *gorm.DB, slug string) (*internalrepo.Category, error)
	FindLiveTags(ctx context.Context, tx *gorm.DB, slugs []string) ([]internalrepo.Tag, error)
	WorkingTags(ctx context.Context, tx *gorm.DB, gameIDs []uint) (map[uint][]string, error)
}

// ListGames returns ownerUUID's Games that match filter, the most recently
// changed first, each with its classification and its public state.
func (m *Manager) ListGames(ctx context.Context, ownerUUID string, filter game.MyGamesFilter) ([]game.GameSummary, error) {
	defer logging.Step(ctx, "gamecard.list_games").Close()

	owner, err := uuid.Parse(ownerUUID)
	if err != nil {
		return []game.GameSummary{}, nil
	}
	db := m.dbServicer.GetDB()
	stored := internalrepo.OwnedGamesFilter{
		Text: strings.TrimSpace(filter.Text), UpdatedFrom: filter.UpdatedFrom, UpdatedTo: filter.UpdatedTo,
	}
	if filter.CategorySlug != "" {
		category, err := m.listGamesRepo.FindLiveCategory(ctx, db, filter.CategorySlug)
		if err != nil {
			return nil, err
		}
		// A category nobody can pick any more selects nothing, which is
		// what the filter asked for.
		if category == nil {
			return []game.GameSummary{}, nil
		}
		stored.CategoryID = &category.ID
	}
	if len(filter.TagSlugs) > 0 {
		tags, err := m.listGamesRepo.FindLiveTags(ctx, db, filter.TagSlugs)
		if err != nil {
			return nil, err
		}
		if len(tags) < len(filter.TagSlugs) {
			return []game.GameSummary{}, nil
		}
		for _, tag := range tags {
			stored.TagIDs = append(stored.TagIDs, tag.ID)
		}
	}
	found, err := m.listGamesRepo.ListOwnedGames(ctx, db, owner.String(), string(edition.Editing), stored)
	if err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(found))
	for _, owned := range found {
		ids = append(ids, owned.ID)
	}
	tags, err := m.listGamesRepo.WorkingTags(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	games := make([]game.GameSummary, len(found))
	for i, owned := range found {
		summary := game.GameSummary{
			GameUUID: owned.UUID, Name: owned.Name, Published: owned.PublishedAt != nil,
			Offered: owned.OfferedPublicationID != nil && owned.DiscoveryWithdrawnAt == nil && owned.BlockedAt == nil,
			Withdrawn: owned.DiscoveryWithdrawnAt != nil, Blocked: owned.BlockedAt != nil,
			Editing: owned.Editing, Publishing: owned.Publishing,
			UpdatedAt: owned.UpdatedAt.UTC(), TagSlugs: tags[owned.ID],
		}
		if summary.TagSlugs == nil {
			summary.TagSlugs = []string{}
		}
		if owned.CategorySlug != nil {
			summary.CategorySlug = *owned.CategorySlug
		}
		games[i] = summary
	}
	logging.LogFields(ctx, logging.Field("games", len(games)))
	return games, nil
}
