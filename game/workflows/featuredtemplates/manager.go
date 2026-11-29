// Package featuredtemplates is the bounded administrative selection of
// templates Playhoot puts first. It is a recommendation inside the catalog
// of authorized templates, never a permission: only a game its owner
// currently offers as a template is actually shown, and losing either the
// grant or the offering hides the row without deleting it (P05§1).
package featuredtemplates

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/game/internal/storage/catalog"
	internalrepo "github.com/diegobermudez03/playhoot/game/workflows/featuredtemplates/internal/repo"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
	"github.com/diegobermudez03/playhoot/utils"
)

var (
	outcomeLabel = metrics.NewLabel("outcome",
		string(game.FeaturedChanged), string(game.FeaturedUnchanged), string(game.FeaturedNotFound),
		string(game.FeaturedNotTemplate), string(game.FeaturedFull), string(game.FeaturedInvalid))
	kindLabel = metrics.NewLabel("kind", string(game.FeatureAdd), string(game.FeatureReorder), string(game.FeatureRemove))

	featuredChangesTotal = metrics.NewCounter(
		"game_featured_template_changes_total",
		"Changes to the featured-template selection, by what was asked and what was decided.",
		kindLabel, outcomeLabel,
	)
)

// Manager keeps the featured selection.
type Manager struct {
	repo    *internalrepo.Repo
	catalog *catalog.Repo
	now     func() time.Time
}

// New constructs a Manager on db.
func New(db *gorm.DB) *Manager {
	return &Manager{repo: internalrepo.New(db), catalog: catalog.New(db), now: time.Now}
}

// ReadFeaturedTemplates answers the selection as an administrator reads it:
// the live rows in their order, each saying whether it is actually shown,
// and the rows taken out before.
func (m *Manager) ReadFeaturedTemplates(ctx context.Context) (game.FeaturedSelection, error) {
	defer logging.Step(ctx, "game.read_featured_templates").Close()

	db := m.repo.GetDB()
	current, err := m.repo.List(ctx, db, false)
	if err != nil {
		return game.FeaturedSelection{}, err
	}
	removed, err := m.repo.List(ctx, db, true)
	if err != nil {
		return game.FeaturedSelection{}, err
	}
	ids := make([]uint, 0, len(current))
	for _, entry := range current {
		ids = append(ids, entry.GameID)
	}
	live, err := m.catalog.LiveFeatured(ctx, ids)
	if err != nil {
		return game.FeaturedSelection{}, err
	}
	selection := game.FeaturedSelection{
		Current: make([]game.FeaturedEntry, 0, len(current)),
		Removed: make([]game.FeaturedEntry, 0, len(removed)),
	}
	for _, entry := range current {
		selection.Current = append(selection.Current, answerEntry(entry, live[entry.GameID]))
	}
	for _, entry := range removed {
		selection.Removed = append(selection.Removed, answerEntry(entry, false))
	}
	logging.LogFields(ctx, logging.Field("featured_templates", len(selection.Current)))
	return selection, nil
}

func answerEntry(entry internalrepo.Entry, live bool) game.FeaturedEntry {
	answered := game.FeaturedEntry{
		GameUUID: entry.GameUUID, Name: entry.Name, Position: entry.Position, Live: live,
		Reason: entry.Reason, CreatedAt: entry.CreatedAt.UTC(),
	}
	if entry.CreatedByUserUUID != nil {
		answered.CreatedByUserUUID = *entry.CreatedByUserUUID
	}
	if entry.RemovedAt != nil {
		removed := entry.RemovedAt.UTC()
		answered.RemovedAt = &removed
	}
	return answered
}

// ChangeFeaturedTemplates adds a template to the selection, sets its whole
// order, or takes one out. Every change carries its reason and its actor.
func (m *Manager) ChangeFeaturedTemplates(ctx context.Context, command game.FeaturedCommand) (game.FeaturedResult, error) {
	defer logging.Step(ctx, "game.change_featured_templates").Close()

	if command.Reason == "" {
		return m.answer(ctx, command, game.FeaturedResult{Outcome: game.FeaturedInvalid, Message: "a reason is required"}), nil
	}
	decided, err := utils.RunInDBTransaction(ctx, m.repo, func(ctx context.Context, tx *gorm.DB) (game.FeaturedResult, error) {
		switch command.Kind {
		case game.FeatureAdd:
			return m.add(ctx, tx, command)
		case game.FeatureRemove:
			return m.remove(ctx, tx, command)
		case game.FeatureReorder:
			return m.reorder(ctx, tx, command)
		default:
			return game.FeaturedResult{Outcome: game.FeaturedInvalid, Message: "unknown command"}, nil
		}
	})
	if err != nil {
		return game.FeaturedResult{}, err
	}
	return m.answer(ctx, command, decided), nil
}

