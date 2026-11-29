package game

import "time"

// Publishing a game and letting others reuse it are separate decisions. The
// permission is an append-only grant: the creator accepts an exact version
// of the standard permission text and confirms that every asset included
// may be reused. Disabling stops new copies and nothing else: the
// derivations already made keep what they were legitimately given.

// TemplateGrantOutcome is what ManageTemplate decided.
type TemplateGrantOutcome string

const (
	// TemplateGrantRecorded means the enable or disable row is appended.
	TemplateGrantRecorded TemplateGrantOutcome = "recorded"
	// TemplateGrantUnchanged means the game was already in that state, so
	// nothing was appended.
	TemplateGrantUnchanged TemplateGrantOutcome = "unchanged"
	// TemplateGrantNotFound means the caller owns no game with that uuid.
	TemplateGrantNotFound TemplateGrantOutcome = "not_found"
	// TemplateGrantNotOffered means nothing approved is being offered, so
	// there is no reviewed version for a copy to start from.
	TemplateGrantNotOffered TemplateGrantOutcome = "not_offered"
	// TemplateGrantBlocked means an administrative block is in force.
	TemplateGrantBlocked TemplateGrantOutcome = "blocked"
	// TemplateGrantAssetsNotConfirmed means the creator did not confirm that
	// every included asset may be reused, which the permission requires.
	TemplateGrantAssetsNotConfirmed TemplateGrantOutcome = "assets_not_confirmed"
)

// TemplateGrantRequest is one creator's decision about their own game.
// PermissionTextVersion is the exact version of the standard permission text
// they accepted, and AssetsConfirmed their confirmation about the assets;
// both are read only when Enable.
type TemplateGrantRequest struct {
	OwnerUUID             string
	GameUUID              string
	Enable                bool
	PermissionTextVersion int
	AssetsConfirmed       bool
}

// TemplateGrant is what ManageTemplate decided. Enabled is the state the
// game is in afterwards.
type TemplateGrant struct {
	Outcome TemplateGrantOutcome
	Enabled bool
	// PermissionTextVersion is the version recorded, set when enabled.
	PermissionTextVersion int
	RecordedAt            time.Time
}

// ProvenanceRecord is one source a game was built from: the template game,
// the exact version copied, the name kept for the credit line in case the
// source goes away, and the permission version in force at the time.
type ProvenanceRecord struct {
	SourceGameUUID        string
	SourceVersionUUID     string
	SourceName            string
	PermissionTextVersion int
}

// ProvenanceOutcome is what RecordProvenance decided.
type ProvenanceOutcome string

const (
	// ProvenanceRecorded means the row was appended.
	ProvenanceRecorded ProvenanceOutcome = "recorded"
	// ProvenanceRepeated means that source version was already credited to
	// this game, so nothing was appended.
	ProvenanceRepeated ProvenanceOutcome = "repeated"
	// ProvenanceGameNotFound means no game has that uuid.
	ProvenanceGameNotFound ProvenanceOutcome = "not_found"
)

// FeaturedCommandKind is what an administrator does to the featured
// selection.
type FeaturedCommandKind string

const (
	// FeatureAdd puts a template into the selection, at the end.
	FeatureAdd FeaturedCommandKind = "add"
	// FeatureReorder sets the whole order from the games named.
	FeatureReorder FeaturedCommandKind = "reorder"
	// FeatureRemove takes one out by marking its row.
	FeatureRemove FeaturedCommandKind = "remove"
)

// MaxFeaturedTemplates bounds the selection: it is what an AI is shown
// first, not a second catalog.
const MaxFeaturedTemplates = 24

// FeaturedCommand is one change of the featured selection. GameUUID names
// the game for add and remove, GameUUIDs the whole new order for reorder.
type FeaturedCommand struct {
	Kind       FeaturedCommandKind
	GameUUID   string
	GameUUIDs  []string
	ByUserUUID string
	Reason     string
}

// FeaturedOutcome is what a change of the featured selection decided.
type FeaturedOutcome string

const (
	// FeaturedChanged means the selection now holds the change.
	FeaturedChanged FeaturedOutcome = "changed"
	// FeaturedUnchanged means it was already so.
	FeaturedUnchanged FeaturedOutcome = "unchanged"
	// FeaturedNotFound means no game has that uuid.
	FeaturedNotFound FeaturedOutcome = "not_found"
	// FeaturedNotTemplate means the game is not currently offered as a
	// template, so it cannot be put first.
	FeaturedNotTemplate FeaturedOutcome = "not_template"
	// FeaturedFull means the selection already holds as many as it may.
	FeaturedFull FeaturedOutcome = "full"
	// FeaturedInvalid means the command is malformed: Message says how.
	FeaturedInvalid FeaturedOutcome = "invalid"
)

// FeaturedResult is what a change of the featured selection decided.
type FeaturedResult struct {
	Outcome FeaturedOutcome
	Message string
}

// FeaturedEntry is one row of the selection as an administrator reads it.
// Live says the game still has a template grant and an offered publication,
// so it is actually shown; a lapsed one stays listed and explains itself.
type FeaturedEntry struct {
	GameUUID          string
	Name              string
	Position          int
	Live              bool
	Reason            string
	CreatedByUserUUID string
	CreatedAt         time.Time
	RemovedAt         *time.Time
}

// FeaturedSelection is the administrative view: the current rows and the
// ones removed before, newest removal first.
type FeaturedSelection struct {
	Current []FeaturedEntry
	Removed []FeaturedEntry
}
