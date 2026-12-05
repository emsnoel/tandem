package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/emsnoel/tandem/internal/agent"
	"github.com/emsnoel/tandem/internal/config"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/herdr"
	"github.com/emsnoel/tandem/internal/state"
)

// plannerPlaces are what a Codex planner's sandbox must reach beyond its
// checkout for tandem's commands to work from its shell.
type plannerPlaces struct {
	// Socket is Herdr's socket, which every tandem command talks to.
	Socket string
	// StateHome holds every checkout's durable run state.
	StateHome string
	// GitDir is the checkout's common .git directory, which Codex's
	// :workspace keeps read-only. tandem-pair writes info/exclude there, and
	// the planner commits. Empty outside a git checkout.
	GitDir string
}

// plannerSpec applies the launcher defaults and grants Codex access to Herdr.
func plannerSpec(r config.Resolved, cwd string, p plannerPlaces) (agent.Spec, error) {
	s := r.Spec(cwd)
	switch s.Kind {
	case "codex":
		if s.Autonomy == "" {
			s.Autonomy = agent.Ask
		}
		s.HerdrSocket = p.Socket
		for _, d := range []string{p.StateHome, p.GitDir} {
			if d != "" {
				s.Sandbox.WritableDirs = append(s.Sandbox.WritableDirs, d)
			}
		}
	case "agy":
		switch s.Autonomy {
		case "":
			s.Autonomy = agent.Ask
		case agent.Readonly, agent.Auto:
			return agent.Spec{}, fmt.Errorf("agy planner autonomy %q blocks Herdr's socket in the sandbox; use ask or full", s.Autonomy)
		}
	}
	return s, nil
}

// cmdPlanner starts an agent in this pane using user config and the planner
// environment. Arguments after the optional kind are passed on to the agent.
func cmdPlanner(invokedAs string, args []string) int {
	prefix := "tandem " + invokedAs
	allowedKinds := strings.Join(agent.PlannerKinds, ", ")
	unknownKind := func(kind string) int {
		fmt.Fprintf(os.Stderr, "%s: unknown planner kind %q (allowed: %s)\n", prefix, kind, allowedKinds)
		return exitcode.Usage
	}
	var flags config.Overrides
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		flags.Kind, args = args[0], args[1:]
		if !agent.CanPlan(flags.Kind) {
			return unknownKind(flags.Kind)
		}
	}
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		if invokedAs == "codex" {
			fmt.Fprintln(os.Stderr, "usage: tandem codex [CODEX ARGS...]\n\nStart Codex in this Herdr pane as a tandem planner, with Herdr's socket in its sandbox.")
		} else {
			fmt.Fprintf(os.Stderr, "usage: tandem planner [KIND] [AGENT ARGS...]\n\nStart an agent (%s) in this pane as the tandem planner.\n", allowedKinds)
		}
		return exitcode.OK
	}
	user, err := config.LoadUser(config.UserConfigPath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
		return exitcode.Usage
	}
	r := config.ResolveRole(agent.RolePlanner, &config.Repo{}, user, os.Getenv, flags)
	kind := r.Kind.Value
	if !agent.CanPlan(kind) {
		return unknownKind(kind)
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
		return exitcode.Internal
	}

	var places plannerPlaces
	displayKind := kind
	if kind == "codex" {
		displayKind = "Codex"
		sock, err := herdr.SocketPath()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: Herdr's socket is unknown (%v). Start Herdr, then run tandem codex from a Herdr pane.\n", prefix, err)
			return herdr.ExitCodeFor(err)
		}
		home, err := state.Home(os.Getenv("TANDEM_STATE_HOME"))
		if err == nil {
			// Codex cannot grant a directory that does not exist yet.
			err = os.MkdirAll(home, 0o700)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: the state home: %v\n", prefix, err)
			return exitcode.Internal
		}
		gitDir, _ := state.GitCommonDir(cwd) // none outside a checkout
		places = plannerPlaces{Socket: filepath.Clean(sock), StateHome: home, GitDir: gitDir}
	}
	spec, err := plannerSpec(r, cwd, places)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
		return exitcode.Usage
	}
	if os.Getenv("HERDR_PANE_ID") == "" {
		fmt.Fprintf(os.Stderr, "%s: warning: this shell is not in a Herdr pane, so tandem-pair will not find this %s as the planner\n", prefix, displayKind)
	}

	a, err := agent.Get(kind)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
		return exitcode.Internal
	}
	l, err := a.Resolve(spec)
	if err != nil {
		return refuseRemedy(prefix, err)
	}
	for _, w := range l.Warnings {
		fmt.Fprintf(os.Stderr, "%s: %s=%s -> %s (%s)\n", prefix, w.Axis, w.Requested, w.Substituted, w.DirectionS)
	}
	bin := r.Path
	if bin == "" {
		if bin, err = exec.LookPath(kind); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %s is not on PATH\n", prefix, kind)
			return exitcode.Usage
		}
	}
	argv := append(append([]string{kind}, l.Args...), args...)
	err = syscall.Exec(bin, argv, os.Environ())
	// Only reached if the exec itself failed.
	fmt.Fprintf(os.Stderr, "%s: could not run %s: %v\n", prefix, bin, err)
	return exitcode.Internal
}
