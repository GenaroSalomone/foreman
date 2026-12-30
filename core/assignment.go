package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"hwcore/invokers"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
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
	Wake           string                          `json:",omitempty"` // the idle wake claimed and not yet seen in Pi's session (assignmentAck)
	Escalated      map[string]assignmentEscalation `json:",omitempty"` // survives staging, which replaces the item
}

type assignmentItem struct {
	State, Reference, Run, Dir, Pane, Owner, Task string
	Lane                                          string // another lane's run this item waits for; its address is Pane, Run, Owner
	Until                                         time.Time
	Ended, Lapsed                                 bool
	MissingSince                                  *time.Time                        `json:",omitempty"`
	TrackingLost                                  bool                              `json:",omitempty"`
	Due                                           bool                              // ended, lapsed or reported, and nobody has been asked about it yet
	Results                                       map[string]string                 // digest -> transport or approval merge evidence, not report text
	Disposition                                   *idleDisposition                  `json:",omitempty"`
	Seq                                           string                            `json:",omitempty"`
	Next                                          string                            `json:",omitempty"` // build's own explicit reservation, even after discharge
	Review                                        *invokers.AssignmentReviewVerdict `json:",omitempty"`
	Reservation                                   *assignmentReservation            `json:",omitempty"`
	Revocation                                    string                            `json:",omitempty"`
	TurnHold                                      string                            `json:",omitempty"` // digest of the cited live order
	HumanOrders                                   *[]string                         `json:",omitempty"` // live order digests when marked human
	TurnDue                                       bool                              `json:",omitempty"` // reopened even after the wake was claimed
}

type assignmentReservation struct {
	Order, Build, BuildDir string
	BuildSeq               string `json:",omitempty"`
	Asked, Ready           bool   `json:",omitempty"`
}

func (i *assignmentItem) reservationRefusal(lane string) string {
	if i.Review != nil {
		return "reserved " + assignmentApprovedReviews + "/" + i.Reference + " (approved head " + i.Review.Head + "): cleared by a linked dispatch naming " + i.Reference + " in base, round_of or next, or explicit revocation"
	}
	return "reserved " + i.Reference + " (order:" + i.Reservation.Order + "): cleared by a linked `hw " + lane + " " + i.Reference + "` dispatch or explicit revocation"
}

func (i *assignmentItem) guardReservation(lane, state string) error {
	if i.Reservation != nil && state != "open" {
		return errors.New(i.reservationRefusal(lane))
	}
	return nil
}

type assignmentEscalation struct {
	At        time.Time
	Reference string
	Head      string `json:",omitempty"`
	Order     string `json:",omitempty"`
	Build     string `json:",omitempty"`
	Run       string `json:",omitempty"`
	Seq       string `json:",omitempty"`
	WakeItem  bool   `json:",omitempty"` // no reservation; binds to the returned item generation
	Delivery  string `json:",omitempty"` // owed continuation, owed notice, or proven delivery
}

func (a *assignment) escalate(key string, i *assignmentItem, at time.Time) {
	if a.Escalated == nil {
		a.Escalated = make(map[string]assignmentEscalation)
	}
	if !a.Escalated[key].matches(i) {
		a.Escalated[key] = escalationFor(i, at)
	}
}

func escalationFor(i *assignmentItem, at time.Time) assignmentEscalation {
	e := assignmentEscalation{At: at, Reference: i.Reference}
	if i.Review != nil {
		e.Head = i.Review.Head
	} else if r := i.Reservation; r != nil {
		e.Order, e.Build, e.Run, e.Seq = r.Order, r.Build, filepath.Base(r.BuildDir), orDefaultStr(r.BuildSeq, "1")
	} else {
		e.WakeItem, e.Run, e.Seq = true, i.Run, orDefaultStr(i.Seq, "1")
	}
	return e
}

func (e assignmentEscalation) matches(i *assignmentItem) bool {
	if i == nil || (i.Reservation == nil) != e.WakeItem {
		return false
	}
	if e.Head != "" {
		return i.Review != nil && assignmentSameReviewHead(e.Head, i.Review.Head)
	}
	e.Delivery = "" // delivery state is not part of the item generation
	return i.Review == nil && e == escalationFor(i, e.At)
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
	return assignmentTable(brain, g).Get(lane, "turn_close")
}

