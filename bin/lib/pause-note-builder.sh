# shellcheck shell=bash
# bin/lib/pause-note-builder.sh: the notes for a run paused on its builder or
# another agent: one that quit, never got its task, stopped answering, or is
# held at a dialog or by background work.
#
# Sourced by pause-note.sh, never run. Uses _pn_step, _pn_read_pane,
# _pn_read_log, _pn_stop_wait, _pn_recover, _pn_teardown, _pn_handoff and
# restart_steps from that file, and REVIEWER_REMEDY from lib/reviewer.sh.

# _pn_dispatch_failed RUN ROOT BUILDER REASON: the task never reached a
# working builder. A herdr server that went away is the cause, not the builder
# pane, when the reason says so (#128).
_pn_dispatch_failed() {
  if [[ "${4:-}" == *server_not_running* ]]; then
    _pn_step "Start the Herdr server again and attach to its panes."
    _pn_step "Check the pair. A restart can leave a pane without its agent's name, or start the agent again without tandem's flags, such as its model. Re-run tandem-pair if tandem-status names a problem." "tandem-status"
  else
    _pn_step "Fix the builder pane ${3:-NAME}. A model the CLI rejects, an expired login, a used-up quota or a startup dialog looks like this. Re-run tandem-pair if the pane is gone."
    _pn_step "If the pair has no reviewer: $REVIEWER_REMEDY"
  fi
  restart_steps "$1" "$2"
}

_pn_agent_exited() {
  local q; q=$(printf %q "$2")
  _pn_step "Start the agent again in its pane with tandem-pair. The builder pane is ${3:-unknown} and the reviewer pane is ${4:-unknown}. $_PN_CUSTOM_NAME" "tandem-pair"
  _pn_step "Continue the run once the agent is back." "tandem build recover --root $q"
}

_pn_agent_unsupported() {
  printf 'Tandem types nothing more into this run. If a supported agent in it quit, bring it back first with tandem-pair, because a stop waits for it.\n'
  printf '\nWhat to do:\n'
  _pn_teardown "$1" "$2"
  _pn_step "Pair a supported agent (Codex, Claude or Copilot) with tandem-pair." "tandem-pair"
  _pn_handoff
}

# A paused run holds the writer lease until a stop finishes, and settle-delivery
# refuses a held lease, so the stop comes before giving up on the prompt.
_pn_writer_unknown() {
  local q; q=$(printf %q "$2")
  _pn_read_pane "$4" "Look at the builder pane ${4:-NAME} for the prompt for ${3:-this task}. Work on an earlier task doesn't count. If the builder is working on the task, it read the prompt, so wait. Do step 2 once its turn has ended, and then you are done."
  _pn_step "Let tandem see that the prompt was read." "tandem state recover --run $1 --root $q"
  _pn_step "If it's idle and handed nothing back, abandon the prompt. Clear what blocks the pane first, such as a startup dialog or a provider error. Then stop the run with the next two steps."
  _pn_stop_wait "$2"
  _pn_recover "$1" "$2"
  _pn_step "Export the run to a folder that does not exist yet. The output lists the unresolved deliveries on screen, each with an effect id. Pick the one for the builder's task prompt, not a reviewer prompt or a notice." \
    "tandem state export --run $1 --output /tmp/tandem-export-$1 --root $q"
  _pn_step "Give up on that prompt. Skip this step if the export lists nothing open." \
    "tandem state settle-delivery --run $1 --effect EFFECT --abandon --because WHY --root $q"
  _pn_step "Archive the run." "tandem state archive --run $1 --root $q"
  _pn_handoff
}

# A recover clears this pause only once the builder has taken a new turn, and a
# handback clears it on its own, so both are told apart from the restart. A
# handback the tree keeps from applying stays queued, and each pass logs that the
# tree cannot be captured exactly. Other waits log busy: too.
_pn_builder_silent() {
  _pn_read_pane "$3" "Look at the builder pane ${3:-NAME}."
  _pn_read_log "If the builder handed back and the run did not take it, the bridge log says why. A tree tandem cannot capture exactly holds it, such as an untracked nested repository, a file over 64 MB or a changed submodule. Fix that and the handback applies by itself. The second search shows any other reason a handback waits." "cannot be captured exactly" "busy:"
  _pn_step "If the builder is doing real work, or asked a question you answered in its pane, the run can go on. A handback continues the run by itself. To have tandem watch the builder again before that, run this once the builder has started a new turn. Until it has, the run stays paused." \
    "tandem build recover --root $(printf %q "$2")"
  restart_steps "$1" "$2" alt
}

# A recover clears this pause once the pane is past its dialog. Tandem never
# answers a dialog or presses anything in the pane.
_pn_builder_blocked() {
  _pn_read_pane "$3" "Look at the builder pane ${3:-NAME}. It shows an approval or question dialog."
  _pn_step "Answer the dialog in that pane yourself. Tandem never answers it or presses anything there. A stop waits for the dialog too, so answer or close it whichever way you go on."
  _pn_step "Then let the run go on. This clears the pause once the pane is no longer blocked. While it still is, the run stays paused." \
    "tandem state recover --run $1 --root $(printf %q "$2")"
  restart_steps "$1" "$2" alt
}

# A recover clears this pause once the background work is gone.
_pn_builder_background() {
  _pn_read_pane "$3" "Look at the builder pane ${3:-NAME}'s footer for the running shell or task."
  _pn_step "End the running shell or task in that pane yourself. Tandem never stops background work or presses anything there. A stop waits for it too, so end it whichever way you go on."
  _pn_step "Then let the run go on. This clears the pause once the background work is gone, and the held handback is applied on the next pass." \
    "tandem build recover --root $(printf %q "$2")"
  restart_steps "$1" "$2" alt
}
