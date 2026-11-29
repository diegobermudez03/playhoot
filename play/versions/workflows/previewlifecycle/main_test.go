package previewlifecycle

import (
	"os"
	"testing"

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
