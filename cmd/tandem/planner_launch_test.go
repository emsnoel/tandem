package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/agent"
	"github.com/emsnoel/tandem/internal/config"
	"github.com/emsnoel/tandem/internal/exitcode"
)

// mapEnv is a getenv over m.
func mapEnv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// A Codex planner reaches Herdr, writes the state home and the git directory,
// and asks before anything else its sandbox denies.
func TestCodexPlannerSpec(t *testing.T) {
	r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, &config.User{}, mapEnv(nil), config.Overrides{Kind: "codex"})
	p := plannerPlaces{Socket: "/h/herdr.sock", StateHome: "/s/tandem/state", GitDir: "/repo/.git"}
	s, err := plannerSpec(r, "/repo", p)
	if err != nil {
		t.Fatal(err)
	}
	if s.Kind != "codex" || s.Role != agent.RolePlanner || s.Autonomy != agent.Ask || s.Cwd != "/repo" {
		t.Fatalf("got %+v", s)
	}
	if s.HerdrSocket != p.Socket || !reflect.DeepEqual(s.Sandbox.WritableDirs, []string{p.StateHome, p.GitDir}) {
		t.Fatalf("got socket %q, dirs %q", s.HerdrSocket, s.Sandbox.WritableDirs)
	}
	a, _ := agent.Get("codex")
	l, err := a.Resolve(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`permissions.tandem.network.unix_sockets={"/h/herdr.sock"="allow","/repo"="allow"}`,
		`permissions.tandem.filesystem={"/s/tandem/state"="write","/repo/.git"="write"}`,
		"on-request",
	} {
		if !slices.Contains(l.Args, want) {
			t.Errorf("missing %s in %q", want, l.Args)
		}
	}
	// A person sits at the planner, so it keeps Codex's update prompt.
	if slices.Contains(l.Args, "check_for_update_on_startup=false") {
		t.Errorf("a planner skipped the update check: %q", l.Args)
	}
}

// Outside a git checkout there is no git directory to grant, and an autonomy
// the person set is kept.
func TestCodexPlannerSpecKeepsTheUsersAutonomy(t *testing.T) {
	env := mapEnv(map[string]string{"HERDR_PLANNER_AUTONOMY": "auto"})
	r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, &config.User{}, env, config.Overrides{Kind: "codex"})
	s, err := plannerSpec(r, "/tmp/x", plannerPlaces{Socket: "/h.sock", StateHome: "/s"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Autonomy != agent.Auto || !reflect.DeepEqual(s.Sandbox.WritableDirs, []string{"/s"}) {
		t.Fatalf("got autonomy %q, dirs %q", s.Autonomy, s.Sandbox.WritableDirs)
	}
}

func TestPlannerSpecAgyDefaultsToAsk(t *testing.T) {
	r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, &config.User{}, mapEnv(nil), config.Overrides{Kind: "agy"})
	s, err := plannerSpec(r, "/repo", plannerPlaces{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Autonomy != agent.Ask {
		t.Errorf("autonomy = %q, want %q", s.Autonomy, agent.Ask)
	}
}

func TestPlannerSpecAgyRefusesAuto(t *testing.T) {
	for _, autonomy := range []string{"auto", "readonly"} {
		t.Run(autonomy, func(t *testing.T) {
			r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, &config.User{}, mapEnv(nil), config.Overrides{Kind: "agy", Autonomy: autonomy})
			_, err := plannerSpec(r, "/repo", plannerPlaces{})
			if err == nil {
				t.Fatal("expected a refusal")
			}
			for _, want := range []string{autonomy, "Herdr's socket", "ask or full"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
		})
	}
}

func TestPlannerSpecAgyFullSkipsPermissions(t *testing.T) {
	r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, &config.User{}, mapEnv(nil), config.Overrides{Kind: "agy", Autonomy: "full"})
	s, err := plannerSpec(r, "/repo", plannerPlaces{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.Get("agy")
	if err != nil {
		t.Fatal(err)
	}
	l, err := a.Resolve(s)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(l.Args, "--dangerously-skip-permissions") {
		t.Errorf("missing --dangerously-skip-permissions in %q", l.Args)
	}
}

func TestPlannerSpecClaudeLeavesAutonomyUnset(t *testing.T) {
	r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, &config.User{}, mapEnv(nil), config.Overrides{Kind: "claude"})
	s, err := plannerSpec(r, "/repo", plannerPlaces{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Autonomy != "" {
		t.Errorf("autonomy = %q, want unset", s.Autonomy)
	}
}

func TestPlannerSpecUsesDefaultsAutonomy(t *testing.T) {
	user := &config.User{Defaults: config.UserDefaults{Autonomy: "full"}}
	for _, kind := range []string{"codex", "agy"} {
		t.Run(kind, func(t *testing.T) {
			r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, user, mapEnv(nil), config.Overrides{Kind: kind})
			s, err := plannerSpec(r, "/repo", plannerPlaces{})
			if err != nil {
				t.Fatal(err)
			}
			if s.Autonomy != agent.Full {
				t.Errorf("autonomy = %q, want %q", s.Autonomy, agent.Full)
			}
		})
	}
}

func TestCmdPlannerUnknownKind(t *testing.T) {
	got := captureStderr(t, func() {
		if code := cmdPlanner("planner", []string{"gemini"}); code != exitcode.Usage {
			t.Errorf("exit = %d, want %d", code, exitcode.Usage)
		}
	})
	for _, want := range []string{"tandem planner:", "gemini", strings.Join(agent.PlannerKinds, ", ")} {
		if !strings.Contains(got, want) {
			t.Errorf("stderr %q does not contain %q", got, want)
		}
	}
}

func TestCmdPlannerHelp(t *testing.T) {
	const codexUsage = "usage: tandem codex [CODEX ARGS...]\n\nStart Codex in this Herdr pane as a tandem planner, with Herdr's socket in its sandbox.\n"
	plannerUsage := "usage: tandem planner [KIND] [AGENT ARGS...]\n\nStart an agent (" + strings.Join(agent.PlannerKinds, ", ") + ") in this pane as the tandem planner.\n"
	for _, tt := range []struct {
		name      string
		invokedAs string
		args      []string
		want      string
	}{
		{"codex alias", "codex", []string{"codex", "--help"}, codexUsage},
		{"explicit kind", "planner", []string{"codex", "--help"}, plannerUsage},
		{"implicit kind", "planner", []string{"--help"}, plannerUsage},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := captureStderr(t, func() {
				if code := cmdPlanner(tt.invokedAs, tt.args); code != exitcode.OK {
					t.Errorf("exit = %d, want %d", code, exitcode.OK)
				}
			})
			if got != tt.want {
				t.Errorf("stderr = %q, want %q", got, tt.want)
			}
		})
	}
}
