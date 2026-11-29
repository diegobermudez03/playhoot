// Package gameauthoring groups the cross-domain reads of a game being
// authored: Game Management decides who may read it, Play holds the version
// being built.
package gameauthoring

import (
	"github.com/diegobermudez03/playhoot/play/versions"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/diegobermudez03/playhoot/game"
	"github.com/diegobermudez03/playhoot/identity"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/monitoring"
	"github.com/diegobermudez03/playhoot/play/runtime"
)

//go:generate mockgen -package=gameauthoring -destination=manager_mock_test.go . editableVersionFinder,draftReader,resourceLinkReader,gameSimulator,cardReader,templateFinder,templateCatalog,gameLister,userLimitReader

// editableVersionFinder is Game Management's decision of whether a user may
// edit, and so read, a game's version being built.
type editableVersionFinder interface {
	FindEditableVersion(ctx context.Context, gameUUID string, userUUID string) (game.EditableVersion, error)
}

// draftReader is Play's reads of a version being built.
type draftReader interface {
	ReadDraft(ctx context.Context, versionUUID string, revision int64, withContent bool) (versions.DraftSnapshot, error)
	ListRevisions(ctx context.Context, versionUUID string, before int64, limit int) ([]versions.DraftRevision, error)
	RevisionChanges(ctx context.Context, versionUUID string, since int64, upTo int64) (versions.DraftRevisionChanges, error)
	DiffRevisions(ctx context.Context, versionUUID string, from int64, to int64, onlyPath string) (versions.DraftRevisionDiff, error)
	ReadBuild(ctx context.Context, versionUUID string, revision int64, wait time.Duration) (versions.DraftBuild, error)
	LoadBuiltRevision(ctx context.Context, versionUUID string, revision int64) (versions.BuiltRevision, error)
}

// gameSimulator is the Runtime's simulation of a scenario on a game's
// backend script.
type gameSimulator interface {
	Simulate(ctx context.Context, owner string, script []byte, profile string, manifest versions.RuntimeManifest, scenario runtime.Scenario) (runtime.SimulationResult, error)
	ReadState(ctx context.Context, id string, owner string, atMs *int64, of string, path string) (runtime.SimulationStateRead, error)
}

// resourceLinkReader is Identity's view of the links to one resource.
type resourceLinkReader interface {
	ResourceLinkStatus(ctx context.Context, userUUID string, kind string, resourceID string) (identity.ResourceLinkStatus, error)
}

// cardReader is Game Management's card of a game, whose name a draft read
// shows.
type cardReader interface {
	ReadCard(ctx context.Context, ownerUUID string, gameUUID string) (game.CardRead, error)
}

// Manager composes the game-authoring reads. It owns no business entity.
type Manager struct {
	editions  editableVersionFinder
	drafts    draftReader
	links     resourceLinkReader
	simulator gameSimulator
	cards     cardReader
	templates templateFinder
	catalog   templateCatalog
	owners    gameOwnershipChecker
	versions  versionLister
	games     gameLister
	limits    userLimitReader
}

// New constructs a Manager from Game Management's edit authorization, card,
// game list and template catalog, Play's version being built and its version
// history, Identity's links an AI uses for a game, the Runtime's simulation
// and Plan's capacities.
func New(editions editableVersionFinder, drafts draftReader, links resourceLinkReader, simulator gameSimulator, cards cardReader, templates templateFinder, catalog templateCatalog, owners gameOwnershipChecker, versionHistory versionLister, games gameLister, limits userLimitReader) *Manager {
	return &Manager{editions: editions, drafts: drafts, links: links, simulator: simulator, cards: cards, templates: templates, catalog: catalog, owners: owners, versions: versionHistory, games: games, limits: limits}
}

// AILinkStatusRead is whether a game has a live link for an AI, set only
// when Access says the user owns the game (found or not_editable).
type AILinkStatusRead struct {
	Access game.EditableVersionOutcome
	Status identity.ResourceLinkStatus
}

