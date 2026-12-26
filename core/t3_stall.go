package main

// The stall watcher: an executor whose turn ended LEGALLY (waiting on a background child, a reply to its ask, a human
// boundary) was never bounded: a product executor sat 17 h, `working`, behind a lock nobody would release. Each such
// turn end starts bin/stall-watch, detached, which alerts the brainer once if no new turn comes in HW_STALL_MIN minutes
// (default 20; 0 turns it off). The timer is that one short-lived process, in the shape of setup/heavy's frozen-run
// watchdog and started by the hook that already runs at every turn end: no LaunchAgent, no daemon, and a new turn (the
// `turns` count moves), the report or a gone pane ends it.

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"hwcore/internal/jsonval"
)

// t3RunningTasks is the shape rule of `background_tasks`, the one reader every caller uses (t3LiveChildren, t3RunningWhat, t3OnlyShells); it
// mirrors the jq program of bash's _executor_live_children, quirks included: an array's elements or an object's values; a falsy value holds none;
// anything else is not a shape (ok false). Only the literal "running" counts and only objects can be children.
func t3RunningTasks(payload *jsonval.Jval) (tasks []*jsonval.Jval, ok bool) {
	bt, ok := payload.Get("background_tasks")
	if !ok {
		return nil, false
	}
	var elems []*jsonval.Jval
	switch {
	case !bt.Truthy():
	case bt.Kind == jsonval.VArr:
		elems = bt.Arr
	case bt.Kind == jsonval.VObj:
		for _, m := range bt.Obj {
			elems = append(elems, m.V)
		}
	default:
		return nil, false
	}
	for _, e := range elems {
		if e.Kind != jsonval.VObj {
			continue
		}
		if st, _ := e.Get("status"); st.Kind == jsonval.VStr && st.S == "running" { // # MUTATION-ANCHOR: 841-C01
			tasks = append(tasks, e)
		}
	}
	return tasks, true
}

// t3RunningWhat names what the running background children are: "shell `sleep 3600`", "subagent explore".
func t3RunningWhat(payload string) string {
	vals, _ := jsonval.ParseStream([]byte(payload))
	var parts []string
	for _, v := range vals {
		tasks, ok := t3RunningTasks(v)
		if !ok {
			break
		}
		for _, e := range tasks {
			ty, _ := e.Get("type")
			name := "task"
			if ty.Kind == jsonval.VStr && ty.S != "" {
				name = ty.S
			}
			what := ""
			for _, k := range []string{"command", "description"} {
				if w, ok := e.Get(k); ok && w.Kind == jsonval.VStr && w.S != "" {
					what = w.S
					break
				}
			}
			if what != "" {
				name += " `" + what + "`"
			}
			parts = append(parts, name)
		}
	}
	out := strings.Join(parts, ", ")
	if len(out) > 300 {
		out = out[:300] + "…"
	}
	return out
}

// t3OnlyShells is true when every running background child of the payload is a shell: the one kind whose life the process
// table shows (a subagent lives inside claude, with no process of its own).
func t3OnlyShells(payload string) bool {
	vals, _ := jsonval.ParseStream([]byte(payload))
	n := 0
	for _, v := range vals {
		tasks, ok := t3RunningTasks(v)
		if !ok {
			break
		}
		for _, e := range tasks {
			if ty, _ := e.Get("type"); !(ty.Kind == jsonval.VStr && ty.S == "shell") {
				return false
			}
			n++
		}
	}
	return n > 0
}

// t3WatchedClaude is the pid (as the watcher's argument) of the claude whose background shells the stall watcher should look at:
// the nearest claude above this process, when every running child is a shell; "" otherwise.
func t3WatchedClaude(payload string) string {
	if !t3OnlyShells(payload) {
		return ""
	}
	return t3ClaudeAbove(t3ProcTable(), os.Getpid())
}

// MEASURED EXTERNAL CONTRACT (2026-11-19, Claude Code 2.1.328, macOS): a background Bash call runs as `zsh -c source
// ~/.claude*/shell-snapshots/snapshot-zsh-….sh … && eval '<command>' … && pwd -P`, a direct child of the `claude …` process (the reviewer of
// f0b09e3ef saw pid 36267 under claude 24092; `ps -A -o pid=,ppid=,command=` shows it). If a release changes the shape the baseline is 0 and
// nothing is lowered, which is the safe side; a claude pid reused by another process could be lowered by mistake.
// A background shell of Claude Code is a direct child of the claude process whose command line names its shell snapshot. A
// foreground tool call has one too, and at a turn end there is none: what is left is a background child.
const t3ShellSnapshot = "/shell-snapshots/snapshot-"

type t3Proc struct {
	ppid int
	cmd  string
}

// t3PsOut is the process table as `ps` prints it; the hook's unit tests run it in process, where no PATH stub reaches.
var t3PsOut = func() []byte {
	out, _ := exec.Command("ps", "-A", "-o", "pid=,ppid=,command=").Output()
	return out
}

