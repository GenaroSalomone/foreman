package main

// The verdict on a worktree: bin/hw's _wt_disposition and what it asks (_wt_lock_reason, _wt_irreplaceable,
// _wt_copy_of_main, _wt_branch_merged, _wt_pr_merged, _leased_rundir_for). A verdict that is not `safe` is a reason
// to KEEP; `safe` is the allowlist and everything that could not be measured is `undetermined`.
//
// ONE ENGINE: `hw reap` (its dry run too) and `hw done` embed wtEngine, so the verdict that decides what is deleted
// is written once. What it reads of the world is `a` (the environment, the lane table, every git/gh/fd call through
// extRun) and `occ` (who is working in the tree); `sweep` is the one thing the two callers differ in.

import (
	"os"
	"os/exec"
	"strings"
	"time"

	"hwcore/internal/proc"
)

type wtEngine struct {
	a   *app
	occ occupantsReader
	// sweep is `hw reap`, which judges every worktree of a lane: a dirty or unmerged tree of a task that reported is
	// `closed`, and an old detached tree under the cache or a clean detached hwscratch-* tree is `safe`. `hw done` judges one
	// task's tree and does none of that.
	sweep bool

	// WT_VERDICT, WT_WHY, WT_MERGE_EVIDENCE, WT_ARCHIVE (the entries archived before removal)
	verdict, why, evidence string
	archive                []string
	// WT_AGENTS_BLOCK: the verdict excused a tracked AGENTS.md that is only next dev's block
	agentsBlock bool
	// hw's own lock was found with nobody in the tree (disposition): the removal unlocks first
	deadLock bool
	// _WT_PRS_MAIN, _WT_PRS_OK, _WT_PRS
	prsMain string
	prsOK   bool
	prs     string
}

// newWtEngine is the engine of a run of `a`: sweep is hw reap's, not hw done's.
func newWtEngine(a *app, sweep bool) wtEngine {
	return wtEngine{a: a, sweep: sweep, occ: occupantsReader{h: proc.HerdrClient{Getenv: a.getenv}, win: windowsPaths(a.getenv)}}
}

func (r *wtEngine) regenerable() string {
	return wtRegenerable + " " + r.a.getenv("HW_WT_REGENERABLE")
}

func (r *wtEngine) set(verdict, why string) { r.verdict, r.why = verdict, why }

