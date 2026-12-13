# Changelog

## [0.23.0](https://github.com/emsnoel/tandem/compare/v0.22.4...v0.23.0) (2026-12-13)


### Features

* remember the last successful pairing across repositories ([4f24e6f](https://github.com/emsnoel/tandem/commit/4f24e6f7937aaed7a66f7cf1babe5767182a34ef))

## [0.22.4](https://github.com/emsnoel/tandem/compare/v0.22.3...v0.22.4) (2026-12-13)


### Bug Fixes

* count the pane reviewer's tokens in tandem build usage ([3106064](https://github.com/emsnoel/tandem/commit/3106064076c5c5745bd9ca70a796019cc8c0470a)), closes [#182](https://github.com/emsnoel/tandem/issues/182)
* hold every review to the project's conventions file ([fcb4330](https://github.com/emsnoel/tandem/commit/fcb4330beada3f87f72c7db33ac22973cb608e87)), closes [#150](https://github.com/emsnoel/tandem/issues/150)
* never adopt the pane tandem-pair runs in ([89511de](https://github.com/emsnoel/tandem/commit/89511dec39cbf056872f3abc1808498e16bfacfc)), closes [#185](https://github.com/emsnoel/tandem/issues/185)
* refuse a hand-off while the relay bridge is not running ([3550677](https://github.com/emsnoel/tandem/commit/3550677760db7f34746fbb915b5918757945b0fd)), closes [#186](https://github.com/emsnoel/tandem/issues/186)
* refuse to unpair a run that still owes its feature review ([e1decde](https://github.com/emsnoel/tandem/commit/e1decde8c6c6b6fd2fca21bf47f6b571d1d1f305)), closes [#151](https://github.com/emsnoel/tandem/issues/151)

## [0.22.3](https://github.com/emsnoel/tandem/compare/v0.22.2...v0.22.3) (2026-12-12)


### Bug Fixes

* catch a builder or reviewer that is gone or lost its model ([a4d7000](https://github.com/emsnoel/tandem/commit/a4d700053a7018ff6b42029112cbf9614475d2c0))
* check the herdr socket again before a handoff archives or starts ([d402750](https://github.com/emsnoel/tandem/commit/d4027501f174c5995a21f3d339119531e45aab36))
* give the reviewer a fresh chat per review and no sub-agents ([97489d8](https://github.com/emsnoel/tandem/commit/97489d85a4878b18e74d1ff45a48aaffae0b39af)), closes [#130](https://github.com/emsnoel/tandem/issues/130)
* keep the user's own agy allow rules in an auto launch ([c7b6586](https://github.com/emsnoel/tandem/commit/c7b65863bfdf8c2e89ebdff6d66094786e0fc312)), closes [#127](https://github.com/emsnoel/tandem/issues/127)
* never adopt an unnamed pane labeled as the reviewer ([1888986](https://github.com/emsnoel/tandem/commit/1888986b2cfa09cb337bec18cee4e9181809ace3))
* say how to recover when the herdr server went away mid-dispatch ([a6186cf](https://github.com/emsnoel/tandem/commit/a6186cfa2a7cee1178b07f4478ee21b2a80e7a7e))
* send no stop message to a builder that holds no task ([ef3abf4](https://github.com/emsnoel/tandem/commit/ef3abf4255453fbfe866aeb6c9d4597eee6af1e2))
* show a paused or running build run in tandem-status ([b4939d5](https://github.com/emsnoel/tandem/commit/b4939d587d8313298ab1441105b4f82875316af7))
* tell a paused run's archive refusal to stop the run first ([a2612a9](https://github.com/emsnoel/tandem/commit/a2612a90a9aea367685f3f82ff03dc9ace916886))

## [0.22.2](https://github.com/emsnoel/tandem/compare/v0.22.1...v0.22.2) (2026-12-08)


### Bug Fixes

* end the open jobs that kept a finished run from being archived ([c9f295e](https://github.com/emsnoel/tandem/commit/c9f295e6b96be297a9491a535637f2cba303c4ec)), closes [#166](https://github.com/emsnoel/tandem/issues/166)
* give the builder a short handback path it cannot easily mistype ([5876b39](https://github.com/emsnoel/tandem/commit/5876b397f6d39c499c5e9e973bd693bb3332fa8b)), closes [#164](https://github.com/emsnoel/tandem/issues/164)
* read agy's background task count as work still running ([d4c88d3](https://github.com/emsnoel/tandem/commit/d4c88d3360ae77bb58cbc9c22f6adac18f10fc24)), closes [#165](https://github.com/emsnoel/tandem/issues/165)
* read busy, background-held and rate-limited panes correctly ([6e4f8b9](https://github.com/emsnoel/tandem/commit/6e4f8b9a75526a0fd8b657d6bedbd093ffa3e709)), closes [#153](https://github.com/emsnoel/tandem/issues/153) [#156](https://github.com/emsnoel/tandem/issues/156) [#129](https://github.com/emsnoel/tandem/issues/129)
* resume from a finished run and say how many tasks it carries ([f63116c](https://github.com/emsnoel/tandem/commit/f63116c65f5d66d0965dc702d8908170304cd7bb)), closes [#155](https://github.com/emsnoel/tandem/issues/155) [#154](https://github.com/emsnoel/tandem/issues/154)
* stop the relay bridge reliably when a pair is closed ([8fe9d33](https://github.com/emsnoel/tandem/commit/8fe9d332120827569fa91d68773a45a6a44efb04)), closes [#124](https://github.com/emsnoel/tandem/issues/124) [#131](https://github.com/emsnoel/tandem/issues/131)

## [0.22.1](https://github.com/emsnoel/tandem/compare/v0.22.0...v0.22.1) (2026-12-08)


### Bug Fixes

* tidy three loose ends of the whole-feature review ([9620e76](https://github.com/emsnoel/tandem/commit/9620e765478297e309d46cbde98ce49adf4a7a43)), closes [#157](https://github.com/emsnoel/tandem/issues/157) [#158](https://github.com/emsnoel/tandem/issues/158) [#159](https://github.com/emsnoel/tandem/issues/159)

## [0.22.0](https://github.com/emsnoel/tandem/compare/v0.21.0...v0.22.0) (2026-12-07)


### Features

* have the planner review the whole feature before it commits a build ([a7bb403](https://github.com/emsnoel/tandem/commit/a7bb4030495cd1416cf7ab991416bb229ae9cfc9)), closes [#149](https://github.com/emsnoel/tandem/issues/149)
* review the whole feature before a build run finishes ([af94c47](https://github.com/emsnoel/tandem/commit/af94c47128a1fba885be4322c6c2d9c09696fc6a)), closes [#149](https://github.com/emsnoel/tandem/issues/149)

## [0.21.0](https://github.com/emsnoel/tandem/compare/v0.20.1...v0.21.0) (2026-12-06)


### Features

* show the check and review phase, and the running check in a pane ([187bf47](https://github.com/emsnoel/tandem/commit/187bf476638cf826f6a0e35bee9759eda7f2a6a8)), closes [#134](https://github.com/emsnoel/tandem/issues/134)


### Bug Fixes

* accept Claude trust inherited from a parent folder ([ad068b6](https://github.com/emsnoel/tandem/commit/ad068b67e49a0031a7729035825a3e96c97a8c2a)), closes [#142](https://github.com/emsnoel/tandem/issues/142)

## [0.20.1](https://github.com/emsnoel/tandem/compare/v0.20.0...v0.20.1) (2026-12-06)


### Bug Fixes

* resume a stopped run with one command, even after a plan edit ([9e769a3](https://github.com/emsnoel/tandem/commit/9e769a3ac2845495d42f540083029d8513e98721)), closes [#135](https://github.com/emsnoel/tandem/issues/135)

## [0.20.0](https://github.com/emsnoel/tandem/compare/v0.19.0...v0.20.0) (2026-12-05)


### Features

* cut review and handback overhead in tandem builds ([c58a897](https://github.com/emsnoel/tandem/commit/c58a897ddd2de7f007e3ccc392cfed0fa45e3f02))

## [0.19.0](https://github.com/emsnoel/tandem/compare/v0.18.0...v0.19.0) (2026-12-05)


### Features

* one autonomy setting for every pane, and tandem planner for every kind ([f653f87](https://github.com/emsnoel/tandem/commit/f653f874035586d1f86943359fa143a6d918a85f))

## [0.18.0](https://github.com/emsnoel/tandem/compare/v0.17.0...v0.18.0) (2026-11-22)


### Features

* let Codex plan, build and review through a sandbox profile ([8f700a3](https://github.com/emsnoel/tandem/commit/8f700a3d90cc2cc0524729b101614d94b6c3223e))


### Bug Fixes

* resolve open agy, review, pair, status and test issues ([c62b02c](https://github.com/emsnoel/tandem/commit/c62b02c9c46d2bcef46a464f5526453af777d6f1))
* skip agy's feedback survey before typing into its pane ([de29d86](https://github.com/emsnoel/tandem/commit/de29d864bcf4bd44ed000998c58f75767bb565b6)), closes [#118](https://github.com/emsnoel/tandem/issues/118)
* stop reading Claude's idle agents hint as background work ([711ed6d](https://github.com/emsnoel/tandem/commit/711ed6d8046257cee84cd26b12a5395fd5d9f024)), closes [#123](https://github.com/emsnoel/tandem/issues/123)
* tell a plan reviewer to run a targeted test once, not poll it ([bffdbef](https://github.com/emsnoel/tandem/commit/bffdbeff7b915dc91e0f1aa34bf549f205408f60))

## [0.17.0](https://github.com/emsnoel/tandem/compare/v0.16.2...v0.17.0) (2026-11-21)


### Features

* add a folder-trust gate for Antigravity CLI ([88e61af](https://github.com/emsnoel/tandem/commit/88e61af4122b45553308dcb369f25bdbc5d5a74a))
* launch Antigravity CLI (agy) as an agent kind ([d509777](https://github.com/emsnoel/tandem/commit/d50977780ca3b274a080733f6449eb3046486917))
* let agy be the planner and link tandem's skills into it ([3c92724](https://github.com/emsnoel/tandem/commit/3c9272484ffe495dc9b37587e3ebf38404782a70))
* read agy's dialogs from its screen ([55909f5](https://github.com/emsnoel/tandem/commit/55909f5c5d43d18540222e20753ee40214b4d5fc))
* wire agy into Herdr session handling, doctor and pause notes ([9a7cbef](https://github.com/emsnoel/tandem/commit/9a7cbefab71786812dd5a106d6cbdba81814e641))


### Bug Fixes

* confirm an agy reset from agy's own process log ([41d62da](https://github.com/emsnoel/tandem/commit/41d62da059f44244f21933c65f6ecc498e4df17b))
* keep an unattended agy pane from asking before tandem's commands ([1dafb54](https://github.com/emsnoel/tandem/commit/1dafb543c7d83b1d7f1115874997540927cab91b))
* start a run with an unmeasured agent kind without a budget ([130063e](https://github.com/emsnoel/tandem/commit/130063e2b2ce5a08bb35eb95ec827b206b695bae))

## [0.16.2](https://github.com/emsnoel/tandem/compare/v0.16.1...v0.16.2) (2026-11-21)


### Performance Improvements

* run the shell suites in parallel and add a targeted test mode ([ec3fc6b](https://github.com/emsnoel/tandem/commit/ec3fc6bc9f4e0f168e9c74ec2d925dd40dc7f727))

## [0.16.1](https://github.com/emsnoel/tandem/compare/v0.16.0...v0.16.1) (2026-11-21)


### Bug Fixes

* let a tandem build of tandem pass the staleness check ([9b2a10d](https://github.com/emsnoel/tandem/commit/9b2a10d8acf300c7d8079618cf302f4c73455397)), closes [#103](https://github.com/emsnoel/tandem/issues/103)

## [0.16.0](https://github.com/emsnoel/tandem/compare/v0.15.0...v0.16.0) (2026-11-21)


### Features

* resume a stopped run at the task it stopped on ([bcd2155](https://github.com/emsnoel/tandem/commit/bcd215509b53ba626eb735e40e5d4b16e48f33f6)), closes [#84](https://github.com/emsnoel/tandem/issues/84)


### Bug Fixes

* answer codex's new-conversation picker when a reset opens it ([2403420](https://github.com/emsnoel/tandem/commit/2403420df452cec3f04dff6b8a813c8e9f5acfeb)), closes [#88](https://github.com/emsnoel/tandem/issues/88)
* keep tandem's local folders out of git without editing .gitignore ([93ef69c](https://github.com/emsnoel/tandem/commit/93ef69cf9ca5cb4b376b83c562eabbbf0c355331)), closes [#91](https://github.com/emsnoel/tandem/issues/91)
* let a codex sandbox run a gradle check when the user grants it ([adfb87c](https://github.com/emsnoel/tandem/commit/adfb87c86af8c1978ec372b61ffcd9b7e6c36f33)), closes [#85](https://github.com/emsnoel/tandem/issues/85)
* let build accept --task take the plan's Task-ID ([1941c8a](https://github.com/emsnoel/tandem/commit/1941c8a8413cd9614de406ee6e6155c66c2e5550)), closes [#93](https://github.com/emsnoel/tandem/issues/93)
* read a pane review reply from the reviewer's conversation log ([73f454f](https://github.com/emsnoel/tandem/commit/73f454f30a9576640707782af4d96a87d057b509)), closes [#86](https://github.com/emsnoel/tandem/issues/86)
* remind a builder that goes idle without handing back ([a037430](https://github.com/emsnoel/tandem/commit/a037430aa4d618321ebc98019e826fbc7f1eddf8)), closes [#90](https://github.com/emsnoel/tandem/issues/90)

## [0.15.0](https://github.com/emsnoel/tandem/compare/v0.14.3...v0.15.0) (2026-11-17)


### Features

* show what each pane is working on in Herdr's sidebar ([fede03d](https://github.com/emsnoel/tandem/commit/fede03d62f4fccbabc790540dabf85891d43c030))

## [0.14.3](https://github.com/emsnoel/tandem/compare/v0.14.2...v0.14.3) (2026-11-17)


### Bug Fixes

* build the review verdict from text and reject a broken reply at once ([7959d86](https://github.com/emsnoel/tandem/commit/7959d86e3de4a8e96be58a8d3b9ea4d59ed91c40))
* pass Copilot's documented --reasoning-effort flag ([bbc4b05](https://github.com/emsnoel/tandem/commit/bbc4b05fcf78aacf3def83f4840eb3c7c0b3c12c))
* send a failed check back to the builder as a repair ([259e8a8](https://github.com/emsnoel/tandem/commit/259e8a876241df03f39bdf6e15dcc7f1c40c532a))
* start Claude builders and reviewers without the user's Claude setup ([4ef3832](https://github.com/emsnoel/tandem/commit/4ef3832e85f2bf43a47c126f34c7769081125640))

## [0.14.2](https://github.com/emsnoel/tandem/compare/v0.14.1...v0.14.2) (2026-11-17)


### Bug Fixes

* count cached input at a tenth against the token budgets ([647c14b](https://github.com/emsnoel/tandem/commit/647c14b6eb5293cda4507da9cbdbd2548731c0eb))
* resume a run once a waiver covers the failure that paused it ([918c639](https://github.com/emsnoel/tandem/commit/918c63992a679e8b42a7679b0c82733f7905de0b))

## [0.14.1](https://github.com/emsnoel/tandem/compare/v0.14.0...v0.14.1) (2026-11-17)


### Bug Fixes

* ask the reviewer to check the tree when the builder changed nothing ([37726b6](https://github.com/emsnoel/tandem/commit/37726b6fede72b5f9e6062bafe38523088344786))
* hold a message the busy planner has not started on instead of failing it ([f330b50](https://github.com/emsnoel/tandem/commit/f330b50567fe0be61a530881406c9e0a7c87afec))

## [0.14.0](https://github.com/emsnoel/tandem/compare/v0.13.2...v0.14.0) (2026-11-15)


### Features

* derive pair names from the checkout ([f67201a](https://github.com/emsnoel/tandem/commit/f67201aa09746a7b07434e0489c06d507eb4ef07))
* label each pane with its worktree ([f7ac270](https://github.com/emsnoel/tandem/commit/f7ac270eaa56818330eb2d3b982600ec3792eb05))
* name each worktree's pair after its checkout ([6b8d429](https://github.com/emsnoel/tandem/commit/6b8d42930489aff4d8a062f2a7a21e98e589ac21))
* show the pair's names in doctor and status ([927296c](https://github.com/emsnoel/tandem/commit/927296c4cca4d0c7f016f0d936978f4d70dbc29c))


### Bug Fixes

* check pair name overrides and key ask and sender defaults to the pair ([9837b61](https://github.com/emsnoel/tandem/commit/9837b614f6013a8272ac1939b597d747ed2d140c))
* count only linked worktrees when pair names clash ([05a9645](https://github.com/emsnoel/tandem/commit/05a96452d2b8b0d76c2a74fa20415c2a41ada784))
* keep doctor read-only when the pair's names need a checkout id ([93e4831](https://github.com/emsnoel/tandem/commit/93e483198bd00cf4acca61f09df1d4ac18b6b11f))
* keep the planner's own pane out of the builder and reviewer lookups ([53471af](https://github.com/emsnoel/tandem/commit/53471af7003653f5f5e4aa90feeb67b1cec449f2))
* keep the status out of the builder's cwd when Herdr reports none ([27ca826](https://github.com/emsnoel/tandem/commit/27ca826e93383554fbcaeb649073c6d348df07f6))
* read pair names from pair.json before the state registry ([f0e3a02](https://github.com/emsnoel/tandem/commit/f0e3a02be593fce2118136a3c448ace899442cd5))
* read the pair record from the checkout toplevel ([7d5d9e0](https://github.com/emsnoel/tandem/commit/7d5d9e0efe037b890e24602a0308bfd693a08031))
* refuse to adopt a builder or reviewer from another checkout ([38a55b1](https://github.com/emsnoel/tandem/commit/38a55b1af44b643c201cb7cdd393806543272027))
* rename a tab that still has its position as its label ([f1eeded](https://github.com/emsnoel/tandem/commit/f1eeded84f627078739dfc8b0141101db7d03f9e))
* restart a relay bridge that delivers to the pair's old planner name ([e82d148](https://github.com/emsnoel/tandem/commit/e82d148a2750ac7dd6bd8eb0b7cb0f1bc61f7d11))
* write the state registry only from tandem-pair's real run ([c9533e0](https://github.com/emsnoel/tandem/commit/c9533e079b669e2368c57fb755b75f2a62ede243))

## [0.13.2](https://github.com/emsnoel/tandem/compare/v0.13.1...v0.13.2) (2026-11-14)


### Bug Fixes

* deliver to a planner under another name, one pair per checkout ([94a0e77](https://github.com/emsnoel/tandem/commit/94a0e777675eb82727224825c64abe937001e6d0))
* keep the tandem-pair skill to the planner and its decisions ([3c7111f](https://github.com/emsnoel/tandem/commit/3c7111fa1e94ea3a8afdf8ffc20e37a61e477808))

## [0.13.1](https://github.com/emsnoel/tandem/compare/v0.13.0...v0.13.1) (2026-11-14)


### Bug Fixes

* name the Claude Code and Copilot startup dialogs ([704636c](https://github.com/emsnoel/tandem/commit/704636c234997a4dc229b20551d90adf295c5b72))
* unpair after an archived run closes the pair ([edc6f09](https://github.com/emsnoel/tandem/commit/edc6f09eabe61ea7b1bc5fed13f418800354ecde))

## [0.13.0](https://github.com/emsnoel/tandem/compare/v0.12.1...v0.13.0) (2026-11-14)


### Features

* add a tandem-pair skill for the planner ([dfda0c6](https://github.com/emsnoel/tandem/commit/dfda0c6dc6c27c25c05d67daec7c4336c5b72771))

## [0.12.1](https://github.com/emsnoel/tandem/compare/v0.12.0...v0.12.1) (2026-11-14)


### Bug Fixes

* start an unattended Codex pane with the update check off ([3979478](https://github.com/emsnoel/tandem/commit/397947877032e9449fe27f2180399af625c65ee8))

## [0.12.0](https://github.com/emsnoel/tandem/compare/v0.11.2...v0.12.0) (2026-11-14)


### Features

* read each pane before a pair is called ready ([6801473](https://github.com/emsnoel/tandem/commit/6801473fff46eeaa8bb44dd775f00f5044f9936b))

## [0.11.2](https://github.com/emsnoel/tandem/compare/v0.11.1...v0.11.2) (2026-11-14)


### Bug Fixes

* the Codex hook check warns again and follows plugin manifests ([47e499f](https://github.com/emsnoel/tandem/commit/47e499faeb33b1ee0b21b3c57edecf2a29ed22db))

## [0.11.1](https://github.com/emsnoel/tandem/compare/v0.11.0...v0.11.1) (2026-11-14)


### Bug Fixes

* refuse to launch Codex into its hook review screen ([80d6dfb](https://github.com/emsnoel/tandem/commit/80d6dfb966c72e284e8bf61b74de3d736d8237b9))

## [0.11.0](https://github.com/emsnoel/tandem/compare/v0.10.0...v0.11.0) (2026-11-14)


### Features

* ship a tandem-plan skill for the planner ([f25908e](https://github.com/emsnoel/tandem/commit/f25908ed6fca3ebe1da8864f7409cf483bf5e905))

## [0.10.0](https://github.com/emsnoel/tandem/compare/v0.9.0...v0.10.0) (2026-11-14)


### Features

* name the five stop cases in the task footer ([c1d2e31](https://github.com/emsnoel/tandem/commit/c1d2e3163af29e957662b3169210dfa866250133))
* tell the builder when to stop, and drop the unused executor agent ([6718eb5](https://github.com/emsnoel/tandem/commit/6718eb52b79281cd959de190c9a6c241f88829f5))

## [0.9.0](https://github.com/emsnoel/tandem/compare/v0.8.0...v0.9.0) (2026-11-14)


### Features

* let Claude Code or Copilot be the planner ([11bf222](https://github.com/emsnoel/tandem/commit/11bf222e6b4b5288d52bd439bf842f1d6a0d5208))
* tell the builder how to wait in every task prompt ([e8d9b68](https://github.com/emsnoel/tandem/commit/e8d9b686ec01ee211f0acd80e82d794dc2b3e6f8))

## [0.8.0](https://github.com/emsnoel/tandem/compare/v0.7.0...v0.8.0) (2026-11-13)


### Features

* carry the project settings and the ruling in every task prompt ([65bbdd6](https://github.com/emsnoel/tandem/commit/65bbdd641bb251b3196b63ccba8b5a88df67ecaa))

## [0.7.0](https://github.com/emsnoel/tandem/compare/v0.6.0...v0.7.0) (2026-11-09)


### ⚠ BREAKING CHANGES

* re-pair every session after upgrading. A bridge left running from the previous version exits on its next pass, and its run stops moving until you pair again. The last release with the legacy engine is v0.6.0.
* make durable the only build engine

### Features

* make durable the only build engine ([dd1ea7e](https://github.com/emsnoel/tandem/commit/dd1ea7e8a4b2f1161dd3f7c01670d3617c8bb8f4))
* refuse a leftover legacy build with a clear note ([471a234](https://github.com/emsnoel/tandem/commit/471a2343b510decc22ac0e62a4ddac06f241ef0a))


### Bug Fixes

* correct the text and refusals the final review found ([921721c](https://github.com/emsnoel/tandem/commit/921721ccd6da7d8797633709653a4f8e869fcc88))
* name the prompt an unknown delivery is about ([e16a09a](https://github.com/emsnoel/tandem/commit/e16a09aea574177396eb2ec65cb829ded023b109))
* release a budget block once the usage it waited for is known ([fd6dabd](https://github.com/emsnoel/tandem/commit/fd6dabd9e373178805837025e09dc708fa9ff956))
* wait for a builder's acknowledgement before pausing a send ([305fd77](https://github.com/emsnoel/tandem/commit/305fd77ab10dfe956fbd144f9381c468ebac12bc))

## [0.6.0](https://github.com/emsnoel/tandem/compare/v0.5.0...v0.6.0) (2026-11-06)


### Features

* end a run whose prompt was never read ([c92edfb](https://github.com/emsnoel/tandem/commit/c92edfbb84f5b4040b81d716863907403fcad93e))
* pause a run whose builder waits on a dialog ([94f0bf1](https://github.com/emsnoel/tandem/commit/94f0bf11c00e52a8f5245a06495bd5280ad8009e))
* pause a run whose started builder goes silent ([8c17ce3](https://github.com/emsnoel/tandem/commit/8c17ce3c9f867154667d65adb2b44cf76f90fa57))
* tell the planner what stopped a run and what to do ([f30a0c0](https://github.com/emsnoel/tandem/commit/f30a0c0d42e6eb5755f823591f30826deceed776))


### Bug Fixes

* abandon a prompt as an event and close every printed route ([cab538e](https://github.com/emsnoel/tandem/commit/cab538eb4e1d8df3272dea18230837b7bc5322b7))
* keep pause notes true when a fact cannot be read ([1ee19cc](https://github.com/emsnoel/tandem/commit/1ee19cc21080fdf2aab0d661285fc9fa7869f3bc))
* let a stopping bridge pass a removed mailbox quietly ([804fb76](https://github.com/emsnoel/tandem/commit/804fb764121ac0efda45f1a49787f693086cf39d))
* let a stuck handback still pause a silent builder ([5c634ca](https://github.com/emsnoel/tandem/commit/5c634cafeffd3f3ba1063e20ee21f56ae976df73))
* let the bridge note a prompt nobody acknowledged ([30cdfcb](https://github.com/emsnoel/tandem/commit/30cdfcbe093d74fc979d8c847f28bcf3cea26243))
* make pause notes accurate and fillable ([2f8da82](https://github.com/emsnoel/tandem/commit/2f8da82ae502bfb3812c340255cb43b5464b44fc))
* point the silent note at the log line for a tree tandem cannot capture ([01ac093](https://github.com/emsnoel/tandem/commit/01ac0937a6e147379acd360d17d1460e4f68a0bb))
* report a pause made by a tick that also failed ([5857158](https://github.com/emsnoel/tandem/commit/585715896cf13a793def79d83003a736e4653ed2))
* retry a pause note the planner did not receive ([4ae3d3c](https://github.com/emsnoel/tandem/commit/4ae3d3cb75daa779b7b705af02299986db55dce2))
* run one bridge per mailbox ([afe604a](https://github.com/emsnoel/tandem/commit/afe604ad49bd01178bdcbabbd1b162fe2ae1df87))
* say a failed check printed nothing instead of calling its log unreadable ([afd8e5f](https://github.com/emsnoel/tandem/commit/afd8e5fe3789b36532fa8294b972123e97d4d677))
* start the stopped note at the recover step ([8c3c2bd](https://github.com/emsnoel/tandem/commit/8c3c2bdba0c0f9f2774c3e17987ddf32d4d72179))
* state the silence window the run used in the silent note ([e28731d](https://github.com/emsnoel/tandem/commit/e28731de4ec10c1817970d3b2c6849543edc8f3e))

## [0.5.0](https://github.com/emsnoel/tandem/compare/v0.4.0...v0.5.0) (2026-11-05)


### ⚠ BREAKING CHANGES

* discontinue OpenCode support

### Features

* discontinue OpenCode support ([9fd05be](https://github.com/emsnoel/tandem/commit/9fd05be3b7c0084213236c0757c76a98c9e499f2))


### Bug Fixes

* cancel open deliveries to a discontinued pane when a stop finishes ([3339ea7](https://github.com/emsnoel/tandem/commit/3339ea7a7d82d54dbb8e83836c3b3b3fcfa85662))
* keep planner deliveries open and hold recovery on a discontinued run ([de249c4](https://github.com/emsnoel/tandem/commit/de249c498055dbdfd7b85d6107d7554fa1f2e887))
* let a stop finish on a run with a discontinued agent kind ([2bde2c5](https://github.com/emsnoel/tandem/commit/2bde2c50dc44f86601a88b06052e34972cc28d17))
* pause a run whose agent kind is no longer supported ([b8b2d52](https://github.com/emsnoel/tandem/commit/b8b2d52d25680a616ff1300a56d9852c6ddce962))
* refuse a discontinued kind everywhere a pair or handoff can reach it ([0ad7bf7](https://github.com/emsnoel/tandem/commit/0ad7bf728f3bb612c92e421b6fb6eeab8d366334))

## [0.4.0](https://github.com/emsnoel/tandem/compare/v0.3.4...v0.4.0) (2026-11-01)


### Features

* install and run tandem without jq ([0448abe](https://github.com/emsnoel/tandem/commit/0448abee0f8fbfe0c6a77d43e885fb923abdf583))

## [0.3.4](https://github.com/emsnoel/tandem/compare/v0.3.3...v0.3.4) (2026-11-01)


### Bug Fixes

* stop calling each next task of a build a resume after a stop ([8f91976](https://github.com/emsnoel/tandem/commit/8f91976cb50a3f7634833af49207553580619bec))

## [0.3.3](https://github.com/emsnoel/tandem/compare/v0.3.2...v0.3.3) (2026-11-01)


### Bug Fixes

* refuse a missing handoff prompt template instead of sending an empty prompt ([22589bb](https://github.com/emsnoel/tandem/commit/22589bbc7ab9913adde41eb1eadd2040c4a925b6))

## [0.3.2](https://github.com/emsnoel/tandem/compare/v0.3.1...v0.3.2) (2026-11-01)


### Bug Fixes

* let tandem-pair explain an unresolved builder, and check every pair file for jq ([0783fef](https://github.com/emsnoel/tandem/commit/0783fefa1d9beac66d606d1e99cfd01e79bfb410))
* report a running reviewer's unenforced model once ([d1254a3](https://github.com/emsnoel/tandem/commit/d1254a3f2b1eefa4a7c69a15f01fd1019aca661d))

## [0.3.1](https://github.com/emsnoel/tandem/compare/v0.3.0...v0.3.1) (2026-10-31)


### Bug Fixes

* keep showing a trust gate that failed to write after doctor passes ([ba8a4ff](https://github.com/emsnoel/tandem/commit/ba8a4ff315df6a238f343f66d62df23f82561103))
* list --problems in tandem doctor's usage line ([ee686a8](https://github.com/emsnoel/tandem/commit/ee686a897bb1543d59c3d97e6f694d47069d5003))
* say Herdr did not answer when doctor's Herdr probe times out ([fda9483](https://github.com/emsnoel/tandem/commit/fda948366aa60820cc31bfc29a8c0232d48d99c9))
* show a trust gate warning once when doctor has already reported it ([2a52a8a](https://github.com/emsnoel/tandem/commit/2a52a8a3ad520be7e703e465860cab17da7ad47a))
* show tandem doctor's warnings when tandem-pair passes the check ([854307b](https://github.com/emsnoel/tandem/commit/854307b54c8e7f927a7d2ca24cbb80d781f082b1))
* skip doctor checks for roles that already run, as tandem-pair does ([21958a0](https://github.com/emsnoel/tandem/commit/21958a0858f8222cf135194c9423697122f31aa9))
* tell the user to re-run install.sh when tandem doctor is missing ([cf6e367](https://github.com/emsnoel/tandem/commit/cf6e3678b57e938de656c3b9c45250c5d8d7919d))

## [0.3.0](https://github.com/emsnoel/tandem/compare/v0.2.0...v0.3.0) (2026-10-31)


### Features

* add tandem doctor to find setup problems before pairing ([ba5ad04](https://github.com/emsnoel/tandem/commit/ba5ad0491658851a5805cac45ca08c3f7a9cfd54))
* **pair:** run tandem doctor before opening any pane ([da20a02](https://github.com/emsnoel/tandem/commit/da20a020611c36299ed50e4165a14988af657ca7))


### Bug Fixes

* leave Codex's home untouched on a dry-run hook check ([0e48a9a](https://github.com/emsnoel/tandem/commit/0e48a9a4f0edbaa41840fea758ef5847a01b308a))
* let prelaunch accept a kind named on tandem-pair's command line ([83b6f31](https://github.com/emsnoel/tandem/commit/83b6f31b650a893166e41b49ad02b2309f4eba3b))

## [0.2.0](https://github.com/emsnoel/tandem/compare/v0.1.0...v0.2.0) (2026-10-26)


### Features

* add install.sh --uninstall ([0728ee8](https://github.com/emsnoel/tandem/commit/0728ee88f3cee57be97b7eb0d62c13509057c9dc))
* add install.sh --uninstall ([efee341](https://github.com/emsnoel/tandem/commit/efee3413fb191aa7ee55719337aa82b4c764c68d))

## 0.1.0 (2026-10-25)


### Features

* tandem, a planner and builder harness for Herdr ([f7f24df](https://github.com/emsnoel/tandem/commit/f7f24df00ad27dac1b3bec9a8749126024148a23))


### Bug Fixes

* ship third-party license notices in release tarballs ([43473b4](https://github.com/emsnoel/tandem/commit/43473b413c6084c3d94d7a88f2398321c0b0b676))
* ship third-party license notices in release tarballs ([0b2ca6f](https://github.com/emsnoel/tandem/commit/0b2ca6fa59213c6396686a9108a88565d9129cf6))
