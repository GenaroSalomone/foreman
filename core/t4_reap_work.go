package main

// The verdict on a loose work dir (what `git worktree list` cannot see) and the retention of what a reported task
// left: bin/hw's _workdir_disposition, _run_reported, _retention_expired, _artifacts_dir_for. THE BIAS IS RETAIN: every gate
// that cannot be measured answers `undetermined`, never `safe`, because `safe` is an `rm -rf` of the only copy.

import (
	"os"
	"path/filepath"
	"strings"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// reapApplyGlob is a shell glob: in the locale's order (`sort`), where filepath.Glob is in bytes.
func reapApplyGlob(pattern string) []string {
	m, _ := filepath.Glob(pattern)
	return jsonval.SortLocale(m, false)
}

func (r *reapApplyRun) wdSet(verdict, why string) { r.wdVerdict, r.wdWhy = verdict, why }

// artifactsDirFor is _artifacts_dir_for: where a task's artifacts are, resolved from the lane AND the directory.
func (r *reapApplyRun) artifactsDirFor(proj, wd string) string {
	a := r.a
	if a.c.Checkout(proj) == "" { // _lane_has_repo
		return wd
	}
	root := a.c.LanePath(proj, "worktree_root", "")
	if root != "" && root == a.c.Work+"/"+proj && !reapApplyExists(wd+"/.git") { // lane_worktree_is_workdir
		return wd
	}
	return wd + "/.artifacts"
}

// artifactFiles is what a task left under its artifact store (where it was TOLD to put it): the store, its files, how many, and fd's
// exit status (an unreadable store is not an empty one). .hw is not an artifact, even when it sits inside the store.
func (r *reapApplyRun) artifactFiles(proj, dir string) (string, string, int, int) {
	adir := r.artifactsDirFor(proj, dir) // # MUTATION-ANCHOR: 865-G32
	if !isDir(adir) {
		return adir, "", 0, 0
	}
	files, rc := reapApplyFd("-H", "-t", "f", ".", adir)
	if rc != 0 {
		return adir, "", 0, rc
	}
	files = bashSub(files)
	if adir == dir {
		var keep []string
		for _, l := range strings.Split(files, "\n") {
			if !strings.HasPrefix(l, dir+"/.hw/") {
				keep = append(keep, l)
			}
		}
		files = strings.Join(keep, "\n")
	}
	n := 0
	for _, l := range strings.Split(files, "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return adir, files, n, 0
}

// reportedPastRetention is status's shortcut for a dispatched loose dir: its task reported and every artifact is past its own window.
func (r *reapApplyRun) reportedPastRetention(proj, dir string) bool {
	if !runReported(dir) || workdirDispatchProblem(dir) != "" {
		return false
	}
	_, files, n, rc := r.artifactFiles(proj, dir)
	return rc == 0 && n != 0 && r.retentionExpired(files)
}

func reapApplyIsBackup(p string) bool { // _artifact_is_backup
	b := strings.ToLower(reapApplyBasename(p))
	return strings.HasSuffix(b, ".tgz") || strings.HasSuffix(b, ".tar.gz") || strings.HasSuffix(b, ".tar") || strings.Contains(b, "backup")
}

// retentionExpired is _retention_expired: is EVERY artifact past its own window? Keep (false) on anything unmeasured.
func (r *reapApplyRun) retentionExpired(files string) bool {
	r.retAge, r.retWin, r.retKind = "", "", ""
	art := r.windowDays("HW_ARTIFACT_RETENTION_DAYS", r.a.c.T.RetArtifact, "14")
	bak := r.windowDays("HW_BACKUP_RETENTION_DAYS", r.a.c.T.RetBackup, "60")
	now := reapApplyNow()
	best := int64(-1)
	for _, f := range reapApplyLines(files) {
		win, kind := art, "artifact"
		if reapApplyIsBackup(f) { // # MUTATION-ANCHOR: 865-G29
			win, kind = bak, "backup"
		}
		if win == "0" {
			return false
		}
		st, err := os.Stat(f)
		if err != nil {
			return false
		}
		age := (now - st.ModTime().Unix()) / 86400
		if !(age > reapApplyAtoi(win)) { // # MUTATION-ANCHOR: 865-G30
			return false
		}
		slack := age - reapApplyAtoi(win)
		if best < 0 || slack < best {
			best = slack
			r.retAge, r.retWin, r.retKind = proc.Itoa(int(age)), win, kind
		}
	}
	return best >= 0
}

// workdirDispatchProblem is empty only when a record binds one of this folder's runs to this physical directory.
// Both the old Bash and current Go writers use a `dispatch lane:task  run=…` header and a `  workdir     …` line.
func workdirDispatchProblem(dir string) string {
	const missing = "no record that hw dispatched a task here"
	hw := filepath.Join(dir, ".hw")
	if st, err := os.Lstat(hw); err != nil || !st.IsDir() {
		return missing
	}
	phys, ok := reapApplyPwdP(dir)
	if !ok {
		return "could not resolve the candidate work directory"
	}
	why := missing
	for _, id := range RunIDs(hw) {
		run := filepath.Join(hw, id)
		if st, err := os.Lstat(run); err != nil || !st.IsDir() {
			continue
		}
		record := filepath.Join(run, "dispatch")
		st, err := os.Lstat(record)
		if os.IsNotExist(err) {
			continue
		}
		why = "dispatch record is not a readable regular file"
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(record)
		if err != nil {
			continue
		}
		header, body, _ := strings.Cut(string(data), "\n")
		target, recordedRun, found := strings.Cut(strings.TrimPrefix(header, "dispatch "), "  run=")
		lane, task, qualified := strings.Cut(target, ":")
		if !strings.HasPrefix(header, "dispatch ") || !found || !qualified || lane == "" || task == "" || !RunIDPattern.MatchString(recordedRun) {
			why = "dispatch record has no valid run header"
			continue
		}
		if recordedRun != id {
			why = "dispatch record names another run"
			continue
		}
		var recordedDir string
		fields := 0
		for _, line := range strings.Split(body, "\n") {
			if value, found := strings.CutPrefix(line, "  workdir     "); found {
				recordedDir = value
				fields++
			}
		}
		if fields != 1 || !filepath.IsAbs(recordedDir) {
			why = "dispatch record has no unambiguous absolute work directory"
			continue
		}
		resolved, ok := reapApplyPwdP(recordedDir)
		if !ok {
			why = "could not resolve the work directory in the dispatch record"
			continue
		}
		if resolved != phys {
			why = "dispatch record names another work directory"
			continue
		}
		return ""
	}
	return why
}

// workdirDisposition is _workdir_disposition: it sets wdVerdict, wdWhy and wdRetAge.
func (r *reapApplyRun) workdirDisposition(proj, dir string) {
	r.wdSet("", "")
	r.wdRetAge = ""
	expired := false

	if !isDir(dir) {
		r.wdSet("undetermined", dir+" is not a directory")
		return
	}
	// GIT FIRST: anything git can see belongs to the pass above and is not ruled on twice
	phys, ok := reapApplyPwdP(dir)
	if !ok {
		phys = dir
	}
	topOut, _, rc := reapApplyGit(dir, "rev-parse", "--show-toplevel")
	top := bashSub(topOut)
	if rc == 0 {
		if reapApplyExists(dir+"/.git") || top == dir || top == phys {
			r.wdSet("worktree", "a git worktree — the worktree pass owns it and this one does not reclassify it")
		} else {
			r.wdSet("inside-worktree", "not a loose work dir: it sits inside the git worktree "+top+", and what happens to it is git's question, not this one's")
		}
		return
	}
	if rc != 128 {
		r.wdSet("undetermined", "git rev-parse --show-toplevel exited "+proc.Itoa(rc)+" in "+dir+", so whether git owns this directory was never established — 128 is the only exit that means 'not a repository'")
		return
	}
	if reapApplyExists(dir + "/.git") { // 128 with a .git present: a worktree whose admin dir was pruned, not a non-repo
		r.wdSet("undetermined", dir+"/.git exists but git cannot read it (the worktree's admin dir is gone), so what the tree holds was never measured")
		return
	}

	// THE SAME THREE-VALUED OCCUPANCY GATE AS A WORKTREE'S
	occ := r.occ.of(dir)
	if !occ.observed {
		r.wdSet("undetermined", "could not read who is working in it — "+occ.why)
		return
	}
	if occ.list != "" { // # MUTATION-ANCHOR: 865-G36
		r.wdSet("held", "held by "+strings.ReplaceAll(occ.list, "\n", " "))
		return
	}
	lr, ok, lrc := r.leasedRundirFor(dir)
	if lrc != 0 {
		r.wdSet("undetermined", leaseListFailed(dir, lrc))
		return
	}
	if ok { // # MUTATION-ANCHOR: 865-G37
		r.wdSet("leased", "preview leased until "+reapApplyLeaseField(lr, "until_h")+" — "+reapApplyLeaseField(lr, "why"))
		return
	}

	if why := workdirDispatchProblem(dir); why != "" {
		r.wdSet("kept", why)
		return
	}

	// WHAT THE TASK PRODUCED, read from where the task was TOLD to put it
	adir, files, n, frc := r.artifactFiles(proj, dir)
	if frc != 0 {
		r.wdSet("undetermined", "could not read the artifact store "+adir+" — fd exited "+proc.Itoa(frc)+". An unreadable directory is not an empty one, and this is the gate that decides whether anything is being destroyed")
		return
	}
	if n != 0 {
		// RETENTION: reported AND every artifact past its window; anything else is the old verdict
		if runReported(dir) && r.retentionExpired(files) { // # MUTATION-ANCHOR: 865-G33
			expired = true
		} else {
			r.wdSet("artifacts", proc.Itoa(n)+" file(s) under its artifact store "+adir+" — artifacts are the one thing a work dir exists to hold, and nothing here can rebuild them")
			return
		}
	}

	// STILL MOVING. A dispatch seconds old looks exactly like abandoned garbage from the outside.
	if st, err := os.Stat(dir); err == nil {
		if st.ModTime().UnixNano() > (reapApplyNow()-86400)*1e9 { // # MUTATION-ANCHOR: 865-G34
			r.wdSet("recent", "modified within the last 24h — too young to call abandoned")
			return
		}
	}
	// AND THE TREE, not just the root
	recent, rrc := reapApplyFd("-H", "--changed-within", "24h", ".", dir)
	if rrc != 0 {
		r.wdSet("undetermined", "could not read the directory's contents to date them — fd exited "+proc.Itoa(rrc))
		return
	}
	if strings.TrimSpace(recent) != "" {
		r.wdSet("recent", "something under it was written within the last 24h — too young to call abandoned")
		return
	}

	r.wdSet("safe", "")
	if expired {
		r.wdRetAge = r.retAge
		r.wdWhy = "retention: " + r.retAge + "d > " + r.retWin + "d (" + r.retKind + " window); its task reported, nobody in it, not a git worktree"
		return
	}
	r.wdWhy = "no artifacts, not a git worktree, nothing under it touched in 24h, nobody in it"
}
