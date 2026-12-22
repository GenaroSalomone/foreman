package main

// What a train's state files say went wrong, for `hw train status` and `hw status`: a red push's hold (with its age), an auto-land push that
// failed without one, and a push that died without a verdict. Read from <git common dir>/hw-train, never from git, so `hw status` pays a few file reads per train lane.

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// deadTrainPush is the push whose process is gone with no verdict: the last push-* event of the lane's events file is a push-start (no
// push-end after it) and the push lock is absent or names a dead pid. A live holder is a push still running: never reported, never doubled.
func deadTrainPush(state, proj string) (at time.Time, sha string, ok bool) {
	raw, err := os.ReadFile(state + "/" + proj + ".events")
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		f := strings.Fields(lines[i]) // <ts> <verb> <task> <sha> [verdict]
		if len(f) < 4 || (f[1] != "push-start" && f[1] != "push-end") {
			continue
		}
		if f[1] == "push-end" {
			return
		}
		t, err := time.Parse(time.RFC3339, f[0])
		if err != nil {
			return
		}
		pid, _ := os.ReadFile(state + "/" + proj + ".push.lock/pid")
		if n, err := strconv.Atoi(bashSub(string(pid))); err == nil && n > 0 && pidAlive(n) {
			return
		}
		return t, f[3], true
	}
	return
}

// repushGrace is how long an automatic re-push has to take the push lock before it is called dead again.
const repushGrace = 3 * time.Minute

// repushMark is <state>/<lane>.repush: "<RFC3339 start> <sha> [reported]", written when `hw train status` spends the one automatic
// re-push of a dead push and removed by the next push-end. at is zero when there is none.
func repushMark(state, proj string) (at time.Time, reported bool) {
	raw, err := os.ReadFile(state + "/" + proj + ".repush")
	if err != nil {
		return
	}
	f := strings.Fields(string(raw))
	if len(f) > 0 {
		at, _ = time.Parse(time.RFC3339, f[0])
	}
	return at, len(f) > 2 && f[2] == "reported"
}

// reviveDeadPush is the trigger for a push that died with no verdict: `hw train status` (which the cockpit writer runs every minute for
// its lane, idle or not) starts `hw train push` detached, ONCE until the next push-end. A live push holds the lock and is never named
// dead, so it is never doubled; a second death (or a re-push that never wrote a push-start) is owed in the lane ledger, not retried.
func (r *trainRun) reviveDeadPush() {
	_, sha, ok := deadTrainPush(r.state, r.proj)
	if !ok {
		return
	}
	if fileExists(r.repush) {
		at, reported := repushMark(r.state, r.proj)
		if !reported && time.Since(at) >= repushGrace {
			msg := fmt.Sprintf("the train-%s push %s died and its one automatic re-push died too: run `hw train push %s` by hand", r.proj, r.short(sha), r.proj)
			extRun(extCall{Name: r.c.brain + "/bin/ledger", Args: []string{"--lane", r.proj, "add", "owed", msg, "--expires", owedInAWeek()}})
			os.WriteFile(r.repush, []byte(at.UTC().Format(time.RFC3339)+" "+sha+" reported\n"), 0o666)
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	mark, err := os.OpenFile(r.repush, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666) // atomic: two statuses spend one retry
	if err != nil {
		return
	}
	fmt.Fprintf(mark, "%s %s\n", time.Now().UTC().Format(time.RFC3339), sha)
	mark.Close()
	logf, _ := os.OpenFile(r.state+"/"+r.proj+".repush.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	cmd := exec.Command(exe, "train", "push", r.proj)
	cmd.Stdout, cmd.Stderr, cmd.Env = logf, logf, os.Environ()
	if err := csSpawn(cmd); err != nil {
		os.Remove(r.repush)
		r.say("WARNING: could not re-run the dead push %s: %v", r.short(sha), err)
		return
	}
	r.say("push %s died with no verdict: `hw train push %s` started again (once; its output: %s.repush.log)", r.short(sha), r.proj, r.proj)
}

// trainNotes are the lines naming a train's held, failed or dead state, without any prefix, in that order.
func trainNotes(state, proj string, now time.Time) []string {
	var out []string
	if b, err := os.ReadFile(state + "/" + proj + ".held"); err == nil {
		ts := strings.Fields(string(b) + " ?")[0]
		age := ""
		if t, err := time.Parse(time.RFC3339, ts); err == nil {
			age = " (" + trainAge(now.Sub(t)) + " ago)"
		}
		out = append(out, fmt.Sprintf("HELD since %s%s — a push ended red; auto-land adds without pushing until a green `hw train push %s`", ts, age, proj))
	}
	if b, err := os.ReadFile(state + "/" + proj + ".failed"); err == nil {
		if f := strings.SplitN(strings.TrimSpace(string(b)), " ", 3); len(f) == 3 { // <ts> <rc> <log>
			out = append(out, fmt.Sprintf("auto-land push FAILED at %s (exit %s), not held — read %s, then `hw train push %s`", f[0], f[1], f[2], proj))
		}
	}
	if at, sha, ok := deadTrainPush(state, proj); ok {
		short := sha
		if len(short) > 7 {
			short = short[:7]
		}
		next := fmt.Sprintf("the next `hw train push %s` runs it again", proj)
		if m, _ := repushMark(state, proj); !m.IsZero() {
			next = fmt.Sprintf("its automatic re-push at %s is starting", m.Local().Format("15:04"))
			if now.Sub(m) >= repushGrace {
				next = fmt.Sprintf("its one automatic re-push (%s) died too — run `hw train push %s` by hand", m.Local().Format("15:04"), proj)
			}
		}
		out = append(out, fmt.Sprintf("push %s started %s died, no verdict (%s ago) — %s", short, at.Local().Format("15:04"), trainAge(now.Sub(at)), next))
	}
	return out
}

// trainAge is a duration as a person reads it on a status line: 35m, 9h12m, 2d3h.
func trainAge(d time.Duration) string {
	m := max(int(d.Round(time.Minute)/time.Minute), 0)
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m < 24*60:
		return fmt.Sprintf("%dh%02dm", m/60, m%60)
	}
	return fmt.Sprintf("%dd%dh", m/(24*60), m%(24*60)/60)
}

// trainsQuiet is `hw status`'s line per train lane (a lane whose checkout is brain) with such a line; silent otherwise.
func (a *app) trainsQuiet(only string) int {
	gd := a.c.brain + "/.git"
	if !isDir(gd) { // a brain that is itself a linked worktree: its common dir is not ours to guess
		return 0
	}
	first := true
	for _, lane := range a.c.t.names {
		if only != "" && lane != only {
			continue
		}
		co := a.c.checkout(lane)
		if co == "" || trainPhys(co) != trainPhys(a.c.brain) {
			continue
		}
		for _, l := range trainNotes(gd+"/hw-train", lane, time.Now()) {
			if first {
				a.printf("\n")
				first = false
			}
			a.warn("train " + lane + ": " + l)
		}
	}
	return 0
}
