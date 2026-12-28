package main

// `hw reap` — lib/hw/reap.sh (cmd_reap and the removal `hw done` shares with it), with the verdicts of bin/hw
// (_wt_disposition, _workdir_disposition, _wt_branch_merged, the retention windows). `hw reap` with and without
// --apply is this one run: the dry run is the same walk with every removal an `if apply` away, so the plan it prints is
// what --apply would do (there was a second engine for the plan, whose verdicts had already drifted from this one).
//
// WHAT IS KEPT FROM BASH ON PURPOSE, bugs and orderings included: every git, herdr, psql, pg_dump, pg_restore and
// fd call is made with bash's argv in bash's order (the contract records them in `calls`); `safe` stays an
// allowlist (nothing is removed unless its verdict is `safe` or `archivable`, and an archived worktree is judged
// again); the retention log is written BEFORE a removal by retention, never after.
//
// Everything a case needs to tell the two apart is in contract-hw/cases-t4-reap; every guard that must not move
// carries a mutation-anchor marker (865-G<nn>) held by setup/tests/865-las-anclas-de-reap.sh.

import (
	"errors"
	"hwcore/internal/runstate"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/runlock"

	"hwcore/internal/jsonval"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

type reapApplyRun struct {
	wtEngine // the verdict on a worktree, the one `hw done` shares
	apply    bool

	// WD_VERDICT, WD_WHY, WD_RET_AGE
	wdVerdict, wdWhy, wdRetAge string
	// RET_AGE, RET_WIN, RET_KIND
	retAge, retWin, retKind string
	// WT_BUILD_DIRS, WT_BUILD_KB, WT_BUILD_AGE
	buildDirs string
	buildKB   int64
	buildAge  int64
	// REAP_ARCHIVE_DIR
	archiveDir string
}

func (a *app) cmdReapApply() int {
	// bin/hw: `need herdr; need git` come before any verb
	for _, tool := range []string{"herdr", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			a.Die("missing required command: " + tool)
		}
	}
	if !hasApply(a.args) { // the plan asks git the same question of a worktree more than once. --apply re-reads on purpose, right before it removes (internal/proc/ext_memo.go)
		defer proc.MemoReads()()
	}
	r := &reapApplyRun{wtEngine: newWtEngine(a, true)}
	return r.cmdReap()
}

// ── the paths bin/hw spells ────────────────────────────────────────────────────

func (r *reapApplyRun) archiveRoot() string { // _archive_root
	if v := r.a.getenv("HW_ARCHIVE_ROOT"); v != "" {
		return v
	}
	return reapApplyDirname(r.a.c.Work) + "/archive"
}

func (r *reapApplyRun) logFile() string { // _reap_log_file
	if v := r.a.getenv("HW_REAP_LOG"); v != "" {
		return v
	}
	return r.a.c.Brain + "/.hw-reap-retention.log"
}

