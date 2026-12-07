package controller

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// bloatFeaturePrompt makes the stored prompt payload larger than 4 MiB.
func (e *cenv) bloatFeaturePrompt() {
	e.t.Helper()
	prompts := e.effects(effectFeatureReviewPrompt)
	h, err := e.art.Put(ctx, bytes.NewReader(bytes.Repeat([]byte("x"), 5<<20)))
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.AdoptArtifact(ctx, h); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.raw().Exec(`UPDATE effects SET payload_hash=? WHERE id=?`, h, prompts[len(prompts)-1].ID); err != nil {
		e.t.Fatal(err)
	}
}

func TestFeaturePromptIsFoundByItsIDWhateverItsSize(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.askFeature()
	if fr := e.featureReview(); fr.PromptEffectID == "" {
		t.Fatal("the prompt id was not stored")
	}
	e.bloatFeaturePrompt()
	e.replyInPane(e.featureReply(workflow.ReviewStatusFailed))
	if st, code := e.runState(); st != "paused" || code != pauseFeatureReview {
		t.Fatalf("readFeatureReview did not take the reply: %s/%s", st, code)
	}
	if err := e.c.WaiveFeatureReview(ctx, e.runID, "the reviewer cannot read it", "planner"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.tick()
	if st, _ := e.runState(); st != "finished" {
		t.Fatalf("run %s", st)
	}
}

func TestRecoverFindsAFeaturePromptOverFourMiB(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startFeature()
	e.pauseOnFailedFeature()
	e.bloatFeaturePrompt()
	if err := e.c.RecoverFeatureReview(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.runState(); st != "running" || e.featureReview().State != state.FeatureReviewOpen {
		t.Fatalf("run %s, review %+v", st, e.featureReview())
	}
}

func TestFeaturePromptListsAtMost300Files(t *testing.T) {
	t.Parallel()
	var files []changedFile
	for i := 0; i < 400; i++ {
		files = append(files, changedFile{Path: fmt.Sprintf("f%03d.go", i), Added: 1})
	}
	text := featureReviewPrompt(featureReviewData{ID: "id", Tasks: 1, Files: files})
	if !strings.Contains(text, "f299.go +1 -0") || strings.Contains(text, "f300.go") || !strings.Contains(text, "and 100 more files; see the working tree") {
		t.Fatalf("prompt:\n%s", text)
	}
	var patch strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&patch, "diff --tandem a/f%03d.go b/f%03d.go\n--- a/f.go\n+++ b/f.go\n+x\n", i, i)
	}
	if n := len(changedFiles(patch.String())); n != 400 {
		t.Fatalf("%d files in the patch", n)
	}
}
