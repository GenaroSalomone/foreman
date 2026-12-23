package main

// hw train add|status|push (bin/hw cmd_train + bin/hw-train): the merge train for a lane whose repo is brain itself.
// Accepted task branches go into one integration branch `train-<lane>`, the full suite runs ONCE on it, and the
// base advances to it without touching other brainers' uncommitted edits.
//
// A merge here never touches a working tree: `git merge-tree --write-tree` computes it, `commit-tree` records it,
// `update-ref` moves the branch with the old value as a guard. The only conflict resolved is setup/suite-data/test-budgets.json
// (t6_train_budgets.go). The base is advanced, not pushed.
//
// Every message is hw-train's own (`say` on stdout, `refuse` on stderr, status 1), not bin/hw's glyph helpers; only
// cmd_train's own checks (usage, unknown project, "not brain") use `die`.

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const trainUsage = "usage: hw train add <lane> <task> | status <lane> | push <lane> [--cold]"

// trainBudgetsPath is the one file whose conflict the train resolves.
const trainBudgetsPath = "setup/suite-data/test-budgets.json"

// trainLandLimit is how many tasks one warm push verifies and lands: a red holds back few, and a small diff runs a narrow suite.
const trainLandLimit = 3

// trainAutoEnv marks a `hw train push` nobody typed (done-invoker's auto-land, the revival of a dead push).
const trainAutoEnv = "HW_TRAIN_AUTO"

type trainRun struct {
	*app
	co, base, proj string // HW_TRAIN_CHECKOUT, HW_TRAIN_BASE, the canonical project
	taskBranch     string // HW_TRAIN_TASK_BRANCH
	taskWT         string // HW_TRAIN_TASK_WT
	cold           bool   // push --cold: the suite is the cold full gate the release cut accepts
	auto           bool   // a push nobody typed (trainAutoEnv): a hold can stop it
	t, tref        string // train-<lane>, refs/heads/train-<lane>
	common, state  string // the git common dir, <it>/hw-train
	lockDir, pushL string
	events         string // <state>/<lane>.events: one line per verb, append-only
	held           string // <state>/<lane>.held: a failed push or a person wrote it (trainHold); it stops the pushes nobody typed
	failed         string // <state>/<lane>.failed: an auto-land push failed leaving no hold (landScript writes it)
	repush         string // <state>/<lane>.repush: the one automatic re-push of a dead push is spent (t6_train_notes.go); a push-end removes it

	mu                 sync.Mutex
	haveLock, havePush bool
	suites             map[int]chan error   // suites running, by pid: closed when waited (startSuite)
	stopping           bool                 // the train was signalled: no suite starts
	reached            map[string]extResult // verdict-incremental reach, per task merge commit
}

func (a *app) cmdTrain() int {
	args := a.args
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	switch verb {
	case "add", "status", "push":
	default:
		a.die(trainUsage)
	}
	suffix := ""
	switch verb {
	case "add":
		suffix = " <task>"
	case "push":
		suffix = " [--cold]"
	}
	if len(args) < 2 {
		a.die("usage: hw train " + verb + " <lane>" + suffix)
	}
	proj := a.c.t.canonProject(args[1])
	if !a.c.t.known(proj) {
		a.die("unknown lane: " + args[1] + " — try: " + a.laneNamesHint())
	}
	co := a.c.checkout(proj)
	if co == "" || !isDir(co) || trainPhys(co) != trainPhys(a.c.brain) {
		a.die("hw train: " + proj + "'s checkout is not brain (" + a.c.brain + "), so it has no train — its repo lands through PRs")
	}
	r := &trainRun{app: a, co: co, proj: proj}
	if verb == "add" {
		if len(args) != 3 {
			a.die("usage: hw train add <lane> <task>")
		}
		(&dsp{app: a}).checkTask(args[2])
		r.taskBranch = a.c.lanePath(proj, "branch", args[2])
		r.taskWT = a.c.lanePath(proj, "worktree", args[2])
	} else if verb == "push" && len(args) == 3 && args[2] == "--cold" {
		r.cold = true
	} else if len(args) != 2 {
		a.die("usage: hw train " + verb + " <lane>" + suffix)
	}
	r.base = a.trainBase(proj)
	return r.main(verb, args[2:])
}

// trainPhys is `cd -P "$p" && pwd`.
func trainPhys(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// ── hw-train's own vocabulary ────────────────────────────────────────────────

func (r *trainRun) say(format string, v ...any) {
	r.printf("hw train: %s\n", fmt.Sprintf(format, v...))
}

func (r *trainRun) refuse(format string, v ...any) {
	r.errf("hw train: %s\n", fmt.Sprintf(format, v...))
	panic(exitNow{1})
}

// g is `git -C "$CO" …`; stderr is kept for the caller to forward or drop.
func (r *trainRun) g(args ...string) extResult {
	return extRun(extCall{Name: "git", Args: append([]string{"-C", r.co}, args...), KeepErr: true})
}

// gv is `$(g …)` under set -e: the output without trailing newlines, or the verb ends with git's status and its
// stderr shown.
func (r *trainRun) gv(args ...string) string {
	res := r.g(args...)
	if res.RC != 0 {
		r.gFail(res)
	}
	return bashSub(res.Out)
}

// gx is a bare `g …` under set -e: git's stderr reaches the terminal, a failure ends the verb with git's status.
func (r *trainRun) gx(args ...string) {
	res := r.g(args...)
	r.writeErr(res)
	if res.RC != 0 {
		panic(exitNow{res.RC})
	}
}

func (r *trainRun) gFail(res extResult) {
	r.writeErr(res)
	panic(exitNow{res.RC})
}

func (r *trainRun) writeErr(res extResult) {
	if res.Err != "" {
		io.WriteString(r.err, res.Err)
	}
}

func (r *trainRun) short(rev string) string { return r.gv("rev-parse", "--short", rev) }

// tip is `git rev-parse --verify --quiet "$1^{commit}" 2>/dev/null`.
func (r *trainRun) tip(ref string) (string, bool) {
	res := r.g("rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if res.RC != 0 {
		return "", false
	}
	return bashSub(res.Out), true
}

// has is `git merge-base --is-ancestor $1 $2`.
func (r *trainRun) has(a, b string) bool { return r.g("merge-base", "--is-ancestor", a, b).RC == 0 }

// ── locks ────────────────────────────────────────────────────────────────────

func (r *trainRun) release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.haveLock {
		os.RemoveAll(r.lockDir)
		r.haveLock = false
	}
	if r.havePush {
		os.RemoveAll(r.pushL)
		r.havePush = false
	}
}

// tryTake is `take <dir>` without the refusal: mkdir is atomic, a lock whose holder is gone is taken over. It returns the pid of
// the live holder, "" when the lock is ours.
func (r *trainRun) tryTake(dir string) string {
	for {
		err := os.Mkdir(dir, 0o777)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			r.refuse("cannot take the lock %s: %v", dir, err)
		}
		raw, _ := os.ReadFile(dir + "/pid")
		pid := bashSub(string(raw))
		if n, err := strconv.Atoi(pid); err == nil && n > 0 && pidAlive(n) {
			return pid
		}
		os.RemoveAll(dir)
	}
	os.WriteFile(dir+"/pid", []byte(strconv.Itoa(os.Getpid())+"\n"), 0o666)
	return ""
}

// take is `take <dir> <what its holder is doing>`: tryTake, refusing when a live process holds it.
func (r *trainRun) take(dir, what string) {
	if pid := r.tryTake(dir); pid != "" {
		r.refuse("the %s train is %s by pid %s — run again when it finishes", r.t, what, pid)
	}
}

