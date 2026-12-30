package gate

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/machine"
	"hwcore/internal/suite"
	"hwcore/internal/verdict"
)

const (
	subjectMax   = 20.0  // a subject budgeted above this is listed, never run here
	subjectAllow = 180.0 // budgeted seconds one commit may spend
)

type subject struct {
	name string
	secs float64 // +Inf: no budget
}

// selected are the subjects setup/gate-select names for these paths, the cheapest first.
func (c Change) selected(changed []string, budgets suite.Budgets) ([]subject, error) {
	list, err := os.CreateTemp("", "gate-changed.")
	if err != nil {
		return nil, err
	}
	defer os.Remove(list.Name())
	_, err = list.WriteString(strings.Join(changed, "\n") + "\n")
	if err := errors.Join(err, list.Close()); err != nil {
		return nil, err
	}
	pattern, err := suite.TriggerPattern(c.Repo.Dir)
	if err != nil || pattern == "" {
		return nil, fmt.Errorf("%s is absent, unreadable or empty; no subject was selected", suite.TriggerPatternFile)
	}
	var names []string
	for _, form := range []struct{ args, kinds []string }{{nil, []string{"subject"}}, {[]string{"touched"}, []string{"touched", "touched-skipped"}}} {
		cmd := exec.Command("python3", append([]string{"-I", "setup/gate-select", c.Repo.Dir, list.Name(), pattern}, form.args...)...)
		cmd.Dir = c.Repo.Dir
		// git's ambient environment answers for another repository, and HW_TASK for the executor's own run
		cmd.Env = slices.DeleteFunc(os.Environ(), func(e string) bool { return strings.HasPrefix(e, "GIT_") || strings.HasPrefix(e, "HW_TASK=") })
		var errs strings.Builder
		cmd.Stderr = &errs
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("setup/gate-select failed, so no subject was selected: %w\n%s", err, errs.String())
		}
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			if len(f) > 1 && slices.Contains(form.kinds, f[0]) {
				names = append(names, f[1])
			}
		}
	}
	slices.Sort(names)
	var out []subject
	for _, n := range slices.Compact(names) {
		s := subject{n, math.Inf(1)}
		if f, ok := budgets.Files[n]; ok {
			s.secs = f.Seconds
		}
		if _, err := os.Stat(filepath.Join(c.Repo.Dir, "setup/tests", n)); err == nil {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b subject) int { return cmp.Compare(a.secs, b.secs) })
	return out, nil
}

// notes narrows a commit of lane documentation alone to the subjects that read a live notes file; a tree with no such list
// runs them all.
func (c Change) notes(run []subject) ([]subject, error) {
	_, docs, err := verdict.LoadPaths(c.Repo, c.Tree).OnlyDocs(c.Parent, c.Tree, verdict.Docs)
	if !docs || err != nil {
		return run, err
	}
	raw, err := os.ReadFile(filepath.Join(c.Repo.Dir, "setup/suite-data/notes-commit-rows.txt"))
	if errors.Is(err, os.ErrNotExist) {
		return run, nil
	}
	if err != nil {
		return nil, err
	}
	rows := noteRows(raw)
	all := len(run)
	run = slices.DeleteFunc(run, func(s subject) bool {
		n, _, _ := strings.Cut(s.name, "-")
		return !slices.Contains(rows, n)
	})
	if n := all - len(run); n > 0 {
		fmt.Fprintf(c.Out, "gate: notes-only commit: %d touched subject(s) not run here (none reads a notes file; the batch gate runs them)\n", n)
	}
	return run, nil
}

// noteRows are the subject numbers of setup/suite-data/notes-commit-rows.txt.
func noteRows(raw []byte) []string {
	var rows []string
	for _, l := range strings.Split(string(raw), "\n") {
		if f := strings.Fields(l); len(f) > 0 && !strings.HasPrefix(f[0], "#") {
			rows = append(rows, f[0])
		}
	}
	return rows
}

