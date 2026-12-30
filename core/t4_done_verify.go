package main

// The verification `hw done` runs itself (_verify_at_close and its shortcuts, lib/hw/done.sh), behind the lane's
// suite lock (_suite_lock_take, bin/hw) and one slot of the machine-wide suite gate, and the
// brain-leak scan before anything closes (_brain_leak_at_close, bin/hw). The pinned command runs as bash runs it:
// `(cd <dir> && timeout <secs> bash -c "<cmd>")`, its output hashed into the receipt.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/runlock"

	"hwcore/internal/machine"
	"hwcore/internal/proc"
	"hwcore/internal/verdict"
)

var (
	doneReHex40   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	doneFastGate  = "HW_TEST_GATE=fast setup/test-hw"
	doneFullSuite = "setup/test-hw"
	doneForPush   = "setup/verify-for-push"
)

func doneFileLines(path string) ([]string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	s := string(b)
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n"), true
}

// cachedVerdict is _verify_cached_verdict: "<tree> <when>" for a green verdict that names this tree and gate, else why the
// tree's file is none.
func doneCachedVerdict(common, tree, cmd string) (string, bool) {
	var need verdict.Need
	switch doneGateCmd(cmd) {
	case doneFastGate:
		need = verdict.Fast
	case doneFullSuite, doneForPush:
		need = verdict.Full
	default:
		return "", false
	}
	a, err := verdict.Store{Common: common, Clean: true}.Covers(tree, need, 0)
	hasTree, red := a.OK(), err != nil
	if !hasTree || red { // # MUTATION-ANCHOR: 861-G22
		return a.Why, false
	}
	return tree + " " + a.By.Get("verified_at"), true
}

// doneGateCmd is the pinned line with the one flag test-hw has stripped: `--keep-going` changes when a red stops the
// run, not what a green run means. Canonicalize only the recognized old spellings, not arbitrary pins.
func doneGateCmd(cmd string) string {
	c := strings.TrimSuffix(cmd, " --keep-going")
	switch c {
	case doneFastGate, "HW_TEST_GATE=fast bash setup/test-hw":
		return doneFastGate
	case doneFullSuite, "bash setup/test-hw":
		return doneFullSuite
	}
	if cmd == "bash setup/verify-for-push" {
		return doneForPush
	}
	return cmd
}

var doneBashLauncher = regexp.MustCompile(`^((?:[A-Z_]+=\S+ )*)bash (setup/(?:test-hw|verify-for-push|go-test-core\.sh)(?: .*)?)$`)

// doneRunnable is how a pin starts in this tree: one written when the launchers were Bash still says `bash setup/test-hw`, and bash cannot
// read the Python entry they became. The receipt keeps the pin as it was written.
func doneRunnable(dir, cmd string) string {
	m := doneBashLauncher.FindStringSubmatch(cmd)
	if m == nil {
		return cmd
	}
	entry, _ := os.ReadFile(dir + "/" + strings.Fields(m[2])[0])
	if line, _, _ := strings.Cut(string(entry), "\n"); !strings.HasPrefix(line, "#!") || !strings.Contains(line, "python") {
		return cmd
	}
	return m[1] + m[2]
}

// doneCmdVerdictDir is where setup/heavy leaves `<sha256 of the command>.<tree>` after a green run of that command
// that left the working tree byte for byte as it found it.
const doneCmdVerdictDir = "hw-cmd-verified"

var doneReHeavy = regexp.MustCompile(`^setup/heavy((?: --tag \S+| --short| --when-idle| --max [0-9]+)*) -- (.+)$`)

// doneHeavyInner is the command a pinned `setup/heavy [--tag T] -- <cmd…>` hands to the slot: what heavy records.
func doneHeavyInner(cmd string) (string, bool) {
	m := doneReHeavy.FindStringSubmatch(cmd)
	if m == nil {
		return "", false
	}
	return m[2], true
}

// doneCmdVerdictFile is where the verdict of <cmd> on <tree> lives.
func doneCmdVerdictFile(common, tree, cmd string) string {
	return machine.VerdictFile(common, tree, cmd)
}

