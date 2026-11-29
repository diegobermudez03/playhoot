// Package findtemplate answers whether a Game may be started from, and
// which version a copy starts at. A template is a game whose owner offers
// an approved publication and currently allows reuse: the copy starts from
// exactly the version that was reviewed, never from whatever the owner is
// editing now (P05§3).
package findtemplate

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/storage/catalog"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
)

// cardSnapshot is the public card as the approved combination froze it.
type cardSnapshot struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Service is the find-template use case.
type Service struct {
	catalog *catalog.Repo
}

// New constructs a Service backed by db.
func New(db *gorm.DB) *Service {
	return &Service{catalog: catalog.New(db)}
}

// FindTemplate answers gameUUID as a template, with the reviewed version a
// copy starts from, or not found.
func (s *Service) FindTemplate(ctx context.Context, gameUUID string) (game.Template, error) {
	defer logging.Step(ctx, "findtemplate.find_template").Close()

	parsed, err := uuid.Parse(gameUUID)
	if err != nil {
		return notFound(ctx), nil
	}
	found, err := s.catalog.FindOfferedTemplate(ctx, parsed.String())
	if err != nil {
		return game.Template{}, err
	}
	if found == nil {
		return notFound(ctx), nil
	}
	if found.VersionUUID == "" {
		// A combination is frozen on a version; one without it is broken.
		monitoring.Alert(ctx, "an offered combination names no version")
		return notFound(ctx), nil
	}
	var card cardSnapshot
	if len(found.Card) > 0 {
		_ = json.Unmarshal(found.Card, &card)
	}
	template := game.Template{
		Outcome: game.TemplateFound, GameUUID: found.GameUUID, VersionUUID: found.VersionUUID,
		Name: card.Name, Description: card.Description, Featured: found.Featured,
	}
	if found.PermissionTextVersion != nil {
		template.PermissionTextVersion = *found.PermissionTextVersion
	}
	logging.LogFields(ctx, logging.Field("template_outcome", string(game.TemplateFound)))
	return template, nil
}

func notFound(ctx context.Context) game.Template {
	logging.LogFields(ctx, logging.Field("template_outcome", string(game.TemplateNotFound)))
	return game.Template{Outcome: game.TemplateNotFound}
}
