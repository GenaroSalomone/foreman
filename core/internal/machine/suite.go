package machine

// The machine-wide suite gate, $WORK/.locks/suite-gate: heavy runs take turns. One directory per slot (slot.<k>), one ticket
// file per waiter (q.<0 cut|1>.<epoch>.<pid>), head of the queue = first live ticket by name. Only the head claims a slot or
// reclaims a dead holder's, the release cut sorts first, and a run inside its ancestor's hold takes nothing. It never kills
// and it never fails a run over the wait: past HW_SUITE_GATE_WAIT_MS the run goes on without a slot.

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Gate is one WORK's gate; Dir is "" when there is no WORK to put it in.
type Gate struct {
	*Host
	Dir   string
	Start func(pid string) string // ProcStart; a fake in tests
}

func NewGate(getenv func(string) string, work string) *Gate {
	g := &Gate{Host: New(getenv), Start: ProcStart}
	if work != "" {
		g.Dir = work + "/.locks/suite-gate"
	}
	return g
}

// Why Take holds nothing; each was already said on Err, except a caller that is gone.
var (
	ErrNoGate  = errors.New("no suite gate")
	ErrCeiling = errors.New("past the suite gate's ceiling")
	ErrGone    = errors.New("the caller is gone")
)

// Slots is HW_SUITE_SLOTS, else max(1, cpus/4).
func (g *Gate) Slots() int {
	if s := g.Getenv("HW_SUITE_SLOTS"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && digits(s) && n > 0 {
			return n
		}
		fmt.Fprintf(g.Err, "suite-gate: HW_SUITE_SLOTS must be a positive integer (got: %s) — using the default\n", s)
	}
	cpus := g.Getenv("HW_SUITE_NCPU")
	if cpus == "" {
		cpus = strings.TrimSpace(output("sysctl", "-n", "hw.ncpu"))
	}
	if cpus == "" {
		cpus = strings.TrimSpace(output("getconf", "_NPROCESSORS_ONLN"))
	}
	n, err := strconv.Atoi(cpus)
	if err != nil || !digits(cpus) || n == 0 {
		n = 4
	}
	return max(1, n/4)
}

func (g *Gate) entries(prefix string) (out []string) {
	es, _ := os.ReadDir(g.Dir) // sorted by name
	for _, e := range es {
		if strings.HasPrefix(e.Name(), prefix) && !strings.HasSuffix(e.Name(), ".part") {
			out = append(out, e.Name())
		}
	}
	return out
}

func (g *Gate) slotAlive(t Table, dir string) bool {
	o := ReadOwner(dir)
	return g.alive(t, o.PID, o.Start, dir)
}

// ticket reads a waiter's file: pid, start, task, command.
func (g *Gate) ticket(t Table, name string) (pid, what string, live bool) {
	l := append(strings.Split(file(g.Dir+"/"+name), "\n"), "", "", "")
	return l[0], l[3], g.alive(t, l[0], l[1], g.Dir+"/"+name)
}

// Take holds one slot for pid, which is the caller's own process or the shell that asked: it waits while that pid lives.
// marker is what the run exports as HW_SUITE_GATE_HELD, "" when nothing of its own was taken (an ancestor's slot covers it, err
// nil, or err says why); behind names whose slot it last waited behind. prio is `cut` or `normal`, "" reads HW_SUITE_PRIORITY.
func (g *Gate) Take(pid int, what, prio string) (marker, behind string, err error) {
	return g.TakeUntil(pid, what, prio, nil)
}

