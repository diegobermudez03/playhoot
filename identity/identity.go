// Package identity is Identity's public contract. It imports only the standard
// library and grows as Identity's capabilities are accepted.
package identity

import (
	"errors"
	"time"
)

// QueueDomain names Identity's queue: its table is identity_queue_tasks.
const QueueDomain = "identity"

// Operation names a coarse operation Identity decides whether a caller may
// perform at all. Object-level permissions (for example, whether a caller
// created a specific Session) are not decided by Identity.
type Operation string

const (
	// OperationCreateSession is creating a new Session. It requires a real
	// account, not a guest-only identity.
	OperationCreateSession Operation = "CREATE_SESSION"

	// OperationJoinSessionAsAdmin is opening an admin connection to a live
	// Session. It requires a real account, not a guest-only identity.
	OperationJoinSessionAsAdmin Operation = "JOIN_SESSION_AS_ADMIN"

	// OperationJoinSessionAsPlayer is opening a player connection to a live
	// Session. Guests may perform it.
	OperationJoinSessionAsPlayer Operation = "JOIN_SESSION_AS_PLAYER"

	// OperationReportClientTelemetry is sending the client's operational
	// telemetry (load times, reconnections, classified errors). Guests may
	// perform it.
	OperationReportClientTelemetry Operation = "REPORT_CLIENT_TELEMETRY"

	// OperationViewOwnIdentity is reading who the caller's credential stands
	// for. Guests may perform it.
	OperationViewOwnIdentity Operation = "VIEW_OWN_IDENTITY"

	// OperationSetOwnDisplayName is choosing the name other people see for
	// the caller. An account has none until its person chooses one.
	OperationSetOwnDisplayName Operation = "SET_OWN_DISPLAY_NAME"

	// OperationCreateGame is creating a new game to author. It requires a
	// real account.
	OperationCreateGame Operation = "CREATE_GAME"

	// OperationEditGame is reading and changing a game's version being
	// built. It requires a real account; whether the caller may edit that
	// game is Game Management's decision.
	OperationEditGame Operation = "EDIT_GAME"

	// OperationManageGameVersions is finishing the version of one's own game
	// being built, reading its version history and choosing which version
	// new Sessions use. It requires a real account.
	OperationManageGameVersions Operation = "MANAGE_GAME_VERSIONS"

	// OperationPublishGame is asking for one's own game to be published in
	// Discovery, withdrawing it, offering it again or deleting it. It
	// requires a real account.
	OperationPublishGame Operation = "PUBLISH_GAME"

	// OperationManageOwnTemplate is letting others reuse one's own game as
	// a template, or stopping new copies. It requires a real account.
	OperationManageOwnTemplate Operation = "MANAGE_OWN_TEMPLATE"

	// OperationManageFeaturedTemplates is reading and changing the bounded
	// selection of templates Playhoot puts first.
	OperationManageFeaturedTemplates Operation = "MANAGE_FEATURED_TEMPLATES"

	// OperationReviewPublications is reading the publication review queue
	// and deciding the submitted combinations.
	OperationReviewPublications Operation = "REVIEW_PUBLICATIONS"

	// OperationManageGameBlocks is finding any game and applying or lifting
	// its administrative block.
	OperationManageGameBlocks Operation = "MANAGE_GAME_BLOCKS"

	// OperationManageTaxonomy is reading and changing the categories and
	// tags games are classified with.
	OperationManageTaxonomy Operation = "MANAGE_TAXONOMY"

	// OperationBrowseDiscovery is reading the public catalog: its sections,
	// the search, the vocabularies and one game's public card. It asks for
	// no identity at all, and a signed caller is recognized so their
	// recently played games can be shown.
	OperationBrowseDiscovery Operation = "BROWSE_DISCOVERY"

	// OperationReadPlaceRequirements is reading what one place asks for one
	// function. It is about the rules only, so it asks for no identity.
	OperationReadPlaceRequirements Operation = "READ_PLACE_REQUIREMENTS"

	// OperationConnectAI is approving an AI application's access to the
	// caller's games and managing the AI connections they approved. It
	// requires a real account.
	OperationConnectAI Operation = "CONNECT_AI"

	// OperationManageQueues is reading every domain's dead letter queue and
	// retrying or cancelling dead tasks. It requires the administrator.
	OperationManageQueues Operation = "MANAGE_QUEUES"

	// OperationUseSecondFactor is enrolling and verifying the caller's second
	// factor. It requires a real account; only the administrator gets past it.
	OperationUseSecondFactor Operation = "USE_SECOND_FACTOR"

	// OperationDeclareResidenceAndAge is declaring the caller's country,
	// state or province and having reached the age it requires. It requires
	// a real account.
	OperationDeclareResidenceAndAge Operation = "DECLARE_RESIDENCE_AND_AGE"

	// OperationAcceptTexts is reading the texts people accept and recording
	// the caller's acceptances and marketing withdrawal. Guests may perform it.
	OperationAcceptTexts Operation = "ACCEPT_TEXTS"

	// OperationManageMarkets is reading and changing the market matrix. It
	// requires the administrator.
	OperationManageMarkets Operation = "MANAGE_MARKETS"

	// OperationManagePlans is reading and changing the free limits. It
	// requires the administrator.
	OperationManagePlans Operation = "MANAGE_PLANS"

	// OperationManageBudget is reading the budget panel and, with a fresh
	// step-up proof, changing caps and rates, cutting off or reopening. It
	// requires the administrator.
	OperationManageBudget Operation = "MANAGE_BUDGET"

	// OperationReadNotifications is listing the caller's notifications and
	// marking them read. Guests may perform it.
	OperationReadNotifications Operation = "READ_NOTIFICATIONS"

	// OperationSetNotificationPreferences is reading and changing the
	// caller's optional email choices. It requires a real account.
	OperationSetNotificationPreferences Operation = "SET_NOTIFICATION_PREFERENCES"

	// OperationManageEmail is reading the outbound email panel and changing
	// its mode. It requires the administrator.
	OperationManageEmail Operation = "MANAGE_EMAIL"

	// OperationManageSignInMethods is listing the ways into the caller's own
	// account and adding or removing them. It requires a real account: a
	// guest has no account to keep reachable.
	OperationManageSignInMethods Operation = "MANAGE_SIGN_IN_METHODS"

	// OperationSetOwnMode is switching the caller's account between normal
	// and teacher mode. It requires a real account: a guest is always normal.
	OperationSetOwnMode Operation = "SET_OWN_MODE"

	// OperationSetInterfaceLanguage is choosing the language the interface
	// and the emails use. It requires a real account; a guest's preference
	// stays in their browser.
	OperationSetInterfaceLanguage Operation = "SET_INTERFACE_LANGUAGE"

	// OperationManageTexts is reading every acceptance text and publishing
	// new versions of them. It requires the administrator.
	OperationManageTexts Operation = "MANAGE_TEXTS"

	// OperationDeleteOwnIdentity is ending the caller's own identity. A
	// guest may perform it: it deletes nobody else.
	OperationDeleteOwnIdentity Operation = "DELETE_OWN_IDENTITY"
)

