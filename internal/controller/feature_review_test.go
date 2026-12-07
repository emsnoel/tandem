package controller

import (
	"errors"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// startFeature starts a run that asks for the feature review.
func (e *cenv) startFeature() {
	e.t.Helper()
	e.startWith(e.startRequest(func(r *StartRequest) { r.FeatureReview = true }))
}

// acceptAll takes both tasks to acceptance.
func (e *cenv) acceptAll() {
	e.t.Helper()
	e.accept("task-1", 1)
	e.accept("task-2", 2)
}

func (e *cenv) featureReview() state.FeatureReview {
	e.t.Helper()
	fr, ok, err := e.st.LatestFeatureReview(ctx, e.runID)
	if err != nil || !ok {
		e.t.Fatalf("no feature review: %v", err)
	}
	return fr
}

func (e *cenv) featureRows() int {
	e.t.Helper()
	var n int
	if err := e.raw().QueryRow(`SELECT count(*) FROM feature_reviews WHERE run_id=?`, e.runID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *cenv) featurePrompt() (workflow.Effect, string) {
	e.t.Helper()
	prompts := e.effects(effectFeatureReviewPrompt)
	if len(prompts) != 1 {
		e.t.Fatalf("%d feature review prompts", len(prompts))
	}
	raw, err := e.art.ReadAll(ctx, prompts[0].PayloadHash, 1<<20)
	if err != nil {
		e.t.Fatal(err)
	}
	return prompts[0], string(raw)
}

// featureReply is the reviewer's reply to the open feature review.
func (e *cenv) featureReply(status string, findings ...workflow.Finding) workflow.ReviewResult {
	fr := e.featureReview()
	if findings == nil {
		findings = []workflow.Finding{}
	}
	return workflow.ReviewResult{SchemaVersion: 1, JobID: fr.ID, AttemptID: featureReviewAttempt, PatchHash: fr.PatchHash, TreeHash: fr.TreeHash, Status: status, Findings: findings}
}

// featureSettled reports the reviewer pane done with the feature prompt.
func (e *cenv) featureSettled() {
	e.t.Helper()
	obs := runner.Observation{State: runner.ObsCompleted, ExternalID: "reviewer-session"}
	e.tr.setAgent("reviewer-session", obs)
}

var featureFinding = workflow.Finding{Severity: workflow.SeverityMedium, Path: "work2.txt", Disposition: workflow.DispositionOpen, Message: "task 2 repeats what task 1 did"}

func TestFeatureReviewIsQueuedAfterTheLastTask(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.acceptAll()
	if st, code := e.runState(); st != "running" || code != "" {
		t.Fatalf("run %s/%s", st, code)
	}
	if e.accepted() != 2 || e.featureRows() != 1 || e.featureReview().State != state.FeatureReviewOpen {
		t.Fatalf("accepted %d, feature rows %d", e.accepted(), e.featureRows())
	}
	if n := len(e.effects(effectNotify)); n != 0 {
		t.Fatalf("%d notices before the review", n)
	}
	_, text := e.featurePrompt()
	for _, want := range []string{"across all 2 tasks", "work1.txt +1 -0", "work2.txt +1 -0", "+work for task 1", "+work for task 2",
		"Do not edit files.", "changes_requested must list at least one finding", `"attempt_id":"feature-review"`, `"job_id":"` + e.featureReview().ID + `"`} {
		if !strings.Contains(text, want) {
			t.Errorf("the prompt leaves out %q:\n%s", want, text)
		}
	}
	// The record adds no job, review result or waiver.
	var jobs, results, waivers int
	db := e.raw()
	db.QueryRow(`SELECT count(*) FROM jobs WHERE kind='reviewer'`).Scan(&jobs)
	db.QueryRow(`SELECT count(*) FROM review_results`).Scan(&results)
	db.QueryRow(`SELECT count(*) FROM waivers`).Scan(&waivers)
	if jobs != 2 || results != 2 || waivers != 0 {
		t.Fatalf("reviewer jobs %d, results %d, waivers %d", jobs, results, waivers)
	}
	// The prompt reaches the reviewer pane, never the builder's.
	e.tick()
	if got := e.delivered()[effectFeatureReviewPrompt]; got != 1 {
		t.Fatalf("%d feature prompts delivered", got)
	}
	e.tr.mu.Lock()
	last := e.tr.sends[len(e.tr.sends)-1]
	e.tr.mu.Unlock()
	if last.SessionID != "reviewer-session" {
		t.Fatalf("the prompt went to %q", last.SessionID)
	}
}

func TestFeaturePatchKeepsAnEarlierAttemptsChange(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.tick()
	first := e.current("task-1")
	e.mustSend("task-1", workflow.EventBuilderStarted, "{}\n")
	write(t, e.root, "first-attempt.txt", "made by the first attempt\n")
	e.settle(first)
	e.mustSend("task-1", workflow.EventBuilderSubmitted, "{}\n")
	e.tick()
	if err := e.review(first, workflow.ReviewStatusChangesRequested, featureFinding); err != nil {
		t.Fatal(err)
	}
	e.tick()
	second := e.current("task-1")
	if second.ID == first.ID {
		t.Fatal("no second attempt")
	}
	e.mustSend("task-1", workflow.EventBuilderStarted, "{}\n")
	write(t, e.root, "second-attempt.txt", "made by the second attempt\n")
	e.settle(second)
	e.mustSend("task-1", workflow.EventBuilderSubmitted, "{}\n")
	e.tick()
	if err := e.review(second, workflow.ReviewStatusPassed); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.accept("task-2", 2)
	_, text := e.featurePrompt()
	for _, want := range []string{"first-attempt.txt +1 -0", "second-attempt.txt +1 -0", "+made by the first attempt"} {
		if !strings.Contains(text, want) {
			t.Errorf("the feature patch leaves out %q:\n%s", want, text)
		}
	}
}

func TestFeatureReviewOfAChangedTreePausesTheRun(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.acceptAll()
	write(t, e.root, "late.txt", "edited after the review began\n")
	err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(e.featureReply(workflow.ReviewStatusPassed)))
	if !errors.Is(err, workflow.ErrIncompleteEvidence) {
		t.Fatalf("err = %v", err)
	}
	if st, code := e.runState(); st != "paused" || code != pauseSourceMutated {
		t.Fatalf("run %s/%s", st, code)
	}
	if e.featureReview().State != state.FeatureReviewOpen {
		t.Fatal("the review was recorded")
	}
}

func TestRunWithoutFeatureReviewFinishesAsBefore(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	e.acceptAll()
	if e.featureRows() != 0 || len(e.effects(effectFeatureReviewPrompt)) != 0 || len(e.effects(effectNotify)) != 1 {
		t.Fatalf("feature rows %d, prompts %d, notices %d", e.featureRows(), len(e.effects(effectFeatureReviewPrompt)), len(e.effects(effectNotify)))
	}
	e.tick()
	if st, _ := e.runState(); st != "finished" {
		t.Fatalf("run %s", st)
	}
}

func TestFeatureReviewIsSkippedOutsideThePaneReview(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	run, cfg, err := e.c.load(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.c.wantsFeatureReview(ctx, run, cfg); err != nil || !ok {
		t.Fatalf("a pane run does not want it: %v %v", ok, err)
	}
	cfg.ReviewProtocol = 3
	if ok, _ := e.c.wantsFeatureReview(ctx, run, cfg); ok {
		t.Fatal("review protocol 3 wants a feature review")
	}
	cfg.ReviewProtocol, cfg.FeatureBase = 0, ""
	if ok, _ := e.c.wantsFeatureReview(ctx, run, cfg); ok {
		t.Fatal("a run with no base wants a feature review")
	}
}

func TestRecoverTypesAnUnknownFeaturePromptAgain(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.tr.sendErr = func(d runner.Delivery) error {
		if d.Kind == effectFeatureReviewPrompt {
			return errors.New("herdr hung up in the middle of the send")
		}
		return nil
	}
	e.startFeature()
	e.acceptAll()
	e.tick()
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s", st, code)
	}
	before := e.tr.attempts
	e.tr.sendErr = nil
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if e.tr.attempts != before+1 || e.delivered()[effectFeatureReviewPrompt] != 1 {
		t.Fatalf("sends %d -> %d, delivered %v", before, e.tr.attempts, e.delivered())
	}
	if st, _ := e.runState(); st != "running" {
		t.Fatalf("run %s", st)
	}
	if n := len(e.effects(effectFeatureReviewPrompt)); n != 1 {
		t.Fatalf("%d prompts", n)
	}
}
