# foreman

**Plan with one agent. Build with many. Keep your repository out of the planner's hands.**

[![CI](https://github.com/GenaroSalomone/foreman/actions/workflows/ci.yml/badge.svg)](https://github.com/GenaroSalomone/foreman/actions/workflows/ci.yml)

**Website:** [foremanhq.genarosalomone.workers.dev](https://foremanhq.genarosalomone.workers.dev)

Once you run more than one coding agent, you become their foreman. You remember what was decided, check who touched what, read every diff and decide what is safe to merge.

foreman splits that job between agents with separate roles. You talk to a **brainer**, which plans, and a guard refuses its careless writes to your repository. It hands each build to an **executor**, in a git worktree of its own. By default, a build that changes code then gets an independent review, and you get back a branch with a verdict. In your repository, the merge is yours.

![foreman architecture: you talk to a brainer, guarded against stray writes to your repository; hw dispatches its briefs to executors, with a worktree per build; reports come back through done-invoker and ask-invoker, builds that change code get an independent review by default, you merge the approved work, engram is optional memory, and herdr hosts every session](docs/foreman-architecture.png)

**For you if** you already use coding agents on real repositories and want more than one task moving. For a single quick edit, one agent is enough. If you need a sandbox, read the [threat model](docs/THREAT-MODEL.md) first: agents run as your user, with permission prompts off by default. Not related to Ruby's `foreman`.

## Three layouts

foreman runs on [herdr](https://herdr.dev), where every agent has a terminal you can open. The herdr app draws the same window three ways: **C** (default, black and white), **D** (dark gray panels) and **G** (editor-style docks). Click `C D G` above the right column to switch ([REFERENCE.md](docs/REFERENCE.md#the-cockpit)).

https://github.com/user-attachments/assets/60f93bd3-3383-4327-b81c-92f518fafdd5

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

Then it dispatches the brief from its own session, here on `myapp`, the lane you set up for that repository. Add `--dry-run` to see what would be launched, with nothing created:

```sh
hw myapp fix-login --brief ~/brain/myapp/briefs/fix-login.md --model sonnet --effort high
```

The executor opens in a herdr tab and commits on branch `task/fix-login`. Its report arrives in the brainer's session. This build changes code, so by default an independent reviewer starts on the branch. The review opens with its verdict, `approve` or `changes-needed`. Once it is approved, the brainer closes the task and you merge:

```sh
hw done myapp fix-login                     # closes the tab and prints the merge commands
git -C ~/code/myapp switch main             # the base branch
git -C ~/code/myapp merge --no-ff task/fix-login
hw reap myapp                               # previews cleanup of the whole lane; --apply does it
```

Read that preview before you add `--apply`. Cleanup covers every task in the lane: a day after a task reports, its worktree can be archived and removed even if it is dirty or unmerged. The branch stays.

## Four problems it solves

Worktrees keep two agents' files apart, and foreman creates one per build. If you run them by hand, the rest of the job stays with you:

- **The plan lives in a chat.** Briefs, decisions and standing orders are files in your **brain** (`~/brain`), separate from your repository. Standing orders reload when the brainer's session starts, resumes or compacts.
- **The planning agent edits your code.** A guard refuses the brainer's careless writes to your repository. It is a tripwire ([L2](docs/KNOWN-LIMITATIONS.md#l2-the-guards-are-a-tripwire-not-a-boundary)).
- **You poll terminals to learn who finished.** Reports and questions arrive in the brainer's session, through `done-invoker` and `ask-invoker`.
- **The author reviews its own work.** By default, a `kind: build` task that changes code owes an independent review, sized by the diff. When one is owed, `hw done` offers the merge after an approval, or when the brainer records why it accepts the branch without one.

[How it compares](docs/CONCEPTS.md#how-it-compares) with other tools that run agents in parallel.

## Requirements

- **macOS**, with `git` (`user.name` and `user.email` set) and `python3`; from a clone, also Go 1.22 or newer. Linux is checked by the test suite only ([L1](docs/KNOWN-LIMITATIONS.md#l1-macos-and-linux-only)).
- **[herdr](https://herdr.dev)**, running.
- **An agent**: executors run on [Claude Code](https://claude.com/claude-code), [pi](https://github.com/earendil-works/pi) or the Antigravity CLI (the brainer runs on Claude Code by default). In the herdr app, a [pi brainer](docs/HOW-TO.md#use-continuity-in-a-personal-pi-brainer) or an Antigravity one is opt-in. Antigravity is experimental and needs the app ([L4](docs/KNOWN-LIMITATIONS.md#l4-an-antigravity-cli-executor-is-not-at-full-parity)).
- **engram**, recommended: it keeps agents' findings across sessions. Without it nothing is saved to memory.

## Quickstart

```sh
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"   # only if `brew --version` fails
brew install GenaroSalomone/tap/foreman
foreman-setup init      # builds ~/brain with a demo lane and ends with a dry-run dispatch
```

Finish the steps it marks `yours`, such as Claude Code's first run. Then the first task, on the toy repository `init` made:

```sh
brain demo              # opens the brainer; ask it to run: hw demo hello --brief ~/brain/demo/briefs/hello.md
```

An executor opens in a new herdr tab, writes `HELLO.md`, commits it on branch `task/hello`, and its report arrives in the brainer's session. [TUTORIAL.md](docs/TUTORIAL.md) goes on from there to the review and the merge.

On Linux, or to read the installer first, run it from a clone (`--check` writes nothing and lists what is missing). The installer writes nothing inside your repositories and reads no credential:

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
