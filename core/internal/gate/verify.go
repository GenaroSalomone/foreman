package gate

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/machine"
	"hwcore/internal/proc"
	"hwcore/internal/verdict"
)

// Verify runs the suite on HEAD of the checkout at Root and, green, records the full verdict of its exact tree.
type Verify struct {
	Root      string
	Full      bool // every job, even when a recorded run could answer for most
	Out, Errs io.Writer
}

var (
	countLine   = regexp.MustCompile(`(?m)^[0-9]+ tests passed.*$`)
	incremental = regexp.MustCompile(`(?m)^INCREMENTAL: ([0-9]+) tests passed.*$`)
)

func (v Verify) store() (verdict.Store, verdict.Repo, error) {
	repo := verdict.Repo{Dir: v.Root}
	common, err := repo.CommonDir()
	return verdict.Store{Common: common, Paths: verdict.LoadPaths(repo, "main")}, repo, err
}

func (v Verify) say(format string, a ...any) {
	fmt.Fprintf(v.Errs, "verify-for-push: "+format+"\n", a...)
}

// Run is the whole verification: exit 0 with a verdict of HEAD's tree, else no verdict.
func (v Verify) Run() int {
	Scrub()
	code, err := v.run()
	if err != nil {
		v.say("%v", err)
		return max(code, 1)
	}
	return code
}

// clean refuses uncommitted tracked work the suite could read: there would be no one tree this run verifies.
func clean(repo verdict.Repo, paths verdict.Paths) (dirty string, err error) {
	if dirty, err = repo.Git("status", "--porcelain", "--untracked-files=no"); err != nil || dirty == "" {
		return dirty, err
	}
	// the index and the tracked worktree, each as a tree of its own: a staged change can be gone from disk. No ref moves.
	for _, snapshot := range [][]string{{"write-tree"}, {"stash", "create"}} {
		tree, err := repo.Git(snapshot...)
		ok := false
		if err == nil {
			_, ok, err = paths.OnlyDocs("HEAD", tree, verdict.Docs|verdict.Notes)
		}
		if err != nil {
			return "", fmt.Errorf("cannot tell which tracked paths are dirty, so refusing: %w", err)
		}
		if !ok {
			return "", fmt.Errorf("the working tree has uncommitted changes to a path the suite can read, so there is no single commit whose tree this run would verify.\n%s\nCommit or stash first, then re-run this", dirty)
		}
	}
	return dirty, nil
}

