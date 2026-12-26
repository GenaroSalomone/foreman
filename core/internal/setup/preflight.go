package setup

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"hwcore/internal/jsonval"
	"hwcore/internal/lanes"
)

// Brain is what one run of the installer was asked to do to a brain. Source, Brain and Repo arrive
// absolute, with their links resolved.
type Brain struct {
	Source, Brain string
	Lane, Repo    string // both or neither
	Base          string // "": Preflight takes the repo's current branch
	Operator      string
	MinModel      string // "none" when there is no floor
	RequestedBy   string // "none" when there is no rule
	BinDir        string // only when --bin-dir was given
	Permissions   string // only when --permissions was given
	JudgmentDay   bool
	ReviewPlugins bool

	Version, Commit, InstalledFrom string
	Staged                         string // the built or prebuilt <os>-<arch>/ directories, "" when there are none
}

// Log is where a step says what it did.
type Log struct{ w io.Writer }

func (l *Log) add(s string)  { fmt.Fprintln(l.w, s) }
func (l *Log) head(s string) { l.add("\n" + s) }
func (l *Log) ok(s string)   { l.add("  ok    " + s) }
func (l *Log) chg(s string)  { l.add("  +     " + s) }
func (l *Log) wrote(changed bool, what, note string) {
	if changed {
		l.chg(what + note)
	} else {
		l.ok(what)
	}
}

const marker = ".brain-install.json"

// Preflight decides every refusal about the brain before the first write. err is a refusal that stops
// at once; refusals are all reported together, under "nothing was written". It fills o.Base.
func Preflight(o *Brain, log *Log) (refusals []string, err error) {
	if within(o.Source, o.Brain) {
		return nil, fmt.Errorf("--brain %s is (or contains) the checkout this installer runs from — choose a new directory", o.Brain)
	}
	if ents, e := os.ReadDir(o.Brain); !jsonval.PyIsFile(o.Brain + "/" + marker) {
		if len(ents) > 0 || (e != nil && !errors.Is(e, fs.ErrNotExist)) {
			return nil, fmt.Errorf("%s exists, is not empty, and was not made by this installer (no %s) — choose another --brain; nothing was written", o.Brain, marker)
		}
	}
	if o.Staged != "" && !jsonval.PyIsFile(o.Staged+"/"+host+"/hw-core") {
		return nil, fmt.Errorf("hw-core is required and your Go builds for another architecture than %s: use a Go for this machine", host)
	}
	if o.Repo != "" {
		if err := checkRepo(o, log); err != nil {
			return nil, err
		}
	}

	refuse := func(format string, a ...any) { refusals = append(refusals, fmt.Sprintf(format, a...)) }
	load := func(path string) *jsonval.Jval {
		doc, err := readDoc(path)
		if err != nil {
			refuse("%s is not valid JSON (%s) — fix or move it; nothing was written", path, err)
		} else if wrong := misshapen(filepath.Base(path), doc); wrong != "" {
			refuse("%s does not have the shape this installer %s — fix or move it", path, wrong)
			return nil
		}
		return doc
	}

	pjPath := o.Brain + "/projects.json"
	pj := load(pjPath)
	pjBad := len(refusals) > 0
	rows := lanes.Field(pj, "lanes")
	if o.Lane != "" {
		if cur := lanes.Field(rows, o.Lane); cur != nil {
			if have := jstr(cur, "checkout"); have != o.Repo {
				refuse("lane '%s' already exists in %s with checkout %s, not %s — pick another lane name", o.Lane, pjPath, have, o.Repo)
			} else {
				floor, req := rowRules(cur)
				if floor != o.MinModel || req != o.RequestedBy {
					refuse("lane '%s' already exists in %s with min-model=%s requested-by=%s, not min-model=%s requested-by=%s — edit projects.json by hand to change them",
						o.Lane, pjPath, floor, req, o.MinModel, o.RequestedBy)
				}
			}
		}
		// The operator is the table's, said once: a name given now over a different one is
		// not silently kept nor silently replaced.
		if op := jstr(pj, "operator"); o.Operator != "" && op != "" && op != o.Operator {
			refuse("%s already names the operator %q, not %q — edit it by hand to change it", pjPath, op, o.Operator)
		}
		for _, m := range jmembers(rows) {
			if m.K != o.Lane && (slices.Contains(append(jstrings(lanes.Field(m.V, "hw_aliases")), jstrings(lanes.Field(m.V, "brain_aliases"))...), o.Lane)) {
				refuse("lane name '%s' is already an alias of lane '%s'", o.Lane, m.K)
			}
		}
	}

	free := func(row *jsonval.Jval) bool {
		v := lanes.Field(row, "brain_guard")
		return v != nil && v.Kind == jsonval.VBool && !v.B
	}
	guarded := o.Lane != "" && !free(lanes.Field(rows, o.Lane)) || slices.ContainsFunc(jmembers(rows), func(m jsonval.Member) bool { return !free(m.V) })
	work := workDir(pj, o.Brain)
	if guarded && !pjBad && within(jsonval.PyRealpath(work), jsonval.PyRealpath(o.Brain)) {
		beside := filepath.Join(filepath.Dir(o.Brain), "work")
		refuse("%s is inside the brain %s: a product executor works in its worktree, the brain guard refuses every command it runs "+
			"there, and it could execute nothing. New brains put work beside the brain (%s). To migrate an installation that "+
			"has <brain>/work: finish or `hw done` its open tasks, move or remove %s, set \"work\" in %s to %s, "+
			"and run this again", work, o.Brain, beside, work, pjPath, beside)
	}

	gjPath := o.Brain + "/guards.json"
	gj := load(gjPath)
	if o.Lane != "" {
		if cur := lanes.Field(lanes.Field(gj, "lanes"), o.Lane); cur != nil {
			if have := jstr(cur, "repo"); have != o.Repo {
				refuse("lane '%s' already exists in %s protecting %s, not %s", o.Lane, gjPath, have, o.Repo)
			}
		}
	}

	// The brain's own .claude/settings.json files are merged later: a shape the merge cannot
	// handle is refused here.
	names := laneNames(gj)
	if o.Lane != "" {
		names = append(names, o.Lane, "brain")
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		load(o.Brain + "/" + laneRel(name) + ".claude/settings.json")
	}

	return refusals, nil
}

