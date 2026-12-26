// Package devtools holds the developer's small tools that foreman-dev runs.
package devtools

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"syscall"

	"hwcore/internal/proc"
)

// SafeMutate is a mutation run that cannot lose uncommitted work: `safe-mutate <file>... -- <command> [args...]`. Each
// file's bytes and mode are copied aside, the command runs, and however it ends (success, failure, INT, TERM, HUP) the
// files are put back. The status is the command's, or 128+n of a signal this process got.
func SafeMutate(args []string, in io.Reader, out, errw io.Writer) int {
	i := slices.Index(args, "--")
	if i < 1 || len(args)-i < 2 {
		fmt.Fprintln(errw, "usage: safe-mutate <file>... -- <command> [args...]")
		return 2
	}
	files := args[:i]
	bak, err := os.MkdirTemp("", "safe-mutate.")
	if err != nil {
		fmt.Fprintln(errw, "safe-mutate:", err)
		return 1
	}
	data, mode := make([][]byte, len(files)), make([]fs.FileMode, len(files))
	for n, f := range files {
		st, err := os.Stat(f)
		if err != nil || !st.Mode().IsRegular() {
			fmt.Fprintf(errw, "safe-mutate: %s is not a file\n", f)
			os.RemoveAll(bak)
			return 2
		}
		mode[n] = st.Mode()
		if data[n], err = os.ReadFile(f); err == nil {
			err = os.WriteFile(fmt.Sprintf("%s/%d", bak, n+1), data[n], 0o600)
		}
		if err != nil { // nothing is mutated yet: never run without the copy
			fmt.Fprintln(errw, "safe-mutate:", err)
			return 1
		}
	}
	signals := make(chan os.Signal, 3)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	c := exec.Command(args[i+1], args[i+2:]...)
	c.Stdin, c.Stdout, c.Stderr = in, out, errw
	err = c.Run()
	if c.ProcessState == nil {
		fmt.Fprintln(errw, "safe-mutate:", err)
	}
	rc := proc.DoneExit(err)
	lost := false
	for n, f := range files {
		if err := errors.Join(os.WriteFile(f, data[n], mode[n]), os.Chmod(f, mode[n])); err != nil {
			fmt.Fprintf(errw, "safe-mutate: could NOT restore %s; the original is %s/%d\n", f, bak, n+1)
			lost = true
		}
	}
	if lost {
		return 1
	}
	os.RemoveAll(bak)
	signal.Stop(signals)  // waits for a signal in flight: the command can end before the runtime has delivered it
	if len(signals) > 0 { // a killed run must not read as a green one
		rc = 128 + int((<-signals).(syscall.Signal))
	}
	return rc
}
