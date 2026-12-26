package main

// hw done <lane> <task> (train T4): the port of lib/hw/done.sh — cmd_done, the in-use guard (_done_*), the
// close verification (_verify_*) — and of what it reaches in bin/hw and lib/hw/reap.sh (_close_herdr_object,
// _wt_disposition, _reap_worktree, _wt_shed, _lease_write, _brain_leak_at_close, …), byte for byte, with the
// same git, herdr and psql calls in the same order (setup/tests/contract-hw/cases-t4-done holds both).
//
// The argument block is bin/hw's (`if [ "$1" = done ]`), with what bin/hw does before it for every verb: -h or
// --help anywhere is the short usage on stdout, and fewer than two words the same usage on stderr with 64.

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"hwcore/internal/runstate"

	"hwcore/internal/proc"
)

// doneRun is cmd_done's state: its arguments, the flags bin/hw parsed, and the globals the bash shares between
// its helpers (_HERDR_CLOSE_RESULT, WT_VERDICT, WT_WHY, WT_ARCHIVE, WT_MERGE_EVIDENCE, REAP_ARCHIVE_DIR).
type doneRun struct {
	*app
	x        *doneLaneExtra
	binDir   string // HW_BIN_DIR
	wtEngine        // the verdict on the task's worktree: the one `hw reap` decides with
	root     string // _brain_root

	dropDB, force, blocked bool
	verifySkip             string
	acceptReview           string // --accept-review: a brainer's reason to merge without an approved review

	t0, verifySecs int64
	closeResult    string // _HERDR_CLOSE_RESULT
	closeReason    string // _HERDR_CLOSE_REASON

	archiveDir string // REAP_ARCHIVE_DIR
}

// newDoneRun is the state `hw done` starts from; `hw train push` builds one to ask what is still open.
func (a *app) newDoneRun() *doneRun {
	d := &doneRun{app: a, x: doneLoadExtras(a.c.T.File), binDir: a.getenv("HW_CORE_BIN_DIR"), root: a.getenv("HW_CORE_ROOT")}
	if d.binDir == "" {
		d.binDir = a.c.Brain + "/bin"
	}
	if d.root == "" {
		d.root = a.c.Brain
	}
	d.wtEngine = newWtEngine(a, false)
	return d
}

const outboxCloseReceiptEnv = "HW_OUTBOX_CLOSE_RECEIPT"

// The closer, not the flusher, acknowledges guarded outcomes. The receipt
// belongs to the envelope, so a later flush can retire it even after timeout.
func (d *doneRun) outboxCloseReceipt(verdict string) {
	if path := d.getenv(outboxCloseReceiptEnv); path != "" {
		if err := (&fsx{}).writeAtomic(path, []byte(verdict+"\n"), 0o600); err != nil {
			d.Warn("could not record guarded close disposition: " + err.Error())
		}
	}
}

func (d *doneRun) refuseClose(reason string) {
	d.outboxCloseReceipt("refused")
	d.Die(reason)
}

func (a *app) cmdDone() int {
	if a.getenv(outboxCloseReceiptEnv) != "" {
		syscall.CloseOnExec(3) // hold the outbox claim here, not in verification or other children
	}
	// bin/hw, before any verb: -h/--help anywhere is the short page; fewer than two words is a usage error
	for _, x := range a.args {
		if x == "-h" || x == "--help" {
			a.Printf("%s", helpText("short-1"))
			return 0
		}
	}
	if len(a.args) < 1 {
		fmt.Fprint(a.Err, helpText("short-1"))
		return 64
	}
	d := a.newDoneRun()
	args := a.args
	if len(args) < 2 { // # MUTATION-ANCHOR: 861-G01
		a.Die("usage: hw done <lane> <task> [--drop-db] [--force] [--accept-review <why>]")
	}
	dp, dt := args[0], args[1]
	args = args[2:]
	for len(args) > 0 {
		switch args[0] {
		case "--drop-db":
			d.dropDB = true
			args = args[1:]
		case "--force":
			d.force = true
			args = args[1:]
		case "--blocked":
			d.blocked = true
			args = args[1:]
		case "--keep-preview":
			a.Die("hw done --keep-preview was removed in 2.0 — use: hw done without it (--keep-pane --why \"<who>\" at dispatch keeps the executor)")
		case "--why":
			a.Die("hw done --why was removed in 2.0 — use: nothing, it only labelled --keep-preview")
		case "--accept-review":
			if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
				a.Die("--accept-review needs a reason: --accept-review \"<why this merge needs no approved review>\"")
			}
			if a.getenv("HW_TASK") != "" || a.getenv("HW_RUN") != "" {
				a.Die("--accept-review is refused inside an executor (HW_TASK or HW_RUN is set): only a brainer overrides the review gate. Report blocked with done-invoker --blocked instead.")
			}
			d.acceptReview = args[1]
			args = args[2:]
		default:
			a.Die("unknown option: " + args[0] + " (hw done takes --drop-db, --force, --blocked, --accept-review <why>)")
		}
	}
	if d.blocked {
		d.verifySkip = "blocked"
	}
	if d.force {
		d.verifySkip = "--force" // # MUTATION-ANCHOR: 861-G04
	}
	return d.run(a.c.T.CanonProject(dp), dt)
}

