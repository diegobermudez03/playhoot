package versions

import (
	"encoding/json"
	"errors"
	"fmt"
)

// QueueDomain names the versions queue: its table is
// play_versions_queue_tasks.
const QueueDomain = "play_versions"

// TaskRunBuild asks the build worker to build a version's newest queued
// revision. One task is left for each change applied, inside that change's
// own transaction; a task whose version has nothing queued any more does
// nothing, so running it again is always safe.
const TaskRunBuild = "run-build"

// RunBuildTask is the payload of a TaskRunBuild task: the version whose
// newest queued revision is to be built.
type RunBuildTask struct {
	VersionUUID string `json:"version_uuid"`
}

// DecodeRunBuildTask reads a TaskRunBuild payload; a payload without its
// version is one no retry can fix.
func DecodeRunBuildTask(payload []byte) (RunBuildTask, error) {
	var asked RunBuildTask
	if err := json.Unmarshal(payload, &asked); err != nil {
		return RunBuildTask{}, fmt.Errorf("reading a run-build task: %w", err)
	}
	if asked.VersionUUID == "" {
		return RunBuildTask{}, errors.New("a run-build task names its version")
	}
	return asked, nil
}
