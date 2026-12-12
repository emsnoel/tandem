#!/usr/bin/env bash
# tandem-handoff on a run.
#
# The run delivers its own prompts, so handoff only starts or continues it and
# ticks once. It must not send a prompt, reset the builder or write a legacy
# build record.
#
# Herdr and `tandem build` are stubbed and the start answer is scripted.
set -uo pipefail
. "$(cd "$(dirname "$0")" && pwd)/lib/records.sh"
ROOT_DIR=$(cd "$(dirname "$0")/.." && pwd)
HANDOFF="$ROOT_DIR/bin/tandem-handoff"

PASS=0; FAIL=0
ok()   { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }
has()   { case "$2" in *"$3"*) ok "$1" ;; *) nope "$1 (missing: $3)" ;; esac; }

command -v jq >/dev/null || { echo "need jq" >&2; exit 2; }
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
REPO="$TMP/repo"; RELAY="$REPO/.tandem-relay"
mkdir -p "$TMP/bin" "$REPO/docs/plans" "$RELAY"
git -C "$REPO" init -q
printf '.tandem-relay/\n' > "$REPO/.gitignore"
PLAN="$REPO/docs/plans/p.md"
printf '# Plan\n\n**Goal:** g.\n\n### Task 1: One\n\nDo one.\n' > "$PLAN"
write_builder "$RELAY"; write_bridge "$RELAY"
# A run needs a reviewer pane: the builder never reviews.
write_reviewer "$RELAY"

# A jq that fails: tandem-handoff asks tandem, so any jq call is a bug.
printf '#!/bin/sh\necho "jq was called: $*" >&2\nexit 99\n' > "$TMP/bin/jq"
printf '#!/usr/bin/env bash\nexit 0\n' > "$TMP/bin/herdr"
printf '#!/usr/bin/env bash\nexit 0\n' > "$TMP/bin/tandem-review"
cat > "$TMP/bin/tandem" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$CALLS"
case "$1" in
  paths)
    # `tandem paths names` for a main checkout with no pair.json.
    [ "$2" = names ] && { printf '%s\t%s\t%s\n' "${HERDR_PLANNER_NAME:-planner}" "${HERDR_BUILDER_NAME:-builder}" "${HERDR_REVIEWER_NAME:-reviewer}"; exit 0; }
    printf '%s\n' "$RELAY"; exit 0 ;;
    # root plans_dir check_command conventions_file builder_kind prompt_extra
  # task_input_budget context_limit review_delivery
  # acceptance_policy collaboration source invalid_manifest
  config)
    case "$2" in
      project) printf '%s\0' "$REPO" docs/plans ./check.sh "${PROJ_CONV-AGENTS.md}" codex "${PROJ_EXTRA:-}" 3000000 "${PROJ_CTX:-0}" "" "" "" stub "" ;;
      feature-review) printf '%s\n' "${PROJ_FEATURE-1}" ;;
      builder) printf '%s\0' "$(sed -n 's/.*"kind":"\([^"]*\)".*/\1/p' "$RELAY/builder.json")" auto ;;
    esac
    exit 0 ;;
  # The review gate refuses a pair with no reviewer before anything else.
  gate) [ -f "$RELAY/reviewer.json" ] && exit 0; printf 'no_reviewer\n'; exit 24 ;;
  build)
    case "$2" in
      # START_OUT and STATUS_OUT hold fields separated by "|", since an
      # environment variable cannot hold NUL.
      start) printf '%s' "$START_OUT" | tr '|' '\000'; [ -n "${START_ERR:-}" ] && printf '%s\n' "$START_ERR" >&2; exit "${START_RC:-0}" ;;
      tick)  printf '{"run_id":"r"}\n'; exit "${TICK_RC:-0}" ;;
      # What the run reports after its tick: state, pause_code, dispatch and
      # pause_reason. By default the first task was sent. The wait exits 23 at
      # its timeout with the last status.
      wait)
        out="${STATUS_OUT-running||sent||}"
        [ -n "${WAIT_ERR:-}" ] && { printf '%s\n' "$WAIT_ERR" >&2; exit 1; }
        printf '%s' "$out" | tr '|' '\000'
        case "$out" in "running||sent|"*) exit 0 ;; running*) exit 23 ;; esac
        exit 0 ;;
      status)
        sent='{"state":"running","tasks":[{"accepted":false,"attempts":[{"current":true,"dispatch":"sent"}]}]}'
        printf '%s\n' "${STATUS_OUT:-$sent}"; exit 0 ;;
    esac
    exit 0 ;;
