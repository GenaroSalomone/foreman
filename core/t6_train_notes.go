package main

// What a train's state files say went wrong, for `hw train status` and `hw status`: a red push's hold (with its age), an auto-land push that
// failed without one, and a push that died without a verdict. Read from <git common dir>/hw-train, never from git, so `hw status` pays a few file reads per train lane.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/proc"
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
		if n, err := strconv.Atoi(bashSub(string(pid))); err == nil && n > 0 && proc.PidAlive(n) {
			return
		}
		// A push writes its push-end before it lets go of the lock: one that ended between the two reads is seen now.
		if now, err := os.ReadFile(state + "/" + proj + ".events"); err != nil || string(now) != string(raw) {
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
			if err := indexFindings(r.c.Brain, r.proj, "train", "repush:"+sha, "Findings: "+msg); err != nil {
				r.say("WARNING: could not record the dead push in the work list: %v", err)
			}
			os.WriteFile(r.repush, []byte(at.UTC().Format(time.RFC3339)+" "+sha+" reported\n"), 0o666)
		}
		return
	}
	exe, err := selfExe()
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
	cmd.Stdout, cmd.Stderr, cmd.Env = logf, logf, append(os.Environ(), trainAutoEnv+"=1")
	if err := csSpawn(cmd); err != nil {
		os.Remove(r.repush)
		r.say("WARNING: could not re-run the dead push %s: %v", r.short(sha), err)
		return
	}
	r.say("push %s died with no verdict: `hw train push %s` started again (once; its output: %s.repush.log)", r.short(sha), r.proj, r.proj)
}

// strandedAfter and strandedUntil bound the age of a `try` with no `add` that is named: younger may be an add still running, older is history.
const (
	strandedAfter = 10 * time.Minute
	strandedUntil = 7 * 24 * time.Hour
)

// strandedAdds names each approved build whose last `hw train add` never reached its `add` event and whose commit is on
// neither the train nor base: it may have landed another way (a hand merge, another task's add). state is <git common dir>/hw-train.
func strandedAdds(state, proj, base string, now time.Time) []string {
	raw, err := os.ReadFile(state + "/" + proj + ".events")
	if err != nil {
		return nil
	}
	tries := map[string][]string{}
	for _, l := range strings.Split(string(raw), "\n") {
		f := strings.Fields(l) // <ts> <verb> <task> <sha>
		if len(f) < 4 {
			continue
		}
		switch f[1] {
		case "try":
			tries[f[2]] = f
		case "add":
			delete(tries, f[2])
		}
	}
	var tasks, out []string
	for task := range tries {
		tasks = append(tasks, task)
	}
	sort.Strings(tasks)
	landed := func(sha string) bool {
		for _, ref := range []string{"refs/heads/train-" + proj, base} {
			if proc.ExtRun(proc.ExtCall{Name: "git", Args: []string{"--git-dir", filepath.Dir(state), "merge-base", "--is-ancestor", sha, ref}}).RC == 0 {
				return true
			}
		}
		return false
	}
	for _, task := range tasks {
		f := tries[task]
		t, err := time.Parse(time.RFC3339, f[0])
		if age := now.Sub(t); err == nil && age >= strandedAfter && age <= strandedUntil && !landed(f[3]) {
			out = append(out, fmt.Sprintf("APPROVED, NOT ON TRAIN %s@%.7s (%s ago) — run `hw train add %s %s`", task, f[3], trainAge(age), proj, task))
		}
	}
	return out
}

// trainNotes are the lines naming a train's held, failed, dead or stranded state, without any prefix, in that order.
func trainNotes(state, proj, base string, now time.Time) []string {
	var out []string
	if h, held := readTrainHold(state + "/" + proj + ".held"); held {
		since := fmt.Sprintf("HELD since %s (%s ago)", h.at.UTC().Format(time.RFC3339), trainAge(now.Sub(h.at)))
		switch {
		case h.manual:
			out = append(out, fmt.Sprintf("MANUAL HOLD, %s old — auto-land adds without pushing until %s/%s.held is removed", trainAge(now.Sub(h.at)), state, proj))
		case h.tree != "":
			out = append(out, fmt.Sprintf("%s — a push ended red; auto-land does not push that same tree again (a green `hw train push %s` clears it)", since, proj))
		default:
			out = append(out, fmt.Sprintf("%s — a push ended red; auto-land adds without pushing until a green `hw train push %s`", since, proj))
		}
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
	return append(out, strandedAdds(state, proj, base, now)...)
}

// trainHold is <lane>.held. A push writes "<RFC3339> <commit> [tree=<tree>] <why>"; anything else a person wrote (manual), and its
// time is the file's.
type trainHold struct {
	at     time.Time
	tree   string // the tree that went red, empty when the hold stops every tree
	manual bool
}

func readTrainHold(path string) (h trainHold, held bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return h, false
	}
	f := strings.Fields(string(b))
	if len(f) >= 2 && len(f[1]) == 40 {
		if h.at, err = time.Parse(time.RFC3339, f[0]); err == nil {
			if len(f) > 2 {
				if t, ok := strings.CutPrefix(f[2], "tree="); ok {
					h.tree = t
				}
			}
			return h, true
		}
	}
	h.manual = true
	if st, err := os.Stat(path); err == nil {
		h.at = st.ModTime()
	}
	return h, true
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

// trainBase is the ref a lane's train lands on.
func (a *app) trainBase(lane string) string {
	return a.c.T.Get(lane, "base_ref_prefix") + a.c.T.Get(lane, "base")
}

// trainsQuiet is `hw status`'s line per train lane (a lane whose checkout is brain) with such a line; silent otherwise.
func (a *app) trainsQuiet(only string) int {
	gd := a.c.Brain + "/.git"
	if !isDir(gd) { // a brain that is itself a linked worktree: its common dir is not ours to guess
		return 0
	}
	first := true
	for _, lane := range a.c.T.Names {
		if only != "" && lane != only {
			continue
		}
		co := a.c.Checkout(lane)
		if co == "" || trainPhys(co) != trainPhys(a.c.Brain) {
			continue
		}
		for _, l := range trainNotes(gd+"/hw-train", lane, a.trainBase(lane), time.Now()) {
			if first {
				a.Printf("\n")
				first = false
			}
			a.Warn("train " + lane + ": " + l)
		}
	}
	return 0
}
