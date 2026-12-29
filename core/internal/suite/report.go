package suite

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The headlines are setup/test-hw's, byte for byte: verify-for-push, release/cut and the Linux run read them.
const (
	abortLine       = "\nRUN ABORTED — no number for this run. See stderr for the failure.\n"
	headSelected    = "\nFAST GATE (SELECTED): %s tests passed%s  (TRACKED only — %s of the %s fast subject files, chosen from the changed paths; the rest are deferred to the mandatory full run at pre-push, NOT skipped)\n"
	headFast        = "\nFAST GATE: %s tests passed%s  (TRACKED only — %s of %s subject files, %s of them slow subjects that name what this branch changed; the rest are deferred to the mandatory full run at pre-push, NOT skipped)\n"
	headIncremental = "\nINCREMENTAL: %s tests passed  (TRACKED only — %s jobs named by HW_TEST_ONLY, NOT the whole suite)\n"
	headFull        = "\n%s tests passed  (TRACKED only — the number this commit can reproduce%s)\n"
)

const deferredCap = 12

// apart is where a shadow run writes what the old runner also writes.
func (r *run) apart(path string) string {
	if r.Shadow && path != "" {
		return path + ".shadow"
	}
	return path
}

// show prints a job's two outputs.
func (r *run) show(j *job) {
	if b, err := os.ReadFile(j.ran.Out); err == nil {
		r.Out.Write(b)
	}
	if b, err := os.ReadFile(j.ran.Err); err == nil {
		r.Err.Write(b)
	}
}

// tracking is what git holds: under the snapshot, which has no .git, its own manifest; else what the plan asked git.
type tracking struct {
	usable bool
	files  map[string]bool // the manifest's; nil outside the snapshot
}

func (r *run) readTracking() tracking {
	path := r.getenv("TEST_HW_TRACKING_MANIFEST")
	if path == "" {
		_, err := r.tool("git", "-C", r.sub("tests"), "rev-parse", "--is-inside-work-tree")
		return tracking{usable: err == nil}
	}
	var m struct {
		Usable  bool
		Tracked []string
	}
	b, _ := os.ReadFile(path)
	t := tracking{usable: json.Unmarshal(b, &m) == nil && m.Usable, files: map[string]bool{}}
	for _, f := range m.Tracked {
		t.files[filepath.Join(r.root, f)] = true
	}
	return t
}

// holds says how git holds a job's file: "tracked", "untracked" or "unknown".
func (r *run) holds(j *job) string {
	t := r.manifest()
	switch {
	case !t.usable:
		return "unknown"
	case t.files == nil && j.Tracked || t.files[j.Path]:
		return "tracked"
	}
	return "untracked"
}

// count tallies the `ok -` lines of the run that decided a job.
func (r *run) count(j *job) {
	b, _ := os.ReadFile(j.ran.Out)
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "ok - ") {
			n++
		}
	}
	r.tally += n
	label := filepath.Base(j.Path)
	if j.Kind == GuardMutate {
		label = j.Name
	}
	name := fmt.Sprintf("\n      %s  (%d ok)", label, n)
	switch r.holds(j) {
	case "tracked":
		r.tracked += n
	case "untracked":
		r.untracked = append(r.untracked, name)
	default:
		r.unknown = append(r.unknown, name)
	}
}

