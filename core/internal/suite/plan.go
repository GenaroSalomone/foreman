package suite

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/devtools"
	"hwcore/internal/proc"
)

// Planned is a Job with what a part that runs it needs beside.
type Planned struct {
	Job
	Path      string // the job's source (also a cache input)
	Arg       string // a go-test job's partition, `+a,b` for several at once
	Exclusive bool
}

// Plan is what a gate would run.
type Plan struct {
	Jobs  []Planned
	Start []int // the order the jobs start in; Jobs is the order they print in
	GoRun int   // partitions queued, of GoAll
	GoAll int
	Named bool // an executor's touched form that may not widen: only the references within the budget, serially
	Notes []string

	Budgets   Budgets    // the table, empty when the tree has no readable one
	Executor  bool       // the touched form of an executor: a task, with the paths file under $HW_ARTIFACTS
	Selected  bool       // the changed paths chose the subjects: not the whole fast gate
	FastTotal int        // the fast subjects there are
	Subjects  int        // every subject on disk
	Touched   int        // slow subjects added because they name what the branch changed
	Retired   int        // subjects that did not run because they are retired
	Deferred  []string   // slow subjects that name the diff and do not run
	Skipped   [][]string // gate-select's touched-skipped rows: name, seconds, why
	GoLater   []string   // the lines naming the Go partitions left to the batch or release gate
	GoNotRun  bool       // an executor's touched form left Go partitions out: exit 75
	Over      []string   // a Named run's references over the executor's budget
}

// Refusal is a gate that does not start, with test-hw's exit code.
type Refusal struct {
	Code int
	Msg  string
}

func (r Refusal) Error() string { return r.Msg }

func refuse(code int, format string, a ...any) error { return Refusal{code, fmt.Sprintf(format, a...)} }

// absent is a path with nothing there, one under what is no longer a directory included.
func absent(err error) bool { return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) }

type planner struct {
	root, setup, tests string
	live               string // the checkout git is asked about: a run's copy of the tree has no .git
	env                func(string) string
	gate, changed      string
	budgets            Budgets
	retired, all       []string // all: every subject on disk, retired ones too
	only               []string // HW_TEST_ONLY's lines
	onlyErr            error
	selected, guards   bool               // the changed paths selected the gate; they reach a guard
	paths              string             // the changed paths of this gate: what narrows the in-process partitions
	pathsRaw           []byte             // its bytes, read once
	secs               map[string]float64 // each partition's seconds in the table
	plan               Plan
}

// Make lists the jobs of the tree at root. It reads the environment the runner reads (HW_TEST_*, HW_TASK, ...).
func Make(root string, env func(string) string) (Plan, error) {
	root, _ = filepath.Abs(root) // fails only with no working directory
	p := &planner{root: root, live: cmp.Or(env("TEST_HW_LIVE_ROOT"), root), setup: filepath.Join(root, "setup"), env: env, gate: cmp.Or(env("HW_TEST_GATE"), "full"), changed: env("HW_TEST_CHANGED")}
	p.tests = filepath.Join(p.setup, "tests")
	p.plan.Executor = p.execTouched()
	err := p.run()
	return p.plan, err
}

func (p *planner) note(format string, a ...any) {
	p.plan.Notes = append(p.plan.Notes, fmt.Sprintf(format, a...))
}

func (p *planner) has(rel string) bool {
	_, err := os.Stat(filepath.Join(p.setup, rel))
	return err == nil
}

func lines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' })
}

// command runs a program in dir without git's ambient environment: a GIT_DIR would answer for another repository.
func command(dir, name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Env = noGit()
	return c
}

func noGit() []string {
	return slices.DeleteFunc(os.Environ(), func(e string) bool { return strings.HasPrefix(e, "GIT_") })
}

// call runs a program of the tree and returns stdout; the error carries stderr, one line each after the first.
func (p *planner) call(name string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	c := command(p.root, name, args...)
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	if err != nil {
		err = fmt.Errorf("%w\n%s", err, errb.String())
	}
	return out.String(), err
}

// git asks the live checkout.
func (p *planner) git(args ...string) (string, error) {
	return p.call("git", append([]string{"-C", p.live}, args...)...)
}