func (m *Manager) add(ctx context.Context, tx *gorm.DB, command game.FeaturedCommand) (game.FeaturedResult, error) {
	found, result, err := m.namedGame(ctx, tx, command.GameUUID)
	if found == nil {
		return result, err
	}
	live, err := m.catalog.LiveFeatured(ctx, []uint{found.ID})
	if err != nil {
		return game.FeaturedResult{}, err
	}
	// Only a template anyone may copy right now can be recommended: the
	// selection never grants a permission its owner has not given.
	if !live[found.ID] {
		return game.FeaturedResult{Outcome: game.FeaturedNotTemplate}, nil
	}
	current, err := m.repo.List(ctx, tx, false)
	if err != nil {
		return game.FeaturedResult{}, err
	}
	for _, entry := range current {
		if entry.GameID == found.ID {
			return game.FeaturedResult{Outcome: game.FeaturedUnchanged}, nil
		}
	}
	if len(current) >= game.MaxFeaturedTemplates {
		return game.FeaturedResult{Outcome: game.FeaturedFull}, nil
	}
	position := 0
	if len(current) > 0 {
		position = current[len(current)-1].Position + 1
	}
	at := m.now().UTC().Truncate(time.Microsecond)
	if err := m.repo.Add(ctx, tx, found.ID, position, command.ByUserUUID, command.Reason, at); err != nil {
		return game.FeaturedResult{}, err
	}
	return game.FeaturedResult{Outcome: game.FeaturedChanged}, nil
}

func (m *Manager) remove(ctx context.Context, tx *gorm.DB, command game.FeaturedCommand) (game.FeaturedResult, error) {
	found, result, err := m.namedGame(ctx, tx, command.GameUUID)
	if found == nil {
		return result, err
	}
	current, err := m.repo.List(ctx, tx, false)
	if err != nil {
		return game.FeaturedResult{}, err
	}
	at := m.now().UTC().Truncate(time.Microsecond)
	for _, entry := range current {
		if entry.GameID != found.ID {
			continue
		}
		if err := m.repo.Remove(ctx, tx, entry.ID, command.Reason, at); err != nil {
			return game.FeaturedResult{}, err
		}
		return game.FeaturedResult{Outcome: game.FeaturedChanged}, nil
	}
	return game.FeaturedResult{Outcome: game.FeaturedUnchanged}, nil
}

func (m *Manager) reorder(ctx context.Context, tx *gorm.DB, command game.FeaturedCommand) (game.FeaturedResult, error) {
	current, err := m.repo.List(ctx, tx, false)
	if err != nil {
		return game.FeaturedResult{}, err
	}
	order := make([]string, 0, len(command.GameUUIDs))
	for _, raw := range command.GameUUIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return game.FeaturedResult{Outcome: game.FeaturedNotFound}, nil
		}
		order = append(order, parsed.String())
	}
	// The order names the whole selection: a partial list would leave the
	// rows it omits in a position nobody chose.
	if len(order) != len(current) {
		return game.FeaturedResult{Outcome: game.FeaturedInvalid, Message: "name every featured template once"}, nil
	}
	byGame := map[string]internalrepo.Entry{}
	for _, entry := range current {
		byGame[entry.GameUUID] = entry
	}
	changed := false
	for position, gameUUID := range order {
		entry, listed := byGame[gameUUID]
		if !listed || slices.Index(order, gameUUID) != position {
			return game.FeaturedResult{Outcome: game.FeaturedInvalid, Message: "name every featured template once"}, nil
		}
		if entry.Position == position {
			continue
		}
		if err := m.repo.SetPosition(ctx, tx, entry.ID, position); err != nil {
			return game.FeaturedResult{}, err
		}
		changed = true
	}
	if !changed {
		return game.FeaturedResult{Outcome: game.FeaturedUnchanged}, nil
	}
	return game.FeaturedResult{Outcome: game.FeaturedChanged}, nil
}

// namedGame reads the game a command names, or the result to answer.
func (m *Manager) namedGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*internalrepo.Game, game.FeaturedResult, error) {
	parsed, err := uuid.Parse(gameUUID)
	if err != nil {
		return nil, game.FeaturedResult{Outcome: game.FeaturedNotFound}, nil
	}
	found, err := m.repo.FindGame(ctx, tx, parsed.String())
	if err != nil {
		return nil, game.FeaturedResult{}, err
	}
	if found == nil || found.DeletedAt != nil {
		return nil, game.FeaturedResult{Outcome: game.FeaturedNotFound}, nil
	}
	return found, game.FeaturedResult{}, nil
}

func (m *Manager) answer(ctx context.Context, command game.FeaturedCommand, decided game.FeaturedResult) game.FeaturedResult {
	kind := string(command.Kind)
	if !slices.Contains([]string{string(game.FeatureAdd), string(game.FeatureReorder), string(game.FeatureRemove)}, kind) {
		kind = string(game.FeatureAdd)
	}
	featuredChangesTotal.Inc(ctx, kindLabel.Value(kind), outcomeLabel.Value(string(decided.Outcome)))
	logging.LogFields(ctx, logging.Field("featured_outcome", string(decided.Outcome)))
	return decided
}
