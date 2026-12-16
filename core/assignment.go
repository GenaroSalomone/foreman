package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Assignment state is separate from the reclaimable display ledger. Only a
// dispatch or an explicit ledger declaration creates work. Message text is not
// a source of work, identity, liveness, or delivery.
type assignment struct {
	Scope          string
	Order          string
	Epoch, Checked uint64
	Items          map[string]*assignmentItem
	Closed         bool
	GoalHuman      bool `json:",omitempty"` // explicit whole-goal blocker, not inherited from items
	Diagnostic     string
	Wake           string `json:",omitempty"` // the idle wake claimed and not yet seen in Pi's session (assignmentAck)
}

type assignmentItem struct {
	State, Reference, Run, Dir, Pane, Owner, Task string
	Lane                                          string // another lane's run this item waits for; its address is Pane, Run, Owner
	Until                                         time.Time
	Ended, Lapsed                                 bool
	MissingSince                                  *time.Time        `json:",omitempty"`
	TrackingLost                                  bool              `json:",omitempty"`
	Due                                           bool              // ended, lapsed or reported, and nobody has been asked about it yet
	Results                                       map[string]string // digest -> transport evidence, not report text
	Disposition                                   *idleDisposition  `json:",omitempty"`
}

type assignmentBook map[string]*assignment

var assignmentID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var assignmentHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

const assignmentGoal = "goal"
const assignmentTrackingGrace = time.Minute // rapid peeks in one turn do not establish sustained loss

func assignmentMode(g func(string) string) string {
	switch g("HW_CONTINUITY") {
	case "1", "observe":
		return "observe"
	case "enforce":
		return "enforce"
	default:
		return ""
	}
}

// assignmentLaneMode is the mode a lane really gets. Enforcement needs the lane's own `turn_close: enforce` in projects.json
// and a personal Pi brainer: an inherited HW_CONTINUITY=enforce alone selects nothing.
func assignmentLaneMode(brain, lane string, g func(string) string) string {
	mode := assignmentMode(g)
	if mode != "enforce" {
		return mode
	}
	if g("HW_PI_PROFILE") != "personal" {
		return ""
	}
	return assignmentTable(brain, g).get(lane, "turn_close")
}

func assignmentDigest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func assignmentTable(brain string, g func(string) string) *table {
	file := g("HW_PROJECTS_JSON")
	if file == "" {
		file = filepath.Join(brain, "projects.json")
	}
	if t, _ := loadTable(file, g("HOME")); t != nil {
		return t
	}
	return &table{}
}

func assignmentLane(brain, lane string, g func(string) string) bool {
	if !assignmentID.MatchString(lane) {
		return false
	}
	if assignmentTable(brain, g).get(lane, "account") != "personal" {
		return false
	}
	// Refuse paths that escape the brain through a lane symlink.
	base, e1 := filepath.EvalSymlinks(brain)
	dir, e2 := filepath.EvalSymlinks(filepath.Join(brain, lane))
	return e1 == nil && e2 == nil && dir == filepath.Join(base, lane)
}

func assignmentAddress(g func(string) string) string {
	if t := g("HC_TERMINAL_ID"); t != "" {
		return t
	}
	return g("HERDR_PANE_ID")
}

func assignmentBrainer(brain, lane, cwd string, g func(string) string) bool {
	if assignmentLaneMode(brain, lane, g) == "" || !assignmentLane(brain, lane, g) || g("HW_TASK") != "" || g("HW_RUN") != "" || g("PI_SUBAGENT_CHILD") != "" || g("CLAUDE_CODE_CHILD_SESSION") != "" || assignmentAddress(g) == "" {
		return false
	}
	want, err := filepath.EvalSymlinks(filepath.Join(brain, lane))
	if err != nil {
		return false
	}
	dir, err := filepath.EvalSymlinks(cwd)
	if err != nil || (dir != want && !strings.HasPrefix(dir, want+"/")) {
		return false
	}
	root := g("HW_BRAINER_DIR")
	if g("HW_PI_PROFILE") != "" {
		if g("HW_PI_PROFILE") != "personal" {
			return false
		}
	} else {
		root = g("CLAUDE_PROJECT_DIR")
	}
	root, err = filepath.EvalSymlinks(root)
	return err == nil && root == want && g("CLAUDE_CONFIG_DIR") == filepath.Join(g("HOME"), ".claude-personal")
}

