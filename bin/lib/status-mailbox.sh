# shellcheck shell=bash
# bin/lib/status-mailbox.sh: tandem-status's mailbox and bridge lines.
# Sourced by bin/tandem-status, which defines info and MAILBOX.

# kind_counts KIND...: "1 verdict(s), 2 question(s)" in a fixed order.
kind_counts() {
  local k n out=""
  for k in handback verdict notice question; do
    n=$(printf '%s\n' "$@" | grep -cx "$k" || true)
    (( n > 0 )) && out+="${out:+, }$n $k(s)"
  done
  printf '%s\n' "$out"
}

# bridge_is_ours PID: the OS reuses pids, so confirm the pid is a tandem-bridge.
bridge_is_ours() {
  local pid="$1" cmd
  [[ -n "$pid" ]] || return 1
  cmd=$(ps -p "$pid" -o command= 2>/dev/null || true)
  [[ "$cmd" == *tandem-bridge* ]]
}

# report_mailbox: what waits in the mailbox. Sets _waiting to the number of
# messages the bridge still has to deliver.
report_mailbox() {
  local _q _r _p _qk _pk _f _k _line
  _waiting=0
  if [[ -z "$MAILBOX" || ! -d "$MAILBOX" ]]; then
    info "mailbox  none. Nobody has paired here yet, or the pair was closed."
    return 0
  fi
  shopt -s nullglob
  _q=( "$MAILBOX"/q/*.json )
  _r=( "$MAILBOX"/reports/*.md )
  _p=( "$MAILBOX"/pending/* )
  shopt -u nullglob
  # A queued file names its kind; one with none is a question, as the bridge reads it.
  _qk=()
  for _f in ${_q[@]+"${_q[@]}"}; do
    _k=$(tandem relay read --file "$_f" 2>/dev/null | tr '\0' '\n' | sed -n '2p' || true)
    _qk+=( "${_k:-question}" )
  done
  _pk=()
  for _f in ${_p[@]+"${_p[@]}"}; do
    _k=$(head -1 "$_f" 2>/dev/null || true)
    _pk+=( "${_k:-question}" )
  done
  _line="${#_r[@]} handback report(s)"
  if (( ${#_qk[@]} > 0 )); then
    _line+=", queued for the planner: $(kind_counts "${_qk[@]}")"
  else
    _line+=", nothing queued for the planner"
  fi
  info "mailbox  $_line"
  if (( ${#_pk[@]} > 0 )); then
    info "mailbox  typed into the planner, which has not started on it yet: $(kind_counts "${_pk[@]}")"
  fi
  _waiting=$(( ${#_qk[@]} + ${#_pk[@]} ))
}

# _bridge_down [NOTE]: report a bridge that is not running, and what that holds up.
_bridge_down() {
  if (( _waiting > 0 )); then
    info "bridge   not running, so the $_waiting message(s) above wait until it runs again. tandem-pair restarts it and is safe to re-run.${1:+ $1}"
  else
    info "bridge   not running.${1:+ $1}"
  fi
}

# report_bridge: whether the relay bridge runs.
report_bridge() {
  local _bpid
  if [[ -n "$MAILBOX" && -f "$MAILBOX/bridge.pid" ]]; then
    _bpid=$(cat "$MAILBOX/bridge.pid" 2>/dev/null || true)
    if [[ "$_bpid" =~ ^[0-9]+$ ]] && kill -0 "$_bpid" 2>/dev/null && bridge_is_ours "$_bpid"; then
      info "bridge   running (pid $_bpid)"
    else
      _bridge_down "Its pid file is left from an earlier run."
    fi
  else
    _bridge_down
  fi
}
