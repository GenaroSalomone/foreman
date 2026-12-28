package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"hwcore/invokers"
)

const workLeaseTime = time.Minute

type workEvidence struct {
	Due     map[invokers.ReservationBuild]bool
	Reviews map[string]invokers.AssignmentReviewVerdict
	// Installed maps an awaited install event to the installed commit that has it.
	Installed map[string]string
}

func readWorkEvidence(brain, lane string) workEvidence {
	e := workEvidence{invokers.AssignmentReportDue(brain, lane), map[string]invokers.AssignmentReviewVerdict{}, installedEvents(brain, lane)}
	invokers.AssignmentReviewReports(brain, lane, func(r invokers.AssignmentReviewVerdict) {
		if r.Verdict == "approve" && r.NewerThan(e.Reviews[r.Task]) {
			e.Reviews[r.Task] = r
		}
	})
	return e
}

// Approval is a durable existing report about the exact build generation,
// not a turn declaration. Update it before applying the selection predicate.
func (b *obligationBook) applyEvidence(e workEvidence) bool {
	changed := false
	for _, s := range b.Steps {
		if p := s.Dependency; s.State == workPending && p != nil && p.Proof == "" && e.Due[p.Build] {
			p.Proof = "confirmed approval of build " + p.Build.Task + " at " + p.Build.Dir + "/t" + p.Build.Seq
			s.Version++
			s.Claim = nil
			changed = true
		}
	}
	for task, review := range e.Reviews {
		duplicate := false
		for _, s := range b.Steps {
			if p := s.Dependency; p != nil {
				if p.Build.Task == task || p.Review != nil && p.Review.Task == task && (assignmentSameReviewHead(review.Head, p.Review.Head) || !review.NewerThan(*p.Review)) {
					duplicate = true
					break
				}
			}
		}
		if duplicate {
			continue
		}
		for _, s := range b.Steps {
			if p := s.Dependency; s.State == workPending && s.Attempt == "" && p != nil && p.Review != nil && p.Review.Task == task {
				s.resolve("dropped", "review superseded by newer confirmed head "+review.Head)
			}
		}
		id := "approved-reviews/" + task + "-" + review.Head
		if b.Steps[id] == nil {
			proof := "approved review " + review.Head
			b.Steps[id] = &workStep{Kind: workDispatch, State: workPending, Version: 1, Task: task, Evidence: proof,
				Dependency: &workDependency{Review: &review, Proof: proof}}
			changed = true
		}
	}
	return changed
}

func (b *obligationBook) workWakeText(lane, id, action, token string, s *workStep) string {
	text := fmt.Sprintf("Authorized work %s at version %d (%s); claim %s. Evidence: %s.", id, s.Version, action, token, s.Evidence)
	if s.Task != "" {
		text += " Brief: " + s.Task + "."
	}
	if s.Attempt != "" {
		text += " Attempt: " + s.Attempt + "."
		if a := b.Attempts[s.Attempt]; action == workEvaluate && a != nil {
			if a.Report != nil {
				text += " Authenticated report: " + a.Report.Status + " " + a.Report.Digest + "."
			} else if a.Verification != "" {
				text += " Verified diagnostic: " + a.Verification + "."
			} else {
				text += " Inherited accepted report evidence is recorded; it is not a new delivery receipt."
			}
			if g := b.Goals[s.Goal]; g != nil && g.Criterion != nil {
				text += " Check the authenticated report against this goal criterion and record the evidence: " + g.Criterion.Text + "."
			}
		}
	}
	var command string
	switch action {
	case workDefine:
		command = fmt.Sprintf("Use `ledger work criterion %s %d '<verifiable acceptance text>' %s`.", id, s.Version, token)
	case workVerify:
		command = fmt.Sprintf("Inspect the exact attempt; record findings with `ledger work verify %s %d '<evidence>' %s`. Do not resend.", id, s.Version, token)
	case workDispatch:
		if s.approvedWithoutGoal() {
			command = fmt.Sprintf("This build is finished and approved: do not launch it again. If a next build starts from it, launch that one with `hw %s <next-brief-slug> --work-claim %s:%d:%s`. If you integrated it or nothing else is due, close the step with `ledger work decide %s %d '{\"Evidence\":\"<what was done with it>\",\"Token\":\"%s\"}'`.", lane, id, s.Version, token, id, s.Version, token)
			break
		}
		command = fmt.Sprintf("Launch the named brief with `hw %s <brief-slug> --work-claim %s:%d:%s`. If admission is uncertain, leave the reservation in place; do not resend.", lane, id, s.Version, token)
		command += fmt.Sprintf(" If a toolchain install is still pending, park it with `ledger work wait %s %d installed:<full-commit> <evidence> %s`; the cycle checks the local install receipt and reopens it automatically.", id, s.Version, token)
	case workDecide, workEvaluate:
		if s.Finding != nil {
			command = fmt.Sprintf("Use `ledger work decide %s %d '<JSON with Evidence and Token=%s>'`: Plan holds Owner, Target and Criterion; after assignment supply closing Evidence. Or use ledger work revoke with the current order and a reason.", id, s.Version, token)
			break
		}
		command = fmt.Sprintf("Use `ledger work decide %s %d '<JSON decision with Evidence and Token=%s>'`. To park the step, give WaitUntil in RFC3339.", id, s.Version, token)
	}
	return text + " " + command + " A turn declaration records no effect."
}

