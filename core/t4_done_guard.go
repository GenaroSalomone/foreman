package main

// `hw done`'s in-use guard (_done_in_use_guard, lib/hw/done.sh) with what it reads — _report_evidence and its
// explanation (bin/hw), hw-actions' done_reasons (bin/hw-actions, ported here: the same text, the same
// stranded verdict) — and the preview lease `--keep-preview` writes (_lease_seconds, _lease_write).

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var doneReSessionResume = regexp.MustCompile(`"key": *"session_resume"`)

// doneWalkFiles is `find <dir> -type f`: every regular file under dir, the root not followed when it is a link.
func doneWalkFiles(dir string, fn func(string)) {
	filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.Type().IsRegular() {
			fn(p)
		}
		return nil
	})
}

// reportEvidence is _report_evidence: `marker`, `token <status> <state>`, or `none`.
func (d *doneRun) reportEvidence(pane, rundir string) string {
	if isFile(doneMarker(rundir)) {
		return "marker"
	}
	info, _ := d.paneRead(pane, rundir)
	tok := doneJqRawEmpty(info, "result", "agent", "tokens", "done_status")
	if tok == "done" || tok == "blocked" {
		state := doneJqRawOr(info, "unknown", "result", "agent", "tokens", "done_state")
		if state == "" {
			state = "unknown"
		}
		return "token " + tok + " " + state
	}
	return "none"
}

// explainEvidence is _report_evidence_explain: the two lines owed when the tokens prove a report the marker lacks.
func (d *doneRun) explainEvidence(pane, ev, marker string) {
	if !strings.HasPrefix(ev, "token") {
		return
	}
	f := strings.Fields(ev)
	f2, f3 := "", ""
	if len(f) > 1 {
		f2 = f[1]
	}
	if len(f) > 2 {
		f3 = f[2]
	}
	d.warn("no " + marker + ", but " + pane + "'s own tokens say the executor reported: done_status=" + f2 + ", done_state=" + f3)
	d.warn("the report was made and its delivery to you failed — that is a transport fact, not an unfinished task")
}

// postReportTurns is _done_post_report_turns: disk first, the token when the run has no record; "" for none.
func (d *doneRun) postReportTurns(rundir, seq, info string) string {
	post := ""
	if readableFile(rundir + "/turns-post-report") {
		rec, _ := doneReadTrim(rundir + "/turns-post-report")
		recSeq := rec
		if i := strings.IndexByte(rec, ' '); i >= 0 {
			recSeq = rec[:i]
		}
		if recSeq == seq {
			last := rec
			if i := strings.LastIndexByte(rec, ' '); i >= 0 {
				last = rec[i+1:]
			}
			post = doneDigits(last)
		}
	} else {
		tok := doneJqRawEmpty(info, "result", "agent", "tokens", "turns_post_report")
		tokSeq := tok
		if i := strings.IndexByte(tok, ' '); i >= 0 {
			tokSeq = tok[:i]
		}
		if tok != "" && tokSeq == seq {
			last := tok
			if i := strings.LastIndexByte(tok, ' '); i >= 0 {
				last = tok[i+1:]
			}
			post = doneDigits(last)
		}
	}
	if post == "0" {
		post = ""
	}
	return post
}

var doneReStranded = regexp.MustCompile(`^token .* undelivered\n?$`) // Python's re.match: `$` also before a final newline

