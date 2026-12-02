# foreman 1.5.0-rc.3

foreman 1.5.0-rc.3 removes the bottlenecks that kept the full gate slow and red: a cold gate now finishes in about 45 minutes with no load-flaky reds.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **A full gate always progresses.** Beside executors' fast gates it takes a worker back after a bounded wait, and it trims stale caches before it starts on a low disk.
- **No more load-flaky reds.** The in-process T4 world no longer depends on wall-clock bounds, and the `rest` Go partition is split in three under the 300 s cap.
- **Deferred tests say how to run them.** The gate lists each subject it did not run with its budget and a ready `setup/heavy` command, and `--base` prints each side's time.
- **Secrets handed to a run never show in `ps`.** `hw secret give` stores the value through a pinned helper that reads it on stdin, never in an argument.
- **A playbook for epics.** `hw help epic` explains phased work across several executors.

## What changed

25 changes since 1.5.0-rc.2.

### Added
- `hw help epic`: the playbook for work that needs more than one executor (phases, parallel paths, review, merge), one line in the brainer rules pointing to it.
- The org chief: one brainer over all the lanes of an organisation, for cross-lane status, transcripts and orders. It reads and routes, never dispatches. ([HOW-TO](HOW-TO.md#add-an-org-chief))
- `hw secret give <project>/<task> <name>` lets a person type a value for one task; its `hw secret run` receives it before Bitwarden, and `hw done` deletes it or says FAILED. The value never appears in any argv.

### Changed
- Setup executors dispatch on the default account (`lanes.setup.account` is `default`); the lane goldens that expected `personal` for setup follow.
- The in-process suite's longest job is cut into three parts, so a cold gate ends sooner.
- The full test gate no longer queues the mutation partitions: the release cut runs them once, so a full gate is about 630 s shorter.
- `release/cut` states the mutation step's estimate and the heavy slot holders before it runs, and refuses up front when the estimate exceeds the cap left.

### Fixed

<details>
<summary>18 fixes</summary>

- `hw review` counts a brief re-dispatched from a newer run once, and keeps a round whose reviewer lives in a herdr pane.
- `bin/ledger` prints `retired N` only after the write landed and hides facts older than 7 days from `show` and the hook; `hw done` reports what its ledger write retires.
- The delta review brief says how to build the OLD side when its base is a tree.
- A full gate no longer waits forever behind executors' fast gates: after 900 s of yielding (`HW_TEST_YIELD_MAX`) it takes a worker back and keeps progressing.
- A gate that starts on a nearly full disk (under 30 GB free) first trims stale Go build cache, old per-run temp directories and temp-root entries, and prints what it freed.
- `hw review` dispatches again when the reviewer of a head ended without a report, in the same round, instead of refusing "already owns".
- A `simplest:` line with a backticked `<x>` is no longer refused as an unfilled placeholder.
- `hw review --at <full sha>` reviews that commit instead of looking for `origin/<sha>`.
- `requires: [a, b]` in a brief reads as two requirements.
- `ledger` finds its lane from the project directory when the shell has wandered out of it, and retires handed-over facts older than 7 days on write instead of refusing at the byte cap.
- The touched gate's deferred, SKIPPED and NOT RUN lines name each subject's budget and the `setup/heavy` command that runs it; the whole list goes to `$HW_ARTIFACTS/deferred.txt`.
- `test-hw --base` and `go-test-core.sh --base` print each side's seconds; the docs send a subject over ~60 s a side to `setup/heavy --`, not `--short`.
- The sleep-poll guard quotes the backgrounding `&` segment, not the heredoc body, when a heredoc precedes it.
- The in-process T4 contract (partition `t4-2`) no longer goes red on a loaded machine: its stubs are waited for, not timed at 3 s or 5 s.
- `hw reap` no longer reaps a worktree whose live preview lease sits under a gitignored `.hw`; a failed listing of its runs is undetermined, not "no lease".
- The `hw done` review refusal no longer calls the approved commit an ancestor of the head, which a rebase makes false.
- `release/cut` reuses a full verdict that sits on the second parent of a merge, so a merge made by `merge-task` no longer forces a second cold gate.
- `HW_TEST_NO_CACHE=0` leaves the verdict cache on in the test runner, as it already did in `verify-for-push`.

</details>

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#150-rc3--2026-12-02) · [Compare v1.5.0-rc.2…v1.5.0-rc.3](https://github.com/GenaroSalomone/foreman/compare/v1.5.0-rc.2...v1.5.0-rc.3) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
