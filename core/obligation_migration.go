package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Preserve both inputs in place. The proof of a reversible migration is the
// pair of original byte hashes, not a reserialization of the legacy JSON.
// An operator may reverse an unconsumed migration, never erase new work.
func migrateObligations(brain, lane string, now time.Time, reverse bool, g func(string) string) (bool, error) {
	dir := filepath.Join(brain, lane)
	var historical assignmentReviewEvidence
	if !reverse && g != nil && !obligationEnabled(brain, lane) {
		historical = assignmentReviewVerdicts(brain, lane, g)
	}
	changed := false
	err := assignmentFileTxn(brain, lane, obligationFile, true, func(current []byte) ([]byte, error) {
		raw, err := os.ReadFile(filepath.Join(dir, "assignments.json"))
		if err != nil {
			return nil, fmt.Errorf("legacy book: %w", err)
		}
		orders, err := os.ReadFile(filepath.Join(dir, "ledger.md"))
		if err != nil {
			return nil, fmt.Errorf("legacy orders: %w", err)
		}
		bookHash, orderHash := assignmentDigest(string(raw)), assignmentDigest(string(orders))
		if current != nil {
			b, err := decodeObligationBook(current)
			if err != nil {
				return nil, err
			}
			if b.Migration == nil || b.Migration.BookSHA256 != bookHash || b.Migration.OrdersSHA256 != orderHash {
				return nil, errors.New("frozen migration inputs no longer match the original bytes")
			}
			if !reverse {
				return nil, nil
			}
			if b.Revision != 0 {
				return nil, errors.New("cannot discard an obligation book after new events")
			}
			parent, err := os.Open(dir)
			if err != nil {
				return nil, err
			}
			defer parent.Close()
			if err = os.Remove(filepath.Join(dir, obligationFile)); err != nil {
				return nil, err
			}
			changed = true
			return nil, parent.Sync()
		}
		if reverse {
			return nil, nil
		}
		var legacy assignmentBook
		if err := json.Unmarshal(raw, &legacy); err != nil || legacy == nil {
			return nil, errors.New("invalid legacy assignment book")
		}
		// Reconcile a private copy exactly as the legacy reader would. This also
		// retains already-linked approvals and defers to explicit reservations.
		assignmentReconcileReviews(legacy, historical)
		b, err := convertObligations(legacy, now)
		if err != nil {
			return nil, err
		}
		b.Migration.BookSHA256, b.Migration.OrdersSHA256 = bookHash, orderHash
		changed = true
		return json.Marshal(b)
	})
	return changed, err
}

