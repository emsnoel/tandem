package controller

// Resuming a run. A run that stopped part way is archived, and a new run of
// the same plan starts at a task that still needs work. The new run carries
// accepted tasks whose specs and dependencies still hold. Its task rows name
// the accepted attempts, so their check, review and waivers are the same evidence,
// and a teardown signs them off on it. Nothing is carried unless that evidence
// still holds, and the checkout holds exactly the files the earlier run left.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/emsnoel/tandem/internal/artifact"
	"github.com/emsnoel/tandem/internal/plan"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// ResumeLatest asks Start to resume the most recently archived run of the plan.
const ResumeLatest = "latest"

// ErrCannotResume: the run asked for cannot be resumed. Nothing was created,
// and the message says why and what to do.
var ErrCannotResume = errors.New("cannot resume")

// resumePoint is what a new run takes from the run it resumes.
type resumePoint struct {
	// From is the run resumed.
	From string
	// Accepted maps each carried task to its accepted attempt.
	Accepted map[string]string
	// Rebuilt lists tasks whose specs changed, in plan order.
	Rebuilt []string
	// Repair, when set, is the attempt whose open findings the first attempt
	// of the new run is given, as a repair would be.
	Repair *workflow.Attempt
	// FindingsNote explains why the new run dropped open findings, if any.
	FindingsNote string
}

// resumeRules are the parts of the new run's configuration that decide
// whether the carried evidence counts.
type resumeRules struct {
	CheckCommand        string
	RequireVerification bool
}

func cannotResume(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrCannotResume}, a...)...)
}

// applyResume carries into tasks what the run req.ResumeFrom names, and
// returns the note the new run's first attempt opens with. Without
// req.ResumeFrom it changes nothing. It runs before anything is created, so a
// refusal leaves nothing behind.
func (c *Controller) applyResume(ctx context.Context, req StartRequest, resolvedPlanPath, planHash, tree, policyHash string, tasks []state.TaskRow) (resumePoint, repairContext, error) {
	if req.ResumeFrom == "" {
		return resumePoint{}, repairContext{}, nil
	}
	rules := resumeRules{CheckCommand: req.CheckCommand, RequireVerification: policyHash != ""}
	rp, err := c.planResume(ctx, req.ResumeFrom, resolvedPlanPath, planHash, tree, tasks, rules)
	if err != nil {
		return rp, repairContext{}, err
	}
	for i := range tasks {
		tasks[i].AcceptedAttemptID = rp.Accepted[tasks[i].ID]
	}
	var notes []string
	if rp.FindingsNote != "" {
		notes = append(notes, rp.FindingsNote)
	}
	var rc repairContext
	for _, t := range tasks {
		if slices.Contains(rp.Rebuilt, t.ID) {
			notes = append(notes, fmt.Sprintf("Task %d (%s) is built again: its text changed since run %s.", t.Ordinal, t.ID, rp.From))
		}
	}
	if rp.Repair != nil {
		rc, err = c.resumeRepair(ctx, rp.From, *rp.Repair, slices.Contains(rp.Rebuilt, rp.Repair.TaskID))
		if err != nil {
			return rp, rc, err
		}
		notes = append(notes, rc.Note)
	}
	rc.Note = strings.Join(notes, "\n")
	return rp, rc, nil
}