// ── the run directories ─────────────────────────────────────────────────────

// taskBase is the directory _task_rundirs and _latest_run_record look in.
func (d *doneRun) taskBase(proj, task string) string {
	base := d.c.LanePath(proj, "worktree", task)
	if base == "" || !isDir(base+"/.hw") {
		// a --worktree none task in a repo lane recorded itself in the work directory, not in the lane's worktree path
		// (the same fallback receipt and revive make); without it no run record is found and an hc terminal is never closed
		base = d.c.Work + "/" + proj + "/" + task
	}
	return base
}

// taskRundirs is _task_rundirs: `fd … "$base/.hw" | sort -r` — newest first, each with fd's trailing slash.
func (d *doneRun) taskRundirs(proj, task string) []string {
	base := d.taskBase(proj, task)
	if !isDir(base + "/.hw") {
		return nil
	}
	var out []string
	for _, id := range RunIDs(base + "/.hw") {
		out = append(out, base+"/.hw/"+id+"/")
	}
	return out
}

func (d *doneRun) newestRundir(proj, task string) string {
	if r := d.taskRundirs(proj, task); len(r) > 0 {
		return r[0]
	}
	return ""
}

// latestRunRecord is _latest_run_record: the newest run's ownership record of that kind, blanks removed.
func (d *doneRun) latestRunRecord(proj, task, kind string) string {
	for _, r := range d.taskRundirs(proj, task) {
		f := r + "/" + kind
		if !readableFile(f) {
			continue
		}
		b, _ := os.ReadFile(f)
		v := strings.Map(func(c rune) rune {
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' {
				return -1
			}
			return c
		}, string(b))
		if v != "" {
			return v
		}
	}
	return ""
}

// doneMarker is the done marker of the run's CURRENT task.
func doneMarker(rundir string) string { return runstate.Current(rundir) + "/done" }

func doneCurrentTask(rundir string) string { return proc.Itoa(runstate.Task(rundir)) }

// ── cmd_done ────────────────────────────────────────────────────────────────

