package migrations

import (
	"github.com/diegobermudez03/playhoot/moderation"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// MigrateTables brings Moderation's schema up to date.
func MigrateTables(db *gorm.DB) error {
	migrator := gormigrate.New(db, &gormigrate.Options{
		TableName:                 "migrations",
		IDColumnName:              "id",
		IDColumnSize:              255,
		UseTransaction:            true,
		ValidateUnknownMigrations: false,
	}, []*gormigrate.Migration{
		migration20261128000000ModerationCore(),
		txqueue.Migration("20261128000100_moderation_queue", moderation.QueueDomain),
	})

	return migrator.Migrate()
}
