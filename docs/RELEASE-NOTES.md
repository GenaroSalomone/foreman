# foreman 1.4.0

foreman 1.4.0 adds a third executor, and cleanup that no longer loses work or leaves containers behind.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Antigravity runs as an executor.** `--agent antigravity` starts the Antigravity CLI beside Claude Code and pi; [KNOWN-LIMITATIONS L4](KNOWN-LIMITATIONS.md) lists what it does not support.
- **A task's Docker containers end with it.** `hw done` and `hw reap --apply` remove the containers, volumes and networks a task created, and `hw status` names the ones left over.
- **Cleanup never deletes what it cannot see.** `hw reap` keeps directories it could not read, and its dry run lists exactly what `--apply` removes.
- **Messages arrive once.** `hw next`, `hw ruling` and the invokers no longer resend a task or report that already arrived.
- **The guards catch more spellings.** Wrapped and scripted commands no longer slip past the repository-write and process guards.

## Upgrade notes

- Replace `--no-reuse-check` with `--fresh`; the old spelling is now refused as an unknown option.
- Replace `review: rdd` in briefs with `review: judgment-day`; a brief naming `rdd` is now refused.
- Drop `--run <id>` from `hw next`; it re-tasks the pane's newest run, and `--run` is refused as an unknown option.
- Delete any `HW_IMPL`, `HW_IMPL_<TOOL>` or `~/.config/hw/impl` setting: nothing reads it now, and it no longer prints a reminder.

## What changed

128 changes since 1.3.0.

### Added

<details>
<summary>19 additions</summary>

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
  defines each word once ([TUTORIAL](TUTORIAL.md), [HOW-TO](HOW-TO.md), [CONCEPTS](CONCEPTS.md#glossary)).
- Known limitations L5 to L8: one brain per user, no ignored files in a worktree, first-run screens matched by text, and
  your repository's own hooks ([KNOWN-LIMITATIONS](KNOWN-LIMITATIONS.md)).
- The release notes carry a "Measured" table of the process metrics that moved since the cycle's baseline, when both runs are saved.
- A website: a landing page, getting started, the concepts and a FAQ.
- `setup/heavy` writes `frozen=SECONDS` at the end of each `heavy.log` line: the total time the memory guard kept that run frozen (0 when never).
- `brain <lane> --agent pi` opens a pi brainer on the herdr app, under the lane's Claude guards, ledger and handback refusal; `--resume` and `brain relaunch` resume it. `--agent antigravity` is refused: no brainer measured on agy yet.
- The website has a page for every doc, the changelog and the brief templates included, so nothing on it sends you to GitHub to read one. Each release renders them from its own Markdown.

</details>

### Changed

<details>
<summary>22 changes</summary>

- `install.sh --check`, `init` and `--with-recommended` need herdr, git and one supported agent (Claude Code, pi or Antigravity), not Claude Code; the Claude account steps run only with Claude Code installed ([INSTALL](INSTALL.md)).
- `hw --report-to` is refused when an agent session runs it (an executor, or a brainer pane): it is a human's override of where reports go, and nothing is built.
- A brief's `model:` is now the model `hw` launches when `--model` is not typed (the manifest shows `(brief)`), instead of only being checked against whatever `hw` resolved. A lane floor still applies and `--model` still wins.
- The consultant default (`kind: design` + `asked: investigate`, no model named) is now opus, not fable. `hw` never picks fable by itself: it runs only when `--model fable` is typed or the brief declares `model: fable`.
- The help uses one word per meaning: `YOUR LANES`, `RESULTS` for what `hw wait` reports, "review tier" and "top model tier". `hw review` is listed with the other commands, and `--agent` takes a `<name>`.
- `hw review --dry-run` prints its row as `review tier`.
- The installation guide covers installation only: usage moved to the how-to guide, and its upgrade text has its own
  heading ([INSTALL](INSTALL.md#upgrading)).
- The demo brief uses the template's headings, Goal and Limits.
- The reference lists every command, flag and exit code exactly as the help prints it, plus tables of brief fields, environment variables and what an executor's environment holds. ([REFERENCE](REFERENCE.md#commands))
- A brief's `effort:` is now the level `hw` launches when `--effort` is not typed (the manifest shows `(brief)`); a `--effort` that differs is still refused ([REFERENCE](REFERENCE.md#brief-fields)).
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

</details>

### Removed
- `hw help all` no longer lists `hw consent` or its verdict codes: the command never existed.
- `hw shadow` no longer has its own "removed in 0.6.0" refusal; it is handled like any other unknown word.
- The "Frameworks" sections of REFERENCE and INSTALL are deleted: they described features that are gone.
- `done-invoker --done`, which did nothing.
- `HW_IMPL`, `HW_IMPL_<TOOL>` and `~/.config/hw/impl` are no longer read; a stray `HW_IMPL=bash` no longer refuses a push or a cut.

### Fixed

<details>
<summary>68 fixes</summary>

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
- The tutorial now says the reviewer's report is free-form and the verdict is the first line of `review.md`, and explains why step 11 fast-forwards where `hw done` printed `--no-ff` ([TUTORIAL](TUTORIAL.md#11-merge-and-clean-up)).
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

</details>

### Security

<details>
<summary>14 security fixes</summary>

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

</details>

19 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.3.0...v1.4.0)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#140--2026-11-30) · [Compare v1.3.0…v1.4.0](https://github.com/GenaroSalomone/foreman/compare/v1.3.0...v1.4.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
