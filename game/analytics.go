package game

import "time"

// QueueDomain names Game's queue: its table is game_queue_tasks.
const QueueDomain = "game"

// Analytics event constants Game emits. Until accounts (H3) and plans (H6)
// provide real values, every event carries the personal account kind and
// the free plan kind.
const (
	AnalyticsGameCreated          = "game-created"
	AnalyticsPublicationRequested = "publication-requested"
	AnalyticsPublicationDecided   = "publication-decided"
	AnalyticsTemplateEnabled      = "template-enabled"
	AnalyticsTemplateCopied       = "template-copied"
	AnalyticsAccountKind          = "personal"
	AnalyticsPlanKind             = "free"
	analyticsKeyGamePrefix        = "game-created:"
	analyticsKeyRequestedPrefix   = "publication-requested:"
	analyticsKeyDecidedPrefix     = "publication-decided:"
	analyticsKeyTemplatePrefix    = "template-enabled:"
	analyticsKeyCopiedPrefix      = "template-copied:"
)

// AnalyticsEvent is the analytics-event task payload Game enqueues.
type AnalyticsEvent struct {
	EventType      string         `json:"event_type"`
	UserRef        string         `json:"user_ref"`
	AccountKind    string         `json:"account_kind"`
	PlanKind       string         `json:"plan_kind"`
	EntityRef      string         `json:"entity_ref"`
	Properties     map[string]any `json:"properties"`
	IdempotencyKey string         `json:"idempotency_key"`
	OccurredAt     time.Time      `json:"occurred_at"`
}

// GameCreatedEvent is the event of a Game created by ownerUUID at at.
func GameCreatedEvent(ownerUUID string, gameUUID string, at time.Time) AnalyticsEvent {
	return AnalyticsEvent{
		EventType: AnalyticsGameCreated, UserRef: ownerUUID, AccountKind: AnalyticsAccountKind, PlanKind: AnalyticsPlanKind,
		EntityRef: gameUUID, Properties: map[string]any{}, IdempotencyKey: analyticsKeyGamePrefix + gameUUID, OccurredAt: at,
	}
}

// PublicationRequestedEvent is the event of ownerUUID asking for the
// combination publicationUUID of gameUUID to be shown in Discovery.
func PublicationRequestedEvent(ownerUUID string, gameUUID string, publicationUUID string, at time.Time) AnalyticsEvent {
	return AnalyticsEvent{
		EventType: AnalyticsPublicationRequested, UserRef: ownerUUID, AccountKind: AnalyticsAccountKind, PlanKind: AnalyticsPlanKind,
		EntityRef: gameUUID, Properties: map[string]any{"publication": publicationUUID},
		IdempotencyKey: analyticsKeyRequestedPrefix + publicationUUID, OccurredAt: at,
	}
}

// PublicationDecidedEvent is the event of a review decision landing on the
// combination publicationUUID; status is what the combination holds
// afterwards.
func PublicationDecidedEvent(ownerUUID string, gameUUID string, publicationUUID string, status string, at time.Time) AnalyticsEvent {
	return AnalyticsEvent{
		EventType: AnalyticsPublicationDecided, UserRef: ownerUUID, AccountKind: AnalyticsAccountKind, PlanKind: AnalyticsPlanKind,
		EntityRef: gameUUID, Properties: map[string]any{"publication": publicationUUID, "status": status},
		IdempotencyKey: analyticsKeyDecidedPrefix + publicationUUID, OccurredAt: at,
	}
}

// TemplateEnabledEvent is the event of ownerUUID letting others reuse
// gameUUID under version permissionTextVersion of the standard permission.
func TemplateEnabledEvent(ownerUUID string, gameUUID string, permissionTextVersion int, at time.Time) AnalyticsEvent {
	return AnalyticsEvent{
		EventType: AnalyticsTemplateEnabled, UserRef: ownerUUID, AccountKind: AnalyticsAccountKind, PlanKind: AnalyticsPlanKind,
		EntityRef: gameUUID, Properties: map[string]any{"permission_text_version": permissionTextVersion},
		IdempotencyKey: analyticsKeyTemplatePrefix + gameUUID + ":" + at.UTC().Format(time.RFC3339Nano), OccurredAt: at,
	}
}

// TemplateCopiedEvent is the event of ownerUUID creating gameUUID from the
// template sourceGameUUID.
func TemplateCopiedEvent(ownerUUID string, gameUUID string, sourceGameUUID string, at time.Time) AnalyticsEvent {
	return AnalyticsEvent{
		EventType: AnalyticsTemplateCopied, UserRef: ownerUUID, AccountKind: AnalyticsAccountKind, PlanKind: AnalyticsPlanKind,
		EntityRef: gameUUID, Properties: map[string]any{"source_game": sourceGameUUID},
		IdempotencyKey: analyticsKeyCopiedPrefix + gameUUID, OccurredAt: at,
	}
}
