# tandem

tandem runs a planner, a builder and a reviewer in separate [Herdr](https://herdr.dev)
panes. Each can be any supported agent CLI: `codex`, `claude`, `copilot` or `agy`.
You work out a plan with the planner. The builder implements one task at a time, and
the reviewer checks the plan, each task and, by default, the whole feature.

The planner and builder can ask each other questions without you copying answers
between panes. They share one checkout and branch, so there are no worktrees to merge back.

tandem works in any repository. It detects what it needs, such as the plans folder and the
check command, or reads it from that repo's `.tandem.json`.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/emsnoel/tandem/main/install.sh | bash
```

This installs the latest release into `~/.local/bin`. You need `curl`, `tar` and
`shasum` (or `sha256sum`). You don't need Go. Run the same line again to upgrade. The
installer never overwrites an existing Herdr config.

You also need Herdr 0.9.3 or later, and Herdr's integration for each agent you use:

```bash
herdr integration install claude   # for the agent you plan from: claude, codex, copilot or agy
herdr integration install codex    # repeat for each builder or reviewer kind you use
herdr integration install antigravity-cli   # for agy, as a planner, builder or reviewer
```

[guide/install.md](guide/install.md) covers installing a set version, building from source,
uninstalling and the full list of requirements.

## Quickstart

Start a planner in a Herdr shell at the root of your repository. Pairing works
without a `.tandem.json` file. This example uses Claude Code. For a Codex planner,
use [`tandem codex`](guide/configuration.md#per-project-configuration) so its sandbox
can reach Herdr.

```bash
tandem planner claude
```

Invoke the **tandem-pair skill** in your planner. On first use, choose a builder
and reviewer from the installed agents. Next time, even in a different repository,
the skill offers to reuse the [last successful pairing](guide/commands.md#choosing-a-pair).
Confirm it or change any role before the panes start.

To pair directly without the skill, give the planner an explicit combination.

```bash
tandem-pair --builder codex --reviewer claude
```

Use `tandem-project` to inspect the detected plans folder and check command.
Run `tandem-init` if you want to save project settings in `.tandem.json`.

Write a [plan](guide/reviews.md#plans) with the planner. Substitute its path below
and wait for a clean verdict before handing it over.

```bash
tandem-review docs/plans/my-feature.md
tandem-handoff docs/plans/my-feature.md
```

Each task starts in a fresh conversation. tandem runs the project's check and gets
a review before moving on. If the run pauses, the planner gets a note with next steps.

```bash
tandem-status                 # check the pair and any active run
tandem-pause-note --root .    # see why a paused run stopped
```

After the last task, the reviewer [checks the whole feature](guide/durable-runner-operations.md#the-feature-review)
by default. Once the run finishes, inspect the changes and run `tandem-unpair`.
It checks the stored task results and runs the project check again before closing
the pair. Only standalone handback reports need `--verified ID`.

See the [walkthrough](guide/walkthrough.md) for a complete example.

## Commands

| Command | Does |
| ------- | ---- |
| `tandem-init` | Writes `.tandem.json` and adds tandem's local folders to git's exclude file |
| `tandem-pair` | Starts the builder, the reviewer and the relay bridge, or reuses running ones. Safe to run again |
| `tandem-status` | Prints the pair's state. Changes nothing |
| `tandem-pause-note --root DIR` | Says what stopped a paused build run and what to do. Changes nothing |
| `tandem-review` | Asks the reviewer to review a plan |
| `tandem-handoff` | Sends a reviewed plan to the builder |
| `tandem-ask` | Asks the other agent a question and prints the reply |
| `tandem-unpair` | Runs the check, then closes the builder and reviewer panes |

`tandem pair` and `tandem-pair` do the same thing. Run `tandem` on its own to list every
command. [guide/commands.md](guide/commands.md) covers the scripts and built-in commands.

## Guides

Using tandem:

- [Install](guide/install.md): versions, building from source, uninstalling and requirements.
- [A worked example](guide/walkthrough.md): one feature, from setup to closing the pair.
- [Configuration](guide/configuration.md): `.tandem.json`, choosing each agent, and your user config.
- [Commands](guide/commands.md): every command, and the subcommands of the `tandem` binary.
- [When tandem refuses](guide/refusals.md): each exit code and how to fix it.
- [Plans and reviews](guide/reviews.md): how to write a plan, and when a review still counts.
- [Builds](guide/builds.md): how tandem runs a plan task by task, and what stops a build.
- [Launching the builder](guide/launching.md): the trust dialogs and flags tandem handles for each agent.
- [Optional Jev features](guide/jev.md): staffing advice.
- [Durable state](guide/durable-state.md): the `tandem state` commands.

How it works:

- [How the relay works](guide/relay.md): how a sandboxed builder sends messages, and the safety rules.
- [Design notes](guide/design.md): why tandem is built the way it is.
- [The build engine](guide/build-engine.md), [durable runner operations](guide/durable-runner-operations.md)
  and the [durable runner rollout report](guide/durable-runner-rollout-report.md).

Working on tandem:

- [Working on tandem](guide/contributing.md): the tests and the code layout.
- [Versioning](guide/versioning.md) and [releasing](guide/releasing.md).

## Licence

tandem uses the MIT licence. See [LICENSE](LICENSE).

The `tandem` binary includes Go modules under the MIT and BSD-3-Clause licences, and
SQLite, which is public domain. Each release tarball includes their notices in
`THIRD_PARTY_NOTICES`, which the packaging script generates from the binary.
