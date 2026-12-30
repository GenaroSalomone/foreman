package suite

// Developer tools for subject coverage, timing, and test numbers.

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	"time"

	"hwcore/internal/proc"
)

var (
	nonBlank  = regexp.MustCompile(`[^[:space:]]`)
	killMark  = regexp.MustCompile(`mutant[ _-]killed`)
	declMark  = regexp.MustCompile(`mutant[ _-]killed|saw_mutant`)
	comment   = regexp.MustCompile(`^[[:space:]]*#`)
	armID     = regexp.MustCompile(`M[0-9]+[A-Za-z0-9]*`)
	armNamed  = regexp.MustCompile(`M[0-9]+`)
	killCall  = regexp.MustCompile(`mutant_killed[[:space:]]+["']|pass[[:space:]]+["'][^"']*[Mm]uta(nt|tion)`)
	catchHead = regexp.MustCompile(`(^|;;)[[:space:]]*\*\)[[:space:]]*(pass|mutant_killed)`)
	catchOnly = regexp.MustCompile(`^[[:space:]]*\*\)[[:space:]]*$`)
	skippedOn = regexp.MustCompile(`(?m)^ok - .*: skipped on [^ ]+ — `)
)

// Coverage is what MutationCoverage cannot read from its two files.
type Coverage struct {
	Dir      string // setup/mutation, where the exemption lists are
	Security bool   // security(1) is on PATH
	Mac      bool
}

// Host fills Coverage for this machine.
func HostCoverage(dir string) Coverage {
	_, err := exec.LookPath("security")
	return Coverage{Dir: dir, Security: err == nil, Mac: runtime.GOOS == "darwin"}
}

// MutationCoverage judges a subject by what its run printed. 0 it declares no arm or one ran, 1 none ran, 2 unreadable,
// 3 a kill certified by a `*)` catch-all, 4 no output at all.
func (c Coverage) MutationCoverage(subject, output string, out, errs io.Writer) int {
	src, err := os.ReadFile(subject)
	if err != nil {
		fmt.Fprintf(errs, "mutation-coverage: cannot read subject %s\n", subject)
		return 2
	}
	ran, err := os.ReadFile(output)
	if err != nil {
		fmt.Fprintf(errs, "mutation-coverage: cannot read output %s\n", output)
		return 2
	}
	name := filepath.Base(subject)
	if !nonBlank.Match(ran) {
		fmt.Fprintf(errs, "mutation-coverage: %s produced NO OUTPUT AT ALL (%s is empty), so nothing about its arms can be established — a subject that printed nothing did not run, and an empty capture must never read as coverage\n", name, output)
		return 4
	}
	var catchall, declaring []string
	prev := ""
	for i, l := range strings.Split(strings.TrimSuffix(string(src), "\n"), "\n") {
		if !comment.MatchString(l) && declMark.MatchString(l) {
			declaring = append(declaring, l)
		}
		if comment.MatchString(l) || strings.TrimSpace(l) == "" {
			continue
		}
		if killCall.MatchString(l) && (catchHead.MatchString(l) || catchOnly.MatchString(prev)) {
			catchall = append(catchall, "    "+strconv.Itoa(i+1)+": "+l)
		}
		prev = l
	}
	if len(catchall) > 0 {
		fmt.Fprintf(errs, "mutation-coverage: %s certifies a mutant kill from a `*)` catch-all branch — that arm passes on the ABSENCE of the original text, so a mutant that died before running the mutated line passes it too (8f5c8ef). Match the mutant's OWN text in a positive branch, or use saw_mutant:\n%s\n", name, strings.Join(catchall, "\n"))
		return 3
	}
	if len(declaring) == 0 || killMark.Match(ran) {
		return 0
	}
	// an arm that cannot run here is exempt by name, with a reason, and only when EVERY declared arm is
	exempt := func(list, where string) bool {
		var arms []string
		unnamed := 0
		for _, l := range declaring {
			arms = append(arms, armID.FindAllString(l, -1)...)
			if !armNamed.MatchString(l) {
				unnamed++
			}
		}
		slices.Sort(arms)
		arms = slices.Compact(arms)
		raw, err := os.ReadFile(filepath.Join(c.Dir, list))
		if len(arms) == 0 && unnamed == 0 || err != nil {
			return false
		}
		reason := func(arm string) string {
			for _, l := range strings.Split(string(raw), "\n") {
				if f := strings.Split(l, "\t"); len(f) > 2 && !strings.HasPrefix(l, "#") && f[0] == name && f[1] == arm && nonBlank.MatchString(f[2]) {
					return f[2]
				}
			}
			return ""
		}
		var said, missing strings.Builder
		say := func(arm, why string) { fmt.Fprintf(&said, "exempt - %s %s on %s: %s\n", name, arm, where, why) }
		if unnamed > 0 {
			switch why := reason("<unnamed>"); {
			case why == "":
				fmt.Fprintf(&missing, " (%d declared with no arm name)", unnamed)
			case !skippedOn.Match(ran): // listed is not enough for arms nobody can name: the run must say it skipped
				fmt.Fprintf(&missing, " (%d unnamed arms are listed, but the run printed no 'ok - <subject>: skipped on <os> — <reason>' line)", unnamed)
			default:
				say("<unnamed>", why)
			}
		}
		for _, a := range arms {
			if why := reason(a); why != "" {
				say(a, why)
			} else {
				missing.WriteString(" " + a)
			}
		}
		if missing.Len() == 0 {
			io.WriteString(out, said.String())
			return true
		}
		fmt.Fprintf(errs, "mutation-coverage: %s: on %s the arms%s are not in %s, so their absence is not exempt\n", name, where, missing.String(), list)
		return false
	}
	if !c.Security && exempt("mutation-exempt-no-security.tsv", "a host with no security(1)") ||
		!c.Mac && exempt("mutation-exempt-not-macos.tsv", "a host that is not macOS") {
		return 0
	}
	fmt.Fprintf(errs, "mutation-coverage: %s declares mutation arms and this run exercised none\n", name)
	return 1
}

