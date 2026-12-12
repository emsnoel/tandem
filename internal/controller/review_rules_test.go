package controller

import (
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/workflow"
)

// reviewText is the review prompt the reviewer pane was sent for task 1, after
// a builder submitted it.
func (e *cenv) reviewText(mutate func(*StartRequest)) string {
	e.t.Helper()
	run, err := e.c.Start(ctx, e.startRequest(mutate))
	if err != nil {
		e.t.Fatal(err)
	}
	e.runID = run
	e.tick()
	att := e.current("task-1")
	e.mustSend("task-1", workflow.EventBuilderStarted, "{}\n")
	e.work(1)
	e.settle(att)
	e.mustSend("task-1", workflow.EventBuilderSubmitted, "{\"message\":\"done\"}\n")
	e.tick()
	raw, err := e.art.ReadAll(ctx, e.reviewPromptOf(att).PayloadHash, 1<<20)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(raw)
}

// The per-task review is asked to hold the work to the project's rules, not
// only to the brief (#150). A Codex builder loads AGENTS.md itself, but the
// Claude reviewer does not, so the review names it.
func TestTheReviewNamesTheConventionsFileTheReviewerDoesNotLoad(t *testing.T) {
	t.Parallel()
	e := newCEnv(t) // a codex builder and a claude reviewer
	text := e.reviewText(func(r *StartRequest) { r.ConventionsFile = "AGENTS.md" })
	if !strings.Contains(text, "/AGENTS.md in full first") || !strings.Contains(text, "project's rules") {
		t.Errorf("the review does not name the project's rules:\n%s", text)
	}
	if prompt, _ := e.packet(e.current("task-1")); strings.Contains(prompt, "Also read") {
		t.Errorf("the codex builder is still asked to read the AGENTS.md it loads:\n%s", prompt)
	}
}

// A reviewer whose CLI loads the file is not asked to read it again.
func TestTheReviewSkipsAConventionsFileTheReviewerLoads(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	text := e.reviewText(func(r *StartRequest) { r.ConventionsFile = "CLAUDE.md" })
	if strings.Contains(text, "CLAUDE.md") {
		t.Errorf("the claude reviewer is asked to read the CLAUDE.md it loads:\n%s", text)
	}
}

// The mailbox packet (review protocol 3) carries the same line.
func TestTheReviewPacketNamesTheConventionsFile(t *testing.T) {
	t.Parallel()
	p := ReviewPacket{Stage: stageReview, Rules: "/repo/AGENTS.md"}
	if text := renderReviewPacket(p, 3); !strings.Contains(text, "/repo/AGENTS.md in full first") {
		t.Errorf("%s", text)
	}
	if text := renderReviewPacket(ReviewPacket{Stage: stageReview}, 3); strings.Contains(text, "project's rules") {
		t.Errorf("a run with no conventions file names one:\n%s", text)
	}
}

// The whole-feature review asks by the reviewer's kind too: a Claude builder
// loads CLAUDE.md, a Codex reviewer does not.
func TestTheFeatureReviewNamesTheConventionsFileByTheReviewersKind(t *testing.T) {
	t.Parallel()
	s := settingsFor(StartRequest{ConventionsFile: "CLAUDE.md", BuilderKind: "claude", ReviewerKind: "codex"})
	if s == nil || s.Conventions != "" || s.ReviewConventions != "CLAUDE.md" {
		t.Fatalf("settings %+v", s)
	}
	if got := s.reviewRules("/repo"); got != "/repo/CLAUDE.md" {
		t.Errorf("review rules %q", got)
	}
	if got := (*promptSettings)(nil).reviewRules("/repo"); got != "" {
		t.Errorf("a run with no settings has rules %q", got)
	}
}
