---
# A value is bare: hw reads everything after `key:` (no inline comments). Rare keys
# (release, rehearsal-of, requires-agents, boundary) and what each key does: `hw help flags`.
# kind: build | explore | audit | review | design
kind: build
requested_by: "<who, date: «the request, quoted»>"
# simplest: a kind: build is refused without it. `as ordered` (the request names the solution), or
# `<the change> — rejected: <a simpler option> (<why>)`; any wording that names what was rejected
# It answers for everything already added on that subject, not only for this change.
simplest: <the change> — rejected: <a simpler option> (<why>)
# kills: a setup build is refused without it (other lanes: leave it out). One of
# `product: <lane and its request>`, `feature: <who asked, when, their words>`, `red: <the red, the landing it blocks>`
# kills: <product|feature|red>: <what>
# asked: only when `kind` does not say it (build → build; explore, audit → investigate). An explore that builds writes
# `asked: build`, or it gets no worktree.
# base: only when it is not the lane's default. agent: never; the model: decides it.
# model: the model hw launches when --model is not typed (a lane floor or --model still decides)
model: <alias>
effort: <level>
# Only when they apply:
# review: none (builds only, + review-skip: <why>; absent = the independent review; ignored on a fix round)
# review: [qa] (the reviewer runs the lane's qa-tester at 375 and 1440; a UI diff gets it added to any list; only `review: none` turns it off.
# `tests` is in every build's review: don't write it)
# decision: <what is undecided> (design, or opus/fable outside a build)
# requires: browser, subagents, repo, database
# authorizes: <destination> :: <operation> :: <handle|none> (one line per entry, or a YAML list of them)
# secrets: [<Bitwarden item>]
# round_of: <parent task> (a fix round dispatched as its own task: hw review re-checks only the delta)
---

# <task-name>
<!-- No Report section: the hw prompt already says how to report. Write one only to ask for a specific datum. -->

## Goal
<One sentence: what is true when this is done that is not true now.>

## Context
<Only what the executor cannot get from the code, the CLAUDE.md files or the hw prompt:
history, prior attempts, the engram #ids to read first.>
<One line per premise: <claim> — <file:line | command | engram #id>, or ASSUMED.>
<A file the executor must open: `briefs/assets/<file>` (hw copies it to $HW_ARTIFACTS/brief-assets/).>

## Findings
<A fix round only (`round_of:`): one row per prior review row, `id | disposition | what was done, or why not`. `disposition` is
exactly accepted, declined or deferred; the re-check reviewer is told to copy it into its report (REVIEW-DELTA-BRIEF.md), no gate reads it.
Direct the executor to record round notes and responses in commits or `review.md`, never in the PR description. If the fix changes what ships, ask it to update the description of the change, not to append review history.>

## Limits
- <What THIS task must not touch or do, and why: who owns it, what breaks.>

## Done when
<build — the rules the behaviour must hold on real data, and what it is FOR:>
- [ ] Rule: <…>. Purpose: <…>.
- [ ] <observable, checkable condition>
<investigate — name this section `## Answer` and say what the answer contains.>
<Research: one row per source — source | our code today (file:line) | decision (take, discard, later) and why.>

## Verification
```
<the command hw pins at dispatch and runs itself in `hw done`>
```
<The fence is hw's, run at close, and a setup build needs one. The executor does not run it: for a change that reaches the whole fast gate it exits 75 and nothing runs. The executor runs the subject it wrote or changed (`bash setup/tests/<n>.sh`, OLD/NEW and its mutant) plus a focused `go test -run` for the Go it touched, and commits with `setup/commit-tree`, which runs the touched subjects of 20 s or less. The rest is the train's.>
<A rule that only breaks on real data: a check that runs on that data. A deployed build: a
string only the new build carries. A target that may be unreachable: report the measurement and stop.>
<Say when to stop: stop when the verification passes, or after two attempts that did not improve it, and report what you saw.>

## Mechanism
<Only when the work goes through a tool, MCP, skill, host or credential:>
Mechanism: `<exact name as invoked>`; credential: `secrets: [<item>]` or handle `<handle>`
Precheck:  `<the cheapest call that proves it is live>`
If it fails: report blocked. Not acceptable instead: <the substitutes, by name>.
