package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/herdr"
	"github.com/emsnoel/tandem/internal/runner"
)

// After a herdr restart, an agent can lose its name or come back without
// tandem's flags, and a Codex whose resume failed leaves its pane at a shell
// (#128, #132). driftOf names each of these against the pair's record.
func TestDriftOf(t *testing.T) {
	codex := &herdr.Agent{PaneID: "w1:p2", Kind: "codex"}
	for _, c := range []struct {
		name     string
		a        *herdr.Agent
		argv     []string
		model    string
		code     string
		contains string
	}{
		{"matches", codex, []string{"codex", "--model", "gpt-6.2-sol", "--cd", "/r"}, "gpt-6.2-sol", "", ""},
		{"the = form matches", codex, []string{"codex", "--model=gpt-6.2-sol"}, "gpt-6.2-sol", "", ""},
		{"no recorded model is not checked", codex, []string{"codex", "resume", "abc"}, "", "", ""},
		{"an unknown command line is not checked", codex, nil, "gpt-6.2-sol", "", ""},
		{"gone", nil, nil, "gpt-6.2-sol", "gone", "no agent is named builder"},
		{"another kind", &herdr.Agent{PaneID: "w1:p2", Kind: "claude"}, nil, "", "kind", "runs claude, not the recorded codex"},
		{"started again without its model", codex, []string{"codex", "resume", "abc"}, "gpt-6.2-sol", "model", "without --model gpt-6.2-sol"},
		{"started on another model", codex, []string{"codex", "--model", "gpt-6-astra"}, "gpt-6.2-sol", "model", "runs --model gpt-6-astra, not the recorded gpt-6.2-sol"},
	} {
		code, why := driftOf("builder", c.a, c.argv, "codex", c.model)
		if code != c.code || !strings.Contains(why, c.contains) {
			t.Errorf("%s: got %q %q, want %q containing %q", c.name, code, why, c.code, c.contains)
		}
		if code != "" && !strings.Contains(why, "tandem-pair") {
			t.Errorf("%s: %q does not say how to fix it", c.name, why)
		}
	}
}

// The agent is the leader of the pane's foreground process group, and herdr
// reports its command line as argv.
func TestLeaderArgv(t *testing.T) {
	info, err := decodeProcessInfo([]byte(`{"result":{"process_info":{"shell_pid":1,"foreground_process_group_id":20,
		"foreground_processes":[{"pid":30,"name":"node","argv":["node","mcp"]},{"pid":20,"name":"codex","argv":["codex","resume","abc"]}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(info.leaderArgv(), " "); got != "codex resume abc" {
		t.Errorf("got %q", got)
	}
	info, _ = decodeProcessInfo([]byte(`{"result":{"process_info":{"shell_pid":1,"foreground_process_group_id":20,"foreground_processes":[{"pid":20,"name":"codex"}]}}}`))
	if got := info.leaderArgv(); got != nil {
		t.Errorf("no argv: got %q", got)
	}
}

func TestAgentCheckNamesAnAgentThatCameBackWithoutItsModel(t *testing.T) {
	relay := t.TempDir()
	if err := os.WriteFile(filepath.Join(relay, "builder.json"), []byte(`{"kind":"agy","autonomy":"auto","model":"gemini-4-hydrogen-high","adopted":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	list := `{"result":{"agents":[{"pane_id":"w1:p2","agent":"agy","name":"builder","agent_status":"idle","tab_id":"w1:t1"}]}}`
	check := func() (string, int) {
		return captureStdoutRC(t, func() int { return cmdAgent([]string{"check", "builder", "--role", "builder", "--relay", relay}) })
	}

	stubHerdrAnswers(t, map[string]string{"agent list": list,
		"pane process-info": `{"result":{"process_info":{"shell_pid":1,"foreground_process_group_id":20,"foreground_processes":[{"pid":20,"name":"agy","argv":["agy","--mode","auto","--model","gemini-4-hydrogen-high"]}]}}}`})
	if out, rc := check(); rc != exitcode.OK || out != "" {
		t.Errorf("as launched: rc %d, out %q", rc, out)
	}

	// herdr started it again with no flags, so agy took its default model.
	stubHerdrAnswers(t, map[string]string{"agent list": list,
		"pane process-info": `{"result":{"process_info":{"shell_pid":1,"foreground_process_group_id":20,"foreground_processes":[{"pid":20,"name":"agy","argv":["agy"]}]}}}`})
	if out, rc := check(); rc != exitcode.AgentDrifted || !strings.HasPrefix(out, "model\t") || !strings.Contains(out, "without --model gemini-4-hydrogen-high") {
		t.Errorf("restarted bare: rc %d, out %q", rc, out)
	}

	stubHerdrAnswers(t, map[string]string{"agent list": `{"result":{"agents":[]}}`})
	if out, rc := check(); rc != exitcode.AgentDrifted || !strings.HasPrefix(out, "gone\t") {
		t.Errorf("name lost: rc %d, out %q", rc, out)
	}
}

// A task or a review is not typed into an agent that drifted from its record:
// it would run on the wrong model with no warning (#128). It is not sent, so
// the run pauses with the reason after its retries. Other messages still go.
func TestHerdrSendRefusesATaskOrReviewForAnAgentThatDrifted(t *testing.T) {
	why := "builder in pane w1:p2 was started without --model m. Close that pane and run tandem-pair."
	for _, kind := range []string{"builder_dispatch", "review_prompt", "feature_review_prompt"} {
		p := newPane("idle")
		d := p.deps()
		var asked []string
		d.drift = func(name string) (string, string) { asked = append(asked, name); return "model", why }
		_, err := newHerdrTransport(transportSpec{Kind: "codex", Builder: "builder", Root: "/repo"}, d).Send(context.Background(), delivery(kind, "builder"))
		if !runner.IsNotSent(err) || !strings.Contains(err.Error(), why) || len(p.prompts) != 0 || p.resets != 0 {
			t.Errorf("%s: err %v prompts %q resets %d", kind, err, p.prompts, p.resets)
		}
		if len(asked) != 1 || asked[0] != "builder" {
			t.Errorf("%s: drift asked for %q", kind, asked)
		}
	}
	p := newPane("working")
	d := p.deps()
	d.drift = func(string) (string, string) { return "model", why }
	if _, err := newHerdrTransport(transportSpec{Kind: "codex", Builder: "builder", Root: "/repo"}, d).Send(context.Background(), delivery("cancel", "builder")); err != nil || len(p.prompts) != 1 {
		t.Errorf("a cancel was held back: %v %q", err, p.prompts)
	}
}
