package suite

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"hwcore/internal/lanes"
	"hwcore/internal/machine"
)

// Options is what `foreman-dev run` was asked.
type Options struct {
	Root      string
	Shadow    bool // beside the old runner: every record is written apart
	KeepGoing bool
	Out, Err  io.Writer
	Stop      chan os.Signal // buffered; the runner itself sends nil-free signals on it to stop a run
	Self      string         // the program a Go partition runs as `<self> go <token>`; "" is this one

	Only []string                   // with Done: run these subjects alone and record nothing; a commit's check
	Done func(name string, ran Ran) // set it to narrow to Only; each result, a red one runs once more and its second answer replaces the first
}

const retryMax = 3

// redStop is what the runner sends on Stop when a red ends the run.
const redStop = syscall.Signal(0)

// outcome is what one run of a job concluded.
type outcome struct {
	why   string // "": green; else the reason a retry would name (red, cut, budget) or "hard"
	code  int
	line  string // the job in the final list of reds
	said  string // the `not ok` block
	quiet bool   // the output of this run is not shown: the retry is the run that counts
}

type job struct {
	Planned
	i          int // its place in print order
	ran        Ran
	turn       Ran // its first run, the one the timings describe
	out        outcome
	seen       bool   // it has a result
	ranIt      bool   // it started
	timedRetry bool   // it passed on retry after a timeout
	prior      string // a replayed green's earlier seconds
	key        string // where the verdict cache stores its green
}

type run struct {
	Options
	Plan
	jobs      []*job
	root      string
	setup     string
	dir       string // the run's temporary directory
	env       []string
	host      *machine.Host
	sched     Sched
	fast      bool
	retryOn   bool
	next      int // the first job not yet printed
	retry     []*job
	stopped   int // the exit of a run a red ended
	tally     int
	untracked []string
	unknown   []string
	tracked   int
	flakes    []string
	began     time.Time
	guard     func() string   // the guard's home, asked once
	manifest  func() tracking // what git holds, asked once
	bin       string          // the core test binary this run compiles once; "" compiles none

	tree     string   // the checkout a red run's greens are kept under
	replays  int      // jobs replayed from a red run
	stored   []string // the verdict keys this run wrote
	fastLine string   // the headline a fast verdict records
}

func (r *run) getenv(k string) string {
	for i := len(r.env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(r.env[i], k+"="); ok {
			return v
		}
	}
	return ""
}

func (r *run) set(k, v string)           { r.env = append(r.env, k+"="+v) }
func (r *run) sayf(f string, a ...any)   { fmt.Fprintf(r.Err, f, a...) }
func (r *run) printf(f string, a ...any) { fmt.Fprintf(r.Out, f, a...) }
func on(v string) bool                   { return v == "1" || v == "yes" || v == "true" }
func (r *run) sub(rel string) string     { return filepath.Join(r.setup, rel) }
func (r *run) has(rel string) bool {
	_, err := os.Stat(r.sub(rel))
	return err == nil
}

// tool runs a program of the tree under the run's environment and returns its stdout, without the last newline.
func (r *run) tool(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir, c.Env, c.Stderr = r.root, r.env, r.Err
	out, err := c.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

// Run is one gate: list, replay, run, retry once, report and record. It returns the exit code.
func Run(o Options) int {
	root, _ := filepath.Abs(cmp.Or(o.Root, "."))
	if o.Done != nil {
		return only(o, root)
	}
	r := &run{Options: o, root: root, setup: filepath.Join(root, "setup")}
	for _, kv := range os.Environ() { // git's ambient environment answers for another repository, here and in every child
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_") {
			os.Unsetenv(k)
		}
	}
	r.env = os.Environ()
	plan, err := Make(root, os.Getenv)
	r.Plan = plan
	for _, n := range plan.Notes {
		r.sayf("runner: %s\n", n)
	}
	if err != nil {
		r.sayf("not ok - runner: %v\n", err)
		var refusal Refusal
		if errors.As(err, &refusal) {
			return refusal.Code
		}
		return 1
	}
	r.guard = sync.OnceValue(r.guardHome)
	r.manifest = sync.OnceValue(r.readTracking)
	r.fast = r.getenv("HW_TEST_GATE") == "fast"
	r.KeepGoing = r.KeepGoing || on(r.getenv("HW_TEST_KEEP_GOING"))
	r.retryOn = !on(r.getenv("HW_TEST_NO_RETRY"))
	for i, p := range plan.Jobs {
		r.jobs = append(r.jobs, &job{Planned: p, i: i})
	}
	if err := r.prepare(); err != nil {
		r.sayf("not ok - runner: %v\n", err)
		return 1
	}
	defer removeTree(r.dir)
	release, sig := r.turn()
	if sig != nil {
		return r.signalled(sig)
	}
	defer release()
	rec := r.open()
	code := r.gate()
	return rec.close(code)
}

