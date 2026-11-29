package main

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/compliance/usecases/acceptances"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/usecases/managetemplate"
	gamepublicationwf "github.com/diegobermudez03/playhoot/game/workflows/publication"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/moderation/usecases/recordmeasure"
	"github.com/diegobermudez03/playhoot/moderation/workflows/reviewqueue"
	"github.com/diegobermudez03/playhoot/notifications"
	"github.com/diegobermudez03/playhoot/notifications/emailproviders"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
	"github.com/diegobermudez03/playhoot/play/versions"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// stubGate lets every function through: the market matrix has its own
// tests, and this walkthrough is about what happens after the gate.
type stubGate struct{}

func (stubGate) Require(context.Context, string, compliance.Function, string) error { return nil }

// stubFacts answers the version facts a combination copies, as Play would.
type stubFacts struct{}

func (stubFacts) ReadVersionFacts(_ context.Context, _ string, versionUUID string) (versions.VersionFacts, error) {
	return versions.VersionFacts{
		VersionUUID: versionUUID, Languages: []string{"es"}, MinPlayers: 1, MaxPlayers: 8, Devices: "both",
	}, nil
}

// TestH4Publication walks a game into Discovery and back out: a request,
// an approval of exactly what was submitted, an update that waits without
// moving anything public, a withdrawal and a return with no second review,
// an administrative block, and a deletion that leaves a running Session.
func TestH4Publication(t *testing.T) {
	ctx := context.Background()
	db := walkthroughDB.Open(t)
	s := wireH1(t, db, emailproviders.NewResend(walkthroughWebhook), emailproviders.NewSES(walkthroughWebhook))

	moderationQ := s.moderationQ
	reviews := reviewqueue.New(db, moderationQ)
	publications := gamepublicationwf.New(db, s.gameQ)
	flows := gamepublication.New(stubGate{}, stubFacts{}, publications, reviews, recordmeasure.New(db, moderationQ), managetemplate.New(db, s.gameQ), acceptances.New(db))

	creator := s.signIn(t, "Ana")
	admin := s.signIn(t, "Admin")
	gameUUID := seedClassifiedGame(t, db, creator)
	firstVersion, secondVersion := uuid.NewString(), uuid.NewString()

	var firstReview string
	t.Run("asking for a publication changes nothing public", func(t *testing.T) {
		submitted, err := flows.RequestPublication(ctx, gamepublication.Submission{
			UserUUID: creator, GameUUID: gameUUID, VersionUUID: firstVersion, IdempotencyKey: "publish-1",
		})
		require.NoError(t, err)
		require.Equal(t, gamepublication.PublicationSubmitted, submitted.Outcome)
		require.NotEmpty(t, submitted.ReviewUUID)
		require.Nil(t, offeredVersionOf(t, db, gameUUID))
		firstReview = submitted.ReviewUUID
	})

	t.Run("approving offers exactly the combination submitted", func(t *testing.T) {
		decided, err := flows.ReviewPublication(ctx, admin, firstReview, true, "")
		require.NoError(t, err)
		require.Equal(t, gamepublication.ReviewRecorded, decided.Outcome)
		require.True(t, decided.Offered)
		require.Equal(t, &firstVersion, offeredVersionOf(t, db, gameUUID))

		// The creator hears the outcome through the ordinary notice path.
		s.drain(t)
		entry, unread := s.entry(t, creator, notifications.TypeDiscoveryReview)
		require.Equal(t, 1, unread)
		require.Equal(t, notifications.TypeDiscoveryReview, entry.Type)
	})

	t.Run("an update under review keeps the approved combination public", func(t *testing.T) {
		require.NoError(t, db.Exec(`UPDATE games SET name = 'A newer name' WHERE uuid = ?`, gameUUID).Error)
		submitted, err := flows.RequestPublication(ctx, gamepublication.Submission{
			UserUUID: creator, GameUUID: gameUUID, VersionUUID: secondVersion, IdempotencyKey: "publish-2",
		})
		require.NoError(t, err)
		require.Equal(t, gamepublication.PublicationSubmitted, submitted.Outcome)
		require.Equal(t, &firstVersion, offeredVersionOf(t, db, gameUUID))

		denied, err := flows.ReviewPublication(ctx, admin, submitted.ReviewUUID, false, "The new cover is not yours")
		require.NoError(t, err)
		require.Equal(t, gamepublication.ReviewRecorded, denied.Outcome)
		require.Equal(t, &firstVersion, offeredVersionOf(t, db, gameUUID))
	})

	t.Run("withdrawing and offering again needs no second review", func(t *testing.T) {
		withdrawn, err := flows.SetGameOffering(ctx, creator, gameUUID, false)
		require.NoError(t, err)
		require.Equal(t, gamepublication.WithdrawDone, withdrawn.Outcome)
		require.False(t, withdrawn.Offered)

		again, err := flows.SetGameOffering(ctx, creator, gameUUID, true)
		require.NoError(t, err)
		require.True(t, again.Offered)
		require.Equal(t, &firstVersion, offeredVersionOf(t, db, gameUUID))
		require.Equal(t, int64(0), countOf(t, db, `
			SELECT COUNT(*) FROM moderation_review_tasks WHERE game_uuid = ? AND status = 'PENDING'`, gameUUID))
	})

	t.Run("a block refuses everyone and tells the owner", func(t *testing.T) {
		pending, err := flows.RequestPublication(ctx, gamepublication.Submission{
			UserUUID: creator, GameUUID: gameUUID, VersionUUID: uuid.NewString(), IdempotencyKey: "publish-3",
		})
		require.NoError(t, err)
		require.Equal(t, gamepublication.PublicationSubmitted, pending.Outcome)

		applied, err := flows.BlockGame(ctx, gamepublication.BlockRequest{
			AdminUUID: admin, GameUUID: gameUUID, Blocked: true,
			ReasonCode: "unsafe_content", Note: "internal", IdempotencyKey: "block-1",
		})
		require.NoError(t, err)
		require.Equal(t, gamepublication.BlockDone, applied.Outcome)
		require.Equal(t, string(moderation.ReviewCancelled), reviewStatusOf(t, db, pending.ReviewUUID))

		refused, err := flows.RequestPublication(ctx, gamepublication.Submission{
			UserUUID: creator, GameUUID: gameUUID, VersionUUID: uuid.NewString(), IdempotencyKey: "publish-4",
		})
		require.NoError(t, err)
		require.Equal(t, gamepublication.PublicationGameBlocked, refused.Outcome)

		s.drain(t)
		entry, _ := s.entry(t, creator, notifications.TypeDiscoveryRestriction)
		require.Equal(t, notifications.TypeDiscoveryRestriction, entry.Type)

		lifted, err := flows.BlockGame(ctx, gamepublication.BlockRequest{
			AdminUUID: admin, GameUUID: gameUUID, ReasonCode: "restriction_lifted", IdempotencyKey: "unblock-1",
		})
		require.NoError(t, err)
		require.Equal(t, gamepublication.BlockDone, lifted.Outcome)
	})

	t.Run("deleting the game leaves a running Session alone", func(t *testing.T) {
		sessionID, sessionUUID := seedFinishedSession(t, db, creator)
		seedParticipant(t, db, sessionID, creator, "P1", "Ana")

		deleted, err := flows.DeleteGame(ctx, creator, gameUUID)
		require.NoError(t, err)
		require.Equal(t, gamepublication.WithdrawDone, deleted.Outcome)

		require.Equal(t, int64(1), countOf(t, db, `SELECT COUNT(*) FROM play_sessions WHERE uuid = ?`, sessionUUID))
		require.Equal(t, int64(1), countOf(t, db, `
			SELECT COUNT(*) FROM play_session_participants WHERE session_id = ?`, sessionID))
		// The approval record survives deletion: the trail of what was
		// decided is never erased.
		require.Equal(t, int64(1), countOf(t, db, `
			SELECT COUNT(*) FROM game_publications p JOIN games g ON g.id = p.game_id
			WHERE g.uuid = ? AND p.status = ?`, gameUUID, string(game.PublicationApproved)))
	})

	t.Run("every analytics event the walkthrough caused was delivered", func(t *testing.T) {
		s.drain(t)
		require.Zero(t, countOf(t, db, `
			SELECT COUNT(*) FROM `+txqueue.TableName(game.QueueDomain)+` WHERE status = ?`, txqueue.StatusDead))
	})
}

