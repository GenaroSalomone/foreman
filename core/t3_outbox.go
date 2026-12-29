package main

// hw outbox flush (bin/hw cmd_outbox; the verb of hw-core is `outbox-flush`, the shim hands it what follows `flush`): redeliver the reports that never reached a
// brainer. `outbox list` is a read verb and is not ported here. A report whose
// delivery is not confirmed (channel-send exit 5) is not redelivered blind: a second
// copy is the duplicate the exit exists to prevent. The delivery settler or the flush settles it from the brainer's own transcript instead (outboxResolve).

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/mux"
	"hwcore/internal/runstate"
	"hwcore/invokers"

	"hwcore/internal/proc"
)

var t3ReChainingOn = regexp.MustCompile(`(?m)^HW_CHAINING_ENABLED='?1`)

var t3ReOutboxMeta = regexp.MustCompile(`/\.hw/.*/outbox/`)

// mkOutboxRoots is _outbox_roots: the directories a run's outbox can sit under.
func (t *t3) mkOutboxRoots(proj string) []string {
	var out []string
	if proj != "" {
		if isDir(t.c.Work + "/" + proj) {
			out = append(out, t.c.Work+"/"+proj)
		}
	} else {
		out = append(out, t.c.Work)
	}
	for _, p := range t.c.T.Names {
		if t.c.T.Get(p, "product_repo") != "1" {
			continue
		}
		root := t.c.LanePath(p, "worktree_root", "")
		if root == "" || (proj != "" && p != proj) {
			continue
		}
		if isDir(root) {
			out = append(out, root)
		}
	}
	return out
}

// mkOutboxMetas is _outbox_metas: every `<run>/outbox/*.meta`, oldest first. The walk prunes
// what cannot lead to one (a task's source tree), as the bash does.
func (t *t3) mkOutboxMetas(proj string) []string {
	seen := map[string]bool{}
	var all []string
	for _, r := range t.mkOutboxRoots(proj) {
		var walk func(dir string, depth int, inHW bool)
		walk = func(dir string, depth int, inHW bool) {
			if depth > 7 { // find -maxdepth 8: a file in this directory is at depth+1
				return
			}
			ents, err := os.ReadDir(dir)
			if err != nil {
				return
			}
			for _, e := range ents {
				name := e.Name()
				p := dir + "/" + name
				if e.IsDir() {
					if name == "node_modules" || name == ".git" {
						continue
					}
					d := depth + 1
					nowHW := inHW || name == ".hw"
					if d >= 3 && name != ".hw" && !inHW {
						continue
					}
					walk(p, d, nowHW)
					continue
				}
				if e.Type().IsRegular() && strings.HasSuffix(name, ".meta") && t3ReOutboxMeta.MatchString(p) {
					if !seen[p] {
						seen[p] = true
						all = append(all, p)
					}
				}
			}
		}
		walk(r, 0, false)
	}
	sort.Strings(all)
	type mm struct {
		m  string
		mt int64
	}
	var ms []mm
	for _, p := range all {
		var mt int64
		if st, err := os.Stat(p); err == nil {
			mt = st.ModTime().Unix()
		}
		ms = append(ms, mm{p, mt})
	}
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].mt != ms[j].mt {
			return ms[i].mt < ms[j].mt
		}
		return ms[i].m < ms[j].m
	})
	out := make([]string, len(ms))
	for i, x := range ms {
		out[i] = x.m
	}
	return out
}

// t3OutboxField is _outbox_field: the first `key=` line's value.
func t3OutboxField(meta, key string) string {
	b, err := os.ReadFile(meta)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, key+"=") {
			return l[len(key)+1:]
		}
	}
	return ""
}

