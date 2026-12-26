# foreman 2.5.0

foreman 2.5.0 runs on one program: `hw`, the installer, the hooks and `setup/heavy` are now Go, and most of the Bash they replaced is gone.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **One binary.** `brain`, `hw` and the other commands of `bin/` are the same program, `hw-core`. They keep their names, flags and output.
- **The installer is Go too.** `install.sh` only gets the release and hands over. A download with a wrong checksum stops the install.
- **Clean-up touches only what it can prove is its own.** `hw reap --apply` keeps any loose folder with no valid record that `hw` dispatched a task there.
- **No executor waits on a permission prompt.** A Claude executor is refused at once and told to go on another way, and `hw status` shows a pane that is blocked on one.
- **Corrections reach a working Pi executor.** `hw ruling` delivers after the tool in flight or at the end of the turn, once.
- **Fewer false alarms.** `setup/heavy` no longer calls a run hung while it keeps starting new processes, nor dead because one `ps` failed.

## Upgrade notes

- From a version under 2.0, upgrade to 2.4.0 first.
- In a source checkout, run `setup/build-core --native` once: the commands of `bin/` need the built binary to start.
- On the upgrade that turns `bin/` into links, a call starting at that instant may fail once, loudly (`cannot execute binary file`, non-zero exit): run it again. Later upgrades do not.

## What changed

41 changes since 2.4.0.

### Changed

<details>
<summary>23 changes</summary>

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

</details>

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

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#250--2026-12-26) · [Compare v2.4.0…v2.5.0](https://github.com/GenaroSalomone/foreman/compare/v2.4.0...v2.5.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
