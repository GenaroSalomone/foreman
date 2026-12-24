# foreman 2.3.0

foreman 2.3.0 is a small release: a lane can mix a Claude brainer with GPT executors, and a full suite says where its time really went.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **A Claude brainer with GPT executors.** A lane with `vendor: "pi"` sends its executors and reviews to Pi while its brainer stays on Claude.
- **Reopened brainers see their product runs.** After a brainer is reopened, its cockpit shows the runs in product worktrees at once.
- **Test times that were measured.** A full suite lists its 20 slowest jobs with the seconds each one took in that run.

## What changed

4 changes since 2.2.0.

### Changed
- Full suite runs list the 20 slowest jobs measured in that run, with their wall seconds and budgets. Per-tree job records retain those timings, including when a prior verdict is replayed.

### Fixed
- A lane with `vendor: "pi"` and `pi_profile: "personal"` keeps its executors and independent reviews on personal Pi even when its Claude brainer uses `account: "default"`. Lanes that leave `vendor` as Claude retain their previous defaults.
- Reopening a brainer also repoints its runs in product worktrees, so the new brainer's cockpit can see them before they next report.
- If a job passes its lone retry after a timeout, the full-suite timing record and slowest-jobs list use the retry's wall time, not the timed-out attempt's.

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#230--2026-12-24) · [Compare v2.2.0…v2.3.0](https://github.com/GenaroSalomone/foreman/compare/v2.2.0...v2.3.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
