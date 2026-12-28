package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// THE TURN CLOSE of a personal Pi brainer whose lane says `turn_close` in projects.json. Pi says whether the turn
// declared what is left (setup/pi/hw-brainer.ts reads that from its session); the items and every verdict live here.
// A declaration is the model's word about ITS TURN. `none` leaves nothing new: it erases no registered item and takes on
// none of another order, which stay visible and keep their own check. A false `none` about work nobody registered
// cannot be detected. A declaration authorizes nothing; only a reported-open hold retains its recheck reason.

const turnCloseMaxExtra = 2 // continuations per real input, both reasons together
const turnCloseAssignment = "turn"

func turnCloseLane(brain, lane string, g func(string) string) bool {
	return g("HW_PI_PROFILE") == "personal" && assignmentTable(brain, g).Get(lane, "turn_close") != ""
}

type turnCloseAnswer struct {
	Decision          string              `json:"decision,omitempty"`
	Reason            string              `json:"reason,omitempty"`
	OKRefusal         bool                `json:"ok_refusal,omitempty"`
	SystemMessage     string              `json:"systemMessage,omitempty"` // operator-visible warning on Claude Stop
	AwaitingAuthority []workAuthorityWait `json:"awaiting_authority,omitempty"`
	TurnClose         string              `json:"turn_close"` // ask, escalated, settled, unresolved or unavailable
	Unresolved        []string            `json:"unresolved,omitempty"`
	Escalated         []string            `json:"escalated,omitempty"`
	Covered           []string            `json:"covered,omitempty"`
	Wakes             map[string]string   `json:"wakes,omitempty"`
	FollowUp          map[string]string   `json:"follow_up,omitempty"` // generation key -> instruction
	Notices           map[string]string   `json:"notices,omitempty"`   // generation key -> local notice's item ID
	Reports           map[string]string   `json:"reports,omitempty"`   // pending cross-lane reports
	Operator          string              `json:"operator,omitempty"`
	Work              bool                `json:"work,omitempty"`
	Notice            string              `json:"notice,omitempty"`
	NoticeAck         string              `json:"notice_ack,omitempty"`
}

func (a turnCloseAnswer) bytes() []byte {
	b, _ := json.Marshal(a)
	return b
}

// settleTurn answers one completed turn end. The missing declaration is asked first and does not spend the items' epoch.
func settleTurn(brain, lane string, now time.Time, mode string, turn map[string]any, guardReason string, guardOK bool, operator string, g func(string) string) []byte {
	declared, _ := turn["declared"].(string)
	extra, counted := turn["extra"].(float64)
	missing := declared != "none" && declared != "remaining"
	mayAsk := mode == "enforce" && counted && extra >= 0 && extra < turnCloseMaxExtra
	capped := mode == "enforce" && counted && extra >= turnCloseMaxExtra
	use := assignmentPeek
	if capped {
		use = assignmentEscalate
	} else if mayAsk && !missing && guardReason == "" {
		use = assignmentClaim
	}
	var verdicts assignmentReviewEvidence
	if mode == "enforce" {
		verdicts = assignmentReviewVerdicts(brain, lane, g)
	}
	review, err := assignmentCheckFor(brain, lane, dispositionAuthority(g), now, use, func(i *assignmentItem) assignmentRunSignal { return assignmentRunState(i, g, now) }, verdicts, g)
	answer := turnCloseAnswer{TurnClose: "settled", Unresolved: review.open, Escalated: review.escalated, Covered: review.covered, Wakes: review.settlements}
	if err != nil {
		answer = turnCloseAnswer{TurnClose: "unavailable", Unresolved: []string{turnCheckError(err, "assignment state could not be read or persisted").Error()}}
		if guardReason != "" {
			answer.Decision, answer.Reason, answer.OKRefusal = "block", guardReason, guardOK
		}
		return answer.bytes()
	}
	if missing {
		answer.Unresolved = append([]string{"undeclared"}, answer.Unresolved...)
	}
	sort.Strings(answer.Escalated)
	answer.Escalated = slices.Compact(answer.Escalated)
	if guardReason != "" {
		answer.Decision, answer.Reason, answer.OKRefusal = "block", guardReason, guardOK
		switch {
		case capped && len(answer.Escalated) > 0:
			answer.TurnClose = "escalated" // preserve the handback; only a first escalation may continue past the ordinary cap
		case mayAsk && len(review.dueSteps) > 0:
			answer.TurnClose = "ask" // count the handback against the same budget while a due step is waiting
		default:
			return nil // the independent Stop guard owns this refusal as on main
		}
		return finishTurnClose(brain, lane, mode, operator, answer, review.escalationKeys, attentionProof(turn["attention"]))
	}
	if missing && mayAsk {
		answer.Reason = "turn close: this turn ended without turn_close. Review what you said you would do in it: do it now if it is authorized, or declare it. If you only answered a question, nothing else is needed: declare `none`. " +
			"Then call turn_close as the last tool call, with `none` or with what remains."
		if len(review.open) > 0 {
			answer.Reason += " Registered, not necessarily by this turn, and not accounted for: " + strings.Join(review.open, ", ") + "."
		}
	} else if review.ask != "" {
		answer.Reason = review.ask + ". Then call turn_close again."
	}
	if answer.Reason != "" {
		answer.Decision, answer.TurnClose = "block", "ask"
	} else if len(answer.Escalated) > 0 {
		answer.TurnClose = "escalated"
	} else if len(answer.Unresolved) > 0 {
		answer.TurnClose = "unresolved"
	}
	return finishTurnClose(brain, lane, mode, operator, answer, review.escalationKeys, attentionProof(turn["attention"]))
}

