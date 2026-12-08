#!/usr/bin/env bash
# The quiet pauses reach the planner pane through the real bridge. Each case
# runs one bridge that stays up, as a real pair has, because a bridge recovers
# when it starts and that restarts the silence clock. The window is 10 minutes
# (controller.SilenceWindow); TANDEM_SILENCE_WINDOW_MS shortens it to 3 seconds.
#   - a builder that starts and goes idle gets one note, and a late handback goes on;
#   - a handback the tree keeps from applying still pauses with one note;
#   - a builder held at a dialog gets one note, and a recover after the dialog goes on;
#   - a builder held by background work gets one note, and a recover after it ends applies its handback;
#   - a builder idle with no handback is reminded once, then the planner gets one note.
set -uo pipefail
. "$(cd "$(dirname "$0")" && pwd)/lib/note-cases.sh"

printf '== a builder that starts and goes idle: builder_silent ==\n'
SILENCE_MS=3000; new_case silent true
start_turn
fake_set_state idle
bridge_up
sleep 1
[ "$(sent_to planner)" = 0 ] && ok "nothing is said inside the window" || nope "early note"
for _ in $(seq 1 60); do [ "$(sent_to planner)" = 0 ] || break; sleep 0.5; done
[ "$(state)" = paused/builder_silent ] && ok "the run pauses builder_silent after the window" || nope "state $(state)"
[ "$(sent_to builder)" = 1 ] && ok "nothing more is typed to the builder" || nope "builder prompts: $(sent_to builder)"
NOTE=$(last_note)
has "it says what happened" "$NOTE" "stopped: the builder started this task, then went idle without handing anything back."
has "it gives the window the run used" "$NOTE" "The builder's pane stayed idle in the same turn for 3 seconds."
has "it gives the causes" "$NOTE" "A provider failure, an expired login, used-up quota or a turn that ended early can do this."
has "it names the builder pane" "$NOTE" "Builder pane: builder"
has "and tells the planner to look at that pane" "$NOTE" "Look at the builder pane builder."
has "it says a handback continues the run" "$NOTE" "A handback continues the run by itself."
has "it gives the way to carry on" "$NOTE" "tandem build recover --root"
has "it says a stuck handback's reason is in the bridge log" "$NOTE" "the bridge log says why"
has "and prints the real log path" "$NOTE" "grep -F 'busy:' $R/.tandem-relay/bridge.log"
has "it gives the restart route" "$NOTE" "tandem state archive --run"
has "with the git status step" "$NOTE" "check git status before you hand off"
has "that starts again at task 1" "$NOTE" "The run starts again at task 1."
sleep 3
[ "$(sent_to planner)" = 1 ] && ok "the planner got one note, never repeated" || nope "notes: $(sent_to planner)"
# The fake shares one status across panes, so typing the note moved the builder too.
fake_set_state idle
printf 'work\n' > "$R/file1.txt"; printf 'done\n' > "$TMP/report.md"
td build event new --root "$R" --kind builder_submitted "${IDENT[@]}" --payload "$TMP/report.md" >/dev/null 2>&1
for _ in $(seq 1 40); do [ "$(sent_to reviewer)" = 0 ] || break; sleep 0.5; done
[ "$(state)" = running/ ] && ok "a late handback continues the run" || nope "state $(state)"
[ "$(sent_to reviewer)" = 1 ] && ok "and the task goes on to its review" || nope "reviewer prompts: $(sent_to reviewer)"
[ "$(sent_to planner)" = 1 ] && ok "and says nothing more to the planner" || nope "notes: $(sent_to planner)"
stop_driver
SILENCE_MS=""

