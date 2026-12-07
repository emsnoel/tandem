package controller

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// askFeature accepts every task and delivers the feature prompt, which the
// reviewer pane is then seen to have finished.
func (e *cenv) askFeature() workflow.Effect {
	e.t.Helper()
	e.accept("task-1", 1)
	e.clk.advance(time.Second)
	e.accept("task-2", 2)
	e.tick()
	prompt, _ := e.featurePrompt()
	e.tr.set(prompt.ID, runner.Observation{State: runner.ObsCompleted})
	e.featureSettled()
	return prompt
}

// replyInPane puts the reviewer's reply to the open feature review in its pane
// and ticks the run a few times.
func (e *cenv) replyInPane(r workflow.ReviewResult) {
	e.t.Helper()
	e.tr.setPane("reviewer-session", string(encode(r))+"\n")
	for i := 0; i < 4; i++ {
		e.tick()
	}
}

func (e *cenv) pauseOnFailedFeature() {
	e.t.Helper()
	e.askFeature()
	e.replyInPane(e.featureReply(workflow.ReviewStatusFailed))
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview {
		e.t.Fatalf("run %s/%s", st, code)
	}
	if got := e.featureReview().State; got != state.FeatureReviewFailed {
		e.t.Fatalf("feature review %s", got)
	}
}

func TestRecoverAsksAgainAfterAFailedFeatureReview(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFailedFeature()
	failed := e.featureReview()
	write(t, e.root, "after.txt", "changed while the run was paused\n")
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if st, code := e.runState(); st != "running" || code != "" {
		t.Fatalf("run %s/%s", st, code)
	}
	fresh := e.featureReview()
	if fresh.ID == failed.ID || fresh.State != state.FeatureReviewOpen || fresh.TreeHash == failed.TreeHash || e.featureRows() != 2 {
		t.Fatalf("fresh review %+v, failed %+v", fresh, failed)
	}
	if old, _, _ := e.st.GetFeatureReview(ctx, failed.ID); old.State != state.FeatureReviewFailed {
		t.Fatalf("the failed row became %s", old.State)
	}
	prompts := e.effects(effectFeatureReviewPrompt)
	if len(prompts) != 2 {
		t.Fatalf("%d prompts", len(prompts))
	}
	text, _ := e.art.ReadAll(ctx, prompts[1].PayloadHash, 1<<20)
	if !strings.Contains(string(text), fresh.ID) || !strings.Contains(string(text), "after.txt") {
		t.Fatalf("the new prompt does not ask for the new review:\n%s", text)
	}
	// A second recover finds the run running and adds nothing.
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil || e.featureRows() != 2 || len(e.effects(effectFeatureReviewPrompt)) != 2 {
		t.Fatalf("a repeat: %v, %d rows", err, e.featureRows())
	}
}

func TestRecoverStillRefusesAReviewThatAskedForChanges(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFeatureFindings()
	if err := e.c.Recover(ctx, e.runID); err == nil || err != errFeatureReviewPause {
		t.Fatalf("err = %v", err)
	}
}

func TestWaiveFinishesAFailedFeatureReview(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFailedFeature()
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "the reviewer cannot read it", "planner"); err != nil {
		t.Fatal(err)
	}
	if got := e.featureReview().State; got != state.FeatureReviewWaived {
		t.Fatalf("feature review %s", got)
	}
	e.tick()
	e.tick()
	if st, _ := e.runState(); st != "finished" {
		t.Fatalf("run %s", st)
	}
}

func TestWaiveThatFailedPartwayFinishesOnTheSecondTry(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFeatureFindings()
	db := e.raw()
	if _, err := db.Exec(fmt.Sprintf(`CREATE TRIGGER fail_notice BEFORE INSERT ON effects WHEN NEW.kind='%s' BEGIN SELECT RAISE(ABORT,'no notice'); END`, effectNotify)); err != nil {
		t.Fatal(err)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "style only", "planner"); err == nil {
		t.Fatal("the waive passed with the notice insert failing")
	}
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview || e.featureReview().State != state.FeatureReviewChangesRequested {
		t.Fatalf("a failed waive left run %s/%s, review %s", st, code, e.featureReview().State)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_notice`); err != nil {
		t.Fatal(err)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "style only", "planner"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.tick()
	if st, _ := e.runState(); st != "finished" || e.featureReview().State != state.FeatureReviewWaived {
		t.Fatalf("run %s, review %s", st, e.featureReview().State)
	}
}

func TestWaiveWhoseSettleFailsLeavesTheRunPausedAndFinishesOnTheSecondTry(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFeatureFindings()
	db := e.raw()
	if _, err := db.Exec(`CREATE TRIGGER fail_settle BEFORE UPDATE ON feature_reviews BEGIN SELECT RAISE(ABORT,'no settle'); END`); err != nil {
		t.Fatal(err)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "style only", "planner"); err == nil {
		t.Fatal("the waive passed with the settle failing")
	}
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview || e.featureReview().State != state.FeatureReviewChangesRequested {
		t.Fatalf("a failed settle left run %s/%s, review %s", st, code, e.featureReview().State)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_settle`); err != nil {
		t.Fatal(err)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "style only", "planner"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.tick()
	if st, _ := e.runState(); st != "finished" || e.featureReview().State != state.FeatureReviewWaived {
		t.Fatalf("run %s, review %s", st, e.featureReview().State)
	}
}

func TestWaiveOnAnUnknownPromptCancelsItAndTheNextTickFinishesTheRun(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.acceptAll()
	e.tick()
	prompt, _ := e.featurePrompt()
	if _, err := e.raw().Exec(`UPDATE effects SET state='delivery_unknown' WHERE id=?`, prompt.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetRunPausedFor(ctx, e.runID, pauseReview, "", prompt.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "the pane is gone", "planner"); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.st.GetEffect(ctx, prompt.ID); got.State != "cancelled" {
		t.Fatalf("the prompt is %s", got.State)
	}
	e.tick()
	e.tick()
	if st, _ := e.runState(); st != "finished" || len(e.effects(effectNotify)) != 1 {
		t.Fatalf("run %s, %d notices", st, len(e.effects(effectNotify)))
	}
}

func TestSupersedeSettleKeepsAReviewUnknownPauseUntilTheNewReviewIsOpen(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.askFeature()
	first := e.featureReview()
	prompt, _ := e.featurePrompt()
	if err := e.st.SetRunPausedFor(ctx, e.runID, pauseReview, "", prompt.ID); err != nil {
		t.Fatal(err)
	}
	// The settle alone (a crash before the reopen) leaves the run paused.
	if err := e.st.SettleFeatureReview(ctx, state.FeatureSettle{ReviewID: first.ID, To: state.FeatureReviewSuperseded,
		PromptID: prompt.ID, PromptTo: "cancelled", RunState: "paused", PauseCode: pauseReview}); err != nil {
		t.Fatal(err)
	}
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("after the settle the run is %s/%s", st, code)
	}
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.runState(); st != "running" || e.featureReview().ID == first.ID {
		t.Fatalf("run %s, latest review %s", st, e.featureReview().ID)
	}
}