func convertObligations(legacy assignmentBook, now time.Time) (*obligationBook, error) {
	b := newObligationBook()
	b.Migration = &workMigration{Rows: map[string]string{}}
	bindings := map[string]int{}
	for _, a := range legacy {
		if a == nil || a.Scope == "disposition" {
			continue
		}
		for _, i := range a.Items {
			if i != nil && i.Run != "" && i.State != "done" && i.State != "dropped" {
				bindings[i.Run+"/"+orDefaultStr(i.Seq, "1")]++
			}
		}
	}
	for id, a := range legacy {
		if !assignmentID.MatchString(id) || a == nil {
			return nil, fmt.Errorf("invalid legacy assignment %q", id)
		}
		goal := ""
		if a.Scope == assignmentGoal && id != assignmentApprovedReviews {
			goal = id
			g := &workGoal{State: workPending, Evidence: "legacy assignment " + id + " order " + a.Order}
			if a.Closed {
				g.State, g.Resolution = workResolved, &workResolution{Result: "done", Evidence: "historical recorded close (not a new completion)"}
			}
			b.Goals[goal] = g
		}
		for iid, i := range a.Items {
			key := id + "/" + iid
			if !assignmentID.MatchString(iid) || i == nil {
				return nil, fmt.Errorf("invalid legacy item %q", key)
			}
			if a.Scope == "disposition" {
				reason := "retain historical executor disposition; no visible return in this capture"
				if i.Disposition != nil && i.Disposition.Visible && i.State != "done" && i.State != "dropped" {
					reason = "verify the visible executor disposition locally; the capture does not authorize closing its pane"
					b.Steps[key] = &workStep{State: workPending, Kind: workDecide, Version: 1, Task: i.Task, Evidence: reason + ": " + i.Run}
				}
				b.Migration.Rows[key] = reason
				continue
			}
			s := &workStep{Goal: goal, State: workPending, Version: 1, Kind: workDecide, Task: orDefaultStr(i.Reference, i.Task)}
			b.Steps[key] = s
			if i.Review != nil || i.Reservation != nil {
				s.Dependency = &workDependency{Review: i.Review}
				if r := i.Reservation; r != nil {
					s.Dependency.Build, s.Dependency.Order = r.buildRun(), r.Order
				}
				if i.Review != nil && i.Review.Head != "" && i.Review.Verdict == "approve" {
					s.Dependency.Proof = "approved review " + i.Review.Head
				}
			}
			var reason string
			switch {
			case i.State == "done" || i.State == "dropped":
				reason = "recorded terminal result " + i.State
				if i.Revocation != "" {
					reason += ": " + i.Revocation
				}
				s.State, s.Resolution = workResolved, &workResolution{Result: i.State, Evidence: reason}
			case a.Closed:
				return nil, fmt.Errorf("closed legacy goal has nonterminal item %s", key)
			case i.State != "open" && i.State != "pending" && i.State != "running" && i.State != "wait" && i.State != "human":
				return nil, fmt.Errorf("item %s has unknown legacy state %q", key, i.State)
			case i.Run != "":
				reason = migrateWorkAttempt(b, key, s, i, now, bindings)
			case s.Dependency != nil:
				s.Kind = workDispatch
				reason = "preserve reservation and exact review/build evidence; never infer approval from a legacy flag"
			case i.State == "human" || i.TurnHold != "" || a.GoalHuman:
				reason = "review inherited blocker locally; legacy human/hold marks do not establish action or authority"
			case s.Task != "" && goal != "" && i.State == "open":
				s.Kind = workDispatch
				reason = "explicit legacy goal step with a brief reference and no attempt"
			default:
				reason = "decide local next step; no run proves completion and no brief is authorized by inference"
			}
			s.Evidence = "legacy " + key + ": " + reason
			b.Migration.Rows[key] = reason
		}
	}
	for id := range b.Goals {
		b.ensureDecision(id)
	}
	return b, nil
}

func migrateWorkAttempt(b *obligationBook, id string, s *workStep, i *assignmentItem, now time.Time, bindings map[string]int) string {
	s.Kind = workEvaluate
	identity := workIdentity{i.Run, orDefaultStr(i.Seq, "1"), i.Dir, i.Pane, i.Owner, i.Task}
	key := identity.id()
	if !RunIDPattern.MatchString(i.Run) || !assignmentPositiveSeq(identity.Seq) || bindings[key] != 1 {
		// An ambiguous historical address is evidence to reconcile locally,
		// never permission to accept a fresh event for one guessed row.
		s.Kind = workDecide
		return "reconcile ambiguous inherited attempt locally without creating a send"
	}
	deadline := i.Until
	if deadline.IsZero() {
		deadline = now
	}
	a := &workAttempt{Identity: identity, Evaluation: id, Deadline: deadline}
	for source, proof := range i.Results {
		seq, rest, _ := strings.Cut(source, ":")
		status, digest, _ := strings.Cut(rest, ":")
		if seq == identity.Seq && (status == "done" || status == "blocked") && assignmentHash.MatchString(digest) && proof == "transport-accepted" {
			if a.InheritedReports == nil {
				a.InheritedReports = map[string]string{}
			}
			a.InheritedReports[source] = proof
		}
	}
	b.Attempts[key], s.Attempt = a, key
	if len(a.InheritedReports) > 0 {
		return "evaluate previously accepted report(s); no assumed brief delivery or latest report"
	}
	return "verify inherited attempt after its deadline; run ID is not delivery evidence"
}
