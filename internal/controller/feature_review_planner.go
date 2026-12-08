package controller

// What the planner does once the feature review asked for changes: finish the
// run anyway, with a reason.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// errFeatureReviewPause is what tandem build recover says about a run paused
// with feature_review. Recover would send nothing, so it refuses.
var errFeatureReviewPause = errors.New("the feature review asked for changes, so recover sends nothing. Append fix tasks to the plan and run tandem-handoff --resume, or finish without them with tandem build accept --feature-review --because TEXT.")

// WaiveFeatureReview finishes a run whose feature review cannot end clean: it
// asked for changes, it failed, or its prompt got no answer and the run is
// paused with review_unknown. The reason is stored and the notice that finishes
// the run is queued. Then one transaction marks the review waived, cancels its
// prompt and sets the run running, so its next tick finishes it. A crash before
// that leaves the run paused and the review as it was, and the same call again
// finishes it.
func (c *Controller) WaiveFeatureReview(ctx context.Context, runID, reason, actor string) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: waiving the feature review needs a reason", workflow.ErrInvalidTransition)
	}
	run, err := c.d.State.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.State != "paused" || (run.PauseCode != pauseFeatureReview && run.PauseCode != pauseReview) {
		return fmt.Errorf("%w: run %s is %s (%s), not paused with %s or %s", workflow.ErrConflict, runID, run.State, run.PauseCode, pauseFeatureReview, pauseReview)
	}
	fr, found, err := c.d.State.LatestFeatureReview(ctx, runID)
	if err != nil {
		return err
	}
	prompt, err := c.featurePromptOf(ctx, runID, fr)
	if err != nil {
		return err
	}
	switch {
	case !found:
	case run.PauseCode == pauseFeatureReview && (fr.State == state.FeatureReviewChangesRequested || fr.State == state.FeatureReviewFailed):
	case run.PauseCode == pauseReview && fr.State == state.FeatureReviewOpen && prompt != nil && run.PauseEffectID == prompt.ID:
	default:
		found = false
	}
	if !found {
		return fmt.Errorf("%w: run %s has no feature review that asked for changes, failed or got no answer", workflow.ErrConflict, runID)
	}
	if prompt == nil {
		return fmt.Errorf("%w: the prompt of the feature review of run %s is not in the run", workflow.ErrConflict, runID)
	}
	tasks, err := c.d.State.RunTasks(ctx, runID)
	if err != nil {
		return err
	}
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	// The notice first, then the run goes on, and the review is marked last: a
	// run is never left paused with its notice queued, and a repeat redoes what
	// is missing.
	if err := c.queueFinalNotice(ctx, runID, prompt.ID, ids); err != nil {
		return err
	}
	reasonHash, err := c.put(ctx, fmt.Sprintf("%s\n(waived by %s)\n", strings.TrimSpace(reason), actor))
	if err != nil {
		return err
	}
	if err := c.d.State.SettleFeatureReview(ctx, state.FeatureSettle{
		ReviewID: fr.ID, To: state.FeatureReviewWaived, ReasonHash: reasonHash,
		PromptID: prompt.ID, PromptTo: "cancelled", RunState: "running",
	}); err != nil {
		return err
	}
	if run.PauseCode == pauseReview {
		if cfg, err := c.config(ctx, run); err == nil {
			clearReviewerLimit(cfg.relay(), run.ID)
		}
	}
	return nil
}
