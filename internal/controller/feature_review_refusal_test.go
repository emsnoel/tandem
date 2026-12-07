package controller

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/workflow"
)

func (e *cenv) featureTells(prompt workflow.Effect) int {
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

func TestFeatureRefusalRestartsTheWindow(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	prompt := e.askFeature()
	e.tick()
	base := e.featureTells(prompt)
	if _, err := e.raw().Exec(`UPDATE effects SET state='acknowledged' WHERE id=?`, prompt.ID); err != nil {
		t.Fatal(err)
	}
	e.clk.advance(9 * time.Minute)
	high := workflow.Finding{Severity: workflow.SeverityHigh, Path: "work2.txt", Disposition: workflow.DispositionOpen, Message: "task 2 breaks task 1"}
	e.replyInPane(e.featureReply(workflow.ReviewStatusPassed, high))
	if n := e.featureTells(prompt) - base; n != 1 {
		t.Fatalf("the reviewer was told %d times", n)
	}
	e.clk.advance(5 * time.Minute)
	e.tick()
	if st, code := e.runState(); st != "running" {
		r, _ := e.st.GetRun(ctx, e.runID)
		eff, _ := e.st.GetEffect(ctx, r.PauseEffectID)
		t.Fatalf("a window restarted by the refusal ended early: %s/%s eff=%s %s prompt=%s", st, code, eff.Kind, eff.State, prompt.ID)
	}
	e.clk.advance(6 * time.Minute)
	e.tick()
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s", st, code)
	}
}

func TestTwoBrokenFeatureRepliesWithOneDecoderErrorAreEachTold(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	prompt := e.askFeature()
	id := e.featureReview().ID
	base := e.featureTells(prompt)
	for i, key := range []string{"first", "second"} {
		e.tr.setPane("reviewer-session", fmt.Sprintf(`{"job_id":"%s","%s":oops}`+"\n", id, key))
		for j := 0; j < 3; j++ {
			e.tick()
		}
		if n := e.featureTells(prompt) - base; n != i+1 {
			t.Fatalf("after reply %d the reviewer was told %d times", i+1, n)
		}
	}
}

func TestTakeFeatureReplyReturnsAPromptLookupError(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	prompt := e.askFeature()
	fr := e.featureReview()
	run, cfg, err := e.c.load(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	// The prompt is found by readFeatureReview, so the failure under test is
	// the one settledPrompt hits reading the effect itself.
	prompt.ID = "missing"
	if _, err := e.c.takeFeatureReply(ctx, e.tr, run, cfg, &fr, prompt); err == nil {
		t.Fatal("a store error reading the prompt was swallowed")
	}
}

func TestReadFeatureReviewReturnsAPromptLookupError(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.askFeature()
	if _, err := e.raw().Exec(`UPDATE feature_reviews SET prompt_effect_id='missing' WHERE run_id=?`, e.runID); err != nil {
		t.Fatal(err)
	}
	run, cfg, err := e.c.load(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.c.readFeatureReview(ctx, e.tr, run, cfg); err == nil {
		t.Fatal("a store error reading the prompt was swallowed")
	}
}

func TestRefusedFeatureReplyAlternatingBetweenLogAndPaneIsToldOncePerHash(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	claude := t.TempDir()
	e.usage = AgentUsageSource{ClaudeProjects: claude}
	e.c = e.newController()
	e.startFeature()
	prompt := e.askFeature()
	base := e.featureTells(prompt)

	high := workflow.Finding{Severity: workflow.SeverityHigh, Path: "work2.txt", Disposition: workflow.DispositionOpen, Message: "task 2 breaks task 1"}
	refused := e.featureReply(workflow.ReviewStatusPassed, high)
	logRaw := string(encode(refused))
	logText, err := json.Marshal(logRaw)
	if err != nil {
		t.Fatal(err)
	}
	writeLog(t, filepath.Join(claude, "-repo", "c0ffee-2.jsonl"),
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":`+string(logText)+`}]}}`)
	paneRaw, err := json.MarshalIndent(refused, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	useLog := func(on bool) {
		obs := runner.Observation{State: runner.ObsCompleted, ExternalID: "reviewer-session"}
		if on {
			obs.Session = "c0ffee-2"
		}
		e.tr.setAgent("reviewer-session", obs)
	}

	// Pass 1: read from log (hash A) -> told once.
	useLog(true)
	e.tick()
	if n := e.featureTells(prompt) - base; n != 1 {
		t.Fatalf("after pass 1 (log) the reviewer was told %d times, want 1", n)
	}

	// Pass 2: read from pane with different line breaks (hash B) -> told twice.
	useLog(false)
	e.tr.setPane("reviewer-session", string(paneRaw)+"\n")
	e.tick()
	if n := e.featureTells(prompt) - base; n != 2 {
		t.Fatalf("after pass 2 (pane) the reviewer was told %d times, want 2", n)
	}

	// Pass 3: read from log again (hash A) -> not told again.
	useLog(true)
	e.tick()
	if n := e.featureTells(prompt) - base; n != 2 {
		t.Fatalf("after pass 3 (log again) the reviewer was told %d times, want 2", n)
	}

	// Pass 4: read from pane again (hash B) -> not told again.
	useLog(false)
	e.tick()
	if n := e.featureTells(prompt) - base; n != 2 {
		t.Fatalf("after pass 4 (pane again) the reviewer was told %d times, want 2", n)
	}
}
