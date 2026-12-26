package machine

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Pool is setup/test-hw's pool of machine workers, $WORK/.locks/suite-pool, in the same files, so Bash and Go runners share it:
// slot.<k>/ and exclusive/ (owner.pid, .start, .at, .root, .task, .job) and wait.<pid>. It never waits and never kills: a caller
// that is refused holds nothing and asks again.
type Pool struct {
	*Host
	Dir   string
	Size  int
	Start func(pid string) string // ProcStart; a fake in tests
}

// Worker is who holds: the runner's pid, its task, the tree it runs and the job.
type Worker struct {
	PID             int
	Task, Root, Job string
}

// Lease is what one claim holds: its workers, or the machine alone.
type Lease struct {
	dirs      []string
	pid, wait string
}

// Held says the claim took something.
func (l Lease) Held() bool { return len(l.dirs) > 0 }

// Release frees what is still this holder's.
func (l Lease) Release() {
	for _, d := range l.dirs {
		if FirstLine(d+"/owner.pid") == l.pid {
			os.RemoveAll(d)
		}
	}
	if l.wait != "" {
		os.Remove(l.wait)
	}
}

// PoolSize is HW_TEST_MACHINE_JOBS, else half the cpus within 2 and 6: what one machine was measured safe at.
func PoolSize(getenv func(string) string, cpus int) int {
	if n := envInt(getenv, "HW_TEST_MACHINE_JOBS", 0); n > 0 {
		return n
	}
	return min(max(cpus/2, 2), 6)
}

// held says dir is a live holder's; a dead one's is reclaimed, and said.
func (p *Pool) held(dir string) bool {
	if !isDir(dir) {
		return false
	}
	pid := FirstLine(dir + "/owner.pid")
	// a slot released and claimed again between the two reads of one judgement is not a dead one
	if (&Gate{Host: p.Host, Start: p.Start}).HolderAlive(dir) || FirstLine(dir+"/owner.pid") != pid {
		return true
	}
	fmt.Fprintf(p.Err, "runner: reclaiming an ORPHANED %s — pid %s is not running any more\n", filepath.Base(dir), pid)
	os.RemoveAll(dir)
	return false
}

// live is the announcements <kind>.<pid> of other runners that still run; a dead one's is removed.
func (p *Pool) live(kind string, self int) []string {
	files, _ := filepath.Glob(p.Dir + "/" + kind + ".*")
	var out []string
	for _, f := range files {
		pid, err := strconv.Atoi(strings.TrimPrefix(filepath.Ext(f), "."))
		if err != nil || pid == self {
			continue
		}
		start := FirstLine(f)
		if p.Procs().Alive(pid, time.Time{}) && (start == "" || p.Start(strconv.Itoa(pid)) == start) {
			out = append(out, f)
		} else {
			os.Remove(f)
		}
	}
	return out
}

func (p *Pool) file(kind string, pid int) string { return p.Dir + "/" + kind + "." + strconv.Itoa(pid) }

// announce writes <kind>.<pid>, its line 1 the start of pid, as setup/test-hw writes it.
func (p *Pool) announce(kind, line2 string, pid int) {
	f := p.file(kind, pid)
	if os.WriteFile(f+".part", []byte(startLine(p.Start(strconv.Itoa(pid)))+line2), 0o666) == nil {
		os.Rename(f+".part", f)
	}
}

// behind says a runner that holds nothing goes before self. A run that is not in that line is behind all of it, as a run that
// holds a worker never is in it; one that is in it is behind those that announced first.
func (p *Pool) behind(self int) bool {
	mine, err := os.Stat(p.file("fastwait", self))
	for _, f := range p.live("fastwait", self) {
		other, oerr := os.Stat(f)
		if oerr != nil {
			continue
		}
		pid, _ := strconv.Atoi(strings.TrimPrefix(filepath.Ext(f), "."))
		ahead := err != nil || other.ModTime().Before(mine.ModTime()) || other.ModTime().Equal(mine.ModTime()) && pid < self
		if ahead && !p.Frozen(pid) { // a suspended one keeps its place and holds nobody up
			return true
		}
	}
	return false
}

// busy says some worker of the machine is held, whatever its number.
func (p *Pool) busy() bool {
	slots, _ := filepath.Glob(p.Dir + "/slot.*")
	found := false
	for _, d := range slots {
		found = p.held(d) || found
	}
	return found
}