func (r *trainRun) lock() {
	r.take(r.lockDir, "being changed")
	r.locked()
}

// locked records that this process holds the train lock, for the release on a panic.
func (r *trainRun) locked() {
	r.mu.Lock()
	r.haveLock = true
	r.mu.Unlock()
}

func (r *trainRun) unlock() {
	r.mu.Lock()
	os.RemoveAll(r.lockDir)
	r.haveLock = false
	r.mu.Unlock()
}

// ── the script ───────────────────────────────────────────────────────────────

// main is hw-train's body: its own argument check, the lanes' refusals, the locks and the three verbs.
func (r *trainRun) main(verb string, rest []string) (rc int) {
	if verb == "" || r.proj == "" || r.co == "" || r.base == "" {
		r.refuse(trainUsage)
	}
	if _, ok := r.tip("refs/heads/" + r.base); !ok {
		r.refuse("the base branch %s does not exist in %s", r.base, r.co)
	}
	r.t = "train-" + r.proj
	r.tref = "refs/heads/" + r.t
	// COMMON="$(cd "$CO" && cd "$(git rev-parse --git-common-dir)" && pwd -P)"
	cd := r.gv("rev-parse", "--git-common-dir")
	if !filepath.IsAbs(cd) {
		cd = filepath.Join(r.co, cd)
	}
	common, err := filepath.EvalSymlinks(cd)
	if err != nil {
		return 1
	}
	r.common, r.state = common, common+"/hw-train"
	if err := os.MkdirAll(r.state, 0o777); err != nil {
		r.errf("mkdir: %s: %v\n", r.state, err)
		return 1
	}
	r.lockDir = r.state + "/" + r.proj + ".lock"
	r.pushL = r.state + "/" + r.proj + ".push.lock"
	r.events = r.state + "/" + r.proj + ".events"
	r.held = r.state + "/" + r.proj + ".held"
	r.failed = r.state + "/" + r.proj + ".failed"
	r.repush = r.state + "/" + r.proj + ".repush"
	defer r.release() // trap release EXIT
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		if s, ok := <-sig; ok {
			r.endSuites()
			r.release()
			n := 128
			if ss, ok := s.(syscall.Signal); ok {
				n += int(ss)
			}
			os.Exit(n)
		}
	}()
	switch verb {
	case "add":
		r.cmdAdd(rest)
	case "status":
		r.cmdStatus()
		r.reviveDeadPush()
	case "push":
		r.cmdPush()
	default:
		r.refuse("unknown verb %s — %s", verb, trainUsage)
	}
	return 0
}

// trainTasks is train_tasks: the train's own merges, newest first, "<sha> <task branch>".
func (r *trainRun) trainTasks() [][2]string { return r.trainTasksOf(r.tref) }

// trainTasksOf is trainTasks up to tip (a commit the train was at).
func (r *trainRun) trainTasksOf(tip string) [][2]string {
	res := r.g("log", "--first-parent", "--merges", "--format=%H %s", r.base+".."+tip)
	re := regexp.MustCompile(`^([0-9a-f]*) merge\(train\): (.*) into ` + regexp.QuoteMeta(r.t) + `$`)
	var out [][2]string
	if res.RC != 0 {
		return nil
	}
	for _, line := range strings.Split(strings.TrimRight(res.Out, "\n"), "\n") {
		if m := re.FindStringSubmatch(line); m != nil {
			out = append(out, [2]string{m[1], m[2]})
		}
	}
	return out
}

// mergeIn records "merge(train): <label> into <T>" on the train, or refuses naming every conflict.
func (r *trainRun) mergeIn(theirs, label string) {
	ours, _ := r.tip(r.tref)
	nw, files, msgLines := r.mergeCommit(ours, theirs, label)
	if nw == "" {
		r.refuseConflicts(label, files, msgLines)
	}
	r.gx("update-ref", "-m", "hw train: "+label, r.tref, nw, ours)
	r.say("merged %s into %s (%s)", label, r.t, r.short(nw))
}

// mergeCommit records the merge commit of theirs onto ours and returns it, moving no ref; "" and the conflicts when it does not merge
// (the budgets conflict is resolved key by key, as before).
func (r *trainRun) mergeCommit(ours, theirs, label string) (string, []string, []string) {
	res := extRun(extCall{Name: "git", Args: []string{"-C", r.co, "merge-tree", "--write-tree", "--name-only", ours, theirs}, Merge: true})
	out := bashSub(res.Out)
	rc := res.RC
	if rc > 1 {
		r.refuse("git merge-tree failed merging %s: %s", label, out)
	}
	lines := strings.Split(out, "\n")
	tree := lines[0]
	// files: sed -n '2,/^$/p' | sed '/^$/d'
	var files []string
	for _, l := range lines[1:] {
		if l == "" {
			break
		}
		files = append(files, l)
	}
	// msgs: sed -n '/^$/,$p' | grep '^CONFLICT'
	var msgLines []string
	seenBlank := false
	for _, l := range lines {
		if l == "" {
			seenBlank = true
		}
		if seenBlank && strings.HasPrefix(l, "CONFLICT") {
			msgLines = append(msgLines, l)
		}
	}
	msgs := strings.Join(msgLines, "\n")
	if rc == 1 {
		var blob string
		resolved := false
		if strings.Join(files, "\n") == trainBudgetsPath &&
			msgs == "CONFLICT (content): Merge conflict in "+trainBudgetsPath {
			if b, ok := r.resolveBudgets(r.gvQuiet("merge-base", ours, theirs), ours, theirs); ok {
				h := r.g2(b, "hash-object", "-w", "--stdin")
				if h.RC == 0 {
					blob, resolved = bashSub(h.Out), true
				}
			}
		}
		if !resolved {
			return "", files, msgLines
		}
		tree = r.treeWithBudgets(tree, blob)
		r.say("%s: conflict resolved key by key", trainBudgetsPath)
	}
	return r.gv("commit-tree", tree, "-p", ours, "-p", theirs, "-m", "merge(train): "+label+" into "+r.t), nil, nil
}

// gvQuiet is `$(g …)` inside an argument whose failure the caller does not check: empty on failure.
func (r *trainRun) gvQuiet(args ...string) string {
	res := r.g(args...)
	r.writeErr(res)
	return bashSub(res.Out)
}

// g2 is `… | g <args>`: git with a stdin.
func (r *trainRun) g2(stdin string, args ...string) extResult {
	return extRun(extCall{Name: "git", Args: append([]string{"-C", r.co}, args...), Stdin: stdin, KeepErr: true})
}

// treeWithBudgets swaps the resolved budgets blob into the merge's tree, through a throwaway index.
func (r *trainRun) treeWithBudgets(tree, blob string) string {
	tmp := os.Getenv("TMPDIR")
	if tmp == "" {
		tmp = "/tmp"
	}
	f, err := os.CreateTemp(tmp, "hw-train-index.")
	if err != nil {
		r.errf("mktemp: %v\n", err)
		panic(exitNow{1})
	}
	idx := f.Name()
	f.Close()
	defer os.Remove(idx)
	env := append(os.Environ(), "GIT_INDEX_FILE="+idx)
	run := func(args ...string) string {
		res := extRun(extCall{Name: "git", Env: env, Args: append([]string{"-C", r.co}, args...), KeepErr: true})
		if res.RC != 0 {
			r.gFail(res)
		}
		r.writeErr(res)
		return bashSub(res.Out)
	}
	run("read-tree", tree)
	run("update-index", "--cacheinfo", "100644,"+blob+","+trainBudgetsPath)
	return run("write-tree")
}

