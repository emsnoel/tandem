#!/usr/bin/env bash
# Real manifest resolution and start validation. Herdr and launches are
# stubbed, so no prompt reaches an agent.
set -uo pipefail
. "$(cd "$(dirname "$0")" && pwd)/lib/records.sh"
ROOT_DIR=$(cd "$(dirname "$0")/.." && pwd)
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
REPO="$TMP/repo with spaces"; RELAY="$REPO/.tandem-relay"
mkdir -p "$TMP/bin" "$REPO/docs/plans" "$RELAY"
git -C "$REPO" init -q
printf '# Plan\n\n**Goal:** g.\n\n### Task 1: One\n\nDo one.\n' > "$REPO/docs/plans/p.md"
write_builder "$RELAY"; write_reviewer "$RELAY"
(cd "$ROOT_DIR" && go build -o "$TMP/tandem-real" ./cmd/tandem) || exit 1
# A jq that fails: tandem-handoff asks tandem, so any jq call is a bug. The
# stub records start's arguments with the real jq.
export REAL_JQ; REAL_JQ=$(command -v jq) || { echo "need jq" >&2; exit 2; }
REAL_MKTEMP=$(command -v mktemp) || { echo "need mktemp" >&2; exit 2; }
printf '#!/bin/sh\necho "jq was called: $*" >&2\nexit 99\n' > "$TMP/bin/jq"
cat > "$TMP/bin/mktemp" <<MK
#!/usr/bin/env bash
path=\$("$REAL_MKTEMP" "\$@") || exit \$?
[[ -n "\${MKTEMP_LOG:-}" ]] && printf '%s\n' "\$path" >> "\$MKTEMP_LOG"
printf '%s\n' "\$path"
MK
printf '#!/usr/bin/env bash\nexit 0\n' > "$TMP/bin/herdr"
cp "$TMP/bin/herdr" "$TMP/bin/tandem-review"
cat > "$TMP/bin/tandem" <<'STUB'
#!/usr/bin/env bash
case "$1 $2" in
  'paths relay') printf '%s\n' "$RELAY"; exit 0 ;;
  # The plain names, or HERDR_*_NAME, as for a main checkout with no pair.json.
  'paths names') printf '%s\t%s\t%s\n' "${HERDR_PLANNER_NAME:-planner}" "${HERDR_BUILDER_NAME:-builder}" "${HERDR_REVIEWER_NAME:-reviewer}"; exit 0 ;;
  'agent snapshot') printf '%%1\t%s\tidle\n' "$REPO"; exit 0 ;;
  'config project') exec "$TANDEM_REAL" "$@" ;;
  'config feature-review')
    [[ -n "${FR_STUB_ERR:-}" ]] && { printf '%s\n' "$FR_STUB_ERR" >&2; exit 2; }
    exec "$TANDEM_REAL" "$@" ;;
  'build start')
    printf '%s\n' "$@" | "$REAL_JQ" -Rn '[inputs]' > "$CALLS"
    [[ "${REAL_START:-0}" == 1 ]] && exec "$TANDEM_REAL" "$@"
    # A durable dry run: engine, run_id and dry_run, then 11 empty fields.
    printf '%s\0' durable "" true "" "" "" "" "" "" "" "" "" "" ""; exit 0 ;;
esac
exit 0
STUB
chmod +x "$TMP/bin/"*
PASS=0; FAIL=0
ok() { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }
run() {
  rm -f "$TMP/calls"
  OUT=$(env -u TANDEM_BUILD_ENGINE PATH="$TMP/bin:$PATH" HERDR_ENV=1 REPO="$REPO" RELAY="$RELAY" CALLS="$TMP/calls" TANDEM_REAL="$TMP/tandem-real" REAL_START="${REAL_START:-0}" MKTEMP_LOG="${MKTEMP_LOG:-}" FR_STUB_ERR="${FR_STUB_ERR:-}" "$ROOT_DIR/bin/tandem-handoff" "$REPO/docs/plans/p.md" --dry-run "$@" 2>&1); RC=$?
}
args_have() { jq -e --arg f "$1" --arg v "$2" 'index($f) as $i | $i != null and .[$i+1] == $v' "$TMP/calls" >/dev/null; }
no_review_args() { ! jq -e 'any(.[]; . == "--review-delivery" or . == "--acceptance-policy" or . == "--collaboration")' "$TMP/calls" >/dev/null; }
manifest() { printf '%s\n' "$1" > "$REPO/.tandem.json"; }

