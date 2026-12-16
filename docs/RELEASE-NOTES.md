# foreman 1.7.0

foreman 1.7.0 makes the road from a reviewed build to main shorter and harder to block: a red train sheds only what broke it and recovers on its own, the review is sized by the diff, prose rules become guards, and the stable gate judges each change once.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **A red push no longer holds everyone.** `hw train push` takes off only the tasks that reach the red job and lands the rest, and its summary names the tasks it could not judge because the job was already red on main. A push that died re-runs once by itself. A hung remote push is cut off after 2 minutes, named, and the lock is released. An approved review lands on the train with no brainer command.
- **The review is decided by the diff.** Sensitive paths force a full review and a small change gets a lean one. A re-check judges only the previous blockers. A fix round is reviewed on the branch it pushed to.
- **Rules that were prose are now guards.** One dispatcher runs every Bash guard in one process. `deny-prose-rules` refuses `sed -i`, recursive `grep` and sweeping commits. A turn that ends asking for an OK is refused once. A brief is linted as it is written.
- **The stable gate judges cohorts, not a window.** A stable is now compared with the previous stable on the tasks and events since that stable. Each one is judged once, weighted by its build time, and the stable is refused only when the difference is significant (permutation test, α = 0.01). The old 14-day table is still printed beside it, as information. See Measured for the comparison with 1.6.0. The causes are measured, and the work on them is under way.
- **Lighter sessions and opt-in Pi continuity.** Audits come from a cache for a faster `hw status`. A brainer or executor first turn drops the tools and skill listings it never uses. A lane's `mcp` field decides which tool sources its brainer and executors load. Personal Pi brainers get a readable footer and guarded background jobs; lanes can opt in to report unfinished work or prompt a live idle session to follow up on a verified wait.
- **Secrets and the cockpit.** `hw secret` reads a lane's own Bitwarden subfolder. The cockpit saves to the vault, says why a save failed, and groups Spaces by org.

## What changed

185 changes since 1.6.0 (1.7.0-rc.1 and rc.2 folded in).

### Added

<details>
<summary>36 additions</summary>

- `setup/heavy --wait-idle [--tag T]` blocks until no slot holds a job tagged T (no tag: any job), then exits 0; the sleep-poll refusal of a heavy poll points at it.
- A lane lists the brain programs its executors run in `<brain>/<lane>/guard-programs.txt`, same rows as the shipped list, read by the brain guard for that lane only. A row may name only a program under `<lane>/` or `tools/`.
- Lane field `plugins` (projects.json): the optional plugins a lane keeps in its brainer's first turn. One not listed is hidden from that lane's brainer (about 16k tokens).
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
- Personal lanes can opt in to assignment checks at settlement. `HW_CONTINUITY=1` observes without continuing the turn; the default is off. `ledger assign` and `ledger item` use stable IDs independent of the display ledger.
- An owned run can classify a direct HC report with `channel-send --report --outcome done:<task-generation> hc …` (or `blocked:<task-generation>`). This adds no Envelope and does not change delivery; unmarked HC text is not outcome evidence.
- The cockpit shows OpenCode Go beside the Claude accounts: `opencode 5h 7d 30d`, refreshed every 5 min by `bin/opencode-usage-tee`.
- The documentation site now has a guide to opting into personal Pi brainer continuity, using its native tools, and diagnosing or resuming a session without assuming it can restart itself.
- `fat-host db-count DB TABLE` prints only a row count from `state.db` or `fat.db`, with fixed DB and table allowlists and the host path guarded.
- `fat-host` runs by name, takes `--mode` on `write`/`mkdir`, flags read-only `exec` calls and gains `verify` (OK/FAIL health check).
- `fat-host` gains `setenv KEY`, `chmod` and `rm`, and `exec` arguments may hold spaces.
- `fat-host recreate hermes-fat` rebuilds the container so it re-reads `.env`, only if it still matches `deploy/run.sh`.
- Personal Pi brainers can run guarded background commands with `bash_background`. `/jobs` shows this session’s jobs and can stop a selected running job after confirmation. Completions wake Pi once.
- `hw` supports an opt-in personal Pi profile: OpenAI Luna for bounded exploration, Terra for routine work, and Sol at medium for complex work and review. Native and translated specialists use the same profile, without automatic provider fallback.
- An optional Pi footer extension shows the model, thinking level, live context, branch and extension statuses without cost and cache clutter.
- Pi's optional shell-summary extension shows one muted line per successful Bash call. Ctrl+O restores native details; failures stay visible. Load with `pi -e /absolute/path/to/setup/pi/shell-summary.ts`, or append the same `-e` to a `-ne` launcher alongside its adapter.
- Allow a configured Pi brainer to select the existing WhatsApp MCP server without enabling it for its executors.
- A train task ejected for being red alone gets its red jobs, failing lines and log path as its next task, reviving a closed pane; the brainer gets one line.
- A lane's `review_model` in projects.json sets the model of its reviewers, `--auto` included; `--model` still wins, and `hw review --dry-run` says where the model came from.
- A lane can give its personal Pi brainer a `turn_close` tool with `turn_close: observe|enforce` in `projects.json`; absent is off.
- Under `enforce`, a turn that declares nothing, or leaves open work, gets one more turn: at most two per input. What stays unresolved is shown in the footer.
- An idle Pi brainer wakes once when a declared wait expires or a run ends unreported. A wait can name another lane's verified run.