// resolveBudgets is resolve_budgets: the merged file, or false when a side does not parse.
func (r *trainRun) resolveBudgets(base, ours, theirs string) (string, bool) {
	show := func(rev string) (string, bool) {
		res := r.g("show", rev+":"+trainBudgetsPath)
		if res.RC != 0 {
			return "", false
		}
		return res.Out, true
	}
	b, ok := show(base)
	if !ok {
		b = "{}"
	}
	o, ok := show(ours)
	if !ok {
		return "", false
	}
	t, ok := show(theirs)
	if !ok {
		return "", false
	}
	return trainMergeBudgets(b, o, t)
}

// refuseConflicts is the refusal naming each conflict and who should resolve it, all on stderr.
func (r *trainRun) refuseConflicts(label string, files, msgLines []string) {
	r.errf("hw train: %s does not merge into %s — nothing was recorded.\n", label, r.t)
	if len(msgLines) == 0 {
		r.errf("    \n") // printf '%s\n' "" | sed 's/^/    /'
	}
	for _, l := range msgLines {
		r.errf("    %s\n", l)
	}
	tasks := r.trainTasks()
	for _, f := range files {
		f = strings.Trim(f, " \t") // read -r f
		if f == "" {
			continue
		}
		owners := ""
		for _, t := range tasks {
			if r.g("diff", "--quiet", t[0]+"^1", t[0], "--", f).RC != 0 {
				owners += " " + t[1]
			}
		}
		if owners == "" {
			owners = " " + r.base
		}
		r.errf("  %s — on the train side:%s\n", f, owners)
	}
	if label == r.base {
		r.errf("The train cannot take %s: rebuild it (git branch -D %s) after the conflicting task rebases onto %s.\n", r.base, r.t, r.base)
	} else {
		r.errf("Resolve it in %s: rebase it onto %s in its worktree, then hw train add %s again.\n", label, r.t, r.proj)
	}
	panic(exitNow{1})
}

// syncBase: the train starts at the base, restarts there once it has landed, and takes the base in when it moved.
func (r *trainRun) syncBase() {
	b, _ := r.tip("refs/heads/" + r.base)
	cur, exists := r.tip(r.tref)
	switch {
	case !exists:
		r.gx("update-ref", "-m", "hw train: start", r.tref, b, "")
		r.say("started %s at %s (%s)", r.t, r.base, r.short(b))
	case r.has(r.tref, b):
		if cur != b {
			r.gx("update-ref", "-m", "hw train: landed, restart", r.tref, b)
			r.say("%s had landed in %s; restarted at %s", r.t, r.base, r.short(b))
		}
	case !r.has(b, r.tref):
		r.mergeIn(b, r.base)
	}
}

func (r *trainRun) cmdAdd(rest []string) {
	task := ""
	if len(rest) > 0 {
		task = rest[0]
	}
	br, wt := r.taskBranch, r.taskWT
	if task == "" || br == "" {
		r.refuse("usage: hw train add <lane> <task>")
	}
	sha, ok := r.tip("refs/heads/" + br)
	if !ok {
		r.refuse("task %s has no branch %s in %s", task, br, r.co)
	}
	if wt != "" && isDir(wt) {
		st := extRun(extCall{Name: "git", Args: []string{"-C", wt, "status", "--porcelain", "--untracked-files=no"}})
		if st.RC == 0 && bashSub(st.Out) != "" {
			r.say("WARNING: %s has uncommitted tracked changes — they are not on %s and do not travel", wt, br)
		}
	}
	// An approved build the train lacks is recorded first: an add that stops after this shows as APPROVED, NOT ON TRAIN.
	if !r.has(sha, r.tref) && !r.has(sha, "refs/heads/"+r.base) {
		if _, ok, _ := r.reviewGate(task, br, wt, sha); ok {
			r.event("try", task, sha)
		}
	}
	r.goldenCheck(task, sha) // before the lock: its subjects can take minutes and a push or another add must not wait on them
	r.lock()
	r.syncBase()
	if r.has(sha, r.tref) {
		r.say("%s (%s) is already in %s — nothing to do", br, r.short(sha), r.t)
	} else {
		r.ejectedCheck(task, br, sha)
		r.reviewCheck(task, br, wt, sha)
		r.mergeIn(sha, br)
		r.event("add", task, sha)
	}
	r.unlock()
	r.cmdStatus()
}

// carries is the newest commit of the ejected task (tip `ejected`) that head holds, else "". The task's own commits are those over
// `excl`, the first parent of its merge on the train it was ejected from (what the train held before it came in), and over the
// base: a commit it was built on is not its own, so neither the green task it rests on nor, for a carrier, the culprit it carries
// counts, and neither does one already on the base (merged by hand outside the train). Every own commit counts, the tip or an
// earlier one alike. add and takeOff both call it with the one excl recorded in the eject event; the base is read live.
func (r *trainRun) carries(ejected, head, excl string) string {
	held := map[string]bool{}
	for _, c := range strings.Fields(r.gvQuiet("rev-list", head, "^"+excl)) {
		held[c] = true
	}
	for _, c := range strings.Fields(r.gvQuiet("rev-list", ejected, "^"+excl, "^refs/heads/"+r.base)) {
		if held[c] {
			return c
		}
	}
	return ""
}

// ejectedCheck refuses a branch that carries, over the base, the commit of a task still ejected: the push would land it through
// this branch. The ejected task itself is not refused — its add is how it stops being ejected.
func (r *trainRun) ejectedCheck(task, br, head string) {
	for _, e := range r.ejectedRows() {
		if e[1] == task {
			continue
		}
		if c := r.carries(e[2], head, e[4]); c != "" {
			r.refuse("%s carries %s of the ejected task %s (ejected at %s) — nothing was added. Fix the ejected task first, or rebase this branch without it.",
				br, r.short(c), e[1], e[0])
		}
	}
}

// reviewGate is the review's answer for head: ok when the gate allows it or a brainer's `review_accepted` covers it (why).
func (r *trainRun) reviewGate(task, br, wt, head string) (g mergeGate, ok bool, why string) {
	runDir := r.reviewRunDir(wt)
	g = r.newDoneRun().reviewGate(r.proj, task, r.co, wt, br, runDir, "")
	if !g.allow && !g.never && runDir != "" {
		why = reviewAcceptedAt(runDir+"/receipt.jsonl", head)
	}
	return g, g.allow || why != "", why
}

// reviewCheck refuses a build whose review did not approve its head: the doneRun.reviewGate `hw done` offers a merge by, with no
// override here. The one bypass is a brainer's `review_accepted` already recorded in the build's receipt; a review run's own
// branch is never added, whatever the receipt says.
func (r *trainRun) reviewCheck(task, br, wt, head string) {
	g, ok, why := r.reviewGate(task, br, wt, head)
	if ok {
		if why != "" {
			r.say("review ACCEPTED by a brainer (receipt review_accepted): %s", why)
		}
		return
	}
	r.errf("hw train: %s — nothing was added.\n", g.deny)
	for _, l := range append(g.why, g.how...) {
		r.errf("    %s\n", l)
	}
	panic(exitNow{1})
}

// reviewAcceptedAt is the reason of the last `review_accepted` in the receipt that was recorded at head (the source reviewGate writes
// names it: "--accept-review at <head>"), else "": an acceptance does not carry code committed after it.
func reviewAcceptedAt(receipt, head string) string {
	data, err := os.ReadFile(receipt)
	if err != nil || head == "" {
		return ""
	}
	vals, _ := parseStream(data)
	why := ""
	for _, v := range vals {
		k, ok1 := v.get("key")
		val, ok2 := v.get("value")
		src, ok3 := v.get("source")
		if ok1 && ok2 && ok3 && k.s == "review_accepted" && strings.Contains(src.s, "--accept-review at "+head+" ") {
			why = val.s
		}
	}
	return why
}