// AILinkStatus says whether userUUID's game gameUUID has a live AI link.
func (m *Manager) AILinkStatus(ctx context.Context, userUUID string, gameUUID string) (AILinkStatusRead, error) {
	defer logging.Step(ctx, "composer.ai_link_status").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome == game.EditableVersionNotFound {
		return AILinkStatusRead{Access: editable.Outcome}, err
	}
	status, err := m.links.ResourceLinkStatus(ctx, userUUID, game.ResourceKind, gameUUID)
	if err != nil {
		return AILinkStatusRead{}, fmt.Errorf("reading the AI link: %s", err)
	}
	return AILinkStatusRead{Access: editable.Outcome, Status: status}, nil
}

// DraftRead is a read of a game's version being built: whether Game
// Management let the user read it (Access) and, only when it did, the
// revision read, or Missing when Play does not have the version yet (the
// orchestrator's EnsureDraft creates it).
type DraftRead struct {
	Access   game.EditableVersionOutcome
	Missing  bool
	Snapshot versions.DraftSnapshot
	// GameName is the name on the game's card.
	GameName string
}

// DraftRevisions is the list of revisions of a game's version being built,
// set only when Access is found and the version is not Missing in Play.
type DraftRevisions struct {
	Access    game.EditableVersionOutcome
	Missing   bool
	Revisions []versions.DraftRevision
}

// ReadDraft reads revision (0: the current one) of the version of gameUUID
// being built, with file contents when withContent. A revision past the
// current one returns versions.ErrDraftRevisionNotFound.
func (m *Manager) ReadDraft(ctx context.Context, userUUID string, gameUUID string, revision int64, withContent bool) (DraftRead, error) {
	defer logging.Step(ctx, "composer.read_draft").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftRead{Access: editable.Outcome}, err
	}
	snapshot, err := m.drafts.ReadDraft(ctx, editable.VersionUUID, revision, withContent)
	if errors.Is(err, versions.ErrDraftNotFound) {
		logging.LogFields(ctx, logging.Field("draft_missing", true))
		return DraftRead{Access: editable.Outcome, Missing: true}, nil
	}
	if err != nil {
		if errors.Is(err, versions.ErrDraftRevisionNotFound) {
			return DraftRead{}, err
		}
		return DraftRead{}, fmt.Errorf("reading the version being built: %s", err)
	}
	read, err := m.cards.ReadCard(ctx, userUUID, gameUUID)
	if err != nil {
		return DraftRead{}, fmt.Errorf("reading the game's card: %s", err)
	}
	return DraftRead{Access: editable.Outcome, Snapshot: snapshot, GameName: read.Card.Name}, nil
}

// ListDraftRevisions lists the revisions of the version of gameUUID being
// built numbered below before (from the current one when 0), newest first,
// at most limit.
func (m *Manager) ListDraftRevisions(ctx context.Context, userUUID string, gameUUID string, before int64, limit int) (DraftRevisions, error) {
	defer logging.Step(ctx, "composer.list_draft_revisions").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftRevisions{Access: editable.Outcome}, err
	}
	revisions, err := m.drafts.ListRevisions(ctx, editable.VersionUUID, before, limit)
	if errors.Is(err, versions.ErrDraftNotFound) {
		logging.LogFields(ctx, logging.Field("draft_missing", true))
		return DraftRevisions{Access: editable.Outcome, Missing: true}, nil
	}
	if err != nil {
		return DraftRevisions{}, fmt.Errorf("listing the revisions of the version being built: %s", err)
	}
	return DraftRevisions{Access: editable.Outcome, Revisions: revisions}, nil
}

// DraftChanges is what changed in a game's version being built between two
// revisions, set only when Access is found and the version is not Missing.
type DraftChanges struct {
	Access  game.EditableVersionOutcome
	Missing bool
	Changes versions.DraftRevisionChanges
}

// ReadDraftChanges reads the files of revision upTo (0: the current one) of
// the version of gameUUID being built and what changed since revision since
// (0: since the beginning). A revision it lacks returns
// versions.ErrDraftRevisionNotFound.
func (m *Manager) ReadDraftChanges(ctx context.Context, userUUID string, gameUUID string, since int64, upTo int64) (DraftChanges, error) {
	defer logging.Step(ctx, "composer.read_draft_changes").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftChanges{Access: editable.Outcome}, err
	}
	changes, err := m.drafts.RevisionChanges(ctx, editable.VersionUUID, since, upTo)
	if errors.Is(err, versions.ErrDraftNotFound) {
		logging.LogFields(ctx, logging.Field("draft_missing", true))
		return DraftChanges{Access: editable.Outcome, Missing: true}, nil
	}
	if err != nil {
		if errors.Is(err, versions.ErrDraftRevisionNotFound) {
			return DraftChanges{}, err
		}
		return DraftChanges{}, fmt.Errorf("reading the changes of the version being built: %s", err)
	}
	return DraftChanges{Access: editable.Outcome, Changes: changes}, nil
}

