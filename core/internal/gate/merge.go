package gate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"hwcore/internal/machine"
	"hwcore/internal/verdict"
)

// inherited is what can point git at another repository, index or object store.
var inherited = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_NAMESPACE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_PREFIX", "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"}

// Scrub makes every later git act on the repository the process stands in.
func Scrub() {
	for _, k := range inherited {
		os.Unsetenv(k)
	}
}

// Merge is one merge of Branch into Base, or with AdvOld the move of the checked-out Base from AdvOld to AdvNew.
type Merge struct {
	Dir            string // inside the checkout that holds Base; "" is the process's directory
	Branch, Msg    string
	Base           string // "" is main
	AdvOld, AdvNew string
	Out, Errs      io.Writer
	Env            []string // for its git calls, beside the process's
	retried        bool     // the one re-run after main moved by lane documentation
}

// inconsistent is the end state that is neither merged nor untouched: exit 3, its text the repair.
type inconsistent string

func (i inconsistent) Error() string { return string(i) }

func refuse(format string, a ...any) error { return refusal("merge", format, a...) }

// attempt is one run's commits, lists and what differed before git was asked to move.
type attempt struct {
	Merge
	repo                 verdict.Repo
	old, tip, tree, new  string
	touched              map[string]bool
	added, removed       []string
	written              []string
	preOld, preUntracked []string
	whatIs, again, done  string
	note                 string // what the gate decided, printed with the final report
}

// Run exits 0 merged, 1 refused with nothing written, 3 not consistent. Exit 3 prints the command that reconciles.
// It never derives the status from the step that failed: after the attempt the end state is measured.
func (m Merge) Run() int {
	Scrub()
	if m.Base == "" {
		m.Base = "main"
	}
	heard := make(chan os.Signal, 8)
	pipe := make(chan os.Signal, 1) // never read: a closed caller must not decide the status
	signal.Notify(pipe, syscall.SIGPIPE)
	defer signal.Stop(pipe)
	defer signal.Stop(heard)
	err := (&attempt{Merge: m}).run(heard)
	var (
		no     *Refusal
		broken inconsistent
	)
	switch {
	case err == nil:
		return 0
	case errors.As(err, &broken):
		fmt.Fprint(m.Errs, broken)
		return 3
	case errors.As(err, &no):
		fmt.Fprintf(m.Errs, "merge-task: refused — %s\n", no.Msg)
	default:
		fmt.Fprintf(m.Errs, "merge-task: refused — %v. Nothing was changed; fix what git names and run it again.\n", err)
	}
	return 1
}

func (a *attempt) git(args ...string) (string, error) { return a.repo.Git(args...) }

func (a *attempt) commitOf(rev string) (string, error) {
	return a.git("rev-parse", "--verify", "-q", rev+"^{commit}")
}

