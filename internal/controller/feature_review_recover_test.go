package controller

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/workflow"
)

// featureShape is what a plain Recover must leave alone.
type featureShape struct {
	State, Code string
	Rows        int
	Prompts     []string // the state of each feature prompt
	Sends       int
}

func (e *cenv) featureShape() featureShape {
	e.t.Helper()
	st, code := e.runState()
	s := featureShape{State: st, Code: code, Rows: e.featureRows(), Sends: e.tr.attempts}
	for _, p := range e.effects(effectFeatureReviewPrompt) {
		s.Prompts = append(s.Prompts, p.State)
	}
	return s
}

// pauseOnUnknownFeaturePrompt leaves the run paused review_unknown on a feature
// prompt that was delivered and then never answered.
func (e *cenv) pauseOnUnknownFeaturePrompt() {
	e.t.Helper()
	e.startFeature()
	e.askFeature()
	e.tick()
	e.clk.advance(11 * time.Minute)
	e.tick()
	if st, code := e.runState(); st != "paused" || code != pauseReview {
		e.t.Fatalf("run %s/%s", st, code)
	}
}

func (e *cenv) pauseOnUnsureFeatureDelivery() {
	e.t.Helper()
	e.pauseOnUnknownFeaturePrompt()
	prompt, _ := e.featurePrompt()
	if _, err := e.raw().Exec(`UPDATE effects SET state='delivery_unknown' WHERE id=?`, prompt.ID); err != nil {
		e.t.Fatal(err)
	}
}

func (e *cenv) pauseOnMutatedFeatureSource() {
	e.t.Helper()
	e.startFeature()
	e.acceptAll()
	e.tick()
	write(e.t, e.root, "late.txt", "edited after the review began\n")
	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(e.featureReply(workflow.ReviewStatusPassed))); !errors.Is(err, workflow.ErrIncompleteEvidence) {
		e.t.Fatalf("err = %v", err)
	}
	if st, code := e.runState(); st != "paused" || code != pauseSourceMutated {
		e.t.Fatalf("run %s/%s", st, code)
	}
}

func TestPlainRecoverLeavesAFeatureReviewAlone(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		pause   func(*cenv)
		refused bool
	}{
		"a failed review":                    {func(e *cenv) { e.startFeature(); e.pauseOnFailedFeature() }, true},
		"a review_unknown on a sent prompt":  {(*cenv).pauseOnUnknownFeaturePrompt, false},
		"a review_unknown on an unsure send": {(*cenv).pauseOnUnsureFeatureDelivery, false},
		"source_mutated with an open review": {(*cenv).pauseOnMutatedFeatureSource, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newCEnv(t)
			c.pause(e)
			before := e.featureShape()
			err := e.c.Recover(ctx, e.runID)
			if c.refused && err != errFeatureReviewPause {
				t.Fatalf("err = %v, want the feature review pause", err)
			}
			if after := e.featureShape(); !reflect.DeepEqual(before, after) {
				t.Fatalf("recover changed the feature review (err %v)\nbefore %+v\nafter  %+v", err, before, after)
			}
		})
	}
}

func TestRecoverFeatureReviewActsOnAFailedReviewAndAnUnsureSend(t *testing.T) {
	t.Parallel()
	t.Run("a failed review is reopened", func(t *testing.T) {
		t.Parallel()
		e := newCEnv(t)
		e.startFeature()
		e.pauseOnFailedFeature()
		if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
			t.Fatal(err)
		}
		if st, code := e.runState(); st != "running" || code != "" || e.featureRows() != 2 || len(e.effects(effectFeatureReviewPrompt)) != 2 {
			t.Fatalf("run %s/%s, %d rows, %d prompts", st, code, e.featureRows(), len(e.effects(effectFeatureReviewPrompt)))
		}
	})
	t.Run("an unsure send is typed again", func(t *testing.T) {
		t.Parallel()
		e := newCEnv(t)
		e.pauseOnUnsureFeatureDelivery()
		before := e.tr.attempts
		if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
			t.Fatal(err)
		}
		if e.tr.attempts != before+1 || e.delivered()[effectFeatureReviewPrompt] != 2 {
			t.Fatalf("sends %d -> %d, delivered %v", before, e.tr.attempts, e.delivered())
		}
	})
}

// A crash between InsertDerivedPrompt and SetFeatureReviewPrompt leaves a
// second prompt that no review names. The retry must find it, not add a third.
// The crash is set up by hand with the store calls reopenFeatureReview makes,
// stopping before SetFeatureReviewPrompt.
func TestRecoverAfterACrashBeforeThePromptIsStoredAddsNoSecondPrompt(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFailedFeature()
	failed := e.featureReview()
	run, err := e.st.GetRun(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := storedConfig(ctx, e.st, e.art, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	fr, err := e.c.featureReviewRow(ctx, run, cfg, derive(failed.ID, "again"))
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := e.st.RunTasks(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := e.c.featurePromptHash(ctx, cfg, fr, len(tasks))
	if err != nil {
		t.Fatal(err)
	}
	first := e.effects(effectFeatureReviewPrompt)[0]
	orphan, err := e.st.InsertDerivedPrompt(ctx, first.ID, effectFeatureReviewPrompt, prompt)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if n := len(e.effects(effectFeatureReviewPrompt)); n != 2 {
		t.Fatalf("%d feature prompts, want 2", n)
	}
	if got := e.featureReview(); got.ID != fr.ID || got.PromptEffectID != orphan.ID {
		t.Fatalf("open review %s asks %s, want %s asking %s", got.ID, got.PromptEffectID, fr.ID, orphan.ID)
	}
}
