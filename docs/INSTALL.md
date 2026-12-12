# Installing a brain of your own

One command builds a brain for your own repositories: a brainer that plans and
cannot write into your repository, and `hw`, which gives each task its own
executor in its own worktree that reports back with `done-invoker`.

This page is installation only. To run your first task, follow [TUTORIAL.md](TUTORIAL.md); to do something with foreman afterwards, [HOW-TO.md](HOW-TO.md).

## Prerequisites

On macOS, first install [Homebrew](https://brew.sh), which needs Apple's Command Line
Tools (its installer asks for them, so one command covers both; skip it if
`brew --version` already answers). It then prints two `eval "$(…/brew shellenv)"`
lines for your shell profile: add them and open a new terminal.

```sh
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"
```

- macOS, or Linux (Debian/Ubuntu-class, bash 5; Linux works, not verified per release, see
  `KNOWN-LIMITATIONS.md` L1). Windows is not supported.
- `git` with `user.name` and `user.email` set (a dispatch commits as you; an unset identity can fail it), `python3`, which on macOS comes with git's Command Line Tools (the pi executor's adapter runs its write guard with `/usr/bin/python3`, an absolute path so a `PATH` entry cannot stand in for it: without one there, every pi tool call is refused).
  On Linux, also Node 22.7 or newer (the pi executor's adapter, `setup/pi/hw-executor.ts`, and the guard's conformance drivers run on it; the guard's decision itself is Python).
- [herdr](https://herdr.dev), running.
- one supported agent of your choice: [Claude Code](https://claude.com/claude-code), [pi](https://github.com/earendil-works/pi) or the Antigravity CLI (`agy`). foreman needs herdr and git, plus one supported agent of your choice (Claude Code, pi or Antigravity). The brainer runs on Claude Code today. With Claude Code, with it, herdr needs its integration (`herdr integration install claude`) and its first run finished (below). `--check` passes when at least one of the three is on PATH and says which it found.
- recommended: `engram` (memory, see [Memory](#memory-engram)); optional: `fzf` (the picker behind a bare `hw`)
- `hw-core`, the Go binary that runs `hw`, `brain`, `channel-send` and the invokers (see [What it installs](#what-it-installs)),
  comes prebuilt with a release (Homebrew, `curl | bash`, `upgrade`): no Go needed. [Go](https://go.dev/dl) 1.22 or newer
  only for a source checkout that carries no prebuilt for your system
- optional: the Bitwarden CLI (`npm i -g @bitwarden/cli`), only for a brief that declares `secrets:`
  (see [Bitwarden](#bitwarden))

Every version floor above (herdr, Claude Code, Node and engram)
is one row of `lib/hw/deps.conf`. `--check` prints each installed version against its floor and
refuses one below it with the command to update it; `hw preflight --json -- <dispatch>` does the
same for the tools that dispatch uses (rule `dep-floor`). A tool that is not installed is reported
where it is needed, as before. The installed versions are remembered in `~/.cache/hw/deps`.

`./install.sh --brain ~/brain --check` evaluates all of it in one pass and
writes nothing. It names anything missing with its install command, then lists
the fixes in the order they must be done (tools, Claude Code's first run,
herdr's integrations, engram, a lane) and ends with one line, `Next step: …`.
Run it again after each fix.

## Quick start: `foreman-setup init`

One command takes a fresh install to a first dispatch:

```sh
foreman-setup init             # from a checkout: ./install.sh init
foreman-setup init --dry-run   # prints the plan and changes nothing
foreman-setup init --yes       # answers its questions yes
```

It checks `git`, `python3`, `herdr` and `claude`: a missing
one is named with its install command. With Homebrew on PATH `init` then asks
whether to install what Homebrew carries (`--with-recommended`, below; `--yes`
answers yes) and checks again in the same run, so a machine without `claude` needs
one `init`, not `init`, `--with-recommended`, `init`. Without that answer, or if
something is still missing, it stops having written nothing and prints one line to
copy: `foreman-setup --with-recommended && foreman-setup init`. It then offers herdr's
Claude integration and `engram setup claude-code` (it asks first, and `--yes` answers
for you), builds `~/brain` with a `demo` lane over a toy repository at `~/code/toy`
(`--lane NAME --repo PATH` for your own), copies a sample brief to
`~/brain/demo/briefs/hello.md` and ends with `hw demo hello … --dry-run`. Claude
Code's first run and your PATH stay yours: `init` names them. A source checkout with no prebuilt `hw-core` and no Go toolchain
(1.22 or newer) refuses before writing anything, naming https://go.dev/dl. A second run changes
nothing and says so. `--brain DIR` and `--bin-dir DIR` move what it writes.

## Installing the dependencies: `--with-recommended`

`install.sh --with-recommended` installs what is missing, required and
recommended, through Homebrew: one `brew install` per package, each printed
before it runs. A failed one is named and the rest are still tried. It exits 0
only when nothing is left missing.

| Package | Kind | Command it runs |
|---|---|---|
| herdr | required | `brew install herdr` |
| Claude Code | required | `brew install --cask claude-code@latest` (macOS; see below) |
| engram | recommended | `brew install gentleman-programming/tap/engram` |
| fzf | recommended | `brew install fzf` |

What Homebrew does not install here is named with its own method and never
run: `git` and `python3` (`xcode-select --install` on macOS, your distribution's
packages on Linux), and Claude Code on Linux (https://claude.com/claude-code).
Without Homebrew it installs nothing, names https://brew.sh and exits 1. On
Linux the list also has Node (`brew install node`).

Claude Code is the `claude-code@latest` cask on purpose: measured on a clean macOS
VM, the `claude-code` cask (stable channel) was 2.1.287, below the 2.1.289 floor
(`lib/hw/deps.conf`), so `install.sh` refused a machine `--with-recommended` had just
set up. `claude update` does nothing for a Homebrew install (it prints a tip), so the update
command `--check` and `hw preflight` print for Claude Code is detected from where the binary
lives, not assumed: the `claude-code@latest` cask gets `brew upgrade --cask claude-code@latest`,
the stable cask gets `brew uninstall --cask claude-code && brew install --cask claude-code@latest`,
and any other install (the native installer) gets `claude update`. Measured on a clean macOS VM:
the stable cask (2.1.287) refused by `--check` with the second command, which then
installed 2.1.296 in 18 s.

`foreman-setup init` offers Homebrew only for what Homebrew carries. If only `git` or `python3`
is missing it names `xcode-select --install` (Apple's Command Line Tools) and sends you
to nothing else. A `git` or `python3` that does not run counts as missing: on a Mac without
the Command Line Tools, `/usr/bin/git` and `/usr/bin/python3` exist as shims that print
"No developer tools were found" and exit 1 (`--check` and `init` both say so, measured on a clean macOS VM).

It installs packages and configures nothing. Claude Code's first run,
`herdr integration install claude` and `engram setup claude-code` stay yours;
`--check` names them.

```sh
./install.sh --with-recommended --check   # prints the commands, runs none
./install.sh --with-recommended           # runs them
```

With `--brain` it continues into the install once the packages are done. With
`--check` it runs nothing. When `brew` is on your PATH and a required tool is
missing, `--check` points at this flag.

## Claude Code's first run is yours

Once per account, Claude Code shows a welcome (theme, then login) and, the
first time it runs in Bypass Permissions mode, a warning you have to accept.
Every brainer and executor runs in that mode, so each of them would stop on
those screens. Only you can answer them, and the installer never answers them
for you. Do it once, in a terminal, before the first `brain`:

```sh
claude --dangerously-skip-permissions   # finish the welcome and login, accept the warning, /exit
```

`claude auth login` alone is not enough: it logs you in but does not finish
the welcome, so the next interactive `claude` shows it again. With
`CLAUDE_CONFIG_DIR` set, run it with that variable set. The installer checks
all three (welcome, login, warning) and prints this command when one is
missing. So do `hw`'s dry run and `brain`.

Other first-run screens are handled for you. `brain` and `hw` mark their
folders trusted. An executor answers the fullscreen-renderer offer with "Not
now", which changes nothing. The brainer is yours to answer: on Claude Code's
first start it may stop on that same offer; press `Esc`, and `brain` says when
it is waiting on it. Any other screen an executor stops on is named
in `hw`'s error, never answered.

## `~/.local/bin` on your PATH

`hw`, `brain` and the invokers are linked into `~/.local/bin` (or `--bin-dir`).
If that directory is not on your `PATH` they are not found and `brain demo`
fails. The installer warns and `--check` lists the fix: add
`export PATH="$HOME/.local/bin:$PATH"` to your shell profile, open a new
terminal and restart herdr, so its panes inherit it.

## The command

On macOS, the Homebrew formula is the shortest way. It installs foreman
with herdr, and links `foreman-setup`, which is this
`install.sh` with the same flags:

```sh
brew install GenaroSalomone/tap/foreman
foreman-setup --brain ~/brain --lane myapp --repo ~/code/myapp
```

Claude Code is a cask, so the formula cannot depend on it: `foreman-setup --with-recommended`
installs it (above). Nothing is installed unless you ask for it with that flag, and
`foreman-setup --with-recommended --check` prints the commands without running them.

The installer never writes inside your repositories and never reads a credential.

Without Homebrew, it is one line on a machine without the repository. It clones the latest published
release tag into a temporary directory, runs that `install.sh` with your
arguments and removes the directory (`git` and `curl` are required):

```sh
curl -fsSL https://raw.githubusercontent.com/GenaroSalomone/foreman/main/install.sh | bash -s -- --brain ~/brain --lane myapp --repo ~/code/myapp
```

Or from a checkout, as the README's Quickstart shows:

```sh
./install.sh --brain ~/brain --lane myapp --repo ~/code/myapp
```

Run it again with another `--lane`/`--repo` to add a lane. Running the same
command twice changes nothing.

## What it asks

In a terminal, a **new** lane is asked three things it would otherwise leave
generic. Each shows its default, and Enter keeps it:

| Option | Asked as | Where it lands | Default |
|---|---|---|---|
| `--operator NAME` | your name, as `hw`'s messages say it | `projects.json` `operator` | "the operator" |
| `--min-model haiku\|sonnet\|opus\|none` | lowest Claude model tier its executors may run without `--below-floor-why` | the lane's `model_floor` | none |
| `--requested-by required\|warn\|none` | whether every brief must cite the request it answers (`requested_by:`) | the lane's `requested_by` | none |

Give an option and it is not asked. Without a terminal (a script, CI, a pipe)
nothing is asked and the result is exactly what the installer made before
these options existed. A lane that already exists is never asked again and
keeps its row; naming a different value for it is refused, and so is a
different `--operator` over one already in `projects.json`. There is no
per-lane default `--effort`: `hw` takes `--effort` per dispatch only.

## Permissions: skip (recommended) or ask

`hw` and `brain` launch agents with their permission prompts skipped: Claude
Code with `--dangerously-skip-permissions`. That is **recommended** because
an executor runs unattended, and it is a choice, not a requirement:

```sh
./install.sh --brain ~/brain --permissions ask   # or skip
hw <lane> <task> --permissions ask               # one dispatch
HW_PERMISSIONS=ask hw <lane> <task>              # one shell
```

The first form writes `~/.config/hw/permissions` (under `$XDG_CONFIG_HOME`),
one word. In a terminal the installer asks once when nothing is set; with no
terminal, a pipe, or `--check`, it asks nothing and writes nothing. The order
is the flag, then `HW_PERMISSIONS`, then that file, then `skip`, and the
manifest's `permissions` line shows which one won. Anything other than `ask`
or `skip` is refused. With `ask`, an unattended executor waits on its prompts until a person answers them in its pane; `hw` has no detector for that dialog.

The cost of `ask`: Claude Code then stops on every prompt, and
`hw` cannot answer it or detect it. A running pane keeps
what it launched with. The Bypass Permissions warning in "first run" above
matters only for `skip`.

## Your own files in the bin directory

Every link the installer writes (`hw`, `brain`, `done-invoker`, `ask-invoker`,
`channel-send` and `decisions`) is
checked before anything is written. A file or directory of yours under one of
those names, or a link that points elsewhere, stops the run naming the path,
and so does a `--bin-dir` that cannot be a directory. Nothing is overwritten.

## Optional pieces

None of these is needed to dispatch a task. Each is one install step.

### Memory (engram)

engram is recommended, not required, and becomes mandatory only per task: when
`hw` registered an engram session for an executor (receipt `engram_session` is
an `hw-…` id), `done-invoker` refuses a completion that names no stored
observation as `#<id>`. With no registered session, or with `--blocked`, it
asks for none. Without engram foreman runs and each
report still reaches the brainer's session, but nothing is saved to memory:
later sessions start cold. For reports to reach memory, Claude Code needs an
`engram` server (`brew install gentleman-programming/tap/engram`, or engram's
[installation guide](https://github.com/Gentleman-Programming/engram/blob/main/docs/INSTALLATION.md)).
The installer checks for one (a `mcpServers.engram` entry or an enabled engram
plugin) and, when it is missing, prints:

```sh
engram setup claude-code
```

engram asks `Add to allowlist? (y/N)`: answer `y`. It lists only engram's own
memory tools in Claude Code's permissions, so saving to memory never stops to ask.

`brain` also needs `engram serve` running (`127.0.0.1:7437`) to register its memory session; without it
it warns `engram session NOT registered`. Nothing in this release starts it after a reboot: on macOS a user
LaunchAgent with `RunAtLoad` does it, and it should start `engram serve` only when
`curl -fsS http://127.0.0.1:7437/health` does not answer (a second serve on the same store is what that check
avoids), without `KeepAlive`, its output in `~/.cache/hw/engram-serve.log`. You write and load that one yourself
(`launchctl bootstrap gui/$(id -u) <plist>`).

It does not run that itself. That command writes your Claude Code config by
engram's own rules, which falls outside what this installer says it writes,
and it would add a second registration where the plugin already provides one.

How to keep the memory honest: [HOW-TO.md](HOW-TO.md#keep-the-memory-honest).

### Judgment Day

Nothing requires it, with one exception: a brief that declares `boundary:` is
not accepted as done without an `APPROVED` design judgment, which needs this
skill.

Judgment Day is a blind review by two judges of a diff before it counts as
finished: both read the same target, neither sees the other's findings, and only
a severe defect both confirm is fixed, in at most two rounds. It ships in
`_skills/judgment-day/` with its three agents in `_agents/`, derived from Gentle
AI: the skill under the Apache License 2.0, the agents under the MIT License
(`_skills/judgment-day/LICENSE`, `LICENSE-MIT` and `NOTICE`). To activate it for
Claude Code:

```sh
./install.sh --brain ~/brain --with-judgment-day
```

It copies the skill into `$CLAUDE_CONFIG_DIR/skills/judgment-day/` and the
three agents into `$CLAUDE_CONFIG_DIR/agents/` (`~/.claude/` when unset), and
does nothing else with them. It is idempotent: a second run changes no file,
and a newer checkout updates the copies an earlier run made. It has the same
collision rule as the links: a file of yours under one of those names, one that
differs from this checkout's copy and that no earlier run made, or a symlink
that points anywhere but at an identical copy (one that does is left alone and
never written through), stops the run naming the path before anything is
written. `--check` says on one line whether Judgment Day is active, and with
`--with-judgment-day` also reports any collision.

Then ask a session for "judgment day" over a diff. The judges use engram to
recall context when it is registered (see [Memory](#memory-engram)).

How a build's review works: [CONCEPTS.md](CONCEPTS.md#why-every-build-is-reviewed). How to ask for one: [HOW-TO.md](HOW-TO.md#review-a-build).

### Review plugins

A brief can load third-party code-quality plugins into one executor with `plugins:` (how: [HOW-TO.md](HOW-TO.md#use-review-plugins-on-one-executor)).

**Installing them is an optional step, off by default.** The plugins are pinned copies (the upstream sha, a sha256
manifest and the license are in each, checked offline). Installing them only copies them, after checking
every file against its manifest, into `<brain>/plugins/`, where a brief that declares `plugins:` can
find them; nothing is written to `~/.claude` or `~/.pi` and nothing becomes active by itself. Without
the step, a brief with `plugins:` is refused before anything is built, and the refusal names the
command that installs them and lists what is installed.

```bash
./install.sh --brain ~/brain --with-review-plugins         # a new or existing brain (also: init --with-review-plugins)
./install.sh --brain ~/brain --check                       # says whether they are installed ("Review plugins (optional)")
```

`upgrade` replays the flag once it was used. Their hooks are **not** vendored, so none runs. **The
export does not ship the copies**, so there `--with-review-plugins` refuses; to use the field in your
own brain, put a plugin at `<brain>/plugins/<name>/` with a `.claude-plugin/plugin.json` and its
skills. A re-task with `hw next` cannot add plugins to a live executor.

### Bitwarden

A brief that declares `secrets: [<item>]` names Bitwarden items (folders `agents/<lane>` and `agents`)
instead of carrying a value; how a task uses one is in
[HOW-TO.md](HOW-TO.md#use-a-secret-in-a-task). `hw` checks the vault before it
builds anything. A locked one gets one automatic unlock try, which works only on
macOS with the master password kept in the login Keychain.

What you set up: the `bw` CLI, logged in once (`bw login`), and a vault folder
named `agents` that holds only what an agent may use. An item one lane owns goes in
its subfolder `agents/<lane>` (`agents/shop`); one every lane shares stays in `agents`.
A lane resolves items in its own subfolder and in `agents`, never in another lane's;
the same name in both is refused as ambiguous. `hw secret put` writes to `agents/<lane>`,
creating that folder when it is missing. To move an item already in `agents` to a lane, run
`hw secret move <item> <lane>` (the lane is one of `projects.json`): it re-files that same item
into `agents/<lane>`, creating the folder, and prints `moved`, `already there`, `absent` or
`AMBIGUOUS`; an item in another lane's folder is refused. Nobody has to touch the vault. Then, in a terminal and
once a day, `secret-unlock` (the master password is asked by `bw`; the session
token goes to `~/.cache/hw/bw-session`, mode 0600, for 12 hours by default, and
`secret-unlock --lock` drops it). On macOS, `secret-unlock --setup` stores the
master password in the login Keychain so a dispatch can unlock by itself;
nothing else here reads it.

What this release does **not** ship: the global guard that refuses an agent's
own `bw get|unlock|export|list|serve`, and the job that runs `secret-unlock
--auto` on a schedule: you write that one yourself, and only on macOS, where
`--auto` has a Keychain to read (launchd; elsewhere unlock with
`secret-unlock` before the dispatch).
Without the guard, `hw secret run` is the sanctioned path and nothing forces an
agent onto it, and the session token opens the whole vault, not just the folder.
The session token and the master password are readable by your own processes ([L2](KNOWN-LIMITATIONS.md#l2-the-guards-are-a-tripwire-not-a-boundary)).

## What it installs

| Where | What |
|---|---|
| `~/brain/bin`, `lib/hw`, `layouts`, `lanes/git-worktree.sh`, `setup/guards`, `cockpit` | the mechanism, copied from this checkout; refreshed on every run. `bin/hw` loads its modules from `lib/hw` (`reap`, `status`, `done`, `next`, `ledger`) and stops naming one that is missing |
| `~/brain/core/dist/<os>-<arch>/hw-core` | the Go binary that runs `hw`, `brain`, `channel-send` and the invokers, the release's prebuilt, or built from this checkout with Go 1.22 or newer (required: with neither the installer refuses) |
| `~/.config/hw/impl` | never written: Go needs no file (`$XDG_CONFIG_HOME` and `HW_IMPL_FILE` are honoured). An install that builds a core removes the byte-identical `default=bash` file an older `--no-core` install wrote; any other file is left as it is (a `bash` line in it is not read) |
| `~/brain/projects.json`, `guards.json` | your lanes and what the guards protect; created, then only added to |
| `~/brain/<lane>/` | `CLAUDE.md`, `decisions.md`, `briefs/`, and `.claude/` with the read-only guard |
| `~/work/<lane>/<task>` | each task's git worktree: beside the brain, never inside it (the brain guard would refuse every command an executor ran there), and outside your repo. Set by `"work"` in `projects.json` |
| `~/.config/hw/permissions` | only with `--permissions` or an answer in a terminal: `ask` or `skip` (see Permissions above) |
| `~/work/.hw-ledger/<lane>.jsonl` | the dispatch ledger `hw ledger` reads: one line per real dispatch (brief and its sha, run, account, model, effort, agent, base, pane). Outside every worktree, so `hw reap` never removes it; `HW_LEDGER_DIR` moves it |
| `~/brain/<lane>/briefs/archive/<yyyy-mm>/` | what `hw briefs archive --apply` moves a finished brief into, with a `MANIFEST.tsv` (path, blob, reason) that `hw briefs unarchive` reads. Inside the brain, committed; `hw <lane> <task>` refuses an archived task instead of launching it with no brief |
| `~/archive/<lane>/<task>/` | what `hw reap --apply` and `hw done` keep of a merged task before removing its worktree: its `.artifacts`, `qa-report`, `test-results`, `playwright-report`, and a `pg_dump -Fc` of its database on a lane with `db.provisioned`. Beside `"work"`; `HW_ARCHIVE_ROOT` moves it |
| `~/.local/bin` | links: `hw`, `brain`, `done-invoker`, `ask-invoker`, `channel-send` and `decisions` |
| `~/.claude/settings.json` (or `$CLAUDE_CONFIG_DIR`) | one Stop hook, merged; the previous file is kept as `settings.json.bak-brain-install` |
| `~/.claude/skills/judgment-day/`, `~/.claude/agents/jd-*.md` | only with `--with-judgment-day` (see Judgment Day above) |

Nothing is written inside your repository. If something already exists and
differs, like another brain's Stop hook, a lane with that name over a
different repo, a foreign link in `~/.local/bin`, or a non-empty directory the
installer did not make, it refuses and names it before writing anything.

The export carries the builders of git-worktree lanes only: a lane `build` hook of another name is refused before anything is created, so dispatch with `--worktree none` for a plain work directory.

## Upgrading

The brain keeps its own copy of the mechanism. To refresh it, run
`foreman-setup upgrade --brain ~/brain`: it takes the newest release (`brew upgrade
foreman`), reinstalls with the flags recorded in `~/brain/.foreman/install.json`,
runs `--check` and prints the release's "Highlights". `--to VERSION` installs that
one (the way back) and `--dry-run` changes nothing.

From `1.0.0-rc.1` the repository and the formula are `foreman` (they were
`foreman-sh`); the command is still `foreman-setup`, because homebrew-core has its own
`foreman` formula and this one links no `foreman` executable. An install made by 0.9.x
upgrades with `foreman-setup upgrade --brain ~/brain`, and the `FOREMAN_SH_*` variables
are now `FOREMAN_*` (the three a 0.9.x installer hands to the new one are still read).
The formula also links `foreman-sh`, only so that a 0.9.x install's own `foreman-sh upgrade`
completes; it is deprecated, like the name.
The [1.0 promise](REFERENCE.md#what-10-promises) covers this install.

`upgrade` reads what a lane declares from `projects.json`, so your hand edits there
win. `hw status` tells you when a newer release exists (once a day, silent offline).
A brain installed before `upgrade` existed has no record of its flags: run your install
command once more, and `upgrade` works from then on. Without Homebrew, pipe it:
`curl -fsSL … | bash -s -- upgrade --brain ~/brain`.
