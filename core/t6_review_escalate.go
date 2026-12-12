package main

// review-lean: fix rounds are capped at reviewFixRoundCap. The review that answers the last fix round and still says changes-needed
// does not lead to another fix: `hw chaining-lease-verdict` (run on every delivered review) writes an escalation, and `hw status`
// prints it, naming the blockers still open, until the brainer rules one of two ways: land as is with follow-ups (`hw done
// --accept-review`), or a fix that names one cause, whose review is dispatched past the cap with `hw review --lift-cap "<the cause>"`.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// reviewEscalatedDir holds one marker per escalated build, <lane>.<task>: the review.md that escalated it, then the line status prints.
func (a *app) reviewEscalatedDir() string {
	return nextOr(a.c.work, a.c.home+"/work") + "/.hw-review-escalated"
}

// reviewEscalate writes the escalation of lane:task when review (its review.md, which says changes-needed) used the last review the cap
// allows; "" when it did not, else what it wrote, or why it could not.
func (a *app) reviewEscalate(lane, task, review string) string {
	rounds := a.reviewRoundsOf(&reviewPlan{lane: lane, task: task})
	if rounds < reviewRoundCap {
		return ""
	}
	open := strings.Join(reviewBlockerRows(review), "; ")
	if open == "" {
		open = "read " + review
	}
	line := "ESCALATED " + lane + ":" + task + ": review " + strconv.Itoa(rounds) + " is still changes-needed after " + strconv.Itoa(reviewFixRoundCap) +
		" fix rounds, so no fix round follows. Open blockers: " + open + ". Rule one: land as is with a follow-up for each (`hw done " + lane + " " + task +
		" --accept-review \"<why>\"`), or a fix that names one cause (its review: `hw review " + lane + " " + task + " --lift-cap \"<the cause>\"`)."
	dir := a.reviewEscalatedDir()
	err := os.MkdirAll(dir, 0o777)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, lane+"."+task), []byte(review+"\n"+line+"\n"), 0o666)
	}
	if err != nil {
		return "could not write the escalation of " + lane + ":" + task + " (" + err.Error() + "): " + line
	}
	return line
}

// reviewEscalatedQuiet is `hw status`'s escalation lines. A marker whose build is gone, was reviewed again since, or was accepted by a
// brainer has been ruled on: it is removed and prints nothing.
func (a *app) reviewEscalatedQuiet() int {
	dir := a.reviewEscalatedDir()
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		lane, task, ok := strings.Cut(e.Name(), ".")
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if !ok || err != nil {
			continue
		}
		review, line, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
		wt := a.workTree(lane, task)
		d, found := a.reviewPriorOf(lane, wt)
		if !isDir(wt) || !found || d.review != review || receiptValues(a.reviewRunDir(wt), "review_accepted") != nil {
			os.Remove(filepath.Join(dir, e.Name()))
			continue
		}
		a.warn(line)
	}
	return 0
}
