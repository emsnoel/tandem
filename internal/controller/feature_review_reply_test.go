package controller

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

func TestFeatureReviewRepliesMoveTheRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status, wantState, wantCode string
		findings                    []workflow.Finding
	}{
		{workflow.ReviewStatusPassed, "finished", "", nil},
		{workflow.ReviewStatusChangesRequested, "paused", pauseFeatureReview, []workflow.Finding{featureFinding}},
		{workflow.ReviewStatusFailed, "paused", pauseFeatureReview, nil},
	} {
		t.Run(tc.status, func(t *testing.T) {
			t.Parallel()
			e := newCEnv(t)
			e.startFeature()
			e.acceptAll()
			e.tick() // delivers the prompt
			prompt, _ := e.featurePrompt()
			e.tr.set(prompt.ID, runner.Observation{State: runner.ObsCompleted})
			e.featureSettled()
			e.tr.setPane("reviewer-session", string(encode(e.featureReply(tc.status, tc.findings...)))+"\n")
			for i := 0; i < 4; i++ {
				e.tick()
			}
			if st, code := e.runState(); st != tc.wantState || code != tc.wantCode {
				t.Fatalf("run %s/%s, want %s/%s", st, code, tc.wantState, tc.wantCode)
			}
			if got := e.featureReview().State; got != tc.status {
				t.Fatalf("feature review %s", got)
			}
			if e.accepted() != 2 {
				t.Fatalf("%d tasks accepted", e.accepted())
			}
			if got, _ := e.st.GetEffect(ctx, prompt.ID); got.State != "acknowledged" {
				t.Fatalf("the prompt is %s", got.State)
			}
		})
	}
}

func TestFeatureReviewRefusesAReplyThatDoesNotMatch(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*workflow.ReviewResult){
		"a wrong tree":    func(r *workflow.ReviewResult) { r.TreeHash = strings.Repeat("a", 64) },
		"a wrong patch":   func(r *workflow.ReviewResult) { r.PatchHash = strings.Repeat("b", 64) },
		"a wrong id":      func(r *workflow.ReviewResult) { r.JobID = strings.Repeat("c", 32) },
		"a wrong attempt": func(r *workflow.ReviewResult) { r.AttemptID = strings.Repeat("d", 32) },
		"no findings": func(r *workflow.ReviewResult) {
			r.Status, r.Findings = workflow.ReviewStatusChangesRequested, []workflow.Finding{}
		},
		"a status of its own": func(r *workflow.ReviewResult) { r.Status = "looks fine" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newCEnv(t)
			e.startFeature()
			e.acceptAll()
			e.tick()
			prompt, _ := e.featurePrompt()
			reply := e.featureReply(workflow.ReviewStatusPassed)
			mutate(&reply)
			err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(reply))
			if !errors.Is(err, workflow.ErrIncompleteEvidence) {
				t.Fatalf("err = %v", err)
			}
			if st, _ := e.runState(); st != "running" || e.featureReview().State != state.FeatureReviewOpen || len(e.effects(effectNotify)) != 0 {
				t.Fatalf("a refused reply changed the run: %s, review %s", st, e.featureReview().State)
			}
			if got, _ := e.st.GetEffect(ctx, prompt.ID); got.State == "acknowledged" {
				t.Fatal("a refused reply acknowledged the prompt")
			}
		})
	}
	t.Run("trailing data and unknown fields", func(t *testing.T) {
		t.Parallel()
		e := newCEnv(t)
		e.startFeature()
		e.acceptAll()
		good := string(encode(e.featureReply(workflow.ReviewStatusPassed)))
		for _, raw := range []string{good + `{"x":1}`, strings.Replace(good, `"findings"`, `"extra":1,"findings"`, 1)} {
			if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, []byte(raw)); !errors.Is(err, workflow.ErrIncompleteEvidence) {
				t.Fatalf("err = %v for %s", err, raw)
			}
		}
	})
}

func TestLateFeatureReviewPassAfterAnUnknownDeliveryFinishes(t *testing.T) {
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
	prompt, _ := e.featurePrompt()
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s", st, code)
	}
	if got, _ := e.st.GetEffect(ctx, prompt.ID); got.State != "delivery_unknown" {
		t.Fatalf("the prompt is %s", got.State)
	}
	e.featureSettled()
	e.tr.setPane("reviewer-session", string(encode(e.featureReply(workflow.ReviewStatusPassed)))+"\n")
	for i := 0; i < 4; i++ {
		e.tick()
		if st, code := e.runState(); st == "paused" && len(e.effects(effectNotify)) > 0 {
			t.Fatalf("paused %s with the notice queued", code)
		}
	}
	if st, _ := e.runState(); st != "finished" {
		t.Fatalf("run %s", st)
	}
}

