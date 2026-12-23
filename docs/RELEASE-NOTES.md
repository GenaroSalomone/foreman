# foreman 2.0.0

foreman 2.0.0 is smaller and steadier: 48 of 172 verbs, flags and brief keys are gone, and a message between agents ends delivered, queued, reported as unconfirmed, or in an error. Read [UPGRADE-2.0](UPGRADE-2.0.md) before you upgrade, and close or finish running tasks first. It also brings what [1.8.0-rc.1](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#180-rc1--2026-12-22) previewed; 1.7.0 was the last stable. One goal was missed: over the ten builds measured before this release, the median time from an approved review to main was 2.66 h, above the 2.5 h limit set for it.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Removed.** Verbs such as `hw wait-one`, `wait-monitor`, `cockpit-state`, `preview`, `worktrees`, `ledger`, `briefs` and `handle`; flags such as `--tab`, `--space`, `--here`, `--no-brief` and `--keep-preview`; brief keys such as `plugins:`, `skills:` and `placement:`. [UPGRADE-2.0](UPGRADE-2.0.md) lists each with its replacement.
- **Less to learn.** Every removed verb and flag fails and names its replacement. What stays is a promise: it changes only in a major version, except what the help marks `(experimental)`. Antigravity (`--agent antigravity`) is experimental: it works as before and may change or leave in a minor version.
- **Messages say what happened.** `channel-send` to a busy brainer now sends at once instead of queueing until it is idle.
- **Compaction keeps the work.** A Claude brainer keeps orders, running work and next steps when its context is compacted, and compacts at 300k tokens. Executors get compaction instructions of their own.
- **Three layouts in the app.** The installer adds layouts C, D and G with their themes, and keeps files of yours. [Watch the 29-second tour](https://github.com/GenaroSalomone/foreman/releases/download/v2.0.0/foreman-2.0.mp4).
- **Briefs refuse less.** A YAML list in `authorizes:` is read, and `simplest:` accepts any phrasing that contains the word `rejected`.

## Upgrade notes

- `hw done --keep-preview`: run `hw done` without it; dispatch with `--keep-pane --why "<who>"` to keep the executor. `--why` has no replacement: it only labelled that lease.
- `hw next --wait-ms <ms>`: set `HW_NEXT_WAIT_MS=<ms>`.
- `hw next --allow-stale-hooks`: merge the lane's base branch into the worktree, then run `hw next` again.
- `--tab` / `--space`: `--placement project-tab` / `legacy-space`. `--here`: `--placement here --worktree none`.
- `--no-brief`: a one-line brief. `--requested-by`: `requested_by:`. `--model-why`: `decision:`.
- `--subagent-model`: `subagent_model` in `projects.json`. `--allow-stale-hooks`: merge the base branch.
- `--no-handle-check`: create the handle or item first. `hw review --here`: nothing.
- `plugins:`: `review: [thermo, …]`. `skills:`: name the skill in the body. `epic:`: `after:`.
- `placement:` / `database:` / `invoker:` / `worktree:`: `--placement`, `--no-db`, `--report-to`, `--worktree`.
- `hw wait-one <pane>`, `hw wait-monitor <pane>…`: `hw wait <pane>…`.
- `hw cockpit-state`: `bin/cockpit-state` in the brain.
- `hw preview`: close with `hw done` without `--keep-preview`, or keep the executor with `--keep-pane --why "<who>"`. A lease that exists ends at its `until`, or when you delete `<run dir>/lease`.
- `hw worktrees`: `git worktree list` and `hw reap`; `hw status` still names strays and prints the `git worktree move`.
- `hw ledger`: `hw status <lane>`.
- `hw briefs archive|restore`: `mv` (or `git mv`) to and from `<lane>/briefs/archive/<yyyy-mm>/`.
- `hw handle <handle>`: `hw <lane> <task> --dry-run` names a handle that does not resolve.
- A chaining lease still counting when you upgrade was scheduled with the old verb: its timer fails and the pane stays open. Close it with `hw done`.

## What changed

72 changes since 1.8.0-rc.1.

### Added
- Compaction of a Claude brainer or executor keeps orders, running work and next steps without being asked; edit `lib/compact/` to change what it keeps ([REFERENCE](REFERENCE.md#compaction)).
- `hw train status` and `hw status` name an approved build whose `hw train add` never reached the train.
- `install.sh` and `upgrade` put layouts C, D and G, their themes and mods into the Herdr app. Files of yours are kept.
- `foreman-setup upgrade` names open tasks and live leases before it writes.
- `install.sh --check` warns when git has no `user.name` or `user.email`.

### Changed

<details>
<summary>29 changes</summary>

- The README is rewritten, and a new guide lists every removed verb, flag and brief key with its replacement ([UPGRADE-2.0](UPGRADE-2.0.md)).
- A Claude brainer compacts its context at 300k tokens; export `CLAUDE_CODE_AUTO_COMPACT_WINDOW` before `brain` to change it. Executors keep your account setting.
- `authorizes:` also reads a YAML list, with one parser for dispatch and `hw next`, and refuses unreadable entries. Problem: lists were dropped in silence.
- `hw next` with another `effort:` warns and goes on; another `model:` is refused. Problem: refusals over a level nothing could change.
- `review: none` on a fix round is ignored with a warning; the review is still owed. Problem: refusals where `hw` knew the answer.
- `simplest:` accepts any phrasing that contains the word `rejected`. Problem: refusals over punctuation and wording.
- `hw next <pane> <task>` uses the lane's brief of that name; prompts name briefs by absolute path. Problem: refusals, and paths executors could not open.
- Missing `asked:` comes from `kind`; an explore that builds writes `asked: build`. The template drops lines with no effect. Problem: repeated boilerplate.
- `hw done` does not run the pinned verification when the task branch's tip has an approving review for that exact commit and the worktree is clean; it names the review that stood in.
- In the app's cockpit a task is two lines without a card, and a running subagent always has its own line.
- `Give a value` is a key icon that shows while the pointer is on the row, in the same place in the three looks.
- Account usage is one strip with the highest window of each account; `Vault` sits beside the filters, which show their counts.
- In the Agents list grouped by space, a brainer's row carries its space's name and its executors hang under it; model and time are a second line.
- `hw status` counts tasks that are reported and closed in one line instead of listing them; `hw status --all` lists them.
- A lane's `ledger.md` or `drafts/` moving on the base branch no longer makes `setup/merge-task` or a push ask for a new verification.
- `hw review` starts Claude reviewers with skill names only and without claude.ai connectors or unused agents, so their first turn is smaller.
- A `hw review` re-check lists only new blockers and at most three lines for defects a user would meet.
- Verdict cache: editing a test-library function re-measures only the subjects that can reach it; `verdict-cache restamp` converts an existing table once.
- `hw train push` lands the base branch locally and pushes no remote; publish it with `git push <remote> main`.
- After a red incremental run, `setup/verify-for-push` starts the next run from it: it re-runs the red jobs plus what the new diff reaches, and the verdict says it started from a red run. The release cut still refuses it.
- Measured on a red batch followed by a three-file fix: the plan went from 639 of 642 jobs to 14 jobs plus 33 of 42 Go partitions.
- `hw` versioning: verbs, flags and brief keys marked `(experimental)` in the help are outside the compatibility promise.
- A plain `channel-send` never waits for a busy receiver: a brainer takes it at once, a busy claude executor gets it queued, a blocked terminal is an error.
- Still not immediate: a `claude`-vendor send to a session in a herdr pane waits and then errors, and a busy pi executor without a receipt adapter ends exit 5.
- `--agent antigravity` is experimental: it works as before and may change or leave in a minor version.
- The warning for a brief that orders `setup/test-hw` now says the full fast gate is run by the train, not by the brainer.
- In the app's cockpit, a click on a subagent focuses the terminal of the agent that owns it.
- In foreman's own repository, after a red train auto-land skips only the tree that went red, and a hand-written hold is reported as manual.
- Setup executors verify each thing once: the subject they changed and a focused Go test, then `setup/commit-tree`; no more touched-gate line.

</details>

### Removed

<details>
<summary>11 removals</summary>

- The detached copy that waited 540 s and could drop a message after exit 0 (`hw-send-*.out`).
- `hw done --keep-preview` and `hw done --why`: the preview lease is no longer written (one written by 1.x is still honoured until it expires).
- `hw next --wait-ms` and `hw next --allow-stale-hooks`.
- `hw` dispatch flags `--tab`, `--space`, `--here`, `--no-handle-check`, `--allow-stale-hooks`, `--subagent-model`, `--no-brief`, `--requested-by` and `--model-why`.
- `hw review --here`.
- Brief keys `delivery`, `sandbox`, `sdd`, `deployed_check` and `epic`, ignored with one line.
- Brief keys `placement`, `database`, `invoker`, `worktree`, `plugins` and `skills`, refused with their replacement.
- The `migrations` lane setting, accepted and ignored.
- `hw wait-one` and `hw wait-monitor`: `hw wait` calls them internally.
- `hw cockpit-state`, `hw preview`, `hw worktrees`, `hw ledger`, `hw briefs` and `hw handle`. Each one now fails and names its replacement. With `hw briefs` goes the `N finished briefs` line of `hw status <lane>`, and with `hw worktrees` its `--migrate`.
- `hw chaining-lease-start`, `-expire` and `-verdict`: one internal verb, `hw chaining-lease <start|expire|verdict>`.

</details>

### Fixed

<details>
<summary>27 fixes</summary>

- The status line context bar measures against your configured auto-compact window, not the model size.
- A run closed with `hw done --force` before it reported no longer owes an evaluation, so the same brief can be launched again.
- A verification that `hw done` is running now dies with it, also when `hw done` is killed.
- `hw next`, and `hw ruling` on a blocked task, take the earlier report's `done_*` labels off the pane, so a re-tasked run no longer reads as finished.
- `hw status` shows `waiting-answer` / `waiting-ruling`, `working` for a turn awaiting a child, and `reported-UNCONFIRMED`, as the cockpit does; the `ask N/3` note no longer outlives an answered ask.
- `hw review` no longer re-reads a whole build when its earlier reviewer was reaped or its dispatch never reached the receipt.
- A launch whose executor is working is no longer reported as not dispatched in a lane with the work book.
- `hw done` closes and removes nothing when `hw next` gave the pane a newer task while the close was verifying.
- A report now settles when its brainer was relaunched after the task was dispatched, including one already stuck as done-NOT-delivered.
- `setup/evals/pipeline-stages` dates a landing when the task's head first reached main: a hand merge is no longer dated at a later train land.
- A `setup/heavy` inside another runs its command at once under the parent's slot instead of queueing behind it; `heavy.log` records it as `nested:<tag>` with no wall time.
- `foreman-setup init` typed in a Herdr terminal finishes: its dry-run dispatch no longer takes that terminal for the demo brainer.
- The first install of the layouts opens the Herdr app on the foreman layout; that includes an upgrade while the app shows its default `main`. Any other layout is kept, and so is `main` if you return to it.
- `hw retro-done` fails and says it was removed.
- Refusals and the upgrade guide recommend commands that run as typed.
- The ledger hook prints at most 9,500 bytes, so it arrives whole. A longer ledger keeps orders, owed items, then facts, newest first, and says how many it left out.
- `hw outbox flush` retires an uncertain report whose run is closed or whose attempt the work ledger resolved, instead of sending it again; a re-sent report names its author and date.
- `hw ruling` on a blocked Pi task: an executor that reports again as soon as it gets the ruling is no longer refused its close
  because of a turn somebody typed while it waited.
- `hw review` and `hw done` no longer count PRs merged on origin as the build's own when a local-base lane is behind `origin/<base>`.
- A Claude executor that resumes after holding or a human boundary withdraws that turn state at its first tool call, so a plain `channel-send` queues instead of landing mid-turn.
- `hw secret` runs one `bw` at a time, so parallel calls can no longer lose the Bitwarden login; a locked vault is unlocked once. A hung `bw` is killed. `secret-unlock` now asks the password itself.
- `hw train push` counts a task added again once, at its newest merge, so its fix is not left behind for an older commit; `hw train status` lists it once.
- `hw done` no longer re-runs the pinned verification on a clean squash-merged branch: every path it changed is identical in the base, or its PR merged at this exact head.
- `hw reap` no longer reads an unmerged rename as squash-merged when the base still holds the old path.
- An incremental verify plan no longer lists the mutation partitions that only the release cut runs.
- A stuck report now settles after its brainer was relaunched twice.
- `hw next` no longer makes a queued or unconfirmed report of the previous task disappear: the outbox still delivers it to the brainer.

</details>

8 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.8.0-rc.1...v2.0.0)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#200--2026-12-23) · [Compare v1.8.0-rc.1…v2.0.0](https://github.com/GenaroSalomone/foreman/compare/v1.8.0-rc.1...v2.0.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