// The lock covers both reconciliation and the durable mark. Keep it separate
// from the replaced inode. Missing state does not create a file on Stop.
func assignmentTxn(brain, lane string, create bool, f func(assignmentBook) (bool, error)) error {
	dir := filepath.Join(brain, lane)
	path := filepath.Join(dir, "assignments.json")
	if !create {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".assignments.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	deadline := time.Now().Add(200 * time.Millisecond)
	for {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if (!errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR)) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	b := assignmentBook{}
	raw, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(raw, &b) != nil || b == nil {
			return errors.New("invalid assignment state")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	changed, err := f(b)
	if err != nil || !changed {
		return err
	}
	raw, err = json.Marshal(b)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".assignments-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(raw, '\n'))
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}

// Dispatch joins an explicitly declared, unique item whose reference matches
// the brief slug. A dispatch with no declaration has unknown remaining scope.
func assignmentDispatch(brain, lane, run, dir, pane, owner, task string, g func(string) string) error {
	if !assignmentLane(brain, lane, g) || !RunIDPattern.MatchString(run) || !filepath.IsAbs(dir) || pane == "" || owner == "" || !isDir(dir) {
		return nil
	}
	return assignmentTxn(brain, lane, true, func(b assignmentBook) (bool, error) {
		var target *assignmentItem
		for _, a := range b {
			if a.Closed || a.Scope == "disposition" {
				continue
			}
			for _, i := range a.Items {
				if i.Run == run {
					return false, nil
				}
				if i.Reference == task && i.State == "open" {
					if target != nil {
						return false, errors.New("dispatch matches multiple items")
					}
					target = i
				}
			}
		}
		if target == nil {
			key := "run-" + run
			if b[key] != nil {
				return false, nil
			}
			target = &assignmentItem{}
			b[key] = &assignment{Scope: "unknown", Epoch: 1, Items: map[string]*assignmentItem{"dispatch": target}}
		}
		*target = assignmentItem{State: "running", Reference: task, Run: run, Dir: dir, Pane: pane, Owner: owner, Task: task}
		return true, nil
	})
}

func assignmentGeneration(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "task"))
	if errors.Is(err, os.ErrNotExist) {
		if isDir(dir) {
			return "1"
		}
		return ""
	}
	if err != nil {
		return ""
	}
	n := strings.TrimSpace(string(b))
	if n == "0" {
		return "1"
	}
	if assignmentPositiveSeq(n) {
		return n
	}
	return ""
}

var assignmentSeq = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)

func assignmentPositiveSeq(s string) bool { return assignmentSeq.MatchString(s) }

// Capture generation before transport, and revalidate afterwards. The outcome
// digest includes status and body, not the envelope or turn counter as identity.
func assignmentOutcome(brain, lane, run, dir, seq, pane, owner, task, status, digest, proof string, g func(string) string) error {
	if !assignmentLane(brain, lane, g) || !RunIDPattern.MatchString(run) || seq == "" || assignmentGeneration(dir) != seq || (status != "done" && status != "blocked") {
		return nil
	}
	return assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
		if assignmentGeneration(dir) != seq {
			return false, nil
		}
		for _, a := range b {
			if a.Closed || a.Scope == "disposition" {
				continue
			}
			for _, i := range a.Items {
				if i.Run != run || i.Dir != dir || i.Pane != pane || i.Owner != owner || i.Task != task {
					continue
				}
				k := seq + ":" + status + ":" + digest
				if old, exists := i.Results[k]; exists {
					if old != "unconfirmed" || proof == old {
						return false, nil
					}
				}
				if i.Results == nil {
					i.Results = map[string]string{}
				}
				i.Results[k] = proof
				// An unconfirmed send may never have landed: it is asked about at the next settlement, but the run keeps its state, so
				// its deadline and its end are still watched. A confirmed one can be recorded after the receiver settled: it is due.
				if (i.State == "running" || i.State == "wait" || i.State == "open") && proof != "unconfirmed" {
					i.State, i.Due, i.MissingSince, i.TrackingLost = "open", true, nil, false
				}
				a.Epoch++
				return true, nil
			}
		}
		return false, nil
	})
}

