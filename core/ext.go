package main

// The one place core's helpers hand a run of an outside program to a seam.
//
// In the binary extHook is nil and extRun is exec: nothing here changes what hw-core does. The in-process
// contract tests (inproc_*_test.go) set extHook to answer a READ of a program (git rev-parse, merge-base…) from a
// memo of an identical state, without a process, and to run everything else for real. A helper that routes
// through extRun states what it keeps of the run (stdout, stderr, both merged), so what a memo stores is exactly
// what the call site could have seen.

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strings"
	"time"
)

// extCall is one run of an outside program as a helper asks for it.
type extCall struct {
	Dir     string   // the working directory ("" is the process's)
	Env     []string // the child's environment (nil is the process's)
	Stdin   string
	Name    string
	Args    []string
	Merge   bool          // stderr goes into stdout (`2>&1`)
	KeepErr bool          // stderr is kept apart (otherwise it is dropped, `2>/dev/null`)
	Signal  bool          // a killed child's status is 128+signal (bash's) rather than 128+9
	Timeout time.Duration // killed after this long (0: never)
}

// extResult is what the call site sees of it. RC is already the helper's status (127: it could not be run).
type extResult struct {
	Out, Err string
	RC       int
}

// extHook, when not nil, answers a call (live runs the real thing). Set only by tests.
var extHook func(c extCall, live func(extCall) extResult) extResult

func extRun(c extCall) extResult {
	live := func(c extCall) extResult {
		if h := extHook; h != nil {
			return h(c, extExec)
		}
		return extExec(c)
	}
	r, shared := memoRun(c.Name, c.Args, func() string { return callKey(c) }, func() extResult {
		kept := c
		kept.Merge, kept.KeepErr = false, true // stdout and stderr apart: each asker's view is made from the one run
		return live(kept)
	})
	switch {
	case !shared:
		return live(c)
	case c.Merge:
		if r.Err != "" { // two streams in the order they were written cannot be rebuilt from two buffers: run it as asked
			return live(c)
		}
	case !c.KeepErr:
		r.Err = ""
	}
	return r
}

// toolChangeLimit bounds a run that changes something (a close, a create, a worktree removal, DROP DATABASE): one killed half way
// costs more than the wait. A read has hcReadTimeout. Both are vars so a test can move them.
var toolChangeLimit = 2 * time.Minute

// toolTimedOut is the status of a run that its limit ended (timeout(1)'s).
const toolTimedOut = 124

// boundedRC is rc, or toolTimedOut when the run failed because ctx's limit passed.
func boundedRC(ctx context.Context, err error, rc int) int {
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return toolTimedOut
	}
	return rc
}

// whyUnread is why a run is no answer: it passed its limit, it failed, or it answered something that is no list.
func whyUnread(rc int) string {
	switch rc {
	case 0:
		return "unreadable reply"
	case toolTimedOut:
		return "timed out"
	}
	return "exited " + itoa(rc)
}

// herdrRows is the rows of a `herdr <kind> list` reply, and why it could not be read ("" when it answered). No server running is
// an answer: nothing is there.
func herdrRows(r extResult, key string) (rows []any, why string) {
	if r.RC != 0 && r.RC != toolTimedOut && herdrNoServer(r.Out+r.Err) {
		return nil, ""
	}
	v, parsed := bjParse(brTrimNL(r.Out))
	rows, listed := bjGet(v, "result", key).([]any)
	if r.RC != 0 || !parsed || !listed {
		return nil, whyUnread(r.RC)
	}
	return rows, ""
}

// limitHook, when not nil, is the limit of one bounded run. Set only by tests, as extHook.
var limitHook func(name string, args []string, limit time.Duration) time.Duration

// boundedCmd is a run of name that limit ends (0: never). delay is how long after that (or after its exit) a descendant that still
// holds a pipe is waited for (0: as long as it holds it). The caller cancels.
func boundedCmd(limit, delay time.Duration, name string, args ...string) (context.Context, *exec.Cmd, context.CancelFunc) {
	if h := limitHook; h != nil {
		limit = h(name, args, limit)
	}
	ctx, cancel := context.Background(), context.CancelFunc(func() {})
	if limit > 0 {
		ctx, cancel = context.WithTimeout(ctx, limit)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = delay
	return ctx, cmd, cancel
}

// pipeWait is the delay of a run whose limit is d: none without a limit.
func pipeWait(d time.Duration) time.Duration {
	if d > 0 {
		return 2 * time.Second // a grandchild that holds the pipe does not outlive the bound
	}
	return 0
}

// extExec runs the program.
func extExec(c extCall) extResult {
	ctx, cmd, cancel := boundedCmd(c.Timeout, pipeWait(c.Timeout), c.Name, c.Args...)
	defer cancel()
	if c.Dir != "" {
		cmd.Dir = c.Dir
	}
	if c.Env != nil {
		cmd.Env = c.Env
	}
	if c.Stdin != "" {
		cmd.Stdin = strings.NewReader(c.Stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	switch {
	case c.Merge:
		cmd.Stderr = &out
	case c.KeepErr:
		cmd.Stderr = &errb
	}
	err := cmd.Run()
	rc := exitStatus(err)
	if c.Signal {
		rc = doneExit(err)
	}
	return extResult{Out: out.String(), Err: errb.String(), RC: boundedRC(ctx, err, rc)}
}

// errOf is the error a helper that returns `error` hands back for a status.
func (r extResult) errOf() error {
	if r.RC == 0 {
		return nil
	}
	return extStatusError(r.RC)
}

type extStatusError int

func (e extStatusError) Error() string { return "exit status " + itoa(int(e)) }

// writeErr gives a helper that was handed an stderr writer the stderr of the run.
func (r extResult) writeErr(w io.Writer) {
	if w != nil && r.Err != "" {
		io.WriteString(w, r.Err)
	}
}
