# foreman 2.7.0

foreman 2.7.0 makes sure finished work gets reported and reaches you, and drops more of its Bash.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Finished work closes even when memory is down.** If Engram does not answer, an executor reports with a findings file that belongs only to that run and task.
- **Messages reach a busy brainer.** `channel-send claude` no longer times out waiting for a Claude brainer that is mid-turn.
- **Your standing orders get recorded.** Every brainer is told when to record one, each with an end date or permanent.
- **Local branches get their review.** When a branch is not on GitHub, `hw review` gives you the command that reviews it locally.
- **Less macOS kernel memory leaked, and a limit on the rest.** One whole suite run leaked about 64% fewer 1 KB kernel blocks than one before the change. The leak is reduced, not eliminated: heavy runs warn at about 2 GB and are refused at about 4 GB.
- **Automatic reviews stay local.** They never post to GitHub; they leave a section ready to paste.

## What changed

38 changes since 2.6.2.

### Added
- Allowlist fixed WhatsApp-sidecar status, lifecycle, pairing and network attachment operations without granting general Docker or file access.
- `setup/heavy` and `hw status` warn about the macOS kernel-zone leak at 2 million blocks. New heavy runs, including short runs, are refused at 4 million until restart or an operator override ([REFERENCE](REFERENCE.md#environment-variables)).

### Changed
- Suite slots and memory checks run in Foreman's Go core, not Bash. The executor rehearsal rebuilds an old or missing core first, and refuses without a working one.
- The commit gate reads shell files from Git and runs its supplementary checks in Go. Missing optional ShellCheck still produces a notice; a staged file the gate cannot read now refuses the commit.
- In a source checkout, build `foreman-dev` with Go and use `foreman-dev lint-shell <file>...`. The manual scanner's diagnostics and exit codes are unchanged.
- The checkout-only LaunchAgent and Claude guard installers now run through Foreman's Go developer tool. The LaunchAgent commands follow existing plist symlinks, leave matching files alone, and print the load instructions without invoking `launchctl`.
- The full suite reports the repository-write guard's mutation job as `mutate-deny-repo-writes`. It now runs in Go and still tests the Python guard on isolated copies using the same mutations and assertions. It runs only the driver that judges each mutant.
- The README and the website open with the problem foreman solves, who it is for, and what you type and get back.
- `hw status` no longer slows a busy machine: its agent-tools check opens at most two Claude sessions at once, and asks again only about an agent that changed, whose settings changed, or that was broken.
- The docs say that `hw train` serves only a lane whose checkout is the brain itself.
- The README shows the three layouts with the video only, without a screenshot of each.
- Automatic reviews always deliver locally: QA captures stay in `$HW_ARTIFACTS/qa/`, and `review_post: pr-description` leaves a ready-to-paste PR section in `$HW_ARTIFACTS/review-section.md` and names it in the report so the brainer can post it. Automatic reviews never create or copy GitHub authorizations.

### Removed
- The stand-alone `bin/lint-shell` script. The manual shell hazard scanner is no longer available in installed copies without Go.
- The mutation job no longer reads `MUTATE_JOBS`; it runs up to four mutants at a time.

### Fixed

<details>
<summary>24 fixes</summary>

- A stalled free-memory probe no longer delays the memory guard, and a browser launch refuses a failed or timed-out memory check.
- Browser leases leave time for a final memory reading when the polling interval would otherwise consume the wait budget.
- Interrupting the standalone mutation job removes its private staging tree and leaves caller-supplied artifacts intact.
- Production release comparisons recognize timestamped backend deployments (`YYYYMMDDTHHMMSS`) without matching previews or accepting ambiguous matches.
- Refuse WhatsApp pairing when the status response is truncated, exceeds the size limit, or cannot be decoded.
- Refuse WhatsApp pairing when the status response has conflicting Content-Length headers.
- A flagless `channel-send claude` to a busy Herdr brainer now returns exit 5 when Herdr accepts the prompt without confirming receipt. Check the receiver before resending. ([REFERENCE](REFERENCE.md#channel-send))
- A transcript receipt settles only its own report, without flushing the lane to a reused terminal.
- A report typed to Pi without an adapter receipt stays pending, even if the launch arguments name a session.
- Plain `channel-send claude` messages to a busy Herdr brainer now use Herdr's prompt delivery instead of timing out waiting for idle. Explicit `--wait` still waits. ([REFERENCE](REFERENCE.md#channel-send))
- Staged shell lint reads filenames that start with `0:` literally.
- Review planning ignores tags that shadow tracking refs and uses the declared base before the parent task's branch when choosing a retry target.
- The LaunchAgent installer reports cyclic plist links without replacing them; dangling links still work.
- `hw done` no longer names the retired `bin/suite-gate` command in its verification notice.
- Cancelling a guard mutation worker cleans up decision-driver scratch without deleting caller artifacts or changing the signal exit status.
- `done-invoker` can report finished work when Engram cannot answer. It accepts only the findings file it names for the current run and task, and tells the brainer why memory was not checked.
- Claude Code, Pi and Antigravity brainers are told when to record standing orders, even in a new lane without a ledger. `ledger add order` confirms the end date or that the order is permanent.
- When a branch is not on origin, `hw review` names the `--at` command that reviews it locally, and `done-invoker` offers it after one attempt. That review does not count toward `hw done`.
- A local tag or branch named `origin/<branch>` is no longer mistaken for a pushed branch, and reviewers are pinned to the verified commit.
- `hw done` and `hw reap` no longer scan every remote-tracking ref when they close a task.
- Foreman starts suite wrappers with Bash and Node-based Pi sessions in the Herdr app with Node, avoiding a macOS script lineage associated with kernel memory leaks. Existing script ancestry is unchanged.
- Pi report delivery still requires Pi receipt proof when Herdr records Node as the launcher but has no foreground details.
- Cockpit Give finds its sender even without Foreman on PATH. After saving, Retry notice never asks for the key again. For uncertain delivery, the cockpit says to check the brainer instead of resending.
- From a brainer's directory, `hw secret check`, `run`, and `trash` use that lane's `agents/<lane>` folder and the shared `agents` folder. An explicit `HW_PROJECT` still wins, and `trash` no longer searches other lanes' folders when a lane is selected.

</details>

1 internal change not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v2.6.2...v2.7.0)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#270--2026-12-29) · [Compare v2.6.2…v2.7.0](https://github.com/GenaroSalomone/foreman/compare/v2.6.2...v2.7.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