// said is the exit of a failed call and one line of its stderr, the last or the first.
func said(err error, last bool) string {
	l := lines(err.Error())
	i := min(1, len(l)-1)
	if last {
		i = len(l) - 1
	}
	return l[0] + ": " + l[i]
}

// optional is a file the tree may not have: missing is nil, unreadable is a refusal, never an empty file.
func optional(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil && !absent(err) {
		return nil, refuse(1, "%v", err)
	}
	return b, nil
}

func (p *planner) isRetired(name string) bool {
	return slices.ContainsFunc(p.retired, func(g string) bool { ok, _ := filepath.Match(g, name); return ok })
}

var (
	subjectName  = regexp.MustCompile(`^[0-9][0-9].*-.*\.sh$`)
	subjectNum   = regexp.MustCompile(`^[0-9]+`)
	libraryNames = []string{"_common.sh", "_guard.sh", "_cut_fixture.sh"}
)

// subjects is the glob, its contract (nothing outside it), the unique numbers and the retired list.
func (p *planner) subjects() ([]string, error) {
	entries, err := os.ReadDir(p.tests)
	if err != nil {
		return nil, refuse(1, "%s does not exist", p.tests)
	}
	var files, stray []string
	for _, e := range entries {
		switch n := e.Name(); {
		case !strings.HasSuffix(n, ".sh") || strings.HasPrefix(n, "."):
		case subjectName.MatchString(n):
			files = append(files, n)
		case !slices.Contains(libraryNames, n):
			stray = append(stray, n)
		}
	}
	old, err := optional(filepath.Join(p.setup, "suite-data", "test-number-dups.txt"))
	if err != nil {
		return nil, err
	}
	if old != nil && p.has("test-number-check") {
		byNum := map[string][]string{}
		for _, n := range files {
			k := subjectNum.FindString(n)
			byNum[k] = append(byNum[k], n)
		}
		allowed := strings.Fields(string(old))
		for k, v := range byNum {
			if len(v) > 1 && !slices.Contains(allowed, k) {
				return nil, refuse(1, "subject number %s is repeated: %s", k, strings.Join(v, " "))
			}
		}
	}
	if len(files) == 0 {
		return nil, refuse(1, "no subject files in %s", p.tests)
	}
	if len(stray) > 0 {
		return nil, refuse(1, "%s is in tests/ but the NN[N]-<subject>.sh glob does not match it, so it never runs", strings.Join(stray, " "))
	}
	if _, err := os.Stat(filepath.Join(p.tests, "_common.sh")); err != nil {
		return nil, refuse(1, "tests/_common.sh is missing")
	}
	list, err := optional(filepath.Join(p.setup, "suite-data", "retired-subjects.txt"))
	if err != nil {
		return nil, err
	}
	for _, l := range lines(string(list)) {
		if f := strings.Fields(l); len(f) > 0 && !strings.HasPrefix(f[0], "#") {
			p.retired = append(p.retired, f[0])
			if !slices.ContainsFunc(files, func(n string) bool { ok, _ := filepath.Match(f[0], n); return ok }) {
				return nil, refuse(1, "retired-subjects.txt lists %s, which matches no subject", f[0])
			}
		}
	}
	p.all = slices.Clone(files)
	files = slices.DeleteFunc(files, p.isRetired)
	p.plan.Subjects, p.plan.Retired = len(p.all), len(p.all)-len(files)
	return files, nil
}

// fastGate checks the table against the tree and keeps the subjects at or under the threshold.
func (p *planner) fastGate(files []string) ([]string, error) {
	table := filepath.Join(p.setup, "suite-data", "test-budgets.json")
	if p.has("test-budget-gate") {
		ceil := filepath.Join(p.setup, "suite-data", "test-budget-ceilings.tsv")
		if _, err := os.Stat(ceil); err != nil {
			ceil = ""
		}
		if out, err := command(p.root, "python3", filepath.Join(p.setup, "test-budget-gate"), table, ceil).CombinedOutput(); err != nil {
			return nil, refuse(1, "the suite is over its time budget (setup/test-budget-gate), so the fast gate does not start:\n%s", out)
		}
	}
	var bad []string
	for _, n := range p.all {
		if f, ok := p.budgets.Files[n]; !ok {
			bad = append(bad, "missing "+n)
		} else if f.Exit != 0 {
			bad = append(bad, "measured from a failed run "+n)
		}
	}
	for n := range p.budgets.Files {
		if !slices.Contains(p.all, n) {
			bad = append(bad, "extra "+n)
		}
	}
	if len(bad) > 0 {
		slices.Sort(bad)
		return nil, refuse(1, "setup/suite-data/test-budgets.json does not match the tests 1:1: %s", strings.Join(bad, "; "))
	}
	files = slices.DeleteFunc(files, func(n string) bool { return !p.budgets.Fast(n) })
	if len(files) == 0 {
		return nil, refuse(1, "the fast gate classified zero files as fast")
	}
	return files, nil
}

