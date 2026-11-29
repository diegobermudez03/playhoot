// Package provenance writes the credits chain: one write-once row per
// template version a game was copied from or combined with. It is shared by
// the creation that copies a template and the edit that applies one to a
// draft, so both record the same thing the same way.
package provenance

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Record is one source a derived game credits.
type Record struct {
	SourceGameUUID        string
	SourceVersionUUID     string
	SourceName            string
	PermissionTextVersion int
}

type row struct {
	ID                    uint
	GameID                uint
	SourceGameUUID        string
	SourceVersionUUID     *string
	SourceName            string
	PermissionTextVersion *int
	CreatedAt             time.Time
}

func (row) TableName() string { return "game_provenances" }

// Append records that gameID was built from record, and reports whether a
// row was written: the same source version credited twice adds nothing, so
// combining the same template again is harmless.
func Append(ctx context.Context, tx *gorm.DB, gameID uint, record Record, at time.Time) (bool, error) {
	written := row{
		GameID: gameID, SourceGameUUID: record.SourceGameUUID, SourceName: record.SourceName, CreatedAt: at,
	}
	if record.SourceVersionUUID != "" {
		written.SourceVersionUUID = &record.SourceVersionUUID
	}
	if record.PermissionTextVersion > 0 {
		version := record.PermissionTextVersion
		written.PermissionTextVersion = &version
	}
	result := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&written)
	if result.Error != nil {
		return false, fmt.Errorf("recording the provenance: %s", result.Error)
	}
	return result.RowsAffected == 1, nil
}
