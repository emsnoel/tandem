#!/usr/bin/env bash
# A Herdr server that stops during tandem-handoff must not leave a half-made
# run (#128). The handoff asks Herdr once more just before it archives the old
# run and starts the new one, and stops there if the socket is gone.
set -uo pipefail
. "$(cd "$(dirname "$0")" && pwd)/lib/records.sh"

PASS=0; FAIL=0
ok()   { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }

TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
. "$(cd "$(dirname "$0")" && pwd)/lib/stub-handoff.sh"
stub_handoff_env "$TMP"
mkdir -p "$TMP/repo/docs/plans" "$TMP/repo/.tandem-relay"
write_reviewer "$TMP/repo/.tandem-relay" codex
write_builder "$TMP/repo/.tandem-relay" codex
PLAN="$TMP/repo/docs/plans/p.md"; printf '# plan\n' > "$PLAN"
HANDOFF="$(cd "$(dirname "$0")/.." && pwd)/bin/tandem-handoff"

# The first look at the builder finds it. Every later one finds the socket gone.
cat > "$TMP/bin/tandem.extra" <<'X'
printf '%s\n' "$*" >> "$CALLS"
if [ "$1 $2" = "agent snapshot" ]; then
  n=$(( $(cat "$CALLS.snap" 2>/dev/null || echo 0) + 1 )); printf '%s\n' "$n" > "$CALLS.snap"
  [ "$n" -eq 1 ] || exit 3
fi
X

CALLS="$TMP/calls"; : > "$CALLS"
rc=0
OUT=$(PATH="$TMP/bin:$PATH" HERDR_ENV=1 REPO="$TMP/repo" CALLS="$CALLS" "$HANDOFF" --resume "$PLAN" 2>&1) || rc=$?

[ "$rc" -eq 3 ] && ok "exits 3, as an unreachable socket does" || nope "exits 3 (got $rc): $OUT"
case "$OUT" in *"THE PLAN WAS NOT DELIVERED"*) ok "says the plan was not delivered" ;; *) nope "says the plan was not delivered: $OUT" ;; esac
grep -q '^build archive-stopped' "$CALLS" && nope "archived the old run" || ok "leaves the old run as it was"
grep -q '^build start' "$CALLS" && nope "started a run" || ok "starts no run"

printf '\n%s passed, %s failed\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
