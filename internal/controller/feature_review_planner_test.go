package controller

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// pauseOnFeatureFindings takes a feature run to the pause the reviewer's
// findings cause.
func (e *cenv) pauseOnFeatureFindings() {
	e.t.Helper()
	e.accept("task-1", 1)
	e.clk.advance(time.Second) // resume tells the last acceptance by its time
	e.accept("task-2", 2)
	e.tick() // delivers the prompt
	prompt, _ := e.featurePrompt()
	e.tr.set(prompt.ID, runner.Observation{State: runner.ObsCompleted})
	e.featureSettled()
	e.tr.setPane("reviewer-session", string(encode(e.featureReply(workflow.ReviewStatusChangesRequested, featureFinding)))+"\n")
	for i := 0; i < 4; i++ {
		e.tick()
	}
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview {
		e.t.Fatalf("run %s/%s", st, code)
	}
}

func TestRecoverRefusesAFeatureReviewPause(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFeatureFindings()
	sends := len(e.tr.sends)
	err := e.c.Recover(ctx, e.runID)
	want := "the feature review asked for changes, so recover sends nothing. Append fix tasks to the plan and run tandem-handoff --resume, or finish without them with tandem build accept --feature-review --because TEXT."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
	if len(e.tr.sends) != sends {
		t.Fatal("recover sent something")
	}
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview {
		t.Fatalf("run %s/%s", st, code)
	}
}

func TestWaiveFeatureReviewFinishesTheRun(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "fine", "planner"); !errors.Is(err, workflow.ErrConflict) {
		t.Fatalf("a running run: %v", err)
	}
	e.pauseOnFeatureFindings()
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "  ", "planner"); !errors.Is(err, workflow.ErrInvalidTransition) {
		t.Fatalf("an empty reason: %v", err)
	}
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview {
		t.Fatalf("a refused waive moved the run to %s/%s", st, code)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "the findings are style only", "planner"); err != nil {
		t.Fatal(err)
	}
	fr := e.featureReview()
	if fr.State != state.FeatureReviewWaived || fr.ReasonHash == "" || fr.ResultHash == "" {
		t.Fatalf("feature review %+v", fr)
	}
	if !strings.Contains(e.readArtifact(fr.ReasonHash), "the findings are style only") {
		t.Fatal("the reason is not stored")
	}
	if st, _ := e.runState(); st != "running" || len(e.effects(effectNotify)) != 1 {
		t.Fatalf("run %s, %d notices", st, len(e.effects(effectNotify)))
	}
	e.tick()
	e.tick()
	if st, _ := e.runState(); st != "finished" {
		t.Fatalf("run %s", st)
	}
	var jobs, waivers int
	e.raw().QueryRow(`SELECT count(*) FROM jobs WHERE kind='reviewer'`).Scan(&jobs)
	e.raw().QueryRow(`SELECT count(*) FROM waivers`).Scan(&waivers)
	if jobs != 2 || waivers != 0 {
		t.Fatalf("reviewer jobs %d, waivers %d", jobs, waivers)
	}
}

func TestResumeFromAFeatureReviewPauseReviewsTheWholeFeatureAgain(t *testing.T) {
	t.Parallel()
	e := newEditableResumeEnv(t, twoTaskPlan)
	e.startFeature()
	e.pauseOnFeatureFindings()
	oldReview := e.featureReview()
	e.stopToPaused()
	if err := e.c.Recover(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	old := e.runID
	if err := e.st.ArchiveRun(ctx, old); err != nil {
		t.Fatal(err)
	}
	e.editResumePlan(twoTaskPlan + "\n### Task 3: Fix the findings\n\nFix what the review found.\n")
	id, err := e.c.Start(ctx, e.startRequest(func(r *StartRequest) { r.ResumeFrom, r.FeatureReview = ResumeLatest, true }))
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	e.runID = id
	tasks := e.tasks()
	if len(tasks) != 3 || tasks[0].AcceptedAttemptID == "" || tasks[1].AcceptedAttemptID == "" || tasks[2].AcceptedAttemptID != "" {
		t.Fatalf("carried %+v", tasks)
	}
	if e.featureRows() != 0 {
		t.Fatal("the new run opened a feature review before its task was built")
	}
	third := e.acceptTask(3)
	if third.TaskID != "task-3" {
		t.Fatalf("built %s", third.TaskID)
	}
	if st, code := e.runState(); st != "running" || code != "" {
		t.Fatalf("run %s/%s", st, code)
	}
	fr := e.featureReview()
	if fr.ID == oldReview.ID || fr.BaseHash != oldReview.BaseHash || fr.State != state.FeatureReviewOpen {
		t.Fatalf("new review %+v, old %+v", fr, oldReview)
	}
	_, text := e.featurePrompt()
	for _, want := range []string{"across all 3 tasks", "work1.txt +1 -0", "work2.txt +1 -0", "work3.txt +1 -0",
		"+work for task 1", "+work for task 2", "+work for task 3"} {
		if !strings.Contains(text, want) {
			t.Errorf("the prompt leaves out %q:\n%s", want, text)
		}
	}
}
