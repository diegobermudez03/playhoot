// Package versiondrafting is the workflow of a game version while it is a
// DRAFT: created with the starter sources, changed in place one revision at a
// time over the revision its author last read, given the assets it declares,
// restored, and read back.
package versiondrafting

import (
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/play/internal/objectstore"
	"github.com/diegobermudez03/playhoot/play/storage"
	internalrepo "github.com/diegobermudez03/playhoot/play/versions/workflows/versiondrafting/internal/repo"
	"github.com/diegobermudez03/playhoot/utils"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

// maxRecentAttempts is how many of a version's latest change attempts a read
// returns.
const maxRecentAttempts = 10

// assetObjectPrefix is where checked asset content is stored,
// content-addressed: the same prefix versions' assets live under.
const assetObjectPrefix = "game-versions/assets"

// assetLinkTTL is how long a read's preview links work.
const assetLinkTTL = 15 * time.Minute

// Manager is the version drafting workflow controller. Each step depends on
// its own narrow persistence contract, all satisfied by one internal Repo,
// and on the narrow part of object storage it uses.
type Manager struct {
	createDraftVersionRepo createDraftVersionRepo
	readDraftRepo          readDraftRepo
	applyChangesRepo       applyChangesRepo
	restoreRevisionRepo    restoreRevisionRepo
	applyTemplateRepo      applyTemplateRepo
	listRevisionsRepo      listRevisionsRepo
	revisionChangesRepo    revisionChangesRepo
	diffRevisionsRepo      diffRevisionsRepo
	uploadAssetRepo        uploadAssetRepo
	removeAssetRepo        removeAssetRepo
	readBuildRepo          readBuildRepo
	loadBuiltRevisionRepo  loadBuiltRevisionRepo
	signBuiltFrontendRepo  signBuiltFrontendRepo
	publishVersionRepo     publishVersionRepo
	cleanUnusedObjectsRepo cleanUnusedObjectsRepo

	assetLinks    assetLinkSigner
	assetStorage  assetStorage
	objectDeleter objectDeleter

	// scripts reads builds' backend scripts from object storage.
	scripts scriptLoader

	// builds carries the run-build task a new revision leaves, enqueued in
	// the same transaction as the revision itself.
	builds buildEnqueuer

	// uploadSlots bounds the asset uploads held in memory at once.
	uploadSlots chan struct{}

	// dbServicer is the handle utils.RunInDBTransaction opens transactions
	// on; it is the same Repo, which owns the database handle.
	dbServicer utils.DBServicer

	now     func() time.Time
	newUUID func() string
}

// buildEnqueuer leaves the run-build task of a changed version on the
// versions queue, inside the transaction that changed it.
type buildEnqueuer interface {
	Enqueue(tx *gorm.DB, taskType string, payload any, runAt time.Time, idempotencyKey string) error
}

// New constructs a Manager persisting to db, keeping asset content in store
// and leaving each revision's build on builds.
func New(db *gorm.DB, store storage.Store, builds *txqueue.Queue) *Manager {
	repo := internalrepo.New(db)
	return &Manager{
		createDraftVersionRepo: repo,
		readDraftRepo:          repo,
		applyChangesRepo:       repo,
		restoreRevisionRepo:    repo,
		applyTemplateRepo:      repo,
		listRevisionsRepo:      repo,
		revisionChangesRepo:    repo,
		diffRevisionsRepo:      repo,
		uploadAssetRepo:        repo,
		removeAssetRepo:        repo,
		readBuildRepo:          repo,
		loadBuiltRevisionRepo:  repo,
		signBuiltFrontendRepo:  repo,
		publishVersionRepo:     repo,
		cleanUnusedObjectsRepo: repo,
		scripts:                objectstore.NewLoader(store, objectstore.DefaultLoaderEntries),
		builds:                 builds,
		assetLinks:             store,
		assetStorage:           store,
		objectDeleter:          store,
		uploadSlots:            make(chan struct{}, maxConcurrentUploads),
		dbServicer:             repo,
		now:                    time.Now,
		newUUID:                newUUIDString,
	}
}
