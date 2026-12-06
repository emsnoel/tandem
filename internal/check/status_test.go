package check

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestBeginEndLeavesOnlyLast(t *testing.T) {
	t.Parallel()
	relay := t.TempDir()
	Begin(relay, Running{Kind: "task", AttemptID: "a", LogPath: "/x.log", TaskID: "T1", TaskNumber: 1, TaskCount: 2, Attempt: 1, StartedMS: 5})
	if _, err := os.Stat(filepath.Join(relay, "check-running.json")); err != nil {
		t.Fatalf("running file missing: %v", err)
	}
	End(relay, Finished{Kind: "task", AttemptID: "a", LogPath: "/x.log", Passed: true, ElapsedMS: 7, FinishedMS: 12})
	if _, err := os.Stat(filepath.Join(relay, "check-running.json")); !os.IsNotExist(err) {
		t.Fatalf("running file should be gone: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(relay, "check-last.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f Finished
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if f != (Finished{Kind: "task", AttemptID: "a", LogPath: "/x.log", Passed: true, ElapsedMS: 7, FinishedMS: 12}) {
		t.Fatalf("unexpected record: %+v", f)
	}
	entries, _ := os.ReadDir(relay)
	if len(entries) != 1 {
		t.Fatalf("want only check-last.json, got %v", entries)
	}
}

func TestBeginEndMissingDirIsQuiet(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "nope", "relay")
	Begin(missing, Running{Kind: "baseline"})
	End(missing, Finished{Kind: "baseline"})
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("a missing relay must stay missing: %v", err)
	}
}