// planResume decides what a new run of the plan with planHash takes from the
// run named by from (ResumeLatest or a run id), given tree, the checkout as it
// is now, and tasks, the new run's tasks. It writes nothing.
func (c *Controller) planResume(ctx context.Context, from, planPath, planHash, tree string, tasks []state.TaskRow, rules resumeRules) (resumePoint, error) {
	old, oldCfg, err := c.resumeSource(ctx, from, planPath, planHash)
	if err != nil {
		return resumePoint{}, err
	}
	if oldCfg.CheckCommand != rules.CheckCommand {
		return resumePoint{}, cannotResume("run %s checked its work with %q and this run would check it with %q, so its checks do not count here. Set check_command back, or hand off without --resume to start at task 1",
			old.ID, oldCfg.CheckCommand, rules.CheckCommand)
	}
	oldTasks, byID, err := c.resumeTasks(ctx, old.ID)
	if err != nil {
		return resumePoint{}, err
	}
	obs := workflow.Observed{NoCheckPolicy: rules.CheckCommand == "", RequireVerification: rules.RequireVerification}
	rp := resumePoint{From: old.ID, Accepted: map[string]string{}}
	carried := carryableTasks(tasks, byID)
	newTasks := make(map[string]state.TaskRow, len(tasks))
	for _, t := range tasks {
		newTasks[t.ID] = t
		if ot, ok := byID[t.ID]; ok && ot.SpecHash != t.SpecHash {
			rp.Rebuilt = append(rp.Rebuilt, t.ID)
		}
	}
	// The last acceptance describes the old tree even if its task is rebuilt.
	var last *workflow.Attempt
	for _, t := range oldTasks {
		if t.AcceptedAttemptID == "" {
			continue
		}
		att, err := c.d.State.GetAttempt(ctx, t.AcceptedAttemptID)
		if err != nil {
			return resumePoint{}, err
		}
		if att.AcceptedMS == nil || att.TaskID != t.ID {
			return resumePoint{}, cannotResume("task %s of run %s names attempt %s, which was not accepted for it", t.ID, old.ID, att.ID)
		}
		if carried[t.ID] {
			if err := c.checkCarriedEvidence(ctx, old.ID, att, obs); err != nil {
				return resumePoint{}, err
			}
			rp.Accepted[t.ID] = att.ID
		}
		if last == nil || *att.AcceptedMS > *last.AcceptedMS {
			last = &att
		}
	}
	if len(rp.Accepted) == len(tasks) {
		return resumePoint{}, cannotResume("run %s accepted every task of the plan, so nothing is left to build", old.ID)
	}
	open, err := c.openFindings(ctx, old.ID, oldTasks)
	if err != nil {
		return resumePoint{}, err
	}
	if open != nil {
		task, exists := newTasks[open.TaskID]
		var reason string
		switch {
		case !exists:
			reason = "its task was removed from the plan"
		case !ready(task, carried):
			reason = "a task it depends on is built again"
		}
		if reason != "" {
			rp.FindingsNote = fmt.Sprintf("The findings of attempt %d of %s were dropped because %s.", open.Ordinal, open.TaskID, reason)
		}
		if open.EndSnapshotHash == tree {
			if reason == "" {
				rp.Repair = open
			} else {
				rp.FindingsNote += fmt.Sprintf("\nThe tree holds attempt %d's work, which was not accepted.", open.Ordinal)
			}
			return rp, nil
		}
	}
	switch {
	case last != nil && last.EndSnapshotHash == tree:
		return rp, nil
	case last == nil && open == nil:
		return resumePoint{}, cannotResume("run %s accepted no task and left no review findings to carry, so there is nothing to resume. Hand off without --resume to start at task 1", old.ID)
	}
	var left string
	if last != nil {
		left = fmt.Sprintf("the tree %s was accepted on", last.TaskID)
	}
	if open != nil {
		if left != "" {
			left += ", and from "
		}
		left += fmt.Sprintf("the tree attempt %d of %s left for repair", open.Ordinal, open.TaskID)
	}
	return resumePoint{}, cannotResume("the files in the checkout are not the ones run %s left: they differ from %s. git status shows what changed. Put the files back as the run left them, or hand off without --resume to start at task 1",
		old.ID, left)
}

func (c *Controller) resumeTasks(ctx context.Context, runID string) ([]state.TaskRow, map[string]state.TaskRow, error) {
	tasks, err := c.d.State.RunTasks(ctx, runID)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]state.TaskRow, len(tasks))
	for _, task := range tasks {
		byID[task.ID] = task
	}
	return tasks, byID, nil
}

