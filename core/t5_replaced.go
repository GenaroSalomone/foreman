package main

// An admitted dispatch of a fix round (roundOf) replaces the panes of its parent's family: every REPORTED run of those
// tasks in the lane, builds and their reviews, closes its pane, with or without a live lease. Nothing else is touched
// (worktree, branch, database, report, receipt), so `hw revive` still works. A close that fails is a warning.

import (
	"hwcore/internal/runstate"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

func (l *lch) closeReplaced() {
	parent := l.roundOf()
	if parent == "" || l.dispatchDry || l.readonly || l.notLaunched {
		return
	}
	quiet := *l.app // the close's own lines say "expired chaining"; one line below names what closed, warnings still print
	quiet.Out = io.Discard
	t := &t3{app: &quiet, fs: newFsx(l.getenv)}
	defer t.fs.flush()
	family := func(task string) string { chain := t.reviewChainOf(l.proj, task); return chain[len(chain)-1] }
	root := family(parent)
	wts := t.laneWorktrees(l.proj)
	tasks := make([]string, 0, len(wts))
	for task := range wts {
		tasks = append(tasks, task)
	}
	sort.Strings(tasks)
	var closed []string
	for _, task := range tasks {
		if task == l.task {
			continue
		}
		run := t.reviewRunDir(wts[task]) // the newest run: an older one's terminal is gone or belongs to it
		if run == "" || !paneReported(run) {
			continue
		}
		judged := task
		if lane, build, ok := reviewedBuild(run); ok {
			if lane != l.proj {
				continue
			}
			judged = build
		}
		if family(judged) == root && t.closeReported(run) {
			closed = append(closed, task)
		}
	}
	if len(closed) > 0 {
		l.Ok("closed the reported pane(s) " + l.task + " replaces (" + parent + "'s family): " + strings.Join(closed, ", "))
	}
}

// laneWorktrees maps task → worktree for every directory of the lane that holds runs: the lane's worktree template and
// work/<lane>/.
func (t *t3) laneWorktrees(lane string) map[string]string {
	found := map[string]string{}
	for _, tmpl := range []string{filepath.Join(t.c.Work, lane, "{task}"), t.c.LanePath(lane, "worktree", "{task}")} {
		prefix, suffix, ok := strings.Cut(tmpl, "{task}")
		if !ok {
			continue
		}
		dirs, _ := filepath.Glob(escapeGlob(prefix) + "*" + escapeGlob(suffix))
		for _, d := range dirs {
			if isDir(d + "/.hw") {
				found[strings.TrimSuffix(strings.TrimPrefix(d, prefix), suffix)] = d
			}
		}
	}
	return found
}

// closeReported closes a reported run's pane when nothing is going on in it; true when a pane that was open is now closed.
func (t *t3) closeReported(run string) bool {
	if !t.paneOpenAndIdle(run) {
		return false
	}
	lock, ok := t.nextLockTake(run) // against a concurrent `hw next`, which re-tasks under the same lock
	if !ok {
		t.Warn("CLOSE FAILED: could not take the run lock of " + run + "; its pane is left open")
		return false
	}
	defer nextLockRelease(lock)
	if !paneReported(run) { // again, under the lock
		return false
	}
	if t.closeRunPane(run) != paneClosed { // the lease and its expiry timer stay: they are what still closes this pane
		t.Warn("CLOSE FAILED: the replaced pane of " + run + " is left open")
		return false
	}
	if nextLeaseEligibility(run, mkTaskSeq(run)) == "live" { // `hw next` refuses an expired lease instead of typing into a closed pane
		t.fs.appendTo(run+"/chaining-lease", []byte("state=expired-cleanup\nexpired_at="+t3IsoNow()+"\ncleanup="+paneClosed+"\n"), 0o666)
		cancelLeaseTimers(run)
	}
	t.runEnded(run, "replaced", "")
	return true
}

// paneReported is: the current task has its report, was not reopened by a ruling, and is not waiting for one.
func paneReported(run string) bool {
	dir := runstate.Current(run)
	return isFile(dir+"/done") && !isFile(dir+"/reopened") && !isFile(dir+"/blocked-waiting") && !t3ReportingLive(dir+"/reporting")
}

// paneOpenAndIdle proves the run's own pane is still there and its agent is not working. Anything it cannot prove is
// "leave it": a herdr id is positional, so a tab is closed only while the run's recorded pane still sits in its worktree.
func (t *t3) paneOpenAndIdle(run string) bool {
	if proj, task, own, isHC := hcRunRecord(run); isHC {
		addrs, ok := hcOwned(proj, task)
		if !ok || !lanes.Has(addrs, own) {
			return false
		}
		for _, a := range addrs {
			info, live := hcAgentGetJSON(a)
			if !live || jqRawOr(info, "", "result", "agent", "agent_status") == "working" {
				return false
			}
		}
		return true
	}
	pane := lastLine(receiptValues(run, "pane"))
	if pane == "" {
		return false
	}
	out, rc := proc.HerdrClient{Getenv: t.getenv}.Capture("agent", "get", pane)
	if rc != 0 {
		return false
	}
	wt := filepath.Dir(filepath.Dir(run))
	return sameDir(jqRawOr(out, "", "result", "agent", "cwd"), wt) && jqRawOr(out, "", "result", "agent", "agent_status") != "working"
}