// picks are gate-select's answer lines: `kind name rest`.
func picks(out string) (all string, byKind map[string][][]string) {
	byKind = map[string][][]string{}
	for _, l := range lines(out) {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		if f[0] == "all" && all == "" {
			all = strings.TrimPrefix(l, "all ")
		}
		byKind[f[0]] = append(byKind[f[0]], f[1:])
	}
	return all, byKind
}

// gateSelect calls setup/gate-select with SUITE_TRIGGER_PATTERN.
func (p *planner) gateSelect(file string, extra ...string) (string, error) {
	return p.call("bash", append([]string{"-c", `[ ! -f "$1" ] || . "$1" || exit; exec python3 "$2" "$3" "$4" "${SUITE_TRIGGER_PATTERN:-}" "${@:5}"`, "_", filepath.Join(p.setup, "hooks", "suite-trigger-pattern.sh"), filepath.Join(p.setup, "gate-select"), p.root, file}, extra...)...)
}

// wholeFastInTask says an hw task asks for the whole fast gate, which it does not start.
func wholeFastInTask(env func(string) string) bool {
	return env("HW_TEST_GATE") == "fast" && env("HW_TASK") != "" && env("HW_TEST_CHANGED") == "" && env("HW_TEST_ONLY") == "" && env("TEST_HW_NESTED") == ""
}

// execTouched is the executor's touched form: inside a task, with the paths file under $HW_ARTIFACTS.
func (p *planner) execTouched() bool {
	art := p.env("HW_ARTIFACTS")
	if p.env("HW_TASK") == "" || art == "" || p.changed == "" {
		return false
	}
	a, err1 := filepath.EvalSymlinks(filepath.Dir(p.changed))
	b, err2 := filepath.EvalSymlinks(art)
	return err1 == nil && err2 == nil && a == b
}

// runnable says a subject is on disk and not retired.
func (p *planner) runnable(name string) bool {
	_, err := os.Stat(filepath.Join(p.tests, name))
	return err == nil && !p.isRetired(name)
}

// add appends the subjects gate-select names that exist and are not retired.
func (p *planner) add(files []string, rows [][]string) []string {
	for _, r := range rows {
		if p.runnable(r[0]) {
			files = append(files, r[0])
		}
	}
	return files
}

// checkPrograms refuses a changed program that does not parse, whether or not a selected subject runs it.
func (p *planner) checkPrograms(changed []string) error {
	for _, rel := range changed {
		src := filepath.Join(p.root, rel)
		if st, err := os.Stat(src); absent(err) || err == nil && !st.Mode().IsRegular() {
			continue // deleted by the change
		}
		head, err := os.ReadFile(src)
		if err != nil {
			return refuse(1, "%s cannot be read: %v", rel, err)
		}
		kind := filepath.Ext(rel)
		if first, _, _ := strings.Cut(string(head), "\n"); parsers[kind] == nil && !slices.Contains([]string{".md", ".json", ".txt"}, kind) && strings.HasPrefix(first, "#!") {
			switch {
			case strings.Contains(first, "python"):
				kind = ".py"
			case strings.Contains(first, "bash") || strings.HasSuffix(first, "/sh") || strings.HasSuffix(first, " sh"):
				kind = ".sh"
			case strings.Contains(first, "node"):
				kind = ".js"
			}
		}
		cmd := parsers[kind]
		if cmd == nil {
			continue
		}
		if _, err := exec.LookPath(cmd[0]); err != nil && cmd[0] == "node" {
			continue
		}
		if out, err := command(p.root, cmd[0], append(cmd[1:], src)...).CombinedOutput(); err != nil {
			return refuse(1, "%s does not parse (%s):\n%s", rel, cmd[0], out)
		}
	}
	return nil
}

