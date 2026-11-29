// Package migration is Moderation's door for the schema its tables need.
package migration

import (
	"github.com/diegobermudez03/playhoot/moderation/internal/storage/migrations"
	"gorm.io/gorm"
)

// Migrate brings Moderation's schema up to date.
func Migrate(db *gorm.DB) error {
	return migrations.MigrateTables(db)
}