// ResumeAccepted previews which task specs the selected archive can carry from
// the plan returned by ReadPlanFile.
// Start still checks the checkout, configuration and acceptance evidence.
func ResumeAccepted(ctx context.Context, st *state.Store, art *artifact.Store, from string, file PlanFile) ([]string, error) {
	imp := plan.Import(string(file.Contents))
	if err := imp.Err(); err != nil {
		return nil, err
	}
	if from == ResumeLatest {
		active, _, err := st.Report(ctx, st.CheckoutID())
		if err != nil {
			return nil, err
		}
		// A handoff may archive the active run after review. Review every
		// task when that can change the source.
		if active != nil {
			return nil, nil
		}
	}
	c := &Controller{d: Dependencies{State: st, Artifacts: art}}
	old, _, err := c.resumeSource(ctx, from, file.ResolvedPath, imp.PlanHash)
	if errors.Is(err, ErrCannotResume) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_, oldTasks, err := c.resumeTasks(ctx, old.ID)
	if err != nil {
		return nil, err
	}
	tasks := make([]state.TaskRow, 0, len(imp.Specs))
	for _, spec := range imp.Specs {
		tasks = append(tasks, state.TaskRow{ID: spec.ID, SpecHash: plan.Hash(string(encode(spec))), DependsOn: spec.DependsOn})
	}
	carried := carryableTasks(tasks, oldTasks)
	var accepted []string
	for _, task := range tasks {
		if carried[task.ID] {
			accepted = append(accepted, task.ID)
		}
	}
	return accepted, nil
}

// carryableTasks closes matching old acceptances over the new dependencies.
// A dependency can appear later in the plan, so one pass may not find them all.
func carryableTasks(tasks []state.TaskRow, oldTasks map[string]state.TaskRow) map[string]bool {
	carried := make(map[string]bool)
	for {
		before := len(carried)
		for _, t := range tasks {
			old := oldTasks[t.ID]
			if old.AcceptedAttemptID != "" && old.SpecHash == t.SpecHash && ready(t, carried) {
				carried[t.ID] = true
			}
		}
		if len(carried) == before {
			return carried
		}
	}
}

// PlanFile holds the path shown to users and the resolved path used for resume.
type PlanFile struct {
	Path         string
	ResolvedPath string
	Contents     []byte
}

// ReadPlanFile opens the supplied path before resolving its resume identity.
// The kernel handles symlinks and permissions along the original path, and
// the contents come from the same file descriptor used to verify the identity.
func ReadPlanFile(path string) (PlanFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return PlanFile{}, err
	}
	defer f.Close()

	resolved, err := resolvedPlanPath(f)
	if err != nil {
		return PlanFile{}, err
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return PlanFile{}, err
	}
	if slices.Contains(strings.Split(path, string(filepath.Separator)), "..") {
		path = resolved
	} else if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return PlanFile{}, err
		}
		path = filepath.Join(cwd, path)
	}
	return PlanFile{Path: filepath.Clean(path), ResolvedPath: resolved, Contents: raw}, nil
}

func resolvedPlanPath(f *os.File) (string, error) {
	resolved, err := openedPlanPath(f)
	if err != nil {
		return "", fmt.Errorf("resolve opened plan %q: %w", f.Name(), err)
	}
	// Check for a stale or retargeted path without following a replacement
	// symlink at the resolved name.
	opened, err := f.Stat()
	if err != nil {
		return "", err
	}
	if current, err := os.Lstat(resolved); err != nil || !os.SameFile(opened, current) {
		return "", fmt.Errorf("opened plan %q no longer matches its resolved path %q", f.Name(), resolved)
	}
	return resolved, nil
}

func (cfg runConfig) resumePlanPath() string {
	if cfg.ResolvedPlanPath != "" {
		return cfg.ResolvedPlanPath
	}
	// Older configurations only have PlanPath. Use it literally since an
	// alias can have changed since the run started.
	return cfg.PlanPath
}