</details>

### Changed

<details>
<summary>64 changes</summary>

- The architecture diagram in the README and the docs is redrawn dark and minimal: you, the brainer, `hw`, executors, the reviewer, the train, engram, `setup/heavy` and herdr.
- A reviewer no longer holds its pane after its report; the review's verdict ends the reviewed builder's default lease: `approve` closes it, `changes-needed` leaves 60 minutes for the fix round.
- `setup/evals/waits.sh` prints metric lines on stdout and its table on stderr, like every other eval; before, its table made the whole `setup/evals/run` fail and save nothing.
- `setup/release/cut` has an `evals` gate (after `test-hw`): it saves the evals, compares with the previous stable's save, adds the table to the published notes, and refuses a stable whose v2 target is over 10% worse.
- `setup/suite-data/brain-guard-programs.txt` keeps only foreman's own programs and names no lane.
- The exported list is that file, now with `bin/docker` and `bin/agent-browser`; the stale `setup/brain-guard-programs.txt` left the overlay.
- `--ignore-load` on a dispatch lifts the load caps only: a FULL `bin/memguard` still refuses the launch, naming memguard, and `--dry-run` says so.
- `setup/go-test-core.sh +a,b` compiles core's test binary once and every partition runs it; before, each parallel partition compiled the package cold (~1 GB each).
- `hw train add` refuses a build whose review did not approve its head, naming the `hw review` command that fixes it; only a `review_accepted` in the build's receipt bypasses it.
- Every train verb appends a line to `<git common dir>/hw-train/<lane>.events`.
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
- A Claude executor's first turn no longer lists the cowork plugin's skills nor 11 claude.ai skills no executor used; one settings file in the run directory hides them.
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
- The sidebar's Personal / Work tabs now filter the Agents list too, in every view: only the agents of the chosen tab's spaces are listed. The second tab is labelled Work. ([herdr-app](../herdr-app/README.md))
- The lane field `plugins` (1.7.0-rc.2) is replaced by the lane's `mcp` map. A tool source mapped to `brainer` is kept for the brainer alone, and a plugin source the lane does not name is hidden from its brainer.
- An executor loads a tool source (a Claude plugin or an MCP server) only when its lane's `mcp` map in `projects.json` names it. A brainer is affected only by the plugins it hides.
- An executor whose lane keeps a tool source that can reach a person (send a message, place a call) cannot use those tools unless the lane maps the source to `send`.
- A `setup/go-test-core.sh` change no longer runs the whole suite: the incremental verdict runs every Go partition and the subjects that read it.
- A change to `setup/heavy`, `bin/suite-gate` or five other runner files that decide no verdict now reruns their readers instead of the whole suite.
- A `setup/tests/_common.sh` change that only touches helper functions now reruns the subjects that reach them; a top-level change still runs everything.
- The gate an executor runs now records itself in the run receipt, so a reviewer skips re-running a gate the builder already ran green on the same clean tree.
- The stable release gate now judges each task and event once, against what shipped before, and refuses only a significant regression past 10% that misses its target.
- `hw train push`, when red, re-runs the red jobs on the base plus each reaching task alone, and ejects only tasks red alone (all, if every one is green alone). Jobs red on the base eject nobody.
- `hw train push` runs first the tests its tasks reach, and stops at the first red it can pin on a task, ejecting it at once. A `--cold` push runs to the end.
- The cockpit replaces the Claude personal usage row with a link to ChatGPT’s usage page. The link opens only on click; live ChatGPT percentages are unavailable. Default and OpenCode usage rows are unchanged.
- The cockpit shows ChatGPT usage from the signed-in Codex account, while retaining the usage-page link. Missing windows are shown as dashes and old readings are marked stale.
- Cockpit queue: report and blocked rows give the summary the full row width (buttons sit under it), show long commit ids as 7 characters, and mute past reviews so the actionable blocker stands out.
- The cockpit has one state writer per machine instead of one per brainer: each `cockpit-state --bind-pane` start registers its brainer and the running writer serves it.
- The shared writer waits once per beat, for every brainer together, for the context reads of the panes it serves: a pane that does not answer keeps its last context and no longer holds up the other brainers' files.
- `done-invoker` accepts a report that names no `#id` when its findings are saved under `<lane>/<task>/findings`, and appends their ids to the report.
- `fat-host write` replaces the file atomically and prints the sha256, mode and owner it reads back.
- `setup/heavy --short`: a job killed at the cap (124) is re-run once in a normal slot, exiting with that run's code. Other failures are not re-run; `HW_HEAVY_SHORT_NO_REQUEUE=1` keeps the 124.
- Personal Pi executor sessions, including revived sessions, use the readable footer and compact shell display already used by personal Pi brainers.
- Personal Pi brainers start with Astra at low thinking, while resumed sessions keep their selections.
- Personal Pi brainers start with the compact shell summary and readable footer. New sessions default to Astra; resumed sessions keep their saved model. Work launches are unchanged.
- Manual and automatic reviews on personal Pi lanes default to GPT‑6.2 Sol with medium thinking. They no longer inherit Claude account settings, and must prove required review skills from the Pi transcript.
- A lane with `review_qa: staging` gets no `qa` piece in its reviews, so a review of it no longer owes a `qa-tester` call it cannot make against localhost.
- The tool sources a lane's `mcp` line can name are declared in `projects.json` under `tool_sources`; a lane naming an undeclared one is refused ([REFERENCE](REFERENCE.md#customizing-a-lane-projectsjson)).
- `HW_CONTINUITY=enforce` in the environment selects nothing by itself: the lane needs `turn_close: enforce`.
- `hw train push`: when every task reaching a red job is green alone, the tip is verified once more before anything is ejected. Green lands the train; red again ejects them all.

