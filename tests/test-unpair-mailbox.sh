#!/usr/bin/env bash
# tandem-unpair must remove every mailbox the pair created.
#
# When the builder works in a subdirectory, the pair writes to two places:
#   builder.json, reviews/   the builder pane's own cwd (unwalked)
#   q/, a/, bridge.pid       the git toplevel (walked)
# A stale review left behind could pass the gate for the next pair.
#
# Hermetic: tandem and herdr are stubbed, and jq fails if called.
set -uo pipefail
. "$(cd "$(dirname "$0")" && pwd)/lib/records.sh"
UNPAIR="${1:-$(cd "$(dirname "$0")/.." && pwd)/bin/tandem-unpair}"
[ -x "$UNPAIR" ] || { echo "not executable: $UNPAIR" >&2; exit 2; }

PASS=0; FAIL=0
ok()   { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }
chk()  { case "$OUT" in *"$2"*) ok "$1" ;; *) nope "$1 (missing: $2)" ;; esac; }

command -v jq >/dev/null || { echo "need jq" >&2; exit 2; }

BPIDS=""
TMP=$(mktemp -d); trap 'kill ${BPIDS:-} 2>/dev/null; rm -rf "$TMP"' EXIT
mkdir -p "$TMP/bin"
# A stub jq that fails: tandem-unpair asks tandem, so any jq call is a bug.
printf '#!/bin/sh\necho "jq was called: $*" >&2\nexit 99\n' > "$TMP/bin/jq"
printf '#!/usr/bin/env bash\nexit 0\n' > "$TMP/bin/herdr"
# `paths relay` answers from its --root flag, so the test sees the script's own
# choice of root. The real binary answers `reviewer show`.
export REAL_TANDEM; REAL_TANDEM=$(command -v tandem) || { echo "need an installed tandem" >&2; exit 2; }
cat > "$TMP/bin/tandem" <<'STUB'
#!/usr/bin/env bash
case "$1 $2" in
  "reviewer show") exec "$REAL_TANDEM" "$@" ;;
  # ARCHIVE_FAIL models a copy that could not be verified.
  # DEAD models a builder pane that is gone (rc 10, no cwd). The reviewer pane
  # answers only to its own name, when FAKE_REVIEWER_STATUS says it runs.
  "agent snapshot")
    if [[ "$3" == "${REVIEWER_AGENT:-reviewer}" ]]; then
      [[ -n "${FAKE_REVIEWER_STATUS:-}" ]] || exit 10
      printf '%%9\t%s\t%s\n' "$BCWD" "$FAKE_REVIEWER_STATUS"; exit 0
    fi
    [[ -n "${DEAD:-}" ]] && exit 10; printf '%%2\t%s\tidle\n' "$BCWD"; exit 0 ;;
  "pane close") printf '%s\n' "$3" >> "$PANE_LOG"; exit 0 ;;
  "pane report-metadata") printf '%s\n' "$*" >> "$PANE_LOG.meta"; exit 0 ;;
  # CHECK_SILENT models a tandem that exits 0 and prints nothing.
  "config check-command") [[ -n "${CHECK_SILENT:-}" ]] && exit 0; printf 'true\0'; exit 0 ;;
