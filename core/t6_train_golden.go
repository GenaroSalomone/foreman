package main

// hw train add: the golden check. A build blesses the goldens it moved against its OWN base; main moves on; the train push meets the
// stale golden after the suite's minutes and holds every task on the train (12-10: golden 174 stale after retention-sweep, 20.8 h).
// The red is knowable at add time: the build merged on the tip of main, and only the subjects that COMPARE TO A GOLDEN
// (`# gate-reference:` naming a setup/fixtures reference in the header; the installers' previous-installer comparisons are not) and read a path the build changed, run. A build that reaches none costs a few git calls.
//
// What reaches what is MEASURED data of the tree under check, not a guess here: setup/suite-data/subject-deps.txt (path TAB subjects),
// the one map the verdict cache keys on. `setup/gate-select` does not do it: it does not read core/, and 174 was never named by core/t4_reap.go.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	goldenDeps    = "setup/suite-data/subject-deps.txt"
	goldenTimeout = 5 * time.Minute
)

// goldenReached is the golden-comparing subjects (their names) that read a changed path, or are one.
func goldenReached(deps string, refs, changed []string) []string {
	ch := map[string]bool{}
	for _, p := range changed {
		ch[p] = !strings.HasSuffix(p, "_test.go") || strings.HasPrefix(p, "setup/tests/") // a Go test file moves no output a golden holds, however many subjects copy core/
	}
	hit := map[string]bool{}
	for _, l := range strings.Split(deps, "\n") {
		p, subs, ok := strings.Cut(l, "\t")
		if ok && ch[p] {
			for _, s := range strings.Fields(subs) {
				hit[s] = true
			}
		}
	}
	var out []string
	for _, s := range refs {
		if hit[s] || ch["setup/tests/"+s] {
			out = append(out, s)
		}
	}
	return out
}

// goldenRun is one subject (setup/tests/<n>.sh) run in a tree.
type goldenRun struct {
	subject, out string
	rc           int
}

// gOut is the output of a git call whose failure is an answer ("" — no such file), never an error to show.
func (r *trainRun) gOut(args ...string) string { return bashSub(r.g(args...).Out) }

// goldenCheck refuses (nothing added) a build whose golden-comparing subjects are red once it is merged on main's tip, unless they are red on main's tip alone.
func (r *trainRun) goldenCheck(task, sha string) {
	b, ok := r.tip("refs/heads/" + r.base)
	if !ok || r.has(sha, b) {
		return
	}
	merged, _, _ := r.mergeCommit(b, sha, task) // the merge the train will make (a conflict is mergeIn's to name)
	if merged == "" {
		return
	}
	changed := strings.Fields(r.gOut("diff", "--name-only", b, merged))
	var refs []string
	for _, f := range strings.Fields(r.gOut("grep", "-l", "^# gate-reference:.*setup/fixtures/", merged, "--", "setup/tests")) {
		refs = append(refs, filepath.Base(f))
	}
	reached := goldenReached(r.gOut("show", merged+":"+goldenDeps), refs, changed)
	if slices.ContainsFunc(changed, func(p string) bool { return strings.HasPrefix(p, "setup/tests/contract-hw/golden") }) {
		r.say("golden check: Go contract goldens: left to the push") // minutes of go test; the push catches them
	}
	if len(reached) == 0 {
		return
	}
	tmp, err := os.MkdirTemp("", "hw-golden-")
	if err != nil {
		return
	}
	tmp = trainPhys(tmp)
	wt, wb := filepath.Join(tmp, "merged"), filepath.Join(tmp, "main")
	onMain := false
	defer func() {
		r.g("worktree", "remove", "--force", wt)
		if onMain {
			r.g("worktree", "remove", "--force", wb)
		}
		os.RemoveAll(tmp)
	}()
	if res := r.g("worktree", "add", "--detach", wt, merged); res.RC != 0 {
		return
	}
	env := []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "USER=" + os.Getenv("USER"), "TMPDIR=" + os.TempDir()}
	run := func(dir, subject string) goldenRun {
		res := extRun(extCall{Dir: dir, Env: env, Name: "bash", Args: []string{"setup/tests/" + subject}, Merge: true, Timeout: goldenTimeout})
		return goldenRun{subject, res.Out, res.RC}
	}
	r.say("golden check: %d golden-comparing run(s) on %s merged on %s (%s): %s", len(reached), task, r.base, r.short(b), strings.Join(reached, " "))
	ran := make([]goldenRun, len(reached))
	var wg sync.WaitGroup
	for i, subject := range reached {
		wg.Add(1)
		go func() { defer wg.Done(); ran[i] = run(wt, subject) }()
	}
	wg.Wait()
	for _, g := range ran {
		if g.rc == 0 {
			continue
		}
		// red on main's tip alone too: not this build's, and holding every add for it helps no one
		if !onMain {
			onMain = r.g("worktree", "add", "--detach", wb, b).RC == 0
		}
		if onMain && run(wb, g.subject).rc != 0 {
			r.say("golden check: setup/tests/%s is red on %s too — not this build's", g.subject, r.base)
			continue
		}
		r.refuseGolden(task, g, wt)
	}
}

// refuseGolden names the red golden test, what differed, and how to bless it.
func (r *trainRun) refuseGolden(task string, g goldenRun, wt string) {
	var lines []string
	for _, l := range strings.Split(g.out, "\n") {
		if strings.HasPrefix(l, "not ok") || strings.Contains(l, "DIFFERS") || strings.Contains(l, "differs") {
			lines = append(lines, "    "+l)
		}
	}
	if len(lines) > 12 {
		lines = append(lines[:12], "    …")
	}
	if hdr, err := os.ReadFile(filepath.Join(wt, "setup/tests", g.subject)); err == nil {
		for _, l := range strings.Split(string(hdr), "\n") {
			if strings.HasPrefix(l, "# gate-reference:") {
				lines = append(lines, "    "+l)
				break
			}
		}
	}
	how := "re-bless its golden against " + r.base + " (its header says how), commit, and `hw train add` again"
	r.errf("hw train: %s — nothing was added: %s is red with this build merged on %s, so its golden is stale against main.\n%s\n  %s\n", task, "setup/tests/"+g.subject, r.base, strings.Join(lines, "\n"), how)
	panic(exitNow{1})
}