// DraftDiff compares two revisions of a game's version being built, set only
// when Access is found and the version is not Missing.
type DraftDiff struct {
	Access  game.EditableVersionOutcome
	Missing bool
	Diff    versions.DraftRevisionDiff
}

// ReadDraftDiff compares revision from (0: the empty project) with revision
// to (0: the current one) of the version of gameUUID being built, only
// onlyPath when set. A revision it lacks returns
// versions.ErrDraftRevisionNotFound.
func (m *Manager) ReadDraftDiff(ctx context.Context, userUUID string, gameUUID string, from int64, to int64, onlyPath string) (DraftDiff, error) {
	defer logging.Step(ctx, "composer.read_draft_diff").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftDiff{Access: editable.Outcome}, err
	}
	diff, err := m.drafts.DiffRevisions(ctx, editable.VersionUUID, from, to, onlyPath)
	if errors.Is(err, versions.ErrDraftNotFound) {
		logging.LogFields(ctx, logging.Field("draft_missing", true))
		return DraftDiff{Access: editable.Outcome, Missing: true}, nil
	}
	if err != nil {
		if errors.Is(err, versions.ErrDraftRevisionNotFound) {
			return DraftDiff{}, err
		}
		return DraftDiff{}, fmt.Errorf("comparing revisions of the version being built: %s", err)
	}
	return DraftDiff{Access: editable.Outcome, Diff: diff}, nil
}

// DraftBuildRead is a read of one revision's build of a game's version being
// built, set only when Access is found and the version is not Missing.
type DraftBuildRead struct {
	Access  game.EditableVersionOutcome
	Missing bool
	Build   versions.DraftBuild
}

// ReadDraftBuild reads the build of revision (0: the current one) of the
// version of gameUUID being built, waiting up to wait for it to end. A
// revision without a build returns versions.ErrDraftBuildNotFound.
func (m *Manager) ReadDraftBuild(ctx context.Context, userUUID string, gameUUID string, revision int64, wait time.Duration) (DraftBuildRead, error) {
	defer logging.Step(ctx, "composer.read_draft_build").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftBuildRead{Access: editable.Outcome}, err
	}
	read, err := m.drafts.ReadBuild(ctx, editable.VersionUUID, revision, wait)
	if errors.Is(err, versions.ErrDraftNotFound) {
		logging.LogFields(ctx, logging.Field("draft_missing", true))
		return DraftBuildRead{Access: editable.Outcome, Missing: true}, nil
	}
	if err != nil {
		if errors.Is(err, versions.ErrDraftBuildNotFound) {
			return DraftBuildRead{}, err
		}
		return DraftBuildRead{}, fmt.Errorf("reading the build of the version being built: %s", err)
	}
	return DraftBuildRead{Access: editable.Outcome, Build: read}, nil
}

// DraftSimulation is a simulation of a scenario on a revision of a game's
// version being built, set only when Access is found and the version is not
// Missing: the revision's build status, and the result only when Ready.
type DraftSimulation struct {
	Access      game.EditableVersionOutcome
	Missing     bool
	Revision    int64
	BuildStatus versions.DraftBuildStatus
	Ready       bool
	// ToolchainVersion is the toolchain that built the revision, when known.
	ToolchainVersion string
	Result           runtime.SimulationResult
}

