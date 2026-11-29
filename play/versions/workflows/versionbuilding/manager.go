// Package versionbuilding is the workflow of a DRAFT revision's build: a
// run-build task of the versions queue builds the version's newest queued
// revision with the game toolchain, checks and stores what it produced, and
// records how it ended.
package versionbuilding

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/play/internal/gamebuild"
	"github.com/diegobermudez03/playhoot/play/storage"
	"github.com/diegobermudez03/playhoot/play/versions"
	internalrepo "github.com/diegobermudez03/playhoot/play/versions/workflows/versionbuilding/internal/repo"
	"github.com/diegobermudez03/playhoot/utils"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// Object storage prefixes of built content, content-addressed below them:
// the same prefixes executable versions' content lives under.
const (
	backendScriptPrefix   = "game-versions/backend-scripts"
	frontendPackagePrefix = "game-versions/frontend-packages"
)

// buildEnqueuer leaves a run-build task for a version, in the transaction
// that put its build back in the queue.
type buildEnqueuer interface {
	Enqueue(tx *gorm.DB, taskType string, payload any, runAt time.Time, idempotencyKey string) error
}

// Manager is the build workflow controller.
type Manager struct {
	runBuildRepo runBuildRepo
	requeueRepo  requeueRepo

	builder   gamebuild.Builder
	artifacts artifactStorage
	builds    buildEnqueuer

	// dbServicer is the handle utils.RunInDBTransaction opens transactions
	// on; it is the same Repo, which owns the database handle.
	dbServicer utils.DBServicer

	now func() time.Time
}

// New constructs a Manager reading builds from db, building with builder,
// storing artifacts in store and asked to run through builds.
func New(db *gorm.DB, store storage.Store, builder gamebuild.Builder, builds *txqueue.Queue) *Manager {
	repo := internalrepo.New(db)
	return &Manager{
		runBuildRepo: repo,
		requeueRepo:  repo,
		builder:      builder,
		artifacts:    store,
		builds:       builds,
		dbServicer:   repo,
		now:          time.Now,
	}
}

// Register makes this workflow the handler of the versions queue's run-build
// tasks: every change applied leaves one, and the handler builds that
// version's newest queued revision.
func (m *Manager) Register(queue *txqueue.Queue) {
	queue.Handle(versions.TaskRunBuild, m.handleRunBuild)
}

// handleRunBuild runs the run-build task of one version.
func (m *Manager) handleRunBuild(ctx context.Context, task txqueue.Task) error {
	asked, err := versions.DecodeRunBuildTask(task.Payload)
	if err != nil {
		return txqueue.Permanent(err)
	}
	_, err = m.RunNextBuild(ctx, asked.VersionUUID)
	return err
}
