package suite

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBudget(t *testing.T) {
	t.Parallel()
	b := Budgets{Threshold: 2}
	b.Files = map[string]struct {
		Exit    int     `json:"exit"`
		Seconds float64 `json:"seconds"`
	}{"a": {Seconds: 2}, "b": {Seconds: 2.001}}
	if !b.Fast("a") || b.Fast("b") || !b.Fast("unmeasured") {
		t.Error("fast is at or under the threshold")
	}
	if got := b.FastBudget("unmeasured", 1); got != 3*time.Second {
		t.Errorf("floor %v", got)
	}
	if got := b.FastBudget("a", 3); got != 12*time.Second {
		t.Errorf("twice own, factored %v", got)
	}
	if got := b.FastBudget("unmeasured", 3); got != 9*time.Second {
		t.Errorf("the factor multiplies the floor too: %v", got)
	}
	for _, c := range []struct {
		env  map[string]string
		want int
	}{{nil, 1}, {map[string]string{"CI": "true"}, 3}, {map[string]string{"CI": "true", "HW_TEST_BUDGET_FACTOR": "5"}, 5}, {map[string]string{"HW_TEST_BUDGET_FACTOR": "05"}, 1},
		{map[string]string{"GITHUB_ACTIONS": "true"}, 3}, {map[string]string{"CI": "false"}, 1}, {map[string]string{"CI": "true", "HW_TEST_BUDGET_FACTOR": "1"}, 1},
		{map[string]string{"HW_TEST_BUDGET_FACTOR": "0"}, 1}, {map[string]string{"HW_TEST_BUDGET_FACTOR": "x2"}, 1}} {
		if got := Factor(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: %d", c.env, got)
		}
	}
}

