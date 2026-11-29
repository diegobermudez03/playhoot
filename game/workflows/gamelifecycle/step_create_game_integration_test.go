package gamelifecycle

import (
	"context"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
)

// Integration tests run CreateGame end to end against the shared disposable
// database. Every case uses its own random owner.

type persistedGame struct {
	ID          uint
	OwnerUUID   string
	Name        string
	PublishedAt *time.Time
}

type persistedEdition struct {
	ID     uint
	UUID   string
	Status string
}

func TestCreateGameIntegration(t *testing.T) {
	db := testdb.OpenGameDB(t)
	manager := New(db, txqueue.NewRegistry(db, txqueue.DefaultWorkerConfig).Queue(game.QueueDomain))
	ctx := context.Background()

	readGame := func(t *testing.T, gameUUID string) persistedGame {
		t.Helper()
		var row persistedGame
		require.NoError(t, db.Raw(`SELECT id, owner_uuid, name, published_at FROM games WHERE uuid = ?`, gameUUID).Scan(&row).Error)
		return row
	}
	readEditions := func(t *testing.T, gameID uint) []persistedEdition {
		t.Helper()
		var rows []persistedEdition
		require.NoError(t, db.Raw(`SELECT id, uuid, status FROM game_editions WHERE game_id = ? ORDER BY id`, gameID).Scan(&rows).Error)
		return rows
	}

	t.Run("the name is required, and a key keeps the name it was used with", func(t *testing.T) {
		owner := uuid.NewString()
		_, err := manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "   ", IdempotencyKey: "key-1"})
		require.ErrorIs(t, err, game.ErrInvalidCard)
		_, err = manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "key-1"})
		require.NoError(t, err)
		_, err = manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Otro", IdempotencyKey: "key-1"})
		require.ErrorIs(t, err, game.ErrIdempotencyConflict)
	})

	t.Run("creates_an_unpublished_private_game_with_its_open_edition", func(t *testing.T) {
		owner := uuid.NewString()

		created, err := manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "key-1"})

		require.NoError(t, err)
		persisted := readGame(t, created.GameUUID)
		require.Equal(t, owner, persisted.OwnerUUID)
		require.Equal(t, "Memoria", persisted.Name)
		require.Nil(t, persisted.PublishedAt)
		editions := readEditions(t, persisted.ID)
		require.Equal(t, []persistedEdition{{ID: editions[0].ID, UUID: created.EditionVersionUUID, Status: "EDITING"}}, editions)
		var changes []string
		require.NoError(t, db.Raw(`SELECT to_status FROM game_edition_status_changes WHERE edition_id = ? AND from_status IS NULL`, editions[0].ID).Scan(&changes).Error)
		require.Equal(t, []string{"EDITING"}, changes)
		var published []bool
		require.NoError(t, db.Raw(`SELECT is_published FROM game_histories WHERE game_id = ?`, persisted.ID).Scan(&published).Error)
		require.Equal(t, []bool{false}, published)
	})

	t.Run("creating_leaves_one_analytics_event_in_the_same_transaction_and_a_retry_no_second", func(t *testing.T) {
		owner := uuid.NewString()
		queued := func(gameUUID string) []string {
			var payloads []string
			require.NoError(t, db.Raw(`SELECT payload::text FROM game_queue_tasks WHERE type = ? AND idempotency_key = ?`, "analytics-event", "game-created:"+gameUUID).Scan(&payloads).Error)
			return payloads
		}

		created, err := manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "key-ev"})
		require.NoError(t, err)
		_, err = manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "key-ev"})
		require.NoError(t, err)

		payloads := queued(created.GameUUID)
		require.Len(t, payloads, 1)
		require.JSONEq(t, `{"event_type":"game-created","user_ref":"`+owner+`","account_kind":"personal","plan_kind":"free","entity_ref":"`+created.GameUUID+`","properties":{},"idempotency_key":"game-created:`+created.GameUUID+`","occurred_at":"`+created.CreatedAt.Format(time.RFC3339Nano)+`"}`, payloads[0])
		// A rejected request leaves nothing behind.
		_, err = manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "   ", IdempotencyKey: "key-bad"})
		require.Error(t, err)
		var all int
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM game_queue_tasks WHERE payload->>'user_ref' = ?`, owner).Scan(&all).Error)
		require.Equal(t, 1, all)
	})

	t.Run("a_retry_answers_the_same_game_and_a_new_key_another", func(t *testing.T) {
		owner := uuid.NewString()
		first, err := manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "key-1"})
		require.NoError(t, err)

		retried, err := manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "key-1"})
		require.NoError(t, err)
		other, err := manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "key-2"})
		require.NoError(t, err)

		require.Equal(t, first, retried)
		require.NotEqual(t, first.GameUUID, other.GameUUID)
		require.NotEqual(t, first.EditionVersionUUID, other.EditionVersionUUID)
	})

	t.Run("concurrent_requests_with_one_key_create_one_game", func(t *testing.T) {
		owner := uuid.NewString()
		const requests = 5
		results := make([]game.CreatedGame, requests)
		errs := make([]error, requests)
		var wg sync.WaitGroup
		for i := range requests {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i], errs[i] = manager.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "same-key"})
			}()
		}
		wg.Wait()

		for i := range requests {
			require.NoError(t, errs[i])
			require.Equal(t, results[0], results[i])
		}
		var count int
		require.NoError(t, db.Raw(`SELECT count(*) FROM games WHERE owner_uuid = ?`, owner).Scan(&count).Error)
		require.Equal(t, 1, count)
	})
}

// freeCapacities are the free account's holding and creation limits (P27§2).
var freeCapacities = game.Capacities{SavedGames: 3, CreationsPerWindow: 2, WindowDays: 30}

// TestCreateGameAppliesTheCapacities checks the two refusals and what each
// of them is measured against: the games held right now, and the creations
// inside the rolling window.
func TestCreateGameAppliesTheCapacities(t *testing.T) {
	db := testdb.OpenGameDB(t)
	manager := New(db, txqueue.NewRegistry(db, txqueue.DefaultWorkerConfig).Queue(game.QueueDomain))
	ctx := context.Background()

	create := func(owner string, name string, capacities game.Capacities) error {
		_, err := manager.CreateGame(ctx, game.CreateGameRequest{
			OwnerUUID: owner, Name: name, IdempotencyKey: uuid.NewString(), Capacities: capacities,
		})
		return err
	}

	t.Run("the holding limit counts the games held, and deleting one frees a place", func(t *testing.T) {
		owner := uuid.NewString()
		// A generous creation window isolates the holding limit.
		capacities := game.Capacities{SavedGames: 2, CreationsPerWindow: 50, WindowDays: 30}
		require.NoError(t, create(owner, "One", capacities))
		require.NoError(t, create(owner, "Two", capacities))
		require.ErrorIs(t, create(owner, "Three", capacities), game.ErrGameLimitReached)

		require.NoError(t, db.Exec(`
			UPDATE games SET deleted_at = ? WHERE uuid = (SELECT uuid FROM games WHERE owner_uuid = ? ORDER BY id LIMIT 1)
		`, time.Now().UTC(), owner).Error)
		require.NoError(t, create(owner, "Three", capacities), "deleting a game frees capacity to keep another")
	})

	t.Run("the creation window counts creations, which deleting never gives back", func(t *testing.T) {
		owner := uuid.NewString()
		require.NoError(t, create(owner, "One", freeCapacities))
		require.NoError(t, create(owner, "Two", freeCapacities))
		require.ErrorIs(t, create(owner, "Three", freeCapacities), game.ErrCreationLimitReached)

		require.NoError(t, db.Exec(`UPDATE games SET deleted_at = ? WHERE owner_uuid = ?`, time.Now().UTC(), owner).Error)
		require.ErrorIs(t, create(owner, "Three", freeCapacities), game.ErrCreationLimitReached,
			"deleting a game returns neither the creation consumed nor the credits used")

		// A creation stops counting once it falls out of the window.
		require.NoError(t, db.Exec(`
			UPDATE game_create_requests SET created_at = ? WHERE owner_uuid = ?
		`, time.Now().UTC().AddDate(0, 0, -31), owner).Error)
		require.NoError(t, create(owner, "Four", freeCapacities))
	})

	t.Run("a refusal records no request, so nothing is spent", func(t *testing.T) {
		owner := uuid.NewString()
		capacities := game.Capacities{SavedGames: 1, CreationsPerWindow: 50, WindowDays: 30}
		require.NoError(t, create(owner, "One", capacities))
		require.ErrorIs(t, create(owner, "Two", capacities), game.ErrGameLimitReached)

		var requests int64
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM game_create_requests WHERE owner_uuid = ?`, owner).Scan(&requests).Error)
		require.Equal(t, int64(1), requests)
	})

	t.Run("capacities the caller does not set leave Game Management's own", func(t *testing.T) {
		owner := uuid.NewString()
		require.NoError(t, create(owner, "One", game.Capacities{}))
		require.NoError(t, create(owner, "Two", game.Capacities{}))
		require.NoError(t, create(owner, "Three", game.Capacities{}), "no plan limit is not a limit of zero")
	})
}