func assignmentDigest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func assignmentTable(brain string, g func(string) string) *lanes.Table {
	file := g("HW_PROJECTS_JSON")
	if file == "" {
		file = filepath.Join(brain, "projects.json")
	}
	if t, _ := lanes.LoadTable(file, g("HOME")); t != nil {
		return t
	}
	return &lanes.Table{}
}

func assignmentLane(brain, lane string, g func(string) string) bool {
	if !obligationEnabled(brain, lane) && assignmentTable(brain, g).Get(lane, "account") != "personal" {
		return false
	}
	return assignmentLanePath(brain, lane)
}

func assignmentLanePath(brain, lane string) bool {
	if !assignmentID.MatchString(lane) {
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
	return assignmentBrainerFor(brain, lane, cwd, g, false)
}

func assignmentBrainerFor(brain, lane, cwd string, g func(string) string, work bool) bool {
	if !work && (assignmentLaneMode(brain, lane, g) == "" || !assignmentLane(brain, lane, g)) || !assignmentLanePath(brain, lane) || g("HW_TASK") != "" || g("HW_RUN") != "" || g("PI_SUBAGENT_CHILD") != "" || assignmentAddress(g) == "" {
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
	personal := assignmentTable(brain, g).Get(lane, "account") == "personal"
	pi := g("HW_PI_PROFILE") != ""
	if pi {
		// a Pi left over on a lane that moved off the personal account must not claim beside the new brainer
		if (!work || personal) && (g("HW_PI_PROFILE") != "personal" || !personal) || g("CLAUDE_CODE_CHILD_SESSION") != "" {
			return false
		}
	}
	if bound := g("HW_BRAINER_DIR"); (pi || bound != "") && !sameDir(bound, want) {
		return false
	}
	// A Claude brainer, on whichever account the lane declares (the unmigrated pilot's lane is personal: assignmentLane).
	// Claude Code sets CLAUDE_CODE_CHILD_SESSION=1 in every Bash tool (measured 2.1.354, main and subagent alike) and
	// gives it no CLAUDE_PROJECT_DIR, so a migrated lane asks for neither. A subagent therefore passes as its brainer,
	// on purpose: the env cannot tell them apart and it acts under that brainer's authority.
	project := g("CLAUDE_PROJECT_DIR")
	if !pi && !work && !obligationEnabled(brain, lane) && (g("CLAUDE_CODE_CHILD_SESSION") != "" || project == "") {
		return false
	}
	if !pi && project != "" && !sameDir(project, want) {
		return false
	}
	if (work || obligationEnabled(brain, lane)) && namedForAnother(lane, g) {
		return false // another lane's brainer that cd'd into this one
	}
	cfg, home := g("CLAUDE_CONFIG_DIR"), g("HOME")
	if personal {
		return cfg == filepath.Join(home, ".claude-personal")
	}
	return cfg == "" || cfg == filepath.Join(home, ".claude")
}

// namedForAnother: hc names a brainer's terminal brain-<lane> (bin/ledger brainer_lane reads the same). An hc that does
// not answer (down, unknown terminal, a herdr pane) is no evidence of another lane: the cwd decides, because refusing
// there would switch the loop off in silence.
func namedForAnother(lane string, g func(string) string) bool {
	t := g("HC_TERMINAL_ID")
	if t == "" {
		return false
	}
	m := hcDoc(t)
	return m != nil && hcStr(m, "name") != "brain-"+lane
}

// The lock covers both reconciliation and the durable mark. Keep it separate
// from the replaced inode. Missing state does not create a file on Stop.
func assignmentTxn(brain, lane string, create bool, f func(assignmentBook) (bool, error)) error {
	return assignmentFileTxn(brain, lane, "assignments.json", create, func(raw []byte) ([]byte, error) {
		b := assignmentBook{}
		if raw != nil && (json.Unmarshal(raw, &b) != nil || b == nil) {
			return nil, errors.New("invalid assignment state")
		}
		changed, err := f(b)
		if err != nil || !changed {
			return nil, err
		}
		return json.Marshal(b)
	})
}

var assignmentLockWait = 5 * time.Second

// Use the same lane lock for legacy and migrated books. A nil replacement
// (with no error) is a read or a replay, not a new write.
func assignmentFileTxn(brain, lane, name string, create bool, f func([]byte) ([]byte, error)) error {
	dir := filepath.Join(brain, lane)
	path := filepath.Join(dir, name)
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
	deadline := time.Now().Add(assignmentLockWait)
	for {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if time.Now().After(deadline) {
			holder, _ := io.ReadAll(lock)
			return fmt.Errorf("%s was held for over %s by %s: %w", lock.Name(), assignmentLockWait,
				orDefaultStr(strings.TrimSpace(string(holder)), "an unnamed process"), err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Name the holder for whoever gives up waiting; it is a diagnostic only.
	if lock.Truncate(0) == nil {
		_, _ = lock.WriteAt([]byte(fmt.Sprintf("pid %d (%s)\n", os.Getpid(), strings.Join(os.Args[:min(len(os.Args), 4)], " "))), 0)
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	raw, err = f(raw)
	if err != nil || raw == nil {
		return err
	}
	return writeAssignmentFile(path, raw)
}

func writeAssignmentFile(path string, raw []byte) error {
	dir := filepath.Dir(path)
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
func assignmentDispatch(brain, lane, run, dir, pane, owner, task string, g func(string) string, next, order string, reviewer bool) error {
	return assignmentRegister(brain, lane, run, "1", dir, pane, owner, task, task, g, next, order, reviewer)
}

func assignmentRegister(brain, lane, run, seq, dir, pane, owner, task, physicalTask string, g func(string) string, next, order string, reviewer bool) error {
	_, err := assignmentStage(brain, lane, run, seq, dir, pane, owner, task, physicalTask, g, next, order, reviewer)
	return err
}

// An admission failure may undo only the items it staged, and only while
// they are unchanged. Never roll back a possibly delivered brief.
func assignmentStage(brain, lane, run, seq, dir, pane, owner, task, physicalTask string, g func(string) string, next, order string, reviewer bool) (func() error, error) {
	if !assignmentLane(brain, lane, g) || !RunIDPattern.MatchString(run) || !assignmentPositiveSeq(seq) || !filepath.IsAbs(dir) || owner == "" || !isDir(dir) {
		if next != "" {
			return nil, errors.New("cannot bind next reservation to this run")
		}
		return nil, nil
	}
	type change struct {
		id, key string
		before  *assignmentItem
		after   assignmentItem
	}
	var changes []change
	set := func(id, key string, a *assignment, after assignmentItem) {
		changes = append(changes, change{id, key, a.Items[key], after})
		a.Items[key] = &after
	}
	err := assignmentTxn(brain, lane, true, func(b assignmentBook) (bool, error) {
		var parent *assignment
		var target, planned *assignmentItem
		var id, key, plannedID, plannedKey string
		var plannedParent *assignment
		for aid, a := range b {
			if a.Closed || a.Scope == "disposition" || aid == assignmentApprovedReviews {
				continue
			}
			for iid, i := range a.Items {
				if i.Run == run && orDefaultStr(i.Seq, "1") == seq {
					return false, nil
				}
				if next != "" && i.Reference == next && i.State != "done" && i.State != "dropped" {
					if planned != nil || i.State != "open" || i.Run != "" || i.Reservation != nil {
						return false, errors.New("next reservation conflicts with an existing item for " + next)
					}
					planned, plannedParent, plannedID, plannedKey = i, a, aid, iid
				}
				if i.Reference == task && (i.State == "open" || i.Reservation != nil && i.State == "pending") {
					if target != nil {
						return false, errors.New("dispatch matches multiple items")
					}
					parent, target, id, key = a, i, aid, iid
				}
			}
		}
		if target != nil && plannedParent != nil && plannedParent != parent {
			return false, errors.New("next reservation belongs to another assignment: " + next)
		}
		if target == nil {
			id, key = "run-"+run, "dispatch"
			if seq != "1" {
				id += "-t" + seq
			}
			if b[id] != nil {
				return false, nil
			}
			parent = &assignment{Scope: "unknown", Epoch: 1, Items: map[string]*assignmentItem{}}
			if reviewer {
				parent.Scope = "review" // durable evidence source, not a new goal
			}
			b[id] = parent
		}
		set(id, key, parent, assignmentItem{State: "running", Reference: task, Run: run, Dir: dir, Pane: pane, Owner: owner, Task: physicalTask, Seq: seq, Next: next})
		if next != "" {
			if planned == nil {
				plannedID, plannedKey, plannedParent = id, next, parent
				for n := 2; parent.Items[plannedKey] != nil; n++ {
					plannedKey = fmt.Sprintf("next-%d", n)
				}
			}
			set(plannedID, plannedKey, plannedParent, assignmentItem{State: "pending", Reference: next, Reservation: &assignmentReservation{Order: order, Build: task, BuildDir: dir, BuildSeq: seq}})
		}
		return true, nil
	})
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	rollback := func() error {
		return assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
			for _, c := range changes {
				a := b[c.id]
				if a == nil || !reflect.DeepEqual(a.Items[c.key], &c.after) {
					return false, errors.New("staged assignment changed before delivery failure could be reconciled")
				}
			}
			for _, c := range changes {
				a := b[c.id]
				if c.before != nil {
					a.Items[c.key] = c.before
				} else {
					delete(a.Items, c.key)
					if len(a.Items) == 0 && strings.HasPrefix(c.id, "run-") {
						delete(b, c.id)
					}
				}
			}
			return true, nil
		})
	}
	return rollback, nil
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
func assignmentOutcome(brain, lane, run, dir, seq, pane, owner, task, status, digest, proof string, g func(string) string, envelope string) error {
	if !assignmentLane(brain, lane, g) || !RunIDPattern.MatchString(run) || seq == "" || assignmentGeneration(dir) != seq || (status != "done" && status != "blocked") {
		return nil
	}
	if obligationEnabled(brain, lane) {
		id, report := workIdentity{run, seq, dir, pane, owner, task}, workReport{status, digest}
		switch proof {
		case "unconfirmed":
			return stageUnconfirmedWorkReport(brain, lane, id, report, envelope)
		case "transport-accepted":
			return obligationReport(brain, lane, id, report, envelope)
		default:
			return nil
		}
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
				if i.Run != run || i.Dir != dir || i.Pane != "" && i.Pane != pane || i.Owner != owner || i.Task != task || i.Seq != "" && i.Seq != seq {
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
	lane := g("HW_PROJECT")
	if !assignmentLane(brain, lane, g) || !obligationEnabled(brain, lane) && !isFile(filepath.Join(brain, lane, "assignments.json")) {
		return
	}
	if current == "" {
		return
	}
	id := workIdentity{g("HW_RUN"), current, c.assignmentDir, assignmentAddress(g), c.tgt, g("HW_TASK")}
	followWorkOwner(brain, lane, c.assignmentDir, current, id.Pane, id.Owner, g)
	owns, answered := assignmentPaneOwns(g, id.Pane, id.Run, id.Owner)
	if !owns && (!answered || !obligationEnabled(brain, lane) || !workReportPaneOwns(brain, lane, id, g)) {
		c.assignmentNoAnswer = c.assignmentDirect && !answered
		return
	}
	if obligationEnabled(brain, lane) {
		c.assignmentHash = assignmentDigest(c.message) // the exact durable payload, on every route
	}
	c.assignmentSeq = current
}

func (c *chanSend) recordAssignmentOutcome(rc int) error {
	if rc != 0 && rc != 5 && (rc != 4 || c.vendor == "herdr") {
		return nil
	}
	c.mu.Lock()
	sent := c.sent
	c.mu.Unlock()
	if sent == csNotSent {
		return nil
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
	lane := g("HW_PROJECT")
	if c.assignmentSeq == "" {
		var dir string
		switch {
		case c.assignmentNoAnswer:
			dir = c.assignmentDir
		case c.reportProven && c.reportState != "":
			dir = t3RunDir(c.reportState)
		}
		if dir != "" && obligationEnabled(brain, lane) {
			b, err := readWorkBook(brain, lane)
			if err != nil {
				return err
			}
			if b.attempt(brain, lane, filepath.Base(dir)+"/"+assignmentGeneration(dir)) != nil {
				if c.assignmentNoAnswer {
					return errors.New("hc did not say who sent it, so the report was not recorded; it can be sent again")
				}
				return errors.New("exact executor report authentication was unavailable")
			}
		}
		return nil
	}
	var envelope string
	header, _, _ := strings.Cut(c.message, "\n\n")
	if match := reEnvelope.FindStringSubmatch(header); len(match) != 0 {
		envelope = match[1]
	}
	err := assignmentOutcome(brain, lane, g("HW_RUN"), c.assignmentDir, c.assignmentSeq, assignmentAddress(g), c.tgt, g("HW_TASK"), c.assignmentStatus, c.assignmentHash, proof, g, envelope)
	if err != nil && !obligationEnabled(brain, lane) {
		c.printf("channel-send: assignment gate could not record outcome (transport result unchanged)\n")
		return nil
	}
	return err
}

// A report proves its executor once, so a slow hc may take its time. Lookups
// that run per item at a turn end keep their short limit.
func assignmentPaneOwns(g func(string) string, pane, run, owner string) (owns, answered bool) {
	if g("HC_TERMINAL_ID") != "" {
		raw, ok := hcOut(hcReadTimeout, "get", pane, "--json")
		m, valid := bjParseMap(raw, ok)
		return valid && hcStr(m, "address") == pane && hcStr(m, "state") == "live" && bjRaw(proc.BjGet(m, "labels", "hw_run")) == run && bjRaw(proc.BjGet(m, "labels", "hw_invoker")) == owner, valid
	}
	c := newChanSend(io.Discard, io.Discard, g, strings.NewReader(""), false, false)
	raw, ok := c.herdr().Stdout("agent", "get", pane)
	return ok && jqRawOr(raw, "", "result", "agent", "tokens", "hw_run") == run && jqRawOr(raw, "", "result", "agent", "tokens", "hw_invoker") == owner, ok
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
	if i.Pane == "" && i.Run != "" && i.Dir != "" {
		bound := *i
		bound.Pane = receiptValue(i.Dir, "pane") // HC learns the address only after hc run
		i = &bound
	}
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
		if !valid || hcStr(m, "address") != i.Pane || bjRaw(proc.BjGet(m, "labels", "hw_run")) != i.Run || bjRaw(proc.BjGet(m, "labels", "hw_invoker")) != i.Owner {
			return runUnknown
		}
		switch hcStr(m, "state") {
		case "finished":
			return runReturned
		case "live":
			if bjRaw(proc.BjGet(m, "status", "state")) == "working" {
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
	raw, ok = c.herdr().Stdout("agent", "get", i.Pane)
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
		if v := proc.BjGet(m, "labels", k); v != nil {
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
	ask            string
	open, covered  []string
	dueSteps       []string          // un-escalated due steps, independent of the ask epoch
	escalated      []string          // durable marks, including those awaiting admission of a staged dispatch
	escalationKeys map[string]string // current generations selected by this review
	wakes          map[string]string // wake id -> what it asks; the same id until Pi acknowledges it
	settlements    map[string]string // wakes actually included in this settlement
}

// How a reading uses what it finds. Only a reading that really asks may spend the epoch.
const (
	assignmentPeek     = iota // record facts (a run ended, a wait lapsed); ask nothing
	assignmentClaim           // the settlement: ask for every unasked epoch
	assignmentWake            // the idle wake: ask only where a run ended or a wait lapsed
	assignmentEscalate        // terminal Stop: peek and persist still-due reservations, never claim a wake
)

func assignmentCheck(brain, lane string, now time.Time, use int, probe func(*assignmentItem) assignmentRunSignal) (assignmentReview, error) {
	return assignmentCheckFor(brain, lane, dispositionOwner{}, now, use, probe, nil, nil)
}

func assignmentCheckFor(brain, lane string, owner dispositionOwner, now time.Time, use int, probe func(*assignmentItem) assignmentRunSignal, verdicts assignmentReviewEvidence, g func(string) string) (assignmentReview, error) {
	var review assignmentReview
	// Probe outside the write lock so a transport completion can record an
	// outcome while this stop is checking the live return of another item.
	probes := map[[5]string]*assignmentItem{}
	var snapshot assignmentBook
	if err := assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
		snapshot = b
		for _, a := range b {
			if a.Closed || a.Scope == "review" {
				continue
			}
			for _, i := range a.Items {
				if i.State == "running" || i.State == "wait" {
					probes[i.probeKey()] = i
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
	approvals := assignmentApprovals(brain, lane, snapshot)
	managed := g != nil && assignmentLaneMode(brain, lane, g) == "enforce"
	var admitted map[[3]string]bool
	if verdicts != nil || managed {
		admitted = assignmentEscalationAdmissions(brain, lane, snapshot, g)
	}
	claiming := use == assignmentClaim || use == assignmentWake
	var pending []string
	err := assignmentTxn(brain, lane, len(verdicts) != 0, func(b assignmentBook) (bool, error) {
		var orders turnOrders
		if managed {
			var err error
			if orders, err = turnOrdersFor(brain, lane, now, b); err != nil {
				return false, err
			}
		}
		dirty := assignmentReconcileReviews(b, verdicts)
		for id, a := range b {
			for key, e := range a.Escalated {
				if verdicts != nil || managed && e.WakeItem {
					i := a.Items[key]
					switch {
					case e.matches(i):
					case i != nil && (i.Revocation != "" || i.Reservation != nil || e.Head != "" ||
						i.Reference == e.Reference && admitted[[3]string{i.Run, orDefaultStr(i.Seq, "1"), i.Task}]):
						delete(a.Escalated, key)
						dirty = true
						continue
					}
					review.escalated = append(review.escalated, id+"/"+key)
				}
			}
			if a.Closed || a.Scope == "review" || id == assignmentApprovedReviews && verdicts == nil {
				continue
			}
			if a.Scope == "disposition" {
				i := a.Items["executor"]
				if !owner.owns(i) || !i.Disposition.current(i.Dir) {
					continue
				}
			}
			var open []string
			dueItems := map[string]bool{}
			var newlyDue []*assignmentReservation
			nonfinal, due, returnCovered, readyReservation, escalatedOpen := false, false, false, false, false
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
				if managed {
					dirty = orders.reopen(a, i) || dirty
					if i.TurnHold != "" {
						nonfinal, returnCovered = true, true
						review.covered = append(review.covered, id+"/"+key+" (ledger hold)")
						continue
					}
				}
				switch i.State {
				case "done", "dropped":
					continue
				case "pending":
					r := i.Reservation
					if r == nil || !r.Ready && !approvals[r.buildRun()] {
						nonfinal, returnCovered = true, true
						review.covered = append(review.covered, id+"/"+key+" (reservation pending build approval)")
						continue
					}
				case "human":
					nonfinal = true
					review.covered = append(review.covered, id+"/"+key+" (human)")
					continue // covers this item, not the assignment
				case "running", "wait":
					state, sampled := signals[i.probeKey()]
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
				display := id + "/" + key
				mark := a.Escalated[key]
				escalated := (verdicts != nil || managed && mark.WakeItem) && mark.matches(i)
				if managed && (i.Reservation != nil || i.turnWakeDue(now)) {
					dueItems[key] = true
				}
				if i.Reservation != nil && !escalated {
					if use == assignmentEscalate {
						a.escalate(key, i, now)
						review.escalated = append(review.escalated, display)
						escalated, dirty = true, true
					} else {
						review.dueSteps = append(review.dueSteps, display)
						if r := i.Reservation; claiming && i.State == "pending" {
							if !r.Ready {
								r.Ready, dirty = true, true
							}
							readyReservation = true
							if !r.Asked {
								newlyDue = append(newlyDue, r)
							}
						}
					}
				}
				if escalated {
					escalatedOpen = true
				} else {
					open = append(open, key)
				}
				if i.Review != nil {
					display += " (approved head " + i.Review.Head + ")"
				}
				if i.TrackingLost {
					display += " (tracking unverifiable)"
				}
				review.open = append(review.open, display)
			}
			if len(newlyDue) > 0 {
				if a.Checked == a.Epoch {
					a.Epoch++
					dirty = true
				}
			}
			isGoal := a.Scope == assignmentGoal && id != assignmentApprovedReviews
			goalOpen := isGoal && !a.GoalHuman && (len(open) > 0 || !returnCovered && !escalatedOpen)
			if isGoal {
				switch {
				case goalOpen || escalatedOpen && !a.GoalHuman:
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
					if i.Reservation != nil {
						facts += ". " + i.reservationRefusal(lane)
					} else if dueItems[key] {
						facts += ". " + id + "/" + key + ": cleared by a linked dispatch or recorded revocation"
					}
					if dueItems[key] {
						facts += "; to hold, " + turnHoldInstruction(id+"/"+key)
					}
					if i.TrackingLost {
						facts += ". " + key + ": tracking unverifiable for run " + i.Run + " (neither exit nor delivery inferred; check the link, do not redispatch on this evidence)"
					} else if i.Ended && i.Lane == "" && i.Run != "" && len(i.Results) == 0 {
						facts += ". " + key + ": run " + i.Run + " ended with no recorded report in this assignment"
					}
				}
				if id == assignmentApprovedReviews {
					return strings.TrimPrefix(facts, ". ")
				}
				if goalOpen {
					msg := id + ": parent goal still active"
					if len(dueItems) == 0 {
						msg += "; advance only an authorized next step, record a verifiable wait, use `ledger assign human " + id + " <reason>` for a whole-goal blocker, or `ledger assign close " + id + "` only if exhausted"
					}
					if len(open) > 0 {
						msg += "; account for " + strings.Join(open, ", ")
					}
					return msg + facts
				}
				if a.Scope == "unknown" {
					return id + ": scope unknown; declare remaining items or close if exhausted (no delivery or abandonment inferred)" + facts
				}
				if len(dueItems) != 0 {
					return id + ": account for " + strings.Join(open, ", ") + facts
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
					a.Wake, dirty = "", true
				}
			}
			if a.Wake != "" { // a peek names it too, so that an entry already in the session can be acknowledged
				if review.wakes == nil {
					review.wakes = map[string]string{}
				}
				review.wakes[a.Wake] = account()
			}
			if a.Checked == a.Epoch && use == assignmentClaim && readyReservation {
				// Explicit settlement keeps asking about the owed step; it does
				// not re-arm a scheduled wake or advance the assignment epoch.
				pending = append(pending, account())
			}
			if a.Checked == a.Epoch || !claiming || use == assignmentWake && !due {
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
			for _, r := range newlyDue {
				r.Asked = true
			}
			for _, i := range a.Items {
				i.Due = false
			}
			dirty = true
		}
		if len(review.escalated) > 0 {
			review.escalationKeys = make(map[string]string)
			for _, id := range review.escalated {
				name, key, _ := strings.Cut(id, "/")
				if turnAttentionOpen(b[name], key) {
					review.escalationKeys[id] = turnAttentionKey(id, b[name].Escalated[key])
				}
			}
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

// probeKey is what a live probe of an item answered for.
func (i *assignmentItem) probeKey() [5]string {
	return [5]string{i.Run, i.Lane, i.Dir, i.Pane, i.Owner}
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
		i.Due, i.TurnDue = false, false
	}
	i.TurnHold, i.HumanOrders = "", nil
	i.State = state
}

func assignmentCommand(brain, lane, cwd string, args []string, g func(string) string) error {
	if obligationEnabled(brain, lane) {
		return errors.New("legacy assignment declarations are disabled after migration; use ledger work")
	}
	if !assignmentBrainer(brain, lane, cwd, g) {
		return errors.New("assignment pilot requires a verified personal brainer lane")
	}
	if len(args) < 3 || !assignmentID.MatchString(args[2]) || strings.HasPrefix(args[2], dispositionPrefix) {
		return errors.New("expected assign or item, action, and stable assignment ID")
	}
	verdicts := assignmentReviewVerdicts(brain, lane, g)
	// hc answers before the lock is taken; an item that changed meanwhile is unknown.
	var probed [5]string
	signal := runUnknown
	if args[0] == "item" && len(args) >= 4 && slices.Contains([]string{"done", "dropped", "human", "revoke", "wait"}, args[1]) {
		var item *assignmentItem
		if err := assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
			if a := b[args[2]]; a != nil {
				item = a.Items[args[3]]
			}
			return false, nil
		}); err != nil {
			return err
		}
		if item != nil {
			probed, signal = item.probeKey(), assignmentRunState(item, g, time.Now())
		}
	}
	runState := func(i *assignmentItem) assignmentRunSignal {
		if i.probeKey() == probed {
			return signal
		}
		return runUnknown
	}
	return assignmentTxn(brain, lane, true, func(b assignmentBook) (bool, error) {
		assignmentReconcileReviews(b, verdicts)
		verb, action, id := args[0], args[1], args[2]
		a := b[id]
		if verb == "assign" && action == "add" && len(args) == 5 && (args[3] == "complete" || args[3] == "unknown" || args[3] == assignmentGoal && id != turnCloseAssignment) && strings.TrimSpace(args[4]) != "" && a == nil && !strings.HasPrefix(id, "run-") && id != assignmentApprovedReviews {
			b[id] = &assignment{Scope: args[3], Order: assignmentDigest(args[4]), Epoch: 1, Items: map[string]*assignmentItem{}}
			return true, nil
		}
		if a == nil || a.Closed {
			return false, errors.New("no open assignment with that ID")
		}
		if verb == "assign" && action == "scope" && len(args) == 5 && strings.TrimSpace(args[4]) != "" && id != assignmentApprovedReviews {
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
			hasOpen := false
			var reserved []string
			for _, i := range a.Items {
				if err := i.guardReservation(lane, action); err != nil {
					reserved = append(reserved, err.Error())
				}
				hasOpen = hasOpen || i.State != "done" && i.State != "dropped" && !(wholeHuman && i.State == "human")
			}
			if len(reserved) > 0 {
				sort.Strings(reserved)
				return false, errors.New(strings.Join(reserved, "; "))
			}
			if hasOpen {
				return false, errors.New("assignment has open items")
			}
			a.Closed, a.GoalHuman, a.Wake = closing, wholeHuman, ""
			return true, nil
		}
		if verb != "item" || len(args) < 4 || !assignmentID.MatchString(args[3]) {
			return false, errors.New("expected item action assignment-id item-id")
		}
		key := args[3]
		i := a.Items[key]
		if action == "add" && i == nil && id != assignmentApprovedReviews && (len(args) == 4 || len(args) == 5 && assignmentID.MatchString(args[4])) {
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
		if i.Review != nil && i.Reservation == nil {
			return false, errors.New("approved review is no longer due")
		}
		now := time.Now()
		managed := assignmentLaneMode(brain, lane, g) == "enforce"
		var orders turnOrders
		if action == "revoke" || managed && (action == "human" || i.State == "human" || i.TurnHold != "" || i.HumanOrders != nil) {
			var err error
			if orders, err = turnOrdersFor(brain, lane, now, b); err != nil {
				return false, err
			}
			if managed {
				orders.reopen(a, i)
			}
		}
		dueWake := i.Reservation == nil && managed && (i.turnWakeDue(now) || a.Escalated[key].WakeItem ||
			(action == "done" || action == "dropped" || action == "human" || action == "revoke") && i.mayHaveReturned() && runState(i) == runReturned)
		if action == "revoke" && (i.Reservation != nil || dueWake) {
			if len(args) == 6 {
				who, why, _ := strings.Cut(args[5], ":")
				if len(strings.Fields(args[4])) == 1 && strings.HasPrefix(args[4], "order:") &&
					orders.cite("revoke:"+id+"/"+key, args[4]) != "" && strings.TrimSpace(who) != "" && strings.TrimSpace(why) != "" {
					delete(a.Escalated, key)
					i.Revocation, i.Reservation = args[4]+" "+strings.TrimSpace(args[5]), nil
					a.move(i, "dropped")
					return true, nil
				}
			}
			return false, fmt.Errorf(`revoke needs live order:<n> containing revoke:%s/%s and a reason in "<who>: <why>" form`, id, key)
		}
		if dueWake && (action == "done" || action == "dropped" || action == "human" || i.TurnHold != "") {
			return false, turnWakeRefusal(id + "/" + key)
		}
		if i.Reservation != nil {
			if action == "open" {
				return false, nil // never promote a pending reservation by declaration
			}
			if err := i.guardReservation(lane, action); err != nil {
				return false, err
			}
		}
		switch action {
		case "human", "dropped":
			if len(args) == 5 && strings.TrimSpace(args[4]) != "" {
				a.move(i, action)
				if action == "human" && managed {
					i.HumanOrders = orders.snapshot()
				}
				return true, nil
			}
		case "done", "open":
			if len(args) == 4 {
				a.move(i, action)
				return true, nil
			}
		case "wait":
			if len(args) == 5 && i.Run != "" && !i.Ended {
				until, err := time.Parse(time.RFC3339, args[4])
				if err == nil && until.After(now) && until.Sub(now) <= time.Hour {
					if runState(i) == runLive {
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
