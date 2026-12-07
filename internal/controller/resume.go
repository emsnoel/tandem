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
	// FeatureBase is the original feature review base, if the run set one.
	FeatureBase string
	// FeatureBaseCarried is the original run's list of tasks built before
	// FeatureBase.
	FeatureBaseCarried []string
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
	rp := resumePoint{From: old.ID, FeatureBase: oldCfg.FeatureBase, FeatureBaseCarried: oldCfg.FeatureBaseCarried, Accepted: map[string]string{}}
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
