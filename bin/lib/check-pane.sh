# shellcheck shell=bash
# bin/lib/check-pane.sh: show a task's check while it runs.
#
# Sourced by tandem-bridge, never run. The bridge's main loop runs the check
# inside `tandem build tick` and cannot do anything else until it returns, so
# check_watch_loop runs beside it. tandem writes MAILBOX/check-running.json
# when a check starts and swaps it for MAILBOX/check-last.json when it ends;
# the watcher reads those two files and nothing else.
#
# A check pane is a split below the reviewer's pane (the builder's when no
# reviewer pane is known) that follows the check's log. MAILBOX/check-pane
# records the pane tandem opened, as NAME=VALUE lines, so tandem closes only
# that pane. Every function returns 0, so a failed write, a failed Herdr call
# or a refused split never fails a check, a tick, a delivery or a review.
#
# HERDR_CHECK_PANE=off turns the pane off. The builder's "checking" text stays.
#
# The caller sets MAILBOX, BUILDER_NAME and REVIEWER_NAME, and sources
# lib/pane-activity.sh.

# CHECK_PANE_OPEN_AFTER: a check younger than this has no pane, so a quick one
# never flashes a pane open and shut.
CHECK_PANE_OPEN_AFTER=5
# CHECK_PANE_PASS_CLOSE: how long a passed check's pane stays, so the person
# can read the end of the log.
CHECK_PANE_PASS_CLOSE=5
# CHECK_PANE_FAIL_CLOSE: how long a failed check's pane stays.
CHECK_PANE_FAIL_CLOSE=600

_cp_log() {
  if declare -F log >/dev/null 2>&1; then log "$*"; else printf 'check-pane: %s\n' "$*" >&2; fi
}

# _cp_str FILE KEY: the string value of KEY in FILE's one-line JSON object. The
# files are written by Go's encoder, so the value has no raw quote and keeps
# &-style escapes for & < >.
_cp_str() {
  sed -n -E "s/.*\"$2\":\"(([^\"\\\\]|\\\\.)*)\".*/\\1/p" "$1" 2>/dev/null | head -n 1 \
    | sed -e 's/\\u0026/\&/g' -e 's/\\u003c/</g' -e 's/\\u003e/>/g' -e 's/\\"/"/g' -e 's/\\\\/\\/g'
}

# _cp_num FILE KEY: the integer value of KEY in FILE's JSON object, else empty.
_cp_num() {
  sed -n "s/.*\"$2\":\\([0-9][0-9]*\\).*/\\1/p" "$1" 2>/dev/null | head -n 1
}

# _cp_quote TEXT: TEXT in single quotes, safe to hand to the pane's shell.
_cp_quote() {
  local q="'\\''" s="$1"
  s="${s//\'/$q}"
  printf "'%s'" "$s"
}

# _cp_pane_of NAME: the pane id of agent NAME, empty when it has none.
_cp_pane_of() {
  local snap pane=""
  [[ "$1" =~ ^[A-Za-z0-9_-]+$ ]] || return 0
  snap=$(tandem agent snapshot "$1" 2>/dev/null) || return 0
  IFS=$'\t' read -r pane _ <<<"$snap" || true
  printf '%s' "$pane"
}

# State of the open pane, read from MAILBOX/check-pane.
CP_PANE=""; CP_LOG=""; CP_KIND=""; CP_NUM=""; CP_COUNT=""; CP_TASK=""; CP_CLOSEAT=""

_cp_read_state() {
  local k v
  CP_PANE=""; CP_LOG=""; CP_KIND=""; CP_NUM=""; CP_COUNT=""; CP_TASK=""; CP_CLOSEAT=""
  [[ -f "$MAILBOX/check-pane" ]] || return 0
  while IFS='=' read -r k v || [[ -n "$k" ]]; do
    case "$k" in
      pane) CP_PANE="$v" ;;  log) CP_LOG="$v" ;;  kind) CP_KIND="$v" ;;
      num) CP_NUM="$v" ;;  count) CP_COUNT="$v" ;;  task) CP_TASK="$v" ;;
      closeat) CP_CLOSEAT="$v" ;;
    esac
  done <"$MAILBOX/check-pane"
}

_cp_write_state() {
  { printf 'pane=%s\nlog=%s\nkind=%s\nnum=%s\ncount=%s\ntask=%s\ncloseat=%s\n' \
      "$CP_PANE" "$CP_LOG" "$CP_KIND" "$CP_NUM" "$CP_COUNT" "$CP_TASK" "$CP_CLOSEAT" \
      > "$MAILBOX/check-pane.tmp" && mv -f "$MAILBOX/check-pane.tmp" "$MAILBOX/check-pane"; } 2>/dev/null \
    || _cp_log "check pane: could not record the pane"
  return 0
}

# _cp_close: close the recorded pane and forget it.
_cp_close() {
  if [[ -n "$CP_PANE" ]]; then
    tandem pane close "$CP_PANE" >/dev/null 2>&1 || _cp_log "check pane $CP_PANE: close failed"
  fi
  rm -f "$MAILBOX/check-pane"
  CP_PANE=""; CP_LOG=""; CP_CLOSEAT=""
}

