# foreman 1.7.0-rc.2

foreman 1.7.0-rc.2 makes the road from a reviewed build to main shorter and harder to block: a red train sheds only what broke it and recovers on its own, the review is sized by the diff, and prose rules become guards.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **A red push no longer holds everyone.** `hw train push` takes off only the tasks that reach the red job and lands the rest; a push that died re-runs once by itself; `hw train add` refuses a stale golden by name; an approved review lands on the train with no brainer command.
- **The review is decided by the diff.** Sensitive paths force a full review, a small change gets a lean one, a re-check judges only the previous blockers, and a fix round is reviewed on the branch it pushed to.
- **Rules that were prose are now guards.** One guard dispatcher runs every Bash guard in one process; `deny-prose-rules` refuses `sed -i`, recursive `grep` and sweeping commits; a turn ending in a request for an OK is refused once; a brief is linted as it is written.
- **The cut and its metrics are honest.** `setup/release/cut` compares the evals with the previous stable, runs on a private worktree and predicts its gates with `--dry-run`; three release metrics count the right window.
- **A faster `hw status` and lighter sessions.** Audits come from a cache, terminals and browsers are read side by side, and a brainer or executor first turn drops the tools and skill listings it never uses.
- **Secrets and the cockpit.** `hw secret` reads a lane's own Bitwarden subfolder; the cockpit saves to the vault, says why a save failed, and groups Spaces by org.

## What changed

73 changes since 1.7.0-rc.1.

### Added

<details>
<summary>16 additions</summary>

