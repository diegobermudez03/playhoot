// Package listversions reads a game's version history: every version it
// has, newest first, with the condition this subdomain owns.
package listversions

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/play/internal/business/gameversion"
	"github.com/diegobermudez03/playhoot/play/versions"
)

//go:generate mockgen -package=listversions -destination=service_mock_test.go . repoAPI

// repoAPI is the persistence the history read uses.
type repoAPI interface {
	ListVersions(ctx context.Context, gameUUID string) ([]VersionRow, error)
}

// VersionRow is one stored version of a game.
type VersionRow struct {
	UUID            string
	Status          string
	CurrentRevision *int64
	Languages       []byte
	CreatedAt       time.Time
	ExecutableAt    *time.Time
}

// Service is the version history read.
type Service struct {
	repo repoAPI
}

// New constructs a Service reading from db.
func New(db *gorm.DB) *Service {
	return &Service{repo: &repo{db: db}}
}

// ListVersions returns gameUUID's versions, newest first. A game this
// subdomain does not know has no versions, which is not an error: the
// caller already authorized the game.
func (s *Service) ListVersions(ctx context.Context, gameUUID string) ([]versions.Version, error) {
	parsed, err := uuid.Parse(gameUUID)
	if err != nil {
		return nil, fmt.Errorf("game uuid is not a valid UUID")
	}
	rows, err := s.repo.ListVersions(ctx, parsed.String())
	if err != nil {
		return nil, err
	}
	listed := make([]versions.Version, 0, len(rows))
	for _, row := range rows {
		version, err := publicVersion(ctx, row)
		if err != nil {
			return nil, err
		}
		listed = append(listed, version)
	}
	logging.LogFields(ctx, logging.Field("versions_listed", len(listed)))
	return listed, nil
}

func publicVersion(ctx context.Context, row VersionRow) (versions.Version, error) {
	version := versions.Version{UUID: row.UUID, CreatedAt: row.CreatedAt.UTC()}
	switch gameversion.Status(row.Status) {
	case gameversion.Draft:
		version.Status = versions.VersionDraft
	case gameversion.Executable:
		version.Status = versions.VersionExecutable
	default:
		monitoring.Alert(ctx, "play version has an unknown status")
		return versions.Version{}, fmt.Errorf("version %s has unknown status %q", row.UUID, row.Status)
	}
	if row.CurrentRevision != nil {
		version.Revision = *row.CurrentRevision
	}
	if row.ExecutableAt != nil {
		version.ExecutableAt = row.ExecutableAt.UTC()
	}
	if len(row.Languages) > 0 {
		if err := json.Unmarshal(row.Languages, &version.Languages); err != nil {
			monitoring.Alert(ctx, "play version has languages that cannot be read")
			return versions.Version{}, fmt.Errorf("version %s has unreadable languages: %w", row.UUID, err)
		}
	}
	return version, nil
}

type repo struct {
	db *gorm.DB
}

// ListVersions reads gameUUID's versions, newest first.
func (r *repo) ListVersions(ctx context.Context, gameUUID string) ([]VersionRow, error) {
	var rows []VersionRow
	if err := r.db.WithContext(ctx).Raw(`
		SELECT v.uuid, v.status, v.current_revision, v.languages, v.created_at, v.executable_at
		FROM play_game_versions v
		JOIN play_games g ON g.id = v.game_id
		WHERE g.game_uuid = ?
		ORDER BY v.id DESC
	`, gameUUID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("listing game versions: %s", err)
	}
	return rows, nil
}
