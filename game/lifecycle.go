package game

import (
	"errors"
	"time"
)

// CreatedGame is a Game CreateGame created: unpublished, with its first
// edition open, built in the Play version EditionVersionUUID.
type CreatedGame struct {
	GameUUID           string
	EditionVersionUUID string
	CreatedAt          time.Time
}

// EditableVersionOutcome is what FindEditableVersion decided.
type EditableVersionOutcome string

const (
	// EditableVersionFound means the user may edit the Game's open edition,
	// built in EditableVersion.VersionUUID.
	EditableVersionFound EditableVersionOutcome = "found"
	// EditableVersionNotFound means no Game the user owns has that uuid: it
	// does not exist, was deleted, or belongs to someone else.
	EditableVersionNotFound EditableVersionOutcome = "not_found"
	// EditableVersionNotEditable means the user owns the Game but it has no
	// edition open for editing.
	EditableVersionNotEditable EditableVersionOutcome = "not_editable"
)

// EditableVersion is the Play version a user may edit for a Game, set only
// when Outcome is EditableVersionFound. BaseVersionUUID is the version of the
// Game's latest published edition, the one a later edition starts from;
// empty for the first edition. Template is the template a first edition
// started from, nil otherwise.
type EditableVersion struct {
	Outcome         EditableVersionOutcome
	VersionUUID     string
	BaseVersionUUID string
	Template        *TemplateSource
}

// TemplateSource is a template a Game starts from: the template Game and the
// Play version of its published edition copied.
type TemplateSource struct {
	GameUUID    string
	VersionUUID string
}

// TemplateOutcome is what FindTemplate decided.
type TemplateOutcome string

const (
	// TemplateFound means the Game may be started from.
	TemplateFound TemplateOutcome = "found"
	// TemplateNotFound means no Game with that uuid is offered in Discovery
	// and allowed as a template by its owner.
	TemplateNotFound TemplateOutcome = "not_found"
)

// Template is a Game anyone may start a game from, set only when Outcome is
// TemplateFound: its owner offers an approved publication and currently
// allows reuse. VersionUUID is exactly the version that was reviewed, which
// is what a copy starts from (P05§3), and PermissionTextVersion the
// permission in force, which the copy's provenance records.
type Template struct {
	Outcome               TemplateOutcome
	GameUUID              string
	VersionUUID           string
	Name                  string
	Description           string
	Featured              bool
	PermissionTextVersion int
}

// ResourceKind is how a game is named among other kinds of resources when
// another domain refers to it by kind, as an Identity resource link does.
const ResourceKind = "game"

// Capacities are the plan's holding and creation limits as they reach Game
// Management with a creation. A value of zero or less means the plan sets
// none, and only Game's own rules apply. The domain counts for itself and
// applies the stricter of the two.
type Capacities struct {
	// SavedGames is how many games the owner may hold at once, drafts
	// included.
	SavedGames int
	// CreationsPerWindow is how many games they may create inside the last
	// WindowDays days.
	CreationsPerWindow int
	WindowDays         int
}

// Usage is how much of the capacities one owner is using right now: the
// games they hold and the creations inside the window.
type Usage struct {
	SavedGames   int
	Creations    int
	Capacities   Capacities
	WindowDays   int
	CountedSince time.Time
}

// ErrGameLimitReached means the owner already holds as many games as they
// may; deleting one frees capacity.
var ErrGameLimitReached = errors.New("game limit reached")

// ErrCreationLimitReached means the owner has used every creation of the
// rolling window; the oldest one stops counting when it falls out of it.
var ErrCreationLimitReached = errors.New("creation limit reached")

// CreateGameRequest is one creation as Game Management receives it:
// who, the name, the idempotency key, the template it copies (nil when it
// starts from nothing), the credit that copy owes, and the capacities the
// caller's plan allows.
type CreateGameRequest struct {
	OwnerUUID      string
	Name           string
	IdempotencyKey string
	Template       *TemplateSource
	Provenance     *ProvenanceRecord
	Capacities     Capacities
}
