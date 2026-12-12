#!/usr/bin/env bash
# A herdr restart stops the relay bridge, which moves a run on after its first
# tick. tandem-handoff must not make a run then (#186): it refuses before it
# archives or starts anything, and a dry run says what a real one would do.
set -uo pipefail
. "$(cd "$(dirname "$0")" && pwd)/lib/records.sh"

PASS=0; FAIL=0
ok()   { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }

TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
. "$(cd "$(dirname "$0")" && pwd)/lib/stub-handoff.sh"
stub_handoff_env "$TMP"
RELAY="$TMP/repo/.tandem-relay"
mkdir -p "$TMP/repo/docs/plans" "$RELAY"
write_reviewer "$RELAY" codex
write_builder "$RELAY" codex
PLAN="$TMP/repo/docs/plans/p.md"; printf '# plan\n' > "$PLAN"
HANDOFF="$(cd "$(dirname "$0")/.." && pwd)/bin/tandem-handoff"
printf 'printf "%%s\\n" "$*" >> "$CALLS"\n' > "$TMP/bin/tandem.extra"
CALLS="$TMP/calls"

handoff() {
  : > "$CALLS"; RC=0
  OUT=$(PATH="$TMP/bin:$PATH" HERDR_ENV=1 REPO="$TMP/repo" CALLS="$CALLS" "$HANDOFF" "$@" "$PLAN" 2>&1) || RC=$?
}

echo "--- no bridge: refused before anything is made ---"
handoff --resume
[ "$RC" -eq 1 ] && ok "exits 1" || nope "exits 1 (got $RC): $OUT"
case "$OUT" in *"relay bridge is not running"*) ok "says the bridge is not running" ;; *) nope "names the bridge: $OUT" ;; esac
case "$OUT" in *"THE PLAN WAS NOT DELIVERED"*) ok "says the plan was not delivered" ;; *) nope "says the plan was not delivered: $OUT" ;; esac
case "$OUT" in *"tandem-pair"*) ok "says to run tandem-pair" ;; *) nope "names tandem-pair: $OUT" ;; esac
grep -q '^build archive-stopped' "$CALLS" && nope "archived the old run" || ok "leaves the old run as it was"
grep -q '^build start' "$CALLS" && nope "started a run" || ok "starts no run"

echo "--- a bridge asked to stop counts as gone ---"
write_bridge "$RELAY"; : > "$RELAY/bridge.stop"
handoff
[ "$RC" -eq 1 ] && ok "a stopping bridge is refused too" || nope "stopping bridge (got $RC): $OUT"
rm -f "$RELAY/bridge.stop"

echo "--- a dry run only warns ---"
rm -f "$RELAY/bridge.pid"
handoff --dry-run
[ "$RC" -eq 0 ] && ok "a dry run still exits 0" || nope "dry run (got $RC): $OUT"
case "$OUT" in *"WARNING the relay bridge is not running"*) ok "and warns that a real hand-off would refuse" ;; *) nope "dry-run warning: $OUT" ;; esac

echo "--- with the bridge running, the run starts ---"
write_bridge "$RELAY"
handoff
grep -q '^build start' "$CALLS" && ok "starts the run" || nope "no run started (rc $RC): $OUT"
case "$OUT" in *"relay bridge is not running"*) nope "refused a running bridge: $OUT" ;; *) ok "says nothing about the bridge" ;; esac

printf '\n%s passed, %s failed\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
