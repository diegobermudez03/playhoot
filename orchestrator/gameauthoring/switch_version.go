package gameauthoring

import (
	"context"
	"errors"
	"fmt"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/play/versions"
)

//go:generate mockgen -package=gameauthoring -destination=switch_version_mock_test.go . gameOwnershipChecker,versionFactsReader

// gameOwnershipChecker is Game Management's decision of whether a user owns
// a game, with no further condition.
type gameOwnershipChecker interface {
	CheckOwnership(ctx context.Context, gameUUID string, userUUID string) (game.Ownership, error)
}

// versionFactsReader is Play's answer to whether a version is finished and
// belongs to a game, with the facts another domain may copy.
type versionFactsReader interface {
	ReadVersionFacts(ctx context.Context, gameUUID string, versionUUID string) (versions.VersionFacts, error)
}

// SwitchOutcome is what SwitchCurrentVersion decided.
type SwitchOutcome string

const (
	// VersionSwitched means new Sessions of the game use the version from
	// now on, or none when it was cleared.
	VersionSwitched SwitchOutcome = "switched"
	// SwitchNotFound means the user owns no game with that uuid.
	SwitchNotFound SwitchOutcome = "not_found"
	// SwitchVersionNotFound means the game has no such version.
	SwitchVersionNotFound SwitchOutcome = "version_not_found"
	// SwitchVersionNotReady means the version is still being edited, so no
	// Session can run it.
	SwitchVersionNotReady SwitchOutcome = "version_not_ready"
)

// VersionSwitch is what SwitchCurrentVersion decided, with the version new
// Sessions use afterwards; empty means the game is unavailable.
type VersionSwitch struct {
	Outcome           SwitchOutcome
	ChosenVersionUUID string
}

// SwitchCurrentVersion records which finished version of gameUUID new
// Sessions use: a later one, a previous one the creator returns to, or, with
// versionUUID empty, none, which makes the game unavailable. The Sessions
// already waiting or running keep the version they were pinned to, and so do
// their replays.
func (m *Manager) SwitchCurrentVersion(ctx context.Context, userUUID string, gameUUID string, versionUUID string) (VersionSwitch, error) {
	defer logging.Step(ctx, "orchestrator.switch_current_version").Close()

	owned, err := m.owners.CheckOwnership(ctx, gameUUID, userUUID)
	if err != nil {
		return VersionSwitch{}, fmt.Errorf("checking the game's owner: %s", err)
	}
	switch owned.Outcome {
	case game.OwnershipFound:
	case game.OwnershipNotFound:
		return VersionSwitch{Outcome: SwitchNotFound}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown ownership outcome")
		return VersionSwitch{}, fmt.Errorf("unknown ownership outcome %q", owned.Outcome)
	}

	if versionUUID == "" {
		cleared, err := m.choices.ClearChosenVersion(ctx, userUUID, gameUUID, userUUID)
		if err != nil {
			return VersionSwitch{}, fmt.Errorf("making the game unavailable: %s", err)
		}
		return switchOf(ctx, cleared)
	}

	// Play, not the browser, says the version is finished and belongs to
	// this game; Game never opens a version to find out.
	if _, err := m.versionFacts.ReadVersionFacts(ctx, gameUUID, versionUUID); err != nil {
		switch {
		case errors.Is(err, versions.ErrVersionNotFound):
			return VersionSwitch{Outcome: SwitchVersionNotFound}, nil
		case errors.Is(err, versions.ErrVersionNotExecutable):
			return VersionSwitch{Outcome: SwitchVersionNotReady}, nil
		}
		return VersionSwitch{}, fmt.Errorf("reading the version's facts: %s", err)
	}
	chosen, err := m.choices.ChooseVersion(ctx, userUUID, gameUUID, versionUUID, userUUID)
	if err != nil {
		return VersionSwitch{}, fmt.Errorf("choosing the version: %s", err)
	}
	return switchOf(ctx, chosen)
}

// switchOf translates Game Management's choice into this flow's answer.
func switchOf(ctx context.Context, chosen game.VersionChoice) (VersionSwitch, error) {
	switch chosen.Outcome {
	case game.VersionChosen, game.VersionChoiceUnchanged:
		logging.LogFields(ctx, logging.Field("chosen_version_uuid", chosen.ChosenVersionUUID))
		return VersionSwitch{Outcome: VersionSwitched, ChosenVersionUUID: chosen.ChosenVersionUUID}, nil
	case game.VersionChoiceNotFound:
		return VersionSwitch{Outcome: SwitchNotFound}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown version choice outcome")
		return VersionSwitch{}, fmt.Errorf("unknown version choice outcome %q", chosen.Outcome)
	}
}
