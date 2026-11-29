package game

import "time"

// A publication is a frozen combination of version, public card and assets.
// Approving one approves nothing later: a newer version or an edited card
// reaches Discovery only through a new request.

// PublicationStatus is where a submitted combination stands.
type PublicationStatus string

const (
	// PublicationSubmitted means it is waiting for a review decision.
	PublicationSubmitted PublicationStatus = "SUBMITTED"
	// PublicationApproved means Discovery may show exactly this combination.
	PublicationApproved PublicationStatus = "APPROVED"
	// PublicationDenied means it was refused, with a note for the creator.
	PublicationDenied PublicationStatus = "DENIED"
	// PublicationCancelled means there was nothing left to decide: the game
	// was deleted, withdrawn or blocked meanwhile.
	PublicationCancelled PublicationStatus = "CANCELLED"
	// PublicationSuperseded means the owner submitted a newer combination.
	PublicationSuperseded PublicationStatus = "SUPERSEDED"
)

// VersionFacts are what the version being offered can do, copied into the
// snapshot at submission so the public card and Discovery read one table.
type VersionFacts struct {
	Languages       []string
	MinPlayers      int
	MaxPlayers      int
	Devices         string
	GradesSupported bool
}

// PublicationRequest is one request to show a combination in Discovery.
// PrivateContentDeclared is the mandatory declaration: a game whose creator
// says it carries private content cannot be made public.
type PublicationRequest struct {
	OwnerUUID              string
	GameUUID               string
	VersionUUID            string
	PrivateContentDeclared bool
	Academic               bool
	IdempotencyKey         string
	Facts                  VersionFacts
}

// RequestOutcome is what RequestPublication decided.
type RequestOutcome string

const (
	// PublicationRequested means the combination is frozen and waiting.
	PublicationRequested RequestOutcome = "requested"
	// PublicationRequestRepeated means the same key already froze it, so
	// nothing was recorded.
	PublicationRequestRepeated RequestOutcome = "repeated"
	// PublicationRequestNotFound means the caller owns no game with that
	// uuid.
	PublicationRequestNotFound RequestOutcome = "not_found"
	// PublicationPrivateContent means the creator declared private content,
	// which keeps the game playable privately but never public.
	PublicationPrivateContent RequestOutcome = "private_content"
	// PublicationCategoryRequired means the card has no category yet.
	PublicationCategoryRequired RequestOutcome = "category_required"
	// PublicationBlocked means the game is under an administrative block.
	PublicationBlocked RequestOutcome = "blocked"
)

// RequestedPublication is what requesting a publication decided.
type RequestedPublication struct {
	Outcome RequestOutcome
	// UUID identifies the combination the review decides on.
	UUID string
	// OwnerUUID is the creator the outcome is told to.
	OwnerUUID string
	// SupersededUUID is the previous request this one replaced; empty when
	// there was none.
	SupersededUUID string
}

// DecisionOutcome is what ApplyReviewDecision decided.
type DecisionOutcome string

const (
	// DecisionApplied means the combination now holds the decision and what
	// Discovery offers has been recomputed.
	DecisionApplied DecisionOutcome = "applied"
	// DecisionRepeated means the same decision was already on it.
	DecisionRepeated DecisionOutcome = "repeated"
	// DecisionMoot means the game was deleted or blocked meanwhile: the
	// combination lands cancelled and approving never resurrects it.
	DecisionMoot DecisionOutcome = "moot"
	// DecisionNotFound means no combination has that uuid.
	DecisionNotFound DecisionOutcome = "not_found"
)

// AppliedDecision is what landing a review decision decided.
type AppliedDecision struct {
	Outcome DecisionOutcome
	// Offered says whether Discovery shows this combination afterwards.
	Offered  bool
	GameUUID string
}

// OfferingOutcome is what SetOffering decided.
type OfferingOutcome string

const (
	// OfferingChanged means the game was withdrawn from Discovery, or
	// offered there again.
	OfferingChanged OfferingOutcome = "changed"
	// OfferingUnchanged means it was already in that state.
	OfferingUnchanged OfferingOutcome = "unchanged"
	// OfferingNotFound means the caller owns no game with that uuid.
	OfferingNotFound OfferingOutcome = "not_found"
	// OfferingNoApproval means nothing approved exists to offer, so there
	// is nothing to put back.
	OfferingNoApproval OfferingOutcome = "no_approval"
	// OfferingBlocked means an administrative block is in force.
	OfferingBlocked OfferingOutcome = "blocked"
)

// Offering is what changing what the owner offers decided.
type Offering struct {
	Outcome OfferingOutcome
	// Offered is whether the game is in Discovery afterwards.
	Offered bool
}

// DeletionOutcome is what DeleteGame decided.
type DeletionOutcome string

const (
	// GameDeleted means the game is gone from every list; its finished
	// Sessions and other people's replays are untouched.
	GameDeleted DeletionOutcome = "deleted"
	// GameAlreadyDeleted means it was deleted before.
	GameAlreadyDeleted DeletionOutcome = "already_deleted"
	// GameDeletionNotFound means the caller owns no game with that uuid.
	GameDeletionNotFound DeletionOutcome = "not_found"
)

// Deletion is what deleting one game decided.
type Deletion struct {
	Outcome DeletionOutcome
}

// BlockOutcome is what ApplyBlock decided.
type BlockOutcome string

const (
	// BlockApplied means the game is blocked, or the block was lifted.
	BlockApplied BlockOutcome = "applied"
	// BlockUnchanged means the game was already in that state, or the same
	// measure had already been executed.
	BlockUnchanged BlockOutcome = "unchanged"
	// BlockNotFound means no game has that uuid.
	BlockNotFound BlockOutcome = "not_found"
)

// AppliedBlock is what executing a block measure decided.
type AppliedBlock struct {
	Outcome BlockOutcome
	// Blocked is whether the game is blocked afterwards.
	Blocked bool
	// OwnerUUID is the creator the restriction is told to.
	OwnerUUID string
}

// AdminGame is one game as an administrator reads it: everything, private
// and deleted games included.
type AdminGame struct {
	UUID                 string
	Name                 string
	OwnerUUID            string
	Offered              bool
	DiscoveryWithdrawnAt *time.Time
	BlockedAt            *time.Time
	BlockedReasonCode    string
	PublishedAt          *time.Time
	DeletedAt            *time.Time
	CreatedAt            time.Time
}

// PublicationSnapshot is one frozen combination as a reviewer reads it:
// exactly what was submitted, never the working card.
type PublicationSnapshot struct {
	UUID            string
	GameUUID        string
	VersionUUID     string
	Status          PublicationStatus
	Name            string
	Description     string
	LogoObjectKey   string
	PhotoObjectKeys []string
	CategorySlug    string
	Academic        bool
	Facts           VersionFacts
	Note            string
	SubmittedAt     time.Time
	DecidedAt       *time.Time
}