// Level is how strongly a caller is authenticated, on the ordered scale
// anonymous < guest < account < admin.
type Level string

const (
	// LevelAnonymous is a caller presenting no valid identity.
	LevelAnonymous Level = "anonymous"

	// LevelGuest is a User whose only proof is a credential the client keeps.
	LevelGuest Level = "guest"

	// LevelAccount is a User with a registered account.
	LevelAccount Level = "account"

	// LevelAdmin is the administrator in admin mode, after a second factor.
	LevelAdmin Level = "admin"
)

// OperationLevel is the minimum Level an Operation requires. It states
// authentication only: role capabilities and each domain's object-level
// permissions are decided elsewhere.
type OperationLevel struct {
	Operation     Operation
	RequiredLevel Level
}

// Mode is which face of the same account a person is using.
type Mode string

const (
	// ModeNormal is playing, creating and everything an account does by
	// default. It is what an empty mode means.
	ModeNormal Mode = "normal"

	// ModeTeacher is the teaching face of the same account: classes,
	// students and their results.
	ModeTeacher Mode = "teacher"
)

// Modes are the modes an account switches between, in no particular order.
var Modes = []Mode{ModeNormal, ModeTeacher}

// ValidMode reports whether value names a mode.
func ValidMode(value string) bool {
	for _, mode := range Modes {
		if string(mode) == value {
			return true
		}
	}
	return false
}

