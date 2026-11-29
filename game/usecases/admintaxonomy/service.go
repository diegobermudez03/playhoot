// Package admintaxonomy is the administrator's management of the categories
// and tags a card is classified with: creating, renaming, reordering and
// retiring them. Retiring never deletes, so the games and the approved
// snapshots that already name an entry keep saying what they said.
package admintaxonomy

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/business/classification"
	internaltaxonomy "github.com/diegobermudez03/playhoot/game/internal/storage/taxonomy"
	"github.com/diegobermudez03/playhoot/game/usecases/readtaxonomy"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils"
)

var (
	outcomeLabel = metrics.NewLabel("outcome",
		string(game.TaxonomyChanged), string(game.TaxonomyUnchanged), string(game.TaxonomyNotFound),
		string(game.TaxonomyExists), string(game.TaxonomyInvalid))

	changesTotal = metrics.NewCounter(
		"game_taxonomy_changes_total",
		"Administrative changes to the categories and tags, by outcome.",
		outcomeLabel,
	)
)

// Service changes the vocabularies.
type Service struct {
	repo *internaltaxonomy.Repo
	now  func() time.Time
}

// New constructs a Service on db.
func New(db *gorm.DB) *Service { return &Service{repo: internaltaxonomy.New(db), now: time.Now} }

// ChangeTaxonomy applies one administrative change and records it with its
// actor and reason.
func (s *Service) ChangeTaxonomy(ctx context.Context, command game.TaxonomyCommand) (game.TaxonomyResult, error) {
	defer logging.Step(ctx, "game.admin_taxonomy").Close()

	result, err := s.change(ctx, command)
	if err != nil {
		return game.TaxonomyResult{}, err
	}
	changesTotal.Inc(ctx, outcomeLabel.Value(string(result.Outcome)))
	return result, nil
}

func (s *Service) change(ctx context.Context, command game.TaxonomyCommand) (game.TaxonomyResult, error) {
	if _, err := uuid.Parse(command.AdminUUID); err != nil {
		return invalid("the change names no administrator"), nil
	}
	kind, err := storedKind(command.Kind)
	if err != nil {
		return invalid("unknown kind: a change is about a category or a tag"), nil
	}
	slug, err := classification.NormalizeSlug(command.Slug)
	if err != nil {
		return invalidFrom(err)
	}
	reason, err := classification.NormalizeReason(command.Reason)
	if err != nil {
		return invalidFrom(err)
	}
	switch command.Action {
	case game.TaxonomyCreate, game.TaxonomyRename, game.TaxonomyReorder, game.TaxonomyRetire:
	default:
		return invalid("unknown action: create, rename, reorder or retire"), nil
	}
	if command.Action == game.TaxonomyReorder && command.Kind != game.TaxonomyCategory {
		return invalid("only categories carry a position"), nil
	}
	return utils.RunInDBTransaction(ctx, s.repo, func(ctx context.Context, tx *gorm.DB) (game.TaxonomyResult, error) {
		return s.apply(ctx, tx, command, kind, slug, reason)
	})
}