func (t *t3) outboxFlush() int {
	args := t.args // `hw outbox flush <args>`: the shim drops the two words
	proj, to := "", ""
	for len(args) > 0 {
		a := args[0]
		switch {
		case a == "--to":
			if len(args) < 2 {
				t.Die("--to needs a value")
			}
			to, args = args[1], args[2:]
		case strings.HasPrefix(a, "-"):
			t.Die("unknown option: " + a + " (usage: hw outbox [list|flush] [<lane>] [--to <brainer-pane>])")
		default:
			proj = t.c.T.CanonProject(a)
			if !t.c.T.Known(proj) {
				t.Die("unknown lane: " + a + " — try: " + t.laneNamesHint())
			}
			args = args[1:]
		}
	}
	if to == "" {
		t.Die("hw outbox flush needs --to <brainer-pane>: a report is redelivered to a pane you name, never to a guessed one (brain <lane> passes its own)")
	}
	fails := 0
	closeBy := time.Now().Add(time.Duration(t3AtoiOr(t.getenv("HW_FLUSH_CLOSE_WAIT_MS"), 5000)) * time.Millisecond)
	for _, m := range t.mkOutboxMetas(proj) {
		fails += t.outboxFlushOne(m, proj, to, closeBy)
	}
	if fails != 0 {
		return 1
	}
	return 0
}

// outboxFlushOne redelivers one queued report and says 1 when it could not. The report is claimed first: an exclusive flock on its
// .msg, held until it is delivered or left, so two flush loops (the lane-wide one done-invoker starts per queued report, `brain <lane>`'s
// own) never both send it. The loser leaves it to the holder; what the holder removed, the claim finds gone.
func (t *t3) outboxFlushOne(m, proj, to string, closeBy time.Time) int {
	send := func(vendor, msg string) (int, bool, bool) {
		cmd := exec.Command(t.binDir()+"/channel-send", "--report", vendor, to, "-", msg)
		cmd.Env = append(os.Environ(), deliveryOfferEnv+"="+strings.TrimSuffix(m, ".meta")+".offer", csSettleMeta+"="+m)
		rc := proc.ExitStatus(cmd.Run())
		delivered, uncertain := mux.DeliveredRC(vendor, rc)
		return rc, delivered, uncertain
	}
	return t.outboxProcessOne(m, proj, to, closeBy, "", send)
}

