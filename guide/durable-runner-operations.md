# Durable runner operations

This guide covers what an operator needs to inspect, move or undo a run. Commands marked "sample" are checked against the CLI's usage text by
`TestOperationsCommandsMatchUsage`.

## Builder kinds

The builder kinds are Codex, Claude and Copilot. Each has a verified way to start a fresh
conversation; Copilot's is confirmed from its own process log, because Herdr cannot see it.
`tandem build start` refuses any other kind, such as the discontinued OpenCode, before it
creates anything. `tandem-handoff` refuses a pair recorded with one, and
`tandem-pair` refuses to use a pane running one.

A run an older tandem started with such a kind pauses as `agent_unsupported`, and tandem types
nothing more into it. To close it, run `tandem build stop`, `tandem build tick`, `tandem state
recover --run ID` and `tandem state archive --run ID`. A stop waits for the builder's pane to
settle. If a discontinued builder's pane is gone, tandem counts it as stopped. A supported
builder in a mixed run has to come back first, because a person can restart it.

When the stop finishes, tandem cancels any unconfirmed prompt addressed to a discontinued
kind's pane, because that pane can never confirm it. An unconfirmed prompt addressed to a
supported kind's pane still blocks the archive until that agent returns its nonce or you
settle it (see An unknown delivery). So does a discontinued kind's prompt on a run whose stop
finished before the upgrade, because no stop runs again for it. That run leaves through
`tandem state settle-delivery`.

## Where things live

| What | Where |
|---|---|
| State home | `$TANDEM_STATE_HOME`, else `<user config dir>/tandem/state` (macOS: `~/Library/Application Support/tandem/state`) |
| Checkout registry | `<state home>/registry.json`, locked by `registry.lock` |
| One checkout's state | `<state home>/<checkout id>/state.sqlite` |
| Artifacts | `<state home>/<checkout id>/artifacts/sha256/<first two hex>/<hash>` |
| Locks | `<state home>/<checkout id>/locks/` (`operation.lock`, one `tick-<run>.lock` per run) |
| Schema-upgrade backups | `<state home>/<checkout id>/backups/state-v<N>-<random>.sqlite` |
| Relay (transport only) | `<repo>/.tandem-relay/` |
| Durable run marker | `<repo>/.tandem-relay/active-run.json` |
| Marker of an archived run | `<repo>/.tandem-relay/active-run.<run id>.archived.json` |
| Run mailbox | `<repo>/.tandem-relay/durable/<run id>/` (`manifest.json`, `q/`, `payloads/`, `quarantine/`) |

The relay is transport. Deleting it never deletes a run: the rows and artifacts are in the
state home, which is deliberately outside the checkout and outside any relay.

## Looking at a run

Samples:

    tandem state status --json --root DIR
    tandem build status --root DIR --json
    tandem build usage --root DIR --json
    tandem task context --attempt ID --explain --json --root DIR

`state status` says whether a store exists, its schema, the current run and why it is
paused. `build status` lists tasks and attempts with their implementation, check and
review states. `build usage` prints null for what is unknown. Unknown usage is never zero.
It reports the builder, repair and reviewer roles apart. Each review in the reviewer pane
is read from its own conversation. The whole-feature review has no job to count against,
so its tokens are left out and a note says so. Task and run budgets count the builder and
repair roles only, so a review whose log cannot be read never pauses a run.

## An unknown delivery

A prompt that was typed but not confirmed is `delivery_unknown`. Tandem never types it
again: only the builder returning the prompt's nonce proves it was read. The run pauses
with `writer_unknown`, and no new task starts while a writer is uncertain. A builder prompt typed
but not seen to start first waits 90 seconds for the builder's own acknowledgement, because Herdr
does not always show a turn starting.

1. Look at the pane. If the builder is working on the task, it read the prompt.
2. Export the run and read the manifest. Every unresolved delivery is listed under
   `unresolved`, with its effect id.

       tandem state export --run ID --output PATH --root DIR

3. If the builder read it, it can acknowledge with the identity from its prompt
   (`tandem-handback --root DIR --task N --run ID --attempt ID --job ID --effect ID --nonce ID --started`).

   Durable task acknowledgements and handbacks use the active-run marker and the
   identity from the task prompt. Run the commands as printed even if your agent
   shell does not inherit `HERDR_ENV` or `HERDR_ROLE`. Keep every identity flag.
   `--root` names the run's repo, so the command works from any directory.
   Without it, tandem-handback looks for the run in the current directory's repo.

   Then reconcile:

       tandem state recover --run ID --root DIR

