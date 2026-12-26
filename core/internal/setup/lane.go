package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"hwcore/internal/jsonval"
	"hwcore/internal/lanes"
)

// AdoptRow is what an existing lane already declares: a re-run that names neither rule keeps them.
func AdoptRow(brain, lane string) (exists bool, operator, minModel, requestedBy string) {
	pj, _ := readDoc(brain + "/projects.json")
	rows := lanes.Field(pj, "lanes")
	if rows == nil {
		return
	}
	operator = jstr(pj, "operator")
	if row := lanes.Field(rows, lane); row != nil {
		exists = true
		minModel, requestedBy = rowRules(row)
	}
	return
}

func rowRules(row *jsonval.Jval) (minModel, requestedBy string) {
	return lanes.OrDefault(lanes.Field(lanes.Field(row, "model_floor"), "tier"), "none"), lanes.OrDefault(lanes.Field(row, "requested_by"), "none")
}

// workDir is where task worktrees live: the table's own, else under its `root`, else beside the brain.
func workDir(pj *jsonval.Jval, brain string) string {
	w := jstr(pj, "work")
	if root := jstr(pj, "root"); w == "" && root != "" {
		w = root + "/work"
	}
	if w == "" {
		return filepath.Join(filepath.Dir(brain), "work")
	}
	return lanes.ExpandHome(w, os.Getenv("HOME")) // the `lanes` rule, as hw reads it: no $VARS
}

func laneNames(gj *jsonval.Jval) (names []string) {
	for _, m := range jmembers(lanes.Field(gj, "lanes")) {
		names = append(names, m.K)
	}
	return names
}

func addMissing(list *jsonval.Jval, values ...string) {
	for _, v := range values {
		if !slices.Contains(jstrings(list), v) {
			list.Arr = append(list.Arr, jsonval.Jstr(v))
		}
	}
}

// laneRel is a lane's directory inside the brain; the root lane "brain" is the brain itself.
func laneRel(name string) string {
	if name == "brain" {
		return ""
	}
	return name + "/"
}

// Lane writes the brain's own files and, when a lane was asked for, the lane. What the person may
// edit is created when absent, and otherwise only gains what is missing.
func Lane(o *Brain, log *Log) error {
	if err := keptFiles(o, log, "CLAUDE.md", brainRules, ".gitignore", "work/\n.hw-*\n*.bak-*\n"); err != nil {
		return err
	}
	if o.Lane == "" {
		if _, err := os.Stat(o.Brain + "/projects.json"); err != nil {
			log.add("  --    no lane yet: projects.json and guards.json are written with the first --lane")
		}
		return nil
	}
	log.head("lane " + o.Lane + " → " + o.Repo)
	if err := os.MkdirAll(o.Brain+"/"+o.Lane+"/briefs", 0o777); err != nil {
		return err
	}
	if err := keptFiles(o, log,
		o.Lane+"/CLAUDE.md", strings.NewReplacer("$LANE", o.Lane, "$REPO", o.Repo).Replace(laneRules),
		o.Lane+"/decisions.md", "# "+o.Lane+" — decisions\n\nAppend-only. Each entry: the ruling, what it rules out, what would reverse it.\n"); err != nil {
		return err
	}
	guards, err := laneTables(o, log)
	if err != nil {
		return err
	}
	return laneGuards(o, log, guards)
}

// keptFiles takes path, body pairs and creates the ones that are absent.
func keptFiles(o *Brain, log *Log, pairs ...string) error {
	for i := 0; i < len(pairs); i += 2 {
		if _, err := os.Stat(o.Brain + "/" + pairs[i]); err == nil {
			log.ok(pairs[i] + " (kept)")
			continue
		}
		if _, err := write(o.Brain+"/"+pairs[i], []byte(pairs[i+1]), false); err != nil {
			return err
		}
		log.chg(pairs[i])
	}
	return nil
}

// editJSON reads a file of the brain (nil when absent), changes it and writes it when it differs.
func editJSON(o *Brain, log *Log, rel string, change func(*jsonval.Jval) *jsonval.Jval) (*jsonval.Jval, error) {
	doc, err := readDoc(o.Brain + "/" + rel)
	if err != nil {
		return nil, err
	}
	doc = change(doc)
	changed, err := write(o.Brain+"/"+rel, pretty(doc), false)
	if err == nil {
		log.wrote(changed, rel, "")
	}
	return doc, err
}