// doneCmdVerdict is the verdict file for this command on this tree: its mtime-free body is `verified_at=`.
func doneCmdVerdict(common, tree, inner string) (string, bool) {
	f := doneCmdVerdictFile(common, tree, inner)
	if !readableFile(f) {
		return "", false
	}
	lines, _ := doneFileLines(f)
	hasTree, hasCmd := false, false
	for _, l := range lines {
		if l == "tree="+tree {
			hasTree = true
		}
		if l == "cmd="+inner {
			hasCmd = true
		}
	}
	if !hasTree || !hasCmd {
		return "", false
	}
	return doneFirstKey(f, "verified_at"), true
}

// doneCommonDir is the repo's git common dir as an absolute path: where the verdicts of every worktree live.
func doneCommonDir(wd string) (string, bool) {
	out, rc := doneGit(wd, "rev-parse", "--git-common-dir")
	if rc != 0 {
		return "", false
	}
	common := bashSub(out)
	if !strings.HasPrefix(common, "/") {
		common = wd + "/" + common
	}
	return common, true
}

// recordGreen leaves the verdict a LATER close of the same tree reuses (verifyShortcut): `<sha256 of the line>.<tree>`, written only
// when the line exited 0 and the checkout was clean on that HEAD before and after it ran — a red, or a run that dirtied the tree, is
// never a verdict. It is the file setup/heavy writes (doneCmdVerdict reads both).
func (d *doneRun) recordGreen(wd, headBefore, cmd string) {
	if _, viaHeavy := doneHeavyInner(cmd); viaHeavy { // setup/heavy records what it ran; verifyShortcut keys such a pin by that
		return
	}
	head, ok := d.cleanHead(wd)
	if !ok || head != headBefore {
		return
	}
	treeOut, rc := doneGit(wd, "rev-parse", "--verify", "-q", "HEAD^{tree}")
	common, ok2 := doneCommonDir(wd)
	if rc != 0 || !ok2 {
		return
	}
	machine.WriteVerdict(common, bashSub(treeOut), cmd, time.Now())
}

// cleanHead is HEAD's commit when wd is a checkout with nothing uncommitted and the run is not asked to start over
// (HW_VERIFY_FRESH): the one meaning of "clean checkout" every decision made from disk in place of the gate shares.
func (d *doneRun) cleanHead(wd string) (string, bool) {
	if d.getenv("HW_VERIFY_FRESH") != "" || !doneExists(wd+"/.git") {
		return "", false
	}
	headOut, rc := doneGit(wd, "rev-parse", "--verify", "-q", "HEAD^{commit}")
	head := bashSub(headOut)
	if rc != 0 || head == "" {
		return "", false
	}
	dirty, rc := doneGit(wd, "status", "--porcelain", "--untracked-files=normal")
	if rc != 0 || bashSub(dirty) != "" {
		return "", false
	}
	return head, true
}

// verifyMerged: a clean HEAD already merged into the lane's base was gated by the merge that put it there (setup/merge-task, a PR).
// Re-running the pinned gate measured nothing new: with no diff left, the gate's selector answers `all` and the WHOLE fast gate runs
// (8-12 min, past the 900 s ceiling: receipt exit 124, 2026-11-18). Merged is ancestry, or what a squash leaves (squashMerged, the
// evidence `hw reap` reads) — an unmerged branch is still verified.
// The ref is the lane's canonical one, base_ref_prefix + base (a lane with no prefix: local `main`; one with `origin/`: `origin/develop`), never a stale sibling.
func (d *doneRun) verifyMerged(rundir, wd, proj, branch, head string) bool {
	base := d.c.T.BaseOrMain(proj)
	ref := d.c.T.Get(proj, "base_ref_prefix") + base
	if _, rc := doneGit(wd, "merge-base", "--is-ancestor", head, ref); rc == 0 {
		d.receiptInto(rundir, "verify_run", "skipped — merged: "+head+" is already in "+ref,
			"git merge-base --is-ancestor "+head+" "+ref+" in "+wd+", and git status is clean; the merge was the gate, the pinned verification was not run")
		d.Info("verification skipped — this branch is already merged into " + ref + "; nothing here claims more than that")
		return true
	}
	// squashMerged reads the branch by name: it speaks for this checkout only when the branch is at HEAD.
	tip, rc := doneGit(wd, "rev-parse", "--verify", "-q", "refs/heads/"+branch)
	if rc != 0 || bashSub(tip) != head {
		return false
	}
	if !d.squashMerged(wd, branch, ref, base, true) {
		return false
	}
	d.receiptInto(rundir, "verify_run", "skipped — merged: "+head+", "+d.evidence,
		"the merge evidence `hw reap` reads, for "+branch+" at "+head+" against "+ref+" in "+wd+", and git status is clean; the merge was the gate, the pinned verification was not run")
	d.Info("verification skipped — " + d.evidence + "; nothing here claims more than that")
	return true
}