esac
case "$1" in
  paths)
    # `tandem paths names` for a main checkout with no pair.json.
    [ "$2" = names ] && { printf '%s\t%s\t%s\n' "${HERDR_PLANNER_NAME:-planner}" "${HERDR_BUILDER_NAME:-builder}" "${HERDR_REVIEWER_NAME:-reviewer}"; exit 0; }
    shift
    while (( $# )); do
      [[ "$1" == --root ]] && { printf '%s/.tandem-relay\n' "$2"; exit 0; }
      shift
    done
    exit 1 ;;
  pane) exit 0 ;;
esac
exit 0
STUB
chmod +x "$TMP/bin"/*

# fixture <dir>: a relay mailbox at the toplevel and an identity mailbox under
# sub/, as a pair made from sub/ leaves them.
fixture() {
  rm -rf "$1"; mkdir -p "$1/sub"
  git -C "$1" init -q .
  mkdir -p "$1/.tandem-relay/q" "$1/sub/.tandem-relay/reviews"
  printf '{"kind":"codex","autonomy":"auto","adopted":false}\n' \
    > "$1/sub/.tandem-relay/builder.json"
  printf '{"plan":"p","verdict":"clean"}\n' \
    > "$1/sub/.tandem-relay/reviews/20260910-000001-1-1.json"
  # tandem-pair records the builder's cwd so teardown works after the pane is
  # gone.
  printf '%s\n' "$1/sub" > "$1/.tandem-relay/builder-cwd"
}

# Set DEAD on its own line: bash 3.2 does not reliably scope a prefix
# assignment to a function call.
DEAD=""
run() { # run <builder-cwd> <extra-args...>
  local bcwd="$1"; shift
  # With a dead pane, tandem-unpair falls back to $PWD.
  OUT=$(cd "$REPO" && PATH="$TMP/bin:$PATH" HERDR_ENV=1 BCWD="$bcwd" \
          DEAD="$DEAD" \
          PANE_LOG="$TMP/panes.log" FAKE_REVIEWER_STATUS="$FAKE_REVIEWER_STATUS" \
          CHECK_SILENT="${CHECK_SILENT:-}" "$UNPAIR" "$@" 2>&1); RC=$?
}
FAKE_REVIEWER_STATUS=""

# --- a subdirectory pair names BOTH mailboxes --------------------------------
REPO="$TMP/repo"
fixture "$REPO"
REPO_PHYS=$(cd "$REPO" && pwd -P)
run "$REPO/sub" --dry-run
chk "the dry run names the relay mailbox"    "$REPO_PHYS/.tandem-relay"
chk "the dry run names the identity mailbox" "$REPO_PHYS/sub/.tandem-relay"

# --- and removes both for real ------------------------------------------------
fixture "$REPO"
run "$REPO/sub"
if [ -d "$REPO/.tandem-relay" ]; then
  nope "the relay mailbox was removed"
else
  ok "the relay mailbox was removed"
fi
# The identity mailbox must be removed too.
if [ -d "$REPO/sub/.tandem-relay" ]; then
  nope "the identity mailbox was removed (builder.json and reviews/ left behind)"
else
  ok "the identity mailbox was removed"
fi

# --- the planner's sidebar label goes back to plain ---
fixture "$REPO"
mkdir -p "$REPO/.tandem-relay/activity"; printf 'waiting for handback\n' > "$REPO/.tandem-relay/activity/planner"
rm -f "$TMP/panes.log.meta"
run "$REPO/sub"
grep -qxF "pane report-metadata %2 --source tandem --clear-token activity" "$TMP/panes.log.meta" 2>/dev/null \
  && ok "unpair clears the planner's activity label" || nope "the planner's label was not cleared: $(cat "$TMP/panes.log.meta" 2>/dev/null)"

# --- --keep-relay keeps both ---
fixture "$REPO"
run "$REPO/sub" --keep-relay
# Both directories also survive when only one was resolved, so check that
# teardown names the identity mailbox it kept.
chk "--keep-relay names the relay mailbox it kept"    "kept $REPO_PHYS/.tandem-relay"
chk "--keep-relay names the identity mailbox it kept" "kept $REPO_PHYS/sub/.tandem-relay"
if [ -d "$REPO/.tandem-relay" ] && [ -d "$REPO/sub/.tandem-relay" ]; then
  ok "--keep-relay leaves both mailboxes on disk"
else
  nope "--keep-relay removed a mailbox it was told to keep"
fi

# --- a root pair has one mailbox and names it once ---
fixture "$REPO"
run "$REPO" --dry-run
_count=$(printf '%s\n' "$OUT" | grep -c 'rm -rf')
case "$_count" in
  1) ok "a root pair names one mailbox exactly once" ;;
  *) nope "a root pair named $_count mailboxes, want 1" ;;
esac

fixture "$REPO"
run "$REPO"
if [ -d "$REPO/.tandem-relay" ]; then
  nope "a root pair removed its mailbox"
else
  ok "a root pair removed its mailbox"
fi

# --- the builder pane is already gone ---
# $ROOT falls back to $PWD, which at the repo root matches the relay mailbox,
# so the recorded builder cwd must be used to find the subdirectory one.
fixture "$REPO"
DEAD=1
run "$REPO" --dry-run
chk "a dead pane still names the identity mailbox" "$REPO_PHYS/sub/.tandem-relay"

fixture "$REPO"
run "$REPO"
if [ -d "$REPO/sub/.tandem-relay" ]; then
  nope "a dead pane left the identity mailbox behind"
else
  ok "a dead pane still removes the identity mailbox"
fi

# --- a dead pane with no recorded cwd ---
# Nothing can find the identity mailbox, so teardown must say so.
fixture "$REPO"
rm -f "$REPO/.tandem-relay/builder-cwd"
run "$REPO"
chk "an unrecoverable cwd is reported, not passed over" "WARNING the builder pane is gone"
DEAD=""


# --- a reviewer pane closes with the builder ---
# Only the recorded reviewer pane is closed.
with_reviewer() { write_reviewer "$1/sub/.tandem-relay"; }

fixture "$REPO"; rm -f "$TMP/panes.log"
FAKE_REVIEWER_STATUS=idle
run "$REPO/sub"
grep -qx '%2' "$TMP/panes.log" 2>/dev/null && ! grep -qx '%9' "$TMP/panes.log" \
  && ok "a pair with no recorded reviewer closes only the builder" || nope "panes closed: $(cat "$TMP/panes.log" 2>/dev/null)"

fixture "$REPO"; with_reviewer "$REPO"; rm -f "$TMP/panes.log"
run "$REPO/sub" --dry-run
chk "the dry run names the reviewer pane" "herdr pane close %9"
[ -f "$TMP/panes.log" ] && nope "a dry run closed a pane" || ok "a dry run closes no pane"

fixture "$REPO"; with_reviewer "$REPO"; rm -f "$TMP/panes.log"
run "$REPO/sub"
grep -qx '%9' "$TMP/panes.log" 2>/dev/null && ok "the recorded reviewer pane is closed" || nope "the reviewer pane was left open ($OUT)"
grep -qx '%2' "$TMP/panes.log" 2>/dev/null && ok "and so is the builder" || nope "the builder pane was left open"
chk "teardown says it closed the reviewer" "closed the reviewer pane %9"

fixture "$REPO"; with_reviewer "$REPO"; rm -f "$TMP/panes.log"
FAKE_REVIEWER_STATUS=working
run "$REPO/sub"
[ "$RC" -eq 9 ] && ok "a reviewer still working refuses with exit 9" || nope "a working reviewer: rc $RC"
chk "and says its review would be lost" "reviewer is still working"
[ -f "$TMP/panes.log" ] && nope "a refused teardown closed a pane" || ok "and nothing is closed"
[ -d "$REPO/.tandem-relay" ] && ok "and the relay is kept" || nope "a refused teardown removed the relay"
run "$REPO/sub" --force
grep -qx '%9' "$TMP/panes.log" 2>/dev/null && ok "--force closes a working reviewer" || nope "--force left the reviewer open"

fixture "$REPO"; with_reviewer "$REPO"; rm -f "$TMP/panes.log"
FAKE_REVIEWER_STATUS=""
run "$REPO/sub"
[ "$RC" -eq 0 ] && grep -qx '%2' "$TMP/panes.log" && ! grep -qx '%9' "$TMP/panes.log" \
  && ok "a reviewer pane already gone is stepped over" || nope "a gone reviewer: rc $RC $OUT"
FAKE_REVIEWER_STATUS=""

# --- a non-git directory ---
# The walk falls back to the cwd, so the two mailboxes coincide.
NOGIT="$TMP/nogit"
rm -rf "$NOGIT"; mkdir -p "$NOGIT/.tandem-relay/q"
run "$NOGIT" --dry-run
_count=$(printf '%s\n' "$OUT" | grep -c 'rm -rf')
case "$_count" in
  1) ok "a non-git pair names one mailbox exactly once" ;;
  *) nope "a non-git pair named $_count mailboxes, want 1" ;;
esac

# --- check-command answers nothing: unpair must not end in silence ---
fixture "$REPO"
CHECK_SILENT=1
run "$REPO/sub" --dry-run
CHECK_SILENT=""
[ "$RC" -eq 0 ] && ok "an empty check-command answer does not abort the run" \
  || nope "an empty check-command answer aborted unpair (rc $RC): $OUT"

# --- stopping the relay bridge (stopped, and kill refused) ---
# shellcheck disable=SC2016 # the stub expands its own argument
printf '#!/usr/bin/env bash\nsleep "$1"\n' > "$TMP/bin/tandem-bridge"
chmod +x "$TMP/bin/tandem-bridge"

fixture "$REPO"
"$TMP/bin/tandem-bridge" 30 & BPID=$!; BPIDS="$BPIDS $BPID"
printf '%s\n' "$BPID" > "$REPO/.tandem-relay/bridge.pid"
run "$REPO/sub" --keep-relay
chk "live bridge reports stopped" "stopped the relay bridge (pid $BPID)."
! kill -0 "$BPID" 2>/dev/null && ok "and the bridge process exited" || nope "bridge $BPID still alive"
[ -f "$REPO/.tandem-relay/bridge.stop" ] && ok "--keep-relay leaves bridge.stop in place" || nope "bridge.stop missing"

fixture "$REPO"
"$TMP/bin/tandem-bridge" 30 & BPID=$!; BPIDS="$BPIDS $BPID"
printf '%s\n' "$BPID" > "$REPO/.tandem-relay/bridge.pid"
OUT=$(
  export REFUSE_KILL_PID="$BPID"
  kill() {
    if [[ "$1" == "$REFUSE_KILL_PID" ]]; then
      printf 'kill: %s: Operation not permitted\n' "$1" >&2
      return 1
    fi
    builtin kill "$@"
  }
  export -f kill
  cd "$REPO" && PATH="$TMP/bin:$PATH" HERDR_ENV=1 BCWD="$REPO/sub" \
    DEAD="" PANE_LOG="$TMP/panes.log" FAKE_REVIEWER_STATUS="" \
    "$UNPAIR" --keep-relay 2>&1
); RC=$?
[ "$RC" -eq 0 ] && ok "unpair succeeds when kill is refused" || nope "unpair rc $RC: $OUT"
chk "reports asked the relay bridge to stop" "asked the relay bridge (pid $BPID) to stop; it stops within 30 seconds."
case "$OUT" in *"stop it by hand"*) nope "still printed stop-by-hand warning: $OUT" ;; *) ok "does not print stop-by-hand warning" ;; esac
[ -f "$REPO/.tandem-relay/bridge.stop" ] && ok "writes bridge.stop when kill is refused" || nope "bridge.stop was not written"
kill "$BPID" 2>/dev/null; wait "$BPID" 2>/dev/null

printf '\nunpair-mailbox: passed %d, failed %d\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