# _cp_open FILE: open a pane for the check FILE (check-running.json) names.
_cp_open() {
  local f="$1" kind log cmd task num count attempt parent pane label header
  kind=$(_cp_str "$f" kind); log=$(_cp_str "$f" log_path); cmd=$(_cp_str "$f" command)
  task=$(_cp_str "$f" task_id); num=$(_cp_num "$f" task_number)
  count=$(_cp_num "$f" task_count); attempt=$(_cp_num "$f" attempt)
  [[ -n "$log" ]] || return 0
  parent=$(_cp_pane_of "$REVIEWER_NAME")
  [[ -n "$parent" ]] || parent=$(_cp_pane_of "$BUILDER_NAME")
  [[ -n "$parent" ]] || { _cp_log "check pane: no reviewer or builder pane to split"; return 0; }
  if [[ "$kind" == task ]]; then
    label="tandem: checking task $num/$count · $task"
    (( ${attempt:-1} > 1 )) && label="$label · repair $attempt"
    header="tandem is running ${cmd:-the check} on the builder's handback for task $num of $count ($task), attempt ${attempt:-1}. The review starts if it passes."
  else
    label="tandem: baseline check"
    header="tandem is running ${cmd:-the check} on the checkout before the run's first task. The run goes on if it passes."
  fi
  pane=$(tandem pane split "$parent" --direction down --ratio 0.5 --no-focus 2>/dev/null) || pane=""
  if [[ -z "$pane" ]]; then
    _cp_log "check pane: could not split pane $parent"
    return 0
  fi
  # Record the pane first, so a failure below still leaves it closable.
  CP_PANE="$pane"; CP_LOG="$log"; CP_KIND="$kind"; CP_NUM="$num"; CP_COUNT="$count"
  CP_TASK="$task"; CP_CLOSEAT=""
  _cp_write_state
  tandem pane rename "$pane" "$label" >/dev/null 2>&1 || _cp_log "check pane $pane: rename failed"
  herdr pane run "$pane" "printf '%s\\n' $(_cp_quote "$header"); tail -n 60 -F $(_cp_quote "$log")" >/dev/null 2>&1 \
    || _cp_log "check pane $pane: could not start the log"
  return 0
}

# sync_check_pane: one pass. Open, rename or close the check pane to match
# check-running.json and check-last.json.
sync_check_pane() {
  [[ "${HERDR_CHECK_PANE:-}" == off ]] && return 0
  local running="$MAILBOX/check-running.json" last="$MAILBOX/check-last.json"
  local now started rlog llog passed label
  now=$(date +%s)
  _cp_read_state
  if [[ -f "$running" ]]; then
    rlog=$(_cp_str "$running" log_path)
    # A newer check replaces the pane of an older one.
    if [[ -n "$CP_PANE" && "$rlog" != "$CP_LOG" ]]; then
      _cp_close
    fi
    if [[ -z "$CP_PANE" && -n "$rlog" ]]; then
      started=$(_cp_num "$running" started_ms)
      if [[ -n "$started" ]] && (( now - started / 1000 >= CHECK_PANE_OPEN_AFTER )); then
        _cp_open "$running"
      fi
    fi
    return 0
  fi
  [[ -n "$CP_PANE" ]] || return 0
  if [[ -n "$CP_CLOSEAT" ]]; then
    (( now >= CP_CLOSEAT )) && _cp_close
    return 0
  fi
  llog=$(_cp_str "$last" log_path)
  if [[ -n "$llog" && "$llog" == "$CP_LOG" ]]; then
    grep -q '"passed":true' "$last" 2>/dev/null && passed=1 || passed=0
    if [[ "$CP_KIND" == task ]]; then
      (( passed )) && label="tandem: task $CP_NUM/$CP_COUNT check passed · review next" \
                   || label="tandem: task $CP_NUM/$CP_COUNT check FAILED"
    else
      (( passed )) && label="tandem: baseline check passed" || label="tandem: baseline check FAILED"
    fi
    tandem pane rename "$CP_PANE" "$label" >/dev/null 2>&1 || _cp_log "check pane $CP_PANE: rename failed"
    if (( passed )); then CP_CLOSEAT=$(( now + CHECK_PANE_PASS_CLOSE )); else CP_CLOSEAT=$(( now + CHECK_PANE_FAIL_CLOSE )); fi
    _cp_write_state
  else
    # The check ended without a result this pane follows. Do not leave it open.
    CP_CLOSEAT=$(( now + CHECK_PANE_FAIL_CLOSE ))
    _cp_write_state
  fi
  return 0
}

# check_watch_loop BRIDGE_PID: every second, sync the check pane and, while a
# task check runs, say so on the builder's pane. The main loop's next
# show_run_activity replaces the text. Exits when BRIDGE_PID is gone, so a
# bridge killed without running its trap leaves no watcher.
check_watch_loop() {
  local bridge="$1" running num count
  set +e
  while kill -0 "$bridge" 2>/dev/null; do
    running="$MAILBOX/check-running.json"
    if [[ -f "$running" && "$(_cp_str "$running" kind)" == task ]]; then
      num=$(_cp_num "$running" task_number); count=$(_cp_num "$running" task_count)
      [[ -n "$num" && -n "$count" ]] && activity_sync "$BUILDER_NAME" "task $num/$count · checking"
    fi
    sync_check_pane
    sleep 1
  done
  return 0
}

# start_check_watch: run check_watch_loop for this bridge and record its pid.
start_check_watch() {
  local pid
  check_watch_loop $$ &
  pid=$!
  # Disown so stop_check_watch's kill does not print "Terminated: 15" after
  # the EXIT trap's "stopped" log line.
  disown "$pid" 2>/dev/null || true
  printf '%s\n' "$pid" > "$MAILBOX/check-watch.pid" 2>/dev/null || true
}

# stop_check_watch: stop the watcher start_check_watch recorded.
stop_check_watch() {
  local pid
  pid=$(cat "$MAILBOX/check-watch.pid" 2>/dev/null) || pid=""
  if [[ "$pid" =~ ^[0-9]+$ ]]; then kill "$pid" 2>/dev/null || true; fi
  rm -f "$MAILBOX/check-watch.pid"
  return 0
}