func (d *doneRun) run(proj, task string) int {
	a := d.app
	d.t0 = doneNow()
	if !a.c.T.Known(proj) {
		a.Die("unknown lane: " + proj + " — try: " + a.c.T.NamesBar())
	}
	main := a.c.Checkout(proj)
	wt := a.c.LanePath(proj, "worktree", task)
	if wt == "" {
		wt = a.c.Work + "/" + proj + "/" + task
	}
	branch := "task/" + task
	if a.c.T.Known(proj) {
		branch = a.c.LanePath(proj, "branch", task) // # MUTATION-ANCHOR: 861-G05
	}
	if p := a.pushedElsewhere(proj, wt, branch); p != nil && p.branch != "" {
		a.Info("the run's work is on " + p.branch + ", not " + branch + ": closing against it")
		branch = p.branch
	}
	closeFailed := 0

	// capture first: the live pane is the only source for an old report
	rundir := d.newestRundir(proj, task)
	seq := "" // the task this close was started for
	if rundir != "" {
		seq = doneCurrentTask(rundir)
	}
	checkSameTask := func() {
		// `hw next` may have re-tasked the pane while this close verified
		if rundir != "" {
			if now := doneCurrentTask(rundir); doneAtoi(now) > doneAtoi(seq) {
				d.refuseClose("nothing was closed or removed: " + proj + ":" + task + " was given task " + now + " after this close of task " + seq + " began")
			}
		}
		if expected := a.getenv("HW_OUTBOX_CLOSE_STATE"); expected != "" {
			want, err := os.Stat(expected)
			current := d.newestRundir(proj, task)
			got, statErr := os.Stat(runstate.Current(current))
			if err != nil || current == "" || statErr != nil || !os.SameFile(want, got) {
				d.refuseClose("nothing was closed: the task no longer matches the settled outbox report")
			}
		}
	}
	checkSameTask()
	if d.alreadyClosed(rundir, wt) {
		d.outboxCloseReceipt("closed")
		a.Info(proj + ":" + task + " is already closed (its own done-invoker ran `hw done`; " + wt + " holds no checkout) — nothing to verify, nothing to merge")
		return 0
	}
	if rundir != "" {
		a.snapshotDoneReport(rundir)
	}
	pi := d.inUseGuard(proj, task, rundir)
	if pi != nil && a.getenv("HW_OUTBOX_CLOSE_STATE") != "" {
		recheck := pi.recheck
		pi.recheck = func() {
			checkSameTask()
			recheck()
		}
	}
	_, _, _, onHC := hcRunRecord(rundir)
	guardHC := false
	if onHC && !d.force {
		vendor, _ := doneReceiptLast(rundir+"/receipt.jsonl", "session_vendor")
		guardHC = vendor == "pi"
	}
	// what can still refuse the close runs before anything is written: a refusal after the ledger says "closed" (and `reopened` is
	// gone) leaves a live pane the hook no longer tells the brainer about
	d.brainLeakAtClose(proj, wt, branch)
	v0 := doneNow()
	d.verifyAtClose(d.newestRundir(proj, task), wt, proj, task, branch)
	d.verifySecs = doneNow() - v0
	checkSameTask() // asked again before anything is written or closed
	if pi != nil {
		pi.recheck()
	}
	d.closeResult = ""
	if guardHC {
		// A live Pi may refuse at the kill boundary. Do not mark it closed,
		// clear its reopened marker, or reap anything until close succeeds.
		if pi == nil {
			pi = &piCloseCheck{} // no live Pi was established; don't kill an unexpected executor
		}
		if !d.closeHC(proj, task, pi) {
			d.outcome(proj, task, "terminal on herdr-core")
			return 1
		}
	}
	tab, ws := d.latestRunRecord(proj, task, "tab"), ""
	if tab == "" && !onHC {
		var why string
		if tab, why = d.listed("tab", proj+":"+task); tab == "" && why == "" {
			ws, why = d.listed("workspace", proj+":"+task)
		}
		if why != "" { // a refusal, so nothing is written: its executor may be live
			d.Warn("NOT CLOSED: could not read " + why + ", so whether " + proj + ":" + task + " is still open is UNKNOWN. Nothing was closed or recorded; run it again when herdr answers")
			return 1
		}
	}
	d.ledgerOwed(proj, task, rundir)
	d.ledgerReported(proj, task, rundir)
	if rundir != "" && isFile(runstate.Current(rundir)+"/reopened") {
		os.Remove(runstate.Current(rundir) + "/reopened")
		a.Info("run was reopened by hw revive; closing it clears that marker")
	}

	if rundir != "" && endBlockedWait(runstate.Current(rundir)) {
		a.Info("it had reported BLOCKED and was waiting for a ruling; closing it ends the wait")
	}
	d.cancelLease(rundir)
	d.markClosedByHand(rundir)

	if note := d.reviveLine(proj, task, rundir); note != "" {
		a.Info(note) // # MUTATION-ANCHOR: 861-G06
	}
	if onHC {
		if !guardHC && !d.closeHC(proj, task, nil) {
			closeFailed = 1
		}
		d.outcome(proj, task, "terminal on herdr-core")
	} else if tab != "" {
		if !d.closeObject("tab", tab, "tab "+tab+" closed ("+proj+":"+task+")", "tab "+tab+" is already gone") {
			closeFailed = 1
		}
		d.outcome(proj, task, "tab "+tab)
	} else {
		if ws != "" {
			if !d.closeObject("workspace", ws, "space "+ws+" closed", "space "+ws+" is already gone") {
				closeFailed = 1
			}
			d.outcome(proj, task, "space "+ws)
		} else {
			a.Info("no open tab or space labelled " + proj + ":" + task)
			if a.getenv("HW_DONE_INVOKER_PID") != "" && !(rundir != "" && runIsHere(rundir)) { // a --here pane is no tab and no space: hw done closes nothing for it, by design
				// the close that follows a report (done-invoker's own detached closer): the report just landed, so the run owns a
				// pane, and finding none means hw looked in the wrong place. That is a failed close, not a quiet exit 0.
				d.closeResult = "unfound"
				closeFailed = 1
			}
			d.outcome(proj, task, "")
		}
	}
	if closeFailed == 0 {
		if rundir != "" {
			os.WriteFile(runstate.Current(rundir)+"/closed-ok", nil, 0o666) // what alreadyClosed trusts: the pane close itself succeeded
			a.runEnded(rundir, d.endedHow(), "")
		}
		d.outboxCloseReceipt("closed")
	}
	if rundir != "" {
		doneTool("", nil, d.binDir+"/cockpit-state", "--kick", "--rundir", rundir)
	}
	// the pane is closed: every browser the run started goes with it, even one a lane script put in its own profile and namespace
	a.reapBrowsersOfDir(wt)
	a.dockerHoldTask(wt)      // its containers stop (a worktree kept for a fix round keeps its database, not its memory); removal stays with the worktree
	a.reapChannel(proj, task) // what a person gave this task through the channel dies with it

	if d.x.get(proj, "repoless") == "1" {
		d.repoless(proj, wt)
		d.took()
		return closeFailed
	}
	a.Info("ports released with the panes")

	dbLive := ""
	if a.c.T.Get(proj, "db_provisioned") != "" {
		dbLive = d.database(wt)
	} else {
		a.Info(proj + " has no per-worktree database to release")
	}

	base := a.c.T.BaseOrMain(proj)
	ahead, aheadRef, aheadNote := int64(0), base, ""
	hasBranch, uncounted := doneHasRef(main, "refs/heads/"+branch) // uncounted: why the commits to merge could not be counted
	if hasBranch {
		var hasOrigin bool
		hasOrigin, uncounted = doneHasRef(main, "refs/remotes/origin/"+base)
		if hasOrigin {
			aheadRef = "origin/" + base
			fh, _ := doneLimited(hcReadTimeout, "git", "-C", main, "rev-parse", "--git-path", "FETCH_HEAD")
			fh = bashSub(fh)
			if fh != "" {
				fh = main + "/" + fh
			}
			if fh != "" && isFile(fh) {
				epoch := int64(0)
				if st, err := os.Stat(fh); err == nil {
					epoch = st.ModTime().Unix()
				}
				if epoch > 0 {
					aheadNote = " (origin fetched " + fmt.Sprint((doneNow()-epoch)/3600) + "h ago)"
				}
			}
		} else {
			aheadNote = " (no origin/" + base + " — counted against the local checkout, which may be behind origin)"
		}
		if uncounted == "" {
			out, rc := doneLimited(hcReadTimeout, "git", "-C", main, "rev-list", "--count", aheadRef+".."+branch)
			if s := bashSub(out); rc == 0 && doneAllDigits(s) {
				ahead = doneAtoi(s)
			} else {
				uncounted = "git rev-list " + aheadRef + ".." + branch + " " + proc.WhyUnread(rc)
			}
		}
	}
	dirty := "0"
	if isDir(wt) {
		out, rc := doneLimited(hcReadTimeout, "git", "-C", wt, "status", "--porcelain")
		if rc != 0 {
			dirty = "unknown"
		} else if s := bashSub(out); s != "" {
			dirty = fmt.Sprint(strings.Count(s, "\n") + 1)
		}
	}
	syncLines := ""
	if strings.HasPrefix(aheadRef, "origin/") {
		syncLines = "  git fetch origin\n  git checkout " + base + "\n  git pull"
	} else {
		syncLines = "  git checkout " + base + "\n  " + a.CDim + "# no origin in " + main + " — nothing to fetch or pull" + a.C0
	}
	if hasBranch && ahead > 0 {
		if gate := d.reviewGate(proj, task, main, wt, branch, rundir, d.acceptReview); gate.allow {
			a.Printf("\n%sMerge it:%s\n\n  cd %s\n%s\n  git merge --no-ff %s          # %d commit(s) against %s%s — or open a PR and squash-merge it\n\n",
				a.CB, a.C0, main, syncLines, branch, ahead, aheadRef, aheadNote)
			for _, n := range gate.notes {
				a.Info(n)
			}
			if gate.readyPR > 0 {
				a.Printf("  gh pr ready %d          # the PR is a draft; this head is the one the review covers\n\n", gate.readyPR)
			}
		} else {
			a.Printf("\n%s%s%s\n", a.CB, gate.deny, a.C0)
			for _, l := range append(gate.why, gate.how...) {
				a.Printf("  %s\n", l)
			}
			a.Printf("\n")
		}
	} else if hasBranch || uncounted != "" {
		a.Printf("\n")
		if uncounted != "" {
			a.Warn("COULD NOT COUNT the commits of " + branch + ": " + uncounted + ". That is not the same as none — look before you remove anything:")
			a.Printf("\n  git -C %s log --oneline %s..%s\n\n", main, aheadRef, branch)
		} else {
			a.Warn("NOTHING TO MERGE: " + branch + " exists but is level with " + aheadRef + " — 0 commits." + aheadNote)
		}
		switch {
		case dirty == "unknown":
			a.Warn("and whether the worktree holds uncommitted changes could NOT be read (git status failed). That is not the same as none — look before you remove anything.")
		case doneAtoi(dirty) > 0: // # MUTATION-ANCHOR: 861-G07
			a.Warn("and the worktree holds " + dirty + " uncommitted change(s). THE WORK IS NOT ON THE BRANCH.")
			a.Warn("It exists in exactly one place: " + wt)
			a.Warn("Commit it there before anything else, or it is one `git worktree remove` from gone:")
			a.Printf("\n  git -C %s add -A && git -C %s commit -m \"<what this is>\"\n\n", wt, wt)
			a.Warn("`hw reap` already refuses this worktree while it is dirty, so nothing is lost right now.")
		case uncounted == "":
			a.Info("the worktree is clean too, so this task produced no committed change")
		}
	} else {
		a.Printf("\n")
		a.Info("no branch " + branch + " in " + main + " — nothing to merge")
		a.Info("that is expected for a --worktree none task: it ran in a work directory, not a worktree")
	}
	unlisted := ""
	if !isDir(wt) && branch != "" {
		out, rc := doneLimited(hcReadTimeout, "git", "-C", main, "worktree", "list", "--porcelain")
		if rc != 0 {
			unlisted = "git worktree list " + proc.WhyUnread(rc)
		}
		// awk -v b="refs/heads/$branch" '/^worktree /{w=$2} /^branch /{if ($2==b) print w}' | head -1
		found, w, printed := "", "", false
		for _, l := range strings.Split(out, "\n") {
			fs := strings.Fields(l)
			f2 := ""
			if len(fs) > 1 {
				f2 = fs[1]
			}
			if strings.HasPrefix(l, "worktree ") {
				w = f2
			}
			if strings.HasPrefix(l, "branch ") && f2 == "refs/heads/"+branch && !printed {
				found, printed = w, true
			}
		}
		if found != "" && isDir(found) {
			wt = found
			a.Warn("its worktree is not at the canonical root: " + wt)
		}
	}
	if !isDir(wt) {
		if unlisted != "" {
			a.Warn("no worktree at " + wt + ", and whether " + branch + " has one elsewhere could not be read: " + unlisted)
		} else {
			a.Printf("  %sno worktree for %s — already removed, or it never had one%s\n\n", a.CDim, branch, a.C0)
		}
		if dbLive != "" {
			a.Warn("database " + dbLive + " is STILL LIVE — drop it with: hw done " + proj + " " + task + " --drop-db")
		}
		d.took()
		return closeFailed
	}
	wtBranch := branch
	_, wtRC := doneLimited(hcReadTimeout, "git", "-C", wt, "rev-parse", "--git-dir")
	if wtRC == 0 {
		var out string
		if out, wtRC = doneLimited(hcReadTimeout, "git", "-C", wt, "symbolic-ref", "--short", "HEAD"); wtRC == 0 {
			wtBranch = bashSub(out)
		} else {
			wtBranch = bashSub(out + "detached\n")
		}
	}
	if wtRC == proc.ToolTimedOut { // which branch it holds decides whether it may go
		d.set("undetermined", "git timed out in "+wt)
	} else {
		d.disposition(main, wt, wtBranch, base)
	}
	if d.verdict == "safe" || d.verdict == "archivable" { // # MUTATION-ANCHOR: 861-G09
		if rundir != "" && readableFile(rundir+"/receipt.jsonl") {
			if v, _ := doneReceiptLast(rundir+"/receipt.jsonl", "session_resume"); v != "" {
				a.Info("removing the worktree also ends `hw revive " + proj + " " + task + "` for this session")
			}
		}
		a.Printf("%sReaping it — %s%s\n", a.CB, a.C0, d.why)
		if d.reapWorktree(proj, main, wt, wtBranch, base) {
			if d.archiveDir != "" {
				a.Info("its outputs are in " + d.archiveDir)
			}
			if strings.HasPrefix(aheadRef, "origin/") {
				a.Info("a pushed branch stays on origin: git -C " + main + " push origin --delete " + branch)
			}
			dbLive = ""
		}
	} else {
		a.Printf("  %s%s DO NOT REMOVE THIS WORKTREE YET%s\n", a.CWarn, "!", a.C0)
		a.Printf("      %s%s%s\n", a.CDim, d.why, a.C0)
		switch d.verdict {
		case "irreplaceable":
			a.Printf("      %sgit status reports this worktree clean and it is not — those paths are%s\n", a.CDim, a.C0)
			a.Printf("      %signored, so `git worktree remove` would delete them with no warning.%s\n", a.CDim, a.C0)
			a.Printf("      %sMove what you need out first, then re-run `hw done` or `hw reap`.%s\n", a.CDim, a.C0)
		case "unmerged":
			a.Printf("      %sMerge it first (above), then `hw reap %s`.%s\n", a.CDim, proj, a.C0)
		case "dirty":
			a.Printf("      %sCommit or discard those changes, then `hw reap %s`.%s\n", a.CDim, proj, a.C0)
		case "held":
			a.Printf("      %sThat pane is still sitting in it. Nothing to do until it moves.%s\n", a.CDim, a.C0)
		case "not-a-worktree":
			a.Printf("      %sNothing to remove and nothing to merge: no branch was ever created for it.%s\n", a.CDim, a.C0)
			a.Printf("      %sIts contents are the task output. Move what is worth keeping, then delete it by hand.%s\n", a.CDim, a.C0)
		case "undetermined":
			a.Printf("      %sThis is NOT a verdict that the worktree is needed — it is the absence of one.%s\n", a.CDim, a.C0)
			a.Printf("      %sFix what could not be read, then re-run. Do not remove it on the strength of%s\n", a.CDim, a.C0)
			a.Printf("      %sa check that did not run: that is how 588K went once.%s\n", a.CDim, a.C0)
		case "locked":
			a.Printf("      %sSomebody holds it; unlock it once nobody does, then `hw reap %s`.%s\n", a.CDim, proj, a.C0)
		case "leased":
			a.Printf("      %sSomebody is still going to look at this preview. <run dir>/lease says who and until when;%s\n", a.CDim, a.C0)
			a.Printf("      %sdeleting that file ends it early.%s\n", a.CDim, a.C0)
		}
		a.Printf("      %sSurvey every worktree the same way: hw reap %s%s\n\n", a.CDim, proj, a.C0)
	}
	if dbLive != "" {
		a.Warn("database " + dbLive + " is STILL LIVE — drop it with: hw done " + proj + " " + task + " --drop-db")
	}
	d.took()
	return closeFailed
}