// TakeUntil is Take with a stop channel for callers that catch their own signals.
func (g *Gate) TakeUntil(pid int, what, prio string, stop <-chan struct{}) (marker, behind string, err error) {
	if g.Dir == "" {
		fmt.Fprint(g.Err, "suite-gate: no WORK — this run takes no suite slot and is not coordinated with other suites\n")
		return "", "", ErrNoGate
	}
	if os.MkdirAll(g.Dir, 0o777) != nil {
		fmt.Fprintf(g.Err, "suite-gate: could not create %s — this run takes no suite slot\n", g.Dir)
		return "", "", ErrNoGate
	}
	if slot, token, _ := strings.Cut(g.Getenv("HW_SUITE_GATE_HELD"), ":"); slot != "" {
		if d := g.Dir + "/" + slot; FirstLine(d+"/owner.token") == token && g.slotAlive(g.Procs(), d) {
			return "", "", nil
		}
	}
	if prio == "" {
		prio = g.Getenv("HW_SUITE_PRIORITY")
	}
	code := "1"
	if prio == "cut" {
		code = "0"
	}
	n := g.Slots()
	waitS := int64(7200)
	if v := g.Getenv("HW_SUITE_GATE_WAIT_MS"); v != "" {
		ms, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		waitS = ms / 1000
	}
	poll, perr := strconv.ParseFloat(g.Getenv("HW_SUITE_POLL_S"), 64)
	if perr != nil {
		poll = 2
	}
	deadline := g.Now().Unix() + waitS
	self := Owner{PID: strconv.Itoa(pid), Task: g.Getenv("HW_TASK"), Cmd: what}
	self.Start = g.Start(self.PID)
	mine := fmt.Sprintf("q.%s.%d.%07d", code, g.Now().Unix(), pid)
	body := self.PID + "\n" + startLine(self.Start)
	if os.WriteFile(g.Dir+"/"+mine+".part", []byte(body+self.Task+"\n"+what+"\n"), 0o666) == nil {
		os.Rename(g.Dir+"/"+mine+".part", g.Dir+"/"+mine)
	}
	for announced := false; ; announced = true {
		select {
		case <-stop:
			g.DropTickets(pid)
			return "", behind, ErrGone
		default:
		}
		t := g.Procs()
		if !t.Alive(pid, time.Time{}) {
			g.DropTickets(pid)
			return "", behind, ErrGone
		}
		head, running, dead := g.queue(t, &behind)
		if head == mine {
			for _, d := range dead {
				fmt.Fprintf(g.Err, "suite-gate: reclaiming the slot of a dead holder — %s is not running any more\n", who(d))
				os.RemoveAll(d)
			}
		}
		if head == mine && len(running) < n {
			for k := range n {
				d := g.Dir + "/slot." + strconv.Itoa(k)
				if os.Mkdir(d, 0o777) != nil {
					continue
				}
				self.At = strconv.FormatInt(g.Now().Unix(), 10)
				self.Token = fmt.Sprintf("%d-%s-%d-%d", pid, self.At, rand.Intn(32768), rand.Intn(32768))
				self.Write(d)
				os.Remove(g.Dir + "/" + mine)
				return "slot." + strconv.Itoa(k) + ":" + self.Token, behind, nil
			}
		}
		if !announced {
			if len(running) > 0 {
				fmt.Fprintf(g.Err, "waiting for a suite slot (%d running: %s)\n", len(running), strings.Join(running, "; "))
			} else {
				fmt.Fprint(g.Err, "waiting for a suite slot (0 running: a run ahead of this one in the queue is taking the next slot)\n")
			}
		}
		if g.Now().Unix() >= deadline {
			g.DropTickets(pid)
			fmt.Fprintf(g.Err, "suite-gate: waited past the %ds ceiling (HW_SUITE_GATE_WAIT_MS) — running WITHOUT a slot rather than failing\n", waitS)
			return "", behind, ErrCeiling
		}
		delay := time.Duration(poll * float64(time.Second))
		if stop == nil {
			g.Sleep(delay)
		} else {
			timer := time.NewTimer(delay)
			select {
			case <-stop:
			case <-timer.C:
			}
			timer.Stop()
		}
	}
}

// queue is one pass over the gate: the first live ticket (dead ones ahead of it are removed), who holds a slot, the slot
// directories of dead holders; behind gets whose the first held slot is, and keeps its value when none is.
func (g *Gate) queue(t Table, behind *string) (head string, running, dead []string) {
	for _, q := range g.entries("q.") {
		if _, _, live := g.ticket(t, q); live {
			head = q
			break
		}
		os.Remove(g.Dir + "/" + q)
	}
	for _, k := range g.entries("slot.") {
		d := g.Dir + "/" + k
		if !g.slotAlive(t, d) {
			if isDir(d) { // one released since the listing is nobody's to reclaim
				dead = append(dead, d)
			}
			continue
		}
		if running = append(running, who(d)); len(running) == 1 {
			o := ReadOwner(d)
			b := o.Task
			if b == "" {
				b = "pid" + o.PID
			}
			*behind = strings.ReplaceAll(b, " ", "_")
		}
	}
	return head, running, dead
}

// DropTickets takes pid out of the queue.
func (g *Gate) DropTickets(pid int) {
	for _, q := range g.entries("q.") {
		if strings.HasSuffix(q, fmt.Sprintf(".%07d", pid)) {
			os.Remove(g.Dir + "/" + q)
		}
	}
}

// Release frees pid's slot and ticket. Idempotent.
func (g *Gate) Release(pid int) {
	for _, k := range g.entries("slot.") {
		if FirstLine(g.Dir+"/"+k+"/owner.pid") == strconv.Itoa(pid) {
			os.RemoveAll(g.Dir + "/" + k)
		}
	}
	g.DropTickets(pid)
}

// StatusLine is `suite slots: R/N in use (who) — W waiting (who)`. It removes nothing.
func (g *Gate) StatusLine() string {
	n := g.Slots()
	var running, waiting []string
	procs := sync.OnceValue(g.Procs) // no ps for an empty gate
	for _, k := range g.entries("slot.") {
		if d := g.Dir + "/" + k; g.slotAlive(procs(), d) {
			running = append(running, who(d))
		}
	}
	for _, q := range g.entries("q.") {
		pid, what, live := g.ticket(procs(), q)
		if !live {
			continue
		}
		if strings.HasPrefix(q, "q.0.") {
			pid += " [cut]"
		}
		waiting = append(waiting, "pid "+pid+": "+what)
	}
	list := func(l []string) string {
		if len(l) == 0 {
			return ""
		}
		return " (" + strings.Join(l, "; ") + ")"
	}
	s := fmt.Sprintf("suite slots: %d/%d in use%s — ", len(running), n, list(running))
	if !isDir(g.Dir) {
		return s + "none waiting"
	}
	return s + fmt.Sprintf("%d waiting%s", len(waiting), list(waiting))
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// CutHolder says a live slot belongs to the release cut.
func (g *Gate) CutHolder() bool {
	for _, k := range g.entries("slot.") {
		if d := g.Dir + "/" + k; strings.HasPrefix(FirstLine(d+"/owner.cmd"), "release cut ") && g.slotAlive(g.Procs(), d) {
			return true
		}
	}
	return false
}
