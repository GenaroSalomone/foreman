# foreman 1.6.0-rc.3

foreman 1.6.0-rc.3 is the efficiency release candidate: hw answers faster, the gates spend less, and a red is a defect, not noise.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **`hw status` in 1.4 s, not 7.4 s.** Label reads, file walks, the engram count and the tools check were cut, with byte-identical output.
- **One suite per release.** The cold release gate runs alone, its verdict is reused by tree, and a red re-run repeats only the reds.
- **Measured, not guessed.** `HW_TRACE` records every verb's wall and CPU time; the hw-latency and pipeline-stages evals set the 1.6.0 baseline.
- **Fewer false reds.** Tests no longer fail their writer through an early-quitting reader, and two timing subjects stopped copying the whole tree.
- **Less code to carry.** Duplicate test harnesses, mutant drivers and cut fixtures were merged, and 18 dead bash functions removed, with no behaviour change.

## What changed

44 changes since 1.6.0-rc.2.

### Added
- `setup/go-test-core.sh +<a>,<b>` (what the fast gate and `--affected --run` queue) runs `go vet ./...` over `core/` first: a finding is red before any partition starts.
- `bin/memguard` reads the machine's memory (swap 80%+ with pressure) and names its biggest holders. While full, `setup/heavy` hands out no slot and a fresh `hw` launch is refused; `--ignore-load` overrides.
- At most two hw-run browsers at once: every `agent-browser open` of a run, typed or from a script, waits in `bin/agent-browser` for a slot and a clear machine; past 4 GB a run's browsers are closed, BLOCKED.
- `hw train push <lane> --cold` runs the train's suite as the cold full gate the release cut accepts; the cut finds its verdict on main's new tip, so a release pays one suite. Without the flag nothing changes.
- `HW_TRACE=<path>` makes `hw-core` append one line per verb run — `timestamp`, `verb`, `wall_ms`, `cpu_ms`, `exit` (tab-separated) — when the verb returns; unset, nothing is written and nothing is timed.
- `setup/go-test-core.sh` keeps a `go test` JSON stream per partition (latest run, `~/.cache/hw/go-test-json/<partition>.json`, or `HW_GO_TEST_JSONDIR`), and `setup/measure/go-test-cases.sh [-n N]` ranks the slowest Go cases across partitions from those streams.

### Changed

<details>
<summary>29 changes</summary>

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

</details>

### Fixed
- The Cockpit queue no longer counts reports the brainer already received as "reports to read"; they stay in the lane list, and blocked, asks, challenges and values left for you still show.
- The suite's flaky ledger now lives with its other run state (`~/.cache/hw-test-<uid>/flaky-ledger.v1`), not in the tree, so a cold full gate no longer leaves its checkout dirty and `setup/release/cut` no longer refuses it.
- The release cut's export-suite step takes a heavy slot and runs in the brain's suite pool, so its timing subjects wait for the other suites instead of being judged beside them.
- An incremental verify whose plan holds only retired subjects and partitions the gate does not queue is green ("nothing to run") instead of refusing `names no job`; the planner no longer names retired subjects.
- `setup/verify-for-push` reads its run log as a file, so a long log and a closed reader no longer end it with `printf: write error: Broken pipe`.
- `hw done` and `hw reap --apply` close a run's browsers even while a stray process of that run is alive.
- `agent-tools-check --cached` no longer serves a probe after the settings or `.mcp.json` it read changed.
- 197 `writer | grep -q` assertions in the tests (760, 670 among them) read SIGPIPE as "not found" under load; they match a here-string now, and subject 1472 refuses the shape.
- `hw train push` runs its full suite through `setup/heavy`, so it queues for a slot and waits for a cold gate like every other suite.

2 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.6.0-rc.2...v1.6.0-rc.3)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#160-rc3--2026-12-05) · [Compare v1.6.0-rc.2…v1.6.0-rc.3](https://github.com/GenaroSalomone/foreman/compare/v1.6.0-rc.2...v1.6.0-rc.3) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