// took is _done_took: where the seconds went, once the close took five or more.
func (d *doneRun) took() {
	total := doneNow() - d.t0
	if total >= 5 {
		d.Info(fmt.Sprintf("hw done took %ds: verification %ds, everything else %ds", total, d.verifySecs, total-d.verifySecs))
	}
}

// alreadyClosed: the run reported (done marker), its own close SUCCEEDED (closed-ok, written after the pane close), it was not
// reopened by `hw revive` (and no newer report followed the close), and its worktree is no checkout any more (no .git: a reaped worktree leaves `.hw/`). Then a second
// `hw done` would verify and `git status` the PARENT repo (measured 2026-11-09). Any other state is closed the long way.
func (d *doneRun) alreadyClosed(rundir, wt string) bool {
	if rundir == "" || d.force || d.dropDB {
		return false
	}
	_, err := os.Lstat(wt + "/.git")
	return err != nil && runstate.Closed(runstate.Current(rundir))
}

// markClosedByHand is _done_mark_closed_by_hand: written once, beside the task's done marker.
func (d *doneRun) markClosedByHand(rundir string) {
	rundir = strings.TrimSuffix(rundir, "/")
	if rundir == "" || !isDir(rundir) {
		return
	}
	mark := doneDirname(doneMarker(rundir)) + "/closed-by-hand"
	if _, err := os.Lstat(mark); err == nil {
		return
	}
	by, reported := "none", "no"
	if d.blocked {
		by = "--blocked"
	}
	if d.force {
		by = "--force"
	}
	if isFile(doneMarker(rundir)) {
		reported = "yes"
	}
	if os.MkdirAll(doneDirname(mark), 0o777) != nil {
		return
	}
	os.WriteFile(mark, []byte(fmt.Sprintf("at=%d\nby=%s\nreported=%s\n", doneNow(), by, reported)), 0o666) // # MUTATION-ANCHOR: 861-G10
}

