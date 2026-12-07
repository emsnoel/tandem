package main

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/exitcode"
)

func TestConfigProjectJSONKeyOrder(t *testing.T) {
	dir := t.TempDir()
	out := captureStdout(t, func() int { return cmdConfig([]string{"project", "--root", dir}) })
	var keys []string
	for _, m := range regexp.MustCompile(`"([a-z_]+)"\s*:`).FindAllStringSubmatch(out, -1) {
		keys = append(keys, m[1])
	}
	want := []string{"root", "plans_dir", "check_command", "conventions_file", "builder_kind", "prompt_extra",
		"check_paths", "task_input_budget", "context_limit", "review_delivery",
		"acceptance_policy", "collaboration", "feature_review", "source"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("keys %q\nwant %q", keys, want)
	}
}

func TestConfigFeatureReview(t *testing.T) {
	dir := t.TempDir()
	readSetting := func() string {
		return captureStdout(t, func() int { return cmdConfig([]string{"feature-review", "--root", dir}) })
	}
	if got := readSetting(); got != "1\n" {
		t.Errorf("default feature-review = %q, want %q", got, "1\n")
	}
	if err := os.WriteFile(filepath.Join(dir, ".tandem.json"), []byte(`{"feature_review":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readSetting(); got != "0\n" {
		t.Errorf("disabled feature-review = %q, want %q", got, "0\n")
	}
	out := captureStdout(t, func() int { return cmdConfig([]string{"project", "--root", dir}) })
	if !strings.Contains(out, `"feature_review": false`) {
		t.Errorf("project JSON missing disabled feature_review: %s", out)
	}
}

func TestConfigFeatureReviewRejectsNonBoolean(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".tandem.json"), []byte(`{"feature_review":"false"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out string
	var rc int
	stderr := captureStderr(t, func() {
		out, rc = captureStdoutRC(t, func() int {
			return cmdConfig([]string{"feature-review", "--root", dir})
		})
	})
	if rc == exitcode.OK || out != "" {
		t.Errorf("exit %d, stdout %q, want a failure and empty stdout", rc, out)
	}
	if want := `feature_review in .tandem.json must be true or false, not "false"`; !strings.Contains(stderr, want) {
		t.Errorf("stderr %q lacks %q", stderr, want)
	}
}

func TestConfigFeatureReviewRejectsFields(t *testing.T) {
	dir := t.TempDir()
	var out string
	var rc int
	stderr := captureStderr(t, func() {
		out, rc = captureStdoutRC(t, func() int {
			return cmdConfig([]string{"feature-review", "--root", dir, "--fields"})
		})
	})
	if rc != exitcode.Usage || out != "" {
		t.Errorf("--fields returned exit %d and stdout %q, want exit %d and empty stdout", rc, out, exitcode.Usage)
	}
	if strings.Contains(stderr, "[--fields]") {
		t.Errorf("usage advertises --fields: %s", stderr)
	}
}

func TestConfigProjectFields(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"check_command":"true","prompt_extra":"line one\nline two\n","check_paths":["src dir"]}`
	if err := os.WriteFile(filepath.Join(dir, ".tandem.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() int { return cmdConfig([]string{"project", "--root", dir, "--fields"}) })
	got := strings.Split(out, "\x00")
	// The trailing newline goes, as $(...) dropped it on main; the inner one stays.
	want := []string{dir, "", "true", "", "codex", "line one\nline two", "3000000", "0", "", "", "",
		"manifest", "", "src dir", ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fields %q\nwant   %q", got, want)
	}
}

func TestConfigProjectRootEchoed(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	out := captureStdout(t, func() int { return cmdConfig([]string{"project", "--root", ".", "--fields"}) })
	if root := strings.SplitN(out, "\x00", 2)[0]; root != "." {
		t.Errorf("root %q, want it echoed as given", root)
	}
}

// json.MarshalIndent would print & < > as \u escapes; tandem-project never did.
func TestConfigProjectJSONKeepsHTMLCharacters(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".tandem.json"), []byte(`{"check_command":"make a && make b <x>"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() int { return cmdConfig([]string{"project", "--root", dir}) })
	if !strings.Contains(out, `"check_command": "make a && make b <x>"`) {
		t.Errorf("got %s", out)
	}
}

func TestConfigProjectReadsBuilderBlockKind(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"builder":{"kind":"claude","model":"claude-sonnet-5-5"}}`
	if err := os.WriteFile(filepath.Join(dir, ".tandem.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() int { return cmdConfig([]string{"project", "--root", dir}) })
	if !strings.Contains(out, `"builder_kind": "claude"`) {
		t.Errorf("JSON output missing builder_kind claude:\n%s", out)
	}
	fieldsOut := captureStdout(t, func() int { return cmdConfig([]string{"project", "--root", dir, "--fields"}) })
	parts := strings.Split(fieldsOut, "\x00")
	if len(parts) < 5 || parts[4] != "claude" {
		t.Errorf("fields[4] = %q, want claude (all: %q)", parts[4], parts)
	}
}