4. If the builder is working, wait. If it is idle and handed nothing back, stop the run and
   wait for it to settle. Until the stop finishes the run holds the writer lease, and giving
   up refuses a held lease. A stop settles only a prompt addressed to a discontinued kind's
   pane (see the builder kinds above). On a stopped run `state recover` acknowledges a prompt
   whose nonce the agent queued, so a late nonce closes the delivery without resuming the run.
   It does not apply a builder's submission. For anything still open, give up on the prompt:

       tandem state settle-delivery --run ID --effect ID --abandon --because "why" --root DIR

   This is the one way to close a delivery without its nonce, and it holds whether or not the
   agent read the prompt. `--abandon` and `--because` are required. It refuses a pane seen
   working or at a dialog, a pane Herdr cannot answer for, a pane that reports no status, and
   a prompt with an acknowledgement still queued, which `state recover` takes. A pane that is
   gone is allowed, because a discontinued pane can never come back. The planner's pane is not looked
   at, because the planner is who runs the command. The prompt is cancelled, the job waiting
   on it ends, and the statement is kept as a `delivery_abandoned` event in the run's log and
   export. With no session bound, the launch's reservation goes back and its source ends. With
   one bound its usage may be real, so that stays. Tandem does not type the prompt again and
   does not treat it as read. Any files the agent changed stay in your tree and aren't counted
   as accepted work, so check `git status` before restarting. A run with an unresolved
   delivery cannot be archived or rebound until it is closed, and the archive's refusal prints
   this command with the effect id.

If the builder's pane is gone, a stop stays `stopping`, because a gone builder is not a builder
seen to have stopped, and the stop keeps the writer lease. Giving up cannot end that. Bring the
agent back with `tandem-pair`, which takes the builder's name from `.tandem-relay/pair.json`, and
wait again (`tandem build wait --root DIR --until paused --tick --timeout 120000`).

`state recover` also ends any builder job whose attempt is already settled. On a stopped run
it ends every other job left open as well, except one whose prompt is still open, which ends
when that delivery closes. A run that an older tandem drove can hold such jobs, and they
block its archive (see Rollback and downgrade below).

`state recover` prints the run's state. A pause that needs you is a successful result
with `state` paused and a `pause_code`, not an error.

## A run needs a reviewer pane

Every review goes to the reviewer pane, and the builder never reviews. `tandem build start`
reads the pane `tandem-pair` recorded in `reviewer.json`; `--reviewer NAME --reviewer-kind KIND` override it. With no record, or one that is
incomplete or names the builder or the planner, it refuses with exit 23 and creates nothing.
The refusal names the remedy: declare a `reviewer` block in `.tandem.json` and re-run
`tandem-pair`, or run `tandem-pair --reviewer KIND`.

A run started before this rule has no reviewer pane in its stored configuration, so tandem
types nothing more into it. On its next tick while running it pauses as `no_reviewer`, and
`tandem build status` gives the way on as the pause's reason. Stop it, let it settle, archive
it, re-pair with a reviewer, and hand off again. `state recover` ends any builder job left open, which would block the archive:

    tandem build stop --root DIR
    tandem state recover --run ID --root DIR
    tandem state archive --run ID --root DIR

## A review not recorded in time

A review prompt waits 10 minutes for its answer. Once the reviewer's pane has settled, each
tick reads the reviewer's replies, takes the last JSON object in them that names the open
review job, and records it as `tandem build review-record` would: same validator, same job,
patch and tree binding. The replies come from the CLI's own conversation log: a Codex
rollout under `$CODEX_HOME/sessions`, a Claude Code log under `~/.claude/projects`, or a
Copilot `events.jsonl` under `~/.copilot/session-state`. The log holds each reply whole. A
pane does not: Codex redraws its screen, so Herdr can read a pane from the middle of a reply
on, past `job_id` and the hashes. When the log holds no reply for the job, the tick reads the
end of the pane instead. A reply wrapped by the CLI's own screen (Codex indents the rest of a
long line) is joined first. The example object in the review prompt carries the job's real ids,
but its status lists the choices (`passed|changes_requested|failed`), so it is never taken for
the reply. Nothing needs to be done for a reply that is there.