// laneTables puts the lane into projects.json and guards.json, and returns the second.
func laneTables(o *Brain, log *Log) (*jsonval.Jval, error) {
	pj, err := readDoc(o.Brain + "/projects.json")
	if err != nil {
		return nil, err
	}
	work := workDir(pj, o.Brain)
	if err := os.MkdirAll(work, 0o777); err != nil {
		return nil, err
	}
	if _, err := editJSON(o, log, "projects.json", func(pj *jsonval.Jval) *jsonval.Jval {
		return tableWith(pj, o, work)
	}); err != nil {
		return nil, err
	}
	return editJSON(o, log, "guards.json", func(gj *jsonval.Jval) *jsonval.Jval {
		return guardsWith(gj, o, filepath.Join(work, o.Lane))
	})
}

// laneGuards gives each brainer its settings and its hook: the Bash hook plus the deny half the
// hook cannot see, over every protected root.
func laneGuards(o *Brain, log *Log, gj *jsonval.Jval) error {
	names := laneNames(gj)
	roots := jstrings(lanes.Field(gj, "product_repos"))
	for _, name := range names {
		if _, err := editJSON(o, log, laneRel(name)+".claude/settings.json", func(st *jsonval.Jval) *jsonval.Jval {
			return settingsWith(st, roots)
		}); err != nil {
			return err
		}
	}
	slices.Sort(names)
	for _, name := range names {
		rel, depth := laneRel(name)+".claude/hooks/deny-repo-writes.py", "3"
		if name == "brain" {
			depth = "2"
		}
		changed, err := write(o.Brain+"/"+rel, []byte(strings.NewReplacer("$1", name, "$2", depth).Replace(shim)), false)
		if err != nil {
			return err
		}
		if err := os.Chmod(o.Brain+"/"+rel, 0o755); err != nil {
			return err
		}
		log.wrote(changed, rel, "")
	}
	return nil
}

// tableWith is projects.json with the lane in it; a row or an operator already there stays.
func tableWith(pj *jsonval.Jval, o *Brain, work string) *jsonval.Jval {
	if pj == nil {
		pj = jobject("comment", jarray("The lanes this brain dispatches. Written by install.sh; see hw --help."), "work", work, "lanes", jobject())
	}
	yes := &jsonval.Jval{Kind: jsonval.VBool, B: true}
	entry := jobject(
		"product_repo", yes, "hw_aliases", jarray(), "brain_aliases", jarray(),
		"space", o.Lane, "engram", o.Lane, "vendor", "claude", "account", "default",
		"checkout", o.Repo, "base", o.Base, "base_ref_prefix", "", "branch", "task/{task}",
		"worktree_root", "{work}/{lane}", "worktree", "{work}/{lane}/{task}", "build", "git-worktree",
		"db", jobject("line", "none — this lane provisions no database", "no_db_inert", yes))
	if o.MinModel != "none" {
		jdefault(entry, "model_floor", jobject("tier", o.MinModel))
	}
	if o.RequestedBy != "none" {
		jdefault(entry, "requested_by", jsonval.Jstr(o.RequestedBy))
	}
	jdefault(jdefault(pj, "lanes", jobject()), o.Lane, entry)
	if o.Operator != "" {
		jdefault(pj, "operator", jsonval.Jstr(o.Operator))
	}
	return pj
}

