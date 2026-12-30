package suite

// The in-process suite: `go test` over core/ (setup/go-test-core.sh).

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"hwcore/internal/machine"
)

var (
	inprocName = regexp.MustCompile(inprocTests)
	maySkip    = regexp.MustCompile(`^(TestInProcCloneProfile|TestC870NoHerdr)(/|$)`)
	skipLine   = regexp.MustCompile(`(?m)^\s*--- SKIP: (\S+)`)
	failLine   = regexp.MustCompile(`(?m)^\s*(--- FAIL:.*)$`)
	passLine   = regexp.MustCompile(`(?m)^--- PASS`)
	firstRed   = regexp.MustCompile(`(?m)^.*(differs|--- FAIL|panic|timed out).*$`)
)

// GoTests runs the partitions of one tree.
type GoTests struct {
	Root     string
	Host     *machine.Host
	Env      func(string) string
	Table    Partitions
	Out, Err io.Writer
	Stop     <-chan struct{}
	Bin      string // the compiled core test binary; empty: `go test`
	Cache    string // GOCACHE
	Tmp      string // this run's own directory: GOPATH and the children's logs
	once     sync.Once
	table    deps
}

// LoadGoTests reads the table of the tree at root.
func LoadGoTests(root string, h *machine.Host, out, errs io.Writer) (*GoTests, error) {
	g := &GoTests{Root: root, Host: h, Env: h.Getenv, Out: out, Err: errs, Bin: h.Getenv("HW_GO_TEST_BIN")}
	path := cmp.Or(g.Env("GO_TEST_PARTITIONS"), filepath.Join(root, "setup/suite-data/go-test-partitions.txt"))
	var err error
	if g.Table, err = LoadPartitions(path); err != nil {
		return g, refuse(1, "no partition table at %s", path)
	}
	if len(g.Table.Rows) == 0 {
		return g, refuse(1, "%s holds no partition", path)
	}
	return g, nil
}

func (g *GoTests) row(name string) (Partition, bool) {
	i := slices.IndexFunc(g.Table.Rows, func(p Partition) bool { return p.Name == name })
	if i < 0 {
		return Partition{}, false
	}
	return g.Table.Rows[i], true
}

func (g *GoTests) names() (out []string) {
	for _, p := range g.Table.Rows {
		out = append(out, p.Name)
	}
	return out
}

// GoChild is the one job of a partition token (`name`, `name=case+case` or `+a,b`): what the runner puts in its Child
// list. bin is the binary Compile made, empty to let the partition use `go test`.
func GoChild(self, root, bin, token string, env []string) Child {
	env = slices.DeleteFunc(slices.Clone(env), func(e string) bool { return strings.HasPrefix(e, "HW_TASK=") })
	return Child{Argv: []string{self, "go", token}, Env: append(env, "HW_GO_TEST_BIN="+bin), Dir: root}
}

// Compile is the one compilation of the core test binary of a run: a Sched's Prepare.
func Compile(root, bin, cache, gopath string) Child {
	return Child{Argv: []string{"go", "test", "-c", "-o", bin, "."}, Dir: filepath.Join(root, "core"), Env: goEnv(cache, "GOPATH="+gopath)}
}

func goEnv(cache string, more ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(e string) bool { return strings.HasPrefix(e, "GOFLAGS=") || strings.HasPrefix(e, "GIT_") })
	return append(append(env, "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOWORK=off", "GOCACHE="+cache), more...)
}

// run is one child of this process: its stdout and stderr, its exit, and whether the cap ended it.
func (g *GoTests) run(limit time.Duration, dir string, env []string, argv ...string) (string, int, bool) {
	return g.child(Child{Argv: argv, Env: env, Dir: dir, Cap: limit})
}

// child runs c with the caller's TMPDIR: a unix socket path holds 103 characters, and a level per child passes it.
func (g *GoTests) child(c Child) (string, int, bool) {
	c.Tmp = cmp.Or(g.Env("TMPDIR"), os.TempDir())
	d, err := os.MkdirTemp(g.Tmp, "c")
	if err != nil {
		return err.Error(), 126, false
	}
	r := c.Run(g.Host, d+"/o", g.Stop)
	out, _ := os.ReadFile(r.Out)
	errs, _ := os.ReadFile(r.Err)
	return string(out) + string(errs), r.Code, r.Cut
}

// Prepare names the cache, trims it, and makes the run's directory. The returned func removes it.
func (g *GoTests) Prepare() (func(), error) {
	if _, err := exec.LookPath("go"); err != nil {
		return nil, refuse(1, "no go toolchain on this machine, so the in-process suite that replaces the retired corpora cannot run")
	}
	c := Cache{Env: g.Env, Err: g.Err, Now: g.Host.Now}
	g.Cache = c.Default()
	if err := os.MkdirAll(g.Cache, 0o777); err != nil {
		return nil, refuse(1, "cannot create GOCACHE=%s", g.Cache)
	}
	c.Trim(g.Cache) // a lone partition too: the coverage measurements come through here
	var err error
	if g.Tmp, err = os.MkdirTemp(g.Env("TMPDIR"), "hw-go-test-core."); err != nil {
		return nil, refuse(1, "%v", err)
	}
	return func() { removeTree(g.Tmp) }, nil
}

