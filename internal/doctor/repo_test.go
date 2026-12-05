package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/agent"
	"github.com/emsnoel/tandem/internal/config"
)

// isolate points every config doctor reads at empty temp dirs, and returns a
// repo root holding manifest as its .tandem.json ("" writes none).
func isolate(t *testing.T, manifest string) string {
	t.Helper()
	for _, k := range []string{"HOME", "CODEX_HOME", "COPILOT_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	t.Setenv("HERDR_TANDEM_CONFIG", filepath.Join(t.TempDir(), "tandem.json"))
	for _, k := range []string{"HERDR_BUILDER_KIND", "HERDR_REVIEWER_KIND", "HERDR_SKIP_HOOK_CHECK"} {
		t.Setenv(k, "")
	}
	root := t.TempDir()
	if manifest != "" {
		if err := os.WriteFile(filepath.Join(root, ".tandem.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// acceptClaude marks root as trusted in claude's own config, so claude's gate
// passes.
func acceptClaude(t *testing.T, root string) {
	t.Helper()
	key, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"projects":{"` + key + `":{"hasTrustDialogAccepted":true}}}`
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".claude.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func repoResults(t *testing.T, root string, flags RoleFlags) []Result {
	t.Helper()
	roles, err := ResolveRoles(root, flags, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	return Repo(root, root, roles, os.Getenv)
}

const codexRepo = `{"builder": {"kind": "codex"}, "reviewer": {"kind": "claude"}}`

func TestUnapprovedRepoKindFails(t *testing.T) {
	root := isolate(t, codexRepo)
	r := find(t, repoResults(t, root, RoleFlags{}), "approval:builder")
	if r.Status != Fail || r.Fix != "tandem-pair --approve-kind codex" || r.Group != "repo" {
		t.Fatalf("got %+v", r)
	}
}

func TestApprovedRepoKindPasses(t *testing.T) {
	root := isolate(t, codexRepo)
	if err := config.ApproveKind(os.Getenv("HERDR_TANDEM_CONFIG"), root, "codex"); err != nil {
		t.Fatal(err)
	}
	if r := find(t, repoResults(t, root, RoleFlags{}), "approval:builder"); r.Status != OK {
		t.Fatalf("got %+v", r)
	}
}

func TestUserChosenKindNeedsNoApproval(t *testing.T) {
	root := isolate(t, codexRepo)
	flags := RoleFlags{Builder: config.Overrides{Kind: "codex"}}
	if r := find(t, repoResults(t, root, flags), "approval:builder"); r.Status != OK {
		t.Fatalf("got %+v", r)
	}
}

func TestNoReviewerFails(t *testing.T) {
	root := isolate(t, `{"builder": {"kind": "codex"}}`)
	r := find(t, repoResults(t, root, RoleFlags{}), "reviewer")
	if r.Status != Fail || r.Fix != config.NoReviewerRemedy {
		t.Fatalf("got %+v", r)
	}
	if r.Detail != "no reviewer declared" {
		t.Fatalf("detail %q should state the problem and leave the remedy to Fix", r.Detail)
	}
}

func TestInvalidReviewerFails(t *testing.T) {
	root := isolate(t, `{"builder": {"kind": "codex"}, "reviewer": {"model": "x"}}`)
	r := find(t, repoResults(t, root, RoleFlags{}), "reviewer")
	if r.Status != Fail || !strings.Contains(r.Detail, "sets no kind") {
		t.Fatalf("got %+v", r)
	}
}

func TestResolvedReviewerPasses(t *testing.T) {
	root := isolate(t, codexRepo)
	r := find(t, repoResults(t, root, RoleFlags{}), "reviewer")
	if r.Status != OK || !strings.Contains(r.Detail, "claude") {
		t.Fatalf("got %+v", r)
	}
}

// claude's trust dialog stalls an unattended builder, but the planner is a
// person at the keyboard.
func TestManualGateFailsForBuilderWarnsForPlanner(t *testing.T) {
	root := isolate(t, `{"builder": {"kind": "claude"}, "reviewer": {"kind": "codex"}}`)
	rs := repoResults(t, root, RoleFlags{Builder: config.Overrides{Kind: "claude"}})
	if r := find(t, rs, "trust:claude:project-trust"); r.Status != Fail || r.Fix == "" ||
		!strings.Contains(r.Detail, "planner, builder") {
		t.Errorf("builder: got %+v", r)
	}
	planner := isolate(t, `{"builder": {"kind": "codex"}, "reviewer": {"kind": "codex"}}`)
	if r := find(t, repoResults(t, planner, RoleFlags{}), "trust:claude:project-trust"); r.Status != Warn {
		t.Errorf("planner only: got %+v", r)
	}
	acceptClaude(t, root)
	rs = repoResults(t, root, RoleFlags{Builder: config.Overrides{Kind: "claude"}})
	if r := find(t, rs, "trust:claude:project-trust"); r.Status != OK {
		t.Errorf("accepted builder: got %+v", r)
	}
}

// copilot's gate may write copilot's config when authorised, and codex's may
// write codex's. Doctor runs both dry, so nothing appears on disk.
func TestDryRunWritesNothing(t *testing.T) {
	root := isolate(t, codexRepo)
	codexHome := os.Getenv("CODEX_HOME")
	repoResults(t, root, RoleFlags{Builder: config.Overrides{Kind: "copilot"}, Reviewer: config.Overrides{Kind: "codex"}})
	for home, want := range map[string]int{os.Getenv("COPILOT_HOME"): 0, codexHome: 0} {
		entries, err := os.ReadDir(home)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != want {
			t.Errorf("doctor wrote into %s: %v", home, entries)
		}
	}
}

// codex has no max effort, so asking for it is refused at launch (exit 20).
func TestLaunchSettingRefusalFails(t *testing.T) {
	root := isolate(t, codexRepo)
	flags := RoleFlags{Builder: config.Overrides{Kind: "codex", Effort: "max"}}
	r := find(t, repoResults(t, root, flags), "launch:builder")
	if r.Status != Fail || r.Fix == "" {
		t.Fatalf("got %+v", r)
	}
}

func TestLaunchSettingsPass(t *testing.T) {
	root := isolate(t, codexRepo)
	if r := find(t, repoResults(t, root, RoleFlags{}), "launch:reviewer"); r.Status != OK {
		t.Fatalf("got %+v", r)
	}
}

func TestRepoReportsFullAutonomy(t *testing.T) {
	const codexPair = `{"builder":{"kind":"codex"},"reviewer":{"kind":"codex"}}`
	for _, tt := range []struct {
		name, manifest, user, want string
		flags                      RoleFlags
		running                    map[agent.Role]string
	}{
		{
			name:     "builder and reviewer without sandbox",
			manifest: codexPair,
			user:     `{"defaults":{"autonomy":"full"}}`,
			want: "builder runs with autonomy full: no approval prompts, no sandbox (from your config); " +
				"reviewer runs with autonomy full: no approval prompts, no sandbox (from your config)",
		},
		{
			name:     "neither role at full",
			manifest: codexPair,
		},
		{
			name:     "planner only at full",
			manifest: codexPair,
			flags: RoleFlags{
				Planner: config.Overrides{Autonomy: "full"},
				Builder: config.Overrides{Autonomy: "auto"},
			},
		},
		{
			name:     "already running builder",
			manifest: codexPair,
			flags:    RoleFlags{Builder: config.Overrides{Autonomy: "full"}},
			running:  map[agent.Role]string{agent.RoleBuilder: "pane-1"},
		},
		{
			name:     "agy builder with sandbox",
			manifest: `{"builder":{"kind":"agy"},"reviewer":{"kind":"codex","autonomy":"auto"}}`,
			user:     `{"defaults":{"autonomy":"full"},"adapters":{"agy":{"args":["--sandbox"]}}}`,
			want:     "builder runs with autonomy full: no approval prompts, sandboxed by your adapter args (from your config)",
		},
		{
			name:     "refused builder launch",
			manifest: codexPair,
			flags:    RoleFlags{Builder: config.Overrides{Autonomy: "full", Effort: "max"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := isolate(t, tt.manifest)
			for _, key := range []string{"HERDR_BUILDER_AUTONOMY", "HERDR_PLANNER_AUTONOMY", "HERDR_REVIEWER_AUTONOMY"} {
				t.Setenv(key, "")
			}
			if tt.user != "" {
				userConfig(t, tt.user)
			}
			roles, err := ResolveRoles(root, tt.flags, os.Getenv)
			if err != nil {
				t.Fatal(err)
			}
			roles.Running = tt.running
			var results []Result
			for _, r := range Repo(root, root, roles, os.Getenv) {
				if r.Name == "autonomy" {
					results = append(results, r)
				}
			}
			if tt.want == "" {
				if len(results) != 0 {
					t.Fatalf("unexpected autonomy results: %+v", results)
				}
				return
			}
			if len(results) != 1 || results[0].Status != OK || results[0].Detail != tt.want {
				t.Fatalf("got %+v, want one OK autonomy result with detail %q", results, tt.want)
			}
		})
	}
}

// Review focus 3: a broken manifest is an error the command turns into a fail.
func TestMalformedManifestIsAnError(t *testing.T) {
	root := isolate(t, `{"builder": `)
	if _, err := ResolveRoles(root, RoleFlags{}, os.Getenv); err == nil {
		t.Fatal("want an error for invalid JSON")
	}
}

func TestUsesListsEveryRoleOnce(t *testing.T) {
	root := isolate(t, `{"builder": {"kind": "codex"}, "reviewer": {"kind": "codex"}}`)
	roles, err := ResolveRoles(root, RoleFlags{}, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	u := roles.Uses()
	if len(u) != 2 || len(u["codex"]) != 2 || len(u["claude"]) != 1 {
		t.Fatalf("got %v", u)
	}
	if roles.Manifest != filepath.Join(root, ".tandem.json") {
		t.Fatalf("manifest %q", roles.Manifest)
	}
}

// Review focus 5 for the repo: one kind in two roles runs its gates once.
func TestGatesRunOncePerKind(t *testing.T) {
	root := isolate(t, `{"builder": {"kind": "codex"}, "reviewer": {"kind": "codex"}}`)
	n := 0
	for _, r := range repoResults(t, root, RoleFlags{}) {
		if r.Name == "trust:codex:project-trust" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("got %d codex project-trust results, want 1", n)
	}
}

// tandem-pair launches past any gate refusal when HERDR_SKIP_HOOK_CHECK=1, so
// doctor reports the same finding as a warning that names the override.
func TestSkipHookCheckDowngradesGateFailures(t *testing.T) {
	root := isolate(t, codexRepo)
	flags := RoleFlags{Builder: config.Overrides{Kind: "claude"}}
	if r := find(t, repoResults(t, root, flags), "trust:claude:project-trust"); r.Status != Fail {
		t.Fatalf("without the override: got %+v", r)
	}
	t.Setenv("HERDR_SKIP_HOOK_CHECK", "1")
	r := find(t, repoResults(t, root, flags), "trust:claude:project-trust")
	if r.Status != Warn || !strings.Contains(r.Detail, "HERDR_SKIP_HOOK_CHECK=1") {
		t.Fatalf("with the override: got %+v", r)
	}
}

// A gate that could not read its tool's config does not stop prelaunch, so it
// does not stop doctor either.
func TestFailedGateIsAWarning(t *testing.T) {
	root := isolate(t, codexRepo)
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".claude.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	flags := RoleFlags{Builder: config.Overrides{Kind: "claude"}}
	if r := find(t, repoResults(t, root, flags), "trust:claude:project-trust"); r.Status != Warn {
		t.Fatalf("got %+v", r)
	}
}

// A config that cannot be read is named in the error, so the fix line can
// point at it.
func TestUnreadableConfigNamesTheFile(t *testing.T) {
	root := isolate(t, codexRepo)
	userCfg := os.Getenv("HERDR_TANDEM_CONFIG")
	if err := os.WriteFile(userCfg, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveRoles(root, RoleFlags{}, os.Getenv)
	if err == nil || !strings.Contains(err.Error(), userCfg) {
		t.Fatalf("got %v, want an error naming %s", err, userCfg)
	}
	root = isolate(t, `{"builder": `)
	_, err = ResolveRoles(root, RoleFlags{}, os.Getenv)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(root, ".tandem.json")) {
		t.Fatalf("got %v, want an error naming the manifest", err)
	}
}
