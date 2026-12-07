package controller

import (
	"context"
	"errors"

	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// advanceSubmitted accepts an attempt whose evidence is complete, or starts
// its repair when the check failed or the reviewer asked for changes.
func (c *Controller) advanceSubmitted(ctx context.Context, run state.Run, cfg runConfig, att workflow.Attempt) (bool, error) {
	checkOK := att.Check == workflow.CheckPassed || att.Check == workflow.CheckNotApplicable
	if att.Check == workflow.CheckFailed {
		// A failed check the planner waived for this tree no longer holds the
		// task back.
		waived, err := c.checkWaived(ctx, run, cfg, att)
		if err != nil {
			return false, err
		}
		checkOK = waived
	}
	reviewOK := att.Review == workflow.ReviewPassed || att.Review == workflow.ReviewWaived || att.Review == workflow.ReviewNotApplicable
	switch {
	case checkOK && reviewOK:
		// A run with a production policy needs the planner's independent
		// verification as well. The gate decides whether to wait, repair, pause
		// or go on to accept.
		if proceed, progressed, err := c.verificationGate(ctx, run, cfg, att); err != nil || !proceed {
			return progressed, err
		}
		// What is accepted is the tree that was checked and reviewed. If the
		// checkout has moved since, acceptance waits for a person.
		now, err := c.captureStart(ctx, cfg)
		if err != nil {
			return false, err
		}
		if now != att.EndSnapshotHash {
			return true, c.d.State.SetRunState(ctx, run.ID, "paused", pauseSourceMutated)
		}
		payload, err := c.putJSON(ctx, map[string]string{"accepted_attempt": att.ID})
		if err != nil {
			return false, err
		}
		_, err = c.apply(ctx, run, cfg, att, derive(att.ID, "accept"), workflow.EventAcceptRequested, payload)
		if err != nil {
			return false, err
		}
		if c.hooks.afterAccept != nil {
			if err := c.hooks.afterAccept(); err != nil {
				return true, err
			}
		}
		return true, nil
	case att.Check == workflow.CheckFailed, checkOK && att.Review == workflow.ReviewChangesRequested:
		return c.startRepair(ctx, run, cfg, att)
	}
	return false, nil
}

// startRepair ends the attempt and asks for its repair, or pauses when the
// task has used its attempts.
func (c *Controller) startRepair(ctx context.Context, run state.Run, cfg runConfig, att workflow.Attempt) (bool, error) {
	if cfg.RecoveryPolicy != "" {
		// Bounded recovery decides: one automatic repair per piece of work,
		// across runs, or a single decision for the planner.
		return c.recoverFailure(ctx, run, cfg, att)
	}
	if att.Ordinal >= state.MaxAttempts {
		return true, c.d.State.SetRunState(ctx, run.ID, "paused", pauseRepairs)
	}
	payload, err := c.putJSON(ctx, map[string]string{"repair_of": att.ID})
	if err != nil {
		return false, err
	}
	_, err = c.apply(ctx, run, cfg, att, derive(att.ID, "repair"), workflow.EventRepairStarted, payload)
	return err == nil, err
}

// verificationGate decides what the independent verification allows. It
// reports whether acceptance may go on, and whether it changed anything.
func (c *Controller) verificationGate(ctx context.Context, run state.Run, cfg runConfig, att workflow.Attempt) (proceed, progressed bool, err error) {
	// The reviewer pane's review is the independent check.
	if decided, proceed, progressed, err := c.reviewerGate(ctx, run, att); err != nil || decided {
		return proceed, progressed, err
	}
	if cfg.AcceptancePolicy == "" {
		return true, false, nil
	}
	v, err := c.d.State.AttemptVerification(ctx, att.ID)
	if err != nil {
		return false, false, err
	}
	switch {
	case !v.Found:
		created, err := c.ensureVerification(ctx, run, cfg, att)
		return false, created, err
	case !v.Distinct:
		// A result from the writer's own side is recorded and counts for nothing.
		return false, true, c.d.State.SetRunState(ctx, run.ID, "paused", pauseVerificationIdentity)
	case !v.Valid:
		return false, true, c.d.State.SetRunState(ctx, run.ID, "paused", pauseVerificationStale)
	case v.Status == workflow.ReviewChangesRequested:
		progressed, err := c.startRepair(ctx, run, cfg, att)
		return false, progressed, err
	case v.Status == workflow.ReviewFailed:
		return false, true, c.d.State.SetRunState(ctx, run.ID, "paused", workflow.PauseReviewFailed)
	case v.Status == workflow.ReviewPassed:
		return true, false, nil
	}
	return false, false, nil
}

// apply issues a controller event for an attempt at the version the controller
// reads, re-reading a few times if it moves.
func (c *Controller) apply(ctx context.Context, run state.Run, cfg runConfig, att workflow.Attempt, eventID, kind, payload string) (workflow.Receipt, error) {
	return c.applyObserved(ctx, run, att, eventID, kind, payload, c.observed(ctx, run, cfg))
}

// applyObserved is apply with the facts the controller observed given.
func (c *Controller) applyObserved(ctx context.Context, run state.Run, att workflow.Attempt, eventID, kind, payload string, obs workflow.Observed) (workflow.Receipt, error) {
	var err error
	for try := 0; try < 3; try++ {
		var cur workflow.Attempt
		if cur, err = c.d.State.GetAttempt(ctx, att.ID); err != nil {
			return workflow.Receipt{}, err
		}
		var rec workflow.Receipt
		rec, err = c.d.State.ApplyWith(ctx, workflow.Event{ID: eventID, RunID: run.ID, AttemptID: att.ID, Kind: kind,
			PayloadHash: payload, ExpectedVersion: cur.Version}, obs)
		if err == nil || !errors.Is(err, workflow.ErrConflict) {
			return rec, err
		}
	}
	return workflow.Receipt{}, err
}
