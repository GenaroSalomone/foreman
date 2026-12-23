package main

// review-agility: where no reviewer is owed again for code a reviewer already read (setup/briefs/review-agility). `hw review --auto` is the
// call done-invoker makes right after a build's report (`--auto --dry-run` only says what it would do): it decides by the table below
// and `hw done` (t4_done_review.go: reviewCarry) agrees with it. A manual `hw review` (no --auto) always dispatches what the diff
// owes: «if the brainer wants one». Case 3 (the reviewer does not repeat a gate that is green on the head) is reviewGateGreen, in
// t6_review.go's tests slot.

import (
	"strconv"
	"strings"
)

// reviewAutoSmallMax is the largest fix round after an approve (code-only lines since the approved head) that done-invoker does not
// review on its own: ruled by the setup brainer, 2026-12-10. Above it the delta is reviewed as before.
const reviewAutoSmallMax = 40

// reviewSensitive is the short list, in one place, of the paths whose change is never left to a delta or a skip (done-invoker's automatic
// dispatch asks for a full review; the brainer can still close one with --accept-review): guards, hooks, secrets and the vault, credentials
// and auth, what sends outside (channel-send, publish) and the installers. A path matches by a substring of its lowercase name.
var reviewSensitive = []string{reviewGuardsPath, "hooks/", "secret", "vault", "credential", "auth", "channel-send", "channel_send", "publish", "install"}

// reviewSensitiveIn is the first of the files that is in a sensitive zone, "" when none is.
func reviewSensitiveIn(files []string) string {
	for _, f := range files {
		for _, z := range reviewSensitive {
			if strings.Contains(strings.ToLower(f), z) {
				return f
			}
		}
	}
	return ""
}

// reviewAutoSkip is the decision table of done-invoker's automatic dispatch (the setup brainer's ruling, 2026-12-10). It returns skip with
// the note the report tells the brainer, or "" when a reviewer is dispatched:
//
//	no code, and the last review is not changes-needed        skip: nothing is owed (case 4)
//	approve, delta measured, 0 code-only lines                skip: hw done carries the approval, a clean rebase included (case 1)
//	approve, delta of 1..reviewAutoSmallMax lines             skip: the brainer closes it with --accept-review (case 2)
//	approve, a bigger delta                                   skip: the report names `hw review`, which is the brainer's to run
//	changes-needed                                            dispatch: the delta, T..head, with the prior rows
//	no earlier review, or a delta that cannot be measured     dispatch: the full review
//	the delta touches a sensitive zone (reviewSensitive)      dispatch: the full review, whatever the rows above say
//
// A past head (--at) is a benchmark and is never skipped.
func (a *app) reviewAutoSkip(p *reviewPlan) string {
	if p.at || (p.delta != nil && p.delta.unrecorded) { // no receipt links that verdict, so nothing can be carried: a reviewer is owed
		return ""
	}
	d, _ := a.reviewPriorOf(p.lane, p.wt) // no earlier review: an empty verdict
	switch {
	case d.verdict != "approve" || p.delta == nil: // changes-needed re-checks the delta, anything else is the full review
		if p.code == 0 && d.verdict != "changes-needed" {
			return noCodeNote(p)
		}
		return ""
	case p.code == 0:
		return "NOT dispatched: the review approved " + reviewShort(d.v) + " and " + reviewShort(d.v) + ".." + reviewShort(p.head) + " has 0 code-only lines: `hw done " + p.lane + " " + p.task + "` carries the approval and offers the merge (a clean rebase included)"
	case p.code <= reviewAutoSmallMax:
		return "NOT dispatched: a fix round of " + strconv.Itoa(p.code) + " code-only line(s) after the approve at " + reviewShort(d.v) + " (up to " + strconv.Itoa(reviewAutoSmallMax) + " is not reviewed on its own). Read it (`git diff " + reviewShort(p.from) + " " + reviewShort(p.head) + "`), then close it with `hw done " + p.lane + " " + p.task + " --accept-review \"<why>\"`, or run `hw review " + p.lane + " " + p.task + "` if you want one"
	}
	return "NOT dispatched: " + strconv.Itoa(p.code) + " code-only line(s) since the approve at " + reviewShort(d.v) + " (more than " + strconv.Itoa(reviewAutoSmallMax) + " is the brainer's to send): " + a.reviewDeltaCommand(p.lane, p.task, d.rtask, d.v, p.head, p.code)
}

func noCodeNote(p *reviewPlan) string {
	return "no code in the diff (0 code-only lines: only docs, changelog fragments, briefs): no review is owed and `hw done " + p.lane + " " + p.task + "` closes it without --accept-review"
}
