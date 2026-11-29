package versiondrafting

import (
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/play/internal/testdb"
	"github.com/diegobermudez03/playhoot/play/versions"
	"github.com/diegobermudez03/playhoot/utils/txqueue"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m))
}

// testQueue is the versions queue these tests enqueue run-build tasks on;
// nothing runs them, so only the enqueueing is exercised.
func testQueue(db *gorm.DB) *txqueue.Queue {
	return txqueue.NewRegistry(db, txqueue.DefaultWorkerConfig).Queue(versions.QueueDomain)
}

// recordingEnqueuer stands in for the versions queue where a test builds a
// Manager by hand: a revision always asks for its build, and these tests are
// about what else the step wrote.
type recordingEnqueuer struct{}

func (recordingEnqueuer) Enqueue(*gorm.DB, string, any, time.Time, string) error { return nil }
