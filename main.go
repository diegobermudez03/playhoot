package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/diegobermudez03/playhoot/compliance/usecases/placerequirements"
	composerdiscovery "github.com/diegobermudez03/playhoot/composer/discovery"
	composerreviewqueue "github.com/diegobermudez03/playhoot/composer/reviewqueue"
	"github.com/diegobermudez03/playhoot/game/usecases/admintaxonomy"
	"github.com/diegobermudez03/playhoot/game/usecases/readpubliccard"
	"github.com/diegobermudez03/playhoot/game/usecases/readtaxonomy"
	"github.com/diegobermudez03/playhoot/game/usecases/recordgameusage"
	"github.com/diegobermudez03/playhoot/game/usecases/managetemplate"
	"github.com/diegobermudez03/playhoot/game/usecases/recordprovenance"
	"github.com/diegobermudez03/playhoot/game/usecases/searchdiscovery"
	"github.com/diegobermudez03/playhoot/game/workflows/popularity"
	gamepublicationwf "github.com/diegobermudez03/playhoot/game/workflows/publication"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/moderation/usecases/recordmeasure"
	"github.com/diegobermudez03/playhoot/moderation/workflows/reviewqueue"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
	"github.com/diegobermudez03/playhoot/orchestrator/gameusage"
	"github.com/diegobermudez03/playhoot/play/session/usecases/listrecentgames"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/diegobermudez03/playhoot/analytics/usecases/ingestevents"
	"github.com/diegobermudez03/playhoot/api"
	apigames "github.com/diegobermudez03/playhoot/api/games"
	"github.com/diegobermudez03/playhoot/api/geolocation"
	apinotifications "github.com/diegobermudez03/playhoot/api/notifications"
	"github.com/diegobermudez03/playhoot/budget"
	"github.com/diegobermudez03/playhoot/budget/usecases/admitwork"
	"github.com/diegobermudez03/playhoot/budget/usecases/manualladder"
	"github.com/diegobermudez03/playhoot/budget/usecases/recordspend"
	"github.com/diegobermudez03/playhoot/budget/usecases/setcontrols"
	"github.com/diegobermudez03/playhoot/budget/usecases/settlework"
	budgetstatus "github.com/diegobermudez03/playhoot/budget/usecases/status"
	"github.com/diegobermudez03/playhoot/budget/workflows/evaluateladder"
	"github.com/diegobermudez03/playhoot/compliance/usecases/acceptances"
	"github.com/diegobermudez03/playhoot/compliance/usecases/admintexts"
	"github.com/diegobermudez03/playhoot/compliance/usecases/marketaccess"
	"github.com/diegobermudez03/playhoot/compliance/usecases/marketrules"
	"github.com/diegobermudez03/playhoot/compliance/usecases/readdeclaration"
	composerdeadtasks "github.com/diegobermudez03/playhoot/composer/deadtasks"
	composergameauthoring "github.com/diegobermudez03/playhoot/composer/gameauthoring"
	"github.com/diegobermudez03/playhoot/composer/mydata"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/usecases/checkownership"
	"github.com/diegobermudez03/playhoot/game/usecases/chooseversion"
	"github.com/diegobermudez03/playhoot/game/usecases/deleteusergames"
	"github.com/diegobermudez03/playhoot/game/usecases/findeditableversion"
	"github.com/diegobermudez03/playhoot/game/usecases/findtemplate"
	"github.com/diegobermudez03/playhoot/game/usecases/resolveplayableversion"
	"github.com/diegobermudez03/playhoot/game/workflows/featuredtemplates"
	"github.com/diegobermudez03/playhoot/game/workflows/gamecard"
	"github.com/diegobermudez03/playhoot/game/workflows/gamelifecycle"
	"github.com/diegobermudez03/playhoot/identity"
	"github.com/diegobermudez03/playhoot/identity/loginproviders"
	"github.com/diegobermudez03/playhoot/identity/usecases/aiauthorization"
	"github.com/diegobermudez03/playhoot/identity/usecases/authorize"
	"github.com/diegobermudez03/playhoot/identity/usecases/createguest"
	"github.com/diegobermudez03/playhoot/identity/usecases/deleteuser"
	"github.com/diegobermudez03/playhoot/identity/usecases/endsession"
	"github.com/diegobermudez03/playhoot/identity/usecases/expireguests"
	"github.com/diegobermudez03/playhoot/identity/usecases/grantadmin"
	"github.com/diegobermudez03/playhoot/identity/usecases/listoperations"
	"github.com/diegobermudez03/playhoot/identity/usecases/readcontact"
	"github.com/diegobermudez03/playhoot/identity/usecases/readprofile"
	"github.com/diegobermudez03/playhoot/identity/usecases/refreshcredentials"
	"github.com/diegobermudez03/playhoot/identity/usecases/resourcegrants"
	"github.com/diegobermudez03/playhoot/identity/usecases/resourcelinks"
	"github.com/diegobermudez03/playhoot/identity/usecases/secondfactor"
	"github.com/diegobermudez03/playhoot/identity/usecases/setdisplayname"
	"github.com/diegobermudez03/playhoot/identity/usecases/setlanguage"
	"github.com/diegobermudez03/playhoot/identity/usecases/setmode"
	"github.com/diegobermudez03/playhoot/identity/usecases/signinmethods"
	"github.com/diegobermudez03/playhoot/identity/usecases/sweepresourcegrants"
	"github.com/diegobermudez03/playhoot/identity/workflows/accountlogin"
	"github.com/diegobermudez03/playhoot/identity/workflows/emaillogin"
	"github.com/diegobermudez03/playhoot/notifications"
	"github.com/diegobermudez03/playhoot/notifications/emailproviders"
	"github.com/diegobermudez03/playhoot/notifications/usecases/acceptentry"
	"github.com/diegobermudez03/playhoot/notifications/usecases/deleteuserentries"
	"github.com/diegobermudez03/playhoot/notifications/usecases/emailadmin"
	"github.com/diegobermudez03/playhoot/notifications/usecases/expiredeliveries"
	"github.com/diegobermudez03/playhoot/notifications/usecases/listentries"
	"github.com/diegobermudez03/playhoot/notifications/usecases/markread"
	"github.com/diegobermudez03/playhoot/notifications/usecases/preferences"
	"github.com/diegobermudez03/playhoot/notifications/usecases/recordsuppression"
	"github.com/diegobermudez03/playhoot/notifications/usecases/sendemail"
	"github.com/diegobermudez03/playhoot/orchestrator/accountcleanup"
	"github.com/diegobermudez03/playhoot/orchestrator/analyticsingestion"
	"github.com/diegobermudez03/playhoot/orchestrator/costcontrol"
	orchestratordeadtasks "github.com/diegobermudez03/playhoot/orchestrator/deadtasks"
	"github.com/diegobermudez03/playhoot/orchestrator/gameauthoring"
	"github.com/diegobermudez03/playhoot/orchestrator/marketgate"
	"github.com/diegobermudez03/playhoot/orchestrator/notificationdelivery"
	"github.com/diegobermudez03/playhoot/orchestrator/playlifecycle"
	"github.com/diegobermudez03/playhoot/orchestrator/spendingestion"
	"github.com/diegobermudez03/playhoot/orchestrator/stepup"
	"github.com/diegobermudez03/playhoot/plan/usecases/freelimits"
	"github.com/diegobermudez03/playhoot/plan/usecases/getuserlimits"
	"github.com/diegobermudez03/playhoot/play/gametoolchain"
	sessionmigration "github.com/diegobermudez03/playhoot/play/migration"
	"github.com/diegobermudez03/playhoot/play/runtime/sandbox"
	"github.com/diegobermudez03/playhoot/play/runtime/usecases/ownership"
	"github.com/diegobermudez03/playhoot/play/runtime/usecases/simulategame"
	"github.com/diegobermudez03/playhoot/play/runtime/workflows/liveconnection"
	"github.com/diegobermudez03/playhoot/play/runtime/workflows/replayrecording"
	"github.com/diegobermudez03/playhoot/play/session"
	"github.com/diegobermudez03/playhoot/play/session/batches/reconcilesessions"
	"github.com/diegobermudez03/playhoot/play/session/usecases/anonymizeuser"
	"github.com/diegobermudez03/playhoot/play/session/usecases/checkadminjoin"
	"github.com/diegobermudez03/playhoot/play/session/usecases/checklivesession"
	"github.com/diegobermudez03/playhoot/play/session/usecases/checkplayerjoin"
	"github.com/diegobermudez03/playhoot/play/session/usecases/frontendaccess"
	"github.com/diegobermudez03/playhoot/play/session/usecases/keepsimulationresults"
	"github.com/diegobermudez03/playhoot/play/session/usecases/loadruntimemanifest"
	"github.com/diegobermudez03/playhoot/play/session/usecases/loadsessionlimits"
	"github.com/diegobermudez03/playhoot/play/session/usecases/readsdkguide"
	"github.com/diegobermudez03/playhoot/play/session/usecases/recordgamefault"
	"github.com/diegobermudez03/playhoot/play/session/usecases/recordlimithits"
	"github.com/diegobermudez03/playhoot/play/session/usecases/resolvejoincode"
	"github.com/diegobermudez03/playhoot/play/session/usecases/storereplaychunk"
	"github.com/diegobermudez03/playhoot/play/session/workflows/sessionlifecycle"
	"github.com/diegobermudez03/playhoot/play/storage"
	"github.com/diegobermudez03/playhoot/play/versions"
	"github.com/diegobermudez03/playhoot/play/versions/usecases/listversions"
	"github.com/diegobermudez03/playhoot/play/versions/usecases/readversionfacts"
	"github.com/diegobermudez03/playhoot/play/versions/workflows/previewlifecycle"
	"github.com/diegobermudez03/playhoot/play/versions/workflows/versionbuilding"
	"github.com/diegobermudez03/playhoot/play/versions/workflows/versiondrafting"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type envVariables struct {
	Environment      string
	DatabaseHost     string
	DatabasePort     string
	DatabaseUsername string
	DatabasePassword string
	DatabaseName     string
	DatabaseSSLMode  string
	HTTPPort         string

	// CORSAllowedOrigins are the browser origins whose pages may call the
	// REST routes, and WebSocketAllowedOrigins those that may open live
	// connections besides the server's own: comma-separated origins such as
	// https://play.example.com, or "*" for any. Optional: unset allows none.
	CORSAllowedOrigins      []string
	WebSocketAllowedOrigins []string

	// TrustedProxyHops is how many proxies in front of the server append the
	// client address to X-Forwarded-For (1 behind Cloud Run alone). Optional:
	// unset trusts none and limits by the connection's own address.
	TrustedProxyHops int

	// MaxLiveConnections bounds this instance's live connections and
	// MaxLiveSessions its live Sessions. Optional, zero takes the defaults.
	MaxLiveConnections int
	MaxLiveSessions    int

	// MaxActiveSessionsPerCreator is how many active Sessions one creator may
	// have at once (PLAY_MAX_ACTIVE_SESSIONS_PER_CREATOR). Optional, zero
	// takes the default: one.
	MaxActiveSessionsPerCreator int

	// IdentityAccessTokenKey signs access tokens (at least 32 bytes). Required
	// in production; elsewhere a random key is generated when unset, so access
	// tokens do not survive a restart (refresh tokens do).
	IdentityAccessTokenKey []byte

	// IdentityTotpKey seals second-factor secrets at rest (IDENTITY_TOTP_KEY,
	// 64 hex characters). Required in production; elsewhere a fixed
	// development key is used when unset.
	IdentityTotpKey []byte

	// NotificationsUnsubscribeKey seals addresses into unsubscribe links
	// (NOTIFICATIONS_UNSUBSCRIBE_KEY, 64 hex characters) and
	// NotificationsWebhookSecret signs the email providers' callbacks
	// (NOTIFICATIONS_WEBHOOK_SECRET). Required in production.
	NotificationsUnsubscribeKey []byte
	NotificationsWebhookSecret  []byte

	// IdentityAdminUserUUID is the account made the administrator at
	// startup (IDENTITY_ADMIN_USER_UUID); empty grants nothing.
	IdentityAdminUserUUID string

	// IdentityLocalProvider enables the fictitious local sign-in provider, for
	// development and tests. Never in production.
	IdentityLocalProvider bool

	// Google is the OAuth client Playhoot is registered as in Google, nil
	// when Google sign-in is not configured: GOOGLE_OAUTH_CLIENT_ID,
	// GOOGLE_OAUTH_CLIENT_SECRET and GOOGLE_OAUTH_REDIRECT_URL (the callback
	// exactly as registered in Google), all three or none.
	Google *loginproviders.GoogleConfig

	// WebSignInCompleteURL is the web client's sign-in completion route, where
	// every provider callback sends the browser. Required in production;
	// elsewhere it defaults to /sign-in/complete on the server's own origin
	// (the web's development server proxies the API).
	WebSignInCompleteURL string

	// GCSProjectID and GCSBucket name the object storage of game version
	// content. Optional: without them every storage call fails. An emulator
	// is selected with STORAGE_EMULATOR_HOST.
	GCSProjectID string
	GCSBucket    string

	// PublicAPIBaseURL is the address the API is reached at from outside,
	// used to write the links an AI gets for a game. Required in production;
	// elsewhere it defaults to http://localhost:<HTTP_PORT>.
	PublicAPIBaseURL string

	// PublicWebBaseURL is the address the web app is reached at, where the
	// SDK guide AIs are pointed to is served. Required in production;
	// elsewhere it defaults to http://localhost:5173 (the dev server).
	PublicWebBaseURL string

	// GameToolchainDir is the frontend repository checkout whose game tools
	// build DRAFT revisions. Optional: without it every build fails as the
	// platform's.
	GameToolchainDir string

	// Sandbox limits for this instance; optional, zero takes the defaults.
	SandboxLimits sandbox.HostLimits

	// Replay recording tuning; optional, zero takes the defaults.
	Replay replayrecording.Config
}