var parsers = map[string][]string{
	".sh":  {"bash", "-n"},
	".py":  {"python3", "-c", `import ast, sys; ast.parse(open(sys.argv[1], encoding="utf-8").read(), sys.argv[1])`},
	".js":  {"node", "--check"},
	".mjs": {"node", "--check"},
}

func (p *planner) run() error {
	nested := p.env("TEST_HW_NESTED") != ""
	only := p.env("HW_TEST_ONLY")
	if p.gate != "full" && p.gate != "fast" {
		return refuse(1, "HW_TEST_GATE must be full or fast (got: %s)", p.gate)
	}
	if wholeFastInTask(p.env) {
		return refuse(2, "HW_TEST_GATE=fast with no HW_TEST_CHANGED is the whole fast gate, and an hw task does not start it")
	}
	if only != "" {
		raw, err := os.ReadFile(only)
		p.only, p.onlyErr = lines(string(raw)), err
	}
	files, err := p.subjects()
	if err != nil {
		return err
	}
	p.budgets, err = LoadBudgets(filepath.Join(p.setup, "suite-data", "test-budgets.json"))
	p.plan.Budgets = p.budgets
	if p.gate == "fast" {
		if err != nil {
			return refuse(1, "setup/suite-data/test-budgets.json: %v", err)
		}
		if files, err = p.fastGate(files); err != nil {
			return err
		}
		p.plan.FastTotal = len(files)
	} else if err != nil && !absent(err) {
		p.note("no order by time, setup/suite-data/test-budgets.json: %v", err)
	}

	if p.gate == "fast" && p.changed != "" {
		if files, err = p.selectChanged(files); err != nil {
			return err
		}
		if p.plan.Named {
			return p.table(files, nil, false)
		}
	}

	if p.gate == "fast" && p.changed == "" && !nested && p.env("HW_TEST_NO_TOUCHED") == "" && p.has("gate-select") {
		files, err = p.touched(files)
		if p.paths != "" {
			defer os.Remove(p.paths)
		}
		if err != nil {
			return err
		}
	}

	picked, err := p.partitions()
	if err != nil {
		return err
	}
	return p.table(files, picked, nested)
}

// selectChanged narrows the fast gate to what the paths in HW_TEST_CHANGED reach.
func (p *planner) selectChanged(files []string) ([]string, error) {
	raw, err := os.ReadFile(p.changed)
	if err != nil {
		return nil, refuse(2, "HW_TEST_CHANGED=%s is not a readable file, so the touched form has no paths to select from; it does not widen to the whole fast gate. Pass the absolute path of a file of changed paths, one per line (git diff --name-only \"$(git merge-base HEAD main)\" > \"$HW_ARTIFACTS/changed\").", p.changed)
	}
	changed, _ := filepath.Abs(p.changed) // fails only with no working directory
	why, out := "setup/gate-select is absent", ""
	var by map[string][][]string
	if p.has("gate-select") {
		out, err = p.gateSelect(changed)
		if why, by = picks(out); err != nil {
			why = "setup/gate-select failed (" + said(err, true) + ")"
		}
	}
	switch {
	case why != "" && p.execTouched():
		p.plan.Named = true
		p.note("the touched form would run the whole fast gate (%s): only the references within touched_budget_seconds", why)
		if len(by["reference"]) == 0 {
			return nil, refuse(75, "no subject names the change, so nothing runs")
		}
		return slices.DeleteFunc(p.add(nil, by["reference"]), func(n string) bool {
			over := p.budgets.Own(n) > seconds(p.budgets.Touched)
			if over {
				p.plan.Over = append(p.plan.Over, fmt.Sprintf("%s(%.0fs)", n, p.budgets.Own(n).Seconds()))
			}
			return over
		}), nil
	case why != "":
		p.note("the WHOLE fast gate: %s", why)
		return p.add(files, by["reference"]), nil
	}
	p.selected, p.paths, p.pathsRaw = true, changed, raw
	p.guards = len(by["guards"]) > 0
	named := map[string]bool{}
	for _, r := range append(by["core"], by["subject"]...) {
		named[r[0]] = true
	}
	files = p.add(slices.DeleteFunc(files, func(n string) bool { return !named[n] }), by["reference"])
	if len(files) == 0 && !p.guards {
		return nil, refuse(1, "the selection is EMPTY: no core subject declares `# gate-core:`, so nothing would run")
	}
	p.plan.Selected = true
	p.defers(files, by["deferred"])
	if out, err := p.gateSelect(changed, "touched"); err == nil {
		_, slow := picks(out)
		p.defers(files, append(slow["touched"], slow["touched-skipped"]...))
		p.plan.Skipped = slow["touched-skipped"]
	}
	return files, p.checkPrograms(lines(string(raw)))
}