func workInstallExpectation(event string) bool {
	commit, ok := strings.CutPrefix(event, "installed:")
	return ok && len(commit) == 40 && shaBase.MatchString(commit)
}

// installedEvents asks git, so it runs before the book lock is taken.
func installedEvents(brain, lane string) map[string]string {
	b, err := readWorkBook(brain, lane)
	if err != nil {
		return nil
	}
	var installed struct{ Commit string }
	var checked bool
	events := map[string]string{}
	for _, s := range b.Steps {
		if s.State != workPending || s.Kind != workDispatch || !workInstallExpectation(s.WaitEvent) {
			continue
		}
		if events[s.WaitEvent] != "" {
			continue
		}
		if !checked {
			checked = true
			binary := filepath.Join(brain, "core", "dist", runtime.GOOS+"-"+runtime.GOARCH, "hw-core")
			info, err := os.Stat(binary)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				return nil
			}
			raw, err := os.ReadFile(filepath.Join(brain, ".brain-install.json"))
			if err != nil || json.Unmarshal(raw, &installed) != nil || len(installed.Commit) != 40 || !shaBase.MatchString(installed.Commit) {
				return nil
			}
		}
		if assignmentBaseIncludes(brain, strings.TrimPrefix(s.WaitEvent, "installed:"), installed.Commit) {
			events[s.WaitEvent] = installed.Commit
		}
	}
	return events
}

func (b *obligationBook) observeDispatchEvents(installed map[string]string) bool {
	changed := false
	for _, s := range b.Steps {
		if commit := installed[s.WaitEvent]; commit != "" && s.State == workPending && s.Kind == workDispatch {
			s.Evidence = "local .brain-install.json records installed commit " + commit + "; required " + s.WaitEvent
			s.WaitEvent = ""
			s.Version++
			changed = true
		}
	}
	return changed
}

type workAuthorityWait struct {
	ID                             string
	Version                        uint64
	Category, Action, Scope, Order string
}

func (b *obligationBook) authorityWait(orders turnOrders, a *turnCloseAnswer) bool {
	var waiting []workAuthorityWait
	for id, s := range b.Steps {
		if s.State != workPending {
			continue
		}
		r := s.Requirement
		if r.covered(orders) || !r.valid() {
			waiting = nil // a local path is still pending, even if leased or waiting
			break
		}
		waiting = append(waiting, workAuthorityWait{id, s.Version, r.Category, r.Action, r.Scope,
			"authorize:" + r.Category + ":" + r.Scope + ":" + assignmentDigest(r.Action)})
	}
	sort.Slice(waiting, func(i, j int) bool { return waiting[i].ID < waiting[j].ID })
	a.AwaitingAuthority = waiting
	var key string
	if len(waiting) != 0 {
		var details []string
		for _, w := range waiting {
			details = append(details, fmt.Sprintf("%s v%d (%s, %s): %s — order %s", w.ID, w.Version, w.Category, w.Scope, w.Action, w.Order))
		}
		message := "Operator authorization required: " + strings.Join(details, "; ") + ". Nothing was authorized or dispatched."
		key = assignmentDigest(message)
		if key != b.AuthorityEpisode || !b.AuthorityShown {
			a.Notice, a.SystemMessage, a.NoticeAck = message, message, "authority-"+key
		}
	}
	if b.AuthorityEpisode != key {
		b.AuthorityEpisode, b.AuthorityShown = key, false
		return true
	}
	return false
}

