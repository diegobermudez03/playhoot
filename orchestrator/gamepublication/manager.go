// Package gamepublication runs the writes that make a game public and take
// it back out: asking for a publication, deciding the review, the owner's
// withdrawal, return and deletion, the administrative block, and the
// separate decision of letting others reuse the game as a template.
package gamepublication

import (
	"context"

	"github.com/diegobermudez03/playhoot/compliance"
	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/play/versions"
)

//go:generate mockgen -package=gamepublication -destination=manager_mock_test.go . gate,versionFactsReader,publications,reviews,measures,templateManager,permissionTexts

// gate is the market-and-age check in front of an adult function.
type gate interface {
	Require(ctx context.Context, userUUID string, function compliance.Function, approximateCountry string) error
}

// versionFactsReader is Play's answer to whether a version is finished and
// belongs to a game, with the facts another domain may copy.
type versionFactsReader interface {
	ReadVersionFacts(ctx context.Context, gameUUID string, versionUUID string) (versions.VersionFacts, error)
}

// publications is Game Management's side of being public.
type publications interface {
	RequestPublication(ctx context.Context, request game.PublicationRequest) (game.RequestedPublication, error)
	ApplyReviewDecision(ctx context.Context, publicationUUID string, approved bool, note string, byUserUUID string) (game.AppliedDecision, error)
	SetOffering(ctx context.Context, ownerUUID string, gameUUID string, offered bool) (game.Offering, error)
	DeleteGame(ctx context.Context, ownerUUID string, gameUUID string) (game.Deletion, error)
	ApplyBlock(ctx context.Context, gameUUID string, blocked bool, reasonCode string, measureUUID string) (game.AppliedBlock, error)
	FindGameForAdmin(ctx context.Context, gameUUID string) (*game.AdminGame, error)
}

// reviews is Moderation's publication review queue.
type reviews interface {
	SubmitReview(ctx context.Context, submission moderation.Submission) (moderation.Submitted, error)
	DecideReview(ctx context.Context, taskUUID string, decision moderation.Decision, note string, byUserUUID string) (moderation.Decided, error)
	CancelReview(ctx context.Context, gameUUID string) (moderation.Cancellation, error)
	FindReview(ctx context.Context, taskUUID string) (*moderation.ReviewTask, error)
}

// measures is Moderation's record of what an administrator decided.
type measures interface {
	RecordMeasure(ctx context.Context, request moderation.MeasureRequest) (moderation.Measure, error)
}

// Manager coordinates publication across Compliance, Play, Game and
// Moderation.
type Manager struct {
	gate         gate
	versionFacts versionFactsReader
	games        publications
	reviews      reviews
	measures     measures
	templates    templateManager
	permissions  permissionTexts
}

// New constructs a Manager.
func New(gate gate, versionFacts versionFactsReader, games publications, reviews reviews, measures measures, templates templateManager, permissions permissionTexts) *Manager {
	return &Manager{gate: gate, versionFacts: versionFacts, games: games, reviews: reviews, measures: measures, templates: templates, permissions: permissions}
}