// event appends one line to the lane's events file: UTC time, verb, task ("-" for a push), sha[, verdict]. A write that fails
// is a warning: the log is evidence, never the reason a train verb stops.
func (r *trainRun) event(verb, task, sha string, verdict ...string) {
	if task == "" {
		task = "-"
	}
	if verb == "push-end" {
		os.Remove(r.repush) // a verdict ends the dead push's story: the next death gets its retry again
	}
	line := strings.Join(append([]string{time.Now().UTC().Format(time.RFC3339), verb, task, sha}, verdict...), " ") + "\n"
	f, err := os.OpenFile(r.events, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err == nil {
		_, err = f.WriteString(line)
		f.Close()
	}
	if err != nil {
		r.say("WARNING: could not append to %s: %v", r.events, err)
	}
}

// refuseHeld is refuse for a push that ended red (the suite, a second MAIN MOVED, the advance): it writes the hold first, so auto-land
// goes on adding but does not push until a green push clears it. The page is the auto push's own (done-invoker's detached copy).
func (r *trainRun) refuseHeld(sha, format string, v ...any) {
	r.hold(sha, "", fmt.Sprintf(format, v...))
}

// hold writes the hold and refuses; tree (" tree=<sha>", for a red that ejected nobody) narrows it to the tree that went red. A person's hold is never written over: it would turn into one that a new tree passes.
func (r *trainRun) hold(sha, tree, msg string) {
	os.Remove(r.failed) // the hold says it now
	if h, held := readTrainHold(r.held); !held || !h.manual {
		if err := os.WriteFile(r.held, []byte(time.Now().UTC().Format(time.RFC3339)+" "+sha+tree+" "+msg+"\n"), 0o666); err != nil {
			r.say("WARNING: could not write %s: %v", r.held, err)
		}
	}
	r.refuse("%s", msg)
}

// stopped is whether the hold stops a push nobody typed from running a suite on c: a red tree's hold stops that tree only, every
// other hold stops them all. A push typed by hand is never stopped.
func (r *trainRun) stopped(c string) bool {
	if !r.auto {
		return false
	}
	h, held := readTrainHold(r.held)
	if !held || (h.tree != "" && h.tree != r.gv("rev-parse", c+"^{tree}")) {
		return false
	}
	r.say("%s is HELD: not pushing %s by itself (`hw train status %s`)", r.t, r.short(c), r.proj)
	return true
}

// newestMerges splits the task merges of tip, newest first: each task's newest one, and the older ones a re-add superseded.
func (r *trainRun) newestMerges(tip string) (newest, older [][2]string) {
	seen := map[string]bool{}
	for _, m := range r.trainTasksOf(tip) {
		if _, ok := r.taskOf(m[1]); !ok {
			continue
		}
		if seen[m[1]] {
			older = append(older, m)
		} else {
			seen[m[1]] = true
			newest = append(newest, m)
		}
	}
	return newest, older
}

// dropSuperseded rebuilds the train (read under the lock: an add may have arrived) on the base with each task once, at its newest merge,
// and returns the new tip; "", with nothing moved, when a task does not merge that way or is built on a superseded commit of another
// (that would take it along).
func (r *trainRun) dropSuperseded() string {
	r.lock()
	defer r.unlock()
	old, _ := r.tip(r.tref)
	nw, _ := r.tip("refs/heads/" + r.base)
	newest, older := r.newestMerges(old)
	for i := len(newest) - 1; i >= 0; i-- { // oldest first
		m := newest[i]
		theirs := r.gv("rev-parse", m[0]+"^2")
		for _, o := range older {
			if o[1] != m[1] && r.carries(o[0]+"^2", theirs, o[0]+"^1") != "" {
				return ""
			}
		}
		next, _, _ := r.mergeCommit(nw, theirs, m[1])
		if next == "" {
			return ""
		}
		nw = next
	}
	r.gx("update-ref", "-m", "hw train: drop superseded merges", r.tref, nw, old)
	return nw
}

// cut is what one push verifies of the train at tip: its oldest trainLandLimit tasks, each at its newest merge, with a moved base taken
// in. tip itself when it holds no more, under --cold (the release's suite takes everything), or when the oldest ones cannot be cut
// without a superseded merge or do not merge with the base alone.
func (r *trainRun) cut(tip string) string {
	if r.cold {
		return tip
	}
	newest, older := r.newestMerges(tip)
	if len(older) > 0 {
		nw := r.dropSuperseded()
		if nw == "" {
			return tip
		}
		tip = nw
		newest, _ = r.newestMerges(tip)
	}
	if len(newest) <= trainLandLimit {
		return tip
	}
	c := newest[len(newest)-trainLandLimit][0]
	if h, _ := r.tip("refs/heads/" + r.base); !r.has(h, c) {
		m, _, _ := r.mergeCommit(c, h, r.base)
		if m == "" {
			return tip
		}
		return m
	}
	return c
}

func (r *trainRun) cmdStatus() {
	for _, l := range trainNotes(r.state, r.proj, r.base, time.Now()) {
		r.say("%s", l)
	}
	for _, e := range r.ejectedRows() {
		todo := fmt.Sprintf("fix it, then hw train add %s %s", r.proj, e[1])
		if e[5] != "" {
			todo = "its executor was told"
		}
		r.say("EJECTED %s at %s (%s): its diff reaches the red job(s) %s — %s", e[1], e[0], r.short(e[2]), e[3], todo)
	}
	if _, ok := r.tip(r.tref); !ok {
		r.say("no %s yet — hw train add %s <task> starts it", r.t, r.proj)
		return
	}
	n := r.gv("rev-list", "--count", r.base+".."+r.tref)
	if n == "0" {
		r.say("%s carries nothing over %s", r.t, r.base)
		return
	}
	r.say("%s: %s commit(s) over %s, tip %s", r.t, n, r.base, r.short(r.tref))
	listed := map[string]bool{} // a task added again is one task, at its newest merge
	for _, t := range r.trainTasks() {
		if _, task := r.taskOf(t[1]); task && listed[t[1]] {
			continue
		}
		listed[t[1]] = true
		r.printf("    %s\n", t[1])
	}
	if !r.has("refs/heads/"+r.base, r.tref) {
		r.say("%s moved since; the next add or push takes it in", r.base)
	}
}

// gitOut is a git run in the checkout whose stdin is a diff and whose stderr is dropped (`2>/dev/null`).
func (r *trainRun) applyDiff(h, c, f string, check bool) bool {
	d := r.g("diff", h, c, "--", f)
	if d.RC != 0 || d.Out == "" {
		return false
	}
	args := []string{"apply"}
	if check {
		args = append(args, "--check")
	}
	return r.g2(d.Out, args...).RC == 0
}

// advance moves the base from H to C in the checkout, keeping every uncommitted edit in it (chain-push.sh). A dirty
// file the advance also changes gets the advance's diff applied ON TOP of the edit; one that does not apply refuses
// before anything moves.
func (r *trainRun) advance(h, c, tool string) {
	head := bashSub(r.g("symbolic-ref", "-q", "HEAD").Out)
	if head != "refs/heads/"+r.base {
		r.gx("update-ref", "-m", "hw train push", "refs/heads/"+r.base, c, h)
		return
	}
	nameZ := func(args ...string) string { // not through bashSub: it drops the NULs
		res := r.g(args...)
		if res.RC != 0 {
			r.gFail(res)
		}
		return res.Out
	}
	changed := nameZ("diff", "--name-only", "-z", h, c)
	dirty := nameZ("diff", "--name-only", "-z")
	dirtySet := map[string]bool{}
	for _, f := range strings.Split(dirty, "\x00") {
		if f != "" {
			dirtySet[f] = true
		}
	}
	// a STAGED path is not carried (the checkout below would drop its staged change from the index): it stays git's refusal
	for _, f := range strings.Split(nameZ("diff", "--cached", "--name-only", "-z"), "\x00") {
		delete(dirtySet, f)
	}
	var both []string
	for _, f := range strings.Split(changed, "\x00") {
		if f != "" && dirtySet[f] {
			both = append(both, f)
		}
	}
	F := sortLocale(both, false)
	for _, f := range F {
		if !r.applyDiff(h, c, f, true) {
			r.refuse("LOCAL EDIT CONFLICT: %s/%s has an uncommitted edit the advance does not apply on top of — nothing moved", r.co, f)
		}
	}
	bak := r.state + "/advance-bak-" + strconv.Itoa(os.Getpid())
	// every edit is copied out BEFORE the first one is touched: a copy that fails refuses with the checkout as it was
	for _, f := range F {
		err := os.MkdirAll(filepath.Dir(bak+"/"+f), 0o777)
		if err == nil {
			err = trainCopyP(r.co+"/"+f, bak+"/"+f+".orig")
		}
		if err != nil {
			r.refuse("cannot back up the uncommitted edit to %s (%v) — nothing moved", f, err)
		}
	}
	// put every edit back from its .orig; the files that could not be put back (named, never claimed)
	restoreAll := func() (failed []string) {
		for _, f := range F {
			if trainCopyP(bak+"/"+f+".orig", r.co+"/"+f) != nil {
				failed = append(failed, f)
			}
		}
		return failed
	}
	// the train's hunks go on top of every edit and each result is copied out FIRST; only then is the checkout touched, once,
	// so a copy that fails leaves every edit where it was (a file the train deletes has no merged copy: its deletion is the result)
	deleted := map[string]bool{}
	for _, f := range F {
		r.applyDiff(h, c, f, false)
		if _, err := os.Lstat(r.co + "/" + f); err != nil && os.IsNotExist(err) {
			deleted[f] = true
		} else if err := trainCopyP(r.co+"/"+f, bak+"/"+f+".merged"); err != nil {
			if failed := restoreAll(); len(failed) > 0 {
				r.refuse("cannot back up the merged edit to %s (%v) and could not put %s back — the edits are in %s/<file>.orig", f, err, strings.Join(failed, " "), bak)
			}
			r.refuse("cannot back up the merged edit to %s (%v); every edit is back as it was — copies in %s", f, err, bak)
		}
	}
	if len(F) > 0 {
		r.gx(append([]string{"checkout", h, "--"}, F...)...)
	}
	// THE GUARDED UPDATE IS setup/merge-task's, not a second copy of it: `--base <b> --advance <h> <c>` has git move the
	// checked-out base with `merge --ff-only --no-overwrite-ignore` (the pins and the guards are there; it is not an exact
	// compare-and-swap on <h>: a base moved to an ancestor of C is advanced over, losing nothing, see docs/internal-limitations.md L35), then MEASURES the end state — the ref, HEAD, the index and the disk over the touched paths, added ones included —
	// and exits 0 (the base is at C and the checkout is C's), 1 (nothing was written) or 3 (NOT CONSISTENT, with the one
	// `git read-tree` that reconciles it). It attempts no recovery and neither does this: a rollback that cannot be proven to
	// finish only adds a third state (the merge-task review's rounds 2 to 6). The tool is the VERIFIED tree's copy, the one
	// the suite just ran (the checkout is still at H and may not hold it yet).
	mg := extRun(extCall{Name: tool, Dir: r.co, KeepErr: true,
		Args: []string{"--base", r.base, "--advance", h, c},
		Env:  append(os.Environ(), "GIT_REFLOG_ACTION=hw train push")})
	if mg.RC != 0 {
		r.writeErr(mg)
	}
	// Past exit 0 and 1 the edits are NOT written back: over a checkout git half-wrote (or one nobody measured) they would make the
	// command above fail («not uptodate»). They stay in bak: <f>.orig is the edit on H, <f>.merged is it with the train's hunks.
	carried := func() string {
		if len(F) == 0 {
			return ""
		}
		return fmt.Sprintf(" Your uncommitted edits to %s are NOT in the checkout: copies are in %s (<file>.orig is your edit on %s, <file>.merged is it with the train's changes on %s); copy one back after the checkout is reconciled.", strings.Join(F, " "), bak, r.short(h), r.short(c))
	}
	switch mg.RC {
	case 0:
		// its «N written, M removed» report is noise here (the advance says its own line); a deletion git could not apply is not
		for _, ln := range strings.Split(mg.Err, "\n") {
			if strings.Contains(ln, "STILL ON DISK") {
				r.errf("%s\n", ln)
			}
		}
		var back, lost []string
		for _, f := range F {
			if deleted[f] {
				continue
			}
			if err := trainCopyP(bak+"/"+f+".merged", r.co+"/"+f); err != nil {
				r.errf("hw train: the carried edit to %s was not written back (%v); it stays in %s/%s.merged\n", f, err, bak, f)
				lost = append(lost, f)
			} else {
				back = append(back, f)
			}
		}
		if len(lost) == 0 {
			os.RemoveAll(bak)
		}
		if len(back) > 0 {
			r.say("uncommitted edits carried across: %s", strings.Join(back, " ")+" ") // printf '%s ' $F
		}
		if len(lost) > 0 {
			r.refuse("main advanced, but the uncommitted edits to %s were NOT written back: copies are in %s (<file>.merged)", strings.Join(lost, " "), bak)
		}
	case 3: // NOT CONSISTENT, measured: the message above names the state and the one command that reconciles it
		r.refuseHeld(c, "ADVANCE FAILED: setup/merge-task exited 3 — %s and the checkout were not left consistent; the measured state and the command that reconciles it are above.%s", r.base, carried())
	case 1: // measured: nothing was written and the base did not move, so the checkout is H's and the edits go back
		if failed := restoreAll(); len(failed) > 0 {
			r.refuseHeld(c, "ADVANCE FAILED: setup/merge-task refused and measured that nothing was written (the reason is above); the edits to %s could NOT be put back: copies in %s (<file>.orig)", strings.Join(failed, " "), bak)
		}
		r.refuseHeld(c, "ADVANCE FAILED: setup/merge-task refused and measured that nothing was written (the reason is above); local edits restored (copies in %s)", bak)
	default: // 2 (usage), 126/127 (the tool vanished or lost its exec bit), a signal: setup/merge-task did not run to its end
		// and nothing was measured, so no state is claimed; 3 is its documented NOT CONSISTENT.
		r.refuseHeld(c, "ADVANCE FAILED: setup/merge-task did not finish (exit %d); nothing was measured — read `git status` in %s before anything else, and do not commit there until %s and the checkout agree.%s", mg.RC, r.co, r.base, carried())
	}
}

// trainCopyP is `cp -p src dst`: contents, mode and times.
func trainCopyP(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, st.Mode().Perm()); err != nil {
		return err
	}
	err = os.Chmod(dst, st.Mode().Perm())
	os.Chtimes(dst, time.Now(), st.ModTime()) // the times are a courtesy: a copy whose contents landed is a copy
	return err
}

