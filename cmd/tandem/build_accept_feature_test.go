package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/state"
)

// seedFeaturePause starts a run and records, in its state, a feature review
// that asked for changes and the pause it causes. The controller's own tests
// cover how a run gets there; these tests start from it.
func seedFeaturePause(t *testing.T, e *cliEnv) string {
	t.Helper()
	return seedFeature(t, e, false)
}

// seedFeature is seedFeaturePause, or with unanswered a feature prompt that got
// no reply: the review stays open and the run is paused with review_unknown on
// the prompt.
func seedFeature(t *testing.T, e *cliEnv, unanswered bool) string {
	t.Helper()
	t.Setenv("TANDEM_BUILD_ENGINE", "durable")
	rc, started, errOut := e.start("--feature-review")
	if rc != exitcode.OK {
		t.Fatalf("start rc %d %s", rc, errOut)
	}
	if rc, _, errOut := e.sub("tick"); rc != exitcode.OK {
		t.Fatalf("tick rc %d %s", rc, errOut)
	}
	run := started["run_id"].(string)
	d, err := openDurable(e.root, e.home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	ctx := context.Background()
	put := func(text string) string {
		h, err := d.art.Put(ctx, strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.st.AdoptArtifact(ctx, h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	const id = "0123456789abcdef0123456789abcdef"
	fr := state.FeatureReview{ID: id, RunID: run, BaseHash: put("base"), TreeHash: put("tree"), PatchHash: put("patch")}
	if err := d.st.InsertFeatureReview(ctx, fr); err != nil {
		t.Fatal(err)
	}
	effects, err := d.st.RunEffects(ctx, run)
	if err != nil || len(effects) == 0 {
		t.Fatalf("effects %v %v", effects, err)
	}
	prompt, err := d.st.InsertDerivedEffect(ctx, effects[0].ID, "feature_review_prompt", put(fmt.Sprintf("review %q", id)))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.st.SetFeatureReviewPrompt(ctx, id, prompt.ID); err != nil {
		t.Fatal(err)
	}
	if unanswered {
		if err := d.st.SetRunPausedFor(ctx, run, "review_unknown", "", prompt.ID); err != nil {
			t.Fatal(err)
		}
		return run
	}
	reply := fmt.Sprintf(`{"schema_version":1,"job_id":%q,"attempt_id":"feature-review","patch_hash":%q,"tree_hash":%q,"status":"changes_requested","findings":`+
		`[{"severity":"medium","path":"a.go","disposition":"open","message":"two tasks solve one problem twice"}]}`, id, fr.PatchHash, fr.TreeHash)
	if err := d.st.CompleteFeatureReview(ctx, id, state.FeatureReviewChangesRequested, put(reply), ""); err != nil {
		t.Fatal(err)
	}
	if err := d.st.SetRunState(ctx, run, "paused", "feature_review"); err != nil {
		t.Fatal(err)
	}
	return run
}

func TestBuildAcceptFeatureReviewFinishesAPausedRun(t *testing.T) {
	e := newCLI(t)
	run := seedFeaturePause(t, e)
	rc, out, errOut := e.sub("accept", "--feature-review", "--because", "x")
	if rc != exitcode.OK || oneJSON(t, out)["run_id"] != run {
		t.Fatalf("rc %d, out %q, err %q", rc, out, errOut)
	}
	_, out, _ = e.sub("status", "--json")
	if got := oneJSON(t, out); got["state"] != "running" || got["pause_code"] != nil {
		t.Fatalf("status %v", got)
	}
	d, err := openDurable(e.root, e.home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	fr, found, err := d.st.LatestFeatureReview(context.Background(), run)
	if err != nil || !found || fr.State != state.FeatureReviewWaived || fr.ReasonHash == "" {
		t.Fatalf("feature review %+v %v", fr, err)
	}
	// A second accept has nothing to finish.
	if rc, _, _ := e.sub("accept", "--feature-review", "--because", "x"); rc != exitcode.Internal {
		t.Fatalf("second accept rc %d", rc)
	}
}

func TestBuildAcceptFeatureReviewRefusals(t *testing.T) {
	e := newCLI(t)
	t.Setenv("TANDEM_BUILD_ENGINE", "durable")
	if rc, _, errOut := e.start("--feature-review"); rc != exitcode.OK {
		t.Fatalf("start rc %d %s", rc, errOut)
	}
	rc, _, errOut := e.sub("accept", "--feature-review", "--because", "x")
	if rc != exitcode.Internal || !strings.Contains(errOut, "feature_review") {
		t.Fatalf("a running run: rc %d %q", rc, errOut)
	}
	for name, args := range map[string][]string{
		"an empty reason":     {"--feature-review", "--because", "  "},
		"no reason":           {"--feature-review"},
		"a task with it":      {"--feature-review", "--task", "1", "--because", "x"},
		"a waive with it":     {"--feature-review", "--waive", "review", "--because", "x"},
		"neither form's flag": {"--because", "x"},
	} {
		if rc, _, errOut := e.sub("accept", args...); rc != exitcode.Usage {
			t.Errorf("%s: rc %d %q", name, rc, errOut)
		}
	}
	// The waive of a paused run for another reason is refused too.
	e2 := newCLI(t)
	run := seedFeaturePause(t, e2)
	d, err := openDurable(e2.root, e2.home, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.st.SetRunState(context.Background(), run, "paused", "check_failed"); err != nil {
		t.Fatal(err)
	}
	d.close()
	if rc, _, errOut := e2.sub("accept", "--feature-review", "--because", "x"); rc != exitcode.Internal || !strings.Contains(errOut, "check_failed") {
		t.Fatalf("another pause: rc %d %q", rc, errOut)
	}
}

func TestStatusListsTheFeatureReviewFindings(t *testing.T) {
	e := newCLI(t)
	seedFeaturePause(t, e)
	_, out, _ := e.sub("status", "--json")
	got := oneJSON(t, out)
	reason, _ := got["pause_reason"].(string)
	if got["pause_code"] != "feature_review" || !strings.Contains(reason, "changes_requested, 1 findings.") ||
		!strings.Contains(reason, "- medium a.go: two tasks solve one problem twice") {
		t.Fatalf("status %v", got)
	}
}

func TestFeaturePhase(t *testing.T) {
	open := state.FeatureReview{State: state.FeatureReviewOpen}
	for name, tc := range map[string]struct {
		run, task string
		tasks     int
		fr        state.FeatureReview
		found     bool
		want      string
	}{
		"running with an open review": {"running", "", 2, open, true, "reviewing"},
		"a task is still open":        {"running", "task-2", 2, open, true, ""},
		"no review":                   {"running", "", 2, state.FeatureReview{}, false, ""},
		"a finished review":           {"running", "", 2, state.FeatureReview{State: state.FeatureReviewPassed}, true, ""},
		"paused":                      {"paused", "", 2, open, true, ""},
		"no tasks":                    {"running", "", 0, open, true, ""},
	} {
		if got := featurePhase(tc.run, tc.task, tc.tasks, tc.fr, tc.found); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestStatusAndAcceptForAFeaturePromptWithNoAnswer(t *testing.T) {
	e := newCLI(t)
	run := seedFeature(t, e, true)
	_, out, _ := e.sub("status", "--json")
	got := oneJSON(t, out)
	if got["feature_review"] != "open" || got["pause_code"] != "review_unknown" {
		t.Fatalf("status %v", got)
	}
	if reason, _ := got["pause_reason"].(string); strings.Contains(reason, "attempt") || !strings.Contains(reason, "whole feature") {
		t.Fatalf("pause reason %q", reason)
	}
	rc, out, errOut := e.sub("accept", "--feature-review", "--because", "no reply came")
	if rc != exitcode.OK || oneJSON(t, out)["run_id"] != run {
		t.Fatalf("rc %d, out %q, err %q", rc, out, errOut)
	}
	_, out, _ = e.sub("status", "--json")
	if got := oneJSON(t, out); got["state"] != "running" || got["feature_review"] != nil {
		t.Fatalf("status %v", got)
	}
}