func (s *Service) apply(ctx context.Context, tx *gorm.DB, command game.TaxonomyCommand, kind string, slug string, reason string) (game.TaxonomyResult, error) {
	found, err := s.repo.Find(ctx, tx, kind, slug, true)
	if err != nil {
		return game.TaxonomyResult{}, err
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	if command.Action == game.TaxonomyCreate {
		if found != nil {
			return game.TaxonomyResult{Outcome: game.TaxonomyExists}, nil
		}
		return s.create(ctx, tx, command, kind, slug, reason, at)
	}
	if found == nil {
		return game.TaxonomyResult{Outcome: game.TaxonomyNotFound}, nil
	}
	switch command.Action {
	case game.TaxonomyRename:
		return s.rename(ctx, tx, command, kind, *found, reason, at)
	case game.TaxonomyReorder:
		return s.reorder(ctx, tx, command, kind, *found, reason, at)
	default:
		return s.retire(ctx, tx, kind, *found, reason, at)
	}
}

func (s *Service) create(ctx context.Context, tx *gorm.DB, command game.TaxonomyCommand, kind string, slug string, reason string, at time.Time) (game.TaxonomyResult, error) {
	names, err := classification.NormalizeNames(command.Names)
	if err != nil {
		return invalidFrom(err)
	}
	position := 0
	if command.Kind == game.TaxonomyCategory {
		if position, err = classification.NormalizePosition(command.Position); err != nil {
			return invalidFrom(err)
		}
	}
	encoded, err := json.Marshal(names)
	if err != nil {
		return game.TaxonomyResult{}, err
	}
	id, err := s.repo.Create(ctx, tx, kind, slug, encoded, position, command.AdminUUID, reason, at)
	if err != nil {
		return game.TaxonomyResult{}, err
	}
	if err := s.record(ctx, tx, kind, id, game.TaxonomyCreate, map[string]any{"slug": slug, "names": names, "position": position}, command.AdminUUID, reason, at); err != nil {
		return game.TaxonomyResult{}, err
	}
	return changed(command.Kind, internaltaxonomy.Entry{ID: id, Slug: slug, Names: encoded, Position: position}), nil
}

func (s *Service) rename(ctx context.Context, tx *gorm.DB, command game.TaxonomyCommand, kind string, found internaltaxonomy.Entry, reason string, at time.Time) (game.TaxonomyResult, error) {
	names, err := classification.NormalizeNames(command.Names)
	if err != nil {
		return invalidFrom(err)
	}
	encoded, err := json.Marshal(names)
	if err != nil {
		return game.TaxonomyResult{}, err
	}
	if sameNames(found.Names, names) {
		return game.TaxonomyResult{Outcome: game.TaxonomyUnchanged}, nil
	}
	if err := s.repo.Rename(ctx, tx, kind, found.ID, encoded); err != nil {
		return game.TaxonomyResult{}, err
	}
	if err := s.record(ctx, tx, kind, found.ID, game.TaxonomyRename, map[string]any{"names": names}, command.AdminUUID, reason, at); err != nil {
		return game.TaxonomyResult{}, err
	}
	found.Names = encoded
	return changed(command.Kind, found), nil
}

func (s *Service) reorder(ctx context.Context, tx *gorm.DB, command game.TaxonomyCommand, kind string, found internaltaxonomy.Entry, reason string, at time.Time) (game.TaxonomyResult, error) {
	position, err := classification.NormalizePosition(command.Position)
	if err != nil {
		return invalidFrom(err)
	}
	if position == found.Position {
		return game.TaxonomyResult{Outcome: game.TaxonomyUnchanged}, nil
	}
	if err := s.repo.Reorder(ctx, tx, found.ID, position); err != nil {
		return game.TaxonomyResult{}, err
	}
	if err := s.record(ctx, tx, kind, found.ID, game.TaxonomyReorder, map[string]any{"position": position}, command.AdminUUID, reason, at); err != nil {
		return game.TaxonomyResult{}, err
	}
	found.Position = position
	return changed(command.Kind, found), nil
}

func (s *Service) retire(ctx context.Context, tx *gorm.DB, kind string, found internaltaxonomy.Entry, reason string, at time.Time) (game.TaxonomyResult, error) {
	if found.RetiredAt != nil {
		return game.TaxonomyResult{Outcome: game.TaxonomyUnchanged}, nil
	}
	if err := s.repo.Retire(ctx, tx, kind, found.ID, at); err != nil {
		return game.TaxonomyResult{}, err
	}
	if err := s.record(ctx, tx, kind, found.ID, game.TaxonomyRetire, nil, "", reason, at); err != nil {
		return game.TaxonomyResult{}, err
	}
	found.RetiredAt = &at
	return changed(kindOf(kind), found), nil
}

func (s *Service) record(ctx context.Context, tx *gorm.DB, kind string, id uint, action game.TaxonomyAction, detail map[string]any, adminUUID string, reason string, at time.Time) error {
	var encoded []byte
	if detail != nil {
		var err error
		if encoded, err = json.Marshal(detail); err != nil {
			return err
		}
	}
	return s.repo.RecordChange(ctx, tx, kind, id, string(action), encoded, adminUUID, reason, at)
}

func storedKind(kind game.TaxonomyKind) (string, error) {
	switch kind {
	case game.TaxonomyCategory:
		return internaltaxonomy.KindCategory, nil
	case game.TaxonomyTag:
		return internaltaxonomy.KindTag, nil
	}
	return "", errors.New("unknown taxonomy kind")
}

func kindOf(stored string) game.TaxonomyKind {
	if stored == internaltaxonomy.KindCategory {
		return game.TaxonomyCategory
	}
	return game.TaxonomyTag
}

func changed(kind game.TaxonomyKind, row internaltaxonomy.Entry) game.TaxonomyResult {
	entry := readtaxonomy.Entry(kind, row)
	return game.TaxonomyResult{Outcome: game.TaxonomyChanged, Entry: &entry}
}

func sameNames(stored []byte, asked map[string]string) bool {
	current := map[string]string{}
	if len(stored) > 0 {
		_ = json.Unmarshal(stored, &current)
	}
	if len(current) != len(asked) {
		return false
	}
	for language, name := range asked {
		if current[language] != name {
			return false
		}
	}
	return true
}

func invalid(message string) game.TaxonomyResult {
	return game.TaxonomyResult{Outcome: game.TaxonomyInvalid, Message: message}
}

func invalidFrom(err error) (game.TaxonomyResult, error) {
	if errors.Is(err, classification.ErrInvalid) {
		return invalid(err.Error()), nil
	}
	return game.TaxonomyResult{}, err
}
