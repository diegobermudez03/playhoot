package gamecard

import (
	"github.com/diegobermudez03/playhoot/utils/txqueue"
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/card"
	"github.com/diegobermudez03/playhoot/game/internal/testdb"
	"github.com/diegobermudez03/playhoot/game/workflows/gamelifecycle"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// memoryStore keeps card images in memory and signs fake links.
type memoryStore struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (s *memoryStore) Put(ctx context.Context, key string, content []byte, contentType string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = append([]byte(nil), content...)
	return nil
}

func (s *memoryStore) PresignGet(ctx context.Context, key string, expiresAt time.Time) (string, error) {
	return "signed://" + key, nil
}

var (
	pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01")
	gifBytes = []byte("GIF89a\x01\x00\x01\x00")
)

func TestCardIntegration(t *testing.T) {
	db := testdb.OpenGameDB(t)
	store := &memoryStore{objects: map[string][]byte{}}
	cards := New(db, store)
	lifecycle := gamelifecycle.New(db, txqueue.NewRegistry(db, txqueue.DefaultWorkerConfig).Queue("game"))
	ctx := context.Background()

	newGame := func(t *testing.T) (string, string) {
		t.Helper()
		owner := uuid.NewString()
		created, err := lifecycle.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: "create"})
		require.NoError(t, err)
		return owner, created.GameUUID
	}
	text := func(s string) *string { return &s }

	t.Run("texts change within their limits and are recorded in history", func(t *testing.T) {
		owner, gameUUID := newGame(t)
		edited, err := cards.UpdateCard(ctx, owner, gameUUID, game.CardChange{Name: text("  Memoria Plus "), Description: text("Encuentra las parejas")})
		require.NoError(t, err)
		require.Equal(t, game.CardDone, edited.Outcome)
		same, err := cards.UpdateCard(ctx, owner, gameUUID, game.CardChange{Name: text("Memoria Plus")})
		require.NoError(t, err)
		require.Equal(t, game.CardUnchanged, same.Outcome)
		tooLong, err := cards.UpdateCard(ctx, owner, gameUUID, game.CardChange{Name: text(strings.Repeat("x", card.MaxNameRunes+1))})
		require.NoError(t, err)
		require.Equal(t, game.CardInvalid, tooLong.Outcome)
		stranger, err := cards.UpdateCard(ctx, uuid.NewString(), gameUUID, game.CardChange{Name: text("Mine")})
		require.NoError(t, err)
		require.Equal(t, game.CardNotFound, stranger.Outcome)

		read, err := cards.ReadCard(ctx, owner, gameUUID)
		require.NoError(t, err)
		require.Equal(t, "Memoria Plus", read.Card.Name)
		require.Equal(t, "Encuentra las parejas", read.Card.Description)
		require.True(t, read.Card.Editing)
		require.False(t, read.Card.Published)
		var changes int
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM game_histories h JOIN games g ON g.id = h.game_id WHERE g.uuid = ? AND h.name IS NOT NULL`, gameUUID).Scan(&changes).Error)
		require.Equal(t, 2, changes, "the creation and the one change of name")
	})

	t.Run("a user lists only their own games, the most recently changed first", func(t *testing.T) {
		owner := uuid.NewString()
		first, err := lifecycle.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Primero", IdempotencyKey: "first"})
		require.NoError(t, err)
		second, err := lifecycle.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Segundo", IdempotencyKey: "second"})
		require.NoError(t, err)
		_, err = lifecycle.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: uuid.NewString(), Name: "Ajeno", IdempotencyKey: "other"})
		require.NoError(t, err)
		require.NoError(t, db.Exec(`UPDATE games SET updated_at = ? WHERE uuid = ?`, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), second.GameUUID).Error)

		listed, err := cards.ListGames(ctx, owner, game.MyGamesFilter{})
		require.NoError(t, err)
		require.Len(t, listed, 2)
		require.Equal(t, first.GameUUID, listed[0].GameUUID)
		require.Equal(t, "Primero", listed[0].Name)
		require.True(t, listed[0].Editing)
		require.False(t, listed[0].Published)
		require.False(t, listed[0].Publishing)
		require.Equal(t, second.GameUUID, listed[1].GameUUID)

		none, err := cards.ListGames(ctx, "not-a-uuid", game.MyGamesFilter{})
		require.NoError(t, err)
		require.Empty(t, none)
	})

	t.Run("the live release is the latest completed one", func(t *testing.T) {
		owner, gameUUID := newGame(t)
		read, err := cards.ReadCard(ctx, owner, gameUUID)
		require.NoError(t, err)
		require.Nil(t, read.Card.Live, "nothing is live before the first publication")

		var ids struct {
			GameID      uint
			EditionID   uint
			EditionUUID string
		}
		require.NoError(t, db.Raw(`SELECT g.id AS game_id, e.id AS edition_id, e.uuid AS edition_uuid FROM games g JOIN game_editions e ON e.game_id = g.id WHERE g.uuid = ?`, gameUUID).Scan(&ids).Error)
		completed := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
		insert := `INSERT INTO game_releases (uuid, game_id, edition_id, sequence, revision, owner_uuid, idempotency_key, created_at, completed_at, abandoned_at, languages)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		require.NoError(t, db.Exec(insert, uuid.NewString(), ids.GameID, ids.EditionID, 1, 3, owner, "first", completed, completed, nil, `["es","en"]`).Error)
		require.NoError(t, db.Exec(insert, uuid.NewString(), ids.GameID, ids.EditionID, 2, 5, owner, "abandoned", completed, nil, completed, nil).Error)

		read, err = cards.ReadCard(ctx, owner, gameUUID)
		require.NoError(t, err)
		require.Equal(t, &game.LiveRelease{Sequence: 1, Revision: 3, VersionUUID: ids.EditionUUID, PublishedAt: completed, Languages: []string{"es", "en"}}, read.Card.Live, "an abandoned release never goes live")
	})

	t.Run("a logo is checked by its bytes, stored and replaced", func(t *testing.T) {
		owner, gameUUID := newGame(t)
		wrong, err := cards.UploadImage(ctx, owner, gameUUID, card.Logo, bytes.NewReader(gifBytes), "gif")
		require.NoError(t, err)
		require.Equal(t, game.CardInvalid, wrong.Outcome)
		large, err := cards.UploadImage(ctx, owner, gameUUID, card.Logo, bytes.NewReader(append(pngBytes, make([]byte, card.MaxImageBytes(card.Logo))...)), "large")
		require.NoError(t, err)
		require.Equal(t, game.CardImageTooLarge, large.Outcome)

		logo, err := cards.UploadImage(ctx, owner, gameUUID, card.Logo, bytes.NewReader(pngBytes), "logo")
		require.NoError(t, err)
		require.Equal(t, game.CardDone, logo.Outcome)
		retried, err := cards.UploadImage(ctx, owner, gameUUID, card.Logo, bytes.NewReader(pngBytes), "logo")
		require.NoError(t, err)
		require.Equal(t, logo.Image.UUID, retried.Image.UUID)
		_, err = cards.UploadImage(ctx, owner, gameUUID, card.Logo, bytes.NewReader(append(pngBytes, 'x')), "logo")
		require.ErrorIs(t, err, game.ErrIdempotencyConflict)
		same, err := cards.UploadImage(ctx, owner, gameUUID, card.Logo, bytes.NewReader(pngBytes), "logo-again")
		require.NoError(t, err)
		require.Equal(t, game.CardUnchanged, same.Outcome)

		replacement, err := cards.UploadImage(ctx, owner, gameUUID, card.Logo, bytes.NewReader(append(pngBytes, 'y')), "replace")
		require.NoError(t, err)
		require.Equal(t, game.CardDone, replacement.Outcome)
		read, err := cards.ReadCard(ctx, owner, gameUUID)
		require.NoError(t, err)
		require.Equal(t, replacement.Image.UUID, read.Card.Logo.UUID)
		require.True(t, strings.HasPrefix(read.Card.Logo.URL, "signed://"+imagePrefix+"/"))

		removed, err := cards.RemoveImage(ctx, owner, gameUUID, card.Logo, "")
		require.NoError(t, err)
		require.Equal(t, game.CardDone, removed.Outcome)
		gone, err := cards.RemoveImage(ctx, owner, gameUUID, card.Logo, "")
		require.NoError(t, err)
		require.Equal(t, game.CardImageNotFound, gone.Outcome)
	})

	t.Run("a card shows at most its photos", func(t *testing.T) {
		owner, gameUUID := newGame(t)
		var first string
		for i := 0; i < card.MaxPhotos; i++ {
			added, err := cards.UploadImage(ctx, owner, gameUUID, card.Photo, bytes.NewReader(append(pngBytes, byte(i))), "photo-"+string(rune('a'+i)))
			require.NoError(t, err)
			require.Equal(t, game.CardDone, added.Outcome)
			if i == 0 {
				first = added.Image.UUID
			}
		}
		full, err := cards.UploadImage(ctx, owner, gameUUID, card.Photo, bytes.NewReader(append(pngBytes, 'z')), "one-more")
		require.NoError(t, err)
		require.Equal(t, game.CardTooManyPhotos, full.Outcome)
		removed, err := cards.RemoveImage(ctx, owner, gameUUID, card.Photo, first)
		require.NoError(t, err)
		require.Equal(t, game.CardDone, removed.Outcome)
		read, err := cards.ReadCard(ctx, owner, gameUUID)
		require.NoError(t, err)
		require.Len(t, read.Card.Photos, card.MaxPhotos-1)
	})
}