// --outcome explicitly classifies a direct report without modifying its bytes
// or transport. done-invoker supplies status only on its validated report-state
// path. An ordinary --report (including coordination) does not classify text.
func (c *chanSend) prepareAssignmentOutcome() {
	seq := c.assignmentSeq
	c.assignmentSeq = "" // set only after validation, even if argument parsing later refuses
	if c.assignmentDirect {
		if !c.isReport || c.vendor != "hc" || c.replyHold != "" || c.queue || c.reportState != "" {
			c.die("--outcome is for a direct HC --report, not a hold, queue or done-invoker report")
		}
	} else if c.reportProven && c.replyHold == "" {
		c.assignmentStatus = c.getenv("HW_ASSIGNMENT_REPORT_STATUS")
		c.assignmentHash = c.getenv("HW_ASSIGNMENT_REPORT_DIGEST")
	}
	if c.assignmentStatus != "done" && c.assignmentStatus != "blocked" {
		return
	}
	g := c.getenv
	if !RunIDPattern.MatchString(g("HW_RUN")) || !filepath.IsAbs(g("HW_WORKDIR")) || g("HW_INVOKER_PANE") != c.tgt || assignmentAddress(g) == "" {
		return
	}
	c.assignmentDir = filepath.Join(g("HW_WORKDIR"), ".hw", g("HW_RUN"))
	current := assignmentGeneration(c.assignmentDir)
	if c.assignmentDirect {
		if seq != current {
			return
		}
		c.assignmentHash = assignmentDigest(c.message)
	} else {
		if !assignmentHash.MatchString(c.assignmentHash) {
			return
		}
		state := c.assignmentDir
		if current != "1" {
			state = filepath.Join(state, "t"+current)
		}
		if state != c.reportState {
			return
		}
	}
	brain := g("HW_BRAIN_ROOT")
	if brain == "" {
		brain = filepath.Dir(c.binDir)
	}
	if !assignmentLane(brain, g("HW_PROJECT"), g) || !isFile(filepath.Join(brain, g("HW_PROJECT"), "assignments.json")) {
		return
	}
	if current == "" || !assignmentPaneOwns(g, assignmentAddress(g), g("HW_RUN"), c.tgt) {
		return
	}
	c.assignmentSeq = current
}

func (c *chanSend) recordAssignmentOutcome(rc int) {
	if c.assignmentSeq == "" || (rc != 0 && rc != 4 && rc != 5) {
		return
	}
	c.mu.Lock()
	sent := c.sent
	c.mu.Unlock()
	if sent == csNotSent {
		return
	}
	// Transport proof has its existing semantics; admission is never promoted to
	// receipt here (in particular, HC exit 5 and herdr admission).
	proof := "unconfirmed"
	if rc == 0 || rc == 4 {
		proof = "transport-accepted" // not a claim that the brainer read this payload
	}
	g := c.getenv
	brain := g("HW_BRAIN_ROOT")
	if brain == "" {
		brain = filepath.Dir(c.binDir)
	}
	if err := assignmentOutcome(brain, g("HW_PROJECT"), g("HW_RUN"), c.assignmentDir, c.assignmentSeq, assignmentAddress(g), c.tgt, g("HW_TASK"), c.assignmentStatus, c.assignmentHash, proof, g); err != nil {
		c.printf("channel-send: assignment gate could not record outcome (transport result unchanged)\n")
	}
}

func assignmentPaneOwns(g func(string) string, pane, run, owner string) bool {
	if g("HC_TERMINAL_ID") != "" {
		raw, ok := hcOut(400*time.Millisecond, "get", pane, "--json")
		m, valid := bjParseMap(raw, ok)
		return valid && hcStr(m, "address") == pane && hcStr(m, "state") == "live" && bjRaw(bjGet(m, "labels", "hw_run")) == run && bjRaw(bjGet(m, "labels", "hw_invoker")) == owner
	}
	c := newChanSend(io.Discard, io.Discard, g, strings.NewReader(""), false, false)
	raw, ok := c.herdr().stdout("agent", "get", pane)
	return ok && jqRawOr(raw, "", "result", "agent", "tokens", "hw_run") == run && jqRawOr(raw, "", "result", "agent", "tokens", "hw_invoker") == owner
}

type assignmentRunSignal uint8

const (
	runUnknown assignmentRunSignal = iota
	runKnown                       // verified identity, but no verified live return (e.g. own pane idle)
	runLive
	runReturned
)

