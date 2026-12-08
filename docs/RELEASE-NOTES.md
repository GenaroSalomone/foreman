# foreman 1.6.0

foreman 1.6.0 is the efficiency release: hw answers faster, the gates spend less, a red is a defect rather than noise, and a brainer is no longer tied to one vendor.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **The cold release gate in 38 minutes.** The full, uncached pre-cut suite (11,910 tests) passed in 2,296 s on the 1.6.0 candidate; on 2026-12-01 its p50 was 166 minutes. A red re-run repeats only the reds, and its verdict is reused by tree.
- **`hw status` in well under a second per lane.** Label reads, file walks, the engram count and brief-archive reads were cut with byte-identical output (`hw status setup` p50 1,023 → 484 ms), and a task in a shared checkout is listed once.
- **Fewer false reds.** Early-quitting readers, macOS's temp cleaner, empty Go sub-packages and whole-tree copies no longer fail or slow a gate; a fixture edit no longer runs the whole suite.
- **Any vendor can be the brainer.** `brain <lane> --agent antigravity` opens a Gemini brainer with the same ledger, write guard and handback refusal as a Claude one, and antigravity executors carry the lane's skills and guard.
- **Measured, not guessed.** `HW_TRACE`, the hw-latency and pipeline-stages evals, and a `## Measured` section in these notes compare 1.6.0 against its baseline.
- **Less code to carry.** Duplicate test harnesses, mutant drivers, fixtures and date parsers were merged and dead functions removed, with no behaviour change.

## Upgrade notes

- Replace `qa_target: true` in `projects.json` with `qa_note` naming how your lane's QA uses the URL (for example "pass it to the qa-tester").

## What changed

123 changes since 1.5.0 (1.6.0-rc.1, rc.2 and rc.3 folded in).

### Added

<details>
<summary>26 additions</summary>

- A lane's `migrations` glob in `projects.json`: a brief with `epic: <name>` is refused while another live phase of that epic names a migration path. `--ignore-after --why` overrides it. ([REFERENCE](REFERENCE.md))
- A brief with `after:` and no `epic:` prints the hint `¿épica? hw help epic`.
- Herdr app Cockpit: **Give** on a secret an agent asked for, **Look** on a value left for you; each opens a dialog with one terminal. The queue counts them and the **Done** confirm names unseen values.
- `cockpit/verbs.txt` gains `secret-give` and `secret-look`, with an optional fifth column `tty=yes`.
- `hw secret leave <name> "<what>"` hands a person a piped value; `hw secret look <project>/<task> <name>` shows it once on the alternate screen (`c` copies, cleared after 30 s). `hw done` names what was never looked at.
- Limit: whether Universal Clipboard or a clipboard manager keeps a copy of what `c` copies is not established, and nothing here handles it.
- `ask-invoker --secret <name> [--read] "<why>"` asks for a value by name, with its own budget of 3. `hw secret give` then wakes the executor with a fixed line, never the value.
- `hw secret read <name>` prints a value only for an item asked with `--read`.
- Cockpit state: `ask.kind` may be `secret`, with an optional `ask.secret` (`name`, `read`).
- `channel-send --queue <herdr|hc> <pane> - <message>` hands a working hw executor a message without waiting for its idle: it returns at once, exit 0, saying it is QUEUED and where. The executor gets it at its next turn end, once.
- The Herdr cockpit's **Give a value** gives a working or reported task a value it never asked for, named in the dialog's terminal.
- `setup/go-test-core.sh +<a>,<b>` (what the fast gate and `--affected --run` queue) runs `go vet ./...` over `core/` first: a finding is red before any partition starts.
- `bin/memguard` reads the machine's memory (swap 80%+ with pressure) and names its biggest holders. While full, `setup/heavy` hands out no slot and a fresh `hw` launch is refused; `--ignore-load` overrides.
- At most two hw-run browsers at once: every `agent-browser open` of a run, typed or from a script, waits in `bin/agent-browser` for a slot and a clear machine; past 4 GB a run's browsers are closed, BLOCKED.
- `hw train push <lane> --cold` runs the train's suite as the cold full gate the release cut accepts; the cut finds its verdict on main's new tip, so a release pays one suite. Without the flag nothing changes.
- `HW_TRACE=<path>` makes `hw-core` append one line per verb run — `timestamp`, `verb`, `wall_ms`, `cpu_ms`, `exit` (tab-separated) — when the verb returns; unset, nothing is written and nothing is timed.
- `setup/go-test-core.sh` keeps a `go test` JSON stream per partition (latest run, `~/.cache/hw/go-test-json/<partition>.json`, or `HW_GO_TEST_JSONDIR`), and `setup/measure/go-test-cases.sh [-n N]` ranks the slowest Go cases across partitions from those streams.
- `waits.log` in the heavy dir: one line per heavy job (queue wait, run, why it waited) from `setup/heavy`, and one `refuse`/`launch` line per dispatch from the load gate. Trimmed at 30 days; `heavy.log` unchanged.
- `setup/evals/waits.sh --days N`: waits per lane and cause, and each refusal's minutes to its next launch.
- `hw <lane> <task> --wait[=MIN]`: when the load cap would refuse a launch, hold up to MIN minutes (default 60), re-reading the same gate every 30 s, and launch once it clears. `hw review` takes it too; not with `--ignore-load`.
- A new `-marketing` lane (`hw <lane> <task>`): a plain git worktree of its own checkout on the personal account, no database, no dependencies. Every lane guards its checkout.
- A task that reported stops its Docker containers (never removes them) and `hw next` or a ruling starts them again; `hw status` names one still running for a finished task.
- The website docs page explains how foreman improves itself: capture, decide, enforce and measure.
- `brain <lane> --agent antigravity` opens an agy brainer on the herdr app with a Claude brainer's ledger, write guard and handback refusal; `--resume` and `brain relaunch` resume it. It runs on the top listed slug, not the cheapest.
- An antigravity executor's plugin carries the lane's skills, the brief's `skills:` and `cheap-explorer` (manifest: REGISTERED); the brainer's carries the lane's and brain's skills and agents. agy reads no `.claude/skills`.
- `qa-planner`, a vendored plugin (softaworks/agent-toolkit `qa-test-planner`, MIT, pinned at 3027f20): a brief loads it with `plugins: [qa-planner]` to write test plans and expected results before a QA walk. Markdown only; its interactive scripts are left out.

