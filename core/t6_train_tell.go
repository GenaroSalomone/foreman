package main

// An eject goes back to its executor as their next task (`hw next`, after `hw revive` when its pane is closed), with either the
// conflicting files or the red jobs, failing lines and log.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"hwcore/internal/proc"
)

const trainTellLines = 40 // failing lines in one message, over all the red jobs

// trainFailing is up to max failing lines of job in a runner log: the marked lines of its own stretch (between the previous
// job's `not ok - suite:` line and its own), its last lines when none is marked. The last run of a retried job wins.
func trainFailing(log, job string, max int) []string {
	var stretch, got []string
	for _, l := range strings.Split(log, "\n") {
		if rest, ok := strings.CutPrefix(l, "not ok - suite: setup/"); ok {
			name, _, _ := strings.Cut(rest, " ")
			if basename(name) == job {
				got = stretch
			}
			stretch = nil
			continue
		}
		stretch = append(stretch, l)
	}
	if got == nil {
		got = stretch // no summary line for it: the runner's own end
	}
	var marked []string
	for _, l := range got {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "not ok") || strings.HasPrefix(t, "--- FAIL") || strings.HasPrefix(t, "FAIL") || strings.HasPrefix(t, "panic:") || strings.Contains(t, "_test.go:") {
			marked = append(marked, l)
		}
	}
	if len(marked) == 0 {
		marked = lastNonBlank(strings.Join(got, "\n"), max)
	}
	marked = marked[:min(len(marked), max)]
	for i, l := range marked {
		if cut := cutRunes(l, 300); cut != l {
			marked[i] = cut + "…"
		}
	}
	return marked
}

func (r *trainRun) ejectMessage(h trainHit) string {
	if h.log == "" { // sayEjected only delivers logless conflicts
		files := strings.TrimPrefix(h.jobs[0], "conflict:")
		return fmt.Sprintf("The %s train ejected your task %s: it conflicts with %s.\nConflicting files: %s\nResolve the conflict on your branch, commit, and report with done-invoker.", r.proj, h.task, r.base, files)
	}
	log, _ := os.ReadFile(h.log)
	var b strings.Builder
	fmt.Fprintf(&b, "The %s train ejected your task %s: it is red ALONE on %s.\nRed job(s): %s\nFirst failing lines:\n", r.proj, h.task, r.base, strings.Join(h.jobs, ", "))
	left := trainTellLines
	for i, j := range h.jobs {
		lines := trainFailing(string(log), j, left/(len(h.jobs)-i))
		left -= len(lines)
		fmt.Fprintf(&b, "[%s]\n%s\n", j, strings.Join(lines, "\n"))
	}
	fmt.Fprintf(&b, "Full log: %s\nFix it on your branch, commit, and report with done-invoker.", h.log)
	return b.String()
}

// tellExecutor hands h's red to its executor: `hw next` to its live pane, else `hw revive` (under the dispatch's caps, never
// waiting for them) and then `hw next`. The error says why it was not told.
func (r *trainRun) tellExecutor(h trainHit) error {
	hw := func(args ...string) error {
		cmd := exec.Command(r.hwBin(), args...)
		// brainer verbs: the identity of an executor's run does not come along
		cmd.Env = envWithout(os.Environ(), func(k string) bool { return k == "HW_TASK" || k == "HW_RUN" })
		out, err := cmd.CombinedOutput()
		if err == nil {
			return nil
		}
		why := lastLine([]string{strings.TrimSpace(string(out))})
		if why == "" {
			why = err.Error()
		}
		return fmt.Errorf("hw %s: %s", args[0], why)
	}
	if pane, _ := r.nextLiveExecutor(r.proj, h.task); pane == "" {
		if why, _ := (&dsp{app: r.app, taskKind: "build"}).loadOver(); why != "" {
			return errors.New("its pane is closed and hw revive is refused by the dispatch caps: " + why)
		}
		if err := hw("revive", r.proj, h.task); err != nil {
			return err
		}
	}
	return hw("next", r.proj, h.task, r.ejectMessage(h))
}

// sayEjected tells the task's executor first. A `told` event keeps auto-land's notice (done_land.go) to one line, and an
// `owed` one (tellBrainer) keeps it from saying the same ejection twice.
func (r *trainRun) sayEjected(e trainHit) {
	head := fmt.Sprintf("EJECTED %s (%s) from %s: red job(s) %s", e.task, r.short(e.sha), r.t, strings.Join(e.jobs, ","))
	conflict := len(e.jobs) == 1 && strings.HasPrefix(e.jobs[0], "conflict:")
	if e.log == "" && !conflict {
		r.say("%s — fix it, then hw train add %s %s", head, r.proj, e.task)
		r.tellBrainer(e, errors.New("its rerun left no log to send it"))
		return
	}
	if err := r.tellExecutor(e); err != nil {
		r.say("%s — its executor could NOT be told (%s); fix it, then hw train add %s %s", head, err, r.proj, e.task)
		r.tellBrainer(e, err)
		return
	}
	r.event("told", e.task, e.sha)
	log := ""
	if e.log != "" {
		log = fmt.Sprintf(" (log %s)", e.log)
	}
	r.say("%s — its executor was told%s; nothing for you to do", head, log)
}

// tellBrainer is the one notice of an ejection whose executor was not told: to the brainer's pane when this push knows it, and
// owed in the lane ledger for a closed or unknown one.
func (r *trainRun) tellBrainer(e trainHit, why error) {
	log := ""
	if e.log != "" {
		log = ", log " + e.log
	}
	msg := fmt.Sprintf("%s: %s was ejected from the train (red %s%s) and its executor could NOT be told (%s). Fix it, then `hw train add %s %s`.", r.proj, e.task, strings.Join(e.jobs, ","), log, why, r.proj, e.task)
	sent := false
	if pane := r.getenv("HW_INVOKER_PANE"); pane != "" { // channel-send turns `herdr` into `hc` for an app's address
		sent = proc.ExtRun(proc.ExtCall{Name: filepath.Join(r.binDir(), "channel-send"), Args: []string{"--report", "herdr", pane, "-", msg}}).RC == 0
	}
	owed := proc.ExtRun(proc.ExtCall{Name: r.c.Brain + "/bin/ledger", Args: []string{"--lane", r.proj, "add", "owed", msg + " task:" + e.task}}).RC == 0
	if !sent && !owed { // no `owed` event: auto-land still tells
		r.say("WARNING: nobody was told and the ledger could not be marked: %s", msg)
		return
	}
	r.event("owed", e.task, e.sha)
}