// only is the commit's small private pool: under each subject's ceiling, until Stop, without taking machine workers.
// The caller's environment is left as it is, and no suite verdict is recorded.
func only(o Options, root string) int {
	r := &run{Options: o, root: root, setup: filepath.Join(root, "setup"), env: noGit()}
	r.host = machine.New(os.Getenv)
	r.host.Err = r.Err
	if len(o.Only) == 0 {
		r.sayf("not ok - runner: asked to run a list of subjects, and the list is empty\n")
		return 1
	}
	var err error
	if r.Budgets, err = LoadBudgets(r.sub("suite-data/test-budgets.json")); err == nil {
		r.dir, err = os.MkdirTemp("", "hw-test-jobs.")
	}
	if err != nil {
		r.sayf("not ok - runner: %v\n", err)
		return 1
	}
	defer removeTree(r.dir)
	merged := func(prefix string, i int) Child {
		c := r.tmped(r.child(i), prefix, i)
		c.Merge = true // the first not-ok line is read from one output, wherever the subject says it
		c.Argv = append([]string{"nice", "-n", "10"}, c.Argv...)
		return c
	}
	var children []Child
	for i, name := range o.Only {
		r.jobs = append(r.jobs, &job{Planned: Planned{Job: Job{Kind: Subject, Name: name}, Path: r.sub("tests/" + name)}, i: i})
		children = append(children, merged("t", i))
	}
	var started bool
	s := Sched{Host: r.host, Jobs: 4, Base: r.dir + "/run", started: &started}
	var red []int
	sig, err := s.Run(children, func(i int, ran Ran) {
		if !ran.Started {
			if detail, err := os.ReadFile(ran.Err); err == nil {
				r.sayf("runner: could not start %s: %s", o.Only[i], detail)
			}
		} else if ran.Code != 0 && !ran.Cut {
			red = append(red, i)
		}
		o.Done(o.Only[i], ran)
	}, o.Stop)
	for _, i := range red { // retry one at a time in this commit's pool
		if sig != nil || err != nil {
			break
		}
		s.Base = r.dir + "/again" + strconv.Itoa(i)
		sig, err = s.Run([]Child{merged("r", i)}, func(_ int, ran Ran) {
			if ran.Started && !ran.Cut {
				o.Done(o.Only[i], ran)
			}
		}, o.Stop)
	}
	switch n, _ := sig.(syscall.Signal); {
	case err != nil:
		r.sayf("not ok - runner: %v\n", err)
		return 1
	case !started && (sig == nil || n == syscall.SIGALRM):
		r.sayf("not ok - runner: no touched subject could start\n")
		return 1
	case sig != nil:
		return 128 + int(n)
	}
	return 0
}