// doneReasons is hw-actions' done_reasons: the refusal lines, and whether the report is STRANDED.
func doneReasons(ev, status string, selfClose bool, post, seq, pane, marker string) (string, bool) {
	var reasons []string
	stranded := doneReStranded.MatchString(ev)
	if ev == "none" { // # MUTATION-ANCHOR: 861-G14
		reasons = append(reasons, "  · task "+seq+" has NOT reported: no "+marker+", and "+pane+" publishes no done token either. "+
			"Closing it now files finished-or-unfinished work as neither.")
	}
	if stranded {
		reasons = append(reasons, "  · task "+seq+" is STRANDED: "+pane+" published its report (done_state=undelivered) and the brainer never received it — no "+marker+". "+
			"Closing the pane discards the only place that report can still be redelivered from.")
	}
	if status == "working" && !selfClose { // # MUTATION-ANCHOR: 861-G15
		reasons = append(reasons, "  · "+pane+" is WORKING right now — a turn is in progress and this close would cut it mid-turn. "+
			"hw dispatched no turn into it: after a report, hw next is the only re-task route and it advances the task counter first.")
	}
	if post != "" && !selfClose { // # MUTATION-ANCHOR: 861-G16
		reasons = append(reasons, "  · "+post+" turn(s) ended in "+pane+" AFTER its report, and hw dispatched none of them. Somebody is talking to this pane.")
	}
	return strings.Join(reasons, "\n"), stranded
}

// branchActedOn is the proof that a report whose delivery stayed unconfirmed (done-invoker exit 5) reached the brainer: the task branch
// is merged into the lane's base BY ANCESTRY, and it is a branch that did work — its reflog holds more than the line that created it,
// so a report-only task (a branch still at its start point is an ancestor of everything) is never called delivered on this evidence.
func (a *app) branchActedOn(proj, task string) bool {
	main := a.c.checkout(proj)
	branch := a.c.lanePath(proj, "branch", task)
	if main == "" || branch == "" {
		return false
	}
	base := a.c.t.baseOrMain(proj)
	if _, rc := doneGit(main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); rc != 0 {
		return false
	}
	log, _ := doneGit(main, "reflog", "show", "--format=%H", "refs/heads/"+branch)
	if len(strings.Fields(log)) < 2 {
		return false
	}
	for _, ref := range []string{"origin/" + base, base} {
		if _, rc := doneGit(main, "merge-base", "--is-ancestor", branch, ref); rc == 0 {
			return true
		}
	}
	return false
}

// paneState is what one read of a pane says: live (info holds its facts), gone (an hc terminal whose record is `finished`:
// hcRecordGone, positive evidence) or unknown (an `hc get` that is no record of either: `{}`, an error object, `starting`,
// `lost`, a failed call), which is never "gone".
type paneState int

const (
	paneLive paneState = iota
	paneGone
	paneUnknown
)

// paneRead is `herdr agent get <pane>`, or the same facts from `hc get` (hcAgentRead) when the run lives on herdr-core. A herdr
// read has no unknown: an empty reply is a live read with nothing usable in it, which the callers already answer with their warning.
func (d *doneRun) paneRead(pane, rundir string) (info string, st paneState) {
	if _, _, _, ok := hcRunRecord(rundir); ok {
		info, live, read := hcAgentRead(pane)
		switch {
		case live:
			return info, paneLive
		case read:
			return "", paneGone
		}
		return "", paneUnknown
	}
	out, _ := doneTool("", nil, "herdr", "agent", "get", pane)
	return bashSub(out), paneLive
}

// paneFinished is the answer for an hc pane whose record says `finished`: a terminal that is gone has nothing in it to be in use.
func (d *doneRun) paneFinished(pane string) {
	d.app.info("pane " + pane + " is a finished terminal on herdr-core: nothing in it to be in use")
}

// hcPaneFree is inUseGuard's answer for an hc pane whose `hc get` is unknown. It is free only when `hc ls` answered and does not
// list the pane among the run's live terminals; a pane that may be live, or an `hc ls` that cannot say, refuses (--force closes anyway).
func (d *doneRun) hcPaneFree(proj, task, pane string) {
	a := d.app
	addrs, answered := hcOwned(proj, task)
	if answered && !has(addrs, pane) {
		a.info("pane " + pane + " has no live record and `hc ls` does not list it among the live terminals of " + proj + ":" + task + ": nothing in it to be in use")
		return
	}
	why := "could not answer"
	if answered {
		why = "still lists it"
	}
	d.refuseClose("nothing was closed: `hc get " + pane + "` is no record of a live or a finished terminal, and `hc ls` " + why + ", so whether it is free is UNKNOWN. Look at it — and then close it deliberately with: hw done " + proj + " " + task + " --force")
}