// donePinnedLine is the build's one pinned verification line (the `verify` file of its run), trimmed; false when the file is not there
// or holds not exactly one non-blank line.
func donePinnedLine(pin string) (string, bool) {
	lines, ok := doneFileLines(pin)
	if !ok {
		return "", false
	}
	var hits []string
	for _, l := range lines {
		if doneReNonSpace.MatchString(l) {
			hits = append(hits, l)
		}
	}
	if len(hits) != 1 {
		return "", false
	}
	return doneTrimSpace(hits[0]), true
}

// doneVerdictKey is what the green verdict of a pinned line is keyed by (and whether it went through setup/heavy): a setup/heavy pin
// by what heavy ran (it writes that verdict itself); any other line by the line, which is what recordGreen (a close's own green run) and
// setup/test-hw (the executor's own touched-form run) write.
func doneVerdictKey(pinned string) (key string, viaHeavy bool) {
	if inner, ok := doneHeavyInner(doneGateCmd(pinned)); ok {
		return inner, true
	}
	return pinned, false
}

// verifyShortcut is _verify_shortcut: a clean checkout already measured, or already merged, is decided from disk.
func (d *doneRun) verifyShortcut(rundir, wd, proj, task, branch, pin string) bool {
	head, ok := d.cleanHead(wd)
	if !ok {
		return false
	}
	base, _ := doneReceiptLast(rundir+"/receipt.jsonl", "review_base")
	if !doneReHex40.MatchString(base) {
		base = ""
	}
	if base != "" && head == base { // # MUTATION-ANCHOR: 861-G24
		d.receiptInto(rundir, "verify_run", "skipped — no change since dispatch ("+base+")",
			"HEAD == review_base recorded at dispatch and git status is clean in "+wd+"; the pinned verification was not run")
		d.Info("verification skipped — no change since dispatch (" + base + "); nothing here claims more than that")
		return true
	}
	if d.verifyMerged(rundir, wd, proj, branch, head) {
		return true
	}
	if by := d.approvedHead(rundir, wd, proj, task, branch, head); by != "" {
		d.receiptInto(rundir, "verify_run", "skipped — approved: review "+by+" approved "+head,
			"the review.md of "+by+" says `verdict: approve` at HEAD "+head+", the tip of "+branch+", and git status is clean in "+wd+"; the pinned verification was not run")
		d.Info("verification skipped — review " + by + " approved this exact head (" + reviewShort(head) + "); it stands in for the run")
		return true
	}
	pinned, ok := donePinnedLine(pin)
	if !ok {
		return false
	}
	cmd := doneGateCmd(pinned)
	treeOut, rc := doneGit(wd, "rev-parse", "--verify", "-q", "HEAD^{tree}")
	if rc != 0 {
		return false
	}
	tree := bashSub(treeOut)
	common, ok := doneCommonDir(wd)
	if !ok {
		return false
	}
	key, viaHeavy := doneVerdictKey(pinned)
	if when, ok := doneCmdVerdict(common, tree, key); ok {
		if viaHeavy {
			d.receiptInto(rundir, "verify_run",
				"cached — green run of the same command on tree "+tree+" from "+when,
				common+"/"+doneCmdVerdictDir+"/ names this command and HEAD's tree "+tree+" (setup/heavy wrote it after a green run that left the tree as it found it), "+wd+" is clean; "+pinned+" was not re-run")
			d.Ok("VERIFIED (cached)  green run of the same command on tree " + tree + " from " + when + "  " + pinned)
			return true
		}
		d.receiptInto(rundir, "verify_run",
			"reused ("+pinned+" passed on tree "+tree+" at "+when+")",
			common+"/"+doneCmdVerdictDir+"/ holds a green run of this exact pinned line on HEAD's tree "+tree+" (left by an earlier hw done or by the executor's own run in setup/test-hw), "+wd+" is clean; it was not re-run")
		d.Info("verification reused — " + pinned + " passed on tree " + tree + " at " + when)
		return true
	}
	hit, ok := doneCachedVerdict(common, tree, cmd)
	if !ok {
		if cmd != doneFastGate && cmd != doneFullSuite && cmd != doneForPush {
			return false
		}
		if verdict.Quarantined(hit) {
			d.Warn("the full verdict of this tree does not count as green — " + hit)
		}
		repo := verdict.Repo{Dir: wd}
		cover, err := verdict.Store{Common: common, Paths: verdict.LoadPaths(repo, "main"), Clean: true}.Covers(tree, verdict.Full, verdict.Docs)
		if err != nil || !cover.OK() {
			return false
		}
		vt, vc, vp := cover.Tree, cover.By.Get("commit"), strings.Join(cover.Paths, ", ")
		d.receiptInto(rundir, "verify_run",
			"cached — green full verdict for tree "+vt+" ("+vc+"); differs only in lane docs: "+vp,
			common+"/hw-push-verified/"+vt+" is a full green verdict; HEAD's tree "+tree+" differs from it only in lane documentation (verdict.Store.Covers), "+wd+" is clean; "+pinned+" was not re-run")
		d.Ok("VERIFIED (cached)  green full verdict for tree " + vt + " (" + vc + "); differs only in lane docs: " + vp + "  " + pinned)
		return true
	}
	hTree, hWhen := hit, ""
	if i := strings.IndexByte(hit, ' '); i >= 0 {
		hWhen = hit[i+1:]
	}
	if i := strings.LastIndexByte(hit, ' '); i >= 0 {
		hTree = hit[:i]
	}
	d.receiptInto(rundir, "verify_run",
		"cached — green verdict for tree "+hTree+" from "+hWhen,
		common+"/hw-push-verified/"+hTree+"[.fast] named HEAD's tree, "+wd+" is clean; "+pinned+" was not re-run")
	d.Ok("VERIFIED (cached)  green verdict for tree " + hTree + " from " + hWhen + "  " + pinned)
	return true
}