// NormalizeMode returns mode, or ModeNormal when it is empty: a guest and an
// account that never switched are both normal.
func NormalizeMode(mode Mode) Mode {
	if mode == "" {
		return ModeNormal
	}
	return mode
}

// User is who a credential stands for, as Identity resolves it.
type User struct {
	UUID string

	// DisplayName is how other people see the User; Identity decides it.
	DisplayName string

	// Level is how strongly the User is authenticated: LevelGuest,
	// LevelAccount, or LevelAdmin in an admin-mode token.
	Level Level

	// Mode is the face of the account the credential was issued for. It is
	// state, never an entitlement: what a mode may do is verified when it
	// is done, never read from here.
	Mode Mode
}

// AccessDecision is Identity's answer to whether a caller may perform an
// Operation.
type AccessDecision string

const (
	// AccessAllowed means the token is valid and its User may perform the
	// Operation.
	AccessAllowed AccessDecision = "allowed"

	// AccessUnauthenticated means the token is missing, malformed, expired
	// or otherwise not a valid proof of identity.
	AccessUnauthenticated AccessDecision = "unauthenticated"

	// AccessForbidden means the token is valid but its User may not perform
	// the Operation.
	AccessForbidden AccessDecision = "forbidden"
)

// Credentials are what a client authenticates with: a short access token sent
// with every request, and the refresh token it renews the access token with.
type Credentials struct {
	User User

	AccessToken     string
	AccessIssuedAt  time.Time
	AccessExpiresAt time.Time

	// RefreshToken stays the same across renewals until it is rotated.
	RefreshToken string
}

// CreateGuestOutcome is the decision a CreateGuest call reached.
type CreateGuestOutcome string

const (
	// GuestCreated means a guest User exists for the request. A retry with
	// the same idempotency key and name soon after gets the same User.
	GuestCreated CreateGuestOutcome = "created"

	// GuestInvalidDisplayName means the display name breaks Identity's rules.
	GuestInvalidDisplayName CreateGuestOutcome = "invalid_display_name"

	// GuestIdempotencyKeySpent means the idempotency key created a guest too
	// long ago, or that guest's session ended: it creates nothing new.
	GuestIdempotencyKeySpent CreateGuestOutcome = "idempotency_key_spent"
)

// CreateGuestResult is what a CreateGuest call decided. Credentials are set
// only when Outcome is GuestCreated.
type CreateGuestResult struct {
	Outcome     CreateGuestOutcome
	Credentials Credentials
}

// RefreshOutcome is the decision a refresh reached.
type RefreshOutcome string

const (
	// RefreshRenewed means the refresh token was accepted and new credentials
	// were issued.
	RefreshRenewed RefreshOutcome = "renewed"

	// RefreshInvalid means the refresh token is unknown, expired, or no longer
	// active: the client must authenticate again.
	RefreshInvalid RefreshOutcome = "invalid"
)

// RefreshResult is what a refresh decided. Credentials are set only when
// Outcome is RefreshRenewed.
type RefreshResult struct {
	Outcome     RefreshOutcome
	Credentials Credentials
}

// Language is an interface language Playhoot speaks.
type Language string

const (
	LanguageSpanish    Language = "es"
	LanguageEnglish    Language = "en"
	LanguagePortuguese Language = "pt"
)

// Languages are the interface languages, in no particular order.
var Languages = []Language{LanguageSpanish, LanguageEnglish, LanguagePortuguese}

// ValidLanguage reports whether value names an interface language.
func ValidLanguage(value string) bool {
	for _, language := range Languages {
		if string(language) == value {
			return true
		}
	}
	return false
}

// Provider names an external identity provider an account signs in with.
type Provider string

