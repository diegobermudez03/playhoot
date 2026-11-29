package recordgameusage

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// repo is this use case's narrow persistence: the game a usage event names,
// the record of what has already been counted, and the daily counters.
type repo struct {
	db *gorm.DB
}

// GetDB satisfies utils.DBServicer.
func (r *repo) GetDB() *gorm.DB { return r.db }

// FindGameID returns the identifier of gameUUID, deleted games included so
// a Session that outlived its game still counts, or nil when there is no
// such game.
func (r *repo) FindGameID(ctx context.Context, tx *gorm.DB, gameUUID string) (*uint, error) {
	var ids []uint
	if err := tx.WithContext(ctx).Raw(`SELECT id FROM games WHERE uuid = ?`, gameUUID).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("finding the game of a usage event: %s", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return &ids[0], nil
}

type usageEventRow struct {
	SourceKey string `gorm:"primaryKey"`
	GameID    uint
	CreatedAt time.Time
}

func (usageEventRow) TableName() string { return "game_usage_events" }

// MarkCounted records sourceKey as counted and reports whether this call
// was the one that did it.
func (r *repo) MarkCounted(ctx context.Context, tx *gorm.DB, sourceKey string, gameID uint, at time.Time) (bool, error) {
	row := usageEventRow{SourceKey: sourceKey, GameID: gameID, CreatedAt: at}
	result := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if result.Error != nil {
		return false, fmt.Errorf("recording the counted usage event: %s", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// CountStart adds one started Session to gameID's counter for day.
func (r *repo) CountStart(ctx context.Context, tx *gorm.DB, gameID uint, day time.Time) error {
	if err := tx.WithContext(ctx).Exec(`
		INSERT INTO game_usage_days (game_id, day, sessions_started) VALUES (?, ?, 1)
		ON CONFLICT (game_id, day) DO UPDATE SET sessions_started = game_usage_days.sessions_started + 1
	`, gameID, day).Error; err != nil {
		return fmt.Errorf("counting the started Session: %s", err)
	}
	return nil
}