manifest '{"build_engine":"durable","review_delivery":"mailbox","acceptance_policy":"policies/acceptance policy.json","collaboration":"collab-configured"}'
run
[[ "$RC" == 0 ]] && args_have --review-delivery mailbox && args_have --acceptance-policy "$REPO/policies/acceptance policy.json" && args_have --collaboration collab-configured \
  && ok 'durable handoff forwards manifest settings and resolves policy against root' || nope "configured arguments: $OUT $(cat "$TMP/calls")"
manifest "{\"build_engine\":\"durable\",\"acceptance_policy\":\"$TMP/absolute policy.json\"}"
run
args_have --acceptance-policy "$TMP/absolute policy.json" && ok 'absolute policy stays absolute' || nope 'absolute policy was changed'
manifest '{"build_engine":"durable"}'
run
no_review_args && ok 'unset configuration adds no defaults or invented identifiers' || nope 'unset configuration invented review arguments'
manifest '{"build_engine":"durable","review_delivery":"mailbox"}'
REAL_START=1 run
[[ "$RC" != 0 && "$OUT" == *'--collaboration'* && ! -f "$RELAY/active-run.json" ]] \
  && ok 'incomplete mailbox configuration fails real start validation before launch' || nope "missing collaboration accepted: rc=$RC $OUT"
manifest '{"build_engine":"durable","review_delivery":"mailbox","collaboration":"collab-configured"}'
REAL_START=1 run
[[ "$RC" != 0 && "$OUT" == *'--acceptance-policy'* && ! -f "$RELAY/active-run.json" ]] \
  && ok 'a collaboration without an acceptance policy also fails before launch' || nope "missing policy accepted: rc=$RC $OUT"
rm -f "$TMP/mktemp-log"
manifest '{"build_engine":"durable","feature_review":"yes"}'
MKTEMP_LOG="$TMP/mktemp-log" run
leaked=""
if [[ -f "$TMP/mktemp-log" ]]; then
  while IFS= read -r p; do
    [[ -e "$p" ]] && leaked="$leaked $p"
  done < "$TMP/mktemp-log"
fi
[[ "$RC" != 0 && "$OUT" == *'feature_review in .tandem.json'* && "$OUT" != *'install.sh'* && -z "$leaked" ]] \
  && ok 'invalid feature_review fails and leaves no temp file' || nope "invalid feature_review: rc=$RC leaked='$leaked' $OUT"
FR_STUB_ERR='usage: tandem config <resolve|approve-kind|record-builder|check-command|project|builder|check-kinds|write-manifest> ...' run
[[ "$RC" != 0 && "$OUT" == *'the installed tandem is behind these commands'* ]] \
  && ok 'unknown feature-review subcommand blames the install' || nope "unknown subcommand: rc=$RC $OUT"
FR_STUB_ERR=$'tandem: permission denied\nsecond line' run
[[ "$RC" != 0 && "$OUT" == *"could not read feature_review for $REPO: tandem: permission denied"* && "$OUT" != *'second line'* && "$OUT" != *'install.sh'* ]] \
  && ok 'other feature-review failure prints first line without blaming install' || nope "other failure: rc=$RC $OUT"
manifest '{"build_engine":"durable","feature_review":false}'
run
[[ "$RC" == 0 && -f "$TMP/calls" ]] && ! grep -q -- '"--feature-review"' "$TMP/calls" \
  && ok 'a valid manifest still starts the dry run' || nope "valid manifest after feature_review failure: rc=$RC $OUT"
# A resumed run keeps its own protocol and policy, so new manifest settings
# must not block its recovery.
printf '{"run_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}\n' > "$RELAY/active-run.json"
run --continue
no_review_args && ok 'existing run continues with stored review configuration' || nope 'resume received new review settings'
printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[[ "$FAIL" == 0 ]]