// seedClassifiedGame inserts a game whose card already carries the one
// category a publication request needs.
func seedClassifiedGame(t *testing.T, db *gorm.DB, ownerUUID string) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid, category_id, chosen_version_uuid)
		VALUES (?, 'A game', 'About it', ?, (SELECT id FROM game_categories WHERE slug = 'memory'), ?)`,
		gameUUID, ownerUUID, uuid.NewString(),
	).Error)
	return gameUUID
}

// offeredVersionOf reads the version Discovery shows for a game, or nil.
func offeredVersionOf(t *testing.T, db *gorm.DB, gameUUID string) *string {
	t.Helper()
	var rows []struct{ VersionUUID *string }
	require.NoError(t, db.Raw(`
		SELECT p.version_uuid FROM games g JOIN game_publications p ON p.id = g.offered_publication_id
		WHERE g.uuid = ? AND g.discovery_withdrawn_at IS NULL AND g.blocked_at IS NULL
	`, gameUUID).Scan(&rows).Error)
	if len(rows) == 0 {
		return nil
	}
	return rows[0].VersionUUID
}

func reviewStatusOf(t *testing.T, db *gorm.DB, reviewUUID string) string {
	t.Helper()
	var rows []struct{ Status string }
	require.NoError(t, db.Raw(`SELECT status FROM moderation_review_tasks WHERE uuid = ?`, reviewUUID).Scan(&rows).Error)
	require.Len(t, rows, 1)
	return rows[0].Status
}