// doneArtifactsDir is _artifacts_dir_for.
func (d *doneRun) artifactsDir(proj, wd string) string {
	if d.c.Checkout(proj) == "" {
		return wd
	}
	if d.worktreeIsWorkdir(proj) && !doneExists(wd+"/.git") {
		return wd
	}
	return wd + "/.artifacts"
}

func doneExists(p string) bool { _, err := os.Stat(p); return err == nil }

// worktreeIsWorkdir is lane_worktree_is_workdir.
func (d *doneRun) worktreeIsWorkdir(proj string) bool {
	r := d.c.LanePath(proj, "worktree_root", "")
	return r != "" && r == d.c.Work+"/"+proj
}

// doneNamesFullSuite is _verify_names_full_suite.
func doneNamesFullSuite(cmd string) bool {
	return strings.Contains(cmd, "setup/test-hw") && !strings.Contains(cmd, "HW_TEST_GATE=fast")
}

// Where one command of a pinned line ends, and what of it is a redirection or a comment rather than a word.
var (
	doneCommandEnd = regexp.MustCompile(`[;|&]`)
	doneRedirect   = regexp.MustCompile(`(?:&>>?|\d*[<>]+&?)\s*[^\s;|&]*`)
	doneComment    = regexp.MustCompile(`("[^"]*"|'[^']*')|(?:^|[\s;&|])#.*`) // a quoted # is kept: replace with $1
)

