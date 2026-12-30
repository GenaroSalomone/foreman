# foreman 2.8.0

foreman 2.8.0 removes the largest source of the macOS kernel memory leak we had measured, and clears notices for things that were already settled.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **`hw` is a native executable.** It was a script, and on macOS that made everything started below it leak kernel memory. One whole run of our test suite now leaks about 89% fewer 1 KB kernel blocks per hour than one from the day before. The leak is reduced, not eliminated.
- **Settled notices go away.** An answered question, a delivered ruling, a saved secret and an already merged review stop showing as pending, and only when there is proof.
- **Missing guards are caught before launch.** `hw` refuses a Pi dispatch whose lane has no row in `guards.json`, and names the fields to add.
- **Reviews on Pi close when the skills were read.** Reads made inside `codemode` now count.
- **A partial test run says it is partial.** The focused Go run lists what it left out instead of reporting full coverage.
- **The release check proves delivery.** The cut fails if a message is claimed as delivered and the receiver has no record of it.

## What changed

14 changes since 2.7.0.

### Changed
- The suite checks duplicate test numbers and mutation coverage in Go. In developer checkouts, `foreman-dev measure-tests <subject>.sh` and `foreman-dev next-test-number [N]` replace the standalone Bash helpers.
- The standalone sparse-checkout helper is now `foreman-dev sparse-widen`; test runners still widen review checkouts on demand without resetting staged edits.
- The release cut checks delivery using the candidate's own `hw-core` in an isolated Go test harness. A delivery claim without a matching receiver record fails the cut.
- Maintainers verify the Homebrew keg with `foreman-dev homebrew verify`. The check refuses an existing foreman keg and only removes the verification tap it created.

### Fixed
- Legacy approved reviews close on local ancestry or, for `origin/` bases, an exact-head merged pull request. GitHub SSH aliases are supported. Without proof, the cockpit row explains what is missing.
- A held reply or ruling clears the outstanding ask or challenge only when the receiver acknowledges it, even if the receipt arrives after `channel-send` exits 5. A turn-counter change alone no longer clears it.
- A successful `hw secret put` clears the matching, already-open Give request in its lane. The cockpit reads the request index without checking the vault.
- Pi review closes now recognize successful skill reads recorded inside `codemode`, using the same exact-path checks as direct reads.
- The affected Go test runner widens sparse review checkouts before running focused tests. A focused pass now exits 75 and lists the partitions left to the train instead of reporting full coverage.
- Reduce nested script launches on macOS: run setup’s tool guard, the cockpit’s periodic train check, and the outbox closer through their interpreters. The checks and recovery behavior are unchanged. Contract fixtures and mutation runs also avoid the measured nested launches.
- The hw command now starts as a native executable, removing the script entry that made its descendants leak kernel memory on macOS.
- `hw` refuses a fresh Pi dispatch if its lane has no row in `guards.json`. `--dry-run` gives the same error and names the fields to add. Claude Code dispatches do not require a lane-specific row.
- The lost-work measure no longer counts uncommitted work whose worktree is still on disk, and it is now a share of the runs, so two windows of different length compare.
- A release cut started without a terminal for its end-to-end gate stops at the start instead of at that gate.

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#280--2026-12-30) · [Compare v2.7.0…v2.8.0](https://github.com/GenaroSalomone/foreman/compare/v2.7.0...v2.8.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
