# foreman

**Plan with one agent. Build with many. Keep your repository out of the planner's hands.**

[![CI](https://github.com/GenaroSalomone/foreman/actions/workflows/ci.yml/badge.svg)](https://github.com/GenaroSalomone/foreman/actions/workflows/ci.yml)

**Website:** [foremanhq.genarosalomone.workers.dev](https://foremanhq.genarosalomone.workers.dev)

![foreman architecture: you talk to a brainer that cannot write to your repository; hw dispatches its briefs to executors in their own worktrees, reports come back through done-invoker and ask-invoker, a fresh reviewer checks each branch, approved work leaves through hw train once its tests pass, engram keeps the memory, and herdr hosts every session](docs/foreman-architecture.png)

foreman runs coding agents on top of [herdr](https://herdr.dev) in two roles: a **brainer** that plans and cannot write to your repository, and **executors** that each build one task in a git worktree of their own and report back. You talk to the brainer. Your plans, briefs and decisions live in your **brain**, a directory outside every repository (`~/brain`). Not related to Ruby's `foreman`.

## Three layouts

The herdr app draws the same window three ways. Click `C D G` above the right column to switch ([REFERENCE.md](docs/REFERENCE.md#the-cockpit)).

https://github.com/user-attachments/assets/60f93bd3-3383-4327-b81c-92f518fafdd5

**C** (default): black and white, with one color for what waits on you. Pick it to see at a glance where you are needed.

![layout C: spaces and agents on the left, the brainer in the middle, the cockpit on the right with one ask to answer](docs/foreman-layout-c.png)

**D**: inset panels in a dark gray with softer state colors. Pick it for long sessions.

![layout D: the same window with inset rounded panels](docs/foreman-layout-d.png)

**G**: flush editor-style docks with a status bar across the bottom. Pick it if you live in a code editor.

![layout G: the same window styled as a code editor](docs/foreman-layout-g.png)

## What a prompt looks like

You type one line to the brainer:

```text
Logging in with a capitalised email returns a 500. Fix it.
```

It writes the brief an executor works from, `~/brain/myapp/briefs/fix-login.md`:

~~~md
---
kind: build
simplest: as ordered
next: none
model: sonnet
effort: high
---

## Goal
Logging in as `Ann@Example.com` works like `ann@example.com`.

## Done when
- A test that fails on the old code passes on the new.

## Verification
```
npm test -- login
```

## Limits
- Touch only `src/auth/`.
~~~

Then it dispatches, here on a `myapp` lane (`./install.sh --brain ~/brain --lane myapp --repo ~/code/myapp`, from a clone). These `hw` commands are run in the brainer's session (`brain myapp`): from a plain terminal the executor would have nobody to report to, and the launch is refused. A dry run shows what will be launched and builds nothing (real output, paths shortened to `~`):

```sh
hw myapp fix-login --brief ~/brain/myapp/briefs/fix-login.md --model sonnet --effort high --dry-run
```

```text
  · agent args: --dangerously-skip-permissions --model sonnet --effort high

0/3  dispatch (dry run)
  dispatch myapp:fix-login  run=20261222-195604-24128
    agent       claude  (lane default for myapp)
    model=sonnet  (chosen)
    effort=high  (chosen)
    account     default  (lane default for myapp)
    worktree    ~/work/myapp/fix-login  (new, own branch off main)
    base        main  (lane default)
    verify      npm test -- login
  · route FROZEN as fresh for the next 3600 s: a reusable pane appearing before you launch makes the launch refuse (--fresh binds it)
  ✓ dry run — nothing created, no agent started (except the route forecast named above). --dry-run=full prints the whole manifest
```

Without `--dry-run`, the executor opens in a herdr tab on branch `task/fix-login`. When it finishes, its report arrives in the brainer's session, and a fresh reviewer checks the branch. You close the task and merge it:

```sh
hw done myapp fix-login                     # closes the tab; an approved review stands in for the Verification run, and it prints the merge commands
git -C ~/code/myapp merge --no-ff task/fix-login
hw reap myapp --apply                       # removes the merged worktree and branch
```

## Four problems it solves

- **The planning agent edits your code.** A guard refuses the brainer's writes to your repository. The installer writes nothing inside a repository and reads no credential.
- **Two agents trample each other.** Each task gets its own worktree and branch outside your checkout.
- **You poll terminals to learn who finished.** Reports and questions arrive in the brainer's session, through `done-invoker` and `ask-invoker`.
- **The author reviews its own work.** A `kind: build` task owes a review by a fresh agent, sized by the diff.

## Requirements

- **macOS**, with `git` (`user.name` and `user.email` set); from a clone, also Go 1.22 or newer. Linux is checked by the test suite only ([L1](docs/KNOWN-LIMITATIONS.md#l1-macos-and-linux-only)).
- **[herdr](https://herdr.dev)**, running.
- **An agent**: one supported agent of your choice, [Claude Code](https://claude.com/claude-code), [pi](https://github.com/earendil-works/pi) or the Antigravity CLI (the brainer runs on Claude Code). Antigravity (`--agent antigravity`) is experimental: it works as before and may change or leave in a minor version. engram is recommended: without it nothing is saved to memory.

## Quickstart

```sh
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"   # only if `brew --version` fails
brew install GenaroSalomone/tap/foreman
foreman-setup init      # builds ~/brain with a demo lane and ends with a dry-run dispatch
```

Then the first task, on the toy repository `init` made:
```sh
brain demo              # opens the brainer; ask it to run: hw demo hello --brief ~/brain/demo/briefs/hello.md
```

An executor opens in a new herdr tab, writes `HELLO.md`, commits it on branch `task/hello`, and its report arrives in the brainer's session.

Step by step: [TUTORIAL.md](docs/TUTORIAL.md). On Linux, or to read the installer first, run it from a clone (`--check` writes nothing and lists what is missing):

```sh
git clone https://github.com/GenaroSalomone/foreman && cd foreman
./install.sh --brain ~/brain --check
export PATH="$HOME/.local/bin:$PATH"   # puts hw and brain on your PATH
git init ~/code/toy && echo "toy: a throwaway repository for trying foreman." > ~/code/toy/README.md
git -C ~/code/toy add README.md && git -C ~/code/toy commit -m init
./install.sh --brain ~/brain --lane demo --repo ~/code/toy
cp docs/examples/demo/briefs/hello.md ~/brain/demo/briefs/
hw demo hello --brief ~/brain/demo/briefs/hello.md --dry-run
./install.sh --brain ~/brain --lane myapp --repo ~/code/myapp   # optional: use an existing Git checkout
```

## New in 2.0

2.0 removes commands, dispatch flags and brief keys that had a replacement or did nothing. A removed verb or flag fails and names what to use; a retired brief key is refused or ignored with one line. Before upgrading, read the [upgrade guide](docs/UPGRADE-2.0.md).

## Learn more

[`TUTORIAL.md`](docs/TUTORIAL.md) (your first task) · [`HOW-TO.md`](docs/HOW-TO.md) (one goal per section) · [`CONCEPTS.md`](docs/CONCEPTS.md) (the words, and why) ·
[`INSTALL.md`](docs/INSTALL.md) (install options, engram, secrets) · [`REFERENCE.md`](docs/REFERENCE.md) (commands, brief fields, herdr app, lane settings, [compatibility](docs/REFERENCE.md#what-2x-promises)) ·
[`BRIEF-TEMPLATE.md`](docs/BRIEF-TEMPLATE.md) · [`THREAT-MODEL.md`](docs/THREAT-MODEL.md) (the guards) ·
[`KNOWN-LIMITATIONS.md`](docs/KNOWN-LIMITATIONS.md) · [`CHANGELOG.md`](CHANGELOG.md) · [`CONTRIBUTING.md`](CONTRIBUTING.md) · [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md) · [`SECURITY.md`](SECURITY.md)

## License

MIT. See [`LICENSE`](LICENSE).