// CheckTestNumbers applies the suite's duplicate check to a directory without planning a run.
func CheckTestNumbers(dir, baseline string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return refuse(1, "%v", err)
	}
	var files []string
	for _, e := range entries {
		if subjectName.MatchString(e.Name()) {
			files = append(files, e.Name())
		}
	}
	return checkTestNumbers(files, baseline)
}

func checkTestNumbers(files []string, baseline string) error {
	old, err := optional(baseline)
	if err != nil {
		return err
	}
	allowed := lines(string(old))
	byNum := map[string][]string{}
	for _, name := range files {
		n := subjectNum.FindString(name)
		byNum[n] = append(byNum[n], name)
	}
	numbers := make([]string, 0, len(byNum))
	for n := range byNum {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	var repeated []string
	for _, n := range numbers {
		if names := byNum[n]; len(names) > 1 && !slices.Contains(allowed, n) {
			repeated = append(repeated, fmt.Sprintf("subject number %s is repeated: %s", n, strings.Join(names, " ")))
		}
	}
	if len(repeated) > 0 {
		return refuse(1, "%s", strings.Join(repeated, "\n"))
	}
	return nil
}

// NextTestNumbers prints consecutive numbers after the highest one in the checkout, main, HEAD or a live task/train branch.
// It reserves nothing: a subject on another branch becomes visible only once committed.
func NextTestNumbers(dir string, count int, out io.Writer) error {
	git := func(args ...string) ([]byte, error) { return command(dir, "git", args...).Output() }
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("find checkout: %w", err)
	}
	dir = strings.TrimSuffix(string(root), "\n")
	refs, err := git("for-each-ref", "--format=%(refname)", "refs/heads/task/", "refs/heads/train*")
	if err != nil {
		return fmt.Errorf("list task and train branches: %w", err)
	}
	top := 0
	see := func(path string) {
		name := filepath.Base(path)
		n := subjectNum.FindString(name)
		if n != "" && strings.HasPrefix(name[len(n):], "-") {
			v, err := strconv.Atoi(n)
			if err != nil {
				top = math.MaxInt // cannot offer a number greater than the one already held
			} else {
				top = max(top, v)
			}
		}
	}
	for _, ref := range append([]string{"main", "HEAD"}, strings.Fields(string(refs))...) {
		names, err := git("ls-tree", "-z", "--name-only", ref, "setup/tests/")
		if err != nil && ref != "main" && ref != "HEAD" {
			return fmt.Errorf("list subjects at %s: %w", ref, err)
		}
		for _, name := range strings.Split(string(names), "\x00") {
			see(name)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "setup", "tests"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, e := range entries {
		see(e.Name())
	}
	if count < 1 || count > math.MaxInt-top {
		return fmt.Errorf("cannot allocate %d consecutive test numbers after %d", count, top)
	}
	for i := range count {
		if _, err := fmt.Fprintln(out, top+i+1); err != nil {
			return err
		}
	}
	return nil
}

var subjectFile = regexp.MustCompile(`^[0-9][0-9][0-9]*-.*\.sh$`)

// pyFloat writes a float as python's json does.
func pyFloat(f float64) json.Number {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return json.Number(s)
}

// MeasureTests runs the named subjects (none: all) of the tree at root and merges what each took into the manifest.
// Only it writes that file: the fast gate reads a value committed once.
func MeasureTests(root string, names []string, env func(string) string, now func() time.Time, errs, out io.Writer) int {
	setup := filepath.Join(root, "setup")
	tests, manifest := filepath.Join(setup, "tests"), filepath.Join(setup, "suite-data", "test-budgets.json")
	fail := func(format string, a ...any) int { fmt.Fprintf(errs, "measure-tests: "+format+"\n", a...); return 1 }
	names = slices.Clone(names)
	for i, n := range names {
		names[i] = filepath.Base(n) // the manifest's key
		if !regularFile(filepath.Join(tests, n)) {
			return fail("%s does not exist", filepath.Join(tests, n))
		}
	}
	if len(names) == 0 {
		entries, _ := os.ReadDir(tests)
		for _, e := range entries {
			if subjectFile.MatchString(e.Name()) {
				names = append(names, e.Name())
			}
		}
	}
	if len(names) == 0 {
		return fail("nothing to measure")
	}
	// a file that does not parse has no budget: bash parses as it goes, so a late break still exits 0
	for _, n := range names {
		if why, err := exec.Command("bash", "-n", filepath.Join(tests, n)).CombinedOutput(); err != nil {
			return fail("%s does not parse, so it cannot be measured — no budget was written for it:\n%s", n, why)
		}
	}
	doc := map[string]any{}
	if raw, err := os.ReadFile(manifest); err == nil {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&doc); err != nil {
			return fail("%s: %v", manifest, err)
		}
	} else if !absent(err) {
		return fail("%v", err)
	}
	all, _ := doc["files"].(map[string]any)
	if all == nil {
		all = map[string]any{}
	}
	for _, n := range names {
		t0 := now()
		rc := proc.DoneExit(command(".", "bash", filepath.Join(tests, n)).Run())
		took := pyFloat(math.RoundToEven(now().Sub(t0).Seconds()*100) / 100)
		all[n] = map[string]any{"seconds": took, "exit": rc}
		fmt.Fprintf(errs, "%-55s %8.2fs  exit=%d\n", n, now().Sub(t0).Seconds(), rc)
		if rc != 0 {
			fmt.Fprintf(errs, "measure-tests: %s FAILED while being measured (exit %d) — %ss is the duration of that failure, not a budget. setup/test-hw will refuse this manifest until the subject passes.\n", n, rc, took)
		}
	}
	threshold := doc["fast_gate_threshold_seconds"]
	if threshold == nil {
		threshold = pyFloat(2)
	}
	if v := env("MEASURE_TESTS_THRESHOLD"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return fail("MEASURE_TESTS_THRESHOLD=%s is no number", v)
		}
		threshold = pyFloat(f)
	}
	next := map[string]any{"measured_at": now().UTC().Format("2006-01-02T15:04:05Z"), "fast_gate_threshold_seconds": threshold, "files": all}
	if v, ok := doc["touched_budget_seconds"]; ok { // owned by hand, like the threshold
		next["touched_budget_seconds"] = v
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(next); err != nil {
		return fail("%v", err)
	}
	// renamed into place: a write that fails halfway leaves the committed manifest as it was
	tmp := manifest + ".tmp"
	err := os.WriteFile(tmp, b.Bytes(), 0o666)
	if err == nil {
		err = os.Rename(tmp, manifest)
	}
	if err != nil {
		os.Remove(tmp)
		return fail("%v", err)
	}
	fmt.Fprintf(out, "wrote %s: %d files classified, threshold %vs\n", manifest, len(all), threshold)
	// the measurement is judged where it is made: a subject over JOB_MAX turned red minutes later, in someone else's commit
	if gate := filepath.Join(setup, "test-budget-gate"); regularFile(gate) {
		ceilings := filepath.Join(setup, "suite-data", "test-budget-ceilings.tsv")
		if !regularFile(ceilings) {
			ceilings = ""
		}
		c := exec.Command("python3", gate, manifest, ceilings)
		c.Stdout, c.Stderr = errs, errs
		if c.Run() != nil {
			return 1
		}
	}
	return 0
}
