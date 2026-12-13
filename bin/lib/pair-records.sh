# bin/lib/pair-records.sh: record the pair and start the relay bridge.
#
# Sourced by bin/tandem-pair, never run. The functions read and set its
# globals; tandem makes the decisions and returns NUL fields in $FIELDS.

# bin/tandem-pair sets and reads the globals, which shellcheck cannot see from
# this file alone.
# shellcheck shell=bash disable=SC2034,SC2153

# resolve_bcwd: find the builder pane's own cwd.
# builder.json must be written where its readers look: tandem-handoff uses the
# pane's cwd from `agent snapshot` and tandem-verdict uses its own $PWD. The
# split cwd can differ, for an adopted agent or a planner in a subdirectory.
# BCWD is not walked to the git toplevel, because neither reader walks.
resolve_bcwd() {
  BCWD=""; MB_ROOT=""
  if ! (( DRY_RUN )); then
    rc=0
    _snap=$(tandem agent snapshot "$BUILDER_NAME" 2>/dev/null) || rc=$?
    if (( rc == 0 )); then
      # Not `read`: tabs are IFS whitespace, so an empty cwd would collapse and
      # the status would land in BCWD.
      BCWD=${_snap#*$'\t'}; BCWD=${BCWD%%$'\t'*}
    fi
    BCWD="${BCWD:-${CWD_OVERRIDE:-$PWD}}"
    # MB_ROOT is the checkout's toplevel, used only by the relay bridge. The
    # relay never follows the builder to another checkout.
    MB_ROOT="$ROOT"
    [[ "$(checkout_of "$BCWD")" == "$(checkout_of "$ROOT")" ]] \
      || die "the builder's folder $BCWD is outside this checkout $ROOT. The panes are set up, but nothing was recorded, so the pair cannot work. Close the builder pane in $BCWD, or run tandem-pair from that pane's checkout."
  fi
}

# record_builder: record the builder's identity.
# One record that tandem-verdict and the gate read, so they never resolve the
# values again and disagree. It is resolved with the same override flags as the
# launch spec. For an adopted builder it records what tandem asked for, which
# may differ from how the agent was started (see guide/refusals.md). A dry run resolves
# it too, to show the record a real run would write. tandem refuses an empty
# kind or autonomy, which the gate would refuse every review on.
record_builder() {
  IDENTITY_MAILBOX=""
  if (( ! DRY_RUN )); then
    # A separate name from MAILBOX, because the bridge's mailbox comes from the
    # walked root and can differ.
    IDENTITY_MAILBOX=$(tandem paths relay --root "$BCWD" 2>/dev/null) \
      || die "could not resolve the relay mailbox to record the builder identity."
  fi
  _dry=""; (( DRY_RUN )) && _dry=--dry-run
  _rc=0
  tandem config record-builder ${IDENTITY_MAILBOX:+--relay "$IDENTITY_MAILBOX"} ${_dry:+$_dry} \
    --root "$ROOT" --cwd "$SPLIT_CWD" \
    ${OV_BUILDER_KIND:+--kind "$OV_BUILDER_KIND"} \
    ${OV_BUILDER_MODEL:+--model "$OV_BUILDER_MODEL"} \
    ${OV_BUILDER_EFFORT:+--effort "$OV_BUILDER_EFFORT"} \
    ${OV_BUILDER_AUTONOMY:+--autonomy "$OV_BUILDER_AUTONOMY"} \
    ${ADOPTED_KIND:+--adopted "$ADOPTED_KIND"} \
    >"$FIELDS" || _rc=$?
  case "$_rc" in
    0) ;;
    20) exit 20 ;;  # tandem printed why
    33) die "the builder resolved with no kind or no autonomy, so the review gate would refuse every review. Check the builder settings in .tandem.json." ;;
    *) die "could not record the builder identity${IDENTITY_MAILBOX:+ in $IDENTITY_MAILBOX}." ;;
  esac
  { IFS= read -r -d '' _kind; IFS= read -r -d '' _autonomy; IFS= read -r -d '' _model; IFS= read -r -d '' IDENTITY; } < "$FIELDS" || true

  if (( DRY_RUN )); then
    printf '  [dry-run] would record builder identity: %s\n' "$IDENTITY"
  else
    info "recorded builder identity: $_kind/$_autonomy${_model:+ on $_model}"
  fi
}

# record_reviewer: record the reviewer.
# Written beside builder.json. A pair with no reviewer leaves an earlier record
# alone. model_measured says whether the launch model is known: a reviewer
# started here has it, a running one keeps the earlier record only for the same
# name and kind (config.NextReviewer).
record_reviewer() {
  if [[ -n "$REVIEWER_PANE" ]]; then
    _rrelay="${IDENTITY_MAILBOX:-$(tandem paths relay --root "${BCWD:-$SPLIT_CWD}")}"
    _rargs=(--relay "$_rrelay" --kind "$REVIEWER_KIND" --name "$REVIEWER_NAME" --autonomy "$REVIEWER_AUTONOMY")
    (( REVIEWER_STARTED )) && _rargs+=(--started --model "$REVIEWER_MODEL")
    (( DRY_RUN )) && _rargs+=(--dry-run)
    tandem reviewer record "${_rargs[@]}" >"$FIELDS" \
      || die "could not record the reviewer in $_rrelay/reviewer.json"
    { IFS= read -r -d '' _rmodel; IFS= read -r -d '' REVIEWER_REC; } < "$FIELDS" || true
    if (( ! REVIEWER_STARTED )); then
      # A running reviewer keeps its settings, so warn when the resolved values
      # differ. Effort is not recorded, so a declared effort is always reported.
      if [[ -n "$REVIEWER_MODEL" && "$REVIEWER_MODEL" != "$_rmodel" ]]; then
        info "         declared reviewer model '$REVIEWER_MODEL' is UNENFORCED on a running reviewer${_rmodel:+ (it was started with '$_rmodel')}. Close it and re-pair to apply it."
      fi
      if [[ -n "$REVIEWER_EFFORT" ]]; then
        info "         declared reviewer effort '$REVIEWER_EFFORT' is UNENFORCED on a running reviewer. Close it and re-pair to apply it."
      fi
    fi
    if (( DRY_RUN )); then
      printf '  [dry-run] would record reviewer: %s\n' "$REVIEWER_REC"
    else
      info "recorded reviewer: $REVIEWER_KIND as '$REVIEWER_NAME'${_rmodel:+ on $_rmodel}"
    fi
  fi
}

