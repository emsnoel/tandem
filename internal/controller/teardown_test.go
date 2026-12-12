package controller

import (
	"reflect"
	"testing"

	"github.com/emsnoel/tandem/internal/workflow"
)

func unmetByTask(ev RunEvidence) map[string][]string {
	out := map[string][]string{}
	for _, t := range ev.Tasks {
		out[t.ID] = t.Unmet
	}
	return out
}

func TestTeardownEvidenceOfAFinishedRunIsComplete(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	e.passTask(1, 1)
	e.passTask(2, 0)
	ev, err := e.c.TeardownEvidence(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	if ev.RunID != e.runID || ev.State != "finished" || len(ev.Tasks) != 2 {
		t.Fatalf("%+v", ev)
	}
	for _, task := range ev.Tasks {
		if len(task.Unmet) != 0 {
			t.Errorf("task %s of a finished run lacks %v", task.ID, task.Unmet)
		}
	}
}

func TestTeardownEvidenceNamesWhatEachTaskLacks(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	e.passTask(1, 0)
	e.tick() // task 2 is sent and not yet handed back
	ev, err := e.c.TeardownEvidence(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"task-1": nil, "task-2": {"acceptance"}}
	if got := unmetByTask(ev); !reflect.DeepEqual(got, want) {
		t.Fatalf("unmet %v, want %v", got, want)
	}
	if ev.State != "running" {
		t.Errorf("state %s", ev.State)
	}
}

// A run that asks for the whole-feature review owes it until the review passes
// or is waived, so tandem-unpair cannot sign the run off without it (#151).
func TestTeardownEvidenceOwesTheFeatureReviewUntilItPasses(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.acceptAll()
	ev, err := e.c.TeardownEvidence(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	if !ev.FeatureReviewOwed {
		t.Fatalf("every task accepted and no feature review yet: %+v", ev)
	}
	e.featureSettled()
	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(e.featureReply(workflow.ReviewStatusPassed))); err != nil {
		t.Fatal(err)
	}
	if ev, err = e.c.TeardownEvidence(ctx, e.runID); err != nil || ev.FeatureReviewOwed {
		t.Fatalf("after a clean feature review: %+v %v", ev, err)
	}
}

func TestTeardownEvidenceOfARunWithoutTheFeatureReviewOwesNone(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	e.passTask(1, 1)
	e.passTask(2, 0)
	if ev, err := e.c.TeardownEvidence(ctx, e.runID); err != nil || ev.FeatureReviewOwed {
		t.Fatalf("%+v %v", ev, err)
	}
}

func TestTeardownEvidenceOfAWaivedFeatureReviewOwesNone(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.acceptAll()
	e.featureSettled()
	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(e.featureReply(workflow.ReviewStatusChangesRequested, featureFinding))); err != nil {
		t.Fatal(err)
	}
	if ev, err := e.c.TeardownEvidence(ctx, e.runID); err != nil || !ev.FeatureReviewOwed {
		t.Fatalf("a feature review that asked for changes is still owed: %+v %v", ev, err)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "the reviewer cannot read it", "planner"); err != nil {
		t.Fatal(err)
	}
	if ev, err := e.c.TeardownEvidence(ctx, e.runID); err != nil || ev.FeatureReviewOwed {
		t.Fatalf("%+v %v", ev, err)
	}
}
