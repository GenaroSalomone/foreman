---
kind: review
{{agent_line}}model: {{model}}
{{effort_line}}review: [{{review_list}}]
review_of: {{review_of}}
requested_by: "{{requested_by}}"
asked: {{asked}}
---

# Independent review of {{lane}}:{{task}} @ {{head}}

This file is the template `hw review` fills (core/t6_review.go): `{{slot}}` words are its slots. You are a fresh session, not
the builder's. Judge the bytes at `{{head}}` without changing the checkout. {{write_scope}}

## What you review

- Branch head: `{{head}}` (check `git rev-parse HEAD` in your worktree: it must print exactly that, or close `--blocked`).
- Range: `{{base}}..{{head}}` — {{code_lines}} code-only line(s), review tier **{{tier}}**. `hw review-range` prints an empty range
  here, because this worktree is cut at the reviewed SHA: use the range above.
- Intent: the build's brief, {{build_brief}}. Read it for what was asked, never for what was done: each line of its `## Done when`
  is graded at the head (see «What you leave»).
- The builder's `checks.md` and reported test results are **claims, not evidence**. Re-derive what you rely on: run the
  tests yourself when one decides a finding, and read the files outside the diff that the diff depends on.
- Read `git diff {{base}}..{{head}}` once, then whatever else of the tree you need. Not the builder's transcript.
{{tests}}
- **Your tools:** `Glob` and `Grep` may be absent from this session. Search with `rg` and `fd` in Bash and read ranges with
  `sed -n 'A,Bp' file` (or `Read`, if you have it).
- **The worktree is sparse** (the contract goldens and the other lanes' `briefs/` are not on disk; `git ls-files` still lists them). The test runners (`setup/test-hw`, a Go partition, a subject run by hand) widen it on their own once they will run something, not when they refuse; a bare `go test` in `core/` does not: from the repository root, run `go -C core run ./cmd/foreman-dev sparse-widen "$PWD"` first.
- **Reading a skill's references** (`~/.claude/skills/judgment-day/references/*`): `cat` or `sed -n` them in a command with no
  `mkdir`, redirect or other write: the brain-checkout guard refuses a command that reads there and writes anywhere else.

## What you run, in this one session

{{skill_how}}

{{skills}}

{{jd}}

{{agents}}

{{qa}}

{{guards}}

If you run Judgment Day: **a binary (an image, a font, a compiled file) is checked by you, never by a judge.** The diff counts it as
owed, so open it yourself and write what you saw in `review.md`; keep every binary out of a judge's target paths, since a judge
cannot judge bytes and a coverage relaunch spent on one is wasted. And write the judges' prompts with **intent, not reassurance**:
say what the code is meant to do, never that a value or behaviour is fine ("it sends real mail once the token is changed from
the test value" tells the judge not to look at the very defect the test value is).

A skill that is not among your available skills means this pane was launched without its plugin: close with
`done-invoker --blocked` naming it, never as "not installed". The principle skills are guidance, not reports: apply them to the
diff and say in `review.md` what they changed in your verdict.

## What you also look for

Beyond the skills, every one of these is a defect class this system has already shipped:

1. Side effects (mail, HTTP, files) inside a transaction, or before the record that says they happened is committed.
2. Retry, rerun and a crash between send and record: does one of them lose work or do it twice?
3. Date and time-zone boundaries: Monday and Sunday, month end, UTC against local time.
4. One rule defined in two places that must agree.
5. Tests that call a real service, or that mirror the implementation instead of its behaviour.
6. A test or placeholder value (an API test token, an example sender, placeholder goals) that would ship to real users and make
   the code report work as done.
7. Tests that reach the network through a client the test guard does not patch (`urllib` when the guard patches `requests`).
8. User-visible text driven by placeholder or default data.
9. If the diff sends external messages, moves money, writes live data or migrates data and the build did not declare
   Judgment Day, that is a `should` finding.

## What you leave

**`$HW_ARTIFACTS/review.md`**, first line exactly:

    verdict: approve | changes-needed  head: {{head}}

then one row per finding: `id | blocker|should|follow-up | file:line | failure scenario | fix direction`.

- A `blocker` is exactly one of: (a) a line of the build brief's `## Done when` that the head does not meet, with the evidence
  (a command and its output, or the file:line that shows it); (b) a defect this diff introduces, with a concrete input that
  gives a wrong output or a crash (a missing or toothless test, a broken gate and an unsafe change are defects too), and its
  file:line. Paperwork (a missing changelog fragment, unpasted OLD/NEW output, prose or wording) is never (a) or (b),
  even when `## Done when` asks for it: rate it `should` and open its failure scenario with `[paperwork]`. Everything else is a
  `should` (worth fixing now) or a `follow-up` (already
  there, or beyond this build), and neither changes the verdict. `approve` with a `blocker` row, or `changes-needed` with none,
  is wrong.
- A build gets at most 2 fix rounds: a `changes-needed` after the 2nd escalates to the brainer instead of a 3rd, so name every blocker now.

**`$HW_ARTIFACTS/checks.md`** holds only the one-thing-per-function table, no requirement rows: what a piece found is a row of
`review.md`, and done-invoker proves each piece from your transcript. One row per changed function, with its verdict `simple`,
`split`, `merge` or `inline`, and an action (`none` for `simple`):

        function | what it does | verdict | action

  The functions hw found in the diff (`$HW_ARTIFACTS/functions.txt`, name and path):

{{functions}}

  A row for a function this list missed is welcome.

  Where each of them is called is in `$HW_ARTIFACTS/callers.txt`, one hit per line, `name<TAB>file:line<TAB>text`, from the tree at
  `{{head}}`: at most 5 hits per function, the definition itself left out, and no search for a name under 4 characters (the line
  says so). Read the callers of a function whose behaviour the diff changes before you judge it: a defect outside the diff is a
  `follow-up`, never a `blocker`.

{{post_exception}}

Then `done-invoker "<verdict, the head, how many blockers, the engram ids>"`. Save the findings to engram with
`topic_key: {{lane}}/{{task}}-review/findings`.
