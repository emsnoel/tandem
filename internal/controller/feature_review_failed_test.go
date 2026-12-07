package controller

import (
	"errors"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
)

// pauseOnFailedFeaturePrompt leaves the run paused review_unknown on a feature
// prompt whose delivery failed.
func (e *cenv) pauseOnFailedFeaturePrompt() {
	e.t.Helper()
	e.tr.sendErr = func(d runner.Delivery) error {
		if d.Kind == effectFeatureReviewPrompt {
			return runner.NotSent(errors.New("the pane is gone"))
		}
		return nil
	}
	e.startFeature()
	e.acceptAll()
	for i := 0; i < 8; i++ {
		e.tick()
		e.clk.advance(time.Minute)
	}
	e.tick()
	prompt := e.effects(effectFeatureReviewPrompt)[0]
	run, err := e.st.GetRun(ctx, e.runID)
	if err != nil {
		e.t.Fatal(err)
	}
	if run.State != "paused" || run.PauseCode != pauseReview || run.PauseEffectID != prompt.ID || prompt.State != "failed" {
		e.t.Fatalf("run %s/%s on %q, prompt %s", run.State, run.PauseCode, run.PauseEffectID, prompt.State)
	}
	e.tr.sendErr = nil
}

func TestRecoverFeatureReviewLeavesAFailedPromptPause(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.pauseOnFailedFeaturePrompt()
	old := e.featureReview()
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if st, code := e.runState(); st != "running" || code != "" {
		t.Fatalf("run %s/%s", st, code)
	}
	if got, _, _ := e.st.GetFeatureReview(ctx, old.ID); got.State != state.FeatureReviewSuperseded {
		t.Fatalf("old review %s", got.State)
	}
	open := e.featureReview()
	if open.ID == old.ID || open.State != state.FeatureReviewOpen || e.featureRows() != 2 {
		t.Fatalf("open review %s (%s), %d rows", open.ID, open.State, e.featureRows())
	}
	prompts := e.effects(effectFeatureReviewPrompt)
	if len(prompts) != 2 || prompts[0].State != "cancelled" || prompts[1].State != "pending" && prompts[1].State != "delivering" {
		t.Fatalf("prompts %+v", prompts)
	}
}

func TestWaiveFinishesAFailedPromptPause(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.pauseOnFailedFeaturePrompt()
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "the pane is gone", "planner"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.tick()
	if st, _ := e.runState(); st != "finished" {
		t.Fatalf("run %s", st)
	}
}
