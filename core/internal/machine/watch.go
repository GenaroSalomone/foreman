package machine

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// WATCHDOG. One sample of the job's tree per HW_HEAVY_WATCH (60 s) answers both:
//
//	FROZEN  most of the tree is in state T for HW_HEAVY_FROZEN_ALERT_MIN (20) minutes (a memory guard stopped it)
//	STILL   no output and at most the CPU allowance in every 10-minute window since the stretch began, and no new process that
//	        is not a `sleep` or its parent at two looks running
//
// Nothing is killed or paused: one line in heavy-alerts.log and one report to the brainer's pane.
const (
	stillFor = 10 * time.Minute
	stillCPU = 15.0 // seconds per window: the 12-24 hang cost 0.4-9.4 s, quiet healthy jobs 2.5-10 s
)

// sampled is one process of the tree as `ps -o pid=,ppid=,stat=,time=,args=` lists it.
type sampled struct {
	pid, depth int
	stopped    bool
	cpu        float64
	sleep      bool // a sleep, or the parent of one
	args       string
}

var reSleep = regexp.MustCompile(`(^|/|\()sleep\)?$`)

// tree is root and its descendants in ps's text.
func tree(out string, root int) []*sampled {
	all, table := map[int]*sampled{}, Table{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		ppid, _ := strconv.Atoi(f[1])
		cpu := 0.0
		for _, part := range strings.FieldsFunc(f[3], func(r rune) bool { return r == ':' || r == '-' }) {
			n, _ := number(part)
			cpu = cpu*60 + n
		}
		all[pid] = &sampled{pid: pid, stopped: f[2][0] == 'T', cpu: cpu, sleep: reSleep.MatchString(f[4]), args: strings.Join(f[4:], " ")}
		table[pid] = Proc{PPID: ppid}
	}
	if all[root] == nil {
		return nil
	}
	found := []*sampled{all[root]}
	for _, pid := range table.Tree(root)[1:] {
		all[pid].depth = all[table[pid].PPID].depth + 1
		found = append(found, all[pid])
	}
	for i := len(found) - 1; i > 0; i-- { // children first, so a sleep marks its parents
		if found[i].sleep {
			all[table[found[i].pid].PPID].sleep = true
		}
	}
	return found
}

type watched struct {
	frozenSince time.Time
	frozenTold  bool

	since, window time.Time // the still stretch
	spent         float64
	told          bool
	size          int64
	cpu           map[int]float64
	new           bool
}

func (w *watched) moving(hold string) {
	w.since, w.told, w.spent = time.Time{}, false, 0
	os.Remove(filepath.Join(hold, "still"))
}

func mark(hold, name string, at int64) {
	tmp := filepath.Join(hold, name+".tmp")
	if os.WriteFile(tmp, []byte(strconv.FormatInt(at, 10)+"\n"), 0o666) == nil {
		os.Rename(tmp, filepath.Join(hold, name))
	}
}

func readInt(path string) int64 { return atoi64(strings.TrimSpace(file(path))) }

// bankFrozen adds the stretch an open frozen marker holds to the run's total, removes the marker and returns the total.
func bankFrozen(hold string, now time.Time) int64 {
	sum := filepath.Join(hold, "frozen.sum")
	if since := readInt(filepath.Join(hold, "frozen")); since != 0 {
		os.WriteFile(sum, []byte(strconv.FormatInt(readInt(sum)+now.Unix()-since, 10)+"\n"), 0o666)
		os.Remove(filepath.Join(hold, "frozen"))
	}
	return readInt(sum)
}

// mostlyStopped says more than half of a sampled tree is in state T.
func mostlyStopped(procs []*sampled) bool {
	stopped := 0
	for _, p := range procs {
		if p.stopped {
			stopped++
		}
	}
	return stopped*2 > len(procs)
}

func (r *runner) look(w *watched, pid int, hold, raw string) {
	procs := tree(r.h.Sample(), pid)
	now := r.h.Now()
	switch {
	case mostlyStopped(procs): // MUTATION: more than half stopped is frozen
		w.moving(hold)
		if w.frozenSince.IsZero() {
			w.frozenSince, w.frozenTold = now, false
			mark(hold, "frozen", now.Unix())
		}
		min, err := strconv.ParseFloat(r.h.Getenv("HW_HEAVY_FROZEN_ALERT_MIN"), 64)
		if err != nil {
			min = 20
		}
		if age := now.Sub(w.frozenSince); !w.frozenTold && age.Seconds() >= min*60 {
			w.frozenTold = true
			r.alert(fmt.Sprintf("heavy: %s (pid %d) has been FROZEN since %s (%d min): its process tree is stopped (state T), most likely by a memory guard on this machine; free memory is %d%% and the guard resumes over %s%%",
				r.j.Tag, pid, w.frozenSince.Format("15:04"), int(age.Minutes()), max(r.h.Read().Free, 0), cmp.Or(r.h.Getenv("HW_HEAVY_RESUME_FREE"), "26")))
		}
	case !w.frozenSince.IsZero():
		bankFrozen(hold, now)
		w.frozenSince = time.Time{}
	default:
		r.still(w, procs, pid, hold, raw)
	}
}