</details>

### Changed

<details>
<summary>51 changes</summary>

- The release cut's mutation-step estimate batches the partitions with the budget gate's own `batch_wall` and `GO_CAP` instead of a second copy of the rule.
- The org chief how-to names the lane folder it needs: `CLAUDE.md`, an empty `decisions.md` and `briefs/`.
- The overlap warning at dispatch recognises the paths of the lane's own repository, not only foreman's directories.
- The short lane's cap counts the seconds a job ran, not the seconds its process tree was frozen by the memory guard: a frozen short job is no longer killed at 120 s of wall time.
- `done-invoker`'s "already notified the brainer" refusal names the marker it found and when it was written, and says when a ruling resumed the task before it, so a blocked, ruling, done cycle is not read as a second completion.
- The reviewer's brief names the focused `setup/heavy --short -- sh -c 'cd core && go test … -run <T> .'` for when `--affected` refuses a batch over budget.
- Editing a shipped doc or a site page under the overlay now selects the site subjects (1412, 1437) at commit instead of in the full gate.
- A queued message rides the ruling queue; PostToolUse leaves it for the turn end, as it does not for a ruling.
- The shared rules now name both read-only routes for a production database lookup on the VPS: the parameterised-SELECT CLI and the fixed-query helper. The old local script is no longer named as a route.
- `hw train push <lane>` closes, once main has moved, the tasks the train merged and their open reviews with `hw done`, one line each; a failed close is a warning, never a failed train.
- `setup/merge-task <branch>` says in one line that it closes nothing: run `hw done <lane> <task>`.
- `channel-send` to a working receiver, a brainer included, returns at once with QUEUED; a detached copy delivers at its idle and writes the outcome to a file. `--wait` blocks as before. ([REFERENCE](REFERENCE.md))
- The Cockpit queue draws two levels: what stopped on you first (blocked, a challenge, a secret asked), marked with a colored bar or mark and age; what was left for you after a hairline. Look C loses its cyan fill.
- A value asked or left for you is one block, `🔑 <what it is>` with its Give or Look, and its name, task and age under it.
- Reviews wait under the build they judge (`▾ <build> · N reviews`, each named by its SHA), linked by the run's receipt, never by the task name. The state file gains an optional `review_of` per row.
- Every queue button is bordered, one per row; Done left the queue and lives on the lane list's `reported` row, behind the same confirmation.
- «+N más» replaces «+N» under a cut queue; a click unfolds the hidden rows and the app remembers it.
- A brief's `base:` is the branch `hw` builds on when you type no `--base`; a `--base` that differs from the brief is still refused. ([REFERENCE](REFERENCE.md#brief-fields))
- `hw done` reuses a green pinned verification of the same clean tree (its own earlier close's, or the executor's `setup/test-hw` run), saying `verification reused`; a moved HEAD, a red run or a stale paths file still verifies.
- An executor can run the read-only production CLIs its ops-investigator names (only their read verbs), and its pane now carries `HW_BRAIN_ROOT`.
- The cockpit's Give a value box is a few rows tall, shows an `Esc to cancel · Enter to confirm` hint, and Escape or an empty name cancels it, storing nothing.
- Go unit tests write each stub executable once per process and hard-link it into every world, so macOS checks its first exec once, not per world; the Witness wait test runs on a clock it owns, not the real one.
- `hw status` and `hw reap` ask herdr, hc and git an identical read once per call, not once per section. The `bin/hw` shim no longer forks `uname`, `tr` or `find` to check `hw-core` is current.
- `ledger` run from a brainer pane takes that pane's lane when the cwd is outside any lane, so `--lane` is no longer needed there.
- `setup/heavy` sends a lone subject to the short lane only when its budget doubled fits the 120 s cap (budget ≤ 60 s); a 61-120 s subject takes a slot instead of being killed at 120 s under load.
- The executor sleep-poll guard starts every refusal with "NOTHING in this Bash call ran": the earlier steps of a compound command were dropped too and must be re-issued.
- Every printed hand recipe for one `go test -run` now says `setup/heavy --tag <t> -- sh -c 'cd core && go test -count=1 -timeout 400s -run <T> .'` (a slot, not the 120 s short lane).
- The lane that works on foreman is the one marked `"self": true` in `projects.json`, not a lane that must be named `setup`.
  ([REFERENCE](REFERENCE.md))
