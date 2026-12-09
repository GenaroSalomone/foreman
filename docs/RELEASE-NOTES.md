# foreman 1.7.0-rc.1

foreman 1.7.0-rc.1 shortens the road from a reviewed build to main: the train checks what it carries, panes close on the review's verdict, and the cut measures itself.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **The train only carries approved work.** `hw train add` refuses a build whose review did not approve its head, names the `hw review` that fixes it, and every train verb leaves an event line.
- **Panes end with the verdict.** A reviewer closes after its report; `approve` closes the reviewed builder, `changes-needed` keeps it 60 minutes for the fix round; the automatic review waits for the load cap instead of staying undispatched.
- **The cut saves its evals.** `setup/release/cut` runs the evals, compares them with the previous stable and refuses a stable whose v2 target is over 10% worse.
- **Fewer refusals that cost a turn.** `hw next` refuses a brief the pane already runs at once and restarts the dev server when the head changes; `ask-invoker` says how much to cut; the brain guard accepts globs of the executor's own files and `agent-browser`.
- **Lanes adapt to hw.** A lane names the brain programs its executors run in its own `guard-programs.txt`; the shipped list names no lane.
- **One compile, not one per partition.** `go-test-core.sh +a,b` builds core's test binary once; `--ignore-load` no longer lifts a full memguard.

## What changed

25 changes since 1.6.0.

### Added
- `setup/heavy --wait-idle [--tag T]` blocks until no slot holds a job tagged T (no tag: any job), then exits 0; the sleep-poll refusal of a heavy poll points at it.
- A lane lists the brain programs its executors run in `<brain>/<lane>/guard-programs.txt`, same rows as the shipped list, read by the brain guard for that lane only. A row may name only a program under `<lane>/` or `tools/`.

### Changed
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

### Fixed

<details>
<summary>13 fixes</summary>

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

</details>

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#170-rc1--2026-12-09) · [Compare v1.6.0…v1.7.0-rc.1](https://github.com/GenaroSalomone/foreman/compare/v1.6.0...v1.7.0-rc.1) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