// touched adds the slow subjects that name what the branch changed since main, and writes the paths file the
// partitions are narrowed by; no main or no path is no file, and every partition queues.
func (p *planner) touched(files []string) ([]string, error) {
	base := ""
	for _, ref := range []string{"main", "origin/main"} {
		if out, err := p.git("merge-base", "HEAD", ref); err == nil {
			base = strings.TrimSpace(out)
			break
		}
	}
	if base == "" {
		p.note("no main to diff against: the fast gate runs no touched slow subject")
		return files, nil
	}
	diff, err := p.git("-c", "core.quotepath=off", "diff", "--name-only", base)
	untracked, err2 := p.git("-c", "core.quotepath=off", "ls-files", "-o", "--exclude-standard")
	if err := errors.Join(err, err2); err != nil {
		return files, refuse(1, "git cannot say what changed since main: %v", err)
	}
	all := lines(diff + untracked)
	slices.Sort(all)
	all = slices.DeleteFunc(slices.Compact(all), func(s string) bool { return s == "setup/suite-data/gate-runs.tsv" })
	if len(all) == 0 {
		return files, nil
	}
	f, err := os.CreateTemp("", "hw-touched.*")
	if err != nil {
		return files, err
	}
	defer f.Close()
	p.paths, p.pathsRaw = f.Name(), []byte(strings.Join(all, "\n")+"\n")
	if _, err := f.Write(p.pathsRaw); err != nil {
		return files, err
	}
	out, err := p.gateSelect(f.Name(), "touched")
	if err != nil {
		p.note("setup/gate-select touched failed, no touched slow subject runs: %s", said(err, true))
		return files, nil
	}
	_, by := picks(out)
	p.plan.Skipped = by["touched-skipped"]
	p.defers(nil, by["touched-skipped"])
	n := len(files)
	files = p.add(files, by["touched"])
	p.plan.Touched = len(files) - n
	return files, nil
}

// defers names the rows of gate-select that are on disk, not retired and not already running.
func (p *planner) defers(running []string, rows [][]string) {
	for _, r := range rows {
		if p.runnable(r[0]) && !slices.Contains(running, r[0]) && !slices.Contains(p.plan.Deferred, r[0]) {
			p.plan.Deferred = append(p.plan.Deferred, r[0])
		}
	}
}

var coreOrRunner = regexp.MustCompile(`(?m)^(core/|setup/go-test)`)

// partitions are the in-process jobs' tokens (`name` or `name=case+case`), nil when the tree has no Go suite.
func (p *planner) partitions() ([]string, error) {
	sh := filepath.Join(p.setup, "go-test-core.sh")
	if _, err := os.Stat(sh); err != nil || !p.has("../core/go.mod") {
		if len(p.retired) > 0 {
			return nil, refuse(1, "retired-subjects.txt retires subjects but there is no setup/go-test-core.sh or core/go.mod to run in their place")
		}
		return nil, nil
	}
	tablePath := cmp.Or(p.env("GO_TEST_PARTITIONS"), filepath.Join(p.setup, "suite-data", "go-test-partitions.txt"))
	table, err := LoadPartitions(tablePath)
	if err != nil || len(table.Rows) == 0 {
		return nil, refuse(1, "%s names no partition, so the in-process suite has nothing to run", tablePath)
	}
	var all []string
	p.secs = map[string]float64{}
	for _, r := range table.Rows {
		all = append(all, r.Name)
		p.secs[r.Name] = r.Seconds
	}
	p.plan.GoAll = len(all)
	pick, cases := slices.Clone(all), map[string]string{}
	if p.gate == "fast" && p.paths != "" {
		if out, err := p.call("bash", sh, "--affected", p.paths); err != nil {
			p.note("--affected refused, queuing every partition: %s", said(err, false))
		} else {
			pick = nil
			for _, l := range lines(out) {
				names, c, _ := strings.Cut(l, "\t")
				n, _, _ := strings.Cut(names, " ")
				pick = append(pick, n)
				if c != "" {
					cases[n] = c
				}
			}
		}
		if len(pick) == 0 && coreOrRunner.Match(p.pathsRaw) {
			return nil, refuse(1, "the fast gate queues 0 of %d Go partitions although the changed paths name core/ or setup/go-test*", len(all))
		}
	}
	pick, err = p.filter(table, pick, all)
	if err != nil {
		return nil, err
	}
	p.plan.GoRun = len(pick)
	for i, n := range pick {
		if c := cases[n]; c != "" {
			pick[i] = n + "=" + c
		}
	}
	return pick, nil
}