# start_bridge: start the relay bridge.
# A sandboxed agent that cannot reach the Herdr socket queues its questions in
# the mailbox, and this unsandboxed watcher delivers them.
start_bridge() {
  BRIDGE_FAILED=0
  if (( ! DRY_RUN )); then
    MAILBOX=$(tandem paths relay --root "$MB_ROOT") \
      || die "the installed tandem is behind these commands (no 'tandem paths'); re-run install.sh."
    mkdir -p "$MAILBOX/q" "$MAILBOX/a"
    ensure_relay_ignored "$MB_ROOT"

    # Record the builder's cwd in the walked mailbox, so tandem-unpair can find the
    # identity mailbox after the builder pane is gone. It stores the path, not the
    # mailbox, so unpair re-resolves it before its rm -rf guard.
    printf '%s\n' "$BCWD" > "$MAILBOX/builder-cwd.tmp" \
      && mv "$MAILBOX/builder-cwd.tmp" "$MAILBOX/builder-cwd" \
      || info "WARNING could not record the builder cwd in $MAILBOX/builder-cwd; tandem-unpair may leave the identity mailbox behind."
    # The builder's and the reviewer's panes never see this pane's
    # environment, so their handbacks and verdicts read the names here
    # (lib/pair-identity.sh).
    record_pair "$MAILBOX" \
      || info "WARNING could not record the pair's names in $MAILBOX/pair.json; verdicts and handbacks may go to the wrong planner."

    # The bridge writes bridge.pid itself and refuses to start while another
    # live bridge holds it (lib/bridge-lock.sh), so a running one is reused.
    # check_relay_owner has shown that a live bridge belongs to this pane. One
    # that delivers to another name is this pane's pair under its old name,
    # from before a rename, so it is restarted for the new one.
    BRIDGE_PID_FILE="$MAILBOX/bridge.pid"
    _bpid=$(cat "$BRIDGE_PID_FILE" 2>/dev/null || true)
    if [[ -f "$MAILBOX/bridge.stop" ]]; then
      if bridge_alive "$_bpid"; then
        if ! stop_bridge_wait "$_bpid"; then
          for _ in $(seq 1 350); do
            bridge_alive "$_bpid" || break
            sleep 0.1
          done
        fi
        if bridge_alive "$_bpid"; then
          die "the relay bridge (pid $_bpid) is still stopping; run tandem-pair again once it has exited."
        fi
        # Remove bridge.stop only after the old bridge has exited so it still
        # sees the stop request if signalling was refused or delayed.
        rm -f "$MAILBOX/bridge.stop"
        info "the relay bridge (pid $_bpid) was stopping, so a new one is started."
      else
        rm -f "$MAILBOX/bridge.stop"
      fi
    fi
    if bridge_alive "$_bpid" && _bowner=$(bridge_planner "$_bpid") && [[ "$_bowner" != "$PLANNER_NAME" ]]; then
      info "the relay bridge (pid $_bpid) delivers to '$_bowner', so it is restarted for '$PLANNER_NAME'."
      stop_bridge_wait "$_bpid" \
        || info "WARNING the old relay bridge (pid $_bpid) did not stop; stop it by hand and run tandem-pair again."
    fi
    if bridge_alive "$_bpid"; then
      info "relay bridge already running (pid $_bpid)."
    else
      rm -f "$MAILBOX/bridge.ready" "$MAILBOX/bridge.stop"
      # set -m starts the bridge in a process group of its own. Without it, the
      # bridge shares the group of the shell that ran tandem-pair, often an
      # agent's tool shell, and a signal to that group as the agent exits kills
      # it. nohup only covers SIGHUP.
      set -m
      nohup tandem-bridge --mailbox "$MAILBOX" --planner "$PLANNER_NAME" \
        >>"$MAILBOX/bridge.log" 2>&1 &
      _launched=$!
      set +m
      for _ in $(seq 1 50); do [[ -f "$MAILBOX/bridge.ready" ]] && break; kill -0 "$_launched" 2>/dev/null || break; sleep 0.1; done
      _bpid=$(cat "$BRIDGE_PID_FILE" 2>/dev/null || true)
      if [[ "$_bpid" == "$_launched" ]] && kill -0 "$_launched" 2>/dev/null; then
        info "relay bridge started (pid $_launched) watching $MAILBOX/q"
      elif [[ "$_bpid" != "$_launched" ]] && bridge_alive "$_bpid"; then
        info "relay bridge already running (pid $_bpid)."
      else
        BRIDGE_FAILED=1
        info "WARNING relay bridge failed to start; see $MAILBOX/bridge.log"
      fi
    fi
  fi
}
