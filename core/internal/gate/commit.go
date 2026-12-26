package gate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"hwcore/internal/verdict"
)

// CommitTree is one `commit-tree` call: exactly the named paths, over a tree read from the ref that becomes the parent.
type CommitTree struct {
	Dir     string // where the caller stands: the paths are relative to it
	Onto    string // the branch to move; "" is HEAD's
	Message string
	File    string // the message is this file instead
	Paths   []string
	Getenv  func(string) string
	Out     io.Writer
}

// named are the arguments as paths of the repository, each once.
func named(prefix string, args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		if strings.Contains(a, "\n") { // an unquoted $VAR in zsh is one argument
			head, _, _ := strings.Cut(a, "\n")
			return nil, refusal("path", "a path argument holds a newline (%.60s…): several paths in ONE argument are not split here. Name each as its own argument", head)
		}
		if strings.HasPrefix(a, "/") {
			return nil, refusal("path", "absolute path not accepted: %s (give a repo-relative path)", a)
		}
		if slices.Contains(strings.Split(a, "/"), "..") {
			return nil, refusal("path", "path with a '..' component not accepted: %s (name the file from the repository root)", a)
		}
		for strings.HasPrefix(a, "./") {
			a = a[2:]
		}
		for strings.Contains(a, "/./") {
			a = strings.ReplaceAll(a, "/./", "/")
		}
		p := strings.TrimSuffix(strings.TrimPrefix(prefix+a, "./"), "/")
		if p == "" {
			return nil, refusal("path", "empty path")
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// collision is a name that differs only in case from another, which one case-insensitive filesystem cannot hold.
func collision(paths, tree []string) error {
	spelt := map[string]string{} // a file or folder, lower-cased, as it is spelt
	take := func(path string) (name, other string) {
		for i, r := range path + "/" {
			if r != '/' {
				continue
			}
			name = path[:i]
			key := strings.ToLower(name)
			if other = spelt[key]; other != "" && other != name {
				return name, other
			}
			spelt[key] = name
		}
		return "", ""
	}
	for _, p := range tree {
		take(p)
	}
	for _, p := range paths {
		if name, other := take(p); name != "" {
			return refusal("case", "%s differs only in case from '%s', which the tree or another named path holds; on this case-insensitive filesystem they are one. The ref was not moved", name, other)
		}
	}
	return nil
}

// foreign are the paths the two trees differ in that were not named. A correct run has none: it is what keeps a tree read
// from one ref and parented on another from deleting what landed in between.
func foreign(c Change, paths []string) ([]string, error) {
	es, err := c.entries()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range es {
		if !slices.Contains(paths, e.path) {
			out = append(out, e.path)
		}
	}
	return out, nil
}

// inOwnWorktree holds an executor to the worktree hw built for it.
func inOwnWorktree(root string, getenv func(string) string) error {
	if getenv("HW_TASK") == "" {
		return nil
	}
	want := getenv("HW_WORKDIR")
	if want == "" {
		return refusal("worktree", "HW_TASK is set and HW_WORKDIR is not, so nothing proves %s is the executor's worktree. An executor commits only in the worktree hw built for its task", root)
	}
	a, errA := os.Stat(want)
	b, errB := os.Stat(root)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		return refusal("worktree", "this repository is %s, and this executor's worktree is %s. An executor commits only in its own worktree: cd there, or name the paths from there", root, want)
	}
	return nil
}

// branch is the ref that moves and the commit it holds, refused when another worktree has it checked out.
func branch(repo verdict.Repo, onto string) (full, old string, err error) {
	ref := onto
	if ref == "" {
		if ref, err = repo.Git("symbolic-ref", "-q", "HEAD"); err != nil {
			return "", "", refusal("ref", "HEAD is detached; say which branch to move with --onto <ref>")
		}
	}
	if full, err = repo.Git("rev-parse", "--symbolic-full-name", "--verify", ref); err != nil {
		return "", "", refusal("ref", "no such ref: %s", ref)
	}
	if !strings.HasPrefix(full, "refs/heads/") {
		return "", "", refusal("ref", "%s is not a branch (%s); commit-tree only moves a branch", ref, full)
	}
	if old, err = repo.Git("rev-parse", "--verify", full+"^{commit}"); err != nil {
		return "", "", err
	}
	list, err := repo.Git("worktree", "list", "--porcelain")
	if err != nil {
		return "", "", err
	}
	here, err := os.Stat(repo.Dir)
	if err != nil {
		return "", "", err
	}
	wt := ""
	for _, l := range strings.Split(list, "\n") {
		if p, ok := strings.CutPrefix(l, "worktree "); ok {
			wt = p
		}
		if l != "branch "+full {
			continue
		}
		if there, err := os.Stat(wt); err != nil || !os.SameFile(there, here) {
			return "", "", refusal("ref", "%s is checked out in another worktree (%s): moving it here would strand that worktree's index and HEAD. Commit there, or name a branch this worktree holds", full, wt)
		}
	}
	return full, old, nil
}

// stage writes the disk's version of each path into the index, its mode computed; one gone from disk leaves it.
func stage(root string, env []string, paths []string) error {
	for _, p := range paths {
		if st, err := os.Lstat(filepath.Join(root, p)); err == nil && st.IsDir() {
			return refusal("path", "%s is a directory; name its files", p)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) { // ENOTDIR: its folder is a file now
			return fmt.Errorf("cannot read %s: %w", p, err)
		}
	}
	// one git for every path: a commit of 635 paths spent 30 s spawning one each
	_, err := (verdict.Repo{Dir: root, Env: env}).Pipe(strings.Join(paths, "\x00")+"\x00", "update-index", "--add", "--remove", "--replace", "-z", "--stdin")
	return err
}

// Run commits and returns the new commit. A refusal leaves the ref where it was.
func (o CommitTree) Run() (string, error) {
	// the message is read here, once: the bytes checked are the bytes committed
	message := strings.TrimSuffix(o.Message, "\n") + "\n" // as git's -m
	if o.File != "" {                                     // read from where the caller stands
		file := o.File
		if !filepath.IsAbs(file) {
			file = filepath.Join(o.Dir, file)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", refusal("message", "no message file at %s: %v", file, err)
		}
		message = string(raw)
	}
	if strings.TrimSpace(message) == "" {
		return "", refusal("message", "the commit message is empty")
	}
	at := verdict.Repo{Dir: o.Dir}
	root, err := at.Git("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	prefix, err := at.Git("rev-parse", "--show-prefix")
	if err != nil {
		return "", err
	}
	repo := verdict.Repo{Dir: root}
	if bad := verdict.Offending(message); len(bad) > 0 {
		return "", refusal("attribution", "the message carries AI attribution as a TRAILER (column 1). Drop the line(s); an indented quotation is not refused:\n%s", indent(strings.Join(bad, "\n")))
	}
	if err := inOwnWorktree(root, o.Getenv); err != nil {
		return "", err
	}
	full, old, err := branch(repo, o.Onto)
	if err != nil {
		return "", err
	}
	paths, err := named(prefix, o.Paths)
	if err != nil {
		return "", err
	}
	c := Change{Repo: repo, Parent: old, Ref: full, Out: o.Out}
	if runtime.GOOS == "darwin" {
		tree, err := c.tracked(old)
		if err != nil {
			return "", err
		}
		if err := collision(paths, tree); err != nil {
			return "", err
		}
	}
	// the disk is HEAD plus uncommitted hunks: a path HEAD holds differently than the ref would revert what landed there
	head, err := repo.Git("rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return "", refusal("rest", "HEAD does not resolve, so nothing proves the working tree rests on %s", full)
	}
	if head != old {
		moved, err := verdict.Repo{Dir: root, Env: []string{"GIT_LITERAL_PATHSPECS=1"}}.Pipe("", append([]string{"diff-tree", "-r", "-z", "--name-only", "--no-renames", old, head, "--"}, paths...)...)
		if err != nil {
			return "", err
		}
		if p, _, _ := strings.Cut(moved, "\x00"); p != "" {
			return "", refusal("rest", "the working tree's copy of %s does not rest on %s: %s and HEAD hold different versions of it, so committing it would revert what landed there. Check %s out in this worktree, or commit onto the branch you are on", p, full, full, full)
		}
	}

	dir, err := os.MkdirTemp("", "commit-tree.")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	c.Index = filepath.Join(dir, "index")
	env := []string{"GIT_INDEX_FILE=" + c.Index}
	scratch := verdict.Repo{Dir: root, Env: env}
	if _, err := scratch.Pipe("", "read-tree", old); err != nil {
		return "", err
	}
	if err := stage(root, env, paths); err != nil {
		return "", err
	}
	if c.Tree, err = scratch.Pipe("", "write-tree"); err != nil {
		return "", err
	}
	was, err := repo.Git("rev-parse", "--verify", old+"^{tree}")
	if err != nil {
		return "", err
	}
	if c.Tree == was {
		return "", refusal("nothing", "nothing to commit for the named paths: the tree %s already holds is unchanged (an unchanged path, a typo, or a deletion already gone)", full)
	}
	others, err := foreign(c, paths)
	if err != nil {
		return "", err
	}
	if others != nil {
		return "", refusal("foreign", "the commit would touch paths you did not name:\n%s\nName each of them, or commit from a tree where they are unchanged", indent(strings.Join(others, "\n")))
	}
	if err := CheckCommit(c); err != nil {
		return "", err
	}
	if err := Touched(c, o.Getenv); err != nil {
		return "", err
	}

	commit, err := repo.Pipe(message, "commit-tree", c.Tree, "-p", old, "-F", "-")
	if err != nil {
		return "", err
	}
	// the old value is the guard: a ref that moved since the tree was read is refused
	if _, err := repo.Git("update-ref", "-m", "commit-tree", full, commit, old); err != nil {
		return "", refusal("moved", "%s moved while the commit was being made (%s); the commit %s was NOT written to it. Ask again (%v)", full, old, commit, err)
	}
	if now, err := repo.Git("symbolic-ref", "-q", "HEAD"); err == nil && now == full {
		// the named paths stop showing as staged; nobody else's entries are touched
		if _, err := (verdict.Repo{Dir: root, Env: []string{"GIT_LITERAL_PATHSPECS=1"}}).Pipe("", append([]string{"reset", "-q", "--"}, paths...)...); err != nil {
			fmt.Fprintf(o.Out, "gate: committed, but the index of the named paths was not reset: %v\n", err)
		}
	}
	return commit, nil
}