</details>

### Fixed

<details>
<summary>83 fixes</summary>

- A background-shell watch no longer marks a pane as having ended unreported when a re-task (`hw next`) lands while it checks the process table.
- The brain write guard no longer refuses `gh-attach` or another command over a glob of the executor's own files (`"$HW_ARTIFACTS"/qa/*.png`) that cannot reach brain.
- `hw next` refuses at once to send the brief a pane is already running, naming the task, instead of waiting minutes for it to go idle.
- `hw next` restarts the run's dev server, on the same port, when the re-task leaves its worktree on another head, and sends the brief once the port answers; it says in one line whether it restarted.
- done-invoker's automatic review waits for the load cap (`hw review --wait`, detached) instead of staying undispatched.
- `hw status` lists a dispatch holding for the load cap, so a waiting reviewer is not an absent one.
- `setup/commit-tree` refuses a test-number clash before running the touched subjects, not after.
- The repo-write guard's refusal of a worktree write that shares a command with a read of a protected tree says to split it in two calls.
- `hw review` finds the pull request the build pushed to, so a fix round that pushes to its task's PR branch no longer sends the reviewer to a branch with no PR.
- A product executor can run `agent-browser …` (it resolves to the `bin/agent-browser` slot shim): the brain guard no longer refuses it, `bin/agent-browser` is in `setup/suite-data/brain-guard-programs.txt`, any verb.
- `bin/agent-browser` stays judged as the browser it fronts: a path argument naming brain (`screenshot`, `pdf`, `state save`) is still refused, as `bin/docker` already was.
- `done-invoker` no longer demands `gh pr ready --undo` when the build's PR is already MERGED or CLOSED (it cannot become a draft); an open ready PR is still refused.
- `ask-invoker`'s too-long refusal now says by how much: «question is 812 chars, limit is 600: cut 212».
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
- `hw status` and `hw train status` now show an auto-land push that failed without holding the train, with its exit code and log path.
- Executors are told to run one focused Go test in the short lane, so it no longer waits behind a full suite.
- `go-test-core.sh -run <TestName>` alone runs that test instead of refusing it.
- Claude executors no longer get the `Monitor` tool, which their guard almost always refused.
- The executor prompt shows `done-invoker --check` with its paragraph, and a retro brief names where transcripts are.
- `setup/heavy --wait-idle` no longer waits on a lock with a dead, missing (over a minute) or already-reported owner, and says why.
- `TestStallWatch` no longer fails on a loaded machine: it rewrites its stubs atomically and waits for the watcher's reads instead of fixed delays.
- A test subject that aborts on an unbound variable (or another error bash 3.2 reports as rc 0) is now red, also when it sets its own EXIT trap.
- `hw train push`: when some reaching tasks are base red, the eject summary counts them apart instead of claiming every task is green alone.
- `hw train push` no longer hangs on an unresponsive remote: each push times out after two minutes, names the remote, and keeps main landed.
- A `simplest:` line in a brief may start with a flag such as `--wait-idle`; a line with no change before `rejected:` is still refused.
- Cockpit queue: a long queue scrolls with the rows list, so its last rows and their actions are reachable.
- Personal Pi replays a due goal settlement after a restart if its continuation was not recorded, without repeating one already in the session or losing a later due child behind an unacknowledged earlier claim.
- Personal Pi brainers keep explicitly registered goals visible when only child work is completed or blocked. A verified wait, a whole-goal blocker, or explicit completion can account for the goal.
- Repeated failure to verify a linked run is shown separately from exit or delivery. This diagnostic does not by itself wake the brainer or redispatch work.
- Configured personal Pi brainers now surface their reported-but-open executors even without assignments; `none` does not clear them. Turn close supports one evidence-backed hold per report and rechecks it at expiry. It never closes panes or reaps worktrees.
- Personal Pi keeps failed-close reports from legacy executors visible without waking the brainer again after the bounded hold; a new report or newly recorded adapter PID reopens reconciliation, not permission to close.
- Retained blocked reports refresh ruling availability after reporting finishes, without offering a ruling to a pane scheduled to close. The container hold and the lane ledger update run together instead of delaying readiness one after the other.
- If a blocked report cannot close after a lease failure, its manual recovery command preserves `--blocked`.
- Opted-in personal Pi brainers now receive Claude user policy and their personal memory index. The index is preference data, not permissions. Work, executor and child prompts do not receive these additions.
- `hw done` protects later aborted prompts and drafts in Pi. On herdr-core it checks the resolved executor immediately before killing it and refuses unknown destinations or editor state. The check and kill are not atomic.
- If a Pi terminal disappears before close, `hw done` reports it already gone only after a second empty listing.
- Personal Pi brainers see approved lane skills and read-only specialists. Personal executors use the selected checkout’s skills and rules without inheriting unrelated policy; missing required account or shared rules stop the session.
- Route app-verified local relative terminal file links to Foreman Files as well as absolute paths and file URIs.
- A pi executor on the `go` roster no longer dies at launch with `env: pi: No such file or directory`: hw starts pi by its resolved path on every roster.
- `done-invoker` delivers from task 10 and up: a `t10`…`t19` task directory is no longer refused as "not a run root".
- Personal Pi brainers now load their lane's declared MCP servers and plugins from the selected account. Executors don't inherit them; context7 and the labeled Engram proxy are unchanged.
- The ChatGPT usage row omits the five-hour window when no five-hour data is available.
- Pi Jobs follow the lane's declared account, not an inherited personal configuration.
- Pi executors can close after the turn that delivered their report. `hw done` still refuses when a later input or an active conversation is detected.
- Personal Pi sessions accept prompts again after `/new`, `/resume`, and `/fork` without giving child sessions control of executor state.
- `/reload` keeps a manually selected personal Pi model if it is still registered and has configured authentication. Launch and revive still require the exact requested model; no fallback is used.
- Native Pi in the Personal setup brainer now offers the approved `brain-explorer` with guarded read-only tools, the Personal model mapping, and fresh-only launches (including grouped requests). It warns when the specialist cannot be registered instead of silently omitting it.
- The Agents sidebar shows the selected model for Pi brainers and follows Pi executor model changes, even before the next turn. The compact rail exposes the model on hover.
- `hw reap`: a detached tree a run left under its own TMPDIR is no longer expired as a cache tree. Only hw's own trees there (`hw-golden-*`, `hw-label-base.*`, `merge-task-verify.*`) and anything under `<cache>/hw` expire.
- Read-only production tools now select the backend by its exact application UUID instead of an obsolete numeric ID.
- `hw status` no longer paints a working pane STALLED, and `bin/stall-watch` re-arms instead of alerting while the pane's agent state is working: a long turn after a ruling is work, not a stall.
- A personal Pi brainer says when its global policy is missing, empty, oversized or unsafe. Who receives the policy is unchanged.
- Assignment checks re-arm once for an added item, a return from `human` to `open` and an expired `wait`. Observing no longer spends the question enforcement needs.
- whatsapp-mcp: `download_media` finds a message stored under the chat's LID when asked by phone number, keeps the CDN query in the direct path, and asks the phone to re-upload expired media (403/404/410) before failing.

</details>

### Security
- `fat-host` no longer prints secrets: `inspect` masks Env values, and `env`, `.env` and `secret` reads are refused.
- `fat-host` refuses `exec` of a shell, an interpreter or `ps` with an `e` option, which could print the environment.

2 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.6.0...v1.7.0)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#170--2026-12-16) · [Compare v1.6.0…v1.7.0](https://github.com/GenaroSalomone/foreman/compare/v1.6.0...v1.7.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
