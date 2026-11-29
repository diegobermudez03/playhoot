package recordprovenance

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

func reset(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`TRUNCATE game_provenances, games RESTART IDENTITY`).Error)
}

func seed(t *testing.T, db *gorm.DB, name string) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, ?, '', ?)
	`, gameUUID, name, uuid.NewString()).Error)
	return gameUUID
}

// credits is what a game's public card would name as its sources.
func credits(t *testing.T, db *gorm.DB, gameUUID string) []struct {
	SourceGameUUID        string
	SourceName            string
	PermissionTextVersion *int
} {
	t.Helper()
	var rows []struct {
		SourceGameUUID        string
		SourceName            string
		PermissionTextVersion *int
	}
	require.NoError(t, db.Raw(`
		SELECT p.source_game_uuid, p.source_name, p.permission_text_version
		FROM game_provenances p JOIN games g ON g.id = p.game_id
		WHERE g.uuid = ? ORDER BY p.id
	`, gameUUID).Scan(&rows).Error)
	return rows
}

// Combining several templates keeps the provenance of each part (P05§3).
func TestCombiningTemplatesKeepsEveryCredit(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db)
	derived := seed(t, db, "Derived")
	first := game.ProvenanceRecord{
		SourceGameUUID: uuid.NewString(), SourceVersionUUID: uuid.NewString(), SourceName: "Quiz", PermissionTextVersion: 2,
	}
	second := game.ProvenanceRecord{
		SourceGameUUID: uuid.NewString(), SourceVersionUUID: uuid.NewString(), SourceName: "Memory", PermissionTextVersion: 3,
	}

	outcome, err := service.RecordProvenance(ctx, derived, first)
	require.NoError(t, err)
	require.Equal(t, game.ProvenanceRecorded, outcome)
	outcome, err = service.RecordProvenance(ctx, derived, second)
	require.NoError(t, err)
	require.Equal(t, game.ProvenanceRecorded, outcome)

	recorded := credits(t, db, derived)
	require.Len(t, recorded, 2, "each part keeps the provenance that corresponds to it")
	require.Equal(t, "Quiz", recorded[0].SourceName)
	require.Equal(t, "Memory", recorded[1].SourceName)
	require.Equal(t, 2, *recorded[0].PermissionTextVersion)
	require.Equal(t, 3, *recorded[1].PermissionTextVersion)
}

func TestApplyingTheSameTemplateTwiceCreditsItOnce(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db)
	derived := seed(t, db, "Derived")
	record := game.ProvenanceRecord{
		SourceGameUUID: uuid.NewString(), SourceVersionUUID: uuid.NewString(), SourceName: "Quiz", PermissionTextVersion: 2,
	}

	_, err := service.RecordProvenance(ctx, derived, record)
	require.NoError(t, err)
	repeated, err := service.RecordProvenance(ctx, derived, record)

	require.NoError(t, err)
	require.Equal(t, game.ProvenanceRepeated, repeated)
	require.Len(t, credits(t, db, derived), 1)
}

func TestAnUnknownOrDeletedGameCreditsNothing(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	reset(t, db)
	service := New(db)
	record := game.ProvenanceRecord{SourceGameUUID: uuid.NewString(), SourceName: "Quiz"}

	outcome, err := service.RecordProvenance(ctx, uuid.NewString(), record)
	require.NoError(t, err)
	require.Equal(t, game.ProvenanceGameNotFound, outcome)

	deleted := seed(t, db, "Gone")
	require.NoError(t, db.Exec(`UPDATE games SET deleted_at = ? WHERE uuid = ?`, time.Now().UTC(), deleted).Error)
	outcome, err = service.RecordProvenance(ctx, deleted, record)
	require.NoError(t, err)
	require.Equal(t, game.ProvenanceGameNotFound, outcome)
}
