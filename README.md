# foreman

**One agent plans. Another builds. You merge.**

[![CI](https://github.com/GenaroSalomone/foreman/actions/workflows/ci.yml/badge.svg)](https://github.com/GenaroSalomone/foreman/actions/workflows/ci.yml)

**Website:** [foremanhq.genarosalomone.workers.dev](https://foremanhq.genarosalomone.workers.dev)

A coding agent can lose what you decided when its session ends. It also judges its own work. Run several, and you become their foreman: you remember, check and decide for all of them.

foreman gives that job a structure, with one executor or many. You talk to a **brainer**, which plans and records orders and decisions in files that outlast its session. An **executor** builds each task in a git worktree of its own, and asks the brainer when it needs a decision. By default, an independent agent reviews builds that change code. In your repository, the merge is yours.

![foreman architecture: you talk to a brainer, guarded against stray writes to your repository; hw dispatches its briefs to executors, with a worktree per build; reports come back through done-invoker and ask-invoker, builds that change code get an independent review by default, you merge the approved work, engram is optional memory, and herdr hosts every session](docs/foreman-architecture.png)

**For you if** you use coding agents on real repositories, one task at a time or several. foreman began as its author's own tool, and some optional parts still follow that daily use. To name three: a second Claude [account](docs/CONCEPTS.md#account), [secrets](docs/HOW-TO.md#use-a-secret-in-a-task) through the Bitwarden CLI, and a [chief](docs/HOW-TO.md#add-an-org-chief) over several brainers. A quick edit does not need any of it. If you need a sandbox, read the [threat model](docs/THREAT-MODEL.md) first: agents run as your user, with permission prompts off by default. Not related to Ruby's `foreman`.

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

The executor opens in a [herdr](https://herdr.dev) tab and commits on branch `task/fix-login`. Its report arrives in the brainer's session. This build changes code, so by default an independent reviewer starts on the branch. The review opens with its verdict, `approve` or `changes-needed`. Once it is approved, the brainer closes the task and you merge:

```sh
hw done myapp fix-login                     # closes the tab and prints the merge commands
git -C ~/code/myapp switch main             # the base branch
git -C ~/code/myapp merge --no-ff task/fix-login
hw reap myapp                               # previews cleanup of the whole lane; --apply does it
```

Read that preview before you add `--apply`. Cleanup covers every task in the lane: a day after a task reports, its worktree can be archived and removed even if it is dirty or unmerged. The branch stays.

## Four problems it solves

You have all four with a single executor, and more of each with every one you add:

- **What you decided goes with the session.** Orders, decisions and briefs are files in your **brain** (`~/brain`), separate from your repository. Recorded orders reload when the brainer's session starts, resumes or compacts.
- **The author reviews its own work.** By default, a `kind: build` task that changes code owes an independent review, sized by the diff. When one is owed, `hw done` offers the merge after an approval, or when the brainer records why it accepts the branch without one.
- **An agent guesses, or waits where nobody looks.** Reports and questions arrive in the brainer's session, through `done-invoker` and `ask-invoker`. After three reviews, foreman refuses a fourth until the brainer rules.
- **The planning agent edits your code.** A guard refuses the writes to your repository that the brainer attempts with its tools. It is a tripwire, not a sandbox ([L2](docs/KNOWN-LIMITATIONS.md#l2-the-guards-are-a-tripwire-not-a-boundary)).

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

## Three layouts

foreman runs on [herdr](https://herdr.dev), where every agent has a terminal you can open. The herdr app draws the same window in three layouts ([REFERENCE.md](docs/REFERENCE.md#the-cockpit)).

https://github.com/user-attachments/assets/60f93bd3-3383-4327-b81c-92f518fafdd5

## New in 2.0

2.0 removes commands, dispatch flags and brief keys that had a replacement or did nothing. A removed verb or flag fails and names what to use; a retired brief key is refused or ignored with one line. Before upgrading, read the [upgrade guide](docs/UPGRADE-2.0.md).

## Learn more

[`TUTORIAL.md`](docs/TUTORIAL.md) (your first task) · [`HOW-TO.md`](docs/HOW-TO.md) (one goal per section) · [`CONCEPTS.md`](docs/CONCEPTS.md) (the words, and why) ·
[`INSTALL.md`](docs/INSTALL.md) (install options, engram, secrets) · [`REFERENCE.md`](docs/REFERENCE.md) (commands, brief fields, herdr app, lane settings, [compatibility](docs/REFERENCE.md#what-2x-promises)) ·
[`BRIEF-TEMPLATE.md`](docs/BRIEF-TEMPLATE.md) · [`THREAT-MODEL.md`](docs/THREAT-MODEL.md) (the guards) ·
[`KNOWN-LIMITATIONS.md`](docs/KNOWN-LIMITATIONS.md) · [`CHANGELOG.md`](CHANGELOG.md) · [`CONTRIBUTING.md`](CONTRIBUTING.md) · [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md) · [`SECURITY.md`](SECURITY.md)

## License

MIT. See [`LICENSE`](LICENSE).
