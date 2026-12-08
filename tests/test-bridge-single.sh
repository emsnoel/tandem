#!/usr/bin/env bash
# One tandem-bridge per mailbox. Two bridges on one relay would each tell the
# planner about the same pause.
#
#   - a second start on the same mailbox refuses, and the first keeps running;
#   - a bridge waiting for events shows as one process, not two;
#   - a pid file left by a bridge that is gone is taken over;
#   - tandem-pair's start_bridge reuses a running bridge and records a new one.
#
# A fake Herdr and its event socket stand in for Herdr. Every bridge started
# here is stopped by its pid, with its children, when the test ends.
set -uo pipefail
ROOT_DIR=$(cd "$(dirname "$0")/.." && pwd)

PASS=0; FAIL=0
ok()   { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }
has()  { case "$2" in *"$3"*) ok "$1" ;; *) nope "$1 (missing: $3): $2" ;; esac; }

TMP=$(mktemp -d)
STARTED=""
stop_all() {
  local p
  for p in $STARTED $(cat "$MB/bridge.pid" 2>/dev/null); do
    pkill -P "$p" 2>/dev/null; kill "$p" 2>/dev/null
  done
  for p in $STARTED; do wait "$p" 2>/dev/null; done
}
trap 'stop_all; rm -rf "$TMP"' EXIT
(cd "$ROOT_DIR" && go build -o "$TMP/bin/tandem" ./cmd/tandem) || { echo "could not build tandem"; exit 1; }
. "$ROOT_DIR/tests/lib/fake-herdr.sh"
. "$ROOT_DIR/tests/lib/fake-socket.sh"
FAKE="$TMP/fake"
fake_herdr_install "$TMP/bin" "$FAKE"
FAKE="$FAKE" PATH="$TMP/bin:$PATH" fake_socket_start "$TMP" || exit 1

R="$TMP/repo"; MB="$R/.tandem-relay"
mkdir -p "$MB"; git -C "$R" init -q
BENV=(env PATH="$TMP/bin:$ROOT_DIR/bin:/usr/bin:/bin" FAKE="$FAKE" REPO="$R" HERDR_ENV=1 HERDR_BRIDGE_BACKSTOP_SECONDS=30)

# bridge: start a looping bridge on the mailbox in the background; BPID is its pid.
bridge() {
  "${BENV[@]}" "$ROOT_DIR/bin/tandem-bridge" --mailbox "$MB" --planner planner >>"$TMP/bridge.$1.log" 2>&1 &
  BPID=$!; STARTED="$STARTED $BPID"
}
# ready: wait up to 30 s for the bridge's ready file. A bridge runs several
# tandem commands before it is ready, and on a busy macOS CI runner the first
# runs of a freshly built binary have taken longer than 5 s.
ready() { local i; for i in $(seq 1 300); do [ -f "$MB/bridge.ready" ] && return 0; sleep 0.1; done; return 1; }
# exits_within PID [SECONDS]: the process ends within SECONDS (default 5).
exits_within() {
  local i n=$(( ${2:-5} * 10 ))
  for i in $(seq 1 "$n"); do kill -0 "$1" 2>/dev/null || return 0; sleep 0.1; done
  return 1
}
# bridges: processes whose command line is a bridge on this mailbox. The
# check watcher is a forked copy of the bridge, so it shows the same command
# line. Its pid is in check-watch.pid and it is not a second bridge.
bridges() {
  local w; w=$(cat "$MB/check-watch.pid" 2>/dev/null)
  pgrep -f "tandem-bridge --mailbox $MB" | grep -vx "${w:-0}" | wc -l | tr -d ' '
}

printf '== a second start on the same mailbox ==\n'
bridge first; FIRST=$BPID
ready && ok "the first bridge starts" || nope "the first bridge is not ready: $(cat "$TMP/bridge.first.log")"
[ "$(cat "$MB/bridge.pid" 2>/dev/null)" = "$FIRST" ] && ok "it records its own pid" || nope "bridge.pid: $(cat "$MB/bridge.pid" 2>/dev/null), want $FIRST"
bridge second; SECOND=$BPID
if exits_within "$SECOND"; then
  wait "$SECOND"; rc=$?
  [ "$rc" -ne 0 ] && ok "the second refuses with a non-zero exit" || nope "the second exited 0"
