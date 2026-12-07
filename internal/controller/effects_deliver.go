package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// advanceRun runs after an acceptance. The next task is started by drive; here
// the final notice is queued once every task is accepted.
func (c *Controller) advanceRun(ctx context.Context, run state.Run, cfg runConfig, eff workflow.Effect) error {
	tasks, err := c.d.State.RunTasks(ctx, run.ID)
	if err != nil {
		return err
	}
	var done []string
	for _, t := range tasks {
		if t.AcceptedAttemptID == "" {
			return nil
		}
		done = append(done, t.ID)
	}
	review, err := c.wantsFeatureReview(ctx, run, cfg)
	if err != nil {
		return err
	}
	if review {
		return c.queueFeatureReview(ctx, run, cfg, eff, len(done))
	}
	return c.queueFinalNotice(ctx, run.ID, eff.ID, done)
}

// queueFinalNotice queues the notice to the planner whose delivery finishes the
// run. It derives from parentID, so repeating it adds nothing.
func (c *Controller) queueFinalNotice(ctx context.Context, runID, parentID string, taskIDs []string) error {
	msg, err := c.put(ctx, fmt.Sprintf("[build] All %d tasks of the plan are accepted: %s.\nRun %s is finished. Read the work, then close the session.\n", len(taskIDs), strings.Join(taskIDs, ", "), runID))
	if err != nil {
		return err
	}
	_, err = c.d.State.InsertDerivedEffect(ctx, parentID, effectNotify, msg)
	return err
}

// deliver sends at most one external effect and reacts to what happened.
func (c *Controller) deliver(ctx context.Context, run state.Run, cfg runConfig, kinds []string) error {
	d := &runner.Deliverer{Store: c.d.State, Transport: c.d.Transport, Artifacts: c.d.Artifacts, Owner: c.owner, RunID: run.ID,
		AgentKind: cfg.BuilderKind, Kinds: kinds, Target: cfg.agentFor}
	register := c.registerLaunch(run, cfg)
	d.BeforeSend = func(ctx context.Context, eff workflow.Effect, delivery runner.Delivery) error {
		if eff.Kind == workflow.EffectBuilderDispatch && cfg.BuilderHandbackRelay != "" {
			if err := c.prepareBuilderHandback(ctx, run, cfg, eff); err != nil {
				return fmt.Errorf("prepare builder handback: %w", err)
			}
		}
		if cfg.Collaboration != "" {
			return register(ctx, eff, delivery)
		}
		return nil
	}
	out, err := d.Tick(ctx)
	if out.EffectID == "" {
		return err
	}
	eff, gerr := c.d.State.GetEffect(ctx, out.EffectID)
	if gerr != nil {
		return errors.Join(err, gerr)
	}
	switch out.Kind {
	case runner.Sent:
		if berr := c.bindLaunch(ctx, cfg, eff); berr != nil {
			return errors.Join(err, berr)
		}
		// A notice, a decision request and a cancel need no acknowledgement
		// from an agent.
		if eff.Kind == effectNotify || eff.Kind == effectRecoveryDecision || eff.Kind == workflow.EffectCancel {
			if aerr := c.d.State.AcknowledgeEffect(ctx, eff.ID, eff.Nonce); aerr != nil {
				return errors.Join(err, aerr)
			}
		}
		if eff.Kind == effectNotify {
			return errors.Join(err, c.finish(ctx, run))
		}
	case runner.Unknown, runner.StillUnknown:
		switch eff.Kind {
		case workflow.EffectBuilderDispatch:
			return errors.Join(err, c.d.State.SetRunState(ctx, run.ID, "paused", pauseWriterUnknown))
		case effectReviewPrompt, effectVerifyPrompt, effectFeatureReviewPrompt:
			// The pause waits on this prompt's reviewer, so only its result can
			// clear it. A prompt bound to no job (manual delivery) names none.
			return errors.Join(err, c.d.State.SetRunPausedFor(ctx, run.ID, pauseReview, eff.JobID, eff.ID))
		}
	case runner.Failed:
		if eff.Kind == effectRecoveryDecision {
			// The run is already paused for this incident. Keep that reason; the
			// failed request is visible and is not sent a second time.
			return errors.Join(err, c.releaseLaunch(ctx, cfg, eff))
		}
		if eff.Kind == workflow.EffectCancel && run.State == "stopping" {
			// A builder that is gone is not a builder that stopped, so the stop is
			// not over. Pausing here ended it as dispatch_failed, and a second
			// stop could not leave that pause. The run stays stopping until a
			// builder is back and observed to have stopped.
			return errors.Join(err, c.releaseLaunch(ctx, cfg, eff))
		}
		if eff.Kind == effectFeatureReviewPrompt {
			// No command leaves dispatch_failed once every task is accepted. Pause
			// as an unanswered feature prompt does, so recover and accept can act.
			return errors.Join(err, c.releaseLaunch(ctx, cfg, eff), c.d.State.SetRunPausedFor(ctx, run.ID, pauseReview, "", eff.ID))
		}
		return errors.Join(err, c.releaseLaunch(ctx, cfg, eff), c.d.State.SetRunState(ctx, run.ID, "paused", pauseDispatch))
	case runner.Held:
		if eff.Kind == effectRecoveryDecision {
			return nil // waits, counted, until the planner can take it
		}
		// Not started and not lost, like a run budget: the run pauses with the
		// effect pending, and ResumeHeld lets it try again.
		return c.d.State.SetRunState(ctx, run.ID, "paused", workflow.PauseScheduling)
	}
	return err
}

// finish ends a run whose final notice went out and releases the writer lease.
func (c *Controller) finish(ctx context.Context, run state.Run) error {
	if err := c.d.State.SetRunState(ctx, run.ID, "finished", ""); err != nil {
		return err
	}
	return c.d.State.ReleaseLease(ctx, run.CheckoutID, c.owner, c.fence(run.CheckoutID))
}
