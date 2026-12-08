package controller

import (
	"context"
	"errors"

	"github.com/emsnoel/tandem/internal/workflow"
)

// Recover brings a run back after a restart. It reconciles the previous writer
// before taking the lease: an expired lease is a question, not an opening. An
// unconfirmed prompt is resolved only by its nonce. If a writer may still be
// running, the run pauses as writer_unknown. Otherwise it continues with a
// Tick. It never asks the feature reviewer again: a run paused for a feature
// review stays paused, because only a person asks for that
// (RecoverFeatureReview).
func (c *Controller) Recover(ctx context.Context, runID string) error {
	return c.recover(ctx, runID, false)
}

// RecoverFeatureReview is Recover for a person who asks the feature reviewer
// again. Only here is a failed or superseded feature review reopened over the
// tree as it is now, and a feature prompt whose delivery is unknown typed again.
// Every other step is the same as Recover.
func (c *Controller) RecoverFeatureReview(ctx context.Context, runID string) error {
	return c.recover(ctx, runID, true)
}

func (c *Controller) recover(ctx context.Context, runID string, feature bool) error {
	run, err := c.d.State.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	// A run paused for the feature review's findings has nothing to send. It
	// waits for fix tasks or for the planner to finish it. A person who asks
	// for the feature reviewer again gets a failed review asked again instead.
	if run.State == "paused" && run.PauseCode == pauseFeatureReview {
		again := false
		if feature {
			var err error
			if again, err = c.featureReviewRetryable(ctx, run); err != nil {
				return err
			}
		}
		if !again {
			return errFeatureReviewPause
		}
	}
	// A run an older tandem drove can hold builder jobs that were never ended
	// when their attempt settled, which keeps it from being archived.
	stopped := run.State == "paused" && run.PauseCode == pauseStopped
	if run.State != "archived" {
		if err := c.d.State.SettleBuilderJobs(ctx, run.ID, stopped); err != nil {
			return err
		}
	}
	// A finished run has nothing to drive, and a stopped one released its
	// writer on purpose: taking the lease back would only block its archive.
	// A finished run waits for nothing, so any job it still holds open ends.
	if run.State == "finished" {
		return c.d.State.EndFinishedRunJobs(ctx, run.ID)
	}
	if stopped {
		if err := c.readLateAcknowledgements(ctx, run); err != nil {
			return err
		}
		return c.d.State.EndStoppedRunJobs(ctx, run.ID)
	}
	if err := c.checkPlan(ctx, run); err != nil {
		return err
	}
	fence, err := c.d.State.AcquireLease(ctx, run.CheckoutID, c.owner, leaseTTL)
	if errors.Is(err, workflow.ErrBusy) {
		lease, lerr := c.d.State.LeaseState(ctx, run.CheckoutID)
		if lerr != nil {
			return lerr
		}
		if lease.State != "reconciling" {
			return err
		}
		clear, rerr := c.reconcileWriter(ctx, run)
		if rerr != nil {
			return rerr
		}
		if !clear {
			return c.d.State.SetRunState(ctx, run.ID, "paused", pauseWriterUnknown)
		}
		if err := c.d.State.BreakLease(ctx, run.CheckoutID, lease.Fence); err != nil {
			return err
		}
		fence, err = c.d.State.AcquireLease(ctx, run.CheckoutID, c.owner, leaseTTL)
	}
	if err != nil {
		return err
	}
	c.setFence(run.CheckoutID, fence)
	if run, err = c.d.State.GetRun(ctx, runID); err != nil {
		return err
	}
	// A run paused only because its writer was unknown may continue once the
	// writer is known. A pause not lifted below waits for a person.
	if run.State == "paused" && run.PauseCode == pauseWriterUnknown {
		unknown, err := c.hasUnknownWriter(ctx, run)
		if err != nil {
			return err
		}
		if !unknown {
			if err := c.d.State.SetRunState(ctx, run.ID, "running", ""); err != nil {
				return err
			}
		}
	}
	// A run paused because its builder or reviewer quit continues once the host
	// finds both again; while either is still gone it stays paused.
	if run.State == "paused" && run.PauseCode == pauseAgentExited {
		cfg, err := c.config(ctx, run)
		if err != nil {
			return err
		}
		if c.goneAgent(ctx, cfg) == "" {
			if err := c.d.State.SetRunState(ctx, run.ID, "running", ""); err != nil {
				return err
			}
		}
	}
	// A run paused by a failed attempt continues once a person's waivers cover
	// it, such as a review waived while an older tandem kept the pause.
	if run.State == "paused" {
		if err := c.liftWaivedPause(ctx, run.ID); err != nil {
			return err
		}
	}
	// A feature review that failed, or whose tree changed, is asked again over
	// the tree as it is now. Only a person asks for that.
	if feature && run.State == "paused" {
		cfg, err := c.config(ctx, run)
		if err != nil {
			return err
		}
		if err := c.recoverFeatureReview(ctx, run, cfg); err != nil {
			return err
		}
	}
	// A feature review whose prompt may never have arrived is typed again, but
	// only when a person asks.
	if feature {
		if err := c.resendFeaturePrompt(ctx, run); err != nil {
			return err
		}
	}
	if err := c.recoverSilence(ctx, runID); err != nil {
		return err
	}
	return c.pass(ctx, runID)
}
