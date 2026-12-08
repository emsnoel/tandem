# shellcheck shell=bash
# bin/lib/bridge-durable.sh: sourced by bin/tandem-bridge. It drives a durable
# run: it ingests the run's messages, ticks it, and tells the planner when it
# pauses.

# durable_run prints the active run.
durable_run() {
  [[ -f "$MAILBOX/active-run.json" ]] || return 1
  local id
  id=$(tandem state active-run --relay "$MAILBOX" 2>/dev/null) || return 1
  [[ -n "$id" ]] || return 1
  printf '%s\n' "$id"
}

# quarantine_v1 FILE: set aside a task message from the legacy engine, with its
# reason. Nothing can act on one, and the bridge keeps running.
quarantine_v1() {
  local f="$1" dest
  mkdir -p "$MAILBOX/quarantine-v1"
  dest="$MAILBOX/quarantine-v1/$(basename "${f%.taken}")"
  mv -n "$f" "$dest" 2>/dev/null || true
  printf 'a legacy task message arrived, and legacy is gone\n' > "$dest.reason"
  log "set aside $(basename "$dest"): a legacy task message, and legacy is gone"
}

# ingest_durable TAKEN: apply one claimed protocol-2 message.
# `tandem build event ingest` applies or quarantines it and prints one JSON
# object. A non-zero exit means nothing was decided, so the file stays claimed
# for the next pass. Renaming it back to *.json would wake the loop at once
# into the same failure.
ingest_durable() {
  local taken="$1" root st rc=0 settled=() disp="" why="" err=""
  root=$(dirname "$MAILBOX")
  st=$(tandem agent status "$BUILDER_NAME" 2>/dev/null || printf unknown)
  case "$st" in idle|done) settled=(--session-settled) ;; esac
  tandem build event ingest --root "$root" --claimed "$taken" ${settled[@]+"${settled[@]}"} --fields \
    >"$FIELDS" 2>"$MAILBOX/.last_error" || rc=$?
  if (( rc != 0 )); then
    err=$(tail -1 "$MAILBOX/.last_error" 2>/dev/null || true)
    log "$(basename "$taken"): not applied yet (rc $rc), kept for the next pass: $err"
    if [[ "$err" == *"has not settled"* ]]; then
      report_unsettled "$taken" "$st"
    fi
    return
  fi
  rm -f "$taken.unsettled-since" "$taken.unsettled-notified"
  { read_field disp; read_field why; } <"$FIELDS"
  log "$(basename "$taken"): $disp${why:+ $why}"
}