type turnCloseItem struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
	Until    string `json:"until"`
	Terminal string `json:"terminal"`
	Run      string `json:"run"`
	Lane     string `json:"lane"`
}

// turnCloseCommand is `ledger turn-close <json>` (the tool) and `ledger wake claim|peek|ack` (the idle timer).
func turnCloseCommand(brain, lane, cwd string, args []string, g func(string) string) (string, error) {
	control := obligationEnabled(brain, lane)
	declaring := len(args) == 2 && args[0] == "turn-close"
	var items []turnCloseItem
	none := false
	if declaring {
		var in struct {
			Orders, Remaining json.RawMessage
		}
		if json.Unmarshal([]byte(args[1]), &in) != nil {
			return "", errors.New("unreadable turn-close declaration")
		}
		none = string(in.Remaining) == `"none"`
		if !none && (json.Unmarshal(in.Remaining, &items) != nil || len(items) == 0 || len(items) > 32) {
			return "", errors.New("remaining is \"none\" or a list of 1 to 32 items")
		}
		if in.Orders != nil {
			var declarations []string
			if json.Unmarshal(in.Orders, &declarations) != nil || declarations == nil {
				return "", errors.New("orders must be an array of strings")
			}
			if !obligationBrainer(brain, lane, cwd, g) {
				return "", errors.New("order declarations require this lane's brainer")
			}
			orders, err := obligationOrders(brain, lane, obligationNow())
			if err != nil {
				return "", err
			}
			for _, declared := range declarations {
				if !slices.ContainsFunc(orders, func(o turnOrder) bool { return o.text == declared }) {
					return "", fmt.Errorf("declared order is not current in ledger: %q", declared)
				}
			}
			if !control && !turnCloseLane(brain, lane, g) && none {
				return `{"turn_close":"settled"}`, nil
			}
		}
	}
	if control {
		if !obligationBrainer(brain, lane, cwd, g) {
			return "", errors.New("work requires this lane's brainer")
		}
		if len(args) >= 3 && args[0] == "wake" && args[1] == "ack" {
			return "{}", acknowledgeAuthority(brain, lane, obligationNow(), args[2:]) // normal wake ownership still ends at settlement or expiry
		}
		if (len(args) == 2 || len(args) == 3) && args[0] == "wake" && args[1] == "claim" {
			now := obligationNow()
			recoverWorkHC(brain, lane, now, g)
			answer, err := obligationCycle(brain, lane, assignmentAddress(g), now, true)
			return string(answer.bytes()), err
		}
		if declaring && !none {
			return "", errors.New("declare remaining work with ledger work before closing a control turn")
		}
		if declaring || len(args) == 2 && args[0] == "wake" && args[1] == "peek" {
			ready, err := obligationReady(brain, lane, obligationNow())
			answer := turnCloseAnswer{TurnClose: "settled", Work: true}
			if ready.Ready {
				answer.TurnClose = "unresolved"
				for _, s := range ready.Steps {
					answer.Unresolved = append(answer.Unresolved, s.ID)
				}
			}
			return string(answer.bytes()), err
		}
		return "", errors.New("expected turn-close <json> or wake claim|peek|ack <id>...")
	}
	if !assignmentBrainer(brain, lane, cwd, g) || !turnCloseLane(brain, lane, g) {
		return "", errors.New("turn_close is not enabled for this lane")
	}
	owner := dispositionAuthority(g)
	if args[0] == "wake" && len(args) > 2 && args[1] == "ack" {
		return "{}", assignmentAck(brain, lane, owner, args[2:])
	}
	wakeCapped := false
	if len(args) == 4 && args[0] == "wake" && args[1] == "claim" {
		count, err := strconv.Atoi(args[3])
		if err != nil || count < 0 {
			return "", errors.New("invalid legacy wake count")
		}
		wakeCapped, args = count >= turnCloseMaxExtra, args[:3]
	}
	if len(args) != 2 && !(args[0] == "wake" && len(args) == 3) {
		return "", errors.New("expected turn-close <json> or wake claim|peek|ack <id>...")
	}
	now := time.Now()
	probe := func(i *assignmentItem) assignmentRunSignal { return assignmentRunState(i, g, now) }
	if args[0] == "wake" {
		use := assignmentPeek
		if args[1] == "claim" && !wakeCapped && assignmentLaneMode(brain, lane, g) == "enforce" {
			use = assignmentWake
		}
		if err := dispositionRefresh(brain, lane, g, owner); err != nil {
			return "", err
		}
		var seen any
		if len(args) == 3 && json.Unmarshal([]byte(args[2]), &seen) != nil {
			return "", errors.New("unreadable turn-close receipts")
		}
		return turnWake(brain, lane, owner, now, use, probe, g, attentionProof(seen))
	}
	if !declaring {
		return "", errors.New("expected turn-close declaration")
	}
	if none {
		var verdicts assignmentReviewEvidence
		if assignmentLaneMode(brain, lane, g) == "enforce" {
			verdicts = assignmentReviewVerdicts(brain, lane, g)
		}
		review, err := assignmentCheckFor(brain, lane, owner, now, assignmentPeek, probe, verdicts, g)
		if err != nil {
			return "", turnCheckError(err, "assignment state could not be read; nothing was declared")
		}
		return string(turnCloseAnswer{TurnClose: "none", Unresolved: review.open, Covered: review.covered}.bytes()), nil
	}
	answer := turnCloseAnswer{TurnClose: "remaining"}
	if err := turnDeclare(brain, lane, now, items, probe, g, &answer); err != nil {
		return "", err
	}
	return string(answer.bytes()), nil
}

