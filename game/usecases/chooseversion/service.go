// Package chooseversion records which version a Game's new Sessions use, or
// that the Game is unavailable. It never touches the Sessions already
// waiting or running, nor their replays.
package chooseversion

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils"
)

//go:generate mockgen -package=chooseversion -destination=service_mock_test.go . repoAPI

// repoAPI is the persistence the choice writes.
type repoAPI interface {
	utils.DBServicer
	LockGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*OwnedGame, error)
	SetChosenVersion(ctx context.Context, tx *gorm.DB, gameID uint, versionUUID *string, at time.Time) error
	RecordChoice(ctx context.Context, tx *gorm.DB, gameID uint, versionUUID *string, byUserUUID *string, at time.Time) error
	RecomputeOffering(ctx context.Context, tx *gorm.DB, gameID uint, versionUUID *string, at time.Time) error
}

// OwnedGame is the Game the choice is recorded on.
type OwnedGame struct {
	ID                uint
	OwnerUUID         string
	ChosenVersionUUID *string
}

var (
	choiceOutcomeLabel = metrics.NewLabel("outcome", "chosen", "cleared", "unchanged", "not_found")

	versionChoicesTotal = metrics.NewCounter(
		"game_version_choices_total",
		"Requests to change the version a Game's new Sessions use, by outcome; cleared is the Game made unavailable.",
		choiceOutcomeLabel,
	)
)

// Service is Game Management's version-choice use case.
type Service struct {
	repo repoAPI
	now  func() time.Time
}

// New constructs a Service writing to db.
func New(db *gorm.DB) *Service {
	return &Service{repo: &repo{db: db}, now: time.Now}
}

// ChooseVersion makes versionUUID the version gameUUID's new Sessions use.
// The caller verified in play.versions that it is a finished version of this
// Game: a value from a browser never chooses by itself. byUserUUID is empty
// when the platform chose. Choosing the version already chosen records
// nothing.
func (s *Service) ChooseVersion(ctx context.Context, ownerUUID string, gameUUID string, versionUUID string, byUserUUID string) (game.VersionChoice, error) {
	parsedVersion, err := uuid.Parse(versionUUID)
	if err != nil {
		return game.VersionChoice{}, fmt.Errorf("version uuid is not a valid UUID")
	}
	chosen := parsedVersion.String()
	return s.record(ctx, ownerUUID, gameUUID, &chosen, byUserUUID)
}

// ClearChosenVersion makes gameUUID unavailable: new Sessions of it cannot
// be created until a version is chosen again. The Sessions already waiting
// or running are untouched.
func (s *Service) ClearChosenVersion(ctx context.Context, ownerUUID string, gameUUID string, byUserUUID string) (game.VersionChoice, error) {
	return s.record(ctx, ownerUUID, gameUUID, nil, byUserUUID)
}

func (s *Service) record(ctx context.Context, ownerUUID string, gameUUID string, versionUUID *string, byUserUUID string) (game.VersionChoice, error) {
	defer logging.Step(ctx, "game.choose_version").Close()

	owner, err := uuid.Parse(ownerUUID)
	if err != nil {
		return notFound(ctx), nil
	}
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return notFound(ctx), nil
	}
	var by *string
	if byUserUUID != "" {
		parsedBy, err := uuid.Parse(byUserUUID)
		if err != nil {
			return game.VersionChoice{}, fmt.Errorf("the user who chose is not a valid UUID")
		}
		recorded := parsedBy.String()
		by = &recorded
	}
	decided, err := utils.RunInDBTransaction(ctx, s.repo, func(ctx context.Context, tx *gorm.DB) (game.VersionChoice, error) {
		return s.recordInTx(ctx, tx, owner, parsedGame.String(), versionUUID, by)
	})
	if err != nil {
		return game.VersionChoice{}, err
	}
	versionChoicesTotal.Inc(ctx, choiceOutcomeLabel.Value(choiceLabel(decided, versionUUID)))
	logging.LogFields(ctx, logging.Field("version_choice_outcome", string(decided.Outcome)))
	return decided, nil
}

func (s *Service) recordInTx(ctx context.Context, tx *gorm.DB, owner uuid.UUID, gameUUID string, versionUUID *string, by *string) (game.VersionChoice, error) {
	owned, err := s.repo.LockGame(ctx, tx, gameUUID)
	if err != nil {
		return game.VersionChoice{}, err
	}
	if owned == nil {
		return game.VersionChoice{Outcome: game.VersionChoiceNotFound}, nil
	}
	recorded, err := uuid.Parse(owned.OwnerUUID)
	if err != nil || recorded != owner {
		return game.VersionChoice{Outcome: game.VersionChoiceNotFound}, nil
	}
	if sameChoice(owned.ChosenVersionUUID, versionUUID) {
		return game.VersionChoice{Outcome: game.VersionChoiceUnchanged, ChosenVersionUUID: valueOf(versionUUID)}, nil
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	if err := s.repo.SetChosenVersion(ctx, tx, owned.ID, versionUUID, at); err != nil {
		return game.VersionChoice{}, err
	}
	if err := s.repo.RecordChoice(ctx, tx, owned.ID, versionUUID, by, at); err != nil {
		return game.VersionChoice{}, err
	}
	// The offering follows the choice: a chosen version that was approved
	// is shown again without a new review, and one still under review
	// leaves the previously approved combination where it was.
	if err := s.repo.RecomputeOffering(ctx, tx, owned.ID, versionUUID, at); err != nil {
		return game.VersionChoice{}, err
	}
	return game.VersionChoice{Outcome: game.VersionChosen, ChosenVersionUUID: valueOf(versionUUID), ChangedAt: at}, nil
}

func notFound(ctx context.Context) game.VersionChoice {
	logging.LogFields(ctx, logging.Field("version_choice_outcome", string(game.VersionChoiceNotFound)))
	return game.VersionChoice{Outcome: game.VersionChoiceNotFound}
}

func sameChoice(current *string, asked *string) bool {
	if current == nil || *current == "" {
		return asked == nil
	}
	return asked != nil && *asked == *current
}

func valueOf(versionUUID *string) string {
	if versionUUID == nil {
		return ""
	}
	return *versionUUID
}

// choiceLabel separates making a Game unavailable from choosing a version,
// which the outcome alone does not.
func choiceLabel(decided game.VersionChoice, versionUUID *string) string {
	if decided.Outcome == game.VersionChosen && versionUUID == nil {
		return "cleared"
	}
	return string(decided.Outcome)
}
