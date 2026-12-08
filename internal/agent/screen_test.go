package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each screen in testdata/screens is a real pane read with `herdr agent read
// --source visible` (paths replaced). Herdr reported each one idle or working,
// never blocked, so without this check a prompt would be typed into each.
func TestOffMainInputReadsRealScreens(t *testing.T) {
	cases := []struct {
		file, kind string
		off        bool
		why        string
	}{
		{"claude-main.txt", "claude", false, ""},
		{"claude-main-background.txt", "claude", false, ""},
		{"claude-idle-agents-hint.txt", "claude", false, ""},
		{"claude-idle-after-background.txt", "claude", false, ""},
		// A planner pane that was misread: a subagent's screen, its input addressed to
		// that subagent, and Herdr reporting idle.
		{"claude-subagent-idle.txt", "claude", true, "Write chaptered apprentice story"},
		{"claude-subagent-unfocused.txt", "claude", true, "Write chaptered apprentice story"},
		{"claude-subagent.txt", "claude", true, "Write chaptered apprentice story"},
		{"claude-subagent-list-on-main.txt", "claude", true, "Write chaptered apprentice story"},
		// The main screen with its agent list holding the keys: Enter picks a
		// row there, so typed text is left unsent.
		{"claude-agent-list.txt", "claude", true, "agent list"},
		// Up in the input recalls an earlier prompt and titles the rule: text
		// typed now would be sent joined to it.
		{"claude-history.txt", "claude", true, "earlier prompt"},
		// /tasks lists background work with no input box under it at all.
		{"claude-tasks.txt", "claude", true, "list"},
		// A finished subagent opened from /tasks: the state that planner was in.
		{"claude-task-view.txt", "claude", true, "Write harbour pilot story"},
		// Claude Code 2.1.325 at startup: the folder-trust prompt in a folder
		// never trusted, and the warning for --permission-mode bypassPermissions
		// (full autonomy) until it is accepted once. Herdr reports both blocked;
		// they are named so the refusal can say what the pane shows.
		{"claude-trust.txt", "claude", true, "folder-trust prompt"},
		{"claude-bypass-warning.txt", "claude", true, "Bypass Permissions warning"},
		{"codex-main.txt", "codex", false, ""},
		{"codex-usage-limit.txt", "codex", false, ""},
		{"codex-working-hooks.txt", "codex", false, ""},
		{"codex-subagent.txt", "codex", true, "sub-agent"},
		{"codex-command-center.txt", "codex", true, "command center"},
		{"codex-main-fresh.txt", "codex", false, ""},
		// Codex 0.167.0 at startup with a newer release out. Herdr reports this
		// one blocked; it is named so the refusal can say what the pane shows.
		{"codex-update-prompt.txt", "codex", true, "Update available"},
		// Codex 0.167.0 at startup with unaccepted hooks, which Herdr reports as
		// idle. A review prompt typed here picked "Review hooks" and was lost (F29).
		{"codex-hooks-review.txt", "codex", true, "Hooks need review"},
		// The screens behind it, and /hooks: t trusts every hook, and Space or
		// Enter turns one off.
		{"codex-hooks-list-unreviewed.txt", "codex", true, "hooks screen"},
		{"codex-hooks-list.txt", "codex", true, "hooks screen"},
		{"codex-hooks-event.txt", "codex", true, "hook list"},
		// Codex 0.169.0 after /new in a Git checkout, as issue 88 reported it.
		// The -old screen is 0.160.0's wording, built from its source.
		{"codex-new-conversation-picker.txt", "codex", true, "Where should the new conversation run?"},
		{"codex-new-conversation-picker-moved.txt", "codex", true, "Where should the new conversation run?"},
		{"codex-new-conversation-picker-old.txt", "codex", true, "Where should the new conversation run?"},
		{"copilot-main.txt", "copilot", false, ""},
		{"copilot-main-tabbar.txt", "copilot", false, ""},
		// The sidebar open, with the input still holding the keys: a prompt
		// typed here started a turn in the main conversation.
		{"copilot-sidebar.txt", "copilot", false, ""},
		// A subagent's screen: a prompt typed here woke the subagent, which
		// answered it, while the main conversation never saw it.
		{"copilot-subagent.txt", "copilot", true, "subagent"},
		{"copilot-task-details.txt", "copilot", true, "subagent"},
		// Lists whose single keys act: x kills a task or closes a session, n
		// starts one, enter opens one.
		{"copilot-tasks.txt", "copilot", true, "task list"},
		// The same list with its finished task hidden: no row, so no "enter details".
		{"copilot-tasks-empty.txt", "copilot", true, "task list"},
		{"copilot-sidebar-focused.txt", "copilot", true, "session list"},
		{"copilot-tab.txt", "copilot", true, "session list"},
		{"copilot-github-tab.txt", "copilot", true, "GitHub tab"},
		// Copilot 1.0.112 at startup in a folder never trusted. Herdr reports it
		// blocked.
		{"copilot-trust.txt", "copilot", true, "folder-trust prompt"},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", "screens", c.file))
			if err != nil {
				t.Fatal(err)
			}
			why, off := OffMainInput(c.kind, string(b))
			if off != c.off {
				t.Fatalf("OffMainInput(%s) = %v (%q), want %v", c.kind, off, why, c.off)
			}
			if !strings.Contains(why, c.why) {
				t.Errorf("why = %q, want it to name %q", why, c.why)
			}
		})
	}
}