// disposition is _wt_disposition: it sets verdict, why and the merge evidence.
func (r *wtEngine) disposition(main, wt, branch, base string) {
	if base == "" {
		base = "main"
	}
	r.set("", "")
	r.evidence, r.archive, r.agentsBlock, r.deadLock = "", nil, false, false

	occ := r.occ.of(wt)
	if !occ.observed { // # MUTATION-ANCHOR: 865-G07
		r.set("undetermined", "could not read who is working in it — "+occ.why+". An unread occupant list is not an empty one, and occupancy is the gate that outranks every other here.")
		return
	}
	if occ.list != "" { // # MUTATION-ANCHOR: 865-G08
		r.set("held", "held by "+strings.ReplaceAll(occ.list, "\n", " "))
		return
	}
	lr, ok, lrc := r.leasedRundirFor(wt)
	if lrc != 0 {
		r.set("undetermined", leaseListFailed(wt, lrc))
		return
	}
	if ok { // # MUTATION-ANCHOR: 865-G09
		r.set("leased", "preview leased until "+reapApplyLeaseField(lr, "until_h")+" — "+reapApplyLeaseField(lr, "why"))
		return
	}
	if lock, ok := r.lockReason(main, wt); ok { // # MUTATION-ANCHOR: 865-G10
		if deadHwLock(lock) { // hw's own lock, with nobody in the tree (the gate above), is its executor's leftover: the rest of the verdict decides
			r.deadLock = true
		} else {
			reason := ""
			if lock != "" {
				reason = " (" + lock + ")"
			}
			r.set("locked", "locked"+reason+" — hw locks a worktree while its executor lives, and an idle one is invisible to lsof; `hw done` unlocks its own, `git worktree unlock` any other")
			return
		}
	}
	scratch := false // a detached hwscratch-* tree: no branch, so only what it holds and who is in it can keep it
	if branch == "" || branch == "detached" {
		scratch = r.sweep && strings.HasPrefix(reapApplyBasename(wt), "hwscratch-")
		cached := "detached tree under the cache, made over " + proc.Itoa(int(detachedTreeTTL/time.Hour)) + "h ago"
		what := cached
		if scratch {
			what = "detached scratch tree"
			if !treeOlderThanTTL(wt, time.Now()) {
				r.set("detached", "detached scratch tree made under "+proc.Itoa(int(detachedTreeTTL/time.Hour))+"h ago — a running task may still drive it with git -C, so it is kept until it is that old")
				return
			}
		} else if !r.sweep || !expiredCacheTree(r.a.getenv, wt, time.Now()) {
			r.set("detached", "no branch — a detached worktree is not something this tool decides about")
			return
		}
		real, _ := reapApplyPwdP(wt)
		if held, ok := cwdsHold(real); held || !ok {
			r.set("detached", keptInUse(what, !ok))
			return
		}
		if !scratch {
			r.set("safe", cached+" — a gate, cut or triage base run's; no branch, nothing to merge")
			return
		}
		r.evidence = "detached scratch tree, no branch"
	}
	statusOut, statusErr, rc, agentsBlock := uncommittedStatus(wt)
	if rc != 0 {
		if reapApplyGitRC(wt, "rev-parse", "--git-dir") != 0 {
			if branch != "" && reapApplyGitRC(main, "show-ref", "--verify", "--quiet", "refs/heads/"+branch) == 0 {
				r.set("undetermined", wt+" is not readable as a git worktree, but "+branch+" EXISTS in "+main+" — so this is a worktree whose .git was lost, not a directory that never was one. What it holds has not been measured and its branch has not been merged.")
				return
			}
			r.set("not-a-worktree", wt+" is not a git worktree at all and no branch "+branch+" exists — it is a plain directory, which is what a --worktree none task and every pre-2026-09-16 setup task leaves behind. There is nothing here for git to dispose of.")
			return
		}
		r.set("undetermined", "git status exited "+proc.Itoa(rc)+" in "+wt+" — "+trimTR(statusErr, 200)+". Empty output from a FAILED status is the same bytes as a clean tree; it is not a clean tree.")
		return
	}
	r.agentsBlock = agentsBlock
	if status := bashSub(statusOut); status != "" { // # MUTATION-ANCHOR: 865-G11
		why := proc.Itoa(strings.Count(status, "\n")+1) + " uncommitted tracked change(s)"
		if scratch { // never `closed`: nothing names what a scratch tree's changes are for
			r.set("dirty", why)
		} else {
			r.setClosable("dirty", wt, why)
		}
		return
	}
	if !scratch && !r.branchMerged(main, branch, base) { // # MUTATION-ANCHOR: 865-G12
		n := ""
		if o, _, rc := reapApplyGit(main, "rev-list", "--count", "origin/"+base+".."+branch); rc == 0 {
			n = bashSub(o)
		} else if o, _, rc := reapApplyGit(main, "rev-list", "--count", base+".."+branch); rc == 0 {
			n = bashSub(o)
		} else {
			n = "?"
		}
		r.setClosable("unmerged", wt, branch+" has "+n+" commit(s) not in "+base)
		return
	}
	keep := r.irreplaceable(wt)
	// ARCHIVABLE: every kept entry is a task output under a WT_ARCHIVABLE name; an unread one (" (") never is
	r.archive = nil
	if len(keep) > 0 {
		var entries []string
		other := false
		for _, rel := range keep {
			if !archivableEntry(rel) {
				other = true
				break
			}
			entries = append(entries, rel)
		}
		if !other && len(entries) > 0 { // # MUTATION-ANCHOR: 865-G13
			r.archive = entries
			ev := r.evidence
			if ev == "" {
				ev = "merged into " + base
			}
			r.set("archivable", ev+" and clean; its only ignored content is task output, archived before removal: "+strings.Join(entries, " "))
			return
		}
		r.archive = nil
	}
	if len(keep) > 0 {
		r.set("irreplaceable", "git-ignored and unreproducible: "+strings.Join(keep, " "))
		return
	}
	if r.evidence != "" {
		r.set("safe", r.evidence+"; clean, nothing ignored that git cannot rebuild")
	} else {
		r.set("safe", "merged into "+base+", clean, nothing ignored that git cannot rebuild")
	}
}