// A transcript watcher supplies an exact envelope and no send capability.
func (t *t3) outboxProcessOne(m, proj, to string, closeBy time.Time, witness string, send func(string, string) (int, bool, bool)) (fails int) {
	key := strings.TrimSuffix(m, ".meta")
	claim, held, err := lockFile(key+".msg", os.O_RDONLY)
	if err != nil {
		t.Warn("could not claim " + key + ".msg (" + err.Error() + "): left in the outbox")
		return 1
	} else if !held {
		return 0 // delivered by another flush, or being sent by one right now
	} else {
		defer claim.Close()
	}
	if !isFile(key + ".msg") { // the flush that held the claim before this one delivered it
		return 0
	}
	state := filepath.Dir(filepath.Dir(key))
	// The task directory's inode is stable across marker renames. A ruling takes the same lock
	// from claim through rollback or generation advance, so it cannot race these writes.
	unlock, held, err := tryLockExisting(state)
	if err != nil {
		t.Warn("could not lock settlement in " + state + ": " + err.Error())
		return 1
	}
	if !held {
		return 0
	}
	defer unlock()
	st, p, task := t3OutboxField(m, "state"), t3OutboxField(m, "project"), t3OutboxField(m, "task")
	status, envelope := t3OutboxField(m, "status"), t3OutboxField(m, "envelope")
	if send == nil && (witness == "" || envelope != witness || t3OutboxField(m, "landed") == "" || !outboxCurrent(state, witness)) {
		return 0
	}
	if why := t.outboxForeign(m, proj); why != "" { // not this brainer's report
		t.Printf("  %s:%s  skipped — %s; left where it is\n", p, task, why)
		return 0
	}
	receipt := key + ".close"
	closeOnly := st == "close-pending"
	if (st == "landed" || closeOnly) && (outboxCloseComplete(receipt) || closeOnly && isFile(state+"/reopened")) {
		// The old report owes no projection or close after a terminal
		// disposition, or after a revive reopened an already projected task.
		t.outboxRetire(key, m)
		return 0
	}
	if err := t.endDeadRulings(state); err != nil {
		t.Warn("a ruling for " + p + ":" + task + " died midway and what it left could not be put right: " + err.Error() + "; settlement held")
		return 1
	}
	// A report hw next or hw revive left behind that never landed is still owed to its brainer, once. It settles and closes nothing.
	moved, revived := outboxMoved(state), runstate.RevivedPast(state, envelope)
	if (runstate.Stale(state, envelope) && !revived) || (moved && (st == "landed" || closeOnly || st == "confirmed")) {
		t.outboxRetire(key, m)
		t.Printf("  %s:%s  retired superseded envelope %s without settling it\n", p, task, envelope)
		return 0
	}
	vendor := "herdr"
	if mux.IsHCAddress(t.getenv, to) {
		vendor = "hc"
	}
	run, seq, approval, reservationReport := t.outboxAssignmentReport(state, m, p, status)
	confirmed := reservationReport && invokers.HasAssignmentReport(t.c.Brain, p, envelope)
	landed := send == nil || st == "landed" || closeOnly || st == "confirmed" || confirmed
	lost := false
	offer := key + ".offer"
	pid, _ := strconv.Atoi(t3OutboxField(m, "pid"))
	senderAlive := pid > 0 && proc.T3PidAlive(pid)
	// A pending entry with an offer is a send that began and whose sender died: as unconfirmed as exit 5.
	if !landed && (st == "uncertain" || (isFile(offer) && !senderAlive)) { // # MUTATION-ANCHOR: 841-O01
		// channel-send could not say (exit 5): the receiver's own transcript can. Found: it landed. Not found, its turn over: send it once.
		verdict, why := t.outboxResolve(m, vendor, to)
		if verdict == "held" {
			t.Printf("  %s:%s  %s  not landed yet — NOT redelivered: %s\n", p, task, status, why)
			return
		}
		landed, lost = verdict == "landed", verdict == "lost"
	}
	if senderAlive && !closeOnly { // # MUTATION-ANCHOR: 841-O02
		t.Printf("  %s:%s  still being sent by done-invoker (pid %d) — left alone\n", p, task, pid)
		return
	}
	if lost && !revived { // the close or the ledger row after a revive is about the later report
		why, err := t.outboxSettled(state, p, key+".msg")
		if err != nil {
			t.Warn("could not read whether " + p + ":" + task + " is already settled (" + err.Error() + "): redelivering it as before")
		}
		if why != "" {
			// Its text outlives the entry where a delivered report's does: the run's transcript.
			t.transcriptAppend(state, "RETIRED", envelope, mkReadSub(key+".msg"))
			if !strings.Contains(mkReadSub(t3RunDir(state)+"/transcript.log"), "  RETIRED  envelope="+envelope+"\n") {
				t.Warn("could not keep the text of " + envelope + " in the run's transcript; left in the outbox")
				return 1
			}
			t.outboxRetire(key, m)
			t.Printf("  %s:%s  retired %s without sending it: %s\n", p, task, envelope, why)
			return 0
		}
	}
	// The envelope's sender is whoever ran the flush, so the text names who wrote it and when.
	written := ""
	if info, err := os.Stat(key + ".msg"); err == nil {
		written = " on " + info.ModTime().Format("2006-01-02")
	}
	if moved {
		_, seq := t3StateRunSeq(state)
		written += ", for task " + seq + " of its run (hw next has since moved on)"
	}
	if revived {
		written += ", before hw revive reopened its task"
	}
	body := mkReadSub(key + ".msg")
	if body != "" && t.getenv("HW_CORE_READONLY") != "1" {
		if err := indexFindings(t.c.Brain, p, task, envelope, body); err != nil {
			t.Warn("could not write findings for " + envelope + ": " + err.Error() + "; report settlement continues")
		}
	}
	msg := outboxRedelivered + "written by " + p + ":" + task + written + "; the pane it was first sent to was gone or unreachable]\n" + body
	rc, delivered, uncertain := 0, landed, false
	if !landed {
		rc, delivered, uncertain = send(vendor, msg)
	}
	turn := "" // the executor adapter's line, carried as it came: whose turn the report was does not change because it landed late
	if v := t3OutboxField(m, "pi_report_turn"); v != "" {
		turn = "pi_report_turn=" + v + "\n"
	}
	switch {
	case delivered:
		if !closeOnly && !outboxAudited(state, envelope) {
			t.transcriptAppend(state, "REPORT", envelope, msg)
		}
		if !outboxCurrent(state, envelope) { // the task may have advanced while the transport waited
			// Recorded before the retirement drops the offer: a crash inside it must not leave a pending entry to send again.
			if err := t.outboxLanded(m, st); err != nil {
				t.Warn("could not record receipt for " + envelope + ": " + err.Error())
				return 1
			}
			t.outboxRetire(key, m)
			t.Printf("  %s:%s  %s delivered; its task is no longer current — nothing settled\n", p, task, envelope)
			return 0
		}
		// Commit receipt and close intent in the replay record first. A crash before handing off
		// the guarded close leaves it discoverable, and a retry never sends this envelope again.
		if st != "landed" && !closeOnly {
			// An interrupted retirement can leave an old disposition beside a
			// reused key. Only the closer of this landed record may settle it.
			if err := t.fs.remove(key + ".close"); err != nil && !os.IsNotExist(err) {
				t.Warn("could not clear the old close receipt for " + envelope + ": " + err.Error())
				return 1
			}
			if err := t.outboxLanded(m, st); err != nil {
				t.Warn("could not record receipt for " + envelope + ": " + err.Error())
				return 1
			}
		}
		if !closeOnly {
			// Both transport and assignment evidence must survive before local
			// projection. A bookkeeping retry never offers this report again.
			if reservationReport && !confirmed {
				if err := invokers.ConfirmAssignmentReport(t.c.Brain, p, run, seq, envelope, approval); err != nil {
					t.Warn("delivery was confirmed but assignment evidence needs a local retry: " + err.Error())
					return 1
				}
			}
			if err := t.outboxSettleLocal(state, status, envelope, p, task, turn, m); err != nil {
				t.Warn("receipt for " + envelope + " is safe, but local settlement failed: " + err.Error() + "; left in the outbox")
				return 1
			}
			if vendor == "hc" {
				t.hcMarkDelivered(p, task, to)
			}
			body, err := os.ReadFile(m)
			if err == nil {
				err = t.fs.writeAtomic(m, bytes.Replace(body, []byte("state=landed\n"), []byte("state=close-pending\n"), 1), 0o666)
			}
			if err != nil {
				t.Warn("could not record close-only intent for " + envelope + ": " + err.Error())
				return 1
			}
		}
		settled, err := t.outboxClose(state, receipt, status, p, task, closeBy, claim)
		if err != nil {
			t.Warn("receipt for " + envelope + " is safe, but close is unacknowledged: " + err.Error() + "; left in the outbox")
			return 1
		}
		if !settled {
			return 0 // a detached close still owns the claim; no disposition yet
		}
		t.outboxRetire(key, m)
		if confirmed || st == "confirmed" {
			t.Printf("  %s:%s  confirmed delivery finalized locally — nothing redelivered\n", p, task)
		} else if landed {
			t.Printf("  %s:%s  delivery confirmed: the envelope is in %s's own transcript — settled, nothing redelivered\n", p, task, to)
		} else {
			t.Printf("  redelivered %s:%s to %s\n", p, task, to)
		}
	case uncertain:
		redelivered := t3OutboxField(m, "redelivered")
		if redelivered == "" {
			redelivered = t3IsoNow()
		}
		body := t3Lines(
			"envelope="+t3OutboxField(m, "envelope"), // # MUTATION-ANCHOR: 841-O10
			"project="+p,                         // # MUTATION-ANCHOR: 841-O11
			"task="+task,                         // # MUTATION-ANCHOR: 841-O12
			"run="+t3OutboxField(m, "run"),       // # MUTATION-ANCHOR: 841-O13
			"status="+t3OutboxField(m, "status"), // # MUTATION-ANCHOR: 841-O14
			"state=uncertain",                    // # MUTATION-ANCHOR: 841-O15
			"at="+t3IsoNow(),                     // # MUTATION-ANCHOR: 841-O16
			"redelivered="+redelivered,           // the one redelivery is spent: the next pass only reads the transcript
		)
		if approval != "" {
			body = append(body, "review_approval="+approval+"\n"...)
		}
		for _, key := range []string{"work_pane", "work_owner", "work_digest"} {
			if v := t3OutboxField(m, key); v != "" {
				body = append(body, key+"="+v+"\n"...)
			}
		}
		t.fs.writeAtomic(m, append(body, turn...), 0o666)
		t.Warn("redelivering " + p + ":" + task + " to " + to + " is not confirmed yet (channel-send exit 5); held: " + csSettleNoteFor(msg))
		fails++
	default:
		t.Warn("could not redeliver " + p + ":" + task + " to " + to + " (channel-send exit " + strconv.Itoa(rc) + "); it stays in the outbox")
		fails++
	}
	return fails
}