// doneFullRun says a pinned line runs a full suite, as machine.IsFull reads each of its commands: it takes no suite-gate
// slot because it waits on a heavy ticket, so both answers have to be the same one.
func doneFullRun(getenv func(string) string, line string) bool {
	line = doneRedirect.ReplaceAllString(doneComment.ReplaceAllString(line, "$1"), "") // the comment goes first: it may hold a redirection
	return slices.ContainsFunc(doneCommandEnd.Split(line, -1), func(command string) bool {
		words := strings.Fields(command)
		for i := range words {
			words[i] = strings.Trim(words[i], `"'()`)
		}
		return machine.IsFull(getenv, words)
	})
}

// doneBashArith is `$(( x ))` of a variable's text: a number, or 0 for what bash would read as an unset name.
func doneBashArith(s string) int64 {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	return 0
}

// verifyAtClose is _verify_at_close: the brief's pinned verification, run here, its exit and hash receipted.
func (d *doneRun) verifyAtClose(rundir, workdir, vproj, vtask, branch string) {
	a := d.app
	rundir = strings.TrimSuffix(rundir, "/")
	if rundir == "" || !isDir(rundir) {
		return
	}
	if d.verifySkip != "" { // # MUTATION-ANCHOR: 861-G25
		d.receiptInto(rundir, "verify_run", "skipped ("+d.verifySkip+")", "hw done "+d.verifySkip+": the pinned verification was not run")
		a.Info("verification skipped (" + d.verifySkip + ") — nothing here claims this task was verified")
		return
	}
	pin := rundir + "/verify"
	if !isFile(pin) {
		return
	}
	if st, err := os.Stat(pin); err == nil && st.Size() == 0 {
		d.receiptInto(rundir, "verify_run", "none — the brief declared no runnable command", pin+", pinned from the brief at dispatch, is empty")
		if nextKindForClose(a.reviewBuildBrief(vproj, vtask)) == "review" { // a review has nothing of its own to run
			return
		}
		a.Warn("NOT VERIFIED: this task's brief declared no command hw could run")
		a.Warn("nothing here says the work was checked — the report is the only claim there is")
		return
	}
	if d.worktreeIsWorkdir(vproj) && !doneExists(workdir+"/.git") {
		// This lane's task checkout IS its work dir, and it holds none (reaped). The pinned gate would have to run in the lane's main
		// checkout, which measures main, not the task: it used to burn the whole ceiling to say nothing.
		d.receiptInto(rundir, "verify_run", "not run — "+workdir+" holds no checkout of this task",
			"hw done found no .git in "+workdir+"; verifying the lane's main checkout would measure main, not the task")
		a.Warn("NOT VERIFIED: " + workdir + " holds no checkout of this task, so there is nothing of it to verify (the lane's main checkout is not the task)")
		return
	}
	if !isDir(workdir) {
		d.receiptInto(rundir, "verify_run", "not run — "+workdir+" does not exist", "test -d "+workdir+" at hw done")
		a.Warn("NOT VERIFIED: " + workdir + " is gone, so the pinned verification could not run")
		return
	}
	if d.verifyShortcut(rundir, workdir, vproj, vtask, branch, pin) { // # MUTATION-ANCHOR: 861-G26
		a.Info("measured: hw receipt " + vproj + " " + vtask)
		return
	}
	artifacts := d.artifactsDir(vproj, workdir)
	secs := a.getenv("HW_VERIFY_TIMEOUT_SECONDS")
	if secs == "" {
		secs = "900"
	}
	toS := "timeout " + secs // the receipt's words; the ceiling is kept by doneRunGate, which kills the whole tree
	vwait := doneBashArith(secs) * 1000
	if w := a.getenv("HW_VERIFY_SUITE_WAIT_MS"); w != "" {
		vwait = doneBashArith(w)
	}
	gateWait := a.getenv("HW_SUITE_GATE_WAIT_MS")
	if gateWait == "" {
		gateWait = "7200000"
	}
	vtaskName := vtask
	if vtaskName == "" {
		vtaskName = "<unnamed task>"
	}
	a.Info(fmt.Sprintf("hw done is now running this task's verification — the slow step; NOTHING is closed until it ends. Ceiling %ss per command, plus up to %ds first if another run holds the lane's suite lock, plus up to %sms for the machine's suite slot (never a failure; it runs without one past that).", secs, vwait/1000, gateWait))
	vlock := ""
	switch {
	case d.x.get(vproj, "suite_lock") == "none": // # MUTATION-ANCHOR: 861-G27
		a.Info("the " + vproj + " lane has no suite lock: its suite shares the machine's worker pool with every other suite and runs its timing subjects alone — see _suite_lane_pooled. This verification takes a machine suite slot and may wait for one.")
	case d.c.Work == "":
		a.Warn("the " + vproj + " suite lock could not be located — WORK is unset, so this verification runs UNSERIALISED")
		a.Warn("if somebody else is running that lane's suite right now, these two are on the same tree")
	default:
		vlock = d.c.Work + "/.locks/suite-" + vproj
		if os.MkdirAll(doneDirname(vlock), 0o777) != nil {
			a.Warn("the " + vproj + " suite lock could not be created under " + d.c.Work + " — this verification runs UNSERIALISED")
			a.Warn("if somebody else is running that lane's suite right now, these two are on the same tree")
			vlock = ""
		}
	}
	held := false
	var suiteToken string
	extraEnv := map[string]string{"HW_ARTIFACTS": artifacts}
	prevMarker := a.getenv("HW_SUITE_LOCK_HELD")
	switch {
	case vlock == "":
	case doneLockHeldByAncestor(vlock, vproj, prevMarker):
		a.Info("the " + vproj + " suite lock is already held further up this process tree; this verification runs inside that hold")
		vlock = ""
	default:
		token, ok := d.suiteLockTake(vlock, vproj, vwait, "hw done verification of "+vtaskName)
		if !ok { // # MUTATION-ANCHOR: 861-G28
			holder := doneHolderLine(vlock)
			d.receiptInto(rundir, "verify_run",
				fmt.Sprintf("not run — the %s suite lock was held by a live runner for the whole %ds budget", vproj, vwait/1000),
				"hw done waited for "+vlock+" and did not get it; "+holder)
			a.Warn("NOT VERIFIED: the " + vproj + " suite lock is held by a live runner — " + doneHolderLine(vlock))
			a.Warn("hw done will NOT run this task's verification over somebody else's suite. Nothing here says the work was checked.")
			a.Warn("when that runner is done: hw suite " + vproj + " -- <the command in " + pin + ">")
			a.Info("measured: hw receipt " + vproj + " " + vtask)
			return
		}
		held, suiteToken = true, token
		lock := vlock
		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
		stop := make(chan struct{})
		go func() {
			select {
			case s := <-sigs:
				doneSuiteLockRelease(lock, token)
				if s == syscall.SIGINT {
					os.Exit(130)
				}
				os.Exit(143)
			case <-stop:
			}
		}()
		defer func() {
			if held { // the EXIT trap: a die in the loop below still releases the lock
				doneSuiteLockRelease(lock, token)
			}
			signal.Stop(sigs)
			close(stop)
		}()
		extraEnv["HW_SUITE_LOCK_HELD"] = vproj + ":" + token
		a.Ok("holding the " + vproj + " suite lock for this close's verification (pid " + strconv.Itoa(os.Getpid()) + ")")
	}
	gate := machine.NewGate(a.getenv, d.c.Work)
	gate.Err = d.Err
	defer gate.Release(os.Getpid())
	data, _ := os.ReadFile(pin)
	full := machine.FullTurn && slices.ContainsFunc(doneLinesOf(string(data)), func(l string) bool { return doneFullRun(a.getenv, l) })
	if !full {
		if marker, _, _ := gate.Take(os.Getpid(), "hw done verification of "+vtaskName, ""); marker != "" {
			extraEnv["HW_SUITE_GATE_HELD"] = marker
		}
	}
	n := 0
	for _, cmd := range doneLinesOf(string(data)) {
		if cmd == "" {
			continue
		}
		n++
		log := rundir + "/verify-" + strconv.Itoa(n) + ".log"
		if doneNamesFullSuite(cmd) {
			a.Warn("verify command names the full suite without HW_TEST_GATE=fast — that is ~1000s against a " + secs + "s timeout, and it will read as a failed verification, not a slow one. Full-suite coverage is already mandatory at push (setup/hooks/pre-push); point this brief's verify at the fast gate instead: HW_TEST_GATE=fast setup/test-hw")
			a.Warn("this was also said at dispatch, where the brief could still be edited for free")
		}
		a.Info("verifying: " + cmd)
		headBefore, _ := d.cleanHead(workdir) // "" when dirty: recordGreen then records nothing
		out, rc := d.runPinned(workdir, doneCeiling(secs), doneRunnable(workdir, cmd), extraEnv)
		os.WriteFile(log, []byte(out+"\n"), 0o666)
		sum := sha256.Sum256([]byte(out))
		d.receiptInto(rundir, "verify_run",
			"exit "+strconv.Itoa(rc)+"  sha256 "+hex.EncodeToString(sum[:])+"  "+cmd,
			"hw done ran: (cd "+workdir+" && "+toS+" bash -c '"+cmd+"'); output in "+log)
		if rc == 0 { // # MUTATION-ANCHOR: 861-G29
			a.Ok("VERIFIED  exit 0  " + cmd)
			d.recordGreen(workdir, headBefore, doneTrimSpace(cmd))
		} else {
			a.Warn("VERIFICATION FAILED  exit " + strconv.Itoa(rc) + "  " + cmd)
			a.Warn("the receipt records the failure; nothing here claims this task was verified")
			a.Warn("the output is in " + log)
		}
	}
	gate.Release(os.Getpid())
	if held {
		doneSuiteLockRelease(vlock, suiteToken)
		held = false
		a.Ok("released the " + vproj + " suite lock")
	}
	a.Info("measured: hw receipt " + vproj + " " + vtask)
}

