# Commands

Start the planner in a Herdr shell with `tandem planner [KIND] [AGENT ARGS...]`.
Choose Claude Code, Codex, Copilot or agy. With no kind, tandem reads
`HERDR_PLANNER_KIND` or `defaults.planner_kind`. Use `tandem codex` as a shortcut
for `tandem planner codex`. See [planner setup](configuration.md#per-project-configuration).

Each script below has two equivalent spellings.

```bash
tandem pair          # what you type
tandem-pair          # the script itself, which keybindings and other scripts call
```

`tandem <verb>` is the compiled binary handing over to `tandem-<verb>` on `PATH`. It uses
`execve`, not a subprocess, so the script replaces `tandem` and its exit code arrives
unchanged. That matters because tandem's exit codes carry meaning (see
[When tandem refuses](refusals.md)). The binary finds the script with a `PATH` lookup, not a
compiled list, so a stale `tandem` still reaches a script added or renamed after it was
built. Run `tandem` with no arguments to see both kinds of command.

The keybindings in `config.toml`, the launch prompt's instructions to the builder, and the
scripts that call each other all use the `tandem-<verb>` form. Nobody reads the output on
those paths, so they skip the extra hop.

| Command                  | Does |
| ------------------------ | ---- |
| `tandem-pair`            | Names the selected planner agent `planner`. Starts or adopts the configured `builder` in a sibling pane and the configured `reviewer` beside it, and starts the relay bridge. Safe to run again |
| `tandem-status [plan]`   | Prints the pair's state: the builder's identity, the plan's review state, mailbox activity, any running, stopping or paused run (including the pause code), and whether the bridge is running. Changes nothing, and works whether or not a builder is paired |
| `tandem-handoff [plan]`  | Starts a build and waits for the first dispatch. `--continue` requires an active run for this plan. Without an argument it picks the most recently reviewed plan, or else the newest plan in the plans folder. Refuses with exit 24 until the plan passes review, and with exit 1 while the relay bridge is not running, as after a Herdr restart: run `tandem-pair` to start it again. A finished run in the checkout is archived first, so the next plan starts without `tandem state archive`. `--dry-run` sends nothing. `--context-limit N` sets a durable run's prompt limit per task. `--resume` archives the checkout's stopped or finished run of the same plan file itself (after the review gate passes), then starts at the first task whose text changed, or the task the run stopped on, and carries every accepted task before it; `--resume-from RUN` names an archived run instead, accepts an earlier version of the same plan file, and never stops or archives anything |
| `tandem-review [plan]`   | Requests a plan review in a fresh conversation. `--dry-run` shows the prompt without sending it. `--accepted-tasks IDS` lists accepted task IDs for a resumed run, separated by commas. With no reviewer recorded it sends nothing and tells you to declare a `reviewer` block or run `tandem-pair --reviewer KIND`. Picks the plan the same way as `tandem-handoff` |
| `tandem-verdict`         | Returns a review to the planner with a verdict. The reviewer pane runs it at the end of a review, and tandem refuses it from any other pane (see [Which pane is the reviewer](reviews.md#which-pane-is-the-reviewer)). `tandem-review` writes `--role NAME`, the reviewer's recorded name, into the command, because Codex runs commands without the pane's `HERDR_ROLE` |
| `tandem-ask <agent> "q"` | Asks the other agent a question and prints the reply. Works from either side |
| `tandem-pause-note --root DIR` | Prints what stopped the paused durable run in DIR and the numbered steps to take. Says so when there is no run or it is not paused. The bridge sends the same note to the planner. Changes nothing |
| `tandem-relaylog`        | Prints the history of every `tandem-ask` question that got an answer. Takes `--limit N` and `--json`. The history stays after `tandem-unpair` |
| `tandem-handback`        | The builder acknowledges and submits tasks to the controller. Outside a run it can send a standalone report to the planner |
| `tandem-unpair`          | Closes the builder pane and the reviewer pane that `tandem-pair` recorded in `reviewer.json`, and refuses while the reviewer is mid-review. Stops the bridge and removes the mailbox, or both mailboxes when a pair made from a subdirectory has two. Checks the run’s stored task evidence and runs the project check. Use `--verified ID` for standalone handbacks outside a run. `--keep-relay` keeps the mailbox. `--clean-trust` removes the trust entries tandem added for the builder's kind and the reviewer's |
| `tandem-bridge`          | Delivers questions, handbacks and review verdicts from a sandboxed agent. `tandem-pair` starts it. One bridge watches a mailbox: it writes its pid to `bridge.pid`, and a second start on the same mailbox exits 1 while the first runs |
| `tandem-project`         | Prints the project's resolved settings as JSON |
| `tandem-init`            | Writes `.tandem.json` and adds the relay mailbox and the question history folder to git's exclude file (`.git/info/exclude`) |

## Choosing a pair

The tandem-pair skill asks before reusing your last successful pairing across
repositories. You can change just the reviewer, select a new combination or cancel.
To change planners, start `tandem planner KIND` in a Herdr shell and invoke the
skill there. An existing pane keeps its running model and effort.

`tandem config pairing` prints JSON with the detected planner, installed CLIs,
resolved settings, last pairing and reusable builder and reviewer arguments.
Pass the same role flags as `tandem doctor` to preview an alternative. An installed
CLI still needs its Herdr integration and a working login.

```bash
tandem config pairing
tandem config pairing --builder codex --reviewer claude
tandem-pair --builder codex --reviewer claude
```

The shell command stays noninteractive. It uses the usual flags and configuration
and never applies history automatically. A successful three-pane pairing saves
kinds and configured model and effort preferences in `last-pairing.json` in
[tandem's state home](durable-runner-operations.md#where-things-live).
These preferences describe the requested settings. A running pane may already
have different settings. Permissions, approvals and autonomy stay under the
current configuration. Dry runs and failed launches leave history alone.
Delete that file to forget the pairing.

`tandem-pair` also takes these flags for a single pairing:

- `--planner-pane ID` selects the planner when several agents could plan.
- `--builder KIND`, `--builder-model`, `--builder-effort` and `--builder-autonomy` set the builder.
- `--reviewer KIND`, `--reviewer-model` and `--reviewer-effort` override the `reviewer` block in
  `.tandem.json`.
- `--approve-kind KIND` approves a kind the repository asked for. Repeat it to approve the
  builder's and the reviewer's kinds in one run.
- `--skip-doctor` pairs without running `tandem doctor` first.

You need a reviewer. Every plan review and every task review goes to the reviewer pane, so the builder can run a cheap model and the reviewer a strong one.
With no `reviewer` block and no `--reviewer`, `tandem doctor` reports a failure and
`tandem-pair` stops before it opens a pane. `tandem-pair --skip-doctor` pairs without one, but
reviews and builds refuse until you declare a reviewer. See
[Choosing an agent](configuration.md#choosing-an-agent) and `guide/architecture/review-handback.md`.

## Checking your setup

`tandem doctor` checks this machine and the current repository for everything that would stop
a pairing. It prints each problem with the command or step that fixes it, and it writes
nothing. Run it from the repo you want to pair in. It uses the git toplevel as the repo, the
same as `tandem-pair`.

It checks these things:

- Herdr is 0.9.3 or later, its socket answers, and this shell runs inside a Herdr pane.
- Herdr's integration is installed for each agent kind this repo uses.
- Each of those agent CLIs is on `PATH`, and prints a version.
- Each kind that `.tandem.json` asks for is one you approved for this repo.
- Each agent's trust dialog for this folder is already accepted.
- A reviewer is declared.
- Each role's model, effort and autonomy map to its CLI's flags.
- A sandboxed builder or reviewer can run a Gradle check. See
  [Letting a check run in the sandbox](launching.md#letting-a-check-run-in-the-sandbox).

Each line reads `ok`, `warn` or `FAIL`. A warning doesn't stop a pairing. With
`HERDR_SKIP_HOOK_CHECK=1` set, `tandem-pair` launches past a trust dialog, so doctor reports
that dialog as a warning instead of a failure.

A builder or reviewer that already runs needs no launch, so doctor skips what `tandem-pair`
skips for it. For a running builder that is its trust checks. For a running reviewer it is
also its approval and launch settings. Doctor finds them by the names `tandem-pair` gives
them in this checkout, and its first lines show them as "this checkout pairs as ...".

The planner is `planner` in the main checkout and `planner-<folder>` in a linked worktree.
`tandem-pair` writes the three names to `.tandem-relay/pair.json`, because the builder's and
the reviewer's panes don't inherit the planner's environment. Every script reads the names
from that file. `tandem paths names` prints them, and `HERDR_PLANNER_NAME` overrides the
planner's. See [Several sessions on one repository](launching.md#several-sessions-on-one-repository).

One checkout holds one pair, because the relay keeps one set of records and one bridge.
While a pair's bridge runs, `tandem-pair` refuses a planner under another name and names
the pane that owns the pair. Close that pair first, or run the second planner in a separate
git worktree, which gets its own relay. If the owner's pane is gone but its bridge still
runs, the refusal prints the `tandem-unpair --force` command that clears it.

`tandem doctor` exits 0 when nothing fails and 30 when something does. `--json` prints the same results as
JSON: a `results` list with `group`, `name`, `status`, `detail` and `fix` for each check, and
`failures` and `warnings` counts. `--problems` prints only the checks that failed or warned,
and nothing when all of them pass. It leaves `--json` output unchanged.

`tandem doctor` takes the kind flags `tandem-pair` takes: `--builder`, `--builder-model`,
`--builder-effort`, `--builder-autonomy`, `--reviewer`, `--reviewer-model` and
`--reviewer-effort`. `--cwd DIR` checks another folder. `tandem-pair` runs `tandem doctor`
with `--problems` and its own flags before it opens any pane. It stops if doctor exits 30, and
otherwise shows any warnings and carries on.

## Subcommands of the binary

The scripts call these subcommands. `agent watch` and the bridge read Herdr's event stream
on its socket. `build wait` reads the run's ledger, and `pane wait-shell` reads the pane's
process info.

| Subcommand | Does |
| ---------- | ---- |
| `tandem agent watch [NAME...] [--root DIR] [--mailbox DIR] --timeout MS` | Waits for one of the named agents to change status. Prints `changed<TAB>NAME<TAB>STATUS` and exits 0, or prints `timeout` and exits 0. Exits 27 with `agent_exited<TAB>NAME` when an agent is gone, and 3 when the stream breaks or Herdr is unreachable. `--root` adds the durable run's builder and reviewer. `--mailbox` also returns on a message file in the relay's queues (`queued<TAB>PATH`), a change to its run marker (`run<TAB>PATH`), or a write to the run's state (`nudge<TAB>PATH`). It exits 1 when the file watcher cannot start |
| `tandem agent self [--expect NAME [--claimed ROLE] [--timeout MS]]` | Prints the name of the agent in this pane (`HERDR_PANE_ID`), or nothing. With `--expect`, it prints whether this shell is the reviewer pane NAME instead: `accept` or `refuse`, a reason and a detail, separated by tabs. See [Which pane is the reviewer](reviews.md#which-pane-is-the-reviewer) |
| `tandem agent ready NAME` | Reads the agent's pane and exits 0 when it shows its own input. Exits 23, with `agent_not_at_input<TAB>message` and the screen on stderr, when it shows a dialog a person has to answer. `tandem-pair` runs it before it says `pair ready` |
| `tandem agent prompt NAME TEXT --as KIND [--wait-unblocked MS]` | Sends the prompt the way KIND is delivered and confirms the turn ran. KIND is task, review, handback, verdict, question or notice, and `cmd/tandem/deliver.go` has one row of checks for each. The planner's kinds wait up to 2 minutes for a blocked agent, or for a pane showing a subagent or a list, before typing. `--wait-unblocked` sets that wait in milliseconds and needs `--as`. Every `tandem agent prompt` refuses such a pane with `agent_input_elsewhere` (see [A pane showing a subagent or a list](refusals.md#a-pane-showing-a-subagent-or-a-list)) |
| `tandem build wait --root DIR (--until STATE)... \| --until-not STATE --timeout MS [--tick] [--fields]` | Prints the run's status and exits 0 once it reaches a wanted state, or 23 at the timeout. `sent` matches once the current attempt's prompt went out. `--tick` runs a tick before each check. `--fields` prints the state, pause code, dispatch, pause reason, first unfinished task, builder pane, reviewer pane, plan path, collaboration id, the current task's number, the run's task count, the current attempt's number, the run's phase and `feature_review` (`open`, `unsent`, `failed` or `changed`, empty otherwise), followed by `review_limit`, as NUL-separated fields, at the timeout too |
| `tandem build archive-stopped --root DIR --plan FILE [--state-home DIR] [--timeout MS]` | Archives the checkout's active run when it built the plan file FILE and has stopped or finished. A finished run is archived as it is; a paused or stopping run is stopped first, and the command ticks until it has paused with code `stopped` (default timeout 180000 ms), then recovers and archives it. Prints `{"archived": "RUN_ID"}`, or `{"archived": ""}` when the checkout has no active run. It never settles a delivery, and it refuses a run that is `running` or built another plan file. `tandem-handoff --resume` runs it; `--resume-from` does not |
| `tandem build tick --root DIR --observe-agents` | After the tick, pauses the run with code `agent_exited` if Herdr reports its builder or reviewer gone. `tandem build recover` resumes it once the agent is back |
| `tandem build recover --feature-review --root DIR` | Asks the feature reviewer again: opens a new feature review over the tree as it is now (cancelling any unanswered delivered prompt, whose late reply is ignored) when the review failed, was superseded, or a delivered prompt got no valid reply in time, or types its prompt again when its delivery is unknown. Plain `tandem build recover` (and a bridge restart) leaves a feature review pause alone. After a `source_mutated` pause during a feature review, check `git status` first, then run this to review the tree as it is now. `tandem build tick` does not take the flag |
| `tandem build tick\|recover --root DIR --fields` | Prints the run id, state, pause code and `busy` when another tick holds the run, as NUL-separated fields in place of JSON. A tick that fails still prints them whenever it can read the run, and keeps its exit: 23 for a run paused at a gate such as `plan_changed`, 1 for any other failure. `tandem-bridge` logs the failure and still tells the planner about a pause. `--observe-agents` still looks for a gone pane after a failed tick |
| `tandem build status --root DIR --fields` | Prints the durable run's state, pause code, dispatch, pause reason, first unfinished task, builder pane, reviewer pane, plan path, collaboration id, the current task's number, the run's task count, the current attempt's number, the run's phase, `feature_review` and `review_limit` as NUL-separated fields, the same as `build wait --fields`. The last field is `true` for a `review_unknown` pause caused by the reviewer hitting its usage limit and empty otherwise. `feature_review` is `open` when a `review_unknown` pause waits on a delivered feature prompt, `unsent` when that prompt's delivery is unknown, `failed` when the feature review failed with findings, `changed` when the tree changed during an open feature review (a `source_mutated` pause), and empty otherwise. The phase is `building`, `checking`, `reviewing` or `repairing` while the run is running, and empty otherwise. The reason holds only facts about this run, such as the end of a failed check's log, a review's findings or why recovery stopped. `tandem-pause-note` says what to do |
| `tandem build event ingest --root DIR --claimed FILE --fields` | Prints what ingest did with the message, its disposition and reason, as NUL-separated fields in place of JSON |
| `tandem agent planner [--pane ID] [--kind KIND]` | Picks the planner's pane: the one named, else the calling pane when it runs an agent, else the only eligible Claude Code, Codex, Copilot or agy agent. `--kind`, `HERDR_PLANNER_KIND` or `defaults.planner_kind` picks the kind when several could plan. Prints its pane, cwd, tab, name and kind as NUL-separated fields. Exits 31 when no agent could plan, 32 when several could, printing pane, name and cwd for each, and 34 when the pane or kind is one that can't plan |
| `tandem agent adoptable --exclude-pane PANE [--tab TAB] [--kind KIND]` | Prints the pane and kind of the one unnamed agent `tandem-pair` may adopt as the builder (never a pane labeled as a reviewer or a planner), as NUL-separated fields, or nothing when there is none or more than one |
| `tandem agent check NAME --role builder\|reviewer --relay DIR` | Checks the agent named NAME against the pair's record for that role. Prints nothing when it matches. Otherwise prints `gone`, `kind` or `model` and what to do, tab-separated, and exits 36. `tandem-status` shows it as a warning, and a run checks it before it types a task or a review |
| `tandem agent kind NAME \| --pane PANE` | Prints the kind Herdr detected for the agent called NAME, or in PANE. Exits 10 when there is no such agent |
| `tandem agent count --kind KIND --under DIR [--exclude-pane PANE]...` | Prints how many agents of KIND work in DIR or below it, leaving out the named panes. `/repo-other` is not below `/repo`. Prints nothing when Herdr fails |
| `tandem pane split ...` | Splits a pane through Herdr and prints the new pane's id |
| `tandem pane split-direction PANE` | Prints `right` for a pane wider than twice its height and `down` otherwise, then its width and height, as NUL-separated fields. Exits 10 when Herdr gives no size |
| `tandem tab label TAB` | Prints `default` while the tab still has Herdr's numbered label, and `named` once a person has named it |
| `tandem config record-builder --relay DIR ...` | Resolves the builder with `config resolve`'s flags and writes `builder.json`. Prints its kind, autonomy and JSON as NUL-separated fields. `--dry-run` writes nothing. Exits 33, writing nothing, when the builder resolves with no kind or no autonomy |
| `tandem reviewer record --relay DIR --kind K --name N --autonomy A ...` | Writes `reviewer.json`. A running reviewer keeps the earlier record's model only for the same kind and name. Prints the model and the JSON as NUL-separated fields |
| `tandem config check-command --root DIR [--from DIR] [--fields]` | Prints the project's check command and check paths as JSON, or with `--fields` the command and then each path as NUL-separated fields. The command comes from the nearest manifest at or above `--from`, else from the build files in `--root` |
| `tandem config feature-review --root DIR` | Prints `1` when the project reviews the whole feature after the last task, and `0` when `.tandem.json` sets `"feature_review": false`. `tandem-handoff` reads it and passes `--feature-review` to `build start` on `1` |
| `tandem config project --root DIR [--from DIR] [--fields]` | Prints the project's resolved settings, the JSON `tandem-project` prints. `--fields` prints them as NUL-separated fields in the order the help text names, ending with any manifest that is not a JSON object, then each check path |
| `tandem config builder --relay DIR` | Prints the kind, autonomy and adopted (`true` or `false`) in the relay's `builder.json` as NUL-separated fields. With no readable record they are empty, empty and `false` |
| `tandem gate ruling --relay DIR --id ID` | Prints a review's verdict and the ruling that stands on it, as NUL-separated fields. A ruling never stands on a clean review |
| `tandem gate rule --relay DIR --id ID --because TEXT` | Records the planner's ruling in the review's sidecar and keeps every other key |
| `tandem gate record --relay DIR --id ID --plan PATH --verdict V ...` | Writes the review's sidecar, `reviews/ID.json`, with the builder and reviewer values `tandem-verdict` passes, through a temporary file and a rename |
| `tandem config write-manifest --file PATH ...` | Writes a `.tandem.json` with the given plans dir, check command, conventions file and builder kind, and an empty `prompt_extra`. `tandem-init` uses it |
| `tandem build start ... --feature-review` | Asks the reviewer pane for one review of the whole feature after the last task is accepted. Without the flag, the run finishes as before. See [The feature review](durable-runner-operations.md#the-feature-review) |
| `tandem build accept --feature-review --because "why"` | Finishes a run paused with `feature_review`, or with `review_unknown` when the pause waits on the feature prompt, without fix tasks, and records the reason. It refuses any other pause, an empty reason, and `--task` given with it |
| `tandem build start ... --fields` | Prints the start's answer as NUL-separated fields: engine, run id, dry run and any leftover legacy build record, on a refusal too. A missing value, `null` and `false` print empty |
| `tandem relay write handback\|verdict\|question --mailbox DIR --id ID ...` | Writes one message to the relay's queue for `tandem-bridge`, through a temporary file and a rename. `tandem-handback`, `tandem-verdict` and `tandem-ask` use it |
| `tandem relay log --dir DIR --id ID ...` | Writes one `tandem-ask` question and answer to the Q&A history |
| `tandem relay history --dir DIR [--limit N]` | Prints the Q&A history oldest first, leaving out `judge-*` files, for `tandem-relaylog`. Each record is 8 NUL-separated fields: the file, its JSON on one line, id, ts, from, to, question, answer. A file that is not a JSON object prints its path and seven empty fields. `--limit` keeps the last N |
| `tandem relay read --file F` | Prints a queued message for `tandem-bridge` as NUL-separated fields: id, kind, from, question, message, created, task, report_path, stuck, review, verdict. A value that is not a string prints as JSON; null or false takes the default (`question` for kind, `false` for stuck and review). Exits 1 when the file is not a JSON object |
| `tandem state active-run --relay DIR` | Prints the id of the durable run in the relay's `active-run.json`, or nothing when there is none. Exits 23 when the file cannot be read |
| `tandem trust clean --kind KIND --cwd DIR` | Removes the trust entry tandem added for DIR. Prints `removed`, or `none` when there was no tandem entry |
| `tandem pane wait-shell PANE --timeout MS` | Waits until the pane's foreground process is its shell. Exits 23 at the timeout and 3 when Herdr is unreachable |

`tandem config resolve`, `tandem agent launch-spec` and `tandem agent prelaunch` print JSON.
With `--fields` they print NUL-separated fields for bash instead, in the order each verb's
help text names. Every script in `bin/` reads and writes through them, so none needs `jq`.

Between passes the bridge waits on `tandem agent watch --mailbox`, and adds `--root` while a
durable run is active. A command that changes rows in the run's state leaves a `nudge` file
in the state root when it closes the store. That way a planner command such as
`tandem build stop` or `review-record` wakes the bridge at once.
`HERDR_BRIDGE_BACKSTOP_SECONDS` (default 30) sets the longest the bridge waits if it misses a
file event. Keep it under 600. A durable run reminds an idle builder and pauses as
`builder_silent` only when ticks come at most 10 minutes apart, so a backstop of 600 or more
can keep both from ever happening. `HERDR_BRIDGE_POLL_SECONDS` (default 1) sets the pause before the next pass after a
failed watch. `HERDR_BRIDGE_PENDING_SECONDS` (default 1800) sets how long a message typed
into the planner may wait for it to start before it counts as undelivered (see
[relay](relay.md)). The bridge writes `$MAILBOX/bridge.ready` once it is running, and
`tandem-pair` waits for that file.

## Keybindings

`prefix+i` pairs, `prefix+shift+h` hands off, and `prefix+a` toggles the agents. These come
from `config.toml`, so you only have them if you took the example config or copied those
entries across. `install.sh` never overwrites an existing config. The commands work
without the keybindings.