// Missing probes and verified idle are not outcomes, and idle does not mean lost tracking.
func assignmentRunState(i *assignmentItem, g func(string) string, now time.Time) assignmentRunSignal {
	if i.Lane != "" {
		return assignmentForeignState(i, g)
	}
	if i.Dir == "" || assignmentGeneration(i.Dir) == "" {
		return runUnknown
	}
	w := &wenv{getenv: g}
	if swLiveHeavy(w, i.Dir, now, 900) {
		return runLive
	}
	var raw string
	var ok bool
	if strings.HasPrefix(i.Pane, "t") {
		raw, ok = hcOut(400*time.Millisecond, "get", i.Pane, "--json")
		m, valid := bjParseMap(raw, ok)
		if !valid || hcStr(m, "address") != i.Pane || bjRaw(bjGet(m, "labels", "hw_run")) != i.Run || bjRaw(bjGet(m, "labels", "hw_invoker")) != i.Owner {
			return runUnknown
		}
		switch hcStr(m, "state") {
		case "finished":
			return runReturned
		case "live":
			if bjRaw(bjGet(m, "status", "state")) == "working" {
				return runLive
			}
			return runKnown
		default:
			return runUnknown
		}
	}
	for _, key := range []string{"HERDR_SOCKET_PATH", "HERDR_ENV"} {
		if g(key) == "" {
			return runUnknown
		}
	}
	c := newChanSend(io.Discard, io.Discard, g, strings.NewReader(""), false, false)
	raw, ok = c.herdr().stdout("agent", "get", i.Pane)
	if !ok || jqRawOr(raw, "", "result", "agent", "tokens", "hw_run") != i.Run || jqRawOr(raw, "", "result", "agent", "tokens", "hw_invoker") != i.Owner {
		return runUnknown
	}
	s := jqRawOr(raw, "", "result", "agent", "agent_status")
	if s == "working" || s == "retry" {
		return runLive
	}
	return runKnown
}

// A wait for another lane names one HC terminal and the run it carries. It returns when that terminal finishes or
// publishes its report. Anything that cannot be read, or that answers for another run, is neither live nor returned.
func assignmentForeignState(i *assignmentItem, g func(string) string) assignmentRunSignal {
	raw, ok := hcOut(400*time.Millisecond, "get", i.Pane, "--json")
	m, valid := bjParseMap(raw, ok)
	label := func(k string) string {
		if v := bjGet(m, "labels", k); v != nil {
			return bjRaw(v)
		}
		return ""
	}
	if !valid || hcStr(m, "address") != i.Pane || label("hw_run") != i.Run || label("hw_project") != i.Lane || (i.Owner != "" && label("hw_invoker") != i.Owner) {
		return runUnknown
	}
	i.Owner = label("hw_invoker")
	state := hcStr(m, "state")
	if state == "finished" || label("hw_done_state") != "" {
		return runReturned
	}
	if state == "live" {
		return runLive
	}
	return runUnknown
}

// observeTracking only records confidence in the link; it never changes the run's state or report evidence.
func (i *assignmentItem) observeTracking(signal assignmentRunSignal, now time.Time) bool {
	if signal != runUnknown {
		changed := i.MissingSince != nil || i.TrackingLost
		i.MissingSince, i.TrackingLost = nil, false
		return changed
	}
	if i.MissingSince == nil {
		i.MissingSince = &now
		return true
	}
	if !i.TrackingLost && now.Sub(*i.MissingSince) >= assignmentTrackingGrace {
		i.TrackingLost = true
		return true
	}
	return false
}

// assignmentReview is what one reading of the lane's items found. ask names what nobody was asked about yet; open is
// every item with no cover now, asked or not; covered waits for a person, a live run or a deadline.
type assignmentReview struct {
	ask           string
	open, covered []string
	wakes         map[string]string // wake id -> what it asks; the same id until Pi acknowledges it
	settlements   map[string]string // wakes actually included in this settlement
}

// How a reading uses what it finds. Only a reading that really asks may spend the epoch.
const (
	assignmentPeek  = iota // record facts (a run ended, a wait lapsed); ask nothing
	assignmentClaim        // the settlement: ask for every unasked epoch
	assignmentWake         // the idle wake: ask only where a run ended or a wait lapsed
)

func assignmentCheck(brain, lane string, now time.Time, use int, probe func(*assignmentItem) assignmentRunSignal) (assignmentReview, error) {
	return assignmentCheckFor(brain, lane, dispositionOwner{}, now, use, probe)
}

