package gameauthoring

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/play/versions"
)

// newFinishTestManager is newTestManager without a default answer for
// releases being published, which these tests decide.
func newFinishTestManager(t *testing.T) (*Manager, dependencies) {
	ctrl := gomock.NewController(t)
	deps := dependencies{games: NewMockgameCreator(ctrl), editions: NewMockeditableVersionFinder(ctrl), drafts: NewMockdraftWriter(ctrl), links: NewMockresourceLinkWriter(ctrl), previews: NewMockpreviewStarter(ctrl), publications: NewMockgamePublisher(ctrl), versions: NewMockversionPublisher(ctrl), cards: NewMockcardNamer(ctrl), templates: NewMocktemplateFinder(ctrl), choices: NewMockversionChooser(ctrl), owners: NewMockgameOwnershipChecker(ctrl), versionFacts: NewMockversionFactsReader(ctrl), limits: NewMockuserLimitReader(ctrl), provenances: NewMockprovenanceRecorder(ctrl)}
	deps.publications.EXPECT().FindPublication(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	gate, market := allowingMarket()
	deps.market = market
	return New(gate, deps.games, deps.editions, deps.drafts, deps.links, deps.previews, deps.publications, deps.versions, deps.cards, deps.templates, deps.choices, deps.owners, deps.versionFacts, deps.limits, deps.provenances), deps
}

func TestFinishVersion(t *testing.T) {
	ctx := context.Background()
	editable := game.EditableVersion{Outcome: game.EditableVersionFound, VersionUUID: testVersionUUID}
	release := game.Release{UUID: "11111111-0000-4000-8000-000000000001", GameUUID: testGameUUID, Sequence: 1, VersionUUID: testVersionUUID, Revision: 3}

	// freezes is everything from the ready check to the completed release,
	// which every successful finish goes through.
	freezes := func(deps dependencies) {
		deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
		deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(editable, nil)
		deps.versions.EXPECT().CheckPublication(ctx, testVersionUUID).Return(versions.PublishReadiness{Outcome: versions.PublishReady, Revision: 3}, nil)
		deps.publications.EXPECT().BeginPublication(ctx, testUserUUID, testGameUUID, int64(3), testKey).Return(game.Publication{Outcome: game.PublicationStarted, Release: &release}, nil)
		deps.versions.EXPECT().FreezeVersion(ctx, testGameUUID, testVersionUUID, int64(3)).Return(versions.FrozenVersion{Outcome: versions.FreezeFrozen, Revision: 3, Languages: []string{"es", "en"}}, nil)
		deps.publications.EXPECT().CompletePublication(ctx, release.UUID, []string{"es", "en"}).Return(release, nil)
		deps.versions.EXPECT().CleanUnusedObjects(ctx).Return(versions.CleanedObjects{Assets: 1}, nil)
	}

	tests := map[string]struct {
		setup             func(deps dependencies)
		useForNewSessions bool
		expected          FinishedVersion
		wantErr           bool
	}{
		"finishing_freezes_the_version_and_chooses_it_for_new_sessions": {
			setup: func(deps dependencies) {
				freezes(deps)
				// The default choice is the platform's, so no user is recorded.
				deps.choices.EXPECT().ChooseVersion(ctx, testUserUUID, testGameUUID, testVersionUUID, "").Return(game.VersionChoice{Outcome: game.VersionChosen, ChosenVersionUUID: testVersionUUID}, nil)
			},
			useForNewSessions: true,
			expected:          FinishedVersion{Outcome: VersionFinished, Release: &release, ChosenForNewSessions: true},
		},
		"finishing_without_the_default_choice_leaves_the_current_version_in_place": {
			setup:             freezes,
			useForNewSessions: false,
			expected:          FinishedVersion{Outcome: VersionFinished, Release: &release},
		},
		"a_failed_cleanup_does_not_fail_the_finish": {
			setup: func(deps dependencies) {
				deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
				deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(editable, nil)
				deps.versions.EXPECT().CheckPublication(ctx, testVersionUUID).Return(versions.PublishReadiness{Outcome: versions.PublishReady, Revision: 3}, nil)
				deps.publications.EXPECT().BeginPublication(ctx, testUserUUID, testGameUUID, int64(3), testKey).Return(game.Publication{Outcome: game.PublicationStarted, Release: &release}, nil)
				deps.versions.EXPECT().FreezeVersion(ctx, testGameUUID, testVersionUUID, int64(3)).Return(versions.FrozenVersion{Outcome: versions.FreezeFrozen, Revision: 3, Languages: []string{"es", "en"}}, nil)
				deps.publications.EXPECT().CompletePublication(ctx, release.UUID, []string{"es", "en"}).Return(release, nil)
				deps.versions.EXPECT().CleanUnusedObjects(ctx).Return(versions.CleanedObjects{}, errors.New("storage down"))
			},
			useForNewSessions: false,
			expected:          FinishedVersion{Outcome: VersionFinished, Release: &release},
		},
		"a_blocker_refuses_the_finish_and_records_nothing": {
			setup: func(deps dependencies) {
				deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
				deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(editable, nil)
				deps.versions.EXPECT().CheckPublication(ctx, testVersionUUID).Return(versions.PublishReadiness{Outcome: versions.PublishNotReady, Revision: 3, Blockers: []versions.PublishBlocker{
					{Code: versions.PublishBuildNotSucceeded, BuildStatus: "FAILED"},
					{Code: versions.PublishMissingRequiredAssets, Keys: []string{"cardBack"}},
				}}, nil)
			},
			useForNewSessions: true,
			expected: FinishedVersion{Outcome: FinishNotReady, Blockers: []PublishBlocker{
				{Code: "build_not_succeeded", BuildStatus: "FAILED"},
				{Code: "missing_required_assets", Keys: []string{"cardBack"}},
			}},
		},
		"the_card_without_a_name_is_not_ready": {
			setup: func(deps dependencies) {
				deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
				deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(editable, nil)
				deps.versions.EXPECT().CheckPublication(ctx, testVersionUUID).Return(versions.PublishReadiness{Outcome: versions.PublishReady, Revision: 3}, nil)
				deps.publications.EXPECT().BeginPublication(ctx, testUserUUID, testGameUUID, int64(3), testKey).Return(game.Publication{Outcome: game.PublicationNotReady, Blockers: []string{"name_required"}}, nil)
			},
			useForNewSessions: true,
			expected:          FinishedVersion{Outcome: FinishNotReady, Blockers: []PublishBlocker{{Code: "name_required"}}},
		},
		"a_revision_moved_meanwhile_abandons_the_release": {
			setup: func(deps dependencies) {
				deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
				deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(editable, nil)
				deps.versions.EXPECT().CheckPublication(ctx, testVersionUUID).Return(versions.PublishReadiness{Outcome: versions.PublishReady, Revision: 3}, nil)
				deps.publications.EXPECT().BeginPublication(ctx, testUserUUID, testGameUUID, int64(3), testKey).Return(game.Publication{Outcome: game.PublicationStarted, Release: &release}, nil)
				deps.versions.EXPECT().FreezeVersion(ctx, testGameUUID, testVersionUUID, int64(3)).Return(versions.FrozenVersion{Outcome: versions.FreezeNotReady, Revision: 4, Blockers: []versions.PublishBlocker{{Code: versions.PublishRevisionChanged}}}, nil)
				deps.publications.EXPECT().AbandonPublication(ctx, release.UUID, "revision_changed").Return(release, nil)
			},
			useForNewSessions: true,
			expected:          FinishedVersion{Outcome: FinishNotReady, Release: &release, Blockers: []PublishBlocker{{Code: "revision_changed"}}},
		},
		"a_release_a_crash_left_is_completed_first": {
			setup: func(deps dependencies) {
				gomock.InOrder(
					deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(&release, nil),
					deps.versions.EXPECT().FreezeVersion(ctx, testGameUUID, testVersionUUID, int64(3)).Return(versions.FrozenVersion{Outcome: versions.FreezeAlreadyFrozen, Revision: 3, Languages: []string{"es", "en"}}, nil),
					deps.publications.EXPECT().CompletePublication(ctx, release.UUID, []string{"es", "en"}).Return(release, nil),
					deps.versions.EXPECT().CleanUnusedObjects(ctx).Return(versions.CleanedObjects{}, nil),
					deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(game.EditableVersion{Outcome: game.EditableVersionNotEditable}, nil),
				)
			},
			useForNewSessions: true,
			expected:          FinishedVersion{Outcome: FinishNotEditable},
		},
		"a_retry_of_a_completed_release_answers_it_and_chooses_again": {
			setup: func(deps dependencies) {
				deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
				deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(editable, nil)
				deps.versions.EXPECT().CheckPublication(ctx, testVersionUUID).Return(versions.PublishReadiness{Outcome: versions.PublishReady, Revision: 3}, nil)
				deps.publications.EXPECT().BeginPublication(ctx, testUserUUID, testGameUUID, int64(3), testKey).Return(game.Publication{Outcome: game.PublicationCompleted, Release: &release}, nil)
				// Choosing the already chosen version records nothing.
				deps.choices.EXPECT().ChooseVersion(ctx, testUserUUID, testGameUUID, testVersionUUID, "").Return(game.VersionChoice{Outcome: game.VersionChoiceUnchanged, ChosenVersionUUID: testVersionUUID}, nil)
			},
			useForNewSessions: true,
			expected:          FinishedVersion{Outcome: VersionFinished, Release: &release, ChosenForNewSessions: true},
		},
		"another_users_game_is_not_found": {
			setup: func(deps dependencies) {
				deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
				deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(game.EditableVersion{Outcome: game.EditableVersionNotFound}, nil)
			},
			useForNewSessions: true,
			expected:          FinishedVersion{Outcome: FinishNotFound},
		},
		"a_reused_key_keeps_its_error": {
			setup: func(deps dependencies) {
				deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
				deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(editable, nil)
				deps.versions.EXPECT().CheckPublication(ctx, testVersionUUID).Return(versions.PublishReadiness{Outcome: versions.PublishReady, Revision: 3}, nil)
				deps.publications.EXPECT().BeginPublication(ctx, testUserUUID, testGameUUID, int64(3), testKey).Return(game.Publication{}, game.ErrIdempotencyConflict)
			},
			useForNewSessions: true,
			wantErr:           true,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			m, deps := newFinishTestManager(t)
			tc.setup(deps)
			finished, err := m.FinishVersion(ctx, testUserUUID, testGameUUID, nil, tc.useForNewSessions, testKey)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.expected, finished)
		})
	}
}

