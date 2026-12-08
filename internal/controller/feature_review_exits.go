package controller

// The ways out of a feature review that does not end clean: a reply that never
// validates, a file that changed during the review, and a run left paused.

import (
	"context"
	"fmt"

	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// featureReviewRetryable says whether a run paused with feature_review can open
// a new review: its latest one failed, or a new one was started and its prompt
// never queued.
func (c *Controller) featureReviewRetryable(ctx context.Context, run state.Run) (bool, error) {
	fr, found, err := c.d.State.LatestFeatureReview(ctx, run.ID)
	if err != nil || !found {
		return false, err
	}
	if fr.State == state.FeatureReviewFailed {
		return true, nil
	}
	if fr.State != state.FeatureReviewOpen {
		return false, nil
	}
	prompt, err := c.featurePromptOf(ctx, run.ID, fr)
	return prompt == nil, err
}

// recoverFeatureReview opens a new feature review over the tree as it is now
// when the paused run's review cannot finish:
//   - paused feature_review with a failed review;
//   - paused source_mutated with an open review, which the changed tree
//     supersedes;
//   - paused review_unknown whose prompt was delivered and never answered.
//
// A prompt whose delivery is unknown is typed again instead (resendFeaturePrompt).
// A review started by an earlier call that stopped before its prompt was queued
// is finished first. The run is running again when this returns nil after
// opening one.
func (c *Controller) recoverFeatureReview(ctx context.Context, run state.Run, cfg runConfig) error {
	if run.State != "paused" {
		return nil
	}
	switch run.PauseCode {
	case pauseFeatureReview, pauseSourceMutated, pauseReview:
	default:
		return nil
	}
	fr, found, err := c.d.State.LatestFeatureReview(ctx, run.ID)
	if err != nil || !found {
		return err
	}
	prompt, err := c.featurePromptOf(ctx, run.ID, fr)
	if err != nil {
		return err
	}
	again := derive(fr.ID, "again")
	switch {
	case fr.State == state.FeatureReviewOpen && prompt == nil:
		return c.reopenFeatureReview(ctx, run, cfg, fr.ID)
	case run.PauseCode == pauseFeatureReview && fr.State == state.FeatureReviewFailed:
		return c.reopenFeatureReview(ctx, run, cfg, again)
	case (run.PauseCode == pauseSourceMutated || run.PauseCode == pauseReview) && fr.State == state.FeatureReviewSuperseded:
		return c.reopenFeatureReview(ctx, run, cfg, again)
	case run.PauseCode == pauseSourceMutated && fr.State == state.FeatureReviewOpen,
		run.PauseCode == pauseReview && fr.State == state.FeatureReviewOpen && prompt != nil &&
			prompt.State != "delivery_unknown" && run.PauseEffectID == prompt.ID:
		// Cancelling the prompt of a review_unknown pause lifts that pause. Keep
		// the run paused until reopenFeatureReview sets it running, so a crash
		// between the two leaves a pause the next recover finishes.
		settle := state.FeatureSettle{ReviewID: fr.ID, To: state.FeatureReviewSuperseded,
			RunState: "paused", PauseCode: run.PauseCode}
		if prompt != nil {
			settle.PromptID, settle.PromptTo = prompt.ID, "cancelled"
		}
		if err := c.d.State.SettleFeatureReview(ctx, settle); err != nil {
			return err
		}
		return c.reopenFeatureReview(ctx, run, cfg, again)
	}
	return nil
}

// reopenFeatureReview records the review with this id over the tree as it is
// now, queues its prompt and sets the run running. Every step finds what an
// earlier try made, so a crash between them is safe to redo.
func (c *Controller) reopenFeatureReview(ctx context.Context, run state.Run, cfg runConfig, id string) error {
	effects, err := c.d.State.RunEffects(ctx, run.ID)
	if err != nil {
		return err
	}
	parent := ""
	// The first prompt, the one the accept queued, is always the parent. A
	// derived prompt left by a crash before SetFeatureReviewPrompt is then
	// found by the same-payload check, which leaves out only the parent.
	for _, e := range effects {
		if e.Kind == effectFeatureReviewPrompt {
			parent = e.ID
			break
		}
	}
	if parent == "" {
		return fmt.Errorf("%w: run %s has no feature review prompt to ask again from", workflow.ErrConflict, run.ID)
	}
	fr, err := c.featureReviewRow(ctx, run, cfg, id)
	if err != nil {
		return err
	}
	tasks, err := c.d.State.RunTasks(ctx, run.ID)
	if err != nil {
		return err
	}
	prompt, err := c.featurePromptHash(ctx, cfg, fr, len(tasks))
	if err != nil {
		return err
	}
	eff, err := c.d.State.InsertDerivedPrompt(ctx, parent, effectFeatureReviewPrompt, prompt)
	if err != nil {
		return err
	}
	if err := c.d.State.SetFeatureReviewPrompt(ctx, fr.ID, eff.ID); err != nil {
		return err
	}
	if err := c.d.State.SetRunState(ctx, run.ID, "running", ""); err != nil {
		return err
	}
	if run.State == "paused" && run.PauseCode == pauseReview {
		clearReviewerLimit(cfg.relay(), run.ID)
	}
	return nil
}
