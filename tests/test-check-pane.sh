#!/usr/bin/env bash
# The check pane (issue #134): bin/lib/check-pane.sh opens a pane that follows a
# running check's log, relabels and closes it, and the bridge starts and stops
# the watcher that drives it. tandem-unpair closes the pane too.
#
# Hermetic: tandem and herdr are stubs that log their argv.
set -uo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)

PASS=0; FAIL=0
ok()   { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }
eq()   { if [ "$2" = "$3" ]; then ok "$1"; else nope "$1 (got '$2', want '$3')"; fi; }
logged()   { if grep -qxF -- "$2" "$CALLS"; then ok "$1"; else nope "$1 (no line: $2)"; sed 's/^/       | /' "$CALLS"; fi; }
unlogged() { if grep -qF -- "$2" "$CALLS"; then nope "$1 (found: $2)"; else ok "$1"; fi; }
# count NAME TEXT WANT: how many CALLS lines start with TEXT.
count() { eq "$1" "$(grep -c -- "^$2" "$CALLS")" "$3"; }

TMP=$(mktemp -d); trap 'kill $(jobs -p) 2>/dev/null; rm -rf "$TMP"' EXIT
mkdir -p "$TMP/bin"
CALLS="$TMP/calls"; export CALLS; : > "$CALLS"
(cd "$ROOT" && go build -o "$TMP/tandem-real" ./cmd/tandem) || { echo "could not build tandem" >&2; exit 2; }
export TANDEM_REAL="$TMP/tandem-real"

# `pane split` answers with a new id each time. SPLIT_FAIL makes it fail.
cat > "$TMP/bin/tandem" <<'STUB'
#!/usr/bin/env bash
case "$1 $2" in
  "relay read"|"paths names") exec "$TANDEM_REAL" "$@" ;;
  "state active-run") exit 0 ;;