printf '\n== a handback the tree keeps from applying: builder_silent ==\n'
# An untracked nested repository cannot be captured exactly, so every tick fails
# as busy. The run still pauses, and the planner hears of it once.
SILENCE_MS=3000; new_case stuck true
start_turn
fake_set_state idle
mkdir "$R/nested" && git -C "$R/nested" init -q
printf 'work\n' > "$R/file1.txt"; printf 'done\n' > "$TMP/report.md"
td build event new --root "$R" --kind builder_submitted "${IDENT[@]}" --payload "$TMP/report.md" >/dev/null 2>&1
bridge_up
for _ in $(seq 1 60); do [ "$(sent_to planner)" = 0 ] || break; sleep 0.5; done
[ "$(state)" = paused/builder_silent ] && ok "the run pauses builder_silent while every tick fails" || nope "state $(state)"
NOTE=$(last_note)
has "it names the builder pane" "$NOTE" "Builder pane: builder"
has "it points to the bridge log" "$NOTE" "grep -F 'cannot be captured exactly' $R/.tandem-relay/bridge.log"
grep -qs 'cannot be captured exactly' "$TMP/bridge.log" "$R/.tandem-relay/bridge.log" && ok "and the log says why" || nope "no reason in the bridge log"
sleep 3
[ "$(sent_to planner)" = 1 ] && ok "the planner got one note, never repeated" || nope "notes: $(sent_to planner)"
fake_set_state idle
rm -rf "$R/nested"
for _ in $(seq 1 40); do [ "$(sent_to reviewer)" = 0 ] || break; sleep 0.5; done
[ "$(state)" = running/ ] && ok "a fixed tree lets the handback apply and the run continue" || nope "state $(state)"
[ "$(sent_to reviewer)" = 1 ] && ok "and the task goes on to its review" || nope "reviewer prompts: $(sent_to reviewer)"
stop_driver
SILENCE_MS=""

printf '\n== a builder waiting on a dialog: builder_blocked ==\n'
# Herdr reports a pane at an approval or question dialog as blocked. The fake
# keeps a blocked pane blocked, whatever is typed elsewhere.
SILENCE_MS=3000; new_case blocked true
start_turn
fake_set_state blocked
RUN=$(td build status --root "$R" --json | jq -r .run_id)
bridge_up
sleep 1
[ "$(sent_to planner)" = 0 ] && ok "nothing is said inside the window" || nope "early note"
for _ in $(seq 1 60); do [ "$(sent_to planner)" = 0 ] || break; sleep 0.5; done
[ "$(state)" = paused/builder_blocked ] && ok "the run pauses builder_blocked after the window" || nope "state $(state)"
[ "$(sent_to builder)" = 1 ] && ok "nothing is typed into the builder pane" || nope "builder prompts: $(sent_to builder)"
NOTE=$(last_note)
has "it says the builder waits on a dialog" "$NOTE" "stopped: the builder is waiting on an approval or question dialog in its pane."
has "it gives the window the run used" "$NOTE" "The builder's pane stayed blocked at a dialog for 3 seconds."
has "it names the builder pane" "$NOTE" "Builder pane: builder"
has "it says to answer the dialog in the pane" "$NOTE" "Answer the dialog in that pane yourself."
has "it gives the recover that continues the run" "$NOTE" "tandem state recover --run $RUN --root $R"
sleep 3
[ "$(sent_to planner)" = 1 ] && ok "the planner got one note, never repeated" || nope "notes: $(sent_to planner)"
td state recover --run "$RUN" --root "$R" >/dev/null 2>"$TMP/err"
[ "$(state)" = paused/builder_blocked ] && ok "a recover while the dialog is up keeps the pause" || nope "state $(state): $(cat "$TMP/err")"
# The owner answers the dialog and the builder works again.
fake_set_state working
td state recover --run "$RUN" --root "$R" >/dev/null 2>"$TMP/err"
[ "$(state)" = running/ ] && ok "the note's recover continues the run once the dialog is answered" || nope "state $(state): $(cat "$TMP/err")"
stop_driver
SILENCE_MS=""

