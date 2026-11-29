// Package readpubliccard answers one offered game's approved snapshot: the
// public card with its screenshots, its real statistics and the credits of
// the templates it came from. A withdrawn, blocked, deleted or never
// approved game answers that it is not available, without saying which.
package readpubliccard

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/storage/catalog"
	"github.com/diegobermudez03/playhoot/game/usecases/searchdiscovery"
	"github.com/diegobermudez03/playhoot/logging"
)

// imageStore signs the links a card's images are read through.
type imageStore interface {
	PresignGet(ctx context.Context, key string, expiresAt time.Time) (string, error)
}

// Service reads public cards.
type Service struct {
	catalog *catalog.Repo
	cards   *searchdiscovery.Service
	now     func() time.Time
}

// New constructs a Service reading db and signing image links through
// images.
func New(db *gorm.DB, images imageStore) *Service {
	return &Service{catalog: catalog.New(db), cards: searchdiscovery.New(db, images), now: time.Now}
}

// ReadPublicCard answers gameUUID's offered approved combination.
func (s *Service) ReadPublicCard(ctx context.Context, gameUUID string) (game.PublicCard, error) {
	defer logging.Step(ctx, "game.read_public_card").Close()

	notAvailable := game.PublicCard{Outcome: game.PublicCardNotAvailable, PhotoURLs: []string{}, Credits: []game.Credit{}}
	parsed, err := uuid.Parse(gameUUID)
	if err != nil {
		return notAvailable, nil
	}
	snapshot, err := s.catalog.FindOffered(ctx, parsed.String())
	if err != nil {
		return game.PublicCard{}, err
	}
	if snapshot == nil {
		return notAvailable, nil
	}
	cards, err := s.cards.Cards(ctx, []catalog.Snapshot{*snapshot})
	if err != nil {
		return game.PublicCard{}, err
	}
	if len(cards) == 0 {
		return notAvailable, nil
	}
	answer := game.PublicCard{Outcome: game.PublicCardFound, Card: cards[0], PhotoURLs: []string{}, Credits: []game.Credit{}}
	var frozen searchdiscovery.CardSnapshot
	if len(snapshot.Card) > 0 {
		_ = json.Unmarshal(snapshot.Card, &frozen)
	}
	answer.PhotoURLs = s.cards.SignPhotos(ctx, frozen.Photos)

	credits, err := s.catalog.Credits(ctx, parsed.String())
	if err != nil {
		return game.PublicCard{}, err
	}
	for _, credit := range credits {
		answer.Credits = append(answer.Credits, game.Credit{SourceGameUUID: credit.SourceGameUUID, SourceName: credit.SourceName})
	}
	statistics, err := s.statistics(ctx, parsed.String())
	if err != nil {
		return game.PublicCard{}, err
	}
	answer.Statistics = statistics
	return answer, nil
}

// statistics answers the real activity of the card, or nothing at all when
// there is too little of it to say something true about: no invented
// numbers and no "fewer than ten" either.
func (s *Service) statistics(ctx context.Context, gameUUID string) (*game.CardStatistics, error) {
	since := s.now().UTC().AddDate(0, 0, -game.StatisticsWindowDays)
	started, err := s.catalog.SessionsStarted(ctx, gameUUID, since)
	if err != nil {
		return nil, err
	}
	if started < game.StatisticsThreshold {
		return nil, nil
	}
	return &game.CardStatistics{SessionsStarted: started, WindowDays: game.StatisticsWindowDays}, nil
}
