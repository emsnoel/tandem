# shellcheck shell=bash
# bin/lib/pause-note-feature.sh: the note for a run paused on its feature review.
#
# Sourced by pause-note.sh, never run. Uses _pn_step from that file.

# _pn_feature_review RUN ROOT REASON FEATURE: the steps for the feature_review
# pause. FEATURE is "failed" when the reviewer judged the feature failed, which
# comes with findings like changes_requested. Otherwise the review found problems.
_pn_feature_review() {
  local reason="${3:-}" feature="${4:-}" q
  q=$(printf %q "$2")
  if [[ -n "$reason" ]]; then _pn_step "Read the findings above."; else _pn_step "Read where the feature review stands." "tandem build status --root $q"; fi
  _pn_step "To fix the findings, append tasks to the plan and get it reviewed clean with tandem-review FILE. Then check git status before you hand off. The resume refuses when git tracks the plan file or lists it as untracked, because the edit changes the checkout, so keep the plan in the ignored plans folder. Then run tandem-handoff --resume FILE."
  [[ "$feature" == failed ]] && _pn_step "Or ask the reviewer again." "tandem build recover --feature-review --root $q"
  _pn_step "To finish without fixes, give the reason. The next tick finishes the run." "tandem build accept --feature-review --because \"TEXT\" --root $q"
}

# _pn_feature_changed RUN ROOT: the steps when the tree changed during the
# feature review. Finishing without the review is not offered, because accept
# refuses a source_mutated pause.
_pn_feature_changed() {
  local q
  q=$(printf %q "$2")
  _pn_step "Look at what changed with git status. Commit any stray changes or set them aside, such as with git stash."
  _pn_step "Then review the tree as it is now." "tandem build recover --feature-review --root $q"
}
