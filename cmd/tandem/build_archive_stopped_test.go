package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/controller"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/paths"
)

func TestBuildArchiveStoppedWithoutActiveRun(t *testing.T) {
	e := newCLI(t)
	rc, out, errOut := e.sub("archive-stopped", "--plan", e.plan)
	if rc != exitcode.OK || oneJSON(t, out)["archived"] != "" {
		t.Fatalf("archive-stopped: rc %d, stdout %q, stderr %q", rc, out, errOut)
	}
	if _, err := os.Stat(e.home); !os.IsNotExist(err) {
		t.Fatalf("archive-stopped touched the state home: %v", err)
	}
}

func TestBuildArchiveStopped(t *testing.T) {
	for _, tc := range []struct {
		name        string
		setupVerbs  []string
		setState    string
		pauseCode   string
		otherPlan   bool
		wantCode    int
		wantState   string
		wantMessage string
	}{
		{name: "stopped run", setupVerbs: []string{"stop", "tick"}, wantState: "archived"},
		{name: "finished run", setupVerbs: []string{"stop", "tick"}, setState: "finished", wantState: "archived"},
		{name: "stopping run", setupVerbs: []string{"stop"}, wantState: "archived"},
		{name: "run paused for another reason", pauseCode: "plan_changed", wantState: "archived"},
		{name: "run paused by the feature review", pauseCode: "feature_review", wantState: "archived"},
		{name: "running run", wantCode: exitcode.Internal, wantState: "running", wantMessage: "is still running. Stop it with tandem build stop, then run this again."},
		{name: "another plan", setupVerbs: []string{"stop", "tick"}, otherPlan: true, wantCode: exitcode.Internal, wantState: "paused", wantMessage: "built plan"},
		{name: "writer still active", setupVerbs: []string{"tick", "stop"}, wantCode: exitcode.ManualGate, wantState: "stopping", wantMessage: "did not stop within 0 ms (state stopping, pause code stopping)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newCLI(t)
			if tc.wantCode == exitcode.ManualGate {
				root := filepath.Join(t.TempDir(), "checkout with 'spaces'")
				if err := os.Rename(e.root, root); err != nil {
					t.Fatal(err)
				}
				e.root, e.plan = root, filepath.Join(root, "plan.md")
				e.home = filepath.Join(t.TempDir(), "custom state home")
			}
			rc, started, errOut := e.start()
			if rc != exitcode.OK {
				t.Fatalf("start: rc %d, stderr %q", rc, errOut)
			}
			runID := started["run_id"].(string)
			d, err := openDurable(e.root, e.home, false)
			if err != nil {
				t.Fatal(err)
			}
			defer d.close()
			ctx := context.Background()
			for _, verb := range tc.setupVerbs {
				if rc, out, errOut := e.sub(verb); rc != exitcode.OK {
					t.Fatalf("%s: rc %d, stdout %q, stderr %q", verb, rc, out, errOut)
				}
			}
			if tc.setState != "" || tc.pauseCode != "" {
				state := tc.setState
				if state == "" {
					state = "paused"
				}
				if state == "finished" {
					if rc, out, errOut := e.run("state", "recover", "--root", e.root, "--state-home", e.home, "--run", runID); rc != exitcode.OK {
						t.Fatalf("state recover: rc %d, stdout %q, stderr %q", rc, out, errOut)
					}
				}
				if err := d.st.SetRunState(ctx, runID, state, tc.pauseCode); err != nil {
					t.Fatal(err)
				}
			}
			before, err := d.st.GetRun(ctx, runID)
			if err != nil {
				t.Fatal(err)
			}
			plan := e.plan
			if tc.otherPlan {
				plan = filepath.Join(e.root, "different.md")
			}
			beforeSends := e.tr.count()
			rc, out, errOut := e.sub("archive-stopped", "--plan", plan, "--timeout", "0")
			if rc != tc.wantCode {
				t.Fatalf("archive-stopped: rc %d, stdout %q, stderr %q", rc, out, errOut)
			}
			after, err := d.st.GetRun(ctx, runID)
			if err != nil || after.State != tc.wantState {
				t.Fatalf("after archive-stopped: state %q, want %q, err %v", after.State, tc.wantState, err)
			}
			relay := paths.Relay(e.root)
			active, err := controller.ReadActiveRun(relay)
			if err != nil {
				t.Fatal(err)
			}
			aside := filepath.Join(relay, controller.ArchivedRunFile(runID))
			_, markerErr := os.Stat(aside)
			if rc == exitcode.OK {
				if oneJSON(t, out)["archived"] != runID || active != nil || markerErr != nil {
					t.Fatalf("archive: stdout %q, active %v, archived marker %v", out, active, markerErr)
				}
				if tc.setState == "finished" && e.tr.count() != beforeSends {
					t.Fatalf("finished run sent %d prompts during archive", e.tr.count()-beforeSends)
				}
				return
			}
			if out != "" || !strings.Contains(errOut, runID) || !strings.Contains(errOut, tc.wantMessage) ||
				strings.Contains(errOut, "(pause code )") || (tc.otherPlan && !strings.Contains(errOut, e.plan)) {
				t.Fatalf("refusal: stdout %q, stderr %q", out, errOut)
			}
			if rc == exitcode.ManualGate {
				want := "tandem build wait --root '" + filepath.Dir(e.root) + `/checkout with '"'"'spaces'"'"''` +
					" --state-home '" + e.home + "' --until paused --tick --timeout 120000"
				if !strings.Contains(errOut, want) {
					t.Fatalf("timeout command missing %q in %q", want, errOut)
				}
			}
			if active == nil || active.RunID != runID || !os.IsNotExist(markerErr) {
				t.Fatalf("refusal: active %v, archived marker %v", active, markerErr)
			}
			if rc == exitcode.Internal && (after.Version != before.Version || after.PauseCode != before.PauseCode) {
				t.Fatalf("refusal changed the run: before %+v, after %+v", before, after)
			}
		})
	}
}

