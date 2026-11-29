package gamecard

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/card"
	"github.com/diegobermudez03/playhoot/game/internal/business/edition"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/gamecard/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
)

//go:generate mockgen -package=gamecard -destination=step_read_card_mock_test.go . readCardRepo

// readCardRepo is ReadCard's own narrow persistence contract.
type readCardRepo interface {
	FindGame(ctx context.Context, tx *gorm.DB, gameUUID string, lock bool) (*internalrepo.CardGame, error)
	FindActiveImages(ctx context.Context, tx *gorm.DB, gameID uint) ([]internalrepo.Image, error)
	FindLifecycleFacts(ctx context.Context, tx *gorm.DB, gameID uint, editingStatus string) (internalrepo.LifecycleFacts, error)
	FindLiveRelease(ctx context.Context, tx *gorm.DB, gameID uint) (*internalrepo.LiveRelease, error)
	WorkingTags(ctx context.Context, tx *gorm.DB, gameIDs []uint) (map[uint][]string, error)
}

// ReadCard returns ownerUUID's Game gameUUID's card, with signed links to
// its images, and where its lifecycle stands.
func (m *Manager) ReadCard(ctx context.Context, ownerUUID string, gameUUID string) (game.CardRead, error) {
	defer logging.Step(ctx, "gamecard.read_card").Close()

	owner, err := uuid.Parse(ownerUUID)
	if err != nil {
		return game.CardRead{Outcome: game.CardNotFound}, nil
	}
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return game.CardRead{Outcome: game.CardNotFound}, nil
	}
	db := m.dbServicer.GetDB()
	found, err := m.readCardRepo.FindGame(ctx, db, parsedGame.String(), false)
	if err != nil {
		return game.CardRead{}, err
	}
	if found == nil || !isOwner(found.OwnerUUID, owner) {
		return game.CardRead{Outcome: game.CardNotFound}, nil
	}
	images, err := m.readCardRepo.FindActiveImages(ctx, db, found.ID)
	if err != nil {
		return game.CardRead{}, err
	}
	facts, err := m.readCardRepo.FindLifecycleFacts(ctx, db, found.ID, string(edition.Editing))
	if err != nil {
		return game.CardRead{}, err
	}
	live, err := m.readCardRepo.FindLiveRelease(ctx, db, found.ID)
	if err != nil {
		return game.CardRead{}, err
	}
	tags, err := m.readCardRepo.WorkingTags(ctx, db, []uint{found.ID})
	if err != nil {
		return game.CardRead{}, err
	}
	read := game.Card{
		GameUUID: found.UUID, Name: found.Name, Description: found.Description,
		Academic:    found.Academic,
		Published:   found.PublishedAt != nil,
		PublishedAt: found.PublishedAt, Editing: facts.Editing, Publishing: facts.Publishing,
		Photos: []game.CardImage{}, TagSlugs: tags[found.ID],
	}
	if read.TagSlugs == nil {
		read.TagSlugs = []string{}
	}
	if found.CategorySlug != nil {
		read.CategorySlug = *found.CategorySlug
	}
	if live != nil {
		var languages []string
		if err := json.Unmarshal(live.Languages, &languages); err != nil || len(languages) == 0 {
			monitoring.Alert(ctx, "game completed release has no languages")
			return game.CardRead{}, fmt.Errorf("game %s: its live release has no languages", gameUUID)
		}
		read.Live = &game.LiveRelease{Sequence: live.Sequence, Revision: live.Revision, VersionUUID: live.VersionUUID, PublishedAt: live.CompletedAt.UTC(), Languages: languages}
	}
	expiresAt := m.now().Add(imageLinkTTL)
	for _, image := range images {
		url, err := m.images.PresignGet(ctx, image.ObjectKey, expiresAt)
		if err != nil {
			return game.CardRead{}, fmt.Errorf("signing a card image link: %w", err)
		}
		shown := game.CardImage{UUID: image.UUID, MIMEType: image.MIMEType, Size: image.Size, URL: url, URLExpiresAt: expiresAt}
		switch card.ImageKind(image.Kind) {
		case card.Logo:
			read.Logo = &shown
		case card.Photo:
			read.Photos = append(read.Photos, shown)
		default:
			return game.CardRead{}, fmt.Errorf("card image %s has unknown kind %q", image.UUID, image.Kind)
		}
	}
	return game.CardRead{Outcome: game.CardDone, Card: read}, nil
}
