package gameauthoring

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/play/versions"
)

func TestSwitchCurrentVersion(t *testing.T) {
	ctx := context.Background()
	const previousVersionUUID = "33333333-0000-4000-8000-000000000003"
	owned := game.Ownership{Outcome: game.OwnershipFound, ChosenVersionUUID: testVersionUUID}

	tests := map[string]struct {
		setup       func(deps dependencies)
		versionUUID string
		expected    VersionSwitch
	}{
		"returning_to_a_previous_version_changes_only_what_new_sessions_get": {
			setup: func(deps dependencies) {
				gomock.InOrder(
					deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(owned, nil),
					// Play, not the browser, says the version is finished.
					deps.versionFacts.EXPECT().ReadVersionFacts(ctx, testGameUUID, previousVersionUUID).Return(versions.VersionFacts{VersionUUID: previousVersionUUID, Devices: "both"}, nil),
					deps.choices.EXPECT().ChooseVersion(ctx, testUserUUID, testGameUUID, previousVersionUUID, testUserUUID).Return(game.VersionChoice{Outcome: game.VersionChosen, ChosenVersionUUID: previousVersionUUID}, nil),
				)
			},
			versionUUID: previousVersionUUID,
			expected:    VersionSwitch{Outcome: VersionSwitched, ChosenVersionUUID: previousVersionUUID},
		},
		"an_empty_version_makes_the_game_unavailable": {
			setup: func(deps dependencies) {
				gomock.InOrder(
					deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(owned, nil),
					deps.choices.EXPECT().ClearChosenVersion(ctx, testUserUUID, testGameUUID, testUserUUID).Return(game.VersionChoice{Outcome: game.VersionChosen}, nil),
				)
			},
			versionUUID: "",
			expected:    VersionSwitch{Outcome: VersionSwitched},
		},
		"choosing_the_version_already_chosen_records_nothing": {
			setup: func(deps dependencies) {
				deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(owned, nil)
				deps.versionFacts.EXPECT().ReadVersionFacts(ctx, testGameUUID, testVersionUUID).Return(versions.VersionFacts{VersionUUID: testVersionUUID}, nil)
				deps.choices.EXPECT().ChooseVersion(ctx, testUserUUID, testGameUUID, testVersionUUID, testUserUUID).Return(game.VersionChoice{Outcome: game.VersionChoiceUnchanged, ChosenVersionUUID: testVersionUUID}, nil)
			},
			versionUUID: testVersionUUID,
			expected:    VersionSwitch{Outcome: VersionSwitched, ChosenVersionUUID: testVersionUUID},
		},
		"a_version_still_being_edited_is_refused": {
			setup: func(deps dependencies) {
				deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(owned, nil)
				deps.versionFacts.EXPECT().ReadVersionFacts(ctx, testGameUUID, previousVersionUUID).Return(versions.VersionFacts{}, versions.ErrVersionNotExecutable)
			},
			versionUUID: previousVersionUUID,
			expected:    VersionSwitch{Outcome: SwitchVersionNotReady},
		},
		"a_version_of_another_game_is_not_found": {
			setup: func(deps dependencies) {
				deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(owned, nil)
				deps.versionFacts.EXPECT().ReadVersionFacts(ctx, testGameUUID, previousVersionUUID).Return(versions.VersionFacts{}, versions.ErrVersionNotFound)
			},
			versionUUID: previousVersionUUID,
			expected:    VersionSwitch{Outcome: SwitchVersionNotFound},
		},
		"only_the_owner_chooses": {
			setup: func(deps dependencies) {
				deps.owners.EXPECT().CheckOwnership(ctx, testGameUUID, testUserUUID).Return(game.Ownership{Outcome: game.OwnershipNotFound}, nil)
			},
			versionUUID: previousVersionUUID,
			expected:    VersionSwitch{Outcome: SwitchNotFound},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			m, deps := newFinishTestManager(t)
			tc.setup(deps)
			switched, err := m.SwitchCurrentVersion(ctx, testUserUUID, testGameUUID, tc.versionUUID)
			require.NoError(t, err)
			require.Equal(t, tc.expected, switched)
		})
	}
}
