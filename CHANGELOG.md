# Changelog

All notable changes to this project are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/) with pre-release labels.

## [2.8.1] — 2026-12-30

foreman 2.8.1 finishes what 2.8 set out to do: a retried notice goes only to the request you picked, two-judge reviews on Pi can close, and the setup tools, `setup/heavy` aside, start without Bash.

- **Retry notice answers one request.** The cockpit sends the answer only for the request you selected, and refuses one that was replaced meanwhile.
- **Two-judge reviews close on Pi.** A completed pair of judges launched inside `codemode` now counts, with the same scope and round checks.
- **`hw status` fits on a screen.** It counts undecided findings once per lane and names the file that holds them, instead of printing each one.
- **A stopped push stays stopped.** `hw train status` no longer restarts a push you ended with Ctrl-C or SIGTERM. A push that dies without a verdict is still retried once.
- **Setup tools without Bash launchers.** Only `setup/heavy` keeps its small one. The builder, the test budget, the caches and the launchers now run on Go and one small Python entry. Start them directly, without a `bash` prefix.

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

## [2.8.0] — 2026-12-30

foreman 2.8.0 removes the largest source of the macOS kernel memory leak we had measured, and clears notices for things that were already settled.

- **`hw` is a native executable.** It was a script, and on macOS that made everything started below it leak kernel memory. One whole run of our test suite now leaks about 89% fewer 1 KB kernel blocks per hour than one from the day before. The leak is reduced, not eliminated.
- **Settled notices go away.** An answered question, a delivered ruling, a saved secret and an already merged review stop showing as pending, and only when there is proof.
- **Missing guards are caught before launch.** `hw` refuses a Pi dispatch whose lane has no row in `guards.json`, and names the fields to add.
- **Reviews on Pi close when the skills were read.** Reads made inside `codemode` now count.
- **A partial test run says it is partial.** The focused Go run lists what it left out instead of reporting full coverage.
- **The release check proves delivery.** The cut fails if a message is claimed as delivered and the receiver has no record of it.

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

## [2.7.0] — 2026-12-29

foreman 2.7.0 makes sure finished work gets reported and reaches you, and drops more of its Bash.

- **Finished work closes even when memory is down.** If Engram does not answer, an executor reports with a findings file that belongs only to that run and task.
- **Messages reach a busy brainer.** `channel-send claude` no longer times out waiting for a Claude brainer that is mid-turn.
- **Your standing orders get recorded.** Every brainer is told when to record one, each with an end date or permanent.
- **Local branches get their review.** When a branch is not on GitHub, `hw review` gives you the command that reviews it locally.
- **Less macOS kernel memory leaked, and a limit on the rest.** One whole suite run leaked about 64% fewer 1 KB kernel blocks than one before the change. The leak is reduced, not eliminated: heavy runs warn at about 2 GB and are refused at about 4 GB.
- **Automatic reviews stay local.** They never post to GitHub; they leave a section ready to paste.

### Added
- Allowlist fixed WhatsApp-sidecar status, lifecycle, pairing and network attachment operations without granting general Docker or file access.
- `setup/heavy` and `hw status` warn about the macOS kernel-zone leak at 2 million blocks. New heavy runs, including short runs, are refused at 4 million until restart or an operator override ([REFERENCE](docs/REFERENCE.md#environment-variables)).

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
- A stalled free-memory probe no longer delays the memory guard, and a browser launch refuses a failed or timed-out memory check.
- Browser leases leave time for a final memory reading when the polling interval would otherwise consume the wait budget.
- Interrupting the standalone mutation job removes its private staging tree and leaves caller-supplied artifacts intact.
- Production release comparisons recognize timestamped backend deployments (`YYYYMMDDTHHMMSS`) without matching previews or accepting ambiguous matches.
- Refuse WhatsApp pairing when the status response is truncated, exceeds the size limit, or cannot be decoded.
- Refuse WhatsApp pairing when the status response has conflicting Content-Length headers.
- A flagless `channel-send claude` to a busy Herdr brainer now returns exit 5 when Herdr accepts the prompt without confirming receipt. Check the receiver before resending. ([REFERENCE](docs/REFERENCE.md#channel-send))
- A transcript receipt settles only its own report, without flushing the lane to a reused terminal.
- A report typed to Pi without an adapter receipt stays pending, even if the launch arguments name a session.
- Plain `channel-send claude` messages to a busy Herdr brainer now use Herdr's prompt delivery instead of timing out waiting for idle. Explicit `--wait` still waits. ([REFERENCE](docs/REFERENCE.md#channel-send))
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

1 internal change not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v2.6.2...v2.7.0)).

<!-- internal changes (counted, not listed):
  - The release cut builds and checks the site before its slow gates, reuses only proofs of the same attempt, and refuses a staged site or archive that changed.
-->

## [2.6.2] — 2026-12-28

foreman 2.6.2 closes the small issues left by 2.6.1, most of them on Pi.

- **One memory server per Pi executor.** Runs with a private Pi profile start only Foreman's memory server, not a second one they could not use.
- **A slow memory no longer blocks finished work.** The report closes as done and names the write that is missing.
- **Give cannot save twice.** While a value is still being saved, the same request does not offer Give again, and its row keeps its name.
- **Pi reviews close when they should.** Reading a skill at the exact path the brief names counts as proof.

### Fixed
- Pi completion reports can waive Engram verification only for a named write that timed out. Independent review reports retain that declaration when their findings are rewritten.
- Pi replaces its private MCP configuration atomically, with mode `0600`.
- Pi’s Engram timeout waiver ignores indented and fenced examples. The Pi prompt keeps one declaration example within its existing size budget.
- Pi executors with an existing private agent directory disable the raw Engram server without trusting project configuration. Finished tasks can report a missing memory write after an MCP timeout without closing as blocked.
- Background cleanup publishes complete orphan snapshots atomically, keeps the previous snapshot when an export is invalid or missing, and counts each expired archive directory once, even when its name contains a newline.
- Pi 0.91 chain re-judgments use only their own step’s prompt, so a previous step cannot silently broaden the review scope.
- Pi reviewers can close after directly reading a skill at the exact path declared in their brief. Failed, indirect, and alternate-path reads don’t count. Refusals tell reviewers which pieces to read and which agents to run.
- Cockpit Give keeps visible prompts cancellable after connection errors and prevents a duplicate save on the same request while it checks the original. Other requests stay usable after the sheet closes.

## [2.6.1] — 2026-12-28

foreman 2.6.1 fixes a lost secret in the cockpit, a cleanup hold that one path ignored, and support for pi-subagents 0.91.

- **Give keeps your value.** Clicking beside the sheet after submitting no longer loses the secret or the notice to the brainer.
- **One cleanup, one hold.** Brainer startup and `hw status` share one daily cleanup per lane, and both respect the same hold.
- **Dead executors free their place.** An executor whose terminal is gone no longer counts toward the launch cap.
- **Works with pi-subagents 0.91.** Judgment Day launches both judges with the new form.

### Upgrade notes
- On Pi, update pi-subagents to **0.91.0** or newer together with Foreman. That version no longer accepts the older parallel launch form.

### Changed
- Judgment Day pairs on Pi use `subagent({tasks:[…],async:false})`; scripts use `subagent_workflow`. The gates still read 0.90 transcripts. Both launch tools require the child write guard.

### Fixed
- The launch cap excludes executors whose terminals are gone, ended, or plain shells. Runs still count when the listing is unreadable, no terminal is recorded, or the hc core is not confirmed as local.
- Release debt metrics ignore findings telemetry in every run ledger without losing setup completion times.
- Cockpit Give keeps a submitted value: clicking beside the sheet no longer interrupts the save or its notification. Before submitting, it still cancels.
- When Give cannot confirm a save, the row says so and Give stays usable. Check whether the value arrived before giving it again.
- Cockpit vault requests show the correct age when their timestamps have a UTC offset.
- Foreman recognizes completed Pi 0.91 chain steps with inherited tasks and named reviews with surrounding whitespace. Sequential judge steps trigger the serial warning unless both judges share a parallel step.
- Brainer startup and `hw status` now share one daily cleanup per lane and both respect the same hold. Background cleanup reports expired archive folders separately from worktree removals; manual cleanup is unchanged.

## [2.6.0] — 2026-12-28

foreman 2.6.0 gives a brainer one memory and one list of pending work, whichever vendor runs it.

- **One memory.** Claude and Pi brainers read the same preference files in your repository. Claude's private auto-memory is off for brainers.
- **One list of pending work.** What a lane owes, waits for and has in progress lives in one place, and a finished report files its own findings there.
- **Judgment Day on Pi closes by itself.** Two judges launched in the background count as one complete round.
- **You choose who reviews.** `hw review --model` accepts every model of the lane's dispatch list.
- **Less code.** The leftovers of the Bash version are gone.

### Upgrade notes
- If your Git hooks are still symlinks from an older install, run `setup/install/install-hooks.sh` again. The old hooks refuse commits and pushes until you reinstall.
- With lane writers stopped, run `ledger --lane <lane> work migrate` to import read-only `Owed`. To roll back, stop 2.6 writers, run `ledger --lane <lane> work rollback-migration`, then switch to the old binary before resuming.

### Changed
- Claude and Pi brainers now use the same repository-owned preferences. Claude brainer auto-memory is disabled. The ledger supplies the lane organization's starting preferences, with detailed notes available on demand.
- Pi loads global policy regardless of account. Like Claude, it supplies scoped preferences only at the pane's real lane root; Pi does not save the scope block in session history.
- `done-invoker` files `Findings: first | second` once per attempt. Use `Findings: none` for no findings. Unindexed reports leave one item. `hw status` shows undecided findings and write failures; reports and panes do not wait.
- Assign an owner, target version and acceptance criterion with `ledger work decide` before accepting closing evidence. A landing never resolves findings by task name. Discards still need a current order and an attributed reason.
- Legacy `Owed` is read-only until `ledger work migrate` imports it lane by lane. `ledger work rollback-migration` restores untouched legacy lines without dropping newer work or changing a lane's turn-close mode.
- `ledger add order "order:N <corrected text>"` replaces a live order in one write. Turn-close declarations can cite the exact live order text.

### Fixed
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

## [2.5.0] — 2026-12-26

foreman 2.5.0 runs on one program: `hw`, the installer, the hooks and `setup/heavy` are now Go, and most of the Bash they replaced is gone.

- **One binary.** `brain`, `hw` and the other commands of `bin/` are the same program, `hw-core`. They keep their names, flags and output.
- **The installer is Go too.** `install.sh` only gets the release and hands over. A download with a wrong checksum stops the install.
- **Clean-up touches only what it can prove is its own.** `hw reap --apply` keeps any loose folder with no valid record that `hw` dispatched a task there.
- **No executor waits on a permission prompt.** A Claude executor is refused at once and told to go on another way, and `hw status` shows a pane that is blocked on one.
- **Corrections reach a working Pi executor.** `hw ruling` delivers after the tool in flight or at the end of the turn, once.
- **Fewer false alarms.** `setup/heavy` no longer calls a run hung while it keeps starting new processes, nor dead because one `ps` failed.

### Upgrade notes
- From a version under 2.0, upgrade to 2.4.0 first.
- In a source checkout, run `setup/build-core --native` once: the commands of `bin/` need the built binary to start.
- On the upgrade that turns `bin/` into links, a call starting at that instant may fail once, loudly (`cannot execute binary file`, non-zero exit): run it again. Later upgrades do not.

### Changed
- `gh-attach` is part of `hw-core`. The installer of its pinned uploader is now `gh-attach --install [--from <dir>]`; `setup/install/install-gh-image.sh` is gone.
- `herdr-isolated` and the `docker` shim are now links to the hw-core binary, like the other commands of `bin/`. Flags, output and exit codes are the same.
- The status line tools (`statusline-usage-tee`, `opencode-usage-tee`) are part of `hw-core` instead of Bash and Python scripts, with the same output.
- The installer is the Go half of hw (`hw-core setup`): `install.sh` only gets the release and its binary, then hands over.
- A wrong checksum on a downloaded `hw-core` stops the install; upgrading from a version under 2.0 asks for 2.4.0 first.
- `--check` and `--help` on a tree with no prebuilt `hw-core` build it first, in a temporary directory (only Go's build cache is written).
- `install.sh init` shares the installer's help text and argument rules: a usage error exits 1, not 2.
- `git push` asks for a suite verdict when it changes only `core/`, the gate scripts or the git hooks.
- `hw` lane tables: `build` is now a builder name, such as `git-worktree`; existing `lanes/git-worktree.sh` entries keep working.
- The dispatch load gate and `hw done`/train tree kills read the machine in Go (`core/internal/machine`): a `hw done` killed during its gate now ends it from the binary itself, not a Bash watcher.
- The stall watcher now alerts when the `setup/heavy` job it waits on is a zombie, or its pid was reused by another program.
- `setup/heavy` refuses for lack of process headroom in one line (count, limit, `HW_HEAVY_PROC_HEADROOM`), without the orphan report. A job started with closed stdin reads empty.
- `setup/heavy` now runs `hw-core heavy`, building it first when missing or stale.
- `setup/heavy` keeps its flags, messages and exit codes, and old and new holders share one queue.
- A command that is a shell builtin, or a script with no `#!`, still runs: it is handed to bash.
- A command that is both a builtin and a program now runs the program.
- A `setup/heavy` killed with SIGKILL now breaks its job's output pipe.
- A release cut's clock now counts the time its heavy step waits for an idle console.
- `git commit` and `setup/commit-tree` answer from `foreman-dev`; a commit runs the touched subjects of seconds, not the fast gate. For one landing, `HW_GATE=bash` runs the Bash fallback in a maintainer checkout only.
- The push and commit-message hooks, the push verification and the task merge now decide in Go. Run `setup/install/install-hooks.sh` once.
- `setup/mutation/safe-mutate` is now `foreman-dev safe-mutate`, built with `go build -C core -o <path> ./cmd/foreman-dev`. It keeps a copy of each file and restores its bytes and mode on exit, error or signal.
- `brain` and the other commands of `bin/` are now links to the one hw-core binary, which answers by the name it was called by; `bin/hw` is a few lines that run it.
- The Claude Code hooks run `hw-stop-hook.sh` itself, no longer `bash <path>`. Run the installer again: it rewrites the three entries in place, and `install.sh --check` names the ones still in the old form.

### Removed
- The suite runner, push verifier, merge gate and installed push and commit-message hooks no longer switch back to their retired Bash implementations.
- `install.sh --no-core`, `scripts/init.sh` and `scripts/install-deps.sh`; the same commands run from `install.sh`.
- `upgrade` no longer lists open tasks before it writes: since 2.0 a lease timer survives the upgrade.
- `--check` names hooks still run through `bash` in one line, without line numbers.
- `$VAR` in the `work` of `projects.json` is no longer expanded by the installer, as `hw` never did.
- The low-memory warning of `setup/heavy`.
- `--when-idle` no longer pauses a running job (nor its Docker containers) when the console is used; it only waits to start. `HW_HEAVY_WHEN_IDLE=stop` still ends it.
- `HW_HEAVY_PAUSE_FILE`, `HW_HEAVY_REQUIRE_FREE`, `HW_HEAVY_FREE`, `HW_HEAVY_CLOCK`, `HW_HEAVY_IOREG` and `HW_HEAVY_MEMGUARD` are no longer read, and `waits.log` is no longer trimmed to 30 days.
- `safe-mutate` no longer pins the dirty tree under `refs/hw-mutation-safety`, no longer needs a git work tree, and no longer restores the modification time.

### Fixed
- `setup/heavy` no longer reports as hung a silent run that keeps starting new processes (a test run waiting on short children); a `sleep` poll loop is still reported.
- Incremental suite runs name the partitions selected, explain when no jobs need to run, and identify the base tree when verification passes.
- `hw reap` keeps loose folders whose dispatch record is missing, invalid, or belongs to a different run or work directory. `hw status` still counts artifacts in folders without dispatch proof.
- `hw reap --apply` no longer deletes loose folders without a record that `hw` dispatched a task there.
- A `ps` that fails or is cut short no longer makes the stall watcher read a live `setup/heavy` holder as dead.
- `go-test-core.sh --affected --run` runs the focused tests for a change under `core/internal/`.
- A Claude executor no longer waits on a permission prompt: it is refused and the agent is told to go on another way. `hw status` shows a blocked pane as waiting on a prompt.
- `hw ruling` queues corrections for working Pi executors without contacting the old terminal server. Pi delivers the correction after an in-flight tool or at turn end, without duplicating it when parallel tools finish together.

6 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v2.4.0...v2.5.0)).

<!-- internal changes (counted, not listed):
  - Release cuts refuse a checkout whose runner differs from the candidate, hold their suite turn, and say what is already public if output or evidence fails after the push. The cold verdict check now validates replays of incremental bases too.
  - Release cuts build and run from the private candidate before queueing, without exporting their suite work directory to unrelated gates.
  - Closed output prevents a push if it fails early; after the push it no longer stops publication. A red publishing gate reports what is public and what is unconfirmed.
  - `merge-task` updates the caller's checkout even when the command is built from another worktree.
  - A failed release push says that the publication is not confirmed and names what to verify, and shows the failed gate's log tail.
  - A signal stops the release dry run and removes its private worktree. The cut's export suite uses the same suite pool as the cut's held turn.
-->

## [2.4.0] — 2026-12-25

foreman 2.4.0 is about reports and answers you can trust: a finished task closes once, its report arrives once, and "could not read" is never taken for "it is gone".

- **A report arrives once.** A run that dies while it reports, or that you reopen with `hw revive`, no longer loses its report, sends it twice or reads as finished when it was blocked.
- **"Could not read" is not "gone".** Queries to herdr, git and engram have a time limit. When one fails, `hw done` and `hw reap` refuse and say so, instead of closing or deleting on a guess.
- **A stuck run tells you.** A heavy run with no output and almost no CPU for 10 minutes is reported to its terminal and to its brainer. Nothing is killed.
- **One reading of a task's state.** `hw status`, `hw done` and the train read the state of a task from one place, so they no longer disagree.
- **Orders that cannot be read are announced.** A brainer whose ledger cannot be read at start or after a compaction is told so, and how to read it.

### Added
- A heavy job with no output and almost no CPU for 10 minutes, one that only polls included, is reported once; `--status` shows `STILL since`.

### Changed
- A finished task's report that arrived sends no second "landed" notice; the notice comes only when the report did not arrive.

### Fixed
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

1 internal change not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v2.3.0...v2.4.0)).

<!-- internal changes (counted, not listed):
  - foreman writes one line per ended run (time, vendor, how it ended, report, uncommitted work) to `run-ends.ndjson` in the ledger directory.
-->

## [2.3.0] — 2026-12-24

foreman 2.3.0 is a small release: a lane can mix a Claude brainer with GPT executors, and a full suite says where its time really went.

- **A Claude brainer with GPT executors.** A lane with `vendor: "pi"` sends its executors and reviews to Pi while its brainer stays on Claude.
- **Reopened brainers see their product runs.** After a brainer is reopened, its cockpit shows the runs in product worktrees at once.
- **Test times that were measured.** A full suite lists its 20 slowest jobs with the seconds each one took in that run.

### Changed
- Full suite runs list the 20 slowest jobs measured in that run, with their wall seconds and budgets. Per-tree job records retain those timings, including when a prior verdict is replayed.

### Fixed
- A lane with `vendor: "pi"` and `pi_profile: "personal"` keeps its executors and independent reviews on personal Pi even when its Claude brainer uses `account: "default"`. Lanes that leave `vendor` as Claude retain their previous defaults.
- Reopening a brainer also repoints its runs in product worktrees, so the new brainer's cockpit can see them before they next report.
- If a job passes its lone retry after a timeout, the full-suite timing record and slowest-jobs list use the retry's wall time, not the timed-out attempt's.

## [2.2.0] — 2026-12-24

foreman 2.2.0 lands work sooner and removes more code than it adds: a change waits only for the tests it can break, and one red task no longer holds back the others.

- **Shorter checks before landing.** `hw train push` takes tasks one at a time, and each runs only the tests its own change reaches. A red sends back that task alone; the rest land. When the idle full suite later finds a red, it names the landing that brought it and the `git revert` that undoes it.
- **Two agents, one lock, one holder.** Two processes that ask for the same train, suite, delivery or port lock at once no longer both get it. Changes made at the same moment to a vault item, the database list or Claude's workspace trust are all kept.
- **Orders survive a cold restart.** After Herdr restarts from cold, a Claude brainer comes back with its ledger, its hooks and the right account.
- **Cheaper reviews.** Opus reviews run at medium effort unless you pass `--effort`.
- **Less to carry.** The "owned lifecycle" cycle, which no published build could turn on, is gone.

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

## [2.1.0] — 2026-12-24

foreman 2.1.0 makes long sessions lighter and safer: a brainer starts and restarts with less in its context, gets back every order you gave it, and stops losing reports, branches and running work in the cases listed below.

- **Orders survive compaction, whole.** After a compaction, a restart or a resume, a brainer receives its complete ledger. Before, long ledgers arrived cut, oldest orders first. Claude reads it in up to four pages that name what is left; Pi also gets it back in the middle of a long run.
- **A lighter start.** A Claude brainer no longer loads the connectors, tools and skills that no lane uses, and computes no summary ahead of time.
- **Give a key with one button.** A brainer asks for a Bitwarden value by name with `ask-invoker --secret`, and the cockpit shows a Give button for that request. You paste into a hidden prompt; the brainer learns only whether the value is ready or declined.
- **Less lost work.** `hw done`, `hw reap`, `brain restore`, automatic reuse and refused dispatches no longer close, delete or take what is still in use.
- **Pi closer to Claude.** `hw revive` resumes a Pi run in the herdr app with its session and model, Pi reviewers there close with their report, and Pi tasks show their subagents in the cockpit.
- **Safer upgrades.** An upgrade keeps your permissions choice and your Claude settings links, and leaves the installed tools working if the new core fails to build.

### Added
- Claude and Pi brainers can request a named Bitwarden value with `ask-invoker --secret`. The Herdr cockpit's Give button opens a hidden prompt with the name already set and tells the brainer only whether the value is ready or declined.
- The Claude guard dispatcher logs one metadata-only row per refusal, naming the guard without recording the command. A logging failure does not change the refusal.
- The 29-second tour plays on the website home page and in the README, instead of being a download link.

### Changed
- A Claude brainer starts without the connectors, tools and skills no lane uses, and computes no compaction summary ahead of time.
- Foreman's prompts match the code again: the judge prompts return their ledger inline, retro saves with a topic key, and the lane, skill and help texts no longer describe retired flags or tools.

### Removed
- The cockpit's unnamed Save to vault and Give a value buttons. Give now starts from a request.

### Fixed
- `pi_profile`: a lane moved to the default Claude account keeps its Pi profile, so a Pi executor it asks for has the readable view, `/jobs` and the profile's subagent models. ([REFERENCE](docs/REFERENCE.md))
- Claude's context bar is readable again, and Pi tasks show their subagents, the same meta line and a running subagent's age.
- Working rows draw one full-color spinner in every look, so a work row and a personal row look the same.
- A Pi brainer shows an accepted report in its next conversation.
- `decisions archive` and `supersede` refuse to overwrite a file that changed.
- A blocked, later-task or redelivered report is no longer lost or sent twice.
- Automatic reuse no longer takes an executor that waits for a ruling.
- `hw done` after `hw revive` checks the revived terminal before closing.
- A refused dispatch no longer deletes a branch that already existed.
- `brain restore` and `brain --reset` no longer end a live brainer that is waiting, or that cannot be replaced.
- `hw reap --apply` no longer removes the containers of an open task whose temporary directory is gone.
- `hw status` lists missing installer-managed Claude hooks on one line and still flags installed copies that differ from the tree.
- Upgrades keep the permissions choice already on disk and leave the installed tools working if the new core fails to build.
- The installer preserves Claude settings symlinks and file permissions when merging hooks.
- Release cuts push `main` and the tag atomically and publish the draft only after uploading and verifying release assets.
- The clone quickstart starts with the demo repository, and the install and review guides show the current settings and brief syntax.
- Claude brainers in every lane get up to four numbered ledger pages, with `bin/ledger show` for overflow. Pi restores the ledger on retries and between tool calls without starting unsolicited turns.
- `hw revive` resumes a Pi run in the herdr app, with its recorded session and model.
- Pi reviewers in the herdr app close with their report, and their turn-end checks run.

## [2.0.0] — 2026-12-23

foreman 2.0.0 is smaller and steadier: 48 of 172 verbs, flags and brief keys are gone, and a message between agents ends delivered, queued, reported as unconfirmed, or in an error. Read [UPGRADE-2.0](docs/UPGRADE-2.0.md) before you upgrade, and close or finish running tasks first. It also brings what [1.8.0-rc.1](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#180-rc1--2026-12-22) previewed; 1.7.0 was the last stable. One goal was missed: over the ten builds measured before this release, the median time from an approved review to main was 2.66 h, above the 2.5 h limit set for it.

- **Removed.** Verbs such as `hw wait-one`, `wait-monitor`, `cockpit-state`, `preview`, `worktrees`, `ledger`, `briefs` and `handle`; flags such as `--tab`, `--space`, `--here`, `--no-brief` and `--keep-preview`; brief keys such as `plugins:`, `skills:` and `placement:`. [UPGRADE-2.0](docs/UPGRADE-2.0.md) lists each with its replacement.
- **Less to learn.** Every removed verb and flag fails and names its replacement. What stays is a promise: it changes only in a major version, except what the help marks `(experimental)`. Antigravity (`--agent antigravity`) is experimental: it works as before and may change or leave in a minor version.
- **Messages say what happened.** `channel-send` to a busy brainer now sends at once instead of queueing until it is idle.
- **Compaction keeps the work.** A Claude brainer keeps orders, running work and next steps when its context is compacted, and compacts at 300k tokens. Executors get compaction instructions of their own.
- **Three layouts in the app.** The installer adds layouts C, D and G with their themes, and keeps files of yours. [Watch the 29-second tour](https://github.com/GenaroSalomone/foreman/releases/download/v2.0.0/foreman-2.0.mp4).
- **Briefs refuse less.** A YAML list in `authorizes:` is read, and `simplest:` accepts any phrasing that contains the word `rejected`.

### Upgrade notes
- `hw done --keep-preview`: run `hw done` without it; dispatch with `--keep-pane --why "<who>"` to keep the executor. `--why` has no replacement: it only labelled that lease.
- `hw next --wait-ms <ms>`: set `HW_NEXT_WAIT_MS=<ms>`.
- `hw next --allow-stale-hooks`: merge the lane's base branch into the worktree, then run `hw next` again.
- `--tab` / `--space`: `--placement project-tab` / `legacy-space`. `--here`: `--placement here --worktree none`.
- `--no-brief`: a one-line brief. `--requested-by`: `requested_by:`. `--model-why`: `decision:`.
- `--subagent-model`: `subagent_model` in `projects.json`. `--allow-stale-hooks`: merge the base branch.
- `--no-handle-check`: create the handle or item first. `hw review --here`: nothing.
- `plugins:`: `review: [thermo, …]`. `skills:`: name the skill in the body. `epic:`: `after:`.
- `placement:` / `database:` / `invoker:` / `worktree:`: `--placement`, `--no-db`, `--report-to`, `--worktree`.
- `hw wait-one <pane>`, `hw wait-monitor <pane>…`: `hw wait <pane>…`.
- `hw cockpit-state`: `bin/cockpit-state` in the brain.
- `hw preview`: close with `hw done` without `--keep-preview`, or keep the executor with `--keep-pane --why "<who>"`. A lease that exists ends at its `until`, or when you delete `<run dir>/lease`.
- `hw worktrees`: `git worktree list` and `hw reap`; `hw status` still names strays and prints the `git worktree move`.
- `hw ledger`: `hw status <lane>`.
- `hw briefs archive|restore`: `mv` (or `git mv`) to and from `<lane>/briefs/archive/<yyyy-mm>/`.
- `hw handle <handle>`: `hw <lane> <task> --dry-run` names a handle that does not resolve.
- A chaining lease still counting when you upgrade was scheduled with the old verb: its timer fails and the pane stays open. Close it with `hw done`.

### Added
- Compaction of a Claude brainer or executor keeps orders, running work and next steps without being asked; edit `lib/compact/` to change what it keeps ([REFERENCE](docs/REFERENCE.md#compaction)).
- `hw train status` and `hw status` name an approved build whose `hw train add` never reached the train.
- `install.sh` and `upgrade` put layouts C, D and G, their themes and mods into the Herdr app. Files of yours are kept.
- `foreman-setup upgrade` names open tasks and live leases before it writes.
- `install.sh --check` warns when git has no `user.name` or `user.email`.

### Changed
- The README is rewritten, and a new guide lists every removed verb, flag and brief key with its replacement ([UPGRADE-2.0](docs/UPGRADE-2.0.md)).
- A Claude brainer compacts its context at 300k tokens; export `CLAUDE_CODE_AUTO_COMPACT_WINDOW` before `brain` to change it. Executors keep your account setting.
- `authorizes:` also reads a YAML list, with one parser for dispatch and `hw next`, and refuses unreadable entries. Problem: lists were dropped in silence.
- `hw next` with another `effort:` warns and goes on; another `model:` is refused. Problem: refusals over a level nothing could change.
- `review: none` on a fix round is ignored with a warning; the review is still owed. Problem: refusals where `hw` knew the answer.
- `simplest:` accepts any phrasing that contains the word `rejected`. Problem: refusals over punctuation and wording.
- `hw next <pane> <task>` uses the lane's brief of that name; prompts name briefs by absolute path. Problem: refusals, and paths executors could not open.
- Missing `asked:` comes from `kind`; an explore that builds writes `asked: build`. The template drops lines with no effect. Problem: repeated boilerplate.
- `hw done` does not run the pinned verification when the task branch's tip has an approving review for that exact commit and the worktree is clean; it names the review that stood in.
- In the app's cockpit a task is two lines without a card, and a running subagent always has its own line.
- `Give a value` is a key icon that shows while the pointer is on the row, in the same place in the three looks.
- Account usage is one strip with the highest window of each account; `Vault` sits beside the filters, which show their counts.
- In the Agents list grouped by space, a brainer's row carries its space's name and its executors hang under it; model and time are a second line.
- `hw status` counts tasks that are reported and closed in one line instead of listing them; `hw status --all` lists them.
- A lane's `ledger.md` or `drafts/` moving on the base branch no longer makes `setup/merge-task` or a push ask for a new verification.
- `hw review` starts Claude reviewers with skill names only and without claude.ai connectors or unused agents, so their first turn is smaller.
- A `hw review` re-check lists only new blockers and at most three lines for defects a user would meet.
- Verdict cache: editing a test-library function re-measures only the subjects that can reach it; `verdict-cache restamp` converts an existing table once.
- `hw train push` lands the base branch locally and pushes no remote; publish it with `git push <remote> main`.
- After a red incremental run, `setup/verify-for-push` starts the next run from it: it re-runs the red jobs plus what the new diff reaches, and the verdict says it started from a red run. The release cut still refuses it.
- Measured on a red batch followed by a three-file fix: the plan went from 639 of 642 jobs to 14 jobs plus 33 of 42 Go partitions.
- `hw` versioning: verbs, flags and brief keys marked `(experimental)` in the help are outside the compatibility promise.
- A plain `channel-send` never waits for a busy receiver: a brainer takes it at once, a busy claude executor gets it queued, a blocked terminal is an error.
- Still not immediate: a `claude`-vendor send to a session in a herdr pane waits and then errors, and a busy pi executor without a receipt adapter ends exit 5.
- `--agent antigravity` is experimental: it works as before and may change or leave in a minor version.
- The warning for a brief that orders `setup/test-hw` now says the full fast gate is run by the train, not by the brainer.
- In the app's cockpit, a click on a subagent focuses the terminal of the agent that owns it.
- In foreman's own repository, after a red train auto-land skips only the tree that went red, and a hand-written hold is reported as manual.
- Setup executors verify each thing once: the subject they changed and a focused Go test, then `setup/commit-tree`; no more touched-gate line.

### Removed
- The detached copy that waited 540 s and could drop a message after exit 0 (`hw-send-*.out`).
- `hw done --keep-preview` and `hw done --why`: the preview lease is no longer written (one written by 1.x is still honoured until it expires).
- `hw next --wait-ms` and `hw next --allow-stale-hooks`.
- `hw` dispatch flags `--tab`, `--space`, `--here`, `--no-handle-check`, `--allow-stale-hooks`, `--subagent-model`, `--no-brief`, `--requested-by` and `--model-why`.
- `hw review --here`.
- Brief keys `delivery`, `sandbox`, `sdd`, `deployed_check` and `epic`, ignored with one line.
- Brief keys `placement`, `database`, `invoker`, `worktree`, `plugins` and `skills`, refused with their replacement.
- The `migrations` lane setting, accepted and ignored.
- `hw wait-one` and `hw wait-monitor`: `hw wait` calls them internally.
- `hw cockpit-state`, `hw preview`, `hw worktrees`, `hw ledger`, `hw briefs` and `hw handle`. Each one now fails and names its replacement. With `hw briefs` goes the `N finished briefs` line of `hw status <lane>`, and with `hw worktrees` its `--migrate`.
- `hw chaining-lease-start`, `-expire` and `-verdict`: one internal verb, `hw chaining-lease <start|expire|verdict>`.

### Fixed
- The status line context bar measures against your configured auto-compact window, not the model size.
- A run closed with `hw done --force` before it reported no longer owes an evaluation, so the same brief can be launched again.
- A verification that `hw done` is running now dies with it, also when `hw done` is killed.
- `hw next`, and `hw ruling` on a blocked task, take the earlier report's `done_*` labels off the pane, so a re-tasked run no longer reads as finished.
- `hw status` shows `waiting-answer` / `waiting-ruling`, `working` for a turn awaiting a child, and `reported-UNCONFIRMED`, as the cockpit does; the `ask N/3` note no longer outlives an answered ask.
- `hw review` no longer re-reads a whole build when its earlier reviewer was reaped or its dispatch never reached the receipt.
- A launch whose executor is working is no longer reported as not dispatched in a lane with the work book.
- `hw done` closes and removes nothing when `hw next` gave the pane a newer task while the close was verifying.
- A report now settles when its brainer was relaunched after the task was dispatched, including one already stuck as done-NOT-delivered.
- `setup/evals/pipeline-stages` dates a landing when the task's head first reached main: a hand merge is no longer dated at a later train land.
- A `setup/heavy` inside another runs its command at once under the parent's slot instead of queueing behind it; `heavy.log` records it as `nested:<tag>` with no wall time.
- `foreman-setup init` typed in a Herdr terminal finishes: its dry-run dispatch no longer takes that terminal for the demo brainer.
- The first install of the layouts opens the Herdr app on the foreman layout; that includes an upgrade while the app shows its default `main`. Any other layout is kept, and so is `main` if you return to it.
- `hw retro-done` fails and says it was removed.
- Refusals and the upgrade guide recommend commands that run as typed.
- The ledger hook prints at most 9,500 bytes, so it arrives whole. A longer ledger keeps orders, owed items, then facts, newest first, and says how many it left out.
- `hw outbox flush` retires an uncertain report whose run is closed or whose attempt the work ledger resolved, instead of sending it again; a re-sent report names its author and date.
- `hw ruling` on a blocked Pi task: an executor that reports again as soon as it gets the ruling is no longer refused its close
  because of a turn somebody typed while it waited.
- `hw review` and `hw done` no longer count PRs merged on origin as the build's own when a local-base lane is behind `origin/<base>`.
- A Claude executor that resumes after holding or a human boundary withdraws that turn state at its first tool call, so a plain `channel-send` queues instead of landing mid-turn.
- `hw secret` runs one `bw` at a time, so parallel calls can no longer lose the Bitwarden login; a locked vault is unlocked once. A hung `bw` is killed. `secret-unlock` now asks the password itself.
- `hw train push` counts a task added again once, at its newest merge, so its fix is not left behind for an older commit; `hw train status` lists it once.
- `hw done` no longer re-runs the pinned verification on a clean squash-merged branch: every path it changed is identical in the base, or its PR merged at this exact head.
- `hw reap` no longer reads an unmerged rename as squash-merged when the base still holds the old path.
- An incremental verify plan no longer lists the mutation partitions that only the release cut runs.
- A stuck report now settles after its brainer was relaunched twice.
- `hw next` no longer makes a queued or unconfirmed report of the previous task disappear: the outbox still delivers it to the brainer.

8 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.8.0-rc.1...v2.0.0)).

<!-- internal changes (counted, not listed):
  - A focused Go run includes the tests that call a changed function and names what it leaves to the batch: in-process ones and callers of very common names.
  - The evals count the tasks whose state the cockpit shows differs from what their events and receipts prove.
  - The clean-install check prints the minutes of each step and from the start to the first dispatch, and warns over ten.
  - A new eval counts, per task and lane, the operator messages that restart or correct authorized work; it reports and refuses no cut.
  - Tests pin the accounts, Pi profiles and lane settings they assume, so changing them in `projects.json` no longer turns the suite red.
  - A stopped suite or train push leaves nothing running: `hw train push`, `setup/heavy`, `setup/verify-for-push` and `setup/test-hw` end their whole process tree on a signal.
  - Six load-sensitive tests wait on events instead of short deadlines, so a busy machine no longer turns them red.
  - The test runner re-reads the load while it runs: it starts fewer jobs under load and returns to the full number when the load falls.
-->

## [1.8.0-rc.1] — 2026-12-22

### Added
- `ledger work` exposes the ready obligations from the durable work book. Dispatch admission, executor return and the brainer's decision are separate; only authenticated evidence matching the goal's criterion completes it.
- `ledger work migrate` records a justification for each imported row without changing the original assignments or orders. `ledger work rollback-migration` reverses an untouched migration.
- The docs and site explain the autonomous loop, its concepts, `ledger work` and its limits ([CONCEPTS](docs/CONCEPTS.md#the-autonomous-loop)).
- Turn-close reserves follow-up work before delivery and preserves it if delivery is refused. A linked dispatch or explicit revocation clears it. Every build brief delivered through `hw next --brief` must declare `next`.
- Confirmed approval of a build or recorded fix (or completion with `review: none`) makes the follow-up due even after worktree cleanup. Duplicate runs at the approved SHA cannot hide it. Local bookkeeping retries do not resend the report.

### Changed
- Personal Pi brainers run GPT-6.2 Sol at medium thinking, on a fresh start and on a resume; design and audit executors run GPT-6.3 Astra at low thinking.
- Migrated lanes use one work query for Pi's turn end and idle wake and the Claude Stop hook. Closing declarations and per-input limits no longer decide migrated work; uncertain dispatches keep their exact binding instead of replaying a brief.
- Pi includes new Stop refusals in resumed escalations and counts only refusals sent to the model. An uncertain `hw next` keeps the report generation without claiming admission.
- `ledger work` evaluates real reports against goal criteria without guessing a digest. Decisions can wait for a deadline; sterile retries slow down, and the operator sees one notice when authority is the only remaining blocker.
- A report to a pi brainer is handed to its adapter, which proves it arrived even in the middle of a turn. Reopen open pi brainers and executors to get it (invoker-channel).
- Personal Pi executor briefs can explicitly request `opencode-go/deepseek-v4.1-flash`. The OpenAI defaults and subagent models are unchanged.
- Pi brainers and executors show one compact row per tool call, with a short diagnostic for failures. Ctrl+O reveals full results, including images. Launch with `HW_PI_VERBOSE_TRANSCRIPT=1` for the previous view.
- Brainer footers show the number of open items; `/turn-status` still shows the full diagnostic.
- Personal Pi brainers show one short Foreman status only when a turn needs attention. `/turn-status` shows the full diagnostic on request. Pi's editor, footer layout, context meter, theme and transcript remain unchanged.
- `/jobs` uses safe activity titles, clear job states and elapsed time. Details retain the command, original label, timestamps and log; stop still requires confirmation.
- Keep PR descriptions focused on the change. Fix-round briefs direct review findings, responses, and notes to commits or `review.md` instead.

### Fixed
- A task that reports blocked, is ruled on, and reports blocked again without a delivery proof can now finish: the next ruling's report is accepted even if the middle one never settled.
- A `next:` successor whose brief is `kind: review` launches on the step the build reserved for it, by slug or by `--work-claim`.
- An approved build with no successor closes with `ledger work decide`; its wake no longer asks to launch the finished build again.
- A report is recorded even when `hc` takes up to 5 seconds to identify its executor; it used to be dropped after 400 ms. Checks at a turn end keep the short limit.
- `channel-send --report --outcome` exits 8 and says the report can be sent again when `hc` never identifies its executor; it used to exit 0 with nothing recorded.
- A timed-out HC launch can recover its exact executor and admission without resending. Confirmed receipts survive book contention, uncertain reports survive until settlement, and the original wake token remains usable until its version or claimant changes.
- `hw review` no longer redispatches a head with an authenticated return. Fresh Pi on HC proves admission from the launch input receipt for the exact brief, without waiting for a receiver turn.
- Apply a delivered outbox report before retiring it; retry local projection without resending. Preserve ruling-successor outcomes on the same task and publish `hw next`'s report generation before delivery.
- Wakes launch the exact claimed step even if goals share a brief. Historical reviews cannot consume build approvals; migration retains confirmed legacy approvals from Owed entries and bound verdicts.
- Pi retries an interrupted authority notice until display. `ledger work wait` can park a dispatch until a specific local install is recorded, then make it ready without a message.
- An admitted fix-round dispatch (`round_of:`) closes the parent family's reported panes; `hw revive` reopens them.
- A review whose report delivery is uncertain still applies its verdict to the build's lease.
- Personal Pi executors using DeepSeek Flash can delegate to `cheap-explorer` on its configured OpenAI tier without widening the child model allowlist.
- Pi’s exploration reminder is optional, appears only when a usable explorer is available and the task permits delegation, and tells the executor to keep reading inline if exploration fails.
- Personal Pi executors no longer abort guarded foreground subagents before their first turn.
- Removed vertical terminal padding from Foreman looks D and G so the PTY grid fills the pane to within one row, like look C.
- The sidebar names any Claude model (`claude-opus-5-6` reads `Opus 5.6`), and shows the running model of an app executor whose dispatch never proved admission, read from its current session.
- The cockpit no longer shows an escalation whose step is already resolved in the migrated obligations book.
- A pi executor closes by itself after its report, also when the brainer was busy, after a ruling, and when the confirmation comes late. Later input, a queued prompt or a draft still keeps it open.
- `hw outbox flush` no longer takes a Claude running inside a pi brainer's terminal as proof that the brainer got the report.
- Pi reports no longer mistake unrelated turns for delivery. Offline fixtures exercise receiver-owned ruling admission and incarnation-bound close recovery.
- Pi executors show background jobs in the footer and open the same `/jobs` view as personal brainers, so job status and stop controls no longer reach the model.
- Settle confirmed Claude outbox receipts after both flush contention and sender exit. Close-only retries no longer rewrite settled task state or repeat the report audit.
- Publish owned reports only after their queue marker is ready, require a Pi receipt adapter before sending, and dispatch the review only after publication.
- Keep Pi reports filed while a ruling is in flight on the successor envelope, and restore the brainer’s receipt listener when its temporary directory is swept.
- Owned Pi reports reject non-UTF-8 summaries before queuing, so JSON encoding cannot change a report before the receiver records it.
- Personal Pi revive restores DeepSeek Flash only for runs originally dispatched with that model, which requires an explicit brief opt-in.
- Make the tests review rubric discoverable by Pi without changing its review criteria or integrity checks.
- Pi’s `/jobs` list now shows the same short job ID as its stop confirmation, so jobs with identical titles can be told apart in wide and narrow terminals.
- A blocked report that the stop hook files while `hw ruling` is being delivered is answered by that ruling, so a Claude executor's final report is accepted again.
- The marker files of a run are no longer created writable by group and others.
- Late Pi replies now clear the confirmed ask and its stale turn state without clearing a replacement ask.
- Reports deferred across Pi settlement now record a fresh input identity only when they enter the session.
- Pi executors no longer trigger a stall alert while the background shell they are waiting for is still alive, including when it is queued for a test worker. A vanished shell without a follow-up turn still triggers an alert.
- `channel-send --report` to a Pi executor confirms delivery from the on-disk receipt, even in fresh sessions. Late confirmed answers clear their original reply holds; undelivered offers no longer invalidate close proof.
- Pi turn close after the bounded attempts sends brain-setup a notification (lane, item, what stays open, that the lane keeps working) with no question or pause; `hw status` no longer lists a delivered notice as waiting on the operator.
- Pi brainers latch an explicit OK refusal for the whole unsettled run, cleared at final settle or abort; a refused OK is not refused again after a reminder, fresh prompts are guarded, `Checked:` passes, money-expense is not refused.
- `hw status` counts a live hc terminal address (such as a lane's brainer pane) as live when explaining an orphan, while a finished terminal still reads as gone.
- Personal Pi brainers revisit each escalated item generation once. If still escalated, Pi shows a closed question and reports it to the setup brainer (except from setup itself). `hw status` shows the item waiting only after delivery.
- Pi resumes an unrun continuation after restart without repeating its prompt. Setup reports with receipts are not resent. Reports without receipts retry with a visible key, so Claude can recognize a duplicate after an interrupted send.
- Pi turn close no longer counts a tool response as the end of an escalated continuation. It resumes an interrupted continuation and, after three failed attempts across reopens, stops retrying and sends the existing notice to brain-setup.
- Enforced `turn_close` lists unacted approvals, including older reviews and `next: none` builds. A delivered follow-up on a linked base or task clears the approval even if it later reports blocked. Otherwise, an authorized revocation is required.
- Foreman immediately escalates due turn-close work unless its declaration cites a live ledger order containing the matching `hold:<assignment/item>` token. A new order reopens work marked `human`, including after upgrading an older mark.
- A due wake or reservation can only be cleared by a linked dispatch or a live order containing `revoke:<assignment/item>`. Unreadable ledgers preserve holds and report an unavailable check without escalating.
- When Pi exhausts its two turn-close continuations, due reservations and approved reviews stay open and appear in the cockpit attention queue. Only a linked admitted dispatch or a referenced revocation clears the escalation.
- Cutting a release no longer refuses a public `main` that has commits on top of its last release: it lists them and keeps `main` as the parent of the new release commit.

16 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.7.1...v1.8.0-rc.1)).

<!-- internal changes (counted, not listed):
  - The s6 diagnostics now ignore unrelated zombie processes and refuse to link a running gateway to service scripts that changed during collection.
  - Active service diagnostics no longer count confirmed zombies against the live process budget or report a match when an installed script is replaced during validation.
  - Active service diagnostics report a match only when two observations agree on the process tree and service files. Unreadable live commands or service files, and changes observed during collection, prevent correlation.
  - Successful active-service correlations now show their UTC observation window. Changes after a pathname's final stat are outside the guarantee.
  - Active-service correlation now rechecks skipped paths without following symlinks or reading across mount boundaries, and refuses to report an observation window if the host clock moves backward.
  - Active-service reports preserve eligible hashes and correlation when an optional inventory root is a stable symlink, without following the link.
  - Add read-only image build evidence and active service correlation to the container operations tool, without exposing raw build commands or service scripts.
  - Added a read-only container provenance report that projects image, startup and PID 1 metadata on the host without transferring the container environment or mount list.
  - The lane's container operations tool reaches a second container and its root with the same guards, and creates or attaches the private `fat-otlp-private` network.
  - The lane's infra specialist lists both containers, the private network and every verb the operations tool accepts.
  - `eval-focal f10 --runs 1` runs the pinned synthetic focal evaluation with an explicitly provisioned cross-process USD 1 reservation ledger and closed report categories only.
  - The lane's container operations tool can detach its container from the private network, so a connected container can be recreated.
  - Network attachment verifies the private network is internal on the host and binds the run or connect to its inspected identity.
  - `recreate` accepts only the deploy-spec topology; other sets refuse before stop/rm with remove/rename recovery, and a mismatched replacement withholds verify and never lets a retry adopt it.
  - Docker `--network` is read only from parsed flags before the image, duplicate flags are refused, and an image command mentioning it passes unchanged.
  - The setup lane’s three-build limit for dispatch and re-tasking, and its count in `hw status`. Machine-wide dispatch limits and the setup brief’s `kills:` requirement still apply.
-->

## [1.7.1] — 2026-12-17

foreman 1.7.1 makes one verification per change the rule: the train push is the only full suite, merges reuse its verdict, and the extra runs, loops and waits around it are gone.

- **One suite per change.** `setup/merge-task` reuses the train push's green verdict of the same tree, reports no longer start a speculative suite, and a job that is red in the suite but green alone is quarantined instead of blocking the push.
- **Reviews ask for defects, not paperwork.** A missing fragment or wording is a note. A build that owes its review dispatches it before reporting, reviews follow the branch a run actually pushed, and a UI-QA reviewer can start on a seeded database.
- **Alerts state the fact.** Stall alerts, STALE lines and refused dispatches print what hw measured instead of "look at the pane", and an unconfirmed send is followed up once with whether it landed.
- **Cleanup that does not cut other work.** `hw reap` stops only foreman's orphan containers and leaves everything else running, removes old detached scratch worktrees, and a hung `docker` shim no longer stalls `hw done`.
- **The cockpit shows the real model.** Personal and Work show readable model names with the full ID on hover, keep verified badges through missed reads, and refuse actions on a replaced executor.
- **Smaller pieces.** The retro loop is gone (a retro runs when you ask), the setup lane takes at most three builds at once, and `hw secret trash` lets an agent remove a revoked key.

### Added
- `hw train push` removes the lane ledger's Owed items tagged `task:<name>` for every task it lands, and prints each one.
- `ledger show` and the SessionStart hook mark an Owed item past its expiry `EXPIRED`.
- `pipeline-stages.py <days> --rows` prints one TSV line per task with its hours in each pipeline stage.
- `hw secret trash <item>` sends an item of the Bitwarden folder `agents` (or an `agents/<lane>` subfolder) to the trash, restorable for 30 days, so an agent can remove a revoked key without opening `bw` to itself.
- The toolchain's own lane takes at most 3 builds at once (reviews are not counted): the dispatch or re-task that would be a 4th is refused naming the three, and `hw status` shows the count. `--ignore-load` does not lift it.

### Changed
- Personal and Work Agents rows use readable model names and show the full model ID on hover, including on the compact rail. Claude brainers show the model reported by their own statusline when the live session can be verified.
- An unconfirmed send (channel-send exit 5) is now followed up: the sender's terminal is told once whether it landed (HH:MM) or not after 30 minutes.
- `hw reap --apply` removes an orphan container only on a closed run's `hw.run` label; one known by a gone directory is stopped, never removed. Containers that are not foreman's are named and left running.
- `setup/test-hw` no longer re-measures stale dependency rows after a green gate, so landing a batch never moves main.
- `ledger add owed` now needs a `task:<name>` token in the text or `--expires YYYY-MM-DD`; a bare item is refused.
- `setup/merge-task` runs no suite of its own: it reuses the green full verdict of an identical tree (the train push's) and refuses a tree with none, main unmoved.
- `setup/test-hw` refuses the whole fast gate inside an hw task (`HW_TASK`): exit 2 before any subject runs, naming the touched form. The train push is the one full-suite verification of a change.
- `hw reap` lists a clean detached `hwscratch-*` worktree as safe, and `--apply` removes it.
- A review no longer sends a build back for paperwork alone: a missing changelog fragment, unpasted output or wording is a note.
- A build brief of that lane must say what it kills (`kills: product: …`, `feature: …` or `red: …`) or the dispatch is refused. Fix rounds, reviews, investigations and other lanes are unaffected.
- `hw train push`: a job red in the suite but green re-run alone on the same tree is quarantined in the flaky ledger and no longer blocks or ejects; `--cold` still blocks on it.
- Stall alerts, `hw status` STALE lines, handback-ceiling alerts, refused dispatches and stale-base warnings now print the state hw computed (pids, heavy queue place, last tool call, guard refusals, screen) instead of "it may be… look"; unreadable facts say what failed.

### Removed
- The daily retro batch, the pending-retro queue, the owed-retro line in `hw status` and `hw retro-done` are gone; a retro runs only when you ask for one with the `retro` skill.
- A report no longer starts a speculative full suite (`<lane>-spec` heavy job); the train push is the one verification of a change.

### Fixed
- Hide stale Claude badges immediately when the bound session record changes. Recover after watch failures, recheck the live terminal on refresh, and ignore unrelated session files.
- The Herdr cockpit refuses Rule on a replaced executor and binds queued rulings to the snapshot’s run and task number.
- The sidebar keeps verified model badges through capped heartbeats. Personal and Work keep their last scoped views during project-map errors, disable actions until scope is verified, and ignore superseded reads.
- The cockpit no longer exposes unscoped omission counts in either tab.
- Pi brainers start the cockpit heartbeat. Personal and Work isolate rows and actions; missed reads preserve verified models for the same run. Stale rows show their last update and offer no task actions.
- hc route: a payload that reached the receiver's transcript after the first look but before the proof window closed (a brainer mid-/compact) is exit 0, not 5.
- The docker shim no longer execs another copy of itself when two copies are on PATH: `hw done` could wait on `docker ps` for ever.
- `hw reap` keeps a detached `hwscratch-*` worktree until it is 24 h old, as it does a cache tree: a running task may still drive a fresh one with `git -C`, and removing it dropped that task's per-worktree database.
- A build that owes the independent review now dispatches it before its report, and the report says what happened: the reviewer and pane, the load cap it waits for, or why it failed and that it is retried.
- `hw status` lists «review owed, not running» until the build has a review.
- Reviews and `hw done` follow the branch a run pushed when it is not its task branch, such as a re-task pushing `task/x2`.
- `hw review --at <sha>` no longer prefixes `origin/` onto the commit.
- A lane's UI-QA reviewer can now start seeded, with a local login: set `review_seed` and name the credentials file in `qa_note`. A dev server's app URL can follow its `hw` port.
- `hw train add` refuses a branch that carries a commit of a still-ejected task, naming the task and the commit, so the ejected work no longer reaches main through another branch.
- Show a Claude brainer's verified model even when its check outlasts the sidebar's refresh, and never for a process that replaced it while the check was running.

1 internal change not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.7.0...v1.7.1)).

<!-- internal changes (counted, not listed):
  - From 1.7.1 releases are weekly, a stable needs no release candidate, and the release cut prints the eval verdicts without refusing on them.
-->

## [1.7.0] — 2026-12-16

foreman 1.7.0 makes the road from a reviewed build to main shorter and harder to block: a red train sheds only what broke it and recovers on its own, the review is sized by the diff, prose rules become guards, and the stable gate judges each change once.

- **A red push no longer holds everyone.** `hw train push` takes off only the tasks that reach the red job and lands the rest, and its summary names the tasks it could not judge because the job was already red on main. A push that died re-runs once by itself. A hung remote push is cut off after 2 minutes, named, and the lock is released. An approved review lands on the train with no brainer command.
- **The review is decided by the diff.** Sensitive paths force a full review and a small change gets a lean one. A re-check judges only the previous blockers. A fix round is reviewed on the branch it pushed to.
- **Rules that were prose are now guards.** One dispatcher runs every Bash guard in one process. `deny-prose-rules` refuses `sed -i`, recursive `grep` and sweeping commits. A turn that ends asking for an OK is refused once. A brief is linted as it is written.
- **The stable gate judges cohorts, not a window.** A stable is now compared with the previous stable on the tasks and events since that stable. Each one is judged once, weighted by its build time, and the stable is refused only when the difference is significant (permutation test, α = 0.01). The old 14-day table is still printed beside it, as information. See Measured for the comparison with 1.6.0. The causes are measured, and the work on them is under way.
- **Lighter sessions and opt-in Pi continuity.** Audits come from a cache for a faster `hw status`. A brainer or executor first turn drops the tools and skill listings it never uses. A lane's `mcp` field decides which tool sources its brainer and executors load. Personal Pi brainers get a readable footer and guarded background jobs; lanes can opt in to report unfinished work or prompt a live idle session to follow up on a verified wait.
- **Secrets and the cockpit.** `hw secret` reads a lane's own Bitwarden subfolder. The cockpit saves to the vault, says why a save failed, and groups Spaces by org.

Includes everything in [1.7.0-rc.2](#170-rc2--2026-12-12), plus:

### Added
- Personal lanes can opt in to assignment checks at settlement. `HW_CONTINUITY=1` observes without continuing the turn; the default is off. `ledger assign` and `ledger item` use stable IDs independent of the display ledger.
- An owned run can classify a direct HC report with `channel-send --report --outcome done:<task-generation> hc …` (or `blocked:<task-generation>`). This adds no Envelope and does not change delivery; unmarked HC text is not outcome evidence.
- The cockpit shows OpenCode Go beside the Claude accounts: `opencode 5h 7d 30d`, refreshed every 5 min by `bin/opencode-usage-tee`.
- The documentation site now has a guide to opting into personal Pi brainer continuity, using its native tools, and diagnosing or resuming a session without assuming it can restart itself.
- Personal Pi brainers can run guarded background commands with `bash_background`. `/jobs` shows this session’s jobs and can stop a selected running job after confirmation. Completions wake Pi once.
- `hw` supports an opt-in personal Pi profile: OpenAI Luna for bounded exploration, Terra for routine work, and Sol at medium for complex work and review. Native and translated specialists use the same profile, without automatic provider fallback.
- An optional Pi footer extension shows the model, thinking level, live context, branch and extension statuses without cost and cache clutter.
- Pi's optional shell-summary extension shows one muted line per successful Bash call. Ctrl+O restores native details; failures stay visible. Load with `pi -e /absolute/path/to/setup/pi/shell-summary.ts`, or append the same `-e` to a `-ne` launcher alongside its adapter.
- Allow a configured Pi brainer to select an existing MCP server without enabling it for its executors.
- A train task ejected for being red alone gets its red jobs, failing lines and log path as its next task, reviving a closed pane; the brainer gets one line.
- A lane's `review_model` in projects.json sets the model of its reviewers, `--auto` included; `--model` still wins, and `hw review --dry-run` says where the model came from.
- A lane can give its personal Pi brainer a `turn_close` tool with `turn_close: observe|enforce` in `projects.json`; absent is off.
- Under `enforce`, a turn that declares nothing, or leaves open work, gets one more turn: at most two per input. What stays unresolved is shown in the footer.
- An idle Pi brainer wakes once when a declared wait expires or a run ends unreported. A wait can name another lane's verified run.

### Changed
- The sidebar's Personal / Work tabs now filter the Agents list too, in every view: only the agents of the chosen tab's spaces are listed. The second tab is labelled Work. ([herdr-app](herdr-app/README.md))
- The lane field `plugins` (1.7.0-rc.2) is replaced by the lane's `mcp` map. A tool source mapped to `brainer` is kept for the brainer alone, and a plugin source the lane does not name is hidden from its brainer.
- An executor loads a tool source (a Claude plugin or an MCP server) only when its lane's `mcp` map in `projects.json` names it. A brainer is affected only by the plugins it hides.
- An executor whose lane keeps a tool source that can reach a person (send a message, place a call) cannot use those tools unless the lane maps the source to `send`.
- A change to `setup/heavy`, `bin/suite-gate` or five other runner files that decide no verdict now reruns their readers instead of the whole suite.
- A `setup/tests/_common.sh` change that only touches helper functions now reruns the subjects that reach them; a top-level change still runs everything.
- The gate an executor runs now records itself in the run receipt, so a reviewer skips re-running a gate the builder already ran green on the same clean tree.
- The stable release gate now judges each task and event once, against what shipped before, and refuses only a significant regression past 10% that misses its target.
- `hw train push`, when red, re-runs the red jobs on the base plus each reaching task alone, and ejects only tasks red alone (all, if every one is green alone). Jobs red on the base eject nobody.
- `hw train push` runs first the tests its tasks reach, and stops at the first red it can pin on a task, ejecting it at once. A `--cold` push runs to the end.
- The cockpit replaces the Claude personal usage row with a link to ChatGPT’s usage page. The link opens only on click; live ChatGPT percentages are unavailable. Default and OpenCode usage rows are unchanged.
- The cockpit shows ChatGPT usage from the signed-in Codex account, while retaining the usage-page link. Missing windows are shown as dashes and old readings are marked stale.
- Cockpit queue: report and blocked rows give the summary the full row width (buttons sit under it), show long commit ids as 7 characters, and mute past reviews so the actionable blocker stands out.
- The cockpit has one state writer per machine instead of one per brainer: each `cockpit-state --bind-pane` start registers its brainer and the running writer serves it.
- The shared writer waits once per beat, for every brainer together, for the context reads of the panes it serves: a pane that does not answer keeps its last context and no longer holds up the other brainers' files.
- `done-invoker` accepts a report that names no `#id` when its findings are saved under `<lane>/<task>/findings`, and appends their ids to the report.
- `setup/heavy --short`: a job killed at the cap (124) is re-run once in a normal slot, exiting with that run's code. Other failures are not re-run; `HW_HEAVY_SHORT_NO_REQUEUE=1` keeps the 124.
- Personal Pi executor sessions, including revived sessions, use the readable footer and compact shell display already used by personal Pi brainers.
- Personal Pi brainers start with Astra at low thinking, while resumed sessions keep their selections.
- Personal Pi brainers start with the compact shell summary and readable footer. New sessions default to Astra; resumed sessions keep their saved model. Work launches are unchanged.
- Manual and automatic reviews on personal Pi lanes default to GPT‑6.2 Sol with medium thinking. They no longer inherit Claude account settings, and must prove required review skills from the Pi transcript.
- A lane with `review_qa: staging` gets no `qa` piece in its reviews, so a review of it no longer owes a `qa-tester` call it cannot make against localhost.
- The tool sources a lane's `mcp` line can name are declared in `projects.json` under `tool_sources`; a lane naming an undeclared one is refused ([REFERENCE](docs/REFERENCE.md#customizing-a-lane-projectsjson)).
- `HW_CONTINUITY=enforce` in the environment selects nothing by itself: the lane needs `turn_close: enforce`.
- `hw train push`: when every task reaching a red job is green alone, the tip is verified once more before anything is ejected. Green lands the train; red again ejects them all.

### Fixed
- `hw status` and `hw train status` now show an auto-land push that failed without holding the train, with its exit code and log path.
- Executors are told to run one focused Go test in the short lane, so it no longer waits behind a full suite.
- Claude executors no longer get the `Monitor` tool, which their guard almost always refused.
- The executor prompt shows `done-invoker --check` with its paragraph, and a retro brief names where transcripts are.
- `setup/heavy --wait-idle` no longer waits on a lock with a dead, missing (over a minute) or already-reported owner, and says why.
- `TestStallWatch` no longer fails on a loaded machine: it rewrites its stubs atomically and waits for the watcher's reads instead of fixed delays.
- A test subject that aborts on an unbound variable (or another error bash 3.2 reports as rc 0) is now red, also when it sets its own EXIT trap.
- `hw train push`: when some reaching tasks are base red, the eject summary counts them apart instead of claiming every task is green alone.
- `hw train push` no longer hangs on an unresponsive remote: each push times out after two minutes, names the remote, and keeps main landed.
- A `simplest:` line in a brief may start with a flag such as `--wait-idle`; a line with no change before `rejected:` is still refused.
- Cockpit queue: a long queue scrolls with the rows list, so its last rows and their actions are reachable.
- Personal Pi replays a due goal settlement after a restart if its continuation was not recorded, without repeating one already in the session or losing a later due child behind an unacknowledged earlier claim.
- Personal Pi brainers keep explicitly registered goals visible when only child work is completed or blocked. A verified wait, a whole-goal blocker, or explicit completion can account for the goal.
- Repeated failure to verify a linked run is shown separately from exit or delivery. This diagnostic does not by itself wake the brainer or redispatch work.
- Configured personal Pi brainers now surface their reported-but-open executors even without assignments; `none` does not clear them. Turn close supports one evidence-backed hold per report and rechecks it at expiry. It never closes panes or reaps worktrees.
- Personal Pi keeps failed-close reports from legacy executors visible without waking the brainer again after the bounded hold; a new report or newly recorded adapter PID reopens reconciliation, not permission to close.
- Retained blocked reports refresh ruling availability after reporting finishes, without offering a ruling to a pane scheduled to close. The container hold and the lane ledger update run together instead of delaying readiness one after the other.
- If a blocked report cannot close after a lease failure, its manual recovery command preserves `--blocked`.
- Opted-in personal Pi brainers now receive Claude user policy and their personal memory index. The index is preference data, not permissions. Work, executor and child prompts do not receive these additions.
- `hw done` protects later aborted prompts and drafts in Pi. On herdr-core it checks the resolved executor immediately before killing it and refuses unknown destinations or editor state. The check and kill are not atomic.
- If a Pi terminal disappears before close, `hw done` reports it already gone only after a second empty listing.
- Personal Pi brainers see approved lane skills and read-only specialists. Personal executors use the selected checkout’s skills and rules without inheriting unrelated policy; missing required account or shared rules stop the session.
- Route app-verified local relative terminal file links to Foreman Files as well as absolute paths and file URIs.
- A pi executor on the `go` roster no longer dies at launch with `env: pi: No such file or directory`: hw starts pi by its resolved path on every roster.
- `done-invoker` delivers from task 10 and up: a `t10`…`t19` task directory is no longer refused as "not a run root".
- Personal Pi brainers now load their lane's declared MCP servers and plugins from the selected account. Executors don't inherit them; context7 and the labeled Engram proxy are unchanged.
- The ChatGPT usage row omits the five-hour window when no five-hour data is available.
- Pi Jobs follow the lane's declared account, not an inherited personal configuration.
- Pi executors can close after the turn that delivered their report. `hw done` still refuses when a later input or an active conversation is detected.
- Personal Pi sessions accept prompts again after `/new`, `/resume`, and `/fork` without giving child sessions control of executor state.
- `/reload` keeps a manually selected personal Pi model if it is still registered and has configured authentication. Launch and revive still require the exact requested model; no fallback is used.
- Native Pi in the Personal setup brainer now offers the approved `brain-explorer` with guarded read-only tools, the Personal model mapping, and fresh-only launches (including grouped requests). It warns when the specialist cannot be registered instead of silently omitting it.
- The Agents sidebar shows the selected model for Pi brainers and follows Pi executor model changes, even before the next turn. The compact rail exposes the model on hover.
- `hw reap`: a detached tree a run left under its own TMPDIR is no longer expired as a cache tree. Only hw's own trees there (`hw-golden-*`, `hw-label-base.*`, `merge-task-verify.*`) and anything under `<cache>/hw` expire.
- Read-only production tools now select the backend by its exact application UUID instead of an obsolete numeric ID.
- `hw status` no longer paints a working pane STALLED, and `bin/stall-watch` re-arms instead of alerting while the pane's agent state is working: a long turn after a ruling is work, not a stall.
- A personal Pi brainer says when its global policy is missing, empty, oversized or unsafe. Who receives the policy is unchanged.
- Assignment checks re-arm once for an added item, a return from `human` to `open` and an expired `wait`. Observing no longer spends the question enforcement needs.

### Security

## [1.7.0-rc.2] — 2026-12-12

### Added
- Lane field `plugins` (projects.json): the optional plugins a lane keeps in its brainer's first turn (today `elevenlabs`). One not listed is hidden from that lane's brainer (about 16k tokens).
- Writing a brief in `<lane>/briefs/` now shows, in the same turn, the refusals `hw <lane> <task>` would print for what the brief alone decides (`simplest:`, top tier, `review:`, `## Verification`, `secrets:`). `hw-core brief-lint` runs it by hand.
- A Bash guard, `deny-prose-rules`, refuses `sed -i`, recursive `grep`, name-searching `find`, and in a shared checkout `git add -A` and `git commit`, naming the alternative. Re-run `setup/install/install-guard-dispatcher.sh`.
- A brainer's Stop hook refuses once a turn that ends asking the operator for an OK; answer from the ledger's orders, or ask one closed question ending `Checked: <orders>`.
- The Spaces sidebar has one tab per lane `org` (from `projects.json`), each listing only that org's spaces; the choice is kept across restarts and a space selected from elsewhere opens its tab. ([herdr-app](herdr-app/README.md))
- An approved review lands its build on the lane's train and starts the push with no brainer command; a red push holds the train and tells the brainer, and a green push clears the hold.
- Save to vault, Herdr cockpit only (the Claude mod has no terminal sheet): a header button opens `hw secret save`, which asks the Bitwarden item, then the value with no echo, and stores it like `put`. Agents cannot run it.
- `setup/evals/pipeline-stages` reads the train's `setup.events`: new metrics `review_report_to_train_add` and `add_to_push_start`, and `train_suite` and `total_to_main` use the event times where a task has them.
- `hw secret` resolves an item in the lane's own Bitwarden subfolder `agents/<lane>` as well as in `agents`; the same name in both is refused as ambiguous, and `put` writes to the lane's subfolder when it exists. ([INSTALL](docs/INSTALL.md#bitwarden))
- `hw secret move <item> <lane>` re-files an item of the Bitwarden folder `agents` into `agents/<lane>`, creating the folder; `put` now creates it too when missing. ([INSTALL](docs/INSTALL.md#bitwarden))
- An executor now sees a `[hw clock]` line between tool calls: minutes since dispatch, lease left and 5-hour bar when known. Every 10 minutes, and on every call near a limit. Claude Code, Antigravity and pi.
- A pi executor now sees the `[hw clock]` line too (elapsed, lease, 5-hour bar; every 10 minutes, every call near a limit): the adapter appends the post-tool hook text to the tool result.
- Lane key `review_seed`: a command run in a reviewer's worktree after the lane provisions its database, so the reviewer's QA finds data; failure is printed, the review goes on. No lane ships a value: each lane sets its own.
- Every gate run leaves one row in `~/.cache/hw/waits.log` with its queue, full-suite-turn and suite-slot waits, who it sat behind and for how long, load1/swap at start and frozen seconds; `setup/evals/waits.sh` prints wait/(wait+run) per day and cause.
- `HW_HEAVY_WHEN_IDLE=stop` makes `setup/heavy` end a job when the console becomes active, exiting 75, instead of pausing it.

### Changed
- A claude brainer's first turn no longer pays for tools no brainer uses: every `brain` launch denies `Workflow`, `ScheduleWakeup`, `SendFeedback`, `ReportFindings` and `ShareOnboardingGuide` (about 4.6k tokens). `Artifact` stays.
- Save to vault reads plainly: «Vault: a password or token», short prompts, «Saved <item> to the vault.» on success, and every failure in words with what to try.
- `setup/release/cut` runs its gates on a private worktree of `--ref`: another lane's uncommitted files no longer fail the candidate gate, but an uncommitted change to a file the cut ships still does.
- `setup/release/cut VERSION --dry-run` also says whether the candidate gate and the cold full-suite verdict would fail, in seconds, writing nothing.
- `hw next <lane> <task>` re-tasks the task's one live executor and prints the pane it chose; `channel-send <pane> "<msg>"` works without a transport word.
- `hw status` is faster with many panes open: it reads the open terminals side by side instead of one after another.
- `hw status` answers faster: its two engram audits are read from a cache they renew beside it, and the app's terminals and the browsers are read beside herdr.
- `hw train add` (and auto-land) runs the golden-comparing subjects a build's diff reaches, merged on main's tip, and refuses a stale golden by name, adding nothing. A subject red on main alone does not hold the build.
- Every Bash guard now runs in one process (`setup/guards/guard-dispatcher.py`) instead of one Python start per guard: about 0.09 s of CPU per Bash call instead of 0.32 s.
- `setup/install/install-guard-dispatcher.sh` replaces the six per-guard installers: it copies every guard and registers the one dispatcher entry in each account's `settings.json`.
- The executor prompt says when delegating pays instead of ordering it, and its ask, Judgment Day and browser-QA rules give a condition and a reason instead of capital-letter orders.
- A Claude executor's first turn no longer lists the cowork plugin's skills nor 11 claude.ai skills no executor used; one settings file in the run directory hides them. The elevenlabs plugin stays on.
- `ledger add` over the 4096-byte soft cap now lands with a warning that says how many bytes are re-injected each session; it is refused only past 32768 bytes (it was 8192).
- A clean rebase of an approved head carries the approval: done-invoker sends no new review and `hw done` offers the merge.
- A fix round of up to 40 code-only lines after an approve is not sent: close it with `hw done --accept-review "<why>"` (now allowed there), or run `hw review`.
- A diff with no code (docs, changelog fragments, briefs) owes no review and starts no speculative suite; `hw done` closes it without `--accept-review`.
- The reviewer is told not to rerun a gate already green on the head's tree: it runs only the tests the diff reaches.
- A diff in a guard, hook, secret, auth, send or install path is always a full review.
- `hw review --auto` is done-invoker's call (`--dry-run` only says whether a reviewer is owed). A review launch no longer waits for the load1 cap; memguard still holds it.
- On a train lane, a build's full suite runs while it is reviewed, so an approve whose tree it verified lands with no second suite. ([HOW-TO](docs/HOW-TO.md#review-a-build))
- A build gets two fix rounds: a third `changes-needed` dispatches no fix and shows as ESCALATED in `hw status` with its open blockers until you rule. ([HOW-TO](docs/HOW-TO.md#review-a-build))
- `verify-for-push` runs nothing for a tree that differs from a verified one only in lane documentation.
- A reviewer's blocker is now an unmet `## Done when` line or a defect the diff introduces with a concrete failing input; everything else is a `should` or `follow-up` and never changes the verdict.
- A re-check judges only the previous blockers and those its fix introduced.
- The review cap's refusal names the open blockers and sends them to the brainer before `--lift-cap`.
- `hw train push` takes off the train only the tasks whose diff reaches a red job, verifies the rest again and lands it; an ejected task shows in `hw train status` until added again.
- `hw train push` verifies each push against the one before it, so a push runs only the subjects and Go partitions its own diff reaches.

### Fixed
- The cockpit's Give, Look and Save to vault dialogs now close on a click outside them and end their terminal; the row says «cancelled», not a failure.
- The cockpit's Save to vault (and Give / Look) now says why a save failed (locked vault and how to unlock it, item already exists) instead of «vault-put exited 1»; its header hint no longer truncates.
- A train push that died without a verdict (a reboot, a kill) now re-runs by itself within a minute, once; a second death is owed in the lane ledger instead of looping.
- `release-pipeline.cut_attempts_failed` counts the cut attempts of the `--days` window, like its neighbours (it counted every attempt since 1.0, so an old failure never left it); the since-1.0 total stays on the human report, as `old → new`.
- `pipeline-stages.main_to_release` counts a task on main that no release has taken yet up to now (its wait so far) instead of dropping it, so the metric worsens the longer a release waits; the report prints `old → new`.
- `dispatch-friction.refusals` (and its per-family percentages) no longer count the refusal of a `--help` or `--dry-run`/`-n` invocation as a refusal of a real attempt; the report prints `old → new`.
- `done-invoker` queues a report for a brainer stuck on a permission or auth dialog instead of failing, tells the executor to end its turn, and delivers it once the dialog is answered.
- `hw review` of a fix round that pushed to its base branch (`round_of:` + `base:`, no `origin/task/<round>`) reviews the tip of `origin/<base>` and records `review_head`/`review_tier` in the round's receipt; with neither ref it names both.
- `hw train status` and `hw status` name a train push that died without a verdict («push <sha> started HH:MM died, no verdict») and show how long a HELD train has stood; the next `hw train push` runs it again.
- The detached auto-land push makes its TMPDIR beside `hw-run-tmp` instead of inside it, so `hw reap` no longer reads the suite's «outside the cache» fixtures as cache and the push stops going red.
- An executor's per-run `TMPDIR` is now a short real path (`/private/tmp/hw-run-tmp/<run>`), so unix sockets under it fit the 103-character limit.
- `go-test-core.sh --affected --run` inside an executor runs the focused tests of the changed test files instead of exiting 75 over the budget.
- The PR-attribution guard expands `$VAR` and `~` in a `--body-file` path, so a footer in `--body-file $HW_ARTIFACTS/pr-body.md` is refused.
- `hw` refuses at dispatch a `kind: build` brief sent with `--worktree none`, and names `--worktree new`.
- `hw train push` (and so auto-land) now pushes the landed main to every remote and prints one line per remote; a remote that refuses is named and never holds the train.
- After `done`, for a subagent, a non-executor or another session, the post-tool hook parks `clock-due` ahead, so `bin/hw-stop-hook.sh` stops starting hw-core on every tool call; `hw next` clears it for the next task.
- The resume after `--blocked` clears the parked `clock-due`; a subagent's hold never moves a due already ahead, replaces a near-limit 0, or passes the lease edge.
- A build's independent review now starts even when its report reaches a closed brainer (queued) or its delivery is uncertain; before, the promised reviewer never launched.
- A pi executor no longer loses a queued ruling when the post-tool hook is cut short: it is recorded delivered only once its text is in the tool result.
- A pi executor shows the 5-hour bar only when it runs on Claude, and no longer starts `hw-core` on every tool call for another provider's quota.
- `hw reap` now retires the loose work dirs of repoless lanes by `artifact_retention_days`, as it does for every lane with a checkout. It used to skip them, so their dirs piled up for good.
- `setup/measure/go-test-deps.py` removes its work directory in `~/.cache` when it is stopped by TERM or HUP, and removes older leftovers (over 2 days) at the next start.
- The status line's transcript tails in `~/.cache/hw/statusline-tail` are rotated: a tail untouched for over 2 days is removed when a new one is cut.
- `hw status` no longer counts the files of a work dir whose task reported more than `artifact_retention_days` ago: its row says `past retention` (reap retires it) instead of walking tens of thousands of files.
- A reviewer's browser profile is one variable under both names: hw now exports `AGENT_BROWSER_PROFILE` with the same path as `HW_BROWSER_PROFILE`, so a lane's QA preflight and its browser harness no longer log in and open different profiles.
- `hw train push` lands without a second suite run when main moved during the suite only by lane documentation, such as briefs committed at dispatch.
- `hw status` scans outboxes faster: below the third level it only looks for a `.hw` instead of listing every worktree directory, and task artifacts are counted side by side at any depth.
- The eval `hw-latency` also prints `.min` per verb (the fastest run is what the code costs); the release gate still judges `hw-latency.status-full.p50`, which every saved stable carries.
- The exported hw-core builds again: `review_seed`'s lookup lived in a file the export leaves out.

2 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.7.0-rc.1...v1.7.0-rc.2)).

<!-- internal changes (counted, not listed):
  - The mutant-schema tests cap their concurrent execs at the smaller of the CPU count and 16, so a burst of forks no longer wedges macOS's syspolicyd.
  - An idle Mac runs the cold full suite of an unverified main; `setup/evals/escapes.sh` counts the reds it finds that the train had passed.
-->

## [1.7.0-rc.1] — 2026-12-09

foreman 1.7.0-rc.1 shortens the road from a reviewed build to main: the train checks what it carries, panes close on the review's verdict, and the cut measures itself.

- **The train only carries approved work.** `hw train add` refuses a build whose review did not approve its head, names the `hw review` that fixes it, and every train verb leaves an event line.
- **Panes end with the verdict.** A reviewer closes after its report; `approve` closes the reviewed builder, `changes-needed` keeps it 60 minutes for the fix round; the automatic review waits for the load cap instead of staying undispatched.
- **The cut saves its evals.** `setup/release/cut` runs the evals, compares them with the previous stable and refuses a stable whose v2 target is over 10% worse.
- **Fewer refusals that cost a turn.** `hw next` refuses a brief the pane already runs at once and restarts the dev server when the head changes; `ask-invoker` says how much to cut; the brain guard accepts globs of the executor's own files and `agent-browser`.
- **Lanes adapt to hw.** A lane names the brain programs its executors run in its own `guard-programs.txt`; the shipped list names no lane.
- **One compile, not one per partition.** `go-test-core.sh +a,b` builds core's test binary once; `--ignore-load` no longer lifts a full memguard.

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

## [1.6.0] — 2026-12-08

foreman 1.6.0 is the efficiency release: hw answers faster, the gates spend less, a red is a defect rather than noise, and a brainer is no longer tied to one vendor.

- **The cold release gate in 38 minutes.** The full, uncached pre-cut suite (11,910 tests) passed in 2,296 s on the 1.6.0 candidate; on 2026-12-01 its p50 was 166 minutes. A red re-run repeats only the reds, and its verdict is reused by tree.
- **`hw status` in well under a second per lane.** Label reads, file walks, the engram count and brief-archive reads were cut with byte-identical output (`hw status setup` p50 1,023 → 484 ms), and a task in a shared checkout is listed once.
- **Fewer false reds.** Early-quitting readers, macOS's temp cleaner, empty Go sub-packages and whole-tree copies no longer fail or slow a gate; a fixture edit no longer runs the whole suite.
- **Any vendor can be the brainer.** `brain <lane> --agent antigravity` opens a Gemini brainer with the same ledger, write guard and handback refusal as a Claude one, and antigravity executors carry the lane's skills and guard.
- **Measured, not guessed.** `HW_TRACE`, the hw-latency and pipeline-stages evals, and a `## Measured` section in these notes compare 1.6.0 against its baseline.
- **Less code to carry.** Duplicate test harnesses, mutant drivers, fixtures and date parsers were merged and dead functions removed, with no behaviour change.

Includes everything in [1.6.0-rc.3](#160-rc3--2026-12-05), plus:

### Upgrade notes
- Replace `qa_target: true` in `projects.json` with `qa_note` naming how your lane's QA uses the URL (for example "pass it to the qa-tester").

### Added
- `waits.log` in the heavy dir: one line per heavy job (queue wait, run, why it waited) from `setup/heavy`, and one `refuse`/`launch` line per dispatch from the load gate. Trimmed at 30 days; `heavy.log` unchanged.
- `setup/evals/waits.sh --days N`: waits per lane and cause, and each refusal's minutes to its next launch.
- `hw <lane> <task> --wait[=MIN]`: when the load cap would refuse a launch, hold up to MIN minutes (default 60), re-reading the same gate every 30 s, and launch once it clears. `hw review` takes it too; not with `--ignore-load`.
- A new `-marketing` lane (`hw <lane> <task>`): a plain git worktree of its own checkout on the personal account, no database, no dependencies. Every lane guards its checkout.
- A task that reported stops its Docker containers (never removes them) and `hw next` or a ruling starts them again; `hw status` names one still running for a finished task.
- The website docs page explains how foreman improves itself: capture, decide, enforce and measure.
- `brain <lane> --agent antigravity` opens an agy brainer on the herdr app with a Claude brainer's ledger, write guard and handback refusal; `--resume` and `brain relaunch` resume it. It runs on the top listed slug, not the cheapest.
- An antigravity executor's plugin carries the lane's skills, the brief's `skills:` and `cheap-explorer` (manifest: REGISTERED); the brainer's carries the lane's and brain's skills and agents. agy reads no `.claude/skills`.
- `qa-planner`, a vendored plugin (softaworks/agent-toolkit `qa-test-planner`, MIT, pinned at 3027f20): a brief loads it with `plugins: [qa-planner]` to write test plans and expected results before a QA walk. Markdown only; its interactive scripts are left out.

### Changed
- A lane's `qa_target: true` is now `qa_note`, a string: the text after the QA target URL in the executor's prompt. Without it the prompt carries no QA target line. ([REFERENCE](docs/REFERENCE.md#customizing-a-lane-projectsjson))
- A setup review's worktree is cut sparse (no contract goldens, no other lane's briefs). A runner widens it only once it runs something that reads them; a bare `go test` in `core/` runs `setup/sparse-widen` first.
- `go-test-core.sh --affected` names one case job for `c843` or `c848` when only a `contract-hw/golden*` case moved, and the fast gate runs just those cases. Other changes, the full and incremental gates and the release cut run the whole corpus.
- A Go test partition other than `rest` and `rest-N` runs `go test .` instead of `./...`, so it no longer links and runs six empty sub-package test binaries (about 1 s each). `tests/1014` P06 guards it.
- `hw status <lane>` and `hw briefs archive <lane>` read a lane's brief archive once, not once per brief: `hw status setup` p50 1023 → 484 ms on 867 briefs. Output unchanged.
- `bin/memguard`: memory pressure at warn now holds a dispatch only when load1 reaches the core count (`HW_MEMGUARD_WARN_LOAD`), so stale fseventsd swap no longer blocks a quiet machine. Critical pressure always holds.
- The executor sleep/poll guard opens every refusal with the fix (a `run_in_background` command notifies you when it exits: end the turn), and its Monitor route names `ToolSearch select:Monitor` and the required `description` parameter.
- The FAQ: each question is one short line and each answer one or two short sentences, with every source link kept.
- `--agent antigravity` reads its model roster from `agy models`, cached per agy version. The default is the cheapest `gemini-*` slug listed, and a slug agy dropped is refused at dispatch.
- `hw status` is about 2x faster with stray worktrees: `hc read` no longer drops the read memo (each stray `git status` ran twice), and `memory-audit` keeps its engram part while `engram.db` has not moved. Output unchanged.
- `hw train push --cold`: when main moves during the suite, the retake runs a cold incremental (cache off, no `--full`) instead of a second full suite; the cut still accepts its verdict.

### Deprecated
- A lane's `qa_target` is retired for `qa_note`: a `projects.json` that still carries it loads and the key is ignored, for one release.

### Fixed
- Cockpit looks D and G now show what C shows: the meta line, the subagents fold, the status word, and the warning a report's summary used to hide.
- The "no specialists" line in an executor's prompt no longer names specialists your lane may not have.
- A read-only prod CLI selects its database container by a label that survives a redeploy (the service uuid) instead of a numeric service id that a platform upgrade dropped; its precheck no longer refuses with "the target matched 0 containers".
- The gate's private candidate is no longer made under macOS's `/var/folders/*/T`, whose daily 03:35 cleaner deleted unread files mid-run and aborted a green gate; it is made in the suite's root.
- Editing a fixture or golden under `setup/tests/fixtures/` or `setup/tests/contract-hw/` no longer runs the whole suite: the plan runs the subjects and Go partitions that read it. `_common.sh` and `lib*` still run everything.
- A pane that reported while its background shell ran no longer reads busy for good: the child watch outlives the report and clears the stale claim once the shell is gone. A live shell still holds it.
- A guarded root now matches on a path boundary: a lane checkout named like another root plus a suffix is no longer refused as the shorter root's tree.
- `ledger done` works over the byte cap: a write that shrinks the file is never refused, and a refused `add` names the 3 oldest entries.
- `ledger`: one date tail, read from the end of the line, decides the "3 oldest" in a cap refusal and what expires or retires, so a date inside an entry's own text (`x (2026-01-01) — y`) no longer keys it.
- A review brief for a lane other than the setup lane now names the build brief's own `## Verification` commands instead of `setup/go-test-core.sh`, and its `gh-attach` line has the repo and PR number resolved first and passed literally.
- `review: [qa]` no longer refuses a lane whose `qa-tester` is linked from the brain's `<lane>/.claude/agents/` instead of living in the repo; a lane without a dev server is still refused.
- The website lane's worktrees now link the lane's `agents` and `skills`, as the other brain-specialist lanes do, so a reviewer can reach its `qa-tester`.
- stall-watch no longer alerts while an executor's own `setup/heavy` job is queued behind another's slot: a live `heavy.queue` ticket for the run re-arms the watch. A dead pid or another run's ticket still alerts.
- `hw next` names the mistake when its first argument is a lane (`hw next setup <task>`) or its task text is the bare name of a brief: it takes a PANE, and a re-task passes `--brief <path>`.
- `hw review --model/--effort` work on a re-check: the delta brief always declared `model: opus`, so the dispatch refused it as disagreeing with the flags and built nothing.
- The nested test runner fixture copies only git-tracked files of `setup/`, so a checkout's ignored caches no longer push `131` and `440` past their time limit.
- `hw status` listed a task under every lane that shares its checkout; it now shows under the one lane whose run recorded it as `HW_PROJECT`, or the first lane of the table when none did.
- `hw done` on a `kind: review` task no longer prints `NOT VERIFIED: … no command hw could run`; a build without commands still does.
- An antigravity executor's guard still denies when its hooks reach no verdict, which agy 1.5.25 lets through: `agy_hook.py pre` answers deny inside a budget below the hook's timeout.
- stall-watch no longer alerts on an executor waiting on its own live heavy run; a run that ends or stops printing for `HW_STALL_MIN` still alerts.
- A report held `uncertain` (channel-send exit 5) now settles itself at `hw outbox flush` (which `brain <lane>` runs on open): its envelope in the brainer's transcript means delivered; absent after its turn, redelivered once.
- The cockpit card and `hw status` say «delivery unconfirmed», not «report undelivered», until that report settles.

## [1.6.0-rc.3] — 2026-12-05

### Added
- `setup/go-test-core.sh +<a>,<b>` (what the fast gate and `--affected --run` queue) runs `go vet ./...` over `core/` first: a finding is red before any partition starts.
- `bin/memguard` reads the machine's memory (swap 80%+ with pressure) and names its biggest holders. While full, `setup/heavy` hands out no slot and a fresh `hw` launch is refused; `--ignore-load` overrides.
- At most two hw-run browsers at once: every `agent-browser open` of a run, typed or from a script, waits in `bin/agent-browser` for a slot and a clear machine; past 4 GB a run's browsers are closed, BLOCKED.
- `hw train push <lane> --cold` runs the train's suite as the cold full gate the release cut accepts; the cut finds its verdict on main's new tip, so a release pays one suite. Without the flag nothing changes.
- `HW_TRACE=<path>` makes `hw-core` append one line per verb run — `timestamp`, `verb`, `wall_ms`, `cpu_ms`, `exit` (tab-separated) — when the verb returns; unset, nothing is written and nothing is timed.
- `setup/go-test-core.sh` keeps a `go test` JSON stream per partition (latest run, `~/.cache/hw/go-test-json/<partition>.json`, or `HW_GO_TEST_JSONDIR`), and `setup/measure/go-test-cases.sh [-n N]` ranks the slowest Go cases across partitions from those streams.

### Changed
- `channel-send` to a working receiver, a brainer included, returns at once with QUEUED; a detached copy delivers at its idle and writes the outcome to a file. `--wait` blocks as before. ([REFERENCE](docs/REFERENCE.md))
- The Cockpit queue draws two levels: what stopped on you first (blocked, a challenge, a secret asked), marked with a colored bar or mark and age; what was left for you after a hairline. Look C loses its cyan fill.
- A value asked or left for you is one block, `🔑 <what it is>` with its Give or Look, and its name, task and age under it.
- Reviews wait under the build they judge (`▾ <build> · N reviews`, each named by its SHA), linked by the run's receipt, never by the task name. The state file gains an optional `review_of` per row.
- Every queue button is bordered, one per row; Done left the queue and lives on the lane list's `reported` row, behind the same confirmation.
- «+N más» replaces «+N» under a cut queue; a click unfolds the hidden rows and the app remembers it.
- A brief's `base:` is the branch `hw` builds on when you type no `--base`; a `--base` that differs from the brief is still refused. ([REFERENCE](docs/REFERENCE.md#brief-fields))
- `hw done` reuses a green pinned verification of the same clean tree (its own earlier close's, or the executor's `setup/test-hw` run), saying `verification reused`; a moved HEAD, a red run or a stale paths file still verifies.
- An executor can run the read-only production CLIs its ops-investigator names (only their read verbs), and its pane now carries `HW_BRAIN_ROOT`.
- The cockpit's Give a value box is a few rows tall, shows an `Esc to cancel · Enter to confirm` hint, and Escape or an empty name cancels it, storing nothing.
- Go unit tests write each stub executable once per process and hard-link it into every world, so macOS checks its first exec once, not per world; the Witness wait test runs on a clock it owns, not the real one.
- `hw status` and `hw reap` ask herdr, hc and git an identical read once per call, not once per section. The `bin/hw` shim no longer forks `uname`, `tr` or `find` to check `hw-core` is current.
- `ledger` run from a brainer pane takes that pane's lane when the cwd is outside any lane, so `--lane` is no longer needed there.
- `setup/heavy` sends a lone subject to the short lane only when its budget doubled fits the 120 s cap (budget ≤ 60 s); a 61-120 s subject takes a slot instead of being killed at 120 s under load.
- The executor sleep-poll guard starts every refusal with "NOTHING in this Bash call ran": the earlier steps of a compound command were dropped too and must be re-issued.
- Every printed hand recipe for one `go test -run` now says `setup/heavy --tag <t> -- sh -c 'cd core && go test -count=1 -timeout 400s -run <T> .'` (a slot, not the 120 s short lane).
- The lane that works on foreman is the one marked `"self": true` in `projects.json`, not a lane that must be named `setup`.
  ([REFERENCE](docs/REFERENCE.md))
- `setup/heavy`: while the cold release gate (`verify-for-push --full` with `HW_TEST_NO_CACHE=1`) holds a slot, every other job, short lane included, waits and says so; `--status` shows it.
- `hw status` reads side by side what it read one by one: each task's `hc ls` and each stray worktree's `git status`. Output unchanged.
- The audits `hw status` waits on are faster: the label audit reads the lane table once, the agent-tools cache hits for staged agents, and the memory audit reads `engram.db` read-only.
- `hw status` matches each task's terminals from one `hc ls` plus one `hc get` per live terminal instead of one `hc ls --label` per task (285 reads).
- `hw status` counts a task's artifacts once per run and reads the outbox directories side by side.
- `setup/test-hw`: a red full run keeps its green jobs; the next run of that tree runs only the red ones, one hop. The cut accepts a cold verdict that replayed only from the same tree, under 24 h.
- `setup/commit-tree` refuses a message that carries an AI-attribution trailer at column 1 (the check `setup/merge-task` and the hooks run), naming the line and writing nothing, instead of the train refusing it after a green suite; an indented quotation still commits.
- The full gate runs the `setup/heavy` subject (1040, one 664 s job) as three subjects it schedules apart (1040, 1465, 1466). Every claim and mutant is kept; `HEAVY_PART` picks the group.
- The executor's touched `setup/test-hw` line no longer exits 75 with nothing run when the diff reaches the runner: it runs the listed reference subjects within the touched budget, one at a time, and prints one verdict (exit 0 or 1).
- A train push that adds a test no longer pays the whole suite: an edit to `test-budgets.json`, `projects.json` or `tests/_*_checks.py` runs only the subjects whose row moved or that `subject-deps.txt` says read it; the runner still runs everything.
- The verdict cache keys a subject by the names of `setup/tests` only when it enumerates that directory; every other directory keeps its names in the key. Adding `setup/tests/NNNN` no longer invalidates every cached verdict.
- `hw train push` whose base moved during the suite takes the new base in and verifies once more by itself, instead of asking for a re-run; a second move still stops it.

### Fixed
- The Cockpit queue no longer counts reports the brainer already received as "reports to read"; they stay in the lane list, and blocked, asks, challenges and values left for you still show.
- The suite's flaky ledger now lives with its other run state (`~/.cache/hw-test-<uid>/flaky-ledger.v1`), not in the tree, so a cold full gate no longer leaves its checkout dirty and `setup/release/cut` no longer refuses it.
- The release cut's export-suite step takes a heavy slot and runs in the brain's suite pool, so its timing subjects wait for the other suites instead of being judged beside them.
- An incremental verify whose plan holds only retired subjects and partitions the gate does not queue is green ("nothing to run") instead of refusing `names no job`; the planner no longer names retired subjects.
- `setup/verify-for-push` reads its run log as a file, so a long log and a closed reader no longer end it with `printf: write error: Broken pipe`.
- `hw done` and `hw reap --apply` close a run's browsers even while a stray process of that run is alive.
- `agent-tools-check --cached` no longer serves a probe after the settings or `.mcp.json` it read changed.
- 197 `writer | grep -q` assertions in the tests (760, 670 among them) read SIGPIPE as "not found" under load; they match a here-string now, and subject 1472 refuses the shape.
- `hw train push` runs its full suite through `setup/heavy`, so it queues for a slot and waits for a cold gate like every other suite.

2 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.6.0-rc.2...v1.6.0-rc.3)).

<!-- internal changes (counted, not listed):
  - Every bash file under `bin/` and `setup/` has a row in a table saying why it is not Go, and a test refuses a new bash file without one.
  - `setup/evals/code-shape.sh` measures the code's shape (lines per language, comments, mutation anchors, shell budget, bash table rows, `go vet` findings, duplication) in the eval format, so `setup/evals/run --save` can baseline it.
-->

## [1.6.0-rc.2] — 2026-12-03

### Added
- The Herdr cockpit's **Give a value** gives a working or reported task a value it never asked for, named in the dialog's terminal.

### Changed
- `hw train push <lane>` closes, once main has moved, the tasks the train merged and their open reviews with `hw done`, one line each; a failed close is a warning, never a failed train.
- `setup/merge-task <branch>` says in one line that it closes nothing: run `hw done <lane> <task>`.

### Fixed
- The executor guard's one-test hint no longer sends a Go test in a worktree through `setup/heavy --short` (a cold build passed its 120 s cap and was killed): it names `setup/heavy --tag <t> -- sh -c 'cd core && go test -count=1 -timeout 400s -run <T> .'`.
- `setup/commit-tree` refuses a new `setup/tests/N-*.sh` whose number main, a `task/*` or a `train*` branch already holds, naming the holder and `setup/next-test-number`; `setup/next-test-number` counts `train*` branches too.
- `1014-el-gate-corre-todo-lo-en-proceso.sh` is budgeted at its measured time, so `setup/heavy` gives it a slot instead of the 120 s short lane.
- The Herdr cockpit keeps offering a value an agent left after you look at it, until `hw done`.
- The cockpit shows the context of an executor running in an app terminal: its statusline is read with `hc read <terminal> --lines 40` (same 10 s cache and bounded wait as `herdr agent read`), instead of `ctx n/a`.
- The Cockpit's "buttons off" line now says whether the verb file could not be read or was read but rejected, and names reloading the app for the second.
- `hw done` of a build removes the `act on …-review-…` lines its reviews left in the lane ledger's Owed, and names them, so the ledger stops filling to its cap.

## [1.6.0-rc.1] — 2026-12-03

### Added
- A lane's `migrations` glob in `projects.json`: a brief with `epic: <name>` is refused while another live phase of that epic names a migration path. `--ignore-after --why` overrides it. ([REFERENCE](docs/REFERENCE.md))
- A brief with `after:` and no `epic:` prints the hint `¿épica? hw help epic`.
- Herdr app Cockpit: **Give** on a secret an agent asked for, **Look** on a value left for you; each opens a dialog with one terminal. The queue counts them and the **Done** confirm names unseen values.
- `cockpit/verbs.txt` gains `secret-give` and `secret-look`, with an optional fifth column `tty=yes`.
- `hw secret leave <name> "<what>"` hands a person a piped value; `hw secret look <project>/<task> <name>` shows it once on the alternate screen (`c` copies, cleared after 30 s). `hw done` names what was never looked at.
- Limit: whether Universal Clipboard or a clipboard manager keeps a copy of what `c` copies is not established, and nothing here handles it.
- `ask-invoker --secret <name> [--read] "<why>"` asks for a value by name, with its own budget of 3. `hw secret give` then wakes the executor with a fixed line, never the value.
- `hw secret read <name>` prints a value only for an item asked with `--read`.
- Cockpit state: `ask.kind` may be `secret`, with an optional `ask.secret` (`name`, `read`).
- `channel-send --queue <herdr|hc> <pane> - <message>` hands a working hw executor a message without waiting for its idle: it returns at once, exit 0, saying it is QUEUED and where. The executor gets it at its next turn end, once.

### Changed
- The release cut's mutation-step estimate batches the partitions with the budget gate's own `batch_wall` and `GO_CAP` instead of a second copy of the rule.
- The org chief how-to names the lane folder it needs: `CLAUDE.md`, an empty `decisions.md` and `briefs/`.
- The overlap warning at dispatch recognises the paths of the lane's own repository, not only foreman's directories.
- The short lane's cap counts the seconds a job ran, not the seconds its process tree was frozen by the memory guard: a frozen short job is no longer killed at 120 s of wall time.
- `done-invoker`'s "already notified the brainer" refusal names the marker it found and when it was written, and says when a ruling resumed the task before it, so a blocked, ruling, done cycle is not read as a second completion.
- The reviewer's brief names the focused `setup/heavy --short -- sh -c 'cd core && go test … -run <T> .'` for when `--affected` refuses a batch over budget.
- Editing a shipped doc or a site page under the overlay now selects the site subjects (1412, 1437) at commit instead of in the full gate.
- A queued message rides the ruling queue; PostToolUse leaves it for the turn end, as it does not for a ruling.
- The shared rules now name both read-only routes for a production database lookup on the VPS: the parameterised-SELECT CLI and the fixed-query helper. The old local script is no longer named as a route.

### Fixed
- `hw help epic` cites a lane decision instead of a brief; `--affected` on `core/help/epic-1.txt` now selects the help partitions.
- Herdr app Cockpit: a row with an `ask.kind` it does not know is skipped; it used to make the whole state file dead.
- Docker reap tests: a stub `docker` is no longer cut by `dockerList`'s 5 s bound on a loaded machine, which read "the docker daemon does not answer" for containers the stub listed.
- Cockpit tests: the stub herdr's `pane list` is no longer cut on a loaded gate (`HW_COCKPIT_HERDR_TIMEOUT_S`, default 5, 0 is no bound), and the reload check waits on beats, not seconds.
- `hw status`: `HW_STATUS_CTX_TIMEOUT=0` is no bound on the pane read, as `HW_CTX_READ_TIMEOUT=0` already was; it used to be a deadline already past, so the context read "not measured".
- A product executor's bare `docker …` (it resolves to the `bin/docker` label shim) is no longer refused by the brain guard: `bin/docker` is in `setup/suite-data/brain-guard-programs.txt`, any subcommand, as `/usr/local/bin/docker` already was.
- A full run's timing subject no longer waits without end for other runs' jobs to drain: the drain counts toward `HW_TEST_YIELD_MAX`, then its turn comes.

3 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.5.0...v1.6.0-rc.1)).

<!-- internal changes (counted, not listed):
  - A shared read-only base for the ops-investigator CLIs (`tools/ro`) and its first per-system CLI, with fake and real-Postgres tests.
  - Two more per-system read-only CLIs on the same base: a production-only target resolved by labels, a SECRET list the precheck enforces, SQLite and MariaDB lexing, and no workstation-to-database path; the guard now refuses any FROM shape it cannot fully parse.
  - A checker (`setup/check-ops-agents`, with `--fix`) that holds one shared base block, stamped with its sha256, inside every lane's read-only investigator definition.
-->

## [1.5.0] — 2026-12-02

foreman 1.5.0 is an efficiency release: less waiting on gates, fewer tokens per executor, and a main branch that stays green.

- **Main stays green.** `setup/merge-task` gates the merge tree before it moves main, and a red tree leaves main untouched.
- **Gates wait less.** Commits run only the tests they touch, docs-only merges skip the full gate, re-reviews measure only what a fix changed, and a full gate takes a worker back after a bounded wait beside executors' fast gates.
- **Executors start lighter.** A claude executor skips tool schemas it never calls: up to about 17k tokens off each first turn.
- **Deferred tests say how to run them.** The gate lists each subject it did not run with its budget and a ready command.
- **Secrets handed to a run never show in `ps`.** `hw secret give` passes the value on stdin to a pinned helper.
- **A real docs site.** Getting started, how-tos, concepts and a generated reference, with search.

The release candidate 1.5.0-rc.3, promoted with no change.

## [1.5.0-rc.3] — 2026-12-02

### Added
- `hw help epic`: the playbook for work that needs more than one executor (phases, parallel paths, review, merge), one line in the brainer rules pointing to it.
- The org chief: one brainer over all the lanes of an organisation, for cross-lane status, transcripts and orders. It reads and routes, never dispatches. ([HOW-TO](docs/HOW-TO.md#add-an-org-chief))
- `hw secret give <project>/<task> <name>` lets a person type a value for one task; its `hw secret run` receives it before Bitwarden, and `hw done` deletes it or says FAILED. The value never appears in any argv.

### Changed
- Setup executors dispatch on the default account (`lanes.setup.account` is `default`); the lane goldens that expected `personal` for setup follow.
- The in-process suite's longest job is cut into three parts, so a cold gate ends sooner.
- The full test gate no longer queues the mutation partitions: the release cut runs them once, so a full gate is about 630 s shorter.
- `release/cut` states the mutation step's estimate and the heavy slot holders before it runs, and refuses up front when the estimate exceeds the cap left.

### Fixed
- `hw review` counts a brief re-dispatched from a newer run once, and keeps a round whose reviewer lives in a herdr pane.
- `bin/ledger` prints `retired N` only after the write landed and hides facts older than 7 days from `show` and the hook; `hw done` reports what its ledger write retires.
- The delta review brief says how to build the OLD side when its base is a tree.
- A full gate no longer waits forever behind executors' fast gates: after 900 s of yielding (`HW_TEST_YIELD_MAX`) it takes a worker back and keeps progressing.
- A gate that starts on a nearly full disk (under 30 GB free) first trims stale Go build cache, old per-run temp directories and temp-root entries, and prints what it freed.
- `hw review` dispatches again when the reviewer of a head ended without a report, in the same round, instead of refusing "already owns".
- A `simplest:` line with a backticked `<x>` is no longer refused as an unfilled placeholder.
- `hw review --at <full sha>` reviews that commit instead of looking for `origin/<sha>`.
- `requires: [a, b]` in a brief reads as two requirements.
- `ledger` finds its lane from the project directory when the shell has wandered out of it, and retires handed-over facts older than 7 days on write instead of refusing at the byte cap.
- The touched gate's deferred, SKIPPED and NOT RUN lines name each subject's budget and the `setup/heavy` command that runs it; the whole list goes to `$HW_ARTIFACTS/deferred.txt`.
- `test-hw --base` and `go-test-core.sh --base` print each side's seconds; the docs send a subject over ~60 s a side to `setup/heavy --`, not `--short`.
- The sleep-poll guard quotes the backgrounding `&` segment, not the heredoc body, when a heredoc precedes it.
- The in-process T4 contract (partition `t4-2`) no longer goes red on a loaded machine: its stubs are waited for, not timed at 3 s or 5 s.
- `hw reap` no longer reaps a worktree whose live preview lease sits under a gitignored `.hw`; a failed listing of its runs is undetermined, not "no lease".
- The `hw done` review refusal no longer calls the approved commit an ancestor of the head, which a rebase makes false.
- `release/cut` reuses a full verdict that sits on the second parent of a merge, so a merge made by `merge-task` no longer forces a second cold gate.
- `HW_TEST_NO_CACHE=0` leaves the verdict cache on in the test runner, as it already did in `verify-for-push`.

## [1.5.0-rc.2] — 2026-12-01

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

<!-- internal changes (counted, not listed):
  - The release cut builds the website's docs with pinned Astro Starlight and deploys them; a fast-gate check refuses a shipped doc or section with no page, and any GitHub doc link.
-->

## [1.5.0-rc.1] — 2026-11-30

### Changed
- `setup/commit-tree` runs a commit's touched subjects four at a time, not one after another, and asks a red one once more alone before it refuses.
- A notes-only commit (`decisions.md`, `ledger.md`, `briefs/*.md`) runs only the subjects in `setup/suite-data/notes-commit-rows.txt`, which read a live notes file, and says how many it left to the batch gate.
- A claude executor no longer loads the schemas of four tools no executor has called (`AskUserQuestion`, `SendFeedback`, `ReportFindings`, `ShareOnboardingGuide`), on every lane, on a fresh launch and on `hw revive`: about 4.7k tokens off each first turn.
- A lane with no `artifacts` now loses the claude.ai Artifact tools (about 12.5k tokens); `"artifacts": "default"` or `"personal"` in `projects.json` opts back in. Brainers are not touched.
- A setup executor no longer loads the brainer rules: `hw` passes `--settings` with `claudeMdExcludes` for its worktree's root `CLAUDE.md`, fresh and on revive.
- `setup/verify-for-push --full` with the verdict cache on now prints one stderr line: the release cut will refuse that verdict, run it with `HW_TEST_NO_CACHE=1`. The release standard names the batch gate (plain `verify-for-push`) and the pre-cut gate (`HW_TEST_NO_CACHE=1 … --full`).
- `setup/merge-task` refuses to move main to a merge tree without a green verdict: it uses the cached one or runs `setup/verify-for-push` first, and a red tree leaves main untouched.
- The `free` pi roster runs its build tier on NVIDIA's free `nemotron-3-ultra-550b`, with OpenRouter's `:free` model as the backup on a model error.
- `bin/ledger` warns past 4096 bytes (and still writes, naming `bin/ledger done <n>`) and refuses only past 8192; `golden-bless` lists every unmatched line (first 40, then "+N more") with the anchored pattern that would match it.
- A release cut that ends on a red public CI names the failing job and the first `not ok` line of its log, and `--publish --dry-run` lists that step.

### Fixed
- `setup/test-hw`: a green whole full gate now starts `subject-deps-refresh` for its stale rows, as a fast gate did; before, 0 of 603 jobs replayed from the verdict cache.
- `setup/test-hw`: an executor's touched form over the Go budget runs its bash subjects and prints the Go left as `NOT RUN (batch gate)`; it exits 75 only then, with bash green. Before, it exited 75 with nothing run.
- `setup/release/cut`: a full verdict still covers main after the refresh a full gate starts commits `setup/suite-data/subject-deps.txt`; with a code path beside it, the cut refuses as before.
- `setup/hooks/pre-push`: a push whose tip is a subject-deps.txt refresh commit on top of a verified merge commit is covered by the merge's full verdict; before, the walk bailed on the merge and a full run was owed again.
- `done-invoker` lists every gate that refuses in one message, so a closing is fixed in one pass instead of one refusal per call.
- A `--publish` cut no longer goes red right after the push with an untracked `.wrangler/` in the checkout, so it reaches its CI wait.
- A change to the release cut script alone no longer reruns the whole suite at merge: only the subjects that read it run.
- The gate after a merge now replays the jobs whose inputs did not change; the re-measure of stale subject rows waits for main to reach the merged commit instead of giving up.
- `hw secret run` and `put` now make the one auto-unlock try that `check` and `ensure` make, so a locked vault the Keychain can open no longer blocks them; a failed try gives `ensure`'s reason.
- The foreman herdr-app layout has no vertical terminal padding, so the empty band under a terminal's last row is only the app's sub-row remainder (39px → about 20px).

## [1.4.0] — 2026-11-30

foreman 1.4.0 adds a third executor, and cleanup that no longer loses work or leaves containers behind.

- **Antigravity runs as an executor.** `--agent antigravity` starts the Antigravity CLI beside Claude Code and pi; [KNOWN-LIMITATIONS L4](docs/KNOWN-LIMITATIONS.md) lists what it does not support.
- **A task's Docker containers end with it.** `hw done` and `hw reap --apply` remove the containers, volumes and networks a task created, and `hw status` names the ones left over.
- **Cleanup never deletes what it cannot see.** `hw reap` keeps directories it could not read, and its dry run lists exactly what `--apply` removes.
- **Messages arrive once.** `hw next`, `hw ruling` and the invokers no longer resend a task or report that already arrived.
- **The guards catch more spellings.** Wrapped and scripted commands no longer slip past the repository-write and process guards.

### Upgrade notes
- Replace `--no-reuse-check` with `--fresh`; the old spelling is now refused as an unknown option.
- Replace `review: rdd` in briefs with `review: judgment-day`; a brief naming `rdd` is now refused.
- Drop `--run <id>` from `hw next`; it re-tasks the pane's newest run, and `--run` is refused as an unknown option.
- Delete any `HW_IMPL`, `HW_IMPL_<TOOL>` or `~/.config/hw/impl` setting: nothing reads it now, and it no longer prints a reminder.

### Added
- `--agent antigravity` runs the Antigravity CLI (`agy`) as a third executor, with the same guards and rules as Claude Code (see KNOWN-LIMITATIONS L4).
- `install.sh` registers engram for Antigravity, and `install.sh --check` reports its version and registration.
- A `kind: build` brief now needs a `simplest:` line, `as ordered` or the simpler option it rejected, or `hw` refuses to dispatch it.
- A fresh dispatch is refused when the machine is over its cap: load1 above 40 or 10 live executors. `--ignore-load "<why>"` overrides and the manifest records the reason; `--dry-run` prints the row. Re-tasking a pane (`hw next`) is not held.
- `hw done` and `hw reap --apply` remove the Docker containers, volumes and networks a task created; ones it only used are kept.
- `hw status` lists Docker containers whose task is gone; `hw reap --apply` removes them.
- `bin/docker` labels every container, volume and network an executor creates with its run (`hw.run=<run>`), so cleanup can find them.
- `hw help internal` lists the commands that hooks and tools call (`hw wait`, `hw output`, `hw stage`, `hw cockpit-state`, `hw retro-done`, `hw human-boundary`), and `hw help all` prints it last.
- The help carries `hw preflight`, `--dry-run=full`, `hw review --lift-cap`, and `brain --reset --self` and `--force`.
- `ask-invoker --help` states its budgets and `HW_INVOKER_WAIT_MS`, and `ask-invoker --help` and `done-invoker --help` list their exit codes.
- `ledger --help` prints its usage and exits 0 outside a lane.
- `channel-send --help` prints its usage line.
- A tutorial, a how-to guide and a concepts page: your first task step by step, one goal per section, and a glossary that
  defines each word once ([TUTORIAL](docs/TUTORIAL.md), [HOW-TO](docs/HOW-TO.md), [CONCEPTS](docs/CONCEPTS.md#glossary)).
- Known limitations L5 to L8: one brain per user, no ignored files in a worktree, first-run screens matched by text, and
  your repository's own hooks ([KNOWN-LIMITATIONS](docs/KNOWN-LIMITATIONS.md)).
- The release notes carry a "Measured" table of the process metrics that moved since the cycle's baseline, when both runs are saved.
- A website: a landing page, getting started, the concepts and a FAQ.
- `setup/heavy` writes `frozen=SECONDS` at the end of each `heavy.log` line: the total time the memory guard kept that run frozen (0 when never).
- `brain <lane> --agent pi` opens a pi brainer on the herdr app, under the lane's Claude guards, ledger and handback refusal; `--resume` and `brain relaunch` resume it. `--agent antigravity` is refused: no brainer measured on agy yet.
- The website has a page for every doc, the changelog and the brief templates included, so nothing on it sends you to GitHub to read one. Each release renders them from its own Markdown.

### Changed
- `install.sh --check`, `init` and `--with-recommended` need herdr, git and one supported agent (Claude Code, pi or Antigravity), not Claude Code; the Claude account steps run only with Claude Code installed ([INSTALL](docs/INSTALL.md)).
- `hw --report-to` is refused when an agent session runs it (an executor, or a brainer pane): it is a human's override of where reports go, and nothing is built.
- A brief's `model:` is now the model `hw` launches when `--model` is not typed (the manifest shows `(brief)`), instead of only being checked against whatever `hw` resolved. A lane floor still applies and `--model` still wins.
- The consultant default (`kind: design` + `asked: investigate`, no model named) is now opus, not fable. `hw` never picks fable by itself: it runs only when `--model fable` is typed or the brief declares `model: fable`.
- The help uses one word per meaning: `YOUR LANES`, `RESULTS` for what `hw wait` reports, "review tier" and "top model tier". `hw review` is listed with the other commands, and `--agent` takes a `<name>`.
- `hw review --dry-run` prints its row as `review tier`.
- The installation guide covers installation only: usage moved to the how-to guide, and its upgrade text has its own
  heading ([INSTALL](docs/INSTALL.md#upgrading)).
- The demo brief uses the template's headings, Goal and Limits.
- The reference lists every command, flag and exit code exactly as the help prints it, plus tables of brief fields, environment variables and what an executor's environment holds. ([REFERENCE](docs/REFERENCE.md#commands))
- A brief's `effort:` is now the level `hw` launches when `--effort` is not typed (the manifest shows `(brief)`); a `--effort` that differs is still refused ([REFERENCE](docs/REFERENCE.md#brief-fields)).
- `--agent antigravity` with no `--model` now runs the cheapest model, `gemini-3.8-flash-low`, instead of `gemini-4-hydrogen-high`; an explicit `--model` still wins.
- When a brief forbids the only source a question needs, the executor asks `ask-invoker --challenge`, then reports "unanswered" instead of "absent".
- The release notes open with the upgrade command and `## Highlights` (it was `## In short`), then `## Upgrade notes`; a group over 10 entries folds into `<details>`.
- `### Internal` entries are counted on one line with a compare link, never listed; the release notes link `KNOWN-LIMITATIONS.md` and show `## New limits` only when the release adds some.
- A stable's CHANGELOG section opens with its summary and highlights, then "Includes everything in" its release candidate; compare links sit at the bottom.
- The release notes use absolute links, so they work in the GitHub release body; a late fragment keeps the prose a person added, and a rerun counts `### Internal` entries once.
- `hw done` owes no retro for review runs, and at 10 owed retros starts one read-only batch retro whose close clears them and logs its proposed fixes in the ledger.
- `hw reap` without `--apply` lists exactly what `--apply` would remove, and `hw done` decides with the same rules.
- `hw reap --apply` and `hw done` keep the build output (`.next`, `.turbo`) of a worktree they keep; the idle window (`build_output_days`) frees it.
- `hw secret put <item>` in a terminal asks for the value at a hidden prompt, and refuses a value that looks like a copied command.
- The tutorial's steps 5 to 11 now show what a live run prints: the dry run's rows, the executor's four stages, the review that `done-invoker` opens by itself, and what `hw reap` removes.
- The website uses its live address, and the README links it from its header.

### Removed
- `hw help all` no longer lists `hw consent` or its verdict codes: the command never existed.
- `hw shadow` no longer has its own "removed in 0.6.0" refusal; it is handled like any other unknown word.
- The "Frameworks" sections of REFERENCE and INSTALL are deleted: they described features that are gone.
- `done-invoker --done`, which did nothing.
- `HW_IMPL`, `HW_IMPL_<TOOL>` and `~/.config/hw/impl` are no longer read; a stray `HW_IMPL=bash` no longer refuses a push or a cut.

### Fixed
- `channel-send <vendor> <target> -` reads the message from stdin; it no longer needs the second `-`.
- `ledger add order` no longer writes a second `(date; expires: …)` tail on text that already has one, and a doubled tail in the file collapses on the next write, keeping the first.
- An executor whose every exit is refused no longer loops forever: after five consecutive refused turn ends the turn is let end and the brainer gets one alert.
- A stalled executor's alert reaches its brainer once: two watchers of one stall can no longer both claim it when the machine is loaded.
- The README's example brief dispatches without a warning, and the README says what `hw`'s flags and the brief's `model:` choose.
- `setup/merge-task` refuses a branch whose new commits carry an AI trailer at column 1, naming the commit and the fix; before, it reached main and was refused only at the push.
- The full gate gives one verdict however it is launched or cached: subject 1401 no longer reads an inherited ignored SIGINT as a defect, and subject 1012 no longer needs a go-test job to have built `core/dist`.
- A pi executor now runs every Bash hook the Claude settings declare (Bitwarden, `sd`, PR attribution, headless Chrome and the lane's own), not only the Keychain and kill rules.
- An antigravity executor now gets the lane's specialists as native agents of its run plugin, instead of silently losing them (antigravity-vendor).
- The antigravity brain-guard line, `requires: subagents` on antigravity and `requires-agents` on pi no longer report a gap that does not exist.
- A finished executor held by its own `--blocked` now tells its brainer once, with the `hw ruling` command that resumes it, instead of being refused in silence.
- The repo-write guard's "names a protected root" refusal now shows the word in the command that carries the root.
- The sleep-poll guard logs the shape of every refusal (tool name, payload keys, field types, no values) to `~/.cache/hw/guard-deny.log`.
- `setup/merge-task`'s attribution refusal now prints a rebuild recipe that filters with the check's own case-insensitive pattern, so a rebuilt commit is no longer refused again, and says later commits must be rebuilt too.
- `brain <lane> --agent pi` (or `--agent claude`) with the lane's brainer open on the other agent is refused, naming the pane, instead of printing `focused … (t5, pi)` and starting nothing.
- The handback refusal reads the operator's words from a pi session file too, so `Ambiguous:` on pi must quote what the operator wrote.
- The pi `free` roster runs on OpenRouter's free models, because opencode-go's free pair no longer answers (403 and 410).
- A pi on that roster starts under `hw secret run`, so the key is never a file; a locked vault stops the dispatch and names the item.
- That pi is started by its absolute path (the PATH, else `~/.npm-global/bin/pi`), because the terminal's PATH may not carry npm's directory; if hw cannot find pi, the dispatch stops and says so.
- The rebuild recipe that `git push` and `setup/merge-task` print for a commit with an AI trailer is now one text, matches any letter case, and says later commits must be rebuilt too.
- The tutorial now says the reviewer's report is free-form and the verdict is the first line of `review.md`, and explains why step 11 fast-forwards where `hw done` printed `--no-ff` ([TUTORIAL](docs/TUTORIAL.md#11-merge-and-clean-up)).
- `setup/release/notes` now writes each link relative to the file it lands in (`CHANGELOG.md` at the root, `RELEASE-NOTES.md` in `docs/`) and leaves a link to a file the export does not carry as plain text.
- `done-invoker` finds a plugin review's transcript when the receipt names no vendor, instead of refusing the close.
- A report whose delivery is uncertain stays visible to `hw done` and `hw status`, and a second copy is refused.
- `done-invoker` no longer rejects a reviewer's `review.md` for a prose line that contains `|`; only lines opening with a finding id are read as rows.
- The push gate now runs the export check, so a changelog fragment over the word limit is refused before it reaches main.
- The contract page cites code by symbol instead of line number, so an unrelated merge no longer turns its check red.
- The executor prompt says what to run when the touched-subjects gate exits 75, instead of leaving it with nothing run.
- A review.md with a blocker row whose id is not the usual shape can no longer approve: the row is refused, not skipped.
- `hw reap` and `hw done` no longer delete ignored directories whose name has a space or an accent (`notes dir/`, `café/`).
- `hw reap` reports a task directory it cannot read, or whose worktree was pruned, as `undetermined` instead of removing it.
- `hw reap --apply` keeps a worktree whose task was reopened while it ran.
- `hw reap` and `hw done` keep a database's record when Postgres does not answer, instead of reading it as already gone.
- `hw done --keep-preview` keeps the pane open when it cannot write the lease.
- `hw done` releases only its own lock, and only on a worktree it removes.
- `hw secret` no longer says "unlocked" when it could not save the session.
- `hw secret` setup reports a Keychain that refused the master password, and refuses `--hours 00`.
- `hw secret put < /dev/null` is refused as "not a pipe", not as a terminal.
- `hw review` reviews code under a `decisions/`, `briefs/` or `changelog/` directory as code, and stops when it cannot read the diff.
- `hw briefs archive|restore|unarchive` refuses instead of committing when its safety check cannot run.
- The specialist list skips an agent file that is not UTF-8 instead of crashing.
- `hw next`, `hw ruling`, `hw outbox flush` and the invokers no longer resend a task or report that was already delivered.
- `channel-send` no longer says "NOTHING WAS SENT" for a message that may have arrived; it says not to retry.
- `done-invoker --retask` advances the task only once the report reached the brainer; `done-invoker --check` refuses what the real call refuses.
- `hw done --keep-preview` refuses a bad duration before closing anything.
- `hw done` cancels a task's chaining-lease timers when its run directory is given with a trailing slash.
- `hw ruling` no longer queues into another task's run.
- `hw next` takes the run's lock like the invokers do, and refuses when the task counter moved while it waited.
- `hw next` no longer spins at 100% CPU on a stale lock, and an invoker can no longer claim a task `hw next` is sending.
- `hw next` no longer counts a task whose executor never received it.
- `channel-send` interrupted while its sender starts says the message may have arrived, not that nothing was sent.
- `gh-attach` tells you how to store a missing cookie.
- `brainer-metrics` counts each typed message once, and no longer prints `nan%`.
- `hw status` no longer calls every finished run an orphan when herdr is unreachable, or a directory with only a legacy `.hw/done` marker a finished task.
- `decisions check` accepts a `Reverses` that points at an archived entry, and exits 2 on an unterminated code fence.
- `decisions` keeps `decisions.md`'s file mode on a rewrite, and exits 4, not 1, when it crashes.
- `statusline-look apply` reports a failed write instead of printing "applied.".
- `hw review` leaves exactly one `## Review` section in the pull request body.
- Docs pages render unusual Markdown correctly: a `#L<n>` citation lands on its own heading, a quote in an image's alt
  text or a link address stays inside its attribute, and `<https://…>` is one link, not a link in a link.
- Two docs that would share one page are refused naming both, not blamed on an overlay file.
- A new task in a lane with an `origin/` base now starts from the fetched base, not from a local `main` that nobody updates.
- A leftover branch of the same task name is cut again at the base when it holds nothing of its own; one with commits is kept and the dispatch says so.
- The automatic review after a fix round's report is dispatched when the fix was pushed to the pull request's branch.
- A stall alert is no longer lost when a crashed watcher left its claim file behind; the claim leaves no temp files.
- The status line's `+N -M` counts against the branch's real base (the `hw --base` it recorded, else its lane's base in
  `projects.json`, else `main`), not always a local `main`: a lane on `origin/develop` showed +233622 for a real +360.
- `install.sh` now copies `deny_executor_repo_writes.py`, the guard the `brain-guard` plugin runs before every executor Bash and Write call. Without it the first tutorial executor could run nothing.
- The changelog's link to the known limitations opens that page instead of a missing file.
- The FAQ says what KNOWN-LIMITATIONS L4 says of Antigravity, and no more.

### Security
- A pi executor's `kill` commands are checked by the kill rule shipped with foreman, not by a copy in your `~/.claude/hooks`.
- A pi install without the Keychain hook names the missing file when it refuses a `security` command.
- The process-kill, sleep, PR-attribution and `sd` guards refuse commands they cannot parse, and spellings such as `kill -9 -1`, `kill 0`, `gh pr merge --body` and a raw `go test` below `core`.
- The 30 s sleep cap counts a whole command's sleeping, loops included, and sees through `time` and `sudo`.
- The repository-write guards refuse mutators behind wrappers (`timeout`, `nohup`, `sudo`, `bash -c`, `echo … | bash`) and more `git`, `sed`, `sort`, `yq` and `awk` forms.
- The repository-write guard answers in under a second on very long command lines; it used to time out and let them through.
- The worktree-teardown exemption (`git branch -d`, `git worktree remove`) no longer accepts a redirect or `$(…)` after its names.
- The brain guard refuses `bat --pager` and `sort --compress-program`; the setup guard sees `cd -P`, `cd -L` and `command cd`.
- Provisioning a worktree database can no longer target the main database when the task name is short (`pi`, `data`).
- Marking a workspace trusted keeps `~/.claude.json` private (mode 0600) and no longer deletes your `.bak-brain-*` backups.
- The secret tools are never looked up in the current directory.
- A pi dispatch refuses when it cannot build the plugins' private agent directory, instead of running with their packages discoverable.
- `pre-push` refuses when it cannot list the commits it would publish, instead of skipping the attribution check.
- A `ledger add` fact cannot contain a line break, so it cannot inject a standing order.

19 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.3.0...v1.4.0)).

<!-- internal changes (counted, not listed):
  - The export check refuses a changelog entry over 40 words, a fenced block or a `$ ` line; `Upgrade` and `Internal` are accepted sections.
  - A fast-gate check keeps the reference's help blocks equal to the help and refuses a link to a heading that does not exist.
  - The `--effort` help test now probes antigravity too, so a vendor added to `--agent` without a probe stays red.
  - The setup heavy runner's short lane refuses a Go test with no `-run` and any Go build, telling you to drop `--short`.
  - The Go test runner's `--affected` mode maps a deleted path to no partition and warns, instead of queuing every partition.
  - A commit touching `core/` or `docs/` now runs the contract-citation check and a mutant-table age check.
  - Contract goldens, mutants and test 785 for the removed flags are deleted or rewritten.
  - `setup/commit-tree` always measures the base of a red subject, bounded by the wall clock alone.
  - The export gate refuses GitHub tokens, `sk-…` keys, AWS access key ids and PEM private-key headers.
  - The commit sweep check covers every lane of `projects.json` except `setup`, and refuses before the fast gate runs.
  - A release's `authorizes:` line must name the SSH host and each app uuid as whole words; its remote calls give up after 60 s.
  - `setup/commit-tree` says `SKIPPED` when its subject selector fails, instead of committing in silence.
  - `setup/mutation/safe-mutate` exits non-zero when interrupted, terminated or hung up, and restores the file on a hangup.
  - `setup/heavy` ends its command and frees its slot on a hangup.
  - The test runner's verdict cache keys a file by its executable bit, and `setup/test-hw` with no fast subjects no longer dies on bash 3.2.
  - `setup/e2e-cheap-executors` no longer takes `--impl`, and test verdicts always say `impl=go`.
  - Unused maintainer tools and helper functions are deleted.
  - `cut --publish` also deploys the release's site and fails when the live `/version.txt` is not that version; `site-check` asks it any time.
  - A test checks the site's line citations on the generated export, not on the private repository.
-->

## [1.3.0] — 2026-11-25

### Fixed
- `KNOWN-LIMITATIONS.md` L2 no longer names a Bitwarden guard or a Claude Code Keychain guard, which foreman does not ship.

## [1.3.0-rc.1] — 2026-11-25

### Added
- A `CODE_OF_CONDUCT.md`.
- `setup/export/check` refuses a shipped doc that links a page or names a path the export does not carry.
- In the herdr app, a Ctrl/Cmd-click on a `file:///abs/path` link in a terminal opens that file in the Files panel, drawn as Files
  draws it (markdown rendered, code in the editor, an image drawn); a link to a file that does not exist shows a message. Other
  links keep their opener. Needs herdr-app 0.1.17 or newer.

### Changed
- `hw` (dispatch, `--dry-run` and `hw next --brief`) warns when a brief body names the removed `--sdd` / `sdd:` outside a fenced block, with the line number and "delete it from the brief". One table, `retiredBodyTokens`, holds the retired body tokens; the next removal adds a row.
- `statusline-look apply` now keeps any other key under `statusLine` (it replaced the whole object before).
- One word, `lane`, in every help page and message: `hw help` and every usage line say `<lane>`, and an unknown lane is named
  as that. `hw` used to say `unknown project` (or a missing-brief error when no brief was given), and `brain` said
  `unknown brainer`. Now, for a lane that does not exist (here a brain with only the `demo` lane):
      $ hw nolane some-task
        ✗ unknown lane: nolane — try: demo                     (exit 1)
      $ brain nolane
      unknown lane: nolane — try: demo                         (exit 64)
  With several lanes, `hw` separates them with ` | ` and `brain` with `, `. Exit codes are unchanged.
- The first page of `hw help` lists what the README's everyday table lists (`reap`, `train`, `review` included) and no longer
  lists `hw retro-done`.
- `ask-invoker` and `done-invoker` with no argument print their own usage (still exit 64), and an unknown flag is one line
  naming what they take, with no exit-code paragraph after it.
- `SECURITY.md` supports the latest stable release and `main`; the README requirements say macOS, with Linux checked by the
  test suite only; the Homebrew caveats give `foreman-setup init`, the README's first command.
- The export's `herdr-app/README.md` is now a short user page for the one mod it ships, Cockpit: what it shows, how to install
  it (a symlink and a layout block), how to update and remove it. The 1.0 promise and `REFERENCE.md` name that mod instead of
  "mods and layouts", and `REFERENCE.md` no longer shows a screenshot of a look the export does not carry.
- In the herdr app, a Ctrl/Cmd-click on a plain printed absolute path (`/opt/tools/bin/hw`) opens that file in the Files panel too, when the app verified it exists on this machine; a relative path or one it could not verify keeps the app's own opener.
- The ledger a brainer gets back at start and compaction now says what the session summary is for: evidence nothing else owns, never the next steps, owed items or orders the ledger already holds.
- A release installs without Go: it carries `hw-core` and the invokers prebuilt for macOS and Linux, arm64 and amd64
  (`hw-core-<os>-<arch>.tar.gz`, with `SHA256SUMS`). The Homebrew formula drops `depends_on "go"` for one resource per
  target, `curl | bash` and `upgrade` fetch the asset for their tag and check it against the release's `SHA256SUMS`, and
  `install.sh` installs a prebuilt that matches its sums. Go 1.22+ is required only for a source checkout without one.
- The README's requirements name three tools: herdr, Claude Code and git (its Command Line Tools bring `python3` on macOS; Linux needs python3 3.9 or newer). Go is only for building from source.
- The reviewer's brief now names the one tests command (`setup/go-test-core.sh --affected "$HW_ARTIFACTS/changed" --run`, in the
  background), the tools the reviewer really has (`rg`/`fd`, `sed -n`; `Glob`/`Grep` may be absent) and the read-only rule for
  a skill's references, so a reviewer stops running a foreground `go test` that `deny-executor-sleep-poll` refuses.
- A review of a diff that changes a file under `setup/guards/` carries a checklist of the guard bypass classes this system has
  already shipped (`setup/guards/REVIEW.md`, sourced from `setup/decisions.md`); any other diff gets none.
- `hw review` writes `callers.txt` beside `functions.txt` in the reviewer's artifacts: where each changed function is used (5 hits
  per function at most, the definition left out, no search for a name under 4 characters), and the brief points at it.
- A review that ran Judgment Day must leave a `jd: confirmed=<n> suspects=<n> exclusive=<n>` line in `review.md`:
  `done-invoker` refuses it without the line (the receipt carries `review_jd_t<n>`); a review that did not run Judgment Day, and
  an older `review.md`, owe nothing.
- A fix round's brief (`docs/BRIEF-TEMPLATE.md`) has a `## Findings` table with a `disposition` column (accepted, declined or
  deferred); the re-check brief copies it beside each prior row, so the next retro can count what builders dismiss.
- A reviewer runs each skill piece itself with the Skill tool; to parallelise one it
  uses a sonnet subagent that invokes the skill, never an unasked `general-purpose` one.
- One lane's subagents that name no model now run sonnet (`subagent_model`); an explicit
  `model: opus` and an agent pinned to opus keep opus.
- `hw <lane> <task> --dry-run` prints the short form of the dispatch by default: the lane and task, then agent, model, effort, account, worktree, base and what runs at close, about ten lines. A row that carries a problem (an unresolved invoker, a refused account, a missing guard, a pi or plugins row that is NOT APPLIED or NOT LAUNCHABLE, a verification that will time out, a reused worktree) is printed whole, and warnings and refusals print as before. `--dry-run=full` prints the whole manifest, as `--dry-run` used to. A launch still prints it whole and writes it to the run directory.
- `setup/heavy` runs three slots by default (`HW_HEAVY_SLOTS=1` or `=2` keep their meaning). A waiter takes slot 3
  only while at least 30% of memory is free (`HW_HEAVY_MIN_FREE_3`, next to slot 2's `HW_HEAVY_MIN_FREE` of 20%);
  under that it is skipped exactly as slot 2 is under pressure. `--status` lists slot 3 with its threshold.
  Waiters already running read the script they started with, so slot 3 is taken by waiters started after the update.

### Removed
- jq is no longer a requirement. `hw` reads the lane table and the status-line JSON itself (`hw-core json`), and the
  installer reads its own JSON with python3. `install.sh --check` stops asking for it, the Homebrew formula no longer
  depends on it, and `hw`, `hw revive` and `hw preview` stop refusing a machine without it. The zsh completion
  (`shell/_hw`) still uses jq when it is there and offers the fixed words when it is not.
- `fd`, `rg` and `sd` are no longer requirements: hw lists directories itself, so `install.sh --check`, `init`, the
  Homebrew formula and the README stop asking for them. `rg` stays a soft WARN; `engram` is optional in `lib/hw/deps.conf`.
- Spec-driven development is gone for good: `hw <lane> <task> --sdd <value>`, `hw next --sdd <value>` and a brief's `sdd:` key are no longer read. Each prints ONE line saying spec-driven development was removed and the flag or key is ignored, never a refusal, so older briefs that still carry `sdd:` dispatch as before. The `--sdd` help rows, the zsh completion entries, the `sdd` field of the run receipt, and the `--sdd` sections of INSTALL and REFERENCE are removed.

### Fixed
- An executor that reported `--blocked`, was resumed by `hw ruling`, and had reported `--blocked` a second time while the ruling was being sent (the stop hook nudges it, because the resume sets its `done` aside before the send) can now close with `done-invoker`: the ruling consumes that report's `done` and `blocked-waiting` as well, instead of leaving the executor refused with "no ruling has resumed this task" until the brainer sent an empty second ruling. A task nobody has answered is still refused.
- `brain relaunch`, `brain <lane> --resume ID` and `brain restore` resume a conversation under the account
  that holds its transcript, whatever the lane declares, so a lane declared `default` whose session lives in
  the personal account no longer comes back "No conversation found". A plain-shell `brain relaunch --all`
  finds those sessions, `brain restore` picks the newest transcript of the lane in any account, and stderr
  names whether the account came from the transcript or from the lane's default.
- `brain relaunch` refuses (FAILED, non-zero exit, the brainer left running) a brainer whose session has no
  transcript, instead of starting a new conversation in its place.
- `docs/REFERENCE.md` no longer describes `lib/hw/*.sh` modules and a `docs/layout.md` that do not exist, `docs/INSTALL.md`
  no longer names plugin scripts the export does not ship, and the link to `CHANGELOG.md` in `docs/RELEASE-NOTES.md` points
  at the file.
- `hw review` works on an installed brain. The installer now puts the reviewer's brief templates (`docs/REVIEW-BRIEF.md`,
  `docs/REVIEW-DELTA-BRIEF.md`) in the brain; before, the first `hw review` died on `open <brain>/docs/REVIEW-BRIEF.md`.
- A review tier whose plugins (`thermo`, `tests`, `ponytail`, `pstack`, optional installs) are not installed reviews without
  them instead of briefing a reviewer for skills it cannot call, and the dry run says which ones are missing in one line.
  A plugin the build's `review:` or the lane's `review_default` names is still required.
- `hw` on herdr-core no longer dies with "shows neither status=working nor a turn" when the executor is already on a first
  turn longer than 30 s: claude's spinner in the terminal title now proves the brief landed.
- In the herdr app, a markdown file that opens with YAML front matter (a brief's `kind:`, `requested_by:` …) shows it as a yaml block, one key per line, in Files, Issues and the viewer; it was joined into one paragraph.
- `hw reap` no longer panics when a task's `.hw` directory vanishes while it checks whether the task reported long enough ago.
  An expired cache tree whose occupants `lsof` cannot list is now judged by the same helper in both reap paths, and the
  unreadable case is tested.
- `hw review <lane> <task> --lift-cap --dry-run` no longer dispatches for real: a flag given as the `--lift-cap` reason is refused ("--lift-cap needs the reason").
- The plugin-review closing no longer tells an executor to launch the review agent in the foreground only; a background launch proves once it completes (as done-invoker already proves it).
- A green executor pre-commit prints the `DEFERRED` lines (the Go partitions left to the brainer's batch).
- A refused `hw next` re-task of a kept reviewer says how to leave the rerun loop (`hw done <pane>`).
- foreman-files link handler: a `file://localhost/` test case; the README no longer claims a remote file keeps the app's opener.
- The first page of `hw help` no longer shows an example that a fresh `foreman-setup init` brain refuses. `hw train add demo hello`
  failed there (`hw train: demo's checkout is not brain …, so it has no train`), because `init` makes `demo` on a toy repository and
  `hw train` is for a lane whose repo is the brain itself. The row now says so and carries no example.
- `hw status <lane>` and the `hw` picker say `lane`, not `project`: ``scoped to demo — `hw status` with no lane adds the cross-lane checks``,
  the picker's `lane >` prompt, and the `DRIFT` and `no agent detected` lines that said "the project's space".
- The Files panel and the issue and viewer panes draw a markdown pipe table (an executor's `checks.md`) as aligned columns
  instead of one run-on paragraph.
- The status line draws again in a session started outside a login shell (a `brain relaunch` from a detached process): `statusline-usage-tee` adds `~/.bun/bin` to `PATH` when the status line command is not found.
- `setup/go-test-core.sh --bless` no longer exits 75 inside an executor when run the documented way, under `setup/heavy` in the background: the 90 s executor budget caps only a foreground narrowed run.
- The release cut's notes cover accepts `setup/releases/highlights/VERSION.md`, the file `setup/release/notes` requires, in the notes commit.
- Two test subjects that run under `env -i` (828, 1381) pass `HW_HOUSEKEEPING=0`, so they no longer start a background reap.
- The batch gate's subject-deps re-measure commits rows on main only when the commit it verified is main or an ancestor of it; an unmerged batch branch no longer leaves a fresh row that replays a false green.

## [1.2.0] — 2026-11-20

The release candidate 1.2.0-rc.2, promoted with no change.

## [1.2.0-rc.2] — 2026-11-20

### Added
- `hw reap --apply` removes what it used to keep, so leftover worktrees stop piling up: a worktree whose hw lock outlived its
  dead executor (no pane in it), a detached tree under the cache (a gate, a cut, a triage base) once it is over a day old,
  and the dirty or unmerged worktree of a task that reported over a day ago. Before a dirty or unmerged tree goes, its
  uncommitted diff, untracked files and unrebuildable ignored files are copied and verified into
  `<archive>/<lane>/<date>/<task>/`; its branch is never deleted. A live pane, a live lease and a lock of anyone else's
  still keep a tree. What reap archived is pruned after 30 days.
- `hw status` starts `hw reap <lane> --apply` in the background (`nice`, never waited for) when a lane is over its worktree
  threshold, at most once a day per lane; the `! N worktrees … hw reap` line says that a reap was started.
- The independent review of a UI build looks at the screen: the `review:` list takes `qa`. The reviewer runs the lane's own
  `qa-tester` agent once, on the dev server hw starts on its worktree at the reviewed head (`--dev-server` is passed for a lane
  whose dev server is opt-in), with the build brief's `## Do` and `## Verification` as its cases, at 375 and 1440 px. One
  browser launch, closed with `bin/browser-close`; the captures go into the PR description's one `## Review` section through
  `bin/gh-attach`, never a comment; a failed case is a blocker. done-invoker proves the Agent call of `qa-tester` from the
  reviewer's transcript and refuses a `review-skip:` of it.
- `qa` is refused at dispatch in a lane with no `qa-tester` (`<checkout>/.claude/agents/qa-tester.md`) or no dev server
  (`devserver.start` always or opt-in), and by `hw review --here`, which starts none: every path to the reviewer names what is missing.
- A lane's `ui_paths` (projects.json: a `dir/` prefix, a base-name glob such as `*.tsx`, or a whole-path glob) says what its diffs
  call UI. A build whose diff touches it gets `qa` by default in a lane that has `qa-tester` and a dev server, unless its
  `review:` is a list or `none`. The two lanes that have a `qa-tester` set it.
- `hw status` says, once a day, whether the build → merge bottleneck is gone: one line with the last report and its date
  (test-wait share of build wall, verdict-cache replay overall and per actor, review and fix rounds per build), and an
  `ALERT` line naming every number over its threshold (`setup/measure/throughput-thresholds.json`: test-wait > 50%,
  replay < 50%, review rounds > 2, fix rounds > 1). The measurement is `setup/measure/throughput.py`: read-only over
  the last 24 h of transcripts, the one-test guard's log and the runner's `verdict cache` lines; `hw status` starts it
  in the background (`nice`) when the last report is over a day old and never waits for it.

### Changed
- A reported task's artifacts are removed after 14 days instead of 30 (`retention.artifact_retention_days`; backups keep 60).
- The release's full-suite verdict is the one cold run. `setup/verify-for-push` records `cold=1` in the full verdict it
  caches when `HW_TEST_NO_CACHE` was in force for the whole run and `cold=0` otherwise, and `setup/release/cut`'s `test-hw`
  gate refuses a `cold=0` verdict, or an incremental one whose base is `cold=0`, naming the command that records the cold
  one: `HW_TEST_NO_CACHE=1 bash setup/verify-for-push --full`. The push gate and the batch gates keep replaying.
- A build whose diff touches the lane's `ui_paths` gets `qa` added to an explicit `review:` list too (a lane with `qa-tester` and
  a dev server); only `review: none` turns it off. The dispatch manifest says `qa` was added by the UI default and names the
  first UI file. Before, an explicit list such as `review: [tests]` kept the reviewer off the screen.
- `setup/suite-data/subject-deps.txt` is now measured (`setup/measure/subject-deps.py`, access-time method, every
  `setup/tests` subject): `setup/verdict-cache` keys a bash subject to the files it read instead of the whole tree,
  so a subject reruns only when something it read changed. Until now the file was header-only and the cache replayed
  0–1% of a gate. Subjects red in the measuring clone stay unmeasured (keyed to the whole tree).
- A green whole fast gate run outside an executor re-measures its stale rows on its own: `setup/test-hw` starts
  `setup/measure/subject-deps-refresh` detached, which measures them under `setup/heavy` and commits only
  `subject-deps.txt` on main (`setup/commit-tree --onto main`; a refused commit retries once). The gate does not wait,
  and an executor never re-measures: it only falls back to the whole-tree key.

### Fixed
- `bin/statusline-usage-tee` no longer fills `~/.cache/hw/statusline-tail`: a copy cut off by the status line's next refresh
  left a `.<key>.<pid>` file for good (404 files, 1.9 GB measured); a trap removes it, and a refresh no longer rewrites the
  tail of a transcript that did not move (or grew under 256 KB).
- `setup/test-hw` removes the detached merge-base worktree of its label pass when the runner is interrupted or killed inside
  the pass; it used to stay registered in the repository.
- The daily auto-reap no longer removes a detached tree under the cache (`~/.cache/hw`, `hw-run-tmp`) that a live process
  works in: `hw reap` keeps it at any age, and its plan line says why (or that `lsof` could not say). Two `hw status` at
  once now start exactly one background reap: the daily stamp is claimed atomically (`flock`), not checked and then written.
- `review: []` in a build brief is the same as `review: none` for the UI default: a UI diff no longer gets `qa` added to a
  reviewer the brief turned off.
- The review round cap counts each round once and knows a fix brief's parent. A build brief with `base: task/<parent>` and no
  `round_of:` is a round of `<parent>` (a trailing `-rN`/`-fixN` is stripped when that family's brief exists); an explicit
  `round_of:` still wins. A second `hw review` of the same build at the same head, while the first is dispatching or recorded,
  dispatches and records nothing and names the reviewer that owns the round. When `hw next` to the kept reviewer's pane fails,
  `hw review` reports it once and dispatches no second reviewer for that round.
- A measured row of `setup/suite-data/subject-deps.txt` that went stale no longer replays a green. Each row carries the
  stamp it was measured at (the subject plus every library it visibly sources: `setup/verdict-cache stamp`); when the
  stamp moves, `setup/verdict-cache` keys that subject to the whole tree instead of its old read set, so an edit that
  makes a subject or its `_common.sh` read a new file reruns it when that file changes. `verdict-cache stale` lists them.

## [1.2.0-rc.1] — 2026-11-20

### Added
- `bin/ledger`: one small file per lane (`<lane>/ledger.md`: orders in force, items owed, facts handed over)
  that a brainer writes with `ledger add|done|show`. A SessionStart hook (startup, resume, compact) puts it
  back into the brainer's context after compaction; executors never see it.
- `hw done` on a task whose brief says `asked: investigate` and whose run reported done adds
  `act on <lane>:<task> — engram #<ids>` to the lane ledger's Owed section, once per run; a build or a
  blocked report adds nothing.
- `hw review` re-checks a build that was reviewed before on the delta only: from the last reviewed head (whatever its
  verdict) to the new head, tiered on that delta, with the prior review.md to mark row by row as resolved or open. A
  merge of main into the branch is not counted as the fix. It re-tasks the live reviewer when it can (`hw next`) and
  starts a fresh one on the same delta otherwise. A brief may declare `round_of: <parent task>`; dispatch records the
  parent's last verdict in the receipt and refuses `review: none` on a fix round.
- `hw review <lane> <task> --model <m> --effort <e>` overrides the reviewer's model and effort; the dispatch validates them and the manifest shows them as chosen.
- A lane can add pieces to every reviewer of its builds: `review_default` in
  `projects.json` (`thermo`, `tests`, `ponytail`, `pstack`, `comment-sicko`),
  joined after the build brief's own `review:` list, each piece once.
  `judgment-day` stays a per-brief risk call and is refused there.
- `comment-sicko`, pstack's comment review agent, is now a `review:` list item
  for the reviewer; it is launched report-only, in the foreground or the
  background.
- `review_post: pr-description` (`projects.json`) has the reviewer write its
  findings into one `## Review` section of the PR body, never a comment.

### Changed
- `docs/BRIEF-TEMPLATE.md` is a short fill-in form (goal, context with premises, limits, done when,
  verification fence, mechanism) with the used keys only; `hw help flags` owns what a key means.
- The executor prompt now carries three rules the template could not deliver: a dropped item is a
  `pass` row with `dropped: <proof>`, the smallest change that meets Done when, and (setup builds)
  the manifest row and test-budget row a new file needs.
- `hw help flags` now documents every brief key the template's comment block used to (release and its
  env-from/env-diff/screens/qa, rehearsal-of, authorizes, secrets, kind, requires, placement, worktree,
  database, invoker, ...), and says the template only lists the ones in use.
- The isolated-herdr QA recipe and the leak-detector text moved from the template to `hw help advanced`.
- The template's live frontmatter keys are bare (a hint is a comment line of its own): hw reads a value
  to the end of the line, so a brief filled in from the old template was refused at dispatch.
- The checks a setup build runs that no tool prints (budget gate, timing claims, mutants, a pi leg, PR
  checkouts, after-merge installs) live in `setup/runbooks/setup-build-checks.md`, named by the setup
  executor prompt; the smallest-change rule reaches every build, not only one that owes the review.
- `setup/commit-tree` refuses a red touched subject only when it is green on the base too: a red subject is
  re-run once on the parent through `setup/test-hw --base`, and red there as well prints
  `RED ON BASE TOO <subject> (not this commit's; allowed)` and the commit goes through. A base that cannot be
  measured (timeout, no verdict, over the 180 s allowance) still refuses, saying so.
- The lane ledger is written by the tools, not by a rule: `hw <lane> <task>` leaves `<task> running in <pane> (auto since <date>)`
  in the lane's Owed (one line per task, a re-dispatch replaces it; a dry run, a brief that did not land and a review run leave none), and the
  admitted report (`done-invoker` delivered, or `hw done`) marks it ` — done <date>` or ` — blocked`, and `hw done` of a run that
  never reported marks it ` — closed <date>`. The ledger cap still holds: a write that would pass 4096 bytes first drops auto
  entries (done, closed, blocked, then running; oldest first), never an order, a fact or an item a person added. Only the
  `(auto since <date>)` mark makes an entry auto, so a hand-written `x running in y` item is never reclaimed.
- `bin/ledger hook` ends with a footer naming the write commands (`ledger add order|owed|fact`, `ledger done <n>`), also for an
  empty ledger; the sentence in the brainer rules that said the same is gone.
- An executor's pre-commit no longer queues the Go partitions whose estimate is over
  `touched_budget_seconds`: it names them in the last lines for the brainer's batch gate
  and still runs its bash subjects (one `bin/` file paid ~12 minutes of Go before). A
  person's commit, and the batch gate, run them as before.
- The pre-commit no longer says "the whole fast gate's verdict is still owed" after a
  selected gate.
- `hw done` carries an approval at an ancestor of the head when the commits since have no code, and refuses
  `--accept-review` when they have: it prints the `hw review` command for the delta instead.
- `hw next` records `review_of_t<n>` for a re-tasked reviewer, so its verdict is held to the head its worktree is at.
- `hw review --lift-cap` takes a reason that starts with a dash, and a failed dispatch's retry carries the flag.
- `hw review` dispatches a reviewer for a prose-only fix after changes-needed (it said "no code changed" while `hw done`
  denied, so `--accept-review` was the only exit); after an approve it still dispatches nobody and `hw done` carries it.
- The review round cap counts the reviews of every task in a `round_of` chain (the builder and each fix task), so a 4th
  review of the chain needs `--lift-cap` instead of starting again at 1 on each fix task.
- `hw review` runs the reviewer at `--effort medium` on tier S (1-400 code lines; a delta re-check is tiered by its own delta); tier L, and S or L with `judgment-day`, keep `high`. A re-tasked reviewer keeps the effort it was launched with, and the plan says so. The model stays `opus`.
- `done-invoker` proves a review agent launched in the background (Claude) from
  its `<task-notification>` reporting it completed, the way a background judge
  is read: the launch alone proves the start, so a background
  `pstack:comment-sicko` that never completes (or fails) is refused like a
  missing one. The reviewer cannot force a foreground run, and its brief no
  longer asks for one.
- `hw review` dispatches at most 3 reviews per build. The 4th is refused, naming both exits:
  `--lift-cap "<why>"` (the reason lands in the build's receipt as `review_cap_lifted`), or close the
  build with its open review rows moved to KNOWN-LIMITATIONS.

### Removed
- The template's Committing, QA, Reviewing PRs, Access, When you finish, After merge, If you get
  blocked, Notes and In/Out of scope sections, and its 9 KB key-comment block.
- The independent reviewer no longer writes `checks.md` requirement rows (one `pass` per piece: 1096 `pass` and 0 `fail` in the
  review-system eval) nor the `nit` severity (427 rows nobody read). `review.md` keeps `blocker`, `should` and `follow-up`; `checks.md`
  holds only the function table. `hw review` stops writing `checks_required` for a reviewer, and `done-invoker` no longer asks a
  reviewer for a row per piece: each piece is still proved from its transcript.
- The delta re-check no longer asks for new `should` and `follow-up` rows: it reports a `blocker` its delta caused, or approves; a `should`
  it sees is one line under `## Backlog`.

### Fixed
- `channel-send claude <target> --reply-hold <file>` now works when the target is an
  hc terminal: the target is turned into an hc target before the hold is checked, so
  every flag the hc route takes works through `claude` too.
- `channel-send claude <target>` now reaches a claude session that lives in an hc
  terminal (a brainer): it names the terminal by address, name or session id and
  delivers through the hc route, with the same proof and exit codes. It used to
  refuse with "use the herdr route", a route those terminals do not have. A
  target held by no herdr pane and no hc terminal is still refused, now naming
  `channel-send hc <terminal-name>` and `hc ls`.
- A product executor can now run `gh-attach` (`gh-attach --check`, `gh-attach <owner/repo> <n> <image>… [--comment …]`)
  as `docs/gh-attach.md` tells a brief to hand it over. The brain guard refused it, so every UI brief that followed
  the documented pattern blocked. Only `gh-attach` was added; writes into brain are still refused.
- The ledger hook now prints for every lane's brainer (it no longer requires the engram label `brain`, which a lane's
  brainer does not carry), and also on `/clear`.
- `bin/ledger` keeps a line a person hand-edited into `ledger.md` instead of dropping it, takes a lock around
  `add`/`done`, and does not add an Owed item that is already there.
- `hw done` names engram ids only as `engram #N` or `#NNNN`+, not any `#N`. Limit: in a chained session only the last
  report's Owed line is written.
- A line above the first heading of `ledger.md` stays there; it was re-filed into Handed over on the next write.
- `ledger show` and `ledger done <n>` number from one place, and an expired order is dropped together with its indented
  continuation line only: an unindented line a person typed after it stays.
- The brainer handback guard (Stop hook) holds every lane's brainer, not only the one labelled `brain`: it asks the same question
  as the ledger hook (neither `HW_TASK` nor `HW_RUN` set).
- `hw next` no longer refuses a re-task brief whose `model:` or `effort:` equals what the pane runs when the
  dispatch line carries a suggestion after its `(chosen)` mark: the value is read up to the first mark, wherever
  it sits. `hw review`'s re-task of a kept reviewer stops falling back to a fresh dispatch for the same reason.
- `HW_TEST_CHANGED` set to a path that is not a readable file exits 2 naming it, instead
  of widening to the whole fast gate.
- The executor sleep-poll guard's refusal of a backgrounding `&` quotes the `&` with 20
  characters of context on each side instead of the first 120 characters of the command.
- Two dispatches of the same task no longer race: the second says `being dispatched by pid N`, waits (at most
  15 minutes) and then reuses what the first built, instead of failing half-way (seen as a duplicate
  `CREATE DATABASE` when a brainer ran `hw review` while done-invoker was already dispatching it). The lock
  leaves no file behind.
- A build's done report ends with `review: done-invoker dispatches it right after this report (reviewer <task>)`
  when the review is owed, so the brainer does not dispatch it a second time.
- `done-invoker` read `run_in_background` as a bool, but Claude Code records the
  string `"true"`: the whole assistant line was dropped, taking background
  judges and a Skill call of the same message with it. Both shapes are read.
- A review agent counts as background by what its `tool_result` says
  ("Async agent launched"), not by the input flag alone (most async launches
  carry no flag): such a call proves only once its notification says it
  completed, a foreground one proves as before, and judges are untouched.
- The `review_post: pr-description` block stops before any edit when
  `gh pr view` fails, instead of replacing the whole PR description with the
  Review section.
- The same block replaces the `## Review` section of a CRLF body instead of
  adding a second one.
- A fix branch that merged main is measured at its own lines: `hw review` starts the diff at the merge-tree of its base and the lane's
  newer commits (ledger-writers-fix2 counted 162 files, tier L, for a 30-line fix), and the plan's base line says how.

## [1.1.0] — 2026-11-19

The release candidate 1.1.0-rc.1, promoted with no change.

## [1.1.0-rc.1] — 2026-11-19

### Added
- `browser-close --run <run-id>` closes every browser a run started, found by the run's own marker (`HW_RUN` or its per-run
  `TMPDIR`) in the process environment, so a lane script that picked its own profile and namespace no longer escapes. It lists
  what it closed by pid and profile, and signals nothing while the run still has a live process of its own (exit 3).
- `hw status` names a browser that is still alive for a run that is already closed ("browsers alive for closed runs").

### Changed
- The release cut now checks a FULL-suite verdict recorded outside it instead of running a suite of its own: a `gate=full` verdict (macOS from `setup/verify-for-push` or Linux from `run-suite.sh full`, any platform) for the exact tree, its docs-only cover, or the release-notes cover of an ancestor's. Covered, the cut skips the fast gate (a full run contains it) and says so; not covered, `test-hw` goes red (`REFUSED: no FULL-suite verdict`) naming the subjects no green verdict vouches for. Before, the cut passed on the fast gate alone, which runs only the subjects of 1.7 s or less, so the 1.0.0 cut shipped with 816, 821 and 842 red. The cut's fast-gate reuse, notes-over-`.fast` cover, Linux incremental run and own fast run are gone.
- `setup/release-standard.md` and the cut checklist say the new rule: the full run is the brainer's, once per merged batch (`setup/verify-for-push`), and a release needs it on the merge tree first.

### Fixed
- `hw done`, the close `done-invoker` starts and `hw reap --apply` now take the run's browsers with them. Before, the headed
  Chrome for Testing windows of a lane's QA script outlived their executor for days.
- Subjects 816 and 821 (the contract and anchors of receipt/log/handle/help) were retired and ran in no gate, so their drift went unseen; they run in the full suite again.
- An ambient `HW_TEST_ONLY`, `HW_TEST_RESULTS` or `HW_TEST_CHANGED` can no longer turn the export's fast gate (the cut's one suite) into a partial run.
- `hw review` no longer refuses the brief it just wrote when the reviewed task's name contains "verification" (for example `hw-done-900s-verification`). The generated title `# Independent review of <lane>:<task> @ <sha>` was read as a Verification section with no runnable command; the dispatch check now skips a level-1 document title. A `## Verification` heading still counts, first or not.
- `hw done`'s verification timeout now says what it waited for: the command, its last output line, and why `setup/test-hw` with no changed paths (an empty `git diff`, a merged branch) runs the whole fast gate, 8-12 minutes, rather than a hang.
- A branch merged into the lane's own base ref (`base_ref_prefix` + `base`, not a hard-coded `origin/`) is still skipped by `hw done`'s verification, and one merged only into a local base of a lane that reads `origin/` is verified.
- `hw review` skips front matter before looking for the brief's title, so a comment line there no longer hides the title from the Verification check.
- `hw done` no longer spends its whole 900 s verification ceiling on a task that has nothing left to verify. A clean checkout whose HEAD is already an ancestor of the lane's base (merged by `setup/merge-task` or a PR) is receipted `verify_run skipped — merged`, and a task with no checkout of its own (reaped) is receipted `not run — … holds no checkout of this task` instead of running the gate against the lane's main checkout. An unmerged branch is still verified.
- A build that reports `done-invoker --blocked` while its pane is kept (chaining lease or legacy keep) is now marked waiting for a ruling, so `hw ruling` resumes it as the executor prompt promises; the lease only decides how long the pane lives. The blocked report names whichever clock fires first (the lease's expiry or `hw reap`).
- A chaining lease that expires and closes the pane of a blocked task now ends the wait (`blocked-waiting` becomes `blocked-closed`) the way `hw done` does, so `hw status` and the cockpit stop offering a ruling to a closed pane.
- The top-tier refusal on explore/audit/design now names the real source of the model when a lane floor or a lane default chose it («<lane>'s floor is opus» / «<lane>'s lane default is opus») instead of saying the task «is declared» top tier, and for a floor it points at `decision:` / `--model-why` or `--model sonnet` with `--below-floor-why`, never a bare `--model sonnet` the floor would refuse.
- `hw review` now dispatches the reviewer with `--worktree new` (not under `--here`). The reviewer's brief says `asked: investigate`, which since the investigate default means `worktree none`: the reviewer got no checkout, so its `git rev-parse HEAD` check could not pass and `done-invoker`'s head gate read the workdir HEAD as `<unreadable>` and refused the close.
- The suite's temp root (`~/.cache/hw-test-<uid>`) no longer fills up: `setup/test-hw` gives each job its own `TMPDIR` and removes it after the job, whatever its exit (a KILLed subject, or one whose own `trap … EXIT` drops `$TMP`, leaves nothing); a contract world is removed when its case gets TERM or INT; the pi driver and the test-built `hw-core` remove their scratch directories.
- New `setup/hw-test-prune`, run by `setup/test-hw` at the start of a run: removes entries older than 24 h that no live process holds (versioned `*.vN` caches are kept) and says how many.

## [1.0.0] — 2026-11-18

The release candidate 1.0.0-rc.4, promoted with no change.

## [1.0.0-rc.4] — 2026-11-18

### Added
- The consultant is a standard hw holds: `kind: design` + `asked: investigate` +
  `decision:`. It defaults to fable at effort low (`effort:` in the brief raises
  it) and its prompt carries the delivery format (verdict first, facts with
  file:line, one recommendation, steps as one brief each, UNESTABLISHED marked).

### Changed
- `asked: investigate` defaults to `worktree: none` unless `requires:` names `repo` or `database`; `--worktree new` still wins
  and the manifest says which one decided.
- Opus or fable on `kind: explore`, `audit` or `design` is refused unless the
  brief has a `decision:` line or the dispatch has `--model-why` (`review` is
  exempt). A model hw cannot rank is not top tier.
- `kind: design` with `asked: build` goes through the build ceiling: opus needs
  `top_tier_why`. `design` + build keeps opus as its default.
- `fable` is ranked beside `opus`, so the manifest's suggestion note reads it.

## [1.0.0-rc.3] — 2026-11-18

### Added
- `hw review <lane> <task> --account <name>` runs the reviewer on that account.
  The flag goes to the reviewer's dispatch as it is, so the same parity check,
  refusal and `account` manifest line apply (`--dry-run` shows it). Without it
  the reviewer keeps the lane's default account.

### Changed
- The guard's verb finder and builtin check read one table of precommand words. hw-core's "brain guard present" checks (dispatch, revive, `hw done`'s leak scan) read one list, which also requires the two modules the guard imports, `setup/guards/deny_brain_writes_shell.py` and `setup/guards/deny_repo_writes.py` (without either it fails closed on every call).
- Fail-closed costs, measured on 5426 product-executor commands (KNOWN-LIMITATIONS L2): 154 refused (the last round 127). Among the 27 more, a brain-naming command that reads an assignment while its text holds a `(` even inside quotes (`MSG="done (x)"; done-invoker "$MSG"`), and a heredoc fed to `python3` in a command that names brain. Write such a value where it is used, and such a script to a file.
- Fail-closed cost, measured on 5426 product-executor commands (KNOWN-LIMITATIONS L2): 162 refused (the last round 154). The 8 more are a `cat > file <<'EOF'` in the same command as a brain program called with a `(` in a quoted argument (`done-invoker "done (x)"`): run the heredoc in a command of its own.
- Fail-closed cost, measured on 5426 product-executor commands (KNOWN-LIMITATIONS L2): 169 refused (the last round 162). The 7 more are a `cat > file <<'EOF'` in a command that also holds a `|` and names brain: run the heredoc in a command of its own.
- An unknown word that is only data is allowed again (round 15 refused it anywhere in a writing command): `make test; echo "rc=$?" >> "$HW_ARTIFACTS/x"`, `cmd | tail -5; echo "exit=$?"`, `ls -la ${TMPDIR:-/tmp}/x.* | head`, `ps > /tmp/ps.$$`. Still refused, fail closed: an unknown word as an operand of a writing command even where it cannot reach brain (`cp "$f" "${f%.txt}.bak"`, `gh … ${PR:-1}`), and an unknown word in a command with a rename, `exec`, a function or a pipe into `tee`. Spell the word literally.
- Docs: the README is a short tour (what foreman is, install, the first dispatch, links); the herdr app, the tools table and the comparison with similar tools moved to REFERENCE.md. The docs no longer describe Codex, OpenCode, the Spec Kit flow or `hw unstick`.
- `hw wait` and `hw next` judge a blocked pane by its screen alone: the "settled" verdict and
  `hw wait` exit 5 came from an OpenCode endpoint and are gone, and the
  `hw unstick` advice with them (`channel-send` keeps its own exit 5, an unconfirmed
  delivery). A blocked/stuck pane whose completion tokens are
  delivered is still re-tasked without `--force`.
- A `projects.json` written by `install.sh --vendor opencode` still loads: `opencode_config_dir` is accepted and
  ignored for one release, and a lane with `vendor: opencode` or `codex` opens a Claude brainer. Dispatching an
  executor of that vendor is refused naming the removal.
- The pi executor now asks the same Python write guards the Claude hooks run (`deny_repo_writes.py` through the new `setup/guards/deny_repo_writes_ask.py`, and `deny_brain_writes.py` directly), one spawn per question (measured 2026-11-17: median 40 ms, p95 76 ms a spawn). A guard that does not run, or answers anything but the shape asked for, refuses that call (and only that one: the next call asks again). Every guard now starts with `python3 -I` (the pi spawns, the Claude shims and the hook commands), so a `usercustomize.py` in the user site can no longer stand in for it.
- `hw help launch` says a lane whose `vendor:` is `codex` or `opencode` is no longer supported, in the words of the
  dispatch refusal, instead of "no flag needed".
- `hw wait` and the `hw next` gate share one witness rule (a moved screen is live, anything else unknown).
- `docs/KNOWN-LIMITATIONS.md` is three entries now (macOS and Linux only; the guards are a tripwire, not a sandbox; foreman needs herdr and Claude Code), each as the limit, why, and the workaround. The version floors in `docs/REFERENCE.md` are stated as the versions foreman was tested on; the Windows, first-run, `--permissions ask` and install notes live in `docs/INSTALL.md`.
- `hw next`: the `t<seq>` run directory is made only once the lease gate has passed, instead of being made first and removed on a refusal (no change in what a refusal leaves behind).
- The pi guard's measured cost in the changelog agrees with `docs/pi-vendor.md` (median 40 ms, p95 76 ms a spawn), and INSTALL
  says the pi adapter needs `/usr/bin/python3`.
- New test 1392: no public doc offers Codex, OpenCode, Spec Kit, `hw unstick` or `--sandbox` outside the files that are history.

### Removed
- The brain guard's simulator of what `${A#…}`, `${A/x/y}` and `${A:2}` give. Such a read keeps its unknown piece and names brain when brain's name or `..` is in its text or in a value it reads, which also refuses `${A:-${B:-../../..}}/brain/…`, `${A/n[^a]/n}` and zsh's `${A:s/…/}` and `${A[2,20]}`.
- `bin/invoker-common.sh` and `bin/state-witness.sh`, the two bash libraries no program read since the invokers,
  `channel-send` and the witness run in Go, with the subjects and mutation guards that only sourced them. The Go witness
  keeps its answers as goldens frozen from the bash's last run, and `hw next`, `hw ruling` (resuming a blocked task) and a dispatch's brief delivery no longer refuse a
  `brain/bin` for lacking `invoker-common.sh`.
- The Spec Kit flow. `--sdd speckit` and a brief's `sdd: speckit` now die with one message, `hw next --sdd speckit` too;
  hw no longer looks for `speckit-*` skills on disk, names an entry command, refuses a sonnet or haiku
  orchestrator, or prints the `framework` and `entry` lines of a dispatch manifest. `--sdd none` and `sdd: none`
  stay accepted, and ignored, for one release. Limitation L14 and the Spec Kit entry of the dependencies table go with it.
- Codex and OpenCode are no longer supported: foreman runs Claude Code and pi only.
  `--agent codex|opencode` is refused with a message naming the two supported agents.
- `brain --opencode`, the `hw unstick` command and `install.sh --vendor` are gone, with
  the OpenCode and Codex routes of `channel-send` (`opencode`, `opencode-tui`, `codex`),
  the OpenCode plugins and turn-end adapter, the Codex guards and hook, `opencode-auto`
  and `codex-channel-session-hook.sh`.
- KNOWN-LIMITATIONS no longer lists Codex or OpenCode; the file holds three limitations, renumbered L1-L3.
- The JavaScript ports of the guards (`setup/guards/deny-repo-writes.js`, `setup/guards/deny-brain-writes.js`) and the JavaScript half of the guard conformance suite and its mutation arm: there is one implementation of each rule now, so the two can no longer drift.
- `--sandbox` and `sandbox: true` in a brief: hw no longer runs an executor under a Seatbelt profile. The flag and `sandbox: true` die
  with one message before anything is built (a dispatch that asked for confinement must not run without it); `sandbox: false` is
  accepted and ignored. `bin/hw-sandbox`, its outbox broker, the arming on `hc` and on `hw revive`, and the `HW_SANDBOX` branch of
  `done-invoker` and `ask-invoker` are gone. The docs that offered it (README, THREAT-MODEL, REFERENCE, INSTALL, BRIEF-TEMPLATE,
  pi-vendor, `hw help flags`) say so no more. Containment is the operating system's job; the guards stay a tripwire.

### Fixed
- The brainer's batch gate under `setup/heavy` (no `HW_TASK`) now waits up to 3600 s for the Go test batch lock instead of dying at 300 s behind an executor's `--bless`; executors keep 300 s.
- The brain guard no longer lets an expanded or quoted value of `env -u`/`-C`/`--unset`, `nice -n` or `timeout` replace the verb after it: `env -u 'HW_TASK' hw reap setup --apply` and `env -u "$X" secret-unlock --auto` are denied again, and a quoted literal (`env -u "HOME" rg x <brain path>`) is a literal. A wrapper word that may split into several (dash-led `-$(…)`, attached `-u$(…)`, an option word or an assignment such as `A=$(…)`) is also judged as the verb, so `env -u -$(echo X tee) cat <brain path>` is denied instead of running `tee` over the file.
- The brain guard no longer tries to recognise which expanded values may split into a verb (the list missed `"${@:1}"`, zsh `"$arr[@]"`, a quote inside `$(…)`, and a 33-candidate cap let a late one through: each truncated a file in real bash/zsh). A wrapper's option, value or assignment (`env`, `nice`, `timeout`, `command`, `setup/heavy`, `hw secret run`) is skipped only when it is provably one plain word: bare `[A-Za-z0-9_.,:/@%+=-]`, `'…'`, or `"…"` with no `$` (other than `$NAME`/`${NAME}`), backtick, backslash or `[`. Any other leaves the verb undetermined, and a command that names a brain path is refused whatever follows, a reader included.
- Over-refusal that comes with it: `env PATH=$PATH rg x <brain path>` and `env -u X\ Y rg x <brain path>` are now refused. The refusal says why and names the spelling that passes: `env PATH="$PATH" rg …`, `env -u 'X Y' …`. A command that names no brain path is unaffected (`env -u $X rg x /tmp/f`).
- The brain guard judges the WHOLE command once its verb is undetermined, not only the words after the verb: `env -u $V <brain>/setup/heavy -- …`, `nice -n $N <brain>/bin/hw secret run …`, `timeout $D <brain>/setup/heavy -- …` and `env PATH=<brain>/bin:$PATH nice -n $N …` were allowed and truncated brain's own files in real bash/zsh. The refusal now also names single quotes (`env -u 'X Y'`).
- Refused beside it, each shape measured (the classes they belong to stayed open until the next entry, `task-brain-guard-env-unset-fix4`), each a way to run a brain program or write brain that the guard allowed: `timeout -s SIG` / `--signal` / `-k` values were read as the verb (`timeout -s KILL 5 hw reap setup --apply`); `exec -a NAME` and GNU `time -f FMT` / `-o FILE` likewise; a word that expands and spells a program of brain's `bin/` (`env -u {X,hw} reap …`, `$(echo hw) reap …`); a verb that expands to nothing (`E=; $E tee <brain>/x`); a reader's writing flag behind an expanded argument (`sort $O <brain>/x`, `rg $X`, `fd $X`, `find … $X`); a pipe from a brain read into an undetermined verb (`… | env -u $V cat`); and a variable changed by `export A=x`, `read A`, `printf -v A`, `A+=x`, `eval`, a nameref (`$A` after one is a guess, so a wrapper word or verb made of it is undetermined).
- Over-refusal that comes with it: `env PATH=<brain>/bin:$PATH rg x /tmp/q` and a reader with a writing flag (`sort`, `rg`, `fd`, `find`, `sed`, `tree`, `uniq`) given an unreadable argument alongside a brain path are refused. `exec -a NAME cat <brain path>` and `timeout -s KILL 5 rg x <brain path>` are now allowed (the option's value is no longer read as the verb).
- The brain guard skips the value of an `env` option (`-u`, `-C`, `--unset`, `--chdir`, …) only when it is a literal word: a shell-expanded one (`{X,tee}`, `$V`, `$(…)`) is judged as the verb, so `env -u {X,tee} cat <brain path>` is denied instead of running `tee` over the file.
- The brain guard's flat rule admits the two shapes executors use to call a brain program: a heredoc whose delimiter is quoted (`cat > "$HW_ARTIFACTS/checks.md" <<'EOF' … EOF`, then `<brain>/bin/done-invoker …`) and an unconditional literal assignment (`MSG="…"; done-invoker "$MSG"`, `B=<brain>/bin; $B/hw secret check x`), which has exactly one value. Measured on 5426 product-executor commands with the brain at today's root: main refuses 58, the round before last 91, the last round 210, this guard 127 (the 42 above the round before last were each a glob, `$(…)`, unquoted heredoc, block, subshell or brace in a command that names brain).
- Refused now, each allowed by the last round and each a truncation of a brain file or a run of `hw reap --apply` in real bash or zsh: `${X:?$(…)}` and `${X?`…`}` with X unset, a brace holding a quoted or escaped blank (`sort {-o,'<brain>/x/a b'} /dev/null`), a subshell after a reserved word (`! (…)`, `if (…); then`), an assignment chain five deep or after 64 earlier values (`A=<agents>; B=$A; … cat > $E/brain/x`), and zsh `noglob`/`nocorrect`/`-` and bash `jobs -x` before `hw reap setup --apply`.
- `S=<path>; $S "$(cat f)"` is no longer refused (S has one value), and when a verb may expand to nothing the refusal names that variable.
- The brain guard's two admissions are textual whitelists that fail closed (`setup/export/overlay/docs/KNOWN-LIMITATIONS.md` L2). A heredoc is data only behind exactly `'WORD'` or `"WORD"` and fed to no interpreter in its command or pipeline (`bash`, `python*`, `xargs` … one table); any other delimiter spelling (`<<\EOF`, `<<'EOF'x`, `<<'-EOF'`) refuses the command whole, since the guard cannot tell where its body ends. An assignment has one value only in a command whose text holds no `(`, backtick, `{` (but `${`), `[[`, background `&` or reserved word, with no `~`/`=` at its value's start or after a `:`.
- Refused now, each allowed by the last round and each a truncation of a brain file or a run of `hw reap setup --apply` in real bash or zsh: a heredoc after `<<\EOF`, `<<E\OF`, `<<'E'OF`, `<<'EOF'x` or `<<'-EOF'`; `A=~/…/brain/x/f` and `A=~/agents; cd $A` (also `export`, after a `:`, zsh `A==hw`); an assignment after `||` holding `$(:;)`; an assignment inside `if …; end; …; fi` or `time -p while`; `jobs -rx`/`-r -x`/`-xr hw reap setup --apply`; `bash <<'EOF'`, `cat <<'EOF' | bash`, `python3 - <<'EOF'` and `xargs rm <<'EOF'` with a relative brain path; `patch <<'EOF'` naming one; `A="-o ../brain/x/f"; sort $A`.
- The brain guard's last denylists are allowlists that fail closed (`setup/export/overlay/docs/KNOWN-LIMITATIONS.md` L2). A quoted heredoc is data only for a data consumer (`cat`, `tee`, `jq`, `git commit`, `gh pr`, `done-invoker`, `ask-invoker`, `hw`) alone in its pipeline, in a command whose text has no `(`, `{`, backtick or descriptor past 2; any other heredoc is code, and the interpreter table no longer decides it. A variable the command assigns is read flat only as `$NAME` or `${NAME}`; any other read of it (`${A:-}`, `${A#…}`, `${!A}`) is not flat and is read with every value it may give, empty and a literal default included. A heredoc body of more than 512 paths names brain instead of being cut at 512.
- Refused now, each allowed by the last round and each a truncation of a brain file or a run of `hw reap setup --apply` in real bash 3.2, zsh 5.9 or bash 5.3: `false && A=x; cp /dev/null ${A:-}../../../brain/x/f` (and `${A#…}`, `"${A-}"`, `sort -o`, `${A:-<brain path>}`); `cat <<'EOF' |` with the interpreter on the line after the body, `| (bash)`, `| { …; bash; }`, `| tee … | bash`, `> >(bash)`, `exec 3<<'EOF' … bash <&3`, `bash -c "$(cat <<'EOF' …)"`, `| awk '{system($0)}'`, `ed <<'EOF'`, a `patch` body padded past 512 paths; a `<<\EOF` heredoc inside a backtick; bash 5.3's `${ cmd; }` and `${| cmd; }`, read now as command lists.
- The brain guard no longer takes a brain program for a heredoc's data consumer: `hw secret run item --as V -- bash <<'EOF'` execs bash on the body, and was allowed. A quoted heredoc is data only for `cat`, `tee`, `jq`, `git commit` or `gh pr <verb>`, written as the bare name or a path in `/bin`, `/usr/bin`, `/usr/local/bin` or `/opt/homebrew/bin`, with no assignment before it and its subcommand as the next word (`git -c alias.zz='!bash -s' zz commit`, `./cat`, `PATH=/tmp/d cat` are code). The command around it may hold no `|`, `&`, reserved word (`for … done | bash`, `case … esac | bash`, `coproc bash`), no descriptor the guard cannot read (`>&p`, `>&"$FD"`), no `alias`, `hash` or other builtin outside the flat ones, and no PATH or array-element assignment (`setup/export/overlay/docs/KNOWN-LIMITATIONS.md` L2).
- A read of a variable that is not a plain `$NAME`/`${NAME}` keeps its unknown piece, so the known start before it still names brain (`../../../${A:+brain}/x/f`, `${A/x/brain}`, `${A%Z}`, `${!B}`), and is read with what its form may give: a default's or alternate's text (`${A:+../../..}`, `${HOME:+…}`, a quoted default), every part of a cut or substring, a replacement.
- An unknown piece of a word may be empty: `cat /dev/null > $UNSET../../../brain/x/f` (a flat command) is refused.
- bash 5.3's `${ cmd; }` inside an unquoted heredoc body, a `${…}` or an arithmetic is read as a command list.
- The brain guard no longer reads a heredoc fed to `git commit` or `gh pr` as data: each runs the editor that `GIT_EDITOR`, `EDITOR`, `core.editor`, `GIT_CONFIG_*` or `GH_EDITOR` names on the body (`export GIT_EDITOR='bash -s'; git commit <<'EOF'` ran the body). A quoted heredoc is data only for `cat`, `tee` or `jq`, in a command that exports nothing to it: no `export`, no assignment of `PATH` or of a name the environment holds (`setup/export/overlay/docs/KNOWN-LIMITATIONS.md` L2).
- A command the guard cannot finish reading is denied: past 5 seconds of its own work it denies naming the timeout (and the kernel ends it past twice that of CPU), and both of the brain guard's Claude Code hooks carry `"onFailure": "block"`, so a hook that fails or times out blocks the call. `echo ${PATH//*a*a*a*a*a*a*a*a*Q/x}; …` kept the last guard busy past Claude Code's 60-second hook timeout, which let the command run.
- `$PWD`, `${PWD}` and `~+` before any `cd` are the payload's cwd again: `cat /dev/null > "$PWD/../../../brain/x/f"` is refused, as on main.
- The brain guard refuses a path it cannot know instead of reading its text: a word, redirect or here-string that starts with a read the guard does not expand (`${A/x/}`, `${A%…}`, `${A:-…}` of an assigned name, `${!A}`, zsh's `${~A}`, `$~A`, `$A[…]`, `$A:s/…/`, `$_`, `$PWD` after a `cd` it cannot follow), or holds two, is refused with "spell the path literally". `A=<agents>/bxrain; cat /dev/null > ${A/x/}/x/f` and `> ${PWD%/work*}/b?ain/x/f` wrote into brain. A reader's argument (`echo ${PWD##*/}`) is still allowed when no pipe, subshell or substitution takes its output on.
- One cwd model: `cd`, `chdir` and `pushd` are followed where they surely run, `&&` runs what follows them in their target, and a `cd` that may fail or not run (`cd x 2>/dev/null; …`, `false && cd /tmp; …`), one in a subshell, a pipeline or a function, `cd -`, `popd` and `eval` leave the cwd unknown. `$PWD`, `${PWD}`, `~+`, `$OLDPWD` and `~-` are that cwd. `cd ../../..; cat /dev/null > $PWD/brain/x/f`, `chdir ../../..; … > brain/x/f` (zsh) and `(cd /tmp); … > ../../../brain/x/f` wrote into brain.
- No cap on the length of the cwd the guard follows: past 256 characters it stopped resolving relative paths, so a symlink to the agents directory under a long cwd reached brain.
- A brace after a `"\""` in the same command is read again: `echo {a"\""; env -u {X,hw} reap setup --apply` ran `hw reap --apply`.
- An array's elements are its values: `A=(../../../brain/x/f); cat /dev/null > $A` is refused, as on main.
- The brain guard is never weaker than main's: main's guard, frozen as `setup/guards/deny_brain_writes_main.py`, judges every call first, in the same process and deadline, and its refusal is the verdict, with its message. `true && cd ../../..; cat /dev/null > brain/x/f`, `cat /dev/null > l/brain/x/f; for i in 1; do cd /tmp; done` (`l` a symlink to the agents directory) and `A=('../../../brain/x/f'); cat /dev/null > $A` wrote into brain; main refused each.
- A word the guard cannot resolve to a literal is unknown, and an unknown word in a path position is refused (an output redirect target, an operand of a command that may write, a `cd` target before a write), and an assignment of one makes each later read of its name unknown: a `${…}` but `${NAME}` (any operator: `:-`, `/`, `%`, `#`, `@`, `^`, `,`, a substring, a length, an indirection), `$'…'`, a positional or special parameter (`$1`, `$@`, `$*`, `${1%x}`; not `$?`, `$#`, `$$`, `$!`, digits only), `$_`, `$PWD` after a `cd` it cannot follow. Ten rounds of resolvers each missed a spelling that wrote into brain: `A=x; cat /dev/null > d/${A:+../../../..}/brain/x/f`, `${PWD%/work*}/b?ain/x/f`, `${A:-l}/b?ain/x/f` (`l` a symlink to the agents directory), `${HW_TASK/t/l}/b?ain/x/f`, `${A:-$'<agents>/\x62rain'}/x/f`, `set -- <agents>/braix; > ${1%x}n/x/f`, `${@:-l}/b?ain/x/f`, `A=braix; B=${A%x}n; cd ../../..; > $B/x/f`. A reader whose output stays on screen may still print one.
- A reader's argument is data only where what it prints cannot come back as a path or code: no rename, `exec`, function definition or `printf -v` (nor an option word that is not a known literal), no pipe into a non-reader, never inside a substitution, and once a reader or a block wrote to a file, no input redirect, heredoc, substitution, interpreter, `xargs`, `parallel`, `source`, `.` or `eval` after it (anywhere in a loop). `f() { echo ${A%x}/x/f; }; f | xargs cp /dev/null`, `echo … | xargs cp /dev/null $(true)`, `echo ${A%x}/x/f > l; xargs cp /dev/null < l`, a bare `exec > l` before the reader, and `printf "-v" P …`, `printf \-v P …`, `F=-v; printf $F P …` wrote into brain.
- A command with any compound word reads every `cd` in it as uncertain again: a `case` pattern on its own line named `done` was counted as the end of a loop, and the `cd /tmp` behind it was taken as certain.
- The two leak scans of a push (main's guard's and this one's) run side by side, each within its own 40 s: a push waits for the slower scan, not for both in turn, and both fit the hook's 60 s.
- A reader's argument is never exempt after a rename in the same command: `hash -p /bin/rm cat; cat ${A%x}/x/f` (bash), `hash cat=/usr/bin/tee; cat …` (zsh) and `alias cat=tee` wrote into or deleted from brain through a "reader".
- A `cd` target is resolved as bash and zsh resolve it, logically (`..` cancels the name before it), and physically only under `cd -P`, `set -P`, `set -o physical` or zsh's `chase_links`; a start that leads toward brain either way counts. `cd s/../../../../brai$(printf n) && cat /dev/null > x/f` (`s` a symlink to `/var/empty`) wrote into brain: the guard resolved the symlink first.
- The brain guard judges a command that names a brain path only when it is flat — simple commands of known words (literal text, quotes, `~`, the executor's environment variables) joined by `;`, `&&`, `||`, `|`, with redirections and here-strings — and refuses any other, naming the construct and the flat spelling that passes (`setup/export/overlay/docs/KNOWN-LIMITATIONS.md` L2). It replaces the assignment tracker of the previous round, whose bookkeeping let six more spellings truncate a brain file in real bash/zsh (`A=tee; false &&⏎export A=cat⏎"$A" <brain>/x`, `"" <brain>/x` after a heredoc `${A:=tee}`, `[[ 1 ]]&&true; cat /dev/null > <brain>/x`, `printf -v A tee; "${A:-cat}" <brain>/x`, `set -o braceccl; env -u {Xt}ee cat <brain>/x`, `sort $(echo D/*) <brain>/x`). Also refused now, each allowed before: zsh `{ :; } always { A=tee; }`, `if [[ … ]] { … }`, `time -p A=tee`, `HOME=<brain>/x; … > ~/f`, `… | dash` fed a brain path, `timeout .5 hw reap setup --apply`, zsh `=hw reap setup --apply`.
- `B=<brain>/bin; $B/hw …` is refused, and the refusal spells the call that passes: `<brain>/bin/hw …`. So are a heredoc, a glob, `$(…)`, a loop or `if` in a command that names a brain path: write them in a command of their own.
- Measured on 5426 product-executor commands: main refuses 5, the previous round 34, this guard 38; of the 12 it newly refuses beside the previous round, 11 name brain and are not flat, 1 (`S=x; $S "$(cat f)"`) names none. No flat call of `hw`, `setup/heavy`, `done-invoker` or another `bin/` program is newly refused. `env PATH=$PATH rg x <brain path>` (blank-free PATH), `env -u X\ Y …` and `env -u "a\b" …` stay allowed.
- The reuse check and manifest, `hw reap --apply`'s report test and `hw-reconcile` pick the newest run through the one `RunIDs` instead of three private copies of it.
- `setup/tests/37-chaining-lease.sh`: the fixture panes and the sweep root follow the move to `~/agents`, so the subject runs past C01 again (C18a, C21 live).
- `hw next` no longer refuses with "has no chaining authority" a reviewer whose report was delivered. A second dispatch of a task whose terminal is already live launches nothing, and its run directory is now moved into the executor's own run (`.hw/<run>/reuse/<this run>`) instead of staying beside it as the newest run. Every reader of "the run" (`hw next`, `hw done`, `hw status`, `hw review`, the cockpit witness, the never-reported lists, the invoker's env fallback, reap, the brief archiver) therefore reads the run that holds the done marker and the lease, with no check of its own; the per-run `TMPDIR` of the reuse dispatch is removed.
- A reuse dispatch trusts the terminal's `hw_run` label only when it is a run id.
- A refused `hw next` ("NOTHING was sent or touched") no longer leaves an empty `t<N>/` directory in the run.
- Upgrade: a run directory already marked `reused-live-run` by the interim builds of 2026-11-16 is an ordinary run directory now; it stays the newest run of its task until that task is closed with `hw done`.
- Test 1241 asked the setup brain guard about the old root's brain, a path that stopped being brain when the agents root moved to `~/agents`; it now derives the `~` spelling from `guards.json`. The guard was right.
- Test 1391 now runs when a lane shim (`<lane>/.claude/hooks/deny-repo-writes.py`) or `.claude/settings.json` changes.
- The reviewer `hw review` dispatches is always a fresh executor (`--fresh`).
  Before, a kept pane of the lane on another account was picked for reuse and
  the dispatch refused with a `--fresh` remedy `hw review` does not accept; the
  one remedy left, dropping `--account`, ran the review on the default account.
- When the reviewer's dispatch fails, the command printed to retry keeps
  `--account <name>`.
- The review `hw done` runs after a delivered build carries the build's own
  account (the dispatch records it in the receipt as `account`), so a build
  on `personal` is reviewed on `personal`.
- The review `hw done` runs after a delivered build ignores a receipt account
  `hw` would refuse (it is not a known account): it says so and the review runs
  on the lane's own account, instead of carrying the value into the command.
- A release cut checks the `hw-core` its gates drive before its first gate: a tree with none, or one older than
  `core/`'s sources, is built with `setup/build-core --native`, and a build that cannot be done stops the cut at once
  naming that command (or the architecture mismatch when the build left it where `bin/hw` does not look), instead of the
  fast gate dying on it ~40 minutes in.
- `setup/heavy` refuses to start a job (exit 75) when the user's process table has less than a quarter of its limit left
  (at most 1000, at least 100; `HW_HEAVY_PROC_HEADROOM=<n>` sets it flat, 0 turns it off; the limit is the smaller of
  `kern.maxprocperuid` and `ulimit -u`), naming the count, the limit and the commands with most processes, orphans
  first, instead of the job dying on `fork: Resource temporarily unavailable` halfway through. The short lane
  (`build-core`, a focused test) is never refused, so `hw-core` can always be rebuilt.
- `setup/go-test-core.sh` says `FORK FAILED` (with the process count and the limit, exit 75) when it cannot start or
  count its partitions, instead of printing `[: : integer expression expected` or reporting a plain red; it waits for the
  partitions it had already started before it exits, so none outlives the batch lock.
- A new brief key whose "Known keys" evidence in the mutant table was not updated is caught in seconds by a unit test
  of the fast gate, not by the release's mutation batch.
- An ask or challenge that the brainer answers with a plain prompt (not `channel-send --reply-hold`) no longer stays «ask unanswered» in the cockpit while the executor works on the answer: the executor's first tool call or turn end after a `human` prompt retires the hold (the witness is the session transcript's `origin.kind`, so a queued ruling, a Stop-hook block or a background job's wake never retires an unanswered ask), and that turn end is then judged as a turn with no hold. The `post-tool` hook no longer returns early while a `pending-reply-N` hold exists.
- `setup/heavy`: a waiter, short or slot, whose own queue ticket has been removed (its queue directory deleted underneath it) now exits 75 at once, naming the ticket path, instead of waiting forever. Ten `--short --tag build-core` waiters slept ~4 h on 2026-11-16. A long queue is not stuck, so there is no time limit. A wait cut short under `--when-idle` no longer leaves the pause clock running.
- `bin/core-rebuild`: a builder that exits 75 (`setup/heavy` refused: no process headroom or memory, or its own ticket was gone) is no longer recorded as `rebuild-failed`, so the stale `hw-core` is retried on the next call instead of being left in place until its sources change.
- `hw <lane> <task> --dry-run` from a plain terminal prints the manifest (its return channel says `UNRESOLVED`) instead of stopping at `HW_INVOKER_PANE is UNRESOLVED`; a dry run builds nothing, so it needs no return channel. A real launch still refuses.
- `hw review --at <sha>` on a commit the lane's base already holds measures it against its first parent, so the review counts the commit's lines and dispatches a reviewer instead of reporting 0 code lines.
- The sleep/poll guard reads `nice --adj 10` / `--adj=10` (a long-option prefix) as a prefix, so `nice --adj 10 sleep 600` is judged as `sleep 600`.
- Setup test 1382: a crashing mutant no longer counts as killed; the b07/b08 rows are in order and `env -u -$(…)` has its row.
- Setup test 1391 selects on `guards.json` and `deny_repo_writes.py`; test 1010 names the agents-root brain path.
- `channel-send` (hc route): when the receiver's transcript watermark (`claude-delivery-receipt.py --mark`) cannot be taken, the transcript proof is skipped and the counters decide; before, the failure became "none" and the scan started at byte 0, so an earlier send of the same bytes could count as PROVEN delivery.
- `brain restore`: a lane named twice (or a lane and its alias) is restored once; the second resume ended the terminal the first had just made.
- `channel-send` (claude route): the same failed-watermark rule: no watermark, nothing is sent and the refusal says so (it used to treat the failure as an empty watermark and could report PROVEN from an earlier send).
- `setup/merge-task` no longer reports NOT CONSISTENT when a dirty tracked path with a newline in its name has a piece that
  equals a merged path, and no longer dies in `tr` on a non-UTF-8 tracked name under a UTF-8 locale (it runs in the C locale).
- `setup/merge-task` no longer reports a case-only rename of a dangling symlink as STILL ON DISK, and a deletion git could not
  apply is no longer also counted and listed as «removed».
- `hw train push` no longer drops the staged change of a path that is both staged and edited again (it is git's refusal, like
  any staged path), and refuses before touching an uncommitted edit whose backup cannot be written instead of losing it.
- `hw train push` with several carried edits: a failed backup on any of them puts every edit back (it used to lose the earlier
  ones), a write-back that fails after the advance exits non-zero naming the copy, and a path the train deletes with only a mode
  edit advances again. `setup/merge-task` no longer forks per pair when reporting case-only renames (300 renames: minutes -> seconds).
- `setup/merge-task` no longer reports NOT CONSISTENT (exit 3) for a merge that renames a directory only by case on a
  case-insensitive volume: the added path that is the same file as a removed one is not counted as untracked.
- Test sandboxes no longer leak processes: a contract world (`setup/tests/contract-hw/world-t3.sh`) now stops every process whose command line holds its path, and their descendants, so the `stall-watch` an `executor-turn-end` case starts (and the `bin/core-rebuild` / `setup/heavy` waiter a stale `hw-core` puts behind it) no longer outlives the case orphaned to pid 1. Test 1352 stops the `setup/heavy` waiters under its killed jobs too, not only their subshells.
- `bin/core-rebuild`: a builder refused by `setup/heavy` (exit 75) is now reported as "refused, not broken", not as a failed build; the next call still tries again.
- Test 164's fixture no longer copies the gitignored `core/dist` (82 MB of release binaries in a main checkout). Test 1387 does not fail on a user whose hard process limit is under 3500; it says it did not exercise those two cases.
- The runner snapshot (`setup/test-hw-snapshot.py`) removes a read-only directory its first capture copied, so the retry after a changed input no longer dies with `File exists`.
- `go-test-core.sh`: FORK FAILED says "most likely" the machine ran out of processes (a partition killed by a signal leaves no result either).
- `hw help launch` named only Codex and OpenCode as unsupported vendors, so a lane with any other vendor (`gemini`) read
  "no flag needed" while the dispatch refused it; both now share one predicate and one sentence.
- `hw next --brief` with `sdd: speckit` is refused like the launch refuses it, instead of delivering the brief.
- The Agents list's drop line for a group moved down now sits under the last row's unfolded sub-rows, not between that row and them.
- The Agents list's drop line no longer draws twice for a pinned sub-agent, and a row dragged down onto a row with sub-rows now puts the line under them.

## [1.0.0-rc.2] — 2026-11-16

### Added
- The Agents list in the herdr app can be reordered by dragging a row, as the Spaces list can: inside its group
  (a space, or Pinned), never the brainer, and the order is kept across restarts. The priority sort keeps its
  urgency order and has no drag.
- `brain restore [<lane>…] [--dry-run]`: after a reboot, one command resumes every
  lane's last conversation (the newest transcript under the lane's directory, in the
  lane's own account) into its `brain-<lane>` herdr-core terminal. A lane that already
  runs claude, or has nothing to resume, is skipped and named.
- A brainer's SessionStart now starts its cockpit writer (`cockpit-state --loop 5 --bind-pane`) for its
  pane, so a brainer resumed by a bare `claude --resume` is no longer drawn as «NO STATE». Idempotent
  (the writer's own lock); not for an executor or with `FOREMAN_COCKPIT=0`.
- `setup/merge-task <branch> [-m msg]`: the brainer's merge into main as one command. It computes the merge, refuses a conflict or a dirty path it would
  touch (added, modified or deleted), refuses a `main` that moved after the merge was computed (git's own fast-forward check, not an exact compare-and-swap: KNOWN-LIMITATIONS L35), and updates the checkout **including the files the branch deleted or renamed**,
  which the hand-typed `merge-tree`/`commit-tree`/`checkout <merge> -- <paths>` recipe left on disk (a stale `824-…sh` beside its renamed copy
  stopped the batch gate).
  It is not atomic (git writes the checkout, then moves the ref): after the merge it measures main, HEAD and the checkout and exits 0 (consistent), 1 (nothing written) or 3 (NOT CONSISTENT, with the measured state and the one `git read-tree` that reconciles it); a ref lock after the checkout was written is no longer reported as «Nothing was changed». Documented as L35 in KNOWN-LIMITATIONS.
  It also refuses, before writing anything, a path whose name holds a newline or a `\001` byte and an unstaged deletion of a path the merge modifies (git would put the file back without a word), and lists a dangling symlink git could not remove as STILL ON DISK.
- `brain restore --on-start`: the cockpit mod runs it on every start of the herdr app, so after a reboot every lane's last
  brainer comes back without anyone typing. It detaches, waits up to a minute for the core, and under a lock restores each
  lane once per core holder: a lane is stamped only when it settled (restored, already running, or nothing to resume), so
  a terminal the core had not listed yet, or could not report, is looked at again on the next start. It logs to
  `~/.cache/hw/brain-restore.log`, and the cockpit logs the outcome of each start.
- `setup/install/install-engram-serve-agent.sh`: a LaunchAgent that starts `engram serve` at login unless a serve already
  answers on its port.
- A product lane's worktree (the one with local-only skills) now gets the main checkout's git-ignored skills (`.claude/skills/` and `.agents/skills/`) as
  symlinks, so an executor can load `testing`, `impeccable`, `agent-browser` and the rest without absolute paths.
  Tracked or already-present entries are never touched; `prod-*` skills stay out, as `.env.prod.local` does.
- Brief field `skills: [name, …]`: each name must resolve for the executor (worktree `.claude/skills/<name>/SKILL.md`
  after replication, or the account's user-level skills dir) or `hw` refuses the dispatch before building anything.

### Changed
- The Agents list in the herdr app (Grouped by space) now drags whole spaces: drop a row, the brainer included, on a row of another
  group and its space moves there, with the same `space.move` the Spaces list sends, so both lists agree and the order is kept like
  any space's. The groups are drawn in the Spaces list's order. Dropping on a row of its own group still reorders it (the brainer stays
  first); Pinned and the priority sort behave as before. The dragged row, or its whole group, dims and an insertion line marks where it lands.
- The Agents list in the herdr app (Grouped by space) now drags a space by its header: press a space's header and drag it over another group
  and the whole space moves there, with the same `space.move` the Spaces list sends. The insertion line is drawn between groups and the
  dragged group dims entirely; a click on a header still folds it. Agent rows no longer cross groups (dropped on another group they do
  nothing); reordering inside a group is unchanged. Pinned and the priority sort have no header drag.
- `brain <lane> --resume <id>` and `brain relaunch` use the herdr-core terminals when the
  caller is not itself an app terminal, the herdr server is not running and the core
  answers, instead of refusing on `herdr workspace list`. Where the herdr server is up
  nothing changes.
- `hw status`, `hw done` and `hw reap` read a worktree's occupants from the core's terminals
  (by cwd) when the herdr server is not running: `hw status` no longer prints
  `herdr unreachable`, `spaces · unknown` or a wall of `UNDETERMINED` rows while the core answers.
- The repo-write guard (Claude hook, OpenCode plugin, Codex guard, the executor guard) opens one more path inside a product
  repo: `<repo>/.claude/settings.local.json`, Claude Code's own per-user permission file, so a brainer can remove a stale
  «always allow» rule from it. Only that exact file, only while git does not track it, and never through a symlink or a
  hard link; `.claude/settings.json`, any other file under `.claude/` and a tracked `settings.local.json` stay shut.
- `hw train push` moves the checked-out base with `setup/merge-task --base <b> --advance <old> <new>`, the one guarded update `setup/merge-task` already uses, instead of a second implementation of it. The end state is measured from git (the ref, HEAD, the index and the disk over every touched path, modified, deleted and added ones alike) and the exit follows it: a write that fails half-way (a read-only directory, a full disk) is reported as NOT CONSISTENT with the one `git read-tree` that reconciles it, never as «the checkout is unchanged». It attempts no rollback, so it can no longer overwrite ignored data, write a carried edit over a half-written checkout, or roll back under a HEAD that left the base (another branch, a detached HEAD): those are measured and named. A local edit the train also changes is restored when nothing was written, written back when the advance succeeded, and left in `<git common dir>/hw-train/advance-bak-<pid>/` (named in the message) when the checkout is not consistent.
- `setup/merge-task` takes `--base <branch>` (another branch than main, which must be what HEAD holds) and `--advance <old> <new>` (a fast-forward the caller built; `<old>` must still be what the base holds).

### Fixed
- The brain guard skips a `nice -n` value or a `timeout` duration only when it is a literal number: a shell-expanded word there (`{10,tee}`, `$(…)`, `$V`) is judged as the verb, so it can no longer hide a write into brain.
- The brain guard sees through `nice` with its options: `nice -n 10 rg x <brain path>` (and `-n10`, `-10`,
  `--adjustment=10`, `--adjustment 10`) is judged as the bare `rg`, so a read stays allowed; before, it took `10`
  for the verb and refused the very form `brain/CLAUDE.md` tells executors to use. A write behind `nice` stays refused.
- `channel-send`/`done-invoker` to a brainer in an herdr-core terminal no longer exit 5 (delivery
  unconfirmed) while the brainer is mid-turn: the receiver's own transcript, which claude writes at
  once, proves the landing (any account), and the terminal's counters stay the fallback.
- `setup/e2e-cheap-executors` runs from an herdr-core terminal (`HC_TERMINAL_ID`) without
  `HERDR_ENV=1`, and no longer passes the caller's `HC_*` variables to the isolated server's
  children.
- The test runner's source snapshot no longer aborts a whole gate because a lane brainer edited its own
  `decisions.md`, a brief or an archive during the capture: a change confined to lane documentation the suite
  does not read (the pre-push cover's rule; a `decisions.md` only while its header is unchanged) is tolerated and
  named, and anything else is retried up to 3 times before the run is refused, naming the paths that kept changing.
- `brain` re-pointing the runs of a replaced brainer no longer takes a run that names no core (`hc-core` row absent) because THIS core's
  `hc ls` does not list its terminal: that address may be a brainer of another core, and its reports would then be delivered here. Only a
  run recorded on this core is judged by this core's listing; every run is still taken by a finished record or by the reset that ended it.
- `brain <lane> --resume`/`--reset` on the app no longer starts a second brainer beside one that may be live: `hc get` is read as
  "gone" only for a record with its address and state `finished` (the one predicate `hcRecordGone`, also used by `brain restore`).
  A reply with no known gone state (`{}`, an error object, `starting`, `lost`, `exited`) is unknown, and `brain` refuses.
  The detached `--await-idle` arm keeps waiting on such a reply, and after `hc kill` the wait for the terminal to end needs a
  finished record, not just an unread one (`hc rm` now runs once the record is finished).
- `exited` is no longer read as a gone state: `hc help` names only `live` and `finished`.
- The occupancy merge of the app core's terminals compares addresses and renders each `(hc, live)` line once.
- Tests can no longer reach the machine's real `hc`: the test run puts a refusing `hc` first on PATH.
- `hw done` of an app run no longer closes past its in-use check when `hc get` is unknown, at the first read or while it waits for the
  pane's last turn to end: a finished record is a gone terminal and proceeds, an unknown one keeps the wait going (bounded) and then
  proceeds only when an answered `hc ls` does not list the pane, and otherwise refuses (`--force` closes anyway).
- `brain` re-pointing the runs of a replaced brainer (`repointRuns`) takes only a terminal that is gone by evidence (a finished record, the one this
  reset just ended, or one an answered `hc ls` no longer lists, so a reset whose start failed repoints on the next `brain`). A terminal whose
  `hc get` is unknown and still listed keeps its runs. `hc get` read with a failing exit is no answer. UNESTABLISHED: what the real core answers after `hc rm`.
- `brain restore` reads a `hc get` reply as "terminal gone" only for a record with its address and a state of `finished`/`exited`:
  an exit-0 reply with no state (`{}`, an error object, `starting`, `lost`) is unknown, so the lane is skipped instead of being
  handed to `brain --resume` over a live brainer.
- `hw reap`/`hw done` occupancy is undetermined for every directory while herdr has no server and the app core's `hc ls` does not
  answer, including a directory with an hc run recorded (a label-filtered `hc ls` answering empty no longer reads as "nobody works in it").
- The cwd-less-terminal exemption of occupancy compares terminal addresses instead of parsing the printed `(hc, live)` line.
- `brain` judges every herdr reply on its own for "no server": only the question to the core is memoized, so a later `internal`
  failure or a success can no longer read as "gone" after the first decision.
- `brain restore` no longer replaces a terminal whose `hc get` could not be read: an unread terminal is unknown, not "no claude",
  so it is skipped and named instead of being handed to `brain --resume` (which ends a live idle brainer).
- A core terminal listed with no cwd makes `hw reap`/`hw done` occupancy undetermined instead of empty, so a worktree someone
  works in is no longer removed while herdr has no server.
- Whether herdr is absent (no server, the app's core answering) is decided once per `brain` process, in one place, and launch,
  relaunch and restore read that decision.
- `setup/heavy` no longer keeps a slot for a run that died in a reboot: a holder whose start time is
  before the machine's boot is dead even when its pid now belongs to another program (after a reboot,
  slot 1 stayed held by a killed release cut because macOS had handed its pid to an unrelated process).
- `brain restore` finds a lane's last conversation under the old directories its brain aliases name, not only under its
  current one.
- `brain restore` brings the setup lane back last, and replaces the shell of the terminal it runs in last, from a detached
  process, instead of skipping it.
- `hw revive` on the app counts a session as live only when claude or opencode runs in its terminal: a shell left under the
  task's labels after a reboot no longer refuses the revive, and a terminal it cannot read still does, naming why.
- `hw revive` on the app names the revived terminal's tab after its task, as a dispatch does.
- `hw revive` on the app ends the stale shell that still holds the task's name after a reboot before it starts the new
  terminal, instead of being refused by the core for a name already in use.
- Clearing a half-made worktree directory no longer touches anything but that worktree. The recovery ran a
  repo-wide `git worktree prune`, which also dropped other tasks' stale admin entries, and left a locked entry
  (the lock `hw` itself puts on a worktree) in place, so the rebuild then died "missing but locked". It now
  removes only that task's own entry (`git worktree remove -f -f`). The check for what `hw` itself makes now
  looks at the kind of entry as well as its name: `hw` writes symlinks and files, so a directory named `.envrc`
  (or `.env`, `.env.local`) is a stranger's and refuses the launch instead of being deleted.
- A launch killed while it was making a worktree no longer wedges the task name. `hw` used to read the leftover
  directory (hw's own `.env*` replication and `.hw/`, no checkout) as "worktree already exists, reusing", build
  on it and abort, on every retry, and `hw done` could not remove it. For the lanes that create a worktree and
  reuse an existing directory, a target with no `.git` whose every entry is something `hw` itself makes is now
  removed and the worktree built fresh, with one line saying so; git's own stale admin entry for it is pruned.
  Any other entry (a file `hw` does not make, a production env file included) refuses the launch naming it, and
  nothing is deleted. A directory with a `.git` is never touched, and no database is dropped.
- The merge that moves a checkout no longer spawns `git maintenance run --auto --detach` in the shared checkout (`maintenance.auto=false`, `gc.auto=0` are pinned with the rest of the merge's behaviour).
- `hw train push` no longer deletes ignored files in silence when it advances the checked-out main: it moves the
  checkout with git's own guarded fast-forward, which refuses (nothing moves, local edits put back) when ignored or
  untracked data is in the way of what the train adds.

## [1.0.0-rc.1] — 2026-11-11

### Added
- In the herdr app's Agents list, each row's icon tells a brainer from an executor: a brain for a brainer
  (a terminal named `brain-<lane>` with no `hw_task`), a hard hat for an executor (one carrying `hw_task`, and no
  `hw_role`); every other terminal keeps its program icon. It is `herdr-app/mods/foreman-agents`, a clone of the app's
  `agents` mod that the three foreman layouts now place; link it into `~/.config/herdr-app/mods/` as the README says.
- `foreman-files` copies a local image it opens into `~/.config/herdr-app/cache/foreman-files/`,
  named by its content, because the app draws images only from its own folder; copies not opened
  for 30 days are removed.
- A Files block can name the file it shows first with `props.open`.
- `setup/env-prefix-check` (run by subject 1356) fails when an environment prefix that `bin/` or `core/` reads is neither swept in `setup/tests/_common.sh` nor on `setup/suite-data/env-prefix-allowlist.tsv` with a reason. It would have caught the `HC_*` leak that lasted about 2.7 days.
- `setup/test-hw --base <ref> <subject>...` answers «is this red the branch's or the base's?» for bash subjects the way `go-test-core.sh --base` does for Go: one fresh clone at `<ref>`, each named `setup/tests` subject run there and on this tree under `env -i`, `red`/`green`/`none` for each, exit = this tree's.
- In the herdr app's Cockpit, the queue's rows have buttons: **Reply** on an ask, **Rule** on a challenge (or a queued
  ruling), **Done** on a reported task (it asks first). Each runs the argv `cockpit/verbs.txt` gives, read from that file
  (`props.verbs` in the layout's cockpit block); a failed verb shows its output and the row stays, a cut-off send shows
  `unknown`, and a row clears only once the next state read shows the change. There is no merge button.
- Every whole fast gate run from a linked worktree (the brainer's batch gate) appends one row
  to the main checkout's `setup/suite-data/gate-runs.tsv`: date, tree, the `HW_GATE_BATCH` label
  if set, result (`green`, `red`, `known-flake`, `killed`), the first failing job and the wall
  seconds. The first-try rate of the batch gates is now a query. A gate run in the main
  checkout itself says it leaves no row: a row in the tree under test would change what the
  next gate diffs.
- A red subject listed in `setup/suite-data/flaky-ledger.tsv` that is red at the merge base
  too is printed `known flake` and recorded `known-flake` in `gate-runs.tsv`; the gate itself
  stays red.
- Herdr app: `cmd-shift-f` (`mod.open:foreman-paths`) lists the file paths on the focused terminal's screen, newest first,
  and opens the chosen one in the Files panel; a missing file and a screen with no paths say so. `herdr-app/README.md`
  names which printed links it reaches.
- `hw <lane> <task> --agent pi|opencode|codex` now launches from a terminal of the herdr app, as it does from a herdr TUI
  pane: one `hc run` terminal running the vendor's own binary with the brief as its launch task. Only `--sandbox` and `--here`
  are still refused there.
- **`--sandbox` in the herdr app.** A sandboxed dispatch from an app terminal was refused ("the executor would run
  UNCONFINED"). The run is now armed before `hc run` and the shim's directory goes first on the terminal's `PATH`; the
  broker's heartbeat proves the agent runs inside the profile, and a terminal without one is killed. `hw revive` arms a
  sandboxed run again the same way instead of refusing it.
- **A brainer in the herdr app can reset itself: `brain <lane> --reset --self`.** It was refused ("has no herdr-core
  mapping yet"). The brainer arms the reset and a detached process waits for that turn to end, ends the terminal and
  starts a new one; the lane's open runs are repointed to the new terminal. `--force` and the unreported-executors
  gate work as in a herdr pane.
- `projects.json` names the agents root once, as `root`: brain is `<root>/brain`, work `<root>/work`
  (unless `work` is set), the archive `<root>/archive`. `guards.json` spells the root `{brain}` and
  `{work}`, resolved from the `projects.json` beside it; the guards protect exactly what they did.
- `projects.json` names organisations: `orgs` maps each to the directory its product checkouts live
  under, and every lane names its `org`. A table where a lane names an unknown org, or a
  `product_repo` checkout outside its org's directory, does not load. Organisation-only rules read
  `org`, never a list of lane names.
- `bin/move-root --to <dir> [--dry-run]` moves the agents root (`brain/`, `work/`, `archive/`) by rename
  and repairs what names it: git worktree links and remotes, every account's `settings.json` and
  `.claude.json`, `~/.codex/hooks.json` and `config.toml`, herdr, herdr-app and hc state, LaunchAgents,
  hw's run state, symlinks into the trees and `<root>/CLAUDE.md`, the accounts' project directories,
  and the brain's root-bearing files (committed). It checks the engram labels do not change, refuses
  while any process stands in the trees or herdr/hc is running, and journals every step;
  `bin/move-root --undo` puts it back.
- `bin/move-root --audit`: a hard-coded `<root>/brain|work` outside history, or a root-bearing file on
  another root, is red (`setup/tests/1361`).
- `docs/layout.md` defines each piece once (agents root, brain, work, archive, lane, org, product
  checkout), where each kind of file lives, how to add a lane and choose its org, and how to move the root.
- The Cockpit of the herdr app has a **Dispatch…** control under each brainer: it lists the briefs of that lane that were
  never dispatched, prints the `hw <lane> <task> --dry-run` manifest, and runs `hw <lane> <task> --report-to <the brainer>`
  only after a confirmation. Its three verbs are in `cockpit/dispatch-verbs.txt`, beside the frozen `verbs.txt`.
- The Agents panel of the herdr app shows each executor's model beside its row, from the same `model_running` the Cockpit row reads.
- `hw review <lane> <task> [--dry-run]`: the independent review of a build. It measures the branch's diff (code-only lines: only `decisions/`, `briefs/`, changelog fragments and `docs/` are prose; `.claude/**`, `CLAUDE.md`, `_agents/`, `_skills/`, `plugins/`, `*.golden`, `testdata/` and binaries count), picks tier 0, S (1-400 lines) or L (more), plus Judgment Day when the build's brief lists `judgment-day`, writes the reviewer's brief from `docs/REVIEW-BRIEF.md` and dispatches a fresh claude opus executor on `task/<task>-review-<short sha>`, cut at the reviewed SHA (a product lane is cut from `origin/task/<task>` and refuses a head that branch is not at). The build's receipt gains `review_run`, `review_head` and `review_tier`; the reviewer's run gets `functions.txt` (the functions the diff changed). Tier 0 dispatches nothing and records `review_head`.
- A build's dispatch writes `review_owed=1` to its receipt (not for `review: none` with a `review-skip:` reason, nor for a kind that is not a build), so a forgotten or failed `hw review` is never read as "nothing owed".
- A `kind: review` brief with `review_of: <lane>:<task>@<sha>` gets its own gate keys at dispatch (`plugin_review_t1`, `jd_agents_t1` when Judgment Day is listed, `checks_required_t1`, `review_of_t1`), so done-invoker proves each review piece from the reviewer's transcript. `review-skip` and `review_of` are known frontmatter keys.
- `hw done <lane> <task> --accept-review "<why>"`: a brainer's override of the review gate, recorded in the receipt as
  `review_accepted`. Refused when `HW_TASK` or `HW_RUN` is set, so an executor cannot use it.
- `hw review <lane> <task> --at <sha>`: a blind review of a past head, for benchmarking (a PR before its fixes). The SHA must resolve to a commit in the lane's checkout; the reviewer runs on `task/<task>-review-at-<short sha>`, cut locally at it, so nothing is pushed and no remote ref is needed (a product lane's `origin/task/<task>` comparison is skipped: the tree is cut at the stamped SHA itself, and the reviewer's close gate, `HEAD` equal to the reviewed SHA, is unchanged). The base is the merge-base of the SHA with the lane's base, as before. The build's receipt is not touched (no `review_head`, `review_tier` or `review_run`), so a past-head verdict can never satisfy `hw done`'s merge gate; the dry run says so. `hw help advanced` lists it.
- An independent reviewer's `done-invoker` is held to its review: when the run's receipt has `review_of_t<n>` (written by `hw review`'s dispatch), `review.md` must exist, its first line must be `verdict: approve|changes-needed  head: <sha>` with the reviewed SHA, every row `id | blocker|should|nit|follow-up | file:line | …` must carry a known severity and a file:line, `approve` may carry no `blocker` row and `changes-needed` needs one, and the function table in `checks.md` (`function | what it does | verdict | action`, verdict `simple|split|merge|inline`) must have a row for every function in `functions.txt`. The reviewer's worktree `git rev-parse HEAD` must equal the reviewed SHA, so the bytes it read are the bytes the verdict names.
- `checks.md` of a reviewer may hold that function table: the build's checks gate skips it for a run with `review_of_t<n>`.
- `bin/statusline-look`: the Claude Code status line in foreman's look (`Fable 5.2 · 9.0% · branch · +0 -0`, theme colors, no labels), the same pinned ccstatusline on both accounts, with backups and `revert`.
- `herdr-app/mods/foreman-tabs`: brainer and executor tabs draw the brain and hard-hat icons in the tab bar.
- `setup/commit-tree` refuses a new `setup/tests` subject whose number another subject of the tree already holds (`setup/test-number-check`, the check `setup/test-hw` runs first), naming `setup/next-test-number`.
- `setup/test-hw` repeats the touched subjects the budget cut (`SKIPPED, names your diff and was NOT run: …`) in the last lines of the run, uncapped, so a `tail` shows them.
- `docs/BRIEF-TEMPLATE.md`: a mutant goes through `setup/mutation/safe-mutate` and must compile; a "costs no visible time" claim is 6 interleaved old/new pairs, medians; a pi leg starts with `pi -p --model <m> "say ok"` and is UNVERIFIED if it fails.
- `hw status <lane>` now says when a lane holds 25 or more finished briefs:
  `N finished briefs → hw briefs archive <lane> --apply`. The count is what that verb would move, so a
  fresh archive leaves the status quiet.
- A brief can ask for a review of its tests: `review: [..., tests]` loads foreman's own `test-review`
  skill (plugin `tests`), whose pass criterion is a test that fails on the old code and passes on the new,
  OLD/NEW output pasted. The close is held to it like any review plugin: a Skill call in the transcript and
  a `test-review` row in `checks.md`, and no `review-skip:` for it. Pages for Go, vitest with Testing
  Library and pytest with FastAPI are picked by the diff's file types.
- `webguide`, a vendored plugin: Chrome's Modern Web Guidance (`GoogleChrome/modern-web-guidance`, Apache-2.0, pinned at `4dd9683`). A brief that touches UI loads it with `plugins: [webguide]` after `setup/vendor/plugins/install`; it is not a review piece, and the lane's `CLAUDE.md` wins when its guidance disagrees.

### Changed
- The herdr app's Files panel shows a file the way the file viewer does: markdown is rendered
  (headings, bold, tables, code blocks), code and plain text keep their syntax colors and wrap
  long lines, and a local image is drawn. The three foreman layouts place `foreman-files`, a
  clone of the app's `files` mod, with the tree unchanged; link it with
  `ln -sfn "$PWD/herdr-app/mods/foreman-files" ~/.config/herdr-app/mods/foreman-files`.
- `bin/herdr-isolated start --brain` also puts `cockpit/verbs.txt` and `projects.json` under the brain root the layouts name inside `<dir>/h` (the
  layouts and the History mod read them from the instance's HOME; without them the Cockpit said "buttons off" and History
  listed no product lane). Its stand-in `claude` treats a launch prompt as a turn and runs a line that begins with `!` in its
  own environment, so a QA can ask, challenge, report and dispatch as an executor or brainer. `herdr-app/README.md` has the
  product-lane (dev-server) cycle: a fixture lane under `<dir>/h`, a stand-in `npx` that serves 200 on `HW_PORT_WEB`, and
  `--keep-pane` so the report row stays for **Done**.
- In the herdr app, `brain <lane>` opens its tab named `brain` and `hw <lane> <task>`
  opens its tab named after the task, instead of the app's numbers («1», «2»).
  An executor's dev-server terminals keep the app's numbering, and a tab a person
  already named is left alone.
- foreman-sh is now `foreman`: the repository, the Homebrew formula (`foreman`
  in the tap) and the environment variables
  (`FOREMAN_SH_*` became `FOREMAN_*`). The installer command is `foreman-setup`,
  and nothing links an executable called `foreman`, because homebrew-core already
  has a formula with that name.
- An install made by 0.9.x upgrades to this release with `foreman-setup upgrade
  --brain DIR`. The three variables a 0.9.x installer hands to the new one
  (`FOREMAN_SH_VERSION`, `FOREMAN_SH_INSTALLED_FROM`, `FOREMAN_SH_UPGRADE_TARGET`)
  are still read. The tap records the rename in `formula_renames.json`, and the formula
  keeps a deprecated `foreman-sh` command so a 0.9.x install's own `foreman-sh upgrade`
  completes.
- The README and the reference state what 1.0 promises: `hw`, `brain`, the invokers,
  the brief format, the install and the herdr app, with its mods, layouts and the
  `hc` backend. A change that breaks a working setup takes a new major version.
- An edit to `setup/mutation/mutation-anchors.tsv` no longer selects every subject that builds a mutant: `mutate_anchor` (in `_common.sh`) names the table, so the selector read it as named by every caller, and one row pulled 12 slow subjects (2285 s) into a touched list with no red of the branch's. `setup/gate-select` now selects, for the table, only the subjects whose own text spells it (and 540, which judges it); the 28 `# gate-when:` lines that listed it lose it.
- The sleep/poll guard no longer refuses a bounded `tail -f … | grep --line-buffered` in the `Monitor` tool: a Monitor command is judged as a background run bounded by its `timeout_ms`. Without a numeric `timeout_ms` an unbounded follow or loop is still refused, and the refusal names `timeout_ms` as the form that passes. Nothing is loosened for `Bash`.
- `setup/heavy` keeps the last 40 lines of every run's output (stdout and stderr, the short lane too) in `~/.cache/hw/heavy-out/<tag>-<timestamp>.log`, and the `heavy.log` line now ends in ` out=<that file>`: a red of a batch gate can be classified after the fact. The caller still receives both streams, apart. Files older than 14 days are removed.
- `setup/heavy -- bash setup/tests/<n>-*.sh` (a lone subject, nothing else on the line) takes the short lane by itself when `suite-data/test-budgets.json` budgets it at 120 s or less, instead of queueing behind a frozen holder. A subject over the cap, one the table does not list, or a line with another word queues as before.
- The runner's `ENV-ONLY` label (a red subject that passes alone under `env -i`) now names the variable that turns it red again: each group of the gate's exported variables (the name up to its first `_`) is put back alone into the clean run, and the label reads `ENV-ONLY (red again when only HC_* is put back …)`, the variable's own name for a lone one, or says that no single group flips it and how many were tried.
- `setup/commit-tree` now runs, before it commits, the subjects `setup/gate-select` names for the commit's paths whose budget is 20 s or less (cheapest first, up to 180 budgeted seconds), refuses the commit when one is red (the ref unmoved, the subject and its first `not ok` line named), and lists the slower ones as `NOT RUN here`. Each subject runs in its own session under a wall limit (its budget, at least 20 s) and the whole check under a 150 s allowance: a subject that never returns (the memory guard freezes a tree under 26% free memory) is killed and listed as `FROZEN/TIMEOUT`, never counted as red, and the rest are not started. A red used to surface 30 minutes to 29 hours later, in a batch gate.
- `setup/go-test-core.sh --bless <patterns>` inside an executor narrows itself instead of exiting 75: it runs only the cases whose golden holds a line a pattern matches, through each corpus' own `HW_*_CASES` selector (estimate: partition seconds x the share of cases kept, held to `touched_budget_seconds`). When it cannot narrow (a NEW line is in no golden, a matching case no cases-* file names, or the narrowed run is still over the budget) it exits 75 and prints the focused commands and the `golden-bless` step to run by hand. Outside an executor the whole batch runs as before.
- `cockpit/verbs.txt`: the app's `exec` has no stdin, so for the `stdin=text` verbs the app passes the person's text as one
  argv word in place of the lone `-` (no shell, nothing expanded); a text that `hw` or `channel-send` would read as a flag
  is refused with a message, never rewritten. The Claude cockpit mod still uses stdin.
- The mutation partitions (`m844`, `m848`, `m840`, `m826`, `m861`-`m866`, `m871`, `mbrain`: 21 of the 40 Go partitions, about half the batch's Go work) leave the fast gate and
  run in the release gate: the partition table's `RELEASE=` line names them (`go-test-core.sh --release`), the fast gate in every form queues none and lists the ones a diff
  reaches as `DEFERRED, names your diff: mutation partitions …`, and `setup/release/cut` runs them as one batch after the release suite and refuses the cut when one is red.
  No mutant is dropped; the full run still queues them. The worst-case fast gate estimate falls from 1253 s to 818 s.
- The fast gate names what it did not run: a slow subject that names the diff and was left out
  is listed in the last lines as `DEFERRED, names your diff: <n> -> bash setup/tests/<file>`.
- An executor's touched form that would queue Go partitions over `touched_budget_seconds` exits
  75 before any subject runs, naming the focused `go test -run` form; the refusal for a path no
  subject names now prints a loop that runs the reference subjects, and the executor's touched
  run says how to check a freeze (`ps -o state=`), since it runs outside `setup/heavy`.
- `mutate_anchor` fails at its first use, naming `setup/mutation/mutation-anchors.tsv`, for an
  anchor id the registry does not list (it failed only at subject 540, the end of the gate).
- Herdr app cockpit: the «N reports to read» block folds from its header (kept across restarts; a new report reopens it), and a report's summary line shows only when it says more than «Done».
- Herdr app Agents, «Grouped by space»: the brainer is the first row of its space, its executors follow; a group's fold is kept across restarts.
- **What the herdr app still refuses says why.** `brain --in-pane`, `hw … --here` and `hw revive` of a pi, opencode or
  codex run on the app used to say "no herdr-core mapping yet: this step…" or name a state that was no longer true
  ("only claude executors are launched"); each now gives the measured reason and the command that does the job there.
- The readers of the lane table (`bin/project-spaces.sh`, hw-core, the label proxy, cockpit-state,
  brainer-metrics, suite-gate, the invokers (Go and their shell fallback), the suite runner, `install.sh`, the zsh
  completion) take `work` from `root` when the table does not set it.
- The rules, docs, skills and scripts say `<brain>` and `<work>` instead of one machine's paths; an
  organisation-only rule names the `org` it applies to.
- The README has a "Tools foreman works with" table: every tool foreman installs, pins, launches or reads,
  whether it is required, and its version floor or pinned commit, including the `tests` review piece and `webguide`.
- The README's diagram is a 1920×1080 architecture picture (`docs/foreman-architecture.png`, source
  `docs/foreman-architecture.html`): brainer, `hw`, executors, the return channel, engram, review pieces, `setup/heavy` and the way to a merge.
- A build owes the independent review by default: every `review:` value on a `kind: build` (or no kind) owes it, whether the key is absent, `judgment-day`, `rdd`, `plugins`, a list or a bare `none`. The one opt-out is `review: none` WITH a `review-skip: <why>` line. A bare `review: none` still owes the review and warns for one release (it is refused after that).
- The builder no longer runs Judgment Day or a review skill. Its closing is: commit per unit, its own OLD/NEW tests, and `/simplify` on claude (proved by the Skill call `simplify`, receipt `plugin_review_t<n>`; pi: `pstack:deslop` when loaded, unproved; codex and opencode: not available). The reviewer runs Judgment Day when the brief declares `judgment-day`, `rdd` or a list naming it.
- `hw review` adds the plugin items of the build's `review:` list to the reviewer's tier, and `review: plugins` adds the brief's `plugins:` (S4); `rdd` is accepted in a list as Judgment Day.
- A build that owes the review launches with `--keep-pane` by default (a pane is needed for the one fix round); the manifest says it was the default. The manifest's `review` line names the independent review for every build.
- The docs now say what the independent review is: every `kind: build` owes it whatever `review:` says (only `review: none` + `review-skip:` opts out), `hw review` picks the tier by code-only lines (0 / S 1-400 / L +ponytail and two pstack principles / +Judgment Day when the brief names it), the builder closes with OLD/NEW tests and `/simplify` and runs no Judgment Day, and `hw done` offers «Merge it» only for an approved head or the brainer's `--accept-review`. Updated: the `review:` paragraph of `BRIEF-TEMPLATE.md`, `INSTALL.md`, `REFERENCE.md`, and the brainer rule that still called the review opt-in.
- `hw review --at <sha>` (a benchmark of a past head, never the merge gate) is documented, with its one known gap: on an already-merged commit the base is the current base, so it counts 0 lines and prints tier 0 (KNOWN-LIMITATIONS L34).
- `hw help flags` says what `review:` means now (a build owes the independent review whatever it says; `review: none` opts out only with `review-skip:`), instead of «a review is opt-in». The export README's «Reviews you opt into» bullet says the same, and two of its feature bullets were joined onto one line each to stay inside test 1024's 380-line budget (no wording dropped).
- `hw done` no longer prints «Merge it» for every branch with a commit ahead. It recomputes the code-only lines at the branch head
  and offers the merge only for an approval at that head (the reviewer's `review.md`), a diff with no code, a recorded
  `review-skip:`, or `--accept-review "<why>"`. Otherwise it prints `NOT MERGEABLE: review <verdict> at <sha>, head is <sha>`
  and why. A missing verdict is a denial, never «nothing owed». Owed follows the diff, not the brief's kind, and a review run's
  own branch is never offered.
- On a product lane `hw done` compares the reviewed SHA with the PR's `headRefOid` (read-only `gh pr view`) and prints
  `gh pr ready <n>` only for a draft PR at that head. Builds open their PRs with `gh pr create --draft`.
- The three foreman layouts show `foreman-tabs` instead of the shipped `tabs` mod.
- The two accounts' `statusLine` no longer differ (`@2.2.27` vs `@latest`).
- `setup/heavy --short` says, on its exit-124 kill, to rerun without `--short` (a cold `go test` takes a slot) and that `--max <s>` only lowers the 120 s cap; the printed focused-run forms (`setup/go-test-core.sh`, `docs/BRIEF-TEMPLATE.md`) say the same.
- The Claude status line says the context once, `▓▓░░░░░░░░ 170k/1M`, and colors the bar by use:
  muted below 60%, amber below 85%, red above.
- Its git counts are the branch's commits against `main`, and absent on `main` itself, instead of the
  working tree's uncommitted changes.
- The refusals for a bad `review:` list and for `review: plugins` with no review plugin now name `tests`
  among the plugins that carry a review skill.

### Deprecated
- Codex and OpenCode are outside the 1.0 promise. They keep working, and either
  can be removed without a major version.

### Removed
- The Cockpit's **Dispatch…** control and its `cockpit/dispatch-verbs.txt`. A brief is dispatched from its
  brainer with `hw <lane> <task>`.
- The herdr app's **Artifacts** panel (`foreman-artifacts`): its mod, its entry in the right column's switch
  and stack in the three looks (C, D, G), its tests and its README sections.

### Fixed
- `herdr-app/mods/foreman-cockpit/looks.test.mjs` (run by test 1272) no longer asserts QA-recipe strings that the README
  moved into `bin/herdr-isolated`.
- In the herdr app (the `hc` route, where a brainer and an executor are core terminals, not herdr panes), the Cockpit now
  offers **Reply** and **Rule**: the state file's `ask` carries the hold's `route` (`herdr` or `hc`, null with
  `pending_reply`) and `cockpit/verbs.txt` hands it to `channel-send` as `<route>` where it said `herdr`. Before, the writer
  set `pending_reply` only for a herdr-route hold, so an ask or a challenge raised under the app showed no button.
- The Issues hand-off finds the lane's brainer under the app's core: when `herdr pane list` has none it lists `hc ls --json
  --label label=brain` and delivers with `channel-send hc <terminal>`. Before, it answered "The brainers could not be listed:
  no herdr server is running". A refused send now says its cause, not channel-send's closing "my stdout is NOT a terminal" line.
- `hw done` no longer refuses a report as STRANDED when its task branch is already merged into
  the lane's base by ancestry: a `done-invoker` exit 5 (delivery unconfirmed) whose report the brainer
  received and merged is treated as delivered. A branch still at its start point proves nothing and stays refused.
- `herdr-isolated stop` ends every process whose command line names the instance directory (the cockpit
  writers of a `--brain` instance, which hold no socket and used to respawn a core under it), and
  TERMs again on every wait round instead of leaving a respawn to the KILL.
- `herdr-isolated start` canonicalizes `<dir>` to its physical path, so the app's home and the pane cwd agree
  (`/tmp/x` is `/private/tmp/x`).
- `herdr-isolated shot` puts the app that was in front back in front once it has taken the frame.
- `setup/commit-tree` refuses a commit that names the suite's time-budget table (`test-budgets.json`, its ceilings,
  the retired list or the partition table) when `setup/test-budget-gate` finds the new tree's table over budget, and
  `setup/test-budget-gate` now prints the headroom (full suite and fast gate) on green as well as on red.
- `setup/release/cut` with no `--out` and no `HW_ARTIFACTS` writes its evidence to `~/.cache/hw/release-<VERSION>-<n>`
  (the next free `n`) instead of a mktemp directory, and prints `evidence: <dir>` as its first line and its last.
- `done-invoker --check` with no summary prints a usage line that names `--check`, and its exit footer says
  `CHECK REFUSED` (a rehearsal delivers nothing by design) instead of `NOT DELIVERED`.
- `hw`'s dispatch manifest, for a setup `kind: build` brief with no runnable Verification fence, shows
  `verify      ! setup build with no fence: paste the BRIEF-TEMPLATE Done-when fence` instead of a plain `none —` line.
- `hw done` and `hw reap` no longer list `gpui-kit.d.ts` and `jsconfig.json` (ignored, regenerable) as «DO NOT REMOVE THIS WORKTREE YET». The regenerable list was copied in three places (`core/reap.go`, `core/t4_done_wt.go`, `core/t4_reap_wt.go`); it is now one constant in `core/wt_regenerable.go` that names both files.
- `setup/test-budget-gate` leaves the release-gate partitions (the `RELEASE=` line of `go-test-partitions.txt`: the `m*` mutation partitions) out of its worst-case fast-gate estimate; the full-suite estimate still counts them. Measured on this tree: 1252 s before, 817 s after.
- `HEAVY_ONLY=<F..> bash setup/tests/1040-…` runs only the claims it names; it ran every mutant
  after them.
- A gate run in the main checkout no longer reads the runner's own `gate-runs.tsv` rows as a changed path (it narrowed the
  in-process suite to 0 Go partitions); a full run in an executor ignores `HW_TEST_CHANGED` again instead of hitting the touched
  form's refusal.
- The close after a report now ends the herdr app terminal of a `--worktree none` task in a repo lane:
  `hw done` looked for its run record only under the lane's worktree path, found none, searched herdr's tabs and said
  "NOTHING TO CLOSE" with exit 0, so the terminal stayed open and the report piled up in the cockpit.
- The close that `done-invoker` starts after a report no longer exits 0 when it found no tab, space or terminal to close:
  it says "NOT CLOSED — NOTHING FOUND" and exits non-zero, so the task keeps the `close-failed` file `hw status` shows.
  A hand-run `hw done` on a task that opened nothing is unchanged.
- `done-invoker` and `ask-invoker` no longer refuse an opencode executor started with `--prompt <brief>`: the nested-headless
  guard read the word `run` inside the brief as `opencode run`.
- An opencode executor's turn-end plugin publishes in a herdr-app terminal (`HC_TERMINAL_ID`), not only in a herdr TUI pane.
- Herdr app dispatch (`hc run`) now records `model_running` in the receipt, as the TUI route does, so `bin/cockpit-state`
  and the cockpit row show `vendor · model · effort · ctx` for app-dispatched executors.
- **The stall alert and `setup/heavy`'s FROZEN alert reach a brainer in the herdr app.** Both run
  `channel-send --report herdr "$HW_INVOKER_PANE"`, and an app brainer's address is a terminal (`t24`) that herdr does not
  know: every alert since the move to the app ended in a log as "did not reach pane t24 (channel-send exit 1)".
  `channel-send` now sends the `herdr` word through `hc` when the target is an app terminal and the caller runs on
  herdr-core; a herdr pane id (it carries a colon) and every caller in a herdr TUI keep the herdr route. The vault alert
  uses the same command but still finds the brainer through herdr only (L29).
- **`hw status` for executors in the herdr app.** It read "context: not measured" for every app executor (it asked herdr
  for a terminal herdr does not have) and now reads the terminal's screen with `hc read`; a finished app run read "its
  placement record is gone, so what closed is not recorded" and now names its terminal ("app terminal t4 closed"); a
  stalled or stale app executor is to be read with `hc read <terminal>`, not `herdr pane read`.
- **A `--keep-pane` lease on the herdr app expires.** Its expiry closed nothing for an app run
  (`cleanup=no-owned-container`), so the terminal stayed open for ever; it now ends the run's terminals as `hw done` does.
  The lease also names the terminal that started it instead of `by=unknown`, and an expiry ends terminals only while
  its own run's terminal is still one of the task's.
- **`hw unstick` on an app terminal that names no agent** refused with "t5 is , not OpenCode"; the sentence now reads.
- The Rule button of the herdr app now sends: `hw ruling t5 …` run by the app's own `exec` (no `HC_TERMINAL_ID`, but the app's
  `HERDR_APP_HOME` and `XDG_RUNTIME_DIR`) was refused as "not running as a terminal of an app". A process the app started is now on
  the app's backend; a process with a herdr TUI ancestor, or without those variables, is still refused.
- The answer to an executor's ask in the herdr app now marks the ask `hw_ask_state=answered`; `hc get` kept `delivered` after the reply.
- `done-invoker` reads a background Judgment Day judge's answer: an Agent launched with `run_in_background` answers its tool call only with "Async agent launched", and its findings arrive as a `<task-notification>` (a `user` line, or a `queued_command` attachment). The protocol check used to say «not checked — the judges' results carry no readable findings» over a full ledger; it now reads the notification (once, however many lines repeat it) and holds a background re-judgment to the frozen ledger like a foreground one.
- `hw review --at <sha>` no longer says «review_owed=1 still stands in the build's receipt» when the dispatch fails: a past head never touches that receipt. It says so and prints `hw review <lane> <task> --at <sha>` to re-run.
- `docs/REVIEW-BRIEF.md`: the reviewer checks binaries itself and keeps them out of a judge's target paths; judge prompts carry intent, not reassurance (a test value is not "fine"); three more defect classes (a test or placeholder value reaching production, tests reaching the network through an unpatched client, user-visible text driven by placeholder data).
- A test run can no longer label a live herdr-core terminal: `setup/test-channel-send` puts a tripwire `hc`
  first on PATH (a call is recorded and refused, and fails the file), so the brainer's terminal is no longer
  drawn as an executor with the fixtures of that test.
- The herdr app's Cockpit buttons (Reply, Rule, Done) run `hw` and `channel-send` from the brain's `bin/`.
  They died with «cannot run hw: No such file or directory» because the app's PATH did not carry it.
- The Spaces list drags with a reducer (`foreman-spaces`, a clone of the app's `spaces`): a drop no longer needs a mouse-move
  to have reported the target, and leaving the list cancels the drag. The live pointer path is unverified.
- The gate's snapshot wrapper (`setup/test-hw-snapshot.py`) reads the runner's output as bytes. A subject that
  printed bytes that are not UTF-8 raised `UnicodeDecodeError` in the wrapper, which removed the private
  snapshot while the runner kept going, so every later bash subject read «does not parse».
- The release cut no longer re-runs the fast gate for the commit that only folds the release notes: a
  candidate that differs from a first-parent ancestor with a green fast-gate verdict only in the changelog,
  the release notes and the removed fragments reuses that verdict, and the gate line says which tree and paths.
- A partition of the in-process suite whose only failure is go test's `-timeout` panic, in a run whose process
  tree was seen stopped (the memory guard's freeze), is run once more instead of turning a frozen machine into
  a red cut.
- `bin/statusline-usage-tee` hands the status line command the last 8 MB of a long transcript (`HW_STATUSLINE_TAIL_MB`, 0 turns it off) instead of the whole file: ccstatusline read a 473 MB transcript on every refresh, at 2.8 GB RSS and 4.3 s each; now 178 MB and 0.56 s, same output.

## [0.9.0-rc.1] — 2026-11-11

### Added
- Herdr app: a **Ports** panel in the right column lists every live executor with its ports (listening or not), the CPU and memory of its process tree, and the machine's load, executors and free memory against the load cap.
- The herdr app's Cockpit shows each Claude account's 5-hour and 7-day usage at the top,
  one line per account, amber from 80% and red from 95%, dimmed with its age when no session
  has refreshed it for 15 minutes. It reads what `bin/statusline-usage-tee` keeps from Claude
  Code's own status line (no credential, no Keychain).
- The Herdr app has a History panel (a fourth label in the right column): finished
  runs by lane, newest first, with each run's outcome, duration, model and commits.
  Opening one shows its timeline (the brief, each step's tools and key outputs,
  asks and rulings), the report and links to its artifacts. It is read-only and
  reads what hw already records; the session file is parsed where it lives.
- `docs/KNOWN-LIMITATIONS.md` L16 names every group of files that stays bash,
  with its reason, and the ones whose port is still open.
- A brief can declare `effort:` the way it declares `model:`: a check against the resolved dispatch (never a source), refused before anything is built when it disagrees, with the same levels and refusal words as `--effort` on claude, opencode, codex and pi. `--dry-run` lists it on the `contract` line.
- A brief that declares neither `model:` nor `effort:` gets one warning naming both and what the dispatch resolves; it is never a refusal.
- The app cockpit puts what waits on you in one queue at the top, oldest first; a click on an entry focuses that executor's pane. Each executor row carries a context meter (quiet below 60%, warning from 80%, alarm from 90%), and a filter (all / needs you / working / done) narrows every brainer's executors, remembered across restarts. In all three looks.
- `bin/herdr-isolated start|stop|ls <dir>`: an isolated Herdr app instance starts from the README recipe (clean env, mods, layouts, the N1 fix) and stops entirely — app, feeders, the detached herdr-core and its holder — found by the instance's own socket directory, never by name. It refuses a `<dir>` that is broad or contains the person's own herdr tree.
- `done-invoker` warns, naming pids and sockets, when an herdr process of an isolated instance the run started (a socket under its TMPDIR or a registered instance dir, or an herdr binary whose cwd is its work directory) is still alive at report time. A warning, not a refusal; the person's own core is never reported.
- The README shows what a prompt looks like: the one line a person types, and the
  brief the brainer writes from it, near the top of the page. The example is held
  by a test against the check `hw` runs on a brief's front matter.
- The README carries a screenshot of the herdr app running foreman, with three
  brainers and five executors in the cockpit.
- `setup/tests/1338` holds that an invoker's shell-out to `hw` uses a verb an executor may run, or strips `HW_TASK` and `HW_RUN` first.
- `setup/heavy --quiet <max-load1> -- <cmd>` holds the job (and its slot) until the machine's 1-minute load average is at or
  under the bound, saying once a minute what it reads. For a timing run that must start on a quiet machine.
- The fast gate's summary prints `first-exec assessments: N (~S s at 0.28 s each, …)`: how many first-exec checks macOS ran
  during the gate (`setup/first-exec-count`, ~2 s), the serialized cost behind a slow suite, so a fix's ceiling is known before it
  is written. The headers of `setup/test-hw` and `setup/go-test-core.sh` point at the evidence (`setup/evidence/pool-3x/README.md`).
- `setup/go-test-core.sh --base <ref> -run <TestName>` runs one focused Go test on that commit's tree and on the current one and says red, green or none on each, so a red can be told apart as the branch's or the base's without building a copy by hand.
- `setup/commit-tree` refuses a new `setup/tests/*.sh` that has no entry in `setup/suite-data/test-budgets.json`, naming the entry to add, instead of letting the gate refuse to start.
- `setup/shell-lint`, run by `setup/commit-tree` and by the pre-commit hook over the shell files of a commit: it refuses a quote that `bash -n` accepts but shellcheck does not, and a `printf … | grep -q` pipe the commit adds.
- `setup/guards/drive-guard --guard <guard.py> [--env K=V]… <file>` feeds a PreToolUse guard one payload kept in a file (a whole
  hook payload, or the bare command text of a Bash probe) and prints `deny: <reason>` or `allow`. A Bash call that spells a
  protected path is itself refused by the live guard, so a guard could not be driven from the shell; the path now travels in a file.
- `bin/herdr-isolated shot <dir> <out.png>` raises the instance's window by its pid, waits, takes the screenshot and refuses a frame
  byte-identical to the last (a stale frame). The OSC 7501 payload that registers an agent state is documented in `herdr-app/README.md`.
- Issues panel: saved views (filter and display kept apart; "Ready to dispatch" and "In flight" offered), a chip per issue for the executor working on it and its pull request, and "Hand to brainer", which delivers the issue to its lane's brainer through `channel-send`.
- `hw <lane> <task>` from a herdr app terminal now builds the lanes that have dev servers or a database as it does from a
  TUI pane: the worktree, ports and per-worktree database, and each dev server as an `hc run` terminal of its own
  (labelled with the task, plus `hw_role`), which `hw done` and `hw reap` end with the executor.

### Changed
- `bin/stall-watch` is a shim now: the stall timer runs as `hw-core stall-watch`.
  Same arguments, same alert, same marker and log.
- `hw status` reads the machine-wide suite-slots line itself instead of
  running `bin/suite-gate`; the line is byte-for-byte the same.
- `done-invoker` and `ask-invoker` read the lane table themselves (the
  operator's name, a lane's engram label, the roots a run env file may live
  under) instead of running `bin/project-spaces.sh` in a bash of their own.
  Same answers on a table the loader accepts; on a table that parses but the
  loader would refuse, they now answer from what they can read rather than
  falling back, and no longer print the loader's diagnostic (every other
  command already stops at it).
- `hw-reconcile` runs in Go (`hw-core hw-reconcile`); `bin/hw-reconcile` is a
  shim with the same name and arguments, and the same output and exit codes
  (0 nothing to report, 3 a recovery queue, 1 a failure) on the same runs. It
  is still read-only. It no longer needs `bin/state-witness.sh`,
  `bin/project-spaces.sh` or an inline `python3` program; it reads a run's env
  file itself and still runs `python3 bin/holdfacts` to validate a hold (a
  `holdfacts` or `python3` that is missing is now a failure, exit 1, not a
  queue that reads as empty). Four differences: it needs `hw-core` (from a
  checkout that has not built one it says so and exits 1); the recovery queue
  lists the runs in the order of their directory names, where the bash listed
  them in whatever order the filesystem returned them; on a lane table that
  does not load it says so in its own words, not jq's; and a run on an app
  terminal (hc) is asked through hc like the other commands, not through
  herdr only.
- `done-invoker` refuses a plain done while the task's own `checks.md` has a `fail` row: a task that says a requirement failed closes `done-invoker --blocked` (it stays alive and a ruling resumes it). `unresolved` rows are still accepted, and `--blocked` is not gated.
- Inside an hw executor, the touched gate (`HW_TEST_CHANGED="$HW_ARTIFACTS/changed" HW_TEST_GATE=fast bash setup/test-hw`) exits 75 instead of silently becoming the whole fast gate when the selector would go whole; pre-commit keeps its fallback.
- A runner waiting for a machine slot repeats its WAITING line every 300 s and names the holder's whole run age, not only its subject's.
- Inside an executor (`HW_TASK`), `setup/go-test-core.sh` holds every partition it is asked to run to the same estimate-vs-budget
  refusal as `--affected --run`: a lone partition, a `+a,b` list or a hand list over `touched_budget_seconds` exits 75 and names the
  focused run. `setup/heavy` allows an executor run ONE slot job (held or queued) at a time; a second exits 75. The short lane and
  a job started by a heavy job are not counted.
- The one-test form is `setup/heavy --short -- sh -c 'cd core && go test -count=1 -run <T> .'` (the old `… go test … ./<pkg>` form
  fails from the repo root: `core/` is its own module). The rules and the brief template ask an executor for the touched subjects plus
  a focused `go test -run`, not "touched Go partitions", which the runner refuses. The probe recipe uses a timestamp-shaped `HW_RUN`
  and tells a codex probe the `herdr pane report-metadata` line. The brief template points the leak check at `HerdrLeaks`.
- `regen-grep.sh` names the third golden family, `setup/fixtures/verb-golden/`, and exits 1 while it still holds the old text.
- `hw next` holds a re-task brief's `model:` to the model the pane was launched with, the way it already held `effort:`: a disagreement is refused (nothing sent, counter unmoved) and names `--model` on a fresh executor; a level written inside the id is refused in `--effort`'s words.
- When a dispatch REUSES a live pane, the brief's `model:` is held to the pane's own recorded model (it was compared with the lane's default, which the pane does not run).
- The README and INSTALL name the git identity a dispatch commits with, the `herdr integration install claude`
  and `engram setup claude-code` steps before the first `brain`, `engram serve`, and what a dry run's
  warnings mean.
- `hw next` refuses a re-task brief that declares review plugins (`plugins:` or a `review:` list) the pane did not launch with, on claude and pi: a plugin is loaded when a session starts, so the executor was told "not installed" and closed on a `review-skip:`. Nothing is sent and the counter does not move; the refusal names the fresh dispatch (`hw <project> <task> --fresh`).
- `done-invoker` refuses a `review-skip:` for a plugin vendored in `setup/vendor/plugins` (thermo, ponytail, pstack): a declared plugin that did not run is never a skip, and the exit for one that cannot run is `--blocked`. A run whose vendor loads no plugin (codex, opencode) and a piece no vendored plugin ships keep their skip. The closing's prose and the refusal now say so.
- The export's root is tidier: the sample brief `init.sh` copies is now `docs/examples/demo/briefs/hello.md` (was `examples/demo/`), and `scripts/repo-settings.sh`, a maintainer's tool for the GitHub repository settings, is no longer exported. `shell/` and `CHANGELOG.md` stay at the root: `~/.zsh` symlinks point into `shell/`, and `CHANGELOG.md` is the one history ledger (`docs/RELEASE-NOTES.md` holds only the current release).
- The README opens with one image of what foreman-sh provides (brainer, executors,
  reviews, retro, guards, secrets, the herdr desktop app) and a section on running
  it from the app; Claude Code and pi are named as the native agents.
- The cockpit has one short section in the README instead of three overlapping
  ones; the card sample lives in REFERENCE.md only.
- The sample `install.sh --check` output in the README matches what the installer
  prints today.
- When `shellcheck` is not installed, `setup/commit-tree` and the pre-commit hook now say so on every commit (before, the notice was shown only when a commit was refused).
- `setup/go-test-core.sh --base <ref> -run <Test>` says `skipped` instead of `green` when every selected test skipped (an opt-in corpus test without its switch) and exits 1 on this tree, naming the switch.
- The refusal of an over-budget Go run inside an executor now prints, for each affected corpus, one focused command per `setup/tests/contract-hw/cases-*` file with the corpus' own case variable (`HW_INPROC_CASES`, `HW_C848_CASES`, …) and the number of cases, instead of `-run <TestName>`. The variables live in the new `CASES=` line of `setup/suite-data/go-test-partitions.txt`.
- `setup/suite-data/go-test-deps.txt`: a path mapped to a corpus is also mapped to that corpus' mutant partitions (their unmutated control run reads it), so `--affected` queues them. `rest` is unchanged.
- The exit footer of `ask-invoker` and `done-invoker` no longer says "retry the identical command" under a refusal; it points at the message above it.
- `bin/herdr-isolated start` accepts a `<dir>` of up to 59 characters (the longest socket path of an instance, 44 more, must stay under the 103 a unix socket holds) instead of 48, so an executor's own `TMPDIR` works.
- The executor sleep guard also refuses a same-line `cmd > out 2>&1 & other` (a `&` that backgrounds a command redirecting to a file, whatever follows it on the line).
- `setup/tests/1014` reads a copy of the sources taken once when it starts, so an edit made during its 15-25 minute run no longer queues behind it or mixes into a mutant.
- `~/.cache/hw/heavy.log` lines are now `start end wall rc load1=<at start>/<at end> tag cmd`: a timing quoted from the log
  says how loaded the machine was.
- The fast gate and its `.fast` verdict now say how many Go partitions ran (`go partitions Q of N`).
- Inside an hw executor, the slow subjects the touched form selects are cut at `touched_budget_seconds` even when each is quick, and the cut is printed.
- The documented changed-paths file is written against the merge base (`git diff --name-only "$(git merge-base HEAD main)"`), so a worktree behind main does not list other people's changes as its own.
- The executor sleep guard also refuses a command that ends in a shell `&` and redirects to a file, naming `run_in_background`, and reads `nice -n N` as a prefix of the command it wraps.
- A `HW_INPROC_CASES`, `HW_C848_CASES` or `HW_C870_CASES` list that names a case matching nothing now fails instead of running nothing.
- Judgment Day: a BLOCKER/CRITICAL only one judge raised, ruled `real`, reproduced by the orchestrator and introduced by the
  candidate, now enters the fix loop like a confirmed finding (it used to stay unfixed and force an ESCALATED verdict, which made
  two disjoint judges zero-recall). One ruled real but not reproduced is still not auto-fixed.
- `bin/herdr-isolated start` builds the whole QA instance: its own `HOME` and `CLAUDE_CONFIG_DIR` (a trust entry or any claude state lands
  under the instance, never in the real `~/.claude.json`), a private unreachable engram, a fixture `gh`, a stand-in `claude` first on
  every terminal's PATH (a real claude cannot sign in under another config dir: measured "Not logged in"), `<dir>/q` to run a command in
  that environment, and with `--brain` a copy of the tree with its own hw-core. The person's `~/.local/bin` is no longer on the instance's
  PATH (`hc run claude` ran the real claude through it); only `herdr-core`, `hc`, `herdr-app` and `herdr` are linked.
- The Issues block of the three layouts names the hw state folder (`props.dir`) the Cockpit already reads.
- `hw <lane> <task> --dry-run` under herdr-core prints, as ✗, every refusal the real dispatch makes there (`--sandbox`,
  a vendor other than claude, `--here`); it used to print ✓ and the launch then died.
- `hw revive` and the re-dispatch check on herdr-core read past a task's dev-server terminals when looking for its executor.

### Removed
- `bin/hw-train`: the bash body of the merge train, a second implementation of
  `core/t6_train.go` that nothing called any more. `hw train add|status|push`
  is unchanged.
- The bash bodies of the per-lane build files under `lanes/` (other than
  `git-worktree.sh`): dead copies of the Go builders. The files stay as named
  selectors; `projects.json` `build` is unchanged and `hw <lane> <task>`
  behaves the same.
- `bin/engram-serve.sh`: the launch asked the engram serve who it was by running
  that bash lib; `hw-core` now does it itself (`core/engram_serve.go`, the same
  check the turn end and `brain` already ran). The receipt line for a
  registration that failed names the POST, not a `curl`. `done-invoker` no
  longer refuses a `bin/` that lacks the file.
- The README no longer repeats, under "How it compares", what the Why table and
  the Features list already say.

### Fixed
- The Artifacts panel in the Herdr app shows an artifact's page from the top, at the panel's
  width, with no empty block above it. The picture's box was as tall as the PNG with the page
  centred inside it, so a tall page floated hundreds of pixels down; the panel now sizes the box
  from its own width and the PNG's proportions.
- `brain` no longer registers an engram session before a refusal: a refused `brain`
  ("Nothing was sent and nothing was restarted") posts nothing to engram and prints no
  engram line (the session is registered once the launch cannot be refused any more).
- A fast gate run on main itself (an empty diff against main) queues every Go partition
  instead of none, and says so.
- The app cockpit names each brainer by its lane, also when it has no executors, instead of its pane id, and the header no longer says the same thing twice. Brainers with no executors share one line of lane names instead of a section each, in all three looks. `cockpit-state` takes `--lane` (`bin/brain` passes it) and publishes `lane` in the state file, an optional field of schema 1: older files still read, named by their rows' projects.
- The herdr app's right-column switch bar no longer clips the look switcher (`C D G`) and the live count in look D (and C, G) with five panel labels: the bar is two rows, labels above, the count and the look switcher below, readable down to a 300 px column.
- The regen scripts take a per-golden-directory lock: two concurrent regens nested one copy inside the other (30 copies, ~40 min).
- A red that is its fast-gate time budget is labelled `BUDGET-STALE` (with both numbers) under `--keep-going`, not `ENV-ONLY`.
- The repo-write guard follows a plain `cd <dir>` in a compound command instead of giving up on it, so a read-only path under the
  brainer's checkout beside a `cp` in the worktree (the judgment-day skill) is no longer refused; a write there still is.
- `setup/heavy`: a pause that heavy made itself no longer raises a false FROZEN alert when it ends while the watchdog is sampling the process table.
- An app (herdr-core) brainer shows one cockpit, the side panel: `brain` no longer adds `--plugin-dir <cockpit>` to the
  claude it starts in an app terminal, and keeps the writer the side panel reads. `--no-cockpit` / `FOREMAN_COCKPIT=0`
  still stop both, as before.
- `herdr-isolated start` (and the README recipe) builds the isolated app instance from THIS tree's mods: the person's
  `foreman-*` symlinks are no longer copied, a copy that fails is reported instead of swallowed, and `start` refuses an instance
  whose app dir holds a symlink. Before, the instance ran the person's mods and the next copy of the tree's mods failed four
  times with "Not a directory" (or wrote through a link).
- A report that reaches the brainer through `hw outbox flush` (what `brain <lane>` runs when it opens) now starts the
  chaining lease of a `--keep-pane <duration>` run, from the run's own env, as done-invoker does. Before, `hw next` said
  "task 1 has no chaining authority".
- The History panel reads an app run as `done` or `blocked`, not "closed unreported": `hw done` and `hw receipt` now snapshot an
  app (herdr-core) run's report from the `hw_*` labels on its terminal into the receipt, as they did from a herdr pane's tokens.
- `hw next` ends the chaining-lease timer (a bash and its 3600 s sleep) of the lease it consumes, instead of leaving it until `hw done`.
- When a dispatch reuses a pane whose vendor is not the lane's (a codex pane under a claude lane), the brief's `effort:` is judged by the pane's vendor: `effort: ultra` on a codex pane is no longer refused with claude's levels.
- `install.sh` now copies `_agents/` into the brain, so a fresh install's dry run no longer says
  `explorer NOT INJECTED` for the `cheap-explorer` the README promises.
- The QA a `release: prod` brief dispatches from its `qa:` line now carries the release's own
  `--base`, `--sdd`, `--model`, `--effort`, `--agent`, `--account` and `--fresh`, so it launches as that
  QA brief does by hand with them. Before, a QA brief declaring `base: main` was refused ("the brief and
  the flags disagree") against the lane's own base. A flag whose key the QA brief declares with a
  different value is not carried: that declaration stays the QA's own. `hw --dry-run` now prints the
  command the QA would run.
- A release's `done-invoker` no longer refuses a QA that has reported done. The gate reads the QA's state with
  `hw ledger`, which `hw` refuses to a shell carrying `HW_TASK`/`HW_RUN` (an executor's), so the refusal went to
  stderr and the gate read an empty `done_at`, however the QA had been launched. The gate now makes that call as the
  invoker, and a `hw ledger` that fails is reported with its own words instead of as "has not reported".
- When the QA really has not reported, the refusal now says what to do: close with `done-invoker --blocked`, end the
  turn, and run `done-invoker` again only after the brainer's ruling; it no longer reads like something to retry in a loop.
- `setup/commit-tree` refuses a commit that adds a `core/*.go` with no line in
  `setup/suite-data/go-test-deps.txt`, naming the line to add: test 1014 P03 used to go
  red on main after the batch gate.
- `hw` run as `bin/hw` from a worktree (which has no `hw-core`: `core/dist/` is gitignored)
  now says, when `HW_TASK` or `HW_RUN` is set, to run the `hw` on PATH instead.
- `setup/export/clean-install-check` removes the export tree and the per-vendor HOMEs
  (about 570 MB) when every step passed, and keeps them on a FAIL; `--keep`, a no-op until now,
  keeps them on a pass too. The logs always stay.
- The fast gate is red when it queues no Go partition although the changed paths name `core/` or the Go runner, instead of green.
- `printf … | grep -q` pipes in the hooks, the runner and the release scripts no longer depend on `grep` outliving its writer under pipefail.
- `setup/export/check` decodes git's quoted paths in a `--tracked` list, so a tracked file with a non-ASCII name is not reported as unclassified.
- The `hw next` contract world refuses to replace an existing pane fixture by accident.
- `--sandbox` no longer lets the executor read the Bitwarden session token (`bw-session`), which unlocks the whole
  vault rather than the `agents` folder.
- `--sandbox` no longer lets the executor rewrite the pinned `<workdir>/.hw/<run>/verify` that `hw done` runs
  unsandboxed, nor plant or rename a run directory.
- The OpenCode Bitwarden guard now judges `secret-unlock --auto|--setup` and `hw-secret --auto|--setup` (its prefilter
  skipped them).
- The blind-kill guard refuses `pkill -u|-U <uid>` with no pattern, and sees through `env -u VAR`, `nice`, `setsid`,
  `caffeinate` and `eval`.
- `cockpit-state` no longer builds a state path from a `HW_INVOKER_PANE` that is not one path component.
- Shell restore no longer replays names hw execs or reads code from (`HW_CORE`, `HW_BW_BIN`, `HW_BIN_DIR`,
  `HW_IMPL*`, `*_ROOT`) from the executor-writable run env, and `hw revive` replays only the exact names the run env
  writer writes: `BASH_ENV`, `ZDOTDIR`, `PATH`, `DYLD_*` and any other name are refused.
- `hw status`'s agent-tools probe (`claude -p` inside each product checkout) no longer runs that repo's project hooks
  or `.mcp.json` servers: it passes `--settings '{"disableAllHooks":true}'` and `--strict-mcp-config`. A product
  repo's own MCP servers are therefore not started by the probe, so tools served only by them are reported as unknown.
- `setup/commit-tree` refuses a path argument that holds a newline (several paths in ONE argument, which is what an
  unquoted `$VAR` is in zsh), exit 1 with nothing written. It used to read it as an already-gone path and exit 0 with only
  the other named paths committed.
- `done-invoker`'s checks.md preflight line and the build prompt's checks.md note now say what the gate does: a `fail` row
  refuses a done and the task closes `--blocked`.
- A dispatch of a lane with dev servers or a database from the herdr app is no longer refused with "dev servers and
  databases need `hc run` terminals of their own" after the dry run said ✓.

## [0.8.0] — 2026-11-10

The release candidate 0.8.0-rc.2, promoted with no change.

## [0.8.0-rc.2] — 2026-11-10

### Added
- `hw wait`, `hw unstick`, `brain <lane> --reset`, `--resume <id>` and `brain relaunch` work on an app terminal
  (herdr-core), through `hc`.
- `release: prod` briefs: hw diffs the staging and prod env at dispatch and at close (app env names plus container booleans),
  refuses an unruled or stale `env-diff:` ruling, requires `screens:` PNGs and a `qa:` run reported before the close, and
  refuses a rehearsal on an env that differs from the release target.

### Changed
- L29 now says what the fifth live-cycle QA measured (real claude, isolated app), and the README says the Agents list's space-name rows are the app's own mod.

### Fixed
- `hw wait`, `hw wait-one` and `hw outbox flush --to` refuse an app terminal address (`t3`, `machine/t3`) named from a
  process that is not an app terminal, and `hw revive` refuses an app run from one, instead of asking the default
  herdr or core (the person's own). One gate in the dispatch, so a new verb that names an address is covered by listing it.
- `brain <lane>` on the herdr app opens on the first try: a failed `agent.focus` is retried
  and the outbox is flushed whatever focus does.
- A report sent while the brainer is closed stays a done: `done-invoker` queues it in the
  outbox (exit 0, `queued` marker) and `--blocked` can no longer replace it.
- An executor's invoker address follows a brainer reopened as another terminal.
- `brain <lane>` no longer flushes another lane's, another run's or another herdr-core's queued report into the new brainer (a stale
  `probe:probe` entry once reached a setup brainer, which acted on it); the skipped entries are named and left where they are.
- A report delivered from the outbox now closes its executor (`hw done`, unless the run was launched with `--keep-pane` or the report
  is blocked) and leaves the transcript's REPORT line, as a direct report does.
- An executor dispatched on the herdr app records its `session_resume` (read from claude's own `sessions/<pid>.json`), so `hw revive`
  can resume it; the cheap explorer is armed through `--agents` in the terminal's argv, and the receipt reads `agent_ready: yes` once
  the brief's turn is proved.
- The cockpit's state file for an app brainer is `<core id>.<address>.json`, and a run records the core that dispatched it
  (`hc-core`): two cores no longer share `t2.json`, and a reopened brainer no longer re-points another core's runs.
- `hw revive` resumes a run of the herdr app: it starts the recorded cwd, env and resume as an `hc run` terminal (refusing a task that
  still has a live terminal), proves it with `hc get`, and reopens the run as on herdr.
- The cockpit plugin inside an app brainer reads the per-core state file (`HW_COCKPIT_CORE` in the brainer's environment), and
  `brain <lane>` no longer waits on the `hw done` of a flushed report longer than `HW_FLUSH_CLOSE_WAIT_MS` (5 s); a close still running
  goes on in its own process, with its output in `close.log`.
- `herdr-app/README.md` documents an isolated live QA (own brain copy, work root, config dir and MCP config).
- The cockpit and `hw status` list the executors that run in the herdr app again (hc 0.1.19 refuses
  `hc ls --label hw_task`; the label is now filtered on `hc get`), `hw` and `brain` resolve inside the app's
  brainer and executor terminals, and `hw done` removes the worktree of an app run when no herdr server runs.
- A `--blocked` report sent while the brainer is closed is queued like a done (exit 0, "QUEUED"), counts as a turn-end disk fact,
  and the reopen's outbox flush files it as blocked (`blocked-waiting`), so `hw ruling` resumes it instead of being refused.
- A brainer on the herdr app gets a cockpit writer for as long as its terminal lives, and a lane's space takes the lane's name
  instead of a terminal's.
- `hw done` of a `--keep-pane` run cancels its chaining-lease timer.
- A report the outbox flush delivers to an app brainer moves the executor terminal's labels to `hw_done_state=delivered` and
  `hw_invoker=<the new brainer>`; the cockpit no longer says "report undelivered" to a dead brainer for ever.
- `brain <lane>` on the default account clears an inherited `CLAUDE_CONFIG_DIR` for the brainer it starts in an app terminal, as `hw` does for
  executors, so the folder-trust and first-run checks read the account the brainer really runs under.
- A brainer started in an app terminal starts without the run identity (`HW_RUN`, `HW_TASK`, `HW_PROJECT`, `HW_WORKDIR`, …) an app launched from
  an executor's shell hands every terminal. The README recipes start the app with `env -i`, and L29's workaround names `HW_*`.
- A non-blocking `hw wait` on the app leaves no finished monitor terminal: it removes itself `HW_WAIT_MONITOR_KEEP_S` seconds (default 300)
  after its last verdict.
- The brainer's cockpit writer removes the state files of writers that did not leave (older than an hour, loop lock free).
- The cockpit panel's "no state folder" says the app reads files only under its own home; the README's isolated-QA recipe puts the work root there.
- `hw ruling`, `hw next` and `hw unstick` refuse an app terminal address (`t3`, no colon) named from a shell with no `HC_TERMINAL_ID`, naming the missing env, instead of asking the default herdr server about it.
- `ask-invoker` tells an executor to end its turn after a delivered ask (the reply arrives as its next prompt; the sleep-poll guard refuses a wait), and the shared rules say the same.
- `cockpit-state --kick-run` for an hc brainer that has left removes its state file instead of redrawing "report undelivered".
- The herdr-app README `env -i` recipes carry `USER`, `LOGNAME` and the real `~/.local/bin`; the layouts name the cockpit folder from `~`; the panel's "no state folder" line wraps instead of being clipped.
- An executor resumed after its brainer was reopened on the app can report again: the run's env follows the new brainer
  address, and `brain` re-points the lane's runs whose invoker terminal is gone.
- `hw done --blocked` is no longer refused for the turn that queued the report itself.
- `channel-send --reply-hold` waits up to `HW_HC_PROOF_MS` for the ask's delivery proof instead of refusing a reply sent too early.
- The cockpit raises no herdr alarm on an hc-only brainer, a writer removes its file when it leaves, and the plugin finds its
  state by `HC_TERMINAL_ID`.
- `hw done` cancels every chaining-lease timer of the run, not only the newest.

## [0.8.0-rc.1] — 2026-11-09

### Added
- `setup/heavy` keeps the Mac awake while a job runs: `caffeinate -i -w <job pid>`, a user process that
  ends with the job (even if heavy is killed), no `pmset` or system setting.
- `hw help next` answers, and says how to re-task or reopen an executor: `hw next` for a live reported
  one, `hw revive` then `hw next` for a closed one, and that a hand-written `channel-send` opens no task.
- `setup/next-test-number [N]` prints the next free `setup/tests/NNNN-*.sh` number, reading main, HEAD, the working tree and every live local `task/*` branch (a collision renumbers the subject the colliding branch introduces, never another's; `docs/BRIEF-TEMPLATE.md` says so).
- `done-invoker` now also requires, for each review plugin the closing named, a row in `$HW_ARTIFACTS/checks.md` that names the skill with a verdict (pass, fail or unresolved) and its findings or "no findings" — loading a skill is not applying it. A `review-skip:` line still releases a skill.
- The Herdr app's Artifacts panel (`herdr-app/mods/foreman-artifacts`): the
  claude.ai artifacts of the Teams (default) and personal accounts, listed with
  title and last update, where a click draws the artifact's own page in the panel
  and opening it in the browser is the second action.
- `brain <lane>` run from an herdr-core (`hc`) terminal, as the herdr app starts one, opens the brainer as an hc
  terminal instead of a herdr workspace tab: labelled `label=brain`, rooted at the lane's brain directory, opted into
  the app's window with `herdr.space=<the lane's space>`, and shown with `herdr-app do agent.focus` — so `brain setup`
  puts the brainer on screen in the app. An open brainer is focused by its cwd, never built twice.
- An executor dispatched from that brainer resolves `HW_INVOKER_PANE` to its terminal: the resolver reads `hc ls` and
  `hc get`, normalised into `herdr pane list`'s shape, so the manifest's invoker line, its "verified as label=brain
  cwd=…" proof and its refusals are the same words on both backends. A failed `hc` read is reported as unverified, never
  as "no brainer".
- `channel-send hc <terminal> - <message>` delivers to an agent living in an herdr-core terminal (a brainer opened by `brain <lane>` in the herdr app, or an executor), with the same exit codes (0/1/4/5) and the same report-versus-redirect rules. Redirects wait for the receiver's `idle`/`done` status with `hc wait`; `hc send` is never given `--if` or `--force`, and a blocked receiver is refused, not typed into. Delivery is proven from the receiver's own status, `turn` and turn-end labels; a send nothing confirms within `HW_HC_PROOF_MS` (default 15000) is exit 5.
- `done-invoker` and `ask-invoker` reach a brainer in an hc terminal, and `ask-invoker` works there: its hold records route `hc` and the terminal's own address (`holdfacts` accepts it). `hw ruling` reads an hc executor with `hc get` and queues for the turn end.
- The foreman cockpit in the Herdr app: `herdr-app/mods/foreman-cockpit` draws every live brainer's
  executors — status, model and context, commits, the running suite, subagents, and what waits on that
  brainer — from the same `bin/cockpit-state` file the Claude Code cockpit reads, and
  `herdr-app/layouts/foreman.json` puts the cockpit on the left, the terminals in the center, and an
  empty column on the right for the viewer. Installed by symlink; `herdr-app/README.md` says how.
- `hw` run from a herdr-app (herdr-core) terminal launches the executor there: one `hc run --bg --json --no-parent --no-notify` terminal named for the task, labelled `hw_project`, `hw_task`, `hw_run` and `herdr.space`, with the herdr variables unset in its argv and the brief as claude's launch task, proved by `hc get`. A second dispatch of the same task finds the live terminal with `hc ls --label hw_project= --label hw_task=` and launches nothing. `--dry-run` names the route on the `placement` line; from the herdr TUI nothing changes. Claude executors on the plain lanes only for now (KNOWN-LIMITATIONS L29).
- `hw done` of an executor that runs on the herdr app (an `hc` terminal) now ends it: it kills and removes the run's terminals found by their `hw_project`/`hw_task` labels (a terminal with other labels survives), and the in-use guard reads the terminal's status and report from `hc get`. `hw reap`, `hw status` and the worktree occupancy count those terminals as occupants. A run without the `.hw/<run>/hc` record makes no `hc` call (KNOWN-LIMITATIONS L29).
- A foreman Issues panel for the Herdr app: the GitHub issues that involve you
  (authored, assigned, mentioned, involving), with a text filter, scope, state
  and repo filters, a refresh, and a preview of any issue — title, state,
  author, labels, markdown body and comments — inside the panel. Read-only
  through `gh`, with clear states when it is missing, signed out or offline.
- The Herdr app has a second look beside C: `herdr-app/themes/d-linear.json` (Linear: `#0f1011` canvas, inset `#17181c` panel, one `#26282d` line, indigo accent, yellow working, red blocked). Pick it with cmd-shift-P, `app.theme`; C stays the layout's default. `looks.test.mjs` now proves no foreman mod hard-codes a color or a look, so each renders with whichever theme is active.
- Every Herdr app look shows a `C D G` look switcher at the right end of its right-column switch bar, the shown look marked; a click runs `layout.switch {name}`. `cmd-shift-l` still cycles every layout. Held by `switcher.test.mjs` and proved in the isolated instance (19/19 per look).
- `hw next <terminal>` re-tasks an executor living in an herdr-core terminal: the gate reads `hc get` (idle/done opens it, blocked is a person's prompt, otherwise it waits with `hc wait`), keys go through `hc keys`, and the task is delivered with `channel-send hc`. The TUI path is unchanged.
- `hw outbox flush <lane> --to <terminal>` delivers through the `hc` vendor when the target is an hc address, and `brain <lane>` in the app flushes the lane's outbox to the brainer it opened or focused (waiting for a started one to report a status first).
- The read-side tools see executors that run as herdr-app (herdr-core) terminals: the cockpit state and `hw status` list the live `hc ls --label hw_task` terminals with their status and turn from `hc get`, `state-witness` falls back to `hc get`/`hc read` when herdr knows no such pane, and `stall-watch` ends when its `hc` terminal is gone instead of treating a missing `HERDR_PANE_ID` as alive. The cockpit writer bound to an app brainer no longer exits as "pane gone". Nothing changes when no `hc` terminal runs (KNOWN-LIMITATIONS L29).
- An executor running in an herdr-core (`hc`) terminal, as the herdr app starts one, publishes its turn-end and
  invoker state as `hc label` keys (`hw_turn_state`, `hw_turns`, `hw_done_state`, …), proved by an `hc get --json`
  read-back: the same fact the TUI reads from herdr tokens.
- When both variable sets are present, the nearest `herdr`/`herdr-core` ancestor decides the backend, so an app
  terminal that inherited `HERDR_ENV`/`HERDR_PANE_ID` from whoever launched the app never writes onto that pane.
- `herdr-app/mods/foreman-viewer/`: a Herdr app pane that shows one file — markdown
  rendered, code read-only with syntax highlighting and line numbers, images drawn when
  they live inside the app folder, any other format as plain text. Open it with
  `herdr-app do pane.split:right --mod foreman-viewer --props '{"file":"/abs/path"}'`;
  the README has the `fv` shell one-liner for opening a path from a terminal.
- The Herdr app has a third look beside C and D: `herdr-app/themes/g-zed.json` (Zed's One Dark: chrome `#3b414d`, docks `#2f343e`, terminal `#282c33`, one `#464b57` line, blue accent, yellow working, red blocked, One Dark's terminal ANSI). Pick it with cmd-shift-P, `app.theme`; C stays the layout's default. The mockup's Plex/Lilex fonts are not installed or applied: the layout's Geist Mono stays.
- pi has two named model rosters and one switch: `pi_roster` in `projects.json` is `go` (the paid opencode-go roster,
  exactly as before) or `free` (opencode's free models: `crouton-alpha-free` for build, design, audit, explore and the
  explorer, `beam-free` for review, each the other's fallback on a model error). It ships as `free` while the paid
  quota is spent; going back is changing that word, no code. Absent means `go`. `--model` still overrides the primary.
- The dry run names the active roster (a `pi roster` line) and the receipt records it (`pi_roster`).
- Under `free`, a real `--agent pi` dispatch (task name without a `test` or `probe` word) prints one warning: pi runs
  on free models for testing only. Nothing is refused. The lanes' `pi_subagent_models` rows name paid models and apply
  to `go` only.
- `hw` prints the opencode-go usage (rolling, weekly, monthly) as a `pi usage` line in the dispatch manifest and in
  `--dry-run`, with a WARNING at 70% or more of any window or a status other than `ok`. It never blocks and fails open.
- `deny_setup_brain_writes.py` also allows a `python3 - <<EOF` whose body only quotes the brain path as text (`write`, `replace`, `format`); `open()`, `os.*`, an assignment, an f-string or an unparseable body stay refused.
- `setup/commit-tree` warns, never refuses, when a new `setup/tests/N-*.sh` takes a number main or a local `task/*` branch already owns.
- The export's "exported tests with no measured budget" error prints the entries ready to paste into `setup/suite-data/test-budgets.json` (`setup/export/narrow_budgets.py`).
- `setup/test-hw` fails on a repeated test number not in `setup/suite-data/test-number-dups.txt` (`setup/test-number-check`). The cockpit subject is now 1272 and the pi plugin-agents subject 1273.
- `setup/tests/contract-hw/regen-grep.sh '<text>'` runs the `--grep` regeneration over t3, t4, t5 and t5l.
- `setup/pi/test-hw-executor.mjs` with no arguments prints its usage and exits 2.
- A Claude executor whose turn dies on an API error or a spent quota (StopFailure, which fires instead of Stop) now publishes `turn_state=ended_api_error` and clears `children_running`, so `channel-send --ruling` and `hw ruling` stop reading the pane as awaiting a child. `install.sh` registers `hooks.StopFailure` beside `hooks.Stop`; run it again to pick it up.
- `hw ruling` against a pane that says `ended_awaiting_child` with a `turn_ended_at` more than 10 minutes old warns "probablemente obsoleto" and names the plain `channel-send` that delivers. The ruling is queued all the same.
- The setup brain guard's python-heredoc exemption applies only to a quoted delimiter.
- `setup/heavy --status` shows `[setup]` or `[product]` on every holder and queued job, and queued jobs in the order they are served.
- A guard (`setup/guards/deny-headless-chrome-keychain.py`, installed by `setup/install/install-headless-chrome-guard.sh`) refuses a `--headless` Chrome/Chromium launch without `--use-mock-keychain` and `--user-data-dir`: without them macOS pops a Keychain dialog. It reads the command line only; a launch from inside node code is not seen.
- `setup/heavy --short` warns when it is asked to run a `go test` with no `-run`, pointing at `setup/go-test-core.sh --affected`.

### Changed
- A brief that declares Judgment Day and carries `## Goal` and `## Done when` has the close tell the executor to hand both
  sections, verbatim, to each judge beside the diff; each judge answers per Done-when rule: held / broken (file:line) /
  not judgeable from the diff, and the report lists every "not judgeable" rule. A brief without both sections gets the
  close it had.
- `docs/BRIEF-TEMPLATE.md`: `## Done when` asks for the rules the behaviour must hold on real data and what the feature
  is for (a rule that can only break on real data is also a check in `## Testing / Verification`); `## Out of scope`
  carries the smallest-change line (`setup/CLAUDE.md` points at it); `## When you finish` says a dropped item is a `pass`
  row with `dropped: <proof>`, since done-invoker accepts only pass, fail or unresolved.
- `setup/gate-select … touched` lists first the subjects that spell a changed path whole (the narrowest path first), then
  those that name only its bare word, then those reached through the closure; cheapest within each. Same set, same cut. On
  foreman-friction-1106's range 1131 and 1014 move from #230 and #229 of 236 to #19 and #18.
- The CLI cockpit's cards read clean at 66 columns: the ruling input opens only on the card whose `ruling` button was pressed (and closes on a second press or once queued), the title is one line that truncates with `…` and leaves out a brief title that only repeats the task (`Brief: <task>`), the status keeps its width, the `▰▱` glyph bar and the trailing `· unknown` are gone.
- The reasoning level of a dispatch has one door on every vendor: `--effort`. A level written inside the model id
  (`--model opencode-go/deepseek-v4.1-flash:max`, pi's own CLI spelling) is refused before anything is built, naming the
  model, the level and the `--effort <level>` to use instead, instead of being dropped while the roster's own level won.
  The refusal is one check for claude, codex, opencode and pi, on `--model`, on a brief's `model:`, and in `hw next`.
  A `:` that is part of a model id (`:batch`, `:free`) is untouched.
- The dry run's effort line reads the same on every vendor: `effort=<value>  (chosen)` when `--effort` asked, and
  `effort=<value>  (default; <source>)` when a default supplied it — the lane's declared default for that vendor
  (pi's roster, by the brief's kind) or `the vendor's own`. The values are unchanged; pi still defaults to low.
- `setup/go-test-core.sh` waits at most 300 s for the batch lock when it runs under `setup/heavy` (`HW_HEAVY_RUNNING=1`), instead of 3600 s, so a gate holding a heavy slot fails within minutes naming the holder. An explicit `HW_GO_TEST_LOCK_WAIT` still wins.
- The executor sleep/poll guard now refuses a `go test` over `core/` in the background too when it names `./...` or has no `-timeout` of at most 10m, and points to `setup/go-test-core.sh --affected "$HW_ARTIFACTS/changed" --run`.
- `hw review-range` warns on stderr that the range is EMPTY when the base is HEAD (a `base: task/<x>` brief); exit 0 and the SHA stay.
- The executor prompt, `setup/CLAUDE.md` and `docs/BRIEF-TEMPLATE.md` say plainly that an executor verifies with touched subjects and partitions only and the full fast gate is the brainer's; they also say the gate reads a snapshot taken when it starts, and use `$HW_ARTIFACTS/changed` instead of `/tmp/changed`.
- The executor prompt line now gives the touched-subjects form (`HW_TEST_CHANGED=… HW_TEST_GATE=fast bash setup/test-hw --keep-going`, in the background) and says the full gate is the brainer's.
- `checks.md` rows are split only on unescaped pipes, so a `\|` inside a code span no longer shifts the verdict column.
- The guard message and `go-test-core.sh --help` give the one-test form `setup/heavy --short -- go test -count=1 -run <T> ./<pkg>`; a red partition prints its `--- FAIL:` lines right above the `not ok` line.
- `deny-blind-process-kill.py` refuses `pkill -f` on `go-test-core.sh`, `go test`, `test-hw` and `setup/tests/` (shared between executors) unless the pattern names the caller's own worktree path; kill by PID.
- `hw ruling` writes `RULING-STEER-FAILED` (vendor, exit, herdr's reason) or `RULING-STEER-SKIPPED` (vendor, why) to the run's `transcript.log` when a ruling for a pane that could be pi is queued unsteered, so a ruling that waits 40 minutes leaves a trace. The cause of the unsteered rulings in herdr-app-viewer is UNESTABLISHED.
- The executor prompt's pi preamble budget moves 5300 -> 5400 B for the touched-subjects form.
- `setup/go-test-core.sh --affected … --run` prints `estimated N s over M partitions` first; inside an executor (`HW_TASK`) it exits 75 over `touched_budget_seconds`, naming the focused `setup/heavy --short -- go test -count=1 -run <T> ./<pkg>`.
- `hw` warns at dispatch when a setup brief's Done when or Verification orders a run of `setup/test-hw` (the touched form with `HW_TEST_CHANGED` is the one mention that passes); the executor prompt's done-invoker line names `done-invoker --check`.
- `channel-send` refuses an endpoint that starts with `--` (`channel-send herdr <pane> --report - msg` took `--report` as the endpoint and waited 90 s); the executor prompt says frictions go to `mem_save` under `<lane>/<task>/friction` with the #id in the done summary, never by `channel-send`; `docs/BRIEF-TEMPLATE.md` says a new top-level path needs its `setup/export/manifest` line in the same commit.
- `setup/commit-tree` asks `setup/export/check` over the tree it is about to commit, in seconds, and
  refuses what the check refuses. It runs no hook, so a leak used to surface only in a gate of hours.
- `setup/CLAUDE.md`: before the gate, an executor that changes a message's text searches its old text in `setup/`, `core/` and `docs/` tests.
- `setup/install/install-gh-image.sh` builds gh-image from the audited source instead of downloading a release binary:
  it fetches the pin's commit by full sha, builds it with `go.sum`-checked modules (`-mod=readonly`, no cgo, an
  environment of its own) and installs it only if its sha256 is the pin's. `--from` is now a source checkout, refused
  unless its `HEAD` is the pin's commit. The pin records the commit, the Go toolchain and the build's hash
  (darwin-arm64); the old release binary is refused by `bin/gh-attach`. Reinstall with `setup/install/install-gh-image.sh`.
- The contract goldens (`golden-t4`, `golden-t5`) store the prompt's byte count as `@N@` (`deliver @N@ bytes`, `executor, @N@ bytes)`), in `contract_norm` and its in-process twin `inprocNorm`: a prompt-text change no longer rewrites ~96 goldens whose only change was that number.
- `setup/heavy`: setup jobs may take every free slot while no product job holds a slot or waits; the reserve (slots - 1, or `HW_HEAVY_SETUP_MAX` when set) applies the moment one appears. The memory floor is untouched.
- The headless-Chrome guard now runs on the shared tokenizer `sd.tokenize` (`deny-sd-shell-var.py`, installed beside it) instead of its own shlex code, with a shared corpus `setup/guards/shell-vectors.json` run by its test; an internal error refuses. It now sees `$(...)`/backtick launches, `do`/`then`/`if` keywords, `sudo -u x`/`timeout -s SIG` option values and `open -a "Google Chrome" --args`, and `2>&1` no longer splits a complete launch.
- `--reset`, `--resume`, `--self`, `--await-idle` and `brain relaunch` have no herdr-core mapping yet: run from an app
  terminal they are refused by name, with "Nothing was sent and nothing was restarted".
- A plain herdr TUI pane is unaffected, byte for byte: with no `HC_TERMINAL_ID` the brainer takes the workspace/tab
  path it always took and `hc` is never executed.
- KNOWN-LIMITATIONS L29: delivery to the app and the ask hold now work; `hw` dispatch, `hw next`, `hw done`/`hw reap` and the outbox flush on hc still do not.
- The herdr app's cockpit shows the whole text of a title, meta, progress, report or attention line on hover, since each is clipped with `…` at the panel's width. The task name (which wraps) and the folded subagents summary line have no hover.
- A cockpit row is wired to focus its executor's terminal on click when the app's core (`hc`) holds that terminal. Today the state writer records only TUI pane ids (`w1:p11`), which the app cannot reach (KNOWN-LIMITATIONS L29), so a click does nothing yet; it starts working once an executor runs in `hc` and the writer records its terminal id.
- The Issues panel (`herdr-app/mods/foreman-issues`) says each fact once, in all three looks: a row names its repo without the org, and only when the list mixes repos (a chosen repo chip, or a group of one repo, already names it); state shows only under `Any`; dates are one relative format (`5d`, `2mo`, `1y`) instead of `13d` beside `2026-09-04`; the title takes the freed width. The header drops the panel's name (the tab or the switch label says it) and shows its count only when a filter narrows the list or the 200 cap cuts it; `reading…` is said once. D and G lose the `Open 22 · updated ↓` band. The issue viewer shows the whole title, wrapped, under its head. The rules are plain functions in `rows.js`, held by `rows.test.mjs`.
- The Issues panel (`herdr-app/mods/foreman-issues`) draws its filters in two rows instead of four under a header bar: `updated` and Refresh (and the count, when a filter narrows the list) join the search row; Work/Personal, Involving/Author/Assigned/Mentioned and Open/Closed/Any share one row, a wider gap between the groups, wrapping a whole group at a time in a narrow panel; the repo chips keep their own row. The first issue row starts 88 px higher in C and G and 92 px in D at 816 px. Every control, count, selection and copy is unchanged. Held by `rows.test.mjs` item 12.
- The Issues panel (`herdr-app/mods/foreman-issues`) names each repo once: under `All repos` the rows sit under one quiet header per repo (its short name and count — C's label, D's band and G's row from `tokens.js`), in the repo chips' order, and no row repeats the repo; with one repo shown there is no header. The `#number` sits in a fixed-width column (the longest number's), so every title starts at the same x in C and D; G already aligned its titles under the row mark. Held by `rows.test.mjs` items 10 and 11 (`byRepo`, `numWidth` in `rows.js`).
- The Issues panel splits into Work (every repo of one configured organisation) and Personal (the rest), with the repo filter inside each group, and never lists one excluded repository; both rules are data in `foreman-issues/groups.js`, held by `groups.test.mjs`.
- KNOWN-LIMITATIONS L29: `hw next` and the outbox flush work on hc; `hw done`/`hw reap` still do not.
- The Herdr app's right column switches between Cockpit, Issues and Artifacts from a row of three labels (a layout `stack` plus `layout.select`), so the issues and artifacts panels no longer need a shell command. The file viewer and palette entries stay blocked by app limits (no mod commands in the palette, no file-open hook), stated in `herdr-app/README.md`.
- The Herdr app's default look is now `c-mono-signal` (pure black and white, Geist Mono, one cyan for what waits on the user), shipped as `herdr-app/themes/c-mono-signal.json` and chosen by the layout. The previous look is the built-in `graphite` theme; switching is the app's own `app.theme` from the palette, persisted, with no code.
- Herdr app panels, v2: an artifact now shows as it renders (Chrome headless, with a mock keychain and a throwaway profile, draws the page to a cached PNG shown scrollable at the panel's width); the issue preview, an artifact's text answer and the file viewer draw markdown through one renderer (headings, lists, code, quotes, comment blocks, GitHub-colored label chips, a state dot) in the active theme's tokens.
- The Herdr app's foreman layout follows Zed's grammar: spaces and agents on the
  left, terminals in the center, the cockpit in the right column, the status bar
  at the bottom.
- The four foreman mods (cockpit, issues, artifacts, viewer) share one look from
  an identical `tokens.js`: one type scale, hairline separators instead of
  bordered cards, status as a colored dot with neutral text.
- The Herdr app's foreman looks hold WCAG AA and one "waits on you" color. The cockpit paints an ask and a report with the theme's `done` (the app's own "waits on you" status) instead of the terminal's `ansi3` and the focus `accent`: look C draws both in its signal cyan (they were yellow and white, white like working), look G draws an ask blue instead of a yellow that matched working. Theme values: C `dim` `#7a7a7a`, `done` `#00e5ff`; D `dim` `#80848c`, `done` `#7c86e8`; G `chrome` `#2f343e` (Zed's dock color, where the app paints its sidebars and the cockpit), `dim` `#9a9eab`, `blocked` `#ea858b`. `looks.test.mjs` now holds AA for every look's text on `chrome` and `background` and keeps `done` apart from `working`.
- Each Herdr app look is now a whole window, as its approved mockup draws it, not only a palette: `herdr-app/layouts/foreman.json` (C), `foreman-d.json` (D, Linear) and `foreman-g.json` (G, Zed) bring their theme, fonts (C Geist Mono; D system UI + JetBrains Mono; G IBM Plex Sans + Lilex), region sizes and paint, and replace the app's own sidebar, tab bar, pane header and status bar with foreman parts drawn per look (`mods/foreman-cockpit/chrome.js`, `props.part`/`props.look`). The cockpit, Issues and Artifacts draw each look's rows, status glyphs (■/●/○, ◐/●/○/✕), sections and callout. Switch from Settings (each layout has a preview) or `ctrl-shift-l`. Theme changes: D `surface` `#1a1b1f`, G `chrome` back to `#3b414d` and `done` `#7fb6ec`. New `~/.config/herdr-app/layouts` symlinks: `foreman-d.json`, `foreman-g.json` and the three `foreman*.png` previews.
- A plain herdr TUI pane is unaffected: with no `HC_TERMINAL_ID`, the Stop hook and the invokers take today's path,
  byte for byte.
- `docs/pi-vendor.md` and `setup/export/overlay/docs/KNOWN-LIMITATIONS.md` (L3b): the specialists row names the plugin
  agents, and the "plugin skills are not passed in a product lane" line is corrected — the plugins a brief declares ARE
  passed (`-e`, skills included), only the user-level skills are not.
- `setup/tests/1273-pi-ve-los-agentes-de-los-plugins.sh`: the dry run names the agents, the adapter registers them
  (hermetic), and a LIVE pi session (real pi, real pi-subagents, a local scripted provider — no quota) runs
  `pstack:comment-sicko` with the registration and reproduces `Unknown agent` without it; the same session asks pi for its
  loaded skills (`get_commands`), so the plugin skills are proved reachable too.
- `setup/pi/test-hw-executor.mjs` mode `plugin-agents`, `core/t6_pi_test.go` `TestPiPluginAgentDirs`,
  `core/invokers/pi_transcript_test.go` (a plugin agent through `subagent`), and the closing's golden in
  `core/t5_review_plugins_test.go`.
- **Review children get the diff as a file, on every vendor.** pi-subagents' `reviewer` declares `tools: read, grep, find, ls`
  (no shell, by design — the file belongs to the npm package), so 3 of 4 review children of herdr-app-artifacts could not run
  `git diff`. Both closings now say: write the range's diff to `$HW_ARTIFACTS/review-range.diff` and give that path to every
  review subagent and judge. The agent sentence also says to pass `async:false` where the call has that field (both judges:
  the pi proof needs it explicit). A declared plugin whose agents directory path has a space or `:` is now said at dispatch
  (`NOT LAUNCHABLE here … has a space or ':'`) instead of dropped silently. Prompt-size budgets moved for the clause.
- A product lane that declares `vendor: claude` with an `account` and no `model` now dispatches Claude Code on that account (`CLAUDE_CONFIG_DIR`), with the model chosen by the default and the `kind:` rules. One lane moved from opencode to this; `--agent opencode` still works there, and live executors keep their vendor.
- `setup/heavy` serves a queued product-lane job (anything whose lane is not `setup`) before any queued
  setup-lane job, whatever their arrival order; FIFO inside a class. The lane is `HW_HEAVY_CLASS` — a caller's own
  declaration, cooperative and unverified — else `HW_PROJECT`, else a shell standing in the setup lane's own brain checkout
  (`HW_BRAIN_ROOT`, which is all a brainer's shell has), else the `setup-` tag prefix; an unknown lane counts as product.
- Setup-lane jobs together hold at most `HW_HEAVY_SETUP_MAX` slots (default: slots minus 1, minimum 1). A budget on setup,
  not a promise to product: the cap and the slot scan both use the caller's own `HW_HEAVY_SLOTS`, so a caller asking for fewer
  slots cannot reach one setup leaves free, slot 2 needs 20% free memory, and a product waiter takes whichever slot frees first.
- A setup job queued longer than `HW_HEAVY_SETUP_STARVE_MIN` minutes (default 60) is served ahead of product jobs, inside the
  reserve.
- A brief's `## Testing / Verification` fence pins only the touched subjects and partitions, minutes long, and not the full
  fast gate: `hw done` re-runs the pinned line under a 900 s ceiling, and the gate takes longer than that. The full gate is
  still the executor's last run, written once in `setup/CLAUDE.md`.
- `docs/BRIEF-TEMPLATE.md` tells executors to run `setup/export/check` before committing and to use `setup/mutation/safe-mutate` for old/new proofs.
- The cockpit card shows no model (instead of the sentence `n/a — hw has no model reader for vendor …`) for a vendor hw cannot read a model from.
- `setup/commit-tree`'s export refusal for a new or deleted file now says to edit `setup/export/manifest`, name it in the same call, and mentions `setup/export/check --tracked FILE`.
- `docs/BRIEF-TEMPLATE.md`: an "After merge (brainer)" section for installs that point at the main checkout.
- A queued ruling reaches a working claude executor between two tool calls: `bin/hw-stop-hook.sh post-tool` (a `PostToolUse`
  hook, merged into `~/.claude/settings.json` by `install.sh`) claims the queue and answers `additionalContext`, in order, once
  (`ruling-delivered.<n>` records `via=post-tool`). The turn-end and done-invoker routes are unchanged, and `channel-send --ruling`
  still refuses a working receiver. `hw ruling --help` and `CLAUDE.shared.md` say so.
- The in-process Go partitions of a fast gate run half the cpus at once (7 of 14, two cpus each), not a third,
  and start longest first. A partition measured 0.5-0.7 cpu of wall, so four at once left most of the machine idle.
- The suite's time budget gate estimates what actually runs. Retired subjects no longer count, and the Go
  partitions do. The SUITE ceiling now bounds the worst-case fast gate (a diff that reaches core/, every partition
  queued), not the full suite.
- A green Go partition's line names its wall: `partition <name> green (...) in <N>s`.
- `go-test-core.sh --affected` names, on stderr, each changed path that queues every partition, and why:
  the deps file does not list it, or every in-process test reads it.
- The full-suite budget estimate is back under its ceiling: 863 (`las-anclas-de-revive`) was budgeted at a flat 600 s and measures 178.69 s, so the estimate falls 2933 s -> 2862 s and the SUITE ceiling is lowered 2931 -> 2870.

### Fixed
- `setup/tests/510`: three mutant needles no longer matched the selector or the runner, so the subject died before its
  last mutants ran.
- `cockpit-state` publishes `model: null` when hw could not read the model (the receipt's `model_running` of `none — <why>`); the diagnostic stays in `hw receipt` instead of being drawn as the card's model.
- `setup/heavy` no longer reclaims, as "had reported", a job that started after its run's report:
  an executor reopened by a hand-written `channel-send` keeps its gate instead of being killed (143).
- `hw done`'s pinned verification is killed whole at `HW_VERIFY_TIMEOUT_SECONDS`: the process group and
  every descendant (heavy's jobs sit in a group of their own, which `timeout` never reached), exit 124.
- The pre-commit hook's closing list of red lines ("the red lines of the gate, again") now prints when the gate's output is larger than the pipe buffer (64 KB); a `grep -q` pipe under `pipefail` swallowed it.
- The fast gate queues the Go test job (`go test` over `core/`) before the bash subjects, so a red Go test is reported in seconds instead of after the whole subject sweep.
- The Herdr app's looks C, D and G work again: each layout (`herdr-app/layouts/foreman.json`, `foreman-d.json`, `foreman-g.json`) draws the window with the app's own mods (`workspace-chrome`, `spaces`, `agents`, `tabs`, `pane`, `workspace-status`), styled by the look's theme, fonts, region sizes and paint. The premium pass's drawn stand-ins (`foreman-cockpit/chrome.js`, `props.part`) are gone: they showed empty Spaces/Agents headings, no tab bar, no space and a stub status bar. `looks.test.mjs` now fails any layout that replaces those mods. Proved in a second, isolated Herdr app (own home, app socket and core): switch/create/rename/close a space, open/switch/close a tab, agent status and click-to-focus, status bar, Cockpit/Issues/Artifacts, 19/19 per look with the look switcher below.
- Cockpit rows have no hover: the app's tooltip drew the whole report as an unstyled bar across the window. A report and what waits wrap under the row instead (`hover.test.mjs`).
- A row with no model reads clean: hw's `null` and its `n/a — hw has no model reader` are not drawn as a model; the row shows `—` (D, G) or leaves the field out (C) (`state.test.mjs`).
- `channel-send hc`'s idle gate ignored `hc wait`'s exit code, so a failing `hc wait` was re-run in a hot loop until the budget ended; it now backs off a second and lets `hc get` decide.
- The cockpit no longer repeats a task's name as its title (`Brief: <task>`),
  draws an unknown effort as `—`, or prints an empty `report:` line.
- `hw` on the herdr-core route no longer looks up, or focuses, a herdr tab or space that happens to carry the task's label.
- `cockpit-state --print-path` inside an executor (HW_TASK set) names the brainer's file from `HW_INVOKER_PANE`, not the executor's own pane, and exits 1 with a stderr line when the file does not exist (it used to print a path that never exists and exit 0).
- `bin/gh-attach`: when `hw secret check` cannot run (hw-core not built) it names the build step (`setup/build-core --native`)
  instead of calling the cookie item missing; "missing" is said only when hw reports the item is not in the folder. Its store
  hint now says to type the command first and copy the cookie last, so the clipboard still holds the cookie when it runs.
- hw's two `authorizes:` refusals teach the rules: the Keychain-handle refusal says a Bitwarden item belongs in `secrets:`,
  the "more than three fields" refusal says one `authorizes:` line per entry. `docs/BRIEF-TEMPLATE.md` documents
  `authorizes:` and `secrets:` in its frontmatter block.
- `docs/BRIEF-TEMPLATE.md` gains a `## Limits` section (after `## Out of scope`) that holds the smallest-change line, the
  heading the close prompt already calls "the brief's Limits"; `setup/CLAUDE.md` points at it.
- **pi runs the plugin reviews its brief declares, by the same names a Claude executor uses.** hw names each declared
  plugin's `agents/` directory (`HW_PI_PLUGIN_AGENT_DIRS`, `<plugin>=<dir>`) and `setup/pi/hw-executor.ts` registers every
  file in it with pi-subagents as `<plugin>:<name>`; `subagent` with `pstack:comment-sicko` now resolves instead of
  answering `Unknown agent: pstack:comment-sicko` (measured live, 2026-11-09: three pi executors in a row improvised
  around it — a generic reviewer, an inline review, a `review-skip:`). A plugin's agents are not filtered by hw's
  framework prefixes, and keep the prefix: the bare `comment-sicko` is not registered.
- **`done-invoker` proves that run like a Claude one.** The proof was already there for a pi `subagent` call that ran and
  waited (`core/invokers/transcript_pi.go`); what was missing was a name it could ever see. A `review-skip:` is no longer
  the honest exit for a plugin agent pi can run.
- **The dispatch says when a declared agent piece has no door.** Without pi-subagents the `pi specialists` line adds
  `NOT LAUNCHABLE here: the review's agent pstack:comment-sicko needs pi's subagent tool…` instead of silently listing
  nothing. With it, the line names each plugin agent and its directory.
- **The review-agent sentence asks for the foreground, on every vendor**: `Launch the review agent … in the foreground —
  no background launch (run_in_background, async:true): a background call proves the launch, not the run`. Measured
  2026-11-09 (herdr-app-viewer): a `run_in_background:true` call was refused by the closing, costing 8.5 min and two
  more cycles.
- `hw … --agent pi` with a brief that declares plugins opens on the executor instead of on pi's inventory. The private
  agent directory such a launch already gets now carries `quietStartup: true`, so pi stops printing `[Context]`,
  `[Skills]` (every one of the ~68 skills thermo, ponytail and pstack ship), `[Prompt conflicts]` and `[Extensions]` on
  the first screen; pi's own diagnostics still print when pi is quiet (`showDiagnosticsWhenQuiet`), so a skill pi had to
  skip is still named. It is a settings field, not a flag: pi has no `--quiet`.
- A plugin whose skill an earlier declared plugin already ships travels as a per-run mirror of itself with that one
  `skills/` entry left out (`$HW_PI_SKILLS_ROOT/pi-plugins/<plugin>-<hash>`, links into the installed plugin). `thermo`
  and `pstack` both ship `thermo-nuclear-code-quality-review`; pi kept the first copy and printed a `[Skill warnings]`
  block for the second, which was the whole first screen. Nothing vendored changed, and pstack keeps its own copy for a
  launch that declares it alone.
- `PONYTAIL_QUIET_STARTUP=1` is exported to a pi launch that declares `ponytail`, which stops its extension's
  `Ponytail loaded: <mode>` toast; its statusline keeps naming the mode. No pi setting reaches that line.
- A pi executor whose provider quota is spent now reports the task blocked to its brainer: the adapter runs
  `done-invoker --blocked` once, naming the quota, the branch HEAD sha and the `checks.md` counts. Before, the run ended
  with only a `provider_quota` receipt row and the brainer found the dead pane by reading it.
- `deny_setup_brain_writes.py` no longer refuses `python3 - <<EOF … EOF` followed by brain's `bin/done-invoker` or
  `ask-invoker` run by path, which its own docstring allows. A script that merely names them as an operand is still refused.
- `ask-invoker` and `done-invoker` send nothing, and say why, when an ancestor process is a headless agent (`claude -p/--print`, `pi -p/--print`, `opencode run`): a probe nested in a run inherited its `HW_RUN`/pane and spent the real run's asks. An interactive agent among the ancestors is a real executor and is not refused.
- The setup executor's brain write guard judges each `;`/`&&`/`||`/newline piece: `mkdir -p .artifacts; cat <brain>/…` is no longer denied because of the read, while a mutator that writes brain, `cd <brain> && rm …`, pipelines into `xargs`, variables and interpreters stay denied.
- The headless-Chrome guard no longer lets `chrome --he''adless …` or `$(which chrome) --headless …` through without `--use-mock-keychain` and `--user-data-dir`.
- `hw done` on a run whose own `done-invoker` already closed it says so and verifies nothing, instead of alarming about uncommitted work.
- The test suite exports a short `HW_ENGRAM_HEALTH_TIMEOUT`, so subjects that call `ask-invoker` no longer wait 10 s per try.
- The app cockpit row no longer ends in `· unknown` when the agent status is unknown.
- A test fails when a `herdr-app/layouts/*.json` leaves out one of the app's 6 built-in mods without an allowlisted reason.
- The repo-write guard no longer refuses a read-only command (`sed -n` of a file reached through a symlink into a protected tree) just because a `cp` elsewhere in the same command line does not touch that tree; a write through the symlink is still refused.
- A ruling consumed by `done-invoker` is no longer lost to a truncated read: its text stays in the run dir as `ruling-text.<n>`
  (turn end and done-invoker both), and the held report names that path on its first AND last line, so `done-invoker … | tail -1`
  still finds it.
- Seven core files had no line in `setup/suite-data/go-test-deps.txt`, which turned a check of that file red.
  They are now listed as read by every partition, the conservative choice until they can be measured.
- The suite budget estimate (2870 s) counted 60 retired subjects (10344 s) that no gate runs, and none of the
  Go partitions that every gate reaching core/ runs.

## [0.7.3] — 2026-11-06

### Added
- A pi executor has `monitor` (a long command's matching output lines are events, batched into one wake per
  second, with a mandatory timeout and an event cap) and `job_list`, beside `bash_background` and `job_stop`.
  They keep the write, secret and sleep-poll guards and the output filter.
- Judgment Day is enforced in code when a brief declares it, on pi and Claude: `done-invoker` reads the judges'
  calls from the transcript and refuses a fourth two-judge round (the first plus two re-judgments) or a ninth judge run, and a re-judgment that adds
  a finding to the first judgment's frozen ledger (unless the judge marks it `fix-caused`, or the finding is at a file its own
  prompt names); a close reporting `ESCALATED` is accepted over either breach.
- A pi executor records at session start whether a background subagent can start (`pi_background_subagents`).
  A new live probe, `setup/pi/test-live-subagent-wake.mjs`, proves the wake with chord absent: idle, mid-turn and
  compacting.
- `bin/gh-attach <owner/repo> <number> <image>... [--comment "<text>"]` attaches screenshots to a
  PR or issue as GitHub user-attachments, with no commit, and prints their markdown. It runs the
  pinned gh-image (v1.4.1, sha256 checked on every run) with the session cookie only as the
  Bitwarden item `github-user-session`, resolved by `hw secret run`; the tool gets an
  environment of its own and is never started without the token.
- `setup/install/install-gh-image.sh` installs that build under `~/.local/share/hw/tools/gh-image`
  and refuses a checksum that is not the pin's.

### Changed
- A review is opt-in: a brief with no `review:` closes with none, and `review: none` needs no `review-skip:` line on
  any `kind` (a declared review is enforced as before).
- The sleep-poll rule is narrower, on Claude and pi alike: a foreground poll loop is allowed under `timeout`
  up to 120 s, and a standalone `sleep` is refused while background work is in flight (a state pi reports; Claude's
  hook cannot see it).

### Fixed
- The archive copy of a pi run's transcript no longer depends on the worktree sitting at `work/<lane>/<task>`:
  it lands beside the task's archived artifacts, takes the session the run recorded instead of the newest one on the
  machine, and the close says where it went. A `session_file` is copied only when it is a `.jsonl` under a pi session root.

## [0.7.2] — 2026-11-05

### Fixed
- `secret-unlock --auto` no longer calls every `bw unlock` failure a rejected master password. Only bw's own
  "Invalid master password." is one; a broken node/bw, a migration error, a server or network error and a timeout
  are reported as what they are, keep a live session and retry on the next run, and page the setup brainer only when
  the session has under 60 minutes left (or none), naming the machine's fix instead of asking for the password.
  `secret-unlock --setup` keeps the stored password when bw could not judge it.
- `hw secret status` runs a no-vault `bw --version` and reports a bw that cannot start.

## [0.7.1] — 2026-11-05

### Added
- A pi executor's declared Judgment Day is proved, not assumed: the dispatch writes `jd_agents_t<N>`, and
  `done-invoker` refuses the close unless the session records a call to `jd-judge-a` and another to
  `jd-judge-b` (agent, task, `async:false`). The builtin `reviewer` no longer stands in for a registered judge.
- The extension a plugin's child discovers: a plugin dispatch's private pi agent directory carries
  `extensions/hw-child-guard.ts`, so pstack's `agent` children are held to the executor's write guard and
  secret-read redaction.
- A pi close proves pstack's review agents too: a foreground call to pstack's own `agent` tool (its
  `subagent_type`) counts, so `pstack:comment-sicko` can run and be held to the proof.
- A pi executor runs a shell command in the background and is woken in the session when it ends, with
  its exit code, its last 20 lines and the path of its whole output (`bash_background`, the equivalent
  of Claude's `run_in_background`), and stops one with `job_stop`. The command runs through pi's own
  shell operations, at most 25 run at once, and a turn that ends while one runs is a legal turn end, so
  the executor stops and is woken instead of hand-rolling a poll loop.
- The sleep-poll rule reaches pi: a `sleep` over 30 s, a `while`/`until … sleep` loop and a foreground
  `tail -f` are refused by the same guard Claude's hook asks, and the refusal names pi's own
  background tool. An unbounded loop or follow is refused in the background too, and a bounded one is
  allowed, as before.
- A pi executor's subagents carry the lane's model tiers: `pi_subagent_models` in
  `projects.json` maps a Claude agent's `model:` (`haiku`, `sonnet`, `opus`) and any
  agent the lane classifies by name to a pi model and thinking level, registered in
  pi-subagents' own `model`/`thinking` fields. Explore agents read on the cheap
  model at off/low thinking; build and review agents run a strong model at
  medium/high. The receipt's `pi_specialists` row names what each specialist runs.
- A pi executor that reads more than 3 files in one request (or 40 KB of text)
  gets ONE steer toward the explorer, through pi's native
  `sendMessage(deliverAs: "steer")`, and the receipt records it
  (`pi_exploration_budget`). It is armed only where hw injected an explorer.
- Under `--keep-going` every red subject is re-run alone with `env -i` and labelled ENV-ONLY, FLAKY, STALE-AT-BASE or
  REAL, printed beside it in the final `not ok` list; at most `HW_TEST_LABEL_MAX` (6) subjects and
  `HW_TEST_LABEL_BUDGET` (600 s), and past the bound the label is UNLABELLED, never guessed.
- `hw` warns at dispatch when the paths a brief names, or the paths this task's branch already changed, overlap the
  unmerged branch of another LIVE task of the lane: the warning names the task and the files. It never refuses.
  (2026-11-04: two live tasks edited `core/invokers/transcript_pi.go` and `setup/pi/hw-executor.ts` at once.)
- `hw --dry-run` names the thinking level a pi executor will really run at, and warns when pi clamps the request or when
  it is above the pi-roster ruling. Measured 2026-11-04 on `opencode-go/deepseek-v4.1-flash`: off/minimal→low,
  low→low, medium/high→high, **xhigh/max→max** — three real rungs, correcting the 2026-11-01 ruling in `setup/decisions.md`.
- A setup executor can no longer write in the brainer's checkout of brain: with `HW_TASK` set and `HW_PROJECT=setup`,
  the Write and Edit tools, a Bash that writes there, and a `cd` into it are refused, in the Claude hook
  (`setup/guards/deny_setup_brain_writes.py`, registered in `.claude/settings.json`) and in the pi adapter. Reads,
  brain's `bin/` tools by path and the executor's own worktree stay allowed; the brainer is not judged.
- A pi executor's prompt says which guards judge it, from where, and how old they are: the lane root's copy, never its
  worktree's. The adapter is read once at session start, so a rebase or a ruling that changes it reaches only a new
  session; the sleep-poll rule it spawns per call is read then, from that same lane root; the two global hooks are also
  per call but from `~/.claude/hooks`. The line says to report which guard judged it instead of re-running a refused
  command. Measured 2026-11-04: a run whose branch had gained the sleep-poll guard still saw a `sleep 540` pass, because
  the adapter loads at session start and from the lane root. The pi prompt sample sat at exactly its 5000 B ceiling, so
  its budget moves to 5300 for this rule, with the reason in `core/t5l_prompt_sample_test.go`, and nothing else moves.
- `~/.cache/hw/bw-unlock.log` is a timestamped line per `--auto` outcome (`ensure`, `check`);
  a rejection carries bw's own error text with passwords, session tokens and `BW_*` values redacted.

### Changed
- The shared Go build cache is capped at 12 GB instead of 4 GB, so parallel
  worktrees no longer evict each other's builds and recompile on every gate.
- pi's two Judgment Day judges travel in ONE `subagent({workflow:"parallel",…,async:false})` call, the shape
  pi-subagents' parallel resource takes, because a second `subagent` call in the same turn is refused; the
  transcript reader counts that call as both judges, and none of `workflow:true` or a script path proves anything.
- pi's closing says so itself when `jd-judge-a`/`jd-judge-b` are not on disk, or when pi-subagents is absent and
  neither a judge nor a `reviewer` can run, instead of handing over names that are not registered.
- KNOWN-LIMITATIONS lists, row by row, every executor optimisation Claude gets with pi's equivalent or the
  reason there is none.
- The shipped text names no machine-local tool of whoever built it: `hw secret` and
  `secret-unlock` say you schedule `secret-unlock --auto` yourself, on macOS, instead of
  pointing at an installer this project does not ship, and `setup/heavy` and the runner
  describe "the memory guard" rather than naming one.
- `hw help advanced` and `docs/KNOWN-LIMITATIONS.md` call `--account personal` the second
  account, which is what it is.
- Judgment Day's judges now check trust boundaries: a value a diff reads instead of
  creates — an inherited environment variable, argv, a file, a directory listing, a
  message from a peer process — is a finding when the code uses it without
  validating it, and both judges carry the rule word for word, so the pair stays
  blind and symmetric.
- The pi manifest's `pi subagents` line names the tier table a specialist's
  `model:` resolves to (and the agents the lane classifies by name), instead of
  saying the model is not carried.
- `docs/pi-vendor.md` records that a LIVE pi session changes its own thinking level and model (`/thinking`, `shift+tab`,
  RPC `set_thinking_level`/`set_model`), so effort never needs a relaunch.
- `done-invoker --check` runs every close gate (the 900-character limit, `checks.md`'s verdicts, a
  declared design boundary, the plugin review proof) and delivers nothing, so a refusal is found
  before the work is done. `done-invoker --help` prints the real usage, `--help` included anywhere
  among the flags.
- Docs: the judgment-day skill names pi's single-call parallel form for the two judges
  (`subagent(workflow: "parallel", …)`), beside Claude Code's two `Task` calls.
- Docs: the brief template orders the close — commits, Judgment Day, its fix rounds, and the ONE fast
  gate on the final tree — and says every path is relative to the worktree; `setup/CLAUDE.md` names
  the changelog fragment path, `setup/export/overlay/changes/task-<task>.md`.
- Docs: a focused `-run` test of seconds runs as `setup/heavy --short -- <cmd>`, beside a
  held slot and never in the slot queue; `setup/CLAUDE.md` and `docs/BRIEF-TEMPLATE.md`
  say so with the 120 s cap.
- `secret-unlock --auto` leaves a session with over half its life left alone and says so.
- `hw secret check` on a locked vault makes the same single `--auto` try as `hw secret ensure`
  before refusing.

### Removed
- Every notification foreman sent: the dispatch, executor done/blocked, ask,
  `hw wait` and close-FAILED announcements, and the release cut's macOS
  notification. What they said is still where it was — the brainer's report,
  the pane's metadata, `hw status` and `close.log`.

### Fixed
- `hw help flags` described `--effort` as «claude and codex only», while the
  code carries it for all four vendors: claude's `--effort`, codex's
  `-c model_reasoning_effort=`, pi's `--thinking`, and opencode's
  `reasoningEffort` overlay. The entry now says what each vendor takes.
- An in-process test derives which vendors carry `--effort` from the command
  line the code builds and fails when the help entry names a different set.
- A pi dispatch whose brief declares a plugin runs on a private agent directory
  whose settings keep `theme`; the theme's JSON is now linked read-only into
  `<private>/themes/<name>.json` (the real `themes/` directory or a package's
  `pi.themes`), so pi no longer prints `Failed to load theme "<name>"` and falls
  back to the system theme.
- `hw revive` clears the run's `done` marker when it marks it reopened: `channel-send --report-state` refuses every
  report while that marker stands, so a revived run could not report at all (2026-11-04: the executor moved it by hand).
  The earlier report stays on record in the receipt and the ledger.
- The two files this branch adds under `core/` are classified in the export manifest and listed in the gate's dependency
  map; the contract page's moved `core/invokers/done.go` citations and the export's personal names are corrected, so
  subjects 606, 815 and 1014 are green again.
- `setup/gate-select`'s touched budget registers its two mutation anchors (510-T01, 510-T02) and each has its mutant
  arm: the cheap floor removed, and the cap spending itself slowest-first.
- `hw done` and `hw reap --apply` copy a pi run's newest session jsonl to
  `archive/<lane>/<task>/.artifacts/transcript.jsonl` before removing anything, so the transcript outlives the
  worktree (2026-11-04: no session to read after a close).
- The touched budget no longer cuts the cheapest subjects: `gate-select … touched` keeps every subject at or under
  `touched_cheap_seconds` (default 15 s) and spends the cap by taking the SLOWEST candidate first, so what is cut is
  always the most expensive thing left (2026-11-04: 3-13 s subjects were skipped while slower ones ran).
- An executor can run `hw <lane> <task> --dry-run`: a dispatch rehearsal creates nothing, so both the executor gate and
  the brain guard let it through, while every other refusal stays (2026-11-04: it was refused and the executor got past
  with `env -u HW_TASK`, five calls). The flag bypasses the gate only on the DISPATCH arm: a named brainer verb keeps
  its refusal even with `--dry-run`, because `sweep --apply` and `preview release` ignore the flag and change state.
- `setup/commit-tree` refuses, with `HW_TASK` set, a repository that is not `HW_WORKDIR`: an executor commits in its
  own worktree, never in the brainer's checkout (2026-11-04: a task commit landed on `main`). The brainer, with no
  `HW_TASK`, is unaffected. `hw` also warns at dispatch when a setup brief names the brain root as a place to edit.
- `setup/commit-tree` is near-linear in the number of named paths: the macOS case-collision check lowercases each
  prefix once instead of forking `tr` per pair, and the index is filled with one `hash-object --stdin-paths` and one
  `update-index --index-info`. A commit naming 635 paths took 31 minutes and never finished; it now takes 3 s.
- `setup/heavy` runs two slots by default (`HW_HEAVY_SLOTS=1` asks for one), so a waiter is no longer held
  behind a head that cannot use a free slot: a waiter may take a free slot the head's own
  `HW_HEAVY_SLOTS` excludes, and the head keeps priority for the slots it may use.
- `setup/heavy --status` lists every slot lock that exists, not only the caller's `HW_HEAVY_SLOTS`.
- `setup/heavy` no longer floods its output with `Broken pipe` lines: the queue is read once, never piped
  into `head`.
- `setup/export/check` also judges a new file under `setup/export/overlay/` before it is tracked, so a changelog
  fragment naming a term the export gate refuses is refused by the fast gate and not first found in review.
- The sleep-poll guard refuses a `while`/`until` loop that waits on `pgrep` (a process count that matches its own shell
  and other lanes' processes), in the background and under a `timeout` too; its refusals recommend only shapes it allows,
  held by a test.
- `hw status` names every guard installed under `~/.claude/hooks` whose bytes differ from its copy in `setup/guards/`,
  with the installer that fixes it, so a Claude executor is no longer left running an old guard unnoticed.
- A pi executor's `bash` call that sets no timeout is bounded at 600 s (`HW_PI_BASH_DEFAULT_TIMEOUT_S` changes it, `0`
  turns it off); a call ended by that bound says so and points at `bash_background`. pi's own `bash` has no default
  timeout, and two foreground probes hung 83 minutes with a ruling unable to land.
- `hw ruling` delivers to a pi executor that is working right away, through pi's native steering (`herdr agent prompt`;
  pi delivers it after the tool call in flight), records it as delivered (`via=pi-steer`) and leaves nothing queued for the
  turn end. A failed send leaves the ruling queued. Claude and OpenCode keep the turn-end queue.
- `setup/test-hw --keep-going` labels a red STALE-AT-BASE only when it also fails at the merge base (the check was
  inverted), finds that base in the live checkout (the runner's snapshot has no `.git`, so every red was called REAL),
  and removes the temporary base worktree it adds to the repo.
- The pre-commit hook no longer dies with exit 141 and no message on a merge that stages a file over 16 KB: it read the
  first line of each staged file with `printf | head -1` under `pipefail`, and `head` quitting early gave `printf` a
  SIGPIPE. A merge of main into a task branch could not be committed with `git commit`.
- The dispatch warning that two live tasks edit the same file also finds them when the work root is reached through a
  symlink (`/tmp` on macOS): it compared git's real worktree paths with the unresolved root and skipped every task.
- `setup/heavy` no longer reports its own `--when-idle` pause as a FROZEN tree when the pause begins while the watchdog is
  sampling the process table (the marker is now read after the sample, not before): on a loaded machine that raised a
  false FROZEN alert at once with a zero-minute threshold.
- A batch of `go test` partitions that finds the batch lock held no longer dies at once with exit 75: it waits for the
  holder, naming its pid and the bound (`HW_GO_TEST_LOCK_WAIT`, default 3600 s; `0` keeps the old refusal at once), and
  runs when the holder releases it. Measured 2026-11-04: 5 of 16 fast-gate launches ran every subject and then lost the
  whole run to this lock, while `setup/heavy` had already given the gate a slot.
- The Go tests a change touches are spelled the way they run, in `docs/BRIEF-TEMPLATE.md` and in
  `setup/go-test-core.sh --help`: `git diff --name-only main > /tmp/changed` then
  `bash setup/go-test-core.sh --affected /tmp/changed`. The briefs' `--affected <file>` named no file, and a shell read
  `<file>` as a redirect; `hw` now warns when a brief hands `--affected` a placeholder.
- A subject's mutant verdict can no longer false-red on a broken pipe. `printf … | rg -q` under `pipefail` reports the
  writer's EPIPE as the pipeline's status, so a killed mutant read as VACUOUS — measured 2026-11-04: 1150-G11 printed
  “VACUOUS — no test failed” beside `printf: write error: Broken pipe` and passed when run alone. The whole suite matches
  from a here-string now (`has_text`/`has_fixed`, `setup/tests/_common.sh`) — 74 call sites in 35 subjects, every
  `printf … | rg -q|rg -qx|rg -qi|rg -qw|rg -qF|grep -qF` of a captured output (`rg -qx` as `^…$`, `rg -qi` as `(?i)…`, a
  fixed string as `has_fixed`); the only one left is 1150's own reproduction line, and it says so. 47 was the fifth, and
  the gate lost a run to it on the same day.
- `setup/commit-tree` is linear in the paths it is handed. Its case-collision check compared every pair of every
  named arg's directory prefixes, lowercasing both sides with a `tr` fork per comparison: a 344-path commit forked about
  two million of them and ran 32 min without finishing (measured in a wait-free lane). One lowercase → first-original
  pass finds the same collisions and a 344-path commit now commits in 15.9 s; that pass keeps a TAB in a directory name
  and compares strings rather than awk's numbers, so `Ne<TAB>w`/`ne<TAB>w` and `1e5`/`1E5` are still refused
  (`tests/1233` G13b).
- A nested probe can no longer overwrite its parent pane's report. `done-invoker` and `ask-invoker` read the
  `hw_run` herdr records on the pane before publishing anything and refuse (exit 1, no token written) when it is not
  `$HW_RUN`: measured 2026-11-04, a pi probe inherited `HERDR_PANE_ID` and rewrote the live executor's
  `hw_task`/`done_state`/summary, and `hw status` read `done-NOT-delivered` for a pane that was still working. The
  probe recipe in `setup/CLAUDE.md` now says how to start one without the parent's pane environment. Old (check
  removed): rc 0 and both `pane.report_metadata` writes landed; new: rc 1, tokens intact (`pane_run_foreign`
  scenarios in `core/invokers/diff_{done,ask}_test.go`).
- `setup/go-test-core.sh --affected <file> --run` runs exactly the partitions it prints, as the batch they must be
  run as (the batch lock and the plan), instead of leaving the executor to run them one by one by hand — where the
  lock and the parallelism are skipped and a stale golden surfaced only in Judgment Day (measured 2026-11-04). The
  names are still printed, so the machine-readable use (`| paste -sd, -`) keeps working; `--help` carries the
  spelling. `tests/1100` G10 drives the fixture's `a` and `rest` through it.
- `setup/commit-tree`'s case-collision check reads the tree NUL-separated and compares in one python pass. A name
  with a TAB, a newline or a non-ASCII byte is C-quoted by `git ls-tree --name-only`, so `docs/new.txt` beside an
  existing `Docs/é.txt` was committed — the quoted line matched neither the file nor its directory (measured
  2026-11-04). `tests/1233` G17 pins the non-ASCII directory and the TAB-in-file cases; a 344-path commit still
  takes 16 s, not 32 minutes.
- The sandbox parity world is serialized by a lock (`/tmp/hw-sb-world.lock`) instead of colliding. Its fixed path
  cannot move: the state-directory hash derived from it is in the recorded transcripts under `core/testdata/sandbox/`.
  Two concurrent runs made subjects 1040/1041 red in the gate and green alone (~85 min of gates, 2026-11-04). Two
  `1040` runs started at once now pass (154 s, one waiting for the other); at HEAD without the lock the same pair is
  red on both, on different scenarios.
- `done-invoker` warns (never refuses) when a declared Judgment Day's judges are proved but no single call launched
  them together: the transcript proof now keeps each call's group, so two serial judge calls are named. Measured
  2026-11-04 (no-notifications): the two judges ran one after the other twice, ~13 min lost each time.
  `core/invokers/pi_transcript_test.go` holds both fixtures — `pi_judges.jsonl` (serial) warns, one
  `workflow:"parallel"` call (and one Claude assistant message with both Task blocks) does not.
- The executor guard (`setup/guards/deny-executor-sleep-poll.py`, asked by Claude's PreToolUse/Bash hook and by the pi
  adapter) refuses a raw FOREGROUND `go test` whose target is `core/` — `go test ./core/...`, `cd core && go test …`, or
  a bare `go test` from core — and names `setup/go-test-core.sh` (`<partition>`, or `--affected /tmp/changed --run`)
  and the background route. Measured 2026-11-04: 8- and 10-minute `go test` runs held the turn and skipped the batch
  lock. The runner itself, a background run and a non-core target pass. `tests/1133` section j holds it, and the live
  probe (`setup/pi/test-live-gotest-guard.mjs`) shows a real pi refused where the old adapter ran the command.
- A new subject, `tests/1245`, lints every `# gate-when:` header: the regex must compile, and no alternative may
  name a directory a changed path can never be (a trailing `/`, or a fully anchored bare directory — the shape Judge A
  found on 2026-11-05, where a subject silently never ran for the files it claimed). It also runs over this tree's 37
  headers and requires zero flags.
- 1130Ai: the cut's cap is 40 s, not 20 s, so the test no longer goes red under load (measured 3 of 5 red at 20 s with eight concurrent spinners; 5 of 5 green at 40 s).
- The gate's own reds from this task are fixed: the sleep-poll guard no longer spells the lane word `cur` as a local (173), `core/invokers/panerun.go` and `setup/pi/test-live-gotest-guard.mjs` are classified in the export manifest (606), and the `done.go`/`ask.go` citations in `setup/contracts/hw.md` follow the moved lines (815).
- The serial-Judgment-Day warning groups judge calls by the assistant message, not the transcript line: Claude Code writes each tool_use of one parallel message as its own line sharing `message.id`, so a correctly parallel pair was warned as serial (Judgment Day, 2026-11-05). `pi_transcript_test.go` holds the real shape (same id: no warning; two ids: warning).

### Security
- The export's term list refuses the names of the installer and of the memory guard this
  release stopped pointing at, so a cut that leaks either name again fails the fast gate.

## [0.7.0] — 2026-11-01

### Added
- `setup/mutation/l26-inventory.md`: the 90 retired mutation claims of 0.6.0's deleted bash bodies, classified row by row — 20 now
  mutation-held (12 in 0.7.0, 8 more here), 36 guard branches still owed (each naming the fixture it needs), 22 held by a golden a
  mutant would move with it, 16 bash-only or n/a.
- Go mutants `go-806-M01..M10` (brain relaunch, panic exits and the resume's EXIT trap), `go-67-M06` (chaining default) and
  `go-185-M01` (the speckit phase note must not leak into `--sdd none`), registered in `setup/mutation/mutation-anchors.tsv` and
  killed in process by their corpora.
- Six mutants of the brief's remote-marker guard, `844-A170..A175` (`core/t5_brief.go`), killed by the new contract cases
  `br-au-none` (a body naming `prod` with no `authorizes:`), `br-au-present` (the same body with one), `br-au-product` (a word that
  only contains `prod`) and `br-au-fm-marker` (a marker only in the frontmatter): the warning, its refusal form, its absence when
  the brief authorizes, the manifest's `— but the brief names prod`, the word boundary, and the frontmatter exclusion.
- Two mutants of `hw status`'s reopened run, `826-G35` (the table row) and `826-G36` (the row after its pane is gone), killed by the
  `status-hygiene` case whose golden already carried both `t-reopened` fixtures; `mutants-c825.jsonl` regenerated.
- One mutant of the pi brain-guard manifest line, `844-M51` (`core/t5_manifest.go`), killed by `pi-kind-build`.
- `setup/commit-tree [--onto <ref>] -m <msg>|-F <file> <path>...` commits exactly the paths you name: the tree
  and the parent come from the same ref, the mode is computed (100755 when executable), a path deleted on disk
  is removed, a diff touching a path you did not name is refused with exit 1 and nothing written, and the ref
  moves only if it still holds the commit the tree was read from. It never runs a hook.
- `setup/tests/1233-commit-tree-solo-lo-que-nombra.sh` reproduces the hand-typed recipe deleting a file that
  landed between `read-tree` and `commit-tree`, and holds the helper's behaviour against it.
- `hw status` lists a setup run that reported done until its retro is in engram
  (`topic_key: setup/retro/<task>`, exactly that key; one engram check for the whole
  list, across project labels) — a reminder, never a block. `hw retro-done <task>`
  clears it by hand.
- Executors get their own `TMPDIR` under `$HW_ARTIFACTS/tmp`, created at dispatch for
  every vendor, so fixed `/tmp/<name>` proofs cannot collide across parallel runs. The
  shared Go build cache and the shared lock directory stay shared, and `done-invoker`
  does not count `tmp/` as artifacts.
- `core/main_test.go` refuses a `go test` over core/ that selects the long in-process contracts (TestC848, TestC840,
  TestC870) outside `setup/go-test-core.sh` without their shard cut, and names the script and `--affected <file>`.
- `hw`'s dispatch preflight refuses a brief whose `## Verification` runs `go test` selecting an in-process test.
- A lane's executor rules live in `brain/<lane>/.claude/CLAUDE.md` and `hw` reaches every vendor it can: a symlinked
  `.claude/CLAUDE.md` in every worktree or work directory of the lane (Claude Code), and an
  `--append-system-prompt <file>` on the pi launch line and on `hw revive`. The dispatch manifest and the receipt print
  one `lane_rules` line naming that route, or `NOT APPLIED — <vendor> …` for opencode and codex.
- The lane's `.claude/agents`, `.claude/skills` and `.claude/CLAUDE.md` are linked in a lane with no product repo; their
  paths are named once in the checkout's `.git/info/exclude`, with no lane-specific exclusion code.

### Changed
- The eight small tools run Go with no switch: the Stop hook, `hw secret`, `hw-sandbox`, `browser-close`,
  `brain-archive`, `secret-unlock`, `opencode-auto` and `codex-channel-session-hook.sh` are now shims that exec their
  `hw-core` verb, like `channel-send` since 0.6.0. `HW_IMPL_<TOOL>=bash` or a `<tool>=bash` line is read only to say
  once that bash was removed, and Go runs; it never stops the command. The way back for one of them is
  `foreman-sh upgrade --to 0.6.3`.
- `hw secret put` is in Go: the value still comes from a pipe on stdin, travels to `bw` on its own stdin
  base64-encoded, and never in argv.
- A `mem_save` of `decision`, `architecture`, `discovery`, `bugfix`, `pattern` or `config`
  is refused by `bin/engram-label-proxy` when it carries no `topic_key`, and the refusal says
  how to add one (`mem_suggest_topic_key` proposes it); `session_summary`, `passive`, `manual`
  and every other tool pass untouched.
- `hw status`'s memory audit measures the flow, not the legacy: observations without a
  `topic_key` count only over those six types and the last 30 days (`HW_ENGRAM_NOKEY_DAYS`),
  and the line names the window it measured.
- KNOWN-LIMITATIONS L26 now carries the measured counts and points at the inventory instead of "about 90".
- `TestBrain806EachPaneKeepsItsOwnAccountNeverTheCallers`: the default-account lane's pane now runs under a NON-default
  `CLAUDE_CONFIG_DIR` (a third account directory), so the pane-reading branch `core/brain_launch.go` is the one that decides and
  `go-806-M03` is killed again on a base that carries the lane-account relaunch (`27488505`). The old world let the lane branch decide
  and the default account stay empty, which the mutant survived.
- pi's `build` and `design`/`audit` dispatch kinds default to
  `opencode-go/deepseek-v4.1-flash`, keeping the roster's thinking default, and
  fall back to `opencode-go/deepseek-v4-pro` on a model error; a brief that
  declares no kind is a build and does the same. `mechanical`, which ran the
  build model, now runs `opencode-go/deepseek-v4.1-flash` too (the 2026-10-11
  roster's row for it) and keeps its `glm-5.3-flash` fallback; `review` and
  `explore` keep the models and fallbacks they had.
- `hw`'s dispatch preflight refuses a `kind: build` brief with `review: none` unless it carries a
  `review-skip: <piece> — <why>` line. `docs/BRIEF-TEMPLATE.md` defaults `review:` to `[judgment-day]`, and its
  Verification names `c843` / `c848-1..8` for t5 goldens and mutants instead of `--affected <file>`.
- `foreman-guide` says when goldens are regenerated: at the end, after Judgment Day, from a frozen `hw-core`.
- `_skills/retro/SKILL.md` finds pi runs under `~/.pi/agent/sessions/`, not only
  `~/.claude*/projects/`.
- `setup/CLAUDE.md` names `setup/go-test-core.sh` (`<partition>` or `--affected`) as the
  only way to run Go tests; `docs/BRIEF-TEMPLATE.md` points to it.
- The invoker env-file whitelist adopts `HW_LOCK_DIR`.
- A pi executor registers the account's user-level agents (`$CLAUDE_CONFIG_DIR/agents`, default
  `~/.claude/agents`) with pi-subagents next to the lane's, so `subagent` with agent `jd-judge-a`,
  `jd-judge-b` or `jd-fix-agent` works as it does for a Claude executor. The lane's agent of the same
  name shadows the account's. The `jd-` agents are no longer filtered out of that registration.
- A pi specialist that lists `WebFetch` gets pi-web-access's `fetch_content` (the child loads that
  package), where it used to lose it. `WebSearch` stays dropped: not measured working.
- A pi executor starts with the account's `CLAUDE.md` as a context file of its run (pi's own slot for
  user instructions; nothing is written under `~/.pi`), and the receipt names the file (`pi_global_rules`).
- `done-invoker`'s pi proof counts a `subagent` call only when it ran something: no `action` (get, list,
  status, update… are management), `async:false` (pi-subagents runs async by default, and an async call's
  result only says it was launched), and agent + task for a single call, each element of `tasks`, and each
  step (and `parallel` step) of `chain`; `workflow:"review"` proves the `reviewer` agent. `workflow:true` or
  a script path proves nothing foreman can read: `review-skip` is the exit. A `chain` step without a task is
  not counted either (a stated limit).
- The pi session is accepted only when its header `cwd` is the run's workdir, and a session file that cannot
  be opened is reported as unverified instead of as a smaller proof. The refusal for a pi session names pi's
  mechanism (the `SKILL.md` read, `subagent` with agent, task and `async:false`).
- The dry run's `pi specialists` line reports the agents registered from the account's directory as well as
  the lane's, each with its directory, and appears when only the account's directory has agents.
- Known limit (measured, pi 1.4.0 / pi-subagents 0.77.0): a pi child still has no `Task` and no `mcp__*` tools. MCP for children needs background children, which
  need `@earendil-works/chord` in the host pi.
- The plugin-review refusal describes the check in vendor-neutral terms, and each vendor's exact rule is
  documented next to its reader.
- The text hw puts before the brief in every executor prompt is shorter and
  per-executor: each executor reads only the blocks that apply to it (its
  vendor, its lane, what the brief grants, how the task closes). Measured on a
  pi setup build: 9,428 -> 4,996 bytes of preamble; on a claude build with
  QA: 9,964 -> 5,693 bytes.
- A re-tasked executor (`hw next`) now gets the same text a fresh launch gets:
  a pi executor hears the pi specialists note, and a brief with `secrets:`
  gets the grants block. It also saves its findings under its own topic key
  (`<lane>/<task>-t2/findings`), so a second task no longer overwrites the
  first task's findings.
- `done-invoker` and `ask-invoker` count characters, not bytes, against their
  900 and 600 limits, so accented text is no longer refused early. The prompt
  now states the limit.
- `done-invoker --blocked` followed by a plain report now tells the executor to
  wait for `hw ruling` instead of suggesting `--retask`.
- `hw review-delta` says what to do on every refusal instead of only exiting.
- The `checks.md` reminder in `done-invoker` names what to list: one row per
  requirement of the brief's Verification section and each numbered goal.
- A setup executor's prompt again says to run the fast gate
  (`HW_TEST_GATE=fast bash setup/test-hw`) before closing unless the brief's
  Limits forbid it, and that a red it prints is the executor's to fix.
- A pi executor is told its Judgment Day judges are the registered `jd-judge-a`
  and `jd-judge-b`, and that every subagent call to a judge or plugin review
  agent carries `agent`, `task` and `async:false`, or the close does not count
  it as proof.
- `--sdd` is optional and `none` is the default: a dispatch without it runs outside any
  framework, even where Spec Kit's `speckit-*` skills are on disk (it used to refuse there
  and ask for a mode). `--sdd speckit` stays, opt-in, and is still refused where its skills
  are not on disk or the vendor is not Claude Code.
- An OpenCode or Codex dispatch without `--sdd` on a repository that has Spec Kit installed
  is no longer refused as if it had asked for Spec Kit, and an OpenCode Sol or Astra
  dispatch without `--sdd` gets its orchestrator agent, as `--sdd none` always did.
- `setup/opencode-hw-*.js` starts `hw` and `herdr-rpc` through the same `execFileP` on every platform: the Git
  Bash shell lookup and its 10x timeout are gone. macOS and Linux behaviour is unchanged.

### Removed
- The bash bodies of the eight small tools, `bin/wrapper-go.sh`, and the per-tool bash switch they implemented.
  Their subjects now hold the Go against the transcripts the bash recorded (`core/testdata/wrappers/`,
  `core/testdata/sandbox/`, `setup/tests/hw-secret-parity/golden/`), and the bash-only mutation anchors left
  `setup/mutation/mutation-anchors.tsv` for their Go holders.
- The duplicate `HAND=` ports of `setup/suite-data/go-test-partitions.txt` no gate ran: `TestC847`, `TestC847Mutants`,
  `TestInProcC862_866`, `TestInProcC862_866Mutants` and `TestC843Mutants`, with their 1,400 lines of test files.
  `TestC844Contract` stays: it is the entry point the live `TestC844Mutants` spawns in the mutated binary.
- The Windows code, ruled out 2026-10-16: the `core/*_windows.go` files, `core/invokers/*_windows.go`,
  `bin/msys-compat.sh` and its source lines, `setup/mutation/mutation-exempt-native-windows.tsv` and
  `.github/workflows/windows.yml`. Subjects 208 and 609 stay: they force the Windows path model on POSIX and
  still cover branches the tool keeps.
- The "this task runs outside the framework flow" paragraph is no longer prepended to a
  `--sdd none` executor's prompt; the unattended-pane paragraph stays.
- More of the Windows code the 0.7.0 deletion left behind: `bin/sitecustomize.py` (the msys path layer)
  with its export, deps and test references, the `MINGW*|MSYS*|CYGWIN*` branch and the `cygpath` fallback in
  `install.sh` (a native Windows shell now gets the same "not supported" answer as any unsupported platform),
  the `.exe` lookup stanza of the eleven `bin/` entry points, the Windows-only CI helpers (`setup/ci/`), the
  native-Windows mutation exemption with its deleted list, and the dead `runtime.GOOS == "windows"` branches in
  `core/` and the `msys-compat` comments that outlived the file they named.
- The Windows-only runtime: `bin/herdr-rpc`'s named-pipe transport and the `os.name == "nt"` selection,
  the pipe half of `setup/tests/_herdr_endpoint.py`, the Windows branch of `bin/invoker-common.sh`'s
  `usable()`, the Git Bash special cases in `setup/guards/deny_repo_writes.py`, `setup/test-hw`'s
  `taskkill` witness cleanup, the Job Object/`taskkill` cap in `setup/guards/lane_housekeeping.py` and
  subject 640's no-`killpg` arm that tested it, the `msys`/`cygwin` branches of subjects 153, 176, 186,
  199, 217, 251 and 1123, and the comments that cited them in `_common.sh`, `install.sh`,
  `bin/engram-serve.sh` and the fragments. `setup/tests/contract-hw/native.sh` (Windows-only) and its
  `go-test-deps.txt` line are gone.
- The read-only guard refuses at import on every platform but macOS and Linux (a Cygwin/MSYS Python
  answers `os.name == "posix"` and read a `C:\…` write as a relative, allowed path), and its JavaScript
  half no longer resolves `/usr/...` through `HW_MSYS_ROOT`.
- What deliberately stays: the native-Windows path model — `core/worktrees.go`'s
  `HW_CORE_PATH_RULES=windows|posix` and the guard's spelling folding that subject 208 forces with
  `DENY_REPO_WRITES_AS_NATIVE_WINDOWS=1`. The fast-gate ceiling's own Windows branch also stays, and
  subject 609 forces it with a simulated `win32`; it is process control, not a path model.

### Fixed
- `hw secret put` fails closed: when it cannot read the existing item from the vault it stops
  with an error instead of storing the new value over it.
- `brain relaunch` carries the lane's account: a brainer whose lane declares `account: personal`
  is resumed with the lane's `CLAUDE_CONFIG_DIR` and finds its conversation, even when its pane
  shell lacks that variable (before, `brain relaunch --all` left such brainers as bare shells
  printing «No conversation found with session ID»). The transcript lookup tries the lane's
  account first.
- The incremental verdict reads a `# MUTATION-ANCHOR:` marker as a declaration only inside a real shell (or Python) comment: inside a heredoc body, inside a string that spans lines, or on a `\` continuation it is text, so the plan now pays a full run instead of trusting a change that moved the answer.
- A pre-commit `all` gate, and a `mutants-*`-only commit, now run every slow subject whose `# gate-when:` matches that path or whose `# gate-reference:` names it (a `setup/tests/_common.sh` change brings eleven, about four minutes; any `core/*.go` change brings 1014 and 540): `setup/gate-select` makes its gate-when pass before answering `all`, and `setup/test-hw` reads the `reference` line beside it (subject 540, the mutation-anchor registry).
- The mutation-anchor subject's orphan scan covers non-subject files under `setup/tests/` (`_common.sh`, the `contract-hw` helpers): an unregistered marker there is refused instead of accepted, by the full run: 540's `# gate-when:` names no `setup/tests/` helper, so a commit touching only those does not run it at pre-commit.
- A pi executor can run a pstack review agent again. pstack's `agent` tool starts its children with extension
  discovery ON, so a child found the ambient `rpiv-ask-user-question` package and its `ask_user_question` collided
  with the one the vendored pstack extension registers (`setup/vendor/plugins/pstack/pi/ask.ts`): the child died at
  startup and `pstack:comment-sicko` never ran. A pi dispatch whose brief declares `plugins:` now runs on a private
  agent directory under `$HW_ARTIFACTS/pi-agent` — the real one's files symlinked, `settings.json` copied without
  `packages` or `extensions` — so a plugin's children discover nothing ambient. `~/.pi` and a plain pi session are
  untouched, and a session with no plugin keeps the ambient directory. `core/t6_pi_shadow.go`; the dry run's
  `pi agent dir` line says which one a launch gets.
- That private directory is this run's own: a dispatch from inside another hw run no longer puts it in the parent's
  `.artifacts` (where the parent's `hw done` deleted it under the child). It carries no lock directories, and a real
  `settings.json` that is not valid JSON still gets the private one with no packages instead of the ambient directory.
- A dispatch made from inside such an executor no longer builds its private directory out of the parent's: the real
  agent directory travels beside the private one (`HW_PI_REAL_AGENT_DIR`) and `piAgentDir` prefers it, and a child
  without plugins is handed the real directory instead of inheriting the parent's (which the parent's `hw done` deletes).
  Preparing a reused private directory also drops links to names it now skips (`auth.json.lock`), which pi would
  otherwise lock through.
- `HW_PI_REAL_AGENT_DIR` is trusted only when the inherited `PI_CODING_AGENT_DIR` is a run's private directory and the
  value is a readable directory; an explicit `PI_CODING_AGENT_DIR` always wins over a stale variable. If the private
  directory cannot be made, the real directory is exported (never an unchecked value) and the warning names the
  directory pi gets. A non-pi child of a shadowed parent gets the real directory and no `HW_PI_REAL_AGENT_DIR`; a
  revive, a re-task and `hw --sandbox` resolve pi's directory the same way.
- Known limitation: the private directory links `auth.json`, but pi locks it at the link's own path (`auth-storage.js:50`, `:91-92`,
  `realpath: false`) and offers no way to point auth elsewhere (`config.js` `getAuthPath`), so the lock does not exclude
  your own pi sessions' token refresh: two simultaneous OAuth refreshes can invalidate the rotated refresh token and log
  one session out (`invalid_grant`), not only "the later write wins". The file stays one (pi writes it in place, `auth-storage.js:71`, `:147`).
  `KNOWN-LIMITATIONS.md`, L3b.
- `setup/go-test-core.sh --affected` refuses a source file (`*.go`, `*.sh`, or lines with spaces/braces/parens/
  quotes) with exit 2 naming the mistake; a real changed-paths list that reaches nothing (docs only) is still an
  empty answer, rc 0. `hw`'s brief preflight refuses the same shape in `## Verification`.
- A brief that names `brain/setup/CLAUDE.md` gets a warning that inside a setup worktree the lane file is
  `setup/CLAUDE.md`; `docs/BRIEF-TEMPLATE.md` now points at the worktree-relative path and at `setup/commit-tree`.
- `setup/tests/1101-cada-caso-de-golden-t5-lo-corre-el-gate.sh` holds that every `golden-t5` case is exercised by a
  gate partition (`c843`), so the contract's goldens cannot sit outside the gate.
- The contract worlds no longer depend on the ambient `TMPDIR`: they are made under a fixed root (the suite's `~/.cache/hw-test-<uid>`), so a long `TMPDIR` (every executor's) no longer moves the byte counts the goldens record (`c843` was 58 red).
- `regen --review` streams the diff instead of rewriting paths in a captured variable (bash 3.2 was super-linear: a 9 MB diff did not finish in 60 s, now 0.7 s), and prints `case i/N` on stderr.
- Mutant `844-R142b` guards the direction R142 lost: a global speckit install IS detected (`speckit (global)`), with the new t5 case `rt-reuse-nosdd-home`.
- The read-only guard's refusal on cygwin/msys/win32 no longer yields to `DENY_REPO_WRITES_AS_NATIVE_WINDOWS=1`
  (Python and JavaScript halves): on a supported host the variable changed nothing, and on an unsupported one it
  turned the refusal off. It only forces the native-Windows folding on macOS/Linux now (subject 208). The guard's
  test asserts the import still refuses under `sys.platform=cygwin` with the variable set.
- `setup/commit-tree`'s Python syntax check parses with `python3 -I … ast.parse` instead of
  `python3 -m py_compile`, which imported `py_compile`/`traceback` from the repo root or `PYTHONPATH` and ran them.
  It selects files like `setup/hooks/pre-commit` (`#!…python`, `#!/bin/sh`, `#!/usr/bin/env sh` too) and skips
  symlinks (subject 1233, G16).
- The in-process harness's TZ fix has a wiring guard: `TestRunGuardedHandsTheCaseItsTZ` goes through `runGuarded`
  with `time.Local` pre-set to a non-UTC zone and asserts a `TZ=UTC` case sees UTC (it fails with the
  `defer inprocTZ(getenv)()` deleted). The dead `getenv == nil` branch and the long comment are gone.
- `setup/tests/contract-hw/regen*.sh` run under the suite's `TMPDIR` (the goldens record byte counts that include
  absolute paths), `world.sh` defaults `HW_GOCACHE_DEFAULT` so a regeneration no longer dies unset, and a case (or
  set, for `regen.sh`) name nobody has exits 2 naming it instead of returning 0 having regenerated nothing
  (subject 1000, G05 and G06).
- `setup/suite-data/test-budgets.json` carries subject 1101's budget (4.39 s, measured through `setup/heavy`), so
  pre-commit stops refusing every commit for the missing entry.
- `setup/tests/contract-hw/golden-t4` is regenerated from the tree's `hw-core` for the 52 cases that had gone stale:
  the `--sdd` help and usage text (`done-usage-bare`, `preview-help-long`) and the world listing of 50 cases whose
  `tree` diffs moved by two lines. `setup/go-test-core.sh t4-1` is green again.
- The in-process contract harness gives each case its `TZ`, so a
  `ruling --dry-run` prints the world's zone and not whichever zone the
  process happened to initialise `time.Local` with first (corpus 840's three
  `rl-blocked-* --dry-run` cases differed from the golden in a whole-package
  run only).
- Corpus 870's outbox world stamps the two `alpha` worktree envelopes like
  every other run, so the listing's order no longer follows the wall-clock
  second the template was built in (`ob-all`, `ob-list`, `ob-alpha`,
  `ob-alias` and `ob-to-value` could differ from the golden in `out`).
- A pi executor's plugin review is proved from its own session (`session_vendor=pi`). A skill is a read of its
  `SKILL.md` under `<plugins>/<p>/skills/<n>/SKILL.md` (proving `p:n` and `n`) or `.claude/skills/<n>/SKILL.md`
  (proving `n`), a partial read included; an agent piece is a `subagent`/`Agent` call of that exact name. A call
  counts only once its own `toolResult` arrived without an error, so an unknown agent proves nothing. A skill named
  only in prose is not a run, and only what ran at or after the receipt line counts. The session is the file's path
  the receipt records, read only as a literal `.jsonl` regular file under pi's sessions root
  (`$PI_CODING_AGENT_DIR/sessions` when set, else `~/.pi/agent/sessions/`); other plugin layouts are not recognised
  and need `review-skip`.
- A pi executor's plugin review is no longer credited by a call that failed: a skill read or an agent launch
  counts only once pi's own result for that call arrived without an error. A session whose unknown-agent call
  failed used to prove that agent had run.
- A pi skill is proved only by the two `SKILL.md` layouts foreman uses,
  `plugins/<plugin>/skills/<name>/SKILL.md` and `.claude/skills/<name>/SKILL.md`; any other `SKILL.md` proves
  nothing. A partial read still counts.
- The pi session foreman reads is the file path the receipt records, under the executor's own pi agent directory
  (`$PI_CODING_AGENT_DIR/sessions` when set, else `~/.pi/agent/sessions`), including every run of its subagents.
- An unreadable pi session is reported as unverified instead of reading as a session that ran nothing.
- `done-invoker` and `ask-invoker` run from a brand-new worktree: they use the
  main checkout's built invokers instead of failing with "the Go invokers are
  not built".
- `done-invoker --help` and `ask-invoker --help` print their usage and exit 0
  instead of refusing "unknown option: --help".
- `hw next --brief` names the re-task by its own brief (`<lane>/<brief>-t2`) in
  the prompt header and the findings topic key, not by the first task.
- `hw next` reads a brief's `secrets:` with the same parser the launch uses; an
  item that starts with `-` is warned about and left out instead of silently
  kept.
- A lane with its own repo no longer has its `.claude` replaced: a repo's own worktree script links
  `.claude/{CLAUDE.md,agents,skills}` from its checkout and `hw` used to relink them to the brain's, so the executor
  lost the repo's specialists and skills. `hw` now removes a symlink only
  when it points under `brain/<lane>/.claude` (one it made); any other entry is kept and reported. Such a lane gets only
  `.claude/CLAUDE.md`, and only where the worktree has none; agents and skills stay linked only where they were before
  (lanes with no product repo).
- `info/exclude` names an entry only when this run made (or already owns) its link and git tracks nothing at that path,
  so new files in a tracked `.claude/skills` still show in `git status`. The patterns come from the one list of linked
  entries.
- The receipt's `lane_rules` says `KEPT (repo has its own)` when the worktree kept its `.claude/CLAUDE.md`, instead of
  `linked`.
- setup links under `setup/.claude` of its worktree (the worktree is the brain's), not the root's.
- An executor's per-run `TMPDIR` is now `<cache>/hw-run-tmp/<run>` (`$XDG_CACHE_HOME`, else
  `~/.cache`), outside every git repo: under `$HW_ARTIFACTS/tmp` a "plain directory" built
  there found the worktree's repo, which made five Go tests red inside an executor and green
  in a clean env. `hw done` and `hw reap --apply` remove the directory with the worktree, and `hw reap --apply` with a loose (plain) work dir; the path removed is the one the run recorded in `.hw/<run>/env` (when it is absolute, named for the run and under `hw-run-tmp`), so a closer with another `HOME`/`XDG_CACHE_HOME` removes the right one. The
  shared Go cache stays shared under it (`gocache_default`).
- `newCSWorld` scrubs `HW_LOCK_DIR`; `TestDiffDone` waits for its detached closer by event
  (after 60 s without it the snapshot is compared to the golden as it is, and the missing close shows as a golden diff); the 844-A88/A89/R141 mutants are anchored again; `regen
  --review` treats a closed pipe as "differs"; an empty `HOME` no longer creates `core/.cache`.
- A revive whose recorded `TMPDIR` vanished recreates it (0700) before arming the sandbox; the `/tmp/hw-run-tmp` fallback root is made 0700.
- Review fixes (rest-limpio-fix2-070): revive creates only a TMPDIR `recordedRunTmpdir` accepts (a recorded `TMPDIR='scratch'` is no longer created under hw's cwd; a failed create is warned); every work-dir removal goes through `removeWithRunTmps`, which makes the scratch writable first (Go's module cache is read-only) and warns when it cannot remove it; `/tmp/hw-run-tmp` is one const and a failed chmod of it is warned.
- Four reds on `main` before 0.7.0: mutants 844-M23 and 844-R142 and 1020-G01 were stale after `--sdd` became optional
  (fcff4221, the "say which" refusal is gone) and `kind: build` + `review: none` became a refusal (bcab9b97); each is
  re-anchored on the code that now carries its claim. `setup/commit-tree` is classified (shipped) in the export manifest.
- The names-only exemption rule in `setup/tests/46-mutation-arms-are-not-gated.sh` is asserted again off macOS:
  a row with an empty reason, or `*` where an arm id belongs, exempts nothing. Both shapes were lost with the
  removed native-Windows exemption list, though the shared `exempt_arms()` kept the rule.

## [0.6.3] — 2026-10-30

### Added
- A claude executor can no longer write into a product repo it is not working in, whatever its lane's shape (a lane with
  no repo of its own included). The brain-guard plugin `hw` already passes to every claude executor now also runs
  `setup/guards/deny_executor_repo_writes.py`: every `product_repos` root of `guards.json` is refused, in Bash and in the
  Write/Edit tools, except the one that holds the executor's own `HW_WORKDIR`.
- An executor whose last turn ended legally (waiting on a background child, on a reply to its ask/challenge, or
  on a human-boundary) and that stays without a new turn for `HW_STALL_MIN` minutes (default 20; 0 turns it off)
  now reaches its brainer on its own: one `channel-send --report` to `HW_INVOKER_PANE` naming task, pane,
  minutes idle and what it waits on, and `hw status` shows the row as `STALLED since HH:MM`. The timer is
  `bin/stall-watch`, started by the turn-end hook in the shape of `setup/heavy`'s frozen-run watchdog (no
  daemon, no LaunchAgent); a new turn, the report or a gone pane ends it silently, and it alerts once per stall.
- An executor of a lane with no product repo now gets the lane's specialists: `hw` links
  `brain/<lane>/.claude/agents` and `skills` into its work directory at dispatch, so the prompt lists them
  (a lane's `settings.json` and `hooks` are never linked).

### Changed
- A `--agent pi` executor can now delegate to the lane's specialists. pi-subagents
  reads no `.claude/agents`, so `hw` names the worktree's directory and the pi
  adapter registers each file with it at session start, translating in memory
  Claude's tool names to pi's and leaving the file's `model:` to the executor's
  model; nothing is copied or rewritten. The preamble and the dispatch manifest
  say it, and `KNOWN-LIMITATIONS.md` L3b is narrowed to what still differs
  (tools pi has no counterpart for are dropped; specialists run in the foreground).
- The executor's fast gate now also runs the slow checks that only the full suite used to run: the mutation-anchor
  check when any source file changes, the Go-cache check when a subject that builds mutants changes, and the
  in-process-suite check when a `core/` file changes. A subject can declare `# gate-when-body: <regex>` to be
  selected by the text of a changed subject.
- The README leads with a one-line install and a short "Why" table, puts the
  install variants in one place, and drops the lane-settings example and the
  full command table in favour of links to the reference.
- `KNOWN-LIMITATIONS.md` opens with an index of every entry, `THREAT-MODEL.md`
  with an "In short", `REFERENCE.md` with a jump line, and `CONTRIBUTING.md`
  with the clone and the first gate run; the gate's timing knobs have their own
  section.
- The brain guard allows a listed program that carries `first=` with no
  arguments and with `help`, `-h` or `--help`, so an agent can read its usage;
  when it refuses the first argument, it names the allowed call
  (`call it as: bash <path> new|env|… (or --help)`).
- A plugin review has one focus per plugin and every piece runs once: `thermo` maintainability,
  `ponytail` senior review, `pstack` the diff's security and correctness, `blast-radius`, the
  `comment-sicko` agent and maintainability. A piece two plugins carry (`thermo` and `pstack` both
  carry the code-quality review) runs once, from the first plugin declared; the receipt, the closing
  and the `done-invoker` proof read the same list.
- `comment-sicko` is an agent: the closing tells the executor to launch it with the Agent tool, and
  `done-invoker` proves it from the transcript by its `subagent_type`, `pstack:comment-sicko`.
- A release and a push to `main` no longer wait for the Linux full suite (78-112 minutes in Docker on a
  4 GB VM, and the 0.6.3 cut died on its own 30-minute cap inside it). The release suite is the macOS fast gate
  (`HW_TEST_GATE=fast bash setup/test-hw`): the cut passes on its verdict for the candidate's exact tree
  (`<tree>.fast`) and, with none, runs the gate itself in the background and records it, and the push to `main`
  takes the same verdict. A Linux full verdict still opens both when one exists, but nothing requires it.
- The fast-gate verdict names the implementation it measured (`impl=go|bash`), as a full one does, and a verdict of
  one is never read for the other.
- Linux is best effort: it works, it is not verified per release. `setup/linux/run-suite.sh full` stays as a tool to
  run when the machine is idle; its reds become fixes in the next release.

### Fixed
- The executor sleep-poll guard no longer lets a `while/until … sleep` loop through in the background
  without a bound: wrapped in `timeout N`/`gtimeout N`, or carrying a counter or a `$SECONDS`/`date`
  deadline. The refusal names that shape. (A foreground refusal used to push an unbounded
  loop into the background, where it waited 17 h on a lock nobody held.)
- `setup/test-hw` runs each job in its own process group and, on any exit or signal, ends the whole job
  (TERM + CONT, then KILL), so a process frozen by the memory guard no longer outlives its suite.
  `setup/heavy` does the same on INT/TERM and when its command ends.
- `setup/heavy`'s one slot no longer jams behind a holder that will never finish. A zombie (a run whose
  parent is stopped: `kill -0` succeeds on it) counts as dead, for the slot holder and for queue entries.
  A holder or queue entry whose hw run has already reported (its run directory carries the `done` marker,
  not reopened, not blocked) is reclaimed and its process tree ended, with one line in `~/.cache/hw/heavy.log`
  (`reclaimed:<tag> run <dir> had reported (pid N)`). A frozen holder whose run has not reported keeps the slot.
- `hw done` no longer re-runs a verification that already ran green on the same tree. A pinned
  `setup/heavy -- <cmd>` leaves a verdict (command and tree) in the git common dir when `<cmd>` exits 0
  and leaves the working tree as it found it, and `hw done` reads it instead of waiting in the heavy
  queue for the 900 s ceiling and closing with exit 124.
- A pinned `HW_TEST_GATE=fast bash setup/test-hw --keep-going` now finds the fast-gate verdict of its tree;
  the flag used to make the pinned line differ from the cached one, so the gate ran again.
- `hw revive` finds a run recorded in the work directory (a `--worktree none` task, or one from before its
  lane had a repo): it lists the runs under the directory it already chose, instead of resolving the
  worktree a second time and refusing "no run directory".
- The release cut's fast gate runs at `nice -n 10`, no longer under `taskpolicy -b`. Background priority puts it on the
  efficiency cores, which cost about 3.5x the CPU time for the same work (subject 103: 3.2 s of CPU at `nice`, 10.8 s at
  `-b`), so seven subjects read over their time budgets with nothing slower in them. The Linux step keeps `taskpolicy -b`.

## [0.6.2] — 2026-10-30

### Added
- `setup/mutation/safe-mutate <file>... -- <command>` runs a mutation with a safety net that needs no hook:
  the dirty tree is pinned as a ref (`git stash create`, never the shared stash stack) and every file is
  restored byte for byte on exit, uncommitted work included.
- A `foreman-guide` skill for brainers: one index of «how do I X in foreman / why is Y this way»
  with the answer in a line or two and the source (file, test, `hw help` topic or ruling) to read.
  It loads only on demand, so it costs nothing per session; a question it does not hold goes to
  `brain-explorer`, and the answer is added as a new entry.
- A brief may name files kept under `<lane>/briefs/assets/` as `briefs/assets/<file>`: `hw` refuses the
  dispatch before building anything if one does not exist, and copies each to
  `$HW_ARTIFACTS/brief-assets/`, telling the executor that path.
- `docs/BRIEF-TEMPLATE.md` carries premise lines (`Premisa: <claim> | <fuente> | medida o asumida`),
  a UI-change acceptance line, a QA section (a string only the new build carries), and a rule for
  reviewing PRs in one detached checkout each.
- A guard refuses AI attribution (`Co-Authored-By` for an AI, «Generated with Claude Code», 🤖 footers) in the body of
  `gh pr create|edit` (`--body`, `-b`, `--body-file`, `-F`, a `$(cat <<EOF)` heredoc), for Claude Code and OpenCode;
  `setup/install/install-pr-attribution-guard.sh` installs it.
- Before cutting a worktree for a product repo, `hw` fetches the base over https (gh's credential helper) and prints
  the sha it will cut from, or says the base may be STALE; the worktree's own config gets the same rewrite.
- `review:` takes one list, e.g. `review: [judgment-day, thermo, ponytail, pstack]`: hw loads each
  plugin item itself, the closing names every item, and `done-invoker` wants evidence per item.
  `plugins:` stays for non-review plugins; the scalar `review:` values keep their meaning.

### Changed
- A red pre-commit gate keeps its whole output in `<git-common-dir>/hw-precommit-last.out`, repeats its
  `not ok` lines as the last lines of its diagnosis with that path, and says to run the gate with
  `--keep-going` first so every red shows in one pass.
- The pre-commit hook warns (never refuses) when a new `setup/tests/N-*` number, or a `MUTATION-ANCHOR`
  prefix, is already taken on `main` by another file.
- `setup/measure-tests.sh` ends by running `setup/test-budget-gate` on the manifest it wrote.
- The contract-citation subject names the new line of a moved symbol.
- `hw` refuses at dispatch a brief whose `## Verification` has no command it can run, instead of only warning; a line
  starting `None:` (or `Ninguno`, `N/A`) in the section keeps it legal.
- A build whose brief declares `review: judgment-day` and `plugins:` with review skills now closes
  naming both: each plugin review skill runs over the committed range before Judgment Day, and
  the manifest and receipt say so. `review: plugins` and `review: none` are unchanged.

### Fixed
- `setup/release/cut` started inside `setup/heavy` now refuses at once instead of waiting
  for the heavy slot its own parent holds until its time cap.
- The fast gate no longer goes red when a subject overruns its wall-clock budget only under load:
  it is re-run once, alone, at the end of the run, and passes with a printed warning when it fits.
- A slow engram serve is no longer read as a dead one: `done-invoker`, `brain`, the turn-end session
  renewal and `hw`'s launch-time session registration probe the serve for 10 s per try
  (`HW_ENGRAM_HEALTH_TIMEOUT`, in seconds) and try a transport failure twice, an HTTP error once. The
  refusal now reads `no engram serve answered at <url> within <N> s (2 tries)`, so a slow serve is told
  apart from a dead one.
- `done-invoker` no longer takes the report's words as proof that a plugin review ran. For a Claude
  executor it reads the executor's own transcript and its subagents', and wants a `Skill` call (or an
  `Agent` whose `subagent_type` is) of the exact `plugin:skill` the closing named: a look-alike such as
  `pstack:thermo-nuclear-code-quality-review-subagent` no longer releases
  `thermo:thermo-nuclear-code-quality-review`. A `review-skip: <skill> — <why>` line still releases one.
  With no transcript to read (another vendor, no file) it falls back to the report, by whole namespaced
  token, and the report it sends says `unverified: transcript not reachable`.
- The receipt and the closing prompt name each review skill by its plugin (`thermo:thermo-nuclear-code-quality-review`).
- `done-invoker` refuses a done report that names none of the plugin review skills the closing
  asked for, unless it carries a `review-skip: <skill> — <why>` line.
- `hw revive` gives a revived claude executor the brief's `plugins:` again (`--plugin-dir`), as it
  already did for brain-guard.

## [0.6.1] — 2026-10-27

### Changed
- A release cut of a small change no longer pays the whole Linux suite. When no verdict covers the candidate's exact
  tree but a first-parent ancestor has a Linux full verdict, the cut runs only the jobs the diff reaches, in the same
  container, and records a one-hop incremental Linux verdict. The full suite runs once per merged batch instead.
- The Linux suite and the release cut's Linux step run under `setup/heavy` at background priority (`taskpolicy -b` on
  macOS) and are never paused. `HW_HEAVY_WHEN_IDLE=1` (or `setup/heavy --when-idle`) opts in to waiting for an idle Mac
  and pausing while it is in use; the cut's 30-minute cap does not count that time.
- After `--publish` the cut waits for the public CI of the pushed commit and ends with `RELEASE PUBLISHED, CI RED: <url>`
  and a non-zero exit when it is red.
- The repository root is tidier. The reference documents moved into `docs/` (`INSTALL.md`, `REFERENCE.md`,
  `KNOWN-LIMITATIONS.md`, `THREAT-MODEL.md`, `BRIEF-TEMPLATE.md`, `RELEASE-NOTES.md`) and the helper scripts into
  `scripts/` (`init.sh`, `install-deps.sh`, `repo-settings.sh`). `README.md`, `LICENSE`, `CHANGELOG.md`,
  `CONTRIBUTING.md`, `SECURITY.md` and `install.sh` stay at the root, so the one-line install URL and the links
  GitHub shows do not change. `foreman-sh init` and `install.sh --with-recommended` run the moved scripts as before;
  an upgrade to or from a release that still has the notes at the root reads them from either place.
- Pushing `main` takes the same Linux full verdict the release cut takes: one Linux run (`setup/linux/run-suite.sh full`,
  in Docker) covers both, and a macOS full verdict still works. The refusal now names both ways in. A `gate=fast`
  verdict never opens `main`.

### Fixed
- CI's macOS fast gate is green again: the runner installs Go before the suite,
  since `hw`, `brain` and the invokers are `hw-core` from 0.6.0 on and
  `macos-latest` ships no Go.

## [0.6.0] — 2026-10-24

### Added
- `install.sh` reads an existing `~/.config/hw/impl` and says, line by line, which lines mean nothing
  since 0.6.0 (a `default=`, a bare word, or a line for `hw`, `brain`, `channel-send` or the invokers
  set to `bash`) and which `<tool>=bash` lines for the eight small tools still run that tool on its
  bash through 0.6.x. The file is left as it is.

### Changed
- The release cut runs every cheap suite (channel-send, the clean install and
  the export's fast gate) before the Linux full suite, so a red
  cheap gate stops the cut in minutes instead of after the 42-49 minute Linux run.
- The release cut stops itself when its wall clock passes `HW_CUT_MAX_MINUTES`
  (default 30, `0` turns it off): it kills the running gate, says which gate it
  was in and how long each finished gate took, exits non-zero and sends a macOS
  notification and a `channel-send --report` to `HW_INVOKER_PANE` when set.
- Under the Go default, `hw reap --help|-h`, `hw sweep -h`, `hw --help|-h` and
  `hw <lane> <task> … --help` are answered by `hw-core`, byte for byte as bash
  answered them (text and exit code), and no longer reach a bash body.
  `sweep -h` is still a dry run that ignores the flag.
- Under the Go default, `hw <lane>` with one word (the usage page on stderr, exit
  64), an argv whose first word starts with `-` (`hw -x`, `hw -x y`) and an
  executor's `hw briefs` / `hw briefs list` are answered by `hw-core`, byte for
  byte as bash answered them (text, stream and exit code), and no longer reach a
  bash body.
- `hw-core` is required. `install.sh` refuses, before writing anything to the brain,
  when no Go 1.22 or newer is on PATH (and `--check` lists Go as missing), and a build
  that fails or that makes a binary for another architecture is a refusal, not a
  warning. The Homebrew formula depends on `go`.
- `hw`, `brain`, `channel-send`, `ask-invoker` and `done-invoker` with no `hw-core`
  stop and name `setup/build-core --native`, where they used to fall back to bash.
  A `hw-core` older than the sources in `core/` is rebuilt with that command when Go
  is on PATH, and run as it is, with one line per state, when it is not.
- The picker (`hw` with no arguments on a terminal) runs in Go.
- `brain`, `channel-send`, `ask-invoker` and `done-invoker` are shims: each keeps its name and its place in `bin/` (the interface)
  and execs its Go binary (`hw-core brain`, `hw-core channel-send`, the `invokers` binary) with the rules `bin/hw` already
  follows: the binary is `HW_CORE` / `HW_INVOKERS`, else beside the tool or under `core/dist/<os>-<arch>/`; a missing one dies
  naming `setup/build-core --native`; a stale one is rebuilt when Go is on PATH. Their command lines, output, exit codes and
  on-disk effects are the ones Go already answered with; nothing a user types changes. The way back to bash is the previous
  release, `foreman-sh upgrade --to 0.5.0`.
- The eight small tools run in Go by default: the Stop hook (`bin/hw-stop-hook.sh`, still the registered
  script, which now execs `hw-core stop-hook`, so no hook configuration changes on upgrade), `hw secret`,
  `hw-sandbox`, `browser-close`, `brain-archive`, `secret-unlock`, `opencode-auto` and
  `codex-channel-session-hook.sh`. Their bash stays as the way back through 0.6.x: `HW_IMPL_<TOOL>=bash`
  (for example `HW_IMPL_STOP_HOOK=bash`) or a `<tool>=bash` line in `~/.config/hw/impl`. Only the word `bash`
  selects it; the global `HW_IMPL` and the file's default line no longer choose for these tools.
  `hw secret put` stays on bash under every mode.
- `setup/test-hw` no longer throws a full run away for one load-dependent flake. A job that
  exits non-zero does not stop the run (up to three of them): at the end each is run once
  more, alone, with nothing else of the run beside it. Green alone, the run passes, prints
  `flaky - <subject> (red in the pool, green alone)`, appends a row (date, commit, subject,
  first failing line) to `setup/suite-data/flaky-ledger.tsv` and says so in its number:
  `N tests passed  (TRACKED only — …; FLAKES ABSORBED: n, each red in the pool and green alone)`,
  which is the headline the verdict records. Red alone, the run fails as before.
  Measured 2026-10-24: five Linux full runs of ~40 min were each red on one job, a
  different one each time, all green alone.
- Only a non-zero exit is retried. A subject that does not parse, a failed mutation arm, a
  budget refusal, a second cut by the ceiling and a herdr witness hit stay red on the spot.
- More than three reds are not retried (that is a broken tree, not load); a run without
  `--keep-going` stops at the fourth red. The first red no longer stops such a run at once:
  it goes on until the retry, so a real red costs the rest of the run before it fails.
  `HW_TEST_NO_RETRY=1` restores the old behaviour, and the fast gate never retries.
- The ledger is appended to the checkout the run started from (`HW_TEST_FLAKY_LEDGER` moves
  it); a run inside the Linux container keeps its row only in the printed `flaky -` line.
- `HW_IMPL=bash`, `HW_IMPL=shadow`, `HW_IMPL_<VERB>=bash`, and a `default=bash`, bare `bash`
  or `<verb>=bash` line in `~/.config/hw/impl` no longer choose anything for `hw`, `brain`,
  `channel-send`, `ask-invoker` and `done-invoker`: each is said once per state ("bash was
  removed in 0.6.0; running Go — delete this line") and Go runs. It never stops a command,
  because a hook calls `hw` every turn. A `<tool>=bash` line for one of the eight small
  tools (Stop hook, `hw secret`, `hw-sandbox`, the five wrappers) keeps its meaning.
- `setup/release/cut` has one gate fewer: `test-bash-rollback` is gone, and the gate numbers
  after it (and their `NN-<gate>.log` files) move down by one.
- One internal seam keeps two paths of `hw-core` working until their bash is ported:
  `HW_BASH_BODY=1` makes `bin/hw`, `brain`, `channel-send` and the invokers run their bash
  body. Only `hw-core` sets it (`resumeInBash` in `core/t3_ruling.go`, for `hw ruling` of a
  task that reported `--blocked`, and `handBackToBash` in `core/t5l_lanes.go`, for a lane
  build hook that is not under `lanes/`), and the test harness. Both callers must be ported
  before the bash bodies are deleted (S4 of `setup/briefs/go-060-plan.md`). It is not a
  setting for people.
- `bin/hw` is a shim of under 100 lines: it finds `hw-core` (the same rules as before: `HW_CORE`,
  `bin/hw-core`, `core/dist/<os>-<arch>/hw-core`; missing dies naming `setup/build-core --native`; stale is
  rebuilt when Go is on PATH) and execs it. Every bash body of `hw` is gone, so `hw` no longer has
  a second implementation to fall back on; the way back to bash is the previous release,
  `foreman-sh upgrade --to 0.5.0`.
- `hw ruling` of a task that reported `--blocked` resumes it in Go (it used to re-enter `hw`'s bash for
  that one path). Same markers, same message, same transcript line, same exit codes.
- A lane build hook that is not one of the builders under `lanes/` is refused before anything is created,
  with a message naming the cause. `hw` used to source such a file into its own bash, with every variable
  and function it had; that bash is gone, so the hook cannot run. No hook in this tree is outside `lanes/`.
- The contract goldens (`setup/tests/contract-hw/golden*`) are frozen data: nothing writes them from
  bash any more. `contract-hw/regen*.sh` regenerates from `hw-core`, and `--review` prints the diff
  without writing it.
- README, INSTALL and KNOWN-LIMITATIONS say what 0.6.0 does: Go only for `hw`, `brain`, `channel-send`
  and the invokers (the way back is `foreman-sh upgrade --to 0.5.0 --brain <brain>`), and Go by default for
  the eight small tools, each with `HW_IMPL_<TOOL>=bash` or a `<tool>=bash` line as its way back until 0.7.0.
- When an install drops a `hw-core` it cannot replace, it now says `hw` stops until a core is built, not that
  `hw` runs its bash.
- KNOWN-LIMITATIONS L26 says what the bash deletion cost in mutation coverage: about ninety claims about
  `hw`, `brain`, `channel-send` and the invokers have no Go mutant yet.
- A cached suite verdict now records which implementation it measured (`impl=go|bash`, from
  `HW_IMPL`, Go by default), and a verdict for one implementation is never reused for the
  other: not by the push hook, not by the release cut, not by the incremental job cache.
  A verdict file with no `impl=` line is read as Go.

### Removed
- `install.sh --no-core`: it is refused, "removed in 0.6.0". An install that builds a
  core still removes the `default=bash` file an older `--no-core` install wrote.
- The bash bodies of `bin/brain`, `bin/channel-send`, `bin/ask-invoker` and `bin/done-invoker` (about 5,300 lines), and with them
  the internal seam `HW_BASH_BODY=1`: setting it does nothing, for any tool.
- The suite's bash pins: `pin_bash` and `MUTANT_KEEPS_IMPL` in `setup/tests/_common.sh`. Every mutation anchor the four bodies
  carried (89 rows of `setup/mutation/mutation-anchors.tsv`) is retired; the claim each held now rests on a Go anchor, a golden or a Go test.
- `hw shadow`: it says "removed in 0.6.0" and exits 64. `lib/hw/shadow.sh`, the
  `HW_SHADOW_JSONL` log and the `shadow` mode of every tool are gone.
- The implementation switch of `bin/hw`, `bin/brain`, `bin/channel-send`, `bin/ask-invoker`
  and `bin/done-invoker`, with `bin/invoker-go.sh` and `lib/hw/core-t6.sh`.
- The `test-bash-rollback` gate of the cut, and its line in the release checklist.
- `lib/hw/status.sh`, `done.sh`, `next.sh`, `reap.sh`, `briefs.sh`, `ledger.sh` and `explorer.sh`, and
  every `cmd_*` body of `bin/hw`. `lib/hw/deps.sh` and `deps.conf` stay.
- The internal seam `HW_BASH_BODY=1` no longer does anything for `hw` (hw-core stopped setting it). It
  remains for `brain`, `channel-send`, `ask-invoker` and `done-invoker` until their bash is deleted.

### Fixed
- The Go Stop hook ran the turn end in a second `hw` process unless a switch said otherwise: an unset
  switch read as a pin to bash, so the hook cost what the bash hook costs. It now always runs the turn end
  in process.
- `setup/test-hw` no longer waits forever for a job that died without writing its
  status: a job whose process is gone and that left no `<index>.status` is reported
  `not ok - runner: setup/tests/<subject> DIED WITHOUT REPORTING` (exit 1), and the run
  ends like any other red job (it continues under `HW_TEST_KEEP_GOING`). A macOS full
  suite on main had spun 73 minutes on one such job.

## [0.5.0] — 2026-10-22

The release candidate 0.5.0-rc.2, promoted with no change.

## [0.5.0-rc.2] — 2026-10-22

### Added
- A suite job runs only when what it reads changed: a content-keyed verdict cache replays a green job
  whose inputs are unchanged, and a mutant already killed is not run again until its code moves.
  `HW_TEST_NO_CACHE=1` runs everything cold.
- `setup/heavy --short` runs a short job beside the one heavy run instead of queueing behind it.

### Changed
- Each mutant corpus compiles one shared test binary that switches mutants at run time, instead of one
  compile per mutant; an anchor that cannot be switched keeps its own compile.
- A merge commit skips the fast gate and the lane sweep at pre-commit; the Python guard vectors are
  decided in one process.

### Fixed
- The in-process tests build a fresh `hw-core` when the checkout has none, so a clean checkout no longer
  reads the "hw-core is not built" warning as a contract difference.
- The mutant-binary cache trims to its cap on Linux too: it sums file sizes instead of `du`, which counts
  the directory's own block there.
- `go test` with the in-process switch and no partition marker is refused, so a bare run cannot skip
  the partitions.

## [0.5.0-rc.1] — 2026-10-20

### Added
- `setup/e2e-cheap-executors` takes `--impl go|bash` (default `go`), pins every
  switch inside its run, builds hw-core and the invokers fresh and says per tool,
  one `IMPL` line each, which implementation answered; it also runs a real `brain`
  launch and a real `hw` dispatch of a cheap executor, and `--mutant` now breaks
  the Go done-invoker too.
- `default=<mode>` is accepted in the switch file as another spelling of the bare default line.
- `hw-sandbox` (the Seatbelt profile, `arm`, the launch wrapper `run`, the outbox broker and the
  `request` client the invokers use inside the sandbox) runs in Go as a verb of `hw-core`, on the same
  switch as the other tools: `HW_IMPL_HW_SANDBOX=go`, `HW_IMPL=go`, or a `hw-sandbox=go` (or default
  `go`) line of `~/.config/hw/impl` makes it exec `hw-core hw-sandbox` with the same argv and
  environment (`bin/wrapper-go.sh`, sourced by `bin/hw-sandbox`). The default stays bash, and the bash
  stays as the rollback. Same stdout, stderr, exit status and files, held by `setup/tests/1040` (the
  real bash against its Go twin, including a stub agent run under a real Seatbelt profile and
  reporting out through a real broker on macOS) and `setup/tests/1041` (one killed mutant at least per
  behaviour). The outbox no longer needs `python3` under Go: it is pinned by device and inode and
  acted on relative to its descriptor in the Go itself.
- `setup/heavy -- <cmd>` runs a heavy command (a subject, the fast gate, `go test` of a package) in one slot (two heavy
  runs lagged the machine; `HW_HEAVY_SLOTS=2` opens a second while memory is free), first come first served, with the holders and your position said once a minute; a dead holder is
  reclaimed, the command's exit code is kept, and each run's measured duration is appended to `~/.cache/hw/heavy.log`.
  `setup/heavy --status` prints the same once.
- `hw secret put <item>[.<field>] [--replace]` stores a credential in the Bitwarden folder
  `agents` from a pipe on stdin (`<command> | hw secret put <item>`): the login password, or a
  hidden custom field with `.<field>`. The value never reaches argv, the terminal or the
  output, which is one line, `stored …` or `replaced …`. An existing value is refused and
  `--replace` overwrites it; a terminal, a file, empty stdin and an argv value are refused.
- Judges now check the work against what was actually asked: the
  `product-judge` of each product lane and Judgment Day design mode return a required `Scope beyond the ask` section,
  listing what the work adds beyond the quoted original ask, or `none`, or
  `no original ask quoted — cannot check`. It never changes the verdict.
- Feature design and explore briefs in the product lanes carry `## The original ask (verbatim)`: the requester's words and source.
- `hw status` now audits the brainer's memory beyond its index: a memory with no `type:`, a `project`
  memory with no `expires:` date or past it, a file the index does not list, a store over 60 files, a
  memory that repeats a ruling or a `CLAUDE.md` line, and engram itself (pending conflicts, observations
  saved without a `topic_key`). A clean store still prints nothing.
- The `memory-retro` skill (`_skills/memory-retro/SKILL.md`) sorts a brainer's memories into their
  layers and judges pending engram conflicts in batches with `mem_judge`; the audit names it when
  engram's conflicts pile up.
- The brief template and the executor rules ask every report to be saved with
  `topic_key: <lane>/<task>/findings`, so a re-saved report corrects itself instead of adding a row.
- Five small runtime wrappers run in Go as verbs of `hw-core`, behind the same switch as the rest:
  `browser-close`, `brain-archive`, `secret-unlock`, `opencode-auto` and
  `codex-channel-session-hook.sh`. `HW_IMPL_<TOOL>=go`, `HW_IMPL=go`, or a `<tool>=go` (or default `go`)
  line of `~/.config/hw/impl` makes the tool exec `hw-core <tool>` with the same argv, stdin and
  environment (`bin/wrapper-go.sh`, sourced by the five). The default stays bash, and the bash stays as
  the rollback. Same stdout, stderr, exit status (browser-close's 0 closed, 1 not verified, 3 Chrome
  holds the profile) and effects, held by `setup/tests/1027` (real bash against its Go twin, in
  a world of stubs) and `setup/tests/1018` (one killed mutant at least per tool). KNOWN-LIMITATIONS L16.
- `hw-reconcile` is not ported: nothing on the runtime path calls it (an operator's detector), so it
  stays bash.
- The Stop hook in Go. `bin/hw-stop-hook.sh` execs `hw-core stop-hook` when `HW_IMPL_STOP_HOOK`,
  `HW_IMPL` or the `stop-hook=` line of `~/.config/hw/impl` says `go`, and runs the executor's turn end
  in the same process instead of starting `hw`. The bash stays as the rollback and is the default.
  The Go hook is compared with the bash byte for byte on 30 payloads (`setup/tests/1030`) and its 14
  anchors are mutated and killed in process (`setup/tests/1031`). KNOWN-LIMITATIONS L16.
- `hw secret` and `secret-unlock` in Go: `bin/hw-secret` execs `hw-core hw-secret` when
  `HW_IMPL_HW_SECRET` or `HW_IMPL` says `go`, or the switch file has a `hw-secret=go`
  line. The default stays bash (the file's default line does not reach it), and the
  bash is the rollback. Same words, streams, exit status and files as the bash, and no
  `jq` needed. See KNOWN-LIMITATIONS L16.

### Changed
- The docs say what 0.5.0 does. README, INSTALL.md and KNOWN-LIMITATIONS L16 state that `hw`, `brain`,
  `channel-send`, `ask-invoker` and `done-invoker` run in Go by default (`--agent pi` dispatches included),
  that `HW_IMPL=bash`, `HW_IMPL_<TOOL>=bash` or `default=bash` in `~/.config/hw/impl` is the way back, that
  the bash is the rollback through 0.5.x and 0.6.0 removes it, and that macOS and Linux are the supported
  systems. INSTALL.md no longer says the installer writes a switch file or that bash is the default; the
  switch file is written only by `--no-core`. KNOWN-LIMITATIONS no longer says pi stays on bash or that the
  Go core skips the `secrets:` check.
- The docs also say what is not Go by default yet: the Stop hook, `hw secret`, `secret-unlock`,
  `browser-close`, `brain-archive`, `opencode-auto`, `codex-channel-session-hook.sh` and `hw-sandbox` run
  bash unless `HW_IMPL_<TOOL>=go` (or `HW_IMPL=go`) says otherwise. KNOWN-LIMITATIONS L16.
- `hw revive` of a pi executor now runs in the Go core (`HW_IMPL=go`) instead of
  being refused there: the recorded `pi --session <id>` comes back with hw's
  extensions and skills, and the pane is held until pi's startup screens are out
  of the way, byte for byte as the bash path does. The default stays bash.
- Go is the default implementation of `hw`, `brain`, `channel-send`, `ask-invoker` and `done-invoker`: with no
  `HW_IMPL` and nothing in `~/.config/hw/impl`, each of them runs `hw-core`. The way back is one line for all of
  them: `HW_IMPL=bash` in the environment, or `default=bash` in the switch file (a `<tool>=bash` line keeps one tool
  on bash). The bash implementations stay for this release as the rollback.
- A missing or stale `hw-core` still never kills a tool: the bash answers and one line says why. `hw` and the
  invokers say it once per state of the binary, since a hook calls them every turn.
- `install.sh` no longer writes the switch file when it builds `hw-core`, because Go needs none. `--no-core`
  writes `default=bash` when there is no file, and a later install that builds a core removes exactly that file.
- The release cut measures the way back as well: after the full suite under the default it runs the fast gate with
  `HW_IMPL=bash`, a stable also runs the full Linux suite, and an end-to-end log that does not say `impl=go` is refused.
- `hw` refuses a brief whose body carries the `pgrep -f 'setup/test-hw|run-suite.sh|release/cut'` machine rule, in
  bash and in Go, naming `setup/heavy` instead: that count matched the waiters' own wait loops, and four executors
  waited on each other for about 2h17.
- The README is a tour again: tagline, quickstart, features and everyday use, with
  limitations as links into `KNOWN-LIMITATIONS.md`. Every command, brief field,
  cockpit control and lane setting moved, whole, to the new `REFERENCE.md`.
- An incremental verify (`setup/verify-for-push` after a recorded full run) queues only the in-process
  `go test` partitions its diff can reach, plus the ones red in the recorded run and the ones it never
  ran, instead of all 39: they were 90-100% of the busy seconds of every incremental run measured
  (7300-9900 s of a 1277-1799 s run). The partitions it skips keep the row the recorded run gave them,
  and a run with no partition line in its job list still queues them all.
- The Go core no longer runs `bin/state-witness.sh`: `done-invoker` claims queued rulings in Go, and
  no gate refuses or degrades when that file is missing from `brain/bin` (the bash rollback still
  needs it). The Go witness answers the same verdict, detail and exit code as the bash for every
  state the bash distinguishes, held by a differential test over one set of stubbed readers.
  KNOWN-LIMITATIONS L16.

### Fixed
- The Go `hw executor-turn-end` ignores the turn end of a pi-subagents child
  session (a payload naming another session than the registered one), as the
  bash verb does: it no longer counts it or hands the parent's task back.
- Under `HW_IMPL=go`, a brief's `secrets:` are checked, shown in the dispatch manifest and named in the
  executor's prompt, as the bash `hw` does; the Go dispatch ignored them.

### Security
- The Bitwarden guard now also refuses a hand-written `bw create` and `bw edit`: `hw secret put`
  is the way in, and it names no `bw` verb in the agent's command.

## [0.4.0] — 2026-10-18

The release candidate 0.4.0-rc.5, promoted with no change.

## [0.4.0-rc.5] — 2026-10-17

### Added
- Time is a gate at commit: a subject budgeted over 10 minutes, or a suite estimated over its
  ceiling, makes the commit red and names the subject to split.
- Secrets from Bitwarden (folder `agents`). A brief names its items in `secrets: [item, …]`; `hw`
  checks the vault and each item before building anything. A value reaches a command only through
  `hw secret run <item>[.<field>] --as VAR -- <cmd>`, into that command's environment: never printed,
  never on disk or in argv. `secret-unlock` keeps the master password in the login Keychain and a
  LaunchAgent you schedule yourself (`secret-unlock --auto`) unlocks the vault on its own. A guard for agents
  refuses `bw get|unlock|export|list|serve`, the session file and `BW_SESSION`. KNOWN-LIMITATIONS L23.
- The review a build closes with is the brief's choice, in every lane and every `--sdd` mode:
  `review: judgment-day` (the default when absent, as before), `review: plugins` (the close names only
  the review skills of the brief's `plugins:`, and no Judgment Day) or `review: none` (no review note).
  Any other value refuses the dispatch, naming the three. The dry run prints a `review` line and the
  run's receipt records it (`review`, and `review_t<N>` for a `hw next`). Before this, `hw` ordered
  Judgment Day at the close of every build and ignored a brief's `review:` outside `--sdd gentle`.
- INSTALL.md has a Secrets section: the `secrets:` brief field, `hw secret run|check|status`,
  `secret-unlock`, what you set up (`bw`, the folder `agents`) and what this release does not ship.

### Changed
- An executor's fast gate never waits behind a full run: while one waits, a full run starts no new
  test, and the subjects that need the machine alone run last.
- The push trusts the last green full run plus the subjects a change can reach; it runs the whole
  suite again only when the test runner itself changed, not because a change is large.
- One gate no longer takes the whole machine: the in-process partitions run a third of the cpus at a
  time, each with its share, and a change queues only the partitions that can see it.
- The Go test cache is trimmed to its cap at the start of every run, fast gates included.
- The contract and mutant tests run in process, in Go: the same cases, the same output bytes and the
  same mutants caught as the shell suites they replace, split in parallel partitions of under 10
  minutes each. A gate is red when a partition is skipped. The retired shell subjects are listed in
  `setup/suite-data/retired-subjects.txt`.
- The docs say which implementation runs. `HW_IMPL` takes `bash`, `go` or `shadow`; without it
  and without `~/.config/hw/impl`, `hw` runs bash, and the installer writes that file with `go`
  when it builds `hw-core`, so a machine installed with Go runs the ported verbs in Go.
  `HW_IMPL=bash` goes back. README, INSTALL and KNOWN-LIMITATIONS L16 now agree.
- KNOWN-LIMITATIONS L23 says the export ships `hw secret`, `secret-unlock` and the `secrets:`
  preflight but not the guard that refuses an agent's own `bw` calls or the unlock LaunchAgent
  installer, and that the Keychain unlock is macOS only. README names `bw` as an optional tool.

### Removed
- Windows support. CI runs on Linux and macOS only, and the docs say Windows (native, Git Bash or
  WSL2) is not supported. The Git Bash compatibility layer still ships, unmaintained.
  KNOWN-LIMITATIONS L1b.
- `--sdd gentle` (gentle-ai's ODD flow), `hw gentle-home`, the `sdd_modes` lane field, the RDD review,
  the `delivery:` and `deployed_check:` gates and the gentle-ai row of `lib/hw/deps.conf`. Old
  spellings stay as aliases that warn and fall back: `--sdd gentle` and `sdd: gentle` run
  `--sdd none`, and `review: rdd` runs `judgment-day`. `install.sh` no longer installs
  `deny-gentle-real-home.py`. A `projects.json` that still carries `sdd_modes` fails to load,
  naming the field: delete the key.

### Fixed
- The Go build cache used by the tests no longer grows without bound: mutants build in a throwaway
  clone of it, and a full run caps what is left at 4096 MB.
- `hw reap --apply` archives and removes a safe product-lane worktree that holds an absolute symlink or the
  `AGENTS.md` block the toolchain injects, instead of reporting it unsafe; `hw done`'s Go path verifies
  the archive file by file like the shell one.
- KNOWN-LIMITATIONS no longer carries the `0.1.0-rc.4` title, and README no longer lists
  `sdd_modes` among the lane fields the loader checks.
- On Linux, `hw` read a file's modification time with BSD `stat -f` first, which GNU `stat` accepts as a
  different command and exits 0: a chained task's receipt could copy the previous task's report, and
  `suite-gate` misjudged the age of a lock. GNU `stat -c` is now tried first, BSD `stat -f` second.
- The Go `channel-send`, killed while it waited on herdr, could add a "could not wait … exit 137" line
  that the shell version never prints: its own kill of the child is no longer reported as a failure.
- On Linux, `hw done --keep` and the chaining lease wrote their expiry as a raw epoch (`until_h=1791379800`)
  and `hw ruling` showed `?` for when a task blocked: they asked BSD `date -r <epoch>`, which GNU `date`
  reads as a file name. GNU `date -d @<epoch>` is now tried when `-r` fails, in `hw` and in hw-core.
- On Linux, the dispatch manifest cut the `requested` citation, the design `boundary` and the model reason
  by BYTES (GNU `cut -c`), where macOS cuts by characters: a line of accented words came out shorter and
  could end in half a character. Both now keep the first N characters of the locale.
- A task name with an accented letter (`é`) got a different refusal on Linux than on macOS: its character
  class was a range (`A-Za-z`), and whether a range holds `é` is the platform's. It is now the locale's
  letters (`[:alpha:]`), the same on both; such a name is still refused, by the herdr agent-name rule.
- On Linux, `hw reap` died on a kept worktree's build output (`.next`, `.turbo`): it read the directory's age
  with BSD `stat -f` first, which GNU `stat` answers with a file-system listing and exit 0, and the comparison
  that followed failed. GNU `stat -c` is now asked first, as everywhere else in hw.
- On Linux, the dry run's route forecast for a task named with an accented letter was written under one
  name by `hw` (GNU `tr` maps bytes: `é` became `__`) and looked for under another by hw-core (`_`); the
  name now maps characters in both, as macOS's `tr` did.
- On Linux, `done-invoker` refused a `checks.md` that is not valid UTF-8 with another message than on macOS
  and than its Go port (GNU awk read on where macOS's awk stops). Such a file is now "no rows" everywhere.

## [0.4.0-rc.4] — 2026-10-15

### Added
- Every executor is handed a read-only `cheap-explorer` subagent on its vendor's cheapest tier
  (Claude Code `--agents` on haiku, OpenCode an `OPENCODE_CONFIG_CONTENT` agent on luna, codex
  `-c agents.*` on luna, pi `PI_SUBAGENT_EXTRA_AGENT_DIRS` on deepseek-v4.1-flash), and the prompt `hw`
  prepends names it and says which job goes to which tier. The dry run's `explorer` line says what
  reached the launch. Nothing is written into a product repo. KNOWN-LIMITATIONS L21.
- A `kind: build` dispatch on the top tier (opus, fable) is refused unless it says why:
  `--top-tier-why "<reason>"` or a `top_tier_why:` line in the brief. The reason is in the manifest
  and the receipt.
- A brief can load plugins into its own executor: `plugins: [thermo, ponytail, pstack]` in the
  frontmatter. Claude Code gets one `--plugin-dir` per plugin, pi one `-e <plugin dir>`, and the dry run
  says `NOT APPLIED` for opencode and codex. The copies are pinned and complete under
  `setup/vendor/plugins` (upstream sha, sha256 manifest, license, `PATCH.diff`, a `build` script that
  regenerates them): hooks, skill scripts and pi extension included, so a plugin's always-on behaviour
  works natively in the one executor whose brief asks for it. Every hook command runs through
  `hw/hook-env`, which redirects what a hook writes into `$HW_ARTIFACTS/plugin-state`; nothing is
  written to `~/.claude` or `~/.pi`. Installing them is an optional step, off by
  default: `install.sh --with-review-plugins` (also `init.sh`, and `setup/vendor/plugins/install`
  in a checkout) verifies the copies against their manifests and puts them in `<brain>/plugins`;
  a name that is not installed refuses the dispatch, naming that command. The export does not
  ship the copies (KNOWN-LIMITATIONS L22).

### Fixed
- The fast gate runs on Windows again: the hardware snapshot no longer reaches
  for `signal.SIGHUP`, which Windows does not have.
- The contract tests no longer go red only under load: a case's world reuses
  executables the machine has already run, and two timing races are closed.

## [0.4.0-rc.3] — 2026-10-14

### Added
- The suite's time budget is a gate: `setup/test-budget-gate` fails when a subject's budget passes
  600 s or the suite's estimate passes 45 minutes, and names the subject to split. A known debt carries
  a ceiling with the split that pays it; a ceiling only goes down.

### Changed
- `brain relaunch` no longer refuses a brainer that has background tasks: it answers Claude Code's exit dialog with
  «Move to background and exit» (selection read back before Enter), so the tasks keep running and the conversation
  resumes in the same pane. `--all` no longer skips such panes; a pane mid-turn is still skipped.
- A fast gate no longer waits behind a full suite: while a fast gate waits for a worker, a full run starts
  no new subject and gives the machine back; its timing subjects run alone only after the drain.
- `verify-for-push` stands on the last green verdict: a green incremental verdict is a base for the next
  push (at most 3 hops), so a push runs only the tests its change can reach.
- The four slow contract subjects (843, 847, 860, 870) and the anchors of 844 and 848 run as shards in
  parallel slots, with the same case lists as before.
- A contract case's world is one clonefile(2) of the whole tree instead of a copy per file (3 clones:
  0.67 s instead of 31.7 s).
- The golden regen scripts take `--grep`: only the cases naming that string are regenerated.
- The pre-commit hook runs the export check (about 2 s) before the gate, so an export leak fails before
  the minutes-long wait.

### Fixed
- A brainer no longer shows another lane's concurrent edits as its own Bash diff: Claude Code snapshots
  the whole git repo of the cwd around every Bash call, and every brainer shares one repo.
  `brain` and `hw` now launch `claude` with `CLAUDE_CODE_BASH_EDIT_DIFF=0`. A session already running keeps
  the diff until it is relaunched (KNOWN-LIMITATIONS L17).
- `done-invoker` no longer ends with "Exit code 137" after a delivered report. `hw done` closed the
  tab that held the invoker itself, which killed it; the close now runs after the invoker has
  exited, in a process of its own, so the invoker exits 0. A close that fails leaves `close-failed`
  and `close.log` beside the run's `done` marker.
- `done-invoker` and `ask-invoker` no longer print "token publication UNPROVEN" for any summary or
  question longer than one 80-character token: herdr deletes control characters and trims
  whitespace from every token value, and the invoker now sends values spelled that way, so the
  read-back proves them.
- The exit-status advice that `done-invoker`, `ask-invoker` and `channel-send` print when their output
  is piped no longer tells zsh users to read `${PIPESTATUS[0]}` (bash-only, empty under zsh); it
  offers `<verb> … ; echo rc=$?`, which reads the same in bash and zsh.

## [0.4.0-rc.2] — 2026-10-14

### Changed
- The pre-commit hook says once, before it runs, that a commit with no verdict for its tree runs
  the gate now and takes minutes, and that an agent should run it in the background.

### Fixed
- On a Mac without the Command Line Tools, `/usr/bin/git` and `/usr/bin/python3` are shims that
  exit 1; `--check` printed `ok git` and `ok python3` for them and `init` died on an empty
  `--brain`. A `git` or `python3` that does not run is now MISSING, with `xcode-select --install`.
- `foreman-sh init` passes on install.sh's `NOTE` line when `hw-core` is not built (no Go, Go older
  than 1.22): it finished silently, so the person could not tell `hw` was running in bash.
- `brain relaunch` no longer types `/exit` over a draft you had not sent in the brainer's input
  box: the draft was submitted as a message and the relaunch refused with "NOT proved agent-free".
  A session with no transcript is relaunched as a new conversation instead of a resume that cannot
  work.
- `setup/gate-select` does not walk checkouts nested in the tree it selects for. With agent
  worktrees under `.claude/worktrees` the selection took 243 s; it takes 1.65 s and picks the same
  83 tests on a normal tree.
- A contract subject's fan-out fits the share of the machine its slot holds, instead of 18 workers
  on 14 CPUs when five subjects ran in six slots.
- The release-copy tests copy the tracked tree, not whatever the checkout carries untracked.

## [0.4.0-rc.1] — 2026-10-12

### Added
- pi is a native executor vendor: `hw <lane> <task> --agent pi --model <provider/id>
  --sdd none` launches it with the same return channel, subagents, processed-proof
  delivery, `--sandbox` and write guard as a Claude Code executor. Its limits are in
  KNOWN-LIMITATIONS L3b: the guards are string-level, `--sandbox` is what contains,
  there is no `CLAUDE_CONFIG_DIR`, and specialists load only from `.pi/agents`.
- `hw` warns when a brief names remote access (ssh, prod, a VPS) and carries no
  `authorizes:` line, so a request to look at a server is not read as permission to
  act on it.
- pi in a `product_repo` lane: the checkout's `.claude/skills` (minus `speckit-*`) reach pi as
  one `--skill` directory, a tracked `.pi/agents` directory is passed to pi-subagents
  (`PI_SUBAGENT_EXTRA_AGENT_DIRS`) so the executor can delegate to those specialists, and
  `--sdd gentle` is refused with its measured reason instead of a generic one.
- The Go core ships. `install.sh` builds `hw-core` with `setup/build-core` when Go 1.22 or newer is on PATH
  (`--no-core` or `FOREMAN_SH_NO_CORE=1` skips it) and writes `~/.config/hw/impl` with `go` when you have none,
  so `hw`'s ported verbs run in Go. `HW_IMPL=bash`, or `HW_IMPL_<VERB>=bash` for one verb, goes back.

### Changed
- The cockpit card shows how a task is going instead of hw's internals: the task and its
  brief's title with its state and age, the model and context, the branch's commits over its
  base with the last one's age and the suite running for it, and a `⚠` line only when something
  needs you. An action `hw` would refuse is no longer drawn, and neither is its reason.
- `foreman-sh init` offers to install what Homebrew carries in the same run (asked first;
  `--yes` answers it) and checks again, instead of stopping with exit 1 and sending you to
  `--with-recommended` and back. Without the answer, the stop prints one line to copy:
  `foreman-sh --with-recommended && foreman-sh init`.
- `--sandbox` also runs a pi executor (it was Claude Code only).
- Without Go, or with one older than 1.22, `install.sh` builds nothing, says so in one line and exits 0; `hw` runs its
  bash implementation, which answers the same. `--agent pi` dispatches stay on bash and say so.
- The README no longer calls foreman-sh a shell harness: it is bash with a Go core.

### Fixed
- The cockpit's 40-row draw test measures seven real draws: each one reads and parses the state
  file again, where the six after the first reused the parsed state.
- INSTALL.md and the README say `brain` needs herdr's server running (measured on a clean
  VM: without it, `brain demo` refuses with `server_not_running`).
- `--with-recommended` and `init` install Claude Code as the `claude-code@latest` cask. The
  stable `claude-code` cask was 2.1.287 when measured on a clean macOS VM, below the 2.1.289
  floor, so `install.sh` refused the machine right after installing it (and `claude update`
  does nothing for a Homebrew install).
- `install.sh --check` over a brain that already has a lane (the `demo` lane `init` makes)
  no longer lists "a lane for one of your repositories" as a fix: its next step is
  `brain <lane>`, and the way to add another repository is a note.
- The update command `install.sh --check` and `hw preflight` name for Claude Code follows how
  it was installed (detected from the binary): `brew upgrade --cask claude-code@latest` for the
  `claude-code@latest` cask, uninstall-and-reinstall for the stable cask that trails the floor,
  `claude update` for the native installer. It was `claude update` for all of them, which does
  nothing for a Homebrew install.
- `foreman-sh init` with only `git` or `python3` missing names `xcode-select --install` and no
  longer offers Homebrew or prints a `--with-recommended` line that cannot succeed.
- A pi executor's `bash` in a product lane is judged against the main checkout and sibling
  worktrees (it skipped the lane policy before), with its own worktree left open. The check
  is string-level (KNOWN-LIMITATIONS L3b).

## [0.3.13] — 2026-10-08

### Added
- The cockpit card of a working executor says how long it has been at it and how
  long its current turn has run (`working 3h12m · turn 41m`), and marks `no
  progress 47m`, in the attention colour, when nothing has moved for 30 minutes:
  no commit on its branch, no changed file in its worktree, no new transcript
  line. A queued ruling now shows its age (`1 ruling queued 25m`). The state file
  gains `dispatched_at`, `turn_started_at` and `last_progress_at` per row and
  `rules.no_progress_after_ms`; the worktree walk is cached for 30-60 s.
- One manifest for the versions the harness needs, `lib/hw/deps.conf`: herdr, Claude Code,
  OpenCode, Node, gentle-ai, engram and jq, each with its floor and the command that prints
  its version. `install.sh --check` and `hw preflight` read it, and a tool below its floor is
  refused with the command to update it (`dep-floor` in the preflight, only for the tools
  the dispatch uses). An old tool used to show up when a dispatch failed half way. The
  versions are cached by the binary's path, mtime and size.
- `subagent_model` per lane and `hw --subagent-model <inherit|haiku|sonnet|opus|fable|claude-*>`:
  the model a Claude Code executor's subagents run on when they name none, handed
  over as `CLAUDE_CODE_SUBAGENT_MODEL` (Claude Code only; opencode and codex are
  `NOT APPLIED`). The dry run prints it as chosen or defaulted; the receipt, the
  run env and the dispatch ledger record it. An agent that pins its own `model:`
  keeps it.

### Changed
- A brief whose frontmatter has a key `hw` does not know still dispatches, with a
  warning; the warning now suggests the nearest known key (`requieres:` →
  `requires`) and its list of known keys is the parser's own, so it includes
  `review`, which it used to leave out.
- The floors that were fixed in `brain` (Claude Code, for the cockpit), `hw` (gentle-ai) and
  `install.sh` (OpenCode, Node, jq) are read from that manifest; their behaviour is the same.
  `install.sh --check` now also reports herdr, Claude Code and engram against their floors.

### Fixed
- The cockpit card's context use is what the pane's own statusline says (tokens and
  percent of the window Claude Code really has), read with `herdr agent read` and cached
  for 10 s per pane. It showed `ctx 100%` on a 1M-window model whose statusline said 41%,
  because the transcript fallback assumed a 200k window, and `ctx n/a` on working
  executors with no turn end yet. The fallbacks (turn-end value, transcript) now give the
  tokens and a percent only when the model id names its window (`[1m]`); a card that knows
  the tokens and not the window shows `ctx 237.5k`.

## [0.3.12] — 2026-10-08

### Fixed
- INSTALL.md and the README's Quickstart now start, on macOS, with Homebrew's own
  installer (which also brings the Command Line Tools): a clean machine had no `brew`
  and the docs never said so.
- The documented `hw … --dry-run` (README, INSTALL.md, the demo) carries `--no-report`
  and says why: outside a herdr pane that `brain` opened it exited 1 with
  `HW_INVOKER_PANE UNRESOLVED`. `hw` itself is unchanged.

## [0.3.11] — 2026-10-08

### Fixed
- `brain <lane> --resume <id>` on a pane left as a bare shell (after a reboot)
  starts the brainer under the lane's account; it used to look for the
  conversation in the default account and say "No conversation found".

## [0.3.10] — 2026-10-08

### Changed
- `hw status` runs in about 1 second instead of about 20 with 15 live panes, and `hw status
  <lane>` in under 1 second. The outbox scan no longer walks every task tree, and the closing
  sections run in parallel but print in the same order. The output is byte-identical, and
  `HW_STATUS_SERIAL=1` runs them one after another.

### Fixed
- `hw status` no longer crashes on a receipt line that is a JSON list.

## [0.3.9] — 2026-10-07

### Added
- `foreman-sh init` (`./install.sh init`): from a fresh install to a first dispatch in one
  command. It checks git, jq, python3, herdr, claude, rg, fd and sd (naming a missing one with
  its install command, never installing it), builds the brain and a `demo` lane over a toy
  repository with a sample brief, checks the Claude account and engram, and ends with a dry-run
  dispatch of that brief. A second run changes nothing and says so; `--yes` answers its
  questions and `--dry-run` prints the plan.

## [0.3.8] — 2026-10-07

### Added
- `hw briefs archive <lane> [--apply]` moves a lane's finished briefs (`hw ledger`
  says done, or a run reported, with no live worktree) to
  `briefs/archive/<yyyy-mm>/` in one commit, with a `MANIFEST.tsv` per month.
  Without `--apply` it prints the plan. Briefs that are in progress, never
  dispatched, `_`-prefixed, untracked or modified stay where they are.
- `hw briefs restore <lane> <task>` and `hw briefs unarchive <lane> --manifest
  <file>` undo one brief or a whole run: the same tree, byte for byte.
- A build task now leaves `checks.md` in its artifacts: one row per requirement
  of the brief's Proof and Verification, with a verdict and its evidence.
  `done-invoker` refuses a done report when the file is missing, has no rows or
  has a row with no verdict, and the report names the counts.

### Changed
- `hw <lane> <task>` for an archived task refuses, naming the archived path and
  the restore command; `--no-brief` does not override it, `--brief <path>` runs it.
- `hw ledger` lists archived briefs too (`archived: true`) and adds `done_at`.

### Fixed
- A re-task (`hw next`) records the pane's own model, effort and vendor in the
  ledger, not the defaults of a launch that did not happen.
- `install.sh` installs `deny-gentle-real-home.py`, the guard `hw` copies into
  the gentle home. Before this, a clean install that dispatched `--sdd gentle`
  failed at that copy.
- A Claude Code session that `brain` or `hw` launches no longer inherits
  `CLAUDE_CODE_CHILD_SESSION` from a terminal multiplexer started inside another
  Claude session. The "Transcript saving is off" warning is gone, and the session
  keeps its transcript, so `--resume` and `brain relaunch` have a conversation to resume.

## [0.3.7] — 2026-10-07

### Added
- `brain relaunch [--all | <lane|pane>...] [--dry-run]` relaunches every open,
  idle Claude Code brainer in place with the cockpit mod, resuming its own
  conversation (same pane, same account, writer loop and work root restored).
  A working pane is skipped and named; below the cockpit floor it relaunches
  without the mod and says so. Executors are not relaunched.
- `brain <lane> --resume <session-id>` is the same launch for one lane.
- `hw ledger` lists each brief as never-dispatched, in-progress or done, from a
  durable ledger `hw` now writes at every real dispatch (brief and its sha,
  run, account, model, effort, vendor, base, pane). A dry run writes nothing.
- A dispatch commits its brief, and only that file, when the brain checkout is
  on main and the brief is untracked or modified.

### Changed
- The cockpit pane draws one rounded card per executor, with a coloured
  state badge, a context bar and aligned buttons, and a totals header of
  chips; a stale or dead state gets a boxed, coloured banner.
- `hw done` moved out of `bin/hw` into `lib/hw/done.sh`, the third module of
  the split of `bin/hw` by command. Behaviour is unchanged.
- `hw next` moved out of `bin/hw` into `lib/hw/next.sh`, the third module of
  the split of `bin/hw` by command. Behaviour is unchanged.
- `hw <lane> <task>` with no brief now refuses, naming the path it looked for and
  the nearest names. `--no-brief` keeps the old launch, with a one-line warning.
- The task picker shows each brief's title instead of the frontmatter's `---`,
  skips `_`-prefixed files, and reads every brief in one pass.

### Fixed
- `brain relaunch` keeps each pane's own account: the folder-trust and first-run
  checks read the pane's `CLAUDE_CONFIG_DIR`, not the caller's.
- `brain relaunch` finds a brainer whose directory is spelt through a symlink or
  another case, instead of skipping it.
- A `brain <lane> --resume` whose start failed says `FAILED resuming` and exits
  75 instead of printing `resumed` and exiting 0; `brain relaunch` reports such a
  pane as `FAILED` (not `skipped`) and exits non-zero.
- A `--sdd gentle` task with `review: rdd` is told native RDD is its only
  review: its prompt no longer also asks for Judgment Day, and carries a line
  saying not to run it. Without `review:`, Judgment Day is unchanged.

## [0.3.6] — 2026-10-06

### Added
- The brainer cockpit's contract is frozen under `cockpit/`: the state file
  and `hw preflight --json` schemas, the allowlist of verbs a panel button may
  start, and one example fixture per state class. Nothing loads it yet.
- `hw cockpit-state` writes the file the brainer's cockpit panel reads: one
  JSON document per brainer with every executor's attention class (challenge,
  ask, blocked, report, working, idle), its queued rulings and which buttons are
  valid. It reads herdr's pane list and the run directories, never a pane
  capture, so it answers in well under 300 ms where `hw status` takes seconds
  per pane. A brainer started by `brain` keeps it fresh every 5 seconds and
  the invokers refresh it within a second of a report, an ask or a ruling.
- An idle executor holding an ask or a challenge gets a reply action: the
  state names the hold file (`pending_reply`) and the two reply verbs are part
  of the cockpit contract.
- A turn end publishes the executor's context use (`ctx_pct`, `ctx_tokens`)
  for claude executors, and an ask publishes whether it is an ask or a
  challenge (`ask_kind`).
- `hw preflight --json -- <hw argv>` prints what hw's own rules say about a
  dispatch, without doing it: a warning for an `--account` other than the
  lane's, and for a dispatch while a release cut holds a suite slot.
- The brainer cockpit mod (`cockpit/`): a read-only Claude Code mod that draws a
  band and a pane from the state file `hw` writes — the executors, their
  attention order, and a stale, dead or unreachable state said as such instead
  of old data. The installer mirrors it beside `bin/`. It starts no verb yet.
- The cockpit now has buttons: each starts one `hw` verb (`done` after a
  confirmation, `ruling` with its text on stdin, `receipt`, and `verify`, which
  only pre-fills the prompt). Which buttons exist is read from the state `hw`
  writes; hw's refusal is shown as it came and the card stays. A band shows
  `hw preflight`'s verdict before a dispatch runs, and never blocks it.
- `brain` opens a Claude Code brainer with the cockpit loaded (`--plugin-dir`)
  when claude is 2.1.289 or newer. Below that it prints one line and opens
  without it. `FOREMAN_COCKPIT=0` or `brain <lane> --no-cockpit` opts out.
- The cockpit panel's reply box: an idle executor holding an ask or a challenge
  gets an input that sends the typed answer to it. The text travels on stdin,
  never in a command line.
- `hw next <pane> --run <id>` gives a run that `hw revive` reopened its next task: the counter
  advances and the new task has its own `done-invoker`, with no `--retask`. A reported run that
  was not revived is refused, naming `hw revive`.

### Changed
- The refusals of `hw done`, `hw ruling` and `hw receipt` live in one module,
  `bin/hw-actions`, that the verbs and the state writer both call, so a panel
  button is disabled exactly where the verb would refuse, with the verb's own
  words. The refusal texts are unchanged.
- `cockpit/schema.json` states that `herdr.server_started_ms` is always null
  and that the `gone` attention class is reserved, in this version.

### Fixed
- A cockpit refresh that names a brainer it cannot resolve now writes nothing
  and leaves a line in `.cockpit/skipped-kicks.log`; before, it wrote a state
  file for the pane it was running in.
- `hw next --run <id>` no longer refuses a revived run that re-reported while its chaining lease is
  live: it refuses only a reported run with no reopened marker and no live lease.

## [0.3.5] — 2026-10-06

### Added
- `hw revive <project> <task> --run <id>` revives that run instead of the latest; an unknown id names the runs that exist, a run whose session is live in a pane is refused naming the pane, and the dry run says which run was chosen or defaulted.

### Changed
- `--keep-pane` is accepted under `--sdd gentle`. `hw next` re-tasks a gentle
  pane with ODD's per-task block built from the new brief (delivery, the RDD
  bullet, the deployed check) and records `deployed_check_t<N>` for it;
  `review: rdd` needs the first brief to have said so.
- The `deployed_check:` refusal names exactly the accepted forms (absent or
  empty, `required`, `out-of-scope — <why>`) with an example, and
  `BRIEF-TEMPLATE.md` says the same.
- `requires: subagents` under `--agent claude` no longer prints the
  opencode-only `OPENCODE_EXPERIMENTAL_BACKGROUND_SUBAGENTS` warning.
- A brief that declares `requires: browser`, `deployed_check: required` (or is a
  `--sdd gentle` task without an out-of-scope deployed check) no longer leaves
  the executor with the lane note "QA is staging-only" as the last word: the
  prompt adds that the brief overrides it. Every lane, launch and `hw next`.
- `review: rdd` is native. gentle-ai 4.0.0 runs its own tool-free reviewer in process on every `review capture-result --agent`, so the executor runs each returned operation unchanged: no lens subagent, no `--input`, no candidate bytes through a file. The relay plugin, `rdd-settings.json` and the SubagentStop log are gone.
- `gentle-ai-task` gives that reviewer the login it needs under a private HOME (claude on PATH, `CLAUDE_CONFIG_DIR`, `USER`, a link to the login keychain) and writes `rdd-log.jsonl` from each capture's own answer. A home provisioned before this change fails `hw gentle-home --check`: re-provision it.
- `hw status` moved out of `bin/hw` into `lib/hw/status.sh`, the second module of
  the split of `bin/hw` by command. Behaviour is unchanged.
- The native reviewer's login reaches it through one link: the login keychain file alone, inside a real Keychains directory, removed as soon as each `review capture-result` ends (success, failure or signal). The whole Keychains directory is no longer linked.

### Fixed
- `hw revive` of a `--sdd gentle` run keeps ODD: the system prompt, both
  plugins and both settings files are rebuilt from the current gentle-home
  (with the RDD half for `review: rdd`), and an incomplete home refuses,
  pointing at `hw gentle-home --check`.
- A `--sdd gentle` brief with `review: rdd` is no longer described as
  "RDD off" by the manifest or the launch info line: both say "RDD on (native)".
- A 118 KB lens-context no longer has to be relayed by hand into a subagent prompt, which an API safeguard cut twice without leaving a receipt.
- The keychain link of a task's private home survives concurrent captures: a reviewer group (four at once) shares one home, so the link is reference-counted by live capture pid under a `mkdir` lock, created on 0 to 1 and removed on 1 to 0, and a capture killed with `-9` is pruned by the next one instead of stranding the link.
- `hw gentle-home` refreshes the guard copy inside an already-complete home when `setup/guards/deny-gentle-real-home.py` changed, instead of reporting "nothing changed".

## [0.3.4] — 2026-10-06

### Added
- `--sdd gentle` is available in a second lane (`sdd_modes` in `projects.json`),
  on the same terms as in the first: Claude only, its own worktree, no `--keep-pane`.
- `review: rdd` in a `--sdd gentle` brief opts into native RDD, run against a local
  clone because gentle-ai keeps its review store inside the repository's `.git`.
  The reviewer roles ride as a plugin with their models pinned (judgment roles on
  opus, readability on sonnet), and a local SubagentStop hook appends one line per
  role run to `$HW_ARTIFACTS/rdd-log.jsonl`; telemetry stays off.

### Changed
- `hw done`'s cached close also covers `bash setup/verify-for-push` (a full
  verdict for the exact tree is a hit; a fast verdict never satisfies a full
  pin) and a tree that differs from a full-verdict tree only in lane
  documentation, recorded as `cached — green full verdict for tree <t> (<commit>);
  differs only in lane docs: <paths>`. The lane-doc rule is now one function,
  `docs_only_diff_covers` in `setup/hooks/suite-trigger-pattern.sh`, called by
  both `pre-push` and `hw`. Dirty, red and unreadable still run the command.
- `hw done` no longer re-runs a pinned verification it can already answer from
  disk: a clean task whose HEAD is the base recorded at dispatch records
  `skipped — no change since dispatch (<sha>)`, and a clean tree with a green
  `HW_TEST_GATE=fast bash setup/test-hw` (or full) verdict records
  `cached — green verdict for tree <sha> from <when>`. A dirty tree, a red or
  unreadable verdict or any other pinned command still runs as before;
  `HW_VERIFY_FRESH=1` forces the run.
- `--sdd gentle` runs gentle-ai 4.0.0 (was 3.7.0), pinned to the four checksums of
  the release's own `checksums.txt`, whose minisign signature was verified. Only the
  ODD protocol of the home's `CLAUDE.md` reaches the executor (`odd-block.md`): 4.0.0
  also installs a 45 KB orchestrator block and five hooks, and `hw gentle-home` now
  keeps the block out and removes the hooks from gentle-ai's own home.
- `hw gentle-home` proves telemetry off from the home's own state, not from the
  wrapper's environment, and gives gentle-ai a private engram port and data dir.
- `hw reap` and the removal `hw done` shares with it moved out of `bin/hw` into
  `lib/hw/reap.sh`, the first module of a split of `bin/hw` by command. Behaviour
  is unchanged. The installer now mirrors `lib/` beside `bin/`, and `lib` is a
  reserved lane name.

### Fixed
- `setup/hooks/pre-push` no longer dies (exit 127) in a worktree whose
  `suite-trigger-pattern.sh` predates `docs_only_init`: the lane-doc cover is
  then off (fail closed, the push needs its own verdict) and one stderr line
  says why. `hw`'s `_verify_docs_cover` treats such a lib as a miss.
- `hw gentle-home` copies its two guards into `<home>/guards/` and the settings run them from there. Provisioned from a task worktree, the settings named that worktree's `setup/guards/`, so the hooks dangled once it was removed.

## [0.3.3] — 2026-10-06

### Added
- An executor's prompt on the web lane now names its own QA target
  (`http://localhost:<HW_PORT_WEB>`), also after `hw next`, so QA no longer
  falls back to staging or to another worktree's server on :3001.
- `hw reap` frees `.next`/`.turbo` of kept worktrees idle past
  `retention.build_output_days`; it logs what it removes before removing it.

### Changed
- The release cut retries the e2e gate once and names both logs when it
  stays red.

### Fixed
- `hw reap` dumps a database with the `pg_dump` of the server's major
  version, names the open connections that block a drop, and counts a
  database that is already gone as dropped.
- A `HW_PORT_WEB` inherited from the caller's environment no longer leaks
  into a `--here` launch.

## [0.3.2] — 2026-10-05

### Added
- The OpenCode blocked-reason adapter reads `HW_RPC_TIMEOUT_MS` (default 2000) as how
  long it waits for one `herdr-rpc` call, so a loaded machine can be given more time
  without the adapter ever blocking a turn.
- Heavy runs take turns. The setup suite, the verification inside `hw done`,
  `hw suite` and the release cut each take one slot of a machine-wide gate
  (`bin/suite-gate`) before they start: `max(1, cpus/4)` at once, set with
  `HW_SUITE_SLOTS`. A run that waits says so once and never fails for the wait
  (`HW_SUITE_GATE_WAIT_MS`, default two hours, then it goes ahead without a slot).
  A slot held by a dead process is reclaimed, and the cut goes first without
  killing anyone. `hw status` shows the slots in use and who waits.
- `hw reap` retires the artifacts of a finished task: a work dir whose task
  reported (done, or blocked and closed), with nobody in it, becomes safe once
  every artifact is older than 30 days, and a backup (`*.tgz`, `*.tar.gz`,
  `*.tar`, or a name containing `backup`) once it is older than 60. A task that
  never reported, or has a live pane, is kept at any age. The dry run says
  «retention: 40d > 30d».
- The windows are `retention.artifact_retention_days` and
  `retention.backup_retention_days` in `projects.json` (0 disables a window).
  Every removal by retention appends a line to `.hw-reap-retention.log` under
  the brain: time, lane, path, task, age, size, reason.

### Changed
- An executor whose lane has no specialists is told so: "no specialists in this lane;
  ops-investigator / qa-tester are not available here". The line used to be omitted.
- The pre-commit test run now also runs a slow test that declares itself a golden
  (`# gate-reference:`) when a staged file is one it names. Until now such a
  golden (the dispatch output, the installer comparison) stayed stale until the
  full run after the merge; the executor's own verify already ran them.
- `setup/test-hw` lowers its parallel jobs, and says so, when the 1-minute load
  average starts above twice the cpu count (never below one; an explicit
  `HW_TEST_JOBS` is left alone).

### Fixed
- `hw status` reads a task closed by hand with `hw done` as `closed-unreported` even when it
  never ended a turn; it used to read `DIED-BEFORE-FIRST-TURN`, a death.
- A brief key written with capitals (`Kind: design`, `Boundary:`, `Deployed_Check:`) is
  now read by every reader of the frontmatter, not only the contract check. `Kind: design`
  used to give the task the sonnet default instead of opus.
- `hw next --brief` now delivers the brief's `authorizes:` block (and refuses an uncited or
  malformed one, like a first dispatch). A re-tasked executor used to work without the
  authorization its brief declared.
- `decisions` writes the worktree it is run in. Run through a PATH link to another
  checkout of the same repository, `archive` and `supersede --apply` used to
  rewrite that other checkout's files; they now use the current worktree and say
  which tree they used.
- `decisions supersede` no longer refuses a whole lane over one `Reverses` line it
  cannot read: it skips that entry with a warning that names it and moves the
  reversals that are unambiguous. `decisions check` lists the unreadable lines.
- `hw sweep` finds the runs under a lane's `.worktrees` directory. It asked `fd`,
  which skips the git-excluded `.hw/`, so a reported executor's tab there was
  never closed by `hw sweep --apply`.
- `HW_ARTIFACT_RETENTION_DAYS` and `HW_BACKUP_RETENTION_DAYS` are read as
  decimal days: `08` and `09` are eight and nine days (they used to fail as bad
  octal), and `00` disables the window like `0` (it used to be a 0-day window
  that made every finished task's artifacts safe to remove).
- A brief's `kind:` value is matched without regard to case: `Kind: Design`
  now runs opus like `kind: design`.
- `HW_RPC_TIMEOUT_MS` in the OpenCode adapter is floored and capped to what the
  runtime accepts; a fractional or huge value used to drop the publish silently.
- `setup/release/notes --refold` no longer dies with a traceback on a
  CHANGELOG whose last line is the version's heading with no final newline.

## [0.3.1] — 2026-10-05

### Added
- `hw status` prints one line per lane past its worktree count, its disk use or
  the `.next`/`.turbo` the last `hw reap` summed (`reap.max_worktrees`,
  `reap.max_disk_pct`, `reap.max_build_gb`; defaults 40, 85%, 30 GB), naming
  `hw reap <lane> --apply`, and one line for tasks that finished, never
  reported, and whose brainer pane is gone.
- A worktree `hw done` or `hw reap --apply` keeps for a git reason (dirty,
  unmerged, irreplaceable) sheds its git-ignored `.next` and `.turbo`, unless a
  live pane, process or lock is in it or it is outside the lane's worktree root.
- hw locks a worktree while its executor lives (`git worktree lock`) and
  `hw done` unlocks it; `hw reap` keeps a locked worktree.
- `hw reap` records the per-worktree databases hw provisioned, and `--apply`
  dumps and drops a recorded one whose worktree is gone.
- An executor may run `hw reap <lane>` (the survey, never `--apply`).
- A brief can carry `authorizes: <destination> :: <operation> :: <handle|none>`
  (one line per entry). `hw` validates the shape, refuses it without
  `requested_by:`, checks a named Keychain handle, shows it in the manifest and
  delivers it to the executor as a quoted block that authorizes only those
  destinations and operations.
- `hw done` now leaves a `closed-by-hand` mark in the task's state directory
  (when, which flag, whether a report existed). `hw status` shows such a task
  as `closed-unreported` instead of `finished, unreported`, so a task closed on
  purpose no longer looks like a dead one. Runs closed before the mark existed
  are reclassified when read, from the `verify_run` line only `hw done`
  writes; nothing is backfilled.
- A re-tasked chain row names the last task that did report (for example
  "task 3 reported, task 4 closed before reporting").
- `foreman-sh upgrade --brain DIR` (also `install.sh --upgrade`) installs the
  newest release with the flags the brain was installed with, runs `--check`
  and prints the release's "In short". `--to VERSION` installs that one, the way
  back; `--dry-run` says what it would do and changes nothing. The flags are
  recorded by every install in `DIR/.foreman/install.json` (never a secret): the
  install's own flags (bin dir, permissions, lane, repo, base). What a lane
  declares (vendor, model, operator, floor, request rule) is read from
  `projects.json` when `upgrade` runs, so a hand edit there is kept, never
  replayed back; a brain with no record is refused, naming the flags to pass once.
  `--to` a release older than `upgrade` is not supported: that release has no
  `upgrade` to be handed the brain.
- `hw status` says in one line when a newer release exists. It asks at most
  once a day, caches the answer in `DIR/.foreman/latest-release.json`, and says
  nothing offline or in a brain with no record.
- `hw status` shows each live executor's context size, with a prompt to prefer a
  fresh executor over `hw next` or a ruling once it passes 150k tokens, and
  the number of queued rulings with the age of the oldest. `hw receipt` shows
  the same context line for an open run.

### Changed
- A Claude executor launched without `--model` now runs sonnet, and a brief
  declaring `kind: design` runs opus; `--model` still wins. The manifest says
  where the model came from.
- The README's "Upgrading" section, INSTALL.md, the Homebrew caveats and each
  release's "Upgrading from" notes say `foreman-sh upgrade` instead of "run
  install.sh again with the same flags".
- Release notes open with a person-written "In short" summary
  (`setup/releases/highlights/VERSION.md`), which is what `upgrade` prints.
- The context read behind `hw next` and `hw status` is bounded in time, so a
  stuck pane cannot hang either command.

### Fixed
- A branch squash-merged through a GitHub PR, whose paths the base changed
  again since, read `unmerged` for good. A PR merged into the lane's base whose
  head contains the branch tip is now merge evidence; an open PR, a PR merged
  elsewhere, a failing or missing `gh`, or a non-GitHub origin is none. Such a
  branch is deleted with its worktree.
- The receipt of a re-tasked executor no longer copies the previous task's
  `report_*` tokens as if they were the current task's.

## [0.3.0] — 2026-10-05

### Added
- A brainer can now ask about an order that reads two ways: a turn ending in
  `Ambiguous: «<the operator's words>» — <reading A> / <reading B>` (or
  `Ambiguo:`) is no longer refused as a handback by `bin/hw-stop-hook.sh`.
  The line must quote words the operator actually wrote and name two
  readings, so a decision handed back as a question is still refused.

## [0.3.0-rc.2] — 2026-10-02

### Added
- `hw status` audits the always-loaded auto-memory indexes in one line: an
  index over its byte budget, a retired entry still listed, a `[[slug]]` in
  `decisions.md` that resolves nowhere. A clean store prints nothing.

### Changed
- `done-invoker --blocked` no longer closes the executor. The report is
  delivered as before, and the pane and its session stay open, waiting.
  `hw status` shows the task as `blocked-waiting`. A run launched with
  `--keep-pane` is kept by its chaining lease instead and is not marked
  waiting: its message says so, and names `hw next` and `hw done --blocked`.
- `hw ruling <pane>` on a task that reported `--blocked` resumes that task in
  the same session: the ruling is sent at once and the executor reports again
  with its own `done-invoker`, without `--retask`. A ruling to a task that
  reported done is still refused.
- `hw reap --apply` closes a blocked executor nobody answered within
  `HW_BLOCKED_WAIT_HOURS` (default 24) with `hw done --blocked`, in every
  lane's worktree root, including the one `hw sweep` leaves out, and so does
  `hw done --blocked` by hand: the turn that sent the blocked report is not
  counted as a turn after it. A turn that ends after that one still makes
  `hw done` refuse the pane. `hw sweep` keeps a waiting executor until its
  wait ends. A success report and an explicit `hw done` close as before.
- Under `--sdd gentle` the ask cap is 4 instead of 3, so approving the phase-1
  proposal no longer costs one of the three asks; other modes stay at 3.
- Claude executors now start with Claude Code's auto-memory off
  (`CLAUDE_CODE_DISABLE_AUTO_MEMORY=1`): a brainer's saved preferences no
  longer load into every executor; the brief carries what the task needs.
- `setup/release/notes VERSION` over a version `CHANGELOG.md` already has adds
  the new fragments to that section, each entry under its type (a missing type
  inserted in Keep a Changelog order), in `CHANGELOG.md` and in
  `RELEASE-NOTES.md`, instead of refusing and leaving the merge to be done by
  hand.

### Fixed
- `hw status` showed a delivered `--blocked` report as `reported-done`.
- An OpenCode prompt that ended in two `session.idle` events counted as two
  turns after a report, and `hw done` refused the pane for the second. The
  OpenCode adapter now tells `hw` whether the pane was given a message since
  its last idle, and a repeated idle counts nothing.
- `engram-label-proxy` sends the pane's label as `expected_project` on
  `mem_update`, which engram 3.0.0 requires, and refuses one naming another label.
- The brain guard refuses `H=$(command -v hw); $H …` with a message that says to
  call `hw` by its name or by its path, not through a variable.
- The full suite runs green again on Linux (container) and on WSL2: tests and
  harness pieces that assumed macOS were fixed (the suite image builds without
  Docker Desktop's credential store and carries zsh and herdr, a heartbeat age
  is read with GNU `stat` first, the per-test ceiling cuts on native Windows).
  Native Git Bash still fails four subjects in a full run (KNOWN-LIMITATIONS,
  L1b).

## [0.3.0-rc.1] — 2026-10-02

### Added
- `hw train add <lane> <task>` merges a task's branch into `train-<lane>`
  without touching a working tree or running pre-commit. A conflict in
  `setup/suite-data/test-budgets.json` is resolved key by key against the merge base; any
  other conflict stops the merge and names the file, the tasks on the train
  that touched it, and the incoming task that should resolve it.
- `hw train push <lane>` runs `setup/verify-for-push` on the train and moves
  `main` to it. Uncommitted edits in the checkout are kept; an edit the change
  does not apply on top of stops it before anything moves. It prints the
  `git push` commands and runs none of them.
- `hw train status <lane>` lists the tasks the train carries over `main`.
  Only a lane whose checkout is the brain repository has a train.
- `hw reap --apply` archives before it removes: a merged, clean worktree whose
  only ignored content is `.artifacts`, `qa-report`, `test-results` or
  `playwright-report` is copied to `archive/<lane>/<task>/` beside the work
  directory (`HW_ARCHIVE_ROOT`), the copy is compared with `diff -r`, and only
  then are the worktree and its branch removed. Such a worktree was kept
  forever before. On a lane with `db.provisioned` its database is dumped there
  with `pg_dump -Fc`, checked with `pg_restore -l`, and dropped.
- `hw reap --apply` deletes, with `git branch -d`, the lane's merged task
  branches that no worktree holds.
- The brainer's SessionStart hook lists the lane's tasks that finished and
  never reported, and starts `hw reap <lane> --apply` in the background with a
  time cap (`HW_BG_REAP_TIMEOUT`, 600s). It writes one line with what it
  removed and kept, shown at the next session start; a reap that fails or hits
  the cap is reported `FAILED` and stops there. Executor sessions and
  compactions do not run it; `HW_HOUSEKEEPING=0` turns it off.
- `setup/test-hw` cuts a subject that overruns its ceiling: its budget in
  `setup/suite-data/test-budgets.json` times `HW_TEST_TIMEOUT_FACTOR` (default 5), never
  under `HW_TEST_TIMEOUT_FLOOR` seconds (default 60, the whole ceiling of a
  subject with no budget). Only that subject's process group is killed; the
  run names it, with its time and ceiling, as red. `HW_TEST_TIMEOUT_FACTOR=0`
  turns it off.
- `setup/tests/650` drives `hw`'s live path against a private herdr server,
  with a shell standing in for the agent: dispatch, brief delivery, turn
  tokens, a report into the brainer pane, and `hw done` closing the tab. It
  skips, saying so, when herdr is not installed.
- The README documents every field of a lane in `projects.json`, with `brief_note` and an example, and `hw help lanes` summarizes them.

### Changed
- `hw done` waits (up to `HW_DONE_TURN_WAIT` seconds, default 60, with a progress
  line) for the turn that sent the report to end, then closes, instead of
  answering "NOT CLOSED YET, run it again". A turn that ends after the report, or
  the cap, still refuses; `--force` never waits.
- `hw done` reaps its own task after closing it, the same way: it removed
  nothing before and printed the commands instead.
- `tsconfig.tsbuildinfo` and `.astro` are regenerable: they no longer keep a
  merged worktree.
- `setup/verify-for-push` runs the full suite with `--keep-going`: a red
  no longer stops the run, every red is listed at the end, and the tree is
  still refused, so one run shows every problem instead of one per run.
- `setup/export/check` scans every file of the export, generated from the
  working tree with the new `setup/export/generate --worktree`, not only the
  overlay: a private term in an exported test now stops the fast gate instead
  of the cut. The export gate reads the export about three times faster.
- A branch's fast gate now runs every slow subject that declares
  `# gate-reference:` and names what the branch changed, past the touched
  budget: the reference-output tests for a change to `bin/hw`, and the
  installer's for one to `install.sh`.
- The per-test ceiling (`HW_TEST_TIMEOUT_FACTOR`) is spent in loaded seconds:
  with more load than cpus a wall second counts less, up to
  `HW_TEST_TIMEOUT_LOAD_MAX` (default 4) times less, so a healthy subject on a
  busy machine is no longer killed and a hung one still is.

## [0.2.0-rc.1] — 2026-10-01

### Added
- Skipping permission prompts is now a choice. `skip` stays the recommended
  default (Claude Code `--dangerously-skip-permissions`, OpenCode `--auto`,
  Codex keeps its own `approval_policy`); `ask` leaves the prompts on and pins
  Codex to `-a on-request`. Pick it per dispatch with `hw --permissions ask|skip`,
  per shell with `HW_PERMISSIONS`, or per machine with
  `install.sh --permissions ask|skip` (it writes `~/.config/hw/permissions`, and
  asks in a terminal). `brain` and a revived executor follow the same setting,
  and `hw`'s manifest has a `permissions` line saying which one applies and
  where it came from. A value that is not `ask` or `skip` is refused.
- A Homebrew formula: `brew install GenaroSalomone/tap/foreman-sh` installs
  foreman-sh with herdr, jq, rg, fd and sd, and links `foreman-sh`, which is
  `install.sh` with the same flags. Its hints name `foreman-sh`, and
  `--version` prints the packaged version.
- `install.sh --with-recommended` installs the missing required and recommended
  packages (herdr, jq, rg, fd, sd, Claude Code as a cask, engram, fzf). It runs
  one `brew install` per package and prints each command before running it.
  A failed install is named and the next one is still tried. With `--check` it
  prints the commands and runs none, and without Homebrew it installs nothing.
  Nothing is installed without the flag.
- When `brew` is on PATH and a required tool is missing, `--check` names
  `--with-recommended`.

### Changed
- `hw --help advanced` documents `--permissions`. The manifest's OpenCode
  `permissions` line moved into the common `permissions` line.
- The executor's prompt states `ask-invoker`'s limit (600 characters, 3 per
  task) and its rules drop shouted capitals for the reason behind them, after
  an audit against Anthropic's prompting guide for current Claude models.

### Fixed
- The OpenCode read-only guard now refuses OpenCode's own file tools (`write`,
  `edit`, `multiedit`, `patch`, `apply_patch`) when they would write inside a
  protected repository. Before, it judged `bash` only and left file tools to
  `permission.edit`, whose absolute-path denies OpenCode never matches for a
  file outside the worktree.
- `setup/check-machine` fails when an OpenCode agent grants `edit`, `write` or
  `bash` through the legacy `tools` map, which appends an allow-all after
  every `permission` deny for that agent.
- `curl … | bash` no longer ends in `curl: (23)`: `install.sh` drains the rest
  of the script it is read from, and only when stdin is not a terminal.
- `install-deps.sh` no longer stops after the first package when `brew` reads
  stdin (a cask prompt, a post-install): it reads its package list on its own
  file descriptor, so every package is installed or named.
- An invoker whose `project-spaces.sh` does not load, or whose `projects.json`
  is not valid JSON, says so on stderr instead of failing later without a cause.
- `setup/e2e-cheap-executors` retries `agent start` while a fresh herdr pane
  answers `agent_pane_busy`, instead of failing the run in its first second.

## [0.1.3] — 2026-10-01

### Added
- `install.sh` runs when piped from curl: it clones the last published `v*` tag
  into a temporary directory and continues from there with the same flags. A
  missing `git` or `curl`, or a repository with no published tag, stops it
  with exit 1. `--check` still writes nothing.
- Through a pipe, `install.sh` asks a new lane's questions on `/dev/tty`. With
  no terminal, or under `--check`, it prints one line naming the defaults it
  used and the flags that change them.
- `done-invoker` prints `reported — verifying before close: <command>` when it
  runs the brief's verification after the report is delivered.

### Changed
- `hw done --force` and the close after a `done-invoker --blocked` report skip
  the brief's verification and record `verify_run skipped` in the receipt.

### Fixed
- The Codex repository guard reads `apply_patch` calls: a patch whose file
  headers land in a protected tree is refused with exit 2, as a Bash write
  already was. Codex calls the guard for patches only once `~/.codex/hooks.json`
  has an `apply_patch` matcher for it; the installer does not set up Codex.

## [0.1.2] — 2026-09-30

### Added
- `bin/engram-label-proxy`: `hw` and `brain` start engram's MCP server through
  it, for Claude Code, OpenCode and Codex. A `mem_*` call whose `project` is
  not the lane's label is refused; a call without one gets the lane's label,
  taken from the working directory when the session has none; `mem_search`
  always runs across every project.
- `hw status` names observations saved under a label other than the lane's.

### Changed
- `setup/release/cut` runs the candidate, export, unclassified-file and leak
  checks before the test suites, so a manifest mistake stops the cut in
  seconds.

## [0.1.1] — 2026-09-30

### Fixed
- The repository guards (Python, JavaScript and Codex) unwrap nested `env`
  wrappers on a fixed work budget and refuse the command when it runs out,
  instead of taking time that grew with the cube of the nesting. A hook that
  timed out did not block.

## [0.1.0] — 2026-09-30

First stable release.

### Added
- `install.sh --check` names the answer to engram's allowlist question and
  lists the `PATH` export as an ordered step.
- One full test suite runs per machine at a time; a second one waits in a
  queue. The pre-commit hook runs only the subjects a commit touches
  (`setup/gate-select`).

### Changed
- README rewritten: requirements before the quickstart, a table of concepts,
  every command checked against `hw help all`, and "How it compares" dated
  and sourced to each project's own documentation. The "When not to use
  foreman" section is gone.
- `BRIEF-TEMPLATE.md` no longer carries a section written for one of the
  maintainer's own projects, and its closing step works without engram.
- `brain` waits for engram's server before registering a session, and the
  server starts without printing an error.
- An executor without Judgment Day reports it as "not installed (optional)",
  not as escalated.
- CI scales time budgets by 3 on a shared runner.

### Fixed
- The repository guards unwrap `env` and its options (`-u`, `-i`, `--chdir`,
  `-S`) before judging a command, and refuse a quoting trick that hid a write
  from the Python and JavaScript guards.
- Test 189 binds its stand-in without a reverse DNS lookup, which failed on
  the macOS CI runner.
- Test 54's mock no longer runs out a 2–3 second deadline under load.

## [0.1.0-rc.4] — 2026-09-30

Fourth pre-release, and the last candidate before 0.1.0. A report that did
not arrive is kept and redelivered instead of lost, a stuck or dead task shows
in `hw status`, an executor can run inside a kernel sandbox on macOS, and an
executor no longer holds the brainer's commands.

### Added
- `hw <lane> <task> --sandbox`, or `sandbox: true` in a brief: on macOS, a
  Claude Code executor runs inside a Seatbelt profile generated for that
  dispatch. It cannot write outside its work directory, `$HW_ARTIFACTS`, the
  temporary directories, its transcript and the engram store; every outbound
  unix socket but the system resolver's is cut (herdr, Docker, the
  ssh-agent); `~/.ssh`, `~/.config/gh` and `~/.docker` are unreadable.
  `done-invoker` and `ask-invoker` still work, through the run's outbox and a
  broker outside the sandbox. Opt-in; refused off macOS and for OpenCode and
  Codex; TCP stays open (`THREAT-MODEL.md`, `KNOWN-LIMITATIONS.md` L11).
- An outbox for reports. `done-invoker` keeps a copy of each report until the
  receiver admits it; `hw outbox` lists what never arrived, `hw outbox flush
  --to <pane>` redelivers it, `brain <lane>` redelivers on open, and `hw
  status` names what is waiting. A report whose delivery is uncertain is never
  resent on its own.
- `hw status` marks a working task that shows no sign of activity for
  `HW_STALE_MINUTES` (30) as `STALE`, naming what to look at, and a run that
  never reached its first turn as `DIED-BEFORE-FIRST-TURN` instead of hiding
  it.
- `hw log <lane> <task>`: the asks, challenges, rulings, answers and reports
  of one task, from a per-task `transcript.log`.
- Continuous integration: the fast gate on Linux and macOS, and on Windows
  under Git Bash without blocking, for every push to `main` and every pull
  request. `CONTRIBUTING.md`, `SECURITY.md`, issue templates (bug, feature,
  guard vector) and a pull-request template.
- README: "How it compares", every cell sourced, and "When not to use
  foreman".

### Changed
- `done-invoker` and `ask-invoker` exit 5 when delivery is uncertain (the
  send was cut off with the message in flight), with a message not to retry,
  instead of a generic 1. On herdr the receipt says the report was
  *admitted*; only the native routes say its delivery was proved.
- `hw done` refuses to close a task whose report never reached the brainer
  (`STRANDED`) and names how to redeliver it; `--force` discards it
  deliberately.
- An executor has an executor's commands only. Run from an executor, `hw`
  refuses `next`, `ruling`, `unstick`, `reap --apply`, `sweep --apply`,
  `preview`, `revive`, a dispatch and `done` on another task; the reverse
  guard lets an executor run `hw` only with its own verbs, and `channel-send`
  only toward its own brainer.
- The README and `KNOWN-LIMITATIONS.md` say exactly when engram and Judgment
  Day become mandatory (a task `hw` registered an engram session for; a brief
  that declares `boundary:`), and that the installer does not register the
  Codex guard.
- `THREAT-MODEL.md` covers injection: a product repository's own agent
  configuration, and a report's text arriving in the brainer's session.
- `hw help` lists `hw outbox`, `--sandbox` and the brief keys `sandbox:`,
  `requires-agents:` and `boundary:`.
- `install.sh --check` on Linux requires `sd`, `fd`, `rg` and Node 22.7 or
  newer, as the requirements always said, and names each one missing.
- The example `projects.json` and `guards.json`, the README and `INSTALL.md`
  put task worktrees in `~/work`, beside the brain, where the installer puts
  them.
- `install.sh`, run again over an existing brain, adds the executor's
  `bin/hw` line to `setup/suite-data/brain-guard-programs.txt` when it has none, and
  keeps every other line (`RELEASE-NOTES.md`, "Upgrading").

### Fixed
- The brainer's guard let through a `find` whose write action (`-delete`,
  `-exec`) came after a backslash-newline, read the quoted words of an `eval`
  as data rather than code, and let a quote inside a comment pair with one on
  the next line and hide the command between them. All three are refused, in
  the Python, JavaScript and Codex guards alike.
- The brainer's guard reads `env --unset`/`-u`, `-i`, `--chdir` and
  `-S`/`--split-string` as `env` does, so the command behind them is judged.
- The Codex hook exits 2, a refusal, when it crashes while deciding; it
  exited 1, which Codex treats as a non-blocking error.
- The OpenCode plugins refuse a tool call whose arguments are not an object.

## [0.1.0-rc.3] — 2026-09-30

Third pre-release. It fixes an installer layout in which no product executor
could run, and makes the brainer's guard read the shell.

### Fixed
- The installer put task worktrees under `<brain>/work`, inside the brain,
  where the reverse guard refused every command a product executor ran in its
  worktree. `work` now goes beside the brain; `install.sh`, `install.sh
  --check` and `hw` refuse a guarded lane whose work directory is inside the
  brain and print how to move it. An existing installation also has to run
  `install.sh --lane` again for each lane, so the guards protect the new
  work directory (`RELEASE-NOTES.md`, "Upgrading").
- The brainer's guard (Claude Code, OpenCode, Codex) let through a relative
  path (`rm -rf ../myapp/src`, `git -C ../myapp …`), a redirect after
  `cd <repo> &&`, a shell-local variable in a write target, globs, brace
  expansions, `find -delete`/`-exec` and `fd -x`. It now segments each command,
  tracks the directory each one runs in, expands its variables and braces,
  reads literal `sh -c` and `eval` bodies, and treats `find`/`fd` actions as
  writes. Same verdicts in all three guards.
- In the Python guards (the Claude Code hooks and the Codex hook), a payload
  that is not an object, or a shell call whose input is not an object, crashed
  the hook (a non-blocking error to the agent); it is now refused. Claude Code's reverse guard exited 127 without `python3`, which is
  not a refusal; it now refuses.
- `hw` without a terminal waited on an interactive picker; it now prints its
  usage and exits 2.

### Added
- `THREAT-MODEL.md`: what the guards stop, what they do not, and what the
  harness assumes.
- `install.sh --with-judgment-day` installs Judgment Day into Claude Code's
  configuration; idempotent, and it refuses rather than overwrites a file it
  did not write.
- `hw help <topic>` (`dispatch`, `flags`, `commands`, `exit-codes`,
  `recovery`, `advanced`, `all`), and `--version` on `hw`, `brain` and
  `install.sh`.

### Changed
- `install.sh --check` checks everything in one pass, lists the fixes in the
  order they must be done, and ends with one `Next step:`.
- `hw --help` is one page on standard output; `brain --help` works.
- Color is used only when output is a terminal, and never with `NO_COLOR`.
- The quickstart in `README.md`, `INSTALL.md` and `examples/demo/` runs as
  written.

## [0.1.0-rc.2] — 2026-09-29

Second pre-release. It closes a write-guard gap found after rc.1 and ships
Judgment Day.

### Fixed
- Write guards on macOS: a path that spells a protected repository with
  different letter case (`~/Code/MyApp` for `~/code/myapp`) reached the
  repository, because APFS folds case and the guard compared text. The Python
  guard (Claude Code, Codex) and the JavaScript guard (OpenCode) now compare a
  path's filesystem identity, device and inode, against each protected root.
- The OpenCode guard follows a symlink whose target does not exist yet, with
  the Python guard's verdict; before, a write through such a link into a
  protected repository was allowed. Measured on macOS, on Linux (Ubuntu 24.04
  under WSL2) and on Windows under Git Bash, before the case-variant change
  above; the guards as shipped are measured on macOS only (see
  `KNOWN-LIMITATIONS.md`, L1b).

### Added
- Judgment Day (`_skills/judgment-day/`, agents in `_agents/`): a blind review
  by two judges before a diff counts as finished. Not installed by default;
  activation is in `INSTALL.md`.
- A Codex executor's brief states the executor rules Codex cannot load from a
  file (secrets, credential handles, closing the browser, where artifacts go).

### Changed
- Every release candidate is run once end to end before it is published: a
  real herdr server, a real Claude Code executor and a real OpenCode executor
  asking, challenging and reporting through the return channel.

## [0.1.0-rc.1] — 2026-09-29

First public pre-release. It is a snapshot of a harness that has been used
day to day on real repositories; the history that produced it is not part of
this repository.

### Added
- `hw`: one command that gives each task its own git worktree, its own terminal
  tab and its own agent session, from a brief in Markdown. `--dry-run` prints
  the whole dispatch, each field marked chosen or defaulted.
- `brain`: opens the long-lived planning session for a lane.
- Return channel: `done-invoker`, `ask-invoker` and `channel-send`. An executor
  reports, asks or is redirected without anyone polling its pane.
- Write guards for Claude Code, OpenCode and Codex that refuse a brainer's
  writes into its lane's repository, plus a reverse guard that refuses a
  product-lane executor's writes into the brain.
- `install.sh`: builds a brain of your own, one lane per repository, links the
  commands, merges one Stop hook, and refuses rather than overwrites when
  configuration collides. Idempotent. `--check` writes nothing.
- Lanes are configuration (`projects.json`, `guards.json`, per-lane build
  script), not code paths in `bin/`.
- A hermetic test suite (`setup/test-hw`, `setup/test-channel-send`) with a fast
  gate, runtime budgets and mutation coverage.
- `examples/demo/`: a lane to try the install on a throwaway repository.
- MIT license.

### Known limitations
See [`KNOWN-LIMITATIONS.md`](docs/KNOWN-LIMITATIONS.md). The ones that decide whether
this fits you: herdr only; Linux and native Windows (Git Bash) are measured
by the suite but not yet on a live herdr and agent, and WSL2 is the proven way
on Windows; Codex is not set up by the installer and
its write tool is unguarded; OpenCode background subagents are experimental.

[2.8.1]: https://github.com/GenaroSalomone/foreman/compare/v2.8.0...v2.8.1
[2.8.0]: https://github.com/GenaroSalomone/foreman/compare/v2.7.0...v2.8.0
[2.7.0]: https://github.com/GenaroSalomone/foreman/compare/v2.6.2...v2.7.0
[2.6.2]: https://github.com/GenaroSalomone/foreman/compare/v2.6.1...v2.6.2
[2.6.1]: https://github.com/GenaroSalomone/foreman/compare/v2.6.0...v2.6.1
[2.6.0]: https://github.com/GenaroSalomone/foreman/compare/v2.5.0...v2.6.0
[2.5.0]: https://github.com/GenaroSalomone/foreman/compare/v2.4.0...v2.5.0
[2.4.0]: https://github.com/GenaroSalomone/foreman/compare/v2.3.0...v2.4.0
[2.3.0]: https://github.com/GenaroSalomone/foreman/compare/v2.2.0...v2.3.0
[2.2.0]: https://github.com/GenaroSalomone/foreman/compare/v2.1.0...v2.2.0
[2.1.0]: https://github.com/GenaroSalomone/foreman/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/GenaroSalomone/foreman/compare/v1.8.0-rc.1...v2.0.0
[1.8.0-rc.1]: https://github.com/GenaroSalomone/foreman/compare/v1.7.1...v1.8.0-rc.1
[1.7.1]: https://github.com/GenaroSalomone/foreman/compare/v1.7.0...v1.7.1
[1.7.0]: https://github.com/GenaroSalomone/foreman/compare/v1.6.0...v1.7.0
[1.7.0-rc.2]: https://github.com/GenaroSalomone/foreman/compare/v1.7.0-rc.1...v1.7.0-rc.2
[1.6.0]: https://github.com/GenaroSalomone/foreman/compare/v1.5.0...v1.6.0
[1.6.0-rc.3]: https://github.com/GenaroSalomone/foreman/compare/v1.6.0-rc.2...v1.6.0-rc.3
[1.6.0-rc.2]: https://github.com/GenaroSalomone/foreman/compare/v1.6.0-rc.1...v1.6.0-rc.2
[1.6.0-rc.1]: https://github.com/GenaroSalomone/foreman/compare/v1.5.0...v1.6.0-rc.1
[1.5.0]: https://github.com/GenaroSalomone/foreman/compare/v1.4.0...v1.5.0
[1.5.0-rc.3]: https://github.com/GenaroSalomone/foreman/compare/v1.5.0-rc.2...v1.5.0-rc.3
[1.5.0-rc.2]: https://github.com/GenaroSalomone/foreman/compare/v1.5.0-rc.1...v1.5.0-rc.2
[1.5.0-rc.1]: https://github.com/GenaroSalomone/foreman/compare/v1.4.0...v1.5.0-rc.1
[1.4.0]: https://github.com/GenaroSalomone/foreman/compare/v1.3.0...v1.4.0
