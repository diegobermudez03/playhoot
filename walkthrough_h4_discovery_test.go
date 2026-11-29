package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	composerdiscovery "github.com/diegobermudez03/playhoot/composer/discovery"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/compliance/usecases/acceptances"
	"github.com/diegobermudez03/playhoot/game/usecases/managetemplate"
	"github.com/diegobermudez03/playhoot/game/usecases/readpubliccard"
	"github.com/diegobermudez03/playhoot/game/usecases/readtaxonomy"
	"github.com/diegobermudez03/playhoot/game/usecases/recordgameusage"
	"github.com/diegobermudez03/playhoot/game/usecases/searchdiscovery"
	"github.com/diegobermudez03/playhoot/game/workflows/popularity"
	gamepublicationwf "github.com/diegobermudez03/playhoot/game/workflows/publication"
	"github.com/diegobermudez03/playhoot/moderation/usecases/recordmeasure"
	"github.com/diegobermudez03/playhoot/moderation/workflows/reviewqueue"
	"github.com/diegobermudez03/playhoot/notifications/emailproviders"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
	"github.com/diegobermudez03/playhoot/orchestrator/gameusage"
	sessionpkg "github.com/diegobermudez03/playhoot/play/session"
	"github.com/diegobermudez03/playhoot/play/session/usecases/listrecentgames"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// noImages stands for the object store: Discovery hands out links, and the
// walkthrough is about what the catalog shows, not about the bytes.
type noImages struct{}

func (noImages) PresignGet(context.Context, string, time.Time) (string, error) { return "", nil }