func turnWake(brain, lane string, owner dispositionOwner, now time.Time, use int, probe func(*assignmentItem) assignmentRunSignal, g func(string) string, seen map[string]bool) (string, error) {
	review, err := assignmentCheckFor(brain, lane, owner, now, use, probe, nil, g)
	if err != nil {
		return "", turnCheckError(err, "assignment state could not be read")
	}
	answer := turnCloseAnswer{TurnClose: "settled", Unresolved: review.open, Covered: review.covered, Wakes: review.wakes}
	if use == assignmentWake && len(review.wakes) > 0 {
		answer.TurnClose = "ask"
		answer.Reason = "turn close wake: account for the items below, then call turn_close."
	} else if len(review.open) > 0 {
		answer.TurnClose = "unresolved"
	}
	if assignmentLaneMode(brain, lane, g) == "enforce" {
		operator := orDefaultStr(g("HW_OPERATOR"), assignmentTable(brain, g).Operator)
		if err := turnAttention(brain, lane, operator, nil, seen, &answer); err != nil {
			return "", turnCheckError(err, "escalation state could not be read or persisted")
		}
	}
	return string(answer.bytes()), nil
}

// turnDeclare applies a whole declaration or none of it. A bare id belongs to the lane's own `turn` assignment;
// `assignment/item` names a registered one. Waits are verified before the lock: a probe can take as long as the lock waits.
func turnDeclare(brain, lane string, now time.Time, items []turnCloseItem, probe func(*assignmentItem) assignmentRunSignal, g func(string) string, answer *turnCloseAnswer) error {
	managed := assignmentLaneMode(brain, lane, g) == "enforce"
	lanes := assignmentTable(brain, g)
	owner := dispositionAuthority(g)
	type ref struct{ assignment, item string }
	split := func(id string) (ref, bool) {
		a, i, named := strings.Cut(id, "/")
		if !named {
			a, i = turnCloseAssignment, id
		}
		return ref{a, i}, assignmentID.MatchString(a) && assignmentID.MatchString(i)
	}
	known := map[ref]assignmentItem{}
	var snapshot assignmentBook
	verdicts := assignmentReviewVerdicts(brain, lane, g)
	if err := assignmentTxn(brain, lane, len(verdicts) != 0, func(b assignmentBook) (bool, error) {
		assignmentReconcileReviews(b, verdicts)
		snapshot = b
		for aid, a := range b {
			for iid, i := range a.Items {
				known[ref{aid, iid}] = *i
			}
		}
		return false, nil
	}); err != nil {
		return errors.New("assignment state could not be read; nothing was declared")
	}
	waits, seen, holds := map[ref]assignmentItem{}, map[ref]bool{}, map[ref]time.Time{}
	returned := map[ref]bool{}
	approvals := assignmentApprovals(brain, lane, snapshot)
	for _, in := range items {
		r, ok := split(in.ID)
		if !ok || seen[r] {
			return errors.New("each item needs its own id: letters, digits, - and _, optionally assignment/item")
		}
		seen[r] = true
		if strings.HasPrefix(r.assignment, dispositionPrefix) {
			i := known[r]
			if !owner.owns(&i) {
				return errors.New(in.ID + ": no verified disposition owned by this brainer")
			}
			until, err := dispositionHold(in, i, lane, now, g)
			if err != nil {
				return err
			}
			holds[r] = until
			continue
		}
		i := known[r]
		if i.Review != nil && i.Reservation == nil {
			return errors.New(in.ID + ": approved review is no longer due")
		}
		if managed && in.State != "wait" && i.mayHaveReturned() {
			returned[r] = probe(&i) == runReturned
		}
		if managed && (in.State == "open" || in.State == "human") {
			continue // recheck whether this is due under the write lock before accepting it
		}
		if err := i.guardReservation(lane, in.State); err != nil {
			return err
		}
		switch in.State {
		case "open", "done":
		case "human", "dropped":
			if strings.TrimSpace(in.Reason) == "" {
				return errors.New(in.ID + ": " + in.State + " needs a reason")
			}
		case "wait":
			until, err := time.Parse(time.RFC3339, in.Until)
			if err != nil || !until.After(now) || until.Sub(now) > time.Hour {
				return errors.New(in.ID + ": wait needs `until`, RFC3339, at most one hour ahead")
			}
			i := known[r]
			if in.Terminal != "" || in.Run != "" || in.Lane != "" {
				if i.Run != "" && i.Lane == "" {
					return errors.New(in.ID + ": this item already has its own run")
				}
				if in.Lane == lane || lanes.Get(in.Lane, "space") == "" || !RunIDPattern.MatchString(in.Run) || in.Terminal == "" {
					return errors.New(in.ID + ": waiting for another lane needs its `lane`, `terminal` and `run`")
				}
				i = assignmentItem{Reference: i.Reference, Lane: in.Lane, Pane: in.Terminal, Run: in.Run}
			}
			if i.Run == "" || i.Ended {
				return errors.New(in.ID + ": nothing verifiable to wait for")
			}
			if probe(&i) != runLive {
				return errors.New(in.ID + ": the run it waits for was not verified as live and unreported")
			}
			i.Until = until
			waits[r] = i
		default:
			return errors.New(in.ID + ": state is open, human, wait, done or dropped")
		}
	}
	return assignmentTxn(brain, lane, true, func(b assignmentBook) (bool, error) {
		assignmentReconcileReviews(b, verdicts)
		var orders turnOrders
		if managed {
			var err error
			if orders, err = turnOrdersFor(brain, lane, now, b); err != nil {
				return false, err
			}
		}
		var instructions []string
		for _, in := range items {
			r, _ := split(in.ID)
			a := b[r.assignment]
			if a == nil && r.assignment == turnCloseAssignment {
				a = &assignment{Scope: "complete", Epoch: 1, Items: map[string]*assignmentItem{}}
				b[r.assignment] = a
			}
			if a == nil || a.Closed {
				return false, errors.New(in.ID + ": no open assignment with that id")
			}
			i := a.Items[r.item]
			if i == nil {
				if r.assignment != turnCloseAssignment {
					return false, errors.New(in.ID + ": unknown item")
				}
				i = &assignmentItem{State: "open"}
				a.Items[r.item] = i
				a.Epoch++
			}
			if until, holding := holds[r]; holding {
				p, old := i.Disposition, known[r].Disposition
				if !owner.owns(i) || old == nil || !i.Until.IsZero() || p.Seq != old.Seq || p.Marker != old.Marker || p.Stamp != old.Stamp || p.PiRuntime != old.PiRuntime || !p.current(i.Dir) {
					return false, errors.New(in.ID + ": the disposition changed while the hold was verified")
				}
				i.Until, i.Due, p.Reason, a.Wake = until, false, in.Reason, ""
				continue
			}
			if i.Review != nil && i.Reservation == nil {
				return false, errors.New(in.ID + ": approved review is no longer due")
			}
			id := r.assignment + "/" + r.item
			if managed {
				orders.reopen(a, i)
				if old := known[r]; returned[r] && i.Run == old.Run && i.Seq == old.Seq && i.State == old.State && i.Lane == old.Lane && i.Pane == old.Pane && i.Owner == old.Owner && i.Dir == old.Dir {
					i.Ended, i.Due = true, true
				}
				if i.Reservation == nil && (in.State == "done" || in.State == "dropped") && (i.turnWakeDue(now) || a.Escalated[r.item].WakeItem) {
					return false, turnWakeRefusal(id)
				}
				if in.State == "wait" && i.TurnHold != "" {
					return false, turnWakeRefusal(id)
				}
			}
			if managed && (in.State == "open" || in.State == "human") {
				due := i.turnWakeDue(now)
				if p := i.Reservation; p != nil {
					due = i.State != "pending" || p.Ready || approvals[p.buildRun()]
				}
				if due || i.TurnHold != "" {
					if i.Reservation == nil {
						a.move(i, "open")
					}
					i.TurnHold, i.HumanOrders = orders.cite("hold:"+id, in.Reason), nil
					i.Due, i.TurnDue = false, true
					if i.TurnHold == "" {
						a.escalate(r.item, i, now)
						answer.Escalated = append(answer.Escalated, id)
						instructions = append(instructions, id+" escalated: dispatch the step or "+turnHoldInstruction(id))
					} else if in.State == "human" {
						i.HumanOrders = orders.snapshot()
					}
					continue
				}
				if in.State == "human" && strings.TrimSpace(in.Reason) == "" {
					return false, errors.New(in.ID + ": human needs a reason")
				}
			}
			if err := i.guardReservation(lane, in.State); err != nil {
				return false, err
			}
			if i.Reservation != nil && in.State == "open" { // restate, never promote, a pending reservation
				continue
			}
			if w, waiting := waits[r]; waiting {
				if old := known[r]; i.Run != old.Run || i.Lane != old.Lane || i.Pane != old.Pane || i.Owner != old.Owner || i.Ended != old.Ended || !i.Until.Equal(old.Until) || i.State != old.State && old.State != "" {
					return false, errors.New(in.ID + ": it changed while the wait was verified; declare again")
				}
				a.move(i, "wait")
				i.Lane, i.Pane, i.Run, i.Owner, i.Until = w.Lane, w.Pane, w.Run, w.Owner, w.Until
				i.Ended, i.Lapsed, i.MissingSince, i.TrackingLost = false, false, nil, false
				continue
			}
			a.move(i, in.State)
			if managed && in.State == "human" {
				i.HumanOrders = orders.snapshot()
			}
		}
		answer.Reason = strings.Join(instructions, "; ")
		return true, nil
	})
}