// freshCore builds core/dist's hw-core when a source is newer: the revive cases run the real bin/ shims, which look there.
func (g *GoTests) freshCore() error {
	if g.Env("HW_CORE") != "" || runtime.GOOS == "windows" {
		return nil
	}
	core := filepath.Join(g.Root, "core")
	dest := filepath.Join(core, "dist", runtime.GOOS+"-"+runtime.GOARCH, "hw-core")
	if st, err := os.Stat(dest); err == nil && executable(dest) && !newerSource(core, st.ModTime()) {
		return nil
	}
	tmp := dest + "." + strconv.Itoa(os.Getpid())
	out, rc, _ := g.run(0, core, goEnv(g.Cache), "go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w -buildid=", "-o", tmp, ".")
	if rc != 0 || os.Rename(tmp, dest) != nil {
		os.Remove(tmp)
		return refuse(1, "%scould not build hw-core into %s for the revive cases", out, dest)
	}
	return nil
}

func newerSource(core string, than time.Time) bool {
	list, _ := files(core)
	return slices.ContainsFunc(list, func(e entry) bool {
		rel, _ := filepath.Rel(core, e.path)
		return !strings.HasPrefix(rel, "dist/") && (strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, ".txt") || filepath.Base(rel) == "go.mod") && e.mtime.After(than)
	})
}

// PlanShare is how many partitions run at once and the GOMAXPROCS of each.
func PlanShare(env func(string) string, cpus int) (atOnce, share int) {
	num := func(name string, def int) int {
		if n, err := strconv.Atoi(env(name)); err == nil && n > 0 {
			return n
		}
		return def
	}
	cpus = num("HW_GO_TEST_NCPU", cpus)
	atOnce = num("HW_GO_TEST_PARALLEL", max(cpus/2, 2))
	return atOnce, num("HW_GO_TEST_GOMAXPROCS", max(cpus/atOnce, 1))
}

// splitToken splits a case job, `<partition>=<case>+<case>`.
func splitToken(tok string) (name, cases string) {
	name, cases, _ = strings.Cut(tok, "=")
	return name, cases
}

// Run runs the tokens. batch is the `+a,b` form: go vet first, then all at once. A refusal is returned before anything runs.
func (g *GoTests) Run(tokens []string, batch bool) (int, error) {
	aliases := g.deps().alias
	for _, t := range tokens {
		name, cases := splitToken(t)
		if strings.Contains(t, "=") && (cases == "" || !slices.Contains(strings.Fields(g.Table.Keys["NARROW"]), corpusOf(aliases, name))) {
			return 2, refuse(2, "%s is not a case job: only the corpora of NARROW= in the table take <partition>=<case>+<case>", t)
		}
		if _, ok := g.row(name); !ok {
			return 2, refuse(2, "no partition named %s (have: %s)", name, strings.Join(g.names(), " "))
		}
	}
	// an executor's named partitions are held to the budget `--affected --run` holds them to
	if g.Env("HW_TASK") != "" {
		if est, budget := g.estimate(tokens), g.budget(); est > budget {
			var names []string
			for _, t := range tokens {
				n, _ := splitToken(t)
				names = append(names, n)
			}
			g.focusHint(names, "")
			return 75, refuse(75, "%s is estimated at %d s, over the %d s budget of an executor (touched_budget_seconds in setup/suite-data/test-budgets.json): the brainer runs whole partitions, one batch at a time. Run the one focused test instead: setup/heavy --tag <t> -- sh -c 'cd core && go test -count=1 -timeout 400s -run <TestName> .' (in the background, never piped to tail)", strings.Join(names, " "), est, budget)
		}
	}
	done, err := g.Prepare()
	if err != nil {
		return 1, err
	}
	defer done()
	if err := g.freshCore(); err != nil {
		return 1, err
	}
	// after the budget: a refused run widens nothing; a review worktree is cut sparse and the partitions read the goldens
	WidenSparse(g.Root, "", g.Err)
	if batch {
		t0 := g.Host.Now()
		if out, rc, _ := g.run(0, filepath.Join(g.Root, "core"), goEnv(g.Cache, "GOPATH="+g.Tmp+"/gopath"), "go", "vet", "./..."); rc != 0 {
			return 1, refuse(1, "%sgo vet ./... found problems in core/ (above): fix them, no partition ran", out)
		}
		fmt.Fprintf(g.Out, "ok - go-test-core: go vet ./... clean in %ds\n", g.since(t0))
	}
	if g.Bin != "" && !executable(g.Bin) { // the run's compilation failed: this one says why
		g.Bin = ""
	}
	if g.Bin == "" && g.Env("HW_GO_TEST_COVERDIR") == "" { // coverage is not instrumented by -c
		t0, bin := g.Host.Now(), g.Tmp+"/core.test"
		c := Compile(g.Root, bin, g.Cache, g.Tmp+"/gopath")
		if out, rc, _ := g.run(0, c.Dir, c.Env, c.Argv...); rc != 0 {
			return 1, refuse(1, "%sgo test -c failed in core/ (above): no partition ran", out)
		}
		if executable(bin) {
			g.Bin = bin
			fmt.Fprintf(g.Out, "ok - go-test-core: core test binary built once, in %ds\n", g.since(t0))
		}
	}
	if !batch {
		rc := 0
		for _, t := range tokens {
			share := g.Env("HW_GO_TEST_GOMAXPROCS") // the release cut's low-memory profile names it for a lone partition too
			if n, err := strconv.Atoi(share); err != nil || n <= 0 {
				share = ""
			}
			if code := g.partition(t, share, g.Out, g.Err); code != 0 {
				rc = code
			}
		}
		return rc, nil
	}
	atOnce, share := PlanShare(g.Env, runtime.NumCPU())
	outs, errs, codes := make([]strings.Builder, len(tokens)), make([]strings.Builder, len(tokens)), make([]int, len(tokens))
	order := make([]int, len(tokens))
	for i := range order {
		order[i] = i
	}
	seconds := func(i int) float64 { n, _ := splitToken(tokens[i]); r, _ := g.row(n); return r.Seconds }
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(seconds(b), seconds(a)) }) // longest first
	var wg sync.WaitGroup
	slot := make(chan struct{}, atOnce)
	for _, i := range order {
		slot <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slot; wg.Done() }()
			codes[i] = g.partition(tokens[i], strconv.Itoa(share), &outs[i], &errs[i])
		}()
	}
	wg.Wait()
	rc := 0
	for i := range tokens {
		io.WriteString(g.Out, outs[i].String())
		io.WriteString(g.Err, errs[i].String())
		if codes[i] != 0 {
			rc = codes[i]
		}
	}
	return rc, nil
}