func (r *trainRun) cmdPush() {
	r.auto = r.getenv(trainAutoEnv) != ""
	os.Unsetenv(trainAutoEnv) // the suite this push runs must not inherit it
	if _, ok := r.tip(r.tref); !ok {
		r.refuse("there is no %s — hw train add %s <task> first", r.t, r.proj)
	}
	if pid := r.takePush(); pid != "" {
		r.refuse("the %s train is being pushed by pid %s — run again when it finishes", r.t, pid)
	}
	for {
		if !r.pushOnce() || r.cold || !r.drains() {
			return
		}
	}
}

// takePush takes the push lock: the pid of the live push that holds it, "" when it is ours.
func (r *trainRun) takePush() string {
	pid := r.tryTake(r.pushL)
	if pid == "" {
		r.mu.Lock()
		r.havePush = true
		r.mu.Unlock()
	}
	return pid
}

// drains is whether the push goes on: an add that arrived while the suite ran is on the train over the new base, and the adder's own
// push found this one holding the lock and left it. The check comes after release(), the adder's push attempt after its add, so no add is
// stranded. Another push already running takes them (it drains too); a --cold push (the release's suite) never drains.
func (r *trainRun) drains() bool {
	if _, ok := r.tip(r.tref); !ok || r.gv("rev-list", "--count", r.base+".."+r.tref) == "0" || r.takePush() != "" {
		return false
	}
	r.say("%s carries commits added during the suite: pushing them", r.t)
	return true
}