A reply that names the job but is not valid JSON does not wait for the timeout. The usual
cause is a finding that quotes text without escaping its quotes. The same tick tells the
reviewer the decoder's error, the byte offset in the reply and the text just before it, and
asks for a corrected reply. `tandem build review-record` reports the same offset for a file
that is not valid JSON.

If no valid reply is found by then (the reviewer answered in prose, named another job, or
reviewed a different tree), the prompt becomes `delivery_unknown` and the run pauses as
`review_unknown`. `tandem build status` gives this as the pause's reason, with the
`job_id`, `attempt_id`, `patch_hash` and `tree_hash` the reply must carry and where the
reviewer's CLI logs its replies. Nothing is lost:

- Record the result. However late it comes, it answers the prompt, clears the pause, and
  the next tick accepts the task if the review passed.

      tandem build review-record --result FILE --root DIR

- Or overrule the review. A review waiver makes the prompt moot and clears the pause too.

      tandem build accept --task task-3 --waive review --because "why" --root DIR

`--task` takes the id as `tandem build status` prints it (the plan's `Task-ID`, or
`task-3` when the plan gives none), or the number alone.

## A builder that went silent

A builder can acknowledge its task and then stop, for example after a provider failure, an
expired login or used-up quota, or a handback call that never ran. If its pane stays idle or
done in the same turn for 2 minutes with nothing handed back or queued, tandem types one
reminder into it. The reminder repeats the handback command and says to write the report with
a file-write tool and run the handback in the foreground. Tandem types it at most once per
attempt, and never into a working pane. If the pane then stays idle in one turn for another 2
minutes without an applied handback, the run pauses as `builder_silent` and the planner gets
one note. The note says the builder was reminded.

A handback that stays queued because it cannot apply gets no reminder. If the pane stays idle
for 10 minutes with it queued, the run pauses the same way. A repair's builder turn follows
the same rules. The note states the window the run used. The file
`durable/RUN/builder-reminded` in the relay names the attempt that was reminded.

These restart both windows: the pane working or blocked, a new turn or conversation in it,
a status tandem cannot read, a new event on the attempt, a new message in the run's queue, a
gap of more than 10 minutes between ticks, and `tandem build recover`, which the bridge runs
when it starts. A message that stays queued restarts them only once. A handback the tree keeps
from applying, such as one with an untracked nested repository in the checkout, logs that the
tree `cannot be captured exactly` in the bridge log on each pass, and the run still pauses.
Each of those ticks exits non-zero, and the bridge still sends the note. The clock is
`durable/RUN/builder-silence.json` in the relay. A missing or damaged file restarts it, and
never pauses a run.

The run continues in one of two ways:

- The builder hands back. The next tick applies it and the run goes on by itself.
- The builder has started a new turn since the pause, for example after you answered it in its
  pane. Then recover clears the pause. While the pane shows the same idle turn, the run stays
  paused.

      tandem build recover --root DIR