// runPinned is `out="$( cd "$verifydir" && timeout "$secs" bash -c "$cmd" 2>&1 )"`, with what hw exported for it.
func (d *doneRun) runPinned(dir string, secs int64, cmd string, extra map[string]string) (string, int) {
	return doneRunGate(dir, secs, cmd, doneChildEnv(extra))
}

// doneChildEnv is the environment bash hands a command: its own, without what only the shim exported for
// hw-core, with the variables hw done set on top.
func doneChildEnv(extra map[string]string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			k = kv[:i]
		}
		if k == "HW_CORE_BIN_DIR" || k == "HW_CORE_ROOT" || k == "HW_DONE_INVOKER_PID" { // the last is the closer's own marker: a `hw done` inside the verification is not that close
			continue
		}
		if _, over := extra[k]; over {
			continue
		}
		env = append(env, kv)
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+extra[k])
	}
	return env
}

// ── the lane's suite lock ───────────────────────────────────────────────────

// doneHolderLine is _suite_holder_line.
func doneHolderLine(lock string) string {
	owner, _ := doneReadTrim(lock + "/owner.pid")
	at, _ := doneReadTrim(lock + "/owner.at")
	task, _ := doneReadTrim(lock + "/owner.task")
	cmd, _ := doneReadTrim(lock + "/owner.cmd")
	age := ""
	if doneAllDigits(at) {
		age = strconv.FormatInt(doneNow()-doneAtoi(at), 10) + "s"
	}
	if owner == "" {
		owner = "<none recorded>"
	}
	s := "pid " + owner
	if task != "" {
		s += ", task " + task
	}
	if age != "" {
		s += ", holding for " + age
	}
	if cmd != "" {
		s += ", running: " + cmd
	}
	return s
}