esac
case "$1 $2" in
  "agent snapshot") printf '%%1\t%s\tidle\n' "$REPO"; exit 0 ;;
  "agent status")   printf 'idle\n'; exit 0 ;;
  "agent session")  printf 's1\n'; exit 0 ;;
  "agent reset")    printf 'reset\n'; exit 0 ;;
esac
exit 0
STUB
chmod +x "$TMP/bin/"*

CALLS="$TMP/calls"
# start_out FIELD...: build start's 14 fields, "|"-separated, empty past the
# ones given: engine run_id dry_run task total title brief ledger resumed
# replaced judge reviewer review_pending review_prompt.
start_out() {
  local out="" n=0 f
  for f in "$@"; do out="$out$f|"; n=$((n+1)); done
  while (( n < 14 )); do out="$out|"; n=$((n+1)); done
  printf '%s' "$out"
}
RUN=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
DURABLE=$(start_out durable "$RUN")
run() { # run <env assignments...> -- <handoff args...>
  local envs=()
  while [[ "$1" != -- ]]; do envs+=("$1"); shift; done; shift
  : > "$CALLS"
  OUT=$(env PATH="$TMP/bin:$PATH" HERDR_ENV=1 REPO="$REPO" RELAY="$RELAY" CALLS="$CALLS" "${envs[@]}" "$HANDOFF" "$PLAN" "$@" 2>&1); RC=$?
}

printf '\n== a durable start ==\n'
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" --
[ "$RC" -eq 0 ] && ok "a durable start exits 0 (rc $RC)" || nope "durable start rc $RC: $OUT"
grep -q '^build start .*--builder-kind codex' "$CALLS" && ok "start is told the builder kind" || nope "no --builder-kind ($(cat "$CALLS"))"
grep -q "^build tick --root $REPO" "$CALLS" && ok "the run gets its first tick" || nope "no tick ($(cat "$CALLS"))"
grep -qE '^agent (prompt|reset)|^build sent' "$CALLS" && nope "handoff sent, reset or recorded something itself ($(cat "$CALLS"))" || ok "handoff sends no prompt, resets nothing and writes no legacy record"
has "it names the run" "$OUT" "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

printf '\n== handoff waits for the first task to land ==\n'
status() { # status STATE PAUSE_CODE DISPATCH [REASON]
  printf '%s|%s|%s|%s|' "$1" "$2" "$3" "${4:-}"
}
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" STATUS_OUT="$(status running "" sent)" --
[ "$RC" -eq 0 ] && has "a task that was sent: the run started" "$OUT" "started for builder" || nope "sent: rc $RC: $OUT"
grep -q "^build wait --root $REPO --until sent" "$CALLS" && ok "it waits on the run for the task to land" || nope "no wait ($(cat "$CALLS"))"

REASON="builder's turn ended as soon as it started. Its pane shows:
There's an issue with the selected model (sonnet-5.5)."
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" STATUS_OUT="$(status paused dispatch_failed failed "$REASON")" --
[ "$RC" -eq 8 ] && ok "a task that could not be delivered exits 8" || nope "dispatch_failed: rc $RC: $OUT"
has "it shows why" "$OUT" "There's an issue with the selected model (sonnet-5.5)."
has "and the way on" "$OUT" "tandem build stop --root $REPO"
has "as a note with steps" "$OUT" "What to do:"
case "$OUT" in *"started for builder"*) nope "it still says the run started" ;; *) ok "and does not say the run started" ;; esac

run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" STATUS_OUT="$(status paused plan_changed pending)" --
[ "$RC" -eq 23 ] && has "a run that paused for another reason needs a person" "$OUT" "needs a person" || nope "other pause: rc $RC: $OUT"
has "and gets the note for its code" "$OUT" "the plan file changed after the run started."

run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" STATUS_OUT="$(status running "" pending)" TANDEM_DISPATCH_WAIT_S=2 --
[ "$RC" -eq 0 ] && has "a task still pending when the wait ends is not claimed" "$OUT" "not confirmed" || nope "pending: rc $RC: $OUT"
# One tick starts the run and the bridge drives it. More ticks here would hold
# the run's lease and starve the bridge.
[ "$(grep -c '^build tick' "$CALLS")" -eq 1 ] && ok "it ticks once and only polls while it waits" || nope "it ticked $(grep -c '^build tick' "$CALLS") times"
[ "$(grep -c '^build wait' "$CALLS")" -eq 1 ] && ok "and waits once, in the binary, not in a script loop" || nope "it waited $(grep -c '^build wait' "$CALLS") times ($(cat "$CALLS"))"

