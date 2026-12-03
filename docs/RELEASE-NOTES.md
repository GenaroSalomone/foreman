# foreman 1.6.0-rc.2

foreman 1.6.0-rc.2 makes the cockpit's secure channel usable both ways and stops merged work from leaving agents open.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Give a value from the cockpit.** Give hands a working or reported task a value it never asked for; a value an agent left stays offered after Look, until `hw done`.
- **Trains close what they merged.** `hw train push` closes the merged tasks and their open reviews once main has moved; a failed close is a warning, never a failed train.
- **Context in app terminals.** The cockpit reads an executor's context from its app terminal instead of showing `ctx n/a`.
- **The ledger stops filling up.** `hw done` of a build drops the `act on …-review-…` lines its reviews left in the lane ledger.
- **Clearer "buttons off".** The cockpit says whether its verb file could not be read or was rejected, and when to reload the app.

## What changed

7 changes since 1.6.0-rc.1.

### Added
- The Herdr cockpit's **Give a value** gives a working or reported task a value it never asked for, named in the dialog's terminal.

### Changed
- `hw train push <lane>` closes, once main has moved, the tasks the train merged and their open reviews with `hw done`, one line each; a failed close is a warning, never a failed train.
- `setup/merge-task <branch>` says in one line that it closes nothing: run `hw done <lane> <task>`.

### Fixed
- The Herdr cockpit keeps offering a value an agent left after you look at it, until `hw done`.
- The cockpit shows the context of an executor running in an app terminal: its statusline is read with `hc read <terminal> --lines 40` (same 10 s cache and bounded wait as `herdr agent read`), instead of `ctx n/a`.
- The Cockpit's "buttons off" line now says whether the verb file could not be read or was read but rejected, and names reloading the app for the second.
- `hw done` of a build removes the `act on …-review-…` lines its reviews left in the lane ledger's Owed, and names them, so the ledger stops filling to its cap.

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#160-rc2--2026-12-03) · [Compare v1.6.0-rc.1…v1.6.0-rc.2](https://github.com/GenaroSalomone/foreman/compare/v1.6.0-rc.1...v1.6.0-rc.2) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
