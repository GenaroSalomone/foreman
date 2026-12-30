package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/machine"
	"hwcore/internal/suite"
)

func init() {
	commands["go"] = goTests
	commands["suite-support"] = suiteSupport
	commands["sparse-widen"] = func(args []string) int {
		root, subject := ".", ""
		if len(args) > 0 && args[0] != "" {
			root = args[0]
		}
		if len(args) > 1 {
			subject = args[1]
		}
		suite.WidenSparse(root, subject, os.Stderr)
		return 0
	}
	commands["mutation-coverage"] = mutationCoverage
	commands["next-test-number"] = nextTestNumber
	commands["test-number-check"] = testNumberCheck
	commands["measure-tests"] = func(args []string) int {
		return suite.MeasureTests(treeRoot(), args, os.Getenv, time.Now, os.Stderr, os.Stdout)
	}
}

// suiteSupport is the adapter for subjects still written in Bash. The same Go
// helpers implement their cache setup and the runner's load reading.
func suiteSupport(args []string) int {
	c := suite.Cache{Env: os.Getenv, Err: os.Stderr, Now: time.Now}
	switch {
	case len(args) == 1 && args[0] == "cache-dir":
		fmt.Println(c.Default())
		return 0
	case len(args) == 2 && args[0] == "load-scale":
		if cap, err := strconv.Atoi(args[1]); err == nil && cap > 0 {
			fmt.Println(suite.LoadScale(os.Getenv, machine.LocalLoad1, cap))
			return 0
		}
	case len(args) == 3 && args[0] == "seed-mutants":
		if err := c.SeedMutants(args[1], args[2]); err == nil {
			return 0
		} else {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return 2
}

// shims are the scripts that become this process under their own name; the export and the cut work on their tree.
var shims = []string{"go-test-core.sh", "export/generate", "export/clean-install-check", "export/docs-site/build", "packaging/homebrew/render", "release/cut", "release/site-check"}

// treeRoot is the tree these commands work on: the one of the shim that became this process, else the nearest directory
// above the current one that holds setup/.
func treeRoot() string {
	for _, shim := range shims {
		if as, ok := strings.CutSuffix(os.Args[0], "/setup/"+shim); ok {
			return as
		}
	}
	dir, _ := os.Getwd()
	for d := dir; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "setup", "tests")); err == nil {
			return d
		}
	}
	return dir
}

func mutationCoverage(args []string) int {
	if len(args) != 2 || args[0] == "" || args[1] == "" {
		fmt.Fprintln(os.Stderr, "mutation-coverage: usage: mutation-coverage <subject-file> <output-file>")
		return 2
	}
	return suite.HostCoverage(filepath.Join(treeRoot(), "setup", "mutation")).MutationCoverage(args[0], args[1], os.Stdout, os.Stderr)
}

