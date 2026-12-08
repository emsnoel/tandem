package agent

import (
	"fmt"
	"regexp"
	"strings"
)

// OffMainInput reports whether a pane's screen shows something other than its
// own conversation's input, so typed text would not start a turn there. why
// describes the screen for a person.
//
// Herdr reads each of these as idle or working, never blocked (but for the
// startup prompts named so a refusal can say what they are: Codex's update
// prompt, Claude Code's folder-trust prompt and Bypass Permissions warning,
// and Copilot's folder-trust prompt):
//
//   - claude, any dialog: its last line offers "Esc to cancel".
//   - claude, a subagent's screen: input goes to that subagent.
//   - claude, the agent list or /tasks: Enter picks a row and the text stays
//     unsent.
//   - claude, an earlier prompt recalled with Up: new text joins it.
//   - codex, a sub-agent's thread: input is disabled.
//   - codex, the agent command center: Enter opens another session.
//   - codex, the "Hooks need review" prompt at startup and the hooks screens
//     behind it: Enter picks a row, t trusts every hook.
//   - codex, the "Where should the new conversation run?" picker that /new
//     opens in a Git checkout (ResetDialogKey).
//   - copilot, any dialog: its footer offers "esc to cancel".
//   - copilot, a subagent's screen: input goes to that subagent.
//   - copilot, its task list, focused sidebar and Sessions tab: single keys
//     act there (x kills a task, enter opens one). Herdr reads the Sessions
//     tab as working.
//   - copilot, a GitHub tab (Issues, Pull requests, Gists).
//   - agy, any dialog (folder trust, permission, slash-command menu): a line
//     near the bottom starts "↑/↓ Navigate". Its "esc to cancel" footer also
//     shows while agy works, so it is not a marker.
//
// A screen that matches nothing is not off: a wrong refusal holds a delivery
// until a person looks.
func OffMainInput(kind, screen string) (why string, off bool) {
	lines := strings.Split(screen, "\n")
	switch kind {
	case "claude":
		return claudeOffMain(lines)
	case "codex":
		return codexOffMain(lines)
	case "copilot":
		return copilotOffMain(lines)
	case "agy":
		return agyOffMain(lines)
	}
	return "", false
}

// codexOffMain reads Codex's screen. A dialog names its keys on the last line
// and always offers Esc ("enter confirm · esc skip"); the main input's last
// line normally does not. While a turn runs, however, the main footer offers
// "esc to interrupt" ("← for agents · esc to interrupt ..."), which is busy,
// not a dialog. Only that line marks a dialog, because the transcript above
// the input can quote any of this text. What the dialog is comes from its body.
func codexOffMain(lines []string) (string, bool) {
	has := func(prefix string) bool { return hasLine(lines, prefix) }
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "Agent command center"):
			return "the agent command center, where Enter opens a session", true
		case strings.HasPrefix(t, "›") && strings.Contains(t, "Viewing sub-agent"):
			return "a sub-agent's thread, whose input is disabled", true
		}
	}
	bottom := bottomLines(lines, 1)
	if len(bottom) == 0 {
		return "", false
	}
	keys := strings.TrimSpace(bottom[0])
	if !strings.Contains(keys, "· esc ") || strings.Contains(keys, "esc to interrupt") {
		return "", false
	}
	switch {
	case codexCheckoutPicker(lines) != "":
		return "Codex's \"Where should the new conversation run?\" picker, which waits for an answer", true
	case has("Hooks need review"):
		return "Codex's \"Hooks need review\" prompt, which waits for an answer", true
	case has("Update available"):
		return "Codex's \"Update available\" prompt, which waits for an answer", true
	case strings.Contains(keys, "toggle"):
		return "a hook list, where Space and Enter turn a hook on or off", true
	case has("Lifecycle hooks"):
		return "its hooks screen, where single keys act (t trusts every hook)", true
	}
	return fmt.Sprintf("a dialog that has the keys (%q)", keys), true
}

// NoticeKey is the key that dismisses a notice a CLI draws in place of its
// input on its own, and whose answer changes no work, or "" when the screen
// shows none. Text typed at such a notice is lost, so tandem presses this key
// first. A notice is also off the main input (OffMainInput), so nothing is
// typed while it stays.
func NoticeKey(kind, screen string) string {
	if kind == "agy" && agySurvey(strings.Split(screen, "\n")) {
		return agySurveySkip
	}
	return ""
}

// ResetDialogKey is the Herdr key that answers the dialog a reset command
// opened, when screen shows exactly that dialog with its safe choice
// highlighted. It is "" for every other screen, so no other dialog is ever
// answered. Only Codex has one: in a Git checkout, /new asks "Where should
// the new conversation run?", and its first row keeps the pane's own checkout.
func ResetDialogKey(kind, screen string) string {
	if kind == "codex" && codexCheckoutPicker(strings.Split(screen, "\n")) == "first" {
		return "enter"
	}
	return ""
}

