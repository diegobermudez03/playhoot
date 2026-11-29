// Package readversionfacts reads the structural facts of a finished version
// another domain copies into what it shows of the game, without ever
// reaching its scripts.
package readversionfacts

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/play/internal/business/gameversion"
	"github.com/diegobermudez03/playhoot/play/internal/business/manifest"
	"github.com/diegobermudez03/playhoot/play/versions"
)

//go:generate mockgen -package=readversionfacts -destination=service_mock_test.go . repoAPI

// repoAPI is the persistence the facts read uses.
type repoAPI interface {
	FindVersionFacts(ctx context.Context, gameUUID string, versionUUID string) (*FactsRow, error)
}

// FactsRow is what one version stores of the facts asked for.
type FactsRow struct {
	Status    string
	Manifest  []byte
	Languages []byte
	Devices   *string
}

// Service is the version facts read.
type Service struct {
	repo repoAPI
}

// New constructs a Service reading from db.
func New(db *gorm.DB) *Service {
	return &Service{repo: &repo{db: db}}
}

// ReadVersionFacts returns versionUUID's facts when it is a finished version
// of gameUUID: versions.ErrVersionNotFound when the game has no such
// version, versions.ErrVersionNotExecutable while it is still being edited.
//
// Grade support answers false until games declare the results they deliver.
func (s *Service) ReadVersionFacts(ctx context.Context, gameUUID string, versionUUID string) (versions.VersionFacts, error) {
	parsedGame, err := uuid.Parse(gameUUID)
	if err != nil {
		return versions.VersionFacts{}, versions.ErrVersionNotFound
	}
	parsedVersion, err := uuid.Parse(versionUUID)
	if err != nil {
		return versions.VersionFacts{}, versions.ErrVersionNotFound
	}
	found, err := s.repo.FindVersionFacts(ctx, parsedGame.String(), parsedVersion.String())
	if err != nil {
		return versions.VersionFacts{}, err
	}
	if found == nil {
		return versions.VersionFacts{}, versions.ErrVersionNotFound
	}
	if gameversion.Status(found.Status) != gameversion.Executable {
		return versions.VersionFacts{}, versions.ErrVersionNotExecutable
	}
	parsed, err := manifest.Parse(found.Manifest)
	if err != nil {
		// A version only freezes with a manifest the build produced and
		// checked, so anything else is broken data.
		monitoring.Alert(ctx, "play executable version has no valid manifest")
		return versions.VersionFacts{}, fmt.Errorf("version %s has no valid manifest: %w", versionUUID, err)
	}
	facts := versions.VersionFacts{
		VersionUUID: parsedVersion.String(),
		MinPlayers:  parsed.MinPlayers,
		MaxPlayers:  parsed.MaxPlayers,
	}
	if err := json.Unmarshal(found.Languages, &facts.Languages); err != nil || len(facts.Languages) == 0 {
		monitoring.Alert(ctx, "play executable version has no valid languages")
		return versions.VersionFacts{}, fmt.Errorf("version %s has no valid languages", versionUUID)
	}
	if found.Devices == nil {
		monitoring.Alert(ctx, "play executable version has no input requirements")
		return versions.VersionFacts{}, fmt.Errorf("version %s has no input requirements", versionUUID)
	}
	facts.Devices = *found.Devices
	logging.LogFields(ctx, logging.Field("version_devices", facts.Devices))
	return facts, nil
}

type repo struct {
	db *gorm.DB
}

// FindVersionFacts reads versionUUID's facts when it belongs to gameUUID, or
// nil.
func (r *repo) FindVersionFacts(ctx context.Context, gameUUID string, versionUUID string) (*FactsRow, error) {
	var found []FactsRow
	if err := r.db.WithContext(ctx).Raw(`
		SELECT v.status, v.manifest, v.languages, r.devices
		FROM play_game_versions v
		JOIN play_games g ON g.id = v.game_id
		LEFT JOIN play_game_version_input_requirements r ON r.game_version_id = v.id
		WHERE g.game_uuid = ? AND v.uuid = ?
	`, gameUUID, versionUUID).Scan(&found).Error; err != nil {
		return nil, fmt.Errorf("finding the version's facts: %s", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}
