package controller

import (
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
)

func TestFeatureReviewWindowStartsWhenTheReviewerStops(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.accept("task-1", 1)
	e.clk.advance(time.Second)
	e.accept("task-2", 2)
	// The task reviews left the reviewer pane finished. It is busy again.
	e.tr.setAgent("reviewer-session", runner.Observation{State: runner.ObsRunning, ExternalID: "reviewer-session"})
	e.tick()
	prompt, _ := e.featurePrompt()
	working := runner.Observation{State: runner.ObsRunning, Nonce: prompt.Nonce, ExternalID: "reviewer-session"}
	e.tr.set(prompt.ID, working)
	e.tr.setAgent("reviewer-session", working)
	e.tick()
	e.clk.advance(11 * time.Minute)
	e.tick()
	if st, code := e.runState(); st != "running" {
		run, _ := e.st.GetRun(ctx, e.runID)
		eff, _ := e.st.GetEffect(ctx, prompt.ID)
		t.Fatalf("a reviewer still working paused the run: %s/%s effect=%s state=%s", st, code, run.PauseEffectID, eff.State)
	}
	if got := e.featureReview().AskedMS; got != 0 {
		t.Fatalf("a working reviewer was timed from %d", got)
	}
	e.featureSettled()
	e.tick()
	e.clk.advance(11 * time.Minute)
	e.tick()
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s", st, code)
	}
}

func TestResentFeaturePromptGetsAFreshWindow(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.askFeature()
	e.tick()
	if e.featureReview().AskedMS == 0 {
		t.Fatal("the settled reviewer was not timed")
	}
	e.clk.advance(11 * time.Minute)
	e.tick()
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s", st, code)
	}
	prompt, _ := e.featurePrompt()
	if _, err := e.raw().Exec(`UPDATE effects SET state='delivery_unknown' WHERE id=?`, prompt.ID); err != nil {
		t.Fatal(err)
	}
	before := e.tr.attempts
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	e.tr.set(prompt.ID, runner.Observation{State: runner.ObsRunning, Nonce: prompt.Nonce})
	e.tr.setAgent("reviewer-session", runner.Observation{State: runner.ObsRunning, Nonce: prompt.Nonce, ExternalID: "reviewer-session"})
	e.tick()
	if st, code := e.runState(); st != "running" {
		t.Fatalf("the resent prompt paused the run again: %s/%s", st, code)
	}
	if e.tr.attempts != before+1 {
		t.Fatalf("sends %d -> %d", before, e.tr.attempts)
	}
	if got := e.featureReview().AskedMS; got != 0 {
		t.Fatalf("the old start was kept: %d", got)
	}
}