// piEditorState asks the running adapter, not a snapshot from its last settle.
// Timeout, an old adapter, malformed data and a task mismatch all fail closed.
func piEditorState(rundir, seq string) string {
	tmp := recordedRunTmpdir(rundir, filepath.Base(rundir))
	if tmp == "" {
		return ""
	}
	runtime, err := os.ReadFile(filepath.Join(rundir, "pi-runtime.json"))
	if err != nil {
		return ""
	}
	pid := doneJqRawEmpty(string(runtime), "pid")
	if n, err := strconv.Atoi(pid); err != nil || n <= 0 || strconv.Itoa(n) != pid {
		return ""
	}
	deadline := time.Now().Add(time.Second)
	conn, err := net.DialTimeout("unix", filepath.Join(tmp, "pi-close-"+pid+".sock"), time.Until(deadline))
	if err != nil {
		return ""
	}
	defer conn.Close()
	if conn.SetDeadline(deadline) != nil {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(conn, 64))
	if err != nil {
		return ""
	}
	latest, err := os.ReadFile(filepath.Join(rundir, "pi-runtime.json"))
	if err != nil || doneJqRawEmpty(string(latest), "pid") != pid {
		return ""
	}
	switch string(b) {
	case seq + " clear\n":
		return "clear"
	case seq + " draft\n":
		return "draft"
	case seq + " input\n":
		return "input"
	}
	return ""
}

// piInputAfterReport: the executor's latest input is not the one its report answers. The adapter writes every input's id to
// `pi-last-input` as it arrives, and done-invoker writes the id its turn had consumed, so whatever came BEFORE the report (a note to
// a blocked executor, the ruling that resumed it) is answered by it and only a later one differs. An adapter from before that
// file left a bare marker instead, which is a veto for good. Unreadable is a veto.
func piInputAfterReport(taskDir, report string) bool {
	last, err := os.ReadFile(filepath.Join(taskDir, "pi-last-input"))
	if err == nil {
		return len(last) == 0 || strings.TrimSpace(string(last)) != doneFirstKey(filepath.Join(taskDir, report), "pi_report_turn")
	}
	if !os.IsNotExist(err) {
		return true
	}
	_, err = os.Stat(filepath.Join(taskDir, "pi-input-after-report"))
	return !os.IsNotExist(err)
}

type piCloseCheck struct {
	pane    string
	recheck func()
}