printf '\n== a builder held open by background work: builder_background ==\n'
# Claude shows a running background shell in its footer while Herdr reports
# idle (#156). Its handback waits in the queue until the background shell ends.
SILENCE_MS=3000; new_case background true claude
start_turn
fake_set_state idle
cp "$ROOT_DIR/internal/agent/testdata/screens/claude-background-shell.txt" "$FAKE/pane.builder"
printf 'work\n' > "$R/file1.txt"; printf 'done\n' > "$TMP/report.md"
td build event new --root "$R" --kind builder_submitted "${IDENT[@]}" --payload "$TMP/report.md" >/dev/null 2>&1
bridge_up
sleep 1
[ "$(sent_to planner)" = 0 ] && ok "nothing is said inside the window" || nope "early note"
for _ in $(seq 1 60); do [ "$(sent_to planner)" = 0 ] || break; sleep 0.5; done
[ "$(state)" = paused/builder_background ] && ok "the run pauses builder_background after the window" || nope "state $(state)"
[ "$(sent_to builder)" = 1 ] && ok "nothing is typed into the builder pane" || nope "builder prompts: $(sent_to builder)"
NOTE=$(last_note)
has "it says background work holds the turn open" "$NOTE" "stopped: the builder's turn is held open by background work it started, so its handback is not applied."
has "it gives the window the run used" "$NOTE" "The builder's pane stayed held open by background work for 3 seconds."
has "it names the builder pane" "$NOTE" "Builder pane: builder"
has "it points to the builder pane's footer" "$NOTE" "Look at the builder pane builder's footer for the running shell or task."
has "it says to end the background work in the pane" "$NOTE" "End the running shell or task in that pane yourself."
has "it gives the recover that continues the run" "$NOTE" "tandem build recover --root $R"
has "it says the held handback applies on the next pass" "$NOTE" "the held handback is applied on the next pass."
sleep 3
[ "$(sent_to planner)" = 1 ] && ok "the planner got one note, never repeated" || nope "notes: $(sent_to planner)"
stop_driver
# Typing the note to planner moved the shared fake status to working; set it back to idle.
fake_set_state idle
td build recover --root "$R" >/dev/null 2>"$TMP/err"
[ "$(state)" = paused/builder_background ] && ok "a recover while background work runs keeps the pause" || nope "state $(state): $(cat "$TMP/err")"
rm -f "$FAKE/pane.builder"
td build recover --root "$R" >/dev/null 2>"$TMP/err"
[ "$(state)" = running/ ] && ok "recover continues the run once background work ends" || nope "state $(state): $(cat "$TMP/err")"
[ "$(sent_to reviewer)" = 1 ] && ok "and the held handback is applied and moves to review" || nope "reviewer prompts: $(sent_to reviewer)"
SILENCE_MS=""

printf '\n== a builder that goes idle without handing back: reminded, then builder_silent ==\n'
# Its handback never ran (#90). TANDEM_REMIND_WINDOW_MS shortens the 2 minute
# remind window to 2 seconds, inside a silence window the case never reaches.
SILENCE_MS=600000; REMIND_MS=2000; new_case remind true
start_turn
fake_set_state idle
bridge_up
sleep 1
[ "$(sent_to builder)" = 1 ] && ok "nothing is typed inside the window" || nope "builder prompts: $(sent_to builder)"
for _ in $(seq 1 60); do [ "$(sent_to builder)" = 1 ] || break; sleep 0.5; done
[ "$(sent_to builder)" = 2 ] && ok "the idle builder is reminded" || nope "builder prompts: $(sent_to builder)"
N=$(grep -n "^builder$TAB" "$FAKE/prompts" | tail -1 | cut -d: -f1)
REMINDER=$(cat "$FAKE/prompt.$N.txt" 2>/dev/null)
has "the reminder says no handback came" "$REMINDER" "Tandem has no handback from you for task 1"
has "it repeats the handback command" "$REMINDER" "tandem-handback --root "
has "for the task prompt's attempt" "$REMINDER" "--attempt ${IDENT[3]} --job ${IDENT[5]} --effect ${IDENT[7]} --nonce ${IDENT[9]} --report <file>"
has "it says to run it in the foreground" "$REMINDER" "in the foreground"
has "and to write the report with a file-write tool" "$REMINDER" "with your file-write tool, never through cat or a heredoc"
[ "$(sent_to planner)" = 0 ] && ok "the planner hears nothing yet" || nope "early note"
[ "$(state)" = running/ ] && ok "the run keeps running" || nope "state $(state)"
# The builder answers the reminder and ends its turn with nothing handed back.
sleep 1.5; fake_set_state idle
for _ in $(seq 1 60); do [ "$(sent_to planner)" = 0 ] || break; sleep 0.5; done
[ "$(state)" = paused/builder_silent ] && ok "the run pauses builder_silent a window later" || nope "state $(state)"
NOTE=$(last_note)
has "the note says the builder was reminded" "$NOTE" "Tandem reminded the builder to hand back, and its pane then stayed idle for 2 seconds."
has "and names the builder pane" "$NOTE" "Builder pane: builder"
sleep 3
[ "$(sent_to builder)" = 2 ] && ok "the builder is reminded once, never again" || nope "builder prompts: $(sent_to builder)"
[ "$(sent_to planner)" = 1 ] && ok "the planner got one note" || nope "notes: $(sent_to planner)"
stop_driver
SILENCE_MS=""; REMIND_MS=""

printf '\ntests/test-pause-note-quiet: passed %d, failed %d\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
