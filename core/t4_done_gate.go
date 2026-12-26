package main

// The pinned verification of `hw done` ends, whole, at its ceiling.
//
// MEASURED 2026-11-06: two `hw done` fast gates ran 70 min under `timeout 900`. `timeout` signals the command and its own
// group; heavy puts its job in a group of its own (`set -m`), so the gate's grandchildren never saw the signal and kept
// running (and holding the output pipe) after `hw done` gave up. The command now leads a group and, at the ceiling, the
// group and every descendant `ps` can name are KILLed; the status is `timeout`'s, 124.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/machine"
	"hwcore/internal/proc"
)

// doneRunGate is `out="$( cd "$dir" && timeout "$secs" bash -c "$cmd" 2>&1 )"`, with a ceiling (secs > 0) that reaches the whole tree.
func doneRunGate(dir string, secs int64, cmd string, env []string) (string, int) {
	// the delay: a survivor holding the output pipe must not hold hw done
	ctx, c, cancel := proc.BoundedCmd(time.Duration(secs)*time.Second, 2*time.Second, "bash", "-c", cmd)
	defer cancel()
	c.Dir, c.Env, c.Stdin = dir, env, os.Stdin
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var buf strings.Builder
	c.Stdout, c.Stderr = &buf, &buf
	c.Cancel = func() error {
		machine.New(os.Getenv).EndTree(c.Process.Pid, 0)
		return nil
	}
	err := c.Start()
	if err == nil {
		release := doneWatch(c.Process.Pid)
		err = c.Wait()
		release()
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return bashSub(buf.String() + "\nhw done: the verification outlived its " + strconv.FormatInt(secs, 10) + " s ceiling (HW_VERIFY_TIMEOUT_SECONDS): its process group and every descendant were killed\n" + doneCeilingWaited(cmd, buf.String())), 124
	}
	rc := proc.DoneExit(err)
	if errors.Is(err, exec.ErrWaitDelay) { // it exited by itself and only a descendant still held the pipe: the command's own status stands
		rc = c.ProcessState.ExitCode()
	}
	return bashSub(buf.String()), rc
}

// watchVerb is the hidden verb that watches a run from a process that outlives `hw done`.
const watchVerb = "__watch-tree"

// init, not a verb of the app: the watcher is this same binary, a test's included.
func init() {
	if len(os.Args) != 3 || os.Args[1] != watchVerb {
		return
	}
	// a word on the pipe: the run ended on its own. End of file: hw done died first (a signal, a SIGKILL, a crash).
	if n, _ := os.Stdin.Read(make([]byte, 1)); n == 0 {
		pid, _ := strconv.Atoi(os.Args[2])
		machine.New(os.Getenv).EndTree(pid, 0)
	}
	os.Exit(0)
}

// doneWatch starts the watcher of the run led by pid, in its own group so that what kills hw done's group spares it. The returned
// func dismisses it. A watcher that cannot start leaves the run as unwatched as before, never unrun.
func doneWatch(pid int) (release func()) {
	self, err := os.Executable()
	if err != nil {
		return func() {}
	}
	r, w, err := os.Pipe()
	if err != nil {
		return func() {}
	}
	defer r.Close()
	wc := exec.Command(self, watchVerb, strconv.Itoa(pid))
	wc.Stdin, wc.SysProcAttr = r, &syscall.SysProcAttr{Setpgid: true}
	if wc.Start() != nil {
		w.Close()
		return func() {}
	}
	return func() {
		w.WriteString("done\n")
		w.Close()
		wc.Wait()
	}
}

// doneCeilingWaited says what the killed command was doing, so a timeout reads as the work it was and not as a hang: the command,
// the last line it printed, and — for the fast gate with nothing to select — why that is the whole gate (MEASURED 2026-11-18: an
// empty `git diff` makes setup/gate-select answer `all`, and the whole fast gate takes 8-12 min, more behind a suite slot).
func doneCeilingWaited(cmd, out string) string {
	last := ""
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			last = strings.TrimSpace(l)
		}
	}
	if len(last) > 200 {
		last = last[:200] + "…"
	}
	w := "hw done: it was still running `" + cmd + "`; its last output line was: " + last + "\n"
	if last == "" {
		w = "hw done: it was still running `" + cmd + "` and had printed nothing (a gate waiting for a suite slot or lock prints nothing)\n"
	}
	if strings.Contains(cmd, "setup/test-hw") {
		w += "hw done: setup/test-hw with no changed paths (an empty `git diff`, a merged branch) runs the WHOLE fast gate, 8-12 minutes uncontended; that is slow work, not a hang\n"
	}
	return w
}

// doneCeiling is HW_VERIFY_TIMEOUT_SECONDS as a number of seconds. Anything that is not a positive integer (`15m`, `abc`, a
// negative) falls back to the 900 s default instead of removing the ceiling; only a literal 0 means none, as it did for `timeout`.
func doneCeiling(s string) int64 {
	if n := doneBashArith(s); n > 0 || strings.TrimSpace(s) == "0" {
		return n
	}
	return 900
}
