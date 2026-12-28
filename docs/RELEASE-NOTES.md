# foreman 2.6.0

foreman 2.6.0 gives a brainer one memory and one list of pending work, whichever vendor runs it.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **One memory.** Claude and Pi brainers read the same preference files in your repository. Claude's private auto-memory is off for brainers.
- **One list of pending work.** What a lane owes, waits for and has in progress lives in one place, and a finished report files its own findings there.
- **Judgment Day on Pi closes by itself.** Two judges launched in the background count as one complete round.
- **You choose who reviews.** `hw review --model` accepts every model of the lane's dispatch list.
- **Less code.** The leftovers of the Bash version are gone.

## Upgrade notes

- If your Git hooks are still symlinks from an older install, run `setup/install/install-hooks.sh` again. The old hooks refuse commits and pushes until you reinstall.
- With lane writers stopped, run `ledger --lane <lane> work migrate` to import read-only `Owed`. To roll back, stop 2.6 writers, run `ledger --lane <lane> work rollback-migration`, then switch to the old binary before resuming.

## What changed

19 changes since 2.5.0.

### Changed
- Claude and Pi brainers now use the same repository-owned preferences. Claude brainer auto-memory is disabled. The ledger supplies the lane organization's starting preferences, with detailed notes available on demand.
- Pi loads global policy regardless of account. Like Claude, it supplies scoped preferences only at the pane's real lane root; Pi does not save the scope block in session history.
- `done-invoker` files `Findings: first | second` once per attempt. Use `Findings: none` for no findings. Unindexed reports leave one item. `hw status` shows undecided findings and write failures; reports and panes do not wait.
- Assign an owner, target version and acceptance criterion with `ledger work decide` before accepting closing evidence. A landing never resolves findings by task name. Discards still need a current order and an attributed reason.
- Legacy `Owed` is read-only until `ledger work migrate` imports it lane by lane. `ledger work rollback-migration` restores untouched legacy lines without dropping newer work or changing a lane's turn-close mode.
- `ledger add order "order:N <corrected text>"` replaces a live order in one write. Turn-close declarations can cite the exact live order text.

### Fixed

<details>
<summary>13 fixes</summary>

- Pi review close accepts a completed detached Judgment Day pair only when both judge results are available, and counts it as one round. Relative workflow records still resolve if the close runs from a subdirectory.
- `hw review --model` on personal Pi lanes uses the dispatch model list, including Astra; Sol remains the default.
- A lane's findings list no longer takes over legacy reservations or appears at dispatch before there is an item.
- Claude and Pi use their own brainer identity checks regardless of whether a lane directory is pinned.
- A corrected, unadmitted report replaces its prior findings. An accepted index clears older write refusals for that report, even if the index is unchanged or empty. Preflight calls out missing or repeated indexes, and reviewers get their index from `review.md`.
- `ledger work rollback-migration` refuses unresolved newer findings and unsettled write refusals. It prints the cutover order: stop 2.6 writers, roll back, and switch to the old binary before resuming writes.
- Ledger writes refuse an ambiguous Owed layout. Correcting an order removes its obsolete indented lines. Turn close requires an array when `orders` is supplied, and a broken work list no longer takes down the status board.
- A malformed legacy assignment book blocks reservation proof until the book is repaired; the original report can then be retried.
- Personal Pi brainers with a full-control work book regain turn close and idle wakes without a launch grant. List-only books do not activate them.
- A detached review whose retries and final notice both fail leaves one pending finding for the build in `ledger work ready`.
- A prose mention of `Findings:` no longer warns about a missing report destination; malformed index lines still warn.
- A red auto-land push leaves a pending finding when its hold notice cannot reach the brainer.
- A failed detached review can still leave a pending finding when its dispatch log cannot be opened.

</details>

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#260--2026-12-28) · [Compare v2.5.0…v2.6.0](https://github.com/GenaroSalomone/foreman/compare/v2.5.0...v2.6.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
