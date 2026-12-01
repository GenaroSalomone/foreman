# foreman 1.5.0-rc.1

foreman 1.5.0 is an efficiency release: less waiting on gates, fewer tokens per executor, and a main branch that stays green.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Main stays green.** `setup/merge-task` gates the merge tree before it moves main, and a red tree leaves main untouched.
- **Gates wait less.** Commits run their touched tests four at a time, notes-only commits run only the tests that read notes, and the verdict cache replays unchanged jobs after a full gate.
- **Executors start lighter.** A claude executor skips tool schemas it never calls and, where a lane does not use them, the Artifact tools: up to about 17k tokens off each first turn.
- **Closings take one pass.** `done-invoker` lists every refusing gate in a single message.
- **pi's free roster is sturdier.** The build tier runs on NVIDIA's free model, with OpenRouter as the backup.

## What changed

20 changes since 1.4.0.

### Changed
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

### Fixed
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

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#150-rc1--2026-11-30) · [Compare v1.4.0…v1.5.0-rc.1](https://github.com/GenaroSalomone/foreman/compare/v1.4.0...v1.5.0-rc.1) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