// still is one look for STILL; it says nothing when the output cannot be measured.
func (r *runner) still(w *watched, procs []*sampled, pid int, hold, raw string) {
	info, err := os.Stat(raw)
	if err != nil || len(procs) == 0 {
		return
	}
	now := r.h.Now()
	cpu := map[int]float64{}
	spent, fresh := 0.0, false
	for _, p := range procs {
		cpu[p.pid] = p.cpu
		was, seen := w.cpu[p.pid]
		if !seen {
			if p.cpu >= 0.5 { // MUTATION: a new process with CPU of its own is work
				spent += 10000
			}
			fresh = fresh || !p.sleep
		}
		spent += max(p.cpu-was, 0) // a new one adds all it used
	}
	// the first look of a stretch has nothing to compare with
	fresh = fresh && !w.since.IsZero()
	if w.since.IsZero() || info.Size() != w.size || w.spent+spent > stillCPU || (w.new && fresh) { // MUTATION: output, CPU or two new looks
		w.moving(hold)
		w.since, w.window, w.size, w.cpu, w.new = now, now, info.Size(), cpu, fresh
		return
	}
	w.cpu, w.new, w.spent = cpu, fresh, w.spent+spent
	if now.Sub(w.window) < stillFor {
		return
	}
	w.window, w.spent = now, 0
	if w.told { // MUTATION: told once per stretch
		return
	}
	w.told = true
	mark(hold, "still", w.since.Unix())
	deep := procs[0]
	for _, p := range procs {
		if p.depth > deep.depth || (p.depth == deep.depth && p.pid > deep.pid) {
			deep = p
		}
	}
	r.alert(fmt.Sprintf("heavy: %s (pid %d): no output and almost no CPU since %s (%d min); nothing was killed or paused. Waiting behind it: %s. Innermost command: pid %d: %.200s",
		r.j.Tag, pid, w.since.Format("15:04"), int(now.Sub(w.since).Minutes()), r.waiters(), deep.pid, deep.args))
}

// waiters is the live queued jobs, read only: nothing is reaped here.
func (r *runner) waiters() string {
	procs := r.h.Procs()
	names, _ := filepath.Glob(filepath.Join(r.q.queueDir(false), "*"))
	var out []string
	for _, f := range names {
		n, err := strconv.Atoi(f[strings.LastIndex(f, ".")+1:])
		if err != nil || !procs.Alive(n, time.Time{}) {
			continue
		}
		tag, _, _ := strings.Cut(file(f), "\n")
		out = append(out, fmt.Sprintf("%s (pid %d)", tag, n))
	}
	return cmp.Or(strings.Join(out, ", "), "nobody")
}

// alert writes one stamped line in heavy-alerts.log and one report to the brainer's pane; a report not sent leaves its reason.
func (r *runner) alert(msg string) {
	log := filepath.Join(r.q.Dir, "heavy-alerts.log")
	say := func(line string) { appendLine(log, r.h.Now().Format(isoLocal)+" "+line) }
	say(msg)
	pane := r.h.Getenv("HW_INVOKER_PANE")
	if pane == "" {
		say("heavy: the alert above was not sent: no destination (HW_INVOKER_PANE is not set)")
		return
	}
	send := cmp.Or(r.h.Getenv("HW_HEAVY_CHANNEL_SEND"), filepath.Join(r.j.Bin, "channel-send"))
	errs, err := os.CreateTemp(r.q.Dir, "heavy-alerts.log.err.*") // a file, not a pipe: channel-send's detached settler would hold a pipe open
	if err != nil {
		return
	}
	defer os.Remove(errs.Name())
	defer errs.Close()
	ctx, cancel := context.WithTimeout(cmp.Or(r.ctx, context.Background()), time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, send, "--report", "herdr", pane, "-", msg)
	c.Stderr = errs
	if err := c.Run(); err != nil {
		lines := strings.Split(strings.TrimRight(file(errs.Name()), "\n"), "\n")
		code := 127
		if c.ProcessState != nil {
			code = c.ProcessState.ExitCode()
		}
		say(fmt.Sprintf("heavy: the alert above did not reach pane %s (channel-send exit %d): %s", pane, code, cmp.Or(lines[len(lines)-1], "it said nothing")))
	}
}