// TestH4Discovery walks a game from its approval into the public catalog:
// the sections and the filtered search over approved snapshots only, the
// usage a started Session leaves travelling through the queue into the
// popularity order, the public card with its statistics, and the catalog
// forgetting a game the moment its owner withdraws it.
func TestH4Discovery(t *testing.T) {
	ctx := context.Background()
	db := walkthroughDB.Open(t)
	s := wireH1(t, db, emailproviders.NewResend(walkthroughWebhook), emailproviders.NewSES(walkthroughWebhook))

	publications := gamepublicationwf.New(db, s.gameQ)
	flows := gamepublication.New(stubGate{}, stubFacts{}, publications, reviewqueue.New(db, s.moderationQ), recordmeasure.New(db, s.moderationQ), managetemplate.New(db, s.gameQ), acceptances.New(db))
	// The whole delivery path: play leaves the task, the orchestrator lands
	// it in game's counters, and the hourly task turns them into the order.
	gameusage.New(recordgameusage.New(db)).Register(s.sessQ)
	scores := popularity.New(db)
	catalog := searchdiscovery.New(db, noImages{})
	cards := readpubliccard.New(db, noImages{})
	reader := composerdiscovery.New(catalog, cards, readtaxonomy.New(db), listrecentgames.New(db))

	creator := s.signIn(t, "Discovery creator")
	admin := s.signIn(t, "Discovery admin")
	gameUUID := seedClassifiedGame(t, db, creator)
	tagGame(t, db, gameUUID, "kids")
	versionUUID := uuid.NewString()

	t.Run("a game nobody approved is not in the catalog", func(t *testing.T) {
		submitted, err := flows.RequestPublication(ctx, gamepublication.Submission{
			UserUUID: creator, GameUUID: gameUUID, VersionUUID: versionUUID, IdempotencyKey: "discovery-1",
		})
		require.NoError(t, err)
		require.Equal(t, gamepublication.PublicationSubmitted, submitted.Outcome)

		page, err := reader.Search(ctx, game.DiscoveryQuery{})
		require.NoError(t, err)
		require.Empty(t, page.Cards)

		card, err := reader.Card(ctx, gameUUID)
		require.NoError(t, err)
		require.Equal(t, game.PublicCardNotAvailable, card.Outcome)

		decided, err := flows.ReviewPublication(ctx, admin, submitted.ReviewUUID, true, "")
		require.NoError(t, err)
		require.Equal(t, gamepublication.ReviewRecorded, decided.Outcome)
		s.drain(t)
	})

	t.Run("the approved snapshot is what the catalog shows", func(t *testing.T) {
		browse, err := reader.Browse(ctx, "")
		require.NoError(t, err)
		require.Len(t, browse.Sections.Popular, 1)
		require.Equal(t, gameUUID, browse.Sections.Popular[0].GameUUID)
		require.Equal(t, []string{"kids"}, browse.Sections.Popular[0].TagSlugs)
		require.NotEmpty(t, browse.Taxonomy.Categories, "the section headers are named")
		require.Empty(t, browse.RecentlyPlayed, "nobody is signed in")

		byTag, err := reader.Search(ctx, game.DiscoveryQuery{TagSlugs: []string{"kids"}, TagMode: game.TagsAll})
		require.NoError(t, err)
		require.Len(t, byTag.Cards, 1)

		byOtherTag, err := reader.Search(ctx, game.DiscoveryQuery{TagSlugs: []string{"kids", "music"}, TagMode: game.TagsAll})
		require.NoError(t, err)
		require.Empty(t, byOtherTag.Cards)
	})

	t.Run("started Sessions reach the popularity order through the queue", func(t *testing.T) {
		day := time.Now().UTC()
		for range game.StatisticsThreshold {
			enqueueUsage(t, db, s.sessQ, gameUUID, day)
		}
		s.drain(t)
		require.Zero(t, countOf(t, db, `
			SELECT COUNT(*) FROM `+txqueue.TableName(sessionpkg.QueueDomain)+` WHERE status = ?`, txqueue.StatusDead))

		_, err := scores.UpdatePopularity(ctx)
		require.NoError(t, err)
		require.Equal(t, int64(game.StatisticsThreshold), countOf(t, db, `
			SELECT popularity_score FROM games WHERE uuid = ?`, gameUUID))

		card, err := reader.Card(ctx, gameUUID)
		require.NoError(t, err)
		require.Equal(t, game.PublicCardFound, card.Outcome)
		require.NotNil(t, card.Statistics, "ten real starts reach the threshold")
		require.Equal(t, game.StatisticsThreshold, card.Statistics.SessionsStarted)
	})

	t.Run("a usage task naming no game anyone has turns dead for admin", func(t *testing.T) {
		enqueueUsage(t, db, s.sessQ, uuid.NewString(), time.Now().UTC())
		s.drainFor(t, 2*time.Second)
		require.Positive(t, countOf(t, db, `
			SELECT COUNT(*) FROM `+txqueue.TableName(sessionpkg.QueueDomain)+` WHERE status = ?`, txqueue.StatusDead))
	})

	t.Run("withdrawing takes it out of the catalog at once", func(t *testing.T) {
		withdrawn, err := flows.SetGameOffering(ctx, creator, gameUUID, false)
		require.NoError(t, err)
		require.Equal(t, gamepublication.WithdrawDone, withdrawn.Outcome)

		page, err := reader.Search(ctx, game.DiscoveryQuery{})
		require.NoError(t, err)
		require.Empty(t, page.Cards)

		card, err := reader.Card(ctx, gameUUID)
		require.NoError(t, err)
		require.Equal(t, game.PublicCardNotAvailable, card.Outcome)

		back, err := flows.SetGameOffering(ctx, creator, gameUUID, true)
		require.NoError(t, err)
		require.Equal(t, gamepublication.WithdrawDone, back.Outcome)

		page, err = reader.Search(ctx, game.DiscoveryQuery{})
		require.NoError(t, err)
		require.Len(t, page.Cards, 1, "no second review was needed")
	})
}

// tagGame puts one working tag on a game's card.
func tagGame(t *testing.T, db *gorm.DB, gameUUID string, slug string) {
	t.Helper()
	require.NoError(t, db.Exec(`
		INSERT INTO game_game_tags (game_id, tag_id)
		VALUES ((SELECT id FROM games WHERE uuid = ?), (SELECT id FROM game_tags WHERE slug = ?))
	`, gameUUID, slug).Error)
}

// enqueueUsage leaves the task a started Session leaves, as commit-start
// does inside the transaction that starts it.
func enqueueUsage(t *testing.T, db *gorm.DB, queue *txqueue.Queue, gameUUID string, at time.Time) {
	t.Helper()
	sessionUUID := uuid.NewString()
	require.NoError(t, queue.Enqueue(db, txqueue.TypeGameUsage, gameusage.Payload{
		GameUUID: gameUUID, SessionUUID: sessionUUID, StartedAt: at,
	}, time.Time{}, sessionUUID))
}
