package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"hwcore/internal/verdict"
)

// Change is one commit being made: the tree it would write over the parent it rests on.
type Change struct {
	Repo         verdict.Repo // Dir is the worktree root: the checkers run from its setup/
	Parent, Tree string
	Ref          string // the branch that moves, whose own files take no test number from it
	Merge        bool
	Index        string    // an index that holds Tree; "" is the process's
	Out          io.Writer // what a checker says while it passes
}

// Refusal is a question of a commit answered no; any other error is a question that could not be asked.
type Refusal struct{ Question, Msg string }

func (r *Refusal) Error() string { return r.Msg }

func refusal(question, format string, a ...any) error {
	return &Refusal{question, fmt.Sprintf(format, a...)}
}

// entry is one path of the diff parent..tree.
type entry struct{ status, mode, sha, path string }

func (c Change) entries() ([]entry, error) {
	raw, err := c.Repo.Git("diff-tree", "-r", "-z", "--no-renames", "--raw", "--no-abbrev", c.Parent, c.Tree)
	if err != nil {
		return nil, err
	}
	f := strings.Split(raw, "\x00")
	var out []entry
	for i := 0; i+1 < len(f); i += 2 {
		m := strings.Fields(strings.TrimPrefix(f[i], ":"))
		if len(m) != 5 {
			return nil, fmt.Errorf("cannot read the diff line %q", f[i])
		}
		out = append(out, entry{status: m[4], mode: m[1], sha: m[3], path: f[i+1]})
	}
	return out, nil
}

func paths(es []entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.path)
	}
	return out
}

// tracked is every path of the tree.
func (c Change) tracked(tree string, under ...string) ([]string, error) {
	raw, err := c.Repo.Git(append([]string{"ls-tree", "-r", "-z", "--name-only", tree, "--"}, under...)...)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(raw, func(r rune) bool { return r == 0 }), nil
}

// blob is the file at path in the tree; ok is false only when the tree has none.
func (c Change) blob(tree, path string) (body string, ok bool, err error) {
	id, err := c.Repo.Git("ls-tree", tree, "--", path)
	if err != nil || id == "" {
		return "", false, err
	}
	body, err = c.Repo.Git("cat-file", "blob", tree+":"+path)
	return body, err == nil, err
}

// has says the worktree carries a checker; one that cannot be looked at is an error.
func (c Change) has(rel string) (bool, error) {
	_, err := os.Stat(filepath.Join(c.Repo.Dir, rel))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// tool runs a program of the worktree and returns what it said; a red exit is a refusal of question.
func (c Change) tool(question string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = c.Repo.Dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return "", fmt.Errorf("cannot run %s: %w", name, err)
		}
		return "", refusal(question, "%s refuses this commit:\n%s", question, indent(string(out)))
	}
	return string(out), nil
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n    ")
}

// CheckCommit asks a commit every static question, the cheapest first, and returns the first no. git commit and commit-tree both
// ask it.
func CheckCommit(c Change) error {
	es, err := c.entries()
	if err != nil {
		return err
	}
	for _, q := range []func(Change, []entry) error{syntax, markers, decisions, export, deps, budgetEntry, testNumber, suiteBudget, shellLint} {
		if err := q(c, es); err != nil {
			return err
		}
	}
	return nil
}

var shellHeader = []string{"bash", "#!/bin/sh", "#!/usr/bin/env sh"}

func syntax(c Change, es []entry) error {
	for _, e := range es {
		if e.mode != "100644" && e.mode != "100755" { // a deletion, a link, a submodule
			continue
		}
		body, err := c.Repo.Git("cat-file", "blob", e.sha)
		if err != nil {
			return err
		}
		first, _, _ := strings.Cut(body, "\n")
		header := strings.HasPrefix(first, "#!")
		var argv []string
		switch {
		case strings.HasSuffix(e.path, ".py") || header && strings.Contains(first, "python"):
			argv = []string{"python3", "-I", "-c", "import ast,sys; ast.parse(sys.stdin.buffer.read())"} // parsed, never imported
		case strings.HasSuffix(e.path, ".sh") || header && slices.ContainsFunc(shellHeader, func(s string) bool { return strings.Contains(first, s) }):
			argv = []string{"bash", "-n"}
		default:
			continue
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin = strings.NewReader(body + "\n")
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				return fmt.Errorf("cannot run %s: %w", argv[0], err)
			}
			return refusal("syntax", "syntax error in %s (%s)", e.path, strings.Join(argv[:2], " "))
		}
	}
	return nil
}

var marker = regexp.MustCompile(`(?m)^\+(<<<<<<<|>>>>>>>)( |$).*`)