func (g *GoTests) since(t time.Time) int { return int(g.Host.Now().Sub(t).Seconds()) }

// partition runs one token and judges it.
func (g *GoTests) partition(tok, share string, out, errs io.Writer) int {
	name, cases := splitToken(tok)
	row, _ := g.row(name)
	run, skip := g.Table.Filter(name)
	limit, err := time.ParseDuration(cmp.Or(g.Env("HW_GO_TEST_TIMEOUT"), "20m"))
	if err != nil {
		fmt.Fprintf(errs, "not ok - go-test-core: HW_GO_TEST_TIMEOUT is no go duration: %v\n", err)
		return 2
	}
	// the cap is counted in run time by Child, so go test's own wall clock is off: a frozen machine is not a red
	flags, bflags := []string{"-timeout", "0", "-v"}, []string{"-test.timeout", "0", "-test.v", "-test.count=1"}
	if dir := g.Env("HW_GO_TEST_COVERDIR"); dir != "" {
		flags = append(flags, "-coverprofile", dir+"/"+name+".cover", "-covermode=set")
	}
	if run != "" {
		flags, bflags = append(flags, "-run", run), append(bflags, "-test.run", run)
	}
	pkg := "." // only rest and rest-N select tests outside core/'s root package
	if isRest(name) {
		pkg = "./..."
		flags, bflags = append(flags, "-skip", skip), append(bflags, "-test.skip", skip)
	}
	env := append(os.Environ(), "HW_INPROC_ALL=1", "HW_GO_TEST_CORE=1") // MUTATION-ANCHOR: the switch and core/main_test.go's marker
	if row.Env != "-" {
		env = append(env, strings.Fields(row.Env)...)
	}
	if cases != "" {
		env = append(env, caseVar(g.Table, corpusOf(g.deps().alias, name))+"="+strings.ReplaceAll(cases, "+", " "))
	}
	if share != "" {
		env = append(env, "GOMAXPROCS="+share)
		flags = append(flags, "-p", share)
	}
	env = append(env, "GOCACHE="+g.Cache, "GOPATH="+g.Tmp+"/gopath", "CGO_ENABLED=0", "GOTOOLCHAIN=local")
	if g.Env("HW_MUTANT_CACHE") == "" { // without it core/ compiles every mutant again; Trim holds its cap
		env = append(env, "HW_MUTANT_CACHE="+mutantCache(g.Cache))
	}
	core := filepath.Join(g.Root, "core")
	once := func() (string, int) {
		capped := func(argv ...string) (string, int) {
			o, rc, cut := g.run(limit, core, env, argv...)
			if cut {
				return o + fmt.Sprintf("\ngo-test-core: test timed out after %s of run time\n", limit), 124
			}
			return o, rc
		}
		goTest := func(pkgs ...string) (string, int) {
			return capped(append(append([]string{"go", "test"}, flags...), pkgs...)...)
		}
		if g.Bin == "" {
			return goTest(pkg)
		}
		o, rc := capped(append([]string{g.Bin}, bflags...)...)
		if pkg == "./..." {
			all, _, _ := g.run(0, core, env, "go", "list", "./...")
			// the root package is the module's own path: every other one has a slash
			if subs := slices.DeleteFunc(strings.Fields(all), func(p string) bool { return !strings.Contains(p, "/") }); len(subs) > 0 {
				so, src := goTest(subs...)
				o, rc = o+so, cmp.Or(src, rc)
			}
		}
		return o, rc
	}
	t0 := g.Host.Now()
	o, rc := once()
	// RETRY= of the table: a red whose cause is load; the second run decides. A skip or an empty selection is never retried.
	if rc != 0 && slices.Contains(strings.Fields(g.Table.Keys["RETRY"]), name) {
		first := cmp.Or(firstRed.FindString(o), "exit")
		if o, rc = once(); rc == 0 {
			fmt.Fprintf(out, "RETRIED %s: the first run failed (%.200s) and the second passed\n", name, first)
		}
	}
	if dir := g.Env("HW_GO_TEST_LOGDIR"); dir != "" && os.MkdirAll(dir, 0o777) == nil {
		os.WriteFile(dir+"/"+name+".log", []byte(o), 0o666)
	}
	if rc != 0 {
		fmt.Fprint(errs, o)
		var failed []string
		for _, m := range failLine.FindAllStringSubmatch(o, -1) {
			failed = append(failed, "go-test-core: "+m[1])
		}
		slices.Sort(failed)
		for _, l := range slices.Compact(failed) {
			fmt.Fprintln(errs, l)
		}
		fmt.Fprintf(errs, "not ok - go-test-core: go test failed in core/ for partition %s (exit %d)\n", name, rc)
		return rc
	}
	// the gate's own refusals: an in-process test that skipped, or a selection of nothing, proved nothing
	var skipped []string
	for _, m := range skipLine.FindAllStringSubmatch(o, -1) {
		if inprocName.MatchString(m[1]) && !maySkip.MatchString(m[1]) {
			skipped = append(skipped, m[1])
		}
	}
	if len(skipped) > 0 {
		slices.Sort(skipped)
		fmt.Fprintf(errs, "%snot ok - go-test-core: partition %s ran with in-process test(s) SKIPPED (%s): go test over core/ proves nothing for them unless the switch is on (HW_INPROC_ALL=1)\n", o, name, strings.Join(slices.Compact(skipped), " "))
		return 1
	}
	ran := len(passLine.FindAllString(o, -1))
	if run != "" && ran == 0 {
		fmt.Fprintf(errs, "%snot ok - go-test-core: partition %s ran no test: its -run %s matches nothing in core/\n", o, name, run)
		return 1
	}
	job := ""
	if cases != "" {
		job = " (case job: " + strings.ReplaceAll(cases, "+", " ") + ")"
	}
	fmt.Fprintf(out, "ok - go-test-core: partition %s%s green (%d test(s) passed, in-process switch on) in %ds\n", name, job, ran, g.since(t0))
	return 0
}

