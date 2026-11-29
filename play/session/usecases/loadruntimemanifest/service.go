// Package loadruntimemanifest reads the runtime manifest of the game version a
// Session is pinned to.
package loadruntimemanifest

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/play/internal/business/inputrequirements"
	sessionpkg "github.com/diegobermudez03/playhoot/play/session"
	"github.com/diegobermudez03/playhoot/play/internal/business/manifest"
	internalrepo "github.com/diegobermudez03/playhoot/play/session/usecases/loadruntimemanifest/internal/repo"
)

//go:generate mockgen -package=loadruntimemanifest -destination=service_mock_test.go . manifestFinder

// manifestFinder reads a Session's raw manifest.
type manifestFinder interface {
	FindSessionManifest(ctx context.Context, sessionUUID string) (internalrepo.SessionManifest, bool, error)
}

var (
	errBrokenManifest     = errors.New("session's game version has no valid manifest")
	errBrokenRequirements = errors.New("session's game version has no valid input requirements")
)

// Service is the runtime manifest use case.
type Service struct {
	manifests manifestFinder
}

// New constructs a Service reading from db.
func New(db *gorm.DB) *Service {
	return &Service{manifests: internalrepo.New(db)}
}

// LoadRuntimeManifest returns the manifest of the version sessionUUID is pinned
// to, or sessionpkg.ErrSessionNotFound when there is no such Session.
func (s *Service) LoadRuntimeManifest(ctx context.Context, sessionUUID string) (versions.RuntimeManifest, error) {
	if _, err := uuid.Parse(sessionUUID); err != nil {
		return versions.RuntimeManifest{}, sessionpkg.ErrSessionNotFound
	}
	stored, found, err := s.manifests.FindSessionManifest(ctx, sessionUUID)
	if err != nil {
		return versions.RuntimeManifest{}, err
	}
	if !found {
		return versions.RuntimeManifest{}, sessionpkg.ErrSessionNotFound
	}
	parsed, err := manifest.Parse(stored.Manifest)
	if err != nil {
		// Only an EXECUTABLE version, whose manifest was valid when frozen,
		// can be pinned: anything else is broken data.
		monitoring.Alert(ctx, "play session is pinned to a game version without a valid runtime manifest")
		return versions.RuntimeManifest{}, fmt.Errorf("%w: %w", errBrokenManifest, err)
	}
	requirements, err := runtimeInputRequirements(ctx, stored.InputRequirements)
	if err != nil {
		return versions.RuntimeManifest{}, err
	}
	loaded := parsed.Runtime()
	loaded.InputRequirements = requirements
	return loaded, nil
}

// runtimeInputRequirements returns the pinned version's stored requirements.
// Only an EXECUTABLE version can be pinned, and every one has them with known
// devices: anything else is broken data.
func runtimeInputRequirements(ctx context.Context, stored *internalrepo.InputRequirements) (versions.RuntimeInputRequirements, error) {
	if stored == nil {
		monitoring.Alert(ctx, "play session is pinned to a game version without input requirements")
		return versions.RuntimeInputRequirements{}, errBrokenRequirements
	}
	switch inputrequirements.Devices(stored.Devices) {
	case inputrequirements.DevicesDesktop, inputrequirements.DevicesMobile, inputrequirements.DevicesBoth:
	default:
		monitoring.Alert(ctx, "play game version has input requirements with unknown devices")
		return versions.RuntimeInputRequirements{}, fmt.Errorf("%w: unknown devices %q", errBrokenRequirements, stored.Devices)
	}
	return versions.RuntimeInputRequirements{
		Devices:          stored.Devices,
		UsesKeyboard:     stored.UsesKeyboard,
		UsesPointerHover: stored.UsesPointerHover,
		UsesPointerPress: stored.UsesPointerPress,
	}, nil
}