func TestChangesRequestedReplyIsOneCallThatChangesReviewPromptAndRun(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	prompt := e.askFeature()
	db := e.raw()
	if _, err := db.Exec(`CREATE TRIGGER fail_run BEFORE UPDATE ON runs WHEN NEW.pause_code='feature_review' BEGIN SELECT RAISE(ABORT,'no pause'); END`); err != nil {
		t.Fatal(err)
	}
	reply := e.featureReply(workflow.ReviewStatusChangesRequested, featureFinding)
	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(reply)); err == nil {
		t.Fatal("the reply was recorded with the run update failing")
	}
	got, err := e.st.GetEffect(ctx, prompt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st, code := e.runState(); st != "running" || code != "" || e.featureReview().State != state.FeatureReviewOpen || got.State == "acknowledged" {
		t.Fatalf("a failed call left run %s/%s, review %s, prompt %s", st, code, e.featureReview().State, got.State)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_run`); err != nil {
		t.Fatal(err)
	}
	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(reply)); err != nil {
		t.Fatal(err)
	}
	got, _ = e.st.GetEffect(ctx, prompt.ID)
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview || e.featureReview().State != state.FeatureReviewChangesRequested || got.State != "acknowledged" {
		t.Fatalf("run %s/%s, review %s, prompt %s", st, code, e.featureReview().State, got.State)
	}
}

func TestFeatureReplyWithAnOpenHighFindingIsRefusedAndThenTimesOut(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	prompt := e.askFeature()
	high := workflow.Finding{Severity: workflow.SeverityHigh, Path: "work2.txt", Disposition: workflow.DispositionOpen, Message: "task 2 breaks task 1"}
	told := func() int {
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
	before := told()
	sent := func() int { return told() - before }
	e.replyInPane(e.featureReply(workflow.ReviewStatusPassed, high))
	if e.featureReview().State != state.FeatureReviewOpen {
		t.Fatalf("the reply was recorded as %s", e.featureReview().State)
	}
	if st, _ := e.runState(); st != "running" {
		t.Fatalf("run %s", st)
	}
	if n := sent(); n != 1 {
		t.Fatalf("the reviewer was told %d times", n)
	}
	e.tick()
	e.tick()
	if n := sent(); n != 1 {
		t.Fatalf("the same reply was told again: %d", n)
	}
	e.tr.mu.Lock()
	last := e.tr.sends[len(e.tr.sends)-1]
	e.tr.mu.Unlock()
	if last.SessionID != "reviewer-session" {
		t.Fatalf("the reason went to %q", last.SessionID)
	}
	msg, _ := e.art.ReadAll(ctx, last.PromptHash, 1<<20)
	if !strings.Contains(string(msg), "Tandem rejected your review") || !strings.Contains(string(msg), "high") {
		t.Fatalf("message %q", msg)
	}
	// A different refused reply is told again.
	other := e.featureReply(workflow.ReviewStatusPassed, high)
	other.Findings[0].Message = "another wording"
	e.replyInPane(other)
	if n := sent(); n != 2 {
		t.Fatalf("a new reply was told %d times in all", n)
	}
	e.clk.advance(11 * time.Minute)
	e.tick()
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s", st, code)
	}
	if run, _ := e.st.GetRun(ctx, e.runID); run.PauseEffectID != prompt.ID {
		t.Fatalf("the pause waits on %q", run.PauseEffectID)
	}
}

func TestFeaturePromptStatesTheOpenHighFindingRule(t *testing.T) {
	t.Parallel()
	text := featureReviewPrompt(featureReviewData{ID: "id", Tasks: 2})
	if !strings.Contains(text, "passed cannot carry an open finding of severity high or critical") {
		t.Fatalf("the prompt leaves out the rule:\n%s", text)
	}
}

func TestFeatureReviewPausesAtOnceWhenReviewerHitsUsageLimit(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.reviewerKind = "codex"
	e.startFeature()
	e.acceptAll()
	e.tick()
	e.featureSettled()
	limitLine := "■ You've hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro) or try again at 11:03 AM."
	e.tr.setPane("reviewer-session", "› Review the whole feature.\n\n  "+limitLine+"\n\n› Ask Codex to do anything\n")
	e.tick()

	if st, code := e.runState(); st != "paused" || code != pauseReview {
		t.Fatalf("run %s/%s; want paused/%s", st, code, pauseReview)
	}
	limitPath := filepath.Join(RunDir(e.relay, e.runID), ReviewerLimitFile)
	gotLimit, err := os.ReadFile(limitPath)
	if err != nil {
		t.Fatalf("read %s: %v", limitPath, err)
	}
	if strings.TrimSpace(string(gotLimit)) != limitLine {
		t.Fatalf("reviewer-limit.txt = %q, want %q", strings.TrimSpace(string(gotLimit)), limitLine)
	}

	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(e.featureReply(workflow.ReviewStatusPassed))); err != nil {
		t.Fatalf("RecordFeatureReviewRaw: %v", err)
	}
	if st, _ := e.runState(); st != "running" {
		t.Fatalf("run %s after recorded feature review; want running", st)
	}
	if _, err := os.Stat(limitPath); !os.IsNotExist(err) {
		t.Fatalf("reviewer-limit.txt still exists after feature review recorded: %v", err)
	}
}
