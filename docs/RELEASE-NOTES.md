# foreman 1.5.0-rc.2

foreman 1.5.0-rc.2 keeps the efficiency release moving: fewer repeated reviews and verifications, quieter gates, and real docs.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Re-reviews after a rebase are smaller.** A re-review measures only what the fix changed, and an approval carries across a rebase that changed no line of the build.
- **Merges stop re-verifying for docs.** `setup/merge-task` lands a merge when only lane documentation moved `main` while it was verified, instead of running the whole gate again.
- **Nothing gets lost after a build.** A failed `hw review` dispatch reaches the brainer, or the ledger as an owed item, and `hw next` can re-task a run that `hw revive` reopened.
- **New tests do not send the gate to the whole suite.** A diff that adds a test's budget row runs only the subjects it touches.
- **A real docs site.** Getting started, one how-to per task, concepts and a generated reference, with search and dark mode.

## What changed

8 changes since 1.5.0-rc.1.

### Changed
- A re-review after a rebase measures only what the fix changed (the base merged into the last reviewed head is the starting point), and an approval carries across a rebase that changed no line of the build.
- The website's docs are a real docs site: getting started, one how-to per task, concepts with a glossary, a reference generated from `hw help`, with search, dark mode and no links out to GitHub.

### Fixed
- A failed `hw review` dispatch after a build reports reaches the brainer, or the lane ledger as an owed item, instead of staying in a pane nobody reads.
- `hw next` accepts a run that `hw revive` reopened and that has no done file, which `hw revive` had promised it could re-task.
- `setup/merge-task` lands a merge when only lane documentation moved `main` while it was verified, instead of verifying the whole tree again.
- The release cut prints a red public CI's reason once, and says "first failed log line" when the log has no `not ok`.
- A diff that only adds a test's budget row no longer sends the fast gate to the whole suite.
- The docs-site prep refuses a `--flag` that is only the start of another, and never deletes a work directory it did not make.

1 internal change not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.5.0-rc.1...v1.5.0-rc.2)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#150-rc2--2026-12-01) · [Compare v1.5.0-rc.1…v1.5.0-rc.2](https://github.com/GenaroSalomone/foreman/compare/v1.5.0-rc.1...v1.5.0-rc.2) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
