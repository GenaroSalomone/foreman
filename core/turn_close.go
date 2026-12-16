package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// THE TURN CLOSE of a personal Pi brainer whose lane says `turn_close` in projects.json. Pi says whether the turn
// declared what is left (setup/pi/hw-brainer.ts reads that from its session); the items and every verdict live here.
// A declaration is the model's word about ITS TURN. `none` leaves nothing new: it erases no registered item and takes on
// none of another order, which stay visible and keep their own check. A false `none` about work nobody registered
// cannot be detected. A declaration authorizes nothing; only a reported-open hold retains its recheck reason.

const turnCloseMaxExtra = 2 // continuations per real input, both reasons together
const turnCloseAssignment = "turn"

func turnCloseLane(brain, lane string, g func(string) string) bool {
	return g("HW_PI_PROFILE") == "personal" && assignmentTable(brain, g).get(lane, "turn_close") != ""
}

type turnCloseAnswer struct {
	Decision   string            `json:"decision,omitempty"`
	Reason     string            `json:"reason,omitempty"`
	TurnClose  string            `json:"turn_close"` // ask, settled, unresolved or unavailable
	Unresolved []string          `json:"unresolved,omitempty"`
	Covered    []string          `json:"covered,omitempty"`
	Wakes      map[string]string `json:"wakes,omitempty"`
}

func (a turnCloseAnswer) bytes() []byte {
	b, _ := json.Marshal(a)
	return b
}

// settleTurn answers one completed turn end. The missing declaration is asked first and does not spend the items' epoch.
func settleTurn(brain, lane string, now time.Time, mode string, turn map[string]any, g func(string) string) []byte {
	declared, _ := turn["declared"].(string)
	extra, counted := turn["extra"].(float64)
	missing := declared != "none" && declared != "remaining"
	mayAsk := mode == "enforce" && counted && extra >= 0 && extra < turnCloseMaxExtra
	use := assignmentPeek
	if mayAsk && !missing {
		use = assignmentClaim
	}
	review, err := assignmentCheckFor(brain, lane, dispositionAuthority(g), now, use, func(i *assignmentItem) assignmentRunSignal { return assignmentRunState(i, g, now) })
	answer := turnCloseAnswer{TurnClose: "settled", Unresolved: review.open, Covered: review.covered, Wakes: review.settlements}
	if err != nil {
		answer = turnCloseAnswer{TurnClose: "unavailable", Unresolved: []string{"assignment state could not be read"}}
	}
	if missing {
		answer.Unresolved = append([]string{"undeclared"}, answer.Unresolved...)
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
	} else if len(answer.Unresolved) > 0 && err == nil {
		answer.TurnClose = "unresolved"
	}
	return answer.bytes()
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
	if !assignmentBrainer(brain, lane, cwd, g) || !turnCloseLane(brain, lane, g) {
		return "", errors.New("turn_close is not enabled for this lane")
	}
	owner := dispositionAuthority(g)
	if args[0] == "wake" && len(args) > 2 && args[1] == "ack" {
		return "{}", assignmentAck(brain, lane, owner, args[2:])
	}
	if len(args) != 2 {
		return "", errors.New("expected turn-close <json> or wake claim|peek|ack <id>...")
	}
	now := time.Now()
	probe := func(i *assignmentItem) assignmentRunSignal { return assignmentRunState(i, g, now) }
	if args[0] == "wake" {
		use := assignmentPeek
		if args[1] == "claim" && assignmentLaneMode(brain, lane, g) == "enforce" {
			use = assignmentWake
		}
		if err := dispositionRefresh(brain, lane, g, owner); err != nil {
			return "", err
		}
		return turnWake(brain, lane, owner, now, use, probe)
	}
	var in struct {
		Remaining json.RawMessage `json:"remaining"`
	}
	if json.Unmarshal([]byte(args[1]), &in) != nil {
		return "", errors.New("unreadable declaration")
	}
	var none string
	if json.Unmarshal(in.Remaining, &none) == nil && none == "none" {
		review, err := assignmentCheckFor(brain, lane, owner, now, assignmentPeek, probe)
		if err != nil {
			return "", errors.New("assignment state could not be read; nothing was declared")
		}
		return string(turnCloseAnswer{TurnClose: "none", Unresolved: review.open, Covered: review.covered}.bytes()), nil
	}
	var items []turnCloseItem
	if json.Unmarshal(in.Remaining, &items) != nil || len(items) == 0 || len(items) > 32 {
		return "", errors.New("remaining is \"none\" or a list of 1 to 32 items")
	}
	if err := turnDeclare(brain, lane, now, items, probe, g); err != nil {
		return "", err
	}
	return string(turnCloseAnswer{TurnClose: "remaining"}.bytes()), nil
}

func turnWake(brain, lane string, owner dispositionOwner, now time.Time, use int, probe func(*assignmentItem) assignmentRunSignal) (string, error) {
	review, err := assignmentCheckFor(brain, lane, owner, now, use, probe)
	if err != nil {
		return "", errors.New("assignment state could not be read")
	}
	answer := turnCloseAnswer{TurnClose: "settled", Unresolved: review.open, Covered: review.covered, Wakes: review.wakes}
	if use == assignmentWake && len(review.wakes) > 0 {
		answer.TurnClose = "ask"
		answer.Reason = "turn close wake: account for the items below, then call turn_close."
	} else if len(review.open) > 0 {
		answer.TurnClose = "unresolved"
	}
	return string(answer.bytes()), nil
}

// turnDeclare applies a whole declaration or none of it. A bare id belongs to the lane's own `turn` assignment;
// `assignment/item` names a registered one. Waits are verified before the lock: a probe can take as long as the lock waits.
func turnDeclare(brain, lane string, now time.Time, items []turnCloseItem, probe func(*assignmentItem) assignmentRunSignal, g func(string) string) error {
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
	if err := assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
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
				if in.Lane == lane || lanes.get(in.Lane, "space") == "" || !RunIDPattern.MatchString(in.Run) || in.Terminal == "" {
					return errors.New(in.ID + ": waiting for another lane needs its `lane`, `terminal` and `run`")
				}
				i = assignmentItem{Reference: i.Reference, Lane: in.Lane, Pane: in.Terminal, Run: in.Run}
			}
			if i.Run == "" || i.Ended {
				return errors.New(in.ID + ": nothing verifiable to wait for; declare it open or human")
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
		}
		return true, nil
	})
}
