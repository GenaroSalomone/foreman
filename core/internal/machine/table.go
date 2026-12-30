// Package machine is the one reading of this machine: its processes (table.go) and its load and memory (load.go).
package machine

import (
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/proc"
)

// NotifyStops listens for stop signals without taking one ignored on entry (nohup or a background job).
func NotifyStops(ch chan<- os.Signal) {
	if stops := slices.DeleteFunc([]os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}, signal.Ignored); len(stops) != 0 {
		signal.Notify(ch, stops...)
	}
}

// Host is every outside reading. Tests pass fakes, so nothing sleeps.
type Host struct {
	Now    func() time.Time
	Sleep  func(time.Duration)
	Procs  func() Table
	Read   func() Readings
	Top    func() string // "<command> <mem>" lines, biggest memory first; read only when the machine is full
	Sample func() string // the watchdog's `pid ppid stat time args` of every process
	Mine   func() string // the pids of this user's processes
	Limit  func() int    // the processes this user may have; 0 cannot say
	Idle   func() int    // seconds since the last keyboard or mouse event; -1 cannot say
	Getenv func(string) string
	Err    io.Writer

	fullRead func(int) Readings // targeted swap/pressure reading; synthetic hosts can use Read
}

// New is the Host of the real machine, under the caller's environment.
func New(getenv func(string) string) *Host {
	return newHost(getenv, 10*time.Second)
}

func newHost(getenv func(string) string, psBound time.Duration) *Host {
	h := &Host{Now: time.Now, Sleep: time.Sleep, Getenv: getenv, Err: os.Stderr}
	h.Procs = func() Table {
		now := h.Now() // before ps: its ages count from when it started, however late it answers
		return parseProcs(outputWithin(psBound, "ps", "-axo", "pid=,ppid=,stat=,etime="), now)
	}
	h.Read = func() Readings { return read(getenv) }
	h.fullRead = func(cap int) Readings { return fullRead(getenv, cap) }
	h.Top = func() string { return top(getenv) }
	h.Sample = func() string { return output("ps", "-Aww", "-o", "pid=,ppid=,stat=,time=,args=") }
	h.Mine = func() string { return output("ps", "-U", strconv.Itoa(os.Getuid()), "-o", "pid=") }
	h.Limit = func() int { return procLimit(getenv) }
	h.Idle = func() int { return idle(output("ioreg", "-c", "IOHIDSystem")) }
	return h
}

// Proc is one process of the table.
type Proc struct {
	PPID   int
	Zombie bool
	Start  time.Time // to the second
}

// Table is every process by pid; nil when the machine could not list them.
type Table map[int]Proc

// parseProcs reads `pid ppid stat etime`; etime ([[dd-]hh:]mm:ss) needs no locale, unlike lstart.
func parseProcs(out string, now time.Time) Table {
	var t Table
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		ppid, _ := strconv.Atoi(f[1])
		days, clock, found := strings.Cut(f[3], "-")
		if !found {
			days, clock = "", f[3]
		}
		secs := 0
		for _, part := range strings.Split(clock, ":") {
			n, _ := strconv.Atoi(part)
			secs = secs*60 + n
		}
		d, _ := strconv.Atoi(days)
		if t == nil {
			t = Table{}
		}
		t[pid] = Proc{PPID: ppid, Zombie: f[2][0] == 'Z',
			Start: now.Add(-time.Duration(d*86400+secs) * time.Second)}
	}
	return t
}

// startSlack covers the whole seconds of etime and of a lock's epoch.
const startSlack = 2 * time.Second

// Alive says the pid that owns something recorded at since still runs: listed, not a zombie, and not started after since (a
// reused pid, a reboot). A zero since judges the pid only. A machine that could not list its processes answers `kill -0`.
func (t Table) Alive(pid int, since time.Time) bool {
	if pid <= 0 {
		return false
	}
	if t == nil {
		return proc.PidAlive(pid)
	}
	p, ok := t[pid]
	return ok && !p.Zombie && (since.IsZero() || !p.Start.After(since.Add(startSlack)))
}

// Tree is root and every descendant of it, parents first.
func (t Table) Tree(root int) []int {
	kids := map[int][]int{}
	for pid, p := range t {
		kids[p.PPID] = append(kids[p.PPID], pid)
	}
	order := []int{root}
	for i := 0; i < len(order); i++ {
		order = append(order, kids[order[i]]...)
	}
	return order
}

// EndTree ends root, every descendant and the group root leads: TERM (and CONT, a TERM stays pending on a stopped process),
// at most grace for them to go, then KILL. A grace of 0 is KILL at once.
func (h *Host) EndTree(root int, grace time.Duration) {
	if root <= 1 { // kill(-1) and kill(0) are not a tree
		return
	}
	tree := h.Procs().Tree(root) // read first: an orphan loses its parent
	signal := func(sig syscall.Signal) {
		for _, p := range tree {
			syscall.Kill(p, sig)
		}
		syscall.Kill(-root, sig)
	}
	if grace > 0 {
		signal(syscall.SIGTERM)
		signal(syscall.SIGCONT)
		for end := h.Now().Add(grace); h.Now().Before(end); h.Sleep(100 * time.Millisecond) {
			t := h.Procs()
			if !slices.ContainsFunc(tree, func(p int) bool { return t.Alive(p, time.Time{}) }) {
				break
			}
		}
	}
	signal(syscall.SIGKILL)
}

// output is a command's stdout, "" when it cannot run, fails or is cut: a partial `ps` would read as the whole table.
func output(name string, args ...string) string {
	return outputWithin(10*time.Second, name, args...)
}

func outputWithin(bound time.Duration, name string, args ...string) string {
	_, c, cancel := proc.BoundedCmd(bound, time.Second, name, args...)
	defer cancel()
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return string(out)
}
