package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"hwcore/invokers"

	"hwcore/internal/jsonval"
	"hwcore/internal/lanes"
)

const assignmentApprovedReviews = "approved-reviews"

type assignmentReviewApproval struct {
	invokers.AssignmentReviewVerdict
	linked bool
}

type assignmentReviewEvidence map[string]assignmentReviewApproval

func assignmentSameReviewHead(a, b string) bool {
	return reviewSameSHA(a, b) || reviewSameSHA(b, a)
}

// Historical manual review reports are confirmed by the Owed record, not by
// an arbitrary review.md in a worktree. Bind that record to the review brief
// and the head in the verdict. New reports keep both verdicts in the existing
// confirmed-report journal, so reaping a worktree cannot lose or revive one.
func assignmentReviewVerdicts(brain, lane string, g func(string) string) assignmentReviewEvidence {
	t := assignmentTable(brain, g)
	if t.Get(lane, "turn_close") != "enforce" {
		return nil
	}
	latest := assignmentReviewEvidence{}
	remember := func(r invokers.AssignmentReviewVerdict) {
		// A negative verdict is neither an obligation nor authority to retire one.
		if r.Verdict == "approve" {
			latest[r.Task] = assignmentReviewApproval{AssignmentReviewVerdict: newestApproval(latest[r.Task].AssignmentReviewVerdict, r)}
		}
	}
	invokers.AssignmentReviewReports(brain, lane, remember)
	ledger, _ := os.ReadFile(filepath.Join(brain, lane, "ledger.md"))
	c := &lanes.Ctx{T: t, Brain: brain, Work: orDefaultStr(g("WORK"), t.Work), Getenv: g}
	owed := false
	for _, line := range strings.Split(string(ledger), "\n") {
		if strings.HasPrefix(line, "## ") {
			owed = line == "## Owed"
		}
		entry, ok := strings.CutPrefix(line, "- act on "+lane+":")
		if !owed || !ok {
			continue
		}
		reviewer, rest, found := strings.Cut(entry, " ")
		if !found || !assignmentID.MatchString(reviewer) || !strings.Contains(rest, " task:"+reviewer+" ") {
			continue
		}
		brief := filepath.Join(brain, lane, "briefs", reviewer+".md")
		if nextFmValue("kind", brief) != "review" {
			continue
		}
		of := nextFmValue("review_of", brief)
		for _, wt := range []string{c.LanePath(lane, "worktree", reviewer), filepath.Join(c.Work, lane, reviewer)} {
			if wt == "" {
				continue
			}
			path := filepath.Join(wt, ".artifacts", "review.md")
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			verdict, head, _ := reviewVerdictOf(string(raw))
			// The final verdict file predates its Owed entry. Compare verdict
			// times, not task names or head SHAs, across legacy and journal data.
			if r, bound := invokers.ParseAssignmentReview(lane, of, verdict, info.ModTime()); bound &&
				assignmentSameReviewHead(head, r.Head) {
				if len(head) > len(r.Head) {
					r.Head = head
				}
				remember(r)
			}
			break // the configured worktree, when present, owns this artifact
		}
	}
	if len(latest) != 0 {
		assignmentLinkDeliveredReviews(c, lane, latest)
	}
	return latest
}

// The date orders generations; an older spelling can still supply the full
// object name of the same generation.
func newestApproval(old, next invokers.AssignmentReviewVerdict) invokers.AssignmentReviewVerdict {
	if !next.NewerThan(old) {
		old, next = next, old
	}
	if len(old.Head) > len(next.Head) && assignmentSameReviewHead(old.Head, next.Head) {
		next.Head = old.Head
	}
	return next
}