func markers(c Change, _ []entry) error {
	diff, err := c.Repo.Git("diff-tree", "-r", "-p", "-U0", "--no-renames", "--no-ext-diff", "--no-textconv", c.Parent, c.Tree)
	if err != nil {
		return err
	}
	if m := marker.FindAllString(diff, 5); m != nil {
		return refusal("conflict-marker", "a leftover conflict marker:\n%s", indent(strings.Join(m, "\n")))
	}
	return nil
}

// ask says a path of es is one of those a question is about, and the worktree has its checker.
func (c Change) ask(es []entry, checker string, about func(entry) bool) (bool, error) {
	if !slices.ContainsFunc(es, about) {
		return false, nil
	}
	return c.has(checker)
}

func decisions(c Change, es []entry) error {
	const check = "setup/hooks/decisions-check.py"
	ok, err := c.ask(es, check, func(e entry) bool { return strings.HasSuffix(e.path, "/decisions.md") })
	if !ok || err != nil {
		return err
	}
	var env []string
	if c.Index != "" {
		env = []string{"GIT_INDEX_FILE=" + c.Index}
	}
	out, err := c.tool("decisions-check", env, "python3", check, "--staged")
	fmt.Fprint(c.Out, out)
	return err
}

// stale asks setup/export/gate's own scanner whether each line of the allowlist still excuses something: the cut refuses
// one that excuses nothing, and setup/export/check lets it through. A page rendered under site/ has no source here.
const stale = `
import importlib.machinery, importlib.util, json, pathlib, sys
root = pathlib.Path(sys.argv[1]); here = root / "setup/export"
sys.dont_write_bytecode = True
def load(name, path):
    loader = importlib.machinery.SourceFileLoader(name, str(path))
    mod = importlib.util.module_from_spec(importlib.util.spec_from_loader(name, loader))
    loader.exec_module(mod)
    return mod
classify, gate = load("c", here / "classify.py"), load("g", here / "gate")
tracked = json.loads(pathlib.Path(sys.argv[2]).read_text())["tracked"]
included = set(classify.classify(here / "manifest", tracked)[0])
terms = gate.load_terms(here / "terms", root)
allow = gate.load_allow(here / "allow")
bad = 0
for (label, kind, match), line in sorted(allow.items(), key=lambda i: i[1]):
    name = label.removesuffix(" (path)")
    overlay = "setup/export/overlay/" + name
    sources = [overlay] if overlay in tracked else [name] if name in included else []
    if name == "docs/RELEASE-NOTES.md":
        sources += [p for p in tracked if p.startswith("setup/export/overlay/changes/") and p.endswith(".md")]
    if not sources and (name.startswith("site/") or label.startswith("(")):
        continue
    hits = []
    for s in sources:
        if label != name:
            gate.scan_text(label, name, terms, hits)
        elif (root / s).is_file():
            gate.scan_text(label, (root / s).read_bytes().decode("utf-8", "replace"), terms, hits)
    if not any(gate.allow_keys(h, (), {(label, kind, match): line}) for h in hits):
        print("setup/export/allow:%d: stale-allow: %s %s %s" % (line, label, kind, match)); bad = 1
sys.exit(bad)
`

func export(c Change, _ []entry) error {
	const check = "setup/export/check"
	for _, f := range []string{check, "setup/export/manifest"} {
		if ok, err := c.has(f); !ok || err != nil {
			return err
		}
	}
	tracked, err := c.tracked(c.Tree)
	if err != nil {
		return err
	}
	list, err := os.CreateTemp("", "export-tracked.")
	if err != nil {
		return err
	}
	defer os.Remove(list.Name())
	if err := errors.Join(json.NewEncoder(list).Encode(map[string]any{"tracked": tracked}), list.Close()); err != nil {
		return err
	}
	if _, err := c.tool("export", nil, "python3", check, "--root", c.Repo.Dir, "--tracked", list.Name()); err != nil {
		var no *Refusal
		if errors.As(err, &no) {
			no.Msg += "\nA NEW or DELETED file: edit setup/export/manifest and name it in the same commit-tree call. `python3 setup/export/check --tracked FILE` asks over a list of paths instead of the index."
		}
		return err
	}
	if ok, err := c.has("setup/export/allow"); !ok || err != nil {
		return err
	}
	_, err = c.tool("export", nil, "python3", "-I", "-c", stale, c.Repo.Dir, list.Name())
	return err
}