// Touched has suite run the subjects of seconds that the commit's paths reach, on the working tree, and refuses a red one
// that is not red on the parent too. It never waits past its wall: what did not run is named and stays the batch gate's.
func Touched(c Change, getenv func(string) string) error {
	for _, f := range []string{"setup/gate-select", "setup/suite-data/test-budgets.json", suite.TriggerPatternFile} {
		if ok, err := c.has(f); !ok || err != nil {
			return err
		}
	}
	budgets, err := suite.LoadBudgets(filepath.Join(c.Repo.Dir, "setup/suite-data/test-budgets.json"))
	if err != nil {
		return fmt.Errorf("cannot read setup/suite-data/test-budgets.json: %w", err)
	}
	es, err := c.entries()
	if err != nil {
		return err
	}
	all, err := c.selected(paths(es), budgets)
	if err != nil {
		return err
	}
	if all, err = c.notes(all); err != nil || len(all) == 0 {
		return err
	}
	var run, later []string
	spent := 0.0
	for _, s := range all {
		switch {
		case s.secs > subjectMax:
			later = append(later, fmt.Sprintf("%s (%g s)", s.name, s.secs))
		case spent+s.secs > subjectAllow:
			later = append(later, fmt.Sprintf("%s (%g s, over this commit's %g s allowance)", s.name, s.secs, subjectAllow))
		default:
			spent += s.secs
			run = append(run, s.name)
		}
	}

	wall := 150 * time.Second
	if n, err := strconv.Atoi(getenv("COMMIT_TREE_SUBJECT_WALL_S")); err == nil && n > 0 {
		wall = time.Duration(n) * time.Second
	}
	stop := make(chan os.Signal, 2)
	machine.NotifyStops(stop)
	defer signal.Stop(stop)
	alarm := time.AfterFunc(wall, func() { stop <- syscall.SIGALRM }) // this check's own wall
	defer alarm.Stop()
	began := time.Now()

	ran := map[string]suite.Ran{}
	red := map[string]string{} // a red subject's first not-ok line
	var unread error
	code := 0
	if len(run) > 0 { // nothing to run is not asked of the suite
		code = suite.Run(suite.Options{Root: c.Repo.Dir, Out: c.Out, Err: c.Out, Stop: stop, Only: run, Done: func(name string, r suite.Ran) {
			ran[name] = r
			delete(red, name)
			if !r.Started || r.Cut || r.Code == 0 {
				return
			}
			out, err := os.ReadFile(r.Out)
			unread = errors.Join(unread, err)
			red[name] = ""
			for _, l := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(l, "not ok") {
					red[name] = l
					break
				}
			}
		}})
	}
	if code != 0 && code != 128+int(syscall.SIGALRM) {
		return fmt.Errorf("the touched subjects did not run to their end (suite exit %d); nothing was committed, ask again", code)
	}
	if unread != nil {
		return unread
	}

	done := 0
	var reds, hard []string
	for _, name := range run {
		r, ok := ran[name]
		switch {
		case !ok:
			later = append(later, fmt.Sprintf("%s (not finished: this check's %v wall allowance is spent)", name, wall))
		case !r.Started:
			later = append(later, name+" (could not start)")
		case r.Cut:
			later = append(later, name+" (FROZEN/TIMEOUT: killed)")
		default:
			done++
			if r.Code != 0 {
				reds = append(reds, name)
			}
		}
	}
	if len(reds) > 0 {
		var subjects []string
		for _, name := range reds {
			subjects = append(subjects, "setup/tests/"+name)
		}
		// red on the base only on this run's failing line: a base red for another reason excuses nothing
		why := map[string]string{}
		for _, name := range reds {
			why[name] = " [base could not be measured: no verdict within the wall]"
		}
		if time.Since(began) < wall {
			suite.BaseEach(c.Repo.Dir, c.Parent, subjects, io.Discard, stop, func(name, base, log string) {
				switch {
				case base != "red":
					why[name] = ""
				case red[name] != "" && slices.Contains(strings.Split(log, "\n"), red[name]):
					delete(why, name)
					fmt.Fprintf(c.Out, "gate: RED ON BASE TOO %s (not this commit's; allowed)\n", name)
				default:
					why[name] = " [base could not be measured: it is red, but not on this commit's failing line]"
				}
			})
		}
		for _, name := range reds {
			if w, ok := why[name]; ok {
				hard = append(hard, strings.TrimSuffix(name+": "+red[name], ": ")+w)
			}
		}
	}
	if done > 0 {
		green := ""
		if len(reds) == 0 {
			green = ", all green"
		}
		fmt.Fprintf(c.Out, "gate: ran %d touched subject(s) of seconds%s\n", done, green)
	}
	if later != nil {
		fmt.Fprintf(c.Out, "gate: NOT RUN here (they stay the batch gate's): %s\n", strings.Join(later, "; "))
	}
	if hard != nil {
		return refusal("touched-subject", "a subject this commit touches is red:\n%s\nRun it alone for the whole output: bash setup/tests/<n>-*.sh. Is the red the branch's or the base's: bash setup/test-hw --base \"$(git merge-base HEAD main)\" setup/tests/<n>-*.sh", indent(strings.Join(hard, "\n")))
	}
	return nil
}