// Materialize approved reviews in the same book and under the same lock as
// regular reservations. A final item retains its review identity so rereading
// a report cannot undo a dispatch or revocation. No timer or wake is armed.
func assignmentReconcileReviews(b assignmentBook, verdicts assignmentReviewEvidence) bool {
	if len(verdicts) == 0 {
		return false
	}
	explicit := map[string]bool{}
	for id, a := range b {
		if id == assignmentApprovedReviews {
			continue
		}
		for _, i := range a.Items {
			if i.Next != "" {
				explicit[i.Reference] = true
			}
			if r := i.Reservation; r != nil {
				explicit[r.Build] = true
			}
		}
	}
	a := b[assignmentApprovedReviews]
	dirty := false
	for task, evidence := range verdicts {
		r := evidence.AssignmentReviewVerdict
		if a == nil {
			a = &assignment{Scope: assignmentGoal, Items: map[string]*assignmentItem{}}
			b[assignmentApprovedReviews] = a
		}
		old := a.Items[task]
		if old != nil && old.Review != nil {
			if old.Review.Verdict == r.Verdict && assignmentSameReviewHead(r.Head, old.Review.Head) {
				// A later scan can find admission for an already-materialized approval.
				if evidence.linked && !r.At.Before(old.Review.At) && old.Reservation != nil {
					old.Reservation = nil
					delete(a.Escalated, task)
					a.move(old, "done")
					dirty = true
				}
				if r = newestApproval(*old.Review, r); r != *old.Review {
					old.Review, dirty = &r, true // same commit: don't rearm if discharged
				}
				continue
			}
			if old.Review.Verdict == "approve" && !r.NewerThan(*old.Review) {
				continue
			}
		}
		i := &assignmentItem{State: "done", Reference: task, Review: &r}
		if !evidence.linked && !explicit[task] {
			i.State, i.Reservation = "pending", &assignmentReservation{Ready: true}
			a.Closed = false
		}
		delete(a.Escalated, task) // a mark belongs to the replaced generation
		a.Items[task] = i
		a.Epoch++
		dirty = true
	}
	return dirty
}

// Only the dispatch ledger's admitted rows count, never a staged assignment
// or receipt alone. The latter can already exist when the target disappears.
// The executor's subsequent report (including BLOCKED) is not a release gate.
func assignmentLinkDeliveredReviews(c *lanes.Ctx, lane string, approvals assignmentReviewEvidence) {
	rows := assignmentDispatchRows(lane, c.Work, c.Getenv)
	checkout := c.Checkout(lane)
	for _, row := range rows {
		get := func(key string) string { return ledgerGet(row, key).S }
		if delivered := ledgerGet(row, "delivered"); delivered.Kind != jsonval.VBool || !delivered.B || get("lane") != lane || !RunIDPattern.MatchString(get("run")) {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, get("ts"))
		if err != nil {
			continue
		}
		later := false
		for _, a := range approvals {
			later = later || !a.linked && at.After(a.At)
		}
		if !later {
			continue
		}
		seq, dir := ledgerSeq(row).S, get("rundir")
		if !assignmentPositiveSeq(seq) {
			continue
		}
		var receipt string
		if filepath.IsAbs(dir) && filepath.Base(dir) == get("run") {
			path := filepath.Join(dir, "receipt.jsonl")
			if isFile(path) {
				receipt = path
			}
		}
		// Read the dispatched brief (not a subsequently edited version). A review
		// re-dispatch cannot count as acting on an approval it is meant to judge.
		fm, known := assignmentDispatchedFrontmatter(c.Brain, get("brief"), get("brief_sha"))
		if kind := nextFmValueOf("kind", fm); kind == "review" || lastLineReceipt(receipt, "review_of_t"+seq) != "" {
			continue
		}
		if !known && receipt == "" {
			continue
		}
		base := ""
		if seq == "1" { // hw next's ledger base is the lane default, not this task's checkout
			base = get("base")
			if !shaBase.MatchString(base) {
				base = lastLineReceipt(receipt, "review_base")
				if !shaBase.MatchString(base) {
					base = lastLineReceipt(receipt, "base")
				}
			}
		}
		next := strings.Fields(nextFmValueOf("next", fm))
		nextTask := ""
		if len(next) == 2 && next[0] != "none" && next[0] != get("task") {
			if order, ok := strings.CutPrefix(next[1], "order:"); ok && validReservationRef(order) {
				nextTask = next[0]
			}
		}
		taskBase := reviewTaskBase(nextFmValueOf("base", fm))
		parent := nextFmValueOf("round_of", fm)
		for task, a := range approvals {
			if !a.linked && at.After(a.At) && (task == taskBase || task == parent || task == nextTask || assignmentBaseIncludes(checkout, a.Head, base)) {
				a.linked = true
				approvals[task] = a
			}
		}
	}
}

