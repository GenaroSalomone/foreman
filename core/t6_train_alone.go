package main

// Which of the tasks that reach a red job a red push really ejects. Reach is static (the job could move); this runs the
// red jobs again on base + each of those tasks alone, and on the base alone.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const trainGoJob = "go-test-core.sh:"

// trainHit is a train task whose diff reaches a red job.
type trainHit struct {
	merge, label, task, sha string
	excl                    string // the first parent of merge: what the train held before the task came in (carries' exclusion)
	jobs                    []string
	log                     string // the rerun's log, set only when the task was measured red on base + this task alone
}

// trainAlone is one rerun: jobs on the tree of commit. why, when set, says it gave no verdict.
type trainAlone struct {
	commit, dir, log, why string
	jobs, red             []string
}

// trainJobs is the red jobs the hits reach, each once.
func trainJobs(hits []trainHit) (jobs []string) {
	for _, h := range hits {
		for _, j := range h.jobs {
			if !slices.Contains(jobs, j) {
				jobs = append(jobs, j)
			}
		}
	}
	return jobs
}

// quarantine re-runs the jobs red in the train's pool alone on the same tree c and returns the ones still red, which block as before.
// One green alone is the load's, not a defect: it is written to the runner's flaky ledger (flakyLedger) and blocks nothing.
// Never under --cold: the release's suite blocks on every red, so a real defect a quarantine let land is caught before it ships.
func (r *trainRun) quarantine(c string, red []string) []string {
	if r.cold || len(red) == 0 || slices.Contains(red, "runner") {
		return red
	}
	run := &trainAlone{commit: c, jobs: red}
	r.say("running the red job(s) %s alone on %s, the tree the pool turned them red on", strings.Join(red, " "), r.short(c))
	r.runAlone([]*trainAlone{run}, false)
	if run.why != "" {
		r.say("could not run them alone (%s): they block", run.why)
		return red
	}
	var still, green []string
	for _, j := range red {
		if slices.Contains(run.jobs, j) && !slices.Contains(run.red, j) {
			green = append(green, j)
		} else {
			still = append(still, j)
		}
	}
	if len(green) == 0 {
		return red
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
	return still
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

// culprits is the subset of hits to eject: the tasks red alone (or that could not be run alone). When every one is green
// alone (an interaction or a flake) it is all of them and allGreen is true: the push reruns the tip once before it believes
// that (pushOnce). A job red on the base alone is nobody's.
func (r *trainRun) culprits(hits []trainHit, beside bool) (eject []trainHit, allGreen bool) {
	base, _ := r.tip("refs/heads/" + r.base)
	union := trainJobs(hits)
	runs := []*trainAlone{{commit: base, jobs: union}}
	for _, h := range hits {
		commit, files, _ := r.mergeCommit(base, h.sha, h.label)
		run := &trainAlone{commit: commit, jobs: h.jobs}
		if commit == "" {
			run.why = "it does not merge onto " + r.base + " without the others: " + strings.Join(files, " ")
		}
		runs = append(runs, run)
	}
	r.say("running the red job(s) %s on %s alone and with each of %d reaching task(s)", strings.Join(union, " "), r.base, len(hits))
	r.runAlone(runs, beside)

	baseRed := runs[0].red
	if runs[0].why != "" {
		r.say("could not run the red jobs on %s alone (%s)", r.base, runs[0].why)
	}
	if len(baseRed) > 0 {
		r.say("%s is red on %s without any task: no task is ejected for it", strings.Join(baseRed, " "), r.base)
	}
	isBaseRed := func(j string) bool { return slices.Contains(baseRed, j) }
	var out, green []trainHit
	for i, h := range hits {
		run := runs[i+1]
		h.jobs = slices.DeleteFunc(slices.Clone(h.jobs), isBaseRed)
		if len(h.jobs) == 0 {
			r.say("%s: base red: not judged", h.task)
			continue
		}
		if run.why != "" {
			r.say("%s: could not run alone (%s), so it counts as red alone", h.task, run.why)
			out = append(out, h)
			continue
		}
		red := slices.DeleteFunc(run.red, isBaseRed)
		if len(red) == 0 {
			r.say("%s: green alone (%s)", h.task, strings.Join(h.jobs, " "))
			green = append(green, h)
			continue
		}
		h.jobs, h.log = red, run.log
		// by task: the next push's reruns write over the numbered name while the executor still reads this one
		if kept := r.state + "/" + r.proj + "-eject-" + h.task + ".log"; os.Rename(run.log, kept) == nil {
			h.log = kept
		}
		r.say("%s: red alone (%s) — log %s", h.task, strings.Join(red, " "), h.log)
		out = append(out, h)
	}
	if len(out) == 0 && len(green) > 0 {
		if n := len(hits) - len(green); n > 0 { // nothing is red alone, so the rest are base red
			r.say("%d reaching task(s) green alone (an interaction or a flake) and ejected, %d base red and not judged", len(green), n)
			return green, false
		}
		return green, true
	}
	return out, false
}

// runAlone fills each run's red, one run after another: each is a full-gate runner, which waits for the machine's full-suite
// turn and a heavy slot (beside: the suite being judged is still running and holds both; else it has exited). One detached worktree per tree with something to run.
func (r *trainRun) runAlone(runs []*trainAlone, beside bool) {
	r.g("worktree", "prune") // a killed push leaves them behind
	for i, run := range runs {
		if run.why != "" {
			continue
		}
		run.dir = fmt.Sprintf("%s/%s-alone-%d", r.state, r.proj, i)
		run.log = run.dir + ".log"
		if cmd := r.aloneCmd(run, beside); cmd != nil {
			run.red, run.why = r.trainRunJobs(cmd, run)
		}
		r.g("worktree", "remove", "--force", run.dir)
	}
}

// aloneCmd narrows run.jobs to the ones its tree has (one another task adds is not red here), checks the tree out and builds
// `setup/test-hw` for them; nil when there is nothing to run, with run.why saying so when that is not a green.
func (r *trainRun) aloneCmd(run *trainAlone, beside bool) *exec.Cmd {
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
	args := []string{"bash", "setup/test-hw", "--keep-going"}
	if !beside {
		args = r.underHeavy(run.dir, args)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = run.dir
	cmd.Env = append(os.Environ(), "HW_TRAIN_CHECKOUT="+r.co, "HW_TRAIN_BASE="+r.base, "HW_TEST_GATE=full",
		"HW_TEST_ONLY="+only, "HW_TEST_RESULTS="+results, "HW_TEST_TREE="+r.gv("rev-parse", run.commit+"^{tree}"))
	if beside {
		// the suite being judged still holds the machine's full-suite turn, a heavy slot and maybe every suite slot: waiting for any is a
		// deadlock, so this narrow run rides beside it (the job pool still caps what runs at once)
		cmd.Env = append(cmd.Env, "HW_HEAVY_RUNNING=1", "TEST_HW_SUITE_QUEUE=off", "HW_SUITE_GATE_WAIT_MS=0")
	}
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
	rc := exitStatus(r.runStartedSuite(cmd))
	if rc == 0 {
		return nil, ""
	}
	raw, _ := os.ReadFile(run.dir + ".results")
	rows := map[string]string{}
	for _, l := range strings.Split(string(raw), "\n") {
		if f := strings.Split(l, "\t"); len(f) == 3 {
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

// recordQuarantined leaves the tree of c the verdict setup/hooks/pre-push reads, which the red suite did not: verify-for-push caches only a green
// one, so a push landed on a quarantine alone would move main and then have every remote's hook refuse it. The headline says the jobs were
// quarantined, not that the suite was green, and `quarantined` records cold=0, so the release cut (the cold suite) never takes it for a clean one. A verdict that cannot be written holds the train with main where it was.
func (r *trainRun) recordQuarantined(w, c string, jobs []string) {
	headline := fmt.Sprintf("0 tests passed  (TRACKED only — QUARANTINED %s: red in the pool, green alone on the same tree)", strings.Join(jobs, " "))
	res := extRun(extCall{Name: "bash", Dir: w, KeepErr: true, Args: []string{"setup/verify-for-push", "--write-verdict", c, r.gv("rev-parse", c+"^{tree}"), "0", headline, "quarantined"}})
	r.writeErr(res)
	if res.RC != 0 {
		r.refuseHeld(c, "could not record the verdict of the quarantined %s — %s did not move", r.short(c), r.base)
	}
}