// reviveLine is _done_revive_line: whether `hw revive` can bring the session back.
func (d *doneRun) reviveLine(proj, task, rundir string) string {
	if rundir != "" && readableFile(rundir+"/receipt.jsonl") {
		if b, err := os.ReadFile(rundir + "/receipt.jsonl"); err == nil && doneReSessionResume.Match(b) {
			return "if this closes and you wanted it back: hw revive " + proj + " " + task + " — run " + doneBasename(rundir) + " recorded a session_resume, so the conversation is addressable"
		}
	}
	return "NOTE: hw revive " + proj + " " + task + " will NOT bring this back — " + doneBasename(rundir) + " recorded no session_resume, so the conversation is not addressable and closing is final for it"
}

// outcome is _done_outcome: which of three facts the close was.
func (d *doneRun) outcome(proj, task, what string) {
	switch d.closeResult {
	case "closed":
		d.Ok("CLOSED: " + what + " — this call closed it (" + proj + ":" + task + ")")
	case "absent":
		d.Info("NOTHING TO CLOSE: " + what + " was already gone when hw asked — this call closed nothing, and that is not a failure (" + proj + ":" + task + ")")
	case "unfound":
		d.Warn("NOT CLOSED — NOTHING FOUND: the report of " + proj + ":" + task + " was just delivered, so its executor owns a tab, space or terminal, and hw found none labelled that way. This call closed nothing and exits non-zero (close-failed): look before anything else: hw status")
	case "failed":
		d.Warn("NOT CLOSED — FAILED: " + what + " may still be RUNNING; this call did not close it and exits non-zero (" + proj + ":" + task + "). Look before anything else: hw status")
	default:
		d.Info("NOTHING TO CLOSE: no open tab or space labelled " + proj + ":" + task + " — closed earlier or never opened, so this call closed nothing, and that is not a failure")
	}
}