# report_unsettled TAKEN STATUS: when a queued handback has repeatedly failed to
# apply with "has not settled" for at least UNSETTLED_NOTICE_SECONDS, log once
# and notify the planner with the builder pane, the `herdr agent explain` rule
# holding it in working, and the Ctrl+L workaround.
report_unsettled() {
  local taken="$1" st="$2" since_file="$taken.unsettled-since" mark="$taken.unsettled-notified"
  local now since elapsed threshold pane="" explain="" msg="" base id snap=""
  [[ -f "$mark" ]] && return 0
  now=$(date +%s)
  since=$(cat "$since_file" 2>/dev/null || true)
  if ! [[ "$since" =~ ^[0-9]+$ ]]; then
    printf '%s\n' "$now" > "$since_file"
    since="$now"
  fi
  threshold="${UNSETTLED_NOTICE_SECONDS:-180}"
  [[ "$threshold" =~ ^[0-9]+$ ]] || threshold=180
  elapsed=$(( now - 10#$since ))
  (( elapsed >= 10#$threshold )) || return 0

  if snap=$(tandem agent snapshot "$BUILDER_NAME" 2>/dev/null) && [[ -n "$snap" ]]; then
    IFS=$'\t' read -r pane _ _ <<<"$snap"
  fi
  pane="${pane:-$BUILDER_NAME}"
  explain=$(herdr agent explain "$BUILDER_NAME" 2>/dev/null || true)
  [[ -n "$explain" ]] || explain="(herdr agent explain unavailable)"

  base=$(basename "$taken")
  id="${base%.json.taken}"
  log "$base: queued handback waiting ${elapsed}s for $BUILDER_NAME (pane $pane, status $st) to settle; notifying $PLANNER_NAME"
  msg="A queued handback ($base) has been waiting ${elapsed}s because $BUILDER_NAME (pane $pane) still reads as $st (has not settled).

herdr agent explain $BUILDER_NAME:
$explain

If $BUILDER_NAME has already finished its turn and Herdr is misreading the pane as working, press Ctrl+L in pane $pane to redraw it. The bridge will apply the queued handback as soon as the pane reads idle."
  if send_planner "unsettled-$id" notice tandem "$msg" "$mark"; then
    printf '%s\n' "$now" > "$mark"
  fi
}

# drive_durable VERB [ARGS...]: give the run's controller one step (tick
# or recover). A non-zero exit is logged and the loop goes on. A tick that fails
# still prints the run when it can read it, and a pause in those fields is
# reported, because a failure that repeats on every pass would otherwise hide
# it. Exit 3 is the writer lease, which `tandem build recover` resolves.
drive_durable() {
  local verb="$1" root rc=0 run="" state="" code="" skipped=""
  root=$(dirname "$MAILBOX")
  tandem build "$verb" --root "$root" "${@:2}" --fields >"$FIELDS" 2>"$MAILBOX/.last_error" || rc=$?
  { read_field run; read_field state; read_field code; read_field skipped; } <"$FIELDS"
  if (( rc != 0 )); then
    log "build $verb: exit $rc: $(tail -1 "$MAILBOX/.last_error" 2>/dev/null)"
  elif [[ -n "$skipped" ]]; then
    log "build $verb: run $run skipped ($skipped)"
  else
    log "build $verb: run $run $state${code:+ ($code)}"
  fi
  report_pause "$root" "$run" "$state" "$code"
}

# report_pause ROOT RUN STATE CODE: tell the planner once when the run
# pauses, since a paused run waits for a person. The run and pause code are
# recorded beside the queue in pause-reported only after the planner got the
# note, and a running run clears the mark. A failed send is retried: the retry
# time (epoch seconds) is in pause-retry-at and the wait and pause key are in
# pause-retry-delay. The wait starts at 30 seconds, doubles and stops at 300.
# One failed send holds the loop for as long as any send does (up to
# PROMPT_TIMEOUT_MS), and a pass before the retry time sends nothing, so the
# loop keeps ticking. A crash between a send and the mark can repeat one note,
# which is better than a note nobody got. The words come from pause_note, which
# tandem-pause-note prints too.
report_pause() {
  local root="$1" run="$2" state="$3" code="$4" dir mark key reason="" task="" builder="" reviewer="" plan="" collab="" feature="" limit="" msg now at delay="" dkey="" _
  [[ -n "$run" && -d "$MAILBOX/durable/$run" ]] || return 0
  dir="$MAILBOX/durable/$run"
  mark="$dir/pause-reported"
  if [[ "$state" != paused ]]; then
    [[ "$state" == running ]] && rm -f "$mark" "$dir/pause-retry-at" "$dir/pause-retry-delay"
    return 0
  fi
  key="$run ${code:-paused}"
  [[ "$(cat "$mark" 2>/dev/null)" == "$key" ]] && return 0
  now=$(date +%s)
  { IFS=$'\t' read -r delay dkey <"$dir/pause-retry-delay"; } 2>/dev/null || true
  # Both files are read back as numbers, so a damaged one is dropped, never run
  # through the arithmetic below.
  [[ "$delay" =~ ^[0-9]+$ ]] || delay=""
  at=$(cat "$dir/pause-retry-at" 2>/dev/null || true)
  # A retry time belongs to the pause that failed, not to a different code.
  if [[ "$dkey" != "$key" ]]; then
    delay=""
  elif [[ "$at" =~ ^[0-9]+$ ]] && (( now < 10#$at )); then
    return 0
  fi
  # The status fields are state, code, dispatch, reason, task, builder, reviewer, plan, collaboration,
  # task_number, task_count, attempt, phase, feature_review and review_limit. Feature_review is open, unsent, failed or changed, and empty otherwise.
  if tandem build status --root "$root" --fields >"$FIELDS" 2>/dev/null; then
    { read_field _; read_field _; read_field _; read_field reason; read_field task; read_field builder; read_field reviewer; read_field plan; read_field collab; read_field _; read_field _; read_field _; read_field _; read_field feature; read_field limit; } <"$FIELDS"
  fi
  msg=$(pause_note "$code" "$run" "$root" "$task" "$builder" "$reviewer" "$reason" "$plan" "$collab" "$MAILBOX" "$feature" "$limit")
  log "run $run paused ($code); telling $PLANNER_NAME"
  if send_planner "pause-$run-${code:-paused}" notice tandem "$msg" "$mark"; then
    printf '%s\n' "$key" > "$mark"
    rm -f "$dir/pause-retry-at" "$dir/pause-retry-delay"
    return 0
  fi
  delay=$(( 10#${delay:-0} * 2 )); (( delay >= 30 )) || delay=30; (( delay <= 300 )) || delay=300
  printf '%s\n' "$(( now + delay ))" > "$dir/pause-retry-at"
  printf '%s\t%s\n' "$delay" "$key" > "$dir/pause-retry-delay"
  log "run $run: the pause note will be sent again in ${delay}s"
}
