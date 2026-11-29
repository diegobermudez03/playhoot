// Package repo is featuredtemplates' persistence: the selection rows and
// the games they name.
package repo

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Entry is one row of the selection with the game it names.
type Entry struct {
	ID                uint
	GameID            uint
	GameUUID          string
	Name              string
	Position          int
	Reason            string
	CreatedByUserUUID *string
	CreatedAt         time.Time
	RemovedAt         *time.Time
}

// Game is one game as the selection needs to see it.
type Game struct {
	ID        uint
	UUID      string
	DeletedAt *time.Time
}

// Repo reads and writes the featured selection.
type Repo struct {
	db *gorm.DB
}

// New constructs a Repo bound to db.
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetDB hands the handle transactions are opened on.
func (r *Repo) GetDB() *gorm.DB { return r.db }

// List returns the selection: the live rows in their order, then the
// removed ones, newest removal first.
func (r *Repo) List(ctx context.Context, tx *gorm.DB, removed bool) ([]Entry, error) {
	order := `f.position, f.id`
	where := `f.removed_at IS NULL`
	if removed {
		order = `f.removed_at DESC, f.id DESC`
		where = `f.removed_at IS NOT NULL`
	}
	var entries []Entry
	if err := tx.WithContext(ctx).Raw(`
		SELECT f.id, f.game_id, g.uuid AS game_uuid, g.name, f.position, f.reason,
			f.created_by_user_uuid, f.created_at, f.removed_at
		FROM game_featured_templates f JOIN games g ON g.id = f.game_id
		WHERE `+where+` ORDER BY `+order+`
	`).Scan(&entries).Error; err != nil {
		return nil, fmt.Errorf("reading the featured selection: %s", err)
	}
	return entries, nil
}

// FindGame returns gameUUID, deleted or not, or nil.
func (r *Repo) FindGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*Game, error) {
	var found []Game
	if err := tx.WithContext(ctx).Raw(`
		SELECT id, uuid, deleted_at FROM games WHERE uuid = ?
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the game: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

type featuredRow struct {
	ID                uint
	GameID            uint
	Position          int
	CreatedByUserUUID *string
	Reason            string
	RemovedAt         *time.Time
	CreatedAt         time.Time
}

func (featuredRow) TableName() string { return "game_featured_templates" }

// Add puts gameID at the end of the selection.
func (r *Repo) Add(ctx context.Context, tx *gorm.DB, gameID uint, position int, byUserUUID string, reason string, at time.Time) error {
	row := featuredRow{GameID: gameID, Position: position, Reason: reason, CreatedAt: at}
	if byUserUUID != "" {
		row.CreatedByUserUUID = &byUserUUID
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("featuring the template: %s", err)
	}
	return nil
}

// SetPosition moves one live row.
func (r *Repo) SetPosition(ctx context.Context, tx *gorm.DB, entryID uint, position int) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE game_featured_templates SET position = ? WHERE id = ? AND removed_at IS NULL
	`, position, entryID).Error; err != nil {
		return fmt.Errorf("reordering the featured templates: %s", err)
	}
	return nil
}

// Remove marks one live row as taken out, with the reason; the row stays,
// so who chose it and who undid it both survive.
func (r *Repo) Remove(ctx context.Context, tx *gorm.DB, entryID uint, reason string, at time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE game_featured_templates SET removed_at = ?, reason = ? WHERE id = ? AND removed_at IS NULL
	`, at, reason, entryID).Error; err != nil {
		return fmt.Errorf("removing the featured template: %s", err)
	}
	return nil
}