// listed is herdrLookup over its own run of `herdr <kind> list`.
func (d *doneRun) listed(kind, label string) (id, why string) {
	r := proc.ExtRun(proc.ExtCall{Name: "herdr", Args: []string{kind, "list"}, KeepErr: true, Signal: true, Timeout: hcReadTimeout})
	if id, why = herdrLookup(r, kind, label); why != "" {
		why = "herdr " + kind + " list (" + why + ")"
	}
	return id, why
}

// closeObject is _close_herdr_object: closed, absent (herdr's own list proves it gone), or failed.
func (d *doneRun) closeObject(kind, id, success, absent string) bool {
	d.closeResult = "failed"
	out, rc := doneCaptureLimited(proc.ToolChangeLimit, "herdr", kind, "close", id)
	if rc == 0 {
		d.closeResult = "closed"
		d.Ok(success)
		return true
	}
	reason := doneHeadTr(out, 3)
	if reason == "" {
		reason = "no reason returned"
	}
	d.closeReason = ""
	switch d.objectExists(kind, id) { // # MUTATION-ANCHOR: 861-G11
	case 0:
		d.Warn("CLOSE FAILED: " + kind + " " + id + " still exists (close exit " + proc.Itoa(rc) + ": " + reason + ")")
		return false
	case 1:
		d.closeResult = "absent"
		d.Info(absent)
		return true
	}
	d.Warn("CLOSE FAILED: " + kind + " " + id + " could not be closed (exit " + proc.Itoa(rc) + ": " + reason + ")")
	d.Warn("absence could not be verified: " + d.closeReason)
	return false
}