func guardsWith(gj *jsonval.Jval, o *Brain, worktrees string) *jsonval.Jval {
	if gj == nil {
		gj = jobject(
			"comment", jarray("What the read-only guards protect. Written by install.sh.", "Absolute paths, so the policy does not follow $HOME."),
			"brain_root", o.Brain, "product_repos", jarray(),
			"defaults", jobject(
				"git_tail", "The brainer is read-only there — only the task's executor changes repo state, in its own worktree. Read-only git (log/status/diff/show/rev-list) is allowed.",
				"redirect_tail", "If you were only reading and the '>' is part of a search pattern, keep the tree's absolute path out of the command. This check resolves the redirect's actual target before deciding, so respelling the path does not change the answer."),
			"lanes", jobject())
	}
	roots := jdefault(gj, "product_repos", jarray())
	addMissing(roots, o.Repo, worktrees)
	rows := jdefault(gj, "lanes", jobject())
	row := func(name, writeHere, where string) {
		jdefault(rows, name, jobject("repo", o.Repo, "worktrees", worktrees, "write_here", writeHere, "where", where))
	}
	row("brain", o.Brain+"/<lane>/", "a product repo or a live worktree")
	row(o.Lane, o.Brain+"/"+o.Lane+"/", fmt.Sprintf("the %s repo or a live %s worktree", o.Lane, o.Lane))
	return gj
}

// settingsWith merges the guard into a brainer's settings, replacing nothing.
func settingsWith(st *jsonval.Jval, roots []string) *jsonval.Jval {
	if st == nil {
		st = jobject()
	}
	deny := jdefault(jdefault(st, "permissions", jobject()), "deny", jarray())
	for _, r := range roots {
		addMissing(deny, "Edit(/"+r+"/**)", "Read(/"+r+"/**/.env*)")
	}
	pre := jdefault(jdefault(st, "hooks", jobject()), "PreToolUse", jarray())
	// `|| exit 2`: a hook that cannot run at all (no python3 — exit 127) is a
	// NON-blocking error to Claude Code, i.e. an allow. 2 is its refusal.
	const cmd = "$CLAUDE_PROJECT_DIR/.claude/hooks/deny-repo-writes.py || exit 2"
	if slices.Contains(commands(pre), cmd) {
		return st
	}
	pre.Arr = append(pre.Arr, jobject("matcher", "Bash", "hooks",
		&jsonval.Jval{Kind: jsonval.VArr, Arr: []*jsonval.Jval{jobject("type", "command", "command", cmd)}}))
	return st
}

const brainRules = `# Rules for every agent under this brain

- A brainer (` + "`brain <lane>`" + `) thinks and delegates; it does not write in a
  product repository. Its read-only guard enforces that for Bash, and its
  ` + "`.claude/settings.json`" + ` deny list for Edit/Write.
- An executor (` + "`hw <lane> <task> --brief <lane>/briefs/<task>.md`" + `)
  works in its own worktree and ends every task with ` + "`done-invoker \"<summary>\"`" + `
  (or ` + "`done-invoker --blocked \"<why>\"`" + `). Those are shell commands, not tools.
- ` + "`<lane>/decisions.md`" + ` holds what was decided and what it rules out.
- Nothing of this brain is committed into a product repository.
`

const laneRules = "# $LANE\n\nThe brainer for `$REPO`. Read-only there: plan, write briefs in\n`briefs/`, dispatch with `hw $LANE <task> --brief $LANE/briefs/<task>.md`,\nand record what was decided in `decisions.md`.\n"

const shim = `#!/usr/bin/env -S python3 -I
"""The '$1' brainer's read-only guard. Generated by install.sh; the logic is
setup/guards/deny_repo_writes.py and the policy guards.json, both at the brain
root. A module that does not load DENIES every Bash command: Claude Code runs a
command whose PreToolUse hook merely crashed."""
import json
import pathlib
import sys

LANE = "$1"


def _deny(reason):
    print(json.dumps({"hookSpecificOutput": {
        "hookEventName": "PreToolUse", "permissionDecision": "deny",
        "permissionDecisionReason": reason}}))
    raise SystemExit(0)


try:
    sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[$2] / "setup" / "guards"))
    from deny_repo_writes import main
except Exception as exc:  # noqa: BLE001 — any failure here must deny
    try:
        payload = json.load(sys.stdin)
    except Exception:
        raise SystemExit(0)
    if payload.get("tool_name") != "Bash":
        raise SystemExit(0)
    _deny("Blocked: the %s read-only guard could not load setup/guards/deny_repo_writes.py "
          "(%s: %s). Every Bash command is refused until it loads." % (LANE, type(exc).__name__, exc))

if __name__ == "__main__":
    main(LANE)
`