func assignmentCheckFor(brain, lane string, owner dispositionOwner, now time.Time, use int, probe func(*assignmentItem) assignmentRunSignal) (assignmentReview, error) {
	var review assignmentReview
	// Probe outside the write lock so a transport completion can record an
	// outcome while this stop is checking the live return of another item.
	probeKey := func(i *assignmentItem) [5]string { return [5]string{i.Run, i.Lane, i.Dir, i.Pane, i.Owner} }
	probes := map[[5]string]*assignmentItem{}
	if err := assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
		for _, a := range b {
			if a.Closed {
				continue
			}
			for _, i := range a.Items {
				if i.State == "running" || i.State == "wait" {
					probes[probeKey(i)] = i
				}
			}
		}
		return false, nil
	}); err != nil {
		return review, err
	}
	signals := map[[5]string]assignmentRunSignal{}
	for k, i := range probes {
		signals[k] = probe(i)
	}
	var pending []string
	err := assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
		dirty := false
		for id, a := range b {
			if a.Closed {
				continue
			}
			if a.Scope == "disposition" {
				i := a.Items["executor"]
				if !owner.owns(i) || !i.Disposition.current(i.Dir) {
					continue
				}
			}
			var open []string
			nonfinal, due, returnCovered := false, false, false
			for key, i := range a.Items {
				if d := i.Disposition; d != nil {
					if now.Before(i.Until) {
						review.covered = append(review.covered, id+"/"+key+" ("+i.Pane+", held until "+i.Until.Format(time.RFC3339)+")")
						continue
					}
					label := id + "/" + key + " (" + i.Pane + " " + i.Task
					if !i.Until.IsZero() && d.PiRuntime == dispositionLegacyPi {
						// The idle recheck cannot make this adapter attest input.
						// Keep the obligation open without asking for another turn.
						if !i.Lapsed || i.Due || a.Wake != "" || a.Checked != a.Epoch {
							i.Lapsed, i.Due, a.Wake, a.Checked, dirty = true, false, "", a.Epoch, true
						}
						review.open = append(review.open, label+": retained: legacy Pi cannot attest the editor or input queue)")
						continue
					}
					if !i.Until.IsZero() && !i.Lapsed {
						i.Lapsed, i.Due, dirty = true, true, true
						a.Epoch++
					}
					nonfinal, due = true, i.Due
					open = append(open, key)
					review.open = append(review.open, label+")")
					continue
				}
				switch i.State {
				case "done", "dropped":
					continue
				case "human":
					nonfinal = true
					review.covered = append(review.covered, id+"/"+key+" (human)")
					continue // covers this item, not the assignment
				case "running", "wait":
					state, sampled := signals[probeKey(i)]
					if !sampled {
						nonfinal = true
						continue
					} // new dispatch during this settlement
					lapsed := i.State == "wait" && !now.Before(i.Until)
					if a.Scope == assignmentGoal && i.Run != "" && !i.Ended {
						wasLost := i.TrackingLost
						if i.observeTracking(state, now) {
							dirty = true
							if i.TrackingLost && !wasLost {
								a.Epoch++ // visible at idle, but not evidence to trigger a wake
							}
						}
					}
					if state == runReturned && !i.Ended || lapsed && !i.Lapsed { // once per transition
						i.Ended, i.Lapsed, i.Due = i.Ended || state == runReturned, lapsed, true
						a.Epoch++
						dirty = true
					}
					// A foreign wait was verified at declaration. Preserve it through a transient miss, not sustained loss.
					if !i.Ended && !lapsed && !i.TrackingLost && (state == runLive || i.Lane != "") {
						nonfinal, returnCovered = true, true
						review.covered = append(review.covered, id+"/"+key+" ("+i.State+")")
						continue
					}
				}
				nonfinal = true
				due = due || i.Due
				open = append(open, key)
				display := id + "/" + key
				if i.TrackingLost {
					display += " (tracking unverifiable)"
				}
				review.open = append(review.open, display)
			}
			goalOpen := a.Scope == assignmentGoal && !a.GoalHuman && (len(open) > 0 || !returnCovered)
			if a.Scope == assignmentGoal {
				switch {
				case goalOpen:
					review.open = append(review.open, id+" (goal)")
				case a.GoalHuman:
					review.covered = append(review.covered, id+" (goal: human)")
				default:
					review.covered = append(review.covered, id+" (goal: waiting)")
				}
			}
			unresolved := goalOpen || len(open) > 0
			if !unresolved && a.Diagnostic != "" {
				a.Diagnostic = ""
				dirty = true
			}
			account := func() string { // the one question about these items, at a settlement and in a wake
				if a.Scope == "disposition" {
					i := a.Items["executor"]
					return i.Disposition.ask(id, i)
				}
				sort.Strings(open)
				var facts string
				for _, key := range open {
					i := a.Items[key]
					if i.TrackingLost {
						facts += ". " + key + ": tracking unverifiable for run " + i.Run + " (neither exit nor delivery inferred; check the link, do not redispatch on this evidence)"
					} else if i.Ended && i.Lane == "" && i.Run != "" && len(i.Results) == 0 {
						facts += ". " + key + ": run " + i.Run + " ended with no recorded report in this assignment"
					}
				}
				if goalOpen {
					msg := id + ": parent goal still active; advance only an authorized next step, record a verifiable wait, use `ledger assign human " + id + " <reason>` for a whole-goal blocker, or `ledger assign close " + id + "` only if exhausted"
					if len(open) > 0 {
						msg += "; account for " + strings.Join(open, ", ")
					}
					return msg + facts
				}
				if a.Scope == "unknown" {
					return id + ": scope unknown; declare remaining items or close if exhausted (no delivery or abandonment inferred)" + facts
				}
				return id + ": account for " + strings.Join(open, ", ") + " (advance only with authorization, record a verifiable wait or human decision, or mark exhausted)" + facts
			}
			// A due goal settlement is also a durable wake until Pi records its entry.
			// Ordinary goal-only settlements must not create idle wakes.
			if use == assignmentClaim && a.Scope == assignmentGoal && due && unresolved && a.Checked != a.Epoch && a.Wake == "" {
				a.Wake = fmt.Sprintf("%s:%d", id, a.Epoch)
				dirty = true
			}
			if use == assignmentWake {
				if due && a.Checked != a.Epoch && (a.Wake == "" || a.Scope != assignmentGoal) {
					a.Wake = fmt.Sprintf("%s:%d", id, a.Epoch)
				} else if a.Wake != "" && !unresolved { // settled before it was ever delivered
					a.Wake = ""
					dirty = true
				}
			}
			if a.Wake != "" { // a peek names it too, so that an entry already in the session can be acknowledged
				if review.wakes == nil {
					review.wakes = map[string]string{}
				}
				review.wakes[a.Wake] = account()
			}
			if a.Checked == a.Epoch || use == assignmentPeek || use == assignmentWake && !due {
				continue
			}
			// A newer due transition cannot reuse an unacknowledged wake. Let Pi
			// acknowledge the old id first; the new epoch remains due for the next tick.
			if (use == assignmentWake || use == assignmentClaim && due) && a.Scope == assignmentGoal && a.Wake != "" && a.Wake != fmt.Sprintf("%s:%d", id, a.Epoch) {
				continue
			}
			if nonfinal && a.Scope == "unknown" && len(open) > 0 {
				a.Diagnostic = "scope-unknown"
				pending = append(pending, account())
			} else if unresolved {
				a.Diagnostic = "unaccounted"
				pending = append(pending, account())
			} else {
				continue
			}
			if use == assignmentClaim && a.Wake != "" {
				if a.Scope != assignmentGoal {
					a.Wake = "" // preserve the existing non-goal settlement behavior
				} else {
					if review.settlements == nil {
						review.settlements = map[string]string{}
					}
					review.settlements[a.Wake] = account()
				}
			}
			a.Checked = a.Epoch
			for _, i := range a.Items {
				i.Due = false
			}
			dirty = true
		}
		return dirty, nil
	})
	if err != nil {
		return assignmentReview{}, err
	}
	sort.Strings(pending)
	sort.Strings(review.open)
	sort.Strings(review.covered)
	if len(pending) > 0 {
		review.ask = "assignment gate: " + strings.Join(pending, "; ")
	}
	return review, nil
}

