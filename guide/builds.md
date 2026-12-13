# Builds

## Per-task builds

tandem runs a plan one task per conversation. Before that, one conversation held every
task, and that was the largest cost left once reviews and builds each got a fresh
conversation. On 2026-09-28, an 8-task build read the whole 2,229-line plan, the
conventions file (which Codex had already loaded) and three plan-execution skills before
task 1. That was 64k tokens of context before any edit. Each task's reads then stayed in
the context for the next task: task 1 began at 93k tokens, and task 5 at 208k. The build
spent 15.5M input tokens, and stopped in task 5 when Codex's 5-hour usage limit ran out.
Replayed with a fresh conversation per task, the same work costs about 4.4M.

A controller sends each task, runs the check and records the review. See
[The build engine](build-engine.md) and [Durable state](durable-state.md).

1. `tandem-handoff` starts a run (`tandem build start`). tandem splits the plan at its
   `Task N` headings. A plan with no task headings is one task.
2. The task prompt is a bounded packet: the task, the constraints and relevant context. It
   doesn't ask the builder to read the whole plan.
3. The builder acknowledges the prompt with `tandem-handback --started`, does the task and
   runs `tandem-handback --report FILE` with the identity from the prompt, adding `--stuck`
   if it couldn't finish. The prompt names five cases where the builder must stop with
   `--stuck` and not improvise: a step that needs something a later task introduces,
   contradicts another step, cannot run as written, needs authority the builder lacks, or
   has a test that would not give the result the plan claims. That handback goes through
   the mailbox to the relay bridge, never to the planner.
4. On its next tick the controller snapshots the tree, builds the patch, runs the check
   itself, outside the sandbox, and sends the review to the reviewer pane.
5. When the check passed and the reviewer accepts, the controller accepts the task and sends
   the next one in a fresh conversation. If the check fails or the review asks for changes,
   it sends a repair: a new attempt of the same task, with the end of the check's log or the
   open findings. A task gets 3 attempts in all. The run pauses `check_failed` or
   `repairs_exhausted` only after the last one.