- `setup/heavy`: while the cold release gate (`verify-for-push --full` with `HW_TEST_NO_CACHE=1`) holds a slot, every other job, short lane included, waits and says so; `--status` shows it.
- `hw status` reads side by side what it read one by one: each task's `hc ls` and each stray worktree's `git status`. Output unchanged.
- The audits `hw status` waits on are faster: the label audit reads the lane table once, the agent-tools cache hits for staged agents, and the memory audit reads `engram.db` read-only.
- `hw status` matches each task's terminals from one `hc ls` plus one `hc get` per live terminal instead of one `hc ls --label` per task (285 reads).
- `hw status` counts a task's artifacts once per run and reads the outbox directories side by side.
- `setup/test-hw`: a red full run keeps its green jobs; the next run of that tree runs only the red ones, one hop. The cut accepts a cold verdict that replayed only from the same tree, under 24 h.
- `setup/commit-tree` refuses a message that carries an AI-attribution trailer at column 1 (the check `setup/merge-task` and the hooks run), naming the line and writing nothing, instead of the train refusing it after a green suite; an indented quotation still commits.
- The full gate runs the `setup/heavy` subject (1040, one 664 s job) as three subjects it schedules apart (1040, 1465, 1466). Every claim and mutant is kept; `HEAVY_PART` picks the group.
- The executor's touched `setup/test-hw` line no longer exits 75 with nothing run when the diff reaches the runner: it runs the listed reference subjects within the touched budget, one at a time, and prints one verdict (exit 0 or 1).
- A train push that adds a test no longer pays the whole suite: an edit to `test-budgets.json`, `projects.json` or `tests/_*_checks.py` runs only the subjects whose row moved or that `subject-deps.txt` says read it; the runner still runs everything.
- The verdict cache keys a subject by the names of `setup/tests` only when it enumerates that directory; every other directory keeps its names in the key. Adding `setup/tests/NNNN` no longer invalidates every cached verdict.
- `hw train push` whose base moved during the suite takes the new base in and verifies once more by itself, instead of asking for a re-run; a second move still stops it.
- A lane's `qa_target: true` is now `qa_note`, a string: the text after the QA target URL in the executor's prompt. Without it the prompt carries no QA target line. ([REFERENCE](REFERENCE.md#customizing-a-lane-projectsjson))
- A setup review's worktree is cut sparse (no contract goldens, no other lane's briefs). A runner widens it only once it runs something that reads them; a bare `go test` in `core/` runs `setup/sparse-widen` first.
- `go-test-core.sh --affected` names one case job for `c843` or `c848` when only a `contract-hw/golden*` case moved, and the fast gate runs just those cases. Other changes, the full and incremental gates and the release cut run the whole corpus.
- A Go test partition other than `rest` and `rest-N` runs `go test .` instead of `./...`, so it no longer links and runs six empty sub-package test binaries (about 1 s each). `tests/1014` P06 guards it.
- `hw status <lane>` and `hw briefs archive <lane>` read a lane's brief archive once, not once per brief: `hw status setup` p50 1023 → 484 ms on 867 briefs. Output unchanged.
- `bin/memguard`: memory pressure at warn now holds a dispatch only when load1 reaches the core count (`HW_MEMGUARD_WARN_LOAD`), so stale fseventsd swap no longer blocks a quiet machine. Critical pressure always holds.
- The executor sleep/poll guard opens every refusal with the fix (a `run_in_background` command notifies you when it exits: end the turn), and its Monitor route names `ToolSearch select:Monitor` and the required `description` parameter.
- The FAQ: each question is one short line and each answer one or two short sentences, with every source link kept.
- `--agent antigravity` reads its model roster from `agy models`, cached per agy version. The default is the cheapest `gemini-*` slug listed, and a slug agy dropped is refused at dispatch.
- `hw status` is about 2x faster with stray worktrees: `hc read` no longer drops the read memo (each stray `git status` ran twice), and `memory-audit` keeps its engram part while `engram.db` has not moved. Output unchanged.
- `hw train push --cold`: when main moves during the suite, the retake runs a cold incremental (cache off, no `--full`) instead of a second full suite; the cut still accepts its verdict.

</details>

### Deprecated
- A lane's `qa_target` is retired for `qa_note`: a `projects.json` that still carries it loads and the key is ignored, for one release.

### Fixed

<details>
<summary>45 fixes</summary>

- `hw help epic` cites a lane decision instead of a brief; `--affected` on `core/help/epic-1.txt` now selects the help partitions.
- Herdr app Cockpit: a row with an `ask.kind` it does not know is skipped; it used to make the whole state file dead.
- Docker reap tests: a stub `docker` is no longer cut by `dockerList`'s 5 s bound on a loaded machine, which read "the docker daemon does not answer" for containers the stub listed.
- Cockpit tests: the stub herdr's `pane list` is no longer cut on a loaded gate (`HW_COCKPIT_HERDR_TIMEOUT_S`, default 5, 0 is no bound), and the reload check waits on beats, not seconds.
- `hw status`: `HW_STATUS_CTX_TIMEOUT=0` is no bound on the pane read, as `HW_CTX_READ_TIMEOUT=0` already was; it used to be a deadline already past, so the context read "not measured".
- A product executor's bare `docker …` (it resolves to the `bin/docker` label shim) is no longer refused by the brain guard: `bin/docker` is in `setup/suite-data/brain-guard-programs.txt`, any subcommand, as `/usr/local/bin/docker` already was.
- A full run's timing subject no longer waits without end for other runs' jobs to drain: the drain counts toward `HW_TEST_YIELD_MAX`, then its turn comes.
- The executor guard's one-test hint no longer sends a Go test in a worktree through `setup/heavy --short` (a cold build passed its 120 s cap and was killed): it names `setup/heavy --tag <t> -- sh -c 'cd core && go test -count=1 -timeout 400s -run <T> .'`.
- `setup/commit-tree` refuses a new `setup/tests/N-*.sh` whose number main, a `task/*` or a `train*` branch already holds, naming the holder and `setup/next-test-number`; `setup/next-test-number` counts `train*` branches too.
- `1014-el-gate-corre-todo-lo-en-proceso.sh` is budgeted at its measured time, so `setup/heavy` gives it a slot instead of the 120 s short lane.
- The Herdr cockpit keeps offering a value an agent left after you look at it, until `hw done`.
- The cockpit shows the context of an executor running in an app terminal: its statusline is read with `hc read <terminal> --lines 40` (same 10 s cache and bounded wait as `herdr agent read`), instead of `ctx n/a`.
- The Cockpit's "buttons off" line now says whether the verb file could not be read or was read but rejected, and names reloading the app for the second.
- `hw done` of a build removes the `act on …-review-…` lines its reviews left in the lane ledger's Owed, and names them, so the ledger stops filling to its cap.
- The Cockpit queue no longer counts reports the brainer already received as "reports to read"; they stay in the lane list, and blocked, asks, challenges and values left for you still show.
- The suite's flaky ledger now lives with its other run state (`~/.cache/hw-test-<uid>/flaky-ledger.v1`), not in the tree, so a cold full gate no longer leaves its checkout dirty and `setup/release/cut` no longer refuses it.
- The release cut's export-suite step takes a heavy slot and runs in the brain's suite pool, so its timing subjects wait for the other suites instead of being judged beside them.
- An incremental verify whose plan holds only retired subjects and partitions the gate does not queue is green ("nothing to run") instead of refusing `names no job`; the planner no longer names retired subjects.
- `setup/verify-for-push` reads its run log as a file, so a long log and a closed reader no longer end it with `printf: write error: Broken pipe`.
- `hw done` and `hw reap --apply` close a run's browsers even while a stray process of that run is alive.
- `agent-tools-check --cached` no longer serves a probe after the settings or `.mcp.json` it read changed.
- 197 `writer | grep -q` assertions in the tests (760, 670 among them) read SIGPIPE as "not found" under load; they match a here-string now, and subject 1472 refuses the shape.
- `hw train push` runs its full suite through `setup/heavy`, so it queues for a slot and waits for a cold gate like every other suite.
- Cockpit looks D and G now show what C shows: the meta line, the subagents fold, the status word, and the warning a report's summary used to hide.
- The "no specialists" line in an executor's prompt no longer names specialists your lane may not have.
- A read-only prod CLI selects its database container by a label that survives a redeploy (the service uuid) instead of a numeric service id that a platform upgrade dropped; its precheck no longer refuses with "the target matched 0 containers".
- The gate's private candidate is no longer made under macOS's `/var/folders/*/T`, whose daily 03:35 cleaner deleted unread files mid-run and aborted a green gate; it is made in the suite's root.
- Editing a fixture or golden under `setup/tests/fixtures/` or `setup/tests/contract-hw/` no longer runs the whole suite: the plan runs the subjects and Go partitions that read it. `_common.sh` and `lib*` still run everything.
- A pane that reported while its background shell ran no longer reads busy for good: the child watch outlives the report and clears the stale claim once the shell is gone. A live shell still holds it.
- A guarded root now matches on a path boundary: a lane checkout named like another root plus a suffix is no longer refused as the shorter root's tree.
- `ledger done` works over the byte cap: a write that shrinks the file is never refused, and a refused `add` names the 3 oldest entries.
- `ledger`: one date tail, read from the end of the line, decides the "3 oldest" in a cap refusal and what expires or retires, so a date inside an entry's own text (`x (2026-01-01) — y`) no longer keys it.
- A review brief for a lane other than the setup lane now names the build brief's own `## Verification` commands instead of `setup/go-test-core.sh`, and its `gh-attach` line has the repo and PR number resolved first and passed literally.
- `review: [qa]` no longer refuses a lane whose `qa-tester` is linked from the brain's `<lane>/.claude/agents/` instead of living in the repo; a lane without a dev server is still refused.
- The website lane's worktrees now link the lane's `agents` and `skills`, as the other brain-specialist lanes do, so a reviewer can reach its `qa-tester`.
- stall-watch no longer alerts while an executor's own `setup/heavy` job is queued behind another's slot: a live `heavy.queue` ticket for the run re-arms the watch. A dead pid or another run's ticket still alerts.
- `hw next` names the mistake when its first argument is a lane (`hw next setup <task>`) or its task text is the bare name of a brief: it takes a PANE, and a re-task passes `--brief <path>`.
- `hw review --model/--effort` work on a re-check: the delta brief always declared `model: opus`, so the dispatch refused it as disagreeing with the flags and built nothing.
- The nested test runner fixture copies only git-tracked files of `setup/`, so a checkout's ignored caches no longer push `131` and `440` past their time limit.
- `hw status` listed a task under every lane that shares its checkout; it now shows under the one lane whose run recorded it as `HW_PROJECT`, or the first lane of the table when none did.
- `hw done` on a `kind: review` task no longer prints `NOT VERIFIED: … no command hw could run`; a build without commands still does.
- An antigravity executor's guard still denies when its hooks reach no verdict, which agy 1.5.25 lets through: `agy_hook.py pre` answers deny inside a budget below the hook's timeout.
- stall-watch no longer alerts on an executor waiting on its own live heavy run; a run that ends or stops printing for `HW_STALL_MIN` still alerts.
- A report held `uncertain` (channel-send exit 5) now settles itself at `hw outbox flush` (which `brain <lane>` runs on open): its envelope in the brainer's transcript means delivered; absent after its turn, redelivered once.
- The cockpit card and `hw status` say «delivery unconfirmed», not «report undelivered», until that report settles.

</details>

5 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.5.0...v1.6.0)).