// codexCheckoutPicker reads Codex's "Where should the new conversation run?"
// picker. It is "" when the screen does not show it, "first" when its first
// row (the current checkout) is highlighted, and "other" otherwise. Codex
// 0.160 named that row "Current checkout"; 0.162 and later name it "Use
// current Git worktree". Like any Codex dialog, it names its keys on the last
// line.
func codexCheckoutPicker(lines []string) string {
	bottom := bottomLines(lines, 1)
	if len(bottom) == 0 || !strings.Contains(bottom[0], "· esc ") || !hasLine(lines, "Where should the new conversation run?") {
		return ""
	}
	if hasLine(lines, "› 1. Use current Git worktree") || hasLine(lines, "› 1. Current checkout") {
		return "first"
	}
	return "other"
}

// copilotOffMain reads Copilot's footer, which names the keys of whatever
// has them: its last line, or the one above a dialog's bottom border. The tab
// bar is not read: it also shows above the main conversation. A dialog's
// footer offers "esc to cancel"; what the dialog is comes from its body.
func copilotOffMain(lines []string) (string, bool) {
	bottom := bottomLines(lines, 2)
	footer := strings.Join(bottom, "\n")
	switch {
	case strings.Contains(footer, "esc to cancel") && hasLine(lines, "│ Confirm folder trust"):
		return "Copilot's folder-trust prompt, which waits for an answer", true
	case strings.Contains(footer, "esc to cancel"):
		for _, l := range bottom {
			if strings.Contains(l, "esc to cancel") {
				return fmt.Sprintf("a dialog that has the keys (%q)", strings.Trim(strings.TrimSpace(l), "│ ")), true
			}
		}
	case strings.Contains(footer, "Esc back to tasks"):
		return "a subagent's screen, whose input goes to that subagent", true
	case strings.Contains(footer, "enter details"), strings.Contains(footer, "esc close"):
		// "esc close" is any dialog's; the task list shows it with no rows.
		return "its task list or another dialog, where single keys act (x kills a task)", true
	case strings.Contains(footer, "x close · n new"), strings.Contains(footer, "n new session"):
		return "its session list, where single keys act (enter opens a session)", true
	case len(bottom) > 0 && strings.TrimSpace(bottom[0]) == "tab switch tabs":
		return "a GitHub tab, not the conversation", true
	}
	return "", false
}

// hasLine reports whether a line starts with prefix, ignoring indentation.
func hasLine(lines []string, prefix string) bool {
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), prefix) {
			return true
		}
	}
	return false
}

// bottomLines is the last n lines with text on them.
func bottomLines(lines []string, n int) []string {
	var out []string
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			out = append(out, lines[i])
		}
	}
	return out
}

// claudeOffMain reads Claude Code's input box: a line starting ❯ under a rule.
// The main conversation's rule is plain; a subagent's screen titles it with
// the subagent's task and addresses the input to it ("Message @name…").
// "↑/↓ to select" at the bottom means a list has the keys: the agent list
// below the box, or /tasks, which shows no box at all.
func claudeOffMain(lines []string) (string, bool) {
	if why, off := claudeDialog(lines); off {
		return why, true
	}
	for _, l := range bottomLines(lines, 4) {
		if strings.HasPrefix(strings.TrimSpace(l), "↑/↓ to select") {
			if why, off := claudeSubagentBox(lines); off {
				return why, true
			}
			return "a list that takes Enter in place of the input (the agent list or /tasks)", true
		}
	}
	return claudeSubagentBox(lines)
}

// claudeDialog reports a dialog by its last line, "Enter to confirm · Esc to
// cancel". Only that line counts, because the transcript above the input can
// quote any of this text. What the dialog is comes from its body.
func claudeDialog(lines []string) (string, bool) {
	bottom := bottomLines(lines, 1)
	if len(bottom) == 0 || !strings.Contains(bottom[0], "Esc to cancel") {
		return "", false
	}
	switch {
	case hasLine(lines, "Quick safety check:"):
		return "Claude Code's folder-trust prompt, which waits for an answer", true
	case hasLine(lines, "WARNING: Claude Code running in Bypass Permissions mode"):
		return "Claude Code's Bypass Permissions warning, which waits for an answer", true
	}
	return fmt.Sprintf("a dialog that has the keys (%q)", strings.TrimSpace(bottom[0])), true
}

// claudeSubagentBox reports a subagent's screen by the title on the rule
// above the input box. The rule is also titled while Up recalls an earlier
// prompt ("History 11/11"), whose text is then in the input.
func claudeSubagentBox(lines []string) (string, bool) {
	box := -1
	for i := len(lines) - 1; i > 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "❯") && isRule(lines[i-1]) {
			box = i
			break
		}
	}
	if box < 0 {
		return "", false
	}
	switch title := ruleTitle(lines[box-1]); {
	case strings.HasPrefix(title, "History "):
		return "an earlier prompt recalled into its input, which typed text would be sent with", true
	case title != "":
		return fmt.Sprintf("the screen of subagent %q, whose input goes to that subagent", title), true
	}
	return "", false
}