func testNumberCheck(args []string) int {
	if len(args) != 2 || args[0] == "" || args[1] == "" {
		fmt.Fprintln(os.Stderr, "usage: foreman-dev test-number-check TESTS_DIR BASELINE")
		return 1
	}
	if err := suite.CheckTestNumbers(args[0], args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func nextTestNumber(args []string) int {
	n := 1
	if len(args) > 0 && args[0] != "" {
		var err error
		n, err = strconv.Atoi(args[0])
		if err != nil || n < 1 || strings.Trim(args[0], "0123456789") != "" {
			fmt.Fprintln(os.Stderr, "usage: foreman-dev next-test-number [N]")
			return 2
		}
	}
	dir, err := os.Getwd()
	if err == nil {
		err = suite.NextTestNumbers(dir, n, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "next-test-number:", err)
		return 1
	}
	return 0
}

const goHelp = `foreman-dev go — the in-process suite: go test over core/, cut into the partitions of setup/suite-data/go-test-partitions.txt.
It runs with the in-process switch on, and refuses a partition in which an in-process test skipped. The core test binary is compiled once a run.

  go                                every partition, one after another
  go <name>...                      only those
  go +<a>,<b>,...                   those, at once (go vet first)
  go --list                         the partitions with their measured seconds
  go --release                      the partitions left to the release gate
  go --hand                         the in-process tests the gate leaves to a hand run
  go --plan                         how many partitions run at once, and each one's GOMAXPROCS
  go --affected <file> [--run]      the partitions a FILE OF CHANGED PATHS (one per line) reaches; --run runs them
                                   or focuses over budget in an executor (75: affected partitions not covered here)
  go -run <TestName> [<subpkg>]     one focused test on this tree
  go --base <ref> -run <TestName> [<subpkg>]   the same on <ref>'s tree and on this one: red/green/none/skipped on each
  go --bless <patterns> [partition...]         bless the contract goldens a change moved: <patterns> is a file of regexes, one per line,
                                    each a line that is allowed to differ
`

func goTests(args []string) int {
	usage := func(msg string) int {
		fmt.Fprintln(os.Stderr, "not ok - go-test-core: "+msg)
		return 2
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	if arg(0) == "--help" || arg(0) == "-h" {
		fmt.Print(goHelp)
		return 0
	}
	stop, signals := make(chan struct{}), make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	var got syscall.Signal
	go func() {
		got = (<-signals).(syscall.Signal)
		close(stop)
	}()
	code := func() int {
		g, err := suite.LoadGoTests(treeRoot(), machine.New(os.Getenv), os.Stdout, os.Stderr)
		g.Stop = stop
		fail := func(rc int, err error) int {
			if err == nil {
				return rc
			}
			fmt.Fprintln(os.Stderr, "not ok - go-test-core: "+err.Error())
			var r suite.Refusal
			if errors.As(err, &r) {
				return r.Code
			}
			return 1
		}
		switch arg(0) {
		case "--hand":
			fmt.Println(g.Table.Keys["HAND"])
			return 0
		case "--plan":
			atOnce, share := suite.PlanShare(os.Getenv, runtime.NumCPU())
			fmt.Printf("cap=%d gomaxprocs=%d\n", atOnce, share)
			return 0
		}
		if err != nil {
			return fail(1, err)
		}
		switch arg(0) {
		case "--list", "--release":
			for _, p := range g.Table.Rows {
				if arg(0) == "--list" {
					fmt.Printf("%s\t%g\n", p.Name, p.Seconds)
				} else if g.Table.Release(p.Name) {
					fmt.Println(p.Name)
				}
			}
			return 0
		case "-run", "--base":
			ref, run, pkg := "", arg(1), arg(2)
			if arg(0) == "--base" {
				ref, run, pkg = arg(1), arg(3), arg(4)
				if ref == "" || arg(2) != "-run" || run == "" {
					return usage("--base takes <ref> -run <TestName> [<subpkg>]: one focused test, run on that ref and on this tree (see --help)")
				}
			} else if run == "" || len(args) > 3 {
				return usage("-run takes <TestName> [<subpkg>] (see --help)")
			} else if heavy := filepath.Join(g.Root, "setup/heavy"); os.Getenv("HW_HEAVY_RUNNING") != "1" {
				if _, err := os.Stat(heavy); err == nil { // the short lane: it does not queue behind a full suite
					bash, err := exec.LookPath("bash")
					if err != nil {
						return fail(1, err)
					}
					return fail(1, syscall.Exec(bash, append([]string{bash, heavy, "--short", "--", filepath.Join(g.Root, "setup/go-test-core.sh")}, args...), os.Environ()))
				}
			}
			if pkg == "" {
				pkg = "."
			}
			return fail(g.Focus(ref, run, pkg))
		case "--bless":
			self, err := os.Executable()
			if err != nil {
				return fail(1, err)
			}
			var parts []string
			if len(args) > 2 {
				parts = args[2:]
			}
			return fail(g.Bless(self, arg(1), parts))
		case "--affected":
			paths, err := g.PathList(arg(1))
			if err != nil {
				return fail(2, err)
			}
			reached := g.Affected(paths)
			for _, l := range reached {
				fmt.Println(l)
			}
			switch arg(2) {
			case "":
				return 0
			case "--run":
				end := func(int) {}
				if len(reached) > 0 { // a run of nothing leaves no row: it would read as a gate that ran green
					end = receipt(g.Root, "setup/go-test-core.sh --affected "+strings.TrimPrefix(arg(1), g.Root+"/")+" --run", arg(1))
				}
				rc, err := g.RunAffected(reached, paths)
				rc = fail(rc, err)
				end(rc)
				return rc
			}
			return usage("--affected takes an optional --run after the file, not " + arg(2))
		}
		if strings.HasPrefix(arg(0), "-") {
			return usage("unknown option " + arg(0) + " (see --help)")
		}
		tokens, batch := args, strings.HasPrefix(arg(0), "+")
		if batch {
			if len(args) != 1 {
				return usage("+<a>,<b> is the only argument of the parallel form")
			}
			tokens = strings.FieldsFunc(args[0][1:], func(r rune) bool { return r == ',' })
		} else if len(args) == 0 {
			for _, p := range g.Table.Rows {
				tokens = append(tokens, p.Name)
			}
		}
		return fail(g.Run(tokens, batch))
	}()
	select {
	case <-stop:
		return 128 + int(got)
	default:
		return code
	}
}