func (r *reapApplyRun) logReady() bool { // _reap_log_ready: `: >> "$(_reap_log_file)"`
	f, err := os.OpenFile(r.logFile(), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
	if err != nil {
		// `: >> file 2>/dev/null` — the redirections apply left to right, so the failed `>>` is reported BEFORE stderr is
		// silenced: bash names its own source line (reap.sh, line 560) and the errno, on the real stderr.
		var pe *fs.PathError
		why := err.Error()
		if errors.As(err, &pe) {
			why = pe.Err.Error()
		}
		if why != "" {
			why = strings.ToUpper(why[:1]) + why[1:]
		}
		bin := r.a.getenv("HW_CORE_BIN_DIR")
		if bin == "" {
			bin = r.a.c.Brain + "/bin"
		}
		r.a.printErr(bin + "/../lib/hw/reap.sh: line 560: " + r.logFile() + ": " + why)
		return false
	}
	f.Close()
	return true
}

func (r *reapApplyRun) canonicalRoot(proj string) (string, bool) { // _wt_canonical_root
	d := r.a.c.LanePath(proj, "worktree", "__probe__")
	if d == "" {
		return "", false
	}
	return reapApplyDirname(d), true
}

func (r *reapApplyRun) retentionDays(def, value string) string { // _retention_days
	if !reapApplyAllDigits(value) {
		return def
	}
	if len(value) > 9 {
		value = value[:9]
	}
	return proc.Itoa(int(reapApplyAtoi(value)))
}

func (r *reapApplyRun) windowDays(envName, table, def string) string {
	v := r.a.getenv(envName)
	if v == "" { // `: "${VAR:=$_LC_RETENTION_...}"`
		v = table
	}
	if v == "" {
		v = def
	}
	return r.retentionDays(def, v)
}

func (r *reapApplyRun) buildWindow() string {
	return r.windowDays("HW_BUILD_OUTPUT_DAYS", r.a.c.T.RetBuild, "7")
}

func (r *reapApplyRun) blockedWaitHours() string { // _blocked_wait_hours
	h := r.a.getenv("HW_BLOCKED_WAIT_HOURS")
	if h == "" {
		h = "24"
	}
	if !reapApplyAllDigits(h) {
		h = "24"
	}
	return h
}

// ── cmd_reap ───────────────────────────────────────────────────────────────────

func (r *reapApplyRun) usage() {
	a := r.a
	a.printErr("usage: hw reap [<lane>] [--apply] — surveys the lane's git worktrees, its merged task branches no worktree holds, AND the loose work dirs beside them (" + a.c.Work + "/<lane>). --apply removes what is safe; a merged worktree whose only ignored content is .artifacts/qa-report/test-results/playwright-report has it copied to " + r.archiveRoot() + "/<lane>/<task>/ and verified first, and a db.provisioned lane's database is pg_dump'ed there before it is dropped. A worktree whose hw lock outlived its executor (no pane in it) a detached tree under the cache (a gate, a cut, a triage base) over 24h old, and a clean detached worktree named hwscratch-* are removed too. A dirty or unmerged worktree of a task that reported over 24h ago has its uncommitted diff, untracked and unrebuildable ignored files copied and verified to " + r.archiveRoot() + "/<lane>/<date>/<task>/ first, then is removed; its branch is kept. Occupied (a live pane, a live lease), open and recent ones stay. What reap archived is pruned after 30 days. Retention: a loose work dir whose task REPORTED (done, or blocked and closed) and not occupied is safe once every artifact is older than artifact_retention_days (14), a backup (*.tgz, *.tar.gz, *.tar, or a name containing backup) older than backup_retention_days (60) — both in projects.json under retention, 0 disables a window, HW_ARTIFACT_RETENTION_DAYS/HW_BACKUP_RETENTION_DAYS override; the dry run says «retention: Nd > 14d», and every removal by retention appends a line (time, lane, path, task, age, size, reason) to " + r.logFile() + " (HW_REAP_LOG). A task that never reported or has a live pane is kept at any age. A kept worktree idle past build_output_days (7; 0 disables) has its .next/.turbo freed (dry run lists them with sizes; --apply logs each); never one with a live pane or process in it. It also closes an executor kept after a --blocked report and left unanswered past HW_BLOCKED_WAIT_HOURS (default 24).")
}

func (a *app) printErr(s string) { a.Term.Err.Write([]byte(s + "\n")) }

func (r *reapApplyRun) cmdReap() int {
	a := r.a
	apply := false
	projFilter := ""
	for _, arg := range a.args {
		switch {
		case arg == "--apply":
			apply = true
		case arg == "-h" || arg == "--help":
			r.usage()
			return 0
		case strings.HasPrefix(arg, "-"):
			a.Die("unknown option: " + arg)
		default:
			projFilter = a.c.T.CanonProject(arg)
		}
	}
	r.apply = apply

	var totalSafe, totalKept, totalRemoved, buildKBTotal int64
	for _, proj := range a.c.T.Survey {
		main := a.c.Checkout(proj)
		// _repo_lanes: a lane with a checkout; a repoless lane has no git to survey, but its loose work dirs
		// are retired by the same retention below (one such lane held 149 never-reaped dirs)
		if main == "" && a.c.T.Get(proj, "repoless") == "" {
			continue
		}
		if projFilter != "" && projFilter != proj {
			continue
		}
		if main != "" && !isDir(main) {
			continue
		}
		base := a.c.T.BaseOrMain(proj)
		a.Printf("\n  %s%s%s  (base %s)\n", a.CB, proj, a.C0, base)
		laneSafe0, laneRemoved0 := totalSafe, totalRemoved
		if seedFrom := a.c.T.Get(proj, "reap_copies_from"); seedFrom != "" {
			note, _, _ := r.seedPatterns(main + "/" + seedFrom)
			a.Info(note)
		}

		var wts []string
		if main != "" {
			listing, _, _ := reapApplyGit(main, "worktree", "list", "--porcelain")
			for _, l := range strings.Split(listing, "\n") {
				if strings.HasPrefix(l, "worktree ") {
					wts = append(wts, l[len("worktree "):])
				}
			}
		}
		if len(wts) > 0 { // tail -n +2: the main checkout is git's first entry
			wts = wts[1:]
		}
		for _, wt := range wts {
			if wt == "" {
				continue
			}
			if wt == main {
				continue
			}
			branch := "detached"
			if o, _, rc := reapApplyGit(wt, "symbolic-ref", "--short", "HEAD"); rc == 0 {
				branch = bashSub(o)
			}
			if a.c.T.Get(proj, "db_provisioned") != "" {
				for _, rdb := range r.receiptDatabases(wt) {
					r.dbLedgerAdd(proj, rdb, wt)
				}
			}
			r.disposition(main, wt, branch, base)
			if r.verdict == "safe" || r.verdict == "archivable" || r.verdict == "closed" { // # MUTATION-ANCHOR: 865-G02
				totalSafe++
				if apply {
					if r.reapWorktree(proj, main, wt, branch, base) {
						totalRemoved++
					}
				} else {
					a.Ok(reapApplyBasename(wt) + "  " + a.CDim + r.why + a.C0)
					if r.verdict == "archivable" {
						a.Printf("      %sarchive to %s/%s/%s, then remove%s\n", a.CDim, r.archiveRoot(), proj, reapApplyBasename(wt), a.C0)
					}
					if r.verdict == "closed" {
						a.Printf("      %sarchive to %s/%s/<date>/%s, then remove — the branch stays%s\n", a.CDim, r.archiveRoot(), proj, reapApplyBasename(wt), a.C0)
					}
					a.dockerReapTask(wt, false)
				}
				continue
			}
			totalKept++
			a.Printf("  %s!%s %s %s%s: %s%s\n", a.CWarn, a.C0, reapApplyPad(reapApplyBasename(wt), 42), a.CDim, r.verdict, r.why, a.C0)
			if r.buildIdle(proj, wt) {
				bwin := r.buildWindow()
				r.wdRetAge = proc.Itoa(int(r.buildAge))
				r.wdWhy = "build output retention: " + r.wdRetAge + "d > " + bwin + "d"
				dirs := r.buildDirsShown(wt)
				if !apply {
					buildKBTotal += r.buildKB
					a.Printf("      %sbuild output of %s idle %dd > %sd, would free %d MB: %s%s\n", a.CDim, reapApplyBasename(wt), r.buildAge, bwin, r.buildKB/1024, dirs, a.C0)
				} else if r.logReady() { // # MUTATION-ANCHOR: 865-G38
					buildKBTotal += r.buildKB
					for _, bd := range reapApplyLines(r.buildDirs) {
						bkb := r.duKB(bd)
						if r.logRetention(proj, bd, bkb) {
							reapApplyRC("rm", "-rf", bd)
						}
					}
					a.Printf("      %sbuild output of %s idle %dd > %sd, freed %d MB: %s%s\n", a.CDim, reapApplyBasename(wt), r.buildAge, bwin, r.buildKB/1024, dirs, a.C0)
				} else {
					a.Warn("kept the build output of " + reapApplyBasename(wt) + " — " + r.logFile() + " cannot be written, and an unlogged removal is the one this log forbids")
				}
			}
		}

		// ── the merged task branches no worktree holds ──
		var orphans []string
		if main != "" {
			orphans = r.orphanBranches(proj, main, base)
		}
		for _, ob := range orphans {
			totalSafe++
			if apply {
				if r.deleteBranch(main, ob, base) {
					totalRemoved++
					a.Ok("deleted " + ob + "  " + a.CDim + "(merged, no worktree)" + a.C0)
				} else {
					a.Warn("kept " + ob + " — git refused a safe delete, so git does not see it as merged")
				}
			} else {
				a.Ok(ob + "  " + a.CDim + "branch merged into " + base + ", no worktree holds it" + a.C0)
			}
		}

		// ── second pass: the loose work dirs ──
		wdRoot := a.c.Work + "/" + proj
		looseSeen := 0
		if isDir(wdRoot) {
			listed, _ := reapApplyFd("-H", "-t", "d", "-d", "1", ".", wdRoot)
			var ds []string
			for _, l := range strings.Split(listed, "\n") {
				if l == "" {
					continue
				}
				ds = append(ds, strings.TrimSuffix(l, "/"))
			}
			sorted := reapApplySort(strings.Join(ds, "\n") + "\n")
			for _, wd := range reapApplyLines(sorted) {
				r.workdirDisposition(proj, wd)
				if r.wdVerdict == "worktree" {
					continue
				}
				looseSeen++
				if r.wdVerdict == "safe" {
					totalSafe++
					if apply {
						var retKB int64
						if r.wdRetAge != "" {
							if !r.logReady() { // # MUTATION-ANCHOR: 865-G04
								a.Warn("kept " + reapApplyBasename(wd) + " — it is past retention but " + r.logFile() + " cannot be written, and a removal by retention is never unlogged")
								continue
							}
							retKB = r.duKB(wd)
						}
						a.reapBrowsersOfDir(wd) // a browser of a run in this directory dies with it, whatever profile its launcher picked
						a.dockerReapTask(wd, true)
						a.reapChannel(proj, reapApplyBasename(wd))
						a.runsReaped(wd, "")
						if removeWithRunTmps(a.getenv, wd, r.archiveRoot()+"/"+proj+"/"+reapApplyBasename(wd), a.Warn, a.Info, func() bool { return r.rmWorkdir(wd) }) {
							totalRemoved++
							if r.wdRetAge != "" {
								if !r.logRetention(proj, wd, retKB) {
									a.Warn("removed " + wd + " by retention but could not append to " + r.logFile() + " — record it by hand: " + r.wdRetAge + "d, " + proc.Itoa(int(retKB)) + "KB, " + r.wdWhy)
								}
							}
							why := ""
							if r.wdRetAge != "" {
								why = ", " + r.wdWhy
							}
							a.Ok("removed " + reapApplyBasename(wd) + "  " + a.CDim + "(loose work dir" + why + ")" + a.C0)
						} else {
							a.Warn("could not remove " + wd + " — it read as safe and the delete failed, which is the one outcome worse than keeping it. Run it by hand and read what rm says.")
						}
					} else {
						a.Ok(reapApplyBasename(wd) + "  " + a.CDim + "loose work dir: " + r.wdWhy + a.C0)
						a.dockerReapTask(wd, false)
					}
				} else {
					totalKept++
					a.Printf("  %s!%s %s %s%s: %s%s\n", a.CWarn, a.C0, reapApplyPad(reapApplyBasename(wd), 42), a.CDim, r.wdVerdict, r.wdWhy, a.C0)
				}
			}
		}
		if looseSeen == 0 {
			a.Info("no loose work dirs under " + wdRoot)
		}

		// ── the databases hw recorded whose worktree is gone ──
		if a.c.T.Get(proj, "db_provisioned") != "" {
			safe, removed := r.reapDBLedger(proj, main, apply)
			totalSafe += safe
			totalRemoved += removed
		}

		// ── the archive itself: what reap archived is kept archiveKeepDays days ──
		for _, e := range archiveExpired(r.archiveRoot()+"/"+proj, time.Now()) {
			totalSafe++
			if !apply {
				a.Ok(e.path + "  " + a.CDim + e.why() + a.C0)
				continue
			}
			background := a.getenv("HW_REAP_REPORT_ARCHIVE_DIRS") == "1"
			path := e.path
			if background {
				path = strconv.Quote(path) // a path cannot start a second record in the worker's log
			}
			if !r.logReady() {
				a.Warn("kept " + path + " — it is past retention but " + r.logFile() + " cannot be written, and a removal by retention is never unlogged")
				continue
			}
			kb := r.duKB(e.path)
			if !r.rmWorkdir(e.path) {
				a.Warn("could not remove " + path + " — run it by hand and read what rm says")
				continue
			}
			totalRemoved++
			r.wdRetAge, r.wdWhy = proc.Itoa(int(e.age)), e.why()
			r.logRetention(proj, e.path, kb)
			verb := "removed "
			if e.dir && background {
				verb = "pruned archive directory " // the detached worker counts successful prunes without changing manual output
			}
			a.Ok(verb + path + "  " + a.CDim + "(" + r.wdWhy + ")" + a.C0)
		}

		// ── build output: the weight `df` actually gets back ──
		var bkb int64
		if broot, ok := r.canonicalRoot(proj); ok && isDir(broot) {
			listed, _ := reapApplyFd("-H", "-I", "-t", "d", "-d", "4", "-E", "node_modules", `^\.(next|turbo)$`, broot)
			for _, d := range reapApplyLines(listed) {
				o, _ := reapApplyOut("du", "-sk", d)
				f := strings.Fields(o)
				if len(f) > 0 {
					bkb += reapApplyLeadingInt(f[0])
				}
			}
			a.Info("build output (.next/.turbo) under " + broot + ": " + proc.Itoa(int(bkb/1048576)) + " GB")
		}
		_ = os.WriteFile(a.c.Brain+"/.hw-reap-"+proj, []byte(proc.Itoa(int(bkb))+" "+proc.Itoa(int(reapApplyNow()))+" "+proc.Itoa(int(totalSafe-laneSafe0-(totalRemoved-laneRemoved0)))+"\n"), 0o666)
	}

	// ── third pass: executors that reported BLOCKED and are still waiting ──
	hours := r.blockedWaitHours()
	seenB := false
	for _, rd := range r.runDirsEveryLane() {
		mk := runstate.Current(rd) + "/blocked-waiting"
		if !isFile(mk) {
			continue
		}
		bproj, btask, bpane := reapApplyBlockedField(mk, "project"), reapApplyBlockedField(mk, "task"), reapApplyBlockedField(mk, "pane")
		if bproj == "" || btask == "" {
			continue
		}
		if projFilter != "" && projFilter != bproj {
			continue
		}
		if !seenB {
			a.Printf("\n  %sblocked, waiting for a ruling%s  (closed after %sh unanswered — HW_BLOCKED_WAIT_HOURS)\n", a.CB, a.C0, hours)
			seenB = true
		}
		left := r.blockedSecondsLeft(mk)
		switch {
		case left > 0: // # MUTATION-ANCHOR: 865-G06
			pane := bpane
			if pane == "" {
				pane = "<pane>"
			}
			a.Printf("  %s·%s %s %swaiting, %dh%02dm left — hw ruling %s \"<the unblock>\" resumes it%s\n", a.CDim, a.C0, reapApplyPad(bproj+":"+btask, 42), a.CDim, left/3600, left%3600/60, pane, a.C0)
		case apply:
			if r.closeBlocked(bproj, btask) {
				a.Ok("closed " + bproj + ":" + btask + " — reported BLOCKED and unanswered for over " + hours + "h")
			} else {
				a.Warn("could not close " + bproj + ":" + btask + " (blocked, unanswered for over " + hours + "h) — run hw done " + bproj + " " + btask + " --blocked by hand and read what it says")
			}
		default:
			a.Ok(bproj + ":" + btask + "  " + a.CDim + "reported BLOCKED, unanswered for over " + hours + "h" + a.C0)
			a.Printf("      %shw done %s %s --blocked%s\n", a.CDim, bproj, btask, a.C0)
		}
	}

	if projFilter == "" { // a container belongs to no lane: only the pass over every lane looks for the ones nobody closed
		a.dockerReapOrphans(apply)
	}
	a.Printf("\n")
	if buildKBTotal != 0 {
		verb := "would be freed by --apply"
		if apply {
			verb = "freed"
		}
		a.Info("build output of idle kept worktrees: " + proc.Itoa(int(buildKBTotal/1024)) + " MB " + verb + " (build_output_days)")
	}
	if apply {
		suffix := ""
		if totalRemoved != totalSafe {
			suffix = " — " + proc.Itoa(int(totalSafe-totalRemoved)) + " disposable could not be removed, read the lines above"
		}
		a.Ok(proc.Itoa(int(totalRemoved)) + " removed, " + proc.Itoa(int(totalKept)) + " kept" + suffix)
	} else {
		a.Info(proc.Itoa(int(totalSafe)) + " safe to remove, " + proc.Itoa(int(totalKept)) + " kept. Add --apply to remove the safe ones.")
		if totalKept != 0 {
			a.Info("nothing kept is ever removed by --apply, whatever the reason says")
			a.Info("an ignored path that IS disposable here: HW_WT_REGENERABLE='<name> <name>' hw reap")
		}
	}
	return 0
}

// reapApplyLeadingInt is awk's number from a field: its leading digits.
func reapApplyLeadingInt(s string) int64 {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return reapApplyAtoi(s[:i])
}

// reapApplyTabFields is `IFS=$'\t' read -r a b`: leading tabs dropped, a runs to the first tab, b is the rest minus the
// tabs around it.
func reapApplyTabFields(line string) (string, string) {
	line = strings.TrimLeft(line, "\t")
	i := strings.IndexByte(line, '\t')
	if i < 0 {
		return line, ""
	}
	return line[:i], strings.Trim(line[i:], "\t")
}

func reapApplyDBName(s string) string { // tr '\-/' '__'
	return strings.NewReplacer("-", "_", "/", "_").Replace(s)
}

func (r *reapApplyRun) dbLedger(proj string) string { return r.a.c.Brain + "/.hw-db-ledger-" + proj } // _db_ledger

func (r *reapApplyRun) dbLedgerAdd(proj, db, wt string) { // _db_ledger_add
	if proj != "" {
		appendDBLedger(&fsx{}, r.dbLedger(proj), db, wt)
	}
}

func appendDBLedger(fs *fsx, path, db, wt string) {
	if db == "" || wt == "" {
		return
	}
	if !fs.readonly {
		lock, err := runlock.Flock(path + ".lock")
		if err != nil {
			return
		}
		defer lock.Close()
	}
	row := db + "\t" + wt
	if data, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if line == row {
				return
			}
		}
	}
	fs.appendTo(path, []byte(row+"\n"), 0o666)
}