func TestFinishVersionRetryOfAnEndedRelease(t *testing.T) {
	ctx := context.Background()
	release := game.Release{UUID: "r-1", VersionUUID: testVersionUUID, Revision: 3}
	ctrl := gomock.NewController(t)
	deps := dependencies{publications: NewMockgamePublisher(ctrl)}
	gate, _ := allowingMarket()
	m := New(gate, nil, nil, nil, nil, nil, deps.publications, nil, nil, nil, nil, nil, nil, nil, nil)
	gomock.InOrder(
		deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil),
		deps.publications.EXPECT().FindPublication(ctx, testUserUUID, testGameUUID, testKey).Return(&game.Publication{Outcome: game.PublicationCompleted, Release: &release}, nil),
	)
	finished, err := m.FinishVersion(ctx, testUserUUID, testGameUUID, nil, false, testKey)
	require.NoError(t, err)
	require.Equal(t, FinishedVersion{Outcome: VersionFinished, Release: &release}, finished)
}

func TestFinishVersionWithName(t *testing.T) {
	ctx := context.Background()
	name := "Memoria"

	t.Run("a refused name is not ready and nothing else runs", func(t *testing.T) {
		m, deps := newFinishTestManager(t)
		deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
		deps.cards.EXPECT().UpdateCard(ctx, testUserUUID, testGameUUID, game.CardChange{Name: &name}).Return(game.CardEdit{Outcome: game.CardInvalid}, nil)
		finished, err := m.FinishVersion(ctx, testUserUUID, testGameUUID, &name, true, testKey)
		require.NoError(t, err)
		require.Equal(t, FinishedVersion{Outcome: FinishNotReady, Blockers: []PublishBlocker{{Code: "invalid_name"}}}, finished)
	})

	t.Run("the name is set on the card before validating", func(t *testing.T) {
		m, deps := newFinishTestManager(t)
		gomock.InOrder(
			deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil),
			deps.cards.EXPECT().UpdateCard(ctx, testUserUUID, testGameUUID, game.CardChange{Name: &name}).Return(game.CardEdit{Outcome: game.CardDone}, nil),
			deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(game.EditableVersion{Outcome: game.EditableVersionNotEditable}, nil),
		)
		finished, err := m.FinishVersion(ctx, testUserUUID, testGameUUID, &name, true, testKey)
		require.NoError(t, err)
		require.Equal(t, FinishNotEditable, finished.Outcome)
	})
}