// export asks setup/export/check of the tree the verdict is for, extracted from git, never of the working tree.
func exportOfTree(repo verdict.Repo, tree string) error {
	names, err := repo.Git("ls-tree", "--name-only", tree, "setup/export/check", "setup/export/manifest")
	if err != nil || len(strings.Fields(names)) < 2 {
		return err
	}
	dir, err := os.MkdirTemp("", "verify-for-push-export.*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tracked, err := repo.Git("ls-tree", "-r", "--name-only", tree)
	if err != nil {
		return err
	}
	at, tar := dir+"/tree", dir+"/tree.tar"
	if _, err := repo.Git("archive", "--format=tar", "-o", tar, tree); err != nil {
		return err
	}
	if err := errors.Join(os.Mkdir(at, 0o755), os.WriteFile(dir+"/tracked", []byte(tracked+"\n"), 0o644), exec.Command("tar", "-xf", tar, "-C", at).Run()); err != nil {
		return fmt.Errorf("cannot extract tree %s for the export check: %w", tree, err)
	}
	out, err := exec.Command("python3", at+"/setup/export/check", "--root", at, "--tracked", dir+"/tracked").CombinedOutput()
	if err != nil {
		return fmt.Errorf("setup/export/check refused this tree (%v), so it is not verified and the push would be refused:\n%s\nFix it, commit, and ask again; to see it cheaply:  python3 setup/export/check", err, out)
	}
	return nil
}

// plan is what setup/verdict-incremental answered: only is the file of the jobs to run, "" for all of them.
type plan struct {
	only, base, reds, depth string
}

func (v Verify) plan(tmp, tree string) plan {
	p := plan{depth: "1"}
	vi := filepath.Join(v.Root, "setup/verdict-incremental")
	if _, err := os.Stat(vi); err != nil {
		return p
	}
	only := tmp + "/only"
	args := []string{vi, "plan", v.Root}
	if v.Full {
		args = append(args, "--full")
	}
	if base := os.Getenv("HW_VERDICT_BASE_TREE"); base != "" {
		args = append(args, "--base-tree", base)
	}
	out, err := exec.Command("python3", append(args, "--tree", tree, "--out", only)...).CombinedOutput()
	head, rest, _ := strings.Cut(strings.TrimRight(string(out), "\n"), "\n")
	field := func(re string) string {
		if m := regexp.MustCompile(re).FindStringSubmatch(head); m != nil {
			return m[1]
		}
		return ""
	}
	base := field(`base_tree=([0-9a-f]+)`)
	switch {
	case err != nil:
		v.say("full run — the planner failed (%v): %s", err, head)
	case strings.HasPrefix(head, "incremental ") && base != "":
		p = plan{only: only, base: base, reds: field(` base_reds=([0-9]+) `), depth: cmp.Or(field(` chain_depth=([0-9]+)$`), p.depth)}
		v.say("INCREMENTAL — %s", head)
		for _, l := range strings.Split(rest, "\n") {
			if strings.HasPrefix(l, "run ") {
				fmt.Fprintln(v.Errs, "    "+l)
			}
		}
	case strings.HasPrefix(head, "full "):
		v.say("full run — %s", strings.TrimPrefix(head, "full "))
	default:
		v.say("full run — the planner said: %s", head)
	}
	return p
}

// lineOf is the value of the `key=` line of a file the runner may not have written.
func lineOf(path, key string) string {
	b, _ := os.ReadFile(path)
	for _, l := range strings.Split(string(b), "\n") {
		if val, ok := strings.CutPrefix(l, key+"="); ok {
			return val
		}
	}
	return ""
}

// measured is the run of one tree: what was asked, and what the runner left in tmp.
type measured struct {
	Verify
	store             verdict.Store
	repo              verdict.Repo
	commit, tree, tmp string
	cold              string // "1" a run that read no cache, not one that happened to hit none
	plan              plan
}

func (v Verify) run() (int, error) {
	s, repo, err := v.store()
	if err != nil {
		return 1, err
	}
	m := measured{Verify: v, store: s, repo: repo, cold: "1"}
	if c := os.Getenv("HW_TEST_NO_CACHE"); c == "" || c == "0" {
		m.cold = "0"
	}
	if covered, err := m.prepare(); err != nil || covered {
		return 0, err
	}
	if m.tmp, err = os.MkdirTemp("", "verify-for-push.*"); err != nil {
		return 1, err
	}
	defer os.RemoveAll(m.tmp)
	m.plan = v.plan(m.tmp, m.tree)
	var log bytes.Buffer
	started := time.Now()
	rc, cut, err := m.suite(&log)
	if err != nil {
		return 1, err
	}
	if cut != nil {
		return 128 + int(cut.(syscall.Signal)), fmt.Errorf("stopped by %v: the suite was ended and no verdict is cached", cut)
	}
	return m.record(rc, strconv.Itoa(int(time.Since(started).Seconds())), log.String())
}

// prepare refuses what cannot be verified and says when a verdict already answers.
func (m *measured) prepare() (covered bool, err error) {
	if m.Full && m.cold == "0" {
		m.say("--full with the verdict cache on records cold=0: the release cut will refuse this verdict — for the pre-cut gate run HW_TEST_NO_CACHE=1 bash setup/verify-for-push --full")
	}
	dirty, err := clean(m.repo, m.store.Paths)
	if err != nil {
		return false, err
	}
	if dirty != "" {
		m.say("the working tree has uncommitted tracked changes to documentation the suite does not read — verifying HEAD's tree anyway.\n%s", dirty)
	}
	ids, err := m.repo.Git("rev-parse", "HEAD", "HEAD^{tree}")
	if err != nil {
		return false, err
	}
	m.commit, m.tree, _ = strings.Cut(ids, "\n")
	if err := exportOfTree(m.repo, m.tree); err != nil || m.Full {
		return false, err
	}
	allow := verdict.Cover(0)
	if m.cold == "0" {
		allow = verdict.Docs // a cold run measures the tree itself
	}
	a, err := m.store.Covers(m.tree, verdict.Full, allow)
	switch {
	case err != nil:
		return false, err
	case a.How == "exact" && (m.cold == "0" || a.By.Get("cold") != "0"):
		m.say("tree %s already has a full verdict — nothing to run; --full measures it again.", m.tree)
	case a.How == "docs":
		m.say("tree %s differs from tree %s, which has a full verdict, only in lane documentation the suite does not read — nothing to run; --full measures it.", m.tree, a.Tree)
	default:
		return false, nil
	}
	return true, nil
}

// suite runs setup/test-hw streamed; a signal ends its whole tree and is returned.
func (m measured) suite(log io.Writer) (rc int, cut os.Signal, err error) {
	if m.plan.only != "" {
		m.say("running the jobs a recorded run cannot vouch for against %s (tree %s).", m.commit, m.tree)
	} else {
		m.say("running the full suite against %s (tree %s).", m.commit, m.tree)
	}
	// an earlier red of this tree is not this run's
	if err := errors.Join(os.MkdirAll(m.store.Dir(), 0o755), ignoreAbsent(os.Remove(m.red()))); err != nil {
		return 1, nil, err
	}
	timings := os.Getenv("HW_TEST_TIMINGS")
	if timings == "" {
		timings = filepath.Join(os.TempDir(), "verify-for-push-timings."+m.tree+".tsv")
	}
	c := exec.Command("bash", "setup/test-hw", "--keep-going")
	// every knob of the runner is set here, never inherited: a narrowed or fast run must not be cached as a full one
	c.Dir, c.Env = m.Root, append(os.Environ(), "HW_TEST_ONLY="+m.plan.only, "HW_TEST_RESULTS="+m.tmp+"/results",
		"HW_TEST_REPLAYED="+m.tmp+"/replayed", "HW_TEST_TREE="+m.tree, "HW_TEST_TIMINGS="+timings, "HW_TEST_GATE=full")
	out := io.MultiWriter(log, m.Out)
	c.Stdout, c.Stderr = out, out
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	sig := make(chan os.Signal, 8)
	machine.NotifyStops(sig)
	defer signal.Stop(sig)
	if err := c.Start(); err != nil {
		return 1, nil, fmt.Errorf("cannot start the runner: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err = <-done:
		select {
		case cut = <-sig:
		default:
		}
	case cut = <-sig:
		machine.New(os.Getenv).EndTree(c.Process.Pid, 10*time.Second)
		err = <-done
	}
	return proc.DoneExit(err), cut, nil
}

func (m measured) red() string { return filepath.Join(m.store.Dir(), m.tree+".red") }

// record leaves the per-job record of every run, then the red list or the verdict.
func (m measured) record(rc int, elapsed, log string) (int, error) {
	rows, err := os.ReadFile(m.tmp + "/results")
	if err := ignoreAbsent(err); err != nil {
		return 1, fmt.Errorf("cannot read the runner's results, so no verdict is cached: %w", err)
	}
	// green or red: the next, nearby tree starts from it
	vi := filepath.Join(m.Root, "setup/verdict-incremental")
	if _, err := os.Stat(vi); err == nil && len(rows) > 0 {
		args := []string{vi, "record", m.Root, "--results", m.tmp + "/results", "--rc", strconv.Itoa(rc), "--elapsed", elapsed, "--tree", m.tree, "--commit", m.commit}
		if m.plan.only != "" {
			args = append(args, "--base-tree", m.plan.base)
		}
		c := exec.Command("python3", args...)
		c.Stdout, c.Stderr = m.Errs, m.Errs
		if err := c.Run(); err != nil {
			m.say("could not record this run's per-job results (%v) — the next run on a nearby tree will not start from it", err)
		}
	}
	if rc != 0 {
		m.listReds(string(rows))
		return 1, fmt.Errorf("FAILED after %ss — no verdict cached; setup/hooks/pre-push will refuse this tree.", elapsed)
	}
	if err := m.write(elapsed, log); err != nil {
		return 1, fmt.Errorf("the suite passed and no verdict could be written, so this tree is not verified: %w", err)
	}
	passed := "PASSED"
	if m.plan.only != "" {
		passed += " (INCREMENTAL on " + m.plan.base + ")"
	}
	m.say("%s in %ss — cached for tree %s. setup/hooks/pre-push will now let this exact tree through instantly.", passed, elapsed, m.tree)
	return 0, nil
}

func (m measured) listReds(rows string) {
	if rows == "" {
		return
	}
	var names strings.Builder
	for _, l := range strings.Split(rows, "\n") {
		if f := strings.Split(l, "\t"); len(f) > 2 && f[2] == "red" {
			names.WriteString(f[0] + "\n")
		}
	}
	tmp := fmt.Sprintf("%s.tmp.%d", m.red(), os.Getpid())
	err := os.WriteFile(tmp, []byte(names.String()), 0o644)
	if err == nil {
		err = os.Rename(tmp, m.red())
	}
	if err != nil {
		m.say("cannot leave the red list %s: %v", m.red(), err)
	}
}

// write is the green run's verdict; an incremental one names the run it stands on.
func (m measured) write(elapsed, log string) error {
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	headline, pairs := "", []string{}
	if m.plan.only == "" {
		if all := countLine.FindAllString(log, -1); all != nil {
			headline = all[len(all)-1]
		}
	} else {
		list, err := os.ReadFile(m.plan.only)
		if err != nil {
			return fmt.Errorf("cannot read the list of jobs that ran: %w", err)
		}
		n, jobs := "0", strconv.Itoa(len(strings.FieldsFunc(string(list), func(r rune) bool { return r == '\n' })))
		if all := incremental.FindAllStringSubmatch(log, -1); all != nil {
			n = all[len(all)-1][1]
		}
		headline = fmt.Sprintf("%s tests passed  (TRACKED only — INCREMENTAL: the %s jobs a recorded run (tree %s) cannot vouch for; the rest are that run's)", n, jobs, m.plan.base)
		if m.plan.reds != "" && m.plan.reds != "0" {
			headline = fmt.Sprintf("%s — started from a red run: %s red job(s), all re-run)", strings.TrimSuffix(headline, ")"), m.plan.reds)
		}
		pairs = []string{"incremental", "1", "base_tree", m.plan.base, "chain_depth", m.plan.depth, "jobs_rerun", jobs}
	}
	replayed := m.tmp + "/replayed"
	if n := lineOf(replayed, "n"); n != "" {
		at, err := strconv.ParseInt(lineOf(replayed, "at"), 10, 64)
		if err != nil {
			return fmt.Errorf("the runner replayed %s jobs and named no time for them: %w", n, err)
		}
		pairs = append([]string{"replayed", n, "replayed_from_tree", cmp.Or(lineOf(replayed, "from_tree"), "-"),
			"replayed_from_at", lineOf(replayed, "at"), "replayed_age_seconds", strconv.FormatInt(time.Now().Unix()-at, 10)}, pairs...)
	}
	return m.store.Write(verdict.New(append([]string{"commit", m.commit, "tree", m.tree, "gate", "full", "verified_at", time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"elapsed_seconds", elapsed, "headline", headline, "host", host, "impl", "go", "cold", m.cold}, pairs...)...))
}

func ignoreAbsent(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