// assignmentAck drops the wakes whose entry is in Pi's session. A claim without one is delivered again, under its id.
func assignmentAck(brain, lane string, owner dispositionOwner, ids []string) error {
	return assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
		dirty := false
		for _, a := range b {
			if a.Scope == "disposition" && !owner.owns(a.Items["executor"]) {
				continue
			}
			for _, id := range ids {
				if a.Wake != "" && a.Wake == id {
					a.Wake, dirty = "", true
				}
			}
		}
		return dirty, nil
	})
}

// move changes an item's state. Work that comes back from a cover (a person, a valid wait) or from a final state is
// owed again, so it re-arms the check once; repeating the state it has re-arms nothing.
func (a *assignment) move(i *assignmentItem, state string) {
	covered := i.State == "human" || i.State == "done" || i.State == "dropped" || i.State == "wait" && !i.Ended && !i.Lapsed
	if state == "open" && covered || a.Scope == assignmentGoal && state != i.State && state != "wait" {
		a.Epoch++
	}
	if state != i.State {
		i.MissingSince, i.TrackingLost = nil, false
		if state == "open" || state == "wait" {
			a.GoalHuman = false
		}
	}
	if state != "open" {
		i.Due = false
	}
	i.State = state
}

func assignmentCommand(brain, lane, cwd string, args []string, g func(string) string) error {
	if !assignmentBrainer(brain, lane, cwd, g) {
		return errors.New("assignment pilot requires a verified personal brainer lane")
	}
	if len(args) < 3 || !assignmentID.MatchString(args[2]) || strings.HasPrefix(args[2], dispositionPrefix) {
		return errors.New("expected assign or item, action, and stable assignment ID")
	}
	return assignmentTxn(brain, lane, true, func(b assignmentBook) (bool, error) {
		verb, action, id := args[0], args[1], args[2]
		a := b[id]
		if verb == "assign" && action == "add" && len(args) == 5 && (args[3] == "complete" || args[3] == "unknown" || args[3] == assignmentGoal && id != turnCloseAssignment) && strings.TrimSpace(args[4]) != "" && a == nil && !strings.HasPrefix(id, "run-") {
			b[id] = &assignment{Scope: args[3], Order: assignmentDigest(args[4]), Epoch: 1, Items: map[string]*assignmentItem{}}
			return true, nil
		}
		if a == nil || a.Closed {
			return false, errors.New("no open assignment with that ID")
		}
		if verb == "assign" && action == "scope" && len(args) == 5 && strings.TrimSpace(args[4]) != "" {
			if args[3] == assignmentGoal && id != turnCloseAssignment {
				if a.Scope != assignmentGoal || a.GoalHuman {
					a.Epoch++
				}
				a.GoalHuman = false
			} else if args[3] != "complete" || a.Scope == assignmentGoal {
				return false, errors.New("invalid assignment scope; a goal needs explicit settlement")
			}
			a.Scope, a.Order = args[3], assignmentDigest(args[4])
			return true, nil
		}
		closing := action == "close" && len(args) == 3
		wholeHuman := action == "human" && a.Scope == assignmentGoal && len(args) == 4 && strings.TrimSpace(args[3]) != ""
		if verb == "assign" && (closing || wholeHuman) {
			for _, i := range a.Items {
				if i.State != "done" && i.State != "dropped" && !(wholeHuman && i.State == "human") {
					return false, errors.New("assignment has open items")
				}
			}
			a.Closed, a.GoalHuman, a.Wake = closing, wholeHuman, ""
			return true, nil
		}
		if verb != "item" || len(args) < 4 || !assignmentID.MatchString(args[3]) {
			return false, errors.New("expected item action assignment-id item-id")
		}
		key := args[3]
		i := a.Items[key]
		if action == "add" && i == nil && (len(args) == 4 || len(args) == 5 && assignmentID.MatchString(args[4])) {
			i = &assignmentItem{State: "open"}
			if len(args) == 5 {
				i.Reference = args[4]
			}
			a.Items[key] = i
			a.GoalHuman = false
			a.Epoch++ // work nobody was asked about, even in an assignment already checked
			return true, nil
		}
		if i == nil {
			return false, errors.New("unknown assignment item")
		}
		switch action {
		case "human", "dropped":
			if len(args) == 5 && strings.TrimSpace(args[4]) != "" {
				a.move(i, action)
				return true, nil
			}
		case "done", "open":
			if len(args) == 4 {
				a.move(i, action)
				return true, nil
			}
		case "wait":
			now := time.Now()
			if len(args) == 5 && i.Run != "" && !i.Ended {
				until, err := time.Parse(time.RFC3339, args[4])
				if err == nil && until.After(now) && until.Sub(now) <= time.Hour {
					if assignmentRunState(i, g, now) == runLive {
						a.move(i, "wait")
						i.Until, i.Lapsed, i.MissingSince, i.TrackingLost = until, false, nil, false
						return true, nil
					}
				}
			}
		}
		return false, errors.New("invalid item transition or no verified live return")
	})
}