// Order numbers are the current `ledger show` numbers, not durable identities.
// Remember the entry's content, so removing an earlier order cannot silently
// transfer an accepted hold to the entry that takes its number.
const turnLedgerDate = `[0-9]{4}-[0-9]{2}-[0-9]{2}`

var turnOrderExpiry = regexp.MustCompile(`\((?:auto since |since )?` + turnLedgerDate + `; expires: (` + turnLedgerDate + `)\)(?: — (?:blocked|(?:done|closed) ` + turnLedgerDate + `))?$`)

type turnOrder struct{ text, digest string }
type turnOrders []turnOrder

// Follow bin/ledger's Orders in force, bullet numbering and expiry. Owed,
// Handed over and unnumbered continuations cannot grant a hold.
func readTurnOrders(brain, lane string, now time.Time) (turnOrders, error) {
	raw, err := os.ReadFile(filepath.Join(brain, lane, "ledger.md"))
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) {
		return nil, errTurnOrders
	}
	today := now.In(time.Local).Format(time.DateOnly)
	var orders turnOrders
	inOrders := false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if heading, ok := strings.CutPrefix(line, "## "); ok {
			inOrders = strings.TrimSpace(heading) == "Orders in force"
			continue
		}
		if !inOrders || !strings.HasPrefix(line, "- ") {
			continue
		}
		if m := turnOrderExpiry.FindStringSubmatch(line); m != nil && m[1] < today {
			continue
		}
		orders = append(orders, turnOrder{line[2:], assignmentDigest(line)})
	}
	return orders, nil
}

