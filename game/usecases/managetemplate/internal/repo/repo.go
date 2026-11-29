// Package repo is managetemplate's persistence: the owner's game as the
// decision needs to see it, and the append-only grant rows.
package repo

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Game is one game as the template decision reads it.
type Game struct {
	ID                   uint
	OwnerUUID            string
	OfferedPublicationID *uint
	BlockedAt            *time.Time
	DeletedAt            *time.Time
}

// Grant is the latest grant row of a game.
type Grant struct {
	Action                string
	PermissionTextVersion *int
	CreatedAt             time.Time
}

// Repo reads and writes the template grants.
type Repo struct {
	db *gorm.DB
}

// New constructs a Repo bound to db.
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetDB hands the handle transactions are opened on.
func (r *Repo) GetDB() *gorm.DB { return r.db }

// LockGame reads gameUUID for update, so two decisions on the same game
// cannot both append.
func (r *Repo) LockGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*Game, error) {
	var found []Game
	if err := tx.WithContext(ctx).Raw(`
		SELECT id, owner_uuid, offered_publication_id, blocked_at, deleted_at
		FROM games WHERE uuid = ? FOR UPDATE
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("locking the game: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// LatestGrant returns the newest grant row of gameID, or nil when its owner
// never decided.
func (r *Repo) LatestGrant(ctx context.Context, tx *gorm.DB, gameID uint) (*Grant, error) {
	var found []Grant
	if err := tx.WithContext(ctx).Raw(`
		SELECT action, permission_text_version, created_at
		FROM game_template_grants WHERE game_id = ? ORDER BY id DESC LIMIT 1
	`, gameID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("reading the template grant: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

type grantRow struct {
	ID                    uint
	GameID                uint
	Action                string
	PermissionTextVersion *int
	AssetsConfirmed       bool
	CreatedByUserUUID     *string
	CreatedAt             time.Time
}

func (grantRow) TableName() string { return "game_template_grants" }

// AppendGrant records one decision about reuse. The rows are never changed
// or removed: the history is the record of what was permitted and when.
func (r *Repo) AppendGrant(ctx context.Context, tx *gorm.DB, gameID uint, action string, permissionTextVersion *int, assetsConfirmed bool, byUserUUID string, at time.Time) error {
	row := grantRow{
		GameID: gameID, Action: action, PermissionTextVersion: permissionTextVersion,
		AssetsConfirmed: assetsConfirmed, CreatedAt: at,
	}
	if byUserUUID != "" {
		row.CreatedByUserUUID = &byUserUUID
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the template grant: %s", err)
	}
	return nil
}