// filter leaves out of the queued partitions the release gate's, an executor's batch and what HW_TEST_ONLY does not name.
func (p *planner) filter(table Partitions, pick, all []string) ([]string, error) {
	var release []string
	pick = slices.DeleteFunc(pick, func(n string) bool {
		left := table.Release(n)
		if left {
			release = append(release, n)
		}
		return left
	})
	if len(release) > 0 && p.paths != "" {
		l := strings.Join(release, ",")
		p.plan.GoLater = append(p.plan.GoLater, fmt.Sprintf("DEFERRED, names your diff: mutation partitions %s -> bash setup/go-test-core.sh +%s  (the release gate runs them)", l, l))
	}
	if p.selected && p.env("HW_TASK") != "" {
		sum := 0.0
		for _, n := range pick {
			sum += p.secs[n]
		}
		if int(sum) > int(p.budgets.Touched) {
			p.note("%d Go partitions, estimated at %d s, over an executor's budget: left to the batch gate", len(pick), int(sum))
			l, lead, tail := strings.Join(pick, ","), "DEFERRED", "(the brainer's batch gate runs them)"
			if p.execTouched() {
				lead, p.plan.GoNotRun = "NOT RUN (batch gate)", true
				tail = fmt.Sprintf("(exit 75: the brainer's batch gate runs them)  est %ds, run it yourself: setup/heavy -- bash setup/go-test-core.sh --affected %s --run", int(sum), p.env("HW_TEST_CHANGED"))
			}
			p.plan.GoLater = append(p.plan.GoLater, fmt.Sprintf("%s, names your diff: Go partitions %s -> bash setup/go-test-core.sh +%s  %s", lead, l, l, tail))
			pick = nil
		}
	}
	var named []string // `-` names none
	narrowed := false  // one partition line narrows, even one that names nothing
	for _, l := range p.only {
		if rest, ok := strings.CutPrefix(l, "go-test-core.sh:"); ok {
			narrowed = true
			for _, n := range strings.Fields(rest) {
				if n != "-" && !slices.Contains(all, n) {
					return nil, refuse(1, "HW_TEST_ONLY names go-test-core.sh:%s, which is no partition", n)
				}
				named = append(named, n)
			}
		}
	}
	if narrowed {
		eligible := len(pick)
		pick = slices.DeleteFunc(pick, func(n string) bool { return !slices.Contains(named, n) })
		p.note("INCREMENTAL — the in-process suite queues %d of %d partitions, the ones HW_TEST_ONLY names: %s",
			len(pick), eligible, cmp.Or(strings.Join(pick, " "), "none"))
	}
	return pick, nil
}

var guardJobs = []struct {
	name   string
	kind   Kind
	expect time.Duration
}{
	{"test-deny-repo-writes.mjs", GuardNode, 75 * time.Second},
	{"test-deny-repo-writes-filesystem.mjs", GuardNode, 5 * time.Second},
	{devtools.GuardMutateJob, GuardMutate, 270 * time.Second},
}