// uncommittedStatus is `git status --porcelain` as the verdict reads it: next dev's AGENTS.md block is not a change.
func uncommittedStatus(wt string) (status, errText string, rc int, agentsBlock bool) {
	status, errText, rc = reapApplyGit(wt, "status", "--porcelain")
	if rc == 0 {
		status, agentsBlock = statusWithoutAgentsBlock(status, func() string {
			o, _, _ := reapApplyGit(wt, "diff", "--no-color", "--no-ext-diff", "--unified=0", "--", "AGENTS.md")
			return o
		})
	}
	return status, errText, rc, agentsBlock
}

// archivableEntry is an ignored entry that is a task output, read, so it is archived rather than kept.
func archivableEntry(rel string) bool {
	first, _, _ := strings.Cut(rel, "/")
	return !strings.Contains(rel, " (") && inNameList(wtArchivable, first)
}

// refusesToLose is what keeps a removal from taking wt's uncommitted work: a change git reports, or an ignored file
// nothing can rebuild and no archive takes.
func (r *wtEngine) refusesToLose(wt string) bool {
	status, _, rc, _ := uncommittedStatus(wt)
	if rc != 0 || bashSub(status) != "" {
		return true
	}
	for _, rel := range r.irreplaceable(wt) {
		if !archivableEntry(rel) {
			return true
		}
	}
	return false
}

// setClosable is a dirty or unmerged verdict: it is `closed` (archived, then removed; the branch stays) when the task reported.
func (r *wtEngine) setClosable(verdict, wt, why string) {
	if r.sweep && closedTaskAt(wt, time.Now()) {
		r.set("closed", closedWhy(why))
		return
	}
	r.set(verdict, why)
}

// lockReason is _wt_lock_reason: the reason a worktree is locked (maybe empty), and whether it is locked at all.
func (r *wtEngine) lockReason(main, wt string) (string, bool) {
	real, ok := reapApplyPwdP(wt)
	if !ok {
		real = wt
	}
	listing, _, _ := reapApplyGit(main, "worktree", "list", "--porcelain")
	here, found, reason := false, false, ""
	for _, l := range strings.Split(listing, "\n") {
		switch {
		case strings.HasPrefix(l, "worktree "):
			w := l[len("worktree "):]
			here = w == wt || w == real
		case here && strings.HasPrefix(l, "locked"):
			found = true
			reason = ""
			if len(l) > 7 {
				reason = l[7:]
			}
			if len(reason) >= 2 && reason[0] == '"' && reason[len(reason)-1] == '"' {
				reason = reason[1 : len(reason)-1]
			}
		}
	}
	return reason, found
}

