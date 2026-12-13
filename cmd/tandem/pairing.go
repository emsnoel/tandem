package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/emsnoel/tandem/internal/agent"
	"github.com/emsnoel/tandem/internal/config"
	"github.com/emsnoel/tandem/internal/doctor"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/vcs"
)

// Only portable preferences belong here. Never replay permissions, arguments,
// executable paths or checkout-specific approvals from another project.
type pairChoice struct {
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}
type pairing struct {
	Planner  pairChoice `json:"planner"`
	Builder  pairChoice `json:"builder"`
	Reviewer pairChoice `json:"reviewer"`
}

func choice(r config.Resolved, running string) pairChoice {
	if running != "" && running != r.Kind.Value {
		return pairChoice{Kind: running}
	}
	return pairChoice{r.Kind.Value, r.Model.Value, r.Effort.Value}
}

// Return separate arguments so a planner can change one role without
// evaluating shell text or rereading a choice another checkout may replace.
func (p *pairing) reuseArgs() []string {
	if p == nil {
		return nil
	}
	var args []string
	add := func(flag string, c pairChoice) {
		args = append(args, flag, c.Kind)
		if c.Model != "" {
			args = append(args, flag+"-model", c.Model)
		}
		if c.Effort != "" {
			args = append(args, flag+"-effort", c.Effort)
		}
	}
	add("--builder", p.Builder)
	add("--reviewer", p.Reviewer)
	return args
}

func (p pairing) valid() bool {
	return agent.CanPlan(p.Planner.Kind) && p.Builder.Kind != "" && p.Reviewer.Kind != "" &&
		agent.FirstUnsupported(p.Builder.Kind, p.Reviewer.Kind) == ""
}

func lastPair(path string) (*pairing, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p pairing
	if json.Unmarshal(data, &p) != nil || !p.valid() {
		return nil, fmt.Errorf("invalid or unsupported pairing in %s", path)
	}
	return &p, nil
}

func savePair(path string, p pairing) error {
	if !p.valid() {
		return errors.New("cannot remember an incomplete or unsupported pairing")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// Several checkouts can finish pairing at once.
	tmp, err := os.CreateTemp(dir, ".pairing-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(p)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

func cmdPairing(args []string) int {
	fs := flag.NewFlagSet("config pairing", flag.ContinueOnError)
	root := fs.String("root", "", "project root (defaults to the checkout)")
	remember := fs.Bool("remember", false, "record a ready pair (used by tandem-pair)")
	builder := fs.String("running-builder", "", "actual builder kind")
	reviewer := fs.String("running-reviewer", "", "actual reviewer kind")
	var flags doctor.RoleFlags
	fs.StringVar(&flags.Planner.Kind, "planner", "", "planner kind")
	bindPairFlags(fs, &flags)
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return exitcode.Usage
	}
	if *remember && (*builder == "" || *reviewer == "" || flags.Planner.Kind == "") {
		return exitcode.Usage
	}
	if *root == "" {
		*root = "."
		if top, err := vcs.Toplevel("."); err == nil {
			*root = top
		}
	}
	if flags.Planner.Kind == "" {
		flags.Planner.Kind = doctor.CallingPlannerKind(doctor.RealProbe{}, os.Getenv)
	}
	report := func(err error) int { fmt.Fprintln(os.Stderr, "tandem config pairing:", err); return exitcode.Internal }
	roles, err := doctor.ResolveRoles(*root, flags, os.Getenv)
	if err != nil {
		return report(err)
	}
	p := pairing{Planner: choice(roles.Planner, ""), Builder: choice(roles.Builder, *builder)}
	if r := roles.Reviewer.Resolved; r != nil {
		p.Reviewer = choice(*r, *reviewer)
	}
	home, err := state.Home(os.Getenv("TANDEM_STATE_HOME"))
	if err != nil {
		return report(err)
	}
	path := filepath.Join(home, "last-pairing.json")
	if *remember {
		if err := savePair(path, p); err != nil {
			return report(err)
		}
		return exitcode.OK
	}
	last, err := lastPair(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tandem config pairing: ignoring saved choice:", err)
	}
	user, err := config.LoadUser(config.UserConfigPath())
	if err != nil {
		return report(err)
	}
	installed := map[string]bool{}
	for _, kind := range agent.Kinds() {
		bin := user.Adapters[kind].Path
		if bin == "" {
			bin = kind
		}
		_, err := (doctor.RealProbe{}).LookPath(bin)
		installed[kind] = err == nil
	}
	return printJSON(map[string]any{"current_planner": flags.Planner.Kind, "settings": p, "last": last, "reuse_args": last.reuseArgs(), "installed": installed})
}