run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" STATUS_OUT="$(status stopping "" pending)" --
[ "$RC" -eq 0 ] && has "a run that is stopping returns at once" "$OUT" "is stopping." || nope "stopping: rc $RC: $OUT"
grep -q -- '--until-not running' "$CALLS" && ok "the wait is told to end on any state but running" || nope "no --until-not running ($(cat "$CALLS"))"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" STATUS_OUT="" WAIT_ERR="tandem build: no run in $RELAY" --
[ "$RC" -eq 0 ] && has "a wait that fails says it could not read the run" "$OUT" "could not read run aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa: tandem build: no run" || nope "wait error: rc $RC: $OUT"
case "$OUT" in *"not confirmed as sent"*) nope "a failed wait claimed a timeout" ;; *) ok "and does not claim the task timed out" ;; esac

printf '\n== a failing start or tick ==\n'
run TANDEM_BUILD_ENGINE=durable START_OUT="" START_RC=1 --
[ "$RC" -ne 0 ] && ok "a start that fails fails the handoff" || nope "start failure ignored"
grep -q '^build tick' "$CALLS" && nope "a run that did not start was ticked" || ok "and nothing is ticked"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" TICK_RC=3 --
[ "$RC" -eq 7 ] && ok "a first tick that fails exits 7: the run exists but nothing was delivered" || nope "tick failure rc $RC: $OUT"
has "and says the bridge or recover continues it" "$OUT" "tandem build recover"

run TANDEM_BUILD_ENGINE=durable START_OUT="" START_RC=1 START_ERR="tandem build: this relay cannot start a run" --
has "a refused start shows tandem build's own reason" "$OUT" "this relay cannot start a run"
has "and points at it, not at the install first" "$OUT" "the reason is above"

printf '\n== no engine setting ==\n'
run START_OUT="$DURABLE" --
grep -q '^build start .*--builder-kind codex' "$CALLS" && ok "with no setting a handoff starts a run and names the builder kind" || nope "no --builder-kind with no setting ($(cat "$CALLS"))"
grep -q "^build tick --root $REPO" "$CALLS" && ok "and gives it its first tick" || nope "no tick with no setting ($(cat "$CALLS"))"

printf '\n== a durable dry run ==\n'
run TANDEM_BUILD_ENGINE=durable START_OUT="$(start_out durable "" true)" -- --dry-run
[ "$RC" -eq 0 ] && ok "a durable dry run exits 0 (rc $RC)" || nope "durable dry run rc $RC: $OUT"
has "and says a run would start" "$OUT" "[dry-run] a run would start"
case "$OUT" in *install.sh*) nope "a durable dry run blamed the install: $OUT" ;; *) ok "and does not blame the install" ;; esac
grep -q '^build tick' "$CALLS" && nope "a dry run ticked the run" || ok "and ticks nothing"
run START_OUT="$(start_out durable "$RUN" true)" -- --continue --dry-run
[ "$RC" -eq 0 ] && has "a dry continue says the run would continue" "$OUT" "would continue" || nope "dry continue rc $RC: $OUT"
grep -q '^build tick' "$CALLS" && nope "a dry continue ticked the run" || ok "and ticks nothing"

printf '\n== the context limit ==\n'
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" -- --context-limit 20000
[ "$RC" -eq 0 ] && grep -q '^build start .*--context-limit 20000' "$CALLS" && ok "--context-limit reaches a durable start" || nope "flag: rc $RC $OUT ($(cat "$CALLS"))"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" PROJ_CTX=15000 --
grep -q '^build start .*--context-limit 15000' "$CALLS" && ok "context_limit in .tandem.json reaches it too" || nope "project key ($(cat "$CALLS"))"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" PROJ_CTX=15000 -- --context-limit 30000
grep -q '^build start .*--context-limit 30000' "$CALLS" && ! grep -q -- '--context-limit 15000' "$CALLS" && ok "the flag wins over the project setting" || nope "precedence ($(cat "$CALLS"))"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" --
grep '^build start' "$CALLS" | grep -q -- '--context-limit' && nope "an unset limit was passed ($(cat "$CALLS"))" || ok "with neither, start keeps its own default"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" -- --context-limit lots
[ "$RC" -ne 0 ] && has "a limit that is not a number is refused" "$OUT" "--context-limit" || nope "bad limit rc $RC"
grep -q '^build start' "$CALLS" && nope "and start was still called" || ok "before anything starts"
run TANDEM_BUILD_ENGINE=durable START_OUT="" START_RC=23 START_ERR="tandem build: mandatory context too large: 1 of 2 tasks do not fit" --
[ "$RC" -eq 23 ] && has "a start refused for size says no run was started" "$OUT" "no run was started" || nope "size refusal rc $RC: $OUT"
case "$OUT" in *"was created but is paused"*) nope "it claims a run was created: $OUT" ;; *) ok "and does not claim a run exists" ;; esac
has "and names both ways to raise the limit" "$OUT" "context_limit in .tandem.json"

