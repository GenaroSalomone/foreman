package suite

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// inprocTests names the in-process tests: what every residual partition skips.
const inprocTests = `^Test(InProc|C[0-9]|BrainMutants$)`

// Partition is one row of setup/suite-data/go-test-partitions.txt.
type Partition struct {
	Name, Run, Env string
	Seconds        float64
	Affects        string
}

// Partitions is the table and its KEY= lines.
type Partitions struct {
	Rows []Partition
	Keys map[string]string
}

var tableKey = regexp.MustCompile(`^([A-Z]+)=(.*)$`)

// LoadPartitions reads the table.
func LoadPartitions(path string) (Partitions, error) {
	p := Partitions{Keys: map[string]string{}}
	raw, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	for _, l := range strings.Split(string(raw), "\n") {
		if m := tableKey.FindStringSubmatch(l); m != nil {
			if _, ok := p.Keys[m[1]]; !ok {
				p.Keys[m[1]] = m[2]
			}
			continue
		}
		f := strings.Split(l, ";")
		if strings.HasPrefix(strings.TrimSpace(l), "#") || len(f) < 5 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		s, _ := strconv.ParseFloat(f[3], 64)
		p.Rows = append(p.Rows, Partition{f[0], f[1], f[2], s, f[4]})
	}
	return p, nil
}

// Release says whether RELEASE= leaves a partition to the release gate.
func (p Partitions) Release(name string) bool {
	re, err := regexp.Compile(p.Keys["RELEASE"])
	return p.Keys["RELEASE"] != "" && err == nil && re.MatchString(name)
}

// isRest says a partition is one of the residual ones: `rest` or `rest-N`.
func isRest(name string) bool { return name == "rest" || strings.HasPrefix(name, "rest-") }

// Filter gives a partition's -run and -skip. A partition with a -run of its own, `rest` excepted, skips nothing;
// rest-N skips the in-process tests and the residual `rest` also skips what every rest-N runs.
func (p Partitions) Filter(name string) (run, skip string) {
	var cut []string
	for _, r := range p.Rows {
		if r.Name == name && r.Run != "-" {
			run = r.Run
		}
		if strings.HasPrefix(r.Name, "rest-") && r.Run != "" && r.Run != "-" {
			cut = append(cut, r.Run[1:])
		}
	}
	switch {
	case name == "rest" && run == "" && len(cut) > 0:
		return "", inprocTests + "|" + strings.Join(cut, "|")
	case isRest(name):
		return run, inprocTests
	}
	return run, ""
}

var hunk = regexp.MustCompile(`(?m)^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)

// ChangedFuncs names the functions of the listed core/*.go (and core/internal) files that hold a line changed since
// the merge base with main; a file git does not track is all changed. Tests, main and init are left out.
func ChangedFuncs(root string, paths []string) ([]string, error) {
	git := func(a ...string) (string, error) {
		out, err := command(root, "git", a...).Output()
		return string(out), err
	}
	base, err := git("merge-base", "HEAD", "main")
	if base = strings.TrimSpace(base); err != nil {
		base = "HEAD"
	}
	var names []string
	for _, p := range paths {
		if !strings.HasPrefix(p, "core/") || !strings.HasSuffix(p, ".go") ||
			(strings.Count(p, "/") > 1 && !strings.HasPrefix(p, "core/internal/")) {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(root, p), nil, parser.SkipObjectResolution)
		if absent(err) {
			continue // deleted by the change
		} else if f == nil {
			return nil, err // a file that does not parse still gives what parsed
		}
		_, untracked := git("ls-files", "--error-unmatch", "--", p)
		var lines [][2]int
		if untracked == nil {
			diff, err := git("diff", "-U0", "--no-ext-diff", base, "--", p)
			if err != nil {
				return nil, err
			}
			for _, m := range hunk.FindAllStringSubmatch(diff, -1) {
				from, _ := strconv.Atoi(m[1])
				n, _ := strconv.Atoi(m[2]) // a hunk of one line carries no count, and max() below makes it one
				lines = append(lines, [2]int{from, from + max(n, 1) - 1})
			}
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || strings.HasPrefix(fn.Name.Name, "Test") || fn.Name.Name == "main" || fn.Name.Name == "init" {
				continue
			}
			from, to := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
			if untracked != nil || slices.ContainsFunc(lines, func(h [2]int) bool { return h[0] <= to && h[1] >= from }) {
				names = append(names, fn.Name.Name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}
