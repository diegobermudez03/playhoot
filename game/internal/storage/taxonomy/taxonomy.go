// Package taxonomy is the persistence of the administrator-managed
// vocabularies a card is classified with. Both the public read, the
// administrative read and the changes go through it, so the retire-not-
// delete rule is written once.
package taxonomy

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Kinds of entry, as the change rows name them.
const (
	KindCategory = "category"
	KindTag      = "tag"
)

// Entry is one category or tag. Position is zero for a tag.
type Entry struct {
	ID        uint
	Slug      string
	Names     []byte
	Position  int
	RetiredAt *time.Time
}

// Change is one administrative change to an entry.
type Change struct {
	Kind              string
	Slug              string
	Action            string
	Detail            []byte
	CreatedByUserUUID *string
	Reason            *string
	CreatedAt         time.Time
}

// Repo reads and writes the vocabularies.
type Repo struct {
	db *gorm.DB
}

// New constructs a Repo on db.
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetDB hands the handle transactions are opened on.
func (r *Repo) GetDB() *gorm.DB { return r.db }

// table is the table a kind lives in. Only the two constants above reach
// it, so no caller value ever becomes part of a statement.
func table(kind string) (string, error) {
	switch kind {
	case KindCategory:
		return "game_categories", nil
	case KindTag:
		return "game_tags", nil
	}
	return "", fmt.Errorf("unknown taxonomy kind %q", kind)
}

// Entries returns the entries of kind in display order; retired ones only
// when withRetired is set.
func (r *Repo) Entries(ctx context.Context, db *gorm.DB, kind string, withRetired bool) ([]Entry, error) {
	name, err := table(kind)
	if err != nil {
		return nil, err
	}
	position, order := "0 AS position", "slug"
	if kind == KindCategory {
		position, order = "position", "position, slug"
	}
	where := " WHERE retired_at IS NULL"
	if withRetired {
		where = ""
	}
	var entries []Entry
	if err := db.WithContext(ctx).Raw(`
		SELECT id, slug, names, ` + position + `, retired_at FROM ` + name + where + ` ORDER BY ` + order).
		Scan(&entries).Error; err != nil {
		return nil, fmt.Errorf("reading the vocabulary: %s", err)
	}
	return entries, nil
}

// Find returns the entry of kind with slug, retired or not, or nil.
func (r *Repo) Find(ctx context.Context, db *gorm.DB, kind string, slug string, lock bool) (*Entry, error) {
	name, err := table(kind)
	if err != nil {
		return nil, err
	}
	position := "0 AS position"
	if kind == KindCategory {
		position = "position"
	}
	query := `SELECT id, slug, names, ` + position + `, retired_at FROM ` + name + ` WHERE slug = ?`
	if lock {
		query += ` FOR UPDATE`
	}
	var found []Entry
	if err := db.WithContext(ctx).Raw(query, slug).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the vocabulary entry: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// IDsBySlug resolves slugs of kind to row identifiers, retired entries
// included so an old filter keeps working; an unknown slug is left out.
func (r *Repo) IDsBySlug(ctx context.Context, db *gorm.DB, kind string, slugs []string) (map[string]uint, error) {
	found := map[string]uint{}
	if len(slugs) == 0 {
		return found, nil
	}
	name, err := table(kind)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID   uint
		Slug string
	}
	if err := db.WithContext(ctx).Raw(`SELECT id, slug FROM `+name+` WHERE slug IN ?`, slugs).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("resolving the vocabulary slugs: %s", err)
	}
	for _, row := range rows {
		found[row.Slug] = row.ID
	}
	return found, nil
}

type categoryRow struct {
	ID                uint `gorm:"primaryKey"`
	Slug              string
	Names             []byte `gorm:"type:jsonb"`
	Position          int
	CreatedByUserUUID *string
	Reason            *string
	CreatedAt         time.Time
}

func (categoryRow) TableName() string { return "game_categories" }

type tagRow struct {
	ID                uint `gorm:"primaryKey"`
	Slug              string
	Names             []byte `gorm:"type:jsonb"`
	CreatedByUserUUID *string
	Reason            *string
	CreatedAt         time.Time
}