func acknowledgeAuthority(brain, lane string, now time.Time, keys []string) error {
	for _, key := range keys {
		if !strings.HasPrefix(key, "authority-") {
			continue
		}
		return obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
			orders, err := obligationOrders(brain, lane, now)
			if err != nil {
				return false, err
			}
			var current turnCloseAnswer
			changed := b.authorityWait(orders, &current)
			if current.NoticeAck == key {
				b.AuthorityShown = true
				return true, nil
			}
			return changed, nil
		})
	}
	return nil
}

// Both Stop consumers and the idle timer ask this same question under the
// book lock. A live earlier claim can be recovered by its owner, but cannot
// grant another worker the same action. Prose, declarations and journal
// writes alone do not advance a step's version.
func obligationCycle(brain, lane, owner string, now time.Time, idle bool) (turnCloseAnswer, error) {
	answer := turnCloseAnswer{TurnClose: "settled", Work: true}
	evidence := readWorkEvidence(brain, lane)
	err := obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		orders, err := obligationOrders(brain, lane, now)
		if err != nil {
			return false, err
		}
		recovered := b.reconcileProofs(brain, lane)
		changed := b.applyEvidence(evidence) || recovered
		changed = b.observeDispatchEvents(evidence.Installed) || changed
		changed = b.authorityWait(orders, &answer) || changed
		offer := func(id, action, token string, s *workStep) {
			text := b.workWakeText(lane, id, action, token, s)
			answer.TurnClose, answer.Decision, answer.Reason = "ask", "block", text
			answer.Wakes = map[string]string{token: text}
		}
		for id, s := range b.Steps {
			if s.Claim == nil || s.Claim.Owner != owner || s.Claim.Version != s.Version {
				continue
			}
			if idle && s.liveClaim(now) {
				if action := b.action(s, orders, now); action != "" {
					offer(id, action, s.Claim.Token, s)
					return changed, nil
				}
				continue
			}
			if idle {
				continue // expired claims may be replaced by selecting the queue
			}
			s.Claim = nil
			changed = true
			if s.Retry == nil || s.Retry.Version != s.Version {
				s.Retry = &workRetry{Version: s.Version}
			}
			s.Retry.Attempts++
			if s.Retry.Attempts >= 2 {
				delay := min(time.Minute<<min(s.Retry.Attempts-2, 6), time.Hour)
				s.Retry.NotBefore = now.Add(delay)
				if s.Retry.Attempts == 2 {
					answer.Notice = "work " + id + " repeated without verified progress; retry scheduled, obligation stays pending"
				}
			}
		}
		jobs := b.ready(orders, now)
		if len(jobs) == 0 {
			return changed, nil
		}
		job := jobs[0]
		token := fmt.Sprintf("work-%d-%d", b.Revision+1, now.UnixNano())
		claimed, err := b.claim(job.ID, job.Version, owner, token, now, workLeaseTime, orders)
		if err != nil || !claimed {
			return false, errors.New("ready claim changed while the work book was locked")
		}
		offer(job.ID, job.Action, token, b.Steps[job.ID])
		return true, nil
	})
	return answer, err
}

func obligationStop(brain, lane string, now time.Time, guardReason string, g func(string) string) turnCloseAnswer {
	if guardReason != "" {
		// An independent handback refusal must not consume or release debt.
		return turnCloseAnswer{Decision: "block", Reason: guardReason, Work: true}
	}
	recoverWorkHC(brain, lane, now, g)
	answer, err := obligationCycle(brain, lane, assignmentAddress(g), now, false)
	if err != nil {
		return turnCloseAnswer{Work: true, TurnClose: "unavailable", Reason: "obligation check unavailable: " + err.Error()}
	}
	// Claude displays systemMessage directly from Stop; Pi acknowledges only
	// after its adapter actually calls the UI, including the idle recheck.
	if g("HW_PI_PROFILE") == "" && answer.NoticeAck != "" {
		_ = acknowledgeAuthority(brain, lane, now, []string{answer.NoticeAck})
	}
	return answer
}