// shutdownTimeout bounds how long in-flight requests get to finish once the
// process is asked to stop. Cloud Run sends SIGTERM and kills the container
// 10 seconds later, so this leaves room to close the database afterwards.
const shutdownTimeout = 8 * time.Second

func main() {
	// A sandbox context worker is a re-exec of this binary: it must serve its
	// context and exit before anything else (environment, database) runs.
	if sandbox.RunAsWorkerIfRequested() {
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run starts the application and blocks until it stops. It returns instead
// of exiting so deferred cleanup (closing the database) always runs.
func run() error {
	envVars, err := readEnvVariables()
	if err != nil {
		return fmt.Errorf("reading environment variables: %w", err)
	}

	db, err := openPostgres(envVars)
	if err != nil {
		return fmt.Errorf("opening PostgreSQL: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("getting PostgreSQL connection: %w", err)
	}
	defer func() {
		if err := sqlDB.Close(); err != nil {
			log.Printf("closing PostgreSQL connection: %v", err)
		}
	}()

	if err := PostgresMigrate(db); err != nil {
		return fmt.Errorf("running PostgreSQL migrations: %w", err)
	}
	store, closeStore, err := storage.Open(context.Background(), envVars.GCSProjectID, envVars.GCSBucket)
	if err != nil {
		return fmt.Errorf("opening object storage: %w", err)
	}
	defer func() {
		if err := closeStore(); err != nil {
			log.Printf("closing object storage: %v", err)
		}
	}()

	if !strings.EqualFold(envVars.Environment, "production") {
		if err := PostgresSeed(db); err != nil {
			return fmt.Errorf("seeding PostgreSQL test data: %w", err)
		}
		if envVars.GCSBucket != "" {
			if err := sessionmigration.SeedObjects(context.Background(), store); err != nil {
				return fmt.Errorf("seeding object storage test data: %w", err)
			}
		}
	}

	sandboxHost := sandbox.NewHost(envVars.SandboxLimits)
	defer func() {
		if err := sandboxHost.Close(); err != nil {
			log.Printf("stopping sandbox contexts: %v", err)
		}
	}()

	// Every domain's queue lives in this registry: its workers run below and
	// admin reads its dead letter queues through it.
	queues := txqueue.NewRegistry(db, txqueue.DefaultWorkerConfig)
	sessionQueue := queues.Queue(session.QueueDomain)
	sessionLifecycle := sessionlifecycle.New(db, store, sessionQueue, envVars.MaxActiveSessionsPerCreator)
	playLifecycle := playlifecycle.New(resolveplayableversion.New(db), sessionLifecycle)
	editableVersions := findeditableversion.New(db)
	templates := findtemplate.New(db)
	versionsQueue := queues.Queue(versions.QueueDomain)
	versionDrafting := versiondrafting.New(db, store, versionsQueue)
	// One toolchain builds the games and serves the SDK guide agents read, so
	// the guide describes the SDK the builds use.
	toolchain := gametoolchain.Open(envVars.GameToolchainDir)
	versionBuilding := versionbuilding.New(db, store, toolchain, versionsQueue)
	versionBuilding.Register(versionsQueue)
	resourceLinks := resourcelinks.New(db)
	identityQueue := queues.Queue(identity.QueueDomain)
	sweepresourcegrants.New(db).Register(identityQueue)
	// Deleting a person withdraws access at once and leaves the cleanup of
	// the other domains on this queue; the guest sweep feeds the same
	// deletion on a daily timer.
	userDeletion := deleteuser.New(db, identityQueue)
	accountcleanup.New(deleteusergames.New(db), anonymizeuser.New(db), deleteuserentries.New(db)).Register(identityQueue)
	expireguests.New(db, userDeletion).Register(identityQueue)
	if envVars.IdentityAdminUserUUID != "" {
		outcome, err := grantadmin.New(db).EnsureAdmin(context.Background(), envVars.IdentityAdminUserUUID)
		if err != nil {
			return fmt.Errorf("granting the administrator: %w", err)
		}
		log.Printf("administrator grant for IDENTITY_ADMIN_USER_UUID: %s", outcome)
	}
	secondFactor, err := secondfactor.New(db, envVars.IdentityTotpKey, envVars.IdentityAccessTokenKey)
	if err != nil {
		return fmt.Errorf("creating second factor: %w", err)
	}
	budgetQueue := queues.Queue(budget.QueueDomain)
	evaluateladder.New(db, budgetQueue).Register(budgetQueue)
	settlework.New(db).Register(budgetQueue)
	// Spend events are delivered from every domain queue; a domain whose
	// queue is added later joins this list.
	notificationsQueue := queues.Queue(notifications.QueueDomain)
	// Moderation decides about content; the domain that owns the subject
	// executes what it decides.
	moderationQueue := queues.Queue(moderation.QueueDomain)
	spendingestion.New(recordspend.New(db, budgetQueue)).Register(identityQueue, budgetQueue, notificationsQueue)
	// Notify tasks are delivered from every domain queue, like spend events.
	contacts := readcontact.New(db)
	notificationdelivery.New(contacts, acceptances.New(db), acceptentry.New(db, notificationsQueue)).Register(identityQueue, budgetQueue, notificationsQueue, moderationQueue)
	// Delivery 1 sends through the simulated providers (same contract as the
	// real ones); nothing leaves the machine.
	resendProvider := emailproviders.NewResend(envVars.NotificationsWebhookSecret)
	sesProvider := emailproviders.NewSES(envVars.NotificationsWebhookSecret)
	emailSender, err := sendemail.New(db, notificationsQueue, envVars.NotificationsUnsubscribeKey, sendemail.Links{
		OpenURL:        strings.TrimRight(envVars.PublicWebBaseURL, "/") + "/notifications",
		UnsubscribeURL: strings.TrimRight(envVars.PublicAPIBaseURL, "/") + "/v1/email/unsubscribe/",
	}, resendProvider, sesProvider)
	if err != nil {
		return fmt.Errorf("creating email sending: %w", err)
	}
	suppressions, err := recordsuppression.New(db, envVars.NotificationsUnsubscribeKey, resendProvider, sesProvider)
	if err != nil {
		return fmt.Errorf("creating suppressions: %w", err)
	}
	notificationdelivery.NewEmail(contacts, admitwork.New(db), emailSender, settlework.New(db)).Register(notificationsQueue)
	expiredeliveries.New(db).Register(notificationsQueue)
	costControls := costcontrol.New(stepup.New(secondFactor), setcontrols.New(db), manualladder.New(db, budgetQueue))
	// Previews run on the live controller pinned to a draft build; they are
	// never Sessions (play/session/workflows/previewlifecycle).
	previews := liveconnection.NewPreviews(liveconnection.DefaultMaxLivePreviews, sandboxHost, previewlifecycle.New(db, versionDrafting))
	defer previews.Close()
	gameQueue := queues.Queue(game.QueueDomain)
	// Analytics events are delivered from the queues of the domains that emit
	// them; a domain that starts emitting joins this list.
	analyticsingestion.New(ingestevents.New(db)).Register(gameQueue, sessionQueue)
	// A started Session also feeds Game Management's own usage counters,
	// which the catalog orders by; the hourly task recomputes the score.
	gameusage.New(recordgameusage.New(db)).Register(sessionQueue)
	popularity.New(db).Register(gameQueue)
	gameLifecycle := gamelifecycle.New(db, gameQueue)
	reviewQueue := reviewqueue.New(db, moderationQueue)
	gamePublications := gamepublicationwf.New(db, gameQueue)
	gameCards := gamecard.New(db, store)
	// The catalog signs its image links through the same store the cards
	// are kept in: the browser downloads them, the backend never does.
	gameCatalog := searchdiscovery.New(db, store)
	publicCards := readpubliccard.New(db, store)
	taxonomyReads := readtaxonomy.New(db)
	taxonomyAdmin := admintaxonomy.New(db)
	featuredTemplates := featuredtemplates.New(db)
	templateGrants := managetemplate.New(db, gameQueue)
	provenances := recordprovenance.New(db)
	userLimits := getuserlimits.New(db)
	complianceAcceptances := acceptances.New(db)
	publicCatalog := composerdiscovery.New(gameCatalog, publicCards, taxonomyReads, listrecentgames.New(db))
	marketGate := marketgate.New(marketaccess.New(db))
	gameOwnership := checkownership.New(db)
	versionHistory := listversions.New(db)
	gameAuthoring := gameauthoring.New(marketGate, gameLifecycle, editableVersions, versionDrafting, resourceLinks, previews, gameLifecycle, versionDrafting, gameCards, templates, chooseversion.New(db), gameOwnership, readversionfacts.New(db), userLimits, provenances)
	gamePublishing := gamepublication.New(marketGate, readversionfacts.New(db), gamePublications, reviewQueue, recordmeasure.New(db, moderationQueue), templateGrants, complianceAcceptances)
	gameAuthoringReads := composergameauthoring.New(editableVersions, versionDrafting, resourceLinks, simulategame.New(sandboxHost, keepsimulationresults.New(db)), gameCards, templates, gameCatalog, gameOwnership, versionHistory, gameCards, userLimits)
	owners := ownership.New(checklivesession.New(db))
	replayRecorder := replayrecording.New(storereplaychunk.New(db, store), envVars.Replay)
	// Closed after the controllers, deferred earlier: each stops its
	// recording first, then pending chunks get a few seconds to be stored.
	defer replayRecorder.Close()
	liveConnections := liveconnection.New(envVars.MaxLiveSessions, checkadminjoin.New(db), checkplayerjoin.New(db), loadruntimemanifest.New(db), loadsessionlimits.New(db), sessionLifecycle, sessionLifecycle, sessionLifecycle, sessionLifecycle, frontendaccess.New(db, store), sandboxHost, replayRecorder, owners, recordgamefault.New(db), recordlimithits.New(db))
	// Closed before the sandbox, deferred later: controllers stop first, so
	// shutting down never fails a running game.
	defer liveConnections.Close()
	authorizer, err := authorize.New(envVars.IdentityAccessTokenKey)
	if err != nil {
		return fmt.Errorf("creating authorizer: %w", err)
	}
	guests, err := createguest.New(db, envVars.IdentityAccessTokenKey)
	if err != nil {
		return fmt.Errorf("creating guest creation: %w", err)
	}
	refreshes, err := refreshcredentials.New(db, envVars.IdentityAccessTokenKey)
	if err != nil {
		return fmt.Errorf("creating credential refresh: %w", err)
	}
	providerConfig := loginproviders.Config{Google: envVars.Google}
	if envVars.IdentityLocalProvider {
		providerConfig.Local = &loginproviders.LocalConfig{
			AuthorizeURL: "/v1/identity/login/local/authorize",
			CallbackURL:  "/v1/identity/login/local/callback",
		}
	}
	loginProviders := loginproviders.New(providerConfig)
	accountLogins, err := accountlogin.New(db, loginProviders, envVars.IdentityAccessTokenKey)
	if err != nil {
		return fmt.Errorf("creating account login: %w", err)
	}
	emailLogins, err := emaillogin.New(db, identityQueue, envVars.IdentityAccessTokenKey)
	if err != nil {
		return fmt.Errorf("creating email code sign-in: %w", err)
	}
	signInMethods := signinmethods.New(db)
	modes, err := setmode.New(db, envVars.IdentityAccessTokenKey)
	if err != nil {
		return fmt.Errorf("creating mode switching: %w", err)
	}
	publicAPI := strings.TrimRight(envVars.PublicAPIBaseURL, "/")
	aiAuthorization, err := aiauthorization.New(db, envVars.IdentityAccessTokenKey, aiauthorization.Config{
		Issuer: publicAPI, Resource: api.MCPResource(publicAPI), ConsentURL: strings.TrimRight(envVars.PublicWebBaseURL, "/") + "/connect-ai",
	})
	if err != nil {
		return fmt.Errorf("creating AI authorization: %w", err)
	}
	server := api.NewServer(
		authorizer,
		guests,
		listoperations.New(),
		refreshes,
		endsession.New(db),
		setdisplayname.New(db),
		api.Logins{
			Starter:     accountLogins,
			Callbacks:   accountLogins,
			Completer:   accountLogins,
			Linker:      accountLogins,
			Providers:   loginProviders,
			LocalPages:  loginProviders,
			CompleteURL: envVars.WebSignInCompleteURL,
		},
		api.EmailLogins{Starter: emailLogins, Completer: emailLogins, Linker: emailLogins},
		api.Methods{Reader: signInMethods, Remover: signInMethods},
		api.Me{
			Data:      mydata.New(readprofile.New(db, signInMethods), readdeclaration.New(db), getuserlimits.New(db)),
			Modes:     modes,
			Languages: setlanguage.New(db),
			Deletion:  userDeletion,
		},
		playLifecycle,
		owners,
		liveConnections,
		liveConnections,
		resolvejoincode.New(db),
		marketGate,
		api.Games{Previews: previews, Creator: gameAuthoring, Editor: gameAuthoring, Reader: gameAuthoringReads, AILinks: apigames.AILinks{
			Owner: gameAuthoring, Status: gameAuthoringReads, Resolver: resourceLinks, Grants: resourcegrants.New(db), Guide: readsdkguide.New(envVars.GameToolchainDir, toolchain), PublicBaseURL: envVars.PublicAPIBaseURL, PublicWebBaseURL: envVars.PublicWebBaseURL,
		}, Cards: apigames.Cards{Card: gameCards, Publisher: gameAuthoring, Versions: gameAuthoringReads, Publications: gamePublishing, Templates: gamePublishing, MyGames: gameAuthoringReads}},
		api.AI{Server: aiAuthorization},
		api.Queues{Reader: composerdeadtasks.New(queues), Manager: orchestratordeadtasks.New(queues)},
		secondFactor,
		api.Compliance{
			Declarations: marketaccess.New(db), Acceptances: complianceAcceptances,
			MarketRules: marketrules.New(db), Texts: admintexts.New(db),
			Requirements: placerequirements.New(db),
		},
		api.Moderation{
			Queue: composerreviewqueue.New(reviewQueue, gamePublications), Decider: gamePublishing, Games: gamePublications,
		},
		api.Discovery{Catalog: publicCatalog, TaxonomyReads: taxonomyReads, TaxonomyChanges: taxonomyAdmin, Featured: featuredTemplates},
		api.Plan{FreeLimits: freelimits.New(db)},
		api.Budget{Status: budgetstatus.New(db), Controls: costControls},
		apinotifications.Dependencies{
			Entries: listentries.New(db), Reads: markread.New(db), Preferences: preferences.New(db),
			Suppression: suppressions,
			Panel:       emailadmin.New(db, resendProvider, sesProvider),
		},
		api.Config{
			CORSAllowedOrigins:      envVars.CORSAllowedOrigins,
			WebSocketAllowedOrigins: envVars.WebSocketAllowedOrigins,
			TrustedProxyHops:        envVars.TrustedProxyHops,
			MaxLiveConnections:      envVars.MaxLiveConnections,
			Locator:                 geolocation.Unknown{},
		},
	)

	// The timeouts bound a request's exchange; a live connection is no longer
	// subject to them once upgraded, since upgrading clears its deadlines.
	httpServer := &http.Server{
		Addr:              ":" + envVars.HTTPPort,
		Handler:           server.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}

	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Every instance reconciles: ends the Sessions nothing live will end.
	reconcileCtx, stopReconciling := context.WithCancel(context.Background())
	reconciling := make(chan struct{})
	go func() {
		defer close(reconciling)
		reconcilesessions.New(db).Run(reconcileCtx)
	}()
	defer func() {
		stopReconciling()
		<-reconciling
	}()

	// Builds interrupted by an earlier run go back in the queue before the
	// queue workers start, so nothing stays running forever.
	if _, err := versionBuilding.RequeueInterrupted(context.Background()); err != nil {
		return fmt.Errorf("requeueing interrupted builds: %w", err)
	}

	// Every instance runs every domain queue's worker; a task is claimed by
	// one worker at a time.
	queueCtx, stopQueues := context.WithCancel(context.Background())
	queueing := make(chan struct{})
	go func() {
		defer close(queueing)
		queues.Run(queueCtx)
	}()
	defer func() {
		stopQueues()
		<-queueing
	}()

	serveErr := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", httpServer.Addr)
		serveErr <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		// The server stopped on its own (for example, the port was taken).
		return fmt.Errorf("serving HTTP: %w", err)
	case <-stopCtx.Done():
	}

	// A second signal while shutting down kills the process immediately.
	stop()
	log.Printf("shutting down, waiting up to %s for in-flight requests", shutdownTimeout)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// The HTTP server stops first so no new live connection is admitted;
	// it does not track hijacked (WebSocket) connections, which the API
	// server closes itself.
	httpErr := httpServer.Shutdown(shutdownCtx)
	liveErr := server.Shutdown(shutdownCtx)
	if httpErr != nil {
		return fmt.Errorf("shutting down HTTP server: %w", httpErr)
	}
	if liveErr != nil {
		return fmt.Errorf("closing live connections: %w", liveErr)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving HTTP: %w", err)
	}
	log.Printf("stopped")
	return nil
}

func readEnvVariables() (*envVariables, error) {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("ENVIRONMENT")), "production") {
		if err := godotenv.Load(); err != nil {
			return nil, fmt.Errorf("loading .env: %w", err)
		}
	}

	envVars := &envVariables{
		Environment:      strings.TrimSpace(os.Getenv("ENVIRONMENT")),
		DatabaseHost:     strings.TrimSpace(os.Getenv("DATABASE_HOST")),
		DatabasePort:     strings.TrimSpace(os.Getenv("DATABASE_PORT")),
		DatabaseUsername: strings.TrimSpace(os.Getenv("DATABASE_USERNAME")),
		DatabasePassword: os.Getenv("DATABASE_PASSWORD"),
		DatabaseName:     strings.TrimSpace(os.Getenv("DATABASE_NAME")),
		DatabaseSSLMode:  strings.TrimSpace(os.Getenv("DATABASE_SSL_MODE")),
		HTTPPort:         strings.TrimSpace(os.Getenv("HTTP_PORT")),

		GCSProjectID: strings.TrimSpace(os.Getenv("GCS_PROJECT_ID")),
		GCSBucket:    strings.TrimSpace(os.Getenv("GCS_BUCKET")),

		GameToolchainDir: strings.TrimSpace(os.Getenv("GAME_TOOLCHAIN_DIR")),
		PublicAPIBaseURL: strings.TrimSpace(os.Getenv("PUBLIC_API_BASE_URL")),
		PublicWebBaseURL: strings.TrimSpace(os.Getenv("PUBLIC_WEB_BASE_URL")),
	}

	required := []struct {
		name  string
		value string
	}{
		{name: "ENVIRONMENT", value: envVars.Environment},
		{name: "DATABASE_HOST", value: envVars.DatabaseHost},
		{name: "DATABASE_PORT", value: envVars.DatabasePort},
		{name: "DATABASE_USERNAME", value: envVars.DatabaseUsername},
		{name: "DATABASE_PASSWORD", value: envVars.DatabasePassword},
		{name: "DATABASE_NAME", value: envVars.DatabaseName},
		{name: "DATABASE_SSL_MODE", value: envVars.DatabaseSSLMode},
		{name: "HTTP_PORT", value: envVars.HTTPPort},
	}
	for _, variable := range required {
		if variable.value == "" {
			return nil, fmt.Errorf("%s is required", variable.name)
		}
	}

	port, err := strconv.Atoi(envVars.DatabasePort)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("DATABASE_PORT must be a valid TCP port")
	}

	httpPort, err := strconv.Atoi(envVars.HTTPPort)
	if err != nil || httpPort < 1 || httpPort > 65535 {
		return nil, fmt.Errorf("HTTP_PORT must be a valid TCP port")
	}

	if envVars.CORSAllowedOrigins, err = allowedOrigins("CORS_ALLOWED_ORIGINS"); err != nil {
		return nil, err
	}
	if envVars.WebSocketAllowedOrigins, err = allowedOrigins("WEBSOCKET_ALLOWED_ORIGINS"); err != nil {
		return nil, err
	}
	if envVars.TrustedProxyHops, err = optionalPositiveInt("TRUSTED_PROXY_HOPS"); err != nil {
		return nil, err
	}
	if envVars.MaxLiveConnections, err = optionalPositiveInt("LIVE_MAX_CONNECTIONS"); err != nil {
		return nil, err
	}
	if envVars.MaxActiveSessionsPerCreator, err = optionalPositiveInt("PLAY_MAX_ACTIVE_SESSIONS_PER_CREATOR"); err != nil {
		return nil, err
	}
	if envVars.MaxLiveSessions, err = optionalPositiveInt("RUNTIME_MAX_LIVE_SESSIONS"); err != nil {
		return nil, err
	}
	if envVars.SandboxLimits.MaxContexts, err = optionalPositiveInt("SANDBOX_MAX_CONTEXTS"); err != nil {
		return nil, err
	}
	if envVars.SandboxLimits.MaxConcurrentExecutions, err = optionalPositiveInt("SANDBOX_MAX_CONCURRENT_EXECUTIONS"); err != nil {
		return nil, err
	}
	if envVars.Replay.StateEveryTicks, err = optionalPositiveInt("REPLAY_STATE_SAMPLE_EVERY_N_TICKS"); err != nil {
		return nil, err
	}
	if envVars.Replay.ChunkDuration, err = optionalPositiveDuration("REPLAY_CHUNK_DURATION"); err != nil {
		return nil, err
	}
	if envVars.Replay.MaxPendingChunks, err = optionalPositiveInt("REPLAY_MAX_PENDING_CHUNKS"); err != nil {
		return nil, err
	}
	if err := readNotificationsVariables(envVars); err != nil {
		return nil, err
	}
	if err := readIdentityVariables(envVars); err != nil {
		return nil, err
	}
	if envVars.PublicAPIBaseURL == "" {
		if strings.EqualFold(envVars.Environment, "production") {
			return nil, fmt.Errorf("PUBLIC_API_BASE_URL is required in production")
		}
		envVars.PublicAPIBaseURL = "http://localhost:" + envVars.HTTPPort
	}
	if envVars.PublicWebBaseURL == "" {
		if strings.EqualFold(envVars.Environment, "production") {
			return nil, fmt.Errorf("PUBLIC_WEB_BASE_URL is required in production")
		}
		envVars.PublicWebBaseURL = "http://localhost:5173"
	}

	return envVars, nil
}