esac
printf '%s\n' "$*" >> "$CALLS"
case "$1 $2" in
  "agent snapshot") printf 'w1:%s\t/repo\tidle\n' "$3" ;;
  "pane split")
    [ -z "${SPLIT_FAIL:-}" ] || exit 1
    n=$(cat "$CALLS.n" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$CALLS.n"
    printf 'chk%s\n' "$n" ;;
esac
exit 0
STUB
cat > "$TMP/bin/herdr" <<'STUB'
#!/usr/bin/env bash
printf 'herdr %s\n' "$*" >> "$CALLS"
exit 0
STUB
chmod +x "$TMP/bin/tandem" "$TMP/bin/herdr"
export PATH="$TMP/bin:$PATH"

MAILBOX="$TMP/relay"; export MAILBOX
mkdir -p "$MAILBOX"
BUILDER_NAME=builder; REVIEWER_NAME=reviewer; export BUILDER_NAME REVIEWER_NAME
# shellcheck source=../bin/lib/pane-activity.sh
. "$ROOT/bin/lib/pane-activity.sh"
# shellcheck source=../bin/lib/check-pane.sh
. "$ROOT/bin/lib/check-pane.sh"

# running LOG NUM AGE [KIND] [ATTEMPT]: a check started AGE seconds ago.
running() {
  local started=$(( ($(date +%s) - $3) * 1000 )) kind="${4:-task}" attempt="${5:-1}" n="$2"
  [ "$kind" = task ] || n=0
  printf '{"kind":"%s","attempt_id":"a1","task_id":"doctor-autonomy","command":"./tests/run.sh \\u0026\\u0026 true","log_path":"%s","task_number":%s,"task_count":4,"attempt":%s,"started_ms":%s}\n' \
    "$kind" "$1" "$n" "$attempt" "$started" > "$MAILBOX/check-running.json"
}
# finished LOG true|false: the check ended.
finished() {
  rm -f "$MAILBOX/check-running.json"
  printf '{"kind":"task","attempt_id":"a1","log_path":"%s","passed":%s,"exit_code":0,"elapsed_ms":9,"finished_ms":1}\n' "$1" "$2" > "$MAILBOX/check-last.json"
}
reset() { rm -rf "$MAILBOX"; mkdir -p "$MAILBOX"; : > "$CALLS"; rm -f "$CALLS.n"; }

echo "--- opening ---"
reset; running /tmp/job1.log 2 10
sync_check_pane
logged "the pane splits below the reviewer's" "pane split w1:reviewer --direction down --ratio 0.5 --no-focus"
logged "its label names the task" "pane rename chk1 tandem: checking task 2/4 · doctor-autonomy"
if grep -q "^herdr pane run chk1 .*tail -n 60 -F '/tmp/job1.log'" "$CALLS" \
   && grep -q "handback for task 2 of 4 (doctor-autonomy), attempt 1. The review starts if it passes.'; tail" "$CALLS"; then
  ok "it runs a header, then follows the log"
else nope "the pane's command is wrong"; cat "$CALLS"; fi
grep -q '^pane=chk1$' "$MAILBOX/check-pane" && grep -q '^log=/tmp/job1.log$' "$MAILBOX/check-pane" \
  && ok "the pane id and log are recorded" || nope "the record is wrong: $(cat "$MAILBOX/check-pane" 2>/dev/null)"
: > "$CALLS"; sync_check_pane
count "a second pass opens no second pane" "pane split" 0

reset; running /tmp/job1.log 2 2
sync_check_pane
count "a check younger than 5 s has no pane" "pane split" 0

reset; running /tmp/job1.log 2 10 task 3
sync_check_pane
logged "a repair names its attempt" "pane rename chk1 tandem: checking task 2/4 · doctor-autonomy · repair 3"

reset; running /tmp/base.log 0 10 baseline
sync_check_pane
logged "a baseline check is labelled as one" "pane rename chk1 tandem: baseline check"

reset; running /tmp/job1.log 2 10
REVIEWER_NAME="bad name" sync_check_pane
logged "with no reviewer pane the builder's is split" "pane split w1:builder --direction down --ratio 0.5 --no-focus"

reset; running /tmp/job1.log 2 10
SPLIT_FAIL=1 sync_check_pane; rc=$?
eq "a refused split fails nothing" "$rc" 0
[ ! -e "$MAILBOX/check-pane" ] && ok "and records no pane" || nope "a failed split was recorded"

echo "--- closing ---"
reset; running /tmp/job1.log 2 10; sync_check_pane
finished /tmp/job1.log true; : > "$CALLS"; sync_check_pane
logged "a pass relabels the pane" "pane rename chk1 tandem: task 2/4 check passed · review next"
unlogged "and leaves it open for now" "pane close"
sleep 6; sync_check_pane
logged "5 s later the pane closes" "pane close chk1"
[ ! -e "$MAILBOX/check-pane" ] && ok "and the record goes" || nope "the record stayed"

reset; running /tmp/job1.log 2 10; sync_check_pane
finished /tmp/job1.log false; : > "$CALLS"; sync_check_pane
logged "a failure relabels the pane" "pane rename chk1 tandem: task 2/4 check FAILED"
sleep 6; sync_check_pane
unlogged "and keeps it open" "pane close"
running /tmp/job2.log 2 10; sync_check_pane
logged "the repair's check closes the failed pane" "pane close chk1"
logged "and opens its own" "pane rename chk2 tandem: checking task 2/4 · doctor-autonomy"
grep -q '^pane=chk2$' "$MAILBOX/check-pane" && ok "the new pane is the one recorded" || nope "the record is wrong"

echo "--- off ---"
reset; running /tmp/job1.log 2 10
HERDR_CHECK_PANE=off sync_check_pane
count "HERDR_CHECK_PANE=off opens no pane" "pane split" 0

echo "--- the watcher ---"
reset; running /tmp/job1.log 2 10
sleep 300 & STAND=$!
check_watch_loop "$STAND" & LOOP=$!
sleep 2
count "the watcher opens the pane within 2 s" "pane split" 1
logged "and shows checking on the builder" "pane report-metadata w1:builder --source tandem --token activity=task 2/4 · checking"
kill "$STAND"; wait "$STAND" 2>/dev/null
for _ in 1 2 3 4 5 6; do kill -0 "$LOOP" 2>/dev/null || break; sleep 0.5; done
kill -0 "$LOOP" 2>/dev/null && { nope "the watcher outlived its bridge"; kill "$LOOP"; } || ok "the watcher exits when its bridge pid does"

reset; running /tmp/job1.log 2 10
HERDR_CHECK_PANE=off check_watch_loop "$$" & LOOP=$!
sleep 1.5
kill "$LOOP" 2>/dev/null; wait "$LOOP" 2>/dev/null
count "with the pane off no pane opens" "pane split" 0
logged "but the builder still shows checking" "pane report-metadata w1:builder --source tandem --token activity=task 2/4 · checking"

echo "--- the bridge ---"
reset
MB="$TMP/repo/.tandem-relay"; mkdir -p "$MB/q"
running() { :; }
HERDR_ENV=1 "$ROOT/bin/tandem-bridge" --mailbox "$MB" --once >/dev/null 2>&1
sleep 0.5
[ ! -e "$MB/check-watch.pid" ] && ok "the exit trap removes check-watch.pid" || nope "check-watch.pid stayed"
if pgrep -f "tandem-bridge --mailbox $MB" >/dev/null; then nope "the watcher outlived the bridge's trap"; pkill -f "tandem-bridge --mailbox $MB"; else ok "and stops the watcher"; fi

echo "--- unpair ---"
UNPAIR_CLOSE="$ROOT/bin/lib/unpair-close.sh"
reset; printf 'pane=chk7\nlog=/tmp/x.log\n' > "$MAILBOX/check-pane"
( info() { :; }; BUILDER_PANE=""; REVIEWER_PANE=""; . "$UNPAIR_CLOSE"; close_panes )
logged "unpair closes the recorded check pane" "pane close chk7"
[ ! -e "$MAILBOX/check-pane" ] && ok "and removes the record" || nope "the record stayed"
: > "$CALLS"; reset
( info() { :; }; BUILDER_PANE=""; REVIEWER_PANE=""; . "$UNPAIR_CLOSE"; close_panes )
unlogged "with no check pane it closes none" "pane close"

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
