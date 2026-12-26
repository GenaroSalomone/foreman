package suite

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

const table = `COMMON=x
RELEASE=^m
t4;^TestT4$;-;40;-
rest-1;^Test[AB];-;60;-
rest;-;-;100;-
m1;^TestM$;-;10;-
`

// tree is a fixture: three subjects, a gate-select that answers $SELECT, a go-test-core that answers $AFFECTED.
func tree(t *testing.T) string {
	t.Helper()
	r := t.TempDir()
	write(t, r, "setup/tests/_common.sh", "")
	write(t, r, "setup/tests/01-a.sh", "#!/usr/bin/env bash\n# suite-lane: exclusive — timing\ntrue\n")
	write(t, r, "setup/tests/02-b.sh", "#!/usr/bin/env bash\ntrue\n# suite-lane: exclusive — quoted\n")
	write(t, r, "setup/tests/03-slow.sh", "true\n")
	write(t, r, "setup/suite-data/test-budgets.json", `{"fast_gate_threshold_seconds":2,"touched_budget_seconds":90,"files":{
"01-a.sh":{"exit":0,"seconds":0.5},"02-b.sh":{"exit":0,"seconds":1.9},"03-slow.sh":{"exit":0,"seconds":30}}}`)
	write(t, r, "setup/suite-data/go-test-partitions.txt", table)
	write(t, r, "setup/go-test-core.sh", "[ \"$AFFECTED\" != fail ] || { echo first >&2; echo last >&2; exit 1; }\nprintf '%b' \"$AFFECTED\"\n")
	// answers $SELECT, PATTERN standing for the trigger it was passed; like the real one, `touched` over no path says nothing
	write(t, r, "setup/gate-select", `import os, sys
a = os.environ.get('SELECT', '')
if a == 'fail':
    sys.exit('Traceback\ncause')
if not (sys.argv[4:] == ['touched'] and not open(sys.argv[2]).read().strip()):
    print(a.replace('PATTERN', sys.argv[3]), end='')
`)
	write(t, r, "core/go.mod", "module x\n")
	return r
}

func make_(t *testing.T, root string, env map[string]string) (Plan, error) {
	t.Helper()
	t.Setenv("SELECT", env["SELECT"])
	t.Setenv("AFFECTED", env["AFFECTED"])
	return Make(root, func(k string) string { return env[k] })
}

func names(p Plan) string {
	var out []string
	for _, j := range p.Jobs {
		out = append(out, j.Name)
	}
	return strings.Join(out, " ")
}

const guards = "test-deny-repo-writes.mjs test-deny-repo-writes-filesystem.mjs"

