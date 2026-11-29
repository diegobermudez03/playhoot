package findtemplate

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
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

func reset(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`
		TRUNCATE game_featured_templates, game_template_grants, game_publications, games RESTART IDENTITY
	`).Error)
}

// templateGame is one game as these tests set it up.
type templateGame struct {
	name string
	// offered points the game at its approved combination; grant is the
	// standing decision about reuse ("" means its owner never decided).
	offered  bool
	grant    string
	version  int
	featured bool
}

// seed inserts the game and answers its uuid and the version its offered
// combination froze.
func seed(t *testing.T, db *gorm.DB, spec templateGame) (string, string) {
	t.Helper()
	gameUUID, versionUUID := uuid.NewString(), uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, ?, '', ?)
	`, gameUUID, spec.name, uuid.NewString()).Error)

	at := time.Now().UTC()
	card, err := json.Marshal(cardSnapshot{Name: spec.name, Description: "About " + spec.name})
	require.NoError(t, err)
	publicationUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO game_publications (uuid, game_id, version_uuid, status, card, submitted_at, decided_at, idempotency_key, created_at)
		VALUES (?, (SELECT id FROM games WHERE uuid = ?), ?, 'APPROVED', ?, ?, ?, ?, ?)
	`, publicationUUID, gameUUID, versionUUID, card, at, at, uuid.NewString(), at).Error)
	if spec.offered {
		require.NoError(t, db.Exec(`
			UPDATE games SET offered_publication_id = (SELECT id FROM game_publications WHERE uuid = ?) WHERE uuid = ?
		`, publicationUUID, gameUUID).Error)
	}
	if spec.grant != "" {
		require.NoError(t, db.Exec(`
			INSERT INTO game_template_grants (game_id, action, permission_text_version, assets_confirmed, created_at)
			VALUES ((SELECT id FROM games WHERE uuid = ?), ?, ?, TRUE, ?)
		`, gameUUID, spec.grant, spec.version, at).Error)
	}
	if spec.featured {
		require.NoError(t, db.Exec(`
			INSERT INTO game_featured_templates (game_id, position, reason, created_at)
			VALUES ((SELECT id FROM games WHERE uuid = ?), 0, 'starter', ?)
		`, gameUUID, at).Error)
	}
	return gameUUID, versionUUID
}

func TestATemplateIsAnOfferedGameWhoseOwnerAllowsReuse(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db)

	gameUUID, versionUUID := seed(t, db, templateGame{name: "Quiz", offered: true, grant: "enable", version: 3, featured: true})

	found, err := service.FindTemplate(ctx, gameUUID)

	require.NoError(t, err)
	require.Equal(t, game.TemplateFound, found.Outcome)
	require.Equal(t, versionUUID, found.VersionUUID, "a copy starts from exactly the version that was reviewed")
	require.Equal(t, "Quiz", found.Name)
	require.Equal(t, 3, found.PermissionTextVersion, "the copy's credit records the permission in force")
	require.True(t, found.Featured)
}

func TestACopyFromADisabledOrUnofferedTemplateIsRefused(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db)

	cases := map[string]templateGame{
		"its owner stopped new copies":    {name: "Disabled", offered: true, grant: "disable"},
		"its owner never allowed reuse":   {name: "Never", offered: true},
		"it is not offered in Discovery":  {name: "Private", grant: "enable", version: 1},
		"it is offered but was disabled":  {name: "Lapsed", offered: true, grant: "disable", version: 1},
		"nobody has that uuid at all":     {},
		"it is not even a valid uuid at ": {},
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			gameUUID := uuid.NewString()
			if spec.name != "" {
				gameUUID, _ = seed(t, db, spec)
			}

			found, err := service.FindTemplate(ctx, gameUUID)

			require.NoError(t, err)
			require.Equal(t, game.TemplateNotFound, found.Outcome)
		})
	}
}

// Disabling stops new copies and nothing else: the derivations already made
// keep what they were legitimately given (P05§4). What proves it here is
// that the credit a derivation carries survives its source being disabled.
func TestDisablingLeavesTheDerivationsAlone(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db)

	sourceUUID, sourceVersion := seed(t, db, templateGame{name: "Source", offered: true, grant: "enable", version: 2})
	derivedUUID, _ := seed(t, db, templateGame{name: "Derived", offered: true})
	require.NoError(t, db.Exec(`
		INSERT INTO game_provenances (game_id, source_game_uuid, source_version_uuid, source_name, permission_text_version, created_at)
		VALUES ((SELECT id FROM games WHERE uuid = ?), ?, ?, 'Source', 2, ?)
	`, derivedUUID, sourceUUID, sourceVersion, time.Now().UTC()).Error)

	require.NoError(t, db.Exec(`
		INSERT INTO game_template_grants (game_id, action, assets_confirmed, created_at)
		VALUES ((SELECT id FROM games WHERE uuid = ?), 'disable', FALSE, ?)
	`, sourceUUID, time.Now().UTC()).Error)

	found, err := service.FindTemplate(ctx, sourceUUID)
	require.NoError(t, err)
	require.Equal(t, game.TemplateNotFound, found.Outcome, "no new copy may start from it")

	var credits int64
	require.NoError(t, db.Raw(`
		SELECT COUNT(*) FROM game_provenances p JOIN games g ON g.id = p.game_id WHERE g.uuid = ?
	`, derivedUUID).Scan(&credits).Error)
	require.Equal(t, int64(1), credits, "the derivation keeps its credit and its permission")
}
