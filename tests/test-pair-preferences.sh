#!/usr/bin/env bash
# Exercise the real pair script and preferences store without a live event socket.
set -uo pipefail
ROOT_DIR=$(cd "$(dirname "$0")/.." && pwd)
. "$ROOT_DIR/tests/lib/pair-worktrees.sh"

# The fake has no shell process to wait for.
export HERDR_PAIR_SHELL_WAIT_MS=50
repo="$TMP/project"
git init -q "$repo" || exit 1
repo=$(cd "$repo" && pwd -P)
printf 'w1:p1\t-\t%s\tclaude\tw1:t1\n' "$repo" > "$FAKE/agents"
history_file="$TMP/state/last-pairing.json"
args=(--builder codex --builder-effort high --reviewer codex --reviewer-effort medium)
OUT=$(pair "$repo" w1:p1 --dry-run "${args[@]}")
[ "$?" -eq 0 ] && [ ! -e "$history_file" ] && ok "dry run leaves no history" || nope "$OUT"
OUT=$(pair "$repo" w1:p1 "${args[@]}")
[ "$?" -eq 0 ] && [ -s "$history_file" ] && [ ! -e "$repo/.tandem.json" ] &&
  ok "a ready pair without a manifest saves history" || nope "$OUT"
if [ -s "$history_file" ]; then
  cp "$history_file" "$TMP/before"
  mkdir "$TMP/other"
  OUT=$(as_pane "$TMP/other" w1:p1 tandem config pairing)
  printf '%s' "$OUT" | jq -e '.last.planner.kind=="claude" and .last.builder.effort=="high" and .last.reviewer.effort=="medium"' >/dev/null &&
    ok "the next checkout sees the saved combination" || nope "$OUT"
  reuse=()
  while IFS= read -r arg; do reuse+=("$arg"); done < <(printf '%s' "$OUT" | jq -r '.reuse_args[]')
  preview=$(as_pane "$TMP/other" w1:p1 tandem config pairing "${reuse[@]}" --reviewer-effort high)
  printf '%s' "$preview" | jq -e '.settings.builder==.last.builder and .settings.reviewer.effort=="high" and .last.reviewer.effort=="medium"' >/dev/null &&
    ok "preview changes only one role without replacing history" || nope "$preview"
  OUT=$(pair "$repo" w1:p1 --builder invalid --reviewer codex)
  [ "$?" -ne 0 ] && cmp -s "$TMP/before" "$history_file" &&
    ok "failed pairing preserves history" || nope "$OUT"
fi
printf 'pair-preferences: passed %d, failed %d\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
