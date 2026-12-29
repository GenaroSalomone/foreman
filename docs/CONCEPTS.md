# Concepts

What the words mean, and why foreman is built the way it is. The glossary comes first: every other page links its
entries instead of defining a word again. To do something, go to [HOW-TO.md](HOW-TO.md); to look something up, go to
[REFERENCE.md](REFERENCE.md#commands).

## Glossary

Each word has one meaning. A word in backticks is a literal (a key, a flag value, a file name) and keeps its spelling,
because the [2.x promise](REFERENCE.md#what-2x-promises) covers it.

**The six words**

### brainer
The long-lived agent session that plans one lane. It reads your code and writes briefs, and a guard refuses its careless writes to your repository.

### executor
An agent session that `hw` launches for one task. It works from one brief, in a worktree of its own, and reports back to its brainer.

### brief
The file an executor works from, `<brain>/<lane>/briefs/<task>.md`: frontmatter keys, then Goal, Limits, Done when and Verification. Its keys are listed under `hw help flags`, and [BRIEF-TEMPLATE.md](BRIEF-TEMPLATE.md) is a skeleton to copy.

### worktree
The git worktree that `hw` creates for one task, on its own branch, in the work directory (`~/work/<lane>/<task>`), outside your checkout. In herdr, a workspace is a different thing: see [space](#space).

### review
The independent check of a build. `hw review` starts a fresh reviewer (Opus at medium by default on Claude lanes) on the branch tip, and the reviewer writes `review.md`, whose first line is the [verdict](#verdict).

### merge
Your step, never foreman's: `hw done` closes the task and offers the merge, and you merge it.

**Places and names**

### brain
The directory that holds your lanes' briefs and memory files and foreman's copy of its own tools, usually `~/brain`, outside every repository. `brain` in backticks is the command that opens a brainer in it.

### lane
A line of work with its own brainer and its own entry in `projects.json`. It is usually one repository, or none (`repoless`).

### work directory
The directory beside the brain (`~/work`, the `work` key of `projects.json`) that holds every task's worktree and the [dispatch ledger](#dispatch-ledger).

### space
The herdr workspace a lane's tabs open in, named by the lane's `space` key.

### base
The branch a task's worktree is cut from, and the one its review is measured against (the `base` key, `--base`, a brief's `base:`).

**Roles and programs**

### agent
The program that runs a brainer or an executor: Claude Code, pi or the Antigravity CLI (experimental: it may change or leave in a minor version). The lane's `vendor` key names its default agent, and `--agent` picks one for a single dispatch.

### subagent
A helper an agent starts inside its own session, such as `cheap-explorer` or a lane's `qa-tester`. Write "subagent", never just "agent".

### specialist
A subagent that one of the lane's specialists defines for one job, such as `qa-tester`: a file in the lane's specialists (in the repo's `.claude/agents/` or linked from the brain's `<lane>/.claude/agents/`).

### account
The Claude Code configuration (`CLAUDE_CONFIG_DIR`), set by `account` or by Claude's dispatch flag `--account`: `default`, or `personal` for a second login. A Pi brainer uses the lane's declared `account` to select [personal features](HOW-TO.md#use-continuity-in-a-personal-pi-brainer), not to log in to Claude.

### operator
The person an agent leaves a decision to (the `operator` key). These pages say "you"; "operator" appears only as the key's name.

**A task, start to finish**

### task
One unit of work: a name, a brief and the runs that work on it, usually with a branch and a worktree. It is the `<task>` in `hw <lane> <task>`.

### dispatch
Launching an executor on a brief with `hw <lane> <task> --brief <path>`. `--dry-run` prints the dispatch and builds nothing.

### run
One launch of an executor, named by a run id (`<yyyymmdd>-<hhmmss>-<pid>`). Its manifest, receipt and reports are in the run directory, `.hw/<run id>/` in the task's directory.

### placement
Where the executor's agent sits: the lane's tab (`project-tab`), a legacy space, or `here`. Placement is independent of [isolation](#isolation).

### isolation
What the task gets of its own: a worktree (`--worktree new|none`) and a database (`--no-db`). Read-only work runs with neither.

### ask
One question an executor sends its brainer with `ask-invoker "<question>"`. Each task gets three, and the executor ends its turn until the answer arrives.

### challenge
An executor's objection to something its brief forbids, with the evidence against it: `ask-invoker --challenge "<what the brief forbids> :: <evidence>"`. It has a budget of its own.

### ruling
The brainer's answer to a challenge or a blocked report, or a correction to a working executor, sent with `hw ruling <pane> "<text>"`. A ruling says either that the prohibition stands, and why, or that it is lifted, and what is now allowed.

### invoker
One of the two commands an executor uses to reach its brainer: `ask-invoker` (an [ask](#ask) or a [challenge](#challenge)) and `done-invoker` (the [report](#report)). `channel-send` is the delivery tool they and the cockpit use, not an invoker.

### report
What an executor sends with `done-invoker`: done, or blocked with `--blocked`, plus a summary of at most 900 characters. It arrives in the brainer's session, with no polling.

### outbox
Reports written to disk that never reached a brainer. `hw outbox` lists them, `hw outbox flush --to <pane>` redelivers them, and `brain <lane>` flushes them when it opens.

### receipt
What `hw receipt <lane> <task>` prints: what the run measured (model, account, review tier and more) next to what was dispatched.

### train
The branch `train-<lane>`, only for a lane whose checkout is the brain itself, where an approved build lands without you. `hw train add` merges reported tasks into it, and `hw train push` lands them one at a time: each runs the tests its own diff reaches, on the base plus that task, and a red sends back only that task.

### reap
Removing what a lane's finished tasks left behind: `hw reap` previews it and `--apply` does it. A merged, clean task loses its worktree, branch and database; a dirty or unmerged worktree is archived and removed a day after its task reported, and its branch stays.

### sweep
Closing the tabs of runs that have reported: `hw sweep`. It removes no files.

**Review**

### verdict
The first line of a review's `review.md`: `approve` or `changes-needed`. The word means nothing else.

### review tier
The size of a review, set by the build's code-only lines: `0` (no review), `S` (1-400 lines) or `L` (more). A larger review tier adds [review pieces](#review-piece).

Whether a review is sent at all, for code already read, is one table (the same rules print under `hw help commands`; `hw help review` is not a topic):

| The diff | What happens |
|---|---|
| No code (docs, changelog fragments, briefs) | None owed; `hw done` closes it without `--accept-review`. |
| A clean rebase of an approved head | The approval carries; no new review, `hw done` offers the merge. |
| A fix round of up to 40 code-only lines after an approve | Not sent. Read it, then close it with `hw done --accept-review "<why>"`, or run `hw review`. |
| More than 40 code-only lines after an approve | Not sent; the report names the `hw review` command, yours to run. |
| After a `changes-needed` | An automatic re-review of the delta since it. |
| A guard, hook, secret, vault, credential, auth, send (`channel-send`, `publish`) or install path | A full review, whatever the rows above say. |

A review launch does not wait for the load1 cap; the live-executor cap and memguard still hold it.

### model tier
A rung of the Claude model ladder: haiku, sonnet, opus, fable. pi and Antigravity map their own models onto it; "top model tier" means opus and fable.

### review piece
One extra pass a review runs: `thermo`, `tests`, `ponytail`, `pstack`, `comment-sicko` or `qa`. The review tier, the brief's `review:` and the lane's `review_default` add them.

### Judgment Day
An optional blind review by two judges who read the same diff and never see each other's findings. A brief asks for it with `review: judgment-day`.

**Safety and plumbing**

### guard
A hook that refuses a write: the repo guard stops a brainer writing to your repository, and the brain guard stops a product executor writing to the brain. It is a tripwire, not a boundary ([L2](KNOWN-LIMITATIONS.md#l2-the-guards-are-a-tripwire-not-a-boundary)).

### hook
A command that Claude Code or pi runs on an event (Stop, SessionStart, before a tool call). foreman's guards and its report delivery are hooks; a hook of your repository's own is a "git hook".

### secret
A credential that a brief names as a Bitwarden item (`secrets: [<item>]`, folder `agents`), never as a value. An executor reaches it only through `hw secret run`.

### handle
The name of a macOS Keychain item. A dispatch refuses a brief naming one that does not resolve, and never reads the value.

### suite
A lane's test command, run with `hw suite <lane> -- <cmd>` behind that lane's suite lock, so only one runs at a time.

**The ledgers: two things, two names**

### dispatch ledger
One line per real dispatch, in `~/work/.hw-ledger/<lane>.jsonl`. `hw status` reads it.

### brainer's ledger
The brainer's orders in force and facts handed over live in `<brain>/<lane>/ledger.md`. Pending work and findings live separately in the lane's work list (`obligations.json`).

Foreman reloads the ledger at session start, resume and after compaction; Claude's fourth page points to `bin/ledger show` if there is more.

**herdr and the cockpit**

### herdr
The terminal multiplexer that foreman opens every brainer and executor in, in its terminal UI or its desktop app.

### pane
The herdr terminal area that one agent runs in, named by the id that `hw status` prints, and written `<pane>` in commands. In the herdr app the same thing is an app terminal.

### tab
The herdr tab a task's pane opens in.

### the herdr app
herdr's desktop app. foreman runs in it as well as in the terminal UI.

### cockpit
The panel inside a Claude Code brainer: one card per executor, and a band that names the one that needs you. It ships as a Claude Code mod, the cockpit mod.

**Memory**

### memory
What engram keeps across sessions: a brainer's context and an executor's findings. foreman runs without it, and then nothing is saved.

### memory label
The label a lane's memories are filed under, set by the lane's `engram` key. engram calls it a `project`.

**Names you may see in output**

These are not concepts. They are listed so that a name in a message can be looked up.

| Name | What it is |
|---|---|
| `hw-core` | The Go binary that `hw`, `brain`, the invokers and `channel-send` run in. |
| `channel-send` | The delivery tool that carries reports, asks, replies and rulings into a pane. |
| `hc`, herdr-core | The herdr app's backend process, and its command line. |
| `cheap-explorer` | The read-only subagent that every executor is given, on its agent's cheapest model tier. |
| `.hw/<run id>/` | A [run](#run) directory. |

## How a task flows

The brainer writes a brief; `hw` creates a worktree and branch outside your checkout, opens a herdr tab and starts the agent.
The executor commits on its branch, asks with `ask-invoker` if it needs a decision, and ends with `done-invoker`, whose report
reaches the brainer without polling. `hw done` checks the review and verification and closes the tab; merging is up to you, and
`hw reap` then cleans up the lane.

![foreman architecture: you talk to a brainer, guarded against stray writes to your repository; hw dispatches its briefs to executors, with a worktree per build; reports come back through done-invoker and ask-invoker, builds that change code get an independent review by default, you merge the approved work, engram is optional memory, and herdr hosts every session](foreman-architecture.png)

You do the planning and the merge, and nothing else is yours. Everything in between is a command you can read: [HOW-TO.md](HOW-TO.md) walks it goal by goal.

## Why the brainer cannot write

A brainer that could edit your repository would plan and build in one context, with no brief between the idea and the change. foreman splits the two roles: the [brainer](#brainer) reads and plans, and an [executor](#executor) builds in a [worktree](#worktree). A [guard](#guard) enforces the split. It refuses the brainer's writes and git mutations inside a protected repository, and it refuses a product executor's writes into the brain.

The guards read the tool call they are shown, so they stop the careless write and not a process that works to get around them. They are a tripwire, not a boundary ([L2](KNOWN-LIMITATIONS.md#l2-the-guards-are-a-tripwire-not-a-boundary)). [THREAT-MODEL.md](THREAT-MODEL.md) says what they stop, what they do not, and the one way an executor's report can carry hostile text back to the brainer. For a hard boundary, give the agent an account or a mount that cannot write.

## Isolation and placement

Two choices are separate. [Placement](#placement) is where the agent sits: the lane's tab, a legacy space, or `here`, which splits your pane. [Isolation](#isolation) is what the task gets of its own.

By default a task gets all of it. The worktree is `<work>/<lane>/<task>`, outside your checkout and outside the brain. Its branch is `task/<task>`, cut from the lane's [base](#base). A lane that provisions databases gives it a database of its own, so two tasks never share state. Read-only work, such as a browser audit or a review, needs none of it: `--worktree none --no-db` gives a full tab with no branch, no dependency install and no database. [Reap](#reap) says what `hw reap` removes afterwards, and when.

## How reports arrive

An executor reaches its brainer with two commands, the [invokers](#invoker). `done-invoker` sends the [report](#report). `ask-invoker` sends an [ask](#ask) or a [challenge](#challenge), and the executor ends its turn until the answer arrives. Both deliver through `channel-send`, which writes into the brainer's pane and proves the delivery in the receiver's own transcript.

There is no polling, because nothing waits. A report is text that arrives in the brainer's session as its next prompt, and the brainer does other work until then. One that cannot be delivered is written to disk, and `hw outbox` lists it. `hw outbox flush --to <pane>` redelivers it, and `brain <lane>` does that when it opens. A report is capped at 900 characters and carries no code fences, which limits what a hostile report can smuggle in but does not stop it ([THREAT-MODEL.md](THREAT-MODEL.md#injection-content-that-carries-instructions)).

`hw` has exactly one failure code. Every refusal exits 1, so a script can branch on the status alone. Exit 0 means the thing was done, and the two usage exits (2 and 64) are not refusals.

`channel-send` says more, because its callers branch on it. Exit 0 is delivered. Exit 1 is not delivered, with nothing landed and nothing lost, so a retry is free. Exit 4 is delivered and provably in the receiver's session while its turn failed, so do not resend. Exit 5 is unconfirmed: the receiver may yet have the message, so do not retry blindly.

## Why every build is reviewed

A builder checks its own work against its own understanding, and that is the check most likely to miss. So by default, when a `kind: build` task that changes code reports done, `hw review <lane> <task>` starts a fresh [review](#review) on the branch tip: a new session that has read nothing the builder said (by default, Opus at medium on Claude lanes). Its first line is the [verdict](#verdict): `approve` or `changes-needed`. `hw done` offers the merge only for an approved review at the branch head, an opt-out, or a brainer's `--accept-review "<why>"`. An approval carries over to a later head that changes no code. The gate holds back the merge instructions, not git.

The size of the review follows the size of the change. The [review tier](#review-tier) counts code-only lines (docs, decisions, briefs and changelog fragments do not count). Review tier `0` is no review, `S` runs `thermo` and `tests`, and `L` adds `ponytail` and two `pstack` principles. The brief's `review:` key and the lane's `review_default` add [review pieces](#review-piece) on top, and `review: judgment-day` has the reviewer run [Judgment Day](#judgment-day), a blind review by two judges. The one opt-out is `review: none` with a `review-skip: <why>` line.

The builder runs none of this itself. It closes with its own tests and, on Claude Code, `/simplify`. A review that the builder could run on its own work would be the builder's judgment again.

## Models and delegation

Every executor, on every agent, is handed a read-only `cheap-explorer` [subagent](#subagent) on its agent's cheapest [model tier](#model-tier) (Claude Code: haiku; pi:
`deepseek-v4.1-flash`), and the prompt `hw` prepends names it and says which job goes where:
search and mapping to the explorer, edits and tests to a mid model tier, design and the verdict to
the executor. The role lives in the brain (`_agents/cheap-explorer.md`) and reaches each
agent through its own per-launch mechanism, so nothing is written into a product repository. The
dry run's `explorer` line says what reached the launch, or `NOT INJECTED` and why; a brief
can require it with `requires-agents: subagent:cheap-explorer`.

A `kind: build` task refuses the top model tier (opus, fable) unless it says why: pass
`--top-tier-why "<reason>"`, or put a `top_tier_why:` line in the brief's frontmatter. The
prompt asks for delegation and nothing forces it, and the ceiling reaches only models `hw` can
rank.

## Memory and ledgers

foreman keeps what it learns in four places, each with one job.

- **engram** is the [memory](#memory): a brainer's context and an executor's findings, kept across sessions. It is recommended, not required. Without it every report still reaches the brainer, but nothing is saved and the next session starts cold. A lane files its memories under its [memory label](#memory-label).
- **`decisions.md`**, at `<brain>/<lane>/decisions.md`, holds what the lane decided, what that rules out, and what would reverse it. It is a file in your brain, so it is read, diffed and committed like code.
- **The brainer's ledger** holds the brainer's agreed state, which would otherwise live only in a conversation that compacts several times a day.
- **The dispatch ledger** holds one line per real dispatch, so `hw` can say which briefs were never dispatched, are in progress or are done.

## The autonomous loop

A [brainer](#brainer) only acts when something gives it a turn. The autonomous loop keeps the work it owes in a book on disk, `obligations.json` in the lane's directory, and asks that book for the next step when a turn ends. `ledger work` reads and writes it. It is opt-in and limited to some lanes ([L9](KNOWN-LIMITATIONS.md#l9-the-autonomous-loop-runs-only-in-a-migrated-lane)); [HOW-TO.md](HOW-TO.md#run-a-goal-to-the-end-with-ledger-work) walks one goal through it.

### Obligation and attempt
An obligation is one step the brainer still owes a [goal](#verifiable-done-criterion): define it, decide what is next, dispatch a brief, or evaluate a result. It stays pending until it is resolved. An attempt is one launch of an executor for it, named by run and task number, with its delivery receipt and its report.

**The problem it solves:** one record stood for both "send this" and "wait for it and judge it". A report, or a launch that may not have arrived, looked like the end of the work, or the same brief was sent twice. Here a proven delivery resolves only the dispatch, and opens a second step to evaluate the result.

### Verifiable done criterion
Every goal carries an acceptance text, written before anything is dispatched. A goal is finished only by a decision that follows a delivered `done` report, with no other step of that goal pending.

**The problem it solves:** an agent declared the work finished because a turn ended or a message said so, and nobody could say against what. Now the text is written first, and the brainer records the evidence against it. The code checks that the report exists and is authentic; judging it against the text is still the brainer's job.

### Lease
When the loop offers a step, it claims it for one brainer for a minute, under a token. Another brainer cannot take it while the claim is live. A dispatched attempt has a deadline of one hour; after it, the loop asks for the attempt to be checked, not sent again.

**The problem it solves:** two wake-ups picked the same step and launched the same brief twice. And a launch whose outcome was never known stayed "in progress" for ever.

### Backoff
A turn that ends with a claimed step unchanged counts as a repetition. From the second one, the step is offered again only after a delay: one minute, then double each time, up to one hour. The step stays pending, and you get one notice.

**The problem it solves:** a brainer that could not move a step was asked for it again and again, at full speed, and each round cost a model turn and changed nothing.

### Event wake
The loop asks the book again when something can have changed: a turn ends, a report arrives, a deadline passes, or a toolchain install that a dispatch waits for appears. A Pi brainer also checks while idle, once a minute and when the book, the orders or the reports change. A Claude Code brainer checks at the end of a turn ([L10](KNOWN-LIMITATIONS.md#l10-a-claude-code-brainer-has-no-idle-check)).

**The problem it solves:** a brainer launched work, its turn ended, and nothing woke it when the report arrived or when the report never came.

### Human boundary
A step can declare that it needs your authority, as one of three categories: `expense`, `third-party` or `irreversible`, with the exact action. It is not offered until a live order in the [brainer's ledger](#brainers-ledger) names that category, scope and action. When every pending step waits on such authority, you get one message that says which order to write.

**The problem it solves:** an agent either stopped to ask about ordinary work and waited for you, or went ahead with something that spends money, involves another person or cannot be undone. Only these three stop the loop, and an order for one action covers no other.

### Single continuation predicate
One function answers "is there a step that is authorized, ready and unowned?". The end of a turn, the idle check and `ledger work ready` all call it.

**The problem it solves:** separate counters and checks disagreed. One said the turn could close while another held that work was left, and the brainer went quiet with work it owed. A declaration or a closing sentence now changes nothing in the book.

## How it compares

| | Isolation | Guards the brainer | UI |
|---|---|---|---|
| **foreman** | worktree and branch per task | yes | the herdr app or panes |
| [claude-squad](https://github.com/smtg-ai/claude-squad) | tmux and worktree per agent | — | TUI |
| [Conductor](https://www.conductor.build) | isolated workspaces | — | macOS app |
| [uzi](https://github.com/devflowinc/uzi) | worktree per agent | — | CLI and tmux |
| [container-use](https://github.com/dagger/container-use) | container per agent | — | terminal and web |
| [vibe-kanban](https://github.com/BloopAI/vibe-kanban) | branch per task | — | web kanban |
| [Claude Code agent teams](https://code.claude.com/docs/en/agent-teams) | shared checkout | plan approval | panel or tmux |

Compared from each tool's own documentation, September 2026.