6. After the last accepted task, the reviewer checks the combined changes by default.
   Findings pause the run with `feature_review`. See [The feature review](durable-runner-operations.md#the-feature-review)
   for how to add fix tasks, resume or record a decision to accept the work.
7. tandem wakes the planner once, when the run finishes or pauses. The planner signs the run
   off on its stored evidence with `tandem-unpair`.

The builder never reviews, so a run needs a reviewer pane. `tandem-handoff` refuses without
one, and says how to pair one.

## What stops a build

Run `tandem-status` to see whether a build is running, stopping or paused.
For a pause, `tandem-pause-note --root .` at the repo root repeats the instructions
sent to the planner. See
[When a run stops](build-engine.md#when-a-run-stops).

`task_input_budget` in `.tandem.json` sets each task's limit, and defaults to 3,000,000
input tokens. 0 turns it off. The most expensive task of that 8-task build, replayed in a
fresh conversation, came to 1.65M. So the default leaves room for a big task, and still stops
a missed reset or a runaway task long before a usage window runs out. tandem measures it
from the session logs of Codex, Claude, Copilot and agy. The budget counts the builder and
repair turns only. The reviewer's tokens show in `tandem build usage` but don't count
toward it. A builder or reviewer kind whose logs tandem can't read starts the run without
a budget. If a budget is active and a usage reading fails, the run pauses.

The limit counts fresh input in full and a cache read as a tenth of a token, because a cache
read costs about a tenth as much. A task that re-reads 8.89M cached tokens and adds 0.26M
fresh counts as 1.15M, so it keeps going. When a log doesn't say which part came from cache,
every token counts in full. The pause note names the fresh and cached figures, and
`tandem build usage` still shows the raw counts.

`tandem build status --json` shows each task's attempts, check and review.

We measured a live run on 2026-09-28, with codex-cli 0.158.0 and the eval fixture's 3-task
plan:

- Each task's first call used 22.5k to 23k tokens, the least a fresh conversation costs.
- No task read the plan or `AGENTS.md`.
- The bridge sent tasks 2 and 3 and finished without a person.
- The run passed `tandem-unpair`'s gate.

On a plan that small, one conversation never grows, so splitting it costs more: about 1.2M
tokens against 1.0M, not counting subagents. Each task pays the 22k starting cost on every
call. Splitting pays off when tasks would carry real file reads and test output forward,
as in the 8-task build above.

## A fresh conversation for each task

Before tandem required a reviewer pane, reviews and the build ran in the same builder pane,
so the build carried every review round with it. On 2026-09-25, a build began with 141k
tokens of context, against 26k for the first review. Its 46 calls cost 7.8M input tokens,
three quarters of the builder's total. Reviews now run in the reviewer pane, but the
builder's conversation can still hold an earlier build or a `tandem-ask` exchange, and the
build needs none of that history.

So just before it sends a task, the controller resets the builder. It
types the builder CLI's own new-conversation command into the pane, `/new` for Codex or
`/clear` for Claude Code, and waits for the pane to settle. It leaves the pane, its process
and `builder.json` alone, so the review still stands.

**A reset has to be visible. Waiting is not proof.** Claude Code reports a new session id
as soon as it resets. For Codex, the sign is the new conversation starting, a change Herdr
counts in `state_change_seq` for that pane alone. The reset then reports `sent`. For
Claude, after delivery `tandem-handoff` asks `tandem agent session --not <old id>` for the
id the build runs in. If the id never changed, you get a warning that the build may still
hold the review, and tandem records nothing.

**tandem never reads a Codex pane's conversation from Herdr.** Codex runs every
conversation on one shared app-server process. The first Codex TUI on the machine starts
it, and every later one joins it. Herdr's Codex hook runs inside that process and reads
the pane id from its environment. So it credits every Codex conversation to the pane that
started the process, and never gives another Codex pane one. A process started outside
Herdr credits no pane (measured on 2026-10-12, codex-cli 0.162.1). So a Codex pane with no
session in Herdr may hold any number of turns. tandem resets it like any other pane, and
never skips it as empty.

A Codex task's conversation is the one whose log holds the task's nonce. tandem uses that
log for the task's usage, and to judge a turn that ended at once. So for any other prompt to a pane whose conversation Herdr doesn't name, `tandem agent prompt --as`
adds a last line to the prompt, `(tandem delivery <id>)`, and finds the turn's
conversation by that line.

**Codex asks where the new conversation should run.** In a Git checkout, its `/new` opens
a native picker, "Where should the new conversation run?", that Herdr can't see. Codex
0.157 to 0.161 offer "Current checkout" or "New worktree"; 0.162 and later offer "Use
current Git worktree" or "Create new Git worktree". No Codex flag or setting skips it.
While the picker is open, Herdr may report the pane `idle`, or even a brief status
change. So after the reset command, `tandem agent reset` reads the pane's screen. When
it shows this picker with its first row (the current checkout) highlighted, it presses
Enter once and waits for the new conversation. It answers no other dialog, and leaves
the picker alone when another row is highlighted. If nothing changes, the reset is
`unconfirmed`. tandem then sends nothing and names the pane. Typing into that screen lost
a build prompt on 2026-09-28 (F21 in `guide/design.md`), and the picker stopped plan
reviews with Codex 0.169 (F33).

**tandem resets a Copilot builder with `/new`, and confirms it from Copilot's own log.**
After `/new`, Herdr keeps reporting the `--session-id` the pane started with, and its
change counter doesn't move, so Herdr can't show the reset. Copilot writes
`Registering foreground session: <id>` to its process log,
`~/.copilot/logs/process-<ms>-<pid>.log`, as soon as `/new` runs. `tandem agent reset` finds
the pane's Copilot process with `herdr pane process-info`, and counts the reset only when
that log names a conversation opened after the command. Nothing else counts. A log line in
any other shape leaves the reset `unconfirmed`, and tandem doesn't send the task. For the
same reason, tandem never takes a Copilot pane's conversation id from Herdr. A task's
conversation is the one its reset named, or the one whose prompt holds the task's nonce in
`~/.copilot/session-state`.

**tandem resets an agy builder with `/new`.** agy 1.5.14 treats it as an alias of `/clear`,
and it starts a new conversation in the same process. Herdr learns of it only on the next
turn, so tandem confirms the reset from agy's own process log, which records
`Created conversation <id>` at once. The pane's pid picks the log.

**agy can put a feedback survey where its input was.** After some turns, agy 1.5.14 replaces
its input box with "How's the CLI experience so far?" and the options `[1] Good [2] Fine
[3] Bad [0] Skip`. Herdr still reports the pane `idle`, but whatever is typed answers the
survey and is lost. A `/new` typed there started no conversation, so the reset ran out
`unconfirmed` and paused the run (#118). So before tandem types anything into an agy pane,
whether a reset, a task, a review or a message to the planner, it reads the screen and
presses `0` (Skip) when the survey shows. It does the same when the survey is drawn over the
fresh screen after `/new`. While the survey stays, tandem types nothing into it.

An `unconfirmed` reset says what the pane showed at the end: Herdr's status, whether the
kind's own log has the new conversation, whether the screen looks fresh, and the screen's
last lines. The run's pause and `tandem agent reset`'s stderr both carry it.

tandem never sends a task into a conversation it could not reset. A Claude, Copilot or agy
builder with no session id yet hasn't taken a turn since `tandem-pair`, so there is nothing to
reset.

tandem treats a builder that Herdr reports as `done`, a finished turn nobody has looked at
yet, as settled, the same as `idle`. Treating it as busy let a build carry its review on
2026-09-26 (F20 in `guide/design.md`). `--dry-run` reports what the reset would do.
The reviewer starts a fresh conversation for each plan, task and whole-feature review.
When tandem launches Codex as the reviewer, it disables skill instructions and limits
the session to one agent thread.

## Waiting

The task prompt tells the builder to wait for a long command or subagent in one blocking
call with the longest timeout its tool accepts. When the project has a check command, it also tells the builder
not to run the full check itself unless the task needs its output, because tandem runs the check
after the handback.

Waiting without that rule costs a lot. In one measured pairing session, 48 of the builder's 173
API calls only waited for or listed agents. Together they used 4,544,623 input tokens and
produced 2,285 output tokens. In a session on 2026-09-25, the builder started the project's
20-second check with a one-second wait, then checked back 21 times, for 3.0M input tokens.
