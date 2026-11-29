// Package readtaxonomy answers the categories and tags a card is classified
// with: the public read, which leaves out what can no longer be picked, and
// the administrative read, which shows the retired entries and the history
// of every change.
package readtaxonomy

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game"
	internaltaxonomy "github.com/diegobermudez03/playhoot/game/internal/storage/taxonomy"
	"github.com/diegobermudez03/playhoot/logging"
)

// historyLimit is how many administrative changes the admin read answers.
const historyLimit = 200

// Service reads the vocabularies.
type Service struct {
	repo *internaltaxonomy.Repo
}

// New constructs a Service on db.
func New(db *gorm.DB) *Service { return &Service{repo: internaltaxonomy.New(db)} }

// ReadTaxonomy answers the categories and tags with their names. The public
// read leaves out retired entries; the administrative one adds them and the
// change history.
func (s *Service) ReadTaxonomy(ctx context.Context, forAdmin bool) (game.Taxonomy, error) {
	defer logging.Step(ctx, "game.read_taxonomy").Close()

	db := s.repo.GetDB()
	categories, err := s.repo.Entries(ctx, db, internaltaxonomy.KindCategory, forAdmin)
	if err != nil {
		return game.Taxonomy{}, err
	}
	tags, err := s.repo.Entries(ctx, db, internaltaxonomy.KindTag, forAdmin)
	if err != nil {
		return game.Taxonomy{}, err
	}
	answer := game.Taxonomy{
		Categories: Entries(game.TaxonomyCategory, categories),
		Tags:       Entries(game.TaxonomyTag, tags),
		Changes:    []game.TaxonomyChange{},
	}
	if !forAdmin {
		return answer, nil
	}
	changes, err := s.repo.Changes(ctx, historyLimit)
	if err != nil {
		return game.Taxonomy{}, err
	}
	for _, change := range changes {
		one := game.TaxonomyChange{
			Kind: game.TaxonomyKind(change.Kind), Slug: change.Slug,
			Action: game.TaxonomyAction(change.Action), CreatedAt: change.CreatedAt,
		}
		if len(change.Detail) > 0 {
			_ = json.Unmarshal(change.Detail, &one.Detail)
		}
		if change.CreatedByUserUUID != nil {
			one.CreatedByUserUUID = *change.CreatedByUserUUID
		}
		if change.Reason != nil {
			one.Reason = *change.Reason
		}
		answer.Changes = append(answer.Changes, one)
	}
	return answer, nil
}

// Entries turns stored rows of one kind into the answered entries.
func Entries(kind game.TaxonomyKind, rows []internaltaxonomy.Entry) []game.TaxonomyEntry {
	entries := make([]game.TaxonomyEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, Entry(kind, row))
	}
	return entries
}

// Entry turns one stored row into the answered entry.
func Entry(kind game.TaxonomyKind, row internaltaxonomy.Entry) game.TaxonomyEntry {
	entry := game.TaxonomyEntry{Kind: kind, Slug: row.Slug, Position: row.Position, RetiredAt: row.RetiredAt, Names: map[string]string{}}
	if len(row.Names) > 0 {
		_ = json.Unmarshal(row.Names, &entry.Names)
	}
	return entry
}