// SimulateDraft plays scenario on the build of revision (0: the current one)
// of the version of gameUUID being built. A revision without a build returns
// versions.ErrDraftBuildNotFound; one whose build did not succeed is not
// Ready.
func (m *Manager) SimulateDraft(ctx context.Context, userUUID string, gameUUID string, revision int64, scenario runtime.Scenario) (DraftSimulation, error) {
	defer logging.Step(ctx, "composer.simulate_draft").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftSimulation{Access: editable.Outcome}, err
	}
	built, err := m.drafts.LoadBuiltRevision(ctx, editable.VersionUUID, revision)
	if errors.Is(err, versions.ErrDraftNotFound) {
		logging.LogFields(ctx, logging.Field("draft_missing", true))
		return DraftSimulation{Access: editable.Outcome, Missing: true}, nil
	}
	if err != nil {
		if errors.Is(err, versions.ErrDraftBuildNotFound) {
			return DraftSimulation{}, err
		}
		return DraftSimulation{}, fmt.Errorf("loading the build to simulate: %s", err)
	}
	read := DraftSimulation{Access: editable.Outcome, Revision: built.Revision, BuildStatus: built.BuildStatus, Ready: built.Ready, ToolchainVersion: built.ToolchainVersion}
	if !built.Ready {
		return read, nil
	}
	read.Result, err = m.simulate(ctx, editable.VersionUUID, built, scenario)
	if err != nil {
		return DraftSimulation{}, err
	}
	return read, nil
}

// simulate plays scenario on built, keeping the result for the version.
func (m *Manager) simulate(ctx context.Context, versionUUID string, built versions.BuiltRevision, scenario runtime.Scenario) (runtime.SimulationResult, error) {
	result, err := m.simulator.Simulate(ctx, versionUUID, built.Script, built.ScriptProfile, built.Manifest, scenario)
	if err != nil {
		if errors.Is(err, runtime.ErrSimulationsBusy) {
			return runtime.SimulationResult{}, err
		}
		return runtime.SimulationResult{}, fmt.Errorf("simulating: %s", err)
	}
	return result, nil
}

// MaxSavedScenarios is how many saved scenarios one run of them all plays;
// the rest, by path, are listed as skipped.
const MaxSavedScenarios = 10

// SavedScenarioRun is one saved scenario played: Diagnostics when its file is
// not a valid scenario document (then it did not run), its Result otherwise
// (an invalid outcome included).
type SavedScenarioRun struct {
	Path        string
	Diagnostics []runtime.SimulationDiagnostic
	Result      runtime.SimulationResult
}

// DraftSavedSimulations is a run of the scenarios saved in a revision of a
// game's version being built, set only when Access is found, the version is
// not Missing and the build is Ready; NotFound when the path asked for is
// not a saved scenario.
type DraftSavedSimulations struct {
	Access           game.EditableVersionOutcome
	Missing          bool
	Revision         int64
	BuildStatus      versions.DraftBuildStatus
	Ready            bool
	ToolchainVersion string
	NotFound         bool
	Runs             []SavedScenarioRun
	Skipped          []string
}

// SimulateSavedScenarios plays the scenarios saved under scenarios/ in
// revision (0: the current one) of the version of gameUUID being built, on
// that revision's build: the one at path, or every one (by path, at most
// MaxSavedScenarios) when path is empty.
func (m *Manager) SimulateSavedScenarios(ctx context.Context, userUUID string, gameUUID string, revision int64, path string) (DraftSavedSimulations, error) {
	defer logging.Step(ctx, "composer.simulate_saved_scenarios").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftSavedSimulations{Access: editable.Outcome}, err
	}
	built, err := m.drafts.LoadBuiltRevision(ctx, editable.VersionUUID, revision)
	if errors.Is(err, versions.ErrDraftNotFound) {
		logging.LogFields(ctx, logging.Field("draft_missing", true))
		return DraftSavedSimulations{Access: editable.Outcome, Missing: true}, nil
	}
	if err != nil {
		if errors.Is(err, versions.ErrDraftBuildNotFound) {
			return DraftSavedSimulations{}, err
		}
		return DraftSavedSimulations{}, fmt.Errorf("loading the build to simulate: %s", err)
	}
	read := DraftSavedSimulations{Access: editable.Outcome, Revision: built.Revision, BuildStatus: built.BuildStatus, Ready: built.Ready, ToolchainVersion: built.ToolchainVersion}
	if !built.Ready {
		return read, nil
	}
	// The scenarios of the very revision the build is of.
	snapshot, err := m.drafts.ReadDraft(ctx, editable.VersionUUID, built.Revision, true)
	if err != nil {
		return DraftSavedSimulations{}, fmt.Errorf("reading the saved scenarios: %s", err)
	}
	saved := savedScenarios(snapshot.Files)
	if path != "" {
		content, found := saved[path]
		if !found {
			read.NotFound = true
			return read, nil
		}
		saved = map[string]string{path: content}
	}
	paths := make([]string, 0, len(saved))
	for savedPath := range saved {
		paths = append(paths, savedPath)
	}
	sort.Strings(paths)
	if len(paths) > MaxSavedScenarios {
		read.Skipped = paths[MaxSavedScenarios:]
		paths = paths[:MaxSavedScenarios]
	}
	for _, savedPath := range paths {
		run := SavedScenarioRun{Path: savedPath}
		scenario, diagnostics := runtime.DecodeScenario([]byte(saved[savedPath]))
		if len(diagnostics) > 0 {
			run.Diagnostics = diagnostics
		} else if run.Result, err = m.simulate(ctx, editable.VersionUUID, built, scenario); err != nil {
			return DraftSavedSimulations{}, err
		}
		read.Runs = append(read.Runs, run)
	}
	logging.LogFields(ctx, logging.Field("saved_scenarios_run", len(read.Runs)), logging.Field("saved_scenarios_skipped", len(read.Skipped)))
	return read, nil
}

