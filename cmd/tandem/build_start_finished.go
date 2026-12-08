package main

import (
	"context"

	"github.com/emsnoel/tandem/internal/artifact"
	"github.com/emsnoel/tandem/internal/controller"
	"github.com/emsnoel/tandem/internal/paths"
	"github.com/emsnoel/tandem/internal/state"
)

// activeRunFinished reports whether the run the active-run marker names has
// finished. A finished run has nothing left to recover or stop, so it does
// not block a new run (#163).
func activeRunFinished(f durableFlags, runID string) (bool, error) {
	id, bound, err := state.LookupIdentity(f.root, f.home)
	if err != nil || !bound {
		return false, err
	}
	ctx := context.Background()
	st, err := state.OpenReadOnly(ctx, id.StateRoot)
	if err != nil {
		return false, err
	}
	defer st.Close()
	run, err := st.GetRun(ctx, runID)
	if err != nil {
		return false, err
	}
	return run.State == "finished", nil
}

// archiveFinishedRun archives the finished active run so a new run can start
// in its place. A finished run waits for nothing, so the jobs it still holds
// open are ended first, as tandem state recover would. The marker is read
// again under the lock: another command may have archived the run already.
func archiveFinishedRun(f durableFlags, runID string) error {
	id, _, err := state.LookupIdentity(f.root, f.home)
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := state.Open(ctx, id.StateRoot)
	if err != nil {
		return err
	}
	defer st.Close()
	art, err := artifact.Open(id.StateRoot)
	if err != nil {
		return err
	}
	relay := paths.Relay(id.CanonicalRoot)
	unlock, err := controller.LockActiveRun(ctx, relay)
	if err != nil {
		return err
	}
	defer unlock()
	if active, err := controller.ReadActiveRun(relay); err != nil || active == nil || active.RunID != runID {
		return err
	}
	if err := st.EndFinishedRunJobs(ctx, runID); err != nil {
		return err
	}
	_, err = archiveRun(id, st, art, runID)
	return err
}