// prepare makes the run's directory and the environment every job inherits.
func (r *run) prepare() error {
	r.host = machine.New(os.Getenv)
	r.host.Err = r.Err
	c := Cache{Env: r.getenv, Err: r.Err, Now: r.host.Now}
	if r.getenv("HW_TEST_TMPROOT") == "" {
		if root := c.tmpRoot(); makeCacheRoot(root) {
			if real := realDir(root); real != "" {
				r.set("HW_TEST_TMPROOT", real)
			}
		}
	}
	base := cmp.Or(r.getenv("TMPDIR"), "/tmp")
	if root := r.getenv("HW_TEST_TMPROOT"); root != "" && runtime.GOOS == "darwin" && strings.Contains(base, "/var/folders/") {
		base = root // dirhelper cleans /var/folders while a long run is in it
	}
	var err error
	if r.dir, err = os.MkdirTemp(base, "hw-test-jobs."); err != nil {
		return err
	}
	if r.getenv("GOCACHE") == "" {
		r.set("GOCACHE", c.Default())
	}
	r.sweep(c)
	if r.Shadow && r.cacheable() { // its own store: it writes, clears and replays nothing the old runner reads
		if d, err := r.cacheTool("dir"); err == nil && d != "off" {
			r.set("HW_VERDICT_CACHE", r.apart(d))
		}
	}
	return nil
}

// pool is the machine's, nil in a nested run or with no work directory to hold it.
func (r *run) pool() *machine.Pool {
	if r.getenv("TEST_HW_NESTED") != "" {
		return nil
	}
	work := r.work()
	if work == "" {
		r.sayf("runner: no WORK and no `work` in %s — this run takes NO machine worker slots, so it is not coordinated with other suites\n", filepath.Join(r.root, "projects.json"))
		return nil
	}
	return &machine.Pool{Host: r.host, Dir: work + "/.locks/suite-pool", Size: machine.PoolSize(r.getenv, r.host.Read().CPUs), Start: machine.ProcStart}
}

// work is the machine's work directory: $WORK, else projects.json's.
func (r *run) work() string {
	if w := r.getenv("WORK"); w != "" {
		return w
	}
	var p struct{ Work, Root string }
	b, _ := os.ReadFile(filepath.Join(r.root, "projects.json"))
	json.Unmarshal(b, &p)
	if p.Work == "" && p.Root != "" {
		p.Work = p.Root + "/work"
	}
	return lanes.ExpandHome(p.Work, r.getenv("HOME"))
}

// child is how job i runs.
func (r *run) child(i int) Child {
	j := r.jobs[i]
	c := Child{Argv: []string{"bash", j.Path}, Env: r.env, Dir: r.root, Exclusive: j.Exclusive}
	switch j.Kind {
	case Subject:
		c.Cap = r.ceiling(j.Name)
	case GoTest:
		g := GoChild(r.self(), r.root, r.bin, j.Arg, r.env)
		c.Argv, c.Env = g.Argv, g.Env
	default:
		switch j.Kind {
		case GuardNode:
			c.Argv[0] = "node"
		case GuardMutate:
			c.Argv = []string{r.self(), j.Name}
		}
		own := fmt.Sprintf("%s/artifacts.%d", r.dir, i)
		os.MkdirAll(own, 0o700)
		c.Env = append(slices.Clone(r.env), "HW_ARTIFACTS="+own)
		if h := r.guard(); h != "" {
			c.Env = append(c.Env, "HOME="+h)
		}
	}
	return c
}

func (r *run) self() string {
	if r.Self != "" {
		return r.Self
	}
	self, _ := os.Executable()
	return self
}

// tmped gives c a TMPDIR no longer than the old runner's, <dir>/t<i>: a unix socket path under it holds 103 characters.
func (r *run) tmped(c Child, prefix string, i int) Child {
	c.Tmp = fmt.Sprintf("%s/%s%d", r.dir, prefix, i)
	os.MkdirAll(c.Tmp, 0o700)
	return c
}

