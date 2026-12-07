package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/emsnoel/tandem/internal/controller"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/paths"
)

func cmdBuildArchiveStopped(args []string) int {
	fs := flag.NewFlagSet("build archive-stopped", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var f durableFlags
	f.register(fs)
	plan := fs.String("plan", "", "path of the plan")
	timeoutMS := fs.Int("timeout", 180000, "milliseconds to wait for the run to stop")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || f.root == "" || *plan == "" ||
		*timeoutMS < 0 || int64(*timeoutMS) > (1<<63-1)/int64(time.Millisecond) {
		fmt.Fprintln(os.Stderr, "usage: tandem build archive-stopped --root DIR --plan FILE [--state-home DIR] [--timeout MS]")
		return exitcode.Usage
	}
	relay := paths.Relay(f.root)
	active, err := controller.ReadActiveRun(relay)
	if err != nil {
		return fail(err)
	}
	if active == nil {
		return printJSON(map[string]string{"archived": ""})
	}
	ctx := context.Background()
	deadline := time.Now().Add(time.Duration(*timeoutMS) * time.Millisecond)
	runID := active.RunID

	d, err := openDurable(f.root, f.home, false)
	if err != nil {
		return fail(err)
	}
	defer d.close()
	run, err := d.st.GetRun(ctx, runID)
	if err != nil {
		return fail(err)
	}
	if run.CheckoutID != d.id.CheckoutID {
		return fail(fmt.Errorf("run %s belongs to another checkout", runID))
	}
	runPlan, _, err := controller.RunPlan(ctx, d.st, d.art, runID)
	if err != nil {
		return fail(err)
	}
	wantPlan, err := filepath.Abs(*plan)
	if err != nil {
		return fail(err)
	}
	havePlan, err := filepath.Abs(runPlan)
	if err != nil {
		return fail(err)
	}
	if runPlan == "" || havePlan != wantPlan {
		return fail(fmt.Errorf("run %s built plan %q, not %q", runID, runPlan, wantPlan))
	}
	if run.State == "archived" {
		// The archive committed earlier, but its marker was left in place.
		return finishArchiveStopped(d, f, runID, deadline, *timeoutMS, nil)
	}
	switch run.State {
	case "running":
		return fail(fmt.Errorf("run %s is still running. Stop it with tandem build stop, then run this again.", runID))
	case "paused", "stopping":
	default:
		return fail(fmt.Errorf("run %s is %s (pause code %s). Only a stopped run can be archived with this command", runID, run.State, run.PauseCode))
	}

	c, err := d.controller(noSend{})
	if err != nil {
		return fail(err)
	}
	if run.State != "paused" || run.PauseCode != "stopped" {
		if run.State == "paused" {
			if err := c.StopPaused(ctx, runID); err != nil {
				return fail(err)
			}
		}
		read := func() (statusView, error) {
			r, err := d.st.GetRun(ctx, runID)
			return statusView{State: r.State, PauseCode: r.PauseCode}, err
		}
		tick := func() error {
			_, _, err := tickRun(f, false, false, false, runID)
			return err
		}
		stopped := func(v statusView) bool { return v.State == "paused" && v.PauseCode == "stopped" }
		last, ok, err := waitForRun(read, tick, stopped, time.Duration(*timeoutMS)*time.Millisecond, time.Now, time.Sleep)
		if err != nil {
			return fail(err)
		}
		if !ok {
			waitCmd := "tandem build wait --root " + quoteWaitPath(f.root)
			if f.home != "" {
				waitCmd += " --state-home " + quoteWaitPath(f.home)
			}
			fmt.Fprintf(os.Stderr, "run %s did not stop within %d ms (state %s, pause code %s). Wait with %s --until paused --tick --timeout 120000, then run this again.\n",
				runID, *timeoutMS, last.State, last.PauseCode, waitCmd)
			return exitcode.ManualGate
		}
	}

	return finishArchiveStopped(d, f, runID, deadline, *timeoutMS, c)
}

// finishArchiveStopped holds the marker lock only for the recover and the
// archive, and waits for it no longer than the command's own timeout allows.
func finishArchiveStopped(d *openRun, f durableFlags, runID string, deadline time.Time, timeoutMS int, c *controller.Controller) int {
	relay := paths.Relay(f.root)
	lockCtx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	unlock, err := controller.LockActiveRun(lockCtx, relay)
	if errors.Is(err, context.DeadlineExceeded) {
		fmt.Fprintf(os.Stderr, "run %s was not archived: another command held the archive lock for the whole %d ms timeout. Run this again.\n", runID, timeoutMS)
		return exitcode.ManualGate
	}
	if err != nil {
		return fail(err)
	}
	defer unlock()
	// The marker may have changed while this command waited.
	active, err := controller.ReadActiveRun(relay)
	if err != nil {
		return fail(err)
	}
	if active == nil {
		return printJSON(map[string]string{"archived": ""})
	}
	if active.RunID != runID {
		return fail(fmt.Errorf("run %s is no longer active in %s", runID, f.root))
	}
	ctx := context.Background()
	if c != nil {
		// Recover restarts a run that is not stopped, so look again under the lock.
		now, err := d.st.GetRun(ctx, runID)
		if err != nil {
			return fail(err)
		}
		if now.State != "paused" || now.PauseCode != "stopped" {
			return fail(fmt.Errorf("run %s is %s (pause code %s), not stopped. Run this again.", runID, now.State, now.PauseCode))
		}
		if err := c.Recover(ctx, runID); err != nil {
			return fail(err)
		}
	}
	if _, err := archiveRun(d.id, d.st, d.art, runID); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitcode.Internal
	}
	return printJSON(map[string]string{"archived": runID})
}

func quoteWaitPath(path string) string {
	return "'" + strings.ReplaceAll(path, "'", "'\"'\"'") + "'"
}