// doneLockHeldByAncestor is _suite_lock_held_by_ancestor: the lane, the token on disk and a live holder agree.
func doneLockHeldByAncestor(lock, lane, marker string) bool {
	if marker == "" {
		return false
	}
	ml := marker
	if i := strings.IndexByte(marker, ':'); i >= 0 {
		ml = marker[:i]
	}
	if ml != lane {
		return false
	}
	tok, _ := doneReadTrim(lock + "/owner.token")
	if tok == "" {
		return false
	}
	mt := marker
	if i := strings.IndexByte(marker, ':'); i >= 0 {
		mt = marker[i+1:]
	}
	if tok != mt {
		return false
	}
	return machine.NewGate(os.Getenv, "").HolderAlive(lock)
}

// suiteLockTake is _suite_lock_take: the token when this process holds the lock, false when the budget ran out
// behind a live holder. It never dies.
func (d *doneRun) suiteLockTake(lock, lane string, waitMS int64, what string) (string, bool) {
	deadline := doneNow() + waitMS/1000
	announced := false
	pid := strconv.Itoa(os.Getpid())
	for {
		guard, err := runlock.Flock(lock + ".flock")
		if err != nil {
			return "", false
		}
		if os.Mkdir(lock, 0o777) == nil {
			task := d.getenv("HW_TASK")
			if task == "" {
				task = "<not an hw task>"
			}
			token := fmt.Sprintf("%s-%d-%d-%d", pid, doneNow(), rand.Intn(32768), rand.Intn(32768))
			machine.Owner{PID: pid, Start: machine.ProcStart(pid), Task: task, Cmd: what, At: strconv.FormatInt(doneNow(), 10), Token: token}.Write(lock)
			guard.Close()
			return token, true
		}
		if !machine.NewGate(d.app.getenv, "").HolderAlive(lock) {
			d.Warn("reclaiming an ORPHANED " + lane + " suite lock — " + doneHolderLine(lock) + " is not running any more")
			os.RemoveAll(lock)
			guard.Close()
			continue
		}
		guard.Close()
		if !announced {
			d.Info(fmt.Sprintf("waiting for the %s suite lock — %s. Budget %ds. Nothing is being killed; this waits.", lane, doneHolderLine(lock), waitMS/1000))
			announced = true
		}
		if doneNow() >= deadline {
			return "", false
		}
		time.Sleep(5 * time.Second)
	}
}