// A screen read for one kind says nothing about another, and an empty or
// unknown screen is never called off: a wrong refusal holds a delivery for a
// person to clear, where Herdr's own status already guards the usual cases.
func TestOffMainInputIsSpecificToItsKind(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "screens", "claude-subagent-idle.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"codex", "copilot", ""} {
		if why, off := OffMainInput(kind, string(b)); off {
			t.Errorf("a Claude subagent screen read as %q is off (%q)", kind, why)
		}
	}
	for _, kind := range []string{"claude", "codex", "copilot"} {
		if why, off := OffMainInput(kind, ""); off {
			t.Errorf("an empty %s screen is off (%q)", kind, why)
		}
	}
}

// Claude's main screen draws a plain rule above its input box; only a
// subagent's screen puts a title in it. A rule elsewhere on the screen, as a
// transcript can hold, is not the input box's.
func TestClaudeOnlyTheRuleAboveTheInputCounts(t *testing.T) {
	main := strings.Join([]string{
		"⏺ Done.",
		"──────────────── a table heading ─",
		"text",
		"────────────────────────────────────",
		"❯ ",
		"────────────────────────────────────",
		"  ⏵⏵ auto mode on (shift+tab to cycle)",
	}, "\n")
	if why, off := OffMainInput("claude", main); off {
		t.Errorf("a titled rule in the transcript was read as a subagent screen (%q)", why)
	}
}

// Claude Code's dialogs end with "Enter to confirm · Esc to cancel". Only the
// last line counts: a transcript above the input can quote one.
func TestClaudeOnlyTheLastLineMarksADialog(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "screens", "claude-main.txt"))
	if err != nil {
		t.Fatal(err)
	}
	quoted := "  Quick safety check: Is this a project you created or one you trust?\n  Enter to confirm · Esc to cancel\n" + string(b)
	if why, off := OffMainInput("claude", quoted); off {
		t.Errorf("a transcript that quotes a dialog is off (%q)", why)
	}
	// A dialog this version does not know still has the keys.
	why, off := OffMainInput("claude", " Pick a theme\n ❯ Dark\n   Light\n Enter to confirm · Esc to cancel\n")
	if !off || !strings.Contains(why, "Esc to cancel") {
		t.Errorf("an unknown Claude dialog: off=%v why=%q", off, why)
	}
}

// Copilot's dialogs end their footer with "esc to cancel".
func TestCopilotAnUnknownDialogHasTheKeys(t *testing.T) {
	screen := "╭────╮\n│ Pick one │\n│ ❯ 1. A │\n│ ↑/↓ to navigate · enter to select · esc to cancel │\n╰────╯\n"
	why, off := OffMainInput("copilot", screen)
	if !off || !strings.Contains(why, "esc to cancel") {
		t.Errorf("an unknown Copilot dialog: off=%v why=%q", off, why)
	}
}

// Codex's dialogs name their keys on the last line, and each offers Esc. Only
// that line is read: a transcript above the main input can quote any of them.
func TestCodexOnlyTheLastLineMarksADialog(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "screens", "codex-main-fresh.txt"))
	if err != nil {
		t.Fatal(err)
	}
	quoted := "  Hooks need review\n  Update available\n  enter confirm · esc skip\n  t trust all · enter review · esc close\n" + string(b)
	if why, off := OffMainInput("codex", quoted); off {
		t.Errorf("a transcript that quotes a dialog is off (%q)", why)
	}
	// A dialog this version does not know still has the keys.
	why, off := OffMainInput("codex", "  Pick a model\n\n› 1. One\n  2. Two\n\n  enter select · esc cancel\n")
	if !off || !strings.Contains(why, "enter select · esc cancel") {
		t.Errorf("an unknown Codex dialog: off=%v why=%q", off, why)
	}
}

