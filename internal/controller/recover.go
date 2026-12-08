package controller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/emsnoel/tandem/internal/plan"
	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// Stop records the intent to stop. It needs no lease: it persists a cancel
// event, which moves the run to stopping and queues a cancel message. Nothing
// is released until the writer is observed to have terminated.
func (c *Controller) Stop(ctx context.Context, runID string) error {
	return c.stop(ctx, runID, false)
}

// StopPaused requests a stop only while the run is paused. A stop that is
// already underway or complete needs no new request.
func (c *Controller) StopPaused(ctx context.Context, runID string) error {
	return c.stop(ctx, runID, true)
}

func (c *Controller) stop(ctx context.Context, runID string, pausedOnly bool) error {
	run, cfg, err := c.load(ctx, runID)
	if err != nil {
		return err
	}
	if pausedOnly {
		// ApplyWith checks this same run version before it records the stop.
		switch {
		case run.State == "stopping" || (run.State == "paused" && run.PauseCode == pauseStopped):
			return nil
		case run.State == "running":
			return fmt.Errorf("run %s is still running. Stop it with tandem build stop, then run this again.", runID)
		case run.State != "paused":
			return fmt.Errorf("%w: run %s is %s; only a paused run can be stopped here", workflow.ErrInvalidTransition, runID, run.State)
		}
	}
	if run.State == "finished" {
		return nil
	}
	msg, err := c.put(ctx, "[tandem] The run was stopped. Stop what you are doing and leave the tree as it is. Do not hand anything back.\n")
	if err != nil {
		return err
	}
	// A repeated stop is a replay and harmless. A run that was stopping and then
	// paused for another reason gets a new stop keyed by its version, so its open
	// job cannot block the archive.
	stopID := derive(runID, "stop")
	if run.State == "paused" && run.PauseCode != pauseStopped {
		stopID = derive(runID, "stop", strconv.FormatInt(run.Version, 10))
	}
	_, err = c.d.State.ApplyWith(ctx, workflow.Event{ID: stopID, RunID: runID, Kind: workflow.EventStopRequested,
		PayloadHash: msg, ExpectedVersion: run.Version}, c.observed(ctx, run, cfg))
	if errors.Is(err, workflow.ErrConflict) {
		// A stop already recorded, issued at an older run version, is a replay.
		if again, gerr := c.d.State.GetRun(ctx, runID); gerr == nil && again.State == "stopping" {
			err = nil
		}
	}
	if err != nil {
		return err
	}
	return c.collectAfter(ctx, runID)
}

// tickStopping delivers the cancel message to a builder still at a task of
// the run, and, once the builder is observed to have stopped, releases the
// writer. A builder at no task gets no message. While it is still running, or its state
// is unknown, the lease stays held and nothing new starts.
func (c *Controller) tickStopping(ctx context.Context, run state.Run, cfg runConfig) error {
	if _, err := c.d.State.CancelPendingEffects(ctx, run.ID, []string{workflow.EffectBuilderDispatch, effectReviewPrompt, effectFeatureReviewPrompt, effectNotify, effectRecoveryDecision}); err != nil {
		return err
	}
	quiet, err := c.writerQuiet(ctx, run)
	if err != nil {
		return err
	}
	if quiet {
		// A builder that holds no task of the run has nothing to stop. The
		// message would start a turn, so it would read as working (#128).
		if _, err := c.d.State.CancelPendingEffects(ctx, run.ID, []string{workflow.EffectCancel}); err != nil {
			return err
		}
	} else {
		if err := c.deliver(ctx, run, cfg, []string{workflow.EffectCancel}); err != nil {
			return err
		}
		if quiet, err = c.writerQuiet(ctx, run); err != nil || !quiet {
			return err
		}
	}
	if err := c.cancelDeliveriesToDiscontinued(ctx, run, cfg); err != nil {
		return err
	}
	// The builder is seen to have stopped, so the job it was doing is over.
	if err := c.d.State.SettleBuilderJobs(ctx, run.ID, true); err != nil {
		return err
	}
	if err := c.d.State.ReleaseLease(ctx, run.CheckoutID, c.owner, c.fence(run.CheckoutID)); err != nil {
		return err
	}
	return c.d.State.SetRunState(ctx, run.ID, "paused", pauseStopped)
}

// writerQuiet reports whether no agent is still working for the run: every
// prompt that was sent is observed to have completed or stopped.
func (c *Controller) writerQuiet(ctx context.Context, run state.Run) (bool, error) {
	effects, err := c.d.State.RunEffects(ctx, run.ID)
	if err != nil {
		return false, err
	}
	for _, e := range effects {
		if e.Kind != workflow.EffectBuilderDispatch {
			continue
		}
		switch e.State {
		case "delivering", "acknowledged", "delivery_unknown":
			obs, err := c.d.Transport.Observe(ctx, e.ID)
			if err != nil {
				return false, err
			}
			if obs.State != runner.ObsCompleted && obs.State != runner.ObsStopped {
				return false, nil
			}
		}
	}
	return true, nil
}

// ErrPlanChanged: the plan file is not the plan the run started with. A resume
// does not guess which tasks of the old plan are which in the new one; it stops
// until a person reconciles them.
var ErrPlanChanged = errors.New("the plan changed since the run started")

// checkPlan compares the plan file with the plan the run was started from. It
// runs when a run is resumed, not on every tick: a planner may tick boxes in the
// plan while it runs. A mismatch pauses a running run before anything is sent,
// and a run paused for it continues only once the same bytes are back.
func (c *Controller) checkPlan(ctx context.Context, run state.Run) error {
	if run.State == "stopping" {
		return nil // a stop is never held up by the plan
	}
	cfg, err := c.config(ctx, run)
	if err != nil {
		return err
	}
	raw, rerr := os.ReadFile(cfg.PlanPath)
	if rerr == nil && plan.Hash(string(raw)) == run.PlanHash {
		if run.State == "paused" && run.PauseCode == pausePlanChanged {
			return c.d.State.SetRunState(ctx, run.ID, "running", "")
		}
		return nil
	}
	if run.State == "running" {
		if err := c.d.State.SetRunState(ctx, run.ID, "paused", pausePlanChanged); err != nil {
			return err
		}
	}
	now := "cannot be read: " + fmt.Sprint(rerr)
	if rerr == nil {
		now = "now hashes to " + plan.Hash(string(raw))[:12]
	}
	return fmt.Errorf("%w: the plan at %s %s, but run %s started from %s. No prompt was sent. Restore the plan file to continue, or reconcile the run with its new plan explicitly: tasks are never matched by title or position",
		ErrPlanChanged, cfg.PlanPath, now, run.ID, run.PlanHash[:12])
}