// pushOnce is one push under the push lock, which it releases when main has moved (and then closes what the landing merged); false
// when a hold stopped it before a suite.
func (r *trainRun) pushOnce() (landed bool) {
	r.lock()
	r.syncBase()
	r.unlock()
	c, _ := r.tip(r.tref)
	if r.gv("rev-list", "--count", r.base+".."+c) == "0" {
		os.Remove(r.failed)
		r.refuse("%s carries nothing over %s — nothing to push", r.t, r.base)
	}
	// The suite runs in the train's own detached worktree under the shared git dir: the verdict cache
	// setup/verify-for-push writes is then the checkout's, and `hw worktrees` lists it as internal, not as a stray.
	w := r.state + "/" + r.proj
	tool := w + "/setup/merge-task"
	var h, base string // base: the tree the first run verified, the retake's incremental base
	// A brief committed at dispatch moves main during a 45-minute suite almost every time: the train takes the moved main in
	// and verifies once more (the retake is incremental, under --cold too: see runSuite); a second move ends as before, and nothing lands unverified.
	// retried is the push's one extra suite run: the commit whose moved main, or whose red with every task green alone, spent it.
	var firstRed []string // the reached jobs of the red that spent it
	for retried := ""; ; {
		c = r.cut(c) // every way c changes (start, eject, retake) hands over a train tip
		if r.stopped(c) {
			r.event("push-end", "", c, "held") // a revived dead push ends here: its story and its .repush mark with it
			return false
		}
		if _, err := os.Stat(w + "/.git"); err == nil {
			res := extRun(extCall{Name: "git", Args: []string{"-C", w, "checkout", "-q", "--detach", "-f", c}, KeepErr: true})
			r.writeErr(res)
			if res.RC != 0 {
				panic(exitNow{res.RC})
			}
		} else {
			r.gx("worktree", "prune")
			r.gx("worktree", "add", "-q", "--detach", w, c)
		}
		if st, err := os.Stat(w + "/setup/verify-for-push"); err != nil || !st.Mode().IsRegular() {
			r.refuse("%s has no setup/verify-for-push, so there is no full suite to run — nothing moved", r.t)
		}
		if !isExecutable(tool) {
			r.refuse("%s has no executable setup/merge-task, which the advance of the checkout runs — nothing moved", r.t)
		}
		r.say("suite on %s at %s in %s", r.t, r.short(c), w)
		r.event("push-start", "", c)
		rc, off := r.runSuite(w, c, base)
		var red []string // the jobs that block: the suite's red ones less those green alone (quarantine, t6_train_alone.go)
		if rc != 0 && off == nil {
			all := r.redJobs(c)
			if red = r.quarantine(c, all); len(all) > 0 && len(red) == 0 {
				r.recordQuarantined(w, c, all)
				rc = 0
			}
		}
		if rc != 0 {
			r.event("push-end", "", c, "red")
			r.event("red", "", c)
			if off == nil {
				var allGreen bool
				off, allGreen = r.blame(w, c, red)
				switch {
				case !allGreen:
				case retried == "":
					retried, firstRed = c, trainJobs(off)
					r.say("every reaching task is green alone (a flake or an interaction): nobody is ejected yet, running the red job(s) on %s once more", r.short(c))
					continue
				case retried == c && !slices.ContainsFunc(trainJobs(off), func(j string) bool { return slices.Contains(firstRed, j) }):
					r.say("red twice on the tip on different jobs (first %s, then %s), green alone: a second, different red — every reaching task is ejected", strings.Join(firstRed, " "), strings.Join(trainJobs(off), " "))
				case retried == c:
					r.say("red twice on the tip, green alone: interaction — every reaching task is ejected")
				default:
					r.say("every reaching task is green alone (a flake or an interaction) and the push's one retry is spent: all of them are ejected")
				}
			}
			if !r.takeOff(c, off) {
				r.hold(c, " tree="+r.gv("rev-parse", c+"^{tree}"), fmt.Sprintf("VERIFY FAILED on %s — %s did not move", r.short(c), r.base))
			}
			if r.gv("rev-list", "--count", r.base+".."+r.tref) == "0" {
				r.refuse("VERIFY FAILED on %s and every task on %s reached a red job: all are off the train, %s did not move", r.short(c), r.t, r.base)
			}
			c, _ = r.tip(r.tref)
			r.say("verifying %s again at %s without the ejected task(s)", r.t, r.short(c))
			continue
		}
		r.event("push-end", "", c, "green")
		if retried == c {
			r.say("green on the second run of %s: the red was a flake, nobody is ejected", r.short(c))
		}
		base = r.gv("rev-parse", c+"^{tree}")
		h, _ = r.tip("refs/heads/" + r.base)
		if r.has(h, c) {
			break
		}
		r.lock()
		r.syncBase()
		r.unlock()
		// What lands is the verified commit with main taken in, never the train tip: the tip also holds every add made during the suite,
		// which no suite has run on (the drain pushes those next).
		if m := r.verifiedWithMain(c, h); m != "" {
			if paths, ok := r.docsOnlyMove(w, base, m); ok { // a brief committed at dispatch: the suite does not read it
				r.say("%s moved by lane documentation only (%s): taken in, landing without another suite", r.base, paths)
				c = m
				break
			}
		}
		moved, _ := r.tip(r.tref)
		if retried != "" {
			r.refuseHeld(c, "MAIN MOVED: %s is at %s, not in the verified %s — run hw train push %s%s again", r.base, r.short(h), r.short(c), r.proj, r.coldFlag())
		}
		retried = c
		r.say("MAIN MOVED during the suite (%s is at %s): taking it in and verifying once more", r.base, r.short(h))
		c = moved
	}
	merged := r.trainTasksOf(c) // read before the advance: once main holds the train, base..train is empty; only what lands, never an add made during the suite
	r.advance(h, c, tool)
	r.settle(c)
	r.event("land", "", c)
	if h, held := readTrainHold(r.held); held && !(r.auto && h.manual) { // a green push ends the hold, not a person's one it was not typed over
		os.Remove(r.held)
	}
	os.Remove(r.failed)
	hooks := r.co + "/setup/install/install-hooks.sh"
	if st, err := os.Stat(hooks); err == nil && st.Mode().IsRegular() {
		if extRun(extCall{Name: "bash", Args: []string{"setup/install/install-hooks.sh"}, Dir: r.co}).RC != 0 {
			r.say("WARNING: setup/install/install-hooks.sh failed after the advance — run it by hand")
		}
	}
	r.say("%s advanced %s -> %s", r.base, r.short(h), r.short(c))
	r.say("%s landed locally, not published: git push <remote> %s", r.base, r.base)
	r.release() // the landing is done; the closes below take their time and need no lock
	r.closeMerged(merged)
	return true
}