var errTurnOrders = errors.New("ledger orders unavailable; existing holds unchanged and no new escalation")

func turnCheckError(err error, fallback string) error {
	if errors.Is(err, errTurnOrders) {
		return err
	}
	return errors.New(fallback)
}

func turnOrdersFor(brain, lane string, now time.Time, b assignmentBook) (turnOrders, error) {
	orders, err := readTurnOrders(brain, lane, now)
	if err == nil {
		return orders, nil
	}
	var held []string
	for id, a := range b {
		for key, i := range a.Items {
			if i.TurnHold != "" {
				held = append(held, id+"/"+key)
			}
		}
	}
	if len(held) > 0 {
		sort.Strings(held)
		return nil, fmt.Errorf("%w (retained: %s)", errTurnOrders, strings.Join(held, ", "))
	}
	// A lane may never have had a ledger. A missing file cannot disprove an existing hold.
	if os.IsNotExist(err) {
		return nil, nil
	}
	return nil, errTurnOrders
}

const turnTokenPunctuation = "`\"'()[]{}.,;!?«»"

func (orders turnOrders) cite(authority, reason string) string {
	for _, token := range strings.Fields(reason) {
		ref, ok := strings.CutPrefix(strings.Trim(token, turnTokenPunctuation), "order:")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(ref)
		if err != nil || n < 1 || n > len(orders) || ref != strconv.Itoa(n) {
			continue
		}
		for _, token := range strings.Fields(orders[n-1].text) {
			if strings.Trim(token, turnTokenPunctuation) == authority {
				return orders[n-1].digest
			}
		}
	}
	return ""
}