func (g *GoTests) budget() int {
	b, _ := LoadBudgets(filepath.Join(g.Root, "setup/suite-data/test-budgets.json"))
	return int(b.Touched)
}

// ── what a change reaches ──

type deps struct {
	mapped []string
	alias  map[string][]string // by `@name`
	rules  []struct {
		re     *regexp.Regexp
		tokens []string
	}
	listed map[string][]string
	lines  []string // the path lines, in order
}

// deps is setup/suite-data/go-test-deps.txt, read once a run.
func (g *GoTests) deps() deps {
	g.once.Do(func() { g.table = g.loadDeps() })
	return g.table
}

func (g *GoTests) loadDeps() deps {
	d := deps{alias: map[string][]string{}, listed: map[string][]string{}}
	raw, _ := os.ReadFile(cmp.Or(g.Env("GO_TEST_DEPS"), filepath.Join(g.Root, "setup/suite-data/go-test-deps.txt")))
	for _, l := range strings.Split(string(raw), "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) == 0 || strings.HasPrefix(l, "#"):
		case strings.HasPrefix(l, "MAPPED "):
			d.mapped = append(d.mapped, f[1:]...)
		case strings.HasPrefix(l, "ALIAS ") && len(f) > 1:
			d.alias[f[1]] = f[2:]
		case strings.HasPrefix(l, "RULE\t"):
			if r := strings.Split(l, "\t"); len(r) > 2 {
				if re, err := regexp.Compile(r[1]); err == nil {
					d.rules = append(d.rules, struct {
						re     *regexp.Regexp
						tokens []string
					}{re, strings.Fields(r[2])})
				}
			}
		default:
			path, toks, _ := strings.Cut(l, "\t")
			d.listed[path] = strings.Fields(toks)
			d.lines = append(d.lines, path)
		}
	}
	return d
}

func corpusOf(alias map[string][]string, partition string) string {
	for a, parts := range alias {
		if slices.Contains(parts, partition) {
			return a[1:]
		}
	}
	return ""
}