// table expands subjects, partitions and guards into the jobs, narrows them by HW_TEST_ONLY and orders them.
func (p *planner) table(files, picked []string, nested bool) error {
	if j := p.env("HW_TEST_JOBS"); j != "" && (j == "0" || strings.Trim(j, "0123456789") != "") {
		return refuse(1, "HW_TEST_JOBS must be a positive integer (got: %s)", j)
	}
	one := nested || p.gate == "fast" || p.env("HW_TEST_JOBS") == "1"
	add := func(j Planned) { p.plan.Jobs = append(p.plan.Jobs, j) }
	sh := filepath.Join(p.setup, "go-test-core.sh")
	collapsed := len(picked) > 0 && (p.gate == "fast" || nested)
	if collapsed {
		// first in the queue: a Go red behind the whole bash sweep was learned at 2065 s of 2081 s
		add(Planned{Job: Job{Name: fmt.Sprintf("go-test-core.sh:%d-at-once", len(picked)), Kind: GoTest, Expect: 600 * time.Second},
			Path: sh, Arg: "+" + strings.Join(picked, ",")})
	}
	factor := Factor(p.env)
	for _, n := range files {
		j := Job{Name: n, Kind: Subject, Expect: p.budgets.Own(n)}
		if p.gate == "fast" && p.budgets.Fast(n) && !p.plan.Named {
			j.Budget = p.budgets.FastBudget(n, factor)
		}
		path := filepath.Join(p.tests, n)
		add(Planned{Job: j, Path: path, Exclusive: Exclusive(path)})
	}
	if !collapsed {
		for _, tok := range picked {
			n, _, _ := strings.Cut(tok, "=")
			expect := seconds(p.secs[n])
			add(Planned{Job: Job{Name: "go-test-core.sh:" + tok, Kind: GoTest, Expect: expect}, Path: sh, Arg: tok})
		}
	}
	if p.gate == "full" || p.guards {
		for _, g := range guardJobs {
			if g.kind == GuardMutate && p.gate != "full" {
				continue
			}
			path := filepath.Join(p.setup, "guards", g.name)
			if g.kind == GuardMutate {
				path = filepath.Join(p.root, devtools.GuardMutateSource)
			}
			add(Planned{Job: Job{Name: g.name, Kind: g.kind, Expect: g.expect, NoRetry: g.kind == GuardMutate}, Path: path})
		}
	}
	if err := p.narrow(); err != nil {
		return err
	}
	p.facts()
	p.plan.Start = make([]int, len(p.plan.Jobs))
	for i := range p.plan.Start {
		p.plan.Start[i] = i
	}
	if !one {
		slices.SortStableFunc(p.plan.Start, func(a, b int) int { return int(p.plan.Jobs[b].Expect - p.plan.Jobs[a].Expect) })
	}
	return nil
}

// narrow keeps of the full gate the jobs HW_TEST_ONLY names; the in-process suite stays.
func (p *planner) narrow() error {
	if p.env("HW_TEST_ONLY") == "" || p.plan.Named {
		return nil
	}
	if p.gate != "full" {
		return refuse(1, "HW_TEST_ONLY narrows the FULL gate only (HW_TEST_GATE=%s)", p.gate)
	}
	if p.onlyErr != nil {
		return refuse(1, "HW_TEST_ONLY=%s is not a readable file", p.env("HW_TEST_ONLY"))
	}
	kept := map[string]bool{}
	p.plan.Jobs = slices.DeleteFunc(p.plan.Jobs, func(j Planned) bool {
		base := j.Name
		if j.Kind == GoTest {
			base = filepath.Base(j.Path)
		}
		if j.Kind != GoTest && !slices.Contains(p.only, base) {
			return true
		}
		kept[base] = true
		return false
	})
	for _, n := range p.only {
		if !kept[n] && !p.isRetired(n) && !strings.HasPrefix(n, "go-test-core.sh:") {
			return refuse(1, "HW_TEST_ONLY names %s, which is no job of this run", n)
		}
	}
	if len(p.plan.Jobs) == 0 {
		p.note("INCREMENTAL — nothing to run: every name in HW_TEST_ONLY=%s is a retired subject or a partition this gate does not queue", p.env("HW_TEST_ONLY"))
	}
	return nil
}

// facts fills what costs a process: whether git tracks the file, and whether a subject parses.
func (p *planner) facts() {
	out, err := p.git("ls-files", "-z", "--", "setup", devtools.GuardMutateSource)
	tracked := map[string]bool{}
	for _, f := range strings.Split(out, "\x00") {
		tracked[filepath.Join(p.root, f)] = err == nil
	}
	proc.ForEachWide(runtime.NumCPU(), len(p.plan.Jobs), func(i int) {
		j := &p.plan.Jobs[i]
		j.Tracked = tracked[j.Path]
		if j.Kind == Subject && command(p.root, "bash", "-n", j.Path).Run() != nil {
			j.NoRetry = true
		}
	})
}
