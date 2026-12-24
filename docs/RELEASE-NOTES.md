# foreman 2.2.0

foreman 2.2.0 lands work sooner and removes more code than it adds: a change waits only for the tests it can break, and one red task no longer holds back the others.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Shorter checks before landing.** `hw train push` takes tasks one at a time, and each runs only the tests its own change reaches. A red sends back that task alone; the rest land. When the idle full suite later finds a red, it names the landing that brought it and the `git revert` that undoes it.
- **Two agents, one lock, one holder.** Two processes that ask for the same train, suite, delivery or port lock at once no longer both get it. Changes made at the same moment to a vault item, the database list or Claude's workspace trust are all kept.
- **Orders survive a cold restart.** After Herdr restarts from cold, a Claude brainer comes back with its ledger, its hooks and the right account.
- **Cheaper reviews.** Opus reviews run at medium effort unless you pass `--effort`.
- **Less to carry.** The "owned lifecycle" cycle, which no published build could turn on, is gone.

## What changed

27 changes since 2.1.0.

### Changed
- `hw train push` takes the tasks one at a time: each runs the tests its own diff reaches, on the base plus that task alone. A red sends back only its own task; the others land.
- A test that is red on the base without the task no longer stops anybody: it is named and the task lands.
- A task that stops merging once another landed goes back with the conflicting files, instead of blocking every later `hw train add`.
- `hw train push --cold` checks the whole train at once and holds it on any red.
- Foreman's own changes run fewer tests before they land. Over 64 landings the median is 3,615 job-seconds (was 5,103), and 4 run everything (was 13).
- When the idle full suite goes red, its ledger line names the landing that brought each red and the `git revert` that undoes it.
- `hw review` defaults to medium effort for Opus on every review tier, including judgment-day. Explicit `--effort` still wins. Personal Pi review routing is unchanged.

### Removed
- The "owned lifecycle" cycle: no published build could turn it on.

### Fixed

<details>
<summary>19 fixes</summary>

- Pruning the work book no longer prevents a late report from reopening a retained attempt's evaluation, or a later review round from releasing the original build's reserved successor.
- The work book (`obligations.json`): concurrent writers wait 5 s for its lock instead of 200 ms and a failure names the holder; steps resolved over 14 days ago move to `obligations.archive.jsonl`, and a late report for one reopens its evaluation.
- Idle cold checks rerun failed guard jobs and report when a failure cannot be rerun instead of calling it a flake.
- A lane-row edit also selects recorded readers that inspect the lane table, even if they name no lane.
- The train ejects a conflicting task only once and tells its executor which files conflict, even when another task's auto-land triggers the ejection.
- Editing a lane row or adding a lane selects every recorded reader of the lane table for the short checks.
- Re-adding a resolved task to the train no longer reports its older merge as ejected or notifies its executor again.
- `hw train add`: when it ejects another task and that executor cannot be reached, the brainer is told and the ledger owes it.
- Re-adding a task whose new head is refused reports the merge it had on the train as ejected; before, it left the train in silence.
- The short run before a landing now catches three tests that had gone red only in the full suite: all 84 past red jobs replayed (was 81).
- A dry run that reuses an executor on its first task no longer prints a false "line 0: … task: No such file or directory" error.
- A failed `hw revive` no longer says it rechecked the agent; it never did.
- After a cold Herdr restart, the zsh restore snippet reloads Claude brainers' ledger and hooks from their launch settings and selects the conversation's account. Executor resumes and explicit Claude launch flags are unchanged.
- Suite status, dry runs and nested commands no longer mistake a live holder for an orphan when `ps` returns no start time.
- A database reap no longer blocks dispatches from recording new databases while PostgreSQL checks, archives or drops an old one.
- Prevent concurrent train, suite, delivery, and port claims from taking over the same lock.
- Preserve concurrent changes to vault fields, the database reap ledger, and Claude workspace trust.
- Large lane `decisions.md` edits reuse the green suite verdict when the header is unchanged. Header changes still require verification.
- Launching a task by hand ends the wait its brainer had set on that step. Before, a parked step refused every launch whose base held its commit until the alarm.

</details>

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#220--2026-12-24) · [Compare v2.1.0…v2.2.0](https://github.com/GenaroSalomone/foreman/compare/v2.1.0...v2.2.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