Otherwise stop, recover and archive the run, then hand the plan off again. The note prints each
step. `tandem-handoff --resume` starts the new run at the task the old one stopped on (see
[Resuming a stopped run](#resuming-a-stopped-run)). A plain `tandem-handoff` starts again at
task 1.

## A builder waiting on a dialog

A builder can stop at an approval or question dialog, such as a permission prompt. Herdr
reports its pane as blocked. If it stays blocked for 10 minutes, in the same turn, the run
pauses as `builder_blocked` and the planner gets one note. The same clock file and the same
restarts apply as for a silent builder. Going from blocked to idle is a status change, so
the idle window starts from then.

Tandem never answers the dialog or presses anything in the pane. Answer it yourself, then
continue the run. The recover clears the pause once the pane is no longer blocked. While it
still is, the run stays paused. A handback also continues the run by itself.

    tandem state recover --run ID --root DIR

A stop waits for the builder's turn, and a dialog holds the turn, so answer or close the
dialog before a restart too.

## A builder held by background work

A builder can finish its work and hand back while a background shell or task it started keeps
running. Herdr reports its pane as idle, and tandem treats the pane as still working so the
held handback is not applied yet. If it stays that way for 10 minutes, in the same turn, the
run pauses as `builder_background` and the planner gets one note. The same clock file and the
same restarts apply as for a silent builder.

Look at the builder pane's footer for the running shell or task and end it in that pane, then
continue the run. The recover clears the pause once the background work is gone, and applies
any held handback on the next pass. While background work is still running, the run stays
paused. A handback also continues the run by itself once the background work ends.

    tandem build recover --root DIR

## Raising a budget

Limits count input tokens and are stored in the run. A cached input token counts as a tenth
of a token when the session log says which tokens came from cache. Otherwise every token
counts in full. Zero is off. A task limit
applies to every task, and a run limit to the whole run.

    tandem build budget --scope task --limit 4000000 --root DIR
    tandem build budget --scope run --limit 20000000 --root DIR

Raising a limit resumes only a run that was paused for scheduling. Unknown usage under a
limit pauses by design. Usage can be read for Codex, Claude and Copilot builders.

## Collaborations (opt-in)

A collaboration is the identity above runs that a whole piece of work is accounted to:
planning, every run and replacement run, reviews and closeout. Nothing uses one unless a
run is started with `--collaboration`; without it a run behaves as before.

    tandem collaboration create --policy policy.json --root DIR
    tandem collaboration register-source --collaboration ID --source planner.json --root DIR
    tandem build start --plan PATH --root DIR --builder-kind codex --reviewer reviewer --reviewer-kind claude --collaboration ID

`create` prints the durable id. The policy is a JSON object whose optional
`input_ceilings` and `output_ceilings` map a provider to a token ceiling. `register-source`
records a source that is already running, such as the planner's session, with the message
its ownership starts after (`start_boundary`). One planner session belongs to one
collaboration at a time. A run in a collaboration registers each builder and reviewer it
launches before the prompt is sent, and binds the session the launch receipt reports. A
receipt with no session leaves the source unresolved, so its usage is reported as
incomplete rather than guessed. A collaboration that is closing admits no new launch.

With `"enforce_budgets": true` in the policy, every launch is also admitted before it is
sent. Admission checks the collaboration's stop generation, the run and its writer lease,
and that the provider's `input_reservations` and `output_reservations` fit under its
ceilings with what is already spent and reserved. A provider with no ceilings is refused
unless the policy lists it in `unlimited_providers`. A launch that is not admitted is not
lost: the run pauses as `scheduling_blocked` with the launch pending, and its send retries
are untouched. A person stops, resumes or raises a budget with a recorded reason:

    tandem collaboration stop --collaboration ID --actor you --reason hold --root DIR
    tandem collaboration amend --collaboration ID --provider codex --input-ceiling 4000000 --actor you --reason room --root DIR
    tandem collaboration resume --collaboration ID --actor you --reason continue --root DIR

Usage is collected whether or not budgets are enforced, after every tick and stop and on
archive, reading only what each log gained since the last read:

    tandem collaboration collect --collaboration ID --root DIR
    tandem collaboration close --collaboration ID --root DIR
    tandem collaboration report --collaboration ID --json --root DIR

`collect` stores a new snapshot revision only when something changed, and the revision it
replaces is marked superseded. `close` first freezes the collaboration, so no launch, paid
closeout included, starts after it, then collects. The collaboration becomes closed only
when every source is final: its work has ended and its log ends in terminal evidence. A
quiet log is not terminal evidence. A planner's session need not exit; its owned segment
closes at a named message. Otherwise it stays closing and the snapshot lists what is
missing. A run archive collects too, but leaves the snapshot provisional, because a child
or a closeout may still be running; a child that finishes later keeps the collaboration it
was launched for. A log that is missing, cut back or still being written gives a lower
bound, never zero, and a total that is unknown says unknown. `report` reads the stored
snapshot and no log. None of these commands calls a model.

`resume` and `amend` also resume the checkout's run if a held launch paused it. A launch held
by a ceiling goes straight back to held after a `resume`, so raise the ceiling with `amend`. A
launch admitted before a stop may still be sent; the stop cannot recall it. Stopping, collecting
usage and archiving stay available at any ceiling.

## A task too large for the context limit

Every task's prompt has a required part: tandem's header and footer, the plan's opening
section and the task's brief. That part is never cut. Optional context (decisions from
earlier tasks) fills what is left of the limit. The limit is 24,000 bytes unless the run
was started with another. `tandem build start` measures every task's first prompt before it
creates anything. If one does not fit, it exits 23, names each task with the bytes it
needs, and nothing is created. Raise the limit for the start:

    tandem build start --plan PATH --root DIR --builder-kind codex --reviewer reviewer --reviewer-kind claude --context-limit 32000

`tandem-handoff` takes the same `--context-limit N`, or reads `context_limit` from
`.tandem.json`. A repair attempt adds the review's findings, and a later task can need a
required decision, so a run can still pause with `context_too_large` after it started. That
run keeps its limit: stop it, archive it and start a new run with a higher one.

## Export and rebind

    tandem state export --run ID --output PATH --root DIR
    tandem state rebind --checkout ID --root PATH

Export writes a new directory (never over an existing one) with `manifest.json`, every
artifact the run names, and `COMPLETE` last. A directory without `COMPLETE` is a failed
export. Rebind points a checkout at a
moved worktree and needs the checkout idle.

## Retention

    tandem state gc --root DIR
    tandem state gc --apply --root DIR

The first form only reports. `--apply` needs an idle checkout and refuses while anything
is publishing. It deletes only artifacts that no row, reference or snapshot names, never a
run, and never by age. Missing or corrupt referenced artifacts are listed and left alone.
Stop every run first.

## Resuming a stopped run

A run that stopped part way can go on from where it stopped. Fix the cause, then hand the
plan off with `--resume`:

    tandem-handoff --resume PLAN
    tandem-handoff --resume-from RUN PLAN    # a named archived run instead of the latest

`--resume` archives the checkout's stopped or finished run of the same plan file
itself, with `tandem build archive-stopped`, after the review gate passes (stopping and
recovering a paused or stopping run first). It never settles a
delivery, so an open delivery still refuses the archive. Then it takes the most recently
archived run of that plan file in this checkout, whatever the plan's text was. The new run
carries every task that run accepted, up to the first one whose text changed. A task
is also built again when a task it depends on is built again. A plan with no `Depends-On`
lines makes each task depend on the one before it, so the unchanged prefix is carried. No
prompt is typed for the carried tasks.

`--resume-from RUN` behaves as before, apart from accepting an archived run of an earlier
version of the same plan file. It never stops or archives anything, so archive the run
first, as above. Its task rows name the
attempts that were accepted, and their check, review and waivers are the same rows, read in
place. `tandem-unpair` signs those tasks off on that evidence. `tandem build status` shows
the run it resumed as `resumed_from`, and each carried task with `carried_from`.

A task the run was repairing starts with the open findings. The new attempt's prompt holds
the reviewer's open findings, or the end of the failed check's log, and the files the earlier
attempt changed, as a repair's prompt would. It is attempt 1 of the new run, so the task has
its full 3 attempts again. Open findings are kept only when their task is still in the plan
and every task it depends on is carried. Otherwise they are dropped, and the start note says
why.

Two notes on editing the plan:

- An edited plan needs a clean review first. The review gate is the same with or without
  `--resume`.
- A tracked plan file that is edited changes the tree, so it cannot be resumed. Keep plans in
  an untracked folder such as the default `docs/plans`.

The resume refuses, exit 23, and creates nothing, unless all of these hold:

- the run is archived, and built the same plan file (or a plan with the same text, if the
  file was moved);
- a carried task's text is unchanged, and so is every task it depends on;
- the check command is the one the run used;
- each carried task's check and review (or waivers) still satisfy acceptance for the tree
  it was accepted on, and the patch and tree it was accepted on are intact;
- the files in the checkout are exactly what the run left. That is the tree its last task
  was accepted on, or, for a task under repair, the tree the attempt with open findings
  handed back. Committing those files does not count as a change, since a snapshot reads
  files, not commits.

The plan still passes the review gate first, as for any hand-off. `--dry-run` does not
check whether a resume would be accepted.

## The feature review

After the last task of a run is accepted, the run asks its reviewer pane for one review of
the whole feature. The reviewer sees every change since the build started, and the prompt
names the project's conventions file. It judges the feature against the codebase's own
conventions and architecture. It looks for:

- code that does not match existing patterns;
- logic written twice;
- two tasks that solved one problem in different ways;
- code in the wrong layer;
- new behaviour with no tests.

The reviewer edits nothing. A clean review finishes the run as before.

The feature review is on by default. Set `"feature_review": false` in `.tandem.json` to turn
it off. A run records the choice when it starts, so a run started before this setting existed
finishes as it always did. It runs only on the pane review path. A run with
`--review-delivery mailbox`, or a review protocol of 3 or more, skips it.

When the reviewer finds problems, the run pauses with code `feature_review`. `tandem build
status` lists the findings. The tasks stay accepted. There are two ways out:

- Fix them. Append fix tasks to the plan, get it reviewed clean with `tandem-review FILE`,
  and run `tandem-handoff --resume FILE`. The run builds the new tasks, then reviews the
  whole feature again from the same start.
- Finish without fixes. Run `tandem build accept --feature-review --because "why"`. The
  reason is recorded and the run finishes on its next tick. The same command also ends a
  `review_unknown` pause that waits on the feature prompt.

Plain `tandem build recover`, and a bridge restart, leave a feature review pause alone. It
refuses a run paused with `feature_review` whether the review asked for changes or failed,
and it does not reopen or retype a feature review. Only a person asks the reviewer again, with
`tandem build recover --feature-review`. It opens a new feature review over the tree as it is
now when the review failed, was superseded, or a delivered prompt got no valid reply in time
(cancelling the old prompt, so a late reply to it is ignored), and types the prompt again when
its delivery is unknown. After a `source_mutated` pause during a feature review, check `git status`
first. Then run `tandem build recover --feature-review` to review the tree as it is now.

Resuming after a plan edit needs git to ignore the plan file, as it does for the plans
folder. A tracked or untracked plan file changes the checkout, and the resume refuses. This
is the same rule as for any resume after a plan edit. See
[Resuming a stopped run](#resuming-a-stopped-run).

## Rollback and downgrade

To end a run and keep its history, stop it, let it settle, export it and archive it:

    tandem build stop --root DIR
    tandem state recover --run ID --root DIR
    tandem state export --run ID --output PATH --root DIR
    tandem state archive --run ID --root DIR

`archive` refuses while a job or a delivery is open. Its refusal names the command for each
(see An unknown delivery for `tandem state settle-delivery`). A builder job ends when its attempt is
settled: `completed` when the attempt is accepted or replaced by a repair, and `cancelled`
when the run stops. A run finished or stopped by an older tandem kept its builder jobs
`running` forever; `tandem state recover --run ID` ends them, and the archive then goes
through. `recover` never resumes a stopped run and does not take its writer lease back.
Archiving sets the marker aside as `active-run.<run id>.archived.json`, so the next build
in the checkout starts clean.

An older tandem refuses a relay it does not speak (`tandem state active-run` exits 23 with
the remedy) and refuses a store with a newer schema. Do not delete the state
home to "undo" a run: it holds the history. To go back to a pre-upgrade schema, copy a
backup from `backups/` over `state.sqlite` with nothing running.

Schema 2 adds the collaboration ledger and schema 3 the review handback tables. Rolling
either back means starting runs without the opt-in flags (`--collaboration`, and later
`--review-delivery mailbox`) on the same binary; the tables stay and nothing reads them.
An older tandem refuses a store with a newer schema.

### Direct review handback (opt-in)

A collaboration run can also start with `--review-delivery mailbox` and an
`--acceptance-policy` file. Reviewers then hand their results to Tandem with
`tandem-handback --review-started` and `--review-result FILE`. FILE holds the verdict as
plain text, and Tandem builds the JSON, so a quoted message needs no escaping. The reviewer pane's passing
review is the independent check, so the planner is asked to verify only an attempt with no
reviewer result, as after a waived review. A run keeps the protocol it started with. See
`guide/architecture/review-handback.md` for the flow, the manual stop and review-record
paths, and the planner-turn counters.

### Bounded recovery (opt-in)

Without a policy, a failed check or a review that asks for changes goes back to the builder
as a repair, up to 3 attempts per task. A collaboration run can also start with
`--recovery-policy`. The policy then decides each of those repairs instead. A failed declared
check or a review that asks for a concrete change is repaired automatically once per piece
of work, across replacement runs, and any other failure becomes one decision request for the
planner. `tandem build reconcile` hands back a fix made by hand. See
`guide/architecture/bounded-recovery.md`.

## Teardown

`tandem-unpair` on a durable run first signs it off on the run's own evidence: every task
accepted with a passed check and a recorded review for its final tree, or a waiver of either.
It does not read handback reports, which a run never writes, and it lists any in the relay
as not part of the run. A task that lacks evidence is named with
what it lacks (exit 5), and a run with nothing accepted exits 4. A run that asks for the
feature review also exits 5 until that review passes or is waived with
`tandem build accept --feature-review --because`. The check command still runs.
Then it stops the run, waits for it to settle, archives it and removes the pane, the bridge
and the relay. If the run does not settle, or an open job or
delivery blocks the archive, nothing is closed or deleted. `--force` closes anyway and
keeps the state.

A run you already stopped, recovered and archived has nothing left to sign off. When the
relay holds only its archived marker, `tandem-unpair` skips the evidence gates, runs the
check and closes the pair.

## Live smoke procedure

Last run on 2026-11-08. The results are in
[durable-runner-rollout-report.md](durable-runner-rollout-report.md). The fixtures prove
compatibility against a fake Herdr. They do not prove any agent CLI works. A live pair is
authorised by a person and costs real tokens.

Run from a real Herdr pane. Each run gets a new scratch repo with a passing `check_command` and a separate reviewer kind. Start each agent to
its prompt, press Esc on any Codex update or hooks dialog, then hand off and touch nothing.
Record the OS, the Herdr version, each CLI's version, the models and the token usage.

1. **A full plan with a repair, per builder kind.** Use at least 3 tasks. Put a review rule for
   patch reviews in the file only the reviewer loads, so one task gets `changes_requested`:
   `CLAUDE.local.md` for a Claude reviewer, `AGENTS.md` for a Codex reviewer. Pass means every
   task is accepted in `tandem build status --json`, `repair_started` is in the run's `events`
   table (read with `sqlite3 'file:PATH?immutable=1'`), and the planner pane shows the final
   notice.
2. **A failed check, on any kind.** Use a check that fails once the task's file exists, and keep
   it outside the repo so the builder cannot edit it. Pass means the builder gets two repair
   prompts that say the check failed, then a `check_failed` pause and a note with the task's
   name.
3. **A crash during a send, on one kind.** Put a wrapper around `herdr` first on `PATH` for
   `tandem-pair`, so the bridge inherits it. Stall `agent prompt` for a later task before typing,
   during, and right after. At each point `kill -9` the bridge, its `tandem` child and the
   wrapper, then start `tandem-bridge` again. Pass means the prompt is typed at most once and
   the run finishes, or pauses as `writer_unknown` with a note whose steps reach a finished run.

Reading a pane review by hand: each tick already reads the reply itself (see
[A review not recorded in time](#a-review-not-recorded-in-time)). To record one yourself,
remember the reply is one JSON object and can be longer than the terminal is wide. The
reviewer's conversation log, named in the pause reason, holds it whole. From the pane, read
it unwrapped (`herdr agent read NAME --source recent-unwrapped --lines 120`) before saving
it for `tandem build review-record`. Copilot truncates it otherwise. Some CLIs
print the object over several lines (a Codex reviewer did on 2026-10-11), so save the whole
object, from its opening brace to its closing one, not only the line naming `job_id`.

If a builder's model fails, the send says so. A task or review prompt whose turn ends within
8 seconds with no new tokens in the conversation's log did no model work: a model the CLI
rejects, an expired login and used-up quota all look like this. The send is recorded as not
sent, with the pane's last lines kept as the reason, and retried with backoff. After 3 such
sends the run pauses as `dispatch_failed`, and `tandem build status` shows the reason as
`pause_reason`. Fix what the pane shows, then restart the run. A second `tandem-handoff`
is refused while the run is active, so stop it, end its open jobs and archive it first:

    tandem build stop --root DIR
    tandem state recover --run ID --root DIR
    tandem state archive --run ID --root DIR

Then re-pair with a reviewer if the pair has none, and hand off again. `tandem-handoff --resume`
keeps the tasks the run accepted and starts at the one it stopped on.

A builder's usage is read from the log of the conversation it ran in. Herdr names a pane's
conversation only for Claude. Its Codex hook runs in Codex's shared app-server daemon and
credits every Codex conversation to the pane that started the daemon, so a Codex
pane's id is never taken from Herdr. When the builder hands back, the run searches the
Codex logs written since the run started for the task's nonce, which its prompt carried. Two conversations holding one nonce are not told apart; the
usage is then reported as unavailable, and a run with an input limit pauses as
`scheduling_blocked` rather than guess.

A Copilot builder's conversation never comes from Herdr, which reports the id the pane was
launched with even after `/new`. The task's receipt names the conversation the reset found
in Copilot's process log, and the usage is the `session.usage_record` events in
`~/.copilot/session-state/<id>/events.jsonl` (`$COPILOT_HOME` moves it). When the receipt
names none, the run searches those logs for the task's nonce, as for Codex. A collaboration
does not count Copilot sources yet: the collaboration ledger has no Copilot parser.

A pass for Codex says nothing about Claude or Copilot. Anything not observed is
recorded as unverified.
