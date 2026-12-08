#!/usr/bin/env bash
# The pause note for a feature review (bin/lib/pause-note-feature.sh).
# No Herdr: the notes are built from the pause note library alone.
set -uo pipefail
ROOT_DIR=$(cd "$(dirname "$0")/.." && pwd)

PASS=0; FAIL=0
ok()   { printf '  ok   %s\n' "$1"; PASS=$((PASS+1)); }
nope() { printf '  FAIL %s\n' "$1"; FAIL=$((FAIL+1)); }
has()  { case "$2" in *"$3"*) ok "$1" ;; *) nope "$1 (missing: $3): $2" ;; esac; }
lack() { case "$2" in *"$3"*) nope "$1 (found: $3): $2" ;; *) ok "$1" ;; esac; }

# shellcheck source=../bin/lib/reviewer.sh
. "$ROOT_DIR/bin/lib/reviewer.sh"
# shellcheck source=../bin/lib/pause-note.sh
. "$ROOT_DIR/bin/lib/pause-note.sh"

RUN=0123456789abcdef0123456789abcdef

printf '== an open feature review ==\n'
OUT=$(pause_note review_unknown "$RUN" /r "" b rev "The reviewer was asked to review the whole feature." "" "" /m open)
has "an open feature review explains a late reply is ignored" "$OUT" "a late reply to it is ignored"
lack "an open feature review does not say to type the prompt again" "$OUT" "Type the feature review prompt again"
has "an open feature review is asked again by recover" "$OUT" "tandem build recover --feature-review --root /r"
has "and can be finished without the review" "$OUT" "tandem build accept --feature-review --because"
lack "it offers no review-record" "$OUT" "review-record"
lack "and no task waive" "$OUT" "--task"

printf '\n== an unsent feature review ==\n'
OUT=$(pause_note review_unknown "$RUN" /r "" b rev "The reviewer was asked to review the whole feature." "" "" /m unsent)
has "an unsent feature review says to type the prompt again" "$OUT" "Type the feature review prompt again"
has "an unsent feature review is typed again by recover" "$OUT" "tandem build recover --feature-review --root /r"
has "and can be finished without the review" "$OUT" "tandem build accept --feature-review --because"
lack "it offers no review-record" "$OUT" "review-record"
lack "and no task waive" "$OUT" "--task"
OUT=$(pause_note review_unknown "$RUN" /r "" b rev "The reviewer hit its usage limit: ■ You've hit your usage limit. try again at 11:03 AM." "" "" /m open true)
has "an open feature review with usage limit offers wait or switch" "$OUT" "tandem-pair --reviewer KIND"
has "and still offers recover" "$OUT" "tandem build recover --feature-review --root /r"
has "and still offers accept" "$OUT" "tandem build accept --feature-review --because"
lack "and does not tell planner to read a reply" "$OUT" "Read the reviewer pane for its reply"

printf '\n== feature_review ==\n'
OUT=$(pause_note feature_review "$RUN" /r task-7 b r "")
lack "feature_review has its own note" "$OUT" "has no note for"
has "feature_review names the whole feature" "$OUT" "whole feature"
has "feature_review offers the finish without fixes" "$OUT" "tandem build accept --feature-review"
has "feature_review offers the resume" "$OUT" "tandem-handoff --resume"
lack "a feature review that asked for changes is not recovered" "$OUT" "tandem build recover"
OUT=$(pause_note feature_review "$RUN" /r task-7 b r "" "" "" /m failed)
has "a failed feature review is asked again by recover" "$OUT" "tandem build recover --feature-review --root /r"
has "a failed feature review says it failed" "$OUT" "failed"
lack "a failed feature review did not find problems" "$OUT" "found problems"
has "a failed feature review can be finished without it" "$OUT" "tandem build accept --feature-review --because"
OUT=$(pause_note feature_review "$RUN" /r task-7 b r "The feature has no tests." "" "" /m failed)
has "a failed verdict shows the findings" "$OUT" "Read the findings above."
has "a failed verdict offers the fix-tasks resume" "$OUT" "tandem-handoff --resume"
has "a failed verdict offers recover" "$OUT" "recover --feature-review"
has "a failed verdict offers the finish" "$OUT" "--feature-review --because"
lack "a failed verdict is not called no verdict" "$OUT" "no verdict"
printf '\n== source_mutated during the feature review ==\n'
OUT=$(pause_note source_mutated "$RUN" /r task-7 b r "" "" "" /m changed)
has "a changed tree says to look at git status" "$OUT" "git status"
has "a changed tree is reviewed again by recover" "$OUT" "recover --feature-review"
lack "a changed tree has no resume" "$OUT" "tandem-handoff --resume"
lack "a changed tree has no finish without review" "$OUT" "--feature-review --because"
OUT=$(pause_note source_mutated "$RUN" /r task-7 b r "" "" "" /m "")
has "a plain source_mutated note keeps the task steps" "$OUT" "git status"
lack "a plain source_mutated note has no feature recover" "$OUT" "recover --feature-review"
OUT=$(pause_note feature_review "$RUN" /r task-7 b r "" "" "" /m changes_requested)
has "a changes_requested note keeps found problems" "$OUT" "found problems"
has "a changes_requested note keeps the resume" "$OUT" "tandem-handoff --resume"
lack "a changes_requested note has no recover step" "$OUT" "tandem build recover"
for f in pause-note.sh pause-note-feature.sh; do
  n=$(wc -l < "$ROOT_DIR/bin/lib/$f" | tr -d ' ')
  [ "$n" -lt 300 ] && ok "$f is under 300 lines" || nope "$f has $n lines"
done

printf '\ntests/test-pause-note-feature: passed %d, failed %d\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