const (
	// ProviderGoogle is Google, through OpenID Connect.
	ProviderGoogle Provider = "google"

	// ProviderLocal is a fictitious provider for local development and tests,
	// never enabled in production.
	ProviderLocal Provider = "local"

	// ProviderEmail is the address itself, proven by a one-time code sent to
	// it. It is a way in, not an external provider: nothing is redirected.
	ProviderEmail Provider = "email"
)

// StartLoginOutcome is the decision a StartLogin call reached.
type StartLoginOutcome string

const (
	// LoginStarted means the client may send the person to AuthorizationURL.
	LoginStarted StartLoginOutcome = "started"

	// LoginProviderUnavailable means the provider is unknown or not enabled.
	LoginProviderUnavailable StartLoginOutcome = "provider_unavailable"

	// LoginInvalidCodeChallenge means the code challenge is not an S256 hash.
	LoginInvalidCodeChallenge StartLoginOutcome = "invalid_code_challenge"
)

// StartLoginResult is what a StartLogin call decided. AuthorizationURL is set
// only when Outcome is LoginStarted.
type StartLoginResult struct {
	Outcome          StartLoginOutcome
	AuthorizationURL string
}

// LoginCallbackOutcome is how the provider's answer to a login ended.
type LoginCallbackOutcome string

const (
	// LoginCodeIssued means the person proved their identity: LoginCode
	// completes the login once, with the client's verifier, shortly after.
	LoginCodeIssued LoginCallbackOutcome = "code_issued"

	// LoginCancelled means the person declined at the provider.
	LoginCancelled LoginCallbackOutcome = "cancelled"

	// LoginFailed means the attempt is unknown, expired or already answered,
	// or the provider's answer was not valid.
	LoginFailed LoginCallbackOutcome = "failed"

	// LoginUnavailable means the provider could not be reached.
	LoginUnavailable LoginCallbackOutcome = "unavailable"
)

// LoginCallbackResult is what the provider's answer led to. LoginCode is set
// only when Outcome is LoginCodeIssued.
type LoginCallbackResult struct {
	Outcome   LoginCallbackOutcome
	LoginCode string
}

// CompleteLoginOutcome is the decision a CompleteLogin call reached.
type CompleteLoginOutcome string

const (
	// LoginCompleted means the account is signed in with new credentials.
	LoginCompleted CompleteLoginOutcome = "completed"

	// LoginCodeInvalid means the code is unknown, used, expired, or does not
	// match the verifier: the login must start again.
	LoginCodeInvalid CompleteLoginOutcome = "login_code_invalid"
)

// CompleteLoginResult is what a CompleteLogin call decided. Credentials are
// set only when Outcome is LoginCompleted.
type CompleteLoginResult struct {
	Outcome     CompleteLoginOutcome
	Credentials Credentials
}

// StartEmailLoginOutcome is the decision a StartEmailLogin call reached.
type StartEmailLoginOutcome string

const (
	// EmailLoginAcknowledged means the request was taken. It says nothing
	// about whether a code was sent, so nothing reveals whether an address
	// has an account or how often it has been asked for.
	EmailLoginAcknowledged StartEmailLoginOutcome = "acknowledged"

	// EmailLoginInvalidAddress means the value is not an email address at
	// all; no attempt exists and nothing was sent.
	EmailLoginInvalidAddress StartEmailLoginOutcome = "invalid_address"
)

// StartEmailLoginResult is what starting a one-time email code decided.
type StartEmailLoginResult struct {
	Outcome StartEmailLoginOutcome
}

// CompleteEmailLoginOutcome is the decision a CompleteEmailLogin call
// reached.
type CompleteEmailLoginOutcome string

const (
	// EmailLoginCompleted means the person is signed in with new
	// credentials; the account was registered now if it did not exist.
	EmailLoginCompleted CompleteEmailLoginOutcome = "completed"

	// EmailLoginInvalidCode means the code is wrong: the live attempt stands
	// until its wrong codes exhaust it.
	EmailLoginInvalidCode CompleteEmailLoginOutcome = "invalid_code"

	// EmailLoginAttemptGone means there is no live attempt for the address:
	// it expired, was superseded by a newer code, was exhausted by wrong
	// codes, or never existed. A new code must be asked for.
	EmailLoginAttemptGone CompleteEmailLoginOutcome = "attempt_gone"
)