func TestBuildArchiveStoppedRetriesMarkerRename(t *testing.T) {
	e := newCLI(t)
	rc, started, errOut := e.start()
	if rc != exitcode.OK {
		t.Fatalf("start: rc %d, stderr %q", rc, errOut)
	}
	runID := started["run_id"].(string)
	for _, verb := range []string{"stop", "tick"} {
		if rc, out, errOut := e.sub(verb); rc != exitcode.OK {
			t.Fatalf("%s: rc %d, stdout %q, stderr %q", verb, rc, out, errOut)
		}
	}
	relay := paths.Relay(e.root)
	aside := filepath.Join(relay, controller.ArchivedRunFile(runID))
	if err := os.Mkdir(aside, 0o755); err != nil {
		t.Fatal(err)
	}
	if rc, out, errOut := e.sub("archive-stopped", "--plan", e.plan); rc != exitcode.Internal || out != "" ||
		!strings.Contains(errOut, "the run is archived but its marker could not be set aside") {
		t.Fatalf("first archive: rc %d, stdout %q, stderr %q", rc, out, errOut)
	}
	if err := os.Remove(aside); err != nil {
		t.Fatal(err)
	}
	if rc, out, errOut := e.sub("archive-stopped", "--plan", e.plan); rc != exitcode.OK || oneJSON(t, out)["archived"] != runID {
		t.Fatalf("retried archive: rc %d, stdout %q, stderr %q", rc, out, errOut)
	}
	if active, err := controller.ReadActiveRun(relay); err != nil || active != nil {
		t.Fatalf("active marker after retry: %v, %v", active, err)
	}
	if _, err := os.Stat(aside); err != nil {
		t.Fatal(err)
	}
	rc, replacement, errOut := e.start()
	if rc != exitcode.OK {
		t.Fatalf("replacement start: rc %d, stderr %q", rc, errOut)
	}
	if rc, out, errOut := e.run("state", "archive", "--root", e.root, "--state-home", e.home, "--run", runID); rc != exitcode.OK || oneJSON(t, out)["marker"] != "none" {
		t.Fatalf("stale archive: rc %d, stdout %q, stderr %q", rc, out, errOut)
	}
	if active, err := controller.ReadActiveRun(relay); err != nil || active == nil || active.RunID != replacement["run_id"] {
		t.Fatalf("replacement marker: %v, %v", active, err)
	}
}

func TestStopPausedRefusesRunAfterPauseIsLifted(t *testing.T) {
	e := newCLI(t)
	rc, started, errOut := e.start()
	if rc != exitcode.OK {
		t.Fatalf("start: rc %d, stderr %q", rc, errOut)
	}
	runID := started["run_id"].(string)
	d, err := openDurable(e.root, e.home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	c, err := d.controller(noSend{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.st.SetRunState(ctx, runID, "paused", "plan_changed"); err != nil {
		t.Fatal(err)
	}
	if err := d.st.SetRunState(ctx, runID, "running", ""); err != nil {
		t.Fatal(err)
	}
	before, err := d.st.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.StopPaused(ctx, runID); err == nil || !strings.Contains(err.Error(), "is still running") {
		t.Fatalf("guarded stop: %v", err)
	}
	if after, err := d.st.GetRun(ctx, runID); err != nil || after.State != "running" || after.Version != before.Version {
		t.Fatalf("run changed: before %+v, after %+v, error %v", before, after, err)
	}
}

func TestBuildArchiveStoppedRefusalOmitsEmptyPauseCode(t *testing.T) {
	if msg := archiveStateError("run-1", "unknown", "").Error(); strings.Contains(msg, "(pause code )") || !strings.Contains(msg, "is unknown.") {
		t.Fatalf("empty pause code refusal: %q", msg)
	}
	if msg := archiveStateError("run-1", "paused", "plan_changed").Error(); !strings.Contains(msg, "(pause code plan_changed)") {
		t.Fatalf("pause code refusal: %q", msg)
	}

	e := newCLI(t)
	rc, started, errOut := e.start()
	if rc != exitcode.OK {
		t.Fatalf("start: rc %d, stderr %q", rc, errOut)
	}
	runID := started["run_id"].(string)
	d, err := openDurable(e.root, e.home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	c, err := d.controller(noSend{})
	if err != nil {
		t.Fatal(err)
	}
	f := durableFlags{root: e.root, home: e.home}
	capture := func() (int, string) {
		oldErr := os.Stderr
		re, we, _ := os.Pipe()
		os.Stderr = we
		rc := finishArchiveStopped(d, f, runID, time.Now().Add(time.Second), 1000, c)
		we.Close()
		os.Stderr = oldErr
		errb, _ := io.ReadAll(re)
		return rc, string(errb)
	}
	if rc, errOut = capture(); rc != exitcode.Internal || strings.Contains(errOut, "(pause code )") || !strings.Contains(errOut, "is running, not stopped") {
		t.Fatalf("running under lock: rc %d, stderr %q", rc, errOut)
	}
	if err := d.st.SetRunState(context.Background(), runID, "paused", "plan_changed"); err != nil {
		t.Fatal(err)
	}
	if rc, errOut = capture(); rc != exitcode.Internal || !strings.Contains(errOut, "(pause code plan_changed)") {
		t.Fatalf("paused under lock: rc %d, stderr %q", rc, errOut)
	}
}