// irreplaceable is _wt_irreplaceable: the ignored entries that are not on the allowlist and hold something, one each.
func (r *wtEngine) irreplaceable(wt string) []string {
	ignored, _, rc := reapApplyGit(wt, "status", "--porcelain", "-z", "--ignored")
	if rc != 0 {
		return []string{"<the ignored-file list could not be read — git status --ignored exited " + proc.Itoa(rc) + ">"}
	}
	var keep []string
	regen := " " + r.regenerable() + " "
	for _, rel := range reapApplyLines(reapApplySort(strings.Join(ignoredRels(ignored), "\n")+"\n", "-u")) {
		skip := false
		for _, comp := range strings.Split(rel, "/") {
			if inNameList(regen, comp) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if r.copyOfMain(wt, rel) {
			continue
		}
		entry := wt + "/" + rel
		if reapApplyIsLink(entry) { // A symlink loses nothing when removed
			continue
		}
		if isDir(entry) {
			fdOut, frc := reapApplyFd("-H", "-t", "f", ".", entry)
			if frc != 0 {
				keep = append(keep, rel+" (could not be read — fd exited "+proc.Itoa(frc)+")")
			} else if bashSub(fdOut) != "" {
				keep = append(keep, rel)
			}
		} else if reapApplyExists(entry) {
			keep = append(keep, rel)
		}
	}
	return keep
}

// copyOfMain is _wt_copy_of_main: a copy whose original the main checkout still holds is not unreproducible.
func (r *wtEngine) copyOfMain(wt, rel string) bool {
	t := r.a.c.T
	lane, main := "", ""
	for _, c := range t.Names {
		if t.Get(c, "reap_copies") == "" {
			continue
		}
		m := r.a.c.Checkout(c)
		if m == "" {
			continue
		}
		if strings.HasPrefix(wt, m+"/") {
			lane, main = c, m
			break
		}
	}
	if lane == "" {
		return false
	}
	matched := false
	for _, c := range strings.Split(t.Get(lane, "reap_copies"), "\n") {
		if c != "" && shellGlobMatch(c, rel) {
			matched = true
			break
		}
	}
	if from := t.Get(lane, "reap_copies_from"); !matched && from != "" {
		_, pats, _ := r.seedPatterns(main + "/" + from)
		for _, pat := range pats {
			if pat != "" && shellGlobMatch(pat, rel) {
				matched = true
				break
			}
		}
	}
	return matched && isFile(main+"/"+rel)
}

// branchMerged is _wt_branch_merged: ancestry first, then the CONTENT of what the branch contributed, then a merged PR.
func (r *wtEngine) branchMerged(main, branch, base string) bool {
	if base == "" {
		base = "main"
	}
	if reapApplyGitRC(main, "merge-base", "--is-ancestor", branch, "origin/"+base) == 0 {
		return true
	}
	if reapApplyGitRC(main, "merge-base", "--is-ancestor", branch, base) == 0 { // # MUTATION-ANCHOR: 865-G15
		return true
	}
	ref := ""
	if reapApplyGitRC(main, "rev-parse", "--verify", "--quiet", "origin/"+base) == 0 {
		ref = "origin/" + base
	} else if reapApplyGitRC(main, "rev-parse", "--verify", "--quiet", base) == 0 {
		ref = base
	} else {
		return false
	}
	return r.squashMerged(main, branch, ref, base, false)
}

// squashMerged is the evidence of a merge that ancestry cannot see, for `hw reap` and `hw done` alike: ref already holds every
// path the branch contributed, or a PR merged into base holds its tip (exactHead: only a PR whose head IS the tip).
func (r *wtEngine) squashMerged(main, branch, ref, base string, exactHead bool) bool {
	mbOut, _, _ := reapApplyGit(main, "merge-base", ref, branch)
	mb := bashSub(mbOut)
	if mb == "" {
		return false
	}
	// A branch that changed nothing is not evidence of a merge.
	names, _, _ := reapApplyGit(main, "diff", "-z", "--name-only", "--no-renames", mb, branch)
	if strings.ReplaceAll(names, "\x00", "") == "" {
		return false
	}
	var paths []string
	for _, p := range strings.Split(names, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	identical := len(paths) > 0
	for i := 0; i < len(paths) && identical; i += 500 { // one argv per 500 paths: a long list is not an E2BIG that reads as unmerged
		identical = reapApplyGitRC(main, append([]string{"diff", "--quiet", ref, branch, "--"}, paths[i:min(i+500, len(paths))]...)...) == 0
	}
	if identical { // # MUTATION-ANCHOR: 865-G16
		r.evidence = "squash-merged: every path it contributed is already identical in " + base
		return true
	}
	return r.prMerged(main, branch, base, exactHead)
}

// prList is _wt_pr_list: every PR of the repository, once per repository.
func (r *wtEngine) prList(main string) bool {
	if r.prsMain == main {
		return r.prsOK
	}
	r.prsMain, r.prsOK, r.prs = main, false, ""
	gh := r.a.getenv("HW_GH")
	if gh == "" {
		gh = "gh"
	}
	if _, err := lookPath(gh); err != nil {
		return false
	}
	url, _, rc := reapApplyGit(main, "remote", "get-url", "origin")
	if rc != 0 {
		return false
	}
	if !strings.Contains(bashSub(url), "github.com") {
		return false
	}
	args := []string{"pr", "list", "--state", "all", "--limit", "1000", "--json", "headRefName,state,headRefOid,baseRefName", "--jq", `.[] | [.headRefName, .state, .headRefOid, .baseRefName] | @tsv`}
	call := proc.ExtCall{Dir: main, Name: gh, Args: args, KeepErr: true, Timeout: 60 * time.Second} // without timeout(1), Go bounds it
	for _, to := range []string{"timeout", "gtimeout"} {
		if _, err := lookPath(to); err == nil {
			call = proc.ExtCall{Dir: main, Name: to, Args: append([]string{"60", gh}, args...), KeepErr: true}
			break
		}
	}
	res := proc.ExtRun(call)
	if res.RC != 0 {
		return false
	}
	r.prs, r.prsOK = bashSub(res.Out), true
	return true
}

// prMerged is _wt_pr_merged: the branch tip is in the head of a PR merged into the lane's base, and no PR of it is open.
func (r *wtEngine) prMerged(main, branch, base string, exactHead bool) bool {
	if !r.prList(main) {
		return false
	}
	tipOut, _, rc := reapApplyGit(main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if rc != 0 {
		return false
	}
	tip := bashSub(tipOut)
	var rows [][]string
	for _, l := range strings.Split(r.prs, "\n") {
		f := strings.Split(l, "\t")
		if f[0] == branch {
			rows = append(rows, f)
		}
	}
	if len(rows) == 0 {
		return false
	}
	for _, f := range rows {
		if len(f) > 1 && f[1] == "OPEN" {
			return false
		}
	}
	for _, f := range rows {
		for len(f) < 4 {
			f = append(f, "")
		}
		state, oid, prbase := f[1], f[2], f[3]
		if !(state == "MERGED" && oid != "" && prbase == base) {
			continue
		}
		if oid == tip || (!exactHead && reapApplyGitRC(main, "merge-base", "--is-ancestor", tip, oid) == 0) {
			r.evidence = "PR-merged: its tip is in the head of a PR merged into " + base
			return true
		}
	}
	return false
}

func lookPath(name string) (string, error) { return exec.LookPath(name) }

// ── leases ─────────────────────────────────────────────────────────────────────

func reapApplyLeaseField(rundir, key string) string { // _lease_field: the first `key=` line, sed 's/^key=//p' | head -1
	data, err := os.ReadFile(rundir + "/lease")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(l, key+"=") {
			return l[len(key)+1:]
		}
	}
	return ""
}

// leaseState is _lease_state: 0 live, 1 none, 2 expired.
func (r *wtEngine) leaseState(rundir string) int {
	f, err := os.Open(rundir + "/lease")
	if err != nil {
		return 1
	}
	f.Close()
	until := reapApplyLeaseField(rundir, "until")
	if !reapApplyAllDigits(until) {
		return 2
	}
	if reapApplyNow() < reapApplyAtoi(until) {
		return 0
	}
	return 2
}

// leaseListFailed is the reason a worktree is undetermined when fd could not list its runs.
func leaseListFailed(wt string, rc int) string {
	return "could not list the runs under " + wt + "/.hw — fd exited " + proc.Itoa(rc) + ". An unreadable directory is not one without a live preview lease"
}

// leasedRundirFor is _leased_rundir_for: the run of a worktree that holds a live preview lease. -I: .hw is
// gitignored in the product repos, and a lease the ignore rules hide is a lease never seen. rc is fd's exit: non-zero
// means the listing is unknown, which is not "no lease".
func (r *wtEngine) leasedRundirFor(wt string) (string, bool, int) {
	if !isDir(wt + "/.hw") {
		return "", false, 0
	}
	listed, rc := reapApplyFd("-H", "-I", "-t", "d", "-d", "1", `^2[0-9]{7}-[0-9]{6}-[0-9]+$`, wt+"/.hw")
	for _, rd := range reapApplyLines(reapApplySort(listed, "-r")) {
		if r.leaseState(rd) == 0 {
			return rd, true, 0
		}
	}
	return "", false, rc
}
