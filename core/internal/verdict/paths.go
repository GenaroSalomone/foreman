// Package verdict is the one answer to what a verdict proves and who may push: the path rule, the store of verdicts,
// the attribution rule of a message and the decision of a push.
package verdict

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// Repo is the repository every git question is asked in; "" is the process's directory.
type Repo struct {
	Dir string
	Env []string // beside the process's
}

func (r Repo) Git(args ...string) (string, error) { return r.Pipe("", args...) }

// Pipe is Git with an input.
func (r Repo) Pipe(stdin string, args ...string) (string, error) {
	out, err := r.pipe(stdin, args...)
	return strings.TrimSuffix(out, "\n"), err
}

// GitRaw preserves object bytes, including a file's final newline.
func (r Repo) GitRaw(args ...string) (string, error) { return r.pipe("", args...) }

func (r Repo) pipe(stdin string, args ...string) (string, error) {
	c := exec.Command("git", append([]string{"-c", "core.quotePath=false"}, args...)...)
	c.Dir = r.Dir
	c.Env = append(os.Environ(), r.Env...)
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	var errs strings.Builder
	c.Stderr = &errs
	out, err := c.Output()
	if err == nil && strings.Contains(errs.String(), "error:") { // diff-tree --stdin skips a tree it cannot read and exits 0
		err = errors.New("git reported an error and exited 0")
	}
	if err != nil {
		named, _, _ := strings.Cut(strings.Join(args, " "), " -- ") // hundreds of paths would bury what git said
		return "", fmt.Errorf("git %s: %w: %s", named, err, strings.TrimSpace(errs.String()))
	}
	return string(out), nil
}

// CommonDir is the git directory every worktree shares, absolute.
func (r Repo) CommonDir() (string, error) {
	return r.Git("rev-parse", "--path-format=absolute", "--git-common-dir")
}

// Cover is what a tree may differ in from a verified one and still be covered by it.
type Cover int

const (
	Docs  Cover = 1 << iota // lane documentation the suite does not read
	Notes                   // what setup/release/notes writes, and the dependency table no test reads
)

//go:embed lane-docs-patterns.txt
var docsPolicy string

var (
	docRules  = strings.Split(strings.TrimSuffix(docsPolicy, "\n"), "\n")
	laneName  = regexp.MustCompile(docRules[0])
	notesPath = regexp.MustCompile(`^(setup/export/overlay/(CHANGELOG\.md|docs/RELEASE-NOTES\.md|changes/[^/]+\.md)|setup/releases/highlights/[^/]+\.md|setup/suite-data/subject-deps\.txt)$`)
	// setup's own decisions, ledger and drafts are read by tests
	setupRead = regexp.MustCompile(docRules[1])
)

// Paths is the one path rule. Without lanes nothing is documentation.
type Paths struct {
	Repo Repo
	doc  *regexp.Regexp
}

// LoadPaths reads the lane names from projects.json of ref; a table it cannot read, or a key that is no lane name, leaves no lane.
func LoadPaths(repo Repo, ref string) Paths {
	p := Paths{Repo: repo}
	raw, err := repo.Git("cat-file", "blob", ref+":projects.json")
	var table struct{ Lanes map[string]any }
	if err != nil || json.Unmarshal([]byte(raw), &table) != nil || len(table.Lanes) == 0 {
		return p
	}
	var lanes []string
	for name := range table.Lanes {
		if !laneName.MatchString(name) {
			return p
		}
		lanes = append(lanes, name)
	}
	slices.Sort(lanes)
	p.doc = regexp.MustCompile(`^(` + strings.Join(lanes, "|") + `)/` + strings.TrimPrefix(docRules[2], "^"))
	return p
}

type change struct{ status, path string }

// allows says one changed path leaves the verdict of from standing for to.
func (p Paths) allows(from, to string, c change, allow Cover) (bool, error) {
	if allow&Notes != 0 && notesPath.MatchString(c.path) {
		return true, nil
	}
	if allow&Docs == 0 || p.doc == nil || setupRead.MatchString(c.path) || !p.doc.MatchString(c.path) {
		return false, nil
	}
	if !strings.HasSuffix(c.path, "/decisions.md") {
		return true, nil
	}
	if c.status != "M" { // created or deleted: the header changed
		return false, nil
	}
	old, err := p.header(from, c.path)
	if err != nil {
		return false, err
	}
	now, err := p.header(to, c.path)
	return err == nil && old == now, err
}

// header is a decisions.md up to its first `---` after line 1 (setup/test-hw-snapshot.py decisions_header).
func (p Paths) header(tree, path string) (string, error) {
	blob, err := p.Repo.Git("cat-file", "blob", tree+":"+path)
	if err != nil {
		return "", err
	}
	lines := strings.Split(blob, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			return strings.Join(lines[:i], "\n"), nil
		}
	}
	return blob, nil
}

// OnlyDocs says every path between two trees is allowed, and names them; identical trees are allowed with no path.
func (p Paths) OnlyDocs(from, to string, allow Cover) ([]string, bool, error) {
	raw, err := p.Repo.Git("diff-tree", "-r", "-z", "--no-renames", "--name-status", from, to)
	if err != nil {
		return nil, false, err
	}
	f := strings.Split(raw, "\x00")
	var changes []change
	for i := 0; i+1 < len(f); i += 2 {
		changes = append(changes, change{f[i], f[i+1]})
	}
	return p.judge(from, to, changes, allow)
}

func (p Paths) judge(from, to string, changes []change, allow Cover) ([]string, bool, error) {
	var paths []string
	for _, c := range changes {
		ok, err := p.allows(from, to, c, allow)
		if err != nil || !ok {
			return nil, false, err
		}
		paths = append(paths, c.path)
	}
	return paths, true, nil
}
