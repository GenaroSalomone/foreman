package main

// The read memo of ONE hw call: while a verb has switched it on, an identical READ of an outside program (same
// program, argv, cwd, environment and streams) runs once and the other askers get its answer. `hw status` asked
// `herdr agent list` nine times and `hc get` once per terminal per pass; none of those answers moves inside a call.
//
// What it will not do: remember a write. A program is a read only if it is on readonly below; every other run of
// git, herdr or hc is a write and drops everything remembered, so a read after a write sees the world the write made.
// It lives in the process and a verb switches it off at its end: no state outlives one call. It is off unless a verb
// of pure reading (status-full, reap's plan; never --apply, which re-reads on purpose just before it removes) asks, so a poll loop that re-reads
// `herdr agent get` until it changes (dispatch, done, next) is never answered from the past.

import (
	"fmt"
	"strings"
	"sync"
)

type readEntry struct {
	done chan struct{}
	res  extResult
}

var readMemo struct {
	mu sync.Mutex
	m  map[string]*readEntry // nil: off
}

// memoReads switches the memo on and returns the function that switches it off (defer it).
func memoReads() func() {
	readMemo.mu.Lock()
	readMemo.m = map[string]*readEntry{}
	readMemo.mu.Unlock()
	return func() {
		readMemo.mu.Lock()
		readMemo.m = nil
		readMemo.mu.Unlock()
	}
}

// memoRun is the memo's one handshake. For a read it holds no answer to it runs `run` (once, however many ask at the same moment)
// and keeps the answer; an identical read that is running or done is answered from it. ok is false when the memo does not apply (it
// is off, the program is not git, herdr or hc, or the run is a write, which drops everything first): the caller runs it itself.
// key is called only for a read the memo will hold, so a write and a verb with the memo off pay nothing for it.
func memoRun(name string, args []string, key func() string, run func() extResult) (r extResult, ok bool) {
	readMemo.mu.Lock()
	if readMemo.m == nil || !isTracked(name) {
		readMemo.mu.Unlock()
		return r, false
	}
	if !isReadOnly(name, args) {
		readMemo.m = map[string]*readEntry{}
		readMemo.mu.Unlock()
		return r, false
	}
	k := key()
	e, held := readMemo.m[k]
	if !held {
		e = &readEntry{done: make(chan struct{})}
		readMemo.m[k] = e
	}
	readMemo.mu.Unlock()
	if held {
		<-e.done
	} else {
		e.res = run()
		close(e.done)
	}
	return e.res, true
}

// warmReads runs reads side by side (at most width at once) and returns when all have: a serial reader that asks for the same
// reads afterwards is answered from the memo, so its wall time is the slowest read and not their sum. Nothing when the memo is off:
// the answers would be thrown away and the reader would run them again.
func warmReads(width int, reads []func()) {
	readMemo.mu.Lock()
	on := readMemo.m != nil
	readMemo.mu.Unlock()
	if !on || len(reads) == 0 {
		return
	}
	forEachWide(width, len(reads), func(i int) { reads[i]() })
}

// warmWidth is how many independent reads of `hw status` run at once (the per-pane hc reads, the per-task hc ls, the stray worktrees).
const warmWidth = 8

// warmDepth is how many levels of a directory walk fan out side by side (countTreeFiles, outboxScan).
const warmDepth = 2

// forEachWide calls f(0..n-1), at most width at a time, and returns when every call has. Each call writes only its own slot of
// whatever the caller collects into, so the caller reads the results in order afterwards.
func forEachWide(width, n int, f func(i int)) {
	slots := make(chan struct{}, width)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		slots <- struct{}{}
		wg.Add(1)
		go func(i int) {
			defer func() { <-slots; wg.Done() }()
			f(i)
		}(i)
	}
	wg.Wait()
}

func isTracked(name string) bool { return name == "git" || name == "herdr" || name == "hc" }

// isReadOnly says whether a run of git, herdr or hc only reads. Unknown is a write.
func isReadOnly(name string, args []string) bool {
	switch name {
	case "herdr":
		return len(args) >= 2 && (args[1] == "list" || args[1] == "get" || args[1] == "read")
	case "hc":
		return len(args) >= 1 && (args[0] == "get" || args[0] == "ls" || args[0] == "read") // `hc read` is a read: as a "write" it wiped the memo mid-`hw status` and every stray `git status` ran twice
	case "git":
		for len(args) >= 2 && args[0] == "-C" {
			args = args[2:]
		}
		if len(args) == 0 {
			return false
		}
		switch args[0] {
		case "rev-parse", "status", "diff", "log", "rev-list", "merge-base", "for-each-ref", "ls-files", "cat-file",
			"show", "show-ref", "describe", "diff-tree":
			return true
		case "worktree":
			return len(args) >= 2 && args[1] == "list"
		case "symbolic-ref": // reading names one ref (flags aside); a second name sets it, -d/--delete removes it
			names := 0
			for _, a := range args[1:] {
				switch {
				case a == "-d" || a == "--delete":
					return false
				case !strings.HasPrefix(a, "-"):
					names++
				}
			}
			return names == 1
		}
	}
	return false
}

// callKey is what makes two runs the same run: every field of the call, but how the streams are handed back (an asker is given
// its own view of the one run: extRun).
func callKey(c extCall) string {
	c.Merge, c.KeepErr = false, false
	return fmt.Sprintf("%#v", c)
}
