# foreman reference

Every command, flag, brief field, lane setting, environment variable and exit code, in one place. The [README](../README.md) is the tour, [TUTORIAL.md](TUTORIAL.md) walks one task, [HOW-TO.md](HOW-TO.md) reaches one goal at a time and [CONCEPTS.md](CONCEPTS.md) says what the words mean; this is the lookup. The blocks under *Commands* and *Internal* are generated from the help (`hw help <topic>`, `<tool> --help`) and a test keeps them equal to it.

Jump to: [Commands](#commands) · [Brief fields](#brief-fields) · [Lane settings](#customizing-a-lane-projectsjson) · [Environment variables](#environment-variables) · [An executor's environment](#an-executors-environment) · [Files](#files) · [The cockpit](#the-cockpit) · [Tools](#tools-foreman-works-with) · [What 1.0 promises](#what-10-promises) · [Source layout](#source-layout-for-contributors).

## Commands

Each block below is what the command prints, for a brain whose lanes are `demo` (a repository at `~/code/toy`) and the repoless `notes`. `hw help all` prints all the `hw` blocks in one page. Regenerate the blocks with `setup/export/reference --write`.

### hw: dispatch

<!-- BEGIN GENERATED: hw help dispatch -->
```text
hw — launch one executor per task, in its own tab, with its own worktree.

LAUNCH
    hw <lane> <task> --brief <path> [flags]

  The lanes differ, so the copy-pasteable form differs. These are complete
  commands, not templates with parts left out — one per lane in projects.json,
  with each default that differs from claude and a `task/<task>` branch:

    hw demo <task> --brief brain/demo/briefs/<task>.md
    hw notes <task> --brief brain/notes/briefs/<task>.md

  Add --dry-run to any of them first. It builds nothing and prints the whole
  dispatch, each field marked (chosen) or (default).

  READ-ONLY WORK — a browser audit, a review, anything that only looks:
    hw <lane> <task> --brief <path> --worktree none --no-db
        Full tab, no branch, no dependency install, no database. A judgment task
        does not need a checkout.

PLACEMENT AND ISOLATION ARE TWO SEPARATE THINGS
    --placement project-tab | legacy-space | here      WHERE the agent sits
    --base <branch>                                    the branch the worktree is
                                                       built on. Defaults per
                                                       lane (below) and is
                                                       printed in the manifest
                                                       either way. A brief may
                                                       declare it as `base:`.
        lane bases: demo main
    --worktree  new | none                             whether it is ISOLATED

                    --worktree new        --worktree none
    project-tab     the default task      a browser audit / review
    here            side-by-side+isolated --here (splits your pane)

    --tab/--space/--here still work: --here IS --placement here --worktree none.

YOUR LANES
    demo    notes
    no repository, so no worktree, no branch, no ports, no DB: notes

ENVIRONMENT
    HW_INVOKER_PANE   the brainer's pane, where every executor reports. hw
                      resolves it; export it only when hw cannot — a brainer
                      whose pane is unlabelled and sitting outside its lane
                      directory matches none of the heuristics. An exported id
                      is honoured FIRST and still checked: one that is not live,
                      or that names an executor pane, is refused rather than
                      handed to an executor as an address that goes nowhere.
```
<!-- END GENERATED -->

### hw: flags

<!-- BEGIN GENERATED: hw help flags -->
```text
FLAGS
    --brief <path>     the file the executor is given. Without it, it gets a tab
                       and nothing to do.
    --dry-run=full     the dry run (--dry-run) printing the whole manifest, not the
                       short form. Creates nothing either way.
    --agent <name>     claude | pi | antigravity. Defaults per lane; see above.
                       antigravity runs on the herdr app only.
    --model <m>        claude: an alias (opus, sonnet, haiku, fable) or claude-*.
                       antigravity: a gemini-* slug of `agy models` (default
                       is the cheapest it lists); the slug's suffix is its level.
    --model-why <s>    name the OPEN DECISION this task has to work out. The
                       manifest suggests sonnet by default and opus only where
                       one is declared, and prints the model beside the
                       suggestion so a deviation is visible before you press
                       enter. It never changes the model. Opus or fable on
                       explore, audit or design with no decision named is
                       refused (review is exempt; a model hw cannot rank is
                       not top model tier): the axis is UNCERTAINTY, not importance,
                       and `kind: audit` alone does not buy opus. The same
                       declaration lives in a brief as `decision: <what is
                       undecided>`; this flag wins over it.
    --requested-by <s> the request this dispatch answers, in the asker's words.
                       Same as `requested_by:` in a brief, and wins over it.
                       Required or warned per lane (projects.json).
    --effort <e>       how hard the vendor should think, in that vendor's own
                       form: claude and antigravity --effort, pi --thinking.
                       Levels: low|medium|high|xhigh|max, plus off|minimal for
                       pi (with none given pi sets low, and off for explore;
                       antigravity sets high, or its --model slug's level).
                       A level travels only here, in the same words on every
                       vendor: a `:<level>` written inside a model id is
                       refused, naming the --effort to use instead.
    --subagent-model <m> inherit | haiku|sonnet|opus|fable | claude-*. The model
                       a Claude executor's subagents run on when they name
                       none (CLAUDE_CODE_SUBAGENT_MODEL). Lane default:
                       `subagent_model` in projects.json, `inherit` when absent.
                       An agent that pins its own `model:` keeps it. Claude
                       Code only: pi and antigravity are NOT APPLIED. A live
                       pane keeps the one it launched with.
    --no-db            do not provision a database. Lanes that provision one:
                       none.
    --dev-server       also start the dev server of a lane where it is opt-in,
                       and allocate its HW_PORT_* ports: none
    --no-report         deliberately launch fire-and-forget: no report channel is
                        resolved or provided; status still records and classifies it.
    --report-to <pane>  deliberately route reports to a live non-executor pane
                        other than this lane's brainer; recorded as chosen.
    --keep-pane [time]  retain the pane under a bounded lease for `hw next`
    --why <reason>      (default 4h, maximum 24h). Name who/what will re-task it.
                        Each proved done-invoker report creates one next-task authority.
                        A successful `hw next` consumes that authority; the next proved
                        report re-arms a fresh task-bound lease. Expiry closes the pane.
                        A dispatched fix round (round_of:, or base: task/<parent>)
                        closes it early, with the parent family's reported panes.
    --dry-run          print the dispatch, create nothing.
    --allow-stale-hooks launch even though the worktree's versioned hook settings
                       (.claude/settings*.json)
                       invoke a binary not on PATH — recorded in the receipt
    --fresh            build a fresh executor even when a reusable one is live
                       (contaminated context, another vendor/model, deliberate
                       concurrent work — recorded in the manifest)

BRIEF KEYS (front-matter; docs/BRIEF-TEMPLATE.md lists the ones in use, this is the one owner of what each means)
    kind: build|explore|audit|review|design
                       what the task IS. A model the lane marks build-only is refused for
                       explore/audit/review. `design` + `asked: investigate` + `decision:`
                       is the consultant (opus, effort low); `design` + `asked: build`
                       meets the build ceiling (`top_tier_why:`). `build` silences the name
                       heuristic for a task like `fix-the-audit-script`.
    requested_by: "<who, date: the request, quoted>"  and  asked: investigate|build
                       what was asked for. hw refuses a dispatch without it where the lane
                       requires one and warns elsewhere; `investigate` does not implement.
    kills: product|feature|red: <what>
                       setup builds only, refused without it: the product-lane request, the
                       operator-asked feature or the landing-blocking red this build ends.
                       A fix round carries its parent's. Under --dry-run a missing or invalid
                       kills: field is a warning, not a refusal.
    base: <branch>     the branch the worktree is built on when --base is not typed (shown
                       as "(brief)"); a --base that differs is refused before anything is
                       built. Declare it on any task whose result is measured.
    agent: claude|pi|antigravity   a check against the resolved vendor, like model:.
    requires: browser|subagents|repo|database  (comma-separated)
                       what the task NEEDS. hw warns, never refuses, when the target may
                       not have it: it knows the vendor, not what the session can reach.
    authorizes: <destination> :: <operation> :: <handle|none>
                       a remote operation the operator authorized, one entry per line (a `;`
                       does not separate entries). A Bitwarden item is not a handle: it goes
                       in `secrets:`.
    secrets: [<item>, …]  Bitwarden items (folder `agents`) the task needs, by name, never a
                       value; hw checks each is there before building. The executor reaches
                       one only as `hw secret run <item> --as VAR -- <cmd>`.
    placement: project-tab|legacy-space|here   worktree: new|none   database: own|main
                       the dispatch fields as checks (the flags still choose).
    invoker: <pane>    the brainer pane that must receive the report.
    review-skip: <why> with `review: none`: the one opt-out of a build's independent
                       review; the reason lands in the manifest.
    release: prod      a brief that writes prod data or deploys to prod. REQUIRES
                       env-from: and env-to: (app uuids), env-diff: {NAME: needed|not-needed}
                       (one ruling per name that differs, no more), screens: [<name>, …]
                       (done needs $HW_ARTIFACTS/screens/<name>.png newer than the run
                       start; sub-views are fine) and qa: <brief> (hw dispatches it with the
                       release; the close waits for it to report), and an `authorizes:` line
                       covering the read: the SSH host, each app's env list, printenv in each
                       backend container, both app uuids. hw diffs the two envs at dispatch
                       and again at close; a name ruled needed that still differs refuses
                       the close. Put the precheck that PRINTS the flags in Verification.
                       Dispatched, never `hw next`.
    rehearsal-of: <release brief>  (+ its own env-from:) refused unless that env matches the
                       release's env-to, or every difference is ruled not-needed there.
    model: <m>         the model hw launches when --model is not typed (shown as
                       "(brief)"); a lane floor or --model still decides, and a
                       disagreement is refused before anything is built.
    effort: <level>    the same, for --effort: the same levels per vendor and
                       the same refusal words. A brief that declares neither
                       model: nor effort: gets one warning naming both.
    requires-agents: [primary:|subagent:]<name>[, …]
                       agents the task cannot do without. hw refuses the
                       dispatch when the executor cannot reach one from its
                       work directory, instead of warning.
    skills: [<name>, …]  skills the task needs: each must resolve for the executor
                       (worktree .claude/skills/<name>/SKILL.md, after replication, or the
                       account's user-level skills dir) or hw refuses the dispatch.
    review: judgment-day|plugins|none
                       the review, in every lane. A build owes
                       the independent review for every value, absent too
                       (`hw review`; the builder runs no Judgment Day):
                       judgment-day has the reviewer run Judgment Day; plugins
                       and list items add the plugins: review skills to the
                       review tier; none opts out only with a review-skip:
                       line. Other kinds owe none: absent = no review. Another
                       value refuses the dispatch; `rdd`
                       was removed (use judgment-day).
                       qa in the list: the reviewer runs the lane's qa-tester
                       once on its own dev server, the brief's Do and
                       Verification as cases, at 375 and 1440, captures in the
                       PR description's Review section; a failed case blocks.
                       The dispatch refuses qa in a lane with no qa-tester
                       among the lane's specialists (in the repo or linked
                       from the brain) or no devserver. A diff that
                       touches the lane's ui_paths (projects.json) gets qa added
                       to any review: list; only review: none turns it off.
                       A lane's review_default (projects.json) adds pieces to
                       every reviewer of its builds; to change one build's
                       review after dispatch, edit its brief's review: list
                       before `hw review`, never a ruling to the builder.
    plugins: [<name>, …]  installed review plugins (thermo, ponytail, pstack)
                       loaded into THIS executor only. They are an optional
                       install step, off by default (setup/vendor/plugins/install
                       or install.sh --with-review-plugins, into <brain>/plugins).
                       claude: one --plugin-dir each, hooks running natively in
                       that session (writes redirected to $HW_ARTIFACTS/plugin-state);
                       pi: one -e <plugin dir> each (skills and extension);
                       A name that is not installed refuses the dispatch before anything is built,
                       naming the command that installs them.
                       `webguide` (Chrome's modern web guidance) is guidance loaded at build time, not a
                       review piece: name it here on a brief that touches UI, never in `review:`.
    boundary: <what must never cross>
                       a build is not accepted as done without
                       $HW_ARTIFACTS/design-judgment.md naming it and ending
                       JUDGMENT: APPROVED (Judgment Day's design mode).
    decision: <what is undecided>   as --model-why.
    after: [<task>, …] the tasks of this lane the brief waits for. Before anything
                       is built hw checks each is reported (done-invoker) and
                       its branch is an ancestor of the base (a branch already
                       removed was merged); otherwise it refuses, naming which.
                       An unknown task refuses too. `--ignore-after --why` overrides.
```
<!-- END GENERATED -->

### hw: commands

<!-- BEGIN GENERATED: hw help commands -->
```text
OTHER COMMANDS
    hw                              interactive brief picker
    hw status                       what is running, and what never closed
    hw receipt <lane> <task>        what was MEASURED, next to what was dispatched
    hw log <lane> <task>            what was asked, ruled and reported, from disk
    hw preflight --json -- <hw argv>
                                    read-only check of a dispatch you have not run: prints
                                    {"level":"ok|warn|block","rules":[...]}. The rules are
                                    account-override, cut-running and dep-floor. Exits 0
                                    whatever the level; only a malformed call exits 1.
    hw review <lane> <task> [--dry-run] [--here] [--no-report] [--auto] [--at <sha>]
              [--model <m>] [--effort <e>] [--lift-cap "<why>"] [--wait[=MIN]]
                                    the independent review of a build's branch tip.
                                    done-invoker sends no review again for code already read
                                    (--auto is its call; a bare `hw review` always dispatches):
                                    · a clean rebase of an approved head: the approval carries
                                    · a fix round of <=40 code-only lines after an approve: not
                                      sent; close it with `hw done --accept-review "<why>"`
                                    · more than 40 lines: the report names `hw review`, yours to run
                                    · a diff with no code (docs, changelog, briefs): nothing owed
                                    · a guard, hook, secret, auth, send or install path: a full review
                                    The reviewer is told not to rerun a gate green on the head's tree.
                                    The reviewer runs opus, effort medium on review tier S
                                    (high with judgment-day) and high on review tier L;
                                    --model and --effort override, checked by the dispatch.
                                    --lift-cap "<why>" dispatches a 4th review of one build
                                    (3 is the cap); the reason goes in the receipt.
                                    --wait[=MIN] holds the reviewer's launch for the load cap
                                    (see `hw help dispatch`) instead of leaving the review owed.
                                    --at <sha> reviews a past head instead (a benchmark):
                                    cut locally, no origin ref needed, the build's receipt is
                                    not touched, so it never satisfies `hw done`'s merge gate
    hw outbox [<lane>]              reports that never reached a brainer, waiting on disk
    hw outbox flush [<lane>] --to <pane>
                                    redeliver them to that brainer pane (`brain <lane>`
                                    does it on open; an uncertain one is never resent)
    hw reports [<lane>]              one line per task: which reports are on disk
    hw reports <lane> <task>         the report text for one task
    hw reports <lane> --full         the report text for every task in the lane
    hw train add <lane> <task>      merge the task's branch into train-<lane>; only a
                                    setup/suite-data/test-budgets.json conflict is resolved, any other
                                    is named with the task that should resolve it
    hw train status <lane>          the tasks the train carries over the base
    hw train push <lane> [--cold]   full suite (setup/verify-for-push) on the train, then
                                    advance the base keeping uncommitted edits in the
                                    checkout; prints the remote pushes, does not run them.
                                    --cold: the suite is the cold full gate the release cut
                                    accepts (verify-for-push --full): no second one
    hw done <lane> <task> [--drop-db] [--force]
        Refuses a pane it cannot establish is free: a task that never reported,
        a pane WORKING right now, or turns that ended in it after its report
        and hw did not dispatch. --force is the only exit. A pane that only has
        not finished the turn that SENT its report is waited for (up to
        HW_DONE_TURN_WAIT seconds, default 60), then closed. The `hw revive`
        command prints BEFORE the close, not after it. After the close it reaps
        its own task exactly as `hw reap --apply` would: merged, clean and
        unoccupied, its outputs archived and its database dumped first.
    hw done <lane> <task> --keep-preview [<duration>] --why "<who still reads it>"
        Releases the AGENT and keeps the preview: tab, dev server, ports and
        database survive, under a lease that expires (default 4h, max 24h).
        For the gap between "implementation finished" and "the audit or the
        human has looked at it" — the gap that otherwise costs a whole idle
        executor per preview.

    hw preview                          what is being held, by whom, until when
    hw preview release <lane> <task> end a lease early
                                    close the tab, free the DB and ports.
                                    Removes no worktree and deletes no branch.
    hw ruling <pane> "<correction>" [--dry-run]
        Queue a correction for an executor that is STILL WORKING. Every
        queued one (up to 5 undelivered) is delivered at that executor's next
        turn end, in the order sent -- nothing is stopped, no
        session is killed, and you do not wait. This is the third exit
        `channel-send --ruling` refuses into; `hw done` is NOT one, and using it
        for a correction costs the executor its whole session context.
        For a receiver already idle or done, channel-send --ruling delivers now.
        An executor that reported --blocked is KEPT waiting: a ruling to it
        RESUMES that same task in the same session (sent now) and it reports
        again with its own done-invoker.

    hw next <pane> [--force] [--dry-run] "<task>" | --brief <path>
        RE-TASK OR REOPEN an executor with this verb and nothing else. Alive and
        reported: `hw next <pane> "<task>"` (or --brief). Its tab closed: `hw revive
        <lane> <task>` first, then `hw next`. Typing into the pane, or a
        hand-written `channel-send`, opens no task: the counter does not move, and
        the executor's next report is refused ("already notified") until it runs
        `done-invoker --retask`, which files the work as a duplicate.
        Flags may appear before or after the task text.
                                     hand the NEXT task to an executor already alive
```
<!-- END GENERATED -->

### hw: recovery

<!-- BEGIN GENERATED: hw help recovery -->
```text
RECOVERY AND CLEANUP
    hw revive <lane> <task> [--run <id>] [--dry-run]
                                    repeat a closed run's recorded cwd, env and
                                    session resume in a new tab; refuses anything
                                    not recorded (cwd gone, no session, no env)
    hw reap [<lane>] [--apply]      merge-clean worktrees, merged task branches AND loose work dirs, only where
                                    provably safe; task outputs (.artifacts, qa-report) are archived to
                                    $HW_ARCHIVE_ROOT/<lane>/<task>/ (default: archive/ beside the work dir) and
                                    verified before removal, a provisioned DB is pg_dump'ed there, then dropped.
                                    A brainer's SessionStart runs it in the background for its own lane.
                                    Closes a --blocked executor left unanswered past
                                    HW_BLOCKED_WAIT_HOURS (default 24).
    hw sweep [--apply]              close tabs of runs that REPORTED, only hw's own
    hw worktrees [<lane>] [--migrate]
                                    worktrees outside their repo's canonical root
```
<!-- END GENERATED -->

`hw train push` on a red suite ejects. It matches the red jobs to the jobs each task's diff reaches, runs those jobs again on the base plus each such task alone, and takes off the train only the tasks that are red alone, or carry one that is. A job that is red on the base alone ejects nobody. If every reaching task is green alone (an interaction or a flake), all of them are ejected. It verifies the rest again and lands it. `hw train status` lists each ejected task (when, commit, red jobs) until `hw train add <lane> <task>` puts it back. When the red reaches no task (a flake, the base's own red), cannot be pinned to one, or a live `add` holds the train, nothing is taken off and the push holds. Each push stands on the verdict of the one before it and runs only what its own diff reaches; `HW_VERDICT_MAX_CHAIN` caps that chain (see [Environment variables](#environment-variables)), and a cold run restarts it.

Whether `hw review` is sent is one decision, which `hw help commands` prints and [the review tier](CONCEPTS.md#review-tier) tabulates (`hw help review` is not a topic): no code, none; a clean rebase of an approved head, carried; a fix round of up to 40 code-only lines after an approve, not sent, closed with `hw done --accept-review "<why>"`; more than 40, named and not sent; after a `changes-needed`, an automatic re-review of the delta; a guard, hook, secret, auth, send or install path, a full review. A review launch skips the load1 cap; the live-executor cap and memguard still hold it.

`hw reap --apply` also removes a worktree whose `hw` lock outlived its dead executor, and a detached tree under the cache over 24 hours old. The dirty or unmerged worktree of a task that reported over 24 hours ago is removed after its uncommitted diff, untracked files and unrebuildable ignored files are archived to `archive/<lane>/<date>/<task>/` (its branch stays); archive entries over 30 days are pruned. Occupied work (a live pane or lease), and dirty or unmerged work of a task that has not reported, is never removed. `hw status` starts this in the background, once a day, for a lane over its worktree threshold.

### hw: exit codes

<!-- BEGIN GENERATED: hw help exit-codes -->
```text
EXIT STATUS
    0   the thing was done. For `hw next` that means the task was DELIVERED and
        the counter advanced; for a launch, that the launch request completed.
        Vendor runtime readiness may remain unestablished; read the receipt.
    1   every refusal, without exception. hw has exactly one failure code, and
        every refusal it prints comes from one `die`. So a caller may branch on the
        status alone: a gate that would not open, a container with no agent
        left in it, an agent that did not start and an unreachable pane are all
        1, and none of them is ever reported as success.
    Two usage exits are not refusals: `hw` alone with no terminal to draw its
    picker on prints the usage and exits 2; `hw <one word>` prints it and exits 64.

    `hw wait` also reports RESULTS, which are not refusals — the wait
    ran, and these say what it found about the TARGET. 1 still means hw refused
    (bad argument, unknown pane, missing cross-check library) and never that the
    executor is in some state. The numbers match the state witness's own, so the
    toolchain has one number space:
    2   the budget was spent and the pane never reached idle/done. The ordinary
        timeout, and what an `unknown` cross-check costs: nothing extra.
    6   AWAITING-HUMAN — blocked on a prompt only a person can answer, on the
        pane itself. No budget answers it.
    7   ENDED AND NEVER REPORTED — turn_state=ended_unreported together with
        done_state=undelivered. No wait is started: the report exists, it did
        not arrive, and the turn that would have retried it is over.
    8   HAND-BACK REFUSED — the executor ended a turn with no report, no
        delivered ask/challenge outstanding, and no named one-shot human boundary.
    3/4 herdr-rpc transport: could not connect / rpc error. Facts about herdr,
        not about the executor.
```
<!-- END GENERATED -->

### hw: advanced

<!-- BEGIN GENERATED: hw help advanced -->
```text
ADVANCED
    Mechanisms a brain can opt into. A new install needs none of them.

  PERMISSIONS
    --permissions <ask|skip>
                       skip (recommended, and the default): Claude Code gets
                       --dangerously-skip-permissions. ask: not that flag, so every
                       permission prompt stays on; an unattended executor then waits
                       on it and a person must answer in its pane. Order: the flag,
                       HW_PERMISSIONS, the machine file ~/.config/hw/permissions
                       (one word; install.sh --permissions writes it), the default.
                       The manifest's `permissions` line says which and from where.
                       A running pane keeps what it launched with.

  ACCOUNTS
    --account <name>   default | personal. Which Claude Code account the executor
                       runs under (CLAUDE_CONFIG_DIR): `default`, or the second
                       account, `personal`. A lane's own default is
                       listed below; anywhere else `personal` is reached
                       only by typing it, and the manifest marks it chosen.
                       Claude Code only:
                       pi does not read it, and the manifest says
                       NOT APPLIED rather than claiming a redirect. A non-default
                       account is refused unless `claude-personal --check` proves
                       its skills and plugins match the default account.
                       `hw review --account <name>` runs the reviewer on that account, checked
                       the same way (omitted: the lane's own).
    --below-floor-why <s>  the reason this dispatch runs below the lane's
                       model_floor (projects.json). Refused
                       without it; recorded in the manifest and the receipt.
    --top-tier-why <s>  the reason a `kind: build` task runs on the top model tier
                       (opus, fable). Refused without it (flag or the brief's
                       `top_tier_why:`); recorded in the manifest and receipt.
    --ignore-after     dispatch although a task in the brief's `after:` is not
                       reported and merged. Needs --why "<reason>" (one line);
                       recorded in the manifest and the receipt.
    --ignore-load <s>  launch although the machine is over its cap (load1 > 40,
                       10 live executors, or swap 80%+ under memory pressure,
                       `bin/memguard`); <s> is the reason, recorded in the
                       manifest. Without it a fresh launch is refused.
    --wait[=MIN]       when the cap would refuse, hold instead: re-read the same
                       gate every 30 s for up to MIN minutes (default 60), launch
                       the moment it is clear. One line when it starts waiting, one
                       when it launches; at MIN it is the refusal, unchanged. Not
                       with --ignore-load. A dry run does not wait. Run it with
                       run_in_background: a foreground hw --wait holds your turn.

  THE BRIEF AND THE DISPATCH LEDGER
    --no-brief         launch with no brief on purpose (without it a missing brief
                       dies, naming the path it looked for and the nearest names);
                       a brief that IS found is still used
    hw ledger [<lane>] [--brief <path>|--task <t>] [--state <s>] [--json]
                       each brief as never-dispatched, in-progress or done, from
                       $WORK/.hw-ledger/<lane>.jsonl plus the run's done marker
    hw briefs archive <lane> [--apply]
                       move the lane's finished briefs to briefs/archive/<yyyy-mm>/
                       (plan only without --apply); an archived task does not launch
    hw briefs restore <lane> <task> | unarchive <lane> --manifest <file>
                       the way back, one brief or a whole manifest

  KEYCHAIN HANDLES
    --no-handle-check  skip the keychain-handle preflight
    hw handle <handle>...           does a keychain handle resolve?

  BITWARDEN SECRETS (brief frontmatter  secrets: [item, ...] — items of the folder agents)
    hw secret run <item>[.<field>] --as VAR [--item <item> --as VAR ...] -- <cmd...>
                                    the value reaches <cmd>'s environment only; never printed
    <cmd> | hw secret put <item>[.<field>] [--replace]
                                    store the value a PIPE on stdin carries, or typed at a hidden prompt in a terminal
                                    (a hidden field when .<field>); a copied command is refused;
                                    never printed, never in argv; an existing one is refused without --replace
    hw secret check <item>...       present / absent, no value      hw secret status | ensure
    secret-unlock --setup             once, a person: the master password into the Keychain (a scheduled `secret-unlock --auto` unlocks from it)
    secret-unlock [--hours N|--lock]  an interactive unlock / lock

  SUITES
    hw suite <lane> [--status|--dry-run] [--wait-ms N] -- <command...>
        Run one command at a time per lane, behind that lane's suite lock.
        Names the holder instead of waiting mutely, and breaks an
        ORPHANED lock on the first pass rather than waiting it out. NEVER kill a
        suite with `pkill -f`: that pattern matches every lane's run and every
        agent's, and it has already destroyed three complete runs. Kill by pid,
        or wait.
```
<!-- END GENERATED -->

### hw: lanes

<!-- BEGIN GENERATED: hw help lanes -->
```text
LANES (projects.json)
    One entry per lane under `lanes`; the file is read once per process and a
    wrong key or shape loads nothing. Full table, defaults and examples:
    "Customizing a lane (`projects.json`)" in docs/REFERENCE.md.

    identity    space (required), engram, hw_aliases, brain_aliases, hint_aliases
    agent       vendor, model, model_floor, model_pins, account, artifacts,
                requested_by, suite_lock, brain_guard
    repository  checkout, checkout_var, base, base_ref_prefix, branch,
                worktree_root, worktree, build, repoless, product_repo, agents_from
    resources   deps, db, devserver, ports
    cleanup     reap, sweep
    prompt      brief_note

    brief_note  text hw appends to the preamble of every executor prompt of the
                lane, `hw next` included: one rule for the lane, such as a pull
                request template, instead of a line in every brief.
        "brief_note": "Open every pull request with .github/pull_request_template.md."
```
<!-- END GENERATED -->

### hw: epic

<!-- BEGIN GENERATED: hw help epic -->
```text
hw help epic — work that needs more than one executor (read before the first brief)

    Each phase is its own task, brief, branch and pull request; the briefs and
    `after:` are the plan (no `epic:` key, no plan file). Source after each rule.

    Phase A owns the one migration and the shared types, and runs serially first.
    Later phases run in parallel only on disjoint paths, declared in each brief.
    Each later phase says `after: [<A>]`; it takes the lane's base once A merged.
        (hw help flags: `after:`, `--base`)
    One pull request and one independent review per phase.
    A money or concurrency phase declares `review: [judgment-day, tests]`.
        (hw help flags: `review:`)
    Recommended last: a `kind: review` task with `after:` on every phase, running
    e2e and QA on the integrated tree; a phase review sees only its own diff.
        (docs/REVIEW-BRIEF.md)
    `--keep-pane` keeps the pane; fix rounds go through `hw next`.
        (hw help flags: `--keep-pane`; hw help next)
    A fix dispatched as its own task says `round_of: <parent>`.
        (docs/BRIEF-TEMPLATE.md)
    At most 2 opus executors per account at once.
    The full e2e runs once, after the last merge.
        (both: a lane decision: migration numbers are taken at the final rebase)
    Before the second parallel merge, cross `git diff --name-only <base>...task/<x>`
    of the siblings: the dispatch overlap warning sees only foreman paths.
        (core/task_overlap.go:1-18)
```
<!-- END GENERATED -->

### brain

<!-- BEGIN GENERATED: brain --help -->
```text
brain — open (or focus) a lane's long-lived brainer.

usage: brain <lane> [--claude] [--reset [--self] [--force]]
       brain <lane> --resume <session-id>
       brain relaunch [--all | <lane|pane>...] [--dry-run]
       brain restore [<lane>...] [--dry-run]
       brain                list the brainers that exist
       brain --version      print the version

    brain <lane>            open the lane's brainer, or focus it if it is open
    brain <lane> --reset    replace the agent, keeping the space, tab and pane
    brain <lane> --reset --self   reset the pane you are typing in: arms a detached
                            reset that waits out your own turn, then replaces the
                            agent. Refused unless HERDR_PANE_ID is that lane's brainer.
    brain <lane> --reset --force  reset although executors that have not reported are
                            addressed to the pane (their reports land in a brainer
                            with no context), or the brainer is working, or herdr-core
                            cannot say whether they have. Without it each is refused.
    brain <lane> --no-cockpit   open a claude brainer without the cockpit mod
                            (FOREMAN_COCKPIT=0 does the same)
    brain <lane> --resume ID    the same launch, resuming that conversation (a live
                            brainer's id is herdr's agent_session.value)
    brain relaunch          relaunch the open claude brainers with the cockpit, each
                            resuming its own conversation in its own pane; a working
                            pane is skipped and named. Brainers only: executors are
                            not relaunched (the mod is brainer-only by design).
                            This is the method for applying a Claude Code update:
                            each resumes in the account holding its transcript.
                            From a plain shell the calling brainer is relaunched too.
                            A pane whose agent was stopped and did not come back is
                            FAILED, and the command exits non-zero (--resume: 75).

    brain restore           after a reboot: resume each lane's LAST conversation into
                            its brain-<lane> app terminal (the newest transcript under
                            the lane's directory, in the lane's own account). A lane
                            whose terminal already runs claude is skipped and named,
                            a lane with no transcript too; one command for all lanes.
                            It runs on herdr-core, from an app terminal or, with the
                            herdr server off, from any shell the core answers to.

A lane is a name in projects.json, or one of its aliases. Its executors are
launched with `hw help`.
```
<!-- END GENERATED -->

### done-invoker

<!-- BEGIN GENERATED: done-invoker --help -->
```text
Usage: done-invoker [--blocked] [--retask] "<one paragraph>" (at most 900 characters, counted as characters; artifacts are counted from $HW_ARTIFACTS, do not pass them)

FLAGS
  --blocked    file the task as blocked instead of done: only the summary and the engram id are checked. This is the
               close for work that did not meet a requirement: a done is refused while checks.md has a fail row
  --retask     claim the next task number, when the brainer re-tasked you WITHOUT hw next moving the counter
  --check      run every close gate the real call would run and print what they accept or refuse, WITHOUT
               delivering a report, writing the done marker or closing the pane. It validates the summary's
               900-character limit, checks.md (one row per requirement of the brief, verdict exactly pass,
               fail or unresolved; a fail row refuses a done, it closes --blocked), a brief's declared design boundary, and the plugin review proof.
               Same flags and summary as the real call: run it first, because a refusal found there costs nothing.
  --help, -h   this text, wherever it stands among the flags

EXIT CODES, because callers branch on them:
  0   reported (done, or blocked with the pane kept); with --check, every gate accepts
  1   NOT reported: a gate refused. Nothing was sent and no marker written; the message says what clears it.
  4   reported and SAFE, but the task's tab could not be closed. Do NOT re-run; close it with hw done.
  5   delivery PENDING: admitted, not confirmed yet. Do NOT re-run; the delivery settler says landed or not.
  6   HELD FOR A RULING: the brainer queued one with hw ruling. Nothing was reported; act on it, then run again.
  64  no argument at all: the usage is printed
  130 killed by SIGINT, 143 by SIGTERM
```
<!-- END GENERATED -->

### ask-invoker

<!-- BEGIN GENERATED: ask-invoker --help -->
```text
Usage: ask-invoker "<one question>" | ask-invoker --challenge "<what the brief forbids> :: <what you observed>" | ask-invoker --secret <name> [--read] "<why>" (budget: HW_INVOKER_WAIT_MS in the environment)

An executor asks its brainer ONE question, or challenges what its brief forbids, and then ENDS ITS TURN: the reply
arrives as its next prompt.

  "<question>"    a question of at most 600 characters, no code fences. A lone '-' reads it from stdin.
  --challenge "<what the brief forbids> :: <what you observed>"
                  contest a prohibition with evidence: both halves, separated by ' :: '.
  --secret <name> [--read] "<why>"
                  ask for a VALUE you do not have, by name ([a-z0-9][a-z0-9._-]*), why in at most 200 characters; then end
                  your turn. A person gives it with hw secret give; you are woken with "<name> is ready: hw secret run <name>
                  --as … -- <cmd>" (or "<name> was declined"), never with the value. Use it by name with hw secret run.
                  --read only when you must reason over the value: hw secret read <name> then prints it, and it enters
                  your transcript.
  --help, -h      this text

BUDGETS
  3 asks per task. A challenge has its own budget of 2 per task and spends no ask; so does a --secret, with its own
  budget of 3. A call that is refused spends neither.
  HW_INVOKER_WAIT_MS  how long (milliseconds, default 90000) to wait for a working brainer to finish its turn
                  before sending. Still working after that: the question is NOT sent and nothing is spent. Raise
                  it together with the Bash timeout of the call.

EXIT CODES, because callers branch on them:
  0   delivered (a message that reached the brainer's session counts, even if its turn then failed)
  1   NOT delivered: refused, or the brainer could not be reached. No ask was spent; the message says what clears it.
  5   delivery PENDING: admitted, not confirmed yet. Do NOT re-ask; end your turn.
  64  no argument at all: the usage is printed
  130 killed by SIGINT, 143 by SIGTERM
```
<!-- END GENERATED -->

### ledger

<!-- BEGIN GENERATED: ledger --help -->
```text
    ledger [--lane L] add order|owed|fact "<text>" [--expires YYYY-MM-DD]
    ledger [--lane L] landed <task>...                   (written by `hw train push`, not by hand)
    ledger [--lane L] done <n>
    ledger [--lane L] show
    ledger [--lane L] work migrate                      (retain assignments.json and ledger.md)
    ledger [--lane L] work rollback-migration           (only before new work)
    ledger [--lane L] work ready                        (authorized, ready, unowned obligations)
    ledger [--lane L] work goal <id> <evidence>
    ledger [--lane L] work criterion <step> <version> <text> <expected-report-sha256> [claim]
    ledger [--lane L] work decide <step> <version> '<JSON decision>'
    ledger [--lane L] work verify <step> <version> <concrete-diagnostic-evidence> [claim]
    ledger [--lane L] work revoke <step> <version> order:<n> "<who>: <why>"
    ledger [--lane L] assign add <id> complete|unknown|goal "<quoted order>"
    ledger [--lane L] assign scope <id> complete|goal "<quoted order>"
    ledger [--lane L] assign human <goal-id> "<whole-goal blocker>"
    ledger [--lane L] assign close <id>
    ledger [--lane L] item add <assignment-id> <item-id> [brief-slug]
    ledger [--lane L] item human|dropped <assignment-id> <item-id> "<reason>"
    ledger [--lane L] item open|done <assignment-id> <item-id>
    ledger [--lane L] item wait <assignment-id> <item-id> <until RFC3339>
    ledger [--lane L] item revoke <assignment-id> <item-id> order:<n> "<who revoked it>: <why>"  (live Orders in force entry must contain revoke:<assignment/item>)
    ledger [--lane L] turn-close <json>               (written by the Pi brainer's turn_close tool, not by hand)
    ledger [--lane L] wake claim|peek|ack <id>...    (asked by the Pi brainer's idle timer, not by hand)
    ledger [--lane L] running <task> <pane>           (written by `hw <lane> <task>`, not by hand)
    ledger [--lane L] report <task> done|blocked|closed   (written by done-invoker and `hw done`, not by hand)
    ledger [--lane L] acted <prefix>...                  (written by `hw done` of a build, not by hand)
    ledger hook                      SessionStart hook: prints the ledger, for a brainer only

Exit codes: 0 done, 1 refused (cap, bad number), 64 usage.
```
<!-- END GENERATED -->

## Internal: called by hooks and tools, not by you

These are listed so that a name in a log can be looked up. Running them by hand is not a supported use.

### hw: internal

<!-- BEGIN GENERATED: hw help internal -->
```text
INTERNAL: CALLED BY HOOKS AND TOOLS, NOT BY YOU
    Hooks, invokers and executors call these. A person has no need to type one.

    hw cockpit-state [--once|--loop N]
                                    write the file the brainer's cockpit panel reads
                                    (`brain` keeps it fresh; the invokers refresh it on events)
    hw output tree <path>...        executor declaration of repository-tree output
    hw output none | outside <ref>  executor declaration of no-tree / external output
    hw stage                        brainer check: which executor declared each staged path
    hw wait <pane> [pane ...] [--timeout-ms <ms>] [--dry-run]
                                    launch concurrent witness-backed waits in a separate
                                    unfocused monitor tab, then return immediately so the
                                    brainer remains reachable. One target finishing never
                                    drops the others. --dry-run witnesses each target once
                                    and creates no tab.

  THE ONE-SHOT ESCAPE
    hw human-boundary "<why>"       executor-only one-shot escape for a genuine
                                    money/third-party/irreversible/outward/priority
                                    decision; names why the ordinary exits do not apply

  QA IN AN ISOLATED HERDR APP (a brief that checks the app, `hc`, the cockpit, or a `brain`/`hw` run inside the app)
    bin/herdr-isolated start <short dir under /tmp>     start the instance; add --brain for a brainer inside it
    bin/herdr-isolated stop <dir>                       end it BEFORE reporting: closing the app's pid leaves
                       its herdr-core running, and done-invoker warns about it. To CHECK for a leak do not
                       `pgrep` by name: the leaked core's argv is `hc --hc-launchd`, so
                       a name match finds nothing. The detector is HerdrLeaks in
                       core/invokers/herdr_leak.go (what done-invoker runs): it ties a process to the run
                       by the sockets and cwd under the instance dir. By hand, after stop:
                       `lsof -nP -U | rg <dir>` listing nothing.
    A herdr-core proof names three lines, because an executor that is not told how to reach the app guesses
    and the guess is the person's own:
      Mechanism: bin/herdr-isolated start <short dir under /tmp> --brain, then every command through
                 <dir>/q ... (never a bare hc, herdr-app or herdr).
      Precheck:  `lsof -a -U -p <app pid>` showing its sockets under <dir> and not the person's, and
                 `<dir>/q hc ls` listing only your own terminals; a terminal started with `hc run` is not in
                 the Agents list until `<dir>/q herdr-app do terminal.keep '{"terminal":"<id>"}'` gives it a
                 pane (recipe in herdr-app/README.md).
      If it fails: report blocked and stop with `bin/herdr-isolated stop <dir>`: never a fake marked pass,
                 never a stand-in answer typed as if the app had given it, never the person's app or core.
    A browser or deployed-build check is handed one string that only the new build carries (a commit sha, or
    a marker in the bundle) and FAILS if it is not there: a 200 alone does not prove the new build.
```
<!-- END GENERATED -->

### channel-send

<!-- BEGIN GENERATED: channel-send --help -->
```text
usage: channel-send [--require admitted|processed] [--id logical-id] [--allow-turn-ended] [--queue] [--wait] [--report|--ruling] [--report-state absolute-directory] [--reply-hold absolute-file] <claude|herdr|hc> <session-or-pane-or-directory> <endpoint|-> <message|->

Deliver one message with the requested receiver-owned receipt, or use Herdr's gate.

--queue: to a WORKING hw executor (claude), do not wait for its idle (up to 540 s): the message is written into its run
directory and returns at once, exit 0 saying QUEUED. The executor's Stop hook hands it over at its next turn end, or its
done-invoker if it reports first: the boundary the gate waits for, never mid-turn, once. Exit 0 is "queued", not
"delivered"; the line says where it sits (pending-ruling.<n>, ruling-delivered.<n> once it landed). Any other target (idle,
not an hw executor) is sent as usual. For a message that changes the task use `hw ruling` / `hw next`.

A PLAIN MESSAGE TO A RECEIVER THAT IS WORKING DOES NOT BLOCK YOU, to any receiver (a brainer, an executor, a pi pane): a
detached copy of this command waits for the receiver's idle (up to 540 s) and delivers then, with the proof an inline send
gives, and this call returns at once with exit 0 saying QUEUED. Exit 0 there is "handed over", not "delivered": the line
names the outcome file (hw-send-<epoch>-<pid>.out under HW_LOCK_DIR, TMPDIR or /tmp), whose last line is
`OUTCOME exit=<n>` with the table below (0 delivered, 1 NOT DELIVERED — it never idled in 540 s, 4, 5). An idle receiver is
sent to inline, as before. --wait keeps the old behaviour for the caller that needs the proof in its own exit code (hw next,
the brief delivery and a resumed ruling pass it); --report, --ruling, --reply-hold, --id, --allow-turn-ended and
--require processed never detach.

EXIT CODES, because callers branch on them (inline, or in the outcome file for a detached send):
  0  delivered (and processed, if --require processed)
  1  NOT delivered — nothing landed, nothing was lost, retry is free
  4  delivered and provably in the receiver's session; its TURN failed.
     Do not resend and do not re-task: the receiver has the message.
  5  ADMITTED or terminal-submitted, NOT CONFIRMED YET. A detached delivery settler watches the
     receiver's transcript and tells the sender's terminal once: landed at HH:MM, or not landed
     after 30 min. Do NOT resend. A held reply keeps its hold.

NOT AN EXIT CODE: 6. channel-send never exits 6 (no step of it waits on a person);
a caller that maps 6 maps a status of its own. Do not read the numberings across.

BEING KILLED: SIGTERM and SIGINT are reported, not swallowed, in three
states — nothing sent yet is exit 1 with a diagnosis naming the caller's own
timeout; already delivered is exit 0 saying so; killed with the send in flight
is exit 5: not confirmed yet, do not resend; the delivery settler reports it.

THE MESSAGE MAY BE '-' INSTEAD OF ARGV WORDS, read whole from stdin. This is
the SAME sentinel the endpoint slot already documents (`<endpoint|->`), not a
new one: pass a lone '-' where the message words go and pipe or redirect the
text in. Use it for anything a shell would touch if it sat in a double-quoted
argv word — backticks, `$`, embedded quotes, newlines — by writing it with a
single-quoted heredoc, which the shell does not expand:
  channel-send claude "$PANE" - - <<'EOF'
  the fix touches `parse_args()`; cost is $0 either way
  EOF
The endpoint slot is always '-', so `channel-send claude "$PANE" -` (target, then one lone '-') reads the message from
stdin the same way.
```
<!-- END GENERATED -->

## Brief fields

A brief is a Markdown file whose front matter (the lines between the two `---`) declares what the task is. [BRIEF-TEMPLATE.md](BRIEF-TEMPLATE.md) is the skeleton to copy; this table is every key `hw` reads. A value is trimmed and unquoted, and an inline `# comment` is not stripped. A key `hw` does not know is warned about at dispatch and ignored by `hw next`. `hw next` reads fewer keys than a dispatch: it has no `after`, `top_tier_why`, `release`, `env-from`, `env-to`, `env-diff`, `screens`, `qa` or `rehearsal-of`.

| Key | Values | What `hw` does with it | If absent |
|---|---|---|---|
| `kind` | `build`, `explore`, `audit`, `review`, `design` | What the task is. A `build` owes the independent review and the ceiling on the top model tier (see `top_tier_why`); a model that only a build may use is refused for the other kinds. An unknown value warns. | Inferred from the task name; `hw next` takes it as `build` |
| `asked` | `investigate`, `build` | What the request behind the brief asked for. `investigate` on a `kind: build` refuses the dispatch. | `build` |
| `requested_by` | free text: who, when, the request | Who asked. A lane with `requested_by: required` refuses a brief without it; `warn` says so and launches. | The lane's setting decides |
| `simplest` | `as ordered`, or `<the change> — rejected: <the simpler option> (<why>)` | The simpler option the build rejected. A `kind: build` without it, or with a `<…>` placeholder, is refused (a fix round is exempt). | Refused for a build |
| `base` | a branch | The base `hw` builds on when `--base` is not typed (shown as `(brief)`); a `--base` that differs is refused before anything is built. | The lane's `base` |
| `model` | a model id or alias | A check on the model `hw` resolved, never a source; an effort suffix is refused. | No check |
| `effort` | an effort level | The level `hw` launches when `--effort` is not typed (shown as `(brief)`); a `--effort` that differs is refused before anything is built. | No check |
| `agent` | `claude`, `pi`, `antigravity` | A check on the agent `hw` resolved. | No check |
| `placement` | `project-tab`, `legacy-space`, `here` | A check on the placement `hw` resolved. | No check |
| `worktree` | `new`, `none` | A check on whether the task gets a worktree. | No check |
| `database` | `own`, `main` | A check on which database the task gets. | No check |
| `invoker` | `pane` | A check on where the report is addressed. | No check |
| `requires` | a comma list: `browser`, `subagents`, `repo`, `database`, `claude-in-chrome` | What the task needs. `hw` warns when the launch lacks it and never refuses. | None |
| `requires-agents` | a list of `[primary:\|subagent:]<name>` | Agents the task must be able to reach, such as `subagent:cheap-explorer`. The dispatch is refused when the executor cannot reach one. | None |
| `skills` | a list of names | Skills the executor must find. A name that does not resolve refuses the dispatch. | None |
| `plugins` | a list of names | Load installed review plugins (an optional install step, off by default: `install.sh --with-review-plugins`) into that executor only: Claude Code gets one `--plugin-dir` each, pi one `-e <plugin dir>` each. Nothing is installed globally; what a hook writes goes to `$HW_ARTIFACTS/plugin-state`, never `~/.claude` or `~/.pi`. A name that is not installed refuses the dispatch, naming the command that installs it. | None |
| `review` | `judgment-day`, `plugins`, `none`, or a list that may also hold `qa` | What the task's review is. A `kind: build` (or no kind) owes the independent review for every value, the key absent included: when it reports done, `hw review <lane> <task>` dispatches a fresh claude opus reviewer on its head, at the [review tier](CONCEPTS.md#review-tier) its code-only lines set (0 lines none, 1-400 thermo and test-review, more adds ponytail-review and two pstack principles). `judgment-day` (or a list naming it) adds Judgment Day, run by the reviewer; a list's plugin items, or `plugins`, add the brief's review pieces to those of its review tier; `qa` is refused when the lane has no `qa-tester`. The one opt-out is `review: none` with a `review-skip:` line (a bare `none` still owes the review and warns for one release). The builder runs no Judgment Day: it closes with its own tests and, on claude, `/simplify`. `hw done` offers the merge only for an approved review at the branch head, an opt-out, or a brainer's `--accept-review "<why>"`. A task of another kind owes no review, and a declared `judgment-day` or `plugins` still orders its close. Any other value refuses the dispatch; `rdd` was removed (use `judgment-day`). The dry run prints it in a `review` line and the run's receipt records it. | A build owes the review; another kind owes none |
| `review-skip` | a reason | Records the opt-out. It counts only beside `review: none`. | A bare `none` warns |
| `review_of` | a task name | Marks the brief of a review run, which is never merged. | None |
| `round_of` | the parent task | Marks a fix round: `hw review` then checks only the delta. `review: none` is refused on a fix round. | Inferred from `base: task/<parent>` |
| `top_tier_why` | a one-line reason | Lets a `kind: build` run on the top model tier (opus, fable). `--top-tier-why` does the same for one dispatch. | A build on the top model tier is refused |
| `decision` | text | The open decision that lets a task other than a build run on the top model tier. | The same task is refused |
| `boundary` | text | A build that declares it needs an approved Judgment Day of its design before `done-invoker` accepts the report. A non-build warns and ignores it. | No gate |
| `after` | `[<task>, …]` | Tasks that must be reported and merged first. The dispatch is refused until they are; `--ignore-after --why "<reason>"` overrides it. | No wait |
| `authorizes` | one `<destination> :: <operation> :: <handle or none>` per line | The remote operation the request covers. A malformed line refuses the dispatch, and each handle is checked. | None |
| `secrets` | `[<item>[.<field>], …]` | Bitwarden items the task needs, by name (folder `agents`). Before anything is built `hw` checks that the vault is unlocked and each item exists, and refuses naming what is missing. The executor reaches a value only through `hw secret run <item>[.<field>] --as VAR -- <cmd>`, which puts it in `<cmd>`'s environment and nowhere else. | None |
| `release` | `prod` | Declares a production release. It then needs `env-from`, `env-to`, `env-diff`, `screens` and `qa`, or the dispatch is refused. `hw next` refuses a release brief. | None |
| `env-from`, `env-to`, `env-diff`, `screens`, `qa` | per release | What the release checks read. | None |
| `rehearsal-of` | a release task | Marks a rehearsal of that release; refused unless the environments match. | None |
| `deployed_check` | `required` | Read as a reason to gate the close by `hw next` and the delivered prompt; a dispatch warns and ignores it. | None |
| `sandbox` | `false` | `true` is refused: the sandbox was removed. | None |
| `delivery`, `sdd` | any | Ignored. `sdd` was removed and warns. | None |

## Customizing a lane (`projects.json`)

`projects.json` at the brain root is the one place a lane's settings live.
`hw`, `brain` and the invokers read it once per process, and a lane you add
there needs no change to `bin/`. An unknown key, or a value of a shape the
loader checks (`requested_by`, `suite_lock`, `review_default`, `review_post`, `review_qa`, `ui_paths`, `artifacts`, `model_floor`,
`model_pins`, `mcp`, `ports`) or a malformed `tool_sources`, makes the whole file fail to load:
nothing is read from it. Other values are not checked.
`hw help lanes` prints this table in short form.

Paths accept a leading `~` (your home). `{brain}` is the brain root, `{work}`
the work directory (`work`, else `root`/work), `{checkout}` the lane's checkout, `{lane}` its
name and `{task}` the task name.

| Field | Type | What it does | Default |
|---|---|---|---|
| `space` | string | The herdr workspace label for the lane. Required. | none: the file fails to load |
| `org` | string | The organisation the lane works for: a key of the top-level `orgs`. A `product_repo` lane's `checkout` must sit under that org's directory or the file fails to load; a rule that applies to one organisation reads `org`. Every lane of your table should name one. | none |
| `engram` | string | The memory label the lane's memories are filed under. | `brain` |
| `vendor` | string | The agent `hw` defaults to: `claude` or `pi` (`--agent antigravity` is chosen per dispatch). Not validated at load. Brainers default to Claude Code; choose Pi per launch with `brain <lane> --agent pi`. | `claude` |
| `model` | string | The model executors get when the dispatch passes no `--model`. | empty: the agent's own |
| `model_floor` | object | `tier` (`haiku`, `sonnet` or `opus`) is the lowest Claude model tier `hw` launches without `--below-floor-why`; `accepts` lists off-ladder model ids the lane admits. | no floor |
| `model_pins` | object | Maps an alias (`haiku`, `sonnet`, `opus`, `fable`) to the full `claude-*` id `hw` passes in its place. | the alias as typed |
| `mcp` | object | Which of the declared `tool_sources` a lane keeps, each `read` (its executors load it, its tools that message or call a person denied), `send` (loaded, those tools callable) or `brainer` (kept for the brainer only). An executor loads no source the lane does not name. A brainer is affected only by plugins: one the lane does not name is hidden from it (`--settings enabledPlugins`). Naming a source `tool_sources` does not declare fails the load. | none: no executor loads any; the brainer's plugins hidden |
| `subagent_model` | string | The model a Claude Code executor's subagents run on when they name none: `inherit`, an alias (`haiku`, `sonnet`, `opus`, `fable`) or a `claude-*` id. `hw` exports it as `CLAUDE_CODE_SUBAGENT_MODEL`, to Claude Code only (the manifest says `NOT APPLIED` for the others); `--subagent-model` overrides it per dispatch. An agent that pins its own `model:` keeps it. | `inherit` |
| `pi_subagent_models` | object | A pi executor's profile: `haiku`, `sonnet` and `opus` map a Claude agent's `model:` to `{model: a pi provider/id, thinking: a pi level}`, and an entry keyed by an agent's name outranks what its file says (`default` is not a key: `subagent_model` decides it, and `model: inherit` takes no thinking). Explore agents read cheap at off/low, build and review agents run strong at medium/high; the receipt's `pi_specialists` row names what each runs. | the pi roster's model tiers in `core/t6_pi.go` |
| `pi_profile` | string | Lane opt-in for fresh executors: `personal` defaults to Pi and OpenAI. Explore uses GPT-6 Luna (low), routine build uses GPT-6.1 Terra (medium), and design, audit and review use GPT-6.2 Sol (medium). Native and translated subagents use the same profile via private launch settings, without changing their tools. An explicit model must be in the profile; there is no automatic provider fallback. This does not switch an existing session or select the brainer's agent. Independent reviews on personal Pi lanes use Pi by default. | omitted |
| `turn_close` | string | Opt-in for a Pi brainer launched with `--agent pi`, with `account` and `pi_profile` both `personal`. `observe` shows unresolved work; `enforce` can also prompt a continuation or wake a live idle session, with separate limits of two continuations and two wakes per new input. See [personal Pi continuity](HOW-TO.md#use-continuity-in-a-personal-pi-brainer). | omitted |
| `pi_roster` | string | Global model roster for Pi executors without a lane profile: `go` (opencode-go, paid; the lanes' `pi_subagent_models` apply) or `free` (the free models; Pi for testing only, and the dry run warns so). | `go` |
| `account` | string | The Claude Code account the lane's sessions run under: `default`, or `personal`, the second account. A Pi brainer uses `personal` as a grant for personal features, not as a Pi login selector. | `default` |
| `artifacts` | string | Where executors may publish claude.ai artifacts: `deny`, `default` or `personal` (an account opts the lane in). | `deny` |
| `requested_by` | string | `required` refuses a dispatch whose brief cites no request; `warn` says so and launches. | off |
| `brief_note` | string | Text `hw` appends to the preamble of every executor prompt of this lane. How to use it: [HOW-TO.md](HOW-TO.md#give-every-executor-of-a-lane-one-rule). | none |
| `qa_target` | boolean | Retired, use `qa_note`: a `projects.json` that still carries it loads and the key is ignored (accepted for one release, then refused like any unknown key). | none |
| `qa_note` | string | When `hw` allocates the executor a web port, its prompt (and `hw next`) says `QA target: http://localhost:<port> — ` followed by this text: how your lane's QA uses the URL. Without it, no QA target line. | none |
| `suite_lock` | string | `none` lets `hw suite` and a task's close verification run at once; `lane` serializes them. | `lane` |
| `self` | boolean | `true` marks the lane that works on foreman itself (the retro batch, the setup-build brief warnings, the restore order). | the lane named `setup` |
| `review_default` | list | Pieces the independent reviewer of every build in this lane runs besides its review tier and the brief's `review:`: `thermo`, `tests`, `ponytail`, `pstack`, `comment-sicko`. `judgment-day` is refused: it is a risk call made per brief. | none |
| `review_post` | string | `pr-description`: the reviewer writes its findings into one `## Review` section of the build's PR body (never a comment); `none` posts nothing. | `none` |
| `review_model` | string | `haiku`, `sonnet` or `opus`: the model `hw review` runs the lane's reviewers on when no `--model` is given, `--auto` included. `--model` wins. | `opus` |
| `review_seed` | string | A shell command run in a reviewer's worktree (a `kind: review` brief) right after the lane provisions its database, so the reviewer's QA finds data. Builders are never seeded; `--no-db` skips it; a failure is printed and the review goes on. Only a lane with `db.provisioned` runs it. | none |
| `review_qa` | `staging` | For a lane whose `qa-tester` runs only on staging (refuses localhost): its reviews get no `qa` piece, and `done-invoker` never owes the `qa-tester` call; a `qa` named in a brief's `review:` list is refused. | none: the UI default applies |
| `ui_paths` | list | What this lane's diffs call UI: a `dir/` prefix, a base-name glob (`*.tsx`) or a whole-path glob. A build whose code files touch it gets the reviewer's `qa` (the lane's `qa-tester` on its dev server) by default (added to an explicit `review:` list too), when the lane has both and the brief's `review:` is not `none`. | none: nothing is UI |
| `migrations` | string | A path glob (`drizzle/*`) naming the lane's migrations. A brief that declares `epic: <name>` and names a path it owns is refused while another live phase of the same epic names one too (`--ignore-after --why` overrides). | none: no check |
| `checkout` | path | The lane's repository checkout. | none: no checkout |
| `checkout_var` | string | An upper-case environment variable that overrides `checkout` when set. | none |
| `base` | string | The branch a task's worktree is built from, and the base a review is measured against. | none |
| `base_ref_prefix` | string | Prefix of the ref the base is read from; `""` means a local branch. | `origin/` |
| `branch` | string | The branch name template for a task. | `task/{task}` |
| `worktree_root` | path | The directory that holds the lane's worktrees. | none |
| `worktree` | path | One task's worktree. | none |
| `build` | path | The script, relative to `projects.json`, that builds a worktree (`lanes/<lane>.sh`). A lane with a worktree and no `build` refuses to launch. | none |
| `repoless` | boolean | The lane has no repository: no checkout, no worktree. | `false` |
| `product_repo` | boolean | The checkout is a product repository: its agents and worktrees are looked up there. | `false` |
| `agents_from` | string | Where a task's `.claude/agents/` come from: `checkout` or `base`. | none |
| `brain_guard` | boolean | `false` stops `hw` from loading the brain-write guard into the lane's executors, the one that keeps a product executor from writing in the brain. | `true` |
| `opencode_config_dir` | path | Retired: a `projects.json` that still carries it loads and the key is ignored (accepted for one release, then refused like any unknown key). | none |
| `sweep` | boolean | `false` leaves the lane's worktree root out of `hw sweep`. | `true` |
| `reap` | object | `copies`: patterns of files that are copies of the main checkout's, so `hw reap` does not count them as unsaved work. `copies_from`: the worktree script whose own copy list extends them. `max_worktrees` / `max_disk_pct` / `max_build_gb`: past any, `hw status` prints one line naming `hw reap <lane> --apply` (defaults 40, 85 and 30 GB of `.next`/`.turbo` as the last `hw reap` summed them; `HW_HYGIENE_MAX_WORKTREES` / `_DISK_PCT` / `_BUILD_GB` override). | none |
| `deps` | object | `line`: the sentence the dry run prints about dependencies. `contention`: `true` when a task's install can break other tasks. | none |
| `db` | object | `provisioned` (one database per worktree), `line`, `no_worktree` and `no_db_inert`: what the dry run says about the database. | none |
| `devserver` | object | `start`: `always` starts a dev server on every task, `opt-in` only with `--dev-server`. `line` and `off` are the text the dry run prints. | no dev server |
| `ports` | object | Base port per name, such as `{"web": 3100}`. | none |
| `hw_aliases` | array | Other names `hw <lane>` accepts. | none |
| `brain_aliases` | array | Other names `brain <lane>` accepts. | none |
| `hint_aliases` | array | The aliases the refusal messages print beside the lane name. | none |

At the top level of the file: `root` (the agents root, the one place it is
written: brain is `root`/brain, work `root`/work, the archive `root`/archive), `work` (required when there is no `root`),
`orgs` (each organisation's directory, where its lanes' product checkouts
live), `lanes` (required),
`operator` (the person messages tell an agent to leave a decision to),
`survey_order` (the order `hw reap` and `hw worktrees` walk the lanes),
`tool_sources` (the plugins and MCP servers a lane's `mcp` line can name),
`retention` (how long `hw reap` keeps the artifacts of a task that reported and
its backups: `artifact_retention_days`, 14, and `backup_retention_days`, 60;
0 disables a window), `metrics_direct` and `comment`.

Each entry of `tool_sources` is a name of your choosing and up to three keys:
`plugin` (a Claude Code plugin id, hidden from a session that does not keep
it), `server` (an MCP server name, not loaded by an executor that does not keep
it) and `outward` (the tools that message or call a person, denied in `read`
mode). foreman declares none. An **example**, not a default:

```json
"tool_sources": {
  "whatsapp": { "server": "whatsapp", "outward": ["mcp__whatsapp__send_message"] }
}
```

## Environment variables

The variables a person may set, for `hw`, `brain`, the invokers and the tools beside them. A time is in the unit the name gives (`_MS` milliseconds, `_S` and `_SECONDS` seconds, `_HOURS` hours, `_MIN` and `_MINUTES` minutes). The ones `hw` sets for an executor are in [the next section](#an-executors-environment); a few more are read only as seams of the test suite (`HW_CORE_*`, `HW_ST_NOW`, `HW_RECONCILE_*`, `HW_INPROC_*`, `HW_LIB_DIR`, `HW_DEPS_CONF`) and are not a supported way to configure anything.

| Variable | What it does | Default |
|---|---|---|
| `HW_PROJECTS_JSON` | The lane table to read, instead of the brain's `projects.json`. | `<brain>/projects.json` |
| `HW_CORE` | The `hw-core` binary the `bin/` shims run. | the `hw-core` beside `hw` in an installed brain, else `core/dist/<os>-<arch>/hw-core` |
| `HW_INVOKERS` | The binary `ask-invoker` and `done-invoker` run. | `core/dist/<os>-<arch>/invokers` |
| `FOREMAN_COCKPIT` | `0` opens the brainer without the cockpit, like `brain <lane> --no-cockpit`. | on |
| `HW_PERMISSIONS` | `ask` or `skip`: the permission mode agents start in. The order is the flag, this variable, the machine file `~/.config/hw/permissions`, then the default. | `skip` |
| `HW_OPERATOR` | The person messages tell an agent to leave a decision to. | the table's `operator`, else "the operator" |
| `HW_INVOKER_PANE` | The brainer's pane, where every executor reports. `hw` resolves it; export it only when `hw` cannot. An exported id is honoured first and still checked. | resolved by `hw` |
| `HW_INVOKER_WAIT_MS` | How long `ask-invoker` waits for a working brainer to finish its turn. | `90000` |
| `HW_REPORT_LOCK_WAIT_S` | How long a report waits for the channel lock. | `15` on the report path |
| `HW_NEXT_WAIT_MS` | How long `hw next` waits for the executor. | the run's recorded wait, else `90000` |
| `HW_DONE_TURN_WAIT` | How long `hw done` waits for the report's own turn to end. | `60` seconds |
| `HW_DONE_TURN_POLL` | How often `hw done` looks while it waits. | `1` second |
| `HW_DONE_ALLOW_BRAIN_LEAK` | `1` lets `hw done` close a task although a commit no remote has names the brain. | off |
| `HW_VERIFY_TIMEOUT_SECONDS` | How long a task's close verification may run. | `900` |
| `HW_VERIFY_SUITE_WAIT_MS` | How long its suite step waits for the lane's suite lock. | `HW_VERIFY_TIMEOUT_SECONDS` × 1000 |
| `HW_VERIFY_FRESH` | Any value: do not reuse a cached verification. | unset |
| `HW_SUITE_WAIT_MS` | How long `hw suite` waits for the lane's suite lock. | `2700000` (45 minutes) |
| `HW_SUITE_GATE_WAIT_MS` | How long a close waits for the suite gate. | `7200000` (2 hours) |
| `HW_SUITE_SLOTS` | How many suites run at once. | the CPU count divided by 4, at least 1 |
| `HW_SUITE_NCPU` | The CPU count that sizes the slots. | `sysctl -n hw.ncpu` |
| `HW_SUITE_PRIORITY` | The priority a suite queues with. | `normal` |
| `HW_SUITE_POLL_S` | How often a queued suite looks at the gate. | `2` |
| `HW_WAIT_MS` | How long `hw wait` waits. | `900000` (15 minutes) |
| `HW_WAIT_MONITOR_KEEP_S` | How long the `hw wait` monitor stays after it ends. | `300` |
| `HW_ARCHIVE_ROOT` | Where `hw reap` and `hw done` archive an executor's outputs. | `archive/` beside the work directory |
| `HW_BLOCKED_WAIT_HOURS` | How long a `--blocked` executor may stay unanswered before `hw reap --apply` closes it. | `24` |
| `HW_REAP_LOG` | The log `hw reap` writes its retention pass to. | `<brain>/.hw-reap-retention.log` |
| `HW_WT_REGENERABLE` | Extra path patterns `hw reap` counts as rebuildable, so they are not unsaved work. | none |
| `HW_PG_BIN_DIRS` | Where `hw` looks for the `postgres` binaries of a major version, a colon-separated list with `N` for the version. | the Homebrew and Debian locations |
| `HW_GH` | The `gh` command `hw` runs. | `gh` |
| `HW_LEDGER_DIR` | The directory of the dispatch ledger. | `~/work/.hw-ledger` |
| `HW_HYGIENE_MAX_WORKTREES` | Worktrees in a lane before `hw status` names `hw reap`. It wins over the lane's `reap.max_worktrees`. | `40` |
| `HW_HYGIENE_MAX_DISK_PCT` | Disk use, in percent, before `hw status` names `hw reap`. | `85` |
| `HW_HYGIENE_MAX_BUILD_GB` | Gigabytes of `.next` and `.turbo` before `hw status` names `hw reap`. | `30` |
| `HW_STALE_MINUTES` | The age, in minutes, past which `hw status` calls a record stale. | `30` |
| `HW_AGENT_TOOLS` | `off` skips the agent-tools check in `hw status`. | on |
| `HW_HOUSEKEEPING` | `0` turns off the background housekeeping `hw status` starts. | on |
| `HW_STATUS_CTX_TIMEOUT` | How long `hw status` waits to read a pane's context. | `2` seconds |
| `HW_CTX_PREFER_FRESH_TOKENS` | The context size, in tokens, past which `hw status` prefers a fresh reading. | `150000` |
| `HW_STALL_MIN` | Minutes without progress before the stall watcher alerts; `0` turns it off. | `20` |
| `HW_STALL_AFTER_SEC` | The same threshold in seconds; it wins over `HW_STALL_MIN`. | `HW_STALL_MIN` × 60 |
| `HW_STALL_POLL` | Seconds between the stall watcher's looks. | `30` |
| `HW_STALL_DIR` | Where the stall watcher keeps its state. | `~/.cache/hw` |
| `HW_ENGRAM_URL` | The engram server `hw` talks to. | `http://127.0.0.1:<ENGRAM_PORT or 7437>` |
| `HW_ENGRAM_WAIT` | How long `brain` waits for engram to answer. | `6` seconds |
| `HW_ENGRAM_HEALTH_TIMEOUT` | The budget of the engram health probe. | `10` seconds |
| `HW_RETRO_TIMEOUT` | The budget of the engram search a retro makes. | `2` seconds |
| `HW_BW_BIN` | The Bitwarden `bw` command. | `bw` on `PATH`, else `~/.npm-global/bin/bw` |
| `HW_BW_UNLOCK_TIMEOUT` | How long `hw secret` waits for a vault unlock, from 1 to 600. | `120` seconds |
| `HW_SECRET_DIR` | Where `hw secret` keeps its state. | `~/.cache/hw` |
| `HW_NO_KEYCHAIN` | `1` turns off Keychain handles (`hw handle`). | off |
| `HW_VAULT_ALERT_TO` | The lane that gets the alert when the vault is locked. | `setup` |
| `HW_HEAVY_DIR` | Where `setup/heavy` keeps its queue and logs. | `~/.cache/hw` |
| `HW_HEAVY_SLOTS` | How many heavy runs go at once. | `3` |
| `HW_HEAVY_MIN_FREE` | Percent of free memory the second slot needs. | `20` |
| `HW_HEAVY_MIN_FREE_3` | Percent of free memory the third slot and above need. | `30` |
| `HW_HEAVY_RESUME_FREE` | Percent of free memory at which a paused run resumes. | `26` |
| `HW_HEAVY_REQUIRE_FREE` | `1` refuses to start (exit 75) under low memory. | off |
| `HW_HEAVY_POLL` | Seconds between a waiter's looks for a slot. | `5` |
| `HW_HEAVY_REPORT` | Seconds between a waiter's "still waiting" lines. | `60` |
| `HW_HEAVY_WATCH` | Seconds between the watchdog's reads of the process tree. | `60` |
| `HW_HEAVY_FROZEN_ALERT_MIN` | Minutes frozen before an alert. | `20` |
| `HW_HEAVY_SETUP_MAX` | The most slots setup runs may hold. | the slots minus 1 |
| `HW_HEAVY_SETUP_STARVE_MIN` | Minutes a setup run may queue before it is served. | `60` |
| `HW_HEAVY_SHORT_GRACE` | Seconds between TERM and KILL on the short lane. | `5` |
| `HW_HEAVY_KILL_GRACE` | Seconds between the stop signal and KILL. | `3` |
| `HW_HEAVY_WHEN_IDLE` | `1` runs only while the machine is idle and pauses the run when it is used; `stop` ends the run instead when the console becomes active (TERM, exit 75), so it keeps no slot. | `0` |
| `HW_VERDICT_MAX_CHAIN` | Hops an incremental verdict may stand from a full run before a cold one is needed. The train raises it for its own pushes. | `3` (`50` on the train) |
| `HW_HEAVY_IDLE_MIN` | Minutes of idle that `HW_HEAVY_WHEN_IDLE` needs. | `15` |
| `HW_HEAVY_IDLE_POLL` | Seconds between idle checks. | `30` |
| `HW_HEAVY_ACTIVE_SEC` | Seconds of activity that count as in use. | `60` |
| `HW_HEAVY_PROC_HEADROOM` | Process-count headroom a run keeps; `0` turns the check off. | the process limit divided by 4, from 100 to 1000 |

## An executor's environment

What `hw` puts in the environment of every executor it launches, so a command in the task can read it. The values are also written to `<work>/<lane>/<task>/.hw/<run>/env`.

| Variable | Holds |
|---|---|
| `HW_ARTIFACTS` | The task's artifacts directory. Anything the task generates and keeps goes here; it never shows in `git status`, and `done-invoker` counts artifacts from it. |
| `HW_PORT_*` | The ports `hw` allocated, on a lane that has a dev server: `HW_PORT_WEB` is the dev server, and `HW_PORT_API` the API of a lane that has one (only with `--dev-server`). `hw receipt <lane> <task>` shows them. |
| `HW_RUN` | The run id, `YYYYMMDD-HHMMSS-<pid>`. It names the run directory and the `hw.run` label of the task's containers. |
| `HW_TASK` | The task name. |
| `HW_PROJECT` | The lane's name. (The name predates the word *lane*; the variable keeps it.) |
| `HW_WORKDIR` | The executor's working directory: its worktree, or the work directory of a task with none. |
| `HW_EXECUTOR_VENDOR` | The agent running the task: `claude`, `pi` or `antigravity`. |
| `HW_EXECUTOR_TMPDIR` | A temporary directory of the run's own, outside every git repository. |
| `HW_LOCK_DIR` | The lock directory every executor shares. |
| `HW_INVOKER_PANE` | The pane the report goes to. |
| `HW_INVOKER_VENDOR`, `HW_INVOKER_SESSION`, `HW_INVOKER_ENDPOINT` | Who the brainer is and how to reach it. |
| `HW_REVIEW_BASE_REF`, `HW_REVIEW_BASE_BRANCH` | The base a Judgment Day of this task is built against. Unset when `hw` could not compute it. |
| `HW_NO_REPORT` | `1` when the task launched with no report wanted. |
| `HW_CHAINING_ENABLED`, `HW_CHAINING_LEASE_SECONDS`, `HW_CHAINING_LEASE_REASON`, `HW_CHAINING_LEASE_HOLDER` | The pane lease of a task launched with `--keep-pane`. |
| `HW_BROWSER_PROFILE` | A path for the task's own browser profile: `$HW_ARTIFACTS/browser-profile`. It is offered, not applied. |
| `AGENT_BROWSER_NAMESPACE` | `hw-<run id>`: the task's own browser sessions, so it cannot see another task's. |
| `ENGRAM_PROJECT` | The lane's memory label. |
| `CLAUDE_CONFIG_DIR` | The lane's Claude Code account, when the lane names one; unset otherwise. |
| `CLAUDE_CODE_DISABLE_AUTO_MEMORY` | `1` on a Claude Code executor: its contract is its brief and its lane's `CLAUDE.md`, not its own memory. |
| `CLAUDE_CODE_SUBAGENT_MODEL` | The model its subagents run on (the lane's `subagent_model` or `--subagent-model`), on Claude Code only and not when it is `inherit`. |

The `bin/docker` shim, first on an executor's `PATH`, adds one label, `hw.run=$HW_RUN`, to what the executor creates with `docker run`, `docker create`, `docker volume create` and `docker network create`. `hw done` and `hw reap` read that label to remove the task's containers, volumes and networks when it closes. It refuses nothing and changes no other command, and `docker compose` is not labelled: compose labels its own containers.

**Where a lane's own programs go.** The brain guard lets a product executor run, from brain, only the programs it lists: foreman's own in `setup/suite-data/brain-guard-programs.txt`, and a lane's in `<brain>/<lane>/guard-programs.txt`, read only for that lane's executors (`HW_PROJECT`). The rows have the same format, `<path relative to brain> [via=<interpreter>] [first=<arg>[,<arg>…]]`. A row may name only a program under `<lane>/` or `tools/` (a program two lanes run lives in `tools/` and appears in both files); any other row is ignored, so a lane file adds programs and never widens the shipped list. The shipped list names no lane.

## Files

What `install.sh` puts where is the table in [INSTALL.md](INSTALL.md#what-it-installs). Two things it does not list:

| Path | What it is |
|---|---|
| `<work>/<lane>/<task>/.hw/<run>/` | The run directory: its environment (`env`), receipt, transcript log and done marker. It lives in the task's work directory. |
| `<brain>/<lane>/ledger.md` | The brainer's ledger: the orders in force, the items owed and the facts handed over, kept by `ledger`. The brainer's session start puts it back into context. |

## The cockpit

A brainer opened by `brain` runs with a cockpit mod: a card per executor, and a
band above the prompt that totals them and names the one that needs you (an
unanswered `ask-invoker`, say). `/cockpit` opens the full pane. A card says how
the task is going, top to bottom:

```
task-05 · Add retries to the importer        ● working 3h12m · turn 41m
claude · claude-sonnet-5-5 · high · ctx 41% ▰▰▱▱▱▱
2 commits · last 37m ago · gate running 12m
⚠ no progress 47m · 1 ruling queued 25m
                                                   [ receipt ]
```

The task and its brief's title (the brief's first `# ` heading, after its
frontmatter), with its state and how long it has held it; the agent, model,
effort and context; the commits of its branch over the base it was dispatched
on, how long ago the last one landed, and the suite running for it (its
suite-gate slot, or a `setup/test-hw` running in its worktree). The `⚠` line
appears only when something needs you: no progress, a queued ruling, an open
ask or challenge, a blocked report. A working executor that has not moved for 30
minutes (no commit on its branch, no file changed in its worktree, no new line
in its transcript) says `no progress 47m` and turns yellow, so a stuck run does
not look like a busy one. The turn's start is the previous turn's end, so a turn
that began after the executor sat idle is shown longer than it is. The lane
is named beside the task only when the cards span more than one. Each control runs a command
that already exists, so it does nothing the command itself would refuse:

| Control | Runs |
|---|---|
| `receipt` | `hw receipt <lane> <task>` |
| `done` | `hw done <lane> <task>`, after you confirm |
| `ruling` (a text box) | `hw ruling <pane> -`, with the text you type |
| `reply` (a text box, on an open ask) | `channel-send`, back to the executor |
| `verify` | Fills the prompt with a request to check the report against its evidence; runs no verb. |

A control `hw` would refuse is not drawn at all; its reason stays in the state file and in
`hw receipt`, never on the card. The band also shows
the level `hw preflight` gives for the dispatch your brainer is about to run, and only
displays it. The cockpit needs Claude Code 2.1.289 or newer: below that, `brain`
says so and opens without it. Turn it off with `FOREMAN_COCKPIT=0` or
`brain <lane> --no-cockpit`. Reopening a brainer with the cockpit (`brain relaunch`, `brain <lane> --resume <id>`) is in [HOW-TO.md](HOW-TO.md#reopen-brainers).

## Tools foreman works with

Each has code here that installs, pins, launches or reads it. A version is a floor from `lib/hw/deps.conf`; a sha is a pinned commit.
`hw preflight` names a tool below its floor. The herdr and engram floors are the versions foreman was tested on (herdr 0.9.1, engram 3.0.0), not measured breakpoints: an older one may work, and is not tested.

| Tool | What foreman does with it | Needed | Version |
|---|---|---|---|
| [herdr](https://herdr.dev) | Opens every brainer and executor in its tabs or app terminals, and delivers reports through it. | required | 0.9.1 or newer |
| [Claude Code](https://claude.com/claude-code) | Runs the brainer, and a lane's executors by default. | one of the supported agents; needed for the brainer | 2.1.289 or newer |
| [pi](https://github.com/earendil-works/pi) | Runs executors with `--agent pi`, through foreman's own extension. Also runs opt-in Pi brainers. | one of the supported agents | |
| Antigravity CLI (`agy`) | Runs executors with `--agent antigravity` ([L4](KNOWN-LIMITATIONS.md)). | one of the supported agents | 1.5.19 or newer |
| [Go](https://go.dev/dl) | `install.sh` builds `hw-core` with it. | required | 1.22 or newer |
| [engram](https://github.com/Gentleman-Programming/engram) | Brainer memory across sessions and executors' findings; without it nothing is saved to memory, and a report that names no stored `#<id>` is refused only for a run `hw` registered a memory session for. | recommended | 3.0.0 or newer |
| [Bitwarden CLI](https://bitwarden.com/help/cli/) | `hw secret run` hands a brief's `secrets:` to one command's environment ([L2](KNOWN-LIMITATIONS.md)). | optional | |
| [fzf](https://github.com/junegunn/fzf) | Draws the brief picker a bare `hw` opens. | optional | |
| [agent-browser](https://github.com/vercel-labs/agent-browser) | Each run gets its own browser namespace and profile, and `browser-close` proves the close. | optional | |
| [GitHub CLI](https://cli.github.com) and [gh-image](https://github.com/drogers0/gh-image) | `gh-attach` puts screenshots on a pull request or an issue; gh-image is built from a pinned commit. | optional | v1.4.1, `ca57d96` |
| Judgment Day | The bundled blind review by two judges: `install.sh --with-judgment-day`, then `review: judgment-day` (a brief that declares `boundary:` needs it). | optional | bundled |
| [thermo](https://github.com/cursor/plugins) | Review piece: a strict maintainability rubric. | optional | `1e5c90a` |
| [ponytail](https://github.com/DietrichGebert/ponytail) | Review piece: lean-code skills, with hooks and a pi extension. | optional | `2961b52` |
| [pstack](https://github.com/michael-denyer/pstack-claude) | Review piece: skills, agents and hooks, with a pi extension. | optional | `94f5ce9` |
| `tests` | foreman's own review piece for the tests a change ships; its rubric is from [superpowers](https://github.com/obra/superpowers). | optional | `22f0b46` |
| [webguide](https://github.com/GoogleChrome/modern-web-guidance) | Chrome's Modern Web Guidance, loaded with `plugins: [webguide]` on a brief that touches UI. | optional | `4dd9683` |

The five plugins load into one executor, from pinned copies a brain vendors (`install.sh --with-review-plugins`; the export ships none).

## What 1.0 promises

From `1.0.0` the interface is stable and [SemVer](https://semver.org) counts it: a
change that breaks a working setup takes a new major version, a new flag, field or
subcommand a minor, and a fix a patch. The promise covers:

- `hw` and `brain`: their subcommands and flags, and what each one does;
- the invokers (`ask-invoker`, `done-invoker`) and `channel-send`: their arguments and exit codes;
- the brief format: its front matter keys and the values `hw` accepts;
- the install: `install.sh`, the `foreman-setup` command Homebrew links, and the layout it produces;
- the herdr app: its cockpit mod, and the `hc` backend (herdr-core's command line) it runs on.

**Claude Code and pi are the agents the promise is made for.**

**The name.** foreman was named `foreman-sh` up to 0.9.x; from `1.0.0-rc.1` it is
`foreman`: the repository, the formula (`foreman` in the tap)
and the environment variables (`FOREMAN_SH_*` became `FOREMAN_*`). The installer
command is `foreman-setup`. There is no `foreman` executable, because
homebrew-core already has a different formula with that name.

## Source layout (for contributors)

`bin/hw` and `bin/brain` are shims. They find `hw-core`, the Go
binary built from `core/` (one `main` package, standard library only) by
`setup/build-core`, and run it; every verb lives in `core/`, and so does a fix
to one. `lib/hw/deps.sh` and `lib/hw/deps.conf` hold the tool floors `install.sh`
checks. The invokers and `channel-send` are shims to the same core. The cockpit
is `cockpit/` (the mod) plus `bin/cockpit-state` and `bin/hw-actions`, which
write the state it reads and decide which buttons are live.