// allowedOrigins reads name as a list of browser origins, or none when unset.
func allowedOrigins(name string) ([]string, error) {
	origins, err := api.ParseAllowedOrigins(os.Getenv(name))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return origins, nil
}

// optionalPositiveInt reads name as a positive integer, or 0 when unset.
func optionalPositiveInt(name string) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 0, fmt.Errorf("%s must be a positive integer", name)
	}
	return value, nil
}

// optionalPositiveDuration reads name as a positive Go duration such as
// "60s", or 0 when unset.
func optionalPositiveDuration(name string) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as 60s", name)
	}
	return value, nil
}

func openPostgres(envVars *envVariables) (*gorm.DB, error) {
	dsn := (&url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(envVars.DatabaseUsername, envVars.DatabasePassword),
		Host:   net.JoinHostPort(envVars.DatabaseHost, envVars.DatabasePort),
		Path:   envVars.DatabaseName,
		RawQuery: url.Values{
			"sslmode": []string{envVars.DatabaseSSLMode},
		}.Encode(),
	}).String()

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	if err := sqlDB.Ping(); err != nil {
		return nil, err
	}

	return db, nil
}

// localProviderEnvironments are the only environments the fictitious local
// sign-in provider may run in: anyone can sign in as anybody with it.
var localProviderEnvironments = map[string]bool{"development": true, "local": true, "test": true}