func caseVar(t Partitions, corpus string) string {
	for _, f := range strings.Fields(t.Keys["CASES"]) {
		if c, v, ok := strings.Cut(f, ":"); ok && c == corpus {
			return v
		}
	}
	return ""
}

var casesFile = regexp.MustCompile(`^setup/tests/contract-hw/(launch-)?cases`)

// caseNames are the first fields of the lines of a cases-* file.
func caseNames(path string) (out []string) {
	raw, _ := os.ReadFile(path)
	for _, l := range strings.Split(string(raw), "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			n, _, _ := strings.Cut(l, "|")
			out = append(out, strings.TrimSpace(n))
		}
	}
	return out
}

// cases lists, per corpus, the case names its cases-* files hold.
func (g *GoTests) cases(d deps) map[string][]string {
	out := map[string][]string{}
	for _, p := range d.lines {
		if !casesFile.MatchString(p) {
			continue
		}
		for _, t := range d.listed[p] {
			if c, ok := strings.CutPrefix(t, "@"); ok {
				out[c] = append(out[c], caseNames(filepath.Join(g.Root, p))...)
			}
		}
	}
	return out
}

// estimate is the seconds of the tokens: the table's, and a case job's share of them.
func (g *GoTests) estimate(tokens []string) int {
	d := g.deps()
	all, narrow := g.cases(d), strings.Fields(g.Table.Keys["NARROW"])
	sum := 0
	for _, t := range tokens {
		name, cases := splitToken(t)
		r, _ := g.row(name)
		s := r.Seconds
		if c := corpusOf(d.alias, name); strings.Contains(t, "=") && slices.Contains(narrow, c) && len(all[c]) > 0 {
			k := len(strings.FieldsFunc(cases, func(r rune) bool { return r == '+' }))
			s = math.Ceil(s * float64(k*max(len(d.alias["@"+c]), 1)) / float64(len(all[c])))
		}
		sum += int(s)
	}
	return sum
}

var coreSource = regexp.MustCompile(`^core/.*\.go$`)

