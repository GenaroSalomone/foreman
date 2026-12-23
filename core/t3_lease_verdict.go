package main

// hw chaining-lease-verdict <review rundir> (an internal verb of done-invoker and of the outbox flush): the review's verdict ends
// the DEFAULT lease of the build it judged. A build that owes the independent review is launched with a 4 h lease nobody chose
// (`keepPaneDefault`, receipt lease_origin=review-default); the verdict says how long it still needs its pane:
//
//	approve         the builder is done: its lease expires now, through the same `hw chaining-lease-expire` its timer runs.
//	changes-needed  one fix round follows (`hw next` re-tasks it): the lease is re-armed to leaseRearmSeconds from the verdict,
//	                through `hw chaining-lease-start`, so the old 4 h timer finds another token and does nothing. The review that
//	                answers the last fix round the cap allows escalates to the brainer instead (reviewEscalate), whatever the lease.
//
// A lease chosen by `--keep-pane <duration>`, a lease no longer live and a review.md with no readable verdict are left as they are.
// A failure here is a warning on the reviewer's report: the verb exits 0, a report is never refused for it.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// leaseRearmSeconds is what a changes-needed verdict leaves the builder: `hw next` came 0.4 min (p50) after the verdict and 93% of
// the time within 60 min (setup/pane-lifecycle-advisor, 14 days to 2026-12-07, .hw-ledger/*.jsonl); the 4 h default idled the rest.
const leaseRearmSeconds = 3600

func (t *t3) leaseVerdict() int {
	if len(t.args) != 1 {
		t.die("internal chaining-lease verdict needs the review run's directory")
	}
	if w := t.leaseByVerdict(t.args[0]); w != "" {
		t.warn(w)
	}
	return 0
}

// leaseByVerdict applies the verdict of the review run in rundir to the lease of the build it judged; "" is nothing to say,
// otherwise the warning.
func (t *t3) leaseByVerdict(rundir string) string {
	lane, task, ok := reviewedBuild(rundir)
	if !ok {
		return ""
	}
	artifacts := reviewArtifactsOfRun(rundir)
	if artifacts == "" {
		return ""
	}
	text, err := os.ReadFile(artifacts + "/review.md")
	if err != nil {
		return ""
	}
	verdict, _, ok := reviewVerdictOf(string(text))
	if !ok {
		return ""
	}
	escalated := ""
	if verdict == "changes-needed" {
		escalated = t.reviewEscalate(lane, task, artifacts+"/review.md")
	}
	return strings.TrimSpace(escalated + "\n" + t.leaseOf(lane, task, verdict))
}

// reviewedBuild is the build a review run judges, from its receipt's review_of_t<seq> (<lane>:<task>@<sha>); only a review
// run has one.
func reviewedBuild(rundir string) (lane, task string, ok bool) {
	of := lastLine(receiptValues(rundir, "review_of_t"+mkTaskSeq(rundir)))
	return strings.Cut(strings.SplitN(of, "@", 2)[0], ":")
}

// leaseOf ends (approve) or shortens (changes-needed) the default lease of lane:task; "" is nothing to say, otherwise the warning.
func (t *t3) leaseOf(lane, task, verdict string) string {
	wt := t.workTree(lane, task)
	brd := t.reviewRunDir(wt) // the build's newest run
	if brd == "" || lastLine(receiptValues(brd, "lease_origin")) != "review-default" {
		return "" // not found, or a lease the dispatch's --keep-pane chose: the time it was given stands
	}
	bseq := nextCurrentTask(brd)
	if nextLeaseEligibility(brd, bseq) != "live" {
		return ""
	}
	hw := t.binDir() + "/hw"
	switch verdict {
	case "approve":
		if out, err := exec.Command(hw, "chaining-lease", "expire", brd, t3LeaseField(brd, "token"), bseq).CombinedOutput(); err != nil {
			return "the review approved " + lane + ":" + task + ", but its lease could not be expired (" + err.Error() + "): " + strings.TrimSpace(string(out))
		}
	case "changes-needed":
		cmd := exec.Command(hw, "chaining-lease", "start")
		cmd.Env = append(os.Environ(), "HW_WORKDIR="+wt, "HW_RUN="+filepath.Base(brd),
			"HW_CHAINING_LEASE_SECONDS="+strconv.Itoa(leaseRearmSeconds), "HW_CHAINING_LEASE_REASON="+t3LeaseField(brd, "reason"),
			"HW_CHAINING_LEASE_HOLDER="+t3LeaseField(brd, "holder"))
		if by := t3LeaseField(brd, "by"); by != "" && by != "unknown" { // the lease keeps the pane that holds it, not the reviewer's
			cmd.Env = append(cmd.Env, "HERDR_PANE_ID="+by, "HC_TERMINAL_ID="+by)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			return "the review asked for changes to " + lane + ":" + task + ", but its lease could not be re-armed (" + err.Error() + "): " + strings.TrimSpace(string(out))
		}
	}
	return ""
}