// savedScenarios are the contents of the scenario files among files, by
// path.
func savedScenarios(files []versions.DraftFile) map[string]string {
	saved := map[string]string{}
	for _, file := range files {
		if strings.HasPrefix(file.Path, "scenarios/") && strings.HasSuffix(file.Path, ".json") && file.Content != nil {
			saved[file.Path] = *file.Content
		}
	}
	return saved
}

// DraftSimulationState is one value of a kept simulation result of a
// game's version being built, set only when Access is found.
type DraftSimulationState struct {
	Access game.EditableVersionOutcome
	Read   runtime.SimulationStateRead
}

// ReadSimulationState reads one value of the kept simulation result id of
// the version of gameUUID being built: at path of the global state or a
// participant's view (of), in the observation for atMs (nil: the final
// one). An unknown or expired result returns
// runtime.ErrSimulationResultNotFound.
func (m *Manager) ReadSimulationState(ctx context.Context, userUUID string, gameUUID string, id string, atMs *int64, of string, path string) (DraftSimulationState, error) {
	defer logging.Step(ctx, "composer.read_simulation_state").Close()

	editable, err := m.editableVersion(ctx, gameUUID, userUUID)
	if err != nil || editable.Outcome != game.EditableVersionFound {
		return DraftSimulationState{Access: editable.Outcome}, err
	}
	read, err := m.simulator.ReadState(ctx, id, editable.VersionUUID, atMs, of, path)
	if err != nil {
		if errors.Is(err, runtime.ErrSimulationResultNotFound) {
			return DraftSimulationState{}, err
		}
		return DraftSimulationState{}, fmt.Errorf("reading a simulation's state: %s", err)
	}
	return DraftSimulationState{Access: editable.Outcome, Read: read}, nil
}

// editableVersion asks Game Management for the version userUUID may read. A
// found outcome without a version, or an unknown outcome, is broken data.
func (m *Manager) editableVersion(ctx context.Context, gameUUID string, userUUID string) (game.EditableVersion, error) {
	editable, err := m.editions.FindEditableVersion(ctx, gameUUID, userUUID)
	if err != nil {
		return game.EditableVersion{}, fmt.Errorf("finding the editable version: %s", err)
	}
	logging.LogFields(ctx, logging.Field("edit_access", string(editable.Outcome)))
	switch editable.Outcome {
	case game.EditableVersionFound:
		if editable.VersionUUID == "" {
			monitoring.Alert(ctx, "game management found an editable version without its uuid")
			return game.EditableVersion{}, fmt.Errorf("game %s has an editable version without uuid", gameUUID)
		}
	case game.EditableVersionNotFound, game.EditableVersionNotEditable:
	default:
		monitoring.Alert(ctx, "game management answered an unknown editable version outcome")
		return game.EditableVersion{}, fmt.Errorf("unknown editable version outcome %q", editable.Outcome)
	}
	return editable, nil
}
