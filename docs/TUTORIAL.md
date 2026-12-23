# Your first task

In about 15 minutes you will have installed foreman, sent one task to an executor, read its report, had the result reviewed and merged it, all on a toy repository. Nothing touches a real one. Every command below is the command you type, one path from start to finish, with no options to choose. Each section ends with what you should see.

## Before you start

You need, in short: macOS (or Linux, see [L1](KNOWN-LIMITATIONS.md#l1-macos-and-linux-only)), `git` with `user.name` and `user.email` set, [herdr](https://herdr.dev) running, plus one supported agent of your choice (Claude Code, pi or Antigravity). The brainer runs on Claude Code today, so this tutorial uses it: install its herdr integration and finish its first run. [INSTALL.md](INSTALL.md#prerequisites) lists each with its install command, and `./install.sh --brain ~/brain --check` names whatever is missing.

Start `herdr` once in a terminal, and leave it running.

## 1. Install foreman

```sh
brew install GenaroSalomone/tap/foreman
foreman-setup init
```

`foreman-setup init` checks what you have, then builds your [brain](CONCEPTS.md#brain) at `~/brain` with one [lane](CONCEPTS.md#lane) named `demo`, and ends with a dry-run dispatch. It asks before it installs or configures anything, and it never answers Claude Code's welcome or login for you: it names each of those and leaves them to you.

On Linux, or to read the installer first, run it from a clone instead: [INSTALL.md](INSTALL.md#quick-start-foreman-setup-init).

You should see seven numbered stages, each line marked `ok`, `WARN` or `PENDING`, and a last line starting with `Next:`. Do what each `yours:` line says, then run `foreman-setup init` again; a second run changes nothing and says so. If `hw` is not found afterwards, `~/.local/bin` is not on your `PATH`: [INSTALL.md](INSTALL.md#localbin-on-your-path).

## 2. Look at the toy repository

`init` made a throwaway repository at `~/code/toy`, with a one-line README and one commit. It is what the demo lane works on.

```sh
git -C ~/code/toy log --oneline
cat ~/code/toy/README.md
```

You should see one commit, `init`, and the line `toy: a throwaway repository for trying foreman.`

## 3. Look at the demo lane

`init` also copied a sample [brief](CONCEPTS.md#brief) into the lane. A brief is the only thing an [executor](CONCEPTS.md#executor) is given.

```sh
cat ~/brain/demo/briefs/hello.md
```

You should see a brief with the headings Goal, Limits and Verification. It asks the executor to add a file `HELLO.md` to the repository, and its Verification is `test -s HELLO.md`: the file must exist and not be empty.

## 4. Open the brainer

```sh
brain demo
```

This opens a herdr pane with the demo lane's [brainer](CONCEPTS.md#brainer): the planner of the lane, a Claude Code session that can read `~/code/toy` and cannot write to it. If `brain` refuses with `server_not_running`, start `herdr` once in a terminal and run it again.

You should see Claude Code, with a cockpit panel above its prompt. The cockpit shows one card per executor, so with no task running it has none ([REFERENCE.md](REFERENCE.md#the-cockpit)). The next commands are typed in this pane, with a `!` in front of each, or you can ask the brainer to run them.

## 5. See the dispatch first

```sh
hw demo hello --brief ~/brain/demo/briefs/hello.md --dry-run
```

A dry run prints the whole [dispatch](CONCEPTS.md#dispatch) and creates nothing (`--dry-run=full` prints the whole manifest). You should see lines like these (the run id and your paths will differ):

```text
0/3  dispatch (dry run)
  dispatch demo:hello  run=20261128-220741-73288
    agent       claude  (lane default for demo)
    model=sonnet  (default; kind build)
    effort=<agent default>  (default; the vendor's own)
    account     default  (lane default for demo)
    worktree    ~/work/demo/hello  (new, own branch off main)
    base        main  (lane default)
    verify      test -s HELLO.md
  · route FROZEN as fresh for the next 3600 s: a reusable pane appearing before you launch makes the launch refuse (--fresh binds it)
  ✓ dry run — nothing created, no agent started (except the route forecast named above). --dry-run=full prints the whole manifest
```

Read three lines. `worktree` says the executor works in `~/work/demo/hello`, a [worktree](CONCEPTS.md#worktree) of its own on a new branch, outside `~/code/toy`. `verify` is the command `hw done` will run for you. There is no `invoker` line because there is nothing to warn about: run from the brainer's pane, the report has an address (`--dry-run=full` prints it). From an ordinary terminal the dry run adds `invoker     UNRESOLVED — ask-invoker and done-invoker will refuse, so this executor could not report back`, and a launch would refuse. Warnings above the dispatch say the brief declares no `model:` or `effort:`: fine for a demo.

## 6. Launch it

```sh
hw demo hello --brief ~/brain/demo/briefs/hello.md
```

You should see a new herdr tab open for the executor, and `hw` print its four stages (`1/4 worktree` to `4/4 agent`) and return once the brief is in the executor's conversation: its line `✓ brief IN THE CONVERSATION` says so. The executor is now working on branch `task/hello`. The warnings under `4/4 agent` (engram not registered, readiness unestablished, the model alias not pinned) are expected on a fresh install.

## 7. Watch it work

```sh
hw status
```

You should see the task `demo:hello` listed under `tasks`, with its state (`working` while it builds, `reported-done` once it has reported) and its pane id, such as `claude working in w1:p6`. A task this small can finish before you type the command. The brainer's cockpit gains a row for it: `1 executor`, and a `report demo:hello: …` line once it reports. You do not wait on it: the report arrives on its own.

## 8. Read the report

When the executor finishes, its [report](CONCEPTS.md#report) arrives in the brainer's session as a message, naming its commit. There is no polling. To see what the run measured next to what you dispatched:

```sh
hw receipt demo hello
```

You should see the model, the account and the review tier among other measured values. Check the work itself too: `git -C ~/code/toy log --oneline task/hello` shows its commit, and `git -C ~/code/toy show task/hello:HELLO.md` prints the file.

## 9. The review

`hello.md` is a `kind: build` brief, so it owes an independent [review](CONCEPTS.md#review), and you do not have to start it: when the executor reports, `done-invoker` opens the reviewer by itself. The report says so in its last line (`review: done-invoker dispatches it right after this report (reviewer hello-review-<sha>)`). See what it started:

```sh
hw review demo hello --dry-run
```

You should see the build's head, `review tier  S` (`HELLO.md` is one line of code, not under `docs/`, so the [review tier](CONCEPTS.md#review-tier) is `S`), `pieces       none` and a `plugins` line saying the optional review plugins are not installed and that this review tier reviews without them. The last line says `demo:hello-review-<sha> already owns the review of demo:hello`: this call dispatches nothing, and `hw review demo hello` without `--dry-run` says the same. That one is for when the report says no reviewer opened and `hw status` shows none after a few minutes.

A fresh reviewer is working in a tab of its own on the build's head. Its report arrives in the brainer's session as the reviewer's own summary, in free words: it says `approve` or `changes-needed` and what it found, and its wording changes from run to run. The [verdict](CONCEPTS.md#verdict) itself is the fixed first line of the reviewer's `review.md`: `verdict: approve  head: <sha>` or `verdict: changes-needed  head: <sha>`, which is what `hw done` reads. No review plugin is needed for this; [INSTALL.md](INSTALL.md#review-plugins) says how to add them.

## 10. Close it

```sh
hw done demo hello
```

`hw done` takes the approved review of this exact head in place of the brief's Verification (without one it runs it: `✓ VERIFIED  exit 0  test -s HELLO.md`), closes the executor's tab and, for an approved review at the branch head, prints `Merge it:` with the git commands (`cd`, `git checkout main`, `git merge --no-ff task/hello`), then `review: approved at <sha>`. Merging is yours, never foreman's.

## 11. Merge and clean up

```sh
git -C ~/code/toy merge task/hello
hw reap demo --apply
```

This is the plain `git merge`, not the `--no-ff` that `hw done` printed: `main` has not moved since the branch started, so it fast-forwards and git prints `Fast-forward` and `HELLO.md | 1 +` and makes no merge commit (with `--no-ff` git would open an editor for a merge commit message first). Then [`hw reap`](CONCEPTS.md#reap) removes what the task left: the worktree and the branch of the build and of its reviewer (and their database, on a lane that has one), keeping each one's `.artifacts` in an `archive/` folder beside the work folder, and only because the merge makes that provably safe. `hw reap demo` without `--apply` lists what it would remove first, and ends `2 safe to remove, 0 kept`.

## What you did

You wrote nothing but one command per step, and you used the six words that the rest of the documentation builds on:

- the [brainer](CONCEPTS.md#brainer) planned, and could not write to the repository;
- the [executor](CONCEPTS.md#executor) built, from a [brief](CONCEPTS.md#brief);
- in a [worktree](CONCEPTS.md#worktree) of its own, so your checkout never changed until you chose;
- an independent [review](CONCEPTS.md#review) checked the build;
- and the [merge](CONCEPTS.md#merge) was yours.

## Next

- Write your own task: [HOW-TO.md](HOW-TO.md#write-a-brief).
- Point foreman at your own repository: [HOW-TO.md](HOW-TO.md#add-a-lane).
- Every command and flag: [REFERENCE.md](REFERENCE.md#commands).