func TestBusyInBackgroundReadsClaudeFooter(t *testing.T) {
	for _, c := range []struct {
		name, file, kind string
		busy             bool
		want             string
	}{
		{"claude background shell", "claude-background-shell.txt", "claude", true, "1 shell still running"},
		{"claude background agent", "claude-main-background.txt", "claude", true, "1 agent"},
		// Claude Code 2.1.330, measured live: a background agent adds a shell and
		// monitor count and "↓ to manage". The bare "← 1 agent" is the agents
		// view's key hint, shown on a fresh pane and after the work ends (#123).
		{"claude background agent running", "claude-background-agent-running.txt", "claude", true, "1 shell"},
		{"claude fresh idle agents hint", "claude-idle-agents-hint.txt", "claude", false, ""},
		{"claude idle after its background agent ended", "claude-idle-after-background.txt", "claude", false, ""},
		{"codex main", "codex-main.txt", "codex", false, ""},
		{"copilot main", "copilot-main.txt", "copilot", false, ""},
		{"agy main", "agy-main-after-turn.txt", "agy", false, ""},
		// agy 1.5.25, captured live: a command agy moved to the background is
		// counted in the footer's "1 task(s) · /tasks" while Herdr reports done (#165).
		{"agy background task", "agy-background-task.txt", "agy", true, "1 task(s)"},
		// Measured live: once the task ends agy drops the count from the footer.
		{"agy after its background task ended", "agy-background-task-ended.txt", "agy", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", "screens", c.file))
			if err != nil {
				t.Fatal(err)
			}
			why, busy := BusyInBackground(c.kind, string(b))
			if busy != c.busy {
				t.Fatalf("BusyInBackground(%s) = %v (%q), want %v", c.kind, busy, why, c.busy)
			}
			if c.want != "" && !strings.Contains(why, c.want) {
				t.Errorf("why = %q, want %q", why, c.want)
			}
		})
	}

	// Plural shells and plain idle Claude footer.
	plural := "────────────────────────────────────\n❯ \n────────────────────────────────────\n  ⏵⏵ bypass permissions on · 3 shells still running\n"
	if why, busy := BusyInBackground("claude", plural); !busy || why != "3 shells still running" {
		t.Errorf("plural shells: busy=%v why=%q", busy, why)
	}
	idle := "⏺ All done.\n────────────────────────────────────\n❯ \n────────────────────────────────────\n  ⏵⏵ auto mode on (shift+tab to cycle)\n"
	if why, busy := BusyInBackground("claude", idle); busy {
		t.Errorf("plain idle Claude read as busy: %q", why)
	}
	// agy counts no tasks once they end, and a transcript quoting its footer
	// above the input box is not the footer.
	agyIdle := "────────────────────\n>\n────────────────────\n? for shortcuts      auto · Gemini 4 Hydrogen · high · 0 task(s) · /tasks\n"
	if why, busy := BusyInBackground("agy", agyIdle); busy {
		t.Errorf("agy with 0 tasks read as busy: %q", why)
	}
	agyQuoted := "  The footer said auto · Gemini 4 · high · 2 task(s) · /tasks\n" + agyIdle
	if why, busy := BusyInBackground("agy", agyQuoted); busy {
		t.Errorf("quoted agy footer in transcript read as busy: %q", why)
	}
	agyTwo := strings.Replace(agyIdle, "0 task(s)", "2 task(s)", 1)
	if why, busy := BusyInBackground("agy", agyTwo); !busy || why != "2 task(s)" {
		t.Errorf("agy with 2 tasks: busy=%v why=%q", busy, why)
	}
	// A transcript quoting the footer above the input box must not trigger it.
	quoted := "⏺ Footer showed: · 1 shell still running\n" + idle
	if why, busy := BusyInBackground("claude", quoted); busy {
		t.Errorf("quoted footer in transcript read as busy: %q", why)
	}
	// Kind-specific: another kind ignores Claude's footer.
	if why, busy := BusyInBackground("codex", plural); busy {
		t.Errorf("codex read Claude footer as busy: %q", why)
	}
}

func TestUsageLimitReadsCodexBottomLines(t *testing.T) {
	limitBytes, err := os.ReadFile(filepath.Join("testdata", "screens", "codex-usage-limit.txt"))
	if err != nil {
		t.Fatal(err)
	}
	limitScreen := string(limitBytes)
	want := "■ You've hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro) or try again at 11:03 AM."
	if got, hit := UsageLimit("codex", limitScreen); !hit || got != want {
		t.Fatalf("UsageLimit(codex, codex-usage-limit.txt) = %q, %v; want %q, true", got, hit, want)
	}

	mainBytes, err := os.ReadFile(filepath.Join("testdata", "screens", "codex-main.txt"))
	if err != nil {
		t.Fatal(err)
	}
	mainScreen := string(mainBytes)
	if got, hit := UsageLimit("codex", mainScreen); hit {
		t.Fatalf("UsageLimit(codex, codex-main.txt) = %q, true; want false", got)
	}

	// Only the bottom 15 lines with text count: a transcript line further up is ignored.
	above := want + "\n" + strings.Repeat("transcript line\n", 15) + mainScreen
	if got, hit := UsageLimit("codex", above); hit {
		t.Fatalf("UsageLimit(codex, above 15 lines) = %q, true; want false", got)
	}

	for _, kind := range []string{"claude", "copilot", "agy", ""} {
		if got, hit := UsageLimit(kind, limitScreen); hit {
			t.Errorf("UsageLimit(%q, codex-usage-limit.txt) = %q, true; want false", kind, got)
		}
	}
}