// prepared is the one compilation of the core test binary, for the partitions about to run. A build that fails is left to
// them: each compiles for itself and reds with the reason. Coverage is not instrumented by -c.
func (r *run) prepared() *Child {
	if r.getenv("HW_GO_TEST_COVERDIR") != "" || !slices.ContainsFunc(r.jobs, func(j *job) bool { return !j.seen && j.Kind == GoTest }) {
		return nil
	}
	r.bin = r.dir + "/core.test"
	c := Compile(r.root, r.bin, r.getenv("GOCACHE"), r.dir+"/gopath")
	c.Argv = append([]string{"sh", "-c", `"$@" || :`, "_"}, c.Argv...)
	return &c
}

// ceiling is the hang cap of a subject: max(floor, own time x factor), factor 0 for none.
func (r *run) ceiling(name string) time.Duration {
	num := func(k string, def float64) float64 {
		var v float64
		if _, err := fmt.Sscan(r.getenv(k), &v); err != nil || v < 0 {
			return def
		}
		return v
	}
	factor := num("HW_TEST_TIMEOUT_FACTOR", 5)
	if factor == 0 {
		return 0
	}
	return max(seconds(num("HW_TEST_TIMEOUT_FLOOR", 60)), time.Duration(factor*float64(r.Budgets.Own(name))))
}

// guardHome is the home the guard's own policy expands `~` with, "" to keep the caller's.
func (r *run) guardHome() string {
	if !r.has("guards/deny_repo_writes.py") {
		return ""
	}
	h, _ := r.tool("env", "PYTHONDONTWRITEBYTECODE=1", "python3", "-c",
		"import sys; sys.path.insert(0, sys.argv[1]); import deny_repo_writes as g; g.load_policy(sys.argv[2]); print(g._policy_home())",
		r.sub("guards"), filepath.Join(r.root, "guards.json"))
	return h
}

// secs is how long a job that ran took, in the whole seconds the old runner counts.
func (j *job) secs() int64 {
	if j.timedRetry {
		return j.ran.End.Sub(j.ran.Start).Milliseconds() / 1000
	}
	return j.ran.End.Unix() - j.ran.Start.Unix()
}