// A copy of a template is another game and consumes a creation like any
// other (P12§14), and it credits its source in the same transaction.
func TestACopyConsumesACreationAndCreditsItsSource(t *testing.T) {
	db := testdb.OpenGameDB(t)
	manager := New(db, txqueue.NewRegistry(db, txqueue.DefaultWorkerConfig).Queue(game.QueueDomain))
	ctx := context.Background()
	owner := uuid.NewString()
	source := game.TemplateSource{GameUUID: uuid.NewString(), VersionUUID: uuid.NewString()}
	capacities := game.Capacities{SavedGames: 50, CreationsPerWindow: 1, WindowDays: 30}

	created, err := manager.CreateGame(ctx, game.CreateGameRequest{
		OwnerUUID: owner, Name: "Copia", IdempotencyKey: uuid.NewString(), Capacities: capacities,
		Template: &source,
		Provenance: &game.ProvenanceRecord{
			SourceGameUUID: source.GameUUID, SourceVersionUUID: source.VersionUUID,
			SourceName: "Quiz original", PermissionTextVersion: 2,
		},
	})
	require.NoError(t, err)

	var credits []struct {
		SourceGameUUID        string
		SourceName            string
		PermissionTextVersion int
	}
	require.NoError(t, db.Raw(`
		SELECT p.source_game_uuid, p.source_name, p.permission_text_version
		FROM game_provenances p JOIN games g ON g.id = p.game_id WHERE g.uuid = ?
	`, created.GameUUID).Scan(&credits).Error)
	require.Len(t, credits, 1, "a copy never exists without the credit it owes")
	require.Equal(t, "Quiz original", credits[0].SourceName)
	require.Equal(t, 2, credits[0].PermissionTextVersion)

	_, err = manager.CreateGame(ctx, game.CreateGameRequest{
		OwnerUUID: owner, Name: "Otra copia", IdempotencyKey: uuid.NewString(), Capacities: capacities, Template: &source,
	})
	require.ErrorIs(t, err, game.ErrCreationLimitReached, "copying a template creates another game and consumes a creation")
}