func TestOpenEdition(t *testing.T) {
	ctx := context.Background()
	const baseVersion = "22222222-0000-4000-8000-000000000002"

	t.Run("opens the edition and builds it from the finished version", func(t *testing.T) {
		m, deps := newFinishTestManager(t)
		gomock.InOrder(
			deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil),
			deps.publications.EXPECT().OpenEdition(ctx, testUserUUID, testGameUUID, testKey).Return(game.Edition{Outcome: game.EditionOpened, VersionUUID: testVersionUUID, BaseVersionUUID: baseVersion}, nil),
			deps.drafts.EXPECT().CreateDraftVersion(ctx, testGameUUID, testVersionUUID, versions.DraftStart{FromVersionUUID: baseVersion}).Return(versions.DraftVersion{Outcome: versions.DraftCreated, Revision: 1}, nil),
		)
		opened, err := m.OpenEdition(ctx, testUserUUID, testGameUUID, testKey)
		require.NoError(t, err)
		require.Equal(t, EditionOpening{Outcome: game.EditionOpened, VersionUUID: testVersionUUID, Revision: 1}, opened)
	})

	t.Run("a game whose first version is not finished has no new edition", func(t *testing.T) {
		m, deps := newFinishTestManager(t)
		deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
		deps.publications.EXPECT().OpenEdition(ctx, testUserUUID, testGameUUID, testKey).Return(game.Edition{Outcome: game.EditionNotPublished}, nil)
		opened, err := m.OpenEdition(ctx, testUserUUID, testGameUUID, testKey)
		require.NoError(t, err)
		require.Equal(t, game.EditionNotPublished, opened.Outcome)
	})

	t.Run("a later edition missing in Play is repaired from the finished version", func(t *testing.T) {
		m, deps := newFinishTestManager(t)
		deps.publications.EXPECT().FindPendingPublication(ctx, testUserUUID, testGameUUID).Return(nil, nil)
		deps.editions.EXPECT().FindEditableVersion(ctx, testGameUUID, testUserUUID).Return(game.EditableVersion{Outcome: game.EditableVersionFound, VersionUUID: testVersionUUID, BaseVersionUUID: baseVersion}, nil)
		gomock.InOrder(
			deps.drafts.EXPECT().RemoveAsset(ctx, testVersionUUID, "cardBack", testKey, "web").Return(versions.DraftAssetResult{}, versions.ErrDraftNotFound),
			deps.drafts.EXPECT().CreateDraftVersion(ctx, testGameUUID, testVersionUUID, versions.DraftStart{FromVersionUUID: baseVersion}).Return(versions.DraftVersion{Outcome: versions.DraftCreated, Revision: 1}, nil),
			deps.drafts.EXPECT().RemoveAsset(ctx, testVersionUUID, "cardBack", testKey, "web").Return(versions.DraftAssetResult{Outcome: versions.DraftAssetUnchanged, Revision: 1}, nil),
		)
		_, err := m.RemoveDraftAsset(ctx, testUserUUID, testGameUUID, "cardBack", testKey, "web")
		require.NoError(t, err)
	})
}