// judge is what one run of j concluded.
func (r *run) judge(j *job, ran Ran, afterBudgetOverrun bool) outcome {
	name := filepath.Base(j.Path)
	label := "setup/tests/" + name
	switch j.Kind {
	case GoTest:
		label = "setup/" + j.Name
	case GuardNode:
		label = "setup/guards/" + name
	case GuardMutate:
		label = j.Name
	}
	red := func(why string, code int, line, format string, a ...any) outcome {
		return outcome{why: why, code: code, line: line, said: fmt.Sprintf("\nnot ok - "+format+"\n", a...)}
	}
	retryable := func(why string) string {
		if j.NoRetry || why == "red" && r.fast {
			return "hard"
		}
		return why
	}
	if ran.Cut {
		out := red(retryable("cut"), 124, j.Name+" failed (exit 124)", "runner: %s TIMED OUT after %.1fs, over its %.1fs ceiling (spent in loaded seconds: up to HW_TEST_TIMEOUT_LOAD_MAX times the wall on a busy machine) — its process group was killed, nothing else",
			label, ran.End.Sub(ran.Start).Seconds(), r.ceiling(j.Name).Seconds())
		out.quiet = true
		return out
	}
	if ran.Code != 0 && afterBudgetOverrun {
		return red(retryable("red"), ran.Code, fmt.Sprintf("%s failed (exit %d)", j.Name, ran.Code),
			"runner: %s failed (exit %d) on its re-run alone after a budget overrun — a subject that passes once and fails once is not in the fast gate", label, ran.Code)
	}
	if ran.Code != 0 {
		return red(retryable("red"), ran.Code, fmt.Sprintf("%s failed (exit %d)", j.Name, ran.Code), "suite: %s failed (exit %d)", label, ran.Code)
	}
	if j.Kind != Subject {
		return outcome{}
	}
	if wall := ran.End.Sub(ran.Start); j.Budget > 0 && wall.Milliseconds() > j.Budget.Milliseconds() {
		load := readBudgetLoad(r.getenv, machine.LocalLoad1)
		v := decideBudget(wall, ran.CPU, j.Budget, load)
		w, cpu, limit := wall.Milliseconds(), ran.CPU.Milliseconds(), j.Budget.Milliseconds()
		if v.code != 0 {
			attempt := ""
			if afterBudgetOverrun {
				attempt = " alone on its re-run after a budget overrun"
			}
			out := red(retryable("budget"), v.code, fmt.Sprintf("%s over its fast-gate budget (%dms > %dms)", label, w, limit),
				"runner: %s took %dms%s (CPU %dms), over the %dms budget in setup/suite-data/test-budgets.json — judged on %s (%s; %s)", label, w, attempt, cpu, limit, v.mode, v.reason, load.description())
			out.quiet = true
			return out
		}
		if v.mode == "cpu" {
			r.sayf("runner: %s BUDGET APPLIED TO CPU, NOT WALL: wall %dms is over the %dms budget (%s; %s); CPU user+sys %dms is within twice that budget\n", label, w, limit, v.reason, load.description(), cpu)
		} else if v.mode == "grace" {
			r.sayf("runner: %s NEAR MISS, NOT REFUSED: %dms is over the %dms budget by at most a quarter, and its CPU user+sys %dms is within the budget — it waited, it did not compute (%s)\n", label, w, limit, cpu, load.description())
		}
	}
	if wall, own := ran.End.Sub(ran.Start).Milliseconds(), r.Budgets.Own(j.Name).Milliseconds(); j.Budget > 0 && own > 0 &&
		own*2 > (seconds(r.Budgets.Threshold)+time.Second).Milliseconds() && wall*2 > own*3 {
		r.sayf("runner: %s DRIFT WARNING (not a failure): %dms is %d%% of its own %dms in test-budgets.json, and it is only inside the gate because its ceiling is twice that number — re-measure it with setup/measure-tests.sh when the machine is quiet\n", label, wall, wall*100/own, own)
	}
	var cov bytes.Buffer
	if code := HostCoverage(r.sub("mutation")).MutationCoverage(j.Path, ran.Out, &cov, &cov); code != 0 {
		return red("hard", 1, fmt.Sprintf("%s failed mutation coverage (exit %d)", label, code),
			"suite: %s failed mutation coverage (exit %d) — a mutant nothing runs, or one nothing can see fail, is not coverage: %s", label, code, strings.TrimSpace(cov.String()))
	}
	if cov.Len() != 0 {
		r.printf("%s", cov.String())
	}
	return outcome{}
}

// gate runs the jobs, then each retryable red once more and alone; a fourth such red is a broken tree and none is retried.
func (r *run) gate() int {
	if r.Named {
		return r.named()
	}
	stopWitness := r.witness()
	defer stopWitness()
	r.replay()
	fast := r.fast || r.getenv("TEST_HW_NESTED") != ""
	pool := r.pool()
	jobs := 1
	if !fast {
		if _, err := fmt.Sscan(r.getenv("HW_TEST_JOBS"), &jobs); err != nil {
			jobs = machine.PoolSize(r.getenv, r.host.Read().CPUs)
		}
	}
	r.sched = Sched{Host: r.host, Pool: pool, Jobs: jobs, Follow: !fast && r.getenv("HW_TEST_JOBS") == "", Base: r.dir + "/run", Waited: new([2]time.Duration),
		Who: machine.Worker{PID: os.Getpid(), Task: cmp.Or(r.getenv("HW_TASK"), "<not an hw task>"), Root: cmp.Or(r.getenv("TEST_HW_LIVE_ROOT"), r.root)}}

	r.sched.Prepare = r.prepared()

	var children []Child
	var of []int
	for _, i := range r.Start {
		j := r.jobs[i]
		if j.seen {
			continue
		}
		if j.Kind == Subject && j.NoRetry { // it does not parse, so it never runs
			why, _ := r.tool("bash", "-c", `bash -n "$1" 2>&1`, "_", j.Path)
			j.seen = true
			j.out = outcome{why: "hard", code: 1, line: "setup/tests/" + j.Name + " does not parse",
				said: fmt.Sprintf("\nnot ok - suite: setup/tests/%s does not parse, so it was never run — its assertions are NOT evidence for anything:\n%s\n", j.Name, why)}
			continue
		}
		children, of = append(children, r.tmped(r.child(i), "t", i)), append(of, i)
	}
	r.emit()
	sig := r.run(children, func(n int, ran Ran) {
		j := r.jobs[of[n]]
		j.ran, j.turn, j.seen, j.ranIt = ran, ran, true, true
		j.out = r.judge(j, ran, false)
		r.emit()
	})
	if sig != nil && sig != redStop {
		return r.signalled(sig)
	}
	if r.stopped == 0 && len(r.retry) <= retryMax {
		if code := r.again(); code != 0 {
			return code
		}
	}
	return r.conclude()
}