// objectExists is _herdr_object_exists: 0 present, 1 absent, 2 unknown (closeReason says why).
func (d *doneRun) objectExists(kind, id string) int {
	var array, fieldName string
	switch kind {
	case "pane":
		array, fieldName = "panes", "pane_id"
	case "tab":
		array, fieldName = "tabs", "tab_id"
	case "workspace":
		array, fieldName = "workspaces", "workspace_id"
	default:
		d.closeReason = "unknown herdr object kind: " + kind
		return 2
	}
	out, rc := doneCaptureLimited(hcReadTimeout, "herdr", kind, "list")
	if rc != 0 && rc != proc.ToolTimedOut && proc.HerdrNoServer(out) {
		return 1 // no server holds nothing
	}
	if rc != 0 {
		d.closeReason = "list " + proc.WhyUnread(rc) + ": " + doneHeadTr(out, 3)
		return 2
	}
	r := doneListHas(out, array, fieldName, id)
	if r == 2 {
		d.closeReason = "list returned no parseable .result." + array + " array"
	}
	return r
}

// repoless is the close of a lane with no repository: its work directory is the output, reported, never removed.
func (d *doneRun) repoless(proj, wt string) {
	a := d.app
	if isDir(wt) {
		n := 0
		doneWalkFiles(wt, func(p string) {
			if !strings.Contains(p, "/.hw/") {
				n++
			}
		})
		szOut, _ := doneTool("", nil, "du", "-sh", wt)
		sz := ""
		if f := strings.Fields(t4FirstLine(szOut)); len(f) > 0 {
			sz = f[0]
		}
		if n == 0 { // # MUTATION-ANCHOR: 861-G12
			a.Info("no artifacts in " + wt + " (correct when the output was a report)")
		} else {
			a.Warn(fmt.Sprintf("artifacts KEPT in %s (%d files, %s) — hw never deletes them", wt, n, sz))
		}
	} else {
		a.Info("no work directory at " + wt)
	}
	a.Printf("\n  %sNothing to merge:%s %s has no repository.\n  Move anything worth keeping out of %s yourself.\n\n", a.CB, a.C0, proj, wt)
}