// added are the new files of es that match want.
func added(es []entry, want *regexp.Regexp) []string {
	var out []string
	for _, e := range es {
		if e.status == "A" && want.MatchString(e.path) {
			out = append(out, e.path)
		}
	}
	return out
}

// unlisted are the new files of es that match want and that the table of the tree does not list.
func (c Change) unlisted(es []entry, table string, want *regexp.Regexp, listed func(body, name string) bool) ([]string, error) {
	files := added(es, want)
	if files == nil {
		return nil, nil
	}
	body, ok, err := c.blob(c.Tree, table)
	if !ok || err != nil {
		return nil, err
	}
	return slices.DeleteFunc(files, func(p string) bool { return listed(body, p) }), nil
}

var (
	coreSource = regexp.MustCompile(`^core/[^/]*\.go$`)
	testFile   = regexp.MustCompile(`^setup/tests/([0-9]+)-[^/]*\.sh$`)
)

func deps(c Change, es []entry) error {
	missing, err := c.unlisted(es, "setup/suite-data/go-test-deps.txt", coreSource, func(body, p string) bool {
		return strings.HasSuffix(p, "_test.go") || strings.Contains("\n"+body, "\n"+p+"\t")
	})
	if len(missing) == 0 {
		return err
	}
	return refusal("go-test-deps", "a new core source file has no line in setup/suite-data/go-test-deps.txt (test 1014 goes red on main for it). Add, one line per file, and commit that file too:\n%s",
		indent(strings.Join(missing, "\t*\n")+"\t*"))
}

func budgetEntry(c Change, es []entry) error {
	missing, err := c.unlisted(es, "setup/suite-data/test-budgets.json", testFile, func(body, p string) bool {
		return strings.Contains(body, `"`+filepath.Base(p)+`":`)
	})
	if len(missing) == 0 {
		return err
	}
	return refusal("test-budget-entry", "a new setup/tests subject has no entry in setup/suite-data/test-budgets.json (the gate refuses to start without it). Add one per subject inside \"files\", and commit that file too:\n%s",
		indent(strings.Join(missing, "\n")))
}

// testNumber refuses a new subject on a number that the tree, main, a task branch or a train already holds. A merge brings
// its branches' files, so it is held to its own tree, the old duplicates aside.
func testNumber(c Change, es []entry) error {
	files := added(es, testFile)
	if files == nil {
		return nil
	}
	refs := []string{c.Tree}
	var old []string
	if c.Merge {
		body, _, err := c.blob(c.Tree, "setup/suite-data/test-number-dups.txt")
		if err != nil {
			return err
		}
		old = strings.Fields(body)
	} else {
		raw, err := c.Repo.Git("for-each-ref", "--format=%(refname)", "refs/heads/main", "refs/heads/task/", "refs/heads/train*")
		if err != nil {
			return err
		}
		refs = append(refs, slices.DeleteFunc(strings.Fields(raw), func(r string) bool { return r == c.Ref })...)
	}
	for _, ref := range refs {
		held, err := c.tracked(ref, "setup/tests/")
		if err != nil {
			return err
		}
		for _, p := range files {
			n := testFile.FindStringSubmatch(p)[1]
			if slices.Contains(old, n) {
				continue
			}
			for _, h := range held {
				if m := testFile.FindStringSubmatch(h); m != nil && m[1] == n && h != p {
					where := strings.TrimPrefix(ref, "refs/heads/")
					if ref == c.Tree {
						where = "this tree"
					}
					return refusal("test-number", "%s takes test number %s, and %s already has %s under that number. Take a free one with setup/next-test-number.", p, n, where, h)
				}
			}
		}
	}
	return nil
}

var budgetTable = regexp.MustCompile(`^setup/(suite-data/(test-budgets\.json|test-budget-ceilings\.tsv|retired-subjects\.txt|go-test-partitions\.txt)|test-budget-gate)$`)

