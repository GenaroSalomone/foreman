package machine

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"hwcore/internal/proc"
)

// Job is one command to run under a slot; the arguments are already judged.
type Job struct {
	Tag, Class string
	Argv       []string
	Short      bool
	Max        int    // the short lane's cap in seconds
	Quiet      string // load1 bound the start waits for; "" none
	Idle       string // "" no; "start" waits for an idle console; "stop" also yields it
	Cold       bool
	Full       bool // a full suite: it waits for the full run before it
	Requeued   bool // the one re-run of a job the short cap killed
	Stdin      *os.File
	Stdout     io.Writer
	Bin        string // where channel-send lives
}

// stopped ends a wait that cannot go on: the exit code of the run.
type stopped struct{ code int }

type runner struct {
	q     *Queue
	h     *Host
	j     Job
	errs  io.Writer // the caller's stderr as it is, for the job's
	sig   chan os.Signal
	heard []os.Signal     // the ones not ignored on entry
	ctx   context.Context // the running command's; nil outside one
}

// Exec queues j, runs it under the slot it gets and returns the exit code setup/heavy would.
func (q *Queue) Exec(j Job) int {
	h, own := *q.H, *q
	h.Err, own.H = &patient{w: q.H.Err}, &h
	r := &runner{q: &own, h: &h, j: j, errs: q.H.Err, sig: make(chan os.Signal, 8)}
	// A signal ignored on entry (nohup, `&` in a script) stays so, for the job too. Asked once: a Notify turns it back on.
	r.heard = slices.DeleteFunc([]os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}, signal.Ignored) // never empty: TERM
	pipe := make(chan os.Signal, 1)                                                                           // never read: a closed caller must not kill the holder
	signal.Notify(pipe, syscall.SIGPIPE)
	defer signal.Stop(r.sig)
	defer signal.Stop(pipe)
	idle := j.Idle // a short job does not obey the idle switch; its re-run in a slot does
	if j.Short {
		r.j.Idle = ""
	}
	rc, capped := r.once()
	if capped && r.h.Getenv("HW_HEAVY_SHORT_NO_REQUEUE") == "" {
		r.say("%s was killed at the short cap: re-running it once in a normal slot", j.Tag)
		r.j.Short, r.j.Requeued, r.j.Idle = false, true, idle
		rc, _ = r.once()
	}
	return rc
}

func (r *runner) say(format string, a ...any) {
	fmt.Fprintf(r.h.Err, "setup/heavy: "+format+"\n", a...)
}

// patient is the runner's own lines to the caller: once one is not taken in 5 s every later one is dropped, so a caller that
// does not read holds no slot and no place in the queue.
type patient struct {
	w     io.Writer
	stuck bool
}

func (p *patient) Write(b []byte) (int, error) {
	if !p.stuck {
		line, done := bytes.Clone(b), make(chan struct{})
		go func() { p.w.Write(line); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			p.stuck = true
		}
	}
	return len(b), nil
}

func exitFor(s os.Signal) int { return 128 + int(s.(syscall.Signal)) }

// signalled ends the run when a signal is waiting to be read.
func (r *runner) signalled() {
	select {
	case s := <-r.sig:
		panic(stopped{exitFor(s)})
	default:
	}
}

func (h *Host) seconds(key string, def float64) time.Duration {
	v, err := strconv.ParseFloat(h.Getenv(key), 64)
	if err != nil || v < 0 {
		v = def
	}
	return time.Duration(v * float64(time.Second))
}

func (h *Host) after(d time.Duration) <-chan struct{} {
	c := make(chan struct{})
	go func() { h.Sleep(d); close(c) }()
	return c
}

// nap sleeps d; false when done closed first.
func (h *Host) nap(done <-chan struct{}, d time.Duration) bool {
	select {
	case <-done:
		return false
	case <-h.after(d):
		return true
	}
}

// poll is every wait of a run: try each `every`, tell why once a minute, and a signal ends the run.
func (r *runner) poll(every time.Duration, try func() bool, tell func()) {
	var said time.Time
	for !try() {
		if now := r.h.Now(); said.IsZero() || now.Sub(said) >= r.h.seconds("HW_HEAVY_REPORT", 60) {
			said = now
			tell()
		}
		select {
		case s := <-r.sig:
			panic(stopped{exitFor(s)})
		case <-r.h.after(every):
		}
	}
}

