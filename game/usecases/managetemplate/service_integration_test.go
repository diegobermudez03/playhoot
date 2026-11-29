package managetemplate

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// silentQueue drops the analytics events: what is recorded in the grant is
// what these tests are about.
type silentQueue struct{ tasks int }

func (q *silentQueue) Enqueue(*gorm.DB, string, any, time.Time, string) error {
	q.tasks++
	return nil
}

func reset(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`
		TRUNCATE game_template_grants, game_publications, games RESTART IDENTITY
	`).Error)
}

// seed inserts one game owned by owner, offering an approved combination
// unless offered is false, and blocked when asked for.
func seed(t *testing.T, db *gorm.DB, owner string, offered bool, blocked bool) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, 'Quiz', '', ?)
	`, gameUUID, owner).Error)
	at := time.Now().UTC()
	publicationUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO game_publications (uuid, game_id, version_uuid, status, card, submitted_at, decided_at, idempotency_key, created_at)
		VALUES (?, (SELECT id FROM games WHERE uuid = ?), ?, 'APPROVED', '{}', ?, ?, ?, ?)
	`, publicationUUID, gameUUID, uuid.NewString(), at, at, uuid.NewString(), at).Error)
	if offered {
		require.NoError(t, db.Exec(`
			UPDATE games SET offered_publication_id = (SELECT id FROM game_publications WHERE uuid = ?) WHERE uuid = ?
		`, publicationUUID, gameUUID).Error)
	}
	if blocked {
		require.NoError(t, db.Exec(`UPDATE games SET blocked_at = ? WHERE uuid = ?`, at, gameUUID).Error)
	}
	return gameUUID
}

// grants is every row recorded for a game, oldest first.
func grants(t *testing.T, db *gorm.DB, gameUUID string) []struct {
	Action                string
	PermissionTextVersion *int
	AssetsConfirmed       bool
} {
	t.Helper()
	var rows []struct {
		Action                string
		PermissionTextVersion *int
		AssetsConfirmed       bool
	}
	require.NoError(t, db.Raw(`
		SELECT g.action, g.permission_text_version, g.assets_confirmed
		FROM game_template_grants g JOIN games ga ON ga.id = g.game_id
		WHERE ga.uuid = ? ORDER BY g.id
	`, gameUUID).Scan(&rows).Error)
	return rows
}

func TestEnablingNeedsAnOfferedApprovedCombination(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, &silentQueue{})
	owner := uuid.NewString()

	notOffered := seed(t, db, owner, false, false)
	decided, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: notOffered, Enable: true, PermissionTextVersion: 3, AssetsConfirmed: true,
	})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantNotOffered, decided.Outcome, "a copy starts from what was reviewed, so there must be something offered")
	require.Empty(t, grants(t, db, notOffered), "a refusal records nothing")

	blocked := seed(t, db, owner, true, true)
	decided, err = service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: blocked, Enable: true, PermissionTextVersion: 3, AssetsConfirmed: true,
	})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantBlocked, decided.Outcome)

	someoneElse := seed(t, db, uuid.NewString(), true, false)
	decided, err = service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: someoneElse, Enable: true, PermissionTextVersion: 3, AssetsConfirmed: true,
	})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantNotFound, decided.Outcome, "someone else's game is not found at all")
}

func TestTheGrantRecordsTheExactPermissionVersionAccepted(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	queue := &silentQueue{}
	service := New(db, queue)
	owner := uuid.NewString()
	gameUUID := seed(t, db, owner, true, false)

	decided, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: gameUUID, Enable: true, PermissionTextVersion: 3, AssetsConfirmed: true,
	})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantRecorded, decided.Outcome)
	require.True(t, decided.Enabled)
	require.Equal(t, 3, decided.PermissionTextVersion)
	require.Equal(t, 1, queue.tasks, "enabling is an analytics event")

	recorded := grants(t, db, gameUUID)
	require.Len(t, recorded, 1)
	require.Equal(t, "enable", recorded[0].Action)
	require.NotNil(t, recorded[0].PermissionTextVersion)
	require.Equal(t, 3, *recorded[0].PermissionTextVersion, "the version accepted, not whatever is current later")
	require.True(t, recorded[0].AssetsConfirmed)

	// Enabling again under a newer text records the new version; enabling
	// what is already enabled appends nothing.
	again, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: gameUUID, Enable: true, PermissionTextVersion: 4, AssetsConfirmed: true,
	})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantUnchanged, again.Outcome)
	require.Equal(t, 3, again.PermissionTextVersion, "the standing grant is the one that was accepted")
	require.Len(t, grants(t, db, gameUUID), 1)
}

func TestDisablingAppendsARowAndEnablingAgainRecordsTheNewVersion(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, &silentQueue{})
	owner := uuid.NewString()
	gameUUID := seed(t, db, owner, true, false)

	_, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: gameUUID, Enable: true, PermissionTextVersion: 3, AssetsConfirmed: true,
	})
	require.NoError(t, err)

	disabled, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{OwnerUUID: owner, GameUUID: gameUUID})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantRecorded, disabled.Outcome)
	require.False(t, disabled.Enabled)

	unchanged, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{OwnerUUID: owner, GameUUID: gameUUID})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantUnchanged, unchanged.Outcome)

	reEnabled, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: gameUUID, Enable: true, PermissionTextVersion: 4, AssetsConfirmed: true,
	})
	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantRecorded, reEnabled.Outcome)
	require.Equal(t, 4, reEnabled.PermissionTextVersion)

	recorded := grants(t, db, gameUUID)
	require.Len(t, recorded, 3, "every decision is kept: the history is the record of what was permitted")
	require.Equal(t, []string{"enable", "disable", "enable"}, []string{recorded[0].Action, recorded[1].Action, recorded[2].Action})
}

func TestEnablingWithoutTheAssetConfirmationIsRefused(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db, &silentQueue{})
	owner := uuid.NewString()
	gameUUID := seed(t, db, owner, true, false)

	decided, err := service.ManageTemplate(ctx, game.TemplateGrantRequest{
		OwnerUUID: owner, GameUUID: gameUUID, Enable: true, PermissionTextVersion: 3,
	})

	require.NoError(t, err)
	require.Equal(t, game.TemplateGrantAssetsNotConfirmed, decided.Outcome)
	require.Empty(t, grants(t, db, gameUUID))
}
