package gamepublication

import (
	"context"
	"errors"
	"fmt"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/play/versions"
)

// PublicationOutcome is what RequestPublication decided.
type PublicationOutcome string

const (
	// PublicationSubmitted means the combination is frozen and waiting for
	// a review. Nothing public changed: whatever was approved before stays
	// in Discovery until this one is decided.
	PublicationSubmitted PublicationOutcome = "submitted"
	// PublicationNotFound means the caller owns no game with that uuid.
	PublicationNotFound PublicationOutcome = "not_found"
	// PublicationVersionNotFound means the game has no such version.
	PublicationVersionNotFound PublicationOutcome = "version_not_found"
	// PublicationVersionNotReady means the version is still being edited,
	// so there is nothing finished to offer.
	PublicationVersionNotReady PublicationOutcome = "version_not_ready"
	// PublicationPrivateContent means the creator declared private content.
	PublicationPrivateContent PublicationOutcome = "private_content"
	// PublicationCategoryRequired means the card has no category yet.
	PublicationCategoryRequired PublicationOutcome = "category_required"
	// PublicationGameBlocked means an administrative block is in force.
	PublicationGameBlocked PublicationOutcome = "blocked"
)

// Submission is one request to show a combination in Discovery.
type Submission struct {
	UserUUID               string
	GameUUID               string
	VersionUUID            string
	PrivateContentDeclared bool
	Academic               bool
	IdempotencyKey         string
	ApproximateCountry     string
}

// SubmittedPublication is what asking for a publication decided.
type SubmittedPublication struct {
	Outcome PublicationOutcome
	// UUID is the combination the review decides on.
	UUID string
	// ReviewUUID is the task waiting in the queue.
	ReviewUUID string
}

// RequestPublication freezes a version, the working card and its assets
// into one combination and leaves it waiting for a review. Publishing is an
// adult function, so the market gate runs first; Play, never the browser,
// says the version is finished and belongs to the game.
func (m *Manager) RequestPublication(ctx context.Context, submission Submission) (SubmittedPublication, error) {
	defer logging.Step(ctx, "orchestrator.request_publication").Close()

	if err := m.gate.Require(ctx, submission.UserUUID, compliance.FunctionPublishGames, submission.ApproximateCountry); err != nil {
		return SubmittedPublication{}, err
	}
	facts, err := m.versionFacts.ReadVersionFacts(ctx, submission.GameUUID, submission.VersionUUID)
	if err != nil {
		switch {
		case errors.Is(err, versions.ErrVersionNotFound):
			return SubmittedPublication{Outcome: PublicationVersionNotFound}, nil
		case errors.Is(err, versions.ErrVersionNotExecutable):
			return SubmittedPublication{Outcome: PublicationVersionNotReady}, nil
		}
		return SubmittedPublication{}, fmt.Errorf("reading the version's facts: %s", err)
	}
	requested, err := m.games.RequestPublication(ctx, game.PublicationRequest{
		OwnerUUID: submission.UserUUID, GameUUID: submission.GameUUID, VersionUUID: submission.VersionUUID,
		PrivateContentDeclared: submission.PrivateContentDeclared, Academic: submission.Academic,
		IdempotencyKey: submission.IdempotencyKey,
		Facts: game.VersionFacts{
			Languages: facts.Languages, MinPlayers: facts.MinPlayers, MaxPlayers: facts.MaxPlayers,
			Devices: facts.Devices, GradesSupported: facts.GradesSupported,
		},
	})
	if err != nil {
		return SubmittedPublication{}, fmt.Errorf("freezing the publication: %s", err)
	}
	switch requested.Outcome {
	case game.PublicationRequested, game.PublicationRequestRepeated:
	case game.PublicationRequestNotFound:
		return SubmittedPublication{Outcome: PublicationNotFound}, nil
	case game.PublicationPrivateContent:
		return SubmittedPublication{Outcome: PublicationPrivateContent}, nil
	case game.PublicationCategoryRequired:
		return SubmittedPublication{Outcome: PublicationCategoryRequired}, nil
	case game.PublicationBlocked:
		return SubmittedPublication{Outcome: PublicationGameBlocked}, nil
	default:
		monitoring.Alert(ctx, "game management answered an unknown publication request outcome")
		return SubmittedPublication{}, fmt.Errorf("unknown publication request outcome %q", requested.Outcome)
	}

	// A retry that finds the combination already frozen still completes
	// this step: a frozen combination without its task is repaired here.
	opened, err := m.reviews.SubmitReview(ctx, moderation.Submission{
		Kind: moderation.ReviewPublication, GameUUID: submission.GameUUID,
		PublicationUUID: requested.UUID, OwnerUUID: requested.OwnerUUID,
	})
	if err != nil {
		return SubmittedPublication{}, fmt.Errorf("opening the review task: %s", err)
	}
	logging.LogFields(ctx, logging.Field("publication_uuid", requested.UUID), logging.Field("review_uuid", opened.Task.UUID))
	return SubmittedPublication{Outcome: PublicationSubmitted, UUID: requested.UUID, ReviewUUID: opened.Task.UUID}, nil
}
