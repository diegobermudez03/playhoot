// Package testdb opens the disposable database Moderation's repository
// tests run against.
package testdb

import (
	"testing"

	moderationmigration "github.com/diegobermudez03/playhoot/moderation/migration"
	"github.com/diegobermudez03/playhoot/utils"
	"gorm.io/gorm"
)

var moderationDB = utils.DisposableTestDB{
	Key:        "moderation",
	NameSuffix: "moderation_pkg_test",
	Migrate: func(db *gorm.DB) error {
		return moderationmigration.Migrate(db)
	},
}

// OpenModerationDB opens the test database for t.
func OpenModerationDB(t *testing.T) *gorm.DB {
	t.Helper()
	return moderationDB.Open(t)
}

// Run runs a package's tests with the moderation test database and drops it
// afterwards. Every package calling OpenModerationDB must call it from
// TestMain.
func Run(m *testing.M) int {
	return moderationDB.Run(m)
}