// isRule reports whether a line is a horizontal rule, titled or not.
func isRule(l string) bool {
	return strings.HasPrefix(strings.TrimSpace(l), "───")
}

// ruleTitle is the text set into a rule, "" for a plain one.
func ruleTitle(l string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "─"))
}

// FreshScreen reports whether a pane's screen visibly shows an empty, freshly
// started or freshly reset conversation waiting at its main prompt. Currently
// measured for agy, whose /new clears the screen back to its welcome banner
// and empty input box even when its process log has not flushed or /new ran on
// an already-fresh prompt.
func FreshScreen(kind, screen string) bool {
	if screen == "" {
		return false
	}
	lines := strings.Split(screen, "\n")
	switch kind {
	case "agy":
		return agyFreshScreen(lines)
	}
	return false
}

// BusyInBackground reports whether a pane's screen shows a background task
// (shell, agent, etc.) still running even though Herdr reports the pane as
// settled. why describes what is running for a person.
func BusyInBackground(kind, screen string) (why string, busy bool) {
	if screen == "" {
		return "", false
	}
	lines := strings.Split(screen, "\n")
	switch kind {
	case "claude":
		return claudeBusyInBackground(lines)
	case "agy":
		return agyBusyInBackground(lines)
	}
	return "", false
}

// agy's status line ends with a count of background tasks once any has
// started: "auto · Gemini 4 Hydrogen · high · 1 task(s) · /tasks" (1.5.25).
// Only a non-zero count matches.
var agyBgTasks = regexp.MustCompile(`·\s+([1-9]\d*\s+task\(s\))\s+·\s+/tasks\s*$`)

// agyBusyInBackground reads only the status line below agy's last rule, so a
// transcript quoting it above the input box never counts (#165).
func agyBusyInBackground(lines []string) (string, bool) {
	for _, l := range footerLines(lines) {
		if m := agyBgTasks.FindStringSubmatch(l); m != nil {
			return m[1], true
		}
	}
	return "", false
}

var (
	// Claude Code's footer names running background work after a middle dot:
	//   "· 1 shell still running", "· 2 shells still running (↓ to view)",
	//   "· 2 local agents · ↓ to manage", "· 1 background task (↓ to view)",
	//   "· 1 shell, 1 monitor · ← 1 agent · ↓ to manage" (2.1.330).
	// Only non-zero counts match.
	claudeBgRunning = regexp.MustCompile(`·\s+([1-9]\d*\s+(?:background\s+|local\s+)?(?:shells?|agents?|tasks?)\s+still running)`)
	claudeBgCount   = regexp.MustCompile(`·\s+([1-9]\d*\s+(?:background\s+|local\s+)?(?:shells?|agents?|tasks?|monitors?))(?:,|\s+·|\s+\(|$)`)
	// "← 1 agent" alone is the key hint for Claude Code's agents view: 2.1.330
	// shows it on a fresh pane that was never prompted, and again once a
	// background agent has ended (#123). Only "↓ to manage" after it marks
	// an agent still at work.
	claudeBgManaged = regexp.MustCompile(`·\s+←\s+([1-9]\d*\s+agents?)\s+·\s+↓ to manage`)
)

const (
	codexUsageLimitPrefix = "■ You've hit your usage limit"
	usageLimitBottomLines = 15
)

// UsageLimit reports whether a pane's screen shows that the CLI hit its usage
// limit, returning the trimmed message line when hit. Only codex is detected
// for now; other kinds return false until their messages are known.
func UsageLimit(kind, screen string) (line string, hit bool) {
	if screen == "" || kind != "codex" {
		return "", false
	}
	for _, l := range bottomLines(strings.Split(screen, "\n"), usageLimitBottomLines) {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, codexUsageLimitPrefix) {
			return t, true
		}
	}
	return "", false
}

// claudeBusyInBackground reads only Claude Code's footer (the lines below the
// last horizontal rule, or the last two non-empty lines if no rule is shown),
// so a transcript quoting the footer text above the input box never counts.
func claudeBusyInBackground(lines []string) (string, bool) {
	footer := footerLines(lines)
	for _, l := range footer {
		if m := claudeBgRunning.FindStringSubmatch(l); m != nil {
			return m[1], true
		}
		if m := claudeBgCount.FindStringSubmatch(l); m != nil {
			return m[1], true
		}
		if m := claudeBgManaged.FindStringSubmatch(l); m != nil {
			return m[1], true
		}
	}
	return "", false
}

func footerLines(lines []string) []string {
	for i := len(lines) - 1; i >= 0; i-- {
		if isRule(lines[i]) {
			var out []string
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) != "" {
					out = append(out, lines[j])
				}
			}
			return out
		}
	}
	return bottomLines(lines, 2)
}