func TestPlanFull(t *testing.T) {
	r := tree(t)
	p, err := make_(t, r, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	want := "01-a.sh 02-b.sh 03-slow.sh go-test-core.sh:t4 go-test-core.sh:rest-1 go-test-core.sh:rest " + guards + " mutate-deny-repo-writes.sh"
	if names(p) != want {
		t.Errorf("jobs:\n%s\nwant\n%s", names(p), want)
	}
	if p.GoRun != 3 || p.GoAll != 4 { // m1 is the release gate's
		t.Errorf("go %d of %d", p.GoRun, p.GoAll)
	}
	if got := p.Start[:4]; !slices.Equal(got, []int{8, 5, 6, 4}) { // longest first, ties in table order
		t.Errorf("start %v", p.Start)
	}
	if !p.Jobs[0].Exclusive || p.Jobs[1].Exclusive {
		t.Errorf("exclusive: %v %v", p.Jobs[0].Exclusive, p.Jobs[1].Exclusive)
	}
	if p.Jobs[0].Budget != 0 || !p.Jobs[8].NoRetry || p.Jobs[0].NoRetry {
		t.Errorf("budget/noretry: %+v %+v", p.Jobs[0], p.Jobs[8])
	}
}

func TestPlanDoesNotParseAndTracked(t *testing.T) {
	r := tree(t)
	for _, a := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", r}, a...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	write(t, r, "setup/tests/04-new.sh", "if [ ; then\n")
	write(t, r, "setup/suite-data/test-budgets.json", `{"files":{}}`)
	p, err := make_(t, r, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Jobs[0].Tracked || p.Jobs[3].Tracked || !p.Jobs[3].NoRetry {
		t.Errorf("%+v %+v", p.Jobs[0], p.Jobs[3])
	}
}

func TestPlanFast(t *testing.T) {
	r := tree(t)
	changed := filepath.Join(r, "changed")
	write(t, r, "changed", "docs/x.md\n")
	env := map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_CHANGED": changed, "SELECT": "core 02-b.sh\nreference 03-slow.sh x\n", "AFFECTED": "t4\tc1+c2\nrest\n"}
	p, err := make_(t, r, env)
	if err != nil {
		t.Fatal(err)
	}
	// one job at a time: the partitions are one job, first; no guard; print order is start order
	if want := "go-test-core.sh:2-at-once 02-b.sh 03-slow.sh"; names(p) != want {
		t.Fatalf("jobs %s", names(p))
	}
	if p.Jobs[0].Arg != "+t4=c1+c2,rest" || !slices.Equal(p.Start, []int{0, 1, 2}) {
		t.Errorf("arg %q start %v", p.Jobs[0].Arg, p.Start)
	}
	if p.Jobs[1].Budget != 3800*time.Millisecond || p.Jobs[2].Budget != 0 {
		t.Errorf("budgets %v %v", p.Jobs[1].Budget, p.Jobs[2].Budget)
	}
	env["SELECT"] = "core 01-a.sh\nguards bin/x\n"
	if p, _ = make_(t, r, env); !strings.HasSuffix(names(p), "01-a.sh "+guards) {
		t.Errorf("guards: %s", names(p))
	}
	env["SELECT"], env["AFFECTED"] = "all why\nreference 03-slow.sh x\n", ""
	if p, _ = make_(t, r, env); !strings.HasSuffix(names(p), "01-a.sh 02-b.sh 03-slow.sh") {
		t.Errorf("all: %s", names(p))
	}
}

func remove(t *testing.T, root string, rel ...string) {
	t.Helper()
	for _, f := range rel {
		if err := os.Remove(filepath.Join(root, f)); err != nil {
			t.Fatal(err)
		}
	}
}

// lock makes a file unreadable.
func lock(t *testing.T, root, rel string) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root reads a mode-000 file")
	}
	if err := os.Chmod(filepath.Join(root, rel), 0); err != nil {
		t.Fatal(err)
	}
}

func TestPlanRefusals(t *testing.T) {
	fast := map[string]string{"HW_TEST_GATE": "fast"}
	sel := func(changed, select_ string) map[string]string {
		return map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_CHANGED": changed, "SELECT": select_}
	}
	put := func(rel, body string) func(*testing.T, string) {
		return func(t *testing.T, r string) { write(t, r, rel, body) }
	}
	rm := func(rel ...string) func(*testing.T, string) {
		return func(t *testing.T, r string) { remove(t, r, rel...) }
	}
	locked := func(rel string) func(*testing.T, string) {
		return func(t *testing.T, r string) {
			write(t, r, rel, "x\n")
			lock(t, r, rel)
		}
	}
	rows := func(files string) func(*testing.T, string) {
		return put("setup/suite-data/test-budgets.json", `{"fast_gate_threshold_seconds":2,"files":{`+files+`}}`)
	}
	const three = `"01-a.sh":{"seconds":1},"02-b.sh":{"seconds":1},"03-slow.sh":{"seconds":9}`
	art := map[string]string{"HW_TEST_GATE": "fast", "HW_TASK": "t", "HW_ARTIFACTS": "R", "HW_TEST_CHANGED": "R/CHANGED", "SELECT": "all why\n"}
	for _, c := range []struct {
		name, want string
		code       int
		env        map[string]string
		setup      []func(*testing.T, string)
	}{
		{"stray", "never runs", 1, nil, []func(*testing.T, string){put("setup/tests/browser.sh", "")}},
		{"duplicate number", "repeated", 1, nil, []func(*testing.T, string){put("setup/tests/01-again.sh", "")}},
		{"no subject", "no subject files", 1, nil, []func(*testing.T, string){rm("setup/tests/01-a.sh", "setup/tests/02-b.sh", "setup/tests/03-slow.sh")}},
		{"no _common", "_common.sh is missing", 1, nil, []func(*testing.T, string){rm("setup/tests/_common.sh")}},
		{"retired glob matching nothing", "matches no subject", 1, nil, []func(*testing.T, string){put("setup/suite-data/retired-subjects.txt", "99-*.sh typo\n")}},
		{"retired with no Go suite", "in their place", 1, nil, []func(*testing.T, string){put("setup/suite-data/retired-subjects.txt", "03-*.sh x\n"), rm("core/go.mod")}},
		{"unreadable duplicates list", "permission denied", 1, nil, []func(*testing.T, string){locked("setup/suite-data/test-number-dups.txt")}},
		{"unreadable retired list", "permission denied", 1, nil, []func(*testing.T, string){locked("setup/suite-data/retired-subjects.txt")}},
		{"empty partition table", "names no partition", 1, nil, []func(*testing.T, string){put("setup/suite-data/go-test-partitions.txt", "")}},
		{"gate value", "full or fast", 1, map[string]string{"HW_TEST_GATE": "slow"}, nil},
		{"jobs not a number", "positive integer", 1, map[string]string{"HW_TEST_JOBS": "abc"}, nil},
		{"jobs zero", "positive integer", 1, map[string]string{"HW_TEST_JOBS": "0"}, nil},
		{"over the time budget", "over its time budget", 1, fast, []func(*testing.T, string){put("setup/test-budget-gate", "raise SystemExit(1)\n")}},
		{"unclassified", "missing 04-x.sh", 1, fast, []func(*testing.T, string){put("setup/tests/04-x.sh", "")}},
		{"extra row", "extra 09-gone.sh", 1, fast, []func(*testing.T, string){rows(three + `,"09-gone.sh":{"seconds":1}`)}},
		{"measured from a red run", "failed run 03-slow.sh", 1, fast, []func(*testing.T, string){rows(`"01-a.sh":{"seconds":1},"02-b.sh":{"seconds":1},"03-slow.sh":{"seconds":9,"exit":1}`)}},
		{"nothing is fast", "zero files", 1, fast, []func(*testing.T, string){rows(`"01-a.sh":{"seconds":9},"02-b.sh":{"seconds":9},"03-slow.sh":{"seconds":9}`)}},
		{"an hw task's whole fast gate", "does not start", 2, map[string]string{"HW_TEST_GATE": "fast", "HW_TASK": "t"}, nil},
		{"changed is a directory", "does not widen", 2, sel("R/core", ""), nil},
		{"changed is unreadable", "does not widen to the whole fast gate", 2, sel("R/CHANGED", ""), []func(*testing.T, string){locked("CHANGED")}},
		{"nothing names the change", "nothing runs", 75, art, []func(*testing.T, string){put("CHANGED", "docs/x\n")}},
		{"empty selection", "EMPTY", 1, sel("R/CHANGED", ""), []func(*testing.T, string){put("CHANGED", "docs/x\n")}},
		{"only in fast", "FULL gate only", 1, map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_ONLY": "R/x"}, nil},
		{"only unreadable", "not a readable file", 1, map[string]string{"HW_TEST_ONLY": "R/core"}, nil},
		{"only a typo", "no job of this run", 1, map[string]string{"HW_TEST_ONLY": "R/ONLY"}, []func(*testing.T, string){put("ONLY", "09-nope.sh\n")}},
		{"only no partition", "no partition", 1, map[string]string{"HW_TEST_ONLY": "R/ONLY"}, []func(*testing.T, string){put("ONLY", "go-test-core.sh:zz\n")}},
		{"zero Go tests for core", "queues 0 of 4", 1, sel("R/CHANGED", "core 02-b.sh\n"), []func(*testing.T, string){put("CHANGED", "core/x.go\n")}},
		{"changed bash does not parse", "bin.sh does not parse", 1, sel("R/CHANGED", "core 02-b.sh\n"), []func(*testing.T, string){put("CHANGED", "gone.sh\nbin.sh\n"), put("bin.sh", "if [ ; then\n")}},
		{"changed python does not parse", "a.py does not parse", 1, sel("R/CHANGED", "core 02-b.sh\n"), []func(*testing.T, string){put("CHANGED", "a.py\n"), put("a.py", "def (:\n")}},
		{"a python shebang", "tool does not parse (python3)", 1, sel("R/CHANGED", "core 02-b.sh\n"), []func(*testing.T, string){put("CHANGED", "tool\n"), put("tool", "#!/usr/bin/env python3\ndef (:\n")}},
		{"a sh shebang", "tool does not parse (bash)", 1, sel("R/CHANGED", "core 02-b.sh\n"), []func(*testing.T, string){put("CHANGED", "tool\n"), put("tool", "#!/bin/sh\nif [ ; then\n")}},
		{"an unreadable changed program", "tool cannot be read", 1, sel("R/CHANGED", "core 02-b.sh\n"), []func(*testing.T, string){put("CHANGED", "tool\n"), locked("tool")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := tree(t)
			write(t, r, "setup/suite-data/test-number-dups.txt", "")
			write(t, r, "setup/test-number-check", "")
			for _, f := range c.setup {
				f(t, r)
			}
			env := map[string]string{}
			for k, v := range c.env {
				if v == "R" || strings.HasPrefix(v, "R/") {
					v = r + v[1:]
				}
				env[k] = v
			}
			_, err := make_(t, r, env)
			var ref Refusal
			if !errors.As(err, &ref) || ref.Code != c.code || !strings.Contains(ref.Msg, c.want) {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestIncrementalPlanNamesItsPartitionTally(t *testing.T) {
	r := tree(t)
	for _, c := range []struct{ line, jobs, want string }{
		{"rest", "02-b.sh go-test-core.sh:rest", "the in-process suite queues 1 of 3 partitions, the ones HW_TEST_ONLY names: rest"},
		{"-", "02-b.sh", "the in-process suite queues 0 of 3 partitions, the ones HW_TEST_ONLY names: none"},
	} {
		write(t, r, "only", "02-b.sh\ngo-test-core.sh:"+c.line+"\n")
		p, err := make_(t, r, map[string]string{"HW_TEST_ONLY": filepath.Join(r, "only")})
		if err != nil || names(p) != c.jobs || !strings.Contains(strings.Join(p.Notes, "\n"), c.want) {
			t.Errorf("%s: %v, jobs %q, notes %q; want jobs %q and %s", c.line, err, names(p), p.Notes, c.jobs, c.want)
		}
	}
}

func TestPlanRetiredAndOnly(t *testing.T) {
	r := tree(t)
	write(t, r, "setup/suite-data/retired-subjects.txt", "03-*.sh gone\n")
	write(t, r, "only", "02-b.sh\n03-slow.sh\ngo-test-core.sh:rest\ngo-test-core.sh:-\n")
	p, err := make_(t, r, map[string]string{"HW_TEST_ONLY": filepath.Join(r, "only")})
	if err != nil {
		t.Fatal(err)
	}
	if want := "02-b.sh go-test-core.sh:rest"; names(p) != want {
		t.Errorf("jobs %s", names(p))
	}
	write(t, r, "only", "03-slow.sh\ngo-test-core.sh:-\n")
	p, err = make_(t, r, map[string]string{"HW_TEST_ONLY": filepath.Join(r, "only")})
	if err != nil || names(p) != "" || !slices.ContainsFunc(p.Notes, func(n string) bool {
		return strings.HasPrefix(n, "INCREMENTAL — nothing to run: every name in HW_TEST_ONLY=")
	}) {
		t.Errorf("nothing left: err=%v jobs=%s notes=%q", err, names(p), p.Notes)
	}
	// with no partition line the in-process suite stays whole
	write(t, r, "only", "02-b.sh\n")
	p, _ = make_(t, r, map[string]string{"HW_TEST_ONLY": filepath.Join(r, "only")})
	if p.GoRun != 3 {
		t.Errorf("go %d", p.GoRun)
	}
	// a partition line that names nothing still narrows, as test-hw's grep does
	write(t, r, "only", "02-b.sh\ngo-test-core.sh:\n")
	if p, _ = make_(t, r, map[string]string{"HW_TEST_ONLY": filepath.Join(r, "only")}); p.GoRun != 0 || names(p) != "02-b.sh" {
		t.Errorf("bare line: go %d jobs %s", p.GoRun, names(p))
	}
}

func TestPlanTouched(t *testing.T) {
	r := tree(t)
	git := func(a ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", r, "-c", "user.name=t", "-c", "user.email=t@t"}, a...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-qm", "c")
	env := map[string]string{"HW_TEST_GATE": "fast", "SELECT": "touched 03-slow.sh x\n", "AFFECTED": "rest\n"}
	p, err := make_(t, r, env)
	if err != nil {
		t.Fatal(err)
	}
	// HEAD is main: no path to narrow by, so every partition queues and no slow subject is touched
	if p.GoRun != 3 || !strings.HasSuffix(names(p), "02-b.sh") {
		t.Errorf("go %d jobs %s", p.GoRun, names(p))
	}
	// the gate's own log is no change
	write(t, r, "setup/suite-data/gate-runs.tsv", "row\n")
	if p, _ = make_(t, r, env); p.GoRun != 3 {
		t.Errorf("gate-runs.tsv narrowed the gate: go %d", p.GoRun)
	}
	write(t, r, "new.md", "")
	if p, _ = make_(t, r, env); p.GoRun != 1 || !strings.HasSuffix(names(p), "02-b.sh 03-slow.sh") {
		t.Errorf("untracked: go %d jobs %s", p.GoRun, names(p))
	}
	env["HW_TEST_NO_TOUCHED"] = "1"
	if p, _ = make_(t, r, env); p.GoRun != 3 || strings.Contains(names(p), "03-slow") {
		t.Errorf("NO_TOUCHED: go %d jobs %s", p.GoRun, names(p))
	}
	delete(env, "HW_TEST_NO_TOUCHED")
	env["TEST_HW_NESTED"], env["HW_TASK"] = "1", "t" // a nested run is no whole fast gate of the task's, and touches nothing
	if p, err = make_(t, r, env); err != nil || strings.Contains(names(p), "03-slow") {
		t.Errorf("nested: %v %s", err, names(p))
	}
	delete(env, "TEST_HW_NESTED")
	delete(env, "HW_TASK")
	write(t, r, ".git/index", "not an index")
	if _, err = make_(t, r, env); err == nil || !strings.Contains(err.Error(), "git cannot say what changed") {
		t.Errorf("broken index: %v", err)
	}
	git("read-tree", "HEAD")
	git("branch", "-m", "work")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	if p, _ = make_(t, r, env); !strings.Contains(names(p), "03-slow") {
		t.Errorf("origin/main: %s", names(p))
	}
}

func TestPlanExecutor(t *testing.T) {
	r := tree(t)
	art := t.TempDir()
	write(t, art, "changed", "docs/x.md\n")
	env := map[string]string{"HW_TEST_GATE": "fast", "HW_TASK": "t", "HW_ARTIFACTS": art, "HW_TEST_CHANGED": filepath.Join(art, "changed"),
		"SELECT": "core 02-b.sh\n", "AFFECTED": "t4\nrest\n"}
	p, err := make_(t, r, env)
	if err != nil {
		t.Fatal(err)
	}
	if names(p) != "02-b.sh" || p.GoRun != 0 { // 140 s of Go is over 90
		t.Errorf("jobs %s go %d", names(p), p.GoRun)
	}
	env["SELECT"] = "all why\nreference 03-slow.sh x\nreference 02-b.sh x\n"
	write(t, r, "setup/suite-data/test-budgets.json", `{"touched_budget_seconds":20,"fast_gate_threshold_seconds":2,"files":{
"01-a.sh":{"seconds":0.5},"02-b.sh":{"seconds":1.9},"03-slow.sh":{"seconds":30}}}`)
	if p, _ = make_(t, r, env); !p.Named || names(p) != "02-b.sh" || p.Jobs[0].Budget != 0 {
		t.Errorf("named %v jobs %s %v", p.Named, names(p), p.Jobs)
	}
	// a paths file that is not under $HW_ARTIFACTS is a commit's: it keeps the whole fast gate
	env["HW_ARTIFACTS"] = t.TempDir()
	if p, _ = make_(t, r, env); p.Named || !strings.Contains(names(p), "01-a.sh") {
		t.Errorf("not the touched form: %v %s", p.Named, names(p))
	}
}

// Every way the selection is not narrowed, and every input that changes the list without refusing it.
func TestPlanFallbacks(t *testing.T) {
	for _, c := range []struct {
		name  string
		env   map[string]string
		setup map[string]string // files the row adds; "" removes
		lock  string            // a file the row makes mode 000
		want  string            // the jobs
		note  string
	}{
		{name: "gate-select absent", setup: map[string]string{"setup/gate-select": ""}, want: "go-test-core.sh:3-at-once 01-a.sh 02-b.sh", note: "gate-select is absent"},
		{name: "gate-select fails", env: map[string]string{"SELECT": "fail"}, want: "go-test-core.sh:3-at-once 01-a.sh 02-b.sh", note: "exit status 1: cause"},
		{name: "--affected fails", env: map[string]string{"SELECT": "core 02-b.sh\n", "AFFECTED": "fail"}, want: "go-test-core.sh:3-at-once 02-b.sh", note: "exit status 1: first"},
		{name: "guards alone", env: map[string]string{"SELECT": "guards bin/x\n"}, want: "go-test-core.sh:1-at-once " + guards},
		{name: "the trigger pattern", env: map[string]string{"SELECT": "all PATTERN\n"}, setup: map[string]string{"setup/hooks/suite-trigger-pattern.sh": "SUITE_TRIGGER_PATTERN='^abc'\n"},
			want: "go-test-core.sh:3-at-once 01-a.sh 02-b.sh", note: "^abc"},
		{name: "retired and missing are not added back", env: map[string]string{"SELECT": "core 02-b.sh\nreference 03-slow.sh x\nreference 77-nope.sh x\n"},
			setup: map[string]string{"setup/suite-data/retired-subjects.txt": "03-*.sh gone\n"}, want: "go-test-core.sh:1-at-once 02-b.sh"},
		{name: "an unreadable hook", env: map[string]string{"SELECT": "core 02-b.sh\n"}, setup: map[string]string{"setup/hooks/suite-trigger-pattern.sh": "true\n"},
			lock: "setup/hooks/suite-trigger-pattern.sh", want: "go-test-core.sh:3-at-once 01-a.sh 02-b.sh", note: "gate-select failed"},
		{name: "a directory replaced by a file", env: map[string]string{"SELECT": "core 02-b.sh\n"}, setup: map[string]string{"was-a-dir": "now a file\n", "changed": "was-a-dir/x.sh\n"},
			want: "go-test-core.sh:1-at-once 02-b.sh"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := tree(t)
			write(t, r, "changed", "docs/x.md\n")
			for f, body := range c.setup {
				if body == "" {
					remove(t, r, f)
					continue
				}
				write(t, r, f, body)
			}
			if c.lock != "" {
				lock(t, r, c.lock)
			}
			env := map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_CHANGED": filepath.Join(r, "changed"), "AFFECTED": "rest\n"}
			maps.Copy(env, c.env)
			p, err := make_(t, r, env)
			if err != nil {
				t.Fatal(err)
			}
			if names(p) != c.want {
				t.Errorf("jobs %s", names(p))
			}
			if !strings.Contains(strings.Join(p.Notes, "\n"), c.note) {
				t.Errorf("notes %q", p.Notes)
			}
		})
	}
}

func TestPlanOneAtATime(t *testing.T) {
	r := tree(t)
	write(t, r, "alt", "solo;^T$;-;5;-\n")
	write(t, r, "setup/tests/_guard.sh", "")
	write(t, r, "setup/tests/_cut_fixture.sh", "")
	for _, c := range []struct {
		env  map[string]string
		head string
		all  int
	}{
		{map[string]string{"HW_TEST_JOBS": "1"}, "01-a.sh", 4},
		{map[string]string{"TEST_HW_NESTED": "1"}, "go-test-core.sh:3-at-once", 4},
		{map[string]string{"HW_TEST_JOBS": "1", "GO_TEST_PARTITIONS": filepath.Join(r, "alt")}, "01-a.sh", 1},
	} {
		p, err := make_(t, r, c.env)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.IsSorted(p.Start) || p.Jobs[0].Name != c.head || p.GoAll != c.all {
			t.Errorf("%v: start %v head %s go %d", c.env, p.Start, p.Jobs[0].Name, p.GoAll)
		}
	}
}

// A hook or a caller may export another repository: the children answer for the tree they run in.
func TestPlanIgnoresAmbientGit(t *testing.T) {
	r, other := tree(t), t.TempDir()
	for _, a := range [][]string{{"-C", r, "init", "-q"}, {"-C", r, "add", "-A"}, {"-C", other, "init", "-q"}} {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	p, err := make_(t, r, nil)
	if err != nil || !p.Jobs[0].Tracked {
		t.Errorf("%v %+v", err, p.Jobs)
	}
}

func TestPlanUnreadableBudgetsAreSaid(t *testing.T) {
	r := tree(t)
	write(t, r, "setup/suite-data/test-budgets.json", "{")
	p, err := make_(t, r, nil)
	if err != nil || !strings.Contains(strings.Join(p.Notes, ""), "test-budgets.json") {
		t.Errorf("%v %q", err, p.Notes)
	}
}

// The real selector says a file that names no path selects `all`, and the plan then narrows no partition.
func TestAnEmptyChangedFileQueuesEveryPartition(t *testing.T) {
	r := tree(t)
	fromSetup(t, r, "gate-select")
	write(t, r, "changed", "")
	p, err := make_(t, r, map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_CHANGED": filepath.Join(r, "changed")})
	if err != nil {
		t.Fatal(err)
	}
	if p.GoRun != 3 || len(p.Jobs) == 0 || p.Jobs[0].Arg != "+t4,rest-1,rest" {
		t.Errorf("%d %s %q", p.GoRun, names(p), p.Notes)
	}
}

func TestNoPartitionForADocumentIsGreen(t *testing.T) {
	r := tree(t)
	write(t, r, "changed", "docs/x.md\n")
	p, err := make_(t, r, map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_CHANGED": filepath.Join(r, "changed"), "SELECT": "core 02-b.sh\n"})
	if err != nil || p.GoRun != 0 || p.GoAll != 4 || names(p) != "02-b.sh" {
		t.Error(err, p.GoRun, p.GoAll, names(p))
	}
}

func TestSelectionRefusalsAndPreCommit(t *testing.T) {
	r := tree(t)
	_, err := make_(t, r, map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_CHANGED": "no-such-paths"})
	var ref Refusal
	if ref, _ = err.(Refusal); ref.Code != 2 || !strings.Contains(ref.Msg, "HW_TEST_CHANGED=no-such-paths") {
		t.Errorf("the refusal names the paths file: %v", err)
	}
	// a commit's selection runs no touched slow subject: those wait for the push
	write(t, r, "changed", "docs/x.md\n")
	p, err := make_(t, r, map[string]string{"HW_TEST_GATE": "fast", "HW_TEST_CHANGED": r + "/changed", "SELECT": "core 02-b.sh\ntouched 03-slow.sh x\n"})
	if err != nil || strings.Contains(names(p), "03-slow") {
		t.Errorf("%v: %s", err, names(p))
	}
}

// The executor's verify on a branch: the touched slow subject runs, the one the budget cut is printed, the headline counts.
func TestTouchedSubjectsRunAndTheCutOnesAreSaid(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.subject("20-slow.sh", "echo 'ok - slow'")
	b.subject("30-cut.sh", "exit 9")
	b.write("setup/gate-select", "print('touched 20-slow.sh bin/foo')\nprint('touched-skipped 30-cut.sh 300 bin/foo')\n")
	b.write("setup/suite-data/test-budgets.json", `{"fast_gate_threshold_seconds": 5, "files": {"10-ok.sh": {"exit":0,"seconds":0.1}, "20-slow.sh": {"exit":0,"seconds":300}, "30-cut.sh": {"exit":0,"seconds":300}}}`)
	b.commit()
	b.write("bin/foo", "echo foo\n")
	s := b.run("go", "HW_TEST_GATE=fast")
	for _, want := range []string{"ok - slow", "1 of them slow subjects that name what this branch changed", "SKIPPED, names your diff and was NOT run: 30-cut.sh (300s, over touched_budget_seconds)  <- bin/foo"} {
		if s.code != 0 || !strings.Contains(s.out, want) {
			t.Errorf("exit %d, lacks %q\n%s\n%s", s.code, want, s.out, s.err)
		}
	}
}

// What a run changes in the checkout while it goes (a program, the coverage check, a guard, what git tracks) is not what it judges.
func TestARunJudgesTheCopyAndItsTracking(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.write("bin/payload", "FROZEN\n")
	b.write("setup/tests/05-writes.sh", "#!/usr/bin/env bash\nw='"+b.root+"'\necho CHANGED >\"$w/bin/payload\"\nprintf '#!/bin/sh\\nexit 32\\n' >\"$w/setup/mutation/mutation-coverage\"\n"+
		"echo 'process.exit(33)' >\"$w/setup/guards/test-deny-repo-writes.mjs\"\ngit -C \"$w\" add setup/tests/30-new.sh\necho 'ok - wrote'\n")
	b.subject("20-reads.sh", `[ "$(cat "$(dirname "$0")/../../bin/payload")" = FROZEN ] && echo 'ok - frozen'`)
	b.commit()
	b.subject("30-new.sh", "echo 'ok - new'")
	s := b.run("go", "SUITE_RUN_SNAPSHOT=1", "HW_TEST_JOBS=1", "HW_TEST_NO_RETRY=1")
	if s.code != 0 || !strings.Contains(s.out, "3 tests passed") || !strings.Contains(s.out, "+ 1 ok from UNTRACKED subjects") || !strings.Contains(s.out, "30-new.sh  (1 ok)") {
		t.Errorf("exit %d\n%s\n%s", s.code, s.out, s.err)
	}
	if read(b.root+"/bin/payload") != "CHANGED\n" || !strings.Contains(b.git("ls-files"), "30-new.sh") {
		t.Error("the checkout was not written, so this proves nothing")
	}
}

// The fast gate asks setup/test-budget-gate: within budget it lists, over it refuses with what the gate said.
func TestTheFastGateAsksTheBudgetGate(t *testing.T) {
	r := tree(t)
	for code, want := range map[string]string{"0": "", "1": "20-big.sh measured 700s, over 600s: cut it into jobs"} {
		write(t, r, "setup/test-budget-gate", "print('20-big.sh measured 700s, over 600s: cut it into jobs')\nraise SystemExit("+code+")\n")
		p, err := make_(t, r, map[string]string{"HW_TEST_GATE": "fast"})
		if want == "" && (err != nil || len(p.Jobs) == 0) || want != "" && (err == nil || !strings.Contains(err.Error(), want) || len(p.Jobs) != 0) {
			t.Errorf("gate exit %s: %v, jobs %s", code, err, names(p))
		}
	}
}

func lacks(t *testing.T, where, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q:\n%s", where, w, got)
		}
	}
}

// budgets gives each `name seconds` pair a row, and 10-ok.sh its own.
func budgets(b box, threshold string, rows ...string) {
	files := []string{`"10-ok.sh":{"exit":0,"seconds":0.1}`}
	for i := 0; i < len(rows); i += 2 {
		files = append(files, `"`+rows[i]+`":{"exit":0,"seconds":`+rows[i+1]+`}`)
	}
	b.write("setup/suite-data/test-budgets.json", `{"fast_gate_threshold_seconds":`+threshold+`,"touched_budget_seconds":90,"files":{`+strings.Join(files, ",")+`}}`)
}

// goSuite gives the box an in-process suite; `self` is what a partition runs.
func goSuite(b box, table, self string) []string {
	b.write("core/go.mod", "module m\n\ngo 1.22\n")
	b.write("setup/go-test-core.sh", "case $1 in --affected) printf 'p1\\np2\\n';; esac\n")
	b.write("setup/suite-data/go-test-partitions.txt", table)
	b.write("self", "#!/bin/sh\n"+self+"\n")
	// a coverage run compiles no shared test binary
	return []string{"SUITE_RUN_SELF=" + b.root + "/self", "HW_GO_TEST_COVERDIR=" + b.home + "/cover"}
}

// An executor's Go over budget: 75 when only that is left, the red's code when a subject is red, and the tally says 0.
func TestAnExecutorsLeftOutGoIsInTheTallyAndARedSubjectIsNot75(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		body string
		code int
	}{{"echo 'ok - ten'", 75}, {"exit 1", 1}} {
		b := newBox(t)
		env := goSuite(b, "p1;^TestA$;-;200;-\np2;^TestB$;-;200;-\n", "exit 9")
		b.subject("10-ok.sh", c.body)
		b.write("setup/gate-select", "print('core 10-ok.sh x')\n")
		budgets(b, "5")
		b.commit()
		art := b.home + "/art"
		os.MkdirAll(art, 0o755)
		os.WriteFile(art+"/changed", []byte("bin/foo\n"), 0o644)
		got := b.run("go", append(env, "HW_TEST_GATE=fast", "HW_TASK=x", "HW_ARTIFACTS="+art, "HW_TEST_CHANGED="+art+"/changed")...)
		if got.code != c.code {
			t.Errorf("%q: exit %d, want %d\n%s%s", c.body, got.code, c.code, got.out, got.err)
		}
		if c.code == 75 {
			lacks(t, "stdout", got.out, "go partitions 0 of 2", "NOT RUN (batch gate), names your diff: Go partitions p1,p2")
		}
	}
}

func TestAnExecutorsGoBudgetAndWhatIsNamedWhenPartitionsStay(t *testing.T) {
	art := t.TempDir()
	write(t, art, "changed", "docs/x.md\n")
	for _, c := range []struct {
		name, affected string
		touched        bool // the paths file is under $HW_ARTIFACTS
		task           string
		run            int
		said           []string
	}{
		{"touched, under budget", "t4\n", true, "t", 1, nil},
		{"pre-commit, under budget", "t4\n", false, "t", 1, nil},
		{"touched, over budget", "t4\nrest\n", true, "t", 0, []string{"2 Go partitions, estimated at 140 s, over an executor's budget: left to the batch gate",
			"NOT RUN (batch gate), names your diff: Go partitions t4,rest", "(exit 75: the brainer's batch gate runs them)  est 140s, run it yourself: setup/heavy -- bash setup/go-test-core.sh --affected "}},
		{"pre-commit, over budget", "t4\nrest\n", false, "t", 0, []string{"DEFERRED, names your diff: Go partitions t4,rest -> bash setup/go-test-core.sh +t4,rest  (the brainer's batch gate runs them)"}},
		{"a mutation partition", "t4\nm1\n", false, "", 1, []string{"DEFERRED, names your diff: mutation partitions m1 -> bash setup/go-test-core.sh +m1  (the release gate runs them)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := tree(t)
			changed := filepath.Join(art, "changed")
			if !c.touched {
				changed = filepath.Join(r, "changed")
				write(t, r, "changed", "docs/x.md\n")
			}
			p, err := make_(t, r, map[string]string{"HW_TEST_GATE": "fast", "HW_TASK": c.task, "HW_ARTIFACTS": art, "HW_TEST_CHANGED": changed,
				"SELECT": "core 02-b.sh\n", "AFFECTED": c.affected})
			if err != nil {
				t.Fatal(err)
			}
			said := strings.Join(append(slices.Clone(p.Notes), p.GoLater...), "\n")
			if p.GoRun != c.run || c.said == nil && said != "" {
				t.Errorf("go %d of %d, said %q", p.GoRun, p.GoAll, said)
			}
			lacks(t, "the plan", said, c.said...)
		})
	}
}

func TestAFullRunInAnExecutorIsNotTheTouchedForm(t *testing.T) {
	r, art := tree(t), t.TempDir()
	write(t, art, "changed", "docs/x.md\n")
	p, err := make_(t, r, map[string]string{"HW_TASK": "t", "HW_ARTIFACTS": art, "HW_TEST_CHANGED": filepath.Join(art, "changed"),
		"SELECT": "core 02-b.sh\n", "AFFECTED": "t4\n"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Named || p.Selected || p.GoNotRun || p.GoRun != 3 || !strings.HasPrefix(names(p), "01-a.sh 02-b.sh 03-slow.sh ") {
		t.Errorf("named %v selected %v left %v go %d jobs %s", p.Named, p.Selected, p.GoNotRun, p.GoRun, names(p))
	}
}

// The touched form: one heavy call each, --short only under 60 s, stdin closed, one verdict line that counts and names.
func TestTheTouchedFormsCallsStdinAndVerdictLine(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	env := b.touched("20-in.sh", "30-mid.sh", "40-red.sh")
	b.write("setup/heavy", "#!/bin/sh\nlane=\nwhile [ \"$1\" != -- ]; do lane=\"$lane $1\"; shift; done; shift\nfor last; do :; done\necho \"heavy$lane $(basename \"$last\")\" >>"+b.home+"/heavy\nexec \"$@\"\n")
	b.subject("20-in.sh", "read -r l; echo \"stdin=[$l]\" >>"+b.home+"/stdin")
	b.subject("30-mid.sh", "true")
	b.subject("40-red.sh", "exit 1")
	budgets(b, "5", "20-in.sh", "9", "30-mid.sh", "70", "40-red.sh", "9")
	b.commit()
	c := b.cmd("go", t.TempDir(), env...)
	c.Stdin = strings.NewReader("LEAKED\n")
	out, _ := c.Output()
	if c.ProcessState.ExitCode() != 1 {
		t.Errorf("exit %d\n%s", c.ProcessState.ExitCode(), out)
	}
	lacks(t, "the verdict line", string(out), "touched-run: 2 passed, 1 failed (40-red.sh); not run, over the 90s executor budget")
	if got := read(b.home + "/stdin"); got != "stdin=[]\n" {
		t.Errorf("a subject read the caller's stdin: %q", got)
	}
	if got, want := read(b.home+"/heavy"), "heavy --short 20-in.sh\nheavy 30-mid.sh\nheavy --short 40-red.sh\n"; got != want {
		t.Errorf("heavy calls %q, want %q", got, want)
	}
}

// An executor's touched form, which ends on its own path, leaves its row in the run receipt, green or red.
func TestATouchedRunLeavesItsReceiptRow(t *testing.T) {
	t.Parallel()
	for exit, body := range map[int]string{0: "echo 'ok - ref'", 1: "exit 1"} {
		b := newBox(t)
		env := b.touched("20-ref.sh")
		b.subject("20-ref.sh", body)
		b.write("setup/suite-data/test-budgets.json", `{"fast_gate_threshold_seconds": 5, "touched_budget_seconds": 90, "files": {"10-ok.sh": {"exit":0,"seconds":0.1}, "20-ref.sh": {"exit":0,"seconds":1}}}`)
		b.commit()
		pin := b.home + "/work/.hw/r1"
		os.MkdirAll(pin, 0o755)
		got := b.run("go", append(env, "HW_WORKDIR="+b.home+"/work", "HW_RUN=r1")...)
		row := read(pin + "/receipt.jsonl")
		if got.code != exit || !strings.Contains(got.out, "touched-run:") || strings.Count(row, `"gate_run"`) != 1 || !strings.Contains(row, fmt.Sprintf(`"exit": %d,`, exit)) {
			t.Errorf("exit %d, row %q\n%s%s", got.code, row, got.out, got.err)
		}
	}
}