printf '\n== continuing ==\n'
run START_OUT="$(start_out "" "$RUN")" -- --continue
[ "$RC" -eq 0 ] && ok "--continue on a run exits 0" || nope "continue rc $RC: $OUT"
grep -q '^build start .*--resume-only' "$CALLS" && ok "continue asks start to resume only" || nope "no --resume-only"
grep -q '^build tick' "$CALLS" && ok "and ticks" || nope "no tick on continue"

run START_OUT="$(start_out "" "$RUN")" START_RC=23 -- --continue
[ "$RC" -eq 23 ] && has "a paused run is reported as needing a person, not as nothing to continue" "$OUT" "needs a person" || nope "paused continue: rc $RC: $OUT"
grep -q '^build tick' "$CALLS" && nope "a paused run was ticked by handoff" || ok "and handoff does not tick it"

run TANDEM_BUILD_ENGINE=durable START_OUT="$(start_out "" "$RUN")" START_RC=23 --
[ "$RC" -eq 23 ] && has "a start that paused at a gate says so, not 're-run install.sh'" "$OUT" "needs a person" || nope "paused start: rc $RC: $OUT"
case "$OUT" in *install.sh*) nope "a paused start blamed the install" ;; *) ok "and does not blame the install" ;; esac
has "and says the run was created, since the fields carry its id" "$OUT" "was created but is paused"

printf '\n== a reviewer pane ==\n'
rm -f "$RELAY/reviewer.json"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" --
[ "$RC" -eq 24 ] && ok "a durable handoff with no reviewer is refused (rc $RC)" || nope "no reviewer: rc $RC: $OUT"
has "and the refusal says the builder never reviews" "$OUT" "the builder never reviews"
grep -q '^build start' "$CALLS" && nope "a run was started with no reviewer ($(cat "$CALLS"))" || ok "and no run is created"
[ -e "$RELAY/active-run.json" ] && nope "a refused handoff left a run marker in $RELAY" || ok "and no marker is written"
# The start refuses a half-written reviewer.json with 23 and the remedy, and
# handoff ticks nothing.
printf '{"kind":"claude"}\n' > "$RELAY/reviewer.json"
run TANDEM_BUILD_ENGINE=durable START_OUT="" START_RC=23 \
  START_ERR="tandem build start: the reviewer record cannot be read or names no reviewer kind and name: $RELAY/reviewer.json. Re-pair with a reviewer: declare a \"reviewer\" block in .tandem.json and re-run tandem-pair, or run tandem-pair --reviewer KIND" --
[ "$RC" -eq 23 ] && has "a reviewer.json with no name is refused with the remedy" "$OUT" "tandem-pair --reviewer KIND" || nope "half-written reviewer.json: rc $RC: $OUT"
has "and the refusal says nothing was sent" "$OUT" "Nothing was sent"
grep -q '^build tick' "$CALLS" && nope "a run was ticked from a half-written reviewer.json ($(cat "$CALLS"))" || ok "and no run is ticked"
case "$OUT" in *install.sh*) nope "a reviewer refusal blamed the install: $OUT" ;; *) ok "and does not blame the install" ;; esac
write_reviewer "$RELAY"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" --
grep '^build start' "$CALLS" | grep -q -- '--reviewer' && nope "handoff read reviewer.json itself and passed --reviewer ($(cat "$CALLS"))" \
  || ok "a durable start reads the recorded reviewer pane itself"

printf '\n== project settings for the task prompt ==\n'
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" PROJ_CONV=STYLE.md PROJ_EXTRA='Keep it short.' --
grep '^build start' "$CALLS" | grep -q -- '--conventions-file STYLE.md' && ok "start is given the conventions file" || nope "no --conventions-file ($(cat "$CALLS"))"
grep '^build start' "$CALLS" | grep -q -- '--prompt-extra Keep it short.' && ok "and prompt_extra" || nope "no --prompt-extra ($(cat "$CALLS"))"
grep -qE '^build start .* --feature-review( |$)' "$CALLS" && ok "feature review is enabled by default" || nope "no --feature-review ($(cat "$CALLS"))"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" PROJ_FEATURE=0 --
grep -q '^build start ' "$CALLS" && ! grep -qE '^build start .* --feature-review( |$)' "$CALLS" \
  && ok "disabled feature review is omitted" || nope "unexpected start arguments ($(cat "$CALLS"))"
run TANDEM_BUILD_ENGINE=durable START_OUT="$DURABLE" PROJ_CONV= --
grep '^build start' "$CALLS" | grep -qE -- '--conventions-file|--prompt-extra|--ruling' && nope "unset settings were passed ($(cat "$CALLS"))" || ok "unset settings are not passed"

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
