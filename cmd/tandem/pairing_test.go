package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPairingWithoutManifest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TANDEM_STATE_HOME", home)
	t.Setenv("HERDR_PANE_ID", "")
	t.Setenv("HERDR_TANDEM_CONFIG", filepath.Join(home, "user.json"))
	t.Setenv("PATH", home)
	if err := os.WriteFile(filepath.Join(home, "codex"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "user.json"), []byte(`{"adapters":{"claude":{"path":"/bin/sh","model":"opus","effort":"high","args":["private"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"HERDR_PLANNER_MODEL", "HERDR_PLANNER_EFFORT", "HERDR_REVIEWER_EFFORT", "HERDR_REVIEWER_MODEL"} {
		t.Setenv(k, "")
	}
	root := t.TempDir()
	preview := func(dir string) string {
		return captureStdout(t, func() int { return cmdConfig([]string{"pairing", "--root", dir}) })
	}
	path := filepath.Join(home, "last-pairing.json")
	if got := preview(root); !strings.Contains(got, `"last":null`) || !strings.Contains(got, `"claude":true`) || !strings.Contains(got, `"codex":true`) || !strings.Contains(got, `"agy":false`) {
		t.Fatal(got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("preview wrote preferences")
	}
	args := []string{"pairing", "--remember", "--root", root, "--planner", "claude", "--builder", "codex", "--builder-model", "a model", "--builder-effort", "high", "--builder-autonomy", "full", "--reviewer", "claude", "--reviewer-model", "sonnet", "--running-builder", "codex", "--running-reviewer", "claude"}
	if rc := cmdConfig(args); rc != 0 {
		t.Fatal(rc)
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "full") {
		t.Fatalf("%s %v", raw, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("not private: %v %v", info, err)
	}
	var result struct {
		Last pairing
		Args []string `json:"reuse_args"`
	}
	if err := json.Unmarshal([]byte(preview(t.TempDir())), &result); err != nil {
		t.Fatal(err)
	}
	want := []string{"--builder", "codex", "--builder-model", "a model", "--builder-effort", "high", "--reviewer", "claude", "--reviewer-model", "sonnet"}
	if !reflect.DeepEqual(result.Args, want) || result.Last.Planner != (pairChoice{"claude", "opus", "high"}) {
		t.Fatalf("%+v", result)
	}
	if rc := cmdConfig(args[:len(args)-2]); rc == 0 {
		t.Fatal("incomplete pair saved")
	}
	if got, _ := os.ReadFile(path); string(got) != string(raw) {
		t.Fatal("incomplete pair overwrote history")
	}
	if files, _ := os.ReadDir(root); len(files) != 0 {
		t.Fatal(files)
	}
}

func TestPairingChangesAndCorruptHistory(t *testing.T) {
	root := doctorRepo(t, `{"builder":{"kind":"codex","model":"old"},"reviewer":{"kind":"claude","model":"old"}}`)
	home := t.TempDir()
	t.Setenv("TANDEM_STATE_HOME", home)
	path := filepath.Join(home, "last-pairing.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lastPair(path); err == nil {
		t.Fatal("accepted corrupt history")
	}
	if rc := cmdConfig([]string{"pairing", "--root", root, "--remember", "--planner", "codex", "--running-builder", "agy", "--running-reviewer", "copilot"}); rc != 0 {
		t.Fatal(rc)
	}
	got, err := lastPair(path)
	if err != nil || got.Builder != (pairChoice{Kind: "agy"}) || got.Reviewer != (pairChoice{Kind: "copilot"}) {
		t.Fatalf("%+v %v", got, err)
	}
}
