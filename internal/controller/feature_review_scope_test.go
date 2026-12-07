package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/workflow"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/artifact"
	"github.com/emsnoel/tandem/internal/state"
)

func TestFeatureReviewOfAPatchOverFourMiBQueuesACutPrompt(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.acceptAll()
	// Six 900 KiB files render to over 4 MiB of patch text.
	line := strings.Repeat("x", 39) + "\n"
	body := strings.Repeat(line, 900<<10/len(line))
	for i := 0; i < 6; i++ {
		write(t, e.root, fmt.Sprintf("big%d.txt", i), body)
	}
	run, err := e.st.GetRun(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := e.c.config(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	fr, err := e.c.captureFeature(ctx, run, cfg, "large-feature-review")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := e.art.ReadAll(ctx, fr.PatchHash, 256<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.c.renderedPatch(ctx, raw); err == nil {
		t.Fatal("the patch renders under 4 MiB, so the test proves nothing")
	}
	hash, err := e.c.featurePromptHash(ctx, cfg, fr, 2)
	if err != nil {
		t.Fatal(err)
	}
	text := e.readArtifact(hash)
	if !strings.Contains(text, "[patch cut here at 48 KiB;") {
		t.Fatal("the prompt does not say where it cut")
	}
	if len(text) > maxFeaturePatchBytes+8<<10 {
		t.Fatalf("the prompt is %d bytes", len(text))
	}
	want := 900 << 10 / len(line)
	for i := 0; i < 6; i++ {
		if !strings.Contains(text, fmt.Sprintf("big%d.txt +%d -0", i, want)) {
			t.Errorf("the file list leaves out big%d.txt:\n%.600s", i, text)
		}
	}
	for _, f := range []string{"work1.txt +1 -0", "work2.txt +1 -0"} {
		if !strings.Contains(text, f) {
			t.Errorf("the file list leaves out %q", f)
		}
	}
}

func TestExportOfAWaivedFeatureReviewCopiesItsArtifacts(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFailedFeature()
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "the reviewer cannot read it", "planner"); err != nil {
		t.Fatal(err)
	}
	fr := e.featureReview()
	if fr.State != state.FeatureReviewWaived || fr.ResultHash == "" || fr.ReasonHash == "" {
		t.Fatalf("review %+v", fr)
	}
	output := filepath.Join(t.TempDir(), "export")
	m, err := e.c.Export(ctx, e.runID, output)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.FeatureReviews) != 1 {
		t.Fatalf("manifest lists %d feature reviews", len(m.FeatureReviews))
	}
	got := m.FeatureReviews[0]
	want := ExportFeatureReview{ID: fr.ID, State: state.FeatureReviewWaived, BaseHash: fr.BaseHash, TreeHash: fr.TreeHash,
		PatchHash: fr.PatchHash, ResultHash: fr.ResultHash, ReasonHash: fr.ReasonHash}
	if got != want {
		t.Fatalf("manifest %+v, want %+v", got, want)
	}
	exported, err := artifact.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	for name, hash := range map[string]string{"patch": fr.PatchHash, "reply": fr.ResultHash, "reason": fr.ReasonHash, "base": fr.BaseHash} {
		if _, err := exported.ReadAll(ctx, hash, 1<<20); err != nil {
			t.Errorf("the export lacks the %s %s: %v", name, hash, err)
		}
	}
}

func TestResumeWithoutAFeatureBaseSaysSoInThePrompt(t *testing.T) {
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
	old := e.stopAndArchive("task-2")
	start(old, true)
	run, err := e.st.GetRun(ctx, e.runID)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal([]byte(e.readArtifact(run.ConfigHash)), &cfg); err != nil {
		t.Fatal(err)
	}
	if string(cfg["feature_base_carried"]) != `["task-1"]` {
		t.Fatalf("the run config does not say the base is the resume: %s", e.readArtifact(run.ConfigHash))
	}
	e.acceptTask(2)
	_, text := e.featurePrompt()
	first, _, _ := strings.Cut(text, "\n")
	wantFirst := "Review the changes this run made since it resumed. These tasks were built before the feature review was on and are not in the patch: task-1."
	if first != wantFirst {
		t.Fatalf("first line %q", first)
	}
	if strings.Contains(text, "across all") || !strings.Contains(text, "work2.txt +1 -0") || strings.Contains(text, "work1.txt") {
		t.Fatalf("the prompt:\n%s", text)
	}
}

func TestFeatureReviewChangedFilesCounts(t *testing.T) {
	t.Parallel()
	patch := "diff --tandem a/a b.txt b/a b.txt\nnew file mode 100644\n--- /dev/null\n+++ b/a b.txt\n+one\n+++two\n" +
		"diff --tandem a/c.go b/c.go\n--- a/c.go\n+++ b/c.go\n-gone\n+new\n keep\n" +
		"diff --tandem a/bin b/bin\nBinary files differ: before - after abc\n"
	got := changedFiles(patch)
	want := []changedFile{{"a b.txt", 2, 0}, {"c.go", 1, 1}, {"bin", 0, 0}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFeaturePatchIsCutAt48KiB(t *testing.T) {
	t.Parallel()
	text := featureReviewPrompt(featureReviewData{ID: "id", Tasks: 1, Patch: strings.Repeat("é", 40<<10)})
	if !strings.Contains(text, "patch cut here at 48 KiB; the rest is in the working tree") {
		t.Fatal("the cut is not reported")
	}
	if len(text) > 49<<10+4<<10 || !strings.HasSuffix(strings.TrimSpace(text), "working tree]") {
		t.Fatalf("prompt is %d bytes", len(text))
	}
}

func TestFeaturePromptNamesTheConventionsFile(t *testing.T) {
	t.Parallel()
	with := featureReviewPrompt(featureReviewData{ID: "id", Tasks: 2, Root: "/repo", Conventions: "AGENTS.md"})
	without := featureReviewPrompt(featureReviewData{ID: "id", Tasks: 2, Root: "/repo"})
	if !strings.Contains(with, "Read /repo/AGENTS.md first; it holds this project's rules.") || strings.Contains(without, "Read /repo") {
		t.Fatalf("with:\n%s\nwithout:\n%s", with, without)
	}
}

func TestRecoverOnSourceMutatedCancelsTheOldPromptSoNoTickPausesOnIt(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.askFeature()
	first, _ := e.featurePrompt()
	write(t, e.root, "late.txt", "edited after the review began\n")
	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(e.featureReply(workflow.ReviewStatusPassed))); !errors.Is(err, workflow.ErrIncompleteEvidence) {
		t.Fatalf("err = %v", err)
	}
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.st.GetEffect(ctx, first.ID); got.State == "delivering" || got.State == "delivery_unknown" {
		t.Fatalf("the old prompt is still %s", got.State)
	}
	e.clk.advance(11 * time.Minute)
	for i := 0; i < 3; i++ {
		e.tick()
	}
	if run, _ := e.st.GetRun(ctx, e.runID); run.PauseEffectID == first.ID {
		t.Fatalf("the run paused on the old prompt: %s/%s", run.State, run.PauseCode)
	}
}

func TestRecoverSupersedesAFeatureReviewWhoseTreeChanged(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.acceptAll()
	e.tick()
	first := e.featureReview()
	write(t, e.root, "late.txt", "edited after the review began\n")
	if err := e.c.RecordFeatureReviewRaw(ctx, e.runID, encode(e.featureReply(workflow.ReviewStatusPassed))); !errors.Is(err, workflow.ErrIncompleteEvidence) {
		t.Fatalf("err = %v", err)
	}
	if st, code := e.runState(); st != "paused" || code != pauseSourceMutated {
		t.Fatalf("run %s/%s", st, code)
	}
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if st, code := e.runState(); st != "running" || code != "" {
		t.Fatalf("run %s/%s", st, code)
	}
	if old, _, _ := e.st.GetFeatureReview(ctx, first.ID); old.State != state.FeatureReviewSuperseded {
		t.Fatalf("the first review is %s", old.State)
	}
	fresh := e.featureReview()
	if fresh.ID == first.ID || fresh.State != state.FeatureReviewOpen || fresh.TreeHash == first.TreeHash {
		t.Fatalf("fresh %+v, first %+v", fresh, first)
	}
	if done, _ := e.st.FeatureReviewDone(ctx, e.runID); done || len(e.effects(effectFeatureReviewPrompt)) != 2 {
		t.Fatalf("done %v, %d prompts", done, len(e.effects(effectFeatureReviewPrompt)))
	}
	// The new review is answered and finishes the run.
	e.tick()
	prompts := e.effects(effectFeatureReviewPrompt)
	e.tr.set(prompts[1].ID, runner.Observation{State: runner.ObsCompleted})
	e.replyInPane(e.featureReply(workflow.ReviewStatusPassed))
	if st, _ := e.runState(); st != "finished" {
		t.Fatalf("run %s", st)
	}
}
