package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/compliance/usecases/acceptances"
	"github.com/diegobermudez03/playhoot/compliance/usecases/admintexts"
	composergameauthoring "github.com/diegobermudez03/playhoot/composer/gameauthoring"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/usecases/findtemplate"
	"github.com/diegobermudez03/playhoot/game/usecases/managetemplate"
	"github.com/diegobermudez03/playhoot/game/usecases/recordprovenance"
	"github.com/diegobermudez03/playhoot/game/usecases/searchdiscovery"
	"github.com/diegobermudez03/playhoot/game/workflows/featuredtemplates"
	"github.com/diegobermudez03/playhoot/game/workflows/gamecard"
	gamepublicationwf "github.com/diegobermudez03/playhoot/game/workflows/publication"
	"github.com/diegobermudez03/playhoot/moderation/usecases/recordmeasure"
	"github.com/diegobermudez03/playhoot/moderation/workflows/reviewqueue"
	"github.com/diegobermudez03/playhoot/notifications/emailproviders"
	"github.com/diegobermudez03/playhoot/orchestrator/gameauthoring"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
	"github.com/diegobermudez03/playhoot/orchestrator/marketgate"
	"github.com/diegobermudez03/playhoot/plan/usecases/getuserlimits"
	"github.com/diegobermudez03/playhoot/play/versions/workflows/versiondrafting"
	"github.com/diegobermudez03/playhoot/play/storage"
	"github.com/diegobermudez03/playhoot/play/versions"
)