func (a *attempt) ancestor(of, in string) (bool, error) {
	_, err := a.git("merge-base", "--is-ancestor", of, in)
	var x *exec.ExitError
	if errors.As(err, &x) && x.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// zlist are the names of a -z output.
func (a *attempt) zlist(args ...string) ([]string, error) {
	raw, err := a.git(args...)
	return strings.FieldsFunc(raw, func(r rune) bool { return r == 0 }), err
}

func (a *attempt) run(heard chan os.Signal) (err error) {
	a.repo = verdict.Repo{Dir: a.Dir, Env: a.Env}
	root, err := a.git("rev-parse", "--show-toplevel")
	if err != nil {
		return refuse("not in a git checkout: %v", err)
	}
	a.repo.Dir = root
	if head, err := a.git("symbolic-ref", "-q", "HEAD"); err != nil {
		return refuse("HEAD is detached; run this where %s is checked out", a.Base)
	} else if head != "refs/heads/"+a.Base {
		return refuse("this checkout is on %s, not %s: the merge updates the checkout that holds %s, so run it there. Nothing was changed.", head, a.Base, a.Base)
	}
	if err := a.commits(); err != nil {
		return err
	}
	if err := a.attribution(); err != nil {
		return err
	}
	if err := a.compute(); err != nil {
		return err
	}
	if a.AdvOld == "" {
		msg := a.Msg
		if msg == "" {
			msg = "merge: " + a.Branch
		}
		if a.new, err = a.git("commit-tree", a.tree, "-p", a.old, "-p", a.tip, "-m", msg); err != nil {
			return refuse("git commit-tree failed: %v. Nothing was changed.", err)
		}
		a.done = fmt.Sprintf("merged %s into %s as %s", a.Branch, a.Base, a.new)
		if err := a.green(); err != nil {
			return err
		}
	}
	if a.preOld, err = a.differ(a.old); err != nil {
		return err
	}
	if a.preUntracked, err = a.untracked(); err != nil {
		return err
	}
	machine.NotifyStops(heard)
	// The behaviour of the move is pinned, not inherited: no autostash, no hooks, no maintenance, no --squash from the config.
	_, moveErr := a.git("-c", "advice.diverging=false", "-c", "branch."+a.Base+".mergeOptions=", "-c", "core.hooksPath=/dev/null",
		"-c", "maintenance.auto=false", "-c", "gc.auto=0", "merge", "-q", "--ff-only", "--no-overwrite-ignore", "--no-autostash", "--no-verify-signatures", a.new)
	why := ""
	if moveErr != nil {
		why = strings.ReplaceAll(moveErr.Error(), "\n", " ")
	}
	select {
	case <-heard:
		why = "interrupted by a signal " + why
	default:
	}
	return a.settle(why, heard)
}

func (a *attempt) commits() (err error) {
	if a.old, err = a.commitOf("refs/heads/" + a.Base); err != nil {
		return refuse("%s does not resolve to a commit", a.Base)
	}
	rev := a.Branch
	if a.AdvOld != "" {
		expect, err := a.commitOf(a.AdvOld)
		if err != nil {
			return refuse("no such commit: %s", a.AdvOld)
		}
		if a.old != expect {
			return refuse("%s moved (it was %s, it is at %s). Nothing was changed; run it again.", a.Base, expect, a.old)
		}
		rev, a.whatIs, a.again = a.AdvNew, "the advance", "run the advance again"
	}
	if a.tip, err = a.commitOf(rev); err != nil {
		return refuse("no such branch or commit: %s", rev)
	}
	if a.AdvOld != "" {
		if ok, err := a.ancestor(a.old, a.tip); err != nil {
			return err
		} else if !ok {
			return refuse("%s does not descend from %s: it is no fast-forward of %s. Nothing was changed.", a.tip, a.old, a.Base)
		}
		a.Branch, a.new, a.done = a.tip, a.tip, fmt.Sprintf("advanced %s from %s to %s", a.Base, a.old, a.tip)
	} else {
		a.whatIs, a.again = "the branch", "run setup/merge-task "+a.Branch+" again"
	}
	if ok, err := a.ancestor(a.tip, a.old); err != nil {
		return err
	} else if ok {
		return refuse("%s (%s) is already contained in %s: nothing to merge", a.Branch, a.tip, a.Base)
	}
	return nil
}

// attribution holds what the merge brings in to the rule a push is held to.
func (a *attempt) attribution() error {
	raw, err := a.git("log", "--format=%x00%H%x00%s%x00%B", a.tip, "--not", a.old)
	if err != nil {
		return refuse("cannot list the commits %s would bring into %s, so their messages were not checked for AI attribution: %v. Nothing was changed.", a.Branch, a.Base, err)
	}
	var bad strings.Builder
	f := strings.Split(raw, "\x00")
	for i := 1; i+2 < len(f); i += 3 {
		if lines := verdict.Offending(f[i+2]); len(lines) > 0 {
			fmt.Fprintf(&bad, "    %s  %s\n        %s\n", f[i], f[i+1], strings.Join(lines, "\n        "))
		}
	}
	if bad.Len() > 0 {
		return refuse("these commits of %s carry AI attribution as a TRAILER (column 1), and pre-push would refuse them. Nothing was changed.\n%sRebuild them on the branch without the trailer, keeping the trees:\n%sThen merge again (an indented quotation is not refused: only column 1).", a.Branch, bad.String(), verdict.Recipe)
	}
	return nil
}

// mergeTree is the tree of old and tip merged, computed without touching the checkout.
func mergeTree(repo verdict.Repo, old, tip string) (tree string, conflicts []string, err error) {
	c := exec.Command("git", "-c", "core.quotePath=false", "merge-tree", "--write-tree", "--name-only", old, tip)
	c.Dir = repo.Dir
	out, err := c.Output()
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	var x *exec.ExitError
	if errors.As(err, &x) && x.ExitCode() == 1 {
		return "", slices.DeleteFunc(lines[1:], func(l string) bool { return l == "" }), nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("git merge-tree failed: %w", err)
	}
	return lines[0], nil, nil
}

// compute finds the tree and the one list of what changes: plumbing with renames off, so a renamed-away path is named.
func (a *attempt) compute() (err error) {
	if a.AdvOld != "" {
		a.tree, err = a.git("rev-parse", "--verify", "-q", a.tip+"^{tree}")
	} else {
		var conflicts []string
		if a.tree, conflicts, err = mergeTree(a.repo, a.old, a.tip); conflicts != nil {
			return refuse("merging %s into %s conflicts (%s). Nothing was changed.", a.Branch, a.Base, strings.Join(conflicts[:min(20, len(conflicts))], " "))
		}
	}
	if err != nil {
		return refuse("%v. Nothing was changed.", err)
	}
	f, err := a.zlist("diff-tree", "-z", "-r", "--no-renames", "--name-status", a.old, a.tree)
	if err != nil {
		return refuse("cannot diff %s against the merge: %v", a.Base, err)
	}
	a.touched = map[string]bool{}
	for i := 0; i+1 < len(f); i += 2 {
		path := f[i+1]
		a.touched[path] = true
		switch f[i] {
		case "A":
			a.added, a.written = append(a.added, path), append(a.written, path)
		case "D":
			a.removed = append(a.removed, path)
		default:
			a.written = append(a.written, path)
		}
	}
	// a file deleted and not staged is not dirty for git, which would put it back
	gone, err := a.zlist("ls-files", "-d", "-z")
	if err != nil {
		return err
	}
	for _, p := range gone {
		if slices.Contains(a.written, p) {
			return refuse("%s is deleted in this checkout (unstaged) and the merge modifies it: git would put it back. Restore it, or stage the deletion, first. Nothing was changed.", p)
		}
	}
	return nil
}

// green asks for the verdict of the merge tree: this runs no suite of its own.
func (a *attempt) green() error {
	// only a clean "not in that tree" skips the gate: a git that fails refuses
	if name, err := a.git("ls-tree", "--name-only", a.old, "setup/verify-for-push"); err != nil {
		return err
	} else if name == "" {
		a.note = "merge-task: no setup/verify-for-push in " + a.Base + ": nothing to verify"
		return nil
	}
	if len(a.touched) == 0 {
		a.note = "merge-task: the merge changes no path: nothing to verify"
		return nil
	}
	store, _, err := Verify{Root: a.repo.Dir}.store()
	if err != nil {
		return err
	}
	docs, ok, err := store.Paths.OnlyDocs(a.old, a.tree, verdict.Docs)
	if err != nil {
		return err
	}
	if ok {
		a.note = "merge-task: only lane documentation the suite does not read changes (" + strings.Join(docs, " ") + "): not verified"
		return nil
	}
	v, err := store.Covers(a.tree, verdict.Full, verdict.Docs)
	switch {
	case err != nil:
		return err
	case v.How == "exact":
		a.note = fmt.Sprintf("merge-task: tree %s already has a green full verdict (%ss when measured): nothing to run", a.tree, v.By.Get("elapsed_seconds"))
	case v.OK():
		a.note = fmt.Sprintf("merge-task: tree %s differs from tree %s, which has a green full verdict, only in lane documentation the suite does not read: nothing to run", a.tree, v.Tree)
	default:
		return refuse("the merge tree %s has no green full verdict (%s), and merge-task runs no suite of its own: the train push is the one verification of a change on its way to %s (hw train add <lane> <task>, then hw train push <lane>). A green setup/verify-for-push of exactly this tree is reused. Nothing was changed.", a.tree, v.Why, a.Base)
	}
	return nil
}

// differ is the touched paths that differ from tree in the index and the worktree.
func (a *attempt) differ(tree string) ([]string, error) {
	a.git("update-index", "-q", "--refresh") // exits 1 on a dirty file, which diff-index then names
	names, err := a.zlist("diff-index", "--name-only", "-z", tree)
	return slices.DeleteFunc(names, func(p string) bool { return !a.touched[p] }), err
}

// same says two names are one file, a symlink not followed: a case-only rename on a case-insensitive volume.
func same(a, b string) bool {
	x, errX := os.Lstat(a)
	y, errY := os.Lstat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

func (a *attempt) sameAs(path string, among []string) bool {
	return slices.ContainsFunc(among, func(o string) bool { return same(a.repo.Dir+"/"+path, a.repo.Dir+"/"+o) })
}

// untracked is the added paths on disk and not in the index, ignored ones included: git may write and roll its index back.
func (a *attempt) untracked() ([]string, error) {
	var found []string
	for i := 0; i < len(a.added); i += 500 {
		chunk := a.added[i:min(i+500, len(a.added))]
		names, err := a.zlist(append([]string{"--literal-pathspecs", "ls-files", "-z", "--others", "--"}, chunk...)...)
		if err != nil {
			return nil, err
		}
		found = append(found, names...)
	}
	return slices.DeleteFunc(found, func(p string) bool { return a.sameAs(p, a.removed) }), nil
}

// settle decides from the measured state and nothing else.
func (a *attempt) settle(why string, heard chan os.Signal) error {
	cur, err := a.git("rev-parse", "--verify", "-q", "refs/heads/"+a.Base)
	if err != nil {
		cur = "<unresolved>"
	}
	head, err := a.git("symbolic-ref", "-q", "HEAD")
	if err != nil {
		head = "detached"
	}
	differOld, errOld := a.differ(a.old)
	differNew, errNew := a.differ(a.new)
	untracked, errUn := a.untracked()
	if err := errors.Join(errOld, errNew, errUn); err != nil {
		return a.inconsistent(fmt.Sprintf("the end state cannot be measured (%v). %s is at %s (it was %s, the merge is %s).", err, a.Base, cur, a.old, a.new), "")
	}
	at := map[string]string{a.old: "old", a.new: "new"}[cur]
	if at == "" {
		at = "other"
	}
	ck := "mixed"
	switch {
	case !slices.Equal(untracked, a.preUntracked):
	case len(a.touched) == 0:
		ck = "old"
		if at == "new" {
			ck = "new"
		}
	case len(differNew) == 0:
		ck = "new"
	case slices.Equal(differOld, a.preOld):
		ck = "old"
	}
	here := head == "refs/heads/"+a.Base
	if at == "new" && here && ck == "new" {
		a.report()
		return nil
	}
	if ck == "old" && at != "new" && here {
		if at == "other" {
			// main moved by lane documentation alone: the verified tree still covers the new merge, so it runs once more
			if !a.retried && a.AdvOld == "" {
				if _, ok, err := verdict.LoadPaths(a.repo, "main").OnlyDocs(a.old, cur, verdict.Docs); err == nil && ok {
					next := attempt{Merge: a.Merge}
					next.retried = true
					signal.Stop(heard)
					return next.run(heard)
				}
			}
			return refuse("%s moved while the merge was computed (it was %s, it is at %s), so the merge is no fast-forward. Nothing was written; run it again.", a.Base, a.old, cur)
		}
		return refuse("git cannot move this checkout to the merge (%s). Nothing was written and %s did not move: move or commit what it names.", why, a.Base)
	}
	desc := map[string]string{"old": "still at " + a.Base + "'s old tree", "new": "at the merge's tree", "mixed": "partly written (mixed)"}[ck]
	measured := fmt.Sprintf("measured now: %s is at %s (%s; it was %s, the merge is %s); HEAD is %s; the checkout, for the paths the merge changes, is %s.", a.Base, cur, at, a.old, a.new, head, desc)
	if why != "" {
		measured += "\n  git said: " + why
	}
	realign := ""
	if ck != "mixed" && here && cur != "<unresolved>" {
		first := a.old
		if ck == "new" {
			first = a.new
		}
		realign = first + " " + cur
	}
	return a.inconsistent(measured, realign)
}

// inconsistent is the one text of exit 3: what was measured, and the repair. realign is the two trees of the read-tree that
// reconciles, "" when the checkout has to be read first.
func (a *attempt) inconsistent(measured, realign string) error {
	repair := fmt.Sprintf("  Read `git status` first, and do not commit in this checkout until the index and %s agree; %s is in %s only if %s is at %s.\n", a.Base, a.whatIs, a.Base, a.Base, a.new)
	if realign != "" {
		repair = fmt.Sprintf("  Realign the checkout with %s (one read-tree, nothing else is attempted): git read-tree -m -u %s\n  Only if %s is at %s is %s in %s; otherwise %s after that.\n", a.Base, realign, a.Base, a.new, a.whatIs, a.Base, a.again)
	}
	return inconsistent("merge-task: NOT CONSISTENT — " + measured + "\n" + repair)
}

// leftOnDisk says git could not remove p: it is there, untracked, and no written file under another spelling.
func (a *attempt) leftOnDisk(p string) bool {
	if _, err := os.Lstat(a.repo.Dir + "/" + p); err != nil {
		return false
	}
	_, err := a.git("--literal-pathspecs", "ls-files", "--error-unmatch", "--", p)
	return err != nil && !a.sameAs(p, a.written)
}

// report is the success output: the new commit on stdout first, then what happened.
func (a *attempt) report() {
	var gone, left []string
	for _, p := range a.removed {
		if a.leftOnDisk(p) {
			left = append(left, p)
		} else {
			gone = append(gone, p)
		}
	}
	fmt.Fprintln(a.Out, a.new)
	var out strings.Builder
	if a.note != "" {
		out.WriteString(a.note + "\n")
	}
	fmt.Fprintf(&out, "merge-task: %s: %d written, %d removed\n", a.done, len(a.written), len(gone))
	if a.AdvOld == "" {
		fmt.Fprintf(&out, "merge-task: %s is merged, not closed: this tool knows no lane, so its panes stay until `hw done <lane> <task>` (hw train push closes them itself)\n", a.Branch)
	}
	for _, p := range a.written {
		out.WriteString("  wrote   " + p + "\n")
	}
	for _, p := range gone {
		out.WriteString("  removed " + p + "\n")
	}
	for _, p := range left {
		out.WriteString("  STILL ON DISK (git could not remove it): " + p + "\n")
	}
	io.WriteString(a.Errs, out.String())
}
