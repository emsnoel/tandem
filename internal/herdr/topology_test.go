package herdr

import (
	"errors"
	"testing"
)

func ag(pane, kind, name, tab string) Agent {
	a := Agent{PaneID: pane, Kind: kind, CWD: "/" + pane, TabID: tab}
	if name != "-" {
		a.Name = &name
	}
	return a
}

var planners = []string{"claude", "copilot"}

func TestPickPlannerTakesACopilotCaller(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "", "t1"), ag("w1:p2", "copilot", "", "t1")}
	got, _, err := PickPlanner(agents, "", "w1:p2", planners, "")
	if err != nil || got.PaneID != "w1:p2" || got.Kind != "copilot" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// Any kind that can plan is a candidate, so one Claude and one Copilot are two.
func TestPickPlannerCountsEveryPlannerKind(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "", "t1"), ag("w1:p2", "codex", "", "t1"), ag("w1:p3", "copilot", "", "t1")}
	_, cands, err := PickPlanner(agents, "", "", planners, "")
	if !errors.Is(err, ErrManyPlanners) || len(cands) != 2 {
		t.Fatalf("got %+v, %v", cands, err)
	}
}

// A preferred kind breaks the tie, and only then: the calling pane still wins.
func TestPickPlannerPreferenceBreaksTies(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "", "t1"), ag("w1:p3", "copilot", "", "t1")}
	if got, _, err := PickPlanner(agents, "", "", planners, "copilot"); err != nil || got.PaneID != "w1:p3" {
		t.Fatalf("tie: got %+v, %v", got, err)
	}
	if got, _, err := PickPlanner(agents, "", "w1:p1", planners, "copilot"); err != nil || got.PaneID != "w1:p1" {
		t.Fatalf("caller: got %+v, %v", got, err)
	}
}

func TestPickPlannerPrefersFlag(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "", "t1"), ag("w1:p2", "claude", "x", "t2")}
	got, _, err := PickPlanner(agents, "w1:p2", "w1:p1", planners, "")
	if err != nil || got.PaneID != "w1:p2" || got.TabID != "t2" || got.CWD != "/w1:p2" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// Review focus 1: main carries on with empty fields for a pane Herdr does not list.
func TestPickPlannerFlagPaneNotListed(t *testing.T) {
	got, _, err := PickPlanner([]Agent{ag("w1:p1", "claude", "", "t1")}, "w9:p9", "", planners, "")
	if err != nil || got.PaneID != "w9:p9" || got.CWD != "" || got.TabID != "" || got.Name != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestPickPlannerCallerPaneOfKind(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "", "t1"), ag("w1:p2", "claude", "", "t1")}
	got, _, err := PickPlanner(agents, "", "w1:p2", planners, "")
	if err != nil || got.PaneID != "w1:p2" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// A calling pane that runs an agent is the planner whatever its kind, so the
// caller can refuse a kind that cannot plan instead of pairing another pane.
func TestPickPlannerCallerPaneOfAnotherKindIsStillTheCaller(t *testing.T) {
	agents := []Agent{ag("w1:p1", "codex", "", "t1"), ag("w1:p2", "claude", "", "t1")}
	got, _, err := PickPlanner(agents, "", "w1:p1", planners, "")
	if err != nil || got.PaneID != "w1:p1" || got.Kind != "codex" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestPickPlannerNone(t *testing.T) {
	_, _, err := PickPlanner([]Agent{ag("w1:p1", "codex", "", "t1")}, "", "", planners, "")
	if !errors.Is(err, ErrNoPlanner) {
		t.Fatalf("got %v, want ErrNoPlanner", err)
	}
}

func TestPickPlannerMany(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "", "t1"), ag("w1:p3", "codex", "", "t1"), ag("w1:p2", "claude", "b", "t1")}
	_, cands, err := PickPlanner(agents, "", "", planners, "")
	if !errors.Is(err, ErrManyPlanners) || len(cands) != 2 || cands[0].PaneID != "w1:p1" || cands[1].PaneID != "w1:p2" {
		t.Fatalf("got %+v, %v", cands, err)
	}
}