// CompleteEmailLoginResult is what completing a one-time email code
// decided. Credentials are set only when Outcome is EmailLoginCompleted.
type CompleteEmailLoginResult struct {
	Outcome     CompleteEmailLoginOutcome
	Credentials Credentials
}

// SignInMethod is one way into an account, as its owner sees it. MethodID
// names it in that account only. Address is the address the method signs in
// with or last observed; Name is what the provider said about the person.
type SignInMethod struct {
	MethodID string
	Issuer   Provider
	Address  string
	Name     string
	AddedAt  time.Time
}

// LinkMethodOutcome is the decision completing a method link reached.
type LinkMethodOutcome string

const (
	// MethodLinked means the account now has this way in; re-linking one it
	// already had is this outcome too.
	MethodLinked LinkMethodOutcome = "linked"

	// MethodInUse means the method belongs to another account. Accounts are
	// never merged: the person signs in with it instead.
	MethodInUse LinkMethodOutcome = "method_in_use"

	// MethodInvalidCode means the code or the verifier does not match.
	MethodInvalidCode LinkMethodOutcome = "invalid_code"

	// MethodAttemptGone means the link attempt expired, was superseded or
	// was exhausted; it must start again.
	MethodAttemptGone LinkMethodOutcome = "attempt_gone"
)

// LinkMethodResult is what completing a method link decided.
type LinkMethodResult struct {
	Outcome LinkMethodOutcome
}

// RemoveMethodOutcome is the decision a RemoveMethod call reached.
type RemoveMethodOutcome string

const (
	// MethodRemoved means the method is no longer a way into the account.
	MethodRemoved RemoveMethodOutcome = "removed"

	// MethodUnknown means the caller has no live method with that
	// identifier.
	MethodUnknown RemoveMethodOutcome = "unknown"

	// MethodLastOne means it is the only method left: removing it would
	// leave the account unreachable.
	MethodLastOne RemoveMethodOutcome = "last_method"
)

// SetDisplayNameOutcome is the decision a SetDisplayName call reached.
type SetDisplayNameOutcome string

const (
	// DisplayNameSet means the User is now named as asked.
	DisplayNameSet SetDisplayNameOutcome = "set"

	// DisplayNameInvalid means the name breaks Identity's rules.
	DisplayNameInvalid SetDisplayNameOutcome = "invalid_display_name"

	// DisplayNameLimitReached means the User changed their name as often as
	// the rolling window allows; NextChangeAt says when the next one is
	// possible.
	DisplayNameLimitReached SetDisplayNameOutcome = "change_limit_reached"
)

// SetDisplayNameResult is what a SetDisplayName call decided. User is set
// only when Outcome is DisplayNameSet, NextChangeAt only when it is
// DisplayNameLimitReached.
type SetDisplayNameResult struct {
	Outcome      SetDisplayNameOutcome
	User         User
	NextChangeAt time.Time
}

// SetModeOutcome is the decision a SetMode call reached.
type SetModeOutcome string

const (
	// ModeSet means the account is now in the mode asked for; asking for
	// the mode it already had is this outcome too.
	ModeSet SetModeOutcome = "set"

	// ModeInvalid means the value names no mode.
	ModeInvalid SetModeOutcome = "invalid_mode"

	// ModeNotAccount means the caller is a guest: guests are always normal.
	ModeNotAccount SetModeOutcome = "not_account"
)

// SetModeResult is what a SetMode call decided. Credentials hold a fresh
// access token carrying the new mode, with no refresh token: the client
// keeps the one it has. They are set only when Outcome is ModeSet.
type SetModeResult struct {
	Outcome     SetModeOutcome
	Credentials Credentials
}

// SetLanguageOutcome is the decision a SetLanguage call reached.
type SetLanguageOutcome string

const (
	// LanguageSet means the account's interface language is the one asked
	// for.
	LanguageSet SetLanguageOutcome = "set"

	// LanguageInvalid means the value names no interface language.
	LanguageInvalid SetLanguageOutcome = "invalid_language"

	// LanguageNotAccount means the caller is a guest: their preference
	// stays in their browser.
	LanguageNotAccount SetLanguageOutcome = "not_account"
)