func checkRepo(o *Brain, log *Log) error {
	if !jsonval.PyIsDir(o.Repo) {
		return fmt.Errorf("--repo %s does not exist", o.Repo)
	}
	git := func(a ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", o.Repo}, a...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := git("rev-parse", "--git-dir"); err != nil {
		return fmt.Errorf("--repo %s is not a git repository", o.Repo)
	}
	if within(o.Repo, o.Brain) {
		return errors.New("the repo cannot live inside the brain")
	}
	if within(o.Brain, o.Repo) {
		return fmt.Errorf("the brain cannot live inside the repo %s: nothing of the harness is written into a product repository", o.Repo)
	}
	if o.Base == "" {
		base, err := git("symbolic-ref", "--short", "HEAD")
		if err != nil {
			return fmt.Errorf("%s has a detached HEAD; name the branch tasks start from with --base", o.Repo)
		}
		o.Base = base
	}
	if _, err := git("rev-parse", "--verify", "--quiet", "refs/heads/"+o.Base); err != nil {
		return fmt.Errorf("branch '%s' does not exist in %s", o.Base, o.Repo)
	}
	log.ok(fmt.Sprintf("repo %s (base %s)", o.Repo, o.Base))
	return nil
}

// within: path is dir or lives under it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// misshapen: what is wrong with a file's shape, "" for nothing or no file. A null is not an absent key or file.
func misshapen(file string, doc *jsonval.Jval) string {
	is := func(v, like *jsonval.Jval) bool { return v == nil || v.Kind == like.Kind }
	obj, list, text := jobject(), jarray(), jsonval.Jstr("")
	hooks, perm, rows, roots := member(doc, "hooks"), member(doc, "permissions"), member(doc, "lanes"), member(doc, "product_repos")
	switch {
	case file == "settings.json":
		if !is(doc, obj) || !is(hooks, obj) || !is(perm, obj) || !is(member(perm, "deny"), list) || !wellFormed(member(hooks, "PreToolUse")) {
			return "merges into (an object with a hooks.PreToolUse list and a permissions.deny list)"
		}
	case !is(doc, obj):
		return "needs: it is not a JSON object"
	case !is(rows, obj) || slices.ContainsFunc(jmembers(rows), func(m jsonval.Member) bool { return !is(m.V, obj) }):
		return `needs: "lanes" is not an object of objects`
	case !is(roots, list) || slices.ContainsFunc(jitems(roots), func(v *jsonval.Jval) bool { return !is(v, text) }):
		return `needs: "product_repos" is not a list of paths`
	case !is(member(doc, "work"), text) || !is(member(doc, "root"), text):
		return `needs: "work" and "root" are paths`
	}
	return ""
}