func (r *reapApplyRun) reapDBLedger(proj, main string, apply bool) (totalSafe, totalRemoved int64) {
	a := r.a
	lf := r.dbLedger(proj)
	if !lanes.Readable(lf) {
		return 0, 0
	}
	data, err := os.ReadFile(lf)
	if err != nil {
		return 0, 0
	}
	gone := map[string]bool{}
	text := string(data)
	for len(text) > 0 { // `while read` runs a line only when it ends in a newline
		nl := strings.IndexByte(text, '\n')
		if nl < 0 {
			break
		}
		line := text[:nl]
		text = text[nl+1:]
		ldb, lwt := reapApplyTabFields(line)
		if ldb == "" || lwt == "" {
			continue
		}
		if isDir(lwt) {
			continue
		}
		if !r.dbExists(ldb) {
			gone[ldb+"\t"+lwt] = true
			continue // already gone: the row goes too
		}
		if ldb != reapApplyDBName(reapApplyBasename(lwt)) { // # MUTATION-ANCHOR: 865-G05
			a.Warn("kept database " + ldb + " — recorded for " + lwt + ", whose name does not derive it; drop it by hand if it is disposable")
			continue
		}
		totalSafe++
		if apply {
			r.reapDB(proj, main, lwt, "")
			if !r.dbExists(ldb) {
				gone[ldb+"\t"+lwt] = true
				totalRemoved++
			}
		} else {
			a.Ok("database " + ldb + "  " + a.CDim + "its worktree " + reapApplyBasename(lwt) + " is gone; pg_dump into the archive, then drop" + a.C0)
		}
	}
	if apply {
		// Database commands must not hold up a dispatch's ledger append. Take
		// the lock only to filter the current rows, including new appends.
		lock, err := runlock.Flock(lf + ".lock")
		if err != nil {
			return totalSafe, totalRemoved
		}
		defer lock.Close()
		current, err := os.ReadFile(lf)
		if err != nil {
			return totalSafe, totalRemoved
		}
		var keep strings.Builder
		rows := strings.Split(string(current), "\n")
		for _, line := range rows[:len(rows)-1] {
			db, wt := reapApplyTabFields(line)
			row := db + "\t" + wt
			if db != "" && wt != "" && (!gone[row] || isDir(wt)) {
				keep.WriteString(row + "\n")
			}
		}
		// Replace the contents, not a symlink naming the ledger.
		if target, err := filepath.EvalSymlinks(lf); err == nil {
			_ = (&fsx{}).writeAtomic(target, []byte(keep.String()), 0o666)
		}
	}
	return totalSafe, totalRemoved
}