// settle restarts the train at the landed commit when the train holds nothing the landing lacks (a landing that is not the train's own
// tip: its main-merge commit differs from c with the same tree). The swap is on the tip read, so an add that arrives meanwhile stays.
func (r *trainRun) settle(c string) {
	tip, _ := r.tip(r.tref)
	if tip != "" && tip != c && r.gv("rev-parse", tip+"^{tree}") == r.gv("rev-parse", c+"^{tree}") {
		r.g("update-ref", "-m", "hw train: landed, restart", r.tref, c, tip)
	}
}

// verifiedWithMain is the verified commit c with the moved main h taken in, recorded like the train's own merge of main; "" when they conflict.
func (r *trainRun) verifiedWithMain(c, h string) string {
	res := r.g("merge-tree", "--write-tree", c, h)
	if res.RC != 0 {
		return ""
	}
	return r.gv("commit-tree", strings.SplitN(bashSub(res.Out), "\n", 2)[0], "-p", c, "-p", h, "-m", "merge(train): "+r.base+" into "+r.t)
}

// docsOnlyMove is the shared rule of merge-task and pre-push (docs_only_diff_covers): the paths when the tree the suite verified and
// the one with main taken in differ only in lane documentation the suite does not read.
func (r *trainRun) docsOnlyMove(w, verified, tip string) (string, bool) {
	const script = `cd "$1" && . "$4" && docs_only_init "$1" && docs_only_diff_covers "$2" "$3"`
	res := extRun(extCall{Name: "bash", Args: []string{"-c", script, "hw", w, verified, r.gv("rev-parse", tip+"^{tree}"), w + "/setup/hooks/suite-trigger-pattern.sh"}})
	return bashSub(res.Out), res.RC == 0
}

// redJobs are the red jobs verify-for-push left beside the tree of c (<tree>.red); none when it left no list.
func (r *trainRun) redJobs(c string) []string {
	raw, _ := os.ReadFile(r.common + "/hw-push-verified/" + r.gv("rev-parse", c+"^{tree}") + ".red")
	return strings.Fields(string(raw))
}

// blame is who a red push takes off the train before it holds it: from the red jobs that block (redJobs less the quarantined), the jobs
// each task's merge reaches (setup/verdict-incremental reach, the incremental plan's own rule), and of the tasks
// that reach one, those that turn it red alone (culprits, t6_train_alone.go). None when the red cannot be pinned on a task.
// takeOff then rebuilds the train without them, or without one that carries one, in one guarded update-ref: each is an `eject`
// event, a `hw train status` row until it is added again.
func (r *trainRun) blame(w, c string, redJobs []string) (eject []trainHit, allGreen bool) {
	if len(redJobs) == 0 || slices.Contains(redJobs, "runner") {
		return nil, false
	}
	hits, ok := r.hits(w, c, redJobs)
	if !ok {
		return nil, false
	}
	return r.culprits(hits, false)
}

// reach asks setup/verdict-incremental which jobs each task merge of c reaches, one answer per task; false in a tree with no
// planner. Four at a time (each runs gate-select, seconds), independent and read-only; answers are kept for the next ask.
func (r *trainRun) reach(w, c string) (tasks [][2]string, reach []extResult, ok bool) {
	tool := w + "/setup/verdict-incremental"
	if st, err := os.Stat(tool); err != nil || !st.Mode().IsRegular() {
		return nil, nil, false
	}
	for _, m := range r.trainTasksOf(c) {
		if _, ok := r.taskOf(m[1]); ok {
			tasks = append(tasks, m)
		}
	}
	if r.reached == nil {
		r.reached = map[string]extResult{}
	}
	reach = make([]extResult, len(tasks))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, m := range tasks {
		if known, ok := r.reached[m[0]]; ok {
			reach[i] = known
			continue
		}
		wg.Add(1)
		go func(i int, m [2]string) {
			defer wg.Done()
			sem <- struct{}{}
			reach[i] = extRun(extCall{Name: "python3", Dir: w, Args: []string{tool, "reach", w, "--base-tree", m[0] + "^1", "--tree", m[0]}})
			<-sem
		}(i, m)
	}
	wg.Wait()
	for i, m := range tasks {
		if reach[i].RC == 0 {
			r.reached[m[0]] = reach[i]
		}
	}
	return tasks, reach, true
}

// trainReachJobs reads one `reach` answer: the jobs it names, or all when that diff can have moved any job (`all <why>`).
func trainReachJobs(out string) (jobs []string, all bool) {
	if strings.HasPrefix(out, "all ") {
		return nil, true
	}
	return strings.Fields(out), false
}

// hits are the tasks of c whose diff reaches one of redJobs; false when that cannot be told or no task does.
func (r *trainRun) hits(w, c string, redJobs []string) ([]trainHit, bool) {
	tasks, reach, ok := r.reach(w, c)
	if !ok {
		return nil, false
	}
	var hits []trainHit
	for i, m := range tasks {
		if reach[i].RC != 0 {
			r.say("cannot ask which jobs %s reaches (verdict-incremental reach exit %d): holding the train", m[1], reach[i].RC)
			return nil, false
		}
		var hit []string
		reached, all := trainReachJobs(reach[i].Out)
		for _, j := range reached {
			if slices.Contains(redJobs, j) {
				hit = append(hit, j)
			}
		}
		if all {
			hit = redJobs
		}
		if len(hit) > 0 {
			task, _ := r.taskOf(m[1])
			hits = append(hits, trainHit{merge: m[0], label: m[1], task: task, sha: r.gv("rev-parse", m[0]+"^2"), jobs: hit})
		}
	}
	if len(hits) == 0 {
		r.say("no task on %s reaches the red jobs (%s): a flake or the base's own red, so nothing is taken off", r.t, strings.Join(redJobs, " "))
		return nil, false
	}
	return hits, true
}

// takeOff rebuilds the train without the ejected tasks (and those that carry one); false, with nothing moved, when it cannot.
func (r *trainRun) takeOff(c string, ejected []trainHit) (moved bool) {
	off := map[string]bool{} // merge commits taken off
	for i, h := range ejected {
		off[h.merge] = true
		ejected[i].excl = r.gv("rev-parse", h.merge+"^1")
	}
	if len(ejected) == 0 {
		r.say("the red jobs that tasks on %s reach are the base's own red: nothing is taken off", r.t)
		return false
	}
	if pid := r.tryTake(r.lockDir); pid != "" { // a live add holds the train: do not wait behind it, hold as a red push without eject does
		r.say("the %s train is being changed by pid %s: cannot take the red task(s) off, holding the train", r.t, pid)
		return false
	}
	defer func() { // deferred before the unlock, so it runs after it: telling an executor takes a while
		if moved {
			r.sayEjected(ejected)
		}
	}()
	r.locked()
	defer r.unlock()
	old, _ := r.tip(r.tref)
	nw, _ := r.tip("refs/heads/" + r.base)
	all := r.trainTasksOf(old)
	for i := len(all) - 1; i >= 0; i-- { // oldest first; an add that came during the suite stays
		m := all[i]
		task, ok := r.taskOf(m[1])
		if !ok || off[m[0]] {
			continue
		}
		theirs := r.gv("rev-parse", m[0]+"^2")
		carries := ""
		for _, e := range ejected {
			if r.carries(e.sha, theirs, e.excl) != "" {
				carries = e.task
				break
			}
		}
		if carries != "" {
			ejected = append(ejected, trainHit{merge: m[0], task: task, sha: theirs, excl: r.gv("rev-parse", m[0]+"^1"), jobs: []string{"carries:" + carries}})
			continue
		}
		next, files, _ := r.mergeCommit(nw, theirs, m[1])
		if next == "" {
			r.say("%s does not merge without the ejected task(s) (%s): holding the train", m[1], strings.Join(files, " "))
			return false
		}
		nw = next
	}
	r.gx("update-ref", "-m", "hw train: eject", r.tref, nw, old)
	for _, e := range ejected {
		r.event("eject", e.task, e.sha, strings.Join(e.jobs, ","), e.excl)
	}
	return true
}