// Profile is who the caller is, as their own profile shows them. Language is
// empty while no account chose one. Methods are empty for a guest.
type Profile struct {
	UUID        string
	DisplayName string
	Level       Level
	Mode        Mode
	Language    string
	Methods     []SignInMethod

	// Deleted marks a User whose identity was deleted: nothing names them
	// any more, and readers show the neutral deleted reference.
	Deleted bool
}

// DeleteOrigin says what caused a deletion.
type DeleteOrigin string

const (
	// DeleteRequested is the person asking to be deleted.
	DeleteRequested DeleteOrigin = "requested"

	// DeleteExpiry is a guest reaching the inactivity term disclosed when
	// they were created.
	DeleteExpiry DeleteOrigin = "expiry"
)

// DeleteUserOutcome is the decision a DeleteUser call reached.
type DeleteUserOutcome string

const (
	// UserDeleted means access ended and the cross-domain cleanup is
	// queued.
	UserDeleted DeleteUserOutcome = "deleted"

	// UserAlreadyDeleted means the User was already deleted: nothing
	// changed, which is what deleting twice must do.
	UserAlreadyDeleted DeleteUserOutcome = "already_deleted"
)

// ErrUserNotFound is returned when a User an operation names does not exist.
var ErrUserNotFound = errors.New("user not found")

// ErrIdempotencyConflict is returned when an idempotency key is reused for a
// request that differs from the one it was first used with.
var ErrIdempotencyConflict = errors.New("idempotency key reused with a conflicting request")

// ErrTooManyResourceGrants means the User already holds as many live
// single-use grants as allowed; one expiring or being used frees a place.
var ErrTooManyResourceGrants = errors.New("too many live resource grants")

// CreatedResourceGrant is a new single-use grant. Token is shown only here:
// Identity keeps its hash.
type CreatedResourceGrant struct {
	GrantUUID string
	Token     string
	ExpiresAt time.Time
}

// ClaimResourceGrantOutcome is what claiming a grant token turned out to be.
type ClaimResourceGrantOutcome string

const (
	// ResourceGrantClaimed means the grant was live and is now used: its
	// holder may do what Scope says, once, for UserUUID on the resource.
	ResourceGrantClaimed ClaimResourceGrantOutcome = "claimed"

	// ResourceGrantUnknown means no grant has this token.
	ResourceGrantUnknown ClaimResourceGrantOutcome = "unknown"

	// ResourceGrantExpired means the grant outlived its lifetime unused.
	ResourceGrantExpired ClaimResourceGrantOutcome = "expired"

	// ResourceGrantUsed means the grant was already used.
	ResourceGrantUsed ClaimResourceGrantOutcome = "used"
)

// ClaimedResourceGrant is a grant token claimed. Every field but Outcome is
// set only when Outcome is ResourceGrantClaimed. Identity never knows what
// the resource or the scope mean.
type ClaimedResourceGrant struct {
	Outcome    ClaimResourceGrantOutcome
	GrantUUID  string
	UserUUID   string
	Kind       string
	ResourceID string
	Scope      string
}

// ResolveResourceLinkOutcome is what a resource link token turned out to be.
type ResolveResourceLinkOutcome string

const (
	// ResourceLinkValid means the token is a live link: its holder may act
	// for UserUUID on the one resource it names.
	ResourceLinkValid ResolveResourceLinkOutcome = "valid"

	// ResourceLinkUnknown means no link has this token.
	ResourceLinkUnknown ResolveResourceLinkOutcome = "unknown"

	// ResourceLinkExpired means the link outlived its lifetime.
	ResourceLinkExpired ResolveResourceLinkOutcome = "expired"

	// ResourceLinkRevoked means the link was revoked or replaced by a newer
	// one for the same resource.
	ResourceLinkRevoked ResolveResourceLinkOutcome = "revoked"
)

