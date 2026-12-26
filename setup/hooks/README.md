# Git hooks for this repo

`.git/hooks` is not versioned, so a fresh clone has none of this. Install them all:

    setup/install/install-hooks.sh            # install or repair
    setup/install/install-hooks.sh --check    # say what is installed, change nothing

`pre-commit`, `pre-push` and `commit-msg` are regular stubs that run one binary, `.git/hw-gate/foreman-dev`, built from
`main` (`core/internal/verdict`, `core/internal/gate`); it rebuilds itself when `main`'s sources move, and a missing or
broken binary refuses. Git runs nothing for a hook that is absent, not executable or moved by `core.hooksPath`, so
`hw status` prints it in red and `hw train push` refuses to land. An old installer link for `commit-msg` or `pre-push`
refuses until reinstall. In maintainer checkouts only, `HW_GATE=bash` still runs the retained Bash for `pre-commit`.
`setup/commit-tree` builds `foreman-dev` from its own tree, as the Bash it replaced ran that tree's copy.

**`pre-commit`** refuses a commit that mixes shared tooling (`bin/`, `shell/`,
`layouts/`, `setup/plans/`, `setup/hooks/`, `CLAUDE.shared.md`, the root `CLAUDE.md`, `README.md`,
`docs/BRIEF-TEMPLATE.md`) with one project lane's files (`<project>/decisions*`,
`<project>/briefs/`, `<project>/CLAUDE.md`, `<project>/.claude/`), and one that spans two lanes. It then asks the questions
`commit-tree` asks (`core/internal/gate/check.go`): syntax, conflict markers, the decisions budget, the export check, the
suite's tables and test numbers, the shell lint, and the subjects of seconds the commit touches. These subjects use a
small private pool, not the machine's shared workers. If eligible subjects exist and none can start, the commit refuses
and asks you to retry. A subject that hits the wall after starting stays the batch gate's.

That combination is the signature of `git add -A` in a repo several agents write
to at once. A brainer finishing one lane's work swept another agent's
uncommitted `bin/hw` and `CLAUDE.shared.md` into a commit titled after its own
lane's merge decision. Nothing was lost, but the history says a lane's merge
decision contained a 239-line rewrite of hw's delivery path, and whoever wrote
that rewrite never got to describe it.

Stage paths, not `-A`. `--no-verify` overrides it for a change that genuinely
spans both.

## In a shared tree

Do **not** use `git commit -- <paths>` to get past a refusal: it commits working-tree bytes, not a private index, and can
capture another writer's edits. Use `setup/commit-tree` ([`setup/CLAUDE.md`](../CLAUDE.md)).

**`commit-msg`** refuses a message carrying AI attribution: a `Co-Authored-By:` naming an agent vendor, or a
"Generated with [Claude Code]" line, at column 1. A quotation is indented or mid-line and passes; a `#`-prefixed line
passes too (a known gap). Only git's own `-v` diff, under its three-line marker, is left out. The rule is
`core/internal/verdict/message.go`, held equal to `attribution-pattern.sh`, which `pre-commit.old` and `commit-tree.old` read: `commit-msg`
does not see a `commit-tree` commit, and `pre-push` covers those.

**`pre-push`** permits only the `backup` and `github` remotes, and needs a verdict for everything but lane documentation and
release notes.
