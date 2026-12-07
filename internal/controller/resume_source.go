package controller

import (
	"context"
	"fmt"

	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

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
