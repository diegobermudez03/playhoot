package reviewqueue

import (
	"context"

	"github.com/diegobermudez03/playhoot/moderation"
	internalrepo "github.com/diegobermudez03/playhoot/moderation/workflows/reviewqueue/internal/repo"
)

// ListPendingReviews returns the combinations waiting for a decision,
// oldest first.
func (m *Manager) ListPendingReviews(ctx context.Context, limit int) (moderation.ReviewPage, error) {
	tasks, err := m.repo.ListPending(ctx, string(moderation.ReviewPending), pageSize(limit))
	if err != nil {
		return moderation.ReviewPage{}, err
	}
	return moderation.ReviewPage{Tasks: publicTasks(tasks)}, nil
}

// ListDecidedReviews returns the decided history, newest first; before
// pages further back and is zero for the first page.
func (m *Manager) ListDecidedReviews(ctx context.Context, before int64, limit int) (moderation.ReviewPage, error) {
	size := pageSize(limit)
	tasks, err := m.repo.ListDecided(ctx, string(moderation.ReviewPending), before, size+1)
	if err != nil {
		return moderation.ReviewPage{}, err
	}
	page := moderation.ReviewPage{}
	if len(tasks) > size {
		tasks = tasks[:size]
		page.NextBefore = int64(tasks[len(tasks)-1].ID)
	}
	page.Tasks = publicTasks(tasks)
	return page, nil
}

func pageSize(limit int) int {
	if limit < 1 || limit > DefaultPageSize {
		return DefaultPageSize
	}
	return limit
}

func publicTasks(tasks []internalrepo.Task) []moderation.ReviewTask {
	answer := make([]moderation.ReviewTask, 0, len(tasks))
	for _, task := range tasks {
		answer = append(answer, publicTask(task))
	}
	return answer
}
