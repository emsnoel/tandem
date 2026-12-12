package herdr

import (
	"errors"
	"slices"
	"strings"
)

// ErrNoPlanner and ErrManyPlanners are PickPlanner's two ways to find no
// planner: no agent of the kind runs, or several do and none is the caller.
var (
	ErrNoPlanner    = errors.New("no agent of the planner's kind is running")
	ErrManyPlanners = errors.New("several agents of the planner's kind are running")
)

// PickPlanner chooses the planner's pane, in bin/tandem-pair's order: the
// pane named on the command line, the calling pane when it runs an agent (of
// any kind, so the caller can refuse one that cannot plan), then the only
// agent of kinds. prefer, when set, narrows that last step
// to one kind. A named pane Herdr does not list comes back with only its id.
// With several candidates it returns ErrManyPlanners and the candidates in
// list order.
func PickPlanner(agents []Agent, flagPane, callerPane string, kinds []string, prefer string) (Agent, []Agent, error) {
	if flagPane != "" {
		for _, a := range agents {
			if a.PaneID == flagPane {
				return a, nil, nil
			}
		}
		return Agent{PaneID: flagPane}, nil, nil
	}
	var ofKind []Agent
	for _, a := range agents {
		if callerPane != "" && a.PaneID == callerPane {
			return a, nil, nil
		}
	}
	for _, a := range agents {
		if !slices.Contains(kinds, a.Kind) || isPairWorker(a) {
			continue
		}
		if prefer == "" || a.Kind == prefer {
			ofKind = append(ofKind, a)
		}
	}
	switch len(ofKind) {
	case 0:
		return Agent{}, nil, ErrNoPlanner
	case 1:
		return ofKind[0], nil, nil
	}
	return Agent{}, ofKind, ErrManyPlanners
}

// isPairWorker reports whether tandem named a as some pair's builder or
// reviewer: "builder", "reviewer", or either followed by "-" and a suffix
// (internal/pairname). Such a pane is never a planner by elimination.
func isPairWorker(a Agent) bool {
	if a.Name == nil {
		return false
	}
	for _, role := range []string{"builder", "reviewer"} {
		if *a.Name == role || strings.HasPrefix(*a.Name, role+"-") {
			return true
		}
	}
	return false
}

// Unnamed returns the unnamed agents beside the planner: in no excluded pane, and
// in tab (when either side has no tab, any tab matches).
func Unnamed(agents []Agent, exclude []string, tab string) []Agent {
	var out []Agent
	for _, a := range agents {
		if slices.Contains(exclude, a.PaneID) || (a.Name != nil && *a.Name != "") {
			continue
		}
		if tab != "" && a.TabID != "" && a.TabID != tab {
			continue
		}
		out = append(out, a)
	}
	return out
}

// Adoptable returns the one unnamed agent bin/tandem-pair may adopt as the
// builder: one of Unnamed, of kind when kind is set, and not labeled as a
// reviewer or a planner. It returns nil for none or several, so a config change
// never starts a second builder beside a running one.
func Adoptable(agents []Agent, exclude []string, tab, kind string) *Agent {
	var found *Agent
	for _, a := range Unnamed(agents, exclude, tab) {
		if kind != "" && a.Kind != kind {
			continue
		}
		// A herdr restart can drop the names and keep the labels. An unnamed
		// pane labeled as a reviewer or a planner is not a builder (#128).
		if r := labelRole(a.Label); r == "reviewer" || r == "planner" {
			continue
		}
		if found != nil {
			return nil
		}
		found = &a
	}
	return found
}

// labelRole is the role a tandem-pair pane label names: "planner", "builder"
// or "reviewer", or "" for any other label.
func labelRole(label string) string {
	for _, r := range []string{"planner", "builder", "reviewer"} {
		if label == r || strings.HasPrefix(label, r+" ") {
			return r
		}
	}
	return ""
}

// CountUnder counts the agents of kind working at root or below it, leaving
// out the panes in exclude. /repo-other is not below /repo.
func CountUnder(agents []Agent, kind, root string, exclude []string) int {
	n := 0
	for _, a := range agents {
		if a.Kind != kind || (a.CWD != root && !strings.HasPrefix(a.CWD, root+"/")) {
			continue
		}
		skip := false
		for _, p := range exclude {
			if p != "" && p == a.PaneID {
				skip = true
			}
		}
		if !skip {
			n++
		}
	}
	return n
}

// FindPane returns the agent in pane, as a pointer into agents, or nil.
func FindPane(agents []Agent, pane string) *Agent {
	for i := range agents {
		if agents[i].PaneID == pane {
			return &agents[i]
		}
	}
	return nil
}
