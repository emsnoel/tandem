# bin/lib/handoff-bridge.sh: the relay bridge a hand-off relies on (#186).
#
# Sourced by bin/tandem-handoff, never run. A run sends its first task from the
# handoff's own tick, and every later step from the relay bridge's ticks. A
# herdr restart stops the bridge, so a run made then would wait for a send
# nothing makes.

# bin/tandem-handoff sets and reads the globals, which shellcheck cannot see
# from this file alone.
# shellcheck shell=bash disable=SC2034,SC2153,SC2154

# shellcheck source=bridge-lock.sh
. "${HANDOFF_LIB:-${BASH_SOURCE[0]%/*}}/bridge-lock.sh"

# relay_bridge_running: the mailbox's bridge is alive and not asked to stop.
relay_bridge_running() {
  local pid
  pid=$(cat "$MAILBOX/bridge.pid" 2>/dev/null || true)
  bridge_alive "$pid" && [[ ! -f "$MAILBOX/bridge.stop" ]]
}

# require_bridge: refuse before any run is archived or made when no relay
# bridge runs. A dry run only says so.
require_bridge() {
  relay_bridge_running && return 0
  if (( DRY_RUN )); then
    info "WARNING the relay bridge is not running, so a real hand-off would refuse. Run tandem-pair to start it."
    return 0
  fi
  cat >&2 <<MSG
tandem-handoff: the relay bridge is not running, so nothing would move the run on.

  THE PLAN WAS NOT DELIVERED. No run was started or archived.

  A herdr restart stops the bridge, and starts the builder and the reviewer
  again without tandem's flags. tandem-pair starts the bridge again and checks
  both agents. Run it, then hand off again:

    tandem-pair
    tandem-status
MSG
  exit 1
}
