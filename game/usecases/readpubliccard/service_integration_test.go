package readpubliccard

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
	"github.com/diegobermudez03/playhoot/game/usecases/searchdiscovery"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// signedImages stands for the object store: the public card hands out
// links, never bytes.
type signedImages struct{}

func (signedImages) PresignGet(_ context.Context, key string, _ time.Time) (string, error) {
	return "https://signed/" + key, nil
}

var at = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func reset(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`
		TRUNCATE game_publication_tags, game_publications, game_provenances, game_usage_days, games RESTART IDENTITY
	`).Error)
}

// seedOffered inserts a game with one approved combination and offers it.
func seedOffered(t *testing.T, db *gorm.DB) string {
	t.Helper()
	gameUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO games (uuid, name, description, owner_uuid) VALUES (?, 'Memoria', '', ?)
	`, gameUUID, uuid.NewString()).Error)
	card, err := json.Marshal(searchdiscovery.CardSnapshot{
		Name: "Memoria", Description: "Pairs", Logo: "logo-key", Photos: []string{"photo-1", "photo-2"},
	})
	require.NoError(t, err)
	languages, err := json.Marshal([]string{"es"})
	require.NoError(t, err)
	publicationUUID := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO game_publications (uuid, game_id, version_uuid, status, card, category_id, academic, languages,
			players_min, players_max, devices, grade_support, submitted_at, decided_at, idempotency_key, created_at)
		VALUES (?, (SELECT id FROM games WHERE uuid = ?), ?, 'APPROVED', ?,
			(SELECT id FROM game_categories WHERE slug = 'memory'), TRUE, ?, 2, 6, 'both', TRUE, ?, ?, ?, ?)
	`, publicationUUID, gameUUID, uuid.NewString(), card, languages, at, at, uuid.NewString(), at).Error)
	require.NoError(t, db.Exec(`
		UPDATE games SET offered_publication_id = (SELECT id FROM game_publications WHERE uuid = ?) WHERE uuid = ?
	`, publicationUUID, gameUUID).Error)
	return gameUUID
}

// countStarts writes sessions started on day for a game.
func countStarts(t *testing.T, db *gorm.DB, gameUUID string, day time.Time, started int) {
	t.Helper()
	require.NoError(t, db.Exec(`
		INSERT INTO game_usage_days (game_id, day, sessions_started)
		VALUES ((SELECT id FROM games WHERE uuid = ?), ?, ?)
	`, gameUUID, day, started).Error)
}

func TestReadPublicCardAnswersTheApprovedSnapshot(t *testing.T) {
	db := testdb.OpenGameDB(t)
	reset(t, db)
	service := New(db, signedImages{})
	gameUUID := seedOffered(t, db)

	read, err := service.ReadPublicCard(context.Background(), gameUUID)
	require.NoError(t, err)
	require.Equal(t, game.PublicCardFound, read.Outcome)
	require.Equal(t, "Memoria", read.Card.Name)
	require.Equal(t, "memory", read.Card.CategorySlug)
	require.True(t, read.Card.Academic)
	require.True(t, read.Card.GradeSupport)
	require.Equal(t, []string{"es"}, read.Card.Languages)
	require.Equal(t, 2, read.Card.PlayersMin)
	require.Equal(t, "https://signed/logo-key", read.Card.LogoURL)
	require.Equal(t, []string{"https://signed/photo-1", "https://signed/photo-2"}, read.PhotoURLs)
	require.False(t, read.Card.Template, "no template grant was recorded")
	require.Empty(t, read.Credits)
}

func TestReadPublicCardShowsStatisticsOnlyFromTheThreshold(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()

	t.Run("below the threshold nothing is shown", func(t *testing.T) {
		reset(t, db)
		service := New(db, signedImages{})
		service.now = func() time.Time { return at }
		gameUUID := seedOffered(t, db)
		countStarts(t, db, gameUUID, at.AddDate(0, 0, -1), game.StatisticsThreshold-1)

		read, err := service.ReadPublicCard(ctx, gameUUID)
		require.NoError(t, err)
		require.Nil(t, read.Statistics, "real activity or none: never an invented figure")
	})

	t.Run("at the threshold the real figure is shown with its period", func(t *testing.T) {
		reset(t, db)
		service := New(db, signedImages{})
		service.now = func() time.Time { return at }
		gameUUID := seedOffered(t, db)
		countStarts(t, db, gameUUID, at.AddDate(0, 0, -1), game.StatisticsThreshold)
		// Older than the window: counted nowhere.
		countStarts(t, db, gameUUID, at.AddDate(0, 0, -(game.StatisticsWindowDays+5)), 100)

		read, err := service.ReadPublicCard(ctx, gameUUID)
		require.NoError(t, err)
		require.NotNil(t, read.Statistics)
		require.Equal(t, game.StatisticsThreshold, read.Statistics.SessionsStarted)
		require.Equal(t, game.StatisticsWindowDays, read.Statistics.WindowDays)
	})
}

func TestReadPublicCardAnswersNotAvailableWithoutSayingWhy(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	tests := map[string]string{
		"withdrawn":      `UPDATE games SET discovery_withdrawn_at = NOW() WHERE uuid = ?`,
		"blocked":        `UPDATE games SET blocked_at = NOW() WHERE uuid = ?`,
		"deleted":        `UPDATE games SET deleted_at = NOW() WHERE uuid = ?`,
		"never approved": `UPDATE games SET offered_publication_id = NULL WHERE uuid = ?`,
	}
	for name, statement := range tests {
		t.Run(name, func(t *testing.T) {
			reset(t, db)
			service := New(db, signedImages{})
			gameUUID := seedOffered(t, db)
			require.NoError(t, db.Exec(statement, gameUUID).Error)

			read, err := service.ReadPublicCard(ctx, gameUUID)
			require.NoError(t, err)
			require.Equal(t, game.PublicCardNotAvailable, read.Outcome)
			require.Empty(t, read.Card.Name)
		})
	}

	t.Run("a game nobody has", func(t *testing.T) {
		reset(t, db)
		read, err := New(db, signedImages{}).ReadPublicCard(ctx, uuid.NewString())
		require.NoError(t, err)
		require.Equal(t, game.PublicCardNotAvailable, read.Outcome)
	})
}

func TestReadPublicCardNamesItsCredits(t *testing.T) {
	db := testdb.OpenGameDB(t)
	reset(t, db)
	service := New(db, signedImages{})
	gameUUID := seedOffered(t, db)
	source := uuid.NewString()
	require.NoError(t, db.Exec(`
		INSERT INTO game_provenances (game_id, source_game_uuid, source_name, created_at)
		VALUES ((SELECT id FROM games WHERE uuid = ?), ?, 'A template', ?)
	`, gameUUID, source, at).Error)

	read, err := service.ReadPublicCard(context.Background(), gameUUID)
	require.NoError(t, err)
	require.Equal(t, []game.Credit{{SourceGameUUID: source, SourceName: "A template"}}, read.Credits)
}
