// Package moderation decides about content and conduct. Its first piece is
// the publication review queue: approving or denying one exact combination
// of version, public card and assets, and recording the measures an
// administrator takes on a game.
package moderation

import (
	"errors"
	"time"
)

// QueueDomain names Moderation's queue: its table is
// moderation_queue_tasks.
const QueueDomain = "moderation"

// ErrUnknownReview is a review task nobody has.
var ErrUnknownReview = errors.New("unknown review task")

// ErrIdempotencyConflict is an idempotency key reused with another request.
var ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")

// ReviewKind is what a review task judges. Publication is the only kind so
// far; reports and accounts arrive with the rest of the domain.
type ReviewKind string

// ReviewPublication is a request to show a combination in Discovery.
const ReviewPublication ReviewKind = "publication"

// ReviewStatus is where a review task stands.
type ReviewStatus string

const (
	// ReviewPending means it is waiting for a decision. A saturated queue
	// waits; it never approves on its own.
	ReviewPending ReviewStatus = "PENDING"
	// ReviewApproved means the exact combination may be shown.
	ReviewApproved ReviewStatus = "APPROVED"
	// ReviewDenied means it may not; Note says why, in the creator's words.
	ReviewDenied ReviewStatus = "DENIED"
	// ReviewCancelled means it was superseded or withdrawn, or its game was
	// deleted or blocked, so there is nothing left to decide.
	ReviewCancelled ReviewStatus = "CANCELLED"
)

// ReviewTask is one task of the queue.
type ReviewTask struct {
	UUID              string
	Kind              ReviewKind
	GameUUID          string
	PublicationUUID   string
	OwnerUUID         string
	Status            ReviewStatus
	Note              string
	DecidedByUserUUID string
	DecidedAt         *time.Time
	CreatedAt         time.Time
}

// Submission opens a review task for one submitted combination. OwnerUUID
// is the creator the outcome is told to.
type Submission struct {
	Kind            ReviewKind
	GameUUID        string
	PublicationUUID string
	OwnerUUID       string
}

// SubmitOutcome is what SubmitReview decided.
type SubmitOutcome string

const (
	// ReviewOpened means a task is now waiting for a decision.
	ReviewOpened SubmitOutcome = "opened"
	// ReviewAlreadyOpen means that combination already had its task, so
	// nothing was recorded.
	ReviewAlreadyOpen SubmitOutcome = "already_open"
)

// Submitted is what submitting a combination for review decided.
type Submitted struct {
	Outcome SubmitOutcome
	Task    ReviewTask
	// SupersededUUID is the task of the game's previous request, cancelled
	// by this one; empty when there was none.
	SupersededUUID string
}

// Decision is what an administrator decided about a combination.
type Decision string

const (
	// Approve lets Discovery show exactly this combination.
	Approve Decision = "approve"
	// Deny refuses it, with a note the creator reads.
	Deny Decision = "deny"
)

// DecideOutcome is what DecideReview decided.
type DecideOutcome string

const (
	// ReviewDecided means the decision is recorded.
	ReviewDecided DecideOutcome = "decided"
	// ReviewAlreadyDecided means the same decision was already recorded, so
	// nothing changed.
	ReviewAlreadyDecided DecideOutcome = "already_decided"
	// ReviewConflict means the task holds another decision, or was
	// cancelled, so this one cannot be recorded.
	ReviewConflict DecideOutcome = "conflict"
	// ReviewNotFound means no task has that uuid.
	ReviewNotFound DecideOutcome = "not_found"
)

// Decided is what deciding a review task decided.
type Decided struct {
	Outcome DecideOutcome
	Task    ReviewTask
}

// CancelOutcome is what CancelReview decided.
type CancelOutcome string

const (
	// ReviewCancelledNow means a pending task was cancelled.
	ReviewCancelledNow CancelOutcome = "cancelled"
	// NoReviewPending means the game had no task waiting, so nothing
	// changed.
	NoReviewPending CancelOutcome = "none_pending"
)

// Cancellation is what cancelling a game's pending review decided.
type Cancellation struct {
	Outcome CancelOutcome
	// TaskUUID is the cancelled task; empty when none was pending.
	TaskUUID string
}

// ReviewPage is a page of the queue, newest decisions last.
type ReviewPage struct {
	Tasks []ReviewTask
	// NextBefore pages further back; zero when there is no more.
	NextBefore int64
}

// MeasureKind is a measure an administrator takes.
type MeasureKind string

const (
	// MeasureBlockGame stops a game being played, published or copied.
	MeasureBlockGame MeasureKind = "block-game"
	// MeasureUnblockGame lifts a block as a new decision of its own.
	MeasureUnblockGame MeasureKind = "unblock-game"
)

// SubjectKind is what a measure is about.
type SubjectKind string

// SubjectGame is a whole game.
const SubjectGame SubjectKind = "game"

// MeasureRequest is a measure an administrator asks to record. ReasonCode
// is the kind the affected person is shown; Note is internal and never
// shown. IdempotencyKey makes a retry record the same measure once.
type MeasureRequest struct {
	Kind              MeasureKind
	SubjectKind       SubjectKind
	SubjectUUID       string
	SubjectOwnerUUID  string
	ReasonCode        string
	Note              string
	DecidedByUserUUID string
	IdempotencyKey    string
}

// MeasureOutcome is what RecordMeasure decided.
type MeasureOutcome string

const (
	// MeasureRecorded means the decision is now on record.
	MeasureRecorded MeasureOutcome = "recorded"
	// MeasureAlreadyRecorded means the same key already held it.
	MeasureAlreadyRecorded MeasureOutcome = "already_recorded"
)

// Measure is a recorded decision the owning domain then executes.
type Measure struct {
	Outcome     MeasureOutcome
	UUID        string
	Kind        MeasureKind
	SubjectUUID string
	ReasonCode  string
	CreatedAt   time.Time
}