// readIdentityVariables reads Identity's key, its local provider (refused in
// production) and where sign-ins complete.
// readNotificationsVariables reads the unsubscribe key and the webhook
// secret; outside production fixed development values apply when unset.
func readNotificationsVariables(envVars *envVariables) error {
	production := strings.EqualFold(envVars.Environment, "production")
	unsubscribeKey := strings.TrimSpace(os.Getenv("NOTIFICATIONS_UNSUBSCRIBE_KEY"))
	switch {
	case unsubscribeKey != "":
		decoded, err := hex.DecodeString(unsubscribeKey)
		if err != nil || len(decoded) != 32 {
			return fmt.Errorf("NOTIFICATIONS_UNSUBSCRIBE_KEY must be 64 hex characters")
		}
		envVars.NotificationsUnsubscribeKey = decoded
	case production:
		return fmt.Errorf("NOTIFICATIONS_UNSUBSCRIBE_KEY is required in production")
	default:
		developmentKey := sha256.Sum256([]byte("playhoot development unsubscribe key"))
		envVars.NotificationsUnsubscribeKey = developmentKey[:]
	}
	secret := os.Getenv("NOTIFICATIONS_WEBHOOK_SECRET")
	switch {
	case secret != "":
		envVars.NotificationsWebhookSecret = []byte(secret)
	case production:
		return fmt.Errorf("NOTIFICATIONS_WEBHOOK_SECRET is required in production")
	default:
		envVars.NotificationsWebhookSecret = []byte("playhoot development webhook secret")
	}
	return nil
}