## Measured

The same evals over the last 14 days of history, at `1.6.0-baseline` and at `1.6.0`:

| metric | before | after | change |
|---|---:|---:|---|
| `context-cost.rule_files_bytes` (B) | 40275 | 40279 | +4, worse |
| `context-cost.first_turn_median_brainer_product` (tokens) | 71891 | 72330 | +439, worse |
| `context-cost.first_turn_median_executor_setup` (tokens) | 52342 | 45616 | -6726, better |
| `context-cost.first_turn_median_executor_product` (tokens) | 46504 | 45432 | -1072, better |
| `context-cost.fixed_prefix_share` (pct) | 36.4343 | 36.3301 | -0.1042, better |
| `context-cost.mem_search_multi_term_without_any` (pct) | 3.8674 | 4.7194 | +0.852, worse |
| `context-cost.agent_calls_without_model` (pct) | 23.6111 | 24.9662 | +1.3551, worse |
| `context-cost.pretooluse_denials` (denials) | 4552 | 4959 | +407, worse |
| `dispatch-friction.refusals` (refusals) | 419 | 478 | +59, worse |
| `dispatch-friction.refusals_retried` (refusals) | 335 | 388 | +53, worse |
| `dispatch-friction.refusals_per_landed_dispatch` (ratio) | 2.408 | 2.4896 | +0.0816, worse |
| `dispatch-friction.refused_pct_dispatch` (pct) | 14.2292 | 12.8289 | -1.4003, better |
| `dispatch-friction.refused_pct_done` (pct) | 3.653 | 4.4693 | +0.8163, worse |
| `dispatch-friction.refused_pct_next` (pct) | 14.386 | 12.7168 | -1.6692, better |
| `dispatch-friction.refused_pct_ledger_add` (pct) | 22.2063 | 18.0244 | -4.1819, better |
| `dispatch-friction.refused_pct_channel_send` (pct) | 11.4833 | 9.0753 | -2.408, better |
| `dispatch-friction.brief_to_landed_median` (min) | 0.4129 | 0.4402 | +0.0273, worse |
| `hw-latency.status-full.p50` (ms) | 3293 | 177 | -3116, better |
| `hw-latency.status-full.p90` (ms) | 4425 | 201 | -4224, better |
| `hw-latency.worktrees.p50` (ms) | 13 | 7 | -6, better |
| `hw-latency.worktrees.p90` (ms) | 17 | 8 | -9, better |
| `hw-latency.reports.p50` (ms) | 5 | 3 | -2, better |
| `hw-latency.reports.p90` (ms) | 7 | 4 | -3, better |
| `hw-latency.outbox.p50` (ms) | 7 | 3 | -4, better |
| `hw-latency.outbox.p90` (ms) | 9 | 4 | -5, better |
| `hw-latency.sweep.p50` (ms) | 12 | 7 | -5, better |
| `hw-latency.sweep.p90` (ms) | 18 | 8 | -10, better |
| `hw-latency.reap.p50` (ms) | 169 | 42 | -127, better |
| `hw-latency.reap.p90` (ms) | 234 | 44 | -190, better |
| `hw-latency.ledger.p50` (ms) | 5 | 3 | -2, better |
| `hw-latency.ledger.p90` (ms) | 5 | 3 | -2, better |
| `pipeline-stages.dispatch_to_first_turn.p50` (h) | 0.0014 | 0.0013 | -0.0001, better |
| `pipeline-stages.dispatch_to_first_turn.p90` (h) | 0.0029 | 0.0026 | -0.0003, better |
| `pipeline-stages.build.p50` (h) | 0.7401 | 0.6443 | -0.0958, better |
| `pipeline-stages.build.p90` (h) | 3.0848 | 2.4117 | -0.6731, better |
| `pipeline-stages.report_to_review.p50` (h) | 0.0715 | 0.0861 | +0.0146, worse |
| `pipeline-stages.review.p50` (h) | 0.1226 | 0.1051 | -0.0175, better |
| `pipeline-stages.fix_rounds.p50` (h) | 0.0698 | 0.0256 | -0.0442, better |
| `pipeline-stages.report_to_train_add.p50` (h) | 0.2138 | 0.0722 | -0.1416, better |
| `pipeline-stages.report_to_train_add.p90` (h) | 2.8718 | 2.2528 | -0.619, better |
| `pipeline-stages.train_suite.p50` (h) | 0.8033 | 1.3081 | +0.5048, worse |
| `pipeline-stages.train_suite.p90` (h) | 4.8919 | 10.2667 | +5.3748, worse |
| `pipeline-stages.main_to_release.p50` (h) | 16.1465 | 19.519 | +3.3725, worse |
| `pipeline-stages.main_to_release.p90` (h) | 96.0548 | 90.8645 | -5.1903, better |
| `pipeline-stages.total_to_main.p50` (h) | 3.3136 | 4.4236 | +1.11, worse |
| `pipeline-stages.total_to_main.p90` (h) | 10.8914 | 14.6578 | +3.7664, worse |
| `pipeline-stages.total_to_release.p50` (h) | 23.2251 | 26.3251 | +3.1, worse |
| `pipeline-stages.total_to_release.p90` (h) | 99.9398 | 95.3884 | -4.5514, better |
| `release-pipeline.cut_attempts_failed` (pct) | 68.4211 | 68.3333 | -0.0878, better |
| `release-pipeline.full_gate_red_runs` (pct) | 67.5676 | 61.6667 | -5.9009, better |
| `release-pipeline.full_gate_wall_p50` (min) | 59.05 | 53.8833 | -5.1667, better |
| `release-pipeline.full_gate_red_wall_share` (pct) | 76.3519 | 70.2959 | -6.056, better |
| `release-pipeline.verdict_cache_stale_rows` (pct) | 3.3272 | 100 | +96.6728, worse |
| `release-pipeline.commit_tree_p50` (s) | 24 | 22 | -2, better |
| `release-pipeline.commit_tree_p90` (s) | 92 | 89 | -3, better |
| `release-pipeline.top10_jobs_share` (pct) | 18.2625 | 19.3131 | +1.0506, worse |
| `release-pipeline.jobs_over_budget` (jobs) | 120 | 58 | -62, better |
| `repo-debt.commits_per_merge` (commits) | 9.2327 | 8.1533 | -1.0794, better |
| `repo-debt.brief_commits_per_merge` (commits) | 3.7772 | 2.6733 | -1.1039, better |
| `repo-debt.review_run_median` (min) | 5.3167 | 5.2667 | -0.05, better |
| `repo-debt.review_runs_per_merge` (runs) | 0.7426 | 0.73 | -0.0126, better |
| `repo-debt.fix_dispatches_per_merge` (runs) | 0.375 | 0.4 | +0.025, worse |
| `repo-debt.wall_clock_median` (min) | 54.2333 | 55.5 | +1.2667, worse |
| `repo-debt.retros_owed` (retros) | 27 | 31 | +4, worse |
| `repo-debt.retro_oldest_owed` (h) | 25.0327 | 16.303 | -8.7297, better |
| `repo-debt.brain_uncommitted_entries` (files) | 6 | 283 | +277, worse |
| `repo-debt.brief_pins_off_main` (pct) | 23.2 | 17.552 | -5.648, better |
| `repo-debt.brief_pins_uncommitted` (pct) | 9.4 | 8.2371 | -1.1629, better |

19 metrics did not move.

## New limits

- A lane's `qa_target: true` is retired for `qa_note` (a string); a `projects.json` that still carries `qa_target` loads and ignores it for one release.

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#160--2026-12-08) · [Compare v1.5.0…v1.6.0](https://github.com/GenaroSalomone/foreman/compare/v1.5.0...v1.6.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
