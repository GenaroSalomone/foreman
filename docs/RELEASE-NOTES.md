# foreman 2.4.0

foreman 2.4.0 is about reports and answers you can trust: a finished task closes once, its report arrives once, and "could not read" is never taken for "it is gone".

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **A report arrives once.** A run that dies while it reports, or that you reopen with `hw revive`, no longer loses its report, sends it twice or reads as finished when it was blocked.
- **"Could not read" is not "gone".** Queries to herdr, git and engram have a time limit. When one fails, `hw done` and `hw reap` refuse and say so, instead of closing or deleting on a guess.
- **A stuck run tells you.** A heavy run with no output and almost no CPU for 10 minutes is reported to its terminal and to its brainer. Nothing is killed.
- **One reading of a task's state.** `hw status`, `hw done` and the train read the state of a task from one place, so they no longer disagree.
- **Orders that cannot be read are announced.** A brainer whose ledger cannot be read at start or after a compaction is told so, and how to read it.

## What changed

31 changes since 2.3.0.

### Added
- A heavy job with no output and almost no CPU for 10 minutes, one that only polls included, is reported once; `--status` shows `STILL since`.

### Changed
- A finished task's report that arrived sends no second "landed" notice; the notice comes only when the report did not arrive.

### Fixed

<details>
<summary>29 fixes</summary>

- A pi executor closes after the "[delivery-settler] … landed" notice of an earlier report: the notice no longer counts as a turn.
- A message that quotes `[delivery-settler]` counts as input, on Claude and on pi. Only the notice by itself does not.
- `done-invoker` that dies while it reports leaves an outbox entry `hw outbox flush` can finish: the report is no longer sent twice, and a blocked one no longer reads as finished.
- `done-invoker` exits 1 instead of saying a report is held in the outbox when it could not be written there.
- A done report that follows an unconfirmed blocked one no longer reads as blocked.
- The second report of a run reopened by `hw revive` is delivered: it was taken for the first one and lost, or refused as already delivered. A first report that never landed still reaches the brainer.
- `hw status` and the `already notified` refusal of `done-invoker` no longer say a ruling resumed a task that `hw revive` reopened.
- `hw ruling` and `hw outbox flush` recover a task whose ruling died midway: it waits for a ruling again if nothing was sent, and is open if the ruling may have arrived. It used to block every later report.
- `hw ruling` refuses an executor whose report is queued, and says how to deliver that report. It used to accept a ruling that no turn end handed over.
- `hw status` shows a task as `unknown`, with the reason, when `herdr` or `hc` fails or hangs. It used to call live executors gone.
- `hw done` refuses to close, and records nothing, when it cannot read whether the task's pane is open. With no herdr server it closes the task as already gone.
- `hw done` says when git could not count a branch's commits or psql could not be asked. It used to answer "nothing to merge" and "no database".
- `hw` no longer builds a second space, advises closing a live task or says nothing is running when `herdr` or `hc` did not answer.
- `hw review` no longer starts a second reviewer when `herdr` cannot say whether the first one is alive.
- `done-invoker` no longer calls a saved engram observation missing when engram is slow or fails.
- `hw status`, `hw done`, `hw review` and the dispatch no longer wait forever on a hung `herdr`, `hc`, `git` or `psql`: each call they make to read or close a task has a time limit.
- Subject 480's budget books its measured time.
- A message typed to a Pi executor before it had a session is reported as seen there, not as unconfirmable.
- A turn that waits on a background child that does nothing (no CPU, no other sign of life) raises the stall alert, naming the process, though the pane reads as working.
- A brainer on Claude or pi is told when its ledger cannot be read, instead of going on without its orders in force.
- `hw train` tells a reopened executor that its task was ejected, and `hw next` finds that executor. Both looked for the pane it was first launched in and said there was no live executor.
- An ejection whose executor cannot be told reaches the brainer when it happens, not after the train's push ends.
- `hw status` no longer calls a re-dispatched task done because an older run of it reported: only the newest run answers.
- `hw status` shows a task that reported blocked and lost its pane as blocked, and one whose report is still in the outbox as unconfirmed.
- `hw status` names the pane `hw revive` opened, not the one it replaced.
- `hw outbox flush` sends a report that waits beside an unconfirmed `ask-invoker` question. It used to drop that report unsent, as if a later one had replaced it.
- `hw status` no longer calls a finished task blocked because it had reported blocked before `hw revive`.
- `bin/ledger show` on a file that is not UTF-8 names the file and why, instead of a traceback.
- An Antigravity brainer is told when its ledger cannot be read, as a Claude or pi one is.

</details>

1 internal change not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v2.3.0...v2.4.0)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#240--2026-12-25) · [Compare v2.3.0…v2.4.0](https://github.com/GenaroSalomone/foreman/compare/v2.3.0...v2.4.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
