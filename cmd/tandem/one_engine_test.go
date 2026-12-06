package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/paths"
)

func TestStartIsDurableWithNoSetting(t *testing.T) {
	t.Setenv("TANDEM_BUILD_ENGINE", "")
	e := newCLI(t)
	rc, got, errOut := e.start()
	if rc != exitcode.OK {
		t.Fatalf("start with no engine setting: rc %d %q", rc, errOut)
	}
	if got["engine"] != "durable" {
		t.Errorf("engine %v, want durable", got["engine"])
	}
	if _, err := os.Stat(filepath.Join(paths.Relay(e.root), "active-run.json")); err != nil {
		t.Errorf("no active-run.json after a start: %v", err)
	}
}

func TestEngineSettingRules(t *testing.T) {
	for _, tc := range []struct {
		name, env, manifest string
		refused             string // the setting a refusal must name; empty starts
	}{
		{name: "unset"},
		{name: "env durable", env: "durable"},
		{name: "file durable", manifest: `{"build_engine":"durable"}`},
		{name: "env legacy", env: "legacy", refused: "TANDEM_BUILD_ENGINE"},
		{name: "env typo", env: "durabel", refused: "TANDEM_BUILD_ENGINE"},
		{name: "file legacy", manifest: `{"build_engine":"legacy"}`, refused: "build_engine"},
		{name: "file typo", manifest: `{"build_engine":"durabel"}`, refused: "build_engine"},
		{name: "file not a string", manifest: `{"build_engine":5}`, refused: "build_engine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TANDEM_BUILD_ENGINE", tc.env)
			e := newCLI(t)
			if tc.manifest != "" {
				if err := os.WriteFile(filepath.Join(e.root, ".tandem.json"), []byte(tc.manifest), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			rc, _, errOut := e.start()
			_, markerErr := os.Stat(filepath.Join(paths.Relay(e.root), "active-run.json"))
			if tc.refused == "" {
				if rc != exitcode.OK || markerErr != nil {
					t.Fatalf("rc %d, marker %v, %q", rc, markerErr, errOut)
				}
				return
			}
			if rc == exitcode.OK || !strings.Contains(errOut, tc.refused) || !strings.Contains(errOut, "legacy engine is gone") {
				t.Fatalf("want a refusal naming %s: rc %d %q", tc.refused, rc, errOut)
			}
			if markerErr == nil {
				t.Error("a refused start left a run marker")
			}
			if _, err := os.Stat(e.home); !os.IsNotExist(err) {
				t.Errorf("a refused start wrote state: %v", err)
			}
		})
	}
}

func TestContinueOnALeftoverLegacyBuildGetsTheLegacyAnswer(t *testing.T) {
	t.Setenv("TANDEM_BUILD_ENGINE", "")
	e := newCLI(t)
	rec := paths.LegacyBuildRecord(paths.Relay(e.root))
	if err := os.MkdirAll(filepath.Dir(rec), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rec, []byte(`{"state":"running"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, _, errOut := e.start("--resume-only")
	if rc != exitcode.ManualGate || !strings.Contains(errOut, "legacy engine is gone") {
		t.Fatalf("--resume-only beside build.json: rc %d %q", rc, errOut)
	}
}

func TestStopTakesOnlyItsOwnFlags(t *testing.T) {
	t.Setenv("TANDEM_BUILD_ENGINE", "")
	e := newCLI(t)
	if rc, _, errOut := e.start(); rc != exitcode.OK {
		t.Fatalf("start: rc %d %q", rc, errOut)
	}
	for _, flag := range []string{"--reason", "--detail", "--task"} {
		if rc, _, errOut := e.sub("stop", flag, "1"); rc != exitcode.Usage {
			t.Errorf("build stop %s: rc %d %q", flag, rc, errOut)
		}
	}
}

func TestLegacyVerbsAreUnknown(t *testing.T) {
	e := newCLI(t)
	for _, verb := range []string{"sent", "review-sent", "advance", "archive"} {
		if rc, _, errOut := e.run("build", verb, "--root", e.root); rc != exitcode.Usage || !strings.Contains(errOut, "usage: tandem build") {
			t.Errorf("build %s: rc %d %q", verb, rc, errOut)
		}
	}
}

func TestCommandsWithNoRunSayNoRun(t *testing.T) {
	t.Setenv("TANDEM_BUILD_ENGINE", "")
	e := newCLI(t)
	for _, verb := range []string{"accept", "stop", "status", "tick", "wait", "recover", "review-record", "reconcile", "usage", "budget"} {
		rc, _, errOut := e.sub(verb)
		if rc == exitcode.OK || !strings.Contains(errOut, "no run in "+paths.Relay(e.root)) {
			t.Errorf("build %s with no run: rc %d %q", verb, rc, errOut)
		}
	}
}

func TestRemovedCommandsAreUnknown(t *testing.T) {
	rc, _, errOut := runCapture(t, "check")
	if rc != exitcode.Usage {
		t.Errorf("tandem check: rc %d %q", rc, errOut)
	}
	_, _, usage := runCapture(t, "build", "--help")
	_, after, found := strings.Cut(usage, "<")
	verbs, _, closed := strings.Cut(after, ">")
	if !found || !closed {
		t.Fatalf("build --help has no verb list: %q", usage)
	}
	listed := strings.Split(verbs, "|")
	for _, verb := range []string{"sent", "advance", "roles", "archive"} {
		if slices.Contains(listed, verb) {
			t.Errorf("build --help still names %s: %q", verb, usage)
		}
	}
	if rc, _, errOut := runCapture(t, "build", "archive"); rc != exitcode.Usage {
		t.Errorf("tandem build archive: rc %d %q", rc, errOut)
	}
}

func TestTriageIsGone(t *testing.T) {
	if rc, _, errOut := runCapture(t, "triage", "report"); rc != exitcode.Usage {
		t.Errorf("tandem triage: rc %d %q", rc, errOut)
	}
	e := newCLI(t)
	if rc, _, errOut := e.start("--judge"); rc != exitcode.Usage {
		t.Errorf("build start --judge: rc %d %q", rc, errOut)
	}
}

func TestImportLegacyIsGone(t *testing.T) {
	if rc, _, errOut := runCapture(t, "state", "import-legacy", "--active", t.TempDir(), "--quiescent"); rc != exitcode.Usage || !strings.Contains(errOut, "unknown subcommand") {
		t.Errorf("tandem state import-legacy: rc %d %q", rc, errOut)
	}
}