func (orders turnOrders) snapshot() *[]string {
	ids := make([]string, 0, len(orders))
	for _, order := range orders {
		ids = append(ids, order.digest)
	}
	return &ids
}

// A newly added order reopens a human mark, but writes to Owed or deletions
// do not. A cited hold also lapses when its order expires or disappears.
func (orders turnOrders) reopen(a *assignment, i *assignmentItem) bool {
	// A legacy human mark has no baseline. Reopen it once, rather than
	// treating orders added since it was marked as if they were already seen.
	valid := i.TurnHold == "" && (i.State != "human" || i.HumanOrders != nil)
	if i.HumanOrders != nil {
		seen := map[string]int{}
		for _, digest := range *i.HumanOrders {
			seen[digest]++
		}
		for _, order := range orders {
			if seen[order.digest] == 0 {
				valid = false
				break
			}
			seen[order.digest]--
			valid = valid || order.digest == i.TurnHold
		}
	} else {
		for _, order := range orders {
			valid = valid || order.digest == i.TurnHold
		}
	}
	if valid {
		return false
	}
	i.TurnHold, i.HumanOrders = "", nil
	if i.State == "human" {
		i.State, a.GoalHuman = "open", false
	}
	i.TurnDue, i.Due = true, true
	a.Epoch++
	return true
}