// Affected are the partitions a set of changed paths reaches, in table order: a name, or for a case job
// `<every partition of the corpus><TAB><case>+<case>`.
func (g *GoTests) Affected(paths []string) []string {
	d, cases := g.deps(), map[string]bool{}
	for corpus, names := range g.cases(d) {
		if slices.Contains(strings.Fields(g.Table.Keys["NARROW"]), corpus) {
			for _, n := range names {
				cases[corpus+" "+n] = true
			}
		}
	}
	common, contract := g.tableRe("COMMON"), g.tableRe("CONTRACT")
	moved := map[string]bool{}
	all := func() {
		for _, n := range g.names() {
			moved[n] = true
		}
	}
	emit := func(tok string) {
		switch {
		case tok == "-" || tok == "":
		case tok == "*":
			all()
		case tok[0] == '@':
			for _, p := range d.alias[tok] {
				moved[p] = true
			}
		default:
			moved[tok] = true
		}
	}
	claims := map[string]*regexp.Regexp{}
	for _, r := range g.Table.Rows {
		if re, err := regexp.Compile(r.Affects); err == nil && r.Affects != "-" {
			claims[r.Name] = re
		}
	}
	jobs := map[string][]string{} // corpus alias → the cases that alone move it
	for _, p := range paths {
		if p == "" {
			continue
		}
		_, err := os.Lstat(p)
		_, rerr := os.Lstat(filepath.Join(g.Root, p))
		gone := err != nil && rerr != nil
		claimed, known := false, false
		for name, re := range claims {
			if re.MatchString(p) {
				moved[name], claimed = true, true
			}
		}
		if toks, ok := d.listed[p]; ok {
			known = true
			narrowed, seg := "", strings.Split(p, "/")
			if !gone && len(seg) == 6 && strings.HasPrefix(seg[3], "golden") {
				for _, t := range toks {
					if strings.HasPrefix(t, "@") && cases[t[1:]+" "+seg[4]] {
						narrowed = t
					}
				}
			}
			for _, t := range toks {
				if t != narrowed {
					emit(t)
				}
			}
			if narrowed != "" && !slices.Contains(jobs[narrowed], seg[4]) {
				jobs[narrowed] = append(jobs[narrowed], seg[4])
			}
			if coreSource.MatchString(p) && !strings.HasSuffix(p, "_test.go") { // it compiles the package
				for _, n := range g.names() {
					if isRest(n) {
						moved[n] = true
					}
				}
			}
		}
		for _, r := range d.rules {
			if r.re.MatchString(p) {
				for _, t := range r.tokens {
					emit(t)
				}
				known = true
			}
		}
		if known || claimed {
			continue
		}
		under := slices.ContainsFunc(d.mapped, func(m string) bool { return strings.HasPrefix(p, m) })
		if gone && !coreSource.MatchString(p) {
			fmt.Fprintf(g.Err, "go-test-core: WARN: --affected: %s no longer exists and no partition reads it, so it moves no partition\n", p)
			continue
		}
		if under || common != nil && common.MatchString(p) || contract != nil && contract.MatchString(p) {
			why := "every in-process test reads it (COMMON or CONTRACT in the table)"
			if under {
				why = "setup/suite-data/go-test-deps.txt does not list it (regenerate: setup/measure/go-test-deps.py)"
			}
			fmt.Fprintf(g.Err, "go-test-core: --affected: %s queues every partition: %s\n", p, why)
			all()
		}
	}
	lines := map[string]string{}
	for corpus, names := range jobs {
		parts := d.alias[corpus]
		if len(parts) > 0 && !slices.ContainsFunc(parts, func(n string) bool { return moved[n] }) {
			lines[parts[0]] = strings.Join(parts, " ") + "\t" + strings.Join(names, "+")
		}
	}
	var out []string
	for _, n := range g.names() {
		if moved[n] {
			out = append(out, n)
		} else if l := lines[n]; l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (g *GoTests) tableRe(key string) *regexp.Regexp {
	if g.Table.Keys[key] == "" {
		return nil
	}
	re, _ := regexp.Compile(g.Table.Keys[key])
	return re
}

// PathList reads the file of changed paths `--affected` takes, and refuses one that is not such a list.
func (g *GoTests) PathList(arg string) ([]string, error) {
	spell := `Write the paths, then pass that file: git diff --name-only "$(git merge-base HEAD main)" > /tmp/changed; bash setup/go-test-core.sh --affected /tmp/changed`
	if strings.HasSuffix(arg, ".go") || strings.HasSuffix(arg, ".sh") {
		return nil, refuse(2, "--affected takes a FILE OF CHANGED PATHS (one per line), not a source file: %s. %s", arg, spell)
	}
	raw, err := os.ReadFile(arg)
	if arg == "" || err != nil {
		return nil, refuse(2, "--affected needs a readable file of changed paths")
	}
	paths := lines(string(raw))
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil {
			continue
		}
		if _, err := os.Lstat(filepath.Join(g.Root, p)); err == nil {
			continue
		}
		known := func(all ...string) bool { // deleted here, or a path only another ref has
			c := command(g.Root, "git", append(append([]string{"log"}, all...), "-1", "--format=%h", "--", p)...)
			c.Env = append(c.Env, "GIT_LITERAL_PATHSPECS=1")
			out, _ := c.Output()
			return len(out) > 0
		}
		if !known() && !known("--all") {
			return nil, refuse(2, "--affected takes a FILE OF CHANGED PATHS (one per line), and %s has a line that is not a path this worktree has or git tracks: %s — that is source, not paths. %s", arg, p, spell)
		}
	}
	return paths, nil
}

// callersMax: a name more tests than this call selects none; the batch is theirs.
const callersMax = 50

// callers are the tests of core/'s root package that call one of names.
func (g *GoTests) callers(names []string) (out []string) {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	found, runnable := map[string][]string{}, map[string]int{}
	list, _ := filepath.Glob(filepath.Join(g.Root, "core/*_test.go"))
	for _, path := range list {
		f, _ := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if f == nil {
			continue
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(fn.Name.Name, "Test") {
				continue
			}
			seen := map[string]bool{}
			ast.Inspect(fn, func(n ast.Node) bool {
				var e ast.Expr
				switch x := n.(type) {
				case *ast.CallExpr:
					e = x.Fun
				case *ast.IndexExpr:
					e = x.X
				}
				if s, ok := e.(*ast.SelectorExpr); ok {
					e = s.Sel
				}
				if id, ok := e.(*ast.Ident); ok && want[id.Name] && !seen[id.Name] {
					seen[id.Name] = true
					found[id.Name] = append(found[id.Name], fn.Name.Name)
					if !inprocName.MatchString(fn.Name.Name) {
						runnable[id.Name]++
					}
				}
				return true
			})
		}
	}
	for n, tests := range found {
		if runnable[n] > callersMax {
			fmt.Fprintf(g.Err, "go-test-core: left to the batch gate: the %d tests that call %s (over %d), so that name selects none here\n", runnable[n], n, callersMax)
			continue
		}
		out = append(out, tests...)
	}
	return out
}

var testFunc = regexp.MustCompile(`(?m)^func (Test[A-Za-z0-9_]*)\(`)

func testsIn(path string) (out []string) {
	raw, _ := os.ReadFile(path)
	for _, m := range testFunc.FindAllStringSubmatch(string(raw), -1) {
		out = append(out, m[1])
	}
	return out
}

// FocusNames are the Test functions a change reaches when its batch is too big: those of its test files and the tests
// that call a changed function. focus runs here; left are the in-process ones, the batch's.
func (g *GoTests) FocusNames(paths []string) (focus, left []string) {
	var names []string
	for _, p := range paths {
		switch {
		case !strings.HasSuffix(p, ".go"):
		case strings.HasPrefix(p, "core/internal/"):
			list, _ := filepath.Glob(filepath.Join(g.Root, filepath.Dir(p), "*_test.go"))
			for _, f := range list {
				names = append(names, testsIn(f)...)
			}
		case strings.HasPrefix(p, "core/") && strings.Count(p, "/") == 1:
			names = append(names, testsIn(filepath.Join(g.Root, strings.TrimSuffix(strings.TrimSuffix(p, ".go"), "_test")+"_test.go"))...)
		}
	}
	funcs, err := ChangedFuncs(g.Root, paths)
	if err != nil {
		fmt.Fprintf(g.Err, "go-test-core: the changed functions cannot be read, so no caller is selected: %v\n", err)
	}
	names = append(names, g.callers(funcs)...)
	slices.Sort(names)
	for _, n := range slices.Compact(names) {
		if inprocName.MatchString(n) {
			left = append(left, n)
		} else {
			focus = append(focus, n)
		}
	}
	return focus, left
}

// focusRun is one `go test -run` of names under a time cap, in a heavy slot unless already inside one.
func (g *GoTests) focusRun(names []string) int {
	rx := "^(" + strings.Join(names, "|") + ")$"
	fmt.Fprintf(g.Err, "go-test-core: running the focused tests instead: %d Test* (-run '%s', -timeout 400s)\n", len(names), rx)
	script, words := `cd core && go test -count=1 -timeout 400s -run "$1" . $([ ! -d internal ] || echo ./internal/...)`, []string{"_", rx}
	if sparsePattern(g.Root) != "" { // widened inside the slot: a heavy that refuses leaves a sparse tree as it was
		self, err := os.Executable()
		if err != nil {
			fmt.Fprintln(g.Err, "not ok - go-test-core: "+err.Error())
			return 1
		}
		script, words = `"$2" sparse-widen . || exit 1; `+script, append(words, self)
	}
	argv := append([]string{"sh", "-c", script}, words...)
	if heavy := filepath.Join(g.Root, "setup/heavy"); g.Env("HW_HEAVY_RUNNING") != "1" && executable(heavy) {
		argv = append([]string{"bash", heavy, "--tag", "gtc-focus", "--"}, argv...)
	}
	done, err := g.Prepare()
	if err != nil {
		fmt.Fprintln(g.Err, "not ok - go-test-core: "+err.Error())
		return 1
	}
	defer done()
	// streamed: setup/heavy's wait for a slot and minutes of tests are read as they happen
	_, rc, _ := g.child(Child{Argv: argv, Env: goEnv(g.Cache), Dir: g.Root, Stdout: g.Out, Stderr: g.Err})
	return rc
}

// focusHint prints, for the contract partitions asked for, the focused command of each cases file of their corpus.
func (g *GoTests) focusHint(partitions []string, prefix string) {
	d := g.deps()
	type group struct {
		corpus, run string
		parts       []string
		seconds     float64
	}
	var groups []*group
	var others []string
	for _, n := range partitions {
		c := corpusOf(d.alias, n)
		r, _ := g.row(n)
		if c == "" || caseVar(g.Table, c) == "" {
			others = append(others, n)
			continue
		}
		i := slices.IndexFunc(groups, func(x *group) bool { return x.corpus == c })
		if i < 0 {
			i, groups = len(groups), append(groups, &group{corpus: c, run: r.Run})
		}
		groups[i].parts, groups[i].seconds = append(groups[i].parts, n), groups[i].seconds+r.Seconds
	}
	for _, x := range groups {
		fmt.Fprintf(g.Err, "go-test-core: %s (%s, %g s together) has a focused form, one slice per cases file (run from the repo root, in the background, never piped to tail):\n", x.corpus, strings.Join(x.parts, " "), x.seconds)
		for _, f := range d.lines {
			path := filepath.Join(g.Root, f)
			if !casesFile.MatchString(f) || !slices.Contains(d.listed[f], "@"+x.corpus) || !regularFile(path) {
				continue
			}
			fmt.Fprintf(g.Err, "  %s%s=\"$(awk -F'|' '!/^[[:space:]]*(#|$)/ {printf \"%%s \", $1}' %s)\" setup/heavy --tag <t> -- sh -c 'cd core && HW_GO_TEST_CORE=1 HW_INPROC=1 go test -count=1 -timeout 400s -run \"%s\" .'     # %d cases\n",
				prefix, caseVar(g.Table, x.corpus), f, strings.ReplaceAll(x.run, "$", `\$`), len(caseNames(path)))
		}
	}
	if len(others) > 0 {
		fmt.Fprintf(g.Err, "go-test-core: no case slice for %s (a mutant job or rest: name the test your change reaches with -run, or leave it to the brainer's batch)\n", strings.Join(others, " "))
	}
}

func regularFile(path string) bool {
	i, err := os.Stat(path)
	return err == nil && i.Mode().IsRegular()
}

// RunAffected runs what Affected printed as one batch. Over budget, an executor tries focused tests, but they don't
// cover the affected partitions: even a focused pass returns 75.
func (g *GoTests) RunAffected(partitions, paths []string) (int, error) {
	var tokens, names []string
	for _, l := range partitions {
		first, cases, _ := strings.Cut(l, "\t")
		n, _, _ := strings.Cut(first, " ")
		names = append(names, first)
		if cases != "" {
			n += "=" + cases
		}
		tokens = append(tokens, n)
	}
	if len(tokens) == 0 {
		fmt.Fprintln(g.Err, "go-test-core: --run: the change reaches no partition, so there is nothing to run")
		return 0, nil
	}
	est := g.estimate(tokens)
	fmt.Fprintf(g.Err, "go-test-core: estimated %d s over %d partitions\n", est, len(partitions))
	if budget := g.budget(); g.Env("HW_TASK") != "" && est > budget {
		fmt.Fprintf(g.Err, "go-test-core: the affected batch is estimated at %d s, over the %d s budget (touched_budget_seconds in setup/suite-data/test-budgets.json): the brainer runs batches. If the change moves a line many contract goldens share, bless them in one step: bash setup/go-test-core.sh --bless <patterns> (see --help; the brainer runs it).\n", est, budget)
		fmt.Fprintf(g.Err, "go-test-core: NOT RUN here, left to the train (affected partitions): %s\n", strings.Join(names, " "))
		g.focusHint(names, "")
		focus, left := g.FocusNames(paths)
		if len(left) > 0 {
			fmt.Fprintf(g.Err, "go-test-core: NOT RUN here, left to the batch gate (in-process tests of the change or calling it): %s\n", strings.Join(left, " "))
		}
		if len(focus) == 0 {
			return 75, refuse(75, "no test of a changed core/*_test.go or core/X_test.go, nor one selected by a changed function, can run focused (in-process ones are the batch's), so there is nothing to run here: name the test your change reaches: setup/heavy --tag <t> -- sh -c 'cd core && go test -count=1 -timeout 400s -run <TestName> .' (from the repo root, in the background, never piped to tail)")
		}
		if rc := g.focusRun(focus); rc != 0 {
			return rc, nil
		}
		return 75, nil
	}
	fmt.Fprintf(g.Err, "go-test-core: running the affected batch: setup/go-test-core.sh +%s\n", strings.Join(tokens, ","))
	return g.Run(tokens, true)
}

// ── one test ──

// Focus runs one test on this tree and, with a ref, on that ref's tree: is a red this branch's, or the base's?
func (g *GoTests) Focus(ref, run, pkg string) (int, error) {
	sha := ""
	if ref != "" {
		out, err := command(g.Root, "git", "rev-parse", "--verify", "-q", ref+"^{commit}").Output()
		if sha = strings.TrimSpace(string(out)); err != nil {
			return 2, refuse(2, "--base: %s is no commit of %s", ref, g.Root)
		}
	}
	done, err := g.Prepare()
	if err != nil {
		return 1, err
	}
	defer done()
	one := func(core string) (word string, rc int, out string, secs int) {
		t0 := g.Host.Now()
		out, rc, _ = g.run(0, core, goEnv(g.Cache), "go", "test", "-v", "-count=1", "-timeout", "10m", "-run", run, pkg)
		// -v so a skip shows: Go prints `ok` for a package whose selected tests all skipped, and that is not green
		switch {
		case rc == 0 && strings.Contains(out, "no tests to run"):
			word = "none"
		case rc == 0 && !passLine.MatchString(out):
			word = "skipped"
		case rc == 0:
			word = "green"
		default:
			word = "red"
		}
		return word, rc, out, g.since(t0)
	}
	var base, baseOut string
	var baseSecs int
	if ref != "" {
		tree := g.Tmp + "/base"
		if err := baseTree(g.Root, sha, tree); err != nil {
			return 1, refuse(1, "--base: could not clone %s", sha)
		}
		base, _, baseOut, baseSecs = one(tree + "/core")
	}
	WidenSparse(g.Root, "", g.Err)
	now, rc, out, secs := one(filepath.Join(g.Root, "core"))
	fmt.Fprintf(g.Err, "go-test-core: %s-run %s\n", strings.Repeat("--base ", min(len(ref), 1)), run)
	if ref != "" {
		fmt.Fprintf(g.Err, "  %s (%.9s): %s (%ds)\n", ref, sha, base, baseSecs)
	}
	fmt.Fprintf(g.Err, "  this tree: %s (%ds)\n", now, secs)
	if base == "red" {
		printTail(g.Err, "base", baseOut)
	}
	switch now {
	case "red":
		printTail(g.Err, "this", out)
	case "none":
		return 1, refuse(1, "-run %s selects no test on this tree", run)
	case "skipped":
		return 1, refuse(1, "-run %s ran zero tests on this tree: every selected test SKIPPED (an opt-in corpus test needs its switch, e.g. HW_INPROC=1 or HW_C848_CASES=<case>), and a skip is not green", run)
	}
	return rc, nil
}
