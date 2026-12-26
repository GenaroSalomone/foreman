package main

// Whose a red job is. The suite says a job is red on base + one task; this runs the red jobs again alone on that same tree, and the
// ones still red on the base alone.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"hwcore/internal/proc"
	"hwcore/internal/verdict"
)

const trainGoJob = "go-test-core.sh:"

// trainHit is a task on the train and, once judged, what it goes back with.
type trainHit struct {
	label, task, sha string
	merge            string   // the train's merge of it
	jobs             []string // the red jobs that are its own
	log              string   // their rerun's log
}

// trainAlone is one rerun: jobs on the tree of commit. why, when set, says it gave no verdict.
type trainAlone struct {
	commit, dir, log, why string
	jobs, red             []string
}

// judge is which of the jobs red in c (base plus task) are the task's own, with the log of their rerun. One green alone on the same tree
// is the load's, not a defect: it goes to the runner's flaky ledger (flakyLedger). One red on the base alone too is the base's own,
// whoever broke it: it is said, and it holds nobody. The --cold suite is the release's and is not judged: it blocks on every red.
func (r *trainRun) judge(task, c string, red []string) (mine []string, log string) {
	r.say("running the red job(s) %s alone on %s, the tree the pool turned them red on", strings.Join(red, " "), r.short(c))
	run := r.runAlone("task", c, red)
	if run.why != "" {
		r.say("could not run them alone (%s): they block", run.why)
		return red, ""
	}
	var green []string
	for _, j := range red {
		if slices.Contains(run.jobs, j) && !slices.Contains(run.red, j) {
			green = append(green, j)
		} else {
			mine = append(mine, j)
		}
	}
	r.quarantine(c, green)
	if len(mine) == 0 {
		return nil, ""
	}
	b, _ := r.tip("refs/heads/" + r.base)
	onBase := r.runAlone("base", b, mine)
	if onBase.why != "" {
		r.say("could not run the red jobs on %s alone (%s)", r.base, onBase.why)
	}
	if len(onBase.red) > 0 {
		r.say("BASE RED %s: red on %s without %s, so it is not the task's and does not hold it", strings.Join(onBase.red, " "), r.base, task)
		mine = slices.DeleteFunc(mine, func(j string) bool { return slices.Contains(onBase.red, j) })
	}
	if len(mine) == 0 {
		return nil, ""
	}
	// by task: the next rerun writes over the shared name while the executor still reads this one
	log = r.state + "/" + r.proj + "-eject-" + task + ".log"
	if os.Rename(run.log, log) != nil {
		log = run.log
	}
	r.say("%s: red alone (%s) — log %s", task, strings.Join(mine, " "), log)
	return mine, log
}

// quarantine records the jobs red in the pool and green alone.
func (r *trainRun) quarantine(c string, green []string) {
	if len(green) == 0 {
		return
	}
	ledger := r.flakyLedger()
	var rows strings.Builder
	if st, err := os.Stat(ledger); err != nil || st.Size() == 0 {
		rows.WriteString("date\tcommit\tsubject\tfirst_failing_line\n") // setup/test-hw's header (_judge_retry)
	}
	for _, j := range green {
		fmt.Fprintf(&rows, "%s\t%s\t%s\ttrain: red in the pool at %s, green alone on the same tree — quarantined, the push went on\n", time.Now().UTC().Format(time.RFC3339), c[:min(12, len(c))], j, c)
	}
	os.MkdirAll(filepath.Dir(ledger), 0o777)
	if !reapApplyAppend(ledger, rows.String()) {
		r.say("WARNING: could not write the flaky ledger %s", ledger)
	}
	r.event("quarantine", "", c, green...)
	r.say("QUARANTINED %s: red in the pool, green alone — not a defect of the train, it blocks nothing (ledger %s; the cold release suite still runs it)", strings.Join(green, " "), ledger)
}

// flakyLedger is setup/test-hw's own flaky ledger (_flaky_ledger): its record of a red that passes alone, kept outside every
// checkout so a row never dirties the tree a gate verifies or the release cuts.
func (r *trainRun) flakyLedger() string {
	if p := r.getenv("HW_TEST_FLAKY_LEDGER"); p != "" {
		return p
	}
	cache := orDefaultStr(r.getenv("XDG_CACHE_HOME"), r.getenv("HOME")+"/.cache")
	return filepath.Join(cache, fmt.Sprintf("hw-test-%d", os.Getuid()), "flaky-ledger.v1")
}