// t3ProcTable is `ps -A -o pid=,ppid=,command=` by pid; empty when ps cannot say.
func t3ProcTable() map[int]t3Proc {
	tab := map[int]t3Proc{}
	for _, l := range strings.Split(string(t3PsOut()), "\n") {
		a, rest, _ := strings.Cut(strings.TrimSpace(l), " ")
		b, cmd, _ := strings.Cut(strings.TrimSpace(rest), " ")
		pid, e1 := strconv.Atoi(a)
		ppid, e2 := strconv.Atoi(b)
		if e1 == nil && e2 == nil {
			tab[pid] = t3Proc{ppid, strings.TrimSpace(cmd)}
		}
	}
	return tab
}

// t3ClaudeAbove is the pid of the claude process this one runs under: the nearest ancestor whose program is `claude`; "" when there is none.
func t3ClaudeAbove(tab map[int]t3Proc, pid int) string {
	for i := 0; i < 16 && pid > 1; i++ {
		p, ok := tab[pid]
		if !ok {
			return ""
		}
		if f := strings.Fields(p.cmd); len(f) > 0 && filepath.Base(f[0]) == "claude" {
			return strconv.Itoa(pid)
		}
		pid = p.ppid
	}
	return ""
}

// t3ShellKidPids are the background shells of the claude process pid, sorted; ok is false when that process is not there.
func t3ShellKidPids(tab map[int]t3Proc, pid int) (kids []int, ok bool) {
	if _, ok := tab[pid]; !ok {
		return nil, false
	}
	for k, p := range tab {
		if p.ppid == pid && strings.Contains(p.cmd, t3ShellSnapshot) {
			kids = append(kids, k)
		}
	}
	sort.Ints(kids)
	return kids, true
}

// t3ShellKids counts the background shells of the claude process pid; -1 when that process is not there.
func t3ShellKids(tab map[int]t3Proc, pid int) int {
	kids, ok := t3ShellKidPids(tab, pid)
	if !ok {
		return -1
	}
	return len(kids)
}

// stallWatchStart starts bin/stall-watch for this turn end; why is what the executor ended its turn waiting on. It does
// nothing when the watcher is off (HW_STALL_MIN=0), the run is read-only (HW_CORE_READONLY), or the tool is not there.
func (t *t3) stallWatchStart(stateDir string, turns int64, why string, childWait bool) {
	if t.getenv("HW_STALL_MIN") == "0" {
		return
	}
	var env []string
	if claude := t3ClaudeAbove(t3ProcTable(), os.Getpid()); claude != "" {
		env = []string{swClaudeEnv + "=" + claude}
	}
	if childWait {
		env = append(env, swChildWaitEnv+"=1")
		if jobs := t3PiJobs(t.getenv("HW_TURN_END_PAYLOAD")); jobs != "" {
			env = append(env, swPiJobsEnv+"="+jobs)
		}
	}
	t.watcherStartEnv(env, stateDir, strconv.FormatInt(turns, 10), why)
}

// t3PiJobs binds this watcher to precisely the jobs the Pi turn named, not whatever
// happens to be running in the terminal when the stall timer expires.
func t3PiJobs(payload string) string {
	vals, _ := jsonval.ParseStream([]byte(payload))
	if len(vals) != 1 || jqRawOr(payload, "", "vendor") != "pi" {
		return ""
	}
	owner := jqRawOr(payload, "", "pi_pid")
	if !allDigits(owner) {
		return ""
	}
	jobs := []string{owner}
	tasks, _ := t3RunningTasks(vals[0])
	for _, task := range tasks {
		id, _ := task.Get("id")
		if id.Kind == jsonval.VStr && strings.HasPrefix(id.S, "bg-") && allDigits(strings.TrimPrefix(id.S, "bg-")) {
			jobs = append(jobs, id.S)
		}
	}
	if len(jobs) == 1 {
		return ""
	}
	return strings.Join(jobs, " ")
}

// childWatchStart starts the child watch of a turn that ended on background shells (`stall-watch --children`): it lowers the pane's
// children_running claim once claude has no background shell left, for as long as the pane awaits one. It is not the stall alert:
// HW_STALL_MIN neither delays it nor turns it off.
func (t *t3) childWatchStart(stateDir string, turns int64, claude string) {
	if claude == "" {
		return
	}
	t.watcherStart("--children", stateDir, strconv.FormatInt(turns, 10), claude)
}

func (t *t3) watcherStart(args ...string) { t.watcherStartEnv(nil, args...) }

func (t *t3) watcherStartEnv(env []string, args ...string) {
	if t.fs.readonly {
		return
	}
	bin := t.binDir() + "/stall-watch"
	if !t3IsExec(bin) {
		return
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), env...)
	t3Detach(cmd)
	if cmd.Start() == nil {
		cmd.Process.Release()
	}
}
