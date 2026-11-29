package gamepublication

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/orchestrator/marketgate"
	"github.com/diegobermudez03/playhoot/play/versions"
)

type dependencies struct {
	gate     *Mockgate
	facts    *MockversionFactsReader
	games    *Mockpublications
	reviews  *Mockreviews
	measures    *Mockmeasures
	templates   *MocktemplateManager
	permissions *MockpermissionTexts
}

func newManager(t *testing.T) (*Manager, dependencies) {
	t.Helper()
	ctrl := gomock.NewController(t)
	deps := dependencies{
		gate: NewMockgate(ctrl), facts: NewMockversionFactsReader(ctrl), games: NewMockpublications(ctrl),
		reviews: NewMockreviews(ctrl), measures: NewMockmeasures(ctrl),
		templates: NewMocktemplateManager(ctrl), permissions: NewMockpermissionTexts(ctrl),
	}
	return New(deps.gate, deps.facts, deps.games, deps.reviews, deps.measures, deps.templates, deps.permissions), deps
}

func TestRequestPublication(t *testing.T) {
	ctx := context.Background()
	asked := Submission{
		UserUUID: uuid.NewString(), GameUUID: uuid.NewString(), VersionUUID: uuid.NewString(), IdempotencyKey: "k1",
	}

	t.Run("the_market_gate_runs_before_anything_is_frozen", func(t *testing.T) {
		manager, deps := newManager(t)
		owed := &marketgate.DeclarationRequiredError{Function: compliance.FunctionPublishGames}
		deps.gate.EXPECT().Require(gomock.Any(), asked.UserUUID, compliance.FunctionPublishGames, "").Return(owed)

		_, err := manager.RequestPublication(ctx, asked)

		var declaration *marketgate.DeclarationRequiredError
		require.True(t, errors.As(err, &declaration))
	})

	t.Run("a_version_still_being_edited_is_not_offered", func(t *testing.T) {
		manager, deps := newManager(t)
		deps.gate.EXPECT().Require(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
		deps.facts.EXPECT().ReadVersionFacts(gomock.Any(), asked.GameUUID, asked.VersionUUID).
			Return(versions.VersionFacts{}, versions.ErrVersionNotExecutable)

		submitted, err := manager.RequestPublication(ctx, asked)
		require.NoError(t, err)
		require.Equal(t, PublicationVersionNotReady, submitted.Outcome)
	})

	t.Run("the_version_facts_are_copied_into_the_combination_and_a_task_opens", func(t *testing.T) {
		manager, deps := newManager(t)
		publicationUUID, reviewUUID, owner := uuid.NewString(), uuid.NewString(), uuid.NewString()
		deps.gate.EXPECT().Require(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
		deps.facts.EXPECT().ReadVersionFacts(gomock.Any(), gomock.Any(), gomock.Any()).Return(versions.VersionFacts{
			Languages: []string{"es", "en"}, MinPlayers: 2, MaxPlayers: 10, Devices: "both",
		}, nil)
		deps.games.EXPECT().RequestPublication(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, request game.PublicationRequest) (game.RequestedPublication, error) {
				require.Equal(t, []string{"es", "en"}, request.Facts.Languages)
				require.Equal(t, 10, request.Facts.MaxPlayers)
				return game.RequestedPublication{Outcome: game.PublicationRequested, UUID: publicationUUID, OwnerUUID: owner}, nil
			})
		deps.reviews.EXPECT().SubmitReview(gomock.Any(), moderation.Submission{
			Kind: moderation.ReviewPublication, GameUUID: asked.GameUUID, PublicationUUID: publicationUUID, OwnerUUID: owner,
		}).Return(moderation.Submitted{Outcome: moderation.ReviewOpened, Task: moderation.ReviewTask{UUID: reviewUUID}}, nil)

		submitted, err := manager.RequestPublication(ctx, asked)
		require.NoError(t, err)
		require.Equal(t, PublicationSubmitted, submitted.Outcome)
		require.Equal(t, reviewUUID, submitted.ReviewUUID)
	})

	t.Run("a_private_game_never_reaches_the_queue", func(t *testing.T) {
		manager, deps := newManager(t)
		deps.gate.EXPECT().Require(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
		deps.facts.EXPECT().ReadVersionFacts(gomock.Any(), gomock.Any(), gomock.Any()).Return(versions.VersionFacts{}, nil)
		deps.games.EXPECT().RequestPublication(gomock.Any(), gomock.Any()).
			Return(game.RequestedPublication{Outcome: game.PublicationPrivateContent}, nil)

		submitted, err := manager.RequestPublication(ctx, asked)
		require.NoError(t, err)
		require.Equal(t, PublicationPrivateContent, submitted.Outcome)
	})
}

func TestReviewPublication(t *testing.T) {
	ctx := context.Background()
	admin := uuid.NewString()

	t.Run("an_approval_lands_on_the_game_and_offers_it", func(t *testing.T) {
		manager, deps := newManager(t)
		task := moderation.ReviewTask{UUID: uuid.NewString(), GameUUID: uuid.NewString(), PublicationUUID: uuid.NewString()}
		deps.reviews.EXPECT().FindReview(gomock.Any(), task.UUID).Return(&task, nil)
		deps.games.EXPECT().FindGameForAdmin(gomock.Any(), task.GameUUID).Return(&game.AdminGame{UUID: task.GameUUID}, nil)
		deps.reviews.EXPECT().DecideReview(gomock.Any(), task.UUID, moderation.Approve, "", admin).
			Return(moderation.Decided{Outcome: moderation.ReviewDecided}, nil)
		deps.games.EXPECT().ApplyReviewDecision(gomock.Any(), task.PublicationUUID, true, "", admin).
			Return(game.AppliedDecision{Outcome: game.DecisionApplied, Offered: true}, nil)

		decided, err := manager.ReviewPublication(ctx, admin, task.UUID, true, "")
		require.NoError(t, err)
		require.Equal(t, ReviewRecorded, decided.Outcome)
		require.True(t, decided.Offered)
	})

	t.Run("a_game_blocked_while_it_waited_makes_the_decision_moot", func(t *testing.T) {
		manager, deps := newManager(t)
		blocked := time.Now()
		task := moderation.ReviewTask{UUID: uuid.NewString(), GameUUID: uuid.NewString(), PublicationUUID: uuid.NewString()}
		deps.reviews.EXPECT().FindReview(gomock.Any(), task.UUID).Return(&task, nil)
		deps.games.EXPECT().FindGameForAdmin(gomock.Any(), task.GameUUID).
			Return(&game.AdminGame{UUID: task.GameUUID, BlockedAt: &blocked}, nil)
		deps.reviews.EXPECT().CancelReview(gomock.Any(), task.GameUUID).
			Return(moderation.Cancellation{Outcome: moderation.ReviewCancelledNow}, nil)
		deps.games.EXPECT().ApplyReviewDecision(gomock.Any(), task.PublicationUUID, true, "", admin).
			Return(game.AppliedDecision{Outcome: game.DecisionMoot}, nil)

		decided, err := manager.ReviewPublication(ctx, admin, task.UUID, true, "")
		require.NoError(t, err)
		require.Equal(t, ReviewMoot, decided.Outcome)
		require.False(t, decided.Offered)
	})

	t.Run("an_unknown_task_decides_nothing", func(t *testing.T) {
		manager, deps := newManager(t)
		deps.reviews.EXPECT().FindReview(gomock.Any(), gomock.Any()).Return(nil, nil)

		decided, err := manager.ReviewPublication(ctx, admin, uuid.NewString(), true, "")
		require.NoError(t, err)
		require.Equal(t, ReviewNotFound, decided.Outcome)
	})
}

func TestWithdrawGame(t *testing.T) {
	ctx := context.Background()
	user, gameUUID := uuid.NewString(), uuid.NewString()

	t.Run("unpublishing_also_withdraws_the_request_still_waiting", func(t *testing.T) {
		manager, deps := newManager(t)
		deps.games.EXPECT().SetOffering(gomock.Any(), user, gameUUID, false).
			Return(game.Offering{Outcome: game.OfferingChanged}, nil)
		deps.reviews.EXPECT().CancelReview(gomock.Any(), gameUUID).
			Return(moderation.Cancellation{Outcome: moderation.ReviewCancelledNow}, nil)

		decided, err := manager.SetGameOffering(ctx, user, gameUUID, false)
		require.NoError(t, err)
		require.Equal(t, WithdrawDone, decided.Outcome)
		require.False(t, decided.Offered)
	})

	t.Run("republishing_asks_for_no_review", func(t *testing.T) {
		manager, deps := newManager(t)
		deps.games.EXPECT().SetOffering(gomock.Any(), user, gameUUID, true).
			Return(game.Offering{Outcome: game.OfferingChanged, Offered: true}, nil)

		decided, err := manager.SetGameOffering(ctx, user, gameUUID, true)
		require.NoError(t, err)
		require.Equal(t, WithdrawDone, decided.Outcome)
		require.True(t, decided.Offered)
	})

	t.Run("deleting_cancels_what_was_waiting", func(t *testing.T) {
		manager, deps := newManager(t)
		deps.games.EXPECT().DeleteGame(gomock.Any(), user, gameUUID).
			Return(game.Deletion{Outcome: game.GameDeleted}, nil)
		deps.reviews.EXPECT().CancelReview(gomock.Any(), gameUUID).
			Return(moderation.Cancellation{Outcome: moderation.ReviewCancelledNow}, nil)

		deleted, err := manager.DeleteGame(ctx, user, gameUUID)
		require.NoError(t, err)
		require.Equal(t, WithdrawDone, deleted.Outcome)
	})
}

func TestBlockGame(t *testing.T) {
	ctx := context.Background()
	admin, gameUUID, owner := uuid.NewString(), uuid.NewString(), uuid.NewString()

	t.Run("the_measure_is_recorded_before_it_is_executed_and_cancels_the_review", func(t *testing.T) {
		manager, deps := newManager(t)
		measureUUID := uuid.NewString()
		deps.games.EXPECT().FindGameForAdmin(gomock.Any(), gameUUID).
			Return(&game.AdminGame{UUID: gameUUID, OwnerUUID: owner}, nil)
		deps.measures.EXPECT().RecordMeasure(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, request moderation.MeasureRequest) (moderation.Measure, error) {
				require.Equal(t, moderation.MeasureBlockGame, request.Kind)
				require.Equal(t, owner, request.SubjectOwnerUUID)
				return moderation.Measure{Outcome: moderation.MeasureRecorded, UUID: measureUUID}, nil
			})
		deps.games.EXPECT().ApplyBlock(gomock.Any(), gameUUID, true, "unsafe_content", measureUUID).
			Return(game.AppliedBlock{Outcome: game.BlockApplied, Blocked: true, OwnerUUID: owner}, nil)
		deps.reviews.EXPECT().CancelReview(gomock.Any(), gameUUID).
			Return(moderation.Cancellation{Outcome: moderation.ReviewCancelledNow}, nil)

		applied, err := manager.BlockGame(ctx, BlockRequest{
			AdminUUID: admin, GameUUID: gameUUID, Blocked: true, ReasonCode: "unsafe_content", IdempotencyKey: "k1",
		})
		require.NoError(t, err)
		require.Equal(t, BlockDone, applied.Outcome)
		require.Equal(t, measureUUID, applied.MeasureUUID)
	})

	t.Run("lifting_a_block_cancels_no_review", func(t *testing.T) {
		manager, deps := newManager(t)
		measureUUID := uuid.NewString()
		deps.games.EXPECT().FindGameForAdmin(gomock.Any(), gameUUID).
			Return(&game.AdminGame{UUID: gameUUID, OwnerUUID: owner}, nil)
		deps.measures.EXPECT().RecordMeasure(gomock.Any(), gomock.Any()).
			Return(moderation.Measure{Outcome: moderation.MeasureRecorded, UUID: measureUUID}, nil)
		deps.games.EXPECT().ApplyBlock(gomock.Any(), gameUUID, false, "restriction_lifted", measureUUID).
			Return(game.AppliedBlock{Outcome: game.BlockApplied, OwnerUUID: owner}, nil)

		applied, err := manager.BlockGame(ctx, BlockRequest{
			AdminUUID: admin, GameUUID: gameUUID, ReasonCode: "restriction_lifted", IdempotencyKey: "k2",
		})
		require.NoError(t, err)
		require.Equal(t, BlockDone, applied.Outcome)
	})

	t.Run("an_unknown_game_records_no_measure", func(t *testing.T) {
		manager, deps := newManager(t)
		deps.games.EXPECT().FindGameForAdmin(gomock.Any(), gameUUID).Return(nil, nil)

		applied, err := manager.BlockGame(ctx, BlockRequest{
			AdminUUID: admin, GameUUID: gameUUID, Blocked: true, ReasonCode: "unsafe_content", IdempotencyKey: "k1",
		})
		require.NoError(t, err)
		require.Equal(t, BlockGameNotFound, applied.Outcome)
	})
}