// runAlone runs jobs on the tree of commit in a detached worktree of its own. It is a full-gate runner, which waits for the machine's
// full-suite turn and a heavy slot; the suite it follows has let go of both.
func (r *trainRun) runAlone(name, commit string, jobs []string) *trainAlone {
	r.g("worktree", "prune") // a killed push leaves them behind
	run := &trainAlone{commit: commit, jobs: jobs, dir: r.state + "/" + r.proj + "-alone-" + name}
	run.log = run.dir + ".log"
	if cmd := r.aloneCmd(run); cmd != nil {
		run.red, run.why = r.trainRunJobs(cmd, run)
	}
	r.g("worktree", "remove", "--force", run.dir)
	return run
}

// aloneCmd narrows run.jobs to the ones its tree has (one another task adds is not red here), checks the tree out and builds
// `setup/test-hw` for them; nil when there is nothing to run, with run.why saying so when that is not a green.
func (r *trainRun) aloneCmd(run *trainAlone) *exec.Cmd {
	present, runner := map[string]bool{}, false
	for _, f := range strings.Split(r.gv("ls-tree", "-r", "--name-only", run.commit), "\n") {
		present[basename(f)] = true
		runner = runner || f == "setup/test-hw"
	}
	if !runner {
		run.why = "its tree has no setup/test-hw"
		return nil
	}
	var want []string
	partition := false
	for _, j := range run.jobs {
		if strings.HasPrefix(j, trainGoJob) {
			partition = true
		} else if !present[j] {
			continue
		}
		want = append(want, j)
	}
	if run.jobs = want; len(want) == 0 {
		return nil
	}
	r.g("worktree", "remove", "--force", run.dir)
	if res := r.g("worktree", "add", "-q", "--detach", run.dir, run.commit); res.RC != 0 {
		run.why = "git worktree add failed: " + bashSub(res.Err)
		return nil
	}
	list := strings.Join(want, "\n") + "\n"
	if !partition {
		list += trainGoJob + "-\n" // with no partition line the runner queues the whole in-process suite
	}
	only, results := run.dir+".only", run.dir+".results"
	os.Remove(results)
	if err := os.WriteFile(only, []byte(list), 0o666); err != nil {
		run.why = err.Error()
		return nil
	}
	args := r.underHeavy(run.dir, []string{"bash", "setup/test-hw", "--keep-going"})
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = run.dir
	cmd.Env = append(os.Environ(), "HW_TRAIN_CHECKOUT="+r.co, "HW_TRAIN_BASE="+r.base, "HW_TEST_GATE=full",
		"HW_TEST_ONLY="+only, "HW_TEST_RESULTS="+results, "HW_TEST_TREE="+r.gv("rev-parse", run.commit+"^{tree}"))
	return cmd
}

// trainRunJobs runs cmd into run.log and reads the runner's per-job results: the red ones of run.jobs, or why there is no verdict.
func (r *trainRun) trainRunJobs(cmd *exec.Cmd, run *trainAlone) (red []string, why string) {
	log, err := os.Create(run.log)
	if err != nil {
		return nil, err.Error()
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	rc := proc.ExitStatus(r.runStartedSuite(cmd))
	if rc == 0 {
		return nil, ""
	}
	raw, _ := os.ReadFile(run.dir + ".results")
	rows := map[string]string{}
	for _, l := range strings.Split(string(raw), "\n") {
		if f := strings.SplitN(l, "\t", 4); len(f) >= 3 {
			rows[f[0]] = f[2]
		}
	}
	for _, j := range run.jobs {
		v, ok := rows[j]
		if !ok || rows["runner"] == "red" {
			return nil, fmt.Sprintf("the runner exited %d with no verdict for %s, log %s", rc, j, run.log)
		}
		if v == "red" {
			red = append(red, j)
		}
	}
	return red, ""
}

// recordExcused leaves the tree of c the verdict the push hook reads, which the red suite did not: verify-for-push caches only a green
// one, so a push landed on excused reds alone would move main and then have every remote's hook refuse it. The headline names the jobs, not a green
// suite, and cold=0 keeps the release cut (the cold suite) from taking it for a clean one. A verdict that cannot be written holds the train with main where it was.
func (r *trainRun) recordExcused(w, c string, jobs []string) {
	headline := fmt.Sprintf("0 tests passed  (TRACKED only — QUARANTINED %s: red in the pool, green alone on the same tree or red on %s too)", strings.Join(jobs, " "), r.base)
	host, _ := os.Hostname()
	err := verdict.Store{Common: r.common}.Write(verdict.New("commit", c, "tree", r.gv("rev-parse", c+"^{tree}"), "gate", "full",
		"verified_at", t3IsoNow(), "elapsed_seconds", "0", "headline", headline, "host", host, "impl", "go", "cold", "0"))
	if err != nil {
		fmt.Fprintln(r.Err, err)
		r.refuseHeld(c, "could not record the verdict of the quarantined %s — %s did not move", r.short(c), r.base)
	}
}