// flaky names a red that passed alone and writes its ledger row.
func (r *run) flaky(j *job, first outcome, was Ran) {
	if first.why == "cut" {
		j.timedRetry = true
		r.printf("retried after timeout: %s (first run cut after %.0fs over its %.0fs ceiling; alone it passed in %dms)\n",
			j.Name, was.End.Sub(was.Start).Seconds(), r.ceiling(j.Name).Seconds(), j.ran.End.Sub(j.ran.Start).Milliseconds())
	}
	why := fmt.Sprintf("exit %d", first.code)
	b, _ := os.ReadFile(was.Out)
	e, _ := os.ReadFile(was.Err)
	for _, l := range strings.Split(string(b)+"\n"+string(e), "\n") {
		if rest, ok := strings.CutPrefix(l, "not ok - "); ok {
			why = rest
			break
		}
	}
	why = strings.ReplaceAll(first.why+": "+why, "\t", " ")
	r.flakes = append(r.flakes, fmt.Sprintf("\n  flaky - %s (red in the pool, green alone): %s", j.Name, why))
	r.printf("flaky - %s (red in the pool, green alone): %s\n", j.Name, why)
	cache := cmp.Or(r.getenv("XDG_CACHE_HOME"), r.getenv("HOME")+"/.cache")
	ledger := r.apart(cmp.Or(r.getenv("HW_TEST_FLAKY_LEDGER"), fmt.Sprintf("%s/hw-test-%d/flaky-ledger.v1", cache, os.Getuid())))
	os.MkdirAll(filepath.Dir(ledger), 0o755)
	f, err := os.OpenFile(ledger, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		r.sayf("runner: cannot append to the flaky ledger %s — the flake is still named above\n", ledger)
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() == 0 {
		fmt.Fprint(f, "date\tcommit\tsubject\tfirst_failing_line\n")
	}
	commit, err := r.tool("git", "rev-parse", "--short=12", "HEAD")
	if err != nil {
		commit = "unknown"
	}
	fmt.Fprintf(f, "%s\t%s\t%s\t%.300s\n", stamp(), commit, j.Name, why)
}

// Lane is the `lane` column of a job.
func (j Planned) Lane() string {
	switch {
	case j.Exclusive:
		return "exclusive"
	case j.Kind == GuardNode || j.Kind == GuardMutate:
		return "guards"
	}
	return "pool"
}

// rankMeasured lists the slowest measured jobs of a full run, not cached or replayed jobs.
func (r *run) rankMeasured() {
	if r.fast || r.getenv("HW_TEST_ONLY") != "" {
		return
	}
	var measured []*job
	for _, j := range r.jobs {
		if j.ranIt {
			measured = append(measured, j)
		}
	}
	if len(measured) == 0 {
		return
	}
	slices.SortFunc(measured, func(a, b *job) int {
		return cmp.Or(cmp.Compare(b.secs(), a.secs()), cmp.Compare(a.Name, b.Name))
	})
	r.sayf("runner: slowest measured jobs (up to 20; wall seconds, budget, name):\n")
	for _, j := range measured[:min(20, len(measured))] {
		budget := "-"
		if j.Kind == Subject {
			if row, ok := r.Budgets.Files[j.Name]; ok {
				budget = fmt.Sprint(row.Seconds)
				if !strings.ContainsAny(budget, ".e") {
					budget += ".0"
				}
				budget += "s"
			}
		} else if j.Expect > 0 {
			budget = fmt.Sprintf("%gs", j.Expect.Seconds())
		}
		r.sayf("  %ds\t%s\t%s\n", j.secs(), budget, j.Name)
	}
}

// timings writes HW_TEST_TIMINGS, in setup/test-hw's columns.
func (r *run) timings(path string, began time.Time) {
	r.rankMeasured()
	if path == "" {
		return
	}
	var b strings.Builder
	b.WriteString("job\tkind\tlane\tslot\tlaunched\tstarted\tended\trun_s\trc\tcpu_s\n")
	busy := int64(0)
	for _, j := range r.jobs[:r.next] { // as the old runner: the rows of the jobs that had their turn
		var start, end, took int64
		rc, cpu := j.turn.Code, ""
		if j.ranIt {
			start, end = j.turn.Start.Unix()-began.Unix(), j.turn.End.Unix()-began.Unix()
			took = j.turn.End.Unix() - j.turn.Start.Unix()
			if (j.Kind == Subject || j.Kind == GoTest) && j.turn.CPU > 0 {
				cpu = fmt.Sprint(int64(j.turn.CPU.Seconds()))
			}
		}
		if j.turn.Cut {
			rc = 124
		}
		busy += took
		fmt.Fprintf(&b, "%s\t%s\t%s\tnone\t%d\t%d\t%d\t%d\t%d\t%s\n", j.Name, j.Kind, j.Lane(), start, start, end, took, rc, cpu)
	}
	var waited [2]time.Duration
	if r.sched.Waited != nil {
		waited = *r.sched.Waited
	}
	load, _ := os.ReadFile("/proc/loadavg")
	if l, ok := r.host.Load1(); ok && len(load) == 0 {
		load = fmt.Appendf(nil, "%.2f", l)
	}
	wall := time.Now().Unix() - began.Unix()
	machineJobs := 0
	if r.sched.Pool != nil {
		machineJobs = r.sched.Pool.Size
	}
	fmt.Fprintf(&b, "#run\t%d\t%d\t%d\tlast\t%d\t%d\t%d\t%s\n", wall, r.sched.Jobs, machineJobs,
		int(waited[0].Seconds()), int(waited[1].Seconds()), busy, strings.Join(strings.Fields(string(load)), ","))
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		r.sayf("runner: cannot write HW_TEST_TIMINGS=%s — this run records no timings\n", path)
		return
	}
	r.sayf("runner: timings in %s — wall %ds, %d jobs, busy %ds\n", path, wall, r.sched.Jobs, busy)
}