// Once Codex can plan, another pair's Codex builder and reviewer are of a
// planner kind. A pane tandem named as a builder or a reviewer works for some
// pair, so it is never picked as a planner by elimination.
func TestPickPlannerSkipsOtherPairsWorkers(t *testing.T) {
	kinds := []string{"claude", "codex"}
	agents := []Agent{
		ag("w1:p1", "codex", "builder", "t1"), ag("w1:p2", "codex", "reviewer-ab12cd", "t1"),
		ag("w1:p3", "codex", "-", "t2"), ag("w1:p4", "claude", "builders-notes", "t2"),
	}
	_, cands, err := PickPlanner(agents, "", "", kinds, "")
	if !errors.Is(err, ErrManyPlanners) || len(cands) != 2 || cands[0].PaneID != "w1:p3" || cands[1].PaneID != "w1:p4" {
		t.Fatalf("got %+v, %v", cands, err)
	}
	// The caller still wins, named or not: the caller refuses what cannot plan.
	if got, _, err := PickPlanner(agents, "", "w1:p1", kinds, ""); err != nil || got.PaneID != "w1:p1" {
		t.Fatalf("caller: got %+v, %v", got, err)
	}
}

func TestAdoptableSingleUnnamed(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "planner", "t1"), ag("w1:p2", "codex", "-", "t1")}
	if a := Adoptable(agents, []string{"w1:p1"}, "t1", ""); a == nil || a.PaneID != "w1:p2" || a.Kind != "codex" {
		t.Fatalf("got %+v", a)
	}
}

// Review focus 2: null and "" are both unnamed.
func TestAdoptableNullAndEmptyNameBothUnnamed(t *testing.T) {
	for _, name := range []string{"-", ""} {
		agents := []Agent{ag("w1:p2", "codex", name, "t1")}
		if a := Adoptable(agents, []string{"w1:p1"}, "t1", ""); a == nil {
			t.Errorf("name %q: not adoptable", name)
		}
	}
	if a := Adoptable([]Agent{ag("w1:p2", "codex", "bob", "t1")}, []string{"w1:p1"}, "t1", ""); a != nil {
		t.Errorf("a named agent was adoptable: %+v", a)
	}
}

func TestAdoptableSkipsExcludedPane(t *testing.T) {
	if a := Adoptable([]Agent{ag("w1:p1", "claude", "", "t1")}, []string{"w1:p1"}, "t1", ""); a != nil {
		t.Fatalf("got %+v", a)
	}
}

// The pane tandem-pair runs in is never adopted, even when Herdr sees an agent
// there for a moment: the doctor starts agy in it (#185).
func TestAdoptableSkipsEveryExcludedPane(t *testing.T) {
	agents := []Agent{ag("w1:p1", "claude", "planner", "t1"), ag("w1:p2", "agy", "", "t1")}
	if a := Adoptable(agents, []string{"w1:p1", "w1:p2"}, "t1", ""); a != nil {
		t.Fatalf("the caller's own pane was adopted: %+v", a)
	}
	if n := len(Unnamed(agents, []string{"w1:p1", "w1:p2"}, "t1")); n != 0 {
		t.Fatalf("%d unnamed agents outside the excluded panes", n)
	}
}

// Review focus 3: an agent or a planner with no tab matches any tab.
func TestAdoptableTabRules(t *testing.T) {
	if a := Adoptable([]Agent{ag("w1:p2", "codex", "", "t2")}, []string{"w1:p1"}, "t1", ""); a != nil {
		t.Errorf("other tab adopted: %+v", a)
	}
	if a := Adoptable([]Agent{ag("w1:p2", "codex", "", "")}, []string{"w1:p1"}, "t1", ""); a == nil {
		t.Error("agent with no tab not adopted")
	}
	if a := Adoptable([]Agent{ag("w1:p2", "codex", "", "t2")}, []string{"w1:p1"}, "", ""); a == nil {
		t.Error("planner with no tab did not adopt from another tab")
	}
}

