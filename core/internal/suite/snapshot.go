package suite

import (
	"cmp"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
)

// Snapshot makes a run judge a private copy of the tree at root, so that an edit made meanwhile does not change it:
// this process becomes setup/test-hw-snapshot.py, which copies the tree and runs cmd inside the copy. It returns nil
// inside that copy (cmd itself) and in a tree with no wrapper; any other return is a failure to start it.
func Snapshot(root string, cmd []string) error {
	root = physical(root)
	wrapper := filepath.Join(root, "setup/test-hw-snapshot.py")
	if _, err := os.Stat(wrapper); err != nil || physical(os.Getenv("TEST_HW_SNAPSHOT_ROOT")) == root { // compared physically: python spells a directory its own way
		return nil
	}
	// a sparse review worktree is made whole before the copy: inside it there is no .git to widen from
	if widen := filepath.Join(root, "setup/sparse-widen"); executable(widen) {
		c := exec.Command("bash", widen, root)
		c.Stderr = os.Stderr
		c.Run() // it never fails
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		return err
	}
	return syscall.Exec(python, append([]string{python, wrapper, root}, cmd...), os.Environ())
}

// Start is a gate from its command line: under setup/heavy, else in a copy of the tree at o.Root, then Run. self is the
// command that runs this again, without o.Root.
func Start(o Options, self []string) (int, error) {
	root := cmp.Or(o.Root, ".")
	var err error
	if under := UnderHeavy(os.Getenv, root, self); under != nil { // heavy runs it from here, so it keeps its root
		if o.Root != "" {
			under = append(under, o.Root)
		}
		bash, lookupErr := exec.LookPath(under[0])
		if lookupErr != nil {
			return 1, lookupErr
		}
		err = syscall.Exec(bash, under, os.Environ())
	} else if !wholeFastInTask(os.Getenv) { // a refused run is answered before the copy, which takes a minute
		err = Snapshot(root, self)
	}
	if err != nil {
		return 1, err
	}
	signal.Notify(o.Stop, syscall.SIGINT, syscall.SIGTERM)
	return Run(o), nil
}

// physical is path with its links resolved, "" for none.
func physical(path string) string {
	if path == "" {
		return ""
	}
	p, err := filepath.Abs(path)
	if err == nil {
		p, err = filepath.EvalSymlinks(p)
	}
	if err != nil {
		return path
	}
	return p
}