// inUseGuard establishes ownership before closing. For a live Pi, its recheck
// is bound to the pane that was actually inspected.
func (d *doneRun) inUseGuard(proj, task, rundir string) *piCloseCheck {
	a := d.app
	if d.force { // # MUTATION-ANCHOR: 861-G17
		a.warn("--force: closing " + proj + ":" + task + " WITHOUT establishing that its pane is free")
		return nil
	}
	if rundir == "" {
		a.info("no hw run record for " + proj + ":" + task + ", so there is no pane to establish ownership of")
		return nil
	}
	pane := ""
	if readableFile(rundir + "/receipt.jsonl") {
		pane, _ = doneReceiptLast(rundir+"/receipt.jsonl", "pane")
	}
	if pane == "" {
		a.info("run " + doneBasename(rundir) + " recorded no pane receipt, so hw cannot tell whose pane this was")
		return nil
	}
	selfClose := false
	if hp := a.getenv("HERDR_PANE_ID"); hp != "" && pane == hp { // # MUTATION-ANCHOR: 861-G18
		selfClose = true
	}
	seq := doneCurrentTask(rundir)
	vendor, _ := doneReceiptLast(rundir+"/receipt.jsonl", "session_vendor")
	pi := vendor == "pi"
	checkTask := func() {
		if pi && doneCurrentTask(rundir) != seq {
			d.refuseClose("nothing was closed: the Pi executor's task changed while checking whether its pane is free; check the current task before closing")
		}
	}
	info, st := d.paneRead(pane, rundir)
	checkTask()
	switch st {
	case paneGone:
		d.paneFinished(pane)
		return nil
	case paneUnknown:
		d.hcPaneFree(proj, task, pane)
		return nil
	}
	if info == "" || !doneJqE(info, "result", "agent") {
		if pi {
			d.refuseClose("nothing was closed: could not establish that Pi pane " + pane + " is free")
		}
		a.warn("could NOT establish whether pane " + pane + " is free: herdr returned nothing usable for it. It may be long gone, or herdr may simply not have answered — this close cannot tell those apart, and is proceeding WITHOUT the check.")
		return nil
	}
	if !pi {
		seq = doneCurrentTask(rundir)
	}
	ev := d.reportEvidence(pane, rundir)
	checkTask()
	if doneReStranded.MatchString(ev) && a.branchActedOn(proj, task) {
		a.info("the report of " + proj + ":" + task + " exited 5 (not confirmed) but its branch is already merged into the lane's base: the brainer received and acted on it — treated as delivered")
		ev = strings.TrimSuffix(strings.TrimRight(ev, "\n"), "undelivered") + "delivered"
	}
	status := doneJqRawEmpty(info, "result", "agent", "agent_status")
	focus := doneJqRawEmpty(info, "result", "agent", "focused")
	post := d.postReportTurns(rundir, seq, info)
	// Pi accounts for its report's own turn at settle. Any positive count is a
	// reason to refuse, including the first one observed while waiting for idle.
	if !pi && post == "1" && status == "working" && !selfClose {
		post = ""
	}
	if marker := doneMarker(rundir); pi && doneFirstKey(marker, "state") == "uncertain" && !a.branchActedOn(proj, task) {
		d.refuseClose("nothing was closed: the delivery of " + proj + ":" + task + "'s report is UNCONFIRMED. `hw outbox flush " + proj + " --to <brainer-pane>` settles it when the brainer's own session can prove it; a report typed into a pi has no such proof, and closes once its branch is merged or with --force")
	}
	var recheck func()
	if pi {
		recheck = func() {
			checkTask()
			state := piEditorState(rundir, seq)
			checkTask()
			// Sample disk after the live probe too: a submitted prompt may have
			// arrived while close was checking the editor.
			if state == "input" || piInputAfterReport(doneTaskDir(rundir), "done") {
				d.refuseClose("nothing was closed: Pi pane " + pane + " received input AFTER its report")
			}
			if post := d.postReportTurns(rundir, seq, info); post != "" {
				d.refuseClose("nothing was closed: " + post + " turn(s) ended in " + pane + " AFTER its report")
			}
			if state == "draft" {
				d.refuseClose("nothing was closed: Pi pane " + pane + " has an unsent draft")
			}
			if state != "clear" {
				d.refuseClose("nothing was closed: could not establish that Pi pane " + pane + " is idle with an empty editor and no queued input")
			}
			checkTask()
		}
	}
	allow := func() *piCloseCheck {
		if recheck == nil {
			return nil
		}
		recheck()
		return &piCloseCheck{pane: pane, recheck: recheck}
	}
	reasons, stranded := doneReasons(ev, status, selfClose, post, seq, pane, doneMarker(rundir))
	if reasons == "" {
		return allow()
	}
	finishing := ev != "none" && !stranded && status == "working" && !selfClose && post == "" && focus != "true"
	if finishing { // # MUTATION-ANCHOR: 861-G19
		capS, pollS := a.getenv("HW_DONE_TURN_WAIT"), a.getenv("HW_DONE_TURN_POLL")
		if capS == "" {
			capS = "60"
		}
		if pollS == "" {
			pollS = "1"
		}
		if !doneAllDigits(capS) {
			capS = "60"
		}
		if pollS == "" || strings.Trim(pollS, "0123456789.") != "" || strings.Count(pollS, ".") > 1 {
			pollS = "1"
		}
		capN := doneAtoi(capS)
		poll, perr := strconv.ParseFloat(pollS, 64)
		t0 := doneNow()
		a.info(pane + " reported and is finishing the turn that sent it — waiting up to " + capS + "s for it to end before closing " + proj + ":" + task)
		for doneNow()-t0 < capN {
			if perr != nil {
				panic(exitNow{1}) // `sleep .` fails, and set -e ends hw done there
			}
			time.Sleep(time.Duration(poll * float64(time.Second)))
			var ninfo string // st is the outer one: the last read of the wait outlives the loop
			ninfo, st = d.paneRead(pane, rundir)
			checkTask()
			if st == paneGone {
				d.paneFinished(pane)
				return nil
			}
			if st == paneUnknown { // unknown is not gone: keep waiting, bounded by the cap
				continue
			}
			if !doneJqE(ninfo, "result", "agent") {
				if pi {
					d.refuseClose("nothing was closed: could not establish that Pi pane " + pane + " finished the turn that sent its report")
				}
				a.warn("herdr stopped answering for " + pane + " while hw waited for its last turn — it may be gone; closing WITHOUT the rest of the check.")
				return nil
			}
			info = ninfo
			status = doneJqRawEmpty(info, "result", "agent", "agent_status")
			post = d.postReportTurns(rundir, seq, info)
			if post != "" && (pi || doneAtoi(post) > 1) {
				reasons = "  · " + post + " turn(s) ended in " + pane + " AFTER its report, and hw dispatched none of them. Somebody is talking to this pane."
				finishing = false
				break
			}
			if status != "working" {
				if pi && status != "idle" && status != "done" {
					d.refuseClose("nothing was closed: Pi pane " + pane + " did not reach idle after its report (status: " + status + ")")
				}
				check := allow()
				a.info(pane + " finished the turn that sent the report — closing " + proj + ":" + task)
				return check
			}
		}
		if st == paneUnknown { // the cap ended on an unknown read: the same answer as an unknown first read
			d.hcPaneFree(proj, task, pane)
			return nil
		}
	}
	if finishing {
		a.warn("hw done REFUSED for " + proj + ":" + task + " — its pane has REPORTED and is STILL FINISHING its last turn:")
	} else {
		a.warn("hw done REFUSED for " + proj + ":" + task + " — this pane is in use:")
	}
	for _, r := range strings.Split(reasons, "\n") {
		if r != "" {
			a.warn(r)
		}
	}
	d.explainEvidence(pane, ev, doneMarker(rundir))
	if focus == "true" {
		a.warn("  · and it is FOCUSED: a human has this pane on screen right now. (Evidence only — an unfocused pane can be just as much in use, so this never decides on its own.)")
	}
	if note := d.reviveLine(proj, task, rundir); note != "" {
		a.info(note)
	}
	if finishing {
		d.refuseClose("NOT CLOSED YET — nothing was closed: the report is in and hw sees no turn after it, so this is most likely the turn that sent it ending (hw already waited HW_DONE_TURN_WAIT seconds for it and it is still working, so somebody is talking to it — hw status). Run the same command again: hw done " + proj + " " + task + "   (--force would cut that turn)")
	}
	if stranded {
		d.refuseClose("nothing was closed: the report is STRANDED. Redeliver it first (`hw outbox flush " + proj + " --to <brainer-pane>`; do NOT re-run done-invoker if its exit was 5: the delivery settler is on it); close it deliberately, discarding the undelivered report, with: hw done " + proj + " " + task + " --force")
	}
	d.refuseClose("nothing was closed. Establish who owns that pane — look at it — and then either let it finish, or close it deliberately with: hw done " + proj + " " + task + " --force")
	return nil
}