func (tagRow) TableName() string { return "game_tags" }

// Create adds an entry of kind and returns its identifier.
func (r *Repo) Create(ctx context.Context, tx *gorm.DB, kind string, slug string, names []byte, position int, adminUUID string, reason string, at time.Time) (uint, error) {
	if kind == KindCategory {
		row := categoryRow{Slug: slug, Names: names, Position: position, CreatedByUserUUID: &adminUUID, Reason: &reason, CreatedAt: at}
		if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
			return 0, fmt.Errorf("creating the category: %s", err)
		}
		return row.ID, nil
	}
	if kind != KindTag {
		return 0, fmt.Errorf("unknown taxonomy kind %q", kind)
	}
	row := tagRow{Slug: slug, Names: names, CreatedByUserUUID: &adminUUID, Reason: &reason, CreatedAt: at}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return 0, fmt.Errorf("creating the tag: %s", err)
	}
	return row.ID, nil
}

// Rename writes new names on the entry.
func (r *Repo) Rename(ctx context.Context, tx *gorm.DB, kind string, id uint, names []byte) error {
	name, err := table(kind)
	if err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Exec(`UPDATE `+name+` SET names = ? WHERE id = ?`, names, id).Error; err != nil {
		return fmt.Errorf("renaming the vocabulary entry: %s", err)
	}
	return nil
}

// Reorder moves a category in the Discovery order.
func (r *Repo) Reorder(ctx context.Context, tx *gorm.DB, id uint, position int) error {
	if err := tx.WithContext(ctx).Exec(`UPDATE game_categories SET position = ? WHERE id = ?`, position, id).Error; err != nil {
		return fmt.Errorf("reordering the category: %s", err)
	}
	return nil
}

// Retire takes the entry out of the pickers, keeping every reference to it.
func (r *Repo) Retire(ctx context.Context, tx *gorm.DB, kind string, id uint, at time.Time) error {
	name, err := table(kind)
	if err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Exec(`
		UPDATE `+name+` SET retired_at = ? WHERE id = ? AND retired_at IS NULL`, at, id).Error; err != nil {
		return fmt.Errorf("retiring the vocabulary entry: %s", err)
	}
	return nil
}

type changeRow struct {
	ID                uint `gorm:"primaryKey"`
	Kind              string
	SubjectID         uint
	Action            string
	Detail            []byte `gorm:"type:jsonb"`
	CreatedByUserUUID *string
	Reason            *string
	CreatedAt         time.Time
}

func (changeRow) TableName() string { return "game_taxonomy_changes" }

// RecordChange appends what an administrator did, with actor and reason.
func (r *Repo) RecordChange(ctx context.Context, tx *gorm.DB, kind string, subjectID uint, action string, detail []byte, adminUUID string, reason string, at time.Time) error {
	row := changeRow{Kind: kind, SubjectID: subjectID, Action: action, Detail: detail, CreatedAt: at}
	if adminUUID != "" {
		row.CreatedByUserUUID = &adminUUID
	}
	if reason != "" {
		row.Reason = &reason
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the vocabulary change: %s", err)
	}
	return nil
}

// Changes returns the newest administrative changes, with the slug of the
// entry each one touched.
func (r *Repo) Changes(ctx context.Context, limit int) ([]Change, error) {
	var changes []Change
	if err := r.db.WithContext(ctx).Raw(`
		SELECT c.kind, c.action, c.detail, c.created_by_user_uuid, c.reason, c.created_at,
			COALESCE(
				(SELECT g.slug FROM game_categories g WHERE c.kind = ? AND g.id = c.subject_id),
				(SELECT t.slug FROM game_tags t WHERE c.kind = ? AND t.id = c.subject_id),
				''
			) AS slug
		FROM game_taxonomy_changes c ORDER BY c.id DESC LIMIT ?
	`, KindCategory, KindTag, limit).Scan(&changes).Error; err != nil {
		return nil, fmt.Errorf("reading the vocabulary history: %s", err)
	}
	return changes, nil
}