func (i *assignmentItem) mayHaveReturned() bool {
	return i.Reservation == nil && i.Run != "" && !i.Ended && (i.State == "running" || i.State == "wait")
}

func turnWakeRefusal(id string) error {
	return errors.New(id + ": due wake; cleared by a linked dispatch or recorded revocation")
}

func (i *assignmentItem) turnWakeDue(now time.Time) bool {
	if i.State == "done" || i.State == "dropped" {
		return false
	}
	if i.TurnDue || i.Due || i.Ended || i.Lapsed || i.State == "wait" && !now.Before(i.Until) {
		return true
	}
	if i.State == "open" {
		for _, proof := range i.Results {
			if proof != "unconfirmed" {
				return true
			}
		}
	}
	return false
}

func turnHoldInstruction(id string) string {
	return "cite order:<n> in reason for a current Orders in force entry containing hold:" + id
}

const (
	turnModelPending  = "model-pending"
	turnNoticePending = "notice-pending"
	turnNoticeLanded  = "notice-landed"
	turnNoticeEnv     = "HW_TURN_NOTICE" // generation key supplied by the personal Pi adapter
)

func attentionProof(value any) map[string]bool {
	proof := make(map[string]bool)
	if entries, ok := value.([]any); ok {
		for _, entry := range entries {
			if key, ok := entry.(string); ok {
				proof[key] = true
			}
		}
	}
	return proof
}

func turnAttentionKey(id string, e assignmentEscalation) string {
	e.Delivery = ""
	generation, _ := json.Marshal(e)
	return id + "@" + assignmentDigest(string(generation))
}

func finishTurnClose(brain, lane, mode, operator string, answer turnCloseAnswer, selected map[string]string, seen map[string]bool) []byte {
	if mode == "enforce" && answer.TurnClose == "escalated" {
		if err := turnAttention(brain, lane, operator, selected, seen, &answer); err != nil {
			answer.TurnClose = "unavailable"
			answer.Unresolved = append(answer.Unresolved, turnCheckError(err, "escalation state could not be persisted").Error())
			answer.FollowUp, answer.Notices, answer.Reports, answer.Operator = nil, nil, nil, ""
		}
	}
	return answer.bytes()
}

