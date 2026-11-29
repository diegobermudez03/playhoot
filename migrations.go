package main

import (
	"fmt"

	analyticsmigrations "github.com/diegobermudez03/playhoot/analytics/migration"
	budgetmigrations "github.com/diegobermudez03/playhoot/budget/migration"
	compliancemigrations "github.com/diegobermudez03/playhoot/compliance/migration"
	gamemigrations "github.com/diegobermudez03/playhoot/game/migration"
	identitymigrations "github.com/diegobermudez03/playhoot/identity/migration"
	moderationmigrations "github.com/diegobermudez03/playhoot/moderation/migration"
	notificationsmigrations "github.com/diegobermudez03/playhoot/notifications/migration"
	planmigrations "github.com/diegobermudez03/playhoot/plan/migration"
	sessionmigrations "github.com/diegobermudez03/playhoot/play/migration"
	"gorm.io/gorm"
)

func PostgresMigrate(db *gorm.DB) error {
	if err := gamemigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating game pkg: %w", err)
	}

	if err := sessionmigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating session pkg: %w", err)
	}

	if err := identitymigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating identity pkg: %w", err)
	}

	if err := moderationmigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating moderation pkg: %w", err)
	}

	if err := compliancemigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating compliance pkg: %w", err)
	}

	if err := planmigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating plan pkg: %w", err)
	}

	if err := budgetmigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating budget pkg: %w", err)
	}

	if err := notificationsmigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating notifications pkg: %w", err)
	}

	if err := analyticsmigrations.Migrate(db); err != nil {
		return fmt.Errorf("migrating analytics pkg: %w", err)
	}

	return nil
}

// PostgresSeed fills the tables with test data. main only calls it outside
// production; it runs after PostgresMigrate.
func PostgresSeed(db *gorm.DB) error {
	if err := gamemigrations.Seed(db); err != nil {
		return fmt.Errorf("seeding game pkg: %w", err)
	}

	if err := sessionmigrations.Seed(db); err != nil {
		return fmt.Errorf("seeding session pkg: %w", err)
	}

	if err := compliancemigrations.Seed(db); err != nil {
		return fmt.Errorf("seeding compliance pkg: %w", err)
	}

	return nil
}