func doneSuiteLockRelease(lock, token string) {
	guard, err := runlock.Flock(lock + ".flock")
	if err != nil {
		return
	}
	defer guard.Close()
	if current, _ := doneReadTrim(lock + "/owner.token"); current == token {
		os.RemoveAll(lock)
	}
}

// ── the brain-leak scan ─────────────────────────────────────────────────────

// brainLeakAtClose is _brain_leak_at_close: what a product task can carry out, scanned for a brain path.
func (d *doneRun) brainLeakAtClose(proj, wt, branch string) {
	a := d.app
	if d.x.get(proj, "brain_guard") == "0" {
		return
	}
	if !isDir(wt) {
		return
	}
	if _, rc := doneGit(wt, "rev-parse", "--git-dir"); rc != 0 {
		return
	}
	gd := d.root + "/setup/guards"
	if !brainGuardFilesIn(gd) {
		a.Warn("brain leak check skipped: no brain guard under " + gd)
		return
	}
	c := exec.Command("python3", gd+"/deny_brain_writes.py", "--scan", wt, branch)
	c.Env = doneChildEnv(map[string]string{"HW_BRAIN_GUARD_ROOT": d.c.Brain, "PROJ": proj})
	var buf strings.Builder
	c.Stdout, c.Stderr = &buf, &buf
	rc := proc.DoneExit(c.Run())
	out := bashSub(buf.String())
	if rc == 0 {
		return
	}
	if a.getenv("HW_DONE_ALLOW_BRAIN_LEAK") == "1" {
		a.Warn("brain leak check: " + out + " — closing anyway (HW_DONE_ALLOW_BRAIN_LEAK=1)")
		return
	}
	if rc == 1 {
		a.Die("brain leak: " + wt + " carries a commit no remote has that names brain (" + out + "). Rewrite it, or close with HW_DONE_ALLOW_BRAIN_LEAK=1 hw done " + proj + " …")
	}
	a.Die("brain leak check could not finish on " + wt + " (" + out + "); nothing was closed. HW_DONE_ALLOW_BRAIN_LEAK=1 closes anyway")
}