else
  nope "the second bridge kept running"
  pkill -P "$SECOND" 2>/dev/null; kill "$SECOND" 2>/dev/null
fi
has "and says which bridge already watches the mailbox" "$(cat "$TMP/bridge.second.log")" "another tandem-bridge (pid $FIRST) already watches"
kill -0 "$FIRST" 2>/dev/null && ok "the first keeps running" || nope "the first bridge stopped"
[ "$(cat "$MB/bridge.pid" 2>/dev/null)" = "$FIRST" ] && ok "and still owns the pid file" || nope "bridge.pid: $(cat "$MB/bridge.pid" 2>/dev/null)"

printf '\n== a waiting bridge is one process ==\n'
# The wait runs `tandem agent watch` in a command substitution. Without exec,
# bash 3.2 forks a copy of the bridge to run it, which ps shows as a second
# bridge on the same mailbox.
sleep 1
n=0; for _ in 1 2 3 4 5; do [ "$(bridges)" = 1 ] && n=$((n+1)); sleep 0.3; done
[ "$n" = 5 ] && ok "ps shows one bridge on the mailbox" || nope "ps showed more than one bridge in $((5-n)) of 5 looks: $(pgrep -fl "tandem-bridge --mailbox $MB"; cat "$MB/check-watch.pid" 2>/dev/null)"

printf '\n== a pid file left by a bridge that is gone ==\n'
pkill -P "$FIRST" 2>/dev/null; kill "$FIRST" 2>/dev/null; wait "$FIRST" 2>/dev/null
[ ! -e "$MB/bridge.pid" ] && ok "a stopped bridge removes its pid file" || nope "bridge.pid: $(cat "$MB/bridge.pid" 2>/dev/null)"
has "and logs that it stopped" "$(cat "$TMP/bridge.first.log")" "tandem-bridge: stopped"
# A bridge killed with no chance to clean up, as by SIGKILL, leaves its pid.
printf '%s\n' "$FIRST" > "$MB/bridge.pid"
rm -f "$MB/bridge.ready"
bridge third; THIRD=$BPID
ready && kill -0 "$THIRD" 2>/dev/null && ok "a new bridge starts over a dead pid" || nope "the new bridge did not start: $(cat "$TMP/bridge.third.log")"
[ "$(cat "$MB/bridge.pid" 2>/dev/null)" = "$THIRD" ] && ok "and takes the pid file" || nope "bridge.pid: $(cat "$MB/bridge.pid" 2>/dev/null), want $THIRD"
pkill -P "$THIRD" 2>/dev/null; kill "$THIRD" 2>/dev/null; wait "$THIRD" 2>/dev/null

printf '\n== a bridge that ends by itself gives the mailbox back ==\n'
"${BENV[@]}" "$ROOT_DIR/bin/tandem-bridge" --mailbox "$MB" --planner planner --once >>"$TMP/bridge.once.log" 2>&1
[ ! -e "$MB/bridge.pid" ] && ok "--once removes its pid file" || nope "bridge.pid left: $(cat "$MB/bridge.pid")"

printf "\n== tandem-pair's start_bridge ==\n"
# start_bridge with the globals tandem-pair sets.
pair_start() {
  # shellcheck disable=SC2016 # the inner script expands its own arguments
  "${BENV[@]}" bash -c '
    info() { printf "tandem-pair: %s\n" "$*"; }; die() { info "$*"; exit 1; }
    . "$1/bin/lib/git-exclude.sh"; . "$1/bin/lib/pair-records.sh"; . "$1/bin/lib/bridge-lock.sh"; . "$1/bin/lib/pair-identity.sh"
    DRY_RUN=0 MB_ROOT="$2" BCWD="$2" PLANNER_NAME=planner-3 BUILDER_NAME=builder-3 REVIEWER_NAME=reviewer-3; start_bridge' _ "$ROOT_DIR" "$R" 2>&1
}
OUT=$(pair_start)
PAIRED=$(cat "$MB/bridge.pid" 2>/dev/null)
has "it starts a bridge when none runs" "$OUT" "relay bridge started (pid $PAIRED)"
kill -0 "$PAIRED" 2>/dev/null && ok "and that bridge runs" || nope "no bridge at pid $PAIRED: $OUT"
# A bridge in the group of the shell that ran tandem-pair dies with it when that
# group is signalled, as when the planner's agent exits (issue #67).
_bpg=$(ps -p "$PAIRED" -o pgid= 2>/dev/null | tr -d ' ')
[ "$_bpg" = "$PAIRED" ] && ok "the bridge leads a process group of its own" \
                        || nope "the bridge is in process group $_bpg, not its own ($PAIRED)"