func t4FirstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// database is the per-worktree database of a lane with `db.provisioned`: reported, dropped only when asked.
// It returns what stays live ("name (size)") for the end of the close to name.
func (d *doneRun) database(wt string) string {
	a := d.app
	db := strings.NewReplacer("-", "_", "/", "_").Replace(doneBasename(wt))
	user := doneWhoami()
	out, rc := doneLimited(hcReadTimeout, "psql", "-U", user, "-d", "postgres", "-Atc", "select 1 from pg_database where datname = '"+db+"'")
	if rc != 0 {
		a.Warn("could not read whether the database " + db + " exists: psql " + proc.WhyUnread(rc))
		return ""
	}
	if !strings.Contains(out, "1") {
		a.Info("no database named " + db)
		return ""
	}
	sizeOut, src := doneLimited(hcReadTimeout, "psql", "-U", doneWhoami(), "-d", "postgres", "-Atc", "select pg_size_pretty(pg_database_size('"+db+"'))")
	if src == proc.ToolTimedOut {
		sizeOut = "size unread"
	} else if src != 0 {
		panic(proc.ExitNow{Code: src}) // `size="$(psql …)"` under set -e: a failed size query ends hw done, silently
	}
	size := bashSub(sizeOut)
	if d.dropDB { // # MUTATION-ANCHOR: 861-G13
		if _, rc := doneLimited(proc.ToolChangeLimit, "psql", "-U", doneWhoami(), "-d", "postgres", "-q", "-c", "DROP DATABASE \""+db+"\""); rc == 0 {
			a.Ok("database " + db + " dropped (was " + size + ")")
		} else if rc == proc.ToolTimedOut {
			a.Warn("could not confirm the drop of " + db + ": psql timed out after " + proc.ToolChangeLimit.String() + ". Look before you try again: psql -l")
		} else {
			a.Warn("could not drop " + db + " — open connections? try again once the panes are gone")
		}
		return ""
	}
	return db + " (" + size + ")"
}

// doneWhoami is `id -un`.
func doneWhoami() string {
	out, _ := doneTool("", nil, "id", "-un")
	return bashSub(out)
}

// cancelLease ends the chaining-lease timer a --keep-pane run left running. Its scheduler is
// `nohup bash -c 'sleep N; exec hw chaining-lease-expire …'`: 3600 s of sleeper that, after `hw done`, has nothing
// left to expire (QA 2026-11-09 found two). The pid comes from the lease file and is signalled only while its
// command line still names chaining-lease-expire — a recycled pid is somebody else's.
func (d *doneRun) cancelLease(rundir string) {
	pids := cancelLeaseTimers(rundir)
	for _, pid := range pids {
		d.app.Info("cancelled the chaining lease timer (pid " + strconv.Itoa(pid) + "): this task is closed, nothing is left to expire")
	}
	if len(pids) == 0 {
		return
	}
	if f, err := os.OpenFile(rundir+"/chaining-lease", os.O_WRONLY|os.O_APPEND, 0o666); err == nil {
		f.WriteString("state=cancelled\n")
		f.Close()
	}
}

// cancelLeaseTimers signals every chaining-lease timer of the run and answers the pids it ended. The lease file keeps only the
// NEWEST scheduler (`hw next` writes task N's over task N-1's), so the run's other timers are found by their command line, which
// carries the run directory. A pid is signalled only while its command line still names chaining-lease-expire.
func cancelLeaseTimers(rundir string) (cancelled []int) {
	rundir = strings.TrimSuffix(rundir, "/")
	if rundir == "" || !isFile(rundir+"/chaining-lease") { // a run that never held a lease has no timer to look for
		return nil
	}
	pids := map[int]bool{}
	if pid, err := strconv.Atoi(t3LeaseField(rundir, "scheduler_pid")); err == nil && pid > 1 {
		pids[pid] = true
	}
	if out, err := exec.Command("pgrep", "-f", "chaining-lease[- ]expire.*"+regexp.QuoteMeta(rundir)+" ").Output(); err == nil {
		for _, f := range strings.Fields(string(out)) {
			if pid, err := strconv.Atoi(f); err == nil && pid > 1 {
				pids[pid] = true
			}
		}
	}
	for pid := range pids {
		cmdline, _ := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
		if !(strings.Contains(string(cmdline), "chaining-lease expire") || strings.Contains(string(cmdline), "chaining-lease-expire")) {
			continue
		}
		exec.Command("pkill", "-P", strconv.Itoa(pid)).Run() // the sleep: killing bash alone orphans it
		if syscall.Kill(pid, syscall.SIGTERM) == nil {
			cancelled = append(cancelled, pid)
		}
	}
	return cancelled
}
