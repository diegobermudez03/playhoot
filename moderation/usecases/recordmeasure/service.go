// Package recordmeasure records the measures an administrator decides. The
// record is the decision; the domain that owns the subject executes it.
package recordmeasure

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/notifications"
	"github.com/diegobermudez03/playhoot/utils"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

//go:generate mockgen -package=recordmeasure -destination=service_mock_test.go . repoAPI,enqueuer

// repoAPI is the measures' persistence.
type repoAPI interface {
	utils.DBServicer
	FindByKey(ctx context.Context, tx *gorm.DB, subjectKind string, subjectUUID string, idempotencyKey string) (*Measure, error)
	Create(ctx context.Context, tx *gorm.DB, measure Measure) error
}

// enqueuer leaves the notice of a measure on Moderation's queue.
type enqueuer interface {
	Enqueue(tx *gorm.DB, taskType string, payload any, runAt time.Time, idempotencyKey string) error
}

// Measure is one recorded decision.
type Measure struct {
	UUID              string
	Kind              string
	SubjectKind       string
	SubjectUUID       string
	SubjectOwnerUUID  *string
	ReasonCode        string
	Note              *string
	DecidedByUserUUID string
	IdempotencyKey    string
	CreatedAt         time.Time
}

// notifyKeyMeasurePrefix keys the restriction notice by its measure.
const notifyKeyMeasurePrefix = "measure:"

var (
	measureOutcomeLabel = metrics.NewLabel("outcome", "recorded", "already_recorded")
	measureKindLabel    = metrics.NewLabel("kind", string(moderation.MeasureBlockGame), string(moderation.MeasureUnblockGame))

	measuresRecordedTotal = metrics.NewCounter(
		"moderation_measures_recorded_total",
		"Measures recorded, by kind and outcome.",
		measureKindLabel, measureOutcomeLabel,
	)
)

// Service records measures.
type Service struct {
	repo    repoAPI
	queue   enqueuer
	now     func() time.Time
	newUUID func() string
}

// New constructs a Service writing to db and leaving its notices on queue.
func New(db *gorm.DB, queue enqueuer) *Service {
	return &Service{repo: &repo{db: db}, queue: queue, now: time.Now, newUUID: uuid.NewString}
}

// RecordMeasure writes request down as a decision and, when it restricts
// the subject's owner, leaves them the notice that says so. The same key
// records one measure however many times it is retried.
func (s *Service) RecordMeasure(ctx context.Context, request moderation.MeasureRequest) (moderation.Measure, error) {
	defer logging.Step(ctx, "moderation.record_measure").Close()

	if request.Kind != moderation.MeasureBlockGame && request.Kind != moderation.MeasureUnblockGame {
		return moderation.Measure{}, fmt.Errorf("unknown measure kind %q", request.Kind)
	}
	subject, err := uuid.Parse(request.SubjectUUID)
	if err != nil {
		return moderation.Measure{}, fmt.Errorf("the measure's subject is not a valid UUID")
	}
	admin, err := uuid.Parse(request.DecidedByUserUUID)
	if err != nil {
		return moderation.Measure{}, fmt.Errorf("the deciding administrator is not a valid UUID")
	}
	if request.ReasonCode == "" || request.IdempotencyKey == "" {
		return moderation.Measure{}, fmt.Errorf("a measure needs a reason code and an idempotency key")
	}
	owner := ""
	if request.SubjectOwnerUUID != "" {
		parsedOwner, err := uuid.Parse(request.SubjectOwnerUUID)
		if err != nil {
			return moderation.Measure{}, fmt.Errorf("the subject's owner is not a valid UUID")
		}
		owner = parsedOwner.String()
	}
	recorded, err := utils.RunInDBTransaction(ctx, s.repo, func(ctx context.Context, tx *gorm.DB) (moderation.Measure, error) {
		return s.recordInTx(ctx, tx, request, subject.String(), admin.String(), owner)
	})
	if err != nil {
		return moderation.Measure{}, err
	}
	measuresRecordedTotal.Inc(ctx, measureKindLabel.Value(string(request.Kind)), measureOutcomeLabel.Value(string(recorded.Outcome)))
	logging.LogFields(ctx, logging.Field("measure_uuid", recorded.UUID), logging.Field("measure_outcome", string(recorded.Outcome)))
	return recorded, nil
}

func (s *Service) recordInTx(ctx context.Context, tx *gorm.DB, request moderation.MeasureRequest, subject string, admin string, owner string) (moderation.Measure, error) {
	subjectKind := request.SubjectKind
	if subjectKind == "" {
		subjectKind = moderation.SubjectGame
	}
	existing, err := s.repo.FindByKey(ctx, tx, string(subjectKind), subject, request.IdempotencyKey)
	if err != nil {
		return moderation.Measure{}, err
	}
	if existing != nil {
		if existing.Kind != string(request.Kind) {
			return moderation.Measure{}, fmt.Errorf("measure key: %w", moderation.ErrIdempotencyConflict)
		}
		return publicMeasure(*existing, moderation.MeasureAlreadyRecorded), nil
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	stored := Measure{
		UUID: s.newUUID(), Kind: string(request.Kind), SubjectKind: string(subjectKind), SubjectUUID: subject,
		ReasonCode: request.ReasonCode, DecidedByUserUUID: admin, IdempotencyKey: request.IdempotencyKey, CreatedAt: at,
	}
	if owner != "" {
		stored.SubjectOwnerUUID = &owner
	}
	if request.Note != "" {
		note := request.Note
		stored.Note = &note
	}
	if err := s.repo.Create(ctx, tx, stored); err != nil {
		return moderation.Measure{}, err
	}
	// A block is a restriction of the service its owner must be told about;
	// lifting one restricts nobody, so it notifies nobody.
	if request.Kind == moderation.MeasureBlockGame && owner != "" {
		key := notifyKeyMeasurePrefix + stored.UUID
		notice := Notification{
			Recipient: owner, Type: string(notifications.TypeDiscoveryRestriction), IdempotencyKey: key, ExternalToken: key,
			Skeleton: map[string]any{"game": subject, "reason": request.ReasonCode},
		}
		if err := s.queue.Enqueue(tx, txqueue.TypeNotify, notice, time.Time{}, key); err != nil {
			return moderation.Measure{}, fmt.Errorf("leaving the restriction notice: %s", err)
		}
	}
	return publicMeasure(stored, moderation.MeasureRecorded), nil
}

// Notification is the notify task a measure leaves for the person it
// restricts.
type Notification struct {
	Recipient      string         `json:"recipient"`
	Type           string         `json:"type"`
	IdempotencyKey string         `json:"idempotency_key"`
	ExternalToken  string         `json:"external_token"`
	Skeleton       map[string]any `json:"skeleton"`
}

func publicMeasure(measure Measure, outcome moderation.MeasureOutcome) moderation.Measure {
	return moderation.Measure{
		Outcome: outcome, UUID: measure.UUID, Kind: moderation.MeasureKind(measure.Kind),
		SubjectUUID: measure.SubjectUUID, ReasonCode: measure.ReasonCode, CreatedAt: measure.CreatedAt,
	}
}
