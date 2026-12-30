# foreman 2.8.1

foreman 2.8.1 finishes what 2.8 set out to do: a retried notice goes only to the request you picked, two-judge reviews on Pi can close, and the setup tools, `setup/heavy` aside, start without Bash.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Retry notice answers one request.** The cockpit sends the answer only for the request you selected, and refuses one that was replaced meanwhile.
- **Two-judge reviews close on Pi.** A completed pair of judges launched inside `codemode` now counts, with the same scope and round checks.
- **`hw status` fits on a screen.** It counts undecided findings once per lane and names the file that holds them, instead of printing each one.
- **A stopped push stays stopped.** `hw train status` no longer restarts a push you ended with Ctrl-C or SIGTERM. A push that dies without a verdict is still retried once.
- **Setup tools without Bash launchers.** Only `setup/heavy` keeps its small one. The builder, the test budget, the caches and the launchers now run on Go and one small Python entry. Start them directly, without a `bash` prefix.

## What changed

12 changes since 2.8.0.

### Changed
- The native test runner now applies the fast gate's load-aware timing verdict and owns cache trimming and test scratch cleanup. Full runs still do not apply the fast timing budget.
- Low-disk cleanup keeps open and recent entries, skips symlinked roots, and leaves entries alone when it cannot obtain an open-file snapshot.
- The runner caps mutant binaries oldest-first at startup and keeps the warm Go cache after a full run.
- `setup/build-core` now bootstraps a Go builder from source. The command, release targets, and output paths stay the same. Builds sharing an output directory are serialized, and a failed or interrupted compiler never writes into the executable that callers already use.
- Run Foreman's setup launchers directly, without a `bash` prefix. Their existing paths now share a Python entry that builds from the launcher's checkout, not the caller's working directory.
- The release launcher now checks out and builds the candidate in Go. It still refuses candidates without the v1 handoff, and removes its private tree if the checkout is interrupted.

### Fixed
- `setup/commit-tree` and `setup/merge-task` preserve all repeated `-m` arguments as separate paragraphs, in order, instead of silently keeping only the last one.
- Pi review close recognizes completed Judgment Day pairs launched inside codemode without bypassing the existing scope and round checks.
- `hw status` counts undecided findings once per lane and names the file that holds them.
- A single `Findings: none` entry followed by punctuation or a dash and prose no longer files a finding. Lists separated by `|` are unchanged.
- Cockpit **Retry notice** only sends the answer for the selected request. It refuses replaced requests and older installations that cannot identify the request.
- `hw train status` no longer restarts pushes stopped with Ctrl-C or SIGTERM. They record `stopped` after shutting down their suites, without passing, failing, or ejecting tasks. A push that dies without a verdict is still retried once.

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#281--2026-12-30) · [Compare v2.8.0…v2.8.1](https://github.com/GenaroSalomone/foreman/compare/v2.8.0...v2.8.1) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
