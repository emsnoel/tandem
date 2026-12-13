---
name: tandem-pair
description: Run a tandem pair as the planner, in the pane a person works in. Use with or without .tandem.json when you choose or reuse a pairing, send a plan to review or to the builder, or get a message from tandem about a verdict, a handback or a question. Not for a builder or reviewer that tandem started.
---

# Running a tandem pair

You are the planner. tandem runs a builder and a reviewer in other panes.

## Choose a pair

Only run this step when the user wants to pair. For an incoming message or an
existing pair's review or handoff, go straight to the relevant section.

1. Run `tandem config pairing` in the target checkout. It reads preferences without
   starting panes. No `.tandem.json` is needed. Never run `tandem-init` or edit the
   project to store these choices unless the user asks.
2. Show the last successful pairing (`last`) as a short table of planner, builder and
   reviewer with kind, model and effort. Label missing values as defaults. Offer to
   reuse it, change any role, or choose a new combination. If there is no history,
   start with `settings` and offer installed kinds for missing roles. A reviewer
   can use the same CLI as the builder in its own pane. Flag missing executables
   using `installed` and offer replacements. Never silently substitute a kind.
3. Compare the planner with `current_planner`. If unknown, verify the pane with
   `herdr agent list`. Planner model and effort are configured preferences, not a
   measurement of this chat. If a different planner is wanted, give the user
   `tandem planner KIND` to run in a Herdr shell in this checkout, along with the
   selected builder and reviewer flags to pass to the skill there. Stop here.
   Never rename the current chat to pretend it changed agents.
4. For reuse, take `reuse_args` as separate, safely quoted arguments. Never evaluate
   saved text as shell code. For a changed role replace its kind and drop its old
   model and effort unless explicitly selected. Use `--builder`, `--reviewer` and
   their `-model` and `-effort` flags. Preview with `tandem config pairing` and the
   proposed flags. Show any differences in `settings` caused by local defaults.
   Leave existing project choices as defaults unless the user selects an override.
5. **Wait for confirmation of the combination before pairing.** A yes to the
   displayed, unchanged combination is enough. If the user cancels, stop.
   Run `tandem-pair` with the confirmed flags. It runs doctor with those same
   choices. Report failures and any existing panes that kept different settings.
   Never close a running pane or bypass doctor to force a change.

## Send a plan

1. `tandem-review FILE`. The tandem-plan skill covers how to write the plan.
2. `tandem-handoff FILE` once the review is clean.

## After a review or a handoff

End your turn. tandem wakes you with the verdict, the handback or a question. Do not
poll `tandem-status`. tandem types each message into your pane once you are idle.

## After the build finishes

Review the whole feature before you commit. Each task's review saw only that task's
patch, so no one has yet read the tasks together against the codebase's own rules.

1. Run the user's code-review skill on the branch's changes against the base branch,
   for example `/code-review` in Claude Code. If the user has no such skill, read the
   whole diff yourself against the repo's conventions file and its existing patterns.
2. If the review finds nothing, commit.
3. If it finds problems, show them to the user. For the ones they want fixed, write a
   short fix plan, get it reviewed clean with `tandem-review FILE`, and run
   `tandem-handoff FILE` while the pair is still up. Commit once that build finishes.

Send fixes through the builder, not edits in this pane, so the check and the task
review see them.

## A run that stopped

tandem's note says what stopped the run and the steps to take. `tandem-pause-note --root DIR`
prints it again. To go on after a stop:

1. Fix the cause.
2. If the fix edited the plan, get it reviewed clean with `tandem-review FILE`.
3. Run `tandem-handoff --resume FILE`. It stops and archives the run itself, keeps the tasks
   it accepted up to the first one whose text changed, and starts there. A task under repair
   gets its open findings.

It refuses, and starts nothing, if the files changed since the run stopped. Tell the user
what changed rather than discarding it yourself. A plain `tandem-handoff FILE` starts again
at task 1.

## A relayed question

Write your answer to the exact path the message names, within 5 minutes. The asker
cannot see this conversation, so put everything it needs in the file.

## Overruling a review

When the reviewer objects and you are sure the objection is wrong, run
`tandem-handoff --override-review ID --because "TEXT"`. The builder reads the reason
in every task. If the objection is right, fix the plan and review it again.

## What only a person decides

- `tandem-pair` exits 23 and names a pane: that pane is at a dialog. Do not answer it
  or press keys in it. Tell the user, and pair again once they say it is done.
- tandem asks to approve a kind (`--approve-kind`). Ask the user. Never pass it yourself.
- tandem says another pane holds your name. Ask the user which pane to free.