[ "$(cat "$MB/pair.json" 2>/dev/null)" = '{"planner":"planner-3","builder":"builder-3","reviewer":"reviewer-3"}' ] \
  && ok "it records the pair's names for the other panes" || nope "pair.json: $(cat "$MB/pair.json" 2>/dev/null)"
[ ! -e "$MB/pair.json.tmp" ] && ok "through a rename, leaving no temp file" || nope "pair.json.tmp left behind"
case "$(ps -p "$PAIRED" -o command= 2>/dev/null)" in
  *"--planner planner-3"*) ok "and the bridge delivers to that planner" ;;
  *) nope "bridge command: $(ps -p "$PAIRED" -o command= 2>/dev/null)" ;;
esac
OUT=$(pair_start)
has "a second pair reuses it" "$OUT" "relay bridge already running (pid $PAIRED)"
[ "$(bridges)" = 1 ] && ok "and starts no second bridge" || nope "bridges: $(pgrep -fl "tandem-bridge --mailbox $MB"; cat "$MB/check-watch.pid" 2>/dev/null)"

printf '\n== a bridge started without --planner ==\n'
pkill -P "$PAIRED" 2>/dev/null; kill "$PAIRED" 2>/dev/null; exits_within "$PAIRED" || nope "the paired bridge did not stop"
"${BENV[@]}" "$ROOT_DIR/bin/tandem-bridge" --mailbox "$MB" --once >"$TMP/bridge.noflag.log" 2>&1
has "it delivers to the planner pair.json names" "$(cat "$TMP/bridge.noflag.log")" "-> planner-3"

printf '\n== removing the mailbox stops the bridge ==\n'
rm -f "$MB/bridge.ready"
bridge rmbox; RMBOX=$BPID
if ready; then
  ok "the bridge starts before mailbox removal"
else
  nope "the bridge is not ready: $(cat "$TMP/bridge.rmbox.log")"
fi
rm -rf "$MB"
if exits_within "$RMBOX" 35; then
  wait "$RMBOX" 2>/dev/null && ok "it exits 0 when the mailbox is removed" || nope "it exited non-zero when the mailbox was removed"
else
  nope "the bridge kept running after mailbox removal"
  pkill -P "$RMBOX" 2>/dev/null; kill "$RMBOX" 2>/dev/null
fi
[ ! -e "$MB" ] && ok "and does not recreate the mailbox" || nope "mailbox recreated: $(ls -la "$MB" 2>/dev/null)"

printf '\n== bridge.stop stops the bridge ==\n'
mkdir -p "$MB"
bridge stoptest; STOPPID=$BPID
if ready; then
  ok "the bridge starts before bridge.stop"
else
  nope "the bridge is not ready: $(cat "$TMP/bridge.stoptest.log")"
fi
: > "$MB/bridge.stop"
if exits_within "$STOPPID" 35; then
  wait "$STOPPID" 2>/dev/null && ok "it exits 0 when bridge.stop appears" || nope "it exited non-zero on bridge.stop"
else
  nope "the bridge kept running with bridge.stop"
  pkill -P "$STOPPID" 2>/dev/null; kill "$STOPPID" 2>/dev/null
fi
[ ! -e "$MB/bridge.pid" ] && ok "and removes its pid file" || nope "bridge.pid left: $(cat "$MB/bridge.pid" 2>/dev/null)"
has "and logs the stop request at the end" "$(tail -n 2 "$TMP/bridge.stoptest.log")" "stop requested by tandem-unpair"
has "and ends with the stopped line" "$(tail -n 1 "$TMP/bridge.stoptest.log")" "tandem-bridge: stopped"

