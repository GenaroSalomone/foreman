# foreman 1.5.0

foreman 1.5.0 is an efficiency release: less waiting on gates, fewer tokens per executor, and a main branch that stays green.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Main stays green.** `setup/merge-task` gates the merge tree before it moves main, and a red tree leaves main untouched.
- **Gates wait less.** Commits run only the tests they touch, docs-only merges skip the full gate, re-reviews measure only what a fix changed, and a full gate takes a worker back after a bounded wait beside executors' fast gates.
- **Executors start lighter.** A claude executor skips tool schemas it never calls: up to about 17k tokens off each first turn.
- **Deferred tests say how to run them.** The gate lists each subject it did not run with its budget and a ready command.
- **Secrets handed to a run never show in `ps`.** `hw secret give` passes the value on stdin to a pinned helper.
- **A real docs site.** Getting started, how-tos, concepts and a generated reference, with search.

## What changed

53 changes since 1.4.0 (1.5.0-rc.1, rc.2 and rc.3 folded in).

### Added
- `hw help epic`: the playbook for work that needs more than one executor (phases, parallel paths, review, merge), one line in the brainer rules pointing to it.
- The org chief: one brainer over all the lanes of an organisation, for cross-lane status, transcripts and orders. It reads and routes, never dispatches. ([HOW-TO](HOW-TO.md#add-an-org-chief))
- `hw secret give <project>/<task> <name>` lets a person type a value for one task; its `hw secret run` receives it before Bitwarden, and `hw done` deletes it or says FAILED. The value never appears in any argv.

### Changed

<details>
<summary>16 changes</summary>

- `setup/commit-tree` runs a commit's touched subjects four at a time, not one after another, and asks a red one once more alone before it refuses.
- A notes-only commit (`decisions.md`, `ledger.md`, `briefs/*.md`) runs only the subjects in `setup/suite-data/notes-commit-rows.txt`, which read a live notes file, and says how many it left to the batch gate.
- A claude executor no longer loads the schemas of four tools no executor has called (`AskUserQuestion`, `SendFeedback`, `ReportFindings`, `ShareOnboardingGuide`), on every lane, on a fresh launch and on `hw revive`: about 4.7k tokens off each first turn.
- A lane with no `artifacts` now loses the claude.ai Artifact tools (about 12.5k tokens); `"artifacts": "default"` or `"personal"` in `projects.json` opts back in. Brainers are not touched.
- A setup executor no longer loads the brainer rules: `hw` passes `--settings` with `claudeMdExcludes` for its worktree's root `CLAUDE.md`, fresh and on revive.
- `setup/verify-for-push --full` with the verdict cache on now prints one stderr line: the release cut will refuse that verdict, run it with `HW_TEST_NO_CACHE=1`. The release standard names the batch gate (plain `verify-for-push`) and the pre-cut gate (`HW_TEST_NO_CACHE=1 … --full`).
- `setup/merge-task` refuses to move main to a merge tree without a green verdict: it uses the cached one or runs `setup/verify-for-push` first, and a red tree leaves main untouched.
- The `free` pi roster runs its build tier on NVIDIA's free `nemotron-3-ultra-550b`, with OpenRouter's `:free` model as the backup on a model error.
- `bin/ledger` warns past 4096 bytes (and still writes, naming `bin/ledger done <n>`) and refuses only past 8192; `golden-bless` lists every unmatched line (first 40, then "+N more") with the anchored pattern that would match it.
- A release cut that ends on a red public CI names the failing job and the first `not ok` line of its log, and `--publish --dry-run` lists that step.
- A re-review after a rebase measures only what the fix changed (the base merged into the last reviewed head is the starting point), and an approval carries across a rebase that changed no line of the build.
- The website's docs are a real docs site: getting started, one how-to per task, concepts with a glossary, a reference generated from `hw help`, with search, dark mode and no links out to GitHub.
- Setup executors dispatch on the default account (`lanes.setup.account` is `default`); the lane goldens that expected `personal` for setup follow.
- The in-process suite's longest job is cut into three parts, so a cold gate ends sooner.
- The full test gate no longer queues the mutation partitions: the release cut runs them once, so a full gate is about 630 s shorter.
- `release/cut` states the mutation step's estimate and the heavy slot holders before it runs, and refuses up front when the estimate exceeds the cap left.

</details>

### Fixed

<details>
<summary>34 fixes</summary>

- `setup/test-hw`: a green whole full gate now starts `subject-deps-refresh` for its stale rows, as a fast gate did; before, 0 of 603 jobs replayed from the verdict cache.
- `setup/test-hw`: an executor's touched form over the Go budget runs its bash subjects and prints the Go left as `NOT RUN (batch gate)`; it exits 75 only then, with bash green. Before, it exited 75 with nothing run.
- `setup/release/cut`: a full verdict still covers main after the refresh a full gate starts commits `setup/suite-data/subject-deps.txt`; with a code path beside it, the cut refuses as before.
- `setup/hooks/pre-push`: a push whose tip is a subject-deps.txt refresh commit on top of a verified merge commit is covered by the merge's full verdict; before, the walk bailed on the merge and a full run was owed again.
- `done-invoker` lists every gate that refuses in one message, so a closing is fixed in one pass instead of one refusal per call.
- A `--publish` cut no longer goes red right after the push with an untracked `.wrangler/` in the checkout, so it reaches its CI wait.
- A change to the release cut script alone no longer reruns the whole suite at merge: only the subjects that read it run.
- The gate after a merge now replays the jobs whose inputs did not change; the re-measure of stale subject rows waits for main to reach the merged commit instead of giving up.
- `hw secret run` and `put` now make the one auto-unlock try that `check` and `ensure` make, so a locked vault the Keychain can open no longer blocks them; a failed try gives `ensure`'s reason.
- The foreman herdr-app layout has no vertical terminal padding, so the empty band under a terminal's last row is only the app's sub-row remainder (39px → about 20px).
- A failed `hw review` dispatch after a build reports reaches the brainer, or the lane ledger as an owed item, instead of staying in a pane nobody reads.
- `hw next` accepts a run that `hw revive` reopened and that has no done file, which `hw revive` had promised it could re-task.
- `setup/merge-task` lands a merge when only lane documentation moved `main` while it was verified, instead of verifying the whole tree again.
- The release cut prints a red public CI's reason once, and says "first failed log line" when the log has no `not ok`.
- A diff that only adds a test's budget row no longer sends the fast gate to the whole suite.
- The docs-site prep refuses a `--flag` that is only the start of another, and never deletes a work directory it did not make.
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

1 internal change not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.4.0...v1.5.0)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#150--2026-12-02) · [Compare v1.4.0…v1.5.0](https://github.com/GenaroSalomone/foreman/compare/v1.4.0...v1.5.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
