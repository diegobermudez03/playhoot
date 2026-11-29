package api

import (
	"context"
	composerreviewqueue "github.com/diegobermudez03/playhoot/composer/reviewqueue"
	"github.com/diegobermudez03/playhoot/orchestrator/gamepublication"
	"github.com/diegobermudez03/playhoot/play/versions"
	"io"
	"strings"
	"time"

	apigames "github.com/diegobermudez03/playhoot/api/games"
	"github.com/diegobermudez03/playhoot/budget"
	"github.com/diegobermudez03/playhoot/compliance"
	composerdiscovery "github.com/diegobermudez03/playhoot/composer/discovery"
	composergameauthoring "github.com/diegobermudez03/playhoot/composer/gameauthoring"
	"github.com/diegobermudez03/playhoot/composer/mydata"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/identity"
	"github.com/diegobermudez03/playhoot/orchestrator/gameauthoring"
	"github.com/diegobermudez03/playhoot/plan"
	"github.com/diegobermudez03/playhoot/play/runtime"
	sessionpkg "github.com/diegobermudez03/playhoot/play/session"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// guestCreator is Identity's guest creation.
type guestCreator interface {
	CreateGuest(ctx context.Context, displayName string, idempotencyKey string) (identity.CreateGuestResult, error)
}

// operationLister is Identity's catalog of operations and the minimum
// authentication level each requires.
type operationLister interface {
	ListOperations(ctx context.Context) []identity.OperationLevel
}

// credentialRefresher is Identity's credential renewal.
type credentialRefresher interface {
	Refresh(ctx context.Context, refreshToken string) (identity.RefreshResult, error)
}

// sessionEnder is Identity's sign-out.
type sessionEnder interface {
	EndSession(ctx context.Context, refreshToken string) error
}

// loginStarter is Identity's start of an account sign-in.
type loginStarter interface {
	StartLogin(ctx context.Context, provider string, codeChallenge string, guestUserUUID string) (identity.StartLoginResult, error)
}

// loginCallbackHandler is Identity's handling of a provider's answer.
type loginCallbackHandler interface {
	HandleCallback(ctx context.Context, provider string, state string, code string, providerError string) (identity.LoginCallbackResult, error)
}

// loginCompleter is Identity's completion of a sign-in.
type loginCompleter interface {
	CompleteLogin(ctx context.Context, code string, codeVerifier string, replacesRefreshToken string) (identity.CompleteLoginResult, error)
}

// providerLister is Identity's list of enabled login providers.
type providerLister interface {
	Enabled() []identity.Provider
}

// localPages is Identity's local provider page, when enabled.
type localPages interface {
	LocalAuthorizePage(state string) (string, bool)
}

// providerLinker is Identity's addition of a provider identity to an
// account already signed in.
type providerLinker interface {
	StartLinkProvider(ctx context.Context, userUUID string, provider string, codeChallenge string) (identity.StartLoginResult, error)
	CompleteLinkProvider(ctx context.Context, userUUID string, code string, codeVerifier string) (identity.LinkMethodResult, error)
}

// Logins is what account sign-in needs.
type Logins struct {
	Starter    loginStarter
	Callbacks  loginCallbackHandler
	Completer  loginCompleter
	Linker     providerLinker
	Providers  providerLister
	LocalPages localPages
	// CompleteURL is the client's sign-in completion route every provider
	// callback redirects to.
	CompleteURL string
}

// emailLoginStarter is Identity's sending of a one-time code to an address.
type emailLoginStarter interface {
	StartEmailLogin(ctx context.Context, address string, language string, guestUserUUID string) (identity.StartEmailLoginResult, error)
}

// emailLoginCompleter is Identity's exchange of an address and its code for
// credentials.
type emailLoginCompleter interface {
	CompleteEmailLogin(ctx context.Context, address string, code string, replacesRefreshToken string) (identity.CompleteEmailLoginResult, error)
}

// emailLinker is Identity's addition of an address to an account.
type emailLinker interface {
	StartLinkEmail(ctx context.Context, userUUID string, address string, language string) (identity.StartEmailLoginResult, error)
	CompleteLinkEmail(ctx context.Context, userUUID string, address string, code string) (identity.LinkMethodResult, error)
}

// EmailLogins is what the one-time email code needs.
type EmailLogins struct {
	Starter   emailLoginStarter
	Completer emailLoginCompleter
	Linker    emailLinker
}

// methodReader is Identity's list of an account's ways in.
type methodReader interface {
	ListMethods(ctx context.Context, userUUID string) ([]identity.SignInMethod, error)
}

// methodRemover is Identity's unlinking of one of them.
type methodRemover interface {
	RemoveMethod(ctx context.Context, userUUID string, methodID string) (identity.RemoveMethodOutcome, error)
}

// Methods is what reading and removing an account's ways in needs.
type Methods struct {
	Reader  methodReader
	Remover methodRemover
}

// displayNameSetter is Identity's naming of a User.
type displayNameSetter interface {
	SetDisplayName(ctx context.Context, userUUID string, displayName string) (identity.SetDisplayNameResult, error)
}

// authorizer is Identity's coarse authorization.
type authorizer interface {
	Authorize(ctx context.Context, token string, operation identity.Operation) (identity.User, identity.AccessDecision, error)
}

// sessionCreator coordinates Session creation.
type sessionCreator interface {
	CreateSession(ctx context.Context, userUUID string, gameUUID string, idempotencyKey string) (sessionpkg.CreateSessionResult, error)
}

// ownerLocator is the Runtime's live Session ownership.
type ownerLocator interface {
	LocateOrClaimOwner(ctx context.Context, sessionUUID string) (runtime.OwnerPlacement, error)
}

// adminAttacher is the Runtime's admission of admin connections.
type adminAttacher interface {
	AttachAdmin(ctx context.Context, sessionUUID string, userUUID string, ownerEpoch int64) (runtime.AttachAdminResult, error)
}

// playerAttacher is the Runtime's admission of player connections.
type playerAttacher interface {
	AttachPlayer(ctx context.Context, sessionUUID string, player runtime.Player, ownerEpoch int64) (runtime.AttachPlayerResult, error)
}

// joinCodeResolver is the durable Session's join code lookup.
type joinCodeResolver interface {
	ResolveJoinCode(ctx context.Context, joinCode string) (sessionpkg.JoinCodeResolution, error)
}

// gameCreator is game authoring's creation of a game with its version being
// built, gated on the market the caller is in.
type gameCreator interface {
	CreateGame(ctx context.Context, userUUID string, name string, idempotencyKey string, templateGameUUID string, approximateCountry string) (gameauthoring.CreatedGame, error)
}

// draftEditor is game authoring's changes to a game's version being built.
type draftEditor interface {
	ApplyDraftChanges(ctx context.Context, userUUID string, gameUUID string, change versions.DraftChange) (gameauthoring.DraftEdit, error)
	RestoreDraftRevision(ctx context.Context, userUUID string, gameUUID string, revision int64, baseRevision int64, idempotencyKey string, origin string) (gameauthoring.DraftEdit, error)
	UseTemplate(ctx context.Context, userUUID string, gameUUID string, templateGameUUID string, baseRevision int64, idempotencyKey string, origin string) (gameauthoring.DraftEdit, error)
	UploadDraftAsset(ctx context.Context, userUUID string, gameUUID string, key string, content io.Reader, idempotencyKey string, origin string) (gameauthoring.DraftAssetEdit, error)
	RemoveDraftAsset(ctx context.Context, userUUID string, gameUUID string, key string, idempotencyKey string, origin string) (gameauthoring.DraftAssetEdit, error)
	EnsureDraft(ctx context.Context, userUUID string, gameUUID string) (game.EditableVersionOutcome, error)
	StartPreview(ctx context.Context, userUUID string, gameUUID string, revision int64, players int) (gameauthoring.PreviewStart, error)
}

// draftReader is game authoring's reads of a game's version being built.
type draftReader interface {
	ReadDraft(ctx context.Context, userUUID string, gameUUID string, revision int64, withContent bool) (composergameauthoring.DraftRead, error)
	ListDraftRevisions(ctx context.Context, userUUID string, gameUUID string, before int64, limit int) (composergameauthoring.DraftRevisions, error)
	ReadDraftChanges(ctx context.Context, userUUID string, gameUUID string, since int64, upTo int64) (composergameauthoring.DraftChanges, error)
	BrowseTemplates(ctx context.Context) (composergameauthoring.TemplateBrowse, error)
	SearchTemplates(ctx context.Context, query game.DiscoveryQuery) (game.DiscoveryPage, error)
	InspectTemplate(ctx context.Context, templateGameUUID string) (composergameauthoring.TemplateRead, error)
	ReadTemplateFiles(ctx context.Context, templateGameUUID string, paths []string) (composergameauthoring.TemplateFiles, error)
	ReadDraftDiff(ctx context.Context, userUUID string, gameUUID string, from int64, to int64, onlyPath string) (composergameauthoring.DraftDiff, error)
	ReadDraftBuild(ctx context.Context, userUUID string, gameUUID string, revision int64, wait time.Duration) (composergameauthoring.DraftBuildRead, error)
	SimulateDraft(ctx context.Context, userUUID string, gameUUID string, revision int64, scenario runtime.Scenario) (composergameauthoring.DraftSimulation, error)
	SimulateSavedScenarios(ctx context.Context, userUUID string, gameUUID string, revision int64, path string) (composergameauthoring.DraftSavedSimulations, error)
	ReadSimulationState(ctx context.Context, userUUID string, gameUUID string, id string, atMs *int64, of string, path string) (composergameauthoring.DraftSimulationState, error)
}

// Games is what game authoring needs, AILinks included: the links an AI uses
// to read and change one game.
type Games struct {
	Previews previewAttacher
	Creator  gameCreator
	Editor   draftEditor
	Reader   draftReader
	AILinks  apigames.AILinks
	Cards    apigames.Cards
}

// previewAttacher attaches a draft owner's connection to their preview.
type previewAttacher interface {
	AttachPreview(ctx context.Context, previewUUID string, ownerUUID string) (runtime.AttachPreviewResult, error)
}

// mcpPath is where the MCP server is reached, the resource AI tokens are
// for.
const mcpPath = "/mcp"

// MCPResource is the MCP resource identifier for an API reached at base.
func MCPResource(base string) string {
	return strings.TrimRight(base, "/") + mcpPath
}

// secondFactor enrolls and verifies the administrator's TOTP credential.
type secondFactor interface {
	EnrollTotp(ctx context.Context, userUUID string, currentCode string) (identity.TotpEnrollment, error)
	ConfirmTotp(ctx context.Context, userUUID string, code string) (identity.TotpConfirmation, error)
	VerifyTotp(ctx context.Context, userUUID string, code string, purpose identity.SecondFactorPurpose) (identity.TotpVerification, error)
}

// Compliance is what Compliance's endpoints need.
type Compliance struct {
	Declarations declarationRecorder
	Acceptances  acceptanceRecorder
	MarketRules  marketRuleManager
	Texts        textPublisher
	Requirements placeRequirementReader
}

// placeRequirementReader is the public read of what one place asks for.
type placeRequirementReader interface {
	ReadPlaceRequirements(ctx context.Context, country string, subdivision string) (compliance.PlaceRequirements, error)
}

// Discovery is what the public catalog's endpoints need: the composed read
// and the administrator's management of the vocabularies and of the
// featured-template selection.
type Discovery struct {
	Catalog         catalogReader
	TaxonomyReads   taxonomyReader
	TaxonomyChanges taxonomyChanger
	Featured        featuredTemplates
}

// featuredTemplates is the administrator's bounded selection of templates
// Playhoot puts first.
type featuredTemplates interface {
	ReadFeaturedTemplates(ctx context.Context) (game.FeaturedSelection, error)
	ChangeFeaturedTemplates(ctx context.Context, command game.FeaturedCommand) (game.FeaturedResult, error)
}

// taxonomyReader is Game Management's read of the vocabularies; the
// administrative read adds the retired entries and the change history.
type taxonomyReader interface {
	ReadTaxonomy(ctx context.Context, forAdmin bool) (game.Taxonomy, error)
}

// taxonomyChanger is the administrator's change of one entry.
type taxonomyChanger interface {
	ChangeTaxonomy(ctx context.Context, command game.TaxonomyCommand) (game.TaxonomyResult, error)
}

// catalogReader is the composed public catalog.
type catalogReader interface {
	Browse(ctx context.Context, userUUID string) (composerdiscovery.Browse, error)
	Search(ctx context.Context, query game.DiscoveryQuery) (game.DiscoveryPage, error)
	Taxonomy(ctx context.Context) (game.Taxonomy, error)
	Card(ctx context.Context, gameUUID string) (game.PublicCard, error)
	Sitemap(ctx context.Context, page int) (game.SitemapPage, error)
}

// textPublisher is admin's publication of the texts people accept.
type textPublisher interface {
	AdminListTexts(ctx context.Context) ([]compliance.TextCatalogEntry, error)
	AdminPublishText(ctx context.Context, kind compliance.TextKind, language string, content string) (compliance.PublishedText, error)
}

// Me is what the caller's own data needs: the one composed read, the two
// settings only they decide, and the end of their identity.
type Me struct {
	Data      myDataReader
	Modes     modeSetter
	Languages languageSetter
	Deletion  identityDeleter
}

// identityDeleter is Identity's deletion of the caller themself.
type identityDeleter interface {
	DeleteUser(ctx context.Context, userUUID string, origin identity.DeleteOrigin) (identity.DeleteUserOutcome, error)
}

// myDataReader composes who the caller is, what they declared and what they
// are entitled to.
type myDataReader interface {
	ReadMyData(ctx context.Context, userUUID string) (mydata.MyData, error)
}

// modeSetter is Identity's switch between an account's modes.
type modeSetter interface {
	SetMode(ctx context.Context, userUUID string, mode string) (identity.SetModeResult, error)
}

// languageSetter is Identity's store of the language an account reads in.
type languageSetter interface {
	SetLanguage(ctx context.Context, userUUID string, language string) (identity.SetLanguageOutcome, error)
}

// declarationRecorder records residence-and-age declarations.
type declarationRecorder interface {
	RecordDeclaration(ctx context.Context, declaration compliance.Declaration) (compliance.DeclarationResult, error)
}

// acceptanceRecorder serves the texts people accept and records acceptances.
type acceptanceRecorder interface {
	GetAcceptanceText(ctx context.Context, kind compliance.TextKind, language string, userUUID string) (compliance.AcceptanceText, error)
	RecordAcceptance(ctx context.Context, request compliance.AcceptanceRequest) (compliance.AcceptanceOutcome, error)
}

// marketRuleManager is admin's market matrix.
type marketRuleManager interface {
	ReadMarketRules(ctx context.Context, country string) (compliance.MarketRules, error)
	AdminSetMarketRule(ctx context.Context, adminUUID string, rule compliance.MarketRule) (compliance.SetMarketRuleOutcome, error)
}

// Plan is what Plan's endpoints need.
type Plan struct {
	FreeLimits freeLimitManager
}

// freeLimitManager is admin's free-limit configuration.
type freeLimitManager interface {
	ReadFreeLimits(ctx context.Context) (plan.FreeLimitConfigs, error)
	AdminSetFreeLimits(ctx context.Context, adminUUID string, limits plan.Limits, effectiveAt time.Time, reason string) (plan.SetFreeLimitsOutcome, error)
}

// Budget is what Budget's endpoints need: the control panel and the
// step-up cost-control flows.
type Budget struct {
	Status   budgetStatusReader
	Controls costControls
}

// budgetStatusReader is Budget's control panel.
type budgetStatusReader interface {
	Status(ctx context.Context) (budget.Status, error)
}

// costControls are the administrator's step-up budget flows.
type costControls interface {
	SetControls(ctx context.Context, adminUUID string, proof string, change budget.Controls) (budget.SetControlsOutcome, error)
	Cutoff(ctx context.Context, adminUUID string, proof string, reason string) (budget.CutoffOutcome, error)
	Reopen(ctx context.Context, adminUUID string, proof string, categories []budget.Category, reason string) (budget.ReopenOutcome, error)
}

// Queues is admin's access to every domain's dead letter queue.
type Queues struct {
	Reader  deadTaskReader
	Manager deadTaskManager
}

// deadTaskReader lists every domain's dead tasks.
type deadTaskReader interface {
	ListDeadTasks(ctx context.Context) (txqueue.DeadTasks, error)
}

// deadTaskManager retries or cancels a dead task.
type deadTaskManager interface {
	RetryDeadTask(ctx context.Context, taskUUID string) (txqueue.DeadTaskOutcome, error)
	CancelDeadTask(ctx context.Context, taskUUID string) (txqueue.DeadTaskOutcome, error)
}

// AI is what AI applications' OAuth access and the MCP server need:
// Identity's authorization server, which also verifies their tokens.
type AI struct {
	Server aiAuthorizationServer
}

// aiAuthorizationServer is Identity's OAuth server for AI applications.
type aiAuthorizationServer interface {
	RegisterClient(ctx context.Context, metadata identity.AIClientMetadata) (identity.RegisteredAIClient, error)
	StartAuthorization(ctx context.Context, params identity.AIAuthorizationParams) (identity.AIAuthorizationStart, error)
	ReadAuthorization(ctx context.Context, requestID string) (identity.PendingAIAuthorization, error)
	DecideAuthorization(ctx context.Context, userUUID string, requestID string, approve bool) (string, error)
	ExchangeToken(ctx context.Context, params identity.AITokenParams) (identity.AITokens, error)
	Revoke(ctx context.Context, token string, clientID string) error
	ListConnections(ctx context.Context, userUUID string) ([]identity.AIConnection, error)
	RevokeConnection(ctx context.Context, userUUID string, connectionID string) (bool, error)
	VerifyAccessToken(ctx context.Context, token string) (identity.AIAccess, bool, error)
}

// Moderation is what the administrative review queue and the measures on a
// game need.
type Moderation struct {
	Queue   moderationQueueReader
	Decider moderationDecider
	Games   moderationGameAdmin
}

// moderationQueueReader is the composed read of the review queue.
type moderationQueueReader interface {
	ReadQueue(ctx context.Context, decided bool, before int64, limit int) (composerreviewqueue.Page, error)
}

// moderationDecider decides one review and blocks or unblocks a game.
type moderationDecider interface {
	ReviewPublication(ctx context.Context, adminUUID string, reviewUUID string, approve bool, note string) (gamepublication.ReviewResult, error)
	BlockGame(ctx context.Context, request gamepublication.BlockRequest) (gamepublication.BlockResult, error)
}

// moderationGameAdmin finds any game, private and deleted ones included.
type moderationGameAdmin interface {
	SearchGamesForAdmin(ctx context.Context, text string, ownerUUID string) ([]game.AdminGame, error)
}