// waitIdle holds a --when-idle job until the console has been idle long enough; a machine that cannot say reads idle.
func (r *runner) waitIdle() {
	if r.j.Idle == "" {
		return
	}
	mins := cmp.Or(r.h.Getenv("HW_HEAVY_IDLE_MIN"), "15")
	need, err := strconv.ParseFloat(mins, 64)
	if err != nil {
		need = 15
	}
	idle := 0
	r.poll(r.h.seconds("HW_HEAVY_IDLE_POLL", 30),
		func() bool { idle = r.h.Idle(); return idle < 0 || idle >= int(need*60) }, // MUTATION: idle >= need
		func() {
			r.say("%s waits for the console to be idle %s min (idle now %ds) — heavy work does not run while the Mac is in use", r.j.Tag, mins, idle)
		})
}

func (r *runner) load1() string {
	v, ok := r.h.Load1()
	if !ok {
		return "-"
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}

func (r *runner) waitQuiet() {
	bound, ok := number(r.j.Quiet)
	if !ok {
		return
	}
	r.poll(r.h.seconds("HW_HEAVY_POLL", 5),
		func() bool { v, ok := r.h.Load1(); return !ok || v <= bound },
		func() { r.say("%s waits for load1 <= %s (now %s) before it starts", r.j.Tag, r.j.Quiet, r.load1()) })
}

// place is what the queue left in the row of waits.log: who it sat behind longest and why.
type place struct {
	slot       int
	queued     time.Time // the start of the wait
	birth      time.Time // the ticket's
	taken      time.Time
	why        string
	holder     string
	behind     time.Duration
	blocker    string
	blockSince time.Time
}

func (p *place) block(tag string, now time.Time) {
	if tag == p.blocker {
		return
	}
	p.bank(now)
	p.blocker, p.blockSince = tag, now
}

func (p *place) bank(now time.Time) {
	if d := now.Sub(p.blockSince); p.blocker != "" && d > p.behind {
		p.holder, p.behind = p.blocker, d
	}
}

// queue writes a ticket and polls until a slot is its own.
func (r *runner) queue(p *place) {
	q := r.q
	me, err := q.Enter(Ticket{Tag: r.j.Tag, Class: r.j.Class, Short: r.j.Short, Cold: r.j.Cold, Full: r.j.Full})
	if err != nil {
		r.say("cannot queue %s: %v", r.j.Tag, err)
		panic(stopped{1})
	}
	defer q.Leave(me)
	ns, _, _ := strings.Cut(me.Name, ".")
	p.birth = time.Unix(0, atoi64(ns))
	var s State
	var readings Readings
	var why string
	r.poll(r.h.seconds("HW_HEAVY_POLL", 5), func() bool {
		s = q.Load()
		if !s.Has(me) { // a ticket that is gone is never served
			r.say("%s's queue ticket %s was removed while it waited — it can never be served: exiting 75, nothing ran", r.j.Tag, q.queueDir(me.Short)+"/"+me.Name)
			panic(stopped{75})
		}
		readings = r.h.Read()
		slot, stale, w := s.Next(me, readings)
		why = w
		for _, k := range stale {
			q.Reclaim(k)
		}
		if len(stale) > 0 {
			s = q.Load()
		}
		if slot != 0 && q.Take(me, slot) {
			p.slot, p.taken = slot, r.h.Now()
			p.bank(p.taken)
			return true
		}
		p.block(s.Blocker(me, why), r.h.Now())
		return false
	}, func() {
		p.why = why
		switch {
		case why == "cold":
			h, _ := s.cold()
			r.say("%s waits for the COLD release gate (%s): nothing else runs beside it, this starts when it ends", r.j.Tag, s.coldText(h))
		case why == "full":
			r.say("%s waits for the full suite of %s: one runs at a time, and this one keeps its place", r.j.Tag, s.Blocker(me, why))
		case r.j.Short:
			r.say("%s is waiting for the short lane", r.j.Tag)
		default:
			r.say("%s is waiting for a heavy slot", r.j.Tag)
		}
		for _, l := range strings.Split(strings.TrimRight(Status(s, readings, me.Name), "\n"), "\n") {
			fmt.Fprintln(r.h.Err, "  "+l)
		}
	})
}

// checkKernelZone refuses this new run, not any holder. Only say the warning once, just before starting.
func (r *runner) checkKernelZone(starting bool) {
	blocks := kernelZoneBlocks()
	if blocks >= kernelZoneStop && r.h.Getenv(kernelZoneOverride) != "1" {
		r.say("refusing to start %s (exit 75): %s. Only restarting the Mac frees it. The operator can allow one run with %s=1.",
			r.j.Tag, kernelZoneWarning(blocks), kernelZoneOverride)
		panic(stopped{75})
	}
	if starting && blocks >= kernelZoneWarn {
		r.say("%s", kernelZoneWarning(blocks))
	}
}

// once is one queue, take and run; capped says the short cap ended it.
func (r *runner) once() (rc int, capped bool) {
	p := &place{why: "none", holder: "-"}
	signal.Notify(r.sig, r.heard...)
	defer func() {
		if p.slot != 0 {
			r.q.Release(p.slot)
		}
		if e := recover(); e != nil {
			s, ok := e.(stopped)
			if !ok {
				panic(e)
			}
			rc, capped = s.code, false
		}
	}()
	r.checkKernelZone(false)
	r.waitIdle()
	p.queued = r.h.Now()
	r.queue(p)
	if r.j.Short {
		r.say("%s took the short lane (cap %ds)", r.j.Tag, r.j.Max)
	} else {
		r.say("%s took %s", r.j.Tag, filepath.Base(r.q.lock(p.slot)))
	}
	r.waitIdle() // the slot may have taken a while: the console may be in use again
	r.waitQuiet()
	if !r.j.Short { // a short job ends before a slow exhaustion matters, and must stay able to rebuild hw-core
		if why := r.h.Headroom(); why != "" {
			r.say("refusing to start %s (exit 75), it would die on fork: %s", r.j.Tag, why)
			return 75, false
		}
	}
	r.checkKernelZone(true) // after every wait, including the short lane's queue
	return r.run(p)
}

// capture is the command's two streams: each goes to the caller and, in arrival order, to one raw file the last lines come from.
type capture struct {
	mu    sync.Mutex
	raw   *os.File
	wg    sync.WaitGroup
	reads []*os.File
}

func (c *capture) stream(to io.Writer) (*os.File, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c.reads = append(c.reads, pr)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer pr.Close() // a caller that stopped reading breaks the job's pipe, as it did tee's
		buf := make([]byte, 32<<10)
		for {
			n, err := pr.Read(buf)
			if n > 0 {
				c.mu.Lock()
				if c.raw != nil {
					c.raw.Write(buf[:n])
				}
				c.mu.Unlock()
				if _, werr := to.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return pw, nil
}

// drain waits at most 5 s, or until a signal, for the copiers. One blocked on a caller that does not read is left behind,
// with raw taken from it under its mutex.
func (c *capture) drain(h *Host, sig <-chan os.Signal) (stop os.Signal) {
	done := make(chan struct{})
	go func() { c.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-h.after(5 * time.Second): // a process outside the group may still hold the streams
	case stop = <-sig:
	}
	c.mu.Lock()
	c.raw.Close()
	c.raw = nil
	c.mu.Unlock()
	for _, f := range c.reads {
		f.Close()
	}
	return stop
}

// keepTail keeps the last 40 lines of raw in log and removes raw; "" when it could not. It reads from the end.
func keepTail(raw, log string) string {
	defer os.Remove(raw)
	f, err := os.Open(raw)
	if err != nil {
		return ""
	}
	defer f.Close()
	off, err := f.Seek(0, io.SeekEnd)
	var tail []byte
	for err == nil && off > 0 && bytes.Count(tail, []byte("\n")) <= 40 {
		b := make([]byte, min(off, int64(max(64<<10, len(tail)))))
		off -= int64(len(b))
		_, err = f.ReadAt(b, off)
		tail = append(b, tail...)
	}
	if err != nil {
		return ""
	}
	lines := strings.SplitAfter(string(tail), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if os.WriteFile(log, []byte(strings.Join(lines[max(len(lines)-40, 0):], "")), 0o666) != nil {
		return ""
	}
	return log
}

// capJob ends a short job at its cap: TERM to the group, KILL after the grace. Frozen seconds do not count.
func (r *runner) capJob(done <-chan struct{}, pid int, hold string, hit *bool) {
	for ran := 0; ran < r.j.Max; {
		if !r.h.nap(done, time.Second) {
			return
		}
		if _, err := os.Stat(filepath.Join(hold, "frozen")); err != nil { // MUTATION: frozen time is not run time
			ran++
		}
	}
	*hit = true
	os.WriteFile(filepath.Join(hold, "capped"), nil, 0o666)
	syscall.Kill(-pid, syscall.SIGTERM)
	if r.h.nap(done, r.h.seconds("HW_HEAVY_SHORT_GRACE", 5)) {
		syscall.Kill(-pid, syscall.SIGKILL)
	}
}

// run runs the command under the slot in p and writes its rows.
func (r *runner) run(p *place) (int, bool) {
	hold := r.q.lock(p.slot)
	var tree string
	if !r.j.Short {
		tree = WorkTree(".")
	}
	swap := cmp.Or(r.h.Read().Swap, "-")
	load0, start := r.load1(), r.h.Now()

	cmd := exec.Command(r.j.Argv[0], r.j.Argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // its own group, so a signal reaches what it started
	cmd.Env = append(os.Environ(), "HW_HEAVY_RUNNING=1", "HW_HEAVY_RUN="+strconv.Itoa(r.q.Self))
	if r.j.Idle != "" {
		cmd.Env = append(cmd.Env, "HW_HEAVY_WHEN_IDLE_ACTIVE=1")
	}
	if r.j.Requeued {
		cmd.Env = append(cmd.Env, "HW_HEAVY_SHORT_REQUEUED=1")
	}
	if r.j.Stdin != nil {
		cmd.Stdin = r.j.Stdin
	}
	cmd.Stdout, cmd.Stderr = r.j.Stdout, r.errs
	dir := filepath.Join(r.q.Dir, "heavy-out")
	os.MkdirAll(dir, 0o777)
	old, _ := filepath.Glob(filepath.Join(dir, "*.log"))
	for _, f := range old { // logs older than 14 days go
		if i, err := os.Stat(f); err == nil && r.h.Now().Sub(i.ModTime()) > 14*24*time.Hour {
			os.Remove(f)
		}
	}
	rawPath := filepath.Join(dir, ".raw."+strconv.Itoa(r.q.Self))
	logPath := filepath.Join(dir, r.j.Tag+"-"+r.h.Now().Format("20060102-150405")+".log")
	r.signalled() // a job cancelled before it starts does not start
	c, err := r.open(cmd, rawPath)
	if err != nil {
		r.say("no pipe for %s: %v", r.j.Tag, err)
		return 1, false
	}
	rc, capped, yielded, stop := r.supervise(cmd, c != nil, hold, rawPath)
	out := ""
	if c != nil {
		stop = cmp.Or(stop, c.drain(r.h, r.sig))
		out = keepTail(rawPath, logPath)
	}
	if stop != nil { // a signalled run leaves no row, no verdict and no re-run
		return exitFor(stop), false
	}
	if capped {
		rc = 124
	}
	if yielded {
		rc = 75
	}
	r.record(p, run{start: start, end: r.h.Now(), rc: rc, load0: load0, swap: swap, out: out, frozen: bankFrozen(hold, r.h.Now())})
	if rc == 0 && tree != "" {
		recordVerdict(tree, strings.Join(r.j.Argv, " "), r.h.Now())
	}
	// the slot is free before anything more is said: a caller that does not read holds nobody, and a TERM ends this process
	r.q.Release(p.slot)
	p.slot = 0
	signal.Stop(r.sig)
	r.signalled()
	if capped {
		r.say("short job %s was still running at its cap of %ds: killed, exit 124 (a job that can pass %ds — a cold go test — runs without --short and takes a slot; --max <s> only lowers the cap)", r.j.Tag, r.j.Max, shortCap)
	}
	if yielded {
		r.say("%s STOPPED, exit 75: the console became active and HW_HEAVY_WHEN_IDLE=stop yields to its user instead of pausing; run it again at the next idle window", r.j.Tag)
	}
	return rc, capped
}

// open routes the command's two streams through one raw file; nil when the file could not be made.
func (r *runner) open(cmd *exec.Cmd, rawPath string) (*capture, error) {
	raw, err := os.OpenFile(rawPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return nil, nil
	}
	c := &capture{raw: raw}
	o, oerr := c.stream(r.j.Stdout)
	e, eerr := c.stream(r.errs)
	cmd.Stdout, cmd.Stderr = o, e
	return c, errors.Join(oerr, eerr)
}

// supervise starts the command and stays with it, and with its helpers, until the last of them ends.
func (r *runner) supervise(cmd *exec.Cmd, piped bool, hold, rawPath string) (rc int, capped, yielded bool, stop os.Signal) {
	err := cmd.Start()
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, syscall.ENOEXEC) {
		// as setup/heavy did: bash runs a builtin and a script with no #!, and names what it cannot find
		sh := exec.Command("bash", append([]string{"-c", `"$@"`, "setup/heavy"}, cmd.Args...)...)
		sh.SysProcAttr, sh.Env, sh.Stdin, sh.Stdout, sh.Stderr = cmd.SysProcAttr, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr
		cmd = sh
		err = cmd.Start()
	}
	if piped {
		cmd.Stdout.(*os.File).Close()
		cmd.Stderr.(*os.File).Close()
	}
	if err != nil {
		r.say("%v", err)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return 127, false, false, nil
		}
		return 126, false, false, nil
	}
	pid := cmd.Process.Pid
	if path, err := exec.LookPath("caffeinate"); err == nil { // the Mac must not idle-sleep under a running job
		if w := exec.Command(path, "-i", "-w", strconv.Itoa(pid)); w.Start() == nil {
			defer func() { w.Process.Kill(); w.Wait() }()
		}
	}
	ctx, end := context.WithCancel(context.Background()) // an alert being delivered ends with the run
	r.ctx = ctx
	done, exited := ctx.Done(), make(chan struct{})
	var helpers sync.WaitGroup
	help := func(f func()) {
		helpers.Add(1)
		go func() { defer helpers.Done(); f() }()
	}
	help(func() { // the watchdog looks at the job every HW_HEAVY_WATCH
		for w := (&watched{}); r.h.nap(done, r.h.seconds("HW_HEAVY_WATCH", 60)); {
			r.look(w, pid, hold, rawPath)
		}
	})
	if r.j.Short {
		help(func() { r.capJob(done, pid, hold, &capped) })
	}
	if r.j.Idle == "stop" {
		help(func() { // --when-idle=stop ends the job once the console is active
			active := r.h.seconds("HW_HEAVY_ACTIVE_SEC", 60)
			for r.h.nap(done, r.h.seconds("HW_HEAVY_IDLE_POLL", 30)) {
				if idle := r.h.Idle(); idle >= 0 && time.Duration(idle)*time.Second < active {
					yielded = true
					r.h.EndTree(pid, r.h.seconds("HW_HEAVY_KILL_GRACE", 10))
					return
				}
			}
		})
	}
	go func() { cmd.Wait(); close(exited) }()
	select {
	case <-exited:
	case stop = <-r.sig:
	}
	end()
	if stop != nil { // the whole tree, and wait for all of it: a runner under the command keeps its jobs in groups of their own
		r.h.EndTree(pid, r.h.seconds("HW_HEAVY_KILL_GRACE", 10))
	}
	<-exited
	helpers.Wait()
	syscall.Kill(-pid, syscall.SIGKILL) // nothing of the command's group outlives the run
	rc = proc.DoneExit(&exec.ExitError{ProcessState: cmd.ProcessState})
	return rc, capped, yielded, stop
}
