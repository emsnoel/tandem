package main

// Is the agent a run talks to still the one tandem-pair recorded? A herdr
// restart drops agent names and starts agents again without tandem's flags,
// such as --model (#128). A Codex whose resume failed leaves its pane at a
// shell, so no agent has its name (#132).

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/emsnoel/tandem/internal/config"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/herdr"
)

// driftOf says how the agent named name differs from its record: a code
// (gone, kind or model) and a sentence that says what to do, or "" when it
// matches. a is nil when no agent has the name. argv is the agent's command
// line, nil when unknown. An empty model is not checked.
func driftOf(name string, a *herdr.Agent, argv []string, kind, model string) (code, why string) {
	switch {
	case a == nil:
		return "gone", fmt.Sprintf("no agent is named %s. A herdr restart drops agent names, and an agent whose resume failed leaves its pane at a shell. Run tandem-pair to start it again.", name)
	case kind != "" && a.Kind != kind:
		return "kind", fmt.Sprintf("%s in pane %s runs %s, not the recorded %s. Close that pane and run tandem-pair.", name, a.PaneID, a.Kind, kind)
	case model == "" || argv == nil:
		return "", ""
	}
	got, ok := argModel(argv)
	switch {
	case !ok:
		return "model", fmt.Sprintf("%s in pane %s was started without --model %s, so it runs another model, such as its CLI's default. A herdr restart starts agents again without tandem's flags. Close that pane and run tandem-pair.", name, a.PaneID, model)
	case got != model:
		return "model", fmt.Sprintf("%s in pane %s runs --model %s, not the recorded %s. Close that pane and run tandem-pair.", name, a.PaneID, got, model)
	}
	return "", ""
}

// argModel is the value of the last --model in argv.
func argModel(argv []string) (model string, ok bool) {
	for i, a := range argv {
		switch {
		case a == "--model" && i+1 < len(argv):
			model, ok = argv[i+1], true
		case strings.HasPrefix(a, "--model="):
			model, ok = strings.TrimPrefix(a, "--model="), true
		}
	}
	return model, ok
}

// leaderArgv is the command line of the pane's foreground process group
// leader, the agent herdr started there. nil when herdr gave none.
func (p processInfo) leaderArgv() []string {
	if p.Foreground == nil {
		return nil
	}
	for _, proc := range p.Processes {
		if proc.Pid == *p.Foreground {
			return proc.Argv
		}
	}
	return nil
}

// recordedAgent is the kind and model to hold an agent to, from the pair's
// record for role. An adopted builder's model is what tandem asked for, not
// what it runs, and a reviewer's counts only when it was measured.
func recordedAgent(relay, role string) (kind, model string, err error) {
	switch role {
	case "builder":
		rec, err := config.LoadBuilder(relay)
		if err != nil {
			return "", "", err
		}
		if rec.Adopted {
			return rec.Kind, "", nil
		}
		return rec.Kind, rec.Model, nil
	case "reviewer":
		rec, err := config.LoadReviewer(relay)
		if err != nil {
			return "", "", err
		}
		if !rec.ModelMeasured {
			return rec.Kind, "", nil
		}
		return rec.Kind, rec.Model, nil
	}
	return "", "", fmt.Errorf("role %q is neither builder nor reviewer", role)
}

// liveDrift checks the agent named name against relay's record for role,
// through herdr. kind, when set, is the kind to hold it to in place of the
// record's: a run holds its agents to the kinds it was started with, and an
// unreadable record then only skips the model check. A herdr that cannot be
// reached is an error, not drift.
func liveDrift(name, relay, role, kind string) (code, why string, err error) {
	recKind, model, err := recordedAgent(relay, role)
	switch {
	case err != nil && kind == "":
		return "", "", err
	case err != nil:
		model = ""
	case kind == "":
		kind = recKind
	}
	agents, err := herdr.List()
	if err != nil {
		return "", "", err
	}
	a := herdr.Find(agents, name)
	var argv []string
	if a != nil && model != "" {
		if raw, err := herdr.Raw("pane", "process-info", "--pane", a.PaneID); err == nil {
			if info, err := decodeProcessInfo(raw); err == nil {
				argv = info.leaderArgv()
			}
		}
	}
	code, why = driftOf(name, a, argv, kind, model)
	return code, why, nil
}

// cmdAgentCheck answers "is NAME still the agent its record names?" for
// tandem-status. It prints nothing and exits OK when it is, and prints the
// code and what to do, tab-separated, and exits AgentDrifted when it is not.
func cmdAgentCheck(args []string) int {
	fs := flag.NewFlagSet("agent check", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	role := fs.String("role", "", "builder or reviewer: which record to check against")
	relay := fs.String("relay", "", "the relay mailbox holding the record")
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(os.Stderr, "usage: tandem agent check NAME --role builder|reviewer --relay DIR")
		return exitcode.Usage
	}
	name := args[0]
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || *relay == "" || (*role != "builder" && *role != "reviewer") {
		fmt.Fprintln(os.Stderr, "usage: tandem agent check NAME --role builder|reviewer --relay DIR")
		return exitcode.Usage
	}
	code, why, err := liveDrift(name, *relay, *role, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		if herdr.SocketUnreachable(err) {
			return exitcode.Unreachable
		}
		return exitcode.Internal
	}
	if code == "" {
		return exitcode.OK
	}
	fmt.Printf("%s\t%s\n", code, why)
	return exitcode.AgentDrifted
}
