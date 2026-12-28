package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"hwcore/invokers"
)

// The presence of a migrated book selects the new model; the vendor-specific
// legacy mode still governs unmigrated lanes. Keep the same lane, pane, cwd
// and child/executor restrictions for both brainer vendors.
func obligationBrainer(brain, lane, cwd string, g func(string) string) bool {
	return assignmentBrainerFor(brain, lane, cwd, g, true)
}

func obligationOrders(brain, lane string, now time.Time) (turnOrders, error) {
	orders, err := readTurnOrders(brain, lane, now)
	if os.IsNotExist(err) {
		return nil, nil // no orders is not approval
	}
	return orders, err
}

type workReadyAnswer struct {
	Ready bool        `json:"ready"`
	Steps []readyWork `json:"steps,omitempty"`
}

func obligationReady(brain, lane string, now time.Time) (workReadyAnswer, error) {
	var answer workReadyAnswer
	var evidence workEvidence
	if obligationEnabled(brain, lane) {
		evidence = readWorkEvidence(brain, lane)
	}
	err := obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		orders, err := obligationOrders(brain, lane, now)
		if err != nil {
			return false, err
		}
		changed := false
		if b.Format == 1 {
			recovered := b.reconcileProofs(brain, lane)
			changed = b.applyEvidence(evidence) || recovered
			changed = b.observeDispatchEvents(evidence.Installed) || changed
		}
		answer.Steps = b.ready(orders, now)
		answer.Ready = len(answer.Steps) != 0
		return changed, nil
	})
	return answer, err
}

const workUsage = "expected work migrate | rollback-migration | ready | goal ID EVIDENCE | criterion STEP VERSION TEXT [CLAIM] | decide STEP VERSION JSON | verify STEP VERSION EVIDENCE [CLAIM] | wait STEP VERSION installed:COMMIT EVIDENCE [CLAIM] | revoke STEP VERSION order:N REASON | claim STEP VERSION TOKEN | release STEP VERSION TOKEN"

var errAssignmentCutoverRetired = errors.New("assignments-to-control migration is no longer supported; work migrate only imports Owed without changing reservation control")

func obligationCommand(brain, lane, cwd string, args []string, now time.Time, g func(string) string) ([]byte, error) {
	if !obligationBrainer(brain, lane, cwd, g) {
		return nil, errors.New("work requires this lane's brainer")
	}
	if len(args) == 1 && (args[0] == "migrate" || args[0] == "rollback-migration") {
		reverse := args[0] == "rollback-migration"
		if reverse {
			// Writers are stopped for cutover; refuse before touching either file.
			b, _ := readWorkBook(brain, lane)
			var unsettled []string
			if err := findingRefusals(findingTelemetry(brain, g), lane, b, func(r findingRefusal) {
				unsettled = append(unsettled, r.Envelope)
			}); err != nil {
				return nil, err
			}
			if len(unsettled) != 0 {
				slices.Sort(unsettled)
				return nil, fmt.Errorf("cannot roll back with unsettled finding writes: %s", strings.Join(unsettled, ", "))
			}
		} else if !obligationEnabled(brain, lane) {
			approvals := assignmentReviewVerdicts(brain, lane, g)
			invokers.AssignmentReviewReports(brain, lane, func(r invokers.AssignmentReviewVerdict) {
				if r.Verdict == "approve" && assignmentSameReviewHead(r.Head, approvals[r.Task].Head) {
					delete(approvals, r.Task)
				}
			})
			if len(approvals) > 0 {
				return nil, errAssignmentCutoverRetired
			}
		}
		changed, err := migrateOwed(brain, lane, reverse)
		if err != nil {
			return nil, err
		}
		if reverse {
			return []byte(fmt.Sprintf(`{"changed":%t,"cutover":"1. Stop the lane's 2.6 writers. 2. Run rollback-migration. 3. Switch to the old binary before resuming writes."}`, changed)), nil
		}
		return []byte(fmt.Sprintf(`{"changed":%t}`, changed)), nil
	}
	if len(args) == 1 && args[0] == "ready" {
		b, _ := readWorkBook(brain, lane)
		var refusal error
		dir := findingTelemetry(brain, g)
		readErr := findingRefusals(dir, lane, b, func(r findingRefusal) {
			refusal = errors.Join(refusal, recordFindingsAt(brain, lane, dir, r))
		})
		if err := errors.Join(readErr, refusal); err != nil {
			return nil, err
		}
		if obligationEnabled(brain, lane) {
			recoverWorkHC(brain, lane, now, g)
		}
		answer, err := obligationReady(brain, lane, now)
		if err != nil {
			return nil, err
		}
		return json.Marshal(answer)
	}
	var f func(*obligationBook, turnOrders) (bool, error)
	if len(args) == 3 && args[0] == "goal" {
		f = func(b *obligationBook, _ turnOrders) (bool, error) { return b.addGoal(args[1], args[2]) }
	} else if len(args) >= 3 {
		version, err := strconv.ParseUint(args[2], 10, 64)
		if err != nil || version == 0 {
			return nil, errors.New("work needs the exact step version from ready")
		}
		id := args[1]
		switch {
		case args[0] == "criterion" && len(args) >= 4 && len(args) <= 6:
			token := ""
			if len(args) == 5 && !assignmentHash.MatchString(args[4]) {
				token = args[4]
			} else if len(args) == 6 {
				if !assignmentHash.MatchString(args[4]) {
					return nil, errors.New(workUsage)
				}
				token = args[5] // compatibility with callers passing the obsolete digest
			}
			f = func(b *obligationBook, _ turnOrders) (bool, error) {
				return b.defineCriterion(id, version, workCriterion{Text: args[3]}, token, now)
			}
		case args[0] == "decide" && len(args) == 4:
			var in workDecision
			dec := json.NewDecoder(strings.NewReader(args[3]))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
				return nil, errors.New("invalid work decision JSON")
			}
			f = func(b *obligationBook, orders turnOrders) (bool, error) {
				return b.decide(id, version, in, now, orders)
			}
		case args[0] == "verify" && (len(args) == 4 || len(args) == 5):
			token := ""
			if len(args) == 5 {
				token = args[4]
			}
			f = func(b *obligationBook, orders turnOrders) (bool, error) {
				return b.verifyEvaluation(id, version, args[3], token, now, orders)
			}
		case args[0] == "wait" && (len(args) == 5 || len(args) == 6):
			token := ""
			if len(args) == 6 {
				token = args[5]
			}
			f = func(b *obligationBook, orders turnOrders) (bool, error) {
				return b.waitDispatch(id, version, args[3], args[4], token, now, orders)
			}
		case args[0] == "revoke" && len(args) == 5:
			f = func(b *obligationBook, orders turnOrders) (bool, error) {
				return b.revoke(id, version, args[3], args[4], orders)
			}
		case args[0] == "claim" && len(args) == 4:
			f = func(b *obligationBook, orders turnOrders) (bool, error) {
				return b.claim(id, version, assignmentAddress(g), args[3], now, time.Minute, orders)
			}
		case args[0] == "release" && len(args) == 4:
			f = func(b *obligationBook, _ turnOrders) (bool, error) { return b.release(id, version, args[3]) }
		}
	}
	if f == nil {
		return nil, errors.New(workUsage)
	}
	var changed bool
	err := obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		orders, err := obligationOrders(brain, lane, now)
		if err != nil {
			return false, err
		}
		changed, err = f(b, orders)
		return changed, err
	})
	if err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf(`{"changed":%t}`, changed)), nil
}
