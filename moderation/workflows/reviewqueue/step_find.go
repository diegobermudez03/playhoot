package reviewqueue

import (
	"context"

	"github.com/google/uuid"

	"github.com/diegobermudez03/playhoot/moderation"
)

// FindReview returns one task by its uuid, or nil when nobody has it.
func (m *Manager) FindReview(ctx context.Context, taskUUID string) (*moderation.ReviewTask, error) {
	parsedTask, err := uuid.Parse(taskUUID)
	if err != nil {
		return nil, nil
	}
	found, err := m.repo.FindByUUID(ctx, m.repo.GetDB(), parsedTask.String())
	if err != nil || found == nil {
		return nil, err
	}
	task := publicTask(*found)
	return &task, nil
}