// run is Sched.Run with a failed preparation or start turned into a red.
func (r *run) run(children []Child, done func(int, Ran)) os.Signal {
	if r.stopped != 0 {
		return redStop
	}
	sig, err := r.sched.Run(children, func(n int, ran Ran) {
		removeTree(children[n].Tmp)
		done(n, ran)
	}, r.Stop)
	if err != nil {
		r.sayf("not ok - runner: %v\n", err)
		r.stopped = 1
		return redStop
	}
	return sig
}

func budgetRetryRecovered(name string, elapsed, limit time.Duration) string {
	return fmt.Sprintf("budget overrun under load: %s %dms/%dms (refused once in the pool, alone it fits)\n", name, elapsed.Milliseconds(), limit.Milliseconds())
}

// again runs each retryable red once more, alone, in print order: the second run decides.
func (r *run) again() int {
	of := r.retry
	var children []Child
	for _, j := range of {
		c := r.tmped(r.child(j.i), "r", j.i)
		c.Exclusive = true
		children = append(children, c)
	}
	r.retry = nil
	r.sched.Base, r.sched.Prepare = r.dir+"/again", nil
	sig := r.run(children, func(n int, ran Ran) {
		j := of[n]
		first, was := j.out, j.ran
		j.ran = ran
		j.out = r.judge(j, ran, first.why == "budget")
		r.show(j)
		if j.out.why == "" {
			r.count(j)
			if first.why == "budget" {
				r.printf("%s", budgetRetryRecovered(j.Name, ran.End.Sub(ran.Start), j.Budget))
			}
			r.flaky(j, first, was)
			return
		}
		r.sayf("%s", j.out.said)
		switch first.why {
		case "cut":
			j.out.line = fmt.Sprintf("setup/tests/%s failed (exit %d) on its retry after a timeout", j.Name, j.out.code)
		case "budget":
			j.out.line += " alone, on its re-run"
		default: // a plain red keeps the code and line of the first
			j.out.code, j.out.line = first.code, first.line+" (and again on its retry, alone)"
		}
		if !r.KeepGoing && first.why != "red" { // a second cut or overrun stops the run, as in the old runner
			r.stop(j.out.code)
		}
	})
	if sig != nil && sig != redStop {
		return r.signalled(sig)
	}
	return 0
}

// emit prints every job whose turn has come, in print order.
func (r *run) emit() {
	for ; r.next < len(r.jobs) && r.stopped == 0 && r.jobs[r.next].seen; r.next++ {
		j := r.jobs[r.next]
		deferred := r.retryOn && j.out.why != "" && j.out.why != "hard"
		if deferred {
			r.retry = append(r.retry, j)
		}
		again := deferred && len(r.retry) <= retryMax
		if !(j.out.quiet && again) { // hidden only when a retry follows
			r.show(j)
		}
		if !deferred {
			r.count(j)
		}
		if j.out.why != "" {
			if again {
				r.sayf("%srunner: %s is run once more, alone, after every other job\n", j.out.said, j.Name)
				continue
			}
			r.sayf("%s", j.out.said)
			if !r.KeepGoing {
				r.stop(j.out.code)
			}
			continue
		}
		r.store(j)
	}
}

