# How-to guides

Each section reaches one goal. The flags are in [REFERENCE.md](REFERENCE.md#commands), and the ideas behind them are in [CONCEPTS.md](CONCEPTS.md). To learn foreman from the start, follow [TUTORIAL.md](TUTORIAL.md) first.

- Planning and dispatching: [write a brief](#write-a-brief), [dispatch a task](#dispatch-a-task), [run read-only work](#run-read-only-work), [choose the agent, model and effort](#choose-the-agent-model-and-effort), [run several tasks in order](#run-several-tasks-in-order), [use review plugins](#use-review-plugins-on-one-executor).
- While it runs: [follow what is running](#follow-what-is-running), [answer a question](#answer-an-executors-question), [correct an executor](#correct-a-working-executor), [resume a blocked task](#resume-a-blocked-task-with-a-ruling), [recover a report](#recover-a-report-that-never-arrived), [give it its next task](#give-a-live-executor-its-next-task), [bring back a closed run](#bring-back-a-closed-run), [run a suite](#run-a-suite-behind-the-lane-lock), [use a secret](#use-a-secret-in-a-task), [use a Keychain handle](#use-a-keychain-handle).
- Closing and merging: [review a build](#review-a-build), [close a task](#close-a-task), [merge a batch](#merge-a-batch-with-the-train), [clean up](#clean-up-after-merging-hw-reap).
- Brainers and lanes: [reopen brainers](#reopen-brainers), [replace a brainer's agent](#replace-a-brainers-agent), [keep its agreed state](#keep-a-brainers-agreed-state), [keep the memory honest](#keep-the-memory-honest), [add a lane](#add-a-lane), [give a lane one rule](#give-every-executor-of-a-lane-one-rule), [run pi or Antigravity](#run-pi-or-antigravity-as-the-executor), [use the herdr app](#use-the-herdr-app).

## Write a brief

You need a brief for every task: it is the only thing an [executor](CONCEPTS.md#executor) is given.

Copy [BRIEF-TEMPLATE.md](BRIEF-TEMPLATE.md) to `~/brain/<lane>/briefs/<task>.md`, or ask the brainer to write it. The body has four parts: Goal, Limits, Done when and Verification. The frontmatter says what the task is and what it may use:

```md
---
kind: build
simplest: as ordered
model: sonnet
effort: high
---
```

- `kind:` is `build`, `explore`, `audit`, `review` or `design`. Only a build owes a [review](CONCEPTS.md#review).
- A `kind: build` brief is refused without `simplest:`: `as ordered` when the request names the solution, or the change followed by the simpler option you rejected.
- `model:` is a check against the dispatch, never a source. `effort:` and `base:` are what `hw` launches when you type no `--effort` or `--base`; a flag that differs from the brief is refused. A disagreement is refused before anything is built.
- `hw help flags` prints every key and what it does.

Put the check that proves the work in Verification. `hw` pins that command at dispatch and runs it again in `hw done`.

## Dispatch a task

You have a brief and want an [executor](CONCEPTS.md#executor) on it.

```sh
hw myapp first-task --brief ~/brain/myapp/briefs/first-task.md --dry-run
hw myapp first-task --brief ~/brain/myapp/briefs/first-task.md
```

The dry run prints the whole [dispatch](CONCEPTS.md#dispatch) and creates nothing. Each field says whether it was chosen or defaulted. Read `worktree` and `database` every time: a reused worktree inherits its branch and its uncommitted state.

- Without `--brief`, `hw <lane> <task>` reads `~/brain/<lane>/briefs/<task>.md`. With neither it stops, naming the path it looked for and the nearest brief names. For almost no contract on purpose, write a one-line brief.
- A brief under `~/brain/<lane>/briefs/` is committed at dispatch when the brain is a git repository on `main` and the brief is untracked or changed. On another branch `hw` warns and leaves it. The installer does not make the brain a git repository.
- Each real dispatch appends a line to the [dispatch ledger](CONCEPTS.md#dispatch-ledger). `hw status <lane>` shows the lane.
- A bare `hw` opens an `fzf` picker over every lane's briefs.
- `--fresh` builds a new executor even when a reusable one is live (a contaminated context, another model, deliberate concurrent work); the manifest records it. `--report-to <pane>` routes the report to a live pane other than the lane's brainer, on purpose.
- Outside a herdr pane that `brain` opened, `hw` exits 1 with `HW_INVOKER_PANE UNRESOLVED`, because an executor launched there could not report back. Run the launch from the brainer, or add `--no-report` on purpose.
- `hw preflight --json -- <hw arguments>` prints what `hw` would warn or refuse about a dispatch you have not run, as `{"level":"ok|warn|block","rules":[…]}`. It is read-only and exits 0 whatever the level.

## Run read-only work

You want a browser audit, a review or an investigation: work that only looks.

```sh
hw myapp audit-login --brief ~/brain/myapp/briefs/audit-login.md --worktree none --no-db
```

This gives a full tab with no branch, no dependency install and no database ([isolation](CONCEPTS.md#isolation) off). `--placement here --worktree none` splits your own pane instead of opening a tab. Placement and isolation are separate choices; the flags are in [REFERENCE.md](REFERENCE.md#commands).

## Choose the agent, model and effort

A lane has defaults. To change them for one dispatch:

```sh
hw myapp first-task --brief … --agent pi --model sonnet --effort high
```

- `--agent claude|pi|antigravity` picks the [agent](CONCEPTS.md#agent). [Run pi or Antigravity as the executor](#run-pi-or-antigravity-as-the-executor) has the limits.
- `--model` takes an alias (`opus`, `sonnet`, `haiku`, `fable`) or a `claude-*` id. `--effort` takes `low`, `medium`, `high`, `xhigh` or `max`. The brief's `model:` and `effort:` must agree with them.
- A lane's `model_floor` names the lowest [model tier](CONCEPTS.md#model-tier) it launches. Going below it needs `--below-floor-why "<reason>"`.
- A `kind: build` task on the top model tier (opus, fable) needs `--top-tier-why "<reason>"`, or a `top_tier_why:` line in the brief.
- A `decision:` line in the brief names what the task has to work out. Opus or fable on explore, audit or design with no decision named is refused.
- `subagent_model` in `projects.json` sets the model of the executor's subagents. It applies to Claude Code only.
- `--account default|personal` picks the Claude Code [account](CONCEPTS.md#account).

## Run several tasks in order

A task needs another one finished first.

Declare it in the brief: `after: [parse-csv, add-schema]`. Before anything is built, `hw` checks that each named task is reported and that its branch is already in the base. Otherwise it refuses and names which. To dispatch anyway, pass `--ignore-after --why "<reason>"`; the reason lands in the manifest and the receipt.

## Use review plugins on one executor

A brief can ask for third-party code-quality plugins with `review: [thermo, ponytail, pstack]`. The reviewer loads them: a Claude Code executor gets one `--plugin-dir` per plugin, and a pi executor one `-e <plugin dir>`. Nothing is installed globally, and what a hook writes goes to `$HW_ARTIFACTS/plugin-state`. The run's receipt records the field.

Each plugin has one focus and every [review piece](CONCEPTS.md#review-piece) runs once:

- `thermo`: maintainability.
- `ponytail`: senior review (correct, safe, tested, fast, lean).
- `pstack`: the diff's security and correctness, what breaks outside the diff, needless comments and workaround code, and maintainability.

A piece two plugins carry runs once, from the first plugin declared. A re-task with `hw next` cannot add plugins to a live executor. Until the plugins are installed, the review runs without them: see [Review plugins](INSTALL.md#review-plugins).

## Follow what is running

You dispatched something and want to know where it is.

- `hw status` shows what is running, what reported and what is left over.
- `hw receipt <lane> <task>` prints what the run measured next to what was dispatched.
- `hw log <lane> <task>` prints what was asked, ruled and reported, from disk.
- `hw reports [<lane>]` lists which reports are on disk, one line per task. `hw reports <lane> <task>` prints one report, and `--full` prints every report in the lane.
- The [cockpit](CONCEPTS.md#cockpit) shows a card per executor. [REFERENCE.md](REFERENCE.md#the-cockpit) lists its controls.

Reports arrive on their own: you do not wait for them (see [how reports arrive](CONCEPTS.md#how-reports-arrive)).

## Answer an executor's question

An executor asked something: an [ask](CONCEPTS.md#ask) or a [challenge](CONCEPTS.md#challenge) arrived in the brainer's session, and the cockpit's band names the executor that needs you.

Answer it in the brainer's session, or with the card's `reply` control, which sends it back through `channel-send`. An ask asks for a decision. A challenge says that the brief forbids something the executor measured, and the answer is a [ruling](CONCEPTS.md#ruling): either the prohibition stands, and why, or it is lifted, and what is now allowed. Fix the brief if it was wrong.

Each task gets three asks, and a challenge has a budget of its own, so a vague question costs the executor one of them. The executor ends its turn until your answer arrives.

## Correct a working executor

An executor is going the wrong way and has not reported.

```sh
hw ruling <pane> "Do not touch src/billing/. Move the helper into src/auth/."
```

`<pane>` is the id `hw status` prints. The correction is queued, up to five, and delivered at the executor's next turn end, in the order sent. Nothing is stopped and you do not wait. Do not use `hw done` for a correction: it throws away the executor's whole session.

## Resume a blocked task with a ruling

An executor reported `--blocked`: it needs something from you that its brief did not give it.

The executor stays, waiting. Fix what blocked it, then send a [ruling](CONCEPTS.md#ruling) to its pane with `hw ruling <pane> "<text>"`. That resumes the same task in the same session, and the executor reports again with its own `done-invoker`. A blocked executor that nobody answers for 24 hours is closed by `hw reap --apply`.

## Recover a report that never arrived

`hw status` shows a task as reported but you saw nothing, or the brainer was closed when the report was sent.

```sh
hw outbox                         # reports waiting on disk
hw outbox flush myapp --to <pane> # redeliver them to that brainer pane
```

`brain <lane>` flushes the [outbox](CONCEPTS.md#outbox) itself when it opens. A report whose delivery is uncertain is never resent on its own.

## Give a live executor its next task

An executor reported, its context is useful, and you have a follow-up for it.

Launch it with `--keep-pane [time] --why "<who will re-task it>"`, which keeps the pane under a lease (4 hours by default, 24 at most). Dispatching a fix round of the task (`round_of:`) closes the pane early, with the other reported panes of its family; `hw revive` reopens it. Then:

```sh
hw next <pane> "Now add the retry test"
hw next <pane> --brief ~/brain/myapp/briefs/next-task.md
```

Use `hw next` and nothing else: typing into the pane or a hand-written `channel-send` opens no task, and the executor's next report is refused as "already notified". Only `hw next` advances the task counter. If that already happened, the executor runs `done-invoker --retask`, which files the work as a duplicate. `--dry-run` shows what would be sent. An executor can rehearse its own report first with `done-invoker --check`, which sends nothing.

## Bring back a closed run

A task's tab was closed, and you want it again.

```sh
hw revive myapp first-task            # a new tab with the recorded cwd, env and session resume
hw next <pane> "Continue with …"      # then hand it work
```

`hw revive <lane> <task> [--run <id>]` repeats a closed run's recorded cwd, env and session. It refuses anything that was not recorded (the cwd is gone, there is no session, no env). `--dry-run` shows the plan.

## Run a suite behind the lane lock

You want to run a lane's tests without two runs fighting over one machine.

```sh
hw suite myapp -- npm test
hw suite myapp --status
```

The command runs behind the lane's suite lock, one at a time. A second caller is told who holds it instead of waiting mutely, and an orphaned lock is broken on the first pass. Never stop a suite with `pkill -f`: the pattern matches every lane's run and every agent's. Kill by pid, or wait. The lane's `suite_lock: none` lets a suite and a task's close verification run at once.

## Use a secret in a task

A task needs a credential, and it must never see the value.

1. Store it once in a Bitwarden vault folder named `agents`, or in its subfolder `agents/<lane>` for one lane only ([Bitwarden setup](INSTALL.md#bitwarden)). `<cmd> | hw secret put <item>[.<field>] [--replace]` stores what a pipe carries, never printed and never in `argv`.
2. Name the item in the brief: `secrets: [github-token, stripe-key.password]`.
3. Dispatch. Before anything is built, `hw` checks that the vault is unlocked and each item exists. A locked vault gets one `secret-unlock --auto` try (macOS, with the master password kept in the login Keychain). A missing item refuses the dispatch by name.

The executor reaches a value only through `hw secret run <item>[.<field>] --as VAR [--item <item> --as VAR …] -- <cmd…>`, which puts it in `<cmd>`'s environment: never printed, never written to disk, never in `argv`. `hw secret check <item>…` says present or absent, and `hw secret status` says locked or unlocked. The limits of this protection are in [L2](KNOWN-LIMITATIONS.md#l2-the-guards-are-a-tripwire-not-a-boundary).

## Use a Keychain handle

A brief names a macOS Keychain item instead of a Bitwarden one.

A dispatch and its `--dry-run` name a [handle](CONCEPTS.md#handle) that does not resolve and never read its value. `hw` refuses a brief naming one. On Linux there is no Keychain backend and handles are not checked ([L1](KNOWN-LIMITATIONS.md#l1-macos-and-linux-only)).

## Review a build

A build reported done, and you want it checked before you merge.

```sh
hw review myapp first-task --dry-run   # what it would start
hw review myapp first-task
```

`hw review` starts a fresh reviewer (Opus at medium by default on Claude lanes) on the branch tip, and its first line is the [verdict](CONCEPTS.md#verdict). Its [review tier](CONCEPTS.md#review-tier) follows the build's code-only lines. Choose what it adds in the brief:

- `review:` takes `judgment-day`, a list such as `[tests, qa]`, or `none`. In 2.0, replace `review: plugins` with a list such as `review: [thermo, tests]`. The key absent still owes the review. `qa` has the reviewer run the lane's `qa-tester` at 375 and 1440 pixels.
- The one opt-out is `review: none` with a `review-skip: <why>` line. The reason lands in the manifest.
- A brief that declares `boundary:` is not accepted as done without an APPROVED design judgment, which needs [Judgment Day](INSTALL.md#judgment-day). To use it, ask a session for "judgment day" over a diff.
- A lane's `review_default` adds [review pieces](CONCEPTS.md#review-piece) to every build's reviewer. To change one build's review after dispatch, edit its brief's `review:` before `hw review`.

A Claude reviewer starts lighter than a builder: skills are listed by name only, and it has no claude.ai connectors, no ponytail session mode and only the agents a review launches. It keeps the Judgment Day judges only when the review declares `judgment-day`.

A re-check reports only new blockers, plus at most three lines for defects a user would meet. It does not open the earlier `should` and `follow-up` rows. It starts from the last judged head, also when that dispatch never reached the build's receipt or the reviewer was reaped.

Flags of `hw review`:
- `--at <sha>` reviews a past head. The build's receipt is not touched, so it never satisfies `hw done`'s merge gate.
- `--model <m>`, `--effort <e>` and `--account <name>` override the reviewer's defaults.
- `--no-report` routes it as it does for a dispatch.
- A build gets at most three reviews: the first and two fix rounds. A fourth is refused: after a third `changes-needed`, `hw status` lists the build as ESCALATED with its open blockers until the brainer rules: land as is with follow-ups (`hw done --accept-review`), or a fix that names one cause, whose review takes `--lift-cap "<the cause>"`.
- On a train lane the suite runs on the build's head while it is reviewed, so an approve whose tree it verified lands with no second suite.

`hw done` offers the merge only for an approved review at the branch head, an opt-out, or `--accept-review "<why>"`, which only a brainer may pass. Code already read is not sent again: see the [decision table](CONCEPTS.md#review-tier).

## Close a task

A task reported and you have read the report.

```sh
hw done myapp first-task
```

`hw done` closes the pane, and says whether it ran the brief's verification, reused an earlier result or skipped it: a clean, approved head stands in for it. It refuses a task that never reported, a pane that is still working, or one where turns ended after the report; `--force` is the only exit. It waits up to 60 seconds (`HW_DONE_TURN_WAIT`) for the report's own turn to end. A merged, clean task is then reaped as `hw reap --apply` would, with its outputs archived and its database dumped first.

- `--drop-db` drops the task's database.

Merging is yours. When `hw done` prints «Merge it», merge the branch the way you merge anything.

## Merge a batch with the train

Several tasks reported and you want them merged and tested together. The train serves only a lane whose checkout is the brain itself; in any other repository, merge each branch yourself or open a pull request.

```sh
hw train add mybrain parse-csv
hw train add mybrain add-schema
hw train status mybrain
hw train push mybrain
```

`add` merges a reported task's branch into `train-mybrain`. Only a `setup/suite-data/test-budgets.json` conflict is resolved; any other is named with the task that should resolve it. `push` takes the tasks on the [train](CONCEPTS.md#train) one at a time: it runs the tests that task's diff reaches on your base plus the task, then moves the base to it, keeping uncommitted edits in your checkout. It pushes nothing to a remote. A red sends back only its own task, with its red jobs, and the rest land; `hw train status mybrain` lists the ones sent back until `hw train add` puts one back ([REFERENCE](REFERENCE.md)).

## Clean up after merging (`hw reap`)

Merged tasks left worktrees, branches and databases behind.

```sh
hw reap myapp            # previews the whole lane
hw reap myapp --apply    # removes it
```

For a merged task, [reaping](CONCEPTS.md#reap) removes only what is provably safe: clean and unoccupied. It also removes the dirty or unmerged worktree of a task that reported over 24 hours ago: its uncommitted work is archived first, and its branch stays. Archives over 30 days old are deleted, so read the preview before `--apply`. It archives `.artifacts` and `qa-report` to `archive/<lane>/<task>/` beside the work directory, and dumps a provisioned database, before it removes anything. Occupied work, and dirty or unmerged work of a task that has not reported, is never removed.

- `hw sweep [--apply]` closes the tabs of runs that reported. It removes no files.
- `hw status` names worktrees outside their repository's canonical root; move one with `git worktree move`.
- To archive a finished brief, `mv` it (`git mv` if your brain is a repository) to `briefs/archive/<yyyy-mm>/`. An archived task does not launch; move it back to restore it.
- `hw status` starts a reap in the background, once a day, for a lane over its worktree threshold.

## Reopen brainers

A Claude Code brainer is open without the cockpit, or the machine rebooted. For Pi, see [personal Pi continuity](#use-continuity-in-a-personal-pi-brainer).

```sh
brain relaunch --all          # every idle Claude Code brainer, in place
brain relaunch myapp --dry-run
brain myapp --resume <session-id>
brain restore --dry-run       # after a reboot of a machine that runs the herdr app
```

- `brain relaunch` resumes each idle brainer's own session under its own account (`CLAUDE_CONFIG_DIR`). A working pane is skipped and named, and a pane whose agent was stopped but did not come back is reported `FAILED` with a non-zero exit. Executors are not relaunched.
- `brain <lane> --resume <id>` is the single-lane form. It exits 75 when it did not start.
- `brain restore` resumes every lane's last conversation into its `brain-<lane>` terminal in one command. The cockpit mod runs `brain restore --on-start` every time the app starts, so nobody has to type it. It restores once per core holder, only lanes whose terminal the core kept, and writes what it did to `~/.cache/hw/brain-restore.log`.
- A lane's last conversation is the newest transcript under its own directory or under the old directories its `brain_aliases` name.
- With the herdr server off, `brain <lane> --resume <id>`, `brain relaunch` and `hw status` use the app's core instead of refusing.

The cockpit mod needs Claude Code 2.1.289 or newer: below that, `brain` prints `cockpit needs claude >= 2.1.289` and opens without it. To open a brainer without it on purpose, set `FOREMAN_COCKPIT=0` or pass `brain <lane> --no-cockpit`.

## Replace a brainer's agent

A brainer's agent is stuck, or you want a fresh one in the same place.

```sh
brain myapp --reset            # replaces the agent, keeping the space, tab and pane
```

- `--reset` refuses when executors of the lane have not reported yet, because their return address is this pane. `--force` resets anyway.
- `--self` resets the brainer from inside its own session: it is armed now and performed by a detached process once the turn ends.

## Keep a brainer's agreed state

Keep standing orders and facts in the brainer's ledger, and pending work in the lane's work list, so neither is lost when the conversation compacts.

Run `ledger` from `<brain>/<lane>`, or pass `--lane <lane>`.

```sh
ledger add order "Never merge on Fridays"
ledger add fact "The staging database resets nightly"
ledger show
ledger done 2                # remove the fact, if show lists it as entry 2
```

The [brainer's ledger](CONCEPTS.md#brainers-ledger) is `<brain>/<lane>/ledger.md`. Foreman restores the whole ledger at start, resume and compaction. Record orders that outlast the current task immediately in the operator’s own words with `ledger add order`, using `--expires YYYY-MM-DD` for an end date or no date for a permanent order; ask if the term is unclear, and skip orders for a single task. `ledger done` removes an order or fact, not a work item. A write past 4096 bytes warns, and one past 32768 is refused. Claude brainers launched by `brain` get up to four numbered hook pages of at most 9,500 bytes each. Pages may arrive out of order; an entry split across pages has a numbered continuation. If a densely packed ledger needs more than four pages, page four tells you to run `bin/ledger show`. Pi and agy get the whole ledger in one message; Pi restores it before the next model call after an in-run compaction.

**Reports and follow-ups.** A report's `Findings:` line lists its findings, separated by `|`, or says `Findings: none`. Findings go into the lane's work list. Run `ledger work ready` to see ready work, including findings and their IDs and versions.

Use `ledger work decide` to assign a finding an owner, target version and acceptance criterion. Once you have checked the result against that criterion, run it again with closing evidence. Use the ID and current version from `ready` each time. For example:

```sh
ledger work ready
ledger work decide finding/20261228-120000-101:done/1 1 '{"Evidence":"The export needs a usage example","Plan":{"Owner":"docs maintainer","Target":"2.6","Criterion":"The guide shows how to export CSV"}}'
ledger work ready
ledger work decide finding/20261228-120000-101:done/1 2 '{"Evidence":"Checked that the published guide includes a working CSV export example"}'
```

For work that did not come from a report, register a goal with a stable ID and the evidence for doing it:

```sh
ledger work goal update-install-guide "The operator asked for installation instructions for new users"
ledger work ready
```

The new goal's first step is to define how you will know it is done.

## Keep the memory honest

`hw status` audits the brainer's memory, read-only, and prints one line only when it has drifted: a memory with no `type:`, a `project` memory past its `expires:` date, a memory that repeats a ruling, or engram holding many pending conflicts or reports saved without a `topic_key`.

The judgment that line asks for is a skill, `_skills/memory-retro/SKILL.md`. Copy that directory into your brain's `.claude/skills/` and ask the brainer for a memory retro. Memory itself needs engram: [Memory (engram)](INSTALL.md#memory-engram).

## Add a lane

You want another line of work with its own brainer.

```sh
./install.sh --brain ~/brain --lane docs --repo ~/code/docs
```

Running it again with another `--lane` and `--repo` adds a [lane](CONCEPTS.md#lane); running the same command twice changes nothing. In a terminal a new lane is asked three things (`--operator`, `--min-model`, `--requested-by`): [What it asks](INSTALL.md#what-it-asks). A lane that has no repository is `repoless`: it has no checkout and no worktree. Every other setting of a lane is one row of [the lane table](REFERENCE.md#customizing-a-lane-projectsjson), and `hw`, `brain` and the invokers read the file once per process.

## Add an org chief

You have several lanes for one organisation and want one brainer over them. Read [the org chief role](#org-chief-role) first, then do not add one unless an order regularly crosses lanes: an order for one lane goes straight to its brainer.

Add a repoless lane whose `org` is the organisation's key in `orgs`, the same `org` as the lanes it covers, and give it a lane folder with its `CLAUDE.md`, an empty `decisions.md` and `briefs/`:

```json
"acme": {"org": "acme", "repoless": true, "space": "acme-chief", "engram": "brain", "account": "default"}
```

The `CLAUDE.md` says that the chief reads each lane through `ledger --lane X show`, `hw reports X --no-repair` and engram; sends orders with `channel-send claude <brain>/<lane> - "<message>"` carrying the person's exact words and the date; and never writes another lane's files, dispatches an executor or launches a brainer. Derive its lane set from `projects.json` (`org` equal to its own, minus itself); never list lanes by hand. This is a convention, not a guard: nothing stops it breaking those rules, so the file has to say them.

### Org chief role

An org chief is a brainer, not a third role. It gives you three things: a status across the lanes of one org from one question, a meeting transcript split so each lane receives only its items, and one paste for an order that crosses lanes. It does not dispatch, because a brief is the contract of one lane and that lane's brainer writes it; the chief routes your words and the lane decides what to build. The receiving brainer records the order in its own ledger; the chief tracks the handoff in its work list until that ledger shows the order. `channel-send` exit 1 may be retried, exits 4 and 5 never.

## Give every executor of a lane one rule

A rule holds for every task of a lane, such as a pull request template, and you do not want it copied into each brief and forgotten in one of them.

Put it in the lane's `brief_note`: `hw` appends it to the preamble of every prompt it builds for that lane, including a task sent with `hw next`.

```json
"myapp": {
  "space": "myapp",
  "checkout": "~/code/myapp",
  "base": "main",
  "brief_note": "Open every pull request with .github/pull_request_template.md and keep its headings as they are. Do not add sections of your own."
}
```

`hw <lane> <task> --dry-run` shows the note inside the prompt. The note is plain text, one string, with no tokens expanded.

## Run pi or Antigravity as the executor

A lane's executors default to Claude Code. To use another agent:

- pi: `hw <lane> <task> --brief <path> --agent pi`, or `"vendor": "pi"` on the lane. foreman does not install it: run `herdr integration install pi`.
- Antigravity CLI: `--agent antigravity`, per dispatch. It runs on the herdr app only. Antigravity (`--agent antigravity`) is experimental: it works as before and may change or leave in a minor version.

Both have limits that Claude Code does not. The Antigravity executor is not at full parity ([L4](KNOWN-LIMITATIONS.md#l4-an-antigravity-cli-executor-is-not-at-full-parity)): it refuses `kind: review` briefs, and a review of its build runs on Claude Code.

## Use continuity in a personal Pi brainer

In `projects.json`, set the existing lane's `account` and `pi_profile` to `personal`. Set `turn_close` to `observe` to start. Launch with `brain myapp --agent pi`; the lane's `vendor` does not pick the brainer. Omit `turn_close` to leave the tool off. Claude Code remains the default.

Ask the brainer to use `turn_close` as its last tool call, with `{"remaining":"none"}` if the turn leaves nothing new, or with 1–32 items in `open`, `human`, `wait`, `done` or `dropped`. A `wait` needs a live, unreported run and a deadline no more than one hour away. For another lane's run supply its `lane`, herdr app `terminal` and exact `run` ID. See [lane settings](REFERENCE.md#customizing-a-lane-projectsjson) for the two modes.

The tool grants no permissions. `none` does not clear existing items and cannot be checked against unregistered promises. A live idle session can be prompted again under `enforce`; a missing Pi process cannot. Check `hw status` and the run's receipt; resume a known Pi transcript explicitly with `brain myapp --agent pi --resume <session-id>`, rather than relying on automatic restore.

## Run a goal to the end with `ledger work`

The [autonomous loop](CONCEPTS.md#the-autonomous-loop) holds the steps a brainer still owes. Turn it on from a [personal Pi brainer](#use-continuity-in-a-personal-pi-brainer); once migrated, the lane keeps its loop on Pi or Claude Code, whatever its `account`. You run these commands in that lane's brainer ([L9](KNOWN-LIMITATIONS.md#l9-the-autonomous-loop-runs-only-in-a-migrated-lane)). The lane here is `myapp`.

**1. Turn it on, once per lane.** Open the brainer with observation on, so that the first goal can be registered. `work migrate` then imports it into the new book. It needs the lane's `ledger.md` too, so record an order first.

```sh
HW_CONTINUITY=observe brain myapp --agent pi
ledger add order "Ship the CSV export"
ledger assign add csv-export goal "Ship the CSV export"
ledger work migrate
```

After this, the older `assign`, `item` and `turn-close` declarations are refused. `ledger work rollback-migration` undoes it, only before anything new is written to the book. A later goal starts with `ledger work goal <id> <evidence>`.

**2. See what is ready.** Each step has an ID and a version. Every command that changes a step takes both, so a stale command is refused.

```sh
ledger work ready
```

The answer is JSON: `ready`, and `steps` with `ID`, `Action` and `Version`. The first step of a new goal is `csv-export/define-criterion-1`. The loop also offers steps by itself when a turn ends; its message names the step, the version, a claim token and the command. While that claim is live, add the token to the command: as the last argument, or as `Token` in the JSON.

**3. Write the done criterion.**

```sh
ledger work criterion csv-export/define-criterion-1 1 "The export command writes a CSV file and its test passes"
```

**4. Decide the next step.** The decision is JSON with `Evidence` and one outcome: a `Successor` to dispatch, `FinishGoal`, or `WaitUntil` (RFC3339, at most 24 hours ahead).

```sh
ledger work decide csv-export/decide-2 1 '{"Evidence":"one build is enough","Successor":{"ID":"build","Task":"csv-build"}}'
```

**5. Dispatch it.** Write the brief `csv-build`, then launch it as usual. The loop binds the launch to the pending step by its brief name. With `--work-claim`, taken from the loop's message, you name the step exactly.

```sh
hw myapp csv-build
```

If the delivery is uncertain, leave the reservation in place and do not send again. After the deadline the step asks for a check, which you record with `ledger work verify <step> <version> "<evidence>"`.

**6. Evaluate and finish.** When the executor runs `done-invoker`, `ledger work ready` lists an `evaluate` step named `attempt/<run id>-t1`. Read the report, check it against the criterion, and finish the goal with the version that `ready` shows.

```sh
ledger work decide attempt/<run id>-t1 <version> '{"Evidence":"the report and the test output meet the criterion","FinishGoal":true}'
```

If it falls short, give a `Successor` instead.

**Steps that need your authority.** A successor can carry `"Requirement":{"Category":"expense","Action":"buy the license","Scope":"csv-export"}`. Once no other step is pending, the loop's message quotes the order to record with `ledger add order`.

**Drop a step.** Record an order that contains `revoke:<step>`, read its number with `ledger show`, then run `ledger work revoke <step> <version> order:<n> "<who>: <why>"`.

## Use the herdr app

foreman also runs from [herdr's desktop app](https://herdr.dev), beside the terminal UI. In a terminal the app opened, `brain <lane>` opens the lane's brainer there and `hw` launches its executors in app terminals of their own. A report, an ask, a ruling, `hw next`, `hw done` and `hw revive` go through the same commands as in the terminal UI. A report sent while the brainer is closed arrives when it reopens.

With the app installed, `install.sh` adds the layouts C, D and G, whose cockpit draws your executors inside it ([`herdr-app/`](../herdr-app/README.md)). Without the app, `brain <lane>` opens the brainer in a herdr pane. The app route does not do `--placement here`, `brain --in-pane` or `hw revive` of an agent other than Claude: use a herdr pane for those.

To upgrade foreman itself, see [Upgrading](INSTALL.md#upgrading): it is installation, not a how-to.
