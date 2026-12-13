# Configuration

## Per-project configuration

`.tandem.json` sits at the repo root. It holds the project's settings, and the agents the
project wants for each role.

```json
{
  "plans_dir": "docs/plans",
  "check_command": "cargo test",
  "check_paths": ["src", "internal"],
  "conventions_file": "AGENTS.md",
  "feature_review": true,
  "builder": {
    "kind": "copilot",
    "model": "claude-sonnet-5",
    "autonomy": "full",
    "allow_degrade": ["effort"]
  },
  "reviewer": {
    "kind": "codex",
    "model": "gpt-5.5",
    "effort": "high"
  },
  "prompt_extra": "Extra instructions appended to the builder's launch prompt.",
  "task_input_budget": 3000000,
  "context_limit": 24000
}
```

Every key is optional, except `kind` inside a `reviewer` block.

The `builder` block takes `kind`, `model`, `effort`, `autonomy` and `allow_degrade`. The
older top-level `builder_kind` key still works.

The `reviewer` block takes the same keys. You need a reviewer, because reviews and builds
refuse without one. Choose one with the [tandem-pair skill](commands.md#choosing-a-pair),
pass `tandem-pair --reviewer KIND` or set a project default here. The skill can
reuse a confirmed combination across repositories without creating this file.

- A declared reviewer always starts with a plain `tandem-pair`. No flag skips it.
- `tandem-pair --reviewer`, `--reviewer-model` and `--reviewer-effort` override the block
  for that session only.
- A block with no `kind` stops the pairing and names the missing key, unless
  `--reviewer` or `HERDR_REVIEWER_KIND` supplies one.
- tandem ignores `args`, `path`, `sandbox` and `allow_widen` in the block and prints a
  warning, as it does for the `builder` block.

Kind approval covers the reviewer too. If the repository declares a kind you haven't
approved on this machine, pairing refuses with exit 22 until you run
`tandem-pair --approve-kind KIND`. To approve a Copilot builder and a Codex reviewer in one
run, use `tandem-pair --approve-kind copilot --approve-kind codex`.

When a build runs `check_command` after a task, it sets `TANDEM_BUILD_CHECK=1` in the
check's environment. `tandem-unpair` runs the check without it. A suite can use it to skip
what only a person can repair. tandem's own `tests/test-staleness.sh` skips its
installed-binary comparison this way, because a builder cannot reinstall tandem.

`check_paths` limits gate 8 of `tandem-unpair`, which checks whether the tree changed while
the check ran. With `check_paths` set, the gate looks only at those paths. Unset, or not a
JSON array, it looks at the whole tree. tandem doesn't guess a value, because unlike
`check_command` there is no sensible default.

`task_input_budget` is how many input tokens one build task may use, subagents included,
before tandem stops the build for a person to look. A cached input token counts as a tenth
of a token. The default is 3,000,000, and 0 turns it off. A run whose builder or reviewer
kind tandem can't read usage for, such as `agy`, starts with no budget. See
[What stops a build](builds.md#what-stops-a-build).

`context_limit` is the largest prompt, in bytes, that a durable run gives the builder for
one task. When unset or 0, the engine's default of 24,000 applies.
`tandem-handoff --context-limit N` overrides it for one handoff. A durable start measures
every task's first prompt against the limit before it creates anything. If a task doesn't
fit, it refuses, naming each task that doesn't fit and the limit that would. tandem never
cuts the required part of a prompt to fit: the task's brief, the plan's opening section and
tandem's instructions. So a limit smaller than a real task only blocks that task.

`prompt_extra` holds instructions for this project only, such as hardware the builder can't
test on, or deployment rules. Every task prompt of a run carries `prompt_extra` and asks the
builder to read `conventions_file`. Every review, per task and of the whole feature, asks
the reviewer to hold the work to `conventions_file` too. See
[What the task prompt carries](build-engine.md#what-the-task-prompt-carries).

When a key is missing, tandem detects it like this:

- **plans_dir** is the first of `docs/superpowers/plans`, `docs/plans`, `plans` and
  `.plans` that exists.
- **check_command** comes from `package.json` scripts (`check`, `verify`, `ci`, `test`), or
  else `Cargo.toml`, `go.mod` or `pyproject.toml`, or else a `check:` or `test:` target in a
  justfile or Makefile.
- **conventions_file** is `AGENTS.md`, or else `CONTRIBUTING.md`.
- **feature_review** is `true`. Only `true` and `false` are accepted; any other value stops `tandem-handoff`. Set it to `false` to skip the review of the whole feature after
  the last task. See [The feature review](durable-runner-operations.md#the-feature-review).
- **check_paths** has no detection. Without it, gate 8 checks the whole tree.

**There is no `planner` block, on purpose.** The planner is the agent you run `tandem-pair`
from, Claude Code, Codex, Copilot or agy, in a pane you opened yourself. So there is nothing for a
repository to choose. A key that tandem reads and then ignores is worse than one it refuses,
so it refuses. A `planner` block in `.tandem.json` gets a warning that points to
`defaults.planner_kind` in your user config, which is where a setting about your own
terminal belongs.

`tandem-pair` takes the planner's kind from the pane: the one named with `--planner-pane`,
else the pane you run it from, else the only Claude Code, Codex, Copilot or agy agent
running. A pane tandem named as some pair's builder or reviewer is never picked that way.
When several could plan, `defaults.planner_kind` (or `HERDR_PLANNER_KIND`) picks the kind.
An agent of any other kind is refused with exit 34.

**Start a planner with `tandem planner [KIND]`.** Leave out the kind to use
`HERDR_PLANNER_KIND` or `defaults.planner_kind`. `tandem codex` is short for
`tandem planner codex`. Arguments after the kind go to the agent. If the first
argument to the agent is `-h` or `--help`, tandem prints its own usage and starts
nothing. The `adapters.<kind>` entry in your user config sets the model, effort
and path as it does for a builder.

Codex's own sandbox blocks the Herdr socket that every tandem command uses. A Codex
you start with plain `codex` can't run `tandem-pair`. The launcher gives a sandboxed
Codex planner access to the socket through the same permission profile as a Codex
builder. It also lets the planner write to tandem's state home and the checkout's
`.git`, which `tandem-pair` and your commits need. The default `ask` autonomy still
asks before writing elsewhere outside the checkout. See [Sandboxes](launching.md#sandboxes).

The launcher refuses `auto` and `readonly` for an agy planner because agy's sandbox
blocks Herdr's socket. Use `ask` or `full`.

This repository keeps `builder_kind: "codex"` on purpose, so its own teardown keeps testing
that older key. Don't change it to a `builder` block for consistency. Its `reviewer` block,
with `kind: "codex"`, is there because reviews and builds refuse without one.

### Files renamed from `herdr-`

Two of tandem's files were named after Herdr before tandem had its own name. Existing
repos and machines already have them, so for each one tandem uses **the new name, unless
only the old one exists**:

| Now | Was | Where |
| --- | --- | ----- |
| `.tandem.json` | `.herdr.json` | The repo root. This is the manifest described above |
| `.tandem-relay/` | `.herdr-relay/` | The repo root. This is the mailbox. A builder paired from a subfolder also gets one there, holding its identity and reviews (see `guide/design.md`) |

tandem migrates nothing. A repo that has `.herdr.json` keeps using it, and
`tandem-init --force` rewrites that same file instead of creating a second manifest that
disagrees with it. Ask tandem which file is in use instead of guessing:

```bash
tandem paths manifest        # the manifest for this repo
tandem paths relay           # the mailbox folder
```

**If your repo still has `.herdr.json`, edit that file. Don't create a `.tandem.json` beside
it.** The new name wins when both exist, so tandem would read the new file and silently stop
reading every other setting in the old one. To move a repo over, rename the file:

```bash
git mv .herdr.json .tandem.json
```

`internal/paths` is the one place that decides these names, and the bash commands ask it
through `tandem paths` instead of repeating the rule. That matters most for the mailbox. If
the bridge and the asking agent ever disagreed about which folder it is, questions would go
unanswered and nothing would be logged.

## Choosing an agent

`kind` selects `codex`, `claude`, `copilot` or `agy`. You set behaviour with one shared
autonomy setting, and tandem maps it onto each CLI's own flags:

| autonomy | Codex | Claude Code | Copilot |
| -------- | ----- | ----------- | ------- |
| `readonly` | `--sandbox read-only --ask-for-approval on-request` | `--permission-mode plan` | `--mode plan` |
| `ask` | `--sandbox workspace-write --ask-for-approval on-request` | `--permission-mode manual` | *no flag, which is Copilot's own default* |
| `auto` | `--sandbox workspace-write --ask-for-approval never` | `--permission-mode auto` | `--allow-all-tools --allow-all-urls`, plus `--allow-all-paths` for the builder and reviewer |
| `full` | `--dangerously-bypass-approvals-and-sandbox` | `--permission-mode bypassPermissions` | `--allow-all` |

**`readonly` is for a planner, and an unattended builder stalls on it.** This is true of
every adapter. `readonly` withholds authority, so Codex runs it as
`--ask-for-approval on-request`, Claude Code as `--permission-mode plan`, and Copilot as
`--mode plan`. All three ask for approval. On 2026-09-04 we tested a Copilot builder. It
started cleanly in plan mode, then stopped at an approval dialog for `git status`, a
read-only command that the CLI still asks about. That is the setting working as designed,
not a mapping bug. Autonomy is about authority, and `internal/agent` keeps convenience and
authority as separate questions. Give a builder `auto`, and keep `readonly` for a role with
a person watching it.

**Copilot has no filesystem sandbox by default.** Its `--allow-all-paths` covers the
built-in file tools only. Shell commands run with your full user access, unless the
experimental MXC sandbox is on, and it is off by default. So a Copilot builder is unconfined.
Choose it knowing that.

**Copilot's `ask` is the one value tandem can't enforce.** Copilot has no
`--permission-mode` flag. Manual approval is its default, and `defaultPermissionMode` in
`~/.copilot/settings.json` decides it. So tandem honours `autonomy: ask` by passing no flag,
and a machine that set that key to `allow-all` will run with more permission than the
repository asked for. `auto` and `full` are not affected, because their flags override the
setting.

**tandem starts a Copilot builder or reviewer with `--no-ask-user`.** The `ask_user` tool
asks a person, and an unattended builder or reviewer has nobody to ask. A call to it would
leave the pane reporting `idle` and waiting forever. `tandem-ask planner` reaches a person,
and the builder and reviewer already have it. A Copilot planner keeps the tool.

**tandem also gives a Copilot builder or reviewer a fresh `--session-id`.** Copilot shows a
session-restore picker whenever `$COPILOT_HOME/open-sessions-state.json` isn't empty, and
closing a pair leaves an `Interrupted` entry there. So every pairing after the first would
hit the picker. **Herdr reports a pane stuck on that picker as `idle`.** `tandem-pair` would
say `pair ready`, `tandem-handoff` would say it delivered the plan, and the picker would
swallow the plan. A new session id skips the picker. tandem leaves a Copilot planner alone,
because that pane is somebody's own, and a new session would throw away the conversation
they are in.

**agy maps autonomy onto its own flags.** The table is measured against agy 1.5.14.

| autonomy | agy |
| -------- | --- |
| `readonly` | `--mode plan` |
| `ask` | `--settings '{"agentMode":""}'` |
| `auto` | `--mode auto`, plus allow rules for tandem's commands for the builder and reviewer |
| `full` | `--dangerously-skip-permissions` |

- agy's own default is Auto, which runs commands in a sandbox without asking. So `ask`
  passes `agentMode` as an empty string, and `readonly` and `auto` are sandboxed.
- Effort passes as `--effort` and beats a suffix on the model name. With `--model X-high`
  and effort `low`, agy gets `--effort low`, and tandem warns about the suffix.
- In Auto, agy reviews each command that would leave its sandbox, and the review can stop
  and ask. For the builder and reviewer, `auto` adds
  `--settings '{"permissions":{"allow":["command(tandem-ask)","command(tandem-handback)","command(tandem-verdict)"]}}'`,
  so the review never holds tandem's own commands. agy's `--settings` replaces the
  `permissions.allow` list of your own `~/.gemini/antigravity-cli/settings.json`, so tandem
  adds your rules after its three. An MCP tool or command you allowed there stays allowed.
  Other commands can still ask. Use `full` for a pane that must never ask.
- Isolation is ignored, because agy has no flag for it.
- Usage numbers and log-read review replies are unsupported for agy for now (#113). tandem
  reads neither from agy's conversation logs. A run with an agy builder or reviewer starts
  without an input budget, and `tandem build start` says so, because a limit tandem can't
  measure would pause the run before every review.

To override the builder for one pairing, use flags:

```bash
tandem-pair --builder copilot --builder-autonomy full
```

### The reviewer

The reviewer takes the same `kind` values and the same autonomy table. It reads only its own
settings, in this order:

1. a `tandem-pair --reviewer*` flag;
2. `HERDR_REVIEWER_KIND`, `HERDR_REVIEWER_MODEL`, `HERDR_REVIEWER_EFFORT` or
   `HERDR_REVIEWER_AUTONOMY`;
3. the `reviewer` block;
4. `defaults.autonomy` in your user config, for autonomy;
5. the adapter's default for its kind.

The built-in default autonomy is `auto`, as for the builder, because the reviewer runs unattended
and `readonly` would stall it. There is no default reviewer kind, and no
`defaults.reviewer_kind`.

Only the `reviewer` block or `--reviewer` turns a reviewer on. The `HERDR_REVIEWER_*`
variables adjust a reviewer that is already on, and `HERDR_REVIEWER_KIND` alone starts
nothing.

The reviewer never reads the builder's choices: the `builder` block, `HERDR_BUILDER_*`,
`defaults.builder_kind`, or the `model`, `effort` and `autonomy` in your user config's
`adapters.<kind>` entry. The `args`, `path`, `isolation`, `sandbox`, `allow_widen` and
`allow_degrade` in that entry do apply to the reviewer of that kind, because they describe the CLI on this machine.
The reviewer also reads `defaults.autonomy` because that key applies to every pane.

```bash
tandem-pair --reviewer claude --reviewer-model opus --reviewer-effort high
```

## User configuration

Your own adapter settings live in `~/.config/herdr/tandem.json`:

```json
{
  "defaults": { "builder_kind": "copilot" },
  "adapters": {
    "codex": {
      "path": "/opt/homebrew/bin/codex",
      "args": ["-c", "model_reasoning_effort=high"]
    },
    "copilot": { "allow_widen": ["autonomy"] }
  }
}
```

A repository can ask for settings, but it can't grant extra authority. tandem accepts
`allow_widen`, raw `args`, `sandbox` and an executable `path` only from your user config. It
ignores the same keys in `.tandem.json` and prints a warning.

`sandbox` widens a sandboxed builder's or reviewer's sandbox so the project's check can
run, for example a Gradle check that writes `~/.gradle`. See
[Letting a check run in the sandbox](launching.md#letting-a-check-run-in-the-sandbox).

### Run every pane without prompts

Set `defaults.autonomy` in `~/.config/herdr/tandem.json` to run every pane at `full`:

```json
{ "defaults": { "autonomy": "full" } }
```

`full` turns off all approval prompts and removes each agent's sandbox, giving the
agent your full file and network access. agy stays sandboxed if `adapters.agy.args`
includes `--sandbox`. Claude Code shows its Bypass Permissions warning until you
accept it once.

`defaults.autonomy` is your lowest-priority autonomy setting. It only beats the
built-in default. These settings take priority for each pane:

- Builder. `--builder-autonomy`, `HERDR_BUILDER_AUTONOMY`, the repo's `builder`
  block and `adapters.<kind>.autonomy`. For a Codex builder, valid legacy
  `HERDR_BUILDER_SANDBOX` and `HERDR_BUILDER_APPROVAL` settings override all of
  these, including the flag. For example, `HERDR_BUILDER_SANDBOX=read-only` forces
  `readonly` even with `--builder-autonomy full`.
- Reviewer. `HERDR_REVIEWER_AUTONOMY` and the repo's `reviewer` block.
  `tandem-pair` has no reviewer autonomy flag.
- Planner. `HERDR_PLANNER_AUTONOMY` and `adapters.<kind>.autonomy`.
  The planner launcher reads only user settings and environment variables for autonomy.

`tandem doctor` lists the builder and reviewer that `tandem-pair` starts at `full`.
Your planner picks up `defaults.autonomy` only when you start it with `tandem planner`
or its `tandem codex` alias.

### A lean Claude builder and reviewer

tandem starts a Claude builder or reviewer without your own Claude Code setup. Your
plugins, their skills and agents, your user hooks, your output style and your MCP servers
all stay out. Each of them adds text to every request the agent sends. On a machine with
about 30 plugins, a one-word prompt took 39,989 input tokens with the whole setup and
18,572 without it. A task of 30 to 40 requests pays that difference on each one.

The launch adds three flags:

- `--setting-sources project,local` loads the repository's `.claude/settings.json` and
  `.claude/settings.local.json`, and not `~/.claude/settings.json`.
- `--settings` adds one SessionStart hook, which runs Herdr's Claude integration script.
  Herdr then still learns which session the pane holds, after the launch and after `/clear`.
- `--strict-mcp-config` loads no MCP server, including one in the repository's `.mcp.json`.

The repository's own `CLAUDE.md` still applies. Your planner pane is yours, and tandem
never changes it.

The trade-off: anything the builder needs from your user settings is gone. That includes
your permission rules, your default model and a plugin skill you expect it to use. Put
what the project needs in its `.claude/settings.json`, or opt back in for one agent kind:

```json
{
  "adapters": {
    "claude": { "isolation": "none" }
  }
}
```

`isolation` is `lean`, the default, or `none`. It applies to every builder and reviewer of
that kind. If your `args` already pass `--setting-sources`, `--settings` or
`--strict-mcp-config`, tandem leaves that flag to you and does not add its own.

Codex and Copilot builders still load your whole setup for their CLI.
