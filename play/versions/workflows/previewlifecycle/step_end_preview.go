package previewlifecycle

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring/metrics"
)

//go:generate mockgen -package=previewlifecycle -destination=step_end_preview_mock_test.go . endPreviewRepo

// endPreviewRepo is EndPreview's own narrow persistence contract.
type endPreviewRepo interface {
	EndPreview(ctx context.Context, tx *gorm.DB, previewUUID string, reason string, endedAt time.Time) (bool, error)
}

// endReasons are the reasons a preview may end with.
var endReasons = map[versions.PreviewEndReason]bool{
	versions.PreviewEndFinished: true, versions.PreviewEndIdle: true, versions.PreviewEndEndedByOwner: true,
	versions.PreviewEndReplaced: true, versions.PreviewEndScriptFailure: true, versions.PreviewEndUnavailable: true,
}

var (
	endReasonLabel = metrics.NewLabel("reason",
		string(versions.PreviewEndFinished), string(versions.PreviewEndIdle), string(versions.PreviewEndEndedByOwner),
		string(versions.PreviewEndReplaced), string(versions.PreviewEndScriptFailure), string(versions.PreviewEndUnavailable),
	)

	previewsEnded = metrics.NewCounter(
		"play_previews_ended_total",
		"Previews ended, by reason; a preview a newer one replaced is counted when it is opened.",
		endReasonLabel,
	)
)

// EndPreview records that previewUUID ended for reason and reports whether it
// was still running; ending an ended preview changes nothing.
func (m *Manager) EndPreview(ctx context.Context, previewUUID string, reason versions.PreviewEndReason) (bool, error) {
	defer logging.Step(ctx, "previewlifecycle.end_preview").Close()

	parsed, err := uuid.Parse(previewUUID)
	if err != nil {
		return false, fmt.Errorf("preview uuid is not a valid UUID")
	}
	if !endReasons[reason] {
		return false, fmt.Errorf("unknown preview end reason %q", reason)
	}
	ended, err := m.endPreviewRepo.EndPreview(ctx, m.dbServicer.GetDB(), parsed.String(), string(reason), m.now().UTC())
	if err != nil {
		return false, err
	}
	if ended {
		previewsEnded.Inc(ctx, endReasonLabel.Value(string(reason)))
	}
	logging.LogFields(ctx, logging.Field("preview_end_reason", string(reason)), logging.Field("preview_ended_now", ended))
	return ended, nil
}