// resumeSource finds the archived run named by from and reads its configuration.
func (c *Controller) resumeSource(ctx context.Context, from, planPath, planHash string) (state.Run, runConfig, error) {
	id := from
	if from == ResumeLatest {
		ids, err := c.d.State.ArchivedRunIDs(ctx)
		if err != nil {
			return state.Run{}, runConfig{}, err
		}
		for _, archivedID := range ids {
			old, err := c.d.State.GetRun(ctx, archivedID)
			if err != nil {
				return state.Run{}, runConfig{}, err
			}
			cfg, err := c.config(ctx, old)
			if err != nil {
				return state.Run{}, runConfig{}, err
			}
			if cfg.resumePlanPath() == planPath {
				return old, cfg, nil
			}
		}
		found, ok, err := c.d.State.LatestArchivedRun(ctx, planHash)
		if err != nil {
			return state.Run{}, runConfig{}, err
		}
		if !ok {
			return state.Run{}, runConfig{}, cannotResume("this checkout has no archived run of this plan file or plan content. A stopped run is archived with tandem state archive; tandem-pause-note prints the steps. Hand off without --resume to start at task 1")
		}
		id = found
	} else if !idPattern.MatchString(from) {
		return state.Run{}, runConfig{}, cannotResume("%q is not a run id; give the 32 characters tandem build status prints, or %s", from, ResumeLatest)
	}
	old, err := c.d.State.GetRun(ctx, id)
	if err != nil {
		return state.Run{}, runConfig{}, cannotResume("there is no run %s in this checkout", id)
	}
	if old.State != "archived" {
		return state.Run{}, runConfig{}, cannotResume("run %s is %s, and only an archived run can be resumed. Stop it and archive it first; tandem-pause-note prints the steps", old.ID, old.State)
	}
	cfg, err := c.config(ctx, old)
	if err != nil {
		return state.Run{}, runConfig{}, err
	}
	if old.PlanHash != planHash && cfg.resumePlanPath() != planPath {
		return state.Run{}, runConfig{}, cannotResume("run %s built another plan file with different content. Hand off without --resume to start at task 1", old.ID)
	}
	return old, cfg, nil
}

// checkCarriedEvidence checks the new run's acceptance rules and verifies that
// the patch and tree the attempt was accepted on are intact.
func (c *Controller) checkCarriedEvidence(ctx context.Context, from string, att workflow.Attempt, obs workflow.Observed) error {
	f, err := c.d.State.AcceptanceFacts(ctx, att, obs)
	if err != nil {
		return err
	}
	if unmet := workflow.Unmet(att, f); len(unmet) > 0 {
		return cannotResume("task %s of run %s no longer has the evidence that accepted it: it lacks %v", att.TaskID, from, unmet)
	}
	for _, h := range []string{att.PatchHash, att.EndSnapshotHash} {
		if _, err := c.d.Artifacts.Read(ctx, h, 0, 1); err != nil {
			return cannotResume("the patch or tree that accepted task %s of run %s is missing or damaged: %v", att.TaskID, from, err)
		}
	}
	return nil
}

// openFindings is the attempt of the task run stopped on whose failed check
// or requested changes were still open: the latest attempt of that task that
// handed back, when its check failed or its review did not pass. Nil when
// there is none.
func (c *Controller) openFindings(ctx context.Context, run string, tasks []state.TaskRow) (*workflow.Attempt, error) {
	for _, t := range tasks {
		if t.AcceptedAttemptID != "" {
			continue
		}
		as, err := c.d.State.TaskAttempts(ctx, run, t.ID)
		if err != nil {
			return nil, err
		}
		if len(as) == 0 {
			continue
		}
		for i := len(as) - 1; i >= 0; i-- {
			a := as[i]
			if a.EndSnapshotHash == "" {
				continue
			}
			if a.Check == workflow.CheckFailed || a.Review == workflow.ReviewChangesRequested || a.Review == workflow.ReviewFailed {
				return &a, nil
			}
			break
		}
		return nil, nil
	}
	return nil, nil
}

// resumeRepair is the note the first attempt of a resumed run opens with when
// the task it resumes was waiting on a repair.
func (c *Controller) resumeRepair(ctx context.Context, from string, parent workflow.Attempt, rebuilt bool) (repairContext, error) {
	lead := fmt.Sprintf("This task resumes run %s, which stopped while the task was being repaired. The reviewer asked for changes to attempt %d of that run; its work is still in the tree. This is a fresh conversation: fix what the reviewer found, starting from what follows.",
		from, parent.Ordinal)
	if parent.Check == workflow.CheckFailed {
		lead = fmt.Sprintf("This task resumes run %s, which stopped while the task was being repaired. The check failed on attempt %d of that run; its work is still in the tree. This is a fresh conversation: make the check pass, starting from what follows.",
			from, parent.Ordinal)
	}
	if rebuilt {
		lead += " The task's text changed since that attempt."
	}
	return c.repairNote(ctx, parent, lead+keepCheckPassing(parent))
}