- Lane field `plugins` (projects.json): the optional plugins a lane keeps in its brainer's first turn (today `elevenlabs`). One not listed is hidden from that lane's brainer (about 16k tokens).
- Writing a brief in `<lane>/briefs/` now shows, in the same turn, the refusals `hw <lane> <task>` would print for what the brief alone decides (`simplest:`, top tier, `review:`, `## Verification`, `secrets:`). `hw-core brief-lint` runs it by hand.
- A Bash guard, `deny-prose-rules`, refuses `sed -i`, recursive `grep`, name-searching `find`, and in a shared checkout `git add -A` and `git commit`, naming the alternative. Re-run `setup/install/install-guard-dispatcher.sh`.
- A brainer's Stop hook refuses once a turn that ends asking the operator for an OK; answer from the ledger's orders, or ask one closed question ending `Checked: <orders>`.
- The Spaces sidebar has one tab per lane `org` (from `projects.json`), each listing only that org's spaces; the choice is kept across restarts and a space selected from elsewhere opens its tab. ([herdr-app](../herdr-app/README.md))
- An approved review lands its build on the lane's train and starts the push with no brainer command; a red push holds the train and tells the brainer, and a green push clears the hold.
- Save to vault, Herdr cockpit only (the Claude mod has no terminal sheet): a header button opens `hw secret save`, which asks the Bitwarden item, then the value with no echo, and stores it like `put`. Agents cannot run it.
- `setup/evals/pipeline-stages` reads the train's `setup.events`: new metrics `review_report_to_train_add` and `add_to_push_start`, and `train_suite` and `total_to_main` use the event times where a task has them.
- `hw secret` resolves an item in the lane's own Bitwarden subfolder `agents/<lane>` as well as in `agents`; the same name in both is refused as ambiguous, and `put` writes to the lane's subfolder when it exists. ([INSTALL](INSTALL.md#bitwarden))
- `hw secret move <item> <lane>` re-files an item of the Bitwarden folder `agents` into `agents/<lane>`, creating the folder; `put` now creates it too when missing. ([INSTALL](INSTALL.md#bitwarden))
- An executor now sees a `[hw clock]` line between tool calls: minutes since dispatch, lease left and 5-hour bar when known. Every 10 minutes, and on every call near a limit. Claude Code, Antigravity and pi.
- `tools/fat-host/fat-host`: a lane's only route to its VPS, limited to one container and its directory. The executor guard denies raw `ssh`, `scp`, `rsync` and `sftp` to that host (`guards.json` `lane_remote_routes`).
- A pi executor now sees the `[hw clock]` line too (elapsed, lease, 5-hour bar; every 10 minutes, every call near a limit): the adapter appends the post-tool hook text to the tool result.
- Lane key `review_seed`: a command run in a reviewer's worktree after the lane provisions its database, so the reviewer's QA finds data; failure is printed, the review goes on. No lane ships a value: each lane sets its own.
- Every gate run leaves one row in `~/.cache/hw/waits.log` with its queue, full-suite-turn and suite-slot waits, who it sat behind and for how long, load1/swap at start and frozen seconds; `setup/evals/waits.sh` prints wait/(wait+run) per day and cause.
- `HW_HEAVY_WHEN_IDLE=stop` makes `setup/heavy` end a job when the console becomes active, exiting 75, instead of pausing it.

</details>

### Changed

<details>
<summary>27 changes</summary>

- A claude brainer's first turn no longer pays for tools no brainer uses: every `brain` launch denies `Workflow`, `ScheduleWakeup`, `SendFeedback`, `ReportFindings` and `ShareOnboardingGuide` (about 4.6k tokens). `Artifact` stays.
- Save to vault reads plainly: «Vault: a password or token», short prompts, «Saved <item> to the vault.» on success, and every failure in words with what to try.
- `setup/release/cut` runs its gates on a private worktree of `--ref`: another lane's uncommitted files no longer fail the candidate gate, but an uncommitted change to a file the cut ships still does.
- `setup/release/cut VERSION --dry-run` also says whether the candidate gate and the cold full-suite verdict would fail, in seconds, writing nothing.
- `hw next <lane> <task>` re-tasks the task's one live executor and prints the pane it chose; `channel-send <pane> "<msg>"` works without a transport word.
- `hw status` is faster with many panes open: it reads the open terminals side by side instead of one after another.
- `hw status` answers faster: its two engram audits are read from a cache they renew beside it, and the app's terminals and the browsers are read beside herdr.
- `hw train add` (and auto-land) runs the golden-comparing subjects a build's diff reaches, merged on main's tip, and refuses a stale golden by name, adding nothing. A subject red on main alone does not hold the build.
- Every Bash guard now runs in one process (`setup/guards/guard-dispatcher.py`) instead of one Python start per guard: about 0.09 s of CPU per Bash call instead of 0.32 s.
- `setup/install/install-guard-dispatcher.sh` replaces the six per-guard installers: it copies every guard and registers the one dispatcher entry in each account's `settings.json`.
- The executor prompt says when delegating pays instead of ordering it, and its ask, Judgment Day and browser-QA rules give a condition and a reason instead of capital-letter orders.
- A Claude executor's first turn no longer lists the cowork plugin's skills nor 11 claude.ai skills no executor used; one settings file in the run directory hides them. The elevenlabs plugin stays on.
- `ledger add` over the 4096-byte soft cap now lands with a warning that says how many bytes are re-injected each session; it is refused only past 32768 bytes (it was 8192).
- A clean rebase of an approved head carries the approval: done-invoker sends no new review and `hw done` offers the merge.
- A fix round of up to 40 code-only lines after an approve is not sent: close it with `hw done --accept-review "<why>"` (now allowed there), or run `hw review`.
- A diff with no code (docs, changelog fragments, briefs) owes no review and starts no speculative suite; `hw done` closes it without `--accept-review`.
- The reviewer is told not to rerun a gate already green on the head's tree: it runs only the tests the diff reaches.
- A diff in a guard, hook, secret, auth, send or install path is always a full review.
- `hw review --auto` is done-invoker's call (`--dry-run` only says whether a reviewer is owed). A review launch no longer waits for the load1 cap; memguard still holds it.
- On a train lane, a build's full suite runs while it is reviewed, so an approve whose tree it verified lands with no second suite. ([HOW-TO](HOW-TO.md#review-a-build))
- A build gets two fix rounds: a third `changes-needed` dispatches no fix and shows as ESCALATED in `hw status` with its open blockers until you rule. ([HOW-TO](HOW-TO.md#review-a-build))
- `verify-for-push` runs nothing for a tree that differs from a verified one only in lane documentation.
- A reviewer's blocker is now an unmet `## Done when` line or a defect the diff introduces with a concrete failing input; everything else is a `should` or `follow-up` and never changes the verdict.
- A re-check judges only the previous blockers and those its fix introduced.
- The review cap's refusal names the open blockers and sends them to the brainer before `--lift-cap`.
- `hw train push` takes off the train only the tasks whose diff reaches a red job, verifies the rest again and lands it; an ejected task shows in `hw train status` until added again.
- `hw train push` verifies each push against the one before it, so a push runs only the subjects and Go partitions its own diff reaches.

</details>

### Fixed

<details>
<summary>30 fixes</summary>

- The cockpit's Give, Look and Save to vault dialogs now close on a click outside them and end their terminal; the row says «cancelled», not a failure.
- The cockpit's Save to vault (and Give / Look) now says why a save failed (locked vault and how to unlock it, item already exists) instead of «vault-put exited 1»; its header hint no longer truncates.
- A train push that died without a verdict (a reboot, a kill) now re-runs by itself within a minute, once; a second death is owed in the lane ledger instead of looping.
- `release-pipeline.cut_attempts_failed` counts the cut attempts of the `--days` window, like its neighbours (it counted every attempt since 1.0, so an old failure never left it); the since-1.0 total stays on the human report, as `old → new`.
- `pipeline-stages.main_to_release` counts a task on main that no release has taken yet up to now (its wait so far) instead of dropping it, so the metric worsens the longer a release waits; the report prints `old → new`.
- `dispatch-friction.refusals` (and its per-family percentages) no longer count the refusal of a `--help` or `--dry-run`/`-n` invocation as a refusal of a real attempt; the report prints `old → new`.
- `done-invoker` queues a report for a brainer stuck on a permission or auth dialog instead of failing, tells the executor to end its turn, and delivers it once the dialog is answered.
- `hw review` of a fix round that pushed to its base branch (`round_of:` + `base:`, no `origin/task/<round>`) reviews the tip of `origin/<base>` and records `review_head`/`review_tier` in the round's receipt; with neither ref it names both.
- `hw train status` and `hw status` name a train push that died without a verdict («push <sha> started HH:MM died, no verdict») and show how long a HELD train has stood; the next `hw train push` runs it again.
- The detached auto-land push makes its TMPDIR beside `hw-run-tmp` instead of inside it, so `hw reap` no longer reads the suite's «outside the cache» fixtures as cache and the push stops going red.
- An executor's per-run `TMPDIR` is now a short real path (`/private/tmp/hw-run-tmp/<run>`), so unix sockets under it fit the 103-character limit.
- `go-test-core.sh --affected --run` inside an executor runs the focused tests of the changed test files instead of exiting 75 over the budget.
- The PR-attribution guard expands `$VAR` and `~` in a `--body-file` path, so a footer in `--body-file $HW_ARTIFACTS/pr-body.md` is refused.
- `hw` refuses at dispatch a `kind: build` brief sent with `--worktree none`, and names `--worktree new`.
- `hw train push` (and so auto-land) now pushes the landed main to every remote and prints one line per remote; a remote that refuses is named and never holds the train.
- After `done`, for a subagent, a non-executor or another session, the post-tool hook parks `clock-due` ahead, so `bin/hw-stop-hook.sh` stops starting hw-core on every tool call; `hw next` clears it for the next task.
- The resume after `--blocked` clears the parked `clock-due`; a subagent's hold never moves a due already ahead, replaces a near-limit 0, or passes the lease edge.
- A build's independent review now starts even when its report reaches a closed brainer (queued) or its delivery is uncertain; before, the promised reviewer never launched.
- `fat-host docker run` accepts `--memory-swap`, so the fat-asistente lane's own deploy script is no longer refused.
- A pi executor no longer loses a queued ruling when the post-tool hook is cut short: it is recorded delivered only once its text is in the tool result.
- A pi executor shows the 5-hour bar only when it runs on Claude, and no longer starts `hw-core` on every tool call for another provider's quota.
- `hw reap` now retires the loose work dirs of repoless lanes by `artifact_retention_days`, as it does for every lane with a checkout. It used to skip them, so their dirs piled up for good.
- `setup/measure/go-test-deps.py` removes its work directory in `~/.cache` when it is stopped by TERM or HUP, and removes older leftovers (over 2 days) at the next start.
- The status line's transcript tails in `~/.cache/hw/statusline-tail` are rotated: a tail untouched for over 2 days is removed when a new one is cut.
- `hw status` no longer counts the files of a work dir whose task reported more than `artifact_retention_days` ago: its row says `past retention` (reap retires it) instead of walking tens of thousands of files.
- A reviewer's browser profile is one variable under both names: hw now exports `AGENT_BROWSER_PROFILE` with the same path as `HW_BROWSER_PROFILE`, so a lane's QA preflight and its browser harness no longer log in and open different profiles.
- `hw train push` lands without a second suite run when main moved during the suite only by lane documentation, such as briefs committed at dispatch.
- `hw status` scans outboxes faster: below the third level it only looks for a `.hw` instead of listing every worktree directory, and task artifacts are counted side by side at any depth.
- The eval `hw-latency` also prints `.min` per verb (the fastest run is what the code costs); the release gate still judges `hw-latency.status-full.p50`, which every saved stable carries.
- The exported hw-core builds again: `review_seed`'s lookup lived in a file the export leaves out.

</details>

2 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.7.0-rc.1...v1.7.0-rc.2)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#170-rc2--2026-12-12) · [Compare v1.7.0-rc.1…v1.7.0-rc.2](https://github.com/GenaroSalomone/foreman/compare/v1.7.0-rc.1...v1.7.0-rc.2) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