printf "\n== tandem-pair does not reuse a stopping bridge ==\n"
rm -f "$MB/bridge.ready" "$MB/bridge.stop"
# A real bridge can exit between unpair's TERM and tandem-pair's check, and
# then tandem-pair rightly takes the no-bridge path. This stand-in is still
# stopping for certain: it ignores the first TERM, unpair's, and exits on the
# second, the one tandem-pair sends.
mkdir -p "$TMP/stand-in"
cat > "$TMP/stand-in/tandem-bridge" <<'EOF'
n=0
trap 'n=$((n+1)); : > "$1.term$n"; (( n < 2 )) || exit 0' TERM
: > "$1.ready"
while :; do sleep 0.1; done
EOF
bash "$TMP/stand-in/tandem-bridge" "$TMP/stand-in/sig" --planner planner-3 &
OLD_BRIDGE=$!
STARTED="$STARTED $OLD_BRIDGE"
printf '%s\n' "$OLD_BRIDGE" > "$MB/bridge.pid"
for _ in $(seq 1 50); do [ -e "$TMP/stand-in/sig.ready" ] && break; sleep 0.1; done
# The #131 sequence: write bridge.stop and send TERM without waiting, then
# run tandem-pair's start path. Wait only until the stand-in has seen the
# TERM, so tandem-pair's own TERM is not merged into it.
: > "$MB/bridge.stop"
kill "$OLD_BRIDGE" 2>/dev/null
for _ in $(seq 1 50); do [ -e "$TMP/stand-in/sig.term1" ] && break; sleep 0.1; done
kill -0 "$OLD_BRIDGE" 2>/dev/null && ok "the old bridge is still stopping after unpair's TERM" || nope "the stand-in bridge exited on the first TERM"
OUT=$(pair_start); rc=$?
NEW_BRIDGE=$(cat "$MB/bridge.pid" 2>/dev/null)
STARTED="$STARTED $NEW_BRIDGE"
[ "$rc" -eq 0 ] && ok "tandem-pair succeeds while the old bridge is stopping" || nope "pair_start rc $rc: $OUT"
case "$OUT" in
  *"relay bridge already running"*) nope "reused the stopping bridge: $OUT" ;;
  *) ok "does not print relay bridge already running" ;;
esac
has "says the old bridge was stopping" "$OUT" "the relay bridge (pid $OLD_BRIDGE) was stopping, so a new one is started."
[ -n "$NEW_BRIDGE" ] && [ "$NEW_BRIDGE" != "$OLD_BRIDGE" ] \
  && ok "starts a new bridge recorded in bridge.pid" \
  || nope "bridge.pid did not change (old=$OLD_BRIDGE, new=$NEW_BRIDGE): $OUT"
[ ! -e "$MB/bridge.stop" ] && ok "removes bridge.stop" || nope "bridge.stop remained"
sleep 2
kill -0 "$NEW_BRIDGE" 2>/dev/null && ok "the new bridge stays alive 2 s later" || nope "the new bridge exited: $(cat "$MB/bridge.log" 2>/dev/null)"
pkill -P "$NEW_BRIDGE" 2>/dev/null; kill "$NEW_BRIDGE" 2>/dev/null; exits_within "$NEW_BRIDGE" || nope "new bridge did not stop"

printf "\n== tandem-pair removes stale bridge.stop when no bridge runs ==\n"
printf '999999\n' > "$MB/bridge.pid"
: > "$MB/bridge.stop"
OUT=$(pair_start); rc=$?
AFTER_STALE=$(cat "$MB/bridge.pid" 2>/dev/null)
STARTED="$STARTED $AFTER_STALE"
[ "$rc" -eq 0 ] && [ ! -e "$MB/bridge.stop" ] && ok "removes stale bridge.stop when bridge.pid is dead" || nope "stale bridge.stop: rc $rc, out=$OUT"
sleep 2
kill -0 "$AFTER_STALE" 2>/dev/null && ok "and the new bridge stays alive" || nope "bridge exited right after start: $(cat "$MB/bridge.log" 2>/dev/null)"
pkill -P "$AFTER_STALE" 2>/dev/null; kill "$AFTER_STALE" 2>/dev/null; exits_within "$AFTER_STALE" || nope "stale-stop bridge did not stop"

printf '\ntests/test-bridge-single: passed %d, failed %d\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
