package versions

import (
	"errors"
	"time"
)

// VersionStatus is the condition of a version inside this subdomain: the one
// being edited, or a finished one that can run Sessions. Whether a finished
// version is the one new Sessions use, or the one Discovery offers, is
// Game's answer, not this subdomain's.
type VersionStatus string

const (
	// VersionDraft is the version being edited.
	VersionDraft VersionStatus = "draft"
	// VersionExecutable is a finished, frozen version: it can run Sessions.
	VersionExecutable VersionStatus = "executable"
)

// Version is one version of a game as its history shows it.
type Version struct {
	UUID   string
	Status VersionStatus
	// Revision is the draft revision it stands at; for a frozen version, the
	// revision it was frozen from.
	Revision int64
	// Languages are the languages the game is written in, its main one
	// first; empty while it is still a draft.
	Languages []string
	CreatedAt time.Time
	// ExecutableAt is when it was finished; zero while it is a draft.
	ExecutableAt time.Time
}

// ErrVersionNotFound is returned when a read names a version that does not
// exist, or one that does not belong to the game it was asked for.
var ErrVersionNotFound = errors.New("game version not found")

// ErrVersionNotExecutable is returned when an operation needs a finished
// version and the version is still being edited.
var ErrVersionNotExecutable = errors.New("game version is not executable")

// VersionFacts are the structural facts of a finished version that a
// publication snapshot copies, so Game can describe what is offered without
// ever opening a script.
type VersionFacts struct {
	VersionUUID string
	// Languages are the languages the game is written in, its main one
	// first.
	Languages []string
	// MinPlayers and MaxPlayers bound how many players a Session can start
	// with.
	MinPlayers int
	MaxPlayers int
	// Devices is desktop, mobile or both: the device classes that can play
	// it.
	Devices string
	// GradesSupported is whether the game delivers results that can become
	// grades; false until games declare them.
	GradesSupported bool
}
