package main

import (
	"context"
	"fmt"
	"os"

	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/vcs"
)

// acceptFeatureReview finishes a run paused with feature_review, without the
// fixes the review asked for. The run finishes on its next tick.
func acceptFeatureReview(f durableFlags, because string) int {
	if f.root == "" {
		wd, _ := os.Getwd()
		top, err := vcs.Toplevel(wd)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tandem build accept: not inside a git checkout; pass --root")
			return exitcode.Usage
		}
		f.root = top
	}
	d, err := openDurable(f.root, f.home, false)
	if err != nil {
		return fail(err)
	}
	defer d.close()
	ctx := context.Background()
	run, err := d.st.GetRun(ctx, d.run.RunID)
	if err != nil {
		return fail(err)
	}
	if run.State != "paused" || (run.PauseCode != "feature_review" && run.PauseCode != "review_unknown") {
		return fail(fmt.Errorf("run %s is %s (%s). --feature-review finishes only a run paused with feature_review or review_unknown", run.ID, run.State, run.PauseCode))
	}
	c, err := d.controller(noSend{})
	if err != nil {
		return fail(err)
	}
	if err := c.WaiveFeatureReview(ctx, run.ID, because, "planner"); err != nil {
		return fail(err)
	}
	return printJSON(map[string]any{"run_id": run.ID, "waived": "feature_review"})
}
