package gamecard

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/card"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/gamecard/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/utils"
)

//go:generate mockgen -package=gamecard -destination=step_update_card_mock_test.go . updateCardRepo

// updateCardRepo is UpdateCard's own narrow persistence contract.
type updateCardRepo interface {
	FindGame(ctx context.Context, tx *gorm.DB, gameUUID string, lock bool) (*internalrepo.CardGame, error)
	FindLiveCategory(ctx context.Context, tx *gorm.DB, slug string) (*internalrepo.Category, error)
	FindLiveTags(ctx context.Context, tx *gorm.DB, slugs []string) ([]internalrepo.Tag, error)
	WorkingTags(ctx context.Context, tx *gorm.DB, gameIDs []uint) (map[uint][]string, error)
	ReplaceWorkingTags(ctx context.Context, tx *gorm.DB, gameID uint, tagIDs []uint, at time.Time) error
	UpdateCard(ctx context.Context, tx *gorm.DB, game internalrepo.CardGame, name string, description string, categoryID *uint, academic bool, at time.Time) error
}

// maxWorkingTags is how many descriptive tags one card may carry.
const maxWorkingTags = 10

// UpdateCard changes ownerUUID's Game gameUUID's card, recording what
// changed in the Game's history. It always changes the working card only:
// what Discovery shows is the combination a review approved, and reaching
// it again means asking for a new publication. A change that leaves
// everything as it was answers game.CardUnchanged.
func (m *Manager) UpdateCard(ctx context.Context, ownerUUID string, gameUUID string, change game.CardChange) (game.CardEdit, error) {
	defer logging.Step(ctx, "gamecard.update_card").Close()

	owner, err := uuid.Parse(ownerUUID)
	if err != nil {
		return game.CardEdit{Outcome: game.CardNotFound}, nil
	}
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return game.CardEdit{Outcome: game.CardNotFound}, nil
	}
	return utils.RunInDBTransaction(ctx, m.dbServicer, func(ctx context.Context, tx *gorm.DB) (game.CardEdit, error) {
		found, err := m.updateCardRepo.FindGame(ctx, tx, parsedGame.String(), true)
		if err != nil {
			return game.CardEdit{}, err
		}
		if found == nil || !isOwner(found.OwnerUUID, owner) {
			return game.CardEdit{Outcome: game.CardNotFound}, nil
		}
		name, description := found.Name, found.Description
		if change.Name != nil {
			if name, err = card.NormalizeName(*change.Name); err != nil {
				return invalidText(err)
			}
		}
		if change.Description != nil {
			if description, err = card.NormalizeDescription(*change.Description); err != nil {
				return invalidText(err)
			}
		}
		categoryID, academic := found.CategoryID, found.Academic
		if change.CategorySlug != nil {
			if categoryID, err = m.categoryID(ctx, tx, *change.CategorySlug); err != nil {
				return invalidText(err)
			}
		}
		if change.Academic != nil {
			academic = *change.Academic
		}
		tagIDs, tagSlugs, changedTags, err := m.workingTags(ctx, tx, *found, change.TagSlugs)
		if err != nil {
			return invalidText(err)
		}
		if !changedTags && name == found.Name && description == found.Description &&
			sameCategory(found.CategoryID, categoryID) && academic == found.Academic {
			return game.CardEdit{Outcome: game.CardUnchanged}, nil
		}
		at := m.now().UTC().Truncate(time.Microsecond)
		if err := m.updateCardRepo.UpdateCard(ctx, tx, *found, name, description, categoryID, academic, at); err != nil {
			return game.CardEdit{}, err
		}
		if changedTags {
			if err := m.updateCardRepo.ReplaceWorkingTags(ctx, tx, found.ID, tagIDs, at); err != nil {
				return game.CardEdit{}, err
			}
			logging.LogFields(ctx, logging.Field("card_tags", len(tagSlugs)))
		}
		return game.CardEdit{Outcome: game.CardDone}, nil
	})
}

func invalidText(err error) (game.CardEdit, error) {
	if errors.Is(err, card.ErrInvalidText) {
		return game.CardEdit{Outcome: game.CardInvalid, Message: err.Error()}, nil
	}
	return game.CardEdit{}, err
}

// categoryID resolves a category slug, or nil when the card is being left
// without one.
func (m *Manager) categoryID(ctx context.Context, tx *gorm.DB, slug string) (*uint, error) {
	if slug == "" {
		return nil, nil
	}
	found, err := m.updateCardRepo.FindLiveCategory(ctx, tx, slug)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, fmt.Errorf("%w: unknown category", card.ErrInvalidText)
	}
	return &found.ID, nil
}

// workingTags resolves the tags asked for and reports whether they differ
// from the ones the card already carries. A retired or unknown tag is
// refused rather than silently dropped: the owner chose it on purpose.
func (m *Manager) workingTags(ctx context.Context, tx *gorm.DB, found internalrepo.CardGame, asked *[]string) ([]uint, []string, bool, error) {
	if asked == nil {
		return nil, nil, false, nil
	}
	wanted := make([]string, 0, len(*asked))
	seen := map[string]bool{}
	for _, slug := range *asked {
		slug = strings.ToLower(strings.TrimSpace(slug))
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		wanted = append(wanted, slug)
	}
	if len(wanted) > maxWorkingTags {
		return nil, nil, false, fmt.Errorf("%w: a card carries at most %d tags", card.ErrInvalidText, maxWorkingTags)
	}
	live, err := m.updateCardRepo.FindLiveTags(ctx, tx, wanted)
	if err != nil {
		return nil, nil, false, err
	}
	if len(live) != len(wanted) {
		return nil, nil, false, fmt.Errorf("%w: unknown tag", card.ErrInvalidText)
	}
	ids := make([]uint, 0, len(live))
	slugs := make([]string, 0, len(live))
	for _, tag := range live {
		ids = append(ids, tag.ID)
		slugs = append(slugs, tag.Slug)
	}
	current, err := m.updateCardRepo.WorkingTags(ctx, tx, []uint{found.ID})
	if err != nil {
		return nil, nil, false, err
	}
	return ids, slugs, !sameTags(current[found.ID], slugs), nil
}

func sameTags(current []string, asked []string) bool {
	if len(current) != len(asked) {
		return false
	}
	sorted := append([]string{}, asked...)
	sort.Strings(sorted)
	for i, slug := range current {
		if sorted[i] != slug {
			return false
		}
	}
	return true
}

func sameCategory(current *uint, asked *uint) bool {
	if current == nil || asked == nil {
		return current == asked
	}
	return *current == *asked
}