// ── the preview lease ───────────────────────────────────────────────────────

const doneLeaseMaxH = 24

// leaseSeconds is _lease_seconds: 90m | 2h | 4 (hours) → seconds; empty is 4h.
func (d *doneRun) leaseSeconds(v string) int64 {
	orig := v
	if v == "" {
		v = "4h"
	}
	n, u := v, int64(3600)
	switch {
	case strings.HasSuffix(v, "h"):
		n = strings.TrimSuffix(v, "h")
	case strings.HasSuffix(v, "m"):
		n, u = strings.TrimSuffix(v, "m"), 60
	}
	if !doneAllDigits(n) {
		d.die("--keep-preview takes a duration like 90m, 4h or a bare number of hours (got: " + orig + ")")
	}
	if doneAtoi(n) <= 0 {
		d.die("--keep-preview needs a duration greater than zero")
	}
	secs := doneAtoi(n) * u
	if secs > doneLeaseMaxH*3600 { // # MUTATION-ANCHOR: 861-G20
		d.die(fmt.Sprintf("a preview lease may not exceed %dh (asked for %s). A preview nobody has looked at in a day is not being kept, it is being forgotten.", doneLeaseMaxH, orig))
	}
	return secs
}

// keepLease is the `--keep-preview` close: the agent pane goes, the tab, ports and database stay, under a lease.
func (d *doneRun) keepLease(proj, task, tab string) int {
	a := d.app
	leaseRun := d.newestRundir(proj, task)
	if leaseRun == "" {
		a.die("no hw run directory for " + proj + ":" + task + ", so there is nothing to write a lease against.")
	}
	secs := d.leaseSeconds(d.keepFor)
	agentPane, rc := doneReceiptLast(leaseRun+"/receipt.jsonl", "pane")
	if rc != 0 {
		panic(exitNow{rc}) // jq … | tail -1 under pipefail, unguarded: a run with no receipt ends hw done there
	}
	until := doneNow() + secs
	by := a.getenv("HERDR_PANE_ID")
	if by == "" {
		by = "unknown"
	}
	untilH, ok := doneDate("-r", strconv.FormatInt(until, 10), "+%Y-%m-%dT%H:%M:%S%z")
	if !ok { // GNU date reads -r as a file: the epoch goes through -d @N there
		untilH, ok = doneDate("-d", "@"+strconv.FormatInt(until, 10), "+%Y-%m-%dT%H:%M:%S%z")
	}
	if !ok {
		untilH = strconv.FormatInt(until, 10)
	}
	at, _ := doneDate("-u", "+%Y-%m-%dT%H:%M:%SZ")
	body := "until=" + strconv.FormatInt(until, 10) + "\nuntil_h=" + untilH + "\nwhy=" + d.keepWhy + "\nby=" + by + "\nat=" + at + "\n"
	if err := os.WriteFile(leaseRun+"/lease", []byte(body), 0o666); err != nil { // # MUTATION-ANCHOR: 861-G21
		a.err.Write([]byte("hw: line 1: " + leaseRun + "/lease: " + err.Error() + "\n"))
		panic(exitNow{1})
	}
	if agentPane != "" {
		if !d.closeObject("pane", agentPane, "agent pane "+agentPane+" closed — the executor is released", "agent pane "+agentPane+" is already gone") {
			return 1 // lease written, so the worktree stays protected while the pane close is retried
		}
	} else {
		a.warn("no pane receipt for this run, so the agent pane could not be identified; nothing was closed")
	}
	a.ok("preview LEASED until " + doneFirstKey(leaseRun+"/lease", "until_h") + " — tab " + tab + ", database and ports kept")
	a.info("why: " + d.keepWhy)
	if p := a.getenv("HW_PORT_WEB"); p != "" {
		a.info("preview: http://127.0.0.1:" + p)
	}
	a.info("release it with: hw preview release " + proj + " " + task + "   (then hw done " + proj + " " + task + " --drop-db)")
	a.info("hw reap will refuse this worktree while the lease holds, and hw status shows it expiring")
	d.took()
	return 0
}
