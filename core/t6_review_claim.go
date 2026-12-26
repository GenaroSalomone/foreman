package main

import (
	"os"

	"hwcore/internal/mux"

	"hwcore/internal/jsonval"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

// reviewLockPath is the lock of one reviewer task (a lane, a build and a head), held while an `hw review` dispatches it.
func (a *app) reviewLockPath(lane, rtask string) string {
	return sharedLockDir(a.getenv) + "/hw-review-" + lane + "." + rtask + ".lock"
}

// reviewClaim says, and returns owned, when another `hw review` of this build at this head already owns the round: it is dispatching
// now (its lock), or the build's receipt holds a review_run for this very brief, whether or not its reviewer's worktree
// is still there (a reaped reviewer still owns its round). Nothing is recorded then: a second review_run counts one round twice.
// inFlight is the first of those: the holder is still dispatching, so no reviewer is known to run. release is never nil; a dry run takes no lock.
func (a *app) reviewClaim(p *reviewPlan, dry bool) (release func(), owned, inFlight bool) {
	release = func() {}
	if !dry {
		lock := a.reviewLockPath(p.lane, p.rtask)
		rel, held, err := dispatchTryLock(lock)
		switch {
		case err != nil:
			a.Warn("UNESTABLISHED review lock: " + err.Error() + " — reviewing without it")
		case !held:
			a.Ok(p.lane + ":" + p.rtask + " is being dispatched by " + dispatchLockHolder(lock) + " for " + reviewShort(p.head) + ": this review dispatches and records nothing.")
			return release, true, true
		default:
			release = rel
		}
	}
	for _, r := range runsNewestFirst(p.wt + "/.hw") {
		dir := p.wt + "/.hw/" + r
		if !lanes.Has(receiptValues(dir, "review_run"), p.briefPath) {
			continue
		}
		rtask := reviewerTaskOf(dir)
		ended, unread := a.reviewerEndedUnreported(p.lane, rtask, p.head)
		if ended {
			a.Ok("the reviewer " + rtask + " of " + reviewShort(p.head) + " ended without a report: re-dispatching, same round")
			continue
		}
		if unread != "" {
			a.Warn("whether the reviewer " + rtask + " still runs could not be read (" + unread + "): it keeps its round")
		}
		a.Ok(p.lane + ":" + rtask + " already owns the review of " + p.lane + ":" + p.task + " at " + reviewShort(p.head) + " (review_run " + p.briefPath + "): this review dispatches and records nothing.")
		return release, true, false
	}
	return release, false, false
}

// reviewerEndedUnreported is true when the reviewer's worktree is still there with no review.md of this head and no live terminal
// of it (`hc` answers none, and its pane, if the receipt names one, holds no agent): it ended before it reported, so it owns nothing.
// A re-tasked reviewer's review.md of an older head is no report of this one; head "" takes any review.md as a report. A reaped
// worktree (its report was taken), an unanswered `hc` or a live terminal or pane are not that: they still own the round;
// unread is why its liveness could not be read.
func (a *app) reviewerEndedUnreported(lane, rtask, head string) (ended bool, unread string) {
	if rtask == "" || !isDir(a.workTree(lane, rtask)) {
		return false, ""
	}
	md := a.reviewerArtifactsOf(lane, rtask) + "/review.md"
	if head == "" && isFile(md) {
		return false, ""
	}
	if raw, err := os.ReadFile(md); err == nil {
		if _, sha, ok := reviewVerdictOf(string(raw)); !ok || reviewSameSHA(sha, head) {
			return false, ""
		}
	}
	if pane, _ := a.reviewReviewerPane(lane, rtask); pane != "" && !a.nextHC(pane) { // an app terminal is in hcOwned's list
		rows, why := proc.HerdrRows(proc.HerdrClient{Getenv: a.getenv, Limit: hcReadTimeout}.Read("pane", "list"), "panes")
		switch mux.Find(rows, why == "", func(row any) bool {
			m, _ := row.(jsonval.Jmap)
			return m["pane_id"] == pane && m["agent"] != nil
		}) {
		case mux.Unreadable:
			return false, "herdr pane list " + why
		case mux.Present:
			return false, ""
		}
	}
	addrs, ok := hcOwned(lane, rtask)
	if !ok {
		return false, "hc ls could not answer"
	}
	return len(addrs) == 0, ""
}