func readIdentityVariables(envVars *envVariables) error {
	production := strings.EqualFold(envVars.Environment, "production")
	key := os.Getenv("IDENTITY_ACCESS_TOKEN_KEY")
	switch {
	case key != "":
		envVars.IdentityAccessTokenKey = []byte(key)
	case production:
		return fmt.Errorf("IDENTITY_ACCESS_TOKEN_KEY is required in production")
	default:
		generated := make([]byte, 32)
		if _, err := rand.Read(generated); err != nil {
			return fmt.Errorf("generating an access token key: %w", err)
		}
		envVars.IdentityAccessTokenKey = generated
		log.Printf("IDENTITY_ACCESS_TOKEN_KEY unset: using a random key, access tokens end with this process")
	}
	if len(envVars.IdentityAccessTokenKey) < 32 {
		return fmt.Errorf("IDENTITY_ACCESS_TOKEN_KEY must have at least 32 bytes")
	}

	totpKey := strings.TrimSpace(os.Getenv("IDENTITY_TOTP_KEY"))
	switch {
	case totpKey != "":
		decoded, err := hex.DecodeString(totpKey)
		if err != nil || len(decoded) != 32 {
			return fmt.Errorf("IDENTITY_TOTP_KEY must be 64 hex characters")
		}
		envVars.IdentityTotpKey = decoded
	case production:
		return fmt.Errorf("IDENTITY_TOTP_KEY is required in production")
	default:
		developmentKey := sha256.Sum256([]byte("playhoot development totp key"))
		envVars.IdentityTotpKey = developmentKey[:]
		log.Printf("IDENTITY_TOTP_KEY unset: sealing second-factor secrets with the development key")
	}
	envVars.IdentityAdminUserUUID = strings.TrimSpace(os.Getenv("IDENTITY_ADMIN_USER_UUID"))
	if envVars.IdentityAdminUserUUID != "" {
		if _, err := uuid.Parse(envVars.IdentityAdminUserUUID); err != nil {
			return fmt.Errorf("IDENTITY_ADMIN_USER_UUID must be a user UUID")
		}
	}

	localProvider := strings.TrimSpace(os.Getenv("IDENTITY_LOCAL_PROVIDER"))
	if localProvider != "" {
		enabled, err := strconv.ParseBool(localProvider)
		if err != nil {
			return fmt.Errorf("IDENTITY_LOCAL_PROVIDER must be true or false")
		}
		if enabled && !localProviderEnvironments[strings.ToLower(envVars.Environment)] {
			return fmt.Errorf("IDENTITY_LOCAL_PROVIDER can only be enabled in development, local or test environments, not %q", envVars.Environment)
		}
		envVars.IdentityLocalProvider = enabled
	}

	google := loginproviders.GoogleConfig{
		ClientID:     strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_CLIENT_ID")),
		ClientSecret: strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_CLIENT_SECRET")),
		RedirectURL:  strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_REDIRECT_URL")),
	}
	switch set := btoi(google.ClientID != "") + btoi(google.ClientSecret != "") + btoi(google.RedirectURL != ""); set {
	case 0:
	case 3:
		if !strings.HasSuffix(google.RedirectURL, "/v1/identity/login/google/callback") {
			return fmt.Errorf("GOOGLE_OAUTH_REDIRECT_URL must end with /v1/identity/login/google/callback")
		}
		envVars.Google = &google
	default:
		return fmt.Errorf("GOOGLE_OAUTH_CLIENT_ID, GOOGLE_OAUTH_CLIENT_SECRET and GOOGLE_OAUTH_REDIRECT_URL go together")
	}

	envVars.WebSignInCompleteURL = strings.TrimSpace(os.Getenv("WEB_SIGN_IN_COMPLETE_URL"))
	if envVars.WebSignInCompleteURL == "" {
		if production {
			return fmt.Errorf("WEB_SIGN_IN_COMPLETE_URL is required in production")
		}
		envVars.WebSignInCompleteURL = "/sign-in/complete"
	}
	return nil
}

func btoi(value bool) int {
	if value {
		return 1
	}
	return 0
}
