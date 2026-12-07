package controller

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/emsnoel/tandem/internal/artifact"
)

func TestFeatureReviewBaseOnStartAndResume(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                      string
		startReview, resumeReview bool
	}{
		{"keep original base", true, true},
		{"capture base when enabling at resume", false, true},
		{"omit base when disabling at resume", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newCEnv(t)
			start := func(from string, enabled bool, taskID string) string {
				t.Helper()
				id, err := e.c.Start(ctx, e.startRequest(func(req *StartRequest) {
					req.ResumeFrom = from
					req.FeatureReview = enabled
				}))
				if err != nil {
					t.Fatal(err)
				}
				e.runID = id
				run, err := e.st.GetRun(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				var cfg map[string]json.RawMessage
				if err := json.Unmarshal([]byte(e.readArtifact(run.ConfigHash)), &cfg); err != nil {
					t.Fatal(err)
				}
				if !enabled {
					if cfg["feature_review"] != nil || cfg["feature_base"] != nil {
						t.Fatalf("disabled feature review is in the run config: %s", e.readArtifact(run.ConfigHash))
					}
					return ""
				}
				var base string
				if string(cfg["feature_review"]) != "true" || json.Unmarshal(cfg["feature_base"], &base) != nil || base == "" {
					t.Fatalf("enabled feature review needs a snapshot base: %s", e.readArtifact(run.ConfigHash))
				}
				if (from == "" || !tc.startReview) && base != e.current(taskID).StartSnapshotHash {
					t.Fatalf("feature base %s differs from the start snapshot", base)
				}
				return base
			}
			originalBase := start("", tc.startReview, "task-1")
			e.acceptTask(1)
			old := e.stopAndArchive("task-2")
			resumedBase := start(old, tc.resumeReview, "task-2")
			if tc.startReview && tc.resumeReview {
				if resumedBase != originalBase || resumedBase == e.current("task-2").StartSnapshotHash {
					t.Fatalf("resumed feature base = %s, want original base %s distinct from the resumed start", resumedBase, originalBase)
				}
				output := filepath.Join(t.TempDir(), "export")
				if _, err := e.c.Export(ctx, e.runID, output); err != nil {
					t.Fatal(err)
				}
				exported, err := artifact.Open(output)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := exported.ReadAll(ctx, originalBase, 1<<20); err != nil {
					t.Fatalf("export lacks the original feature base %s: %v", originalBase, err)
				}
			}
		})
	}
}