func TestBudgetDecision(t *testing.T) {
	t.Parallel()
	// Synthetic inputs. recorded-at uses the 3 s wall / 1 s CPU row for
	// 02-placement-and-manifest.sh from timings-2.6.0.tsv; load 2 is chosen.
	quiet, busy := budgetLoad{200, 14, 0}, budgetLoad{900, 14, 0}
	for _, tt := range []struct {
		name      string
		wall, cpu time.Duration // integer milliseconds
		load      budgetLoad
		want      budgetVerdict
	}{
		{"wall-under", 2999, 1000, quiet, budgetVerdict{0, "wall", "within-budget"}},
		{"recorded-at", 3000, 1000, quiet, budgetVerdict{0, "wall", "within-budget"}},
		{"wall-over-with-compute", 3001, 3001, quiet, budgetVerdict{1, "wall", "unsaturated"}},
		{"grace-under", 3749, 3000, quiet, budgetVerdict{0, "grace", "waiting"}},
		{"grace-at", 3750, 3000, quiet, budgetVerdict{0, "grace", "waiting"}},
		{"grace-over", 3751, 3000, quiet, budgetVerdict{1, "wall", "unsaturated"}},
		{"given-busy", 4000, 3000, busy, budgetVerdict{0, "cpu", "saturated"}},
		{"given-quiet", 4000, 3000, quiet, budgetVerdict{1, "wall", "unsaturated"}},
		{"load-under", 4000, 3000, budgetLoad{699, 14, 0}, budgetVerdict{1, "wall", "unsaturated"}},
		{"load-at", 4000, 3000, budgetLoad{700, 14, 0}, budgetVerdict{1, "wall", "unsaturated"}},
		{"load-over", 4000, 3000, budgetLoad{701, 14, 0}, budgetVerdict{0, "cpu", "saturated"}},
		{"cpu-under", 7000, 5999, busy, budgetVerdict{0, "cpu", "saturated"}},
		{"cpu-at", 7000, 6000, busy, budgetVerdict{0, "cpu", "saturated"}},
		{"cpu-over", 7000, 6001, busy, budgetVerdict{1, "cpu", "saturated"}},
		{"probe-under", 4000, 3000, budgetLoad{200, 14, 129}, budgetVerdict{1, "wall", "unsaturated"}},
		{"probe-at", 4000, 3000, budgetLoad{200, 14, 130}, budgetVerdict{0, "cpu", "contended-now"}},
		{"probe-over", 4000, 3000, budgetLoad{200, 14, 131}, budgetVerdict{0, "cpu", "contended-now"}},
		{"probe-only", 4000, 3000, budgetLoad{0, 0, 130}, budgetVerdict{0, "cpu", "contended-now"}},
		{"missing-load", 4000, 3000, budgetLoad{}, budgetVerdict{1, "wall", "load-unknown"}},
		{"invalid-cpu-count", 4000, 3000, budgetLoad{900, -1, 0}, budgetVerdict{1, "wall", "load-unknown"}},
		{"missing-cpu", 4000, 0, busy, budgetVerdict{1, "wall", "cpu-unmeasurable"}},
	} {
		got := decideBudget(tt.wall*time.Millisecond, tt.cpu*time.Millisecond, 3000*time.Millisecond, tt.load)
		if got != tt.want {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestBudgetLoadScale(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		load, cpus, probe string
		cap, want         int
	}{
		{"0.5", "14", "", 3, 1}, {"30", "14", "", 3, 3}, {"30", "14", "", 2, 2},
		{"1", "14", "105", 3, 1}, {"1", "14", "129", 3, 1}, {"1", "14", "130", 3, 2},
		{"1", "14", "250", 3, 3}, {"2.01", "2", "", 3, 2}, {"2,00", "2", "", 3, 1}, {"invalid", "14", "invalid", 3, 1},
	} {
		env := map[string]string{"HW_TEST_LOAD1": tt.load, "HW_TEST_NCPU": tt.cpus, "HW_TEST_PROBE": tt.probe}
		got := LoadScale(func(k string) string { return env[k] }, func() (float64, bool) {
			t.Fatal("read live load on a simulated machine")
			return 0, false
		}, tt.cap)
		if got != tt.want {
			t.Errorf("%+v: got %d", tt, got)
		}
	}
}

func TestCacheSeedsPrivateCopyWithBoundedFallback(t *testing.T) {
	cp, err := exec.LookPath("cp")
	if err != nil {
		t.Fatal(err)
	}
	root, bin := t.TempDir(), t.TempDir()
	src := filepath.Join(root, "shared")
	write(t, src, "a/dep", "warm")
	write(t, bin, "cp", fmt.Sprintf("#!/usr/bin/env python3\nimport os,sys\nif sys.argv[1] == '-cR': sys.exit(1)\nos.execv(%q,[%q]+sys.argv[1:])\n", cp, cp))
	if err := os.Chmod(bin+"/cp", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	limit := "0"
	c := Cache{Env: func(string) string { return limit }}
	cold, warm := filepath.Join(root, "cold"), filepath.Join(root, "warm")
	if err := c.SeedMutants(src, cold); err != nil || exists(filepath.Join(cold, "a/dep")) {
		t.Fatalf("oversize seed was copied: %v", err)
	}
	limit = "1"
	if err := c.SeedMutants(src, warm); err != nil || read(filepath.Join(warm, "a/dep")) != "warm" {
		t.Fatalf("small seed was not copied: %v", err)
	}
	write(t, warm, "a/dep", "mutated")
	if read(filepath.Join(src, "a/dep")) != "warm" {
		t.Fatal("the mutant wrote into the shared cache")
	}
}

func TestCacheSeedKeepsTheControlDependencyWarm(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "go.mod", "module gm\n\ngo 1.22\n")
	write(t, root, "dep/dep.go", "package dep\nfunc Value() int { return 1 }\n")
	write(t, root, "module.go", "package gm\nimport \"gm/dep\"\nfunc Value() int { return dep.Value() }\n")
	control, mutant := filepath.Join(root, "control"), filepath.Join(root, "mutant")
	build := func(cache string) string {
		t.Helper()
		cmd := exec.Command("go", "build", "-trimpath", "-v", ".")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOCACHE="+cache)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("build: %v\n%s", err, out)
		}
		return string(out)
	}
	if first := build(control); !slices.Contains(strings.Fields(first), "gm/dep") {
		t.Fatalf("the control did not build the fresh dependency: %q", first)
	}
	_, before := files(control)
	if err := (Cache{Env: func(string) string { return "" }}).SeedMutants(control, mutant); err != nil {
		t.Fatal(err)
	}
	write(t, root, "module.go", "package gm\nimport \"gm/dep\"\nfunc Value() int { return dep.Value() + 1 }\n")
	seen := strings.Fields(build(mutant))
	if slices.Contains(seen, "gm/dep") || !slices.Contains(seen, "gm") {
		t.Fatalf("mutant rebuilt its dependency or did not compile: %v", seen)
	}
	if _, after := files(control); before != after {
		t.Fatalf("the control cache changed size: %d → %d", before, after)
	}
}

func TestCacheTrimsMutantBinsOldestFirstAtStart(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cache := filepath.Join(root, "hw-go-cache.v2")
	if err := os.Mkdir(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	limit := "3"
	c := Cache{Env: func(k string) string {
		switch k {
		case "HW_TEST_MUTCACHE_CAP_MB":
			return limit
		case "HW_TEST_DISK_LOW_GB":
			return "0"
		}
		return ""
	}, Now: func() time.Time { return now }, Err: io.Discard, open: func() openPaths { return openPaths{"/fixture": {}} }}
	c.Trim(cache) // no mutant directory is harmless
	if _, err := os.Stat(mutantCache(cache)); !os.IsNotExist(err) {
		t.Fatalf("trim made a missing mutant directory: %v", err)
	}
	for i := 1; i <= 5; i++ {
		name := fmt.Sprintf("f%d", i)
		write(t, mutantCache(cache), name, strings.Repeat("x", 1<<20))
		stamp := now.Add(time.Duration(i-80) * time.Minute)
		if err := os.Chtimes(filepath.Join(mutantCache(cache), name), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	left := func(want string) {
		t.Helper()
		entries, err := os.ReadDir(mutantCache(cache))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		if got := strings.Join(names, " "); got != want {
			t.Fatalf("mutant bins left %q, want %q", got, want)
		}
	}
	c.Trim(cache)
	left("f1 f2 f3 f4 f5") // the start trim runs at most once a minute
	now = now.Add(2 * time.Minute)
	c.Trim(cache)
	left("f3 f4 f5")
	now = now.Add(2 * time.Minute)
	c.Trim(cache)
	left("f3 f4 f5") // at the cap
	limit = "2"
	now = now.Add(2 * time.Minute)
	c.Trim(cache)
	left("f4 f5")
	write(t, mutantCache(cache), "reader", "x") // another run may have opened it after our look at the open files
	limit = "0"
	now = now.Add(2 * time.Minute)
	c.Trim(cache)
	left("reader")
}

func TestDirectoryLockIsFreeOnceReleased(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f, ok := directoryLock(dir)
	if !ok {
		t.Fatal("no lock on a free directory")
	}
	child, err := syscall.Dup(int(f.Fd())) // what a process forked at that moment holds
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(child)
	unlock(f)
	again, ok := directoryLock(dir)
	if !ok {
		t.Fatal("a released directory stays locked by a child's copy of the descriptor")
	}
	unlock(again)
}

// A subject run alone must not ask a foreman-dev left over from another revision.
func TestSuiteSupportRebuildsAStaleBinary(t *testing.T) {
	t.Parallel()
	text := read("../../../setup/tests/_common.sh")
	from := strings.Index(text, "\n_suite_support() {")
	if from < 0 {
		t.Fatal("no _suite_support in _common.sh")
	}
	fn := text[from : from+strings.Index(text[from:], "\n}\n")+3]
	root := t.TempDir()
	dev := "core/dist/dev/foreman-dev"
	write(t, root, dev, "#!/bin/sh\necho stale\n")
	write(t, root, "given", "#!/bin/sh\necho given $*\n")
	write(t, root, "setup/runner", "#!/usr/bin/env python3\nimport os, pathlib\nassert os.environ['TMPDIR'] == '/tmp'\n(pathlib.Path(__file__).parent.parent / "+fmt.Sprintf("%q", dev)+").write_text('#!/bin/sh\\necho fresh $*\\n')\n")
	for _, f := range []string{dev, "given", "setup/runner"} {
		if err := os.Chmod(filepath.Join(root, f), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for given, want := range map[string]string{"": "fresh suite-support load-scale 3\n", filepath.Join(root, "given"): "given suite-support load-scale 3\n"} {
		cmd := exec.Command("bash", "-c", fn+"_suite_support load-scale 3")
		cmd.Env = append(os.Environ(), "ROOT="+root, "HW_GOCACHE_DEFAULT="+root, "TEST_HW_SUITE_SUPPORT="+given)
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
			t.Errorf("given %q: got %q, want %q (%v)", given, out, want, err)
		}
	}
}

func TestPrunePreservesLiveAndVersionedEntries(t *testing.T) {
	t.Parallel()
	now := time.Now().Truncate(time.Second)
	outside := t.TempDir()
	write(t, outside, "untouched", "keep")
	fixture := func() string {
		root := t.TempDir()
		for _, name := range []string{"old/file", "young/file", "held/file", "results.v1/data", "hw-go-cache.v2/already-built", "hw-mutant-bins.v1/bin", "scratch/content-is-not-a-report"} {
			write(t, root, name, "data")
			when := now.Add(-48 * time.Hour)
			if strings.HasPrefix(name, "young/") {
				when = now.Add(-time.Hour)
			}
			for _, p := range []string{filepath.Join(root, name), filepath.Dir(filepath.Join(root, name))} {
				if err := os.Chtimes(p, when, when); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := os.Symlink(outside, filepath.Join(root, "old", "external")); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(root, "old"), now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
			t.Fatal(err)
		}
		return realDir(root)
	}
	left := func(root string) string {
		children, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, d := range children {
			names = append(names, d.Name())
		}
		return strings.Join(names, ",")
	}
	root := fixture()
	list := filepath.Join(t.TempDir(), "list")
	var log strings.Builder
	c := Cache{Env: func(string) string { return "" }, Now: func() time.Time { return now }, Err: &log}
	held := openPaths{filepath.Join(root, "held", "file"): {}}
	p, ok := directoryLock(root)
	if !ok {
		t.Fatal("could not hold fixture root")
	}
	c.pruneSuite(root, 24, list, held)
	p.Close()
	if got := left(root); !strings.Contains(got, "old") {
		t.Fatalf("a live lock lost its old entry: %s", got)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	c.pruneSuite(alias, 24, list, held)
	if got := left(root); !strings.Contains(got, "old") {
		t.Fatalf("a symlink root was followed: %s", got)
	}
	// Prove the clock is used, independently of the fixture's wall-clock ages.
	c.Now = func() time.Time { return now.Add(-47 * time.Hour) }
	c.pruneSuite(root, 24, list, held)
	if got := left(root); !strings.Contains(got, "old") {
		t.Fatalf("prune ignored the injected clock: %s", got)
	}
	c.Now = func() time.Time { return now }
	log.Reset()
	c.pruneSuite(root, 24, list, held)
	const want = "held,hw-go-cache.v2,hw-mutant-bins.v1,results.v1,young"
	if got := left(root); got != want {
		t.Fatalf("NEW left %s, want %s", got, want)
	}
	if out := read(list); !strings.Contains(out, "\t"+root+"/old\n") || !strings.Contains(out, "\t"+root+"/scratch\n") ||
		strings.Count(out, "\n") != 2 || strings.Contains(out, "external") || strings.Contains(out, "content-is-not-a-report") {
		t.Fatalf("prune list: %q", out)
	}
	if s := log.String(); !strings.Contains(s, "removed 2 of 2") || !strings.Contains(s, "1 held") || strings.Contains(s, "content-is-not-a-report") {
		t.Fatalf("prune summary: %q", s)
	}
	if read(filepath.Join(outside, "untouched")) != "keep" {
		t.Fatal("nested symlink led the prune outside the root")
	}
}

func TestPruneOrdinaryCacheOnlyWhenLowWithLiveProof(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"enough-disk", "low-disk", "no-lsof-answer"} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
			home := realDir(t.TempDir())
			env := map[string]string{"HOME": home, "HW_TEST_DISK_LOW_GB": "30", "HW_TEST_GOBUILD_STALE_MIN": "60"}
			c := Cache{Env: func(k string) string { return env[k] }, Now: func() time.Time { return now }, Err: io.Discard}
			cache, root, outside := c.ordinaryGoCache(), c.tmpRoot(), t.TempDir()
			write(t, outside, "file", "untouched")
			if old := now.Add(-2 * time.Hour); os.Chtimes(filepath.Join(outside, "file"), old, old) != nil {
				t.Fatal("could not age the outside file")
			}
			for _, file := range []string{"old", "held", "young"} {
				write(t, cache, file, file)
				when := now.Add(-2 * time.Hour)
				if file == "young" {
					when = now.Add(-time.Minute)
				}
				if err := os.Chtimes(filepath.Join(cache, file), when, when); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(outside, filepath.Join(cache, "external")); err != nil {
				t.Fatal(err)
			}
			write(t, root, "young", "young")
			p := pruneProbes{free: func(string) (int64, bool) {
				if name == "enough-disk" {
					return 30 << 30, true
				}
				return 29 << 30, true
			}, held: func() openPaths {
				if name == "no-lsof-answer" {
					return nil
				}
				return openPaths{filepath.Join(cache, "held"): {}}
			}, owners: func() []byte { return nil }}
			c.prune(root, "", filepath.Join(home, "no-runs"), p)
			_, oldErr := os.Stat(filepath.Join(cache, "old"))
			if (oldErr == nil) != (name != "low-disk") {
				t.Errorf("old cache entry: stat error %v", oldErr)
			}
			for _, file := range []string{"held", "young", "external"} {
				if _, err := os.Lstat(filepath.Join(cache, file)); err != nil {
					t.Error(err)
				}
			}
			if read(filepath.Join(outside, "file")) != "untouched" {
				t.Fatal("cache sweep followed a symlink")
			}
		})
	}
}

func TestPruneRunTempsNeedsBothLivenessReadings(t *testing.T) {
	t.Parallel()
	root := filepath.Join(realDir(t.TempDir()), "hw-run-tmp")
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	stale := now.Add(-48 * time.Hour)
	for i := 1; i <= 4; i++ {
		name := fmt.Sprintf("20261227-120000-%d", i)
		write(t, root, name+"/entry", "fixture")
		if err := os.Chtimes(filepath.Join(root, name), stale, stale); err != nil {
			t.Fatal(err)
		}
		if i < 4 {
			if err := os.Chtimes(filepath.Join(root, name, "entry"), stale, stale); err != nil {
				t.Fatal(err)
			}
		}
	}
	dead := filepath.Join(root, "20261227-120000-1")
	held := openPaths{filepath.Join(root, "20261227-120000-2/entry"): {}}
	owners := []byte("TMPDIR=" + filepath.Join(root, "20261227-120000-3"))
	trimRunTemps(root, "", now.Add(-24*time.Hour), nil, owners)
	trimRunTemps(root, "", now.Add(-24*time.Hour), held, nil)
	if _, err := os.Stat(dead); err != nil {
		t.Fatalf("missing liveness evidence allowed deletion: %v", err)
	}
	trimRunTemps(root, "", now.Add(-24*time.Hour), held, owners)
	if _, err := os.Stat(dead); !os.IsNotExist(err) {
		t.Fatalf("a finished run was not removed: %v", err)
	}
	for i := 2; i <= 4; i++ {
		if _, err := os.Stat(filepath.Join(root, fmt.Sprintf("20261227-120000-%d", i))); err != nil {
			t.Error(err)
		}
	}
}

func TestPartitionFilter(t *testing.T) {
	t.Parallel()
	r := t.TempDir()
	write(t, r, "p", table)
	p, err := LoadPartitions(r + "/p")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, run, skip string }{
		{"t4", "^TestT4$", ""},
		{"rest-1", "^Test[AB]", inprocTests},
		{"rest", "", inprocTests + "|Test[AB]"},
	} {
		if run, skip := p.Filter(c.name); run != c.run || skip != c.skip {
			t.Errorf("%s: %q %q", c.name, run, skip)
		}
	}
	if !p.Release("m1") || p.Release("rest") || (Partitions{}).Release("m1") {
		t.Error("release")
	}
}

func TestChangedFuncs(t *testing.T) {
	t.Parallel()
	r := t.TempDir()
	git := func(a ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", r, "-c", "user.name=t", "-c", "user.email=t@t"}, a...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	write(t, r, "core/a.go", "package a\n\nfunc One() int {\n\treturn 1\n}\n\n// Two is two.\nfunc Two() int {\n\treturn 2\n}\n")
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-qm", "c")
	write(t, r, "core/a.go", "package a\n\nfunc One() int {\n\treturn 1\n}\n\n// Two is two.\nfunc Two() int {\n\treturn 3\n}\n")
	write(t, r, "core/internal/p/n.go", "package p\n\nfunc New() {}\n\nfunc init() {}\n")
	write(t, r, "core/cmd/x/m.go", "package main\n\nfunc Deep() {}\n")
	got, err := ChangedFuncs(r, []string{"core/a.go", "core/internal/p/n.go", "core/internal/p/n.go/under-a-file.go", "core/cmd/x/m.go", "docs/a.md"})
	if err != nil || !slices.Equal(got, []string{"New", "Two"}) {
		t.Errorf("%v %v", got, err)
	}
	// a repository with no commit: git knows the file and cannot diff it
	bare := t.TempDir()
	write(t, bare, "core/a.go", "package a\n\nfunc One() {}\n")
	for _, a := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", bare}, a...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	if got, err := ChangedFuncs(bare, []string{"core/a.go"}); err == nil {
		t.Errorf("a failed git diff is not an empty one: %v", got)
	}
	if err := os.Chmod(r+"/core/a.go", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := ChangedFuncs(r, []string{"core/a.go"}); err == nil && os.Getuid() != 0 {
		t.Error("an unreadable file is not one with no functions")
	}
}
