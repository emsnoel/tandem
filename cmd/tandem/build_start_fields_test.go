package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/paths"
	"github.com/emsnoel/tandem/internal/runner"
)

// startFields splits build start's --fields output and checks there is one
// field for each of startFieldKeys.
func startFields(t *testing.T, out string) []string {
	t.Helper()
	n := len(startFieldKeys)
	f := strings.Split(out, "\x00")
	if len(f) != n+1 || f[n] != "" {
		t.Fatalf("want %d NUL-terminated fields, got %q", n, f)
	}
	return f[:n]
}

func TestBuildStartFieldsDurableDryRun(t *testing.T) {
	e := newCLI(t)
	t.Setenv("TANDEM_BUILD_ENGINE", "durable")
	rc, out, errOut := e.run("build", "start", "--plan", e.plan, "--root", e.root, "--builder-kind", "codex",
		"--reviewer", "reviewer", "--reviewer-kind", "claude", "--state-home", e.home, "--dry-run", "--fields")
	if rc != exitcode.OK {
		t.Fatalf("rc %d: %s", rc, errOut)
	}
	if f := startFields(t, out); f[0] != "durable" || f[1] != "" || f[2] != "true" {
		t.Errorf("fields %q", f)
	}
}

// A refusal keeps its exit code and still prints its fields.
func TestBuildStartFieldsOnRefusal(t *testing.T) {
	e := newCLI(t)
	t.Setenv("TANDEM_BUILD_ENGINE", "")
	os.Remove(filepath.Join(paths.Relay(e.root), "reviewer.json"))
	rc, out, _ := e.run("build", "start", "--plan", e.plan, "--root", e.root, "--builder-kind", "codex", "--state-home", e.home, "--fields")
	if rc != exitcode.ManualGate {
		t.Fatalf("rc %d, want 23", rc)
	}
	if f := startFields(t, out); strings.Join(f, "") != "" {
		t.Errorf("a refusal that wrote nothing gives empty fields, got %q", f)
	}
}

// Review focus 3: when the start answers about a run, run_id carries it. A
// --resume-only start of an active run answers with that run's tick.
func TestBuildStartFieldsCarryTheRun(t *testing.T) {
	e := newCLI(t)
	t.Setenv("TANDEM_BUILD_ENGINE", "durable")
	rc, got, errOut := e.start()
	if rc != exitcode.OK {
		t.Fatalf("start: rc %d %s", rc, errOut)
	}
	_, out, _ := e.run("build", "start", "--plan", e.plan, "--root", e.root, "--builder-kind", "codex",
		"--state-home", e.home, "--resume-only", "--fields")
	if f := startFields(t, out); f[1] != got["run_id"] {
		t.Errorf("run_id %q, want %q", f[1], got["run_id"])
	}
}

func TestBuildStartWithoutFieldsUnchanged(t *testing.T) {
	e := newCLI(t)
	t.Setenv("TANDEM_BUILD_ENGINE", "")
	rc, out, _ := e.run("build", "start", "--plan", e.plan, "--root", e.root, "--builder-kind", "codex",
		"--reviewer", "reviewer", "--reviewer-kind", "claude", "--state-home", e.home, "--dry-run")
	if rc != exitcode.OK || !strings.Contains(out, `"engine":"durable"`) {
		t.Errorf("rc %d, out %q", rc, out)
	}
}

func TestBuildStartFieldsResumeCarriedCounts(t *testing.T) {
	e := newCLI(t)
	t.Setenv("TANDEM_BUILD_ENGINE", "durable")
	// Use settledTransport so delivered prompts complete without hanging archive-stopped.
	durableTransport = func(transportSpec) (runner.Transport, error) { return settledTransport{}, nil }
	if err := os.WriteFile(filepath.Join(e.root, ".git", "info", "exclude"), []byte("/resume.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	planText := cliPlan + "\n### Task 3: Third\n\nthird\n"
	plan := filepath.Join(e.root, "resume.md")
	if err := os.WriteFile(plan, []byte(planText), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, started, errOut := e.start("--plan", plan)
	if rc != exitcode.OK {
		t.Fatalf("start: rc %d %s", rc, errOut)
	}
	runA := started["run_id"].(string)
	report := e.file("report.md", "done\n")
	for _, n := range []string{"1", "2"} {
		if rc, _, errOut := e.sub("tick"); rc != exitcode.OK {
			t.Fatalf("tick task %s: rc %d %s", n, rc, errOut)
		}
		a := e.attempt("task-" + n)
		for _, args := range [][]string{
			{"build", "event", "new", "--root", e.root, "--kind", "builder_started", "--task", n, "--attempt", a.attempt, "--job", a.job, "--effect", a.effect, "--nonce", a.nonce},
			{"build", "event", "new", "--root", e.root, "--kind", "builder_submitted", "--task", n, "--attempt", a.attempt, "--job", a.job, "--effect", a.effect, "--nonce", a.nonce, "--payload", report},
		} {
			if rc, _, errOut := e.run(args...); rc != exitcode.OK {
				t.Fatalf("event %v: rc %d %s", args, rc, errOut)
			}
		}
		if rc, _, errOut := e.sub("tick"); rc != exitcode.OK {
			t.Fatalf("check task %s: rc %d %s", n, rc, errOut)
		}
		if rc, _, errOut := e.sub("accept", "--task", n, "--waive", "review", "--because", "ok"); rc != exitcode.OK {
			t.Fatalf("accept task %s: rc %d %s", n, rc, errOut)
		}
		if rc, _, errOut := e.sub("tick"); rc != exitcode.OK {
			t.Fatalf("advance task %s: rc %d %s", n, rc, errOut)
		}
	}
	a3 := e.attempt("task-3")
	if rc, _, errOut := e.run("build", "event", "new", "--root", e.root, "--kind", "builder_started", "--task", "3", "--attempt", a3.attempt, "--job", a3.job, "--effect", a3.effect, "--nonce", a3.nonce); rc != exitcode.OK {
		t.Fatalf("start task 3: rc %d %s", rc, errOut)
	}
	for _, step := range [][]string{{"stop"}, {"tick"}, {"archive-stopped", "--plan", plan}} {
		if rc, out, errOut := e.sub(step[0], step[1:]...); rc != exitcode.OK {
			t.Fatalf("%v: rc %d %s %s", step, rc, out, errOut)
		}
	}
	if err := os.WriteFile(plan, []byte(strings.Replace(planText, "second", "second edited", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, out, errOut := e.run("build", "start", "--plan", plan, "--root", e.root, "--builder-kind", "codex",
		"--check", "true", "--state-home", e.home, "--resume-from", "latest", "--fields")
	if rc != exitcode.OK {
		t.Fatalf("resume start: rc %d %s", rc, errOut)
	}
	f := startFields(t, out)
	if f[0] != "durable" || f[1] == "" || f[1] == runA || f[4] != runA || f[5] != "1" || f[6] != "2" {
		t.Errorf("fields %q, want resumed_from=%s carried=1 accepted_before=2", f, runA)
	}
}