// Stop offers a continuation or asks for a notice after a repeated escalation.
// Idle recovers already offered work; an append alone is not a second Stop.
func turnAttention(brain, lane, operator string, selected map[string]string, seen map[string]bool, answer *turnCloseAnswer) error {
	return assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
		dirty := false
		for name, a := range b {
			if a == nil {
				continue
			}
			for key, e := range a.Escalated {
				if !turnAttentionOpen(a, key) {
					continue
				}
				id := name + "/" + key
				generation := turnAttentionKey(id, e)
				atStop := selected != nil
				if atStop && selected[id] != generation {
					continue
				}
				before := e.Delivery
				if e.Delivery == "" && atStop {
					e.Delivery = turnModelPending
				}
				// Upgrade from the two states that used to count an append or a send claim.
				switch e.Delivery {
				case "model-landed":
					e.Delivery = turnModelPending
				case "notice-sending":
					e.Delivery = turnNoticePending
				}
				modelRan := seen["m:"+generation]
				// Exhaustion comes from Pi's durable attempt entries. Unlike a
				// completed response, it can advance the notice on an idle tick.
				if e.Delivery == turnModelPending && ((modelRan && atStop) || seen["x:"+generation]) {
					e.Delivery = turnNoticePending
				}
				if lane == "setup" && e.Delivery == turnNoticePending && seen["h:"+generation] {
					e.Delivery = turnNoticeLanded // setup's human route is its own pane
				}
				switch e.Delivery {
				case turnModelPending:
					if modelRan {
						break
					}
					if answer.FollowUp == nil {
						answer.FollowUp = make(map[string]string)
					}
					answer.FollowUp[generation] = id + " escalated: dispatch the step only if authorized, " + turnHoldInstruction(id) + ", or ask " + operator + " one closed question. Then call turn_close again."
				case turnNoticePending:
					if lane != "setup" {
						if answer.Reports == nil {
							answer.Reports = make(map[string]string)
						}
						answer.Operator, answer.Reports[generation] = operator, id
					}
				case turnNoticeLanded:
					// Delivered as a notification; the lane keeps working, nobody is waiting on the operator.
				}
				if (e.Delivery == turnNoticePending || e.Delivery == turnNoticeLanded) && !seen["h:"+generation] {
					if answer.Notices == nil {
						answer.Notices = make(map[string]string)
					}
					answer.Operator, answer.Notices[generation] = operator, id
				}
				if before != e.Delivery {
					a.Escalated[key], dirty = e, true
				}
			}
		}
		return dirty, nil
	})
}

func turnAttentionOpen(a *assignment, key string) bool {
	if a == nil || a.Closed {
		return false
	}
	e, ok := a.Escalated[key]
	i := a.Items[key]
	return ok && !e.At.IsZero() && e.matches(i) && i.TurnHold == "" && i.State != "done" && i.State != "dropped"
}

// Channel-send records receipt, never ownership of a pending attempt. The
// same generation stays eligible on the next tick until there is proof.
type turnNoticeRef struct{ Brain, Lane, Key string }

func (r turnNoticeRef) marker() string { return "Turn notice: " + r.Lane + "/" + r.Key }

func (c *chanSend) turnNoticeRef() (*turnNoticeRef, error) {
	key := c.getenv(turnNoticeEnv)
	if key == "" {
		return nil, nil
	}
	brain := brainRoot(c.getenv)
	cwd, err := os.Getwd()
	lane := filepath.Base(cwd)
	if err != nil || !c.isReport || c.vendor != "hc" || c.tgt != "brain-setup" || lane == "setup" ||
		!assignmentBrainer(brain, lane, cwd, c.getenv) || !turnCloseLane(brain, lane, c.getenv) || assignmentLaneMode(brain, lane, c.getenv) != "enforce" {
		return nil, errors.New("turn notice requires a personal brainer reporting to brain-setup")
	}
	return &turnNoticeRef{brain, lane, key}, nil
}

func (r turnNoticeRef) pending(landed bool) (bool, error) {
	id, _, _ := strings.Cut(r.Key, "@")
	name, key, _ := strings.Cut(id, "/")
	changed := false
	err := assignmentTxn(r.Brain, r.Lane, false, func(b assignmentBook) (bool, error) {
		a := b[name]
		if !turnAttentionOpen(a, key) {
			return false, nil
		}
		e := a.Escalated[key]
		if r.Key != turnAttentionKey(id, e) || e.Delivery != turnNoticePending {
			return false, nil
		}
		changed = true
		if landed {
			e.Delivery = turnNoticeLanded
			a.Escalated[key] = e
		}
		return landed, nil
	})
	return changed, err
}

func (c *chanSend) checkTurnNoticePending() {
	if pending, err := c.turnNotice.pending(false); err != nil || !pending {
		c.die("turn notice is no longer pending or could not be checked; nothing was sent")
	}
}

func (c *chanSend) finishTurnNotice(rc int) {
	if c.turnNotice == nil || (rc != 0 && rc != 4) {
		return
	}
	// Exit 4 is a failed receiver turn, not a failed delivery. Its proof must
	// also stop same-key retries: there is no ambiguous handoff in that case.
	if _, err := c.turnNotice.pending(true); err != nil {
		c.printf("channel-send: could not persist turn notice result: %v\n", err)
	}
}
