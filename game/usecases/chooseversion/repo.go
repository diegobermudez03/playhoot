package chooseversion

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/game/internal/storage/offering"
)

// repo is the version choice's persistence: the Game row it changes and the
// append-only history of every change.
type repo struct {
	db *gorm.DB
}

// GetDB hands the handle transactions are opened on.
func (r *repo) GetDB() *gorm.DB { return r.db }

// choiceRow is one recorded change of the version a Game's new Sessions use.
type choiceRow struct {
	ID                uint `gorm:"primaryKey"`
	GameID            uint
	VersionUUID       *string
	CreatedByUserUUID *string
	CreatedAt         time.Time
}

func (choiceRow) TableName() string { return "game_version_choices" }

// LockGame locks gameUUID for the choice and returns it, or nil when there
// is no such Game or it was deleted.
func (r *repo) LockGame(ctx context.Context, tx *gorm.DB, gameUUID string) (*OwnedGame, error) {
	var found []OwnedGame
	if err := tx.WithContext(ctx).Raw(`
		SELECT id, owner_uuid, chosen_version_uuid FROM games WHERE uuid = ? AND deleted_at IS NULL FOR UPDATE
	`, gameUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("locking the game: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// SetChosenVersion points gameID at versionUUID, or at none when it is nil.
func (r *repo) SetChosenVersion(ctx context.Context, tx *gorm.DB, gameID uint, versionUUID *string, at time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE games SET chosen_version_uuid = ?, updated_at = ? WHERE id = ?
	`, versionUUID, at, gameID).Error; err != nil {
		return fmt.Errorf("recording the chosen version: %s", err)
	}
	return nil
}

// RecordChoice appends the change to the Game's choice history.
func (r *repo) RecordChoice(ctx context.Context, tx *gorm.DB, gameID uint, versionUUID *string, byUserUUID *string, at time.Time) error {
	row := choiceRow{GameID: gameID, VersionUUID: versionUUID, CreatedByUserUUID: byUserUUID, CreatedAt: at}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("recording the version choice: %s", err)
	}
	return nil
}

// RecomputeOffering points gameID at the approved combination Discovery
// should show now that its chosen version changed.
func (r *repo) RecomputeOffering(ctx context.Context, tx *gorm.DB, gameID uint, versionUUID *string, at time.Time) error {
	_, err := offering.Recompute(ctx, tx, gameID, versionUUID, at)
	return err
}