// TestH4Templates walks the reuse permission end to end: enabling, copying,
// crediting, disabling, featuring, and the creation a copy spends.
func TestH4Templates(t *testing.T) {
	ctx := context.Background()
	db := walkthroughDB.Open(t)
	s := wireH1(t, db, emailproviders.NewResend(walkthroughWebhook), emailproviders.NewSES(walkthroughWebhook))

	store, _, err := storage.Open(ctx, "", "")
	require.NoError(t, err)
	drafts := versiondrafting.New(db, store, s.versionsQ)
	cards := gamecard.New(db, store)
	limits := getuserlimits.New(db)
	provenances := recordprovenance.New(db)
	templates := findtemplate.New(db)
	publications := gamepublicationwf.New(db, s.gameQ)
	texts := acceptances.New(db)
	flows := gamepublication.New(
		stubGate{}, stubFacts{}, publications, reviewqueue.New(db, s.moderationQ),
		recordmeasure.New(db, s.moderationQ), managetemplate.New(db, s.gameQ), texts,
	)
	authoring := gameauthoring.New(
		marketgate.New(s.declarations), s.games, nil, drafts, nil, nil, s.games, drafts, nil,
		templates, nil, nil, nil, limits, provenances,
	)
	reads := composergameauthoring.New(nil, nil, nil, nil, cards, templates, searchdiscovery.New(db, noImages{}), nil, nil, cards, limits)
	featured := featuredtemplates.New(db)

	owner := s.signIn(t, "Templates owner")
	copier := s.signIn(t, "Templates copier")
	admin := s.signIn(t, "Templates admin")
	// Creating games is gated on the market matrix; the copier says where
	// they live, as the declaration screen has them do.
	declared, err := s.declarations.RecordDeclaration(ctx, compliance.Declaration{
		UserUUID: copier, Country: "CO", MeetsAge: true, Origin: compliance.DeclaredByUser,
	})
	require.NoError(t, err)
	require.Equal(t, compliance.DeclarationRecorded, declared.Outcome)

	// The creator writes the real permission text later (CREATOR_TODO P-23);
	// what matters here is that a grant records the exact version served.
	permissionVersion := publishPermissionText(t, ctx, db)

	sourceUUID := seedClassifiedGame(t, db, owner)
	sourceVersion := uuid.NewString()

	t.Run("a game that is not public yet cannot be offered as a template", func(t *testing.T) {
		decided, err := flows.EnableTemplate(ctx, owner, sourceUUID, true, true, "en", "")
		require.NoError(t, err)
		require.Equal(t, gamepublication.TemplateNotOffered, decided.Outcome,
			"a copy starts from what was reviewed, so publishing comes first")
	})

	t.Run("publishing does not allow reuse by itself", func(t *testing.T) {
		submitted, err := flows.RequestPublication(ctx, gamepublication.Submission{
			UserUUID: owner, GameUUID: sourceUUID, VersionUUID: sourceVersion, IdempotencyKey: "tpl-publish",
		})
		require.NoError(t, err)
		approved, err := flows.ReviewPublication(ctx, admin, submitted.ReviewUUID, true, "")
		require.NoError(t, err)
		require.True(t, approved.Offered)

		found, err := templates.FindTemplate(ctx, sourceUUID)
		require.NoError(t, err)
		require.Equal(t, game.TemplateNotFound, found.Outcome, "reuse is off until the creator says otherwise")
	})

	t.Run("enabling records the exact permission version and the asset confirmation", func(t *testing.T) {
		refused, err := flows.EnableTemplate(ctx, owner, sourceUUID, true, false, "en", "")
		require.NoError(t, err)
		require.Equal(t, gamepublication.TemplateAssetsNotConfirmed, refused.Outcome)

		decided, err := flows.EnableTemplate(ctx, owner, sourceUUID, true, true, "en", "")
		require.NoError(t, err)
		require.Equal(t, gamepublication.TemplateRecorded, decided.Outcome)
		require.True(t, decided.Enabled)
		require.Equal(t, permissionVersion, decided.PermissionTextVersion)

		found, err := templates.FindTemplate(ctx, sourceUUID)
		require.NoError(t, err)
		require.Equal(t, game.TemplateFound, found.Outcome)
		require.Equal(t, sourceVersion, found.VersionUUID, "the copy starts from exactly what was reviewed")
	})

	var derivedUUID string
	t.Run("a copy is an ordinary creation that credits its source", func(t *testing.T) {
		// The source's reviewed version is finished and playable, which is
		// what a copy starts from.
		seedExecutableVersion(t, ctx, db, drafts, sourceUUID, sourceVersion)

		created, err := authoring.CreateGame(ctx, copier, "Mi versión", uuid.NewString(), sourceUUID, "")
		require.NoError(t, err)
		derivedUUID = created.GameUUID

		require.Equal(t, int64(1), countOf(t, db, `
			SELECT COUNT(*) FROM game_provenances p JOIN games g ON g.id = p.game_id
			WHERE g.uuid = ? AND p.source_game_uuid = ?`, derivedUUID, sourceUUID))
		require.Equal(t, int64(1), countOf(t, db, `
			SELECT COUNT(*) FROM game_create_requests WHERE owner_uuid = ?`, copier),
			"copying a template creates another game and consumes a creation")
	})

	t.Run("the featured selection only recommends a live template", func(t *testing.T) {
		result, err := featured.ChangeFeaturedTemplates(ctx, game.FeaturedCommand{
			Kind: game.FeatureAdd, GameUUID: sourceUUID, ByUserUUID: admin, Reason: "starter set",
		})
		require.NoError(t, err)
		require.Equal(t, game.FeaturedChanged, result.Outcome)

		browse, err := reads.BrowseTemplates(ctx)
		require.NoError(t, err)
		require.Len(t, browse.Featured, 1)
		require.Equal(t, sourceUUID, browse.Featured[0].GameUUID)
	})

	t.Run("disabling stops new copies and leaves the derivation alone", func(t *testing.T) {
		decided, err := flows.EnableTemplate(ctx, owner, sourceUUID, false, false, "en", "")
		require.NoError(t, err)
		require.Equal(t, gamepublication.TemplateRecorded, decided.Outcome)
		require.False(t, decided.Enabled)

		_, err = authoring.CreateGame(ctx, copier, "Otra copia", uuid.NewString(), sourceUUID, "")
		require.ErrorIs(t, err, gameauthoring.ErrTemplateNotFound)

		require.Equal(t, int64(1), countOf(t, db, `
			SELECT COUNT(*) FROM game_provenances p JOIN games g ON g.id = p.game_id WHERE g.uuid = ?`, derivedUUID),
			"the derivation keeps the permission it legitimately received")

		// The featured row survives, but nothing shows a template nobody
		// may copy any more.
		selection, err := featured.ReadFeaturedTemplates(ctx)
		require.NoError(t, err)
		require.Len(t, selection.Current, 1)
		require.False(t, selection.Current[0].Live)
		browse, err := reads.BrowseTemplates(ctx)
		require.NoError(t, err)
		require.Empty(t, browse.Featured)
	})

	t.Run("my games answers the capacity line the screen shows", func(t *testing.T) {
		read, err := reads.ReadMyGames(ctx, copier, game.MyGamesFilter{})
		require.NoError(t, err)
		require.Len(t, read.Games, 1)
		require.True(t, read.CapacitiesKnown)
		require.Equal(t, 3, read.SavedGames, "the free account holds three games (P27§2)")
		require.Equal(t, 2, read.CreationsAllowed)
		require.Equal(t, 30, read.WindowDays)
	})

	t.Run("the free creation window refuses the third creation", func(t *testing.T) {
		_, err := authoring.CreateGame(ctx, copier, "Segunda", uuid.NewString(), "", "")
		require.NoError(t, err)
		_, err = authoring.CreateGame(ctx, copier, "Tercera", uuid.NewString(), "", "")
		require.ErrorIs(t, err, game.ErrCreationLimitReached)

		// A creation stops counting when it falls out of the window.
		require.NoError(t, db.Exec(`
			UPDATE game_create_requests SET created_at = ? WHERE owner_uuid = ?
		`, time.Now().UTC().AddDate(0, 0, -31), copier).Error)
		_, err = authoring.CreateGame(ctx, copier, "Tercera", uuid.NewString(), "", "")
		require.NoError(t, err)

		// A fourth is refused by the holding limit instead: the person has
		// to delete one to keep another.
		_, err = authoring.CreateGame(ctx, copier, "Cuarta", uuid.NewString(), "", "")
		require.ErrorIs(t, err, game.ErrGameLimitReached)
	})

	t.Run("every analytics event the walkthrough caused was delivered", func(t *testing.T) {
		s.drain(t)
		require.Equal(t, int64(1), countOf(t, db, `
			SELECT COUNT(*) FROM analytics_events WHERE event_type = ?`, "template-enabled"))
		require.Equal(t, int64(1), countOf(t, db, `
			SELECT COUNT(*) FROM analytics_events WHERE event_type = ?`, "template-copied"))
	})
}

// seedExecutableVersion gives a game a finished, playable version under
// versionUUID: the state a reviewed combination's version is in.
func seedExecutableVersion(t *testing.T, ctx context.Context, db *gorm.DB, drafts *versiondrafting.Manager, gameUUID string, versionUUID string) {
	t.Helper()
	created, err := drafts.CreateDraftVersion(ctx, gameUUID, versionUUID, versions.DraftStart{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`
		UPDATE play_game_versions SET status = 'EXECUTABLE', current_revision = ?, executable_at = ? WHERE uuid = ?
	`, created.Revision, time.Now().UTC(), versionUUID).Error)
}

// publishPermissionText publishes the draft standard permission an admin
// serves, and answers the version a grant must record.
func publishPermissionText(t *testing.T, ctx context.Context, db *gorm.DB) int {
	t.Helper()
	published, err := admintexts.New(db).AdminPublishText(ctx, compliance.TextTemplatePermission, "en",
		"Standard permission: others may copy, change and combine this game inside Playhoot.")
	require.NoError(t, err)
	require.Equal(t, compliance.TextPublished, published.Outcome)
	return published.Version
}
