package publication

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// fakeQueue keeps the tasks a write left behind, so a test can check the
// analytics event without a worker.
type fakeQueue struct {
	tasks []queuedTask
}

type queuedTask struct {
	taskType string
	payload  any
	key      string
}

func (q *fakeQueue) Enqueue(_ *gorm.DB, taskType string, payload any, _ time.Time, key string) error {
	q.tasks = append(q.tasks, queuedTask{taskType: taskType, payload: payload, key: key})
	return nil
}

type fixture struct {
	db      *gorm.DB
	manager *Manager
	queue   *fakeQueue
	owner   string
	game    string
	gameID  uint
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := testdb.OpenGameDB(t)
	queue := &fakeQueue{}
	manager := New(db, queue)
	manager.now = func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }

	owner := uuid.NewString()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid, category_id)
		VALUES (?, 'A game', 'About it', ?, (SELECT id FROM game_categories WHERE slug = 'memory'))
	`, gameUUID, owner).Error)
	var ids []uint
	require.NoError(t, db.Raw(`SELECT id FROM games WHERE uuid = ?`, gameUUID).Scan(&ids).Error)
	require.Len(t, ids, 1)
	return fixture{db: db, manager: manager, queue: queue, owner: owner, game: gameUUID, gameID: ids[0]}
}

func (f fixture) request(t *testing.T, version string, key string) game.RequestedPublication {
	t.Helper()
	requested, err := f.manager.RequestPublication(context.Background(), game.PublicationRequest{
		OwnerUUID: f.owner, GameUUID: f.game, VersionUUID: version, IdempotencyKey: key,
		Facts: game.VersionFacts{Languages: []string{"es"}, MinPlayers: 1, MaxPlayers: 8, Devices: "both"},
	})
	require.NoError(t, err)
	return requested
}

func (f fixture) statusOf(t *testing.T, publicationUUID string) string {
	t.Helper()
	var rows []struct{ Status string }
	require.NoError(t, f.db.Raw(`SELECT status FROM game_publications WHERE uuid = ?`, publicationUUID).Scan(&rows).Error)
	require.Len(t, rows, 1)
	return rows[0].Status
}

// offeredVersion reads the version Discovery currently shows for the game,
// or nil when it shows nothing.
func (f fixture) offeredVersion(t *testing.T) *string {
	t.Helper()
	var rows []struct{ VersionUUID *string }
	require.NoError(t, f.db.Raw(`
		SELECT p.version_uuid FROM games g JOIN game_publications p ON p.id = g.offered_publication_id
		WHERE g.uuid = ?
	`, f.game).Scan(&rows).Error)
	if len(rows) == 0 {
		return nil
	}
	return rows[0].VersionUUID
}

func TestRequestPublicationIntegration(t *testing.T) {
	ctx := context.Background()

	t.Run("freezes_the_card_and_leaves_the_analytics_event", func(t *testing.T) {
		f := newFixture(t)
		version := uuid.NewString()
		requested := f.request(t, version, "k1")
		require.Equal(t, game.PublicationRequested, requested.Outcome)
		require.Equal(t, game.PublicationSubmitted, game.PublicationStatus(f.statusOf(t, requested.UUID)))

		var rows []struct {
			Card       []byte
			Languages  []byte
			PlayersMax int
		}
		require.NoError(t, f.db.Raw(`
			SELECT card, languages, players_max FROM game_publications WHERE uuid = ?
		`, requested.UUID).Scan(&rows).Error)
		require.Len(t, rows, 1)
		var card cardSnapshot
		require.NoError(t, json.Unmarshal(rows[0].Card, &card))
		require.Equal(t, "A game", card.Name)
		require.Equal(t, "About it", card.Description)
		require.Equal(t, 8, rows[0].PlayersMax)

		require.Len(t, f.queue.tasks, 1)
		require.Equal(t, txqueue.TypeAnalyticsEvent, f.queue.tasks[0].taskType)
	})

	t.Run("a_newer_request_supersedes_the_one_waiting", func(t *testing.T) {
		f := newFixture(t)
		first := f.request(t, uuid.NewString(), "k1")
		second := f.request(t, uuid.NewString(), "k2")
		require.Equal(t, first.UUID, second.SupersededUUID)
		require.Equal(t, string(game.PublicationSuperseded), f.statusOf(t, first.UUID))
		require.Equal(t, string(game.PublicationSubmitted), f.statusOf(t, second.UUID))
	})

	t.Run("the_same_key_freezes_one_combination", func(t *testing.T) {
		f := newFixture(t)
		version := uuid.NewString()
		first := f.request(t, version, "k1")
		again := f.request(t, version, "k1")
		require.Equal(t, game.PublicationRequestRepeated, again.Outcome)
		require.Equal(t, first.UUID, again.UUID)
	})

	t.Run("a_declared_private_game_never_reaches_the_queue", func(t *testing.T) {
		f := newFixture(t)
		requested, err := f.manager.RequestPublication(ctx, game.PublicationRequest{
			OwnerUUID: f.owner, GameUUID: f.game, VersionUUID: uuid.NewString(),
			PrivateContentDeclared: true, IdempotencyKey: "k1",
		})
		require.NoError(t, err)
		require.Equal(t, game.PublicationPrivateContent, requested.Outcome)

		var count int64
		require.NoError(t, f.db.Raw(`SELECT COUNT(*) FROM game_publications WHERE game_id = ?`, f.gameID).Scan(&count).Error)
		require.Zero(t, count)
	})

	t.Run("a_card_without_a_category_cannot_be_published", func(t *testing.T) {
		f := newFixture(t)
		require.NoError(t, f.db.Exec(`UPDATE games SET category_id = NULL WHERE id = ?`, f.gameID).Error)
		requested := f.request(t, uuid.NewString(), "k1")
		require.Equal(t, game.PublicationCategoryRequired, requested.Outcome)
	})

	t.Run("someone_else_finds_nothing", func(t *testing.T) {
		f := newFixture(t)
		requested, err := f.manager.RequestPublication(ctx, game.PublicationRequest{
			OwnerUUID: uuid.NewString(), GameUUID: f.game, VersionUUID: uuid.NewString(), IdempotencyKey: "k1",
		})
		require.NoError(t, err)
		require.Equal(t, game.PublicationRequestNotFound, requested.Outcome)
	})
}

func TestReviewDecisionIntegration(t *testing.T) {
	ctx := context.Background()
	admin := uuid.NewString()

	t.Run("approving_offers_the_combination_and_marks_the_first_publication", func(t *testing.T) {
		f := newFixture(t)
		version := uuid.NewString()
		requested := f.request(t, version, "k1")

		applied, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, true, "", admin)
		require.NoError(t, err)
		require.Equal(t, game.DecisionApplied, applied.Outcome)
		require.True(t, applied.Offered)
		require.Equal(t, &version, f.offeredVersion(t))

		var rows []struct {
			PublishedAt *time.Time
			Academic    bool
		}
		require.NoError(t, f.db.Raw(`SELECT published_at, academic FROM games WHERE uuid = ?`, f.game).Scan(&rows).Error)
		require.Len(t, rows, 1)
		require.NotNil(t, rows[0].PublishedAt)
	})

	t.Run("an_update_under_review_keeps_the_previous_combination_offered", func(t *testing.T) {
		f := newFixture(t)
		approvedVersion := uuid.NewString()
		first := f.request(t, approvedVersion, "k1")
		_, err := f.manager.ApplyReviewDecision(ctx, first.UUID, true, "", admin)
		require.NoError(t, err)

		// The owner edits the card and submits a newer version; nothing
		// public moves until that one is decided.
		require.NoError(t, f.db.Exec(`UPDATE games SET name = 'Edited' WHERE id = ?`, f.gameID).Error)
		f.request(t, uuid.NewString(), "k2")
		require.Equal(t, &approvedVersion, f.offeredVersion(t))

		var cards [][]byte
		require.NoError(t, f.db.Raw(`SELECT card FROM game_publications WHERE uuid = ?`, first.UUID).Scan(&cards).Error)
		var card cardSnapshot
		require.NoError(t, json.Unmarshal(cards[0], &card))
		require.Equal(t, "A game", card.Name)
	})

	t.Run("denying_carries_the_note_and_changes_nothing_public", func(t *testing.T) {
		f := newFixture(t)
		requested := f.request(t, uuid.NewString(), "k1")
		applied, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, false, "Images are not yours", admin)
		require.NoError(t, err)
		require.Equal(t, game.DecisionApplied, applied.Outcome)
		require.False(t, applied.Offered)
		require.Equal(t, string(game.PublicationDenied), f.statusOf(t, requested.UUID))
		require.Nil(t, f.offeredVersion(t))

		var notes []string
		require.NoError(t, f.db.Raw(`SELECT note FROM game_publications WHERE uuid = ?`, requested.UUID).Scan(&notes).Error)
		require.Equal(t, "Images are not yours", notes[0])
	})

	t.Run("a_decision_on_a_deleted_game_is_moot", func(t *testing.T) {
		f := newFixture(t)
		requested := f.request(t, uuid.NewString(), "k1")
		deleted, err := f.manager.DeleteGame(ctx, f.owner, f.game)
		require.NoError(t, err)
		require.Equal(t, game.GameDeleted, deleted.Outcome)

		applied, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, true, "", admin)
		require.NoError(t, err)
		require.Equal(t, game.DecisionMoot, applied.Outcome)
		require.Nil(t, f.offeredVersion(t))
	})

	t.Run("the_same_decision_twice_changes_nothing", func(t *testing.T) {
		f := newFixture(t)
		requested := f.request(t, uuid.NewString(), "k1")
		_, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, true, "", admin)
		require.NoError(t, err)
		again, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, true, "", admin)
		require.NoError(t, err)
		require.Equal(t, game.DecisionRepeated, again.Outcome)
	})
}

func TestOfferingIntegration(t *testing.T) {
	ctx := context.Background()
	admin := uuid.NewString()

	t.Run("unpublishing_keeps_the_approval_and_republishing_needs_no_review", func(t *testing.T) {
		f := newFixture(t)
		version := uuid.NewString()
		requested := f.request(t, version, "k1")
		_, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, true, "", admin)
		require.NoError(t, err)

		withdrawn, err := f.manager.SetOffering(ctx, f.owner, f.game, false)
		require.NoError(t, err)
		require.Equal(t, game.OfferingChanged, withdrawn.Outcome)
		require.False(t, withdrawn.Offered)
		require.Equal(t, string(game.PublicationApproved), f.statusOf(t, requested.UUID))

		again, err := f.manager.SetOffering(ctx, f.owner, f.game, true)
		require.NoError(t, err)
		require.Equal(t, game.OfferingChanged, again.Outcome)
		require.True(t, again.Offered)
		require.Equal(t, &version, f.offeredVersion(t))

		var changes []struct{ Offered bool }
		require.NoError(t, f.db.Raw(`
			SELECT offered FROM game_offering_changes WHERE game_id = ? ORDER BY id
		`, f.gameID).Scan(&changes).Error)
		require.Equal(t, []struct{ Offered bool }{{false}, {true}}, changes)
	})

	t.Run("offering_a_game_with_no_approval_refuses", func(t *testing.T) {
		f := newFixture(t)
		withdrawn, err := f.manager.SetOffering(ctx, f.owner, f.game, false)
		require.NoError(t, err)
		require.Equal(t, game.OfferingChanged, withdrawn.Outcome)

		again, err := f.manager.SetOffering(ctx, f.owner, f.game, true)
		require.NoError(t, err)
		require.Equal(t, game.OfferingNoApproval, again.Outcome)
	})

	t.Run("repeating_a_withdrawal_changes_nothing", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.manager.SetOffering(ctx, f.owner, f.game, false)
		require.NoError(t, err)
		again, err := f.manager.SetOffering(ctx, f.owner, f.game, false)
		require.NoError(t, err)
		require.Equal(t, game.OfferingUnchanged, again.Outcome)
	})
}

func TestDeleteGameIntegration(t *testing.T) {
	ctx := context.Background()

	t.Run("deleting_is_idempotent_and_cancels_what_was_waiting", func(t *testing.T) {
		f := newFixture(t)
		requested := f.request(t, uuid.NewString(), "k1")

		deleted, err := f.manager.DeleteGame(ctx, f.owner, f.game)
		require.NoError(t, err)
		require.Equal(t, game.GameDeleted, deleted.Outcome)
		require.Equal(t, string(game.PublicationCancelled), f.statusOf(t, requested.UUID))

		again, err := f.manager.DeleteGame(ctx, f.owner, f.game)
		require.NoError(t, err)
		require.Equal(t, game.GameAlreadyDeleted, again.Outcome)
	})

	t.Run("someone_else_deletes_nothing", func(t *testing.T) {
		f := newFixture(t)
		deleted, err := f.manager.DeleteGame(ctx, uuid.NewString(), f.game)
		require.NoError(t, err)
		require.Equal(t, game.GameDeletionNotFound, deleted.Outcome)
	})
}

func TestApplyBlockIntegration(t *testing.T) {
	ctx := context.Background()
	admin := uuid.NewString()

	t.Run("blocking_cancels_what_was_waiting_and_refuses_new_requests", func(t *testing.T) {
		f := newFixture(t)
		requested := f.request(t, uuid.NewString(), "k1")
		measure := uuid.NewString()

		applied, err := f.manager.ApplyBlock(ctx, f.game, true, "unsafe_content", measure)
		require.NoError(t, err)
		require.Equal(t, game.BlockApplied, applied.Outcome)
		require.True(t, applied.Blocked)
		require.Equal(t, f.owner, applied.OwnerUUID)
		require.Equal(t, string(game.PublicationCancelled), f.statusOf(t, requested.UUID))

		refused := f.request(t, uuid.NewString(), "k2")
		require.Equal(t, game.PublicationBlocked, refused.Outcome)
	})

	t.Run("the_same_measure_executes_once", func(t *testing.T) {
		f := newFixture(t)
		measure := uuid.NewString()
		_, err := f.manager.ApplyBlock(ctx, f.game, true, "unsafe_content", measure)
		require.NoError(t, err)
		again, err := f.manager.ApplyBlock(ctx, f.game, true, "unsafe_content", measure)
		require.NoError(t, err)
		require.Equal(t, game.BlockUnchanged, again.Outcome)

		var count int64
		require.NoError(t, f.db.Raw(`SELECT COUNT(*) FROM game_blocks WHERE game_id = ?`, f.gameID).Scan(&count).Error)
		require.EqualValues(t, 1, count)
	})

	t.Run("lifting_a_block_puts_back_what_it_removed", func(t *testing.T) {
		f := newFixture(t)
		version := uuid.NewString()
		requested := f.request(t, version, "k1")
		_, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, true, "", admin)
		require.NoError(t, err)

		_, err = f.manager.ApplyBlock(ctx, f.game, true, "unsafe_content", uuid.NewString())
		require.NoError(t, err)
		_, err = f.manager.ApplyBlock(ctx, f.game, false, "", uuid.NewString())
		require.NoError(t, err)

		var rows []struct{ BlockedAt *time.Time }
		require.NoError(t, f.db.Raw(`SELECT blocked_at FROM games WHERE uuid = ?`, f.game).Scan(&rows).Error)
		require.Nil(t, rows[0].BlockedAt)
		require.Equal(t, &version, f.offeredVersion(t))
	})

	t.Run("a_blocked_game_cannot_be_offered_again", func(t *testing.T) {
		f := newFixture(t)
		requested := f.request(t, uuid.NewString(), "k1")
		_, err := f.manager.ApplyReviewDecision(ctx, requested.UUID, true, "", admin)
		require.NoError(t, err)
		_, err = f.manager.SetOffering(ctx, f.owner, f.game, false)
		require.NoError(t, err)
		_, err = f.manager.ApplyBlock(ctx, f.game, true, "unsafe_content", uuid.NewString())
		require.NoError(t, err)

		again, err := f.manager.SetOffering(ctx, f.owner, f.game, true)
		require.NoError(t, err)
		require.Equal(t, game.OfferingBlocked, again.Outcome)
	})
}