// blocked says no new job may start: someone runs alone, or waits to.
func (p *Pool) blocked(self int) bool {
	return p.held(p.Dir+"/exclusive") || len(p.live("wait", self)) > 0
}

// claim makes dir w's, false when it is somebody's.
func (p *Pool) claim(dir string, w Worker) bool {
	if os.Mkdir(dir, 0o777) != nil {
		return false
	}
	pid := strconv.Itoa(w.PID)
	// the pid goes last: whoever reads one finds the rest of its own record
	for _, f := range [][2]string{{"start", startLine(p.Start(pid))}, {"at", strconv.FormatInt(p.Now().Unix(), 10) + "\n"},
		{"root", w.Root + "\n"}, {"task", w.Task + "\n"}, {"job", w.Job + "\n"}, {"pid", pid + "\n"}} {
		os.WriteFile(dir+"/owner."+f[0], []byte(f[1]), 0o666)
	}
	return true
}

// Take claims weight workers of Size (at least 1, at most all of them), all or none. holding says this run already holds one.
// A refused run that holds none is announced in fastwait.<pid> and goes first, oldest first: setup/test-hw yields to it too.
func (p *Pool) Take(w Worker, weight int, holding bool) (l Lease, ok bool) {
	if os.MkdirAll(p.Dir, 0o777) != nil {
		return l, false
	}
	defer func() {
		switch f := p.file("fastwait", w.PID); {
		case ok || holding:
			os.Remove(f)
		case !exists(f): // written once: its age is the place in the line
			p.announce("fastwait", "", w.PID)
		}
	}()
	refused := func() bool { return p.blocked(w.PID) || p.behind(w.PID) }
	if refused() {
		return l, false
	}
	l.pid = strconv.Itoa(w.PID)
	n := min(max(weight, 1), p.Size)
	for k := 0; k < p.Size && len(l.dirs) < n; k++ {
		d := p.Dir + "/slot." + strconv.Itoa(k)
		p.held(d)
		if p.claim(d, w) {
			l.dirs = append(l.dirs, d)
		}
	}
	// claim, then look: a waiter that came meanwhile has seen these slots or is seen here
	if len(l.dirs) < n || refused() {
		l.Release()
		return Lease{}, false
	}
	return l, true
}

// Alone claims the whole machine. A refusal holds nothing and leaves w announced, so no new job starts anywhere and the machine
// drains; Leave withdraws the announcement.
func (p *Pool) Alone(w Worker) (Lease, bool) {
	if os.MkdirAll(p.Dir, 0o777) != nil {
		return Lease{}, false
	}
	p.announce("wait", "alone\n", w.PID)
	x := p.Dir + "/exclusive"
	if p.held(x) || !p.claim(x, w) {
		return Lease{}, false
	}
	l := Lease{dirs: []string{x}, pid: strconv.Itoa(w.PID)}
	if p.busy() {
		l.Release()
		return Lease{}, false
	}
	l.wait = p.file("wait", w.PID)
	return l, true
}

// Leave withdraws the announcements of a runner that wants no more.
func (p *Pool) Leave(pid int) {
	os.Remove(p.file("wait", pid))
	os.Remove(p.file("fastwait", pid))
}

// Used is who holds the machine now.
func (p *Pool) Used() []Worker {
	dirs, _ := filepath.Glob(p.Dir + "/slot.*")
	var out []Worker
	for _, d := range append(dirs, p.Dir+"/exclusive") {
		if p.held(d) {
			pid, _ := strconv.Atoi(FirstLine(d + "/owner.pid"))
			out = append(out, Worker{PID: pid, Task: FirstLine(d + "/owner.task"), Root: FirstLine(d + "/owner.root"), Job: FirstLine(d + "/owner.job")})
		}
	}
	return out
}

// Frozen says most of pid's tree is stopped, as the watchdog judges it.
func (h *Host) Frozen(pid int) bool {
	procs := tree(h.Sample(), pid)
	return len(procs) > 0 && mostlyStopped(procs)
}

// KillGrace is HW_TEST_KILL_GRACE: the seconds a job's tree has between TERM and KILL.
func (h *Host) KillGrace() time.Duration { return h.seconds("HW_TEST_KILL_GRACE", 3) }
