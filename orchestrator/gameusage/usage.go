// Package gameusage delivers the game-usage tasks play leaves when a
// Session starts into game's own daily counters (flow ingest-game-usage).
// The two domains never call each other: the signal travels on the queue,
// the way spend and analytics events already do.
package gameusage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// usageRecorder is game's landing of one started Session.
type usageRecorder interface {
	RecordGameUsage(ctx context.Context, event game.UsageEvent) (game.UsageOutcome, error)
}

// Payload is one started Session as play enqueues it. SessionUUID is the
// source key the counting is idempotent by.
type Payload struct {
	GameUUID    string    `json:"game_uuid"`
	SessionUUID string    `json:"session_uuid"`
	StartedAt   time.Time `json:"started_at"`
}

// Ingestion is the game-usage delivery.
type Ingestion struct {
	usage usageRecorder
}

// New constructs an Ingestion into game's counters.
func New(usage usageRecorder) *Ingestion {
	return &Ingestion{usage: usage}
}

// Register handles game-usage tasks on each queue a Session may start from.
func (i *Ingestion) Register(queues ...*txqueue.Queue) {
	for _, queue := range queues {
		queue.HandleDelivery(txqueue.TypeGameUsage, func(ctx context.Context, task txqueue.Task) error {
			return i.Deliver(ctx, task.Payload)
		})
	}
}

// Deliver counts one started Session. A payload that cannot be read, and a
// game nothing knows, turn the task dead at once: an admin alert, never a
// silently lost or miscounted signal. Retrying a counted event is harmless.
func (i *Ingestion) Deliver(ctx context.Context, raw json.RawMessage) error {
	var payload Payload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return txqueue.Permanent(fmt.Errorf("reading a game usage event: %w", err))
	}
	if payload.SessionUUID == "" {
		return txqueue.Permanent(fmt.Errorf("a game usage event names no Session"))
	}
	outcome, err := i.usage.RecordGameUsage(ctx, game.UsageEvent{
		GameUUID: payload.GameUUID, Key: payload.SessionUUID, StartedAt: payload.StartedAt,
	})
	if err != nil {
		return err
	}
	if outcome == game.UsageUnknownGame {
		return txqueue.Permanent(fmt.Errorf("a game usage event names the unknown game %s", payload.GameUUID))
	}
	logging.LogFields(ctx, logging.Field("game_usage_outcome", string(outcome)))
	return nil
}
