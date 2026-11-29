package game

import "time"

// A Game refers to its versions by their external identifier only: which one
// its new Sessions use, and which one a caller may play. It never opens a
// version's content.

// OwnershipOutcome is what CheckOwnership decided.
type OwnershipOutcome string

const (
	// OwnershipFound means the caller owns the Game.
	OwnershipFound OwnershipOutcome = "found"
	// OwnershipNotFound means no Game the caller owns has that uuid: it does
	// not exist, was deleted, or belongs to someone else.
	OwnershipNotFound OwnershipOutcome = "not_found"
)

// Ownership is whether a caller owns a Game, with the version its new
// Sessions use when they do; ChosenVersionUUID is empty when the owner has
// made it unavailable.
type Ownership struct {
	Outcome           OwnershipOutcome
	ChosenVersionUUID string
}

// VersionChoiceOutcome is what ChooseVersion decided.
type VersionChoiceOutcome string

const (
	// VersionChosen means the Game's new Sessions use the version from now
	// on, or none when it was cleared.
	VersionChosen VersionChoiceOutcome = "chosen"
	// VersionChoiceUnchanged means that version was already the choice, so
	// nothing was recorded.
	VersionChoiceUnchanged VersionChoiceOutcome = "unchanged"
	// VersionChoiceNotFound means no Game the caller owns has that uuid.
	VersionChoiceNotFound VersionChoiceOutcome = "not_found"
)

// VersionChoice is what choosing the version of a Game's new Sessions
// decided. ChosenVersionUUID is what the Game uses afterwards, empty when
// the Game is unavailable.
type VersionChoice struct {
	Outcome           VersionChoiceOutcome
	ChosenVersionUUID string
	ChangedAt         time.Time
}

// PlayableOutcome is what ResolvePlayableVersion decided.
type PlayableOutcome string

const (
	// PlayableFound means the caller may start a Session of the Game on
	// PlayableVersion.VersionUUID.
	PlayableFound PlayableOutcome = "found"
	// PlayableUnavailable means they may not: the Game does not exist, was
	// deleted, has no version chosen, or is not offered to them. The cases
	// are deliberately not told apart.
	PlayableUnavailable PlayableOutcome = "unavailable"
)

// PlayableVersion is the version a caller's new Session pins, set only when
// Outcome is PlayableFound.
type PlayableVersion struct {
	Outcome     PlayableOutcome
	VersionUUID string
}