// TestWorkingTagsAndMyGamesFilters covers the classification the owner edits
// on their own card and the filters their list of games is narrowed by.
func TestWorkingTagsAndMyGamesFilters(t *testing.T) {
	db := testdb.OpenGameDB(t)
	ctx := context.Background()
	cards := New(db, &memoryStore{objects: map[string][]byte{}})
	lifecycle := gamelifecycle.New(db, txqueue.NewRegistry(db, txqueue.DefaultWorkerConfig).Queue(game.QueueDomain))
	owner := uuid.NewString()

	created, err := lifecycle.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Memoria", IdempotencyKey: uuid.NewString()})
	require.NoError(t, err)
	other, err := lifecycle.CreateGame(ctx, game.CreateGameRequest{OwnerUUID: owner, Name: "Sumas", IdempotencyKey: uuid.NewString()})
	require.NoError(t, err)

	memory, math := "memory", "math"
	kidsAndQuick := []string{"kids", "quick"}
	kidsOnly := []string{"kids"}

	t.Run("the owner classifies the working card", func(t *testing.T) {
		edit, err := cards.UpdateCard(ctx, owner, created.GameUUID, game.CardChange{CategorySlug: &memory, TagSlugs: &kidsAndQuick})
		require.NoError(t, err)
		require.Equal(t, game.CardDone, edit.Outcome)

		read, err := cards.ReadCard(ctx, owner, created.GameUUID)
		require.NoError(t, err)
		require.Equal(t, "memory", read.Card.CategorySlug)
		require.Equal(t, []string{"kids", "quick"}, read.Card.TagSlugs)
	})

	t.Run("asking for the same tags changes nothing", func(t *testing.T) {
		repeated := []string{"quick", "kids"}
		edit, err := cards.UpdateCard(ctx, owner, created.GameUUID, game.CardChange{TagSlugs: &repeated})
		require.NoError(t, err)
		require.Equal(t, game.CardUnchanged, edit.Outcome, "the order they are asked for is not a change")
	})

	t.Run("a tag nobody can pick is refused", func(t *testing.T) {
		unknown := []string{"nothing-like-this"}
		edit, err := cards.UpdateCard(ctx, owner, created.GameUUID, game.CardChange{TagSlugs: &unknown})
		require.NoError(t, err)
		require.Equal(t, game.CardInvalid, edit.Outcome)
		require.NotEmpty(t, edit.Message)
	})

	t.Run("the tags are replaced as a whole", func(t *testing.T) {
		edit, err := cards.UpdateCard(ctx, owner, created.GameUUID, game.CardChange{TagSlugs: &kidsOnly})
		require.NoError(t, err)
		require.Equal(t, game.CardDone, edit.Outcome)

		read, err := cards.ReadCard(ctx, owner, created.GameUUID)
		require.NoError(t, err)
		require.Equal(t, []string{"kids"}, read.Card.TagSlugs)
	})

	t.Run("the owner narrows their own list", func(t *testing.T) {
		_, err := cards.UpdateCard(ctx, owner, other.GameUUID, game.CardChange{CategorySlug: &math})
		require.NoError(t, err)

		named := func(filter game.MyGamesFilter) []string {
			listed, err := cards.ListGames(ctx, owner, filter)
			require.NoError(t, err)
			names := make([]string, 0, len(listed))
			for _, summary := range listed {
				names = append(names, summary.Name)
			}
			return names
		}
		require.ElementsMatch(t, []string{"Memoria", "Sumas"}, named(game.MyGamesFilter{}))
		require.Equal(t, []string{"Sumas"}, named(game.MyGamesFilter{Text: "uma"}))
		require.Equal(t, []string{"Memoria"}, named(game.MyGamesFilter{CategorySlug: "memory"}))
		require.Equal(t, []string{"Memoria"}, named(game.MyGamesFilter{TagSlugs: []string{"kids"}}))
		require.Empty(t, named(game.MyGamesFilter{TagSlugs: []string{"kids", "quick"}}), "every tag asked for must be on the card")
		require.Empty(t, named(game.MyGamesFilter{CategorySlug: "nothing-like-this"}))

		future := time.Now().UTC().AddDate(0, 0, 1)
		require.Empty(t, named(game.MyGamesFilter{UpdatedFrom: &future}))
	})
}
