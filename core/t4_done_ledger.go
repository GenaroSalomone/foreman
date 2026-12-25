package main

// An `asked: investigate` task that reported done leaves what its brainer owes in the lane ledger (bin/ledger): "act on
// <lane>:<task> — engram #<ids>". It is written by `hw done`, not by a prose rule, so a compaction cannot forget it; it stays
// there, re-injected at every start and compaction, until `bin/ledger done <n>`. A build, or a task that reported blocked,
// adds nothing, and a second `hw done` of the same run adds nothing (the `ledger-owed` marker in the run's task directory).
//
// shortcut: the decision is the session's, taken once at `hw done` from the brief of the task `hw done` names and the LAST
// report in the receipt. A chained session (`hw next`) whose earlier task was an `asked: investigate` that reported done leaves
// no Owed line for it: the receipt keeps only the last report and `hw next` is not handed the previous task's brief, so a
// per-task line (written when each report is recorded) is more than a few lines here. The brainer sees that report anyway.

import (
	"hwcore/internal/runstate"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// An engram id: `engram #N`, or a bare `#` + 4 or more digits. `#3` alone ("step #3", "issue #12") is not one.
var ledgerEngramID = regexp.MustCompile(`engram (#\d+)|(#\d{4,})`)

func (d *doneRun) ledgerOwed(proj, task, rundir string) {
	if rundir == "" {
		return
	}
	a, marker, rc := d.app, runstate.Current(rundir)+"/ledger-owed", rundir+"/receipt.jsonl"
	asked := briefAskedOf(a.reviewBuildBrief(proj, task))
	if asked == "build" { // the build is closed: the Owed lines of its reviews (and its fix rounds') were acted on
		d.ledgerCall(proj, append([]string{"acted"}, reviewNamePrefixes(task)...)...) // bin/ledger names the lines it drops
	}
	if isFile(marker) || asked != "investigate" {
		return
	}
	if st, _ := doneReceiptLast(rc, "report_status"); st != "done" {
		return
	}
	sum, _ := doneReceiptLast(rc, "report_summary")
	ids, seen := []string{}, map[string]bool{}
	for _, m := range ledgerEngramID.FindAllStringSubmatch(sum, -1) {
		id := m[1] + m[2] // one of the two groups matched
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	item := "act on " + proj + ":" + task + " — engram " + strings.Join(ids, ", ")
	if len(ids) == 0 {
		item = "act on " + proj + ":" + task + " — read its report"
	}
	item += " task:" + task
	if !d.ledgerCall(proj, "add", "owed", item) {
		return
	}
	os.WriteFile(marker, nil, 0o666)
	a.info("ledger: owed — " + item)
}

// reviewNamePrefixes are the names, minus the SHA, that the reviews of a build and of its fix rounds (-fix1 … -fix9) get: reviewTaskName cuts
// a long task name, so the review of `ledger-act-on-closes` is `ledger-act-on-clo-review-<sha>`. A cut name can also be another task's stem.
func reviewNamePrefixes(task string) []string {
	const sha = "0000000"
	seen, out := map[string]bool{}, []string{}
	for i := 0; i <= 9; i++ {
		t := task
		if i > 0 {
			t += "-fix" + strconv.Itoa(i)
		}
		for _, n := range []string{reviewTaskName(t, sha), reviewAtTaskName(t, sha)} {
			if p := strings.TrimSuffix(n, sha); !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// ledgerReported marks the lane ledger's `<task> running in <pane>` line (written by the dispatch) with what `hw done` closes: the
// report the receipt holds (` — done <date>`, ` — blocked`), or ` — closed <date>` when the run never reported (a killed or crashed
// executor), so the hook stops telling the brainer about a pane that is gone. bin/ledger marks nothing for a task it has no line for.
func (d *doneRun) ledgerReported(proj, task, rundir string) {
	if rundir == "" || !isDir(d.app.c.brain+"/"+proj) {
		return
	}
	st, _ := doneReceiptLast(rundir+"/receipt.jsonl", "report_status")
	if st != "done" && st != "blocked" {
		st = "closed"
	}
	d.ledgerCall(proj, "report", task, st)
}

// owedInAWeek is the --expires of a tool's Owed line that waits on no task.
func owedInAWeek() string { return time.Now().AddDate(0, 0, 7).Format(time.DateOnly) }

// ledgerCall runs `bin/ledger --lane <proj> <args…>` against this brain; a refusal is a warning naming the command, never a failure.
func (d *doneRun) ledgerCall(proj string, args ...string) bool {
	out, code := doneTool("", append(os.Environ(), "HW_BRAIN_ROOT="+d.app.c.brain), d.binDir+"/ledger", append([]string{"--lane", proj}, args...)...)
	if code != 0 {
		d.app.warn("could not write the " + proj + " ledger (" + strings.TrimSpace(out) + "): `bin/ledger --lane " + proj + " " + strings.Join(args, " ") + "`")
		return false
	}
	for _, l := range strings.Split(out, "\n") { // a write retires old facts for good (or `acted`/`landed` drop lines): the one who triggered it is told, not only the brainer's own add
		if strings.HasPrefix(l, "ledger: retired ") || strings.HasPrefix(l, "ledger: acted: ") || strings.HasPrefix(l, "ledger: landed: ") {
			d.app.info(l)
		}
	}
	return true
}
