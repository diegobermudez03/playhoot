// Package managetemplate records whether a game may be reused as a
// template: enabling takes the creator's acceptance of an exact permission
// version and their asset-rights confirmation, and disabling stops new
// copies without touching the derivations already made.
package managetemplate

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/template"
	internalrepo "github.com/diegobermudez03/playhoot/game/usecases/managetemplate/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

//go:generate mockgen -package=managetemplate -destination=service_mock_test.go . repoAPI

// repoAPI is Service's own narrow persistence contract.
type repoAPI interface {
	GetDB() *gorm.DB
	LockGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*internalrepo.Game, error)
	LatestGrant(ctx context.Context, tx *gorm.DB, gameID uint) (*internalrepo.Grant, error)
	AppendGrant(ctx context.Context, tx *gorm.DB, gameID uint, action string, permissionTextVersion *int, assetsConfirmed bool, byUserUUID string, at time.Time) error
}

// enqueuer leaves a task on Game's queue inside the writing transaction.
type enqueuer interface {
	Enqueue(tx *gorm.DB, taskType string, payload any, runAt time.Time, idempotencyKey string) error
}

var (
	outcomeLabel = metrics.NewLabel("outcome",
		string(game.TemplateGrantRecorded), string(game.TemplateGrantUnchanged), string(game.TemplateGrantNotFound),
		string(game.TemplateGrantNotOffered), string(game.TemplateGrantBlocked), string(game.TemplateGrantAssetsNotConfirmed))
	actionLabel = metrics.NewLabel("action", string(template.Enable), string(template.Disable))

	grantsTotal = metrics.NewCounter(
		"game_template_grants_total",
		"Decisions about offering a game as a template, by what was asked and what was decided.",
		actionLabel, outcomeLabel,
	)
)

// Service is the manage-template use case.
type Service struct {
	repo  repoAPI
	queue enqueuer
	now   func() time.Time
}

// New constructs a Service on db, leaving its events on queue.
func New(db *gorm.DB, queue enqueuer) *Service {
	return &Service{repo: internalrepo.New(db), queue: queue, now: time.Now}
}

// ManageTemplate records request as a new grant row, or answers why it
// cannot. Enabling needs an approved combination the owner currently offers
// — a copy starts from exactly what was reviewed — no administrative block,
// and the asset-rights confirmation. Asking for the state the game is
// already in appends nothing.
func (s *Service) ManageTemplate(ctx context.Context, request game.TemplateGrantRequest) (game.TemplateGrant, error) {
	defer logging.Step(ctx, "game.manage_template").Close()

	owner, ownerErr := uuid.Parse(request.OwnerUUID)
	parsedGame, gameErr := uuid.Parse(request.GameUUID)
	if ownerErr != nil || gameErr != nil {
		return s.answer(ctx, request, game.TemplateGrant{Outcome: game.TemplateGrantNotFound}), nil
	}
	if request.Enable && !request.AssetsConfirmed {
		return s.answer(ctx, request, game.TemplateGrant{Outcome: game.TemplateGrantAssetsNotConfirmed}), nil
	}
	decided, err := utils.RunInDBTransaction(ctx, s.repo, func(ctx context.Context, tx *gorm.DB) (game.TemplateGrant, error) {
		return s.manageInTx(ctx, tx, owner.String(), parsedGame.String(), request)
	})
	if err != nil {
		return game.TemplateGrant{}, err
	}
	return s.answer(ctx, request, decided), nil
}

func (s *Service) manageInTx(ctx context.Context, tx *gorm.DB, ownerUUID string, gameUUID string, request game.TemplateGrantRequest) (game.TemplateGrant, error) {
	owned, err := s.repo.LockGame(ctx, tx, gameUUID)
	if err != nil {
		return game.TemplateGrant{}, err
	}
	if owned == nil || owned.DeletedAt != nil || owned.OwnerUUID != ownerUUID {
		return game.TemplateGrant{Outcome: game.TemplateGrantNotFound}, nil
	}
	latest, err := s.repo.LatestGrant(ctx, tx, owned.ID)
	if err != nil {
		return game.TemplateGrant{}, err
	}
	enabled := latest != nil && latest.Action == string(template.Enable)
	if enabled == request.Enable {
		answer := game.TemplateGrant{Outcome: game.TemplateGrantUnchanged, Enabled: enabled}
		if enabled && latest.PermissionTextVersion != nil {
			answer.PermissionTextVersion = *latest.PermissionTextVersion
			answer.RecordedAt = latest.CreatedAt.UTC()
		}
		return answer, nil
	}
	if request.Enable {
		if owned.BlockedAt != nil {
			return game.TemplateGrant{Outcome: game.TemplateGrantBlocked}, nil
		}
		if owned.OfferedPublicationID == nil {
			return game.TemplateGrant{Outcome: game.TemplateGrantNotOffered}, nil
		}
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	var version *int
	if request.Enable {
		recorded := request.PermissionTextVersion
		version = &recorded
	}
	action := template.Action(request.Enable)
	if err := s.repo.AppendGrant(ctx, tx, owned.ID, string(action), version, request.Enable && request.AssetsConfirmed, ownerUUID, at); err != nil {
		return game.TemplateGrant{}, err
	}
	answer := game.TemplateGrant{Outcome: game.TemplateGrantRecorded, Enabled: request.Enable, RecordedAt: at}
	if version != nil {
		answer.PermissionTextVersion = *version
		event := game.TemplateEnabledEvent(ownerUUID, gameUUID, *version, at)
		if err := s.queue.Enqueue(tx, txqueue.TypeAnalyticsEvent, event, time.Time{}, event.IdempotencyKey); err != nil {
			return game.TemplateGrant{}, err
		}
	}
	return answer, nil
}

// answer counts and logs one decision.
func (s *Service) answer(ctx context.Context, request game.TemplateGrantRequest, decided game.TemplateGrant) game.TemplateGrant {
	grantsTotal.Inc(ctx, actionLabel.Value(string(template.Action(request.Enable))), outcomeLabel.Value(string(decided.Outcome)))
	logging.LogFields(ctx, logging.Field("template_grant_outcome", string(decided.Outcome)), logging.Field("template_enabled", decided.Enabled))
	return decided
}