// receiptDatabases is `cat "$wt"/.hw/2*/receipt.jsonl | jq -r 'select(.key=="database") | .value' | sort -u`, word-split.
func (r *reapApplyRun) receiptDatabases(wt string) []string {
	files, _ := filepath.Glob(wt + "/.hw/2*/receipt.jsonl")
	var all []byte
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			all = append(all, b...)
		}
	}
	vals, _ := jsonval.ParseStream(all)
	var outs []string
	for _, v := range vals {
		k, ok := v.Get("key")
		if !ok || k.Kind != jsonval.VStr || k.S != "database" {
			continue
		}
		val, _ := v.Get("value")
		outs = append(outs, val.Raw())
	}
	if len(outs) == 0 {
		return nil
	}
	return strings.Fields(reapApplySort(strings.Join(outs, "\n")+"\n", "-u"))
}

// seedPatterns is _wt_seed_patterns: the case labels of the worktree script that name a copy, and the note saying
// which line they came from or why none did.
func (r *wtEngine) seedPatterns(wtSh string) (string, []string, bool) {
	f, err := os.Open(wtSh)
	if err != nil {
		return "no " + wtSh + " — reap falls back to the hand-maintained allowlist", nil, false
	}
	f.Close()
	data, _ := os.ReadFile(wtSh)
	lineno, text := 0, ""
	for i, l := range strings.Split(string(data), "\n") {
		if strings.Contains(l, `_copy_one "$wt" "$rel" "$dry"`) {
			lineno, text = i+1, l
			break
		}
	}
	if lineno == 0 {
		return wtSh + ` has no _copy_one case line at the shape reap expects — falling back to the hand-maintained allowlist`, nil, false
	}
	pat := strings.TrimLeft(text, " \t\r\n\v\f")
	if i := strings.IndexByte(pat, ')'); i >= 0 {
		pat = pat[:i]
	}
	if pat == "" {
		return "could not parse the case pattern at " + wtSh + ":" + proc.Itoa(lineno) + " — falling back to the hand-maintained allowlist", nil, false
	}
	return "seeded from " + wtSh + ":" + proc.Itoa(lineno) + " (" + pat + ")", strings.Split(pat, "|"), true
}
