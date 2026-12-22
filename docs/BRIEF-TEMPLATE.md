---
# A value is bare: hw reads everything after `key:` (no inline comments). Rare keys
# (release, rehearsal-of, skills, requires-agents, plugins, boundary, placement,
# worktree, database, invoker) and what each key does: `hw help flags`.
# kind: build | explore | audit | review | design
kind: build
# asked: build | investigate
asked: build
requested_by: "<who, date: «the request, quoted»>"
# simplest: a kind: build is refused without it. `as ordered` (the request names the solution), or
# `<the change> — rejected: <a simpler option> (<why>)[, <another> (<why>)]`
simplest: <the change> — rejected: <a simpler option> (<why>)
# kills: a setup build is refused without it (other lanes: leave it out). One of
# `product: <lane and its request>`, `feature: <who asked, when, their words>`, `red: <the red, the landing it blocks>`
# kills: <product|feature|red>: <what>
# base: any task whose result is measured
base: main
# model: the model hw launches when --model is not typed (a lane floor or --model still decides)
model: <alias>
effort: <level>
# Only when they apply:
# review: none (+ review-skip: <why>; absent = the independent review)
# review: [tests, qa] (qa: the reviewer runs the lane's qa-tester at 375 and 1440; a UI diff gets it added to any list; only `review: none` turns it off)
# decision: <what is undecided> (design, or opus/fable outside a build)
# requires: browser, subagents, repo, database
# authorizes: <destination> :: <operation> :: <handle|none>
# secrets: [<Bitwarden item>]
# round_of: <parent task> (a fix round dispatched as its own task: hw review re-checks only the delta)
---

# <task-name>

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

## Verification
```
<the command hw pins at dispatch and runs itself in `hw done`>
```
<The fence is hw's, run at close, and a setup build needs one. The executor does not run it: for a change that reaches the whole fast gate it exits 75 and nothing runs. The executor runs the touched subjects (`bash setup/tests/<n>.sh`) plus a focused `go test -run` for the Go it touched.>
<A rule that only breaks on real data: a check that runs on that data. A deployed build: a
string only the new build carries. A target that may be unreachable: report the measurement and stop.>

## Mechanism
<Only when the work goes through a tool, MCP, skill, host or credential:>
Mechanism: `<exact name as invoked>`; credential: `secrets: [<item>]` or handle `<handle>`
Precheck:  `<the cheapest call that proves it is live>`
If it fails: report blocked. Not acceptable instead: <the substitutes, by name>.