// ejectedRows are the tasks ejected and not added since, read from the events file: `<time> <task> <sha> <jobs> <excl> <told>`,
// oldest first; excl is carries' exclusion (a row written before it was recorded falls back to the train); told is set when a
// `told` event says its executor was given the red.
func (r *trainRun) ejectedRows() [][6]string {
	b, _ := os.ReadFile(r.events)
	var order []string
	rows := map[string][6]string{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		switch {
		case (len(f) == 5 || len(f) == 6) && f[1] == "eject":
			if _, seen := rows[f[2]]; !seen {
				order = append(order, f[2])
			}
			excl := r.tref
			if len(f) == 6 {
				excl = f[5]
			}
			rows[f[2]] = [6]string{f[0], f[2], f[3], f[4], excl}
		case len(f) == 4 && f[1] == "told":
			if row, ok := rows[f[2]]; ok {
				row[5] = "told"
				rows[f[2]] = row
			}
		case len(f) >= 3 && f[1] == "add":
			delete(rows, f[2])
		}
	}
	var out [][6]string
	for _, t := range order {
		if row, ok := rows[t]; ok {
			out = append(out, row)
			delete(rows, t)
		}
	}
	return out
}

// taskOf is the task a train merge's label names (`task/<t>` → `<t>`); false for the base taken in ("main into train-<lane>").
func (r *trainRun) taskOf(label string) (string, bool) {
	pre := strings.TrimSuffix(r.c.t.get(r.proj, "branch"), "{task}")
	if pre == "" {
		return "", false
	}
	return strings.CutPrefix(label, pre)
}

// closeMerged is what `hw done` does for every task the landed train merged and for each of its reviews still open: the pane
// of a build dispatched --keep-pane outlives its merge otherwise. It reuses `hw done` itself; a close that fails is a warning
// naming the command to run, never a failed train (main has already moved).
func (r *trainRun) closeMerged(merged [][2]string) {
	var tasks []string
	for _, m := range merged {
		if task, ok := r.taskOf(m[1]); ok {
			tasks = append(tasks, task)
		}
	}
	if len(tasks) == 0 {
		return
	}
	d := r.newDoneRun()
	for _, task := range tasks {
		r.closeOpen(d, task)
		for _, rv := range r.reviewsOf(task) {
			r.closeOpen(d, rv)
		}
	}
	// after the closes, so what one of them owes about a landed task goes with it: bin/ledger `landed` drops the `task:<name>` lines
	if isDir(r.c.brain+"/"+r.proj) && isExecutable(d.binDir+"/ledger") {
		d.ledgerCall(r.proj, append([]string{"landed"}, tasks...)...)
	}
}

var trainReviewSHA = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// reviewsOf are the review runs of a build and of its fix rounds that have a run record in the lane's work root (reviewNamePrefixes).
func (r *trainRun) reviewsOf(task string) []string {
	var out []string
	for _, p := range reviewNamePrefixes(task) {
		for _, w := range reapApplyGlob(r.c.lanePath(r.proj, "worktree", p+"*")) {
			name := w[strings.LastIndexByte(w, '/')+1:]
			if trainReviewSHA.MatchString(strings.TrimPrefix(name, p)) && isDir(w+"/.hw") {
				out = append(out, name)
			}
		}
	}
	return out
}

// closeOpen runs `hw done <lane> <task>` unless that run is already closed, and prints one line for it.
func (r *trainRun) closeOpen(d *doneRun, task string) {
	wt := r.c.lanePath(r.proj, "worktree", task)
	if d.alreadyClosed(d.newestRundir(r.proj, task), wt) {
		return
	}
	cmd := exec.Command(d.binDir+"/hw", "done", r.proj, task)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.say("WARNING: could not close %s:%s (%v) — run: hw done %s %s", r.proj, task, err, r.proj, task)
		return
	}
	r.say("closed %s:%s (hw done)", r.proj, task)
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "ledger: acted: ") {
			r.printf("%s\n", l)
		}
	}
}

func (r *trainRun) coldFlag() string {
	if r.cold {
		return " --cold"
	}
	return ""
}

// trainMaxChain is the train's hop cap on incremental verdicts (HW_VERDICT_MAX_CHAIN, 3 elsewhere): each push stands on the one before
// it and runs only what its own diff reaches; every cold full suite (the cut, setup/idle-cold) restarts the chain.
const trainMaxChain = "50"

// runSuite is `(cd "$W" && HW_VERDICT_MAX_CHAIN=<trainMaxChain> setup/heavy --tag <lane>-train -- bash setup/verify-for-push)`, or with --cold `HW_TEST_NO_CACHE=1 ... verify-for-push --full`, the
// one verdict setup/release/cut accepts: the train's tree becomes main's tip, so the cut finds it and pays no second suite. The retake after main moved
// drops --full: still cold, but incremental off the first run's record, pinned to it with HW_VERDICT_BASE_TREE (the nearest record may be a cache-on one the cut refuses): one hop, which the cut accepts, 1404c. Streamed, the suite takes
// minutes. It holds a heavy slot like every other suite (queueing, WAITING lines in the train log, the cold-gate wait, which detects the cold gate by
// what it runs); a train already inside a slot (HW_HEAVY_RUNNING) does not queue behind itself, as setup/merge-task does.
// A warm push also runs first the jobs its tasks reach and stops at the first red it can pin on a task (watchSuite, t6_train_stop.go): early is
// who to take off then, nil when the run reached its end unpinned. The --cold suite is the release's and does neither.
func (r *trainRun) runSuite(w, c, base string) (rc int, early []trainHit) {
	args, env := []string{"bash", "setup/verify-for-push"}, []string{"HW_TRAIN_CHECKOUT=" + r.co, "HW_TRAIN_BASE=" + r.base}
	if r.cold {
		env = append(env, "HW_TEST_NO_CACHE=1")
		if base == "" {
			args = append(args, "--full")
		} else {
			env = append(env, "HW_VERDICT_BASE_TREE="+base)
		}
	} else {
		env = append(env, "HW_VERDICT_MAX_CHAIN="+trainMaxChain)
	}
	args = r.underHeavy(w, args)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = w
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = r.out, r.err, r.stdin
	if r.cold {
		return exitStatus(r.runStartedSuite(cmd)), nil
	}
	return r.watchSuite(cmd, w, c)
}

// underHeavy is args run through w's setup/heavy, unless this process already holds a slot or w has none.
func (r *trainRun) underHeavy(w string, args []string) []string {
	if heavy := w + "/setup/heavy"; os.Getenv("HW_HEAVY_RUNNING") != "1" && isExecutable(heavy) {
		return append([]string{heavy, "--tag", r.proj + "-train", "--"}, args...)
	}
	return args
}