func suiteBudget(c Change, es []entry) error {
	const gateScript = "setup/test-budget-gate"
	ok, err := c.ask(es, gateScript, func(e entry) bool { return budgetTable.MatchString(e.path) })
	if !ok || err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "gate-budget.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// the tables of the tree, side by side as the gate reads them
	for _, name := range []string{"test-budgets.json", "test-budget-ceilings.tsv", "retired-subjects.txt", "go-test-partitions.txt"} {
		body, ok, err := c.blob(c.Tree, "setup/suite-data/"+name)
		if err != nil {
			return err
		}
		if !ok && name == "test-budgets.json" {
			return nil
		}
		if name == "test-budget-ceilings.tsv" {
			name = "ceilings.tsv"
		} else if !ok {
			continue
		}
		if ok {
			body += "\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	_, err = c.tool("test-budget-gate", nil, "python3", gateScript, filepath.Join(dir, "test-budgets.json"), filepath.Join(dir, "ceilings.tsv"))
	return err
}

func shellLint(c Change, es []entry) error {
	const lint = "setup/shell-lint"
	ok, err := c.ask(es, lint, func(e entry) bool { return e.status != "D" })
	if !ok || err != nil {
		return err
	}
	args := []string{c.Parent, c.Tree}
	for _, e := range es {
		if e.status != "D" {
			args = append(args, e.path)
		}
	}
	out, err := c.tool("shell-lint", nil, filepath.Join(c.Repo.Dir, lint), args...)
	fmt.Fprint(c.Out, out) // a clean run still says which check did not run
	return err
}

var tooling = regexp.MustCompile(`^(bin/|lib/|shell/|layouts/|setup/plans/|setup/hooks/|CLAUDE\.shared\.md|CLAUDE\.md$|README\.md|docs/BRIEF-TEMPLATE\.md)`)

// lanes refuses the signature of `git add -A` in a shared checkout: two lanes, or shared tooling with a lane's own files.
// git commit alone asks it: commit-tree names its paths.
func lanes(root string, staged []string) error {
	raw, err := os.ReadFile(filepath.Join(root, "projects.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var table struct{ Lanes map[string]any }
	if err == nil {
		err = json.Unmarshal(raw, &table)
	}
	if err != nil || table.Lanes == nil {
		return fmt.Errorf("cannot read the lanes of %s/projects.json: %v. Restore it and commit again", root, err)
	}
	var tools, own []string
	spans := map[string]bool{}
	for _, p := range staged {
		if tooling.MatchString(p) {
			tools = append(tools, p)
		}
		lane, rest, ok := strings.Cut(p, "/")
		if _, is := table.Lanes[lane]; !ok || !is || lane == "setup" {
			continue
		}
		spans[lane] = true
		if strings.HasPrefix(rest, "decisions") || strings.HasPrefix(rest, "briefs/") || strings.HasPrefix(rest, "CLAUDE.md") || strings.HasPrefix(rest, ".claude/") {
			own = append(own, p)
		}
	}
	const way = "Stage the paths this commit is about (git reset && git add <files>); if it really spans them: git commit --no-verify"
	if len(spans) > 1 {
		return refusal("two-lanes", "this commit spans %d project lanes, the signature of `git add -A`:\n%s\n%s", len(spans), indent(strings.Join(staged, "\n")), way)
	}
	if tools != nil && own != nil {
		return refusal("tooling-and-lane", "this commit mixes shared tooling with a project lane:\n%s\n%s", indent(strings.Join(append(tools, own...), "\n")), way)
	}
	return nil
}

// PreCommit answers `git commit` over the staged tree.
func PreCommit(dir string, out io.Writer) error {
	root, err := verdict.Repo{Dir: dir}.Git("rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	c := Change{Repo: verdict.Repo{Dir: root}, Out: out}
	unborn := "" // the branch of a first commit, which no ref holds yet
	if c.Parent, err = c.Repo.Git("rev-parse", "--verify", "-q", "HEAD"); err != nil {
		ref, named := c.Repo.Git("symbolic-ref", "-q", "HEAD")
		if named != nil { // a broken ref or an unreadable packed-refs fails here too
			return errors.New("HEAD does not resolve and names no branch still to be born, so there is no parent to compare with. Look with `git status` and `git log -1`; if you are certain: git commit --no-verify")
		}
		unborn = ref
		if c.Parent, err = c.Repo.Git("hash-object", "-t", "tree", os.DevNull); err != nil {
			return err
		}
	}
	if c.Tree, err = c.Repo.Git("write-tree"); err != nil {
		return err
	}
	es, err := c.entries()
	if err != nil || len(es) == 0 {
		return err
	}
	mergeHead, err := c.Repo.Git("rev-parse", "--path-format=absolute", "--git-path", "MERGE_HEAD")
	if err != nil {
		return err
	}
	if _, err := os.Stat(mergeHead); err == nil {
		c.Merge = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !c.Merge {
		c.Ref = unborn
		if c.Ref == "" {
			if c.Ref, err = c.Repo.Git("rev-parse", "--symbolic-full-name", "HEAD"); err != nil {
				return err
			}
		}
		if err := lanes(root, paths(es)); err != nil {
			return err
		}
	}
	if err := CheckCommit(c); err != nil {
		return err
	}
	if c.Merge { // the tree of a merge is gated at push
		return nil
	}
	return Touched(c, os.Getenv)
}