func TestAdoptableKindFilter(t *testing.T) {
	agents := []Agent{ag("w1:p2", "codex", "", "t1"), ag("w1:p3", "claude", "", "t1")}
	if a := Adoptable(agents, []string{"w1:p1"}, "t1", "claude"); a == nil || a.PaneID != "w1:p3" {
		t.Fatalf("got %+v", a)
	}
}

func TestAdoptableNoneWhenTwo(t *testing.T) {
	agents := []Agent{ag("w1:p2", "codex", "", "t1"), ag("w1:p3", "claude", "", "t1")}
	if a := Adoptable(agents, []string{"w1:p1"}, "t1", ""); a != nil {
		t.Fatalf("got %+v", a)
	}
}

func at(pane, kind, cwd string) Agent { return Agent{PaneID: pane, Kind: kind, CWD: cwd} }

// Review focus 1: /x/repo-other is not under /x/repo; /x/repo/sub is.
func TestCountUnderPrefixIsNotChild(t *testing.T) {
	agents := []Agent{at("p1", "codex", "/x/repo-other"), at("p2", "codex", "/x/repo/sub"), at("p3", "codex", "/x/repo")}
	if got := CountUnder(agents, "codex", "/x/repo", nil); got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
}

func TestCountUnderExcludesPanesAndOtherKinds(t *testing.T) {
	agents := []Agent{at("p1", "codex", "/r"), at("p2", "codex", "/r"), at("p3", "claude", "/r"), at("p4", "codex", "/r")}
	if got := CountUnder(agents, "codex", "/r", []string{"p1", "p4"}); got != 1 {
		t.Fatalf("got %d, want 1", got)
	}
}

func TestCountUnderEmptyExcludeIgnored(t *testing.T) {
	agents := []Agent{at("p1", "codex", "/r"), at("", "codex", "/r")}
	if got := CountUnder(agents, "codex", "/r", []string{""}); got != 2 {
		t.Fatalf("got %d, want 2: an empty exclude entry excludes nothing", got)
	}
}

func TestFindPane(t *testing.T) {
	agents := []Agent{at("p1", "codex", "/r"), at("p2", "claude", "/r")}
	if a := FindPane(agents, "p2"); a == nil || a.Kind != "claude" {
		t.Fatalf("got %+v", a)
	}
	if a := FindPane(agents, "p9"); a != nil {
		t.Fatalf("got %+v, want nil", a)
	}
}

// A herdr restart can drop a pair's names and keep its pane labels. The old
// reviewer, now unnamed, was offered as the builder to adopt (#128). A pane
// tandem labeled as a reviewer or a planner is never adopted. One labeled as
// the builder is: that is the builder whose name was lost.
func TestAdoptableSkipsAPaneLabeledAsAnotherRole(t *testing.T) {
	labeled := func(pane, label string) Agent {
		a := ag(pane, "codex", "", "t1")
		a.Label = label
		return a
	}
	for _, label := range []string{"reviewer (codex)", "reviewer · feat-x (codex)", "planner (claude)"} {
		if a := Adoptable([]Agent{labeled("w1:p2", label)}, []string{"w1:p1"}, "t1", ""); a != nil {
			t.Errorf("a pane labeled %q was adoptable", label)
		}
	}
	for _, label := range []string{"", "builder (codex)", "builder · feat-x (codex)", "reviewers' notes"} {
		if a := Adoptable([]Agent{labeled("w1:p2", label)}, []string{"w1:p1"}, "t1", ""); a == nil {
			t.Errorf("a pane labeled %q was not adoptable", label)
		}
	}
	// The labeled reviewer does not count against the one unnamed builder.
	agents := []Agent{labeled("w1:p2", "reviewer (codex)"), labeled("w1:p3", "builder (codex)")}
	if a := Adoptable(agents, []string{"w1:p1"}, "t1", ""); a == nil || a.PaneID != "w1:p3" {
		t.Errorf("got %+v, want the builder pane", a)
	}
}