func (t *t3) outboxAssignmentReport(state, meta, project, status string) (run, seq, approval string, eligible bool) {
	run, seq = t3StateRunSeq(state)
	approval = t3OutboxField(meta, "review_approval")
	eligible = status == "done" && t.c.T.Get(project, "turn_close") == "enforce" &&
		(approval != "" || invokers.NoReviewReceipt(filepath.Join(run, "receipt.jsonl"), seq))
	return
}

// outboxSettled says why nothing is owed on the report `msg` of the task in `state`, "" when it is not known to be settled: its run
// was closed, or the work ledger had its attempt resolved, AFTER the report was written. A revived run keeps both and writes a newer
// report under the same run and task. An error is a source that could not be read.
func (t *t3) outboxSettled(state, lane, msg string) (why string, unread error) {
	report, err := os.Stat(msg)
	if err != nil {
		return "", err
	}
	for _, mark := range []string{"closed-ok", "closed-by-hand"} { // closed-unreported is a closed-by-hand with no report
		if info, err := os.Stat(state + "/" + mark); err == nil {
			if info.ModTime().After(report.ModTime()) {
				return "its run is closed (" + mark + ")", nil
			}
		} else if !os.IsNotExist(err) {
			unread = err
		}
	}
	run, seq := t3StateRunSeq(state)
	book, err := readWorkBook(t.c.Brain, lane)
	if os.IsNotExist(err) {
		return "", unread // a lane with no work ledger
	} else if err != nil {
		return "", err
	}
	id := "attempt/" + filepath.Base(run) + "-t" + seq
	s := book.Steps[id]
	if s == nil {
		s = archivedWork(t.c.Brain, lane, id).Step
	}
	if s != nil && s.State == workResolved && s.Resolution != nil && s.Resolution.At != nil && s.Resolution.At.After(report.ModTime()) {
		return "the work ledger has " + id + " resolved", nil
	}
	return "", unread
}