// results writes HW_TEST_RESULTS, published by a rename.
func (r *run) results(witness bool) {
	path := r.apart(r.getenv("HW_TEST_RESULTS"))
	if path == "" {
		return
	}
	var b strings.Builder
	for _, j := range r.jobs {
		if !j.seen { // a run stopped on a red names only what it judged
			continue
		}
		verdict := "ok"
		if j.out.why != "" {
			verdict = "red"
		}
		secs := j.prior
		if j.ranIt {
			secs = fmt.Sprint(j.secs())
		}
		if secs != "" {
			secs = "\t" + secs
		}
		fmt.Fprintf(&b, "%s\t%s\t%s%s\n", j.Name, j.Kind, verdict, secs)
	}
	if witness {
		b.WriteString("runner\trunner\tred\n")
	}
	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if os.WriteFile(tmp, []byte(b.String()), 0o644) != nil || os.Rename(tmp, path) != nil {
		r.sayf("runner: cannot write HW_TEST_RESULTS=%s — this run records no results\n", path)
	}
}

// heavyCmd is the command that runs a subject by hand, the short lane for a budget within its cap.
func (r *run) heavyCmd(name string) string {
	lane := ""
	if own := r.Budgets.Own(name); own > 0 && own <= 120*time.Second {
		lane = "--short "
	}
	return fmt.Sprintf("setup/heavy %s-- bash setup/tests/%s", lane, name)
}

// deferred prints what names the diff and did not run, and keeps the whole list in $HW_ARTIFACTS/deferred.txt.
func (r *run) deferred() {
	var head, cut []string
	for _, s := range r.Skipped {
		head = append(head, fmt.Sprintf("SKIPPED, names your diff and was NOT run: %s (%ss, over touched_budget_seconds)  <- %s  run: %s", s[0], s[1], strings.Join(s[2:], " "), r.heavyCmd(s[0])))
	}
	head = append(head, r.GoLater...)
	for _, n := range r.Deferred {
		budget := "unknown"
		if own := r.Budgets.Own(n); own > 0 {
			budget = fmt.Sprintf("%.0fs", own.Seconds()+0.499)
		}
		num, _, _ := strings.Cut(n, "-")
		cut = append(cut, fmt.Sprintf("DEFERRED, names your diff: %s -> bash setup/tests/%s  (budget %s) run: %s", num, n, budget, r.heavyCmd(n)))
	}
	all := append(slices.Clone(head), cut...)
	if len(all) == 0 {
		return
	}
	for _, l := range append(head, cut[:min(len(cut), deferredCap)]...) {
		r.printf("%s\n", l)
	}
	file := ""
	if art := r.getenv("HW_ARTIFACTS"); art != "" {
		file = r.apart(art + "/deferred.txt")
		if os.WriteFile(file, []byte(strings.Join(all, "\n")+"\n"), 0o644) != nil {
			file = ""
		}
	}
	if len(cut) > deferredCap {
		in := ""
		if file != "" {
			in = ", all of them in " + file
		}
		r.printf("DEFERRED, names your diff: and %d more (the list is cut at %d)%s: python3 setup/gate-select \"$PWD\" <paths file> \"$SUITE_TRIGGER_PATTERN\" touched\n", len(cut)-deferredCap, deferredCap, in)
	}
}

// goTally travels with the headline: a gate that queued 0 of N partitions must not read as green.
func (r *run) goTally() string {
	if r.GoAll == 0 {
		return ""
	}
	return fmt.Sprintf("; go partitions %d of %d", r.GoRun, r.GoAll)
}