func assignmentDispatchRows(lane, work string, g func(string) string) []*jsonval.Jval {
	dir := orDefaultStr(g("HW_LEDGER_DIR"), filepath.Join(orDefaultStr(work, filepath.Join(g("HOME"), "work")), ".hw-ledger"))
	rows, _, _ := ledgerRecs(filepath.Join(dir, lane+".jsonl"))
	return rows
}

// Admission belongs to the generation occupying the reserved slot, not to a staged item or its receipt.
func assignmentEscalationAdmissions(brain, lane string, b assignmentBook, g func(string) string) map[[3]string]bool {
	var candidates map[[3]string]bool
	for id, a := range b {
		if id == assignmentApprovedReviews {
			continue // uses the approved-head lineage reconciler
		}
		for key, e := range a.Escalated {
			if i := a.Items[key]; i != nil && i.Reservation == nil && i.Reference == e.Reference && RunIDPattern.MatchString(i.Run) {
				if candidates == nil {
					candidates = make(map[[3]string]bool)
				}
				candidates[[3]string{i.Run, orDefaultStr(i.Seq, "1"), i.Task}] = false
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	work := orDefaultStr(g("WORK"), assignmentTable(brain, g).Work)
	for _, row := range assignmentDispatchRows(lane, work, g) {
		if delivered := ledgerGet(row, "delivered"); delivered.Kind == jsonval.VBool && delivered.B && ledgerGet(row, "lane").S == lane {
			key := [3]string{ledgerGet(row, "run").S, ledgerSeq(row).S, ledgerGet(row, "task").S}
			if _, staged := candidates[key]; staged {
				candidates[key] = true
			}
		}
	}
	return candidates
}

func lastLineReceipt(path, key string) string {
	if path == "" {
		return ""
	}
	v, _ := doneReceiptLast(path, key)
	return v
}

func assignmentDispatchedFrontmatter(brain, path, sha string) ([]string, bool) {
	if path == "" {
		return nil, true // a text-only dispatch
	}
	if len(sha) != 40 || !shaBase.MatchString(sha) {
		return nil, false
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		if data, err := os.ReadFile(path); err == nil {
			if digest, ok := assignmentEvidenceGit(brain, data, "hash-object", "--stdin"); ok && strings.TrimSpace(string(digest)) == sha {
				return nextFmLinesOf(data), true
			}
		}
	}
	data, ok := assignmentEvidenceGit(brain, nil, "cat-file", "blob", sha)
	return nextFmLinesOf(data), ok
}

// Disambiguate object names explicitly: revision lookup would accept a branch
// called abcdef1 even if no commit with that prefix exists.
func assignmentCommitName(checkout, head string) string {
	if !shaBase.MatchString(head) {
		return ""
	}
	if len(head) == 40 {
		return head
	}
	out, _ := assignmentEvidenceGit(checkout, nil, "rev-parse", "--disambiguate="+head)
	commit := ""
	for _, oid := range strings.Fields(string(out)) {
		kind, ok := assignmentEvidenceGit(checkout, nil, "cat-file", "-t", oid)
		if !ok {
			return ""
		}
		if strings.TrimSpace(string(kind)) == "commit" {
			if commit != "" {
				return ""
			}
			commit = oid
		}
	}
	return commit
}

func assignmentBaseIncludes(checkout, approved, base string) bool {
	approved, base = assignmentCommitName(checkout, approved), assignmentCommitName(checkout, base)
	if approved == "" || base == "" {
		return false
	}
	if base == approved {
		return true // identical recorded object names need no surviving worktree
	}
	_, ok := assignmentEvidenceGit(checkout, nil, "merge-base", "--is-ancestor", approved, base)
	return ok
}

func assignmentEvidenceGit(dir string, stdin []byte, args ...string) ([]byte, bool) {
	if dir == "" {
		return nil, false
	}
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_ALLOW_PROTOCOL=")
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.Output()
	return out, err == nil
}

func (r assignmentReservation) buildRun() invokers.ReservationBuild {
	return invokers.ReservationBuild{Task: r.Build, Dir: r.BuildDir, Seq: orDefaultStr(r.BuildSeq, "1")}
}

func assignmentApprovals(brain, lane string, b assignmentBook) map[invokers.ReservationBuild]bool {
	for _, a := range b {
		for _, i := range a.Items {
			if !a.Closed && i.State == "pending" && i.Reservation != nil && !i.Reservation.Ready {
				return invokers.AssignmentReportDue(brain, lane)
			}
		}
	}
	return nil
}
