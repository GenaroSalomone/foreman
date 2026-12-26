package proc

// The one place core's helpers hand a run of an outside program to a seam.
//
// In the binary ExtHook is nil and ExtRun is exec: nothing here changes what hw-core does. The in-process
// contract tests (inproc_*_test.go) set ExtHook to answer a READ of a program (git rev-parse, merge-base…) from a
// memo of an identical state, without a process, and to run everything else for real. A helper that routes
// through ExtRun states what it keeps of the run (stdout, stderr, both merged), so what a memo stores is exactly
// what the call site could have seen.

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/jsonval"
)

// ExtCall is one run of an outside program as a helper asks for it.
type ExtCall struct {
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

// ExtResult is what the call site sees of it. RC is already the helper's status (127: it could not be run).
type ExtResult struct {
	Out, Err string
	RC       int
}

// ExtHook, when not nil, answers a call (live runs the real thing). Set only by tests.
var ExtHook func(c ExtCall, live func(ExtCall) ExtResult) ExtResult

func ExtRun(c ExtCall) ExtResult {
	live := func(c ExtCall) ExtResult {
		if h := ExtHook; h != nil {
			return h(c, ExtExec)
		}
		return ExtExec(c)
	}
	r, shared := MemoRun(c.Name, c.Args, func() string { return CallKey(c) }, func() ExtResult {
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

// ToolChangeLimit bounds a run that changes something (a close, a create, a worktree removal, DROP DATABASE): one killed half way
// costs more than the wait. A read has hcReadTimeout. Both are vars so a test can move them.
var ToolChangeLimit = 2 * time.Minute

// ToolTimedOut is the status of a run that its limit ended (timeout(1)'s).
const ToolTimedOut = 124

// BoundedRC is rc, or ToolTimedOut when the run failed because ctx's limit passed.
func BoundedRC(ctx context.Context, err error, rc int) int {
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return ToolTimedOut
	}
	return rc
}

// WhyUnread is why a run is no answer: it passed its limit, it failed, or it answered something that is no list.
func WhyUnread(rc int) string {
	switch rc {
	case 0:
		return "unreadable reply"
	case ToolTimedOut:
		return "timed out"
	}
	return "exited " + Itoa(rc)
}

// HerdrRows is the rows of a `herdr <kind> list` reply, and why it could not be read ("" when it answered). No server running is
// an answer: nothing is there.
func HerdrRows(r ExtResult, key string) (rows []any, why string) {
	if r.RC != 0 && r.RC != ToolTimedOut && HerdrNoServer(r.Out+r.Err) {
		return nil, ""
	}
	v, parsed := BjParse(BrTrimNL(r.Out))
	rows, listed := BjGet(v, "result", key).([]any)
	if r.RC != 0 || !parsed || !listed {
		return nil, WhyUnread(r.RC)
	}
	return rows, ""
}

// LimitHook, when not nil, is the limit of one bounded run. Set only by tests, as ExtHook.
var LimitHook func(name string, args []string, limit time.Duration) time.Duration

// BoundedCmd is a run of name that limit ends (0: never). delay is how long after that (or after its exit) a descendant that still
// holds a pipe is waited for (0: as long as it holds it). The caller cancels.
func BoundedCmd(limit, delay time.Duration, name string, args ...string) (context.Context, *exec.Cmd, context.CancelFunc) {
	if h := LimitHook; h != nil {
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

// PipeWait is the delay of a run whose limit is d: none without a limit.
func PipeWait(d time.Duration) time.Duration {
	if d > 0 {
		return 2 * time.Second // a grandchild that holds the pipe does not outlive the bound
	}
	return 0
}

// ExtExec runs the program.
func ExtExec(c ExtCall) ExtResult {
	ctx, cmd, cancel := BoundedCmd(c.Timeout, PipeWait(c.Timeout), c.Name, c.Args...)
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
	rc := ExitStatus(err)
	if c.Signal {
		rc = DoneExit(err)
	}
	return ExtResult{Out: out.String(), Err: errb.String(), RC: BoundedRC(ctx, err, rc)}
}

// ErrOf is the error a helper that returns `error` hands back for a status.
func (r ExtResult) ErrOf() error {
	if r.RC == 0 {
		return nil
	}
	return extStatusError(r.RC)
}

type extStatusError int

func (e extStatusError) Error() string { return "exit status " + Itoa(int(e)) }

// WriteErr gives a helper that was handed an stderr writer the stderr of the run.
func (r ExtResult) WriteErr(w io.Writer) {
	if w != nil && r.Err != "" {
		io.WriteString(w, r.Err)
	}
}

// BrTrimNL is what `$( )` does: it drops the trailing newlines.
func BrTrimNL(s string) string { return strings.TrimRight(s, "\n") }

// BjGet walks object keys; nil when anything on the way is not an object or the key is missing.
func BjGet(v any, path ...string) any {
	for _, k := range path {
		m, ok := v.(jsonval.Jmap)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// BjParse is jq's read of a document: false when it is not JSON.
func BjParse(s string) (any, bool) { return jsonval.PyLoads(s) }

func Itoa(n int) string { return strconv.Itoa(n) }

// DoneExit is the status of a finished command as `$?` reads it: 128+N for a signal.
func DoneExit(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		if c := ee.ExitCode(); c >= 0 {
			return c
		}
		return 128 + 9
	}
	return 127
}
