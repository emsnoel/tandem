package controller

import (
	"fmt"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

const featureCollab = "0000000000000000000000000000fe01"

// startFeatureBudgeted starts a feature review run in a collaboration that
// enforces a budget for the builder and for the reviewer.
func (e *cenv) startFeatureBudgeted() {
	e.t.Helper()
	policy, err := e.c.put(ctx, `{"enforce_budgets":true}`)
	if err != nil {
		e.t.Fatal(err)
	}
	budget := func(n int64) map[string]int64 { return map[string]int64{"codex": n, "claude": n} }
	if err := e.st.CreateCollaboration(ctx, state.CollaborationRequest{ID: featureCollab, PolicyHash: policy, EnforceBudgets: true,
		InputCeilings: budget(100000), OutputCeilings: budget(10000),
		InputReservations: budget(60), OutputReservations: budget(5)}); err != nil {
		e.t.Fatal(err)
	}
	e.startWith(e.startRequest(func(r *StartRequest) { r.FeatureReview, r.Collaboration = true, featureCollab }))
}

// refusedFeatureReply is a reply the controller refuses: passed with an open
// high finding.
func (e *cenv) refusedFeatureReply() workflow.ReviewResult {
	high := workflow.Finding{Severity: workflow.SeverityHigh, Path: "work2.txt", Disposition: workflow.DispositionOpen, Message: "task 2 breaks task 1"}
	return e.featureReply(workflow.ReviewStatusPassed, high)
}

// reviewSends counts the review prompts sent other than the feature prompt.
func (e *cenv) reviewSends(prompt workflow.Effect) int {
	e.tr.mu.Lock()
	defer e.tr.mu.Unlock()
	n := 0
	for _, d := range e.tr.sends {
		if d.Kind == effectReviewPrompt && d.EffectID != prompt.ID {
			n++
		}
	}
	return n
}

func TestFeaturePromptIsAReviewerSourceInACollaboration(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeatureBudgeted()
	prompt := e.askFeature()
	before := e.reviewSends(prompt)
	src, err := e.st.Source(ctx, sourceID(prompt.ID))
	if err != nil || src.Role != "reviewer" {
		t.Fatalf("the feature prompt's source is %+v, %v", src, err)
	}
	var admitted int
	if err := e.raw().QueryRow(`SELECT count(*) FROM dispatch_admissions WHERE effect_id=?`, prompt.ID).Scan(&admitted); err != nil || admitted != 1 {
		t.Fatalf("%d admissions for the feature prompt, %v", admitted, err)
	}
	e.replyInPane(e.refusedFeatureReply())
	if n := e.reviewSends(prompt) - before; n != 1 {
		t.Fatalf("the reviewer was told %d times", n)
	}
}

func TestFeatureRefusalAdmissionThatFailsIsReleasedAndToldNextPass(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeatureBudgeted()
	prompt := e.askFeature()
	before := e.reviewSends(prompt)
	db := e.raw()
	if _, err := db.Exec(`CREATE TRIGGER fail_admit BEFORE INSERT ON dispatch_admissions WHEN NEW.effect_id<>'` + prompt.ID +
		`' AND NEW.provider='claude' BEGIN SELECT RAISE(ABORT,'no admission'); END`); err != nil {
		t.Fatal(err)
	}
	e.tr.setPane("reviewer-session", string(encode(e.refusedFeatureReply()))+"\n")
	for i := 0; i < 3; i++ {
		_ = e.c.Tick(ctx, e.runID)
	}
	if n := e.reviewSends(prompt) - before; n != 0 {
		t.Fatalf("the reviewer was told %d times with admission failing", n)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_admit`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		e.tick()
	}
	if n := e.reviewSends(prompt) - before; n != 1 {
		t.Fatalf("the reviewer was told %d times after the claim was released", n)
	}
}

func TestFeatureRefusalThatCannotBeStoredIsNotClaimedAndToldNextPass(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	prompt := e.askFeature()
	before := e.reviewSends(prompt)
	db := e.raw()
	// c.put adopts the stored message into the artifacts table, so failing that
	// insert fails the put of the rejection message.
	if _, err := db.Exec(`CREATE TRIGGER fail_put BEFORE INSERT ON artifacts BEGIN SELECT RAISE(ABORT,'no put'); END`); err != nil {
		t.Fatal(err)
	}
	e.tr.setPane("reviewer-session", string(encode(e.refusedFeatureReply()))+"\n")
	for i := 0; i < 3; i++ {
		_ = e.c.Tick(ctx, e.runID)
	}
	var claimed int
	if err := db.QueryRow(`SELECT count(*) FROM feature_review_refusals r JOIN feature_reviews f ON f.id=r.review_id WHERE f.run_id=?`, e.runID).Scan(&claimed); err != nil || claimed != 0 {
		t.Fatalf("%d refusals claimed with the put failing, %v", claimed, err)
	}
	if n := e.reviewSends(prompt) - before; n != 0 {
		t.Fatalf("the reviewer was told %d times with the put failing", n)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_put`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		e.tick()
	}
	if n := e.reviewSends(prompt) - before; n != 1 {
		t.Fatalf("the reviewer was told %d times after the put worked", n)
	}
}

func TestRecoverFinishesAReopenThatFailedAfterTheNewRow(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.askFeature()
	first := e.featureReview()
	prompt, _ := e.featurePrompt()
	if err := e.st.SetRunPausedFor(ctx, e.runID, pauseReview, "", prompt.ID); err != nil {
		t.Fatal(err)
	}
	db := e.raw()
	if _, err := db.Exec(fmt.Sprintf(`CREATE TRIGGER fail_prompt BEFORE INSERT ON effects WHEN NEW.kind='%s' BEGIN SELECT RAISE(ABORT,'no prompt'); END`, effectFeatureReviewPrompt)); err != nil {
		t.Fatal(err)
	}
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err == nil {
		t.Fatal("the recover passed with the prompt insert failing")
	}
	latest := e.featureReview()
	if latest.ID == first.ID || latest.State != state.FeatureReviewOpen || latest.PromptEffectID != "" {
		t.Fatalf("after the failure the latest review is %+v", latest)
	}
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s", st, code)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_prompt`); err != nil {
		t.Fatal(err)
	}
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if st, code := e.runState(); st != "running" || code != "" {
		t.Fatalf("run %s/%s", st, code)
	}
	if e.featureReview().PromptEffectID == "" {
		t.Fatal("the second recover queued no prompt")
	}
}

func TestSecondResumeKeepsTheTasksBeforeTheBaseOutOfThePatch(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	start := func(from string, enabled bool) {
		t.Helper()
		id, err := e.c.Start(ctx, e.startRequest(func(req *StartRequest) {
			req.ResumeFrom = from
			req.FeatureReview = enabled
		}))
		if err != nil {
			t.Fatal(err)
		}
		e.runID = id
	}
	start("", false)
	e.acceptTask(1)
	run1 := e.stopAndArchive("task-2")
	start(run1, true)
	run2 := e.stopAndArchive("task-2")
	start(run2, true)
	e.acceptTask(2)
	_, text := e.featurePrompt()
	first, _, _ := strings.Cut(text, "\n")
	want := "Review the changes this run made since it resumed. These tasks were built before the feature review was on and are not in the patch: task-1."
	if first != want {
		t.Fatalf("first line %q", first)
	}
}
