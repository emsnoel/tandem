# shellcheck shell=bash
# bin/lib/bridge-lock.sh: one tandem-bridge per mailbox.
#
# Sourced by bin/tandem-bridge and bin/tandem-pair, never run. Two bridges on one
# relay would each tell the planner about the same pause, so a bridge owns the
# mailbox through MAILBOX/bridge.pid, which only the bridge writes:
#   - it writes its pid there when it starts, and refuses to start when a live
#     tandem-bridge is already named there;
#   - a pid of a bridge that is gone is taken over;
#   - each pass checks the file again. Two bridges that start at the same moment
#     can both take over a stale file, and the one that no longer owns it stops;
#   - it removes the file when it ends by itself. A killed bridge leaves it, and
#     the next bridge takes it over;
#   - each pass stops before touching the mailbox when MAILBOX is gone (without
#     recreating it or writing to bridge.log) or when MAILBOX/bridge.stop
#     exists (logging the stop request first).
# tandem-pair reads the same file to reuse a running bridge, or to restart one
# that delivers to the planner under an older name.

# bridge_alive PID: PID is a running tandem-bridge. The OS reuses pids, so the
# command line is checked too. When ps cannot answer, kill -0 is trusted.
bridge_alive() {
  local pid="$1" cmd
  [[ "$pid" =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null || return 1
  cmd=$(ps -p "$pid" -o command= 2>/dev/null) || return 0
  [[ "$cmd" == *tandem-bridge* ]]
}

# bridge_planner PID: print the planner the bridge PID delivers to, from its
# --planner argument. Fails when the command line names none.
bridge_planner() {
  local cmd
  cmd=$(ps -p "$1" -o command= 2>/dev/null) || return 1
  [[ "$cmd" =~ --planner\ ([a-z][a-z0-9_-]{0,31})(\ |$) ]] || return 1
  printf '%s\n' "${BASH_REMATCH[1]}"
}

# stop_bridge_wait PID: stop the bridge PID and wait up to 5 s for it to end.
# Its foreground `tandem agent watch` can hold off the exit for the whole
# backstop, so the bridge's child processes are stopped too.
stop_bridge_wait() {
  local pid="$1" kid _ err
  if ! err=$(kill "$pid" 2>&1); then
    # kill fails both when the pid is already gone (ESRCH) and when signalling
    # is refused (EPERM). Treat it as exited only when the process is gone.
    kill -0 "$pid" 2>/dev/null && return 1
    ps -p "$pid" >/dev/null 2>&1 && return 1
    case "$err" in
      *[Pp]ermitted*|*[Pp]ermission*) return 1 ;;
    esac
    return 0
  fi
  for kid in $(ps -A -o pid= -o ppid= | awk -v p="$pid" '$2 == p { print $1 }'); do
    kill "$kid" 2>/dev/null || true
  done
  for _ in $(seq 1 50); do
    kill -0 "$pid" 2>/dev/null || return 0
    sleep 0.1
  done
  return 1
}

# claim_mailbox: make this bridge the mailbox's one bridge, or exit 1 saying
# which bridge already has it. Needs MAILBOX.
claim_mailbox() {
  local file="$MAILBOX/bridge.pid" pid _
  for _ in 1 2 3; do
    # noclobber makes the write fail if the file exists, so one bridge wins.
    if ( set -C; printf '%s\n' "$$" > "$file" ) 2>/dev/null; then
      return 0
    fi
    pid=$(cat "$file" 2>/dev/null || true)
    [[ "$pid" == "$$" ]] && return 0
    if bridge_alive "$pid"; then
      printf 'tandem-bridge: another tandem-bridge (pid %s) already watches %s, so this one is not starting. Stop that one first to replace it.\n' "$pid" "$MAILBOX" >&2
      exit 1
    fi
    rm -f "$file"
  done
  printf 'tandem-bridge: could not claim %s.\n' "$file" >&2
  exit 1
}

# keep_mailbox: at the top of each pass. Exits 0 if the mailbox is gone or
# bridge.stop asks to stop; otherwise takes back a missing or stale pid file,
# or stops if a live bridge owns it.
keep_mailbox() {
  [[ -d "$MAILBOX" ]] || exit 0
  if [[ -f "$MAILBOX/bridge.stop" ]]; then
    log "stop requested by tandem-unpair"
    exit 0
  fi
  local file="$MAILBOX/bridge.pid" pid
  pid=$(cat "$file" 2>/dev/null || true)
  [[ "$pid" == "$$" ]] && return 0
  if bridge_alive "$pid"; then
    log "another tandem-bridge (pid $pid) now watches $MAILBOX, so this one stops."
    exit 0
  fi
  # A mailbox removed under a bridge that is stopping is not recreated here.
  { printf '%s\n' "$$" > "$file"; } 2>/dev/null || true
}

# release_mailbox: on exit, remove the pid file if it is still this bridge's.
release_mailbox() {
  [[ "$(cat "$MAILBOX/bridge.pid" 2>/dev/null)" == "$$" ]] && rm -f "$MAILBOX/bridge.pid"
  return 0
}
