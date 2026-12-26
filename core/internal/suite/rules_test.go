package suite

import (
	"os"
	"os/exec"
	"slices"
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
