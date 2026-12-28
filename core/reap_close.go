package main

// What `hw reap` DECIDES instead of keeping (task reap-keeps-itself-clean). On 2026-11-20 one lane held 91 worktrees (9.9 GB) that
// reap kept and nobody removed: a lock that outlived its executor, detached trees of gate and cut runs, the dirty or unmerged
// tree of a task long closed. Each is now removed by --apply, and the plan (no --apply) says so. Branches are never deleted
// here; a live pane, a live lease and anything that read `recent` still keep what they kept.
//
// Shared by the plan (reap.go) and the apply (t4_reap_wt.go): the two carry a copy of the verdict each, and these are the
// predicates both ask.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hwcore/internal/proc"
)

const (
	// A detached cache tree (hwCacheTree: a gate, a cut, a triage base) is kept this long after it was made, for whoever
	// inspects a red run, and removed after it. The age is its `.git` link's: written once, at `git worktree add`.
	detachedTreeTTL = 24 * time.Hour
	// A task that reported less than this ago is not closed yet: its dirty tree is still the brainer's to look at.
	closedTaskGrace = 24 * time.Hour
	// The archive reap writes (dirty trees, task outputs, database dumps) is pruned after this many days.
	archiveKeepDays = 30
)

// hwLockRE is the reason hw gives the lock it puts on a worktree (receiptWorktree): a lock of anyone else's is not ours to lift.
var hwLockRE = regexp.MustCompile(`^hw \S+ run \S+, executor live$`)

// deadHwLock: hw's own lock, read AFTER the occupancy gate said nobody is in the tree (no pane, no hc terminal of its run), so
// the executor it names is dead and the lock is a leftover.
func deadHwLock(reason string) bool { return hwLockRE.MatchString(reason) }

// hwCacheTree: real lies where hw's own runs make trees: anywhere under <cache>/hw; under the per-run TMPDIRs (runTmpRoot) only in
// hw's own scratch, <run>/hw-golden-* (the train's golden check until 2.0), <run>/hw-label-base.* (test-hw) and <run>/merge-task-verify.*
// (setup/merge-task). The rest of a TMPDIR is whatever the run put there, not reap's to decide about.
func hwCacheTree(getenv func(string) string, real string) bool {
	cache := getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(cache) {
		h := getenv("HOME")
		if !filepath.IsAbs(h) {
			return false
		}
		cache = h + "/.cache"
	}
	under := func(root string) (string, bool) {
		p, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", false
		}
		return strings.CutPrefix(real, p+"/")
	}
	if _, ok := under(cache + "/hw"); ok {
		return true
	}
	rel, ok := under(runTmpRoot(getenv))
	if !ok {
		return false
	}
	_, scratch, _ := strings.Cut(rel, "/") // rel is <run>/<scratch>[/<tree>]
	for _, own := range []string{"hw-golden-", "hw-label-base.", "merge-task-verify."} {
		if strings.HasPrefix(scratch, own) {
			return true
		}
	}
	return false
}

// expiredCacheTree: wt is a cache tree (hwCacheTree) made more than detachedTreeTTL ago.
func expiredCacheTree(getenv func(string) string, wt string, now time.Time) bool {
	real, err := filepath.EvalSymlinks(wt)
	if err != nil || !hwCacheTree(getenv, real) {
		return false
	}
	return treeOlderThanTTL(wt, now)
}

// treeOlderThanTTL: wt's `.git` link (written once, at `git worktree add`) is more than detachedTreeTTL old.
func treeOlderThanTTL(wt string, now time.Time) bool {
	st, err := os.Stat(wt + "/.git")
	return err == nil && now.Sub(st.ModTime()) > detachedTreeTTL
}

// closedTaskAt: dir's task reported (runReported) at least closedTaskGrace ago.
func closedTaskAt(dir string, now time.Time) bool {
	if !runReported(dir) {
		return false
	}
	ids := RunIDs(dir + "/.hw") // .hw may have vanished since runReported read it
	if len(ids) == 0 {
		return false
	}
	st, err := os.Stat(doneMarker(dir + "/.hw/" + ids[0]))
	return err == nil && now.Sub(st.ModTime()) > closedTaskGrace
}

// keptInUse is the plan line of a removable detached tree (what) that is kept: a live process has its cwd in it (or lsof could not say,
// and an unread answer is not an empty one).
func keptInUse(what string, unread bool) string {
	why := "a live process has its cwd in it"
	if unread {
		why = "lsof could not say whether a process works in it"
	}
	return what + " — kept: " + why
}

// closedWhy is the reason a dirty or unmerged verdict of a closed task becomes `closed`.
func closedWhy(was string) string {
	return was + " — its task reported and nobody is in it: the uncommitted work is archived first, the worktree removed, the branch kept"
}

type expiredArchive struct {
	path string
	age  int64 // whole days since it was last written
	dir  bool
}

func (e expiredArchive) why() string {
	return "archive: " + proc.Itoa(int(e.age)) + "d > " + proc.Itoa(archiveKeepDays) + "d"
}

// archiveExpired lists what lies directly under a lane's archive directory (<archive>/<lane>: a dated directory of closed trees, a task's
// outputs, a database dump) and was last written more than archiveKeepDays days ago.
func archiveExpired(laneArchive string, now time.Time) []expiredArchive {
	ents, err := os.ReadDir(laneArchive)
	if err != nil {
		return nil
	}
	var out []expiredArchive
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if age := int64(now.Sub(info.ModTime()) / (24 * time.Hour)); age > archiveKeepDays {
			out = append(out, expiredArchive{laneArchive + "/" + e.Name(), age, info.IsDir()})
		}
	}
	return out
}