// CreatedResourceLink is a new secret link to one resource. Token is shown
// only here: Identity keeps its hash.
type CreatedResourceLink struct {
	Token     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ResourceLinkStatus is whether a User has a live link to a resource.
// CreatedAt and ExpiresAt are set only when Active.
type ResourceLinkStatus struct {
	Active    bool
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ResolvedResourceLink is who a link token acts for and on what. UserUUID,
// Kind, ResourceID and ExpiresAt are set only when Outcome is
// ResourceLinkValid. Identity never knows what the resource is.
type ResolvedResourceLink struct {
	Outcome    ResolveResourceLinkOutcome
	UserUUID   string
	Kind       string
	ResourceID string
	ExpiresAt  time.Time
}

// AIScopeGames is the one scope an AI application is granted: reading,
// creating and changing its User's games, never publishing them.
const AIScopeGames = "games"

// AIAuthError is an OAuth error an AI authorization operation answers, with
// its RFC 6749 code (invalid_request, invalid_client, invalid_grant,
// unauthorized_client, unsupported_grant_type, invalid_scope,
// invalid_target, invalid_redirect_uri, invalid_client_metadata,
// access_denied) and a description for the application's developer.
type AIAuthError struct {
	Code        string
	Description string
}

func (e *AIAuthError) Error() string {
	return e.Code + ": " + e.Description
}

// AIClientMetadata is what an AI application registers itself with (RFC
// 7591). Only public clients exist: they authenticate with PKCE, never a
// secret.
type AIClientMetadata struct {
	ClientName              string
	ClientURI               string
	RedirectURIs            []string
	GrantTypes              []string
	ResponseTypes           []string
	TokenEndpointAuthMethod string
	Scope                   string
}

// RegisteredAIClient is an AI application Identity knows, as registered.
type RegisteredAIClient struct {
	ClientID                string
	ClientIDIssuedAt        time.Time
	ClientName              string
	ClientURI               string
	RedirectURIs            []string
	GrantTypes              []string
	ResponseTypes           []string
	TokenEndpointAuthMethod string
	Scope                   string
}

// AIAuthorizationParams are an authorization request's parameters, as the
// application's browser sent them.
type AIAuthorizationParams struct {
	ResponseType        string
	ClientID            string
	RedirectURI         string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
	Scope               string
	Resource            string
}

// AIAuthorizationStartOutcome is what an authorization request turned out
// to be.
type AIAuthorizationStartOutcome string

const (
	// AIAuthorizationStarted means the request waits for its User's decision
	// under RequestID.
	AIAuthorizationStarted AIAuthorizationStartOutcome = "started"
	// AIAuthorizationRedirectError means the request is refused and the
	// browser goes back to the application's RedirectURL with the error.
	AIAuthorizationRedirectError AIAuthorizationStartOutcome = "redirect_error"
	// AIAuthorizationUntrusted means the client or its redirect URI are not
	// trusted: the error is shown, the browser is never redirected.
	AIAuthorizationUntrusted AIAuthorizationStartOutcome = "untrusted"
)

// AIAuthorizationStart is the answer to an authorization request.
type AIAuthorizationStart struct {
	Outcome     AIAuthorizationStartOutcome
	RequestID   string
	RedirectURL string
	Error       *AIAuthError
}

// PendingAIAuthorization is what a User is asked to approve.
type PendingAIAuthorization struct {
	ClientName   string
	ClientURI    string
	RedirectHost string
	Scopes       []string
	ExpiresAt    time.Time
}

// ErrAIAuthorizationNotFound is an authorization request that does not
// exist, expired or was already decided.
var ErrAIAuthorizationNotFound = errors.New("AI authorization request not found")

// AITokenParams are a token request's parameters (RFC 6749 §4.1.3, §6).
type AITokenParams struct {
	GrantType    string
	ClientID     string
	Code         string
	RedirectURI  string
	CodeVerifier string
	RefreshToken string
	Resource     string
}

// AITokens are what a token request is granted.
type AITokens struct {
	AccessToken  string
	ExpiresIn    int64
	RefreshToken string
	Scope        string
}

// AIAccess is whom an AI access token acts for, valid until ExpiresAt.
type AIAccess struct {
	UserUUID     string
	ConnectionID string
	Scopes       []string
	ExpiresAt    time.Time
}

// AIConnection is an AI application a User approved, until revoked.
// LastUsedAt is the last time it was granted tokens.
type AIConnection struct {
	ConnectionID string
	ClientName   string
	CreatedAt    time.Time
	LastUsedAt   time.Time
}

// SecondFactorOutcome is what a second-factor operation decided.
type SecondFactorOutcome string

const (
	// SecondFactorAccepted means the operation succeeded.
	SecondFactorAccepted SecondFactorOutcome = "accepted"

	// SecondFactorNotAdmin means the caller holds no administrator grant.
	SecondFactorNotAdmin SecondFactorOutcome = "not_admin"

	// SecondFactorNotEnrolled means the caller has no confirmed credential.
	SecondFactorNotEnrolled SecondFactorOutcome = "not_enrolled"

	// SecondFactorNoPendingEnrollment means there is no recent unconfirmed
	// enrollment to confirm: it must start again.
	SecondFactorNoPendingEnrollment SecondFactorOutcome = "no_pending_enrollment"

	// SecondFactorCurrentCodeRequired means replacing a confirmed credential
	// needs a valid code from it.
	SecondFactorCurrentCodeRequired SecondFactorOutcome = "current_code_required"

	// SecondFactorInvalidCode means the code is wrong or was already used.
	SecondFactorInvalidCode SecondFactorOutcome = "invalid_code"

	// SecondFactorLocked means too many recent wrong codes: no code is
	// evaluated until LockedUntil.
	SecondFactorLocked SecondFactorOutcome = "locked"
)

// SecondFactorPurpose is what a verified code is exchanged for.
type SecondFactorPurpose string

const (
	// PurposeAdminToken exchanges the code for an admin-mode access token.
	PurposeAdminToken SecondFactorPurpose = "admin_token"

	// PurposeStepUp exchanges the code for a single-use step-up proof one
	// sensitive action consumes.
	PurposeStepUp SecondFactorPurpose = "step_up"
)

// TotpEnrollment is a started enrollment. Secret and URI are shown only
// here and only when Outcome is SecondFactorAccepted.
type TotpEnrollment struct {
	Outcome     SecondFactorOutcome
	Secret      string
	URI         string
	ExpiresAt   time.Time
	LockedUntil time.Time
}

// TotpConfirmation is what confirming an enrollment decided.
type TotpConfirmation struct {
	Outcome     SecondFactorOutcome
	LockedUntil time.Time
}

// TotpVerification is what verifying a code decided. When accepted,
// Credentials holds the admin-mode token (no refresh token) for
// PurposeAdminToken, or StepUpProof and its expiry for PurposeStepUp.
type TotpVerification struct {
	Outcome      SecondFactorOutcome
	LockedUntil  time.Time
	Credentials  Credentials
	StepUpProof  string
	StepUpExpiry time.Time
}

// StepUpOutcome is what consuming a step-up proof turned out to be.
type StepUpOutcome string

const (
	// StepUpConsumed means the proof was live and is now spent on the action.
	StepUpConsumed StepUpOutcome = "consumed"

	// StepUpUnknown means no proof of this User has this value.
	StepUpUnknown StepUpOutcome = "unknown"

	// StepUpExpired means the proof outlived its lifetime unused.
	StepUpExpired StepUpOutcome = "expired"

	// StepUpUsed means the proof was already spent.
	StepUpUsed StepUpOutcome = "used"
)

// AdminGrantOutcome is what seeding the administrator grant did.
type AdminGrantOutcome string

const (
	// AdminGrantCreated means the account now holds the grant.
	AdminGrantCreated AdminGrantOutcome = "created"

	// AdminGrantKept means the account already held it.
	AdminGrantKept AdminGrantOutcome = "kept"

	// AdminGrantNotAccount means the User does not exist or is a guest.
	AdminGrantNotAccount AdminGrantOutcome = "not_account"
)

// Contact is how a recipient is reached outside Playhoot. Found is false
// for an unknown recipient; a guest has no Email. Email is the address last
// observed from a sign-in method, or the address a one-time code was asked
// for. Language is the interface language the account chose, or the one a
// one-time code was asked in, empty while Identity keeps none.
type Contact struct {
	Found    bool
	Account  bool
	Email    string
	Language string
}