// headline prints the run's number; "" when there is none to quote, else what a fast verdict records.
func (r *run) headline() (fastLine string) {
	number := fmt.Sprint(r.tracked)
	if len(r.flakes) > 0 {
		r.printf("\nFLAKES ABSORBED: %d job(s) were red in the pool and green alone on their single retry:%s\n", len(r.flakes), strings.Join(r.flakes, ""))
	}
	subjects := 0
	for _, j := range r.jobs {
		if j.Kind == Subject {
			subjects++
		}
	}
	if len(r.unknown) > 0 {
		r.printf("\nNO TRACKED NUMBER — tracking could not be established here (no usable git work tree), so nothing can be attributed to a commit.\n")
		r.printf("  %d ok ran in total; all of it is UNCLASSIFIED and none of it is quotable as a release number:%s\n", r.tally, strings.Join(r.unknown, ""))
		r.printf("  Run the suite inside the git work tree to get a number that means something.\n")
		return ""
	}
	footnote := "  no untracked subjects ran, so this is the whole suite\n"
	if r.fast {
		footnote = "  no untracked subjects ran; this is the fast gate only, never the whole suite — see above\n"
	}
	switch {
	case r.Selected:
		r.printf(headSelected, number, r.goTally(), fmt.Sprint(subjects), fmt.Sprint(r.FastTotal))
	case r.fast:
		r.printf(headFast, number, r.goTally(), fmt.Sprint(subjects), fmt.Sprint(r.Subjects), fmt.Sprint(r.Touched))
	case r.getenv("HW_TEST_ONLY") != "":
		r.printf(headIncremental, number, fmt.Sprint(len(r.jobs)))
		footnote = "  no untracked subjects ran; this is an incremental run, never the whole suite — see above\n"
	default:
		flk := ""
		if n := len(r.flakes); n > 0 {
			flk = fmt.Sprintf("; FLAKES ABSORBED: %d, each red in the pool and green alone", n)
		}
		r.printf(headFull, number, flk)
	}
	if len(r.untracked) > 0 {
		untracked := r.tally - r.tracked
		r.printf("  + %d ok from UNTRACKED subjects, absent from the commit and NOT in the number above:%s\n", untracked, strings.Join(r.untracked, ""))
		r.printf("  Quote the tracked number for a release; quote both, labelled, for a working tree.\n")
	} else {
		r.printf("%s", footnote)
	}
	if r.Retired > 0 {
		r.printf("  RETIRED: %d subject(s) of setup/suite-data/retired-subjects.txt did not run in this gate; go test ./core/... ran in their place — a retired corpus with no in-process port yet is UNCOVERED\n", r.Retired)
	}
	return fmt.Sprintf("FAST GATE: %s tests passed%s", number, r.goTally())
}

// conclude prints the end of a run: the reds together and no number, or the headline; it returns the exit code.
func (r *run) conclude() int {
	witness := r.reached()
	r.timings(r.apart(r.timingsPath()), r.began)
	if r.stopped != 0 {
		r.keepGreens(witness != "")
		r.results(witness != "")
		r.printf("%s", abortLine)
		return r.stopped
	}
	var reds []string
	code := 0
	for _, j := range r.jobs {
		if !j.seen { // jobs planned = jobs reported, or the green is of less than was asked
			r.sayf("not ok - runner: %s was planned and reported no result\n", j.Name)
			return 1
		}
		if j.out.why == "" {
			continue
		}
		reds = append(reds, "\n  not ok - "+j.out.line)
		if code == 0 {
			code = j.out.code
		}
	}
	if witness != "" {
		r.sayf("%s", witness)
		if !r.KeepGoing {
			r.printf("%s", abortLine)
			return 1
		}
		reds = append(reds, "\n  not ok - runner: a job reached the herdr witness socket")
		if code == 0 {
			code = 1
		}
	}
	r.results(witness != "")
	if len(reds) > 0 {
		r.keepGreens(witness != "")
		list := strings.Join(reds, "")
		r.sayf("\nnot ok - suite: %d red job(s) in this --keep-going run, in print order:%s\n", len(reds), list)
		r.printf("\nKEEP-GOING RUN FAILED — %d red job(s):%s\n", len(reds), list)
		r.deferred()
		r.printf("%s", abortLine)
		return code
	}
	r.clearGreens()
	line := r.headline()
	if line != "" {
		r.fastVerdict(line)
		r.deferred()
	}
	if r.GoNotRun {
		return 75
	}
	return 0
}