// stop ends the run on a red.
func (r *run) stop(code int) {
	r.stopped = code
	select {
	case r.Stop <- redStop:
	default:
	}
}

// signalled is the exit of a run ended by a signal.
func (r *run) signalled(sig os.Signal) int {
	r.printf("%s", abortLine)
	n, _ := sig.(syscall.Signal)
	return 128 + int(n)
}

// named is an executor's touched form that may not widen: the references within its budget, one at a time, each through setup/heavy.
func (r *run) named() int {
	out := r.apart(filepath.Join(r.getenv("HW_ARTIFACTS"), "touched-run"))
	os.MkdirAll(out, 0o755)
	passed, reds := 0, []string{}
	for _, j := range r.jobs {
		own := r.Budgets.Own(j.Name)
		args := []string{"--", "env", "bash", j.Path}
		if own > 0 && own < time.Minute {
			args = []string{"--short", "--", "bash", j.Path}
		}
		ran, sig := unless(Child{Argv: append([]string{"bash", r.sub("heavy")}, args...), Env: r.env, Dir: r.root, Merge: true}, r.host, r.dir+"/"+j.Name, r.Stop)
		if sig != nil {
			return r.signalled(sig)
		}
		log, _ := os.ReadFile(ran.Out)
		os.WriteFile(filepath.Join(out, j.Name+".out"), log, 0o644)
		j.ran, j.seen, j.ranIt = ran, true, true
		if ran.Code == 0 {
			passed++
			r.sayf("ok - touched-run: %s (%.0fs)\n", j.Name, ran.End.Sub(ran.Start).Seconds())
			continue
		}
		j.out = outcome{why: "hard", code: 1}
		reds = append(reds, j.Name)
		tail := strings.SplitAfter(string(log), "\n")
		r.sayf("not ok - touched-run: %s, its last lines (all of it: %s):\n%s", j.Name, filepath.Join(out, j.Name+".out"), strings.Join(tail[max(0, len(tail)-16):], ""))
	}
	list, over := "", " none"
	if len(reds) > 0 {
		list = " (" + strings.Join(reds, " ") + ")"
	}
	if len(r.Over) > 0 {
		over = " " + strings.Join(r.Over, " ")
	}
	r.printf("touched-run: %d passed, %d failed%s; not run, over the %.0fs executor budget (the brainer's batch gate runs them):%s\n", passed, len(reds), list, r.Budgets.Touched, over)
	return min(len(reds), 1)
}

// witness stands a socket where the live pane's address was, in every full run: a job that reaches it reached the pane the run was
// started from. The returned stop closes it; what was sent is in the log file.
func (r *run) witness() (stop func()) {
	if r.fast || r.getenv("TEST_HW_NESTED") != "" {
		return func() {}
	}
	dir, err := os.MkdirTemp("/tmp", "hw-w") // a unix socket path has about 100 bytes
	if err != nil {
		return func() {}
	}
	l, err := net.Listen("unix", dir+"/s")
	if err != nil {
		os.RemoveAll(dir)
		r.sayf("runner: the herdr witness did not start — this run does NOT check that no job reaches the pane it was started from\n")
		return func() {}
	}
	log := r.dir + "/herdr-witness.log"
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(time.Second))
				buf := make([]byte, 400)
				n, _ := c.Read(buf)
				if f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
					fmt.Fprintf(f, "%q\n", buf[:n])
					f.Close()
				}
			}()
		}
	}()
	for _, kv := range []string{"HERDR_ENV=1", "HERDR_SOCKET_PATH=" + dir + "/s", "HERDR_PANE_ID=wWITNESS:pWITNESS", "HERDR_TAB_ID=wWITNESS:tWITNESS", "HERDR_WORKSPACE_ID=wWITNESS"} {
		r.env = append(r.env, kv)
	}
	return func() { l.Close(); os.RemoveAll(dir) }
}