// t3StateRunSeq splits a task state dir into its run dir and task sequence.
func t3StateRunSeq(state string) (run, seq string) {
	if run = t3RunDir(state); run == state {
		return run, "1"
	}
	return run, strings.TrimPrefix(filepath.Base(state), "t")
}

// outboxCurrent checks the task and ruling generation encoded by done-invoker, as
// well as the exact envelope of any pending marker. Legacy entries without a
// generation-qualified envelope still use the task directory and marker checks.
func outboxCurrent(state, envelope string) bool {
	return !outboxMoved(state) && !runstate.Stale(state, envelope)
}

// outboxMoved says hw next has taken the run past the task in `state`.
func outboxMoved(state string) bool { return runstate.Current(t3RunDir(state)) != state }

func outboxGeneration(state string) string { return runstate.Generation(state) }

func (t *t3) outboxSettleLocal(state, status, envelope, project, task, turn string, meta ...string) error {
	if len(meta) == 1 {
		dir, seq := t3StateRunSeq(state)
		followWorkOwner(t.c.Brain, project, dir, seq, t3OutboxField(meta[0], "work_pane"), t3OutboxField(meta[0], "work_owner"), t.getenv)
	}
	if err := confirmPendingWorkReport(t.c.Brain, project, state, status, envelope, meta...); err != nil {
		return err // retry this local projection, not the delivered message
	}
	var err error
	if done, readErr := os.ReadFile(state + "/done"); readErr != nil || string(done) != turn {
		err = t.fs.writeAtomic(state+"/done", []byte(turn), 0o666) // # MUTATION-ANCHOR: 841-O03
		if err != nil {
			return err
		}
	}
	if status == "blocked" && !isFile(state+"/blocked-waiting") {
		lines := []string{"since=" + strconv.FormatInt(time.Now().Unix(), 10), "project=" + project, "task=" + task, "envelope=" + envelope}
		if ended := doneFirstKey(state+"/queued", "report_turn_ended"); ended != "" {
			lines = append(lines, "report_turn_ended="+ended)
		}
		if err := t.fs.writeAtomic(state+"/blocked-waiting", t3Lines(lines...), 0o666); err != nil {
			return err
		}
	}
	var older error
	if status == "done" {
		older = t.fs.remove(state + "/blocked-waiting") // an older blocked report of this task: this done replaced it
	}
	err = t.fs.remove(state + "/reopened") // # MUTATION-ANCHOR: 841-O07
	for _, e := range []error{older, err, t.fs.remove(state + "/delivery-uncertain"), t.fs.remove(state + "/queued")} {
		if e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	return nil
}

// outboxLanded rewrites the entry's `state=<st>` to landed.
func (t *t3) outboxLanded(meta, st string) error {
	body, err := os.ReadFile(meta)
	if err != nil {
		return err
	}
	body = bytes.Replace(body, []byte("state="+st+"\n"), []byte("state=landed\n"), 1)
	if !bytes.Contains(body, []byte("\nstate=landed\n")) {
		body = append(body, []byte("\nstate=landed\n")...)
	}
	return t.fs.writeAtomic(meta, body, 0o666)
}

func outboxAudited(state, envelope string) bool {
	header := "  REPORT  envelope=" + envelope
	for _, line := range strings.Split(mkReadSub(t3RunDir(state)+"/transcript.log"), "\n") {
		if !strings.HasPrefix(line, " ") && strings.HasSuffix(line, header) {
			return true
		}
	}
	return false
}

func outboxCloseComplete(receipt string) bool {
	verdict := mkReadSub(receipt)
	return verdict == "closed" || verdict == "refused"
}

func (t *t3) outboxRetire(key, meta string) {
	t.fs.remove(key + ".offer")
	t.fs.remove(meta)         // # MUTATION-ANCHOR: 841-O06
	t.fs.remove(key + ".msg") // # MUTATION-ANCHOR: 841-O05
	t.fs.remove(key + ".close")
}

// outboxResolve settles an `uncertain` entry (channel-send exit 5) with the proof channel-send itself trusts: the receiving
// brainer's own transcript (claude-delivery-receipt.py). "landed": the envelope is in it. "lost": it is not, the brainer's turn is
// over and the one redelivery is still unspent. "held": anything else, with why (a herdr pane has no session to read, a turn still
// running, a transcript not found, a redelivery already spent): never a guess, never a second redelivery.
func (t *t3) outboxResolve(meta, vendor, to string) (verdict, why string) {
	envelope := t3OutboxField(meta, "envelope")
	// offered to a pi adapter: its own entry is the receipt, and the same id may be offered again (channel-send, handToPi)
	o := readPiOffer(strings.TrimSuffix(meta, ".meta") + ".offer")
	if o.typedPi {
		return "held", "the typed Pi offer has no bound receiver receipt"
	}
	if o.session != "" {
		if o.landed() {
			return "landed", ""
		}
		return "lost", ""
	}
	switch {
	case t3OutboxField(meta, "landed") != "": // the delivery settler saw it in the transcript
		return "landed", ""
	case vendor != "hc":
		return "held", "a herdr pane names no claude session whose transcript could be read"
	case envelope == "":
		return "held", "the entry names no envelope to look for"
	}
	sid := hcSessionOf(t.getenv, to)
	if sid == "" {
		return "held", "the claude session of " + to + " could not be established (a pi that was typed to keeps no receipt)"
	}
	cmd := exec.Command("python3", t.binDir()+"/claude-delivery-receipt.py")
	cmd.Env = append(os.Environ(), "CHANNEL_TARGET="+sid, "CHANNEL_MESSAGE=Envelope: "+envelope+".", "CHANNEL_LAND_MS=1", "CHANNEL_SINCE=none")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if cmd.Run() == nil {
		return "landed", ""
	}
	if !strings.Contains(stderr.String(), "not-found") {
		return "held", "no transcript of session " + sid + " could be read"
	}
	if t3OutboxField(meta, "redelivered") != "" {
		return "held", "it was already redelivered once and is still not in the transcript of session " + sid
	}
	info, live := hcAgentGetJSON(to)
	if !live || jqRawOr(info, "", "result", "agent", "agent_status") == "working" {
		return "held", to + " is mid-turn, so its transcript may not have caught up"
	}
	return "lost", ""
}

// hcMarkDelivered is what done-invoker's admission writes on the executor's terminal, for a report that landed late: the
// labels the cockpit reads (`hw_done_state`, `hw_invoker`) otherwise say "undelivered" to a dead brainer for ever (QA5 G1).
func (t *t3) hcMarkDelivered(proj, task, to string) {
	addrs, ok := hcOwned(proj, task)
	if !ok {
		t.Warn("the report for " + proj + ":" + task + " landed, but `hc ls` could not name its terminal: the cockpit may keep saying undelivered")
		return
	}
	for _, a := range addrs {
		if _, ok := hcOut(10*time.Second, "label", a, "hw_done_state=delivered", "hw_invoker="+to); !ok {
			t.Warn("the report for " + proj + ":" + task + " landed, but `hc label " + a + "` failed: the cockpit may keep saying undelivered")
		}
	}
}

// outboxForeign says why a queued report is not this flush's to deliver, "" when it is: it names another lane than the one the
// brainer serves, a run other than the directory it sits in, or a herdr-core other than this one (an address means nothing there).
// An old entry that records none of these is delivered as before.
func (t *t3) outboxForeign(meta, lane string) string {
	run := t3RunDir(filepath.Dir(filepath.Dir(strings.TrimSuffix(meta, ".meta"))))
	if p := t3OutboxField(meta, "project"); lane != "" && p != "" && p != lane {
		return "it belongs to lane " + p + ", not " + lane
	}
	if r := t3OutboxField(meta, "run"); r != "" && r != filepath.Base(run) {
		return "its meta names run " + r + " but it sits in " + filepath.Base(run)
	}
	mine := hcCoreID(t.getenv)
	if theirs, other := hcRunCore(run, mine); other {
		return "its run belongs to herdr-core " + theirs + ", this one is " + mine
	}
	return ""
}

// outboxClose is what done-invoker does after an admitted done report, for the one that was queued: `hw done` closes the owned
// pane. A blocked report keeps its pane (it waits for a ruling) and so does a run launched with --keep-pane.
// `hw done` runs the pinned verification first (up to 15 minutes, more behind a suite lock) and `brain <lane>` waits for this
// flush on open, so the close runs in a process of its own and is waited for only until `by` (HW_FLUSH_CLOSE_WAIT_MS, shared by the
// whole flush, 5 s): a close still running then goes on without us, its output in close.log beside the done marker.
func (t *t3) outboxClose(state, receipt, status, proj, task string, by time.Time, claim *os.File) (bool, error) {
	acknowledged := func() bool { return outboxCloseComplete(receipt) }
	if acknowledged() {
		return true, nil
	}
	if t.outboxKeepsPane(state, status, proj, task) {
		return true, nil
	}
	logf, err := os.CreateTemp(state, "close.log.")
	if err != nil {
		return false, err
	}
	cmd := exec.Command(t.binDir()+"/hw", "done", proj, task)
	cmd.Env = append(envWithout(os.Environ(), func(n string) bool { return n == "HW_TASK" || n == "HW_RUN" || isSettleVar(n) }),
		"HW_BRAIN_ROOT="+t.c.Brain, "HW_OUTBOX_CLOSE_STATE="+state, outboxCloseReceiptEnv+"="+receipt)
	cmd.ExtraFiles = []*os.File{claim} // fd 3: the child keeps the envelope locked across a flusher exit/timeout
	cmd.Stdout, cmd.Stderr = logf, logf
	t3Detach(cmd)
	if err := cmd.Start(); err != nil {
		logf.Close()
		os.Remove(logf.Name())
		return false, err
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	select {
	case err := <-waited:
		logf.Close()
		if err == nil {
			os.Remove(logf.Name())
			// A synchronous clean exit acknowledges completion. The real closer also
			// records it itself so a detached success does not depend on this parent.
			if !acknowledged() {
				if err := t.fs.writeAtomic(receipt, []byte("closed\n"), 0o600); err != nil {
					return false, err
				}
			}
			return true, nil
		}
		os.Rename(logf.Name(), state+"/close.log")
		if acknowledged() {
			t.Warn("guarded close for " + proj + ":" + task + " was refused; see " + state + "/close.log")
			return true, nil
		}
		return false, err
	case <-time.After(time.Until(by)):
		logf.Close() // the child keeps its own descriptor; the name is what we move
		os.Rename(logf.Name(), state+"/close.log")
		t.transcriptAppend(state, "CLOSE-PENDING", "-", "hw done "+proj+" "+task+" was still running when the flush ended; its outcome is in close.log")
		t.Printf("  closing %s:%s in the background (hw done verifies first); outcome in %s/close.log\n", proj, task, state)
	}
	return false, nil
}

func t3RunDir(state string) string { return runstate.RunDir(state) }

func t3AtoiOr(v string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
		return n
	}
	return def
}

// outboxLease is what done-invoker does after an admitted report of a run launched with `--keep-pane <duration>`: it starts the
// bounded chaining lease (`hw chaining-lease-start`), the only authority `hw next` accepts. A report delivered through this flush
// never ran that step, so the executor's next task was refused as "task 1 has no chaining authority" (herdr-app-gaps-fix N-B).
// The lease is read from the RUN's env file, not the brainer's. It says whether the run holds one (and so keeps its pane): a legacy
// --keep-pane run, with no lease duration, keeps its pane and has no lease to start, as in done-invoker.
func (t *t3) outboxKeepsPane(state, status, proj, task string) bool {
	if status == "done" { // a late review still ends the reviewed build's default lease
		if w := t.leaseByVerdict(t3RunDir(state)); w != "" {
			t.Warn(w)
		}
	}
	if t.outboxLease(state, proj, task) || status == "blocked" {
		return true
	}
	env, err := os.ReadFile(t3RunDir(state) + "/env")
	return err == nil && t3ReChainingOn.Match(env)
}

func (t *t3) outboxLease(state, proj, task string) bool {
	rundir := t3RunDir(state)
	env, err := os.ReadFile(rundir + "/env")
	if err != nil || !t3ReChainingOn.Match(env) {
		return false
	}
	val := func(key string) string { // the run's env file is KEY='value' lines; one read, no subprocess
		// a quote inside a value is written '\'' (core/t5l_env.go): `--why "the team's next task"` must reach the lease whole
		m := regexp.MustCompile(`(?m)^` + key + `='?((?:[^'\n]|'\\'')*)'?\s*$`).FindSubmatch(env)
		if m == nil {
			return ""
		}
		return strings.ReplaceAll(string(m[1]), `'\''`, `'`)
	}
	secs := val("HW_CHAINING_LEASE_SECONDS")
	if secs == "" {
		return false
	}
	workdir := val("HW_WORKDIR")
	if workdir == "" {
		workdir = filepath.Dir(filepath.Dir(rundir)) // <workdir>/.hw/<run>
	}
	cmd := exec.Command(t.binDir()+"/hw", "chaining-lease", "start")
	cmd.Env = append(os.Environ(), "HW_WORKDIR="+workdir, "HW_RUN="+filepath.Base(rundir),
		"HW_CHAINING_LEASE_SECONDS="+secs, "HW_CHAINING_LEASE_REASON="+val("HW_CHAINING_LEASE_REASON"), "HW_CHAINING_LEASE_HOLDER="+val("HW_CHAINING_LEASE_HOLDER"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Warn("the report for " + proj + ":" + task + " landed, but its chaining lease could not be started (" + err.Error() + "), so `hw next` will refuse it: " + strings.TrimSpace(string(out)))
	}
	return true
}
