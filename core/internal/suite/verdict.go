package suite

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hwcore/internal/machine"
	"hwcore/internal/verdict"
)

// The verdict cache is setup/verdict-cache's, so a green of one runner is replayed by the other: both ask it with the same
// idx/kind/path/arg lines.

func (r *run) cacheTool(args ...string) (string, error) {
	return r.tool("python3", append([]string{r.sub("verdict-cache")}, args...)...)
}

func (r *run) jobsFile() string { return r.dir + "/jobs.in" }

// cacheable is false in a nested run, with the cache off, and in a tree without the tool.
func (r *run) cacheable() bool {
	return r.has("verdict-cache") && r.getenv("TEST_HW_NESTED") == "" && r.getenv("HW_VERDICT_CACHE") != "off"
}

// mode is the gate and whether the run is cold; "" for a run that keeps and replays no red run's greens.
func (r *run) mode() string {
	if !r.cacheable() || r.getenv("HW_TEST_ONLY") != "" {
		return ""
	}
	gate, warm := "full", "warm"
	if r.fast {
		gate = "fast"
	}
	if v := r.getenv("HW_TEST_NO_CACHE"); v != "" && v != "0" {
		warm = "cold"
	}
	return gate + "-" + warm
}

func (r *run) replayed(j *job, i int, prior string) {
	j.seen, j.prior = true, prior
	j.ran = Ran{Out: fmt.Sprintf("%s/%d.out", r.dir, i)}
}

// replay marks the jobs a green with the same inputs, or a red run of this same tree, already answers.
func (r *run) replay() {
	if !r.cacheable() {
		return
	}
	var lines strings.Builder
	for i, j := range r.jobs {
		fmt.Fprintf(&lines, "%d\t%s\t%s\t%s\n", i, j.Kind, j.Path, j.Arg)
	}
	os.WriteFile(r.jobsFile(), []byte(lines.String()), 0o600)
	m := r.mode()
	if !strings.HasSuffix(m, "-cold") {
		if dir, err := r.cacheTool("dir"); err == nil && dir != "off" {
			r.set("HW_VERDICT_CACHE", dir) // the Go mutant runners keep their verdicts in the same store
		}
		r.replayCache()
	}
	if m != "" {
		r.replayRed(m)
	}
}

// each calls f for the rows `idx<TAB>...` of at least n fields that name a job.
func (r *run) each(out string, n int, f func(i int, j *job, field []string)) {
	for _, l := range strings.Split(out, "\n") {
		field := strings.Split(l, "\t")
		var i int
		if _, err := fmt.Sscan(field[0], &i); err != nil || i < 0 || i >= len(r.jobs) || len(field) < n {
			continue
		}
		f(i, r.jobs[i], field)
	}
}

// replayCache answers from a green with the same inputs.
func (r *run) replayCache() {
	plan, _ := r.cacheTool("plan", r.jobsFile(), r.dir)
	hit, never := 0, 0
	r.each(plan, 3, func(i int, j *job, f []string) {
		switch f[1] {
		case "never":
			never++
		case "miss":
			j.key = f[2]
		case "hit":
			if _, err := os.Stat(fmt.Sprintf("%s/%d.out", r.dir, i)); err == nil {
				r.replayed(j, i, strings.Join(f[3:], ""))
				hit++
			}
		}
	})
	// setup/measure/throughput.py reads this line.
	r.sayf("runner: verdict cache — %d of %d jobs replayed from a green with the same inputs, %d never cached, %d run (HW_TEST_NO_CACHE=1 runs cold)\n",
		hit, len(r.jobs), never, len(r.jobs)-hit-never)
}

// replayRed answers from a red run of this same tree.
func (r *run) replayRed(m string) {
	tree, err := r.cacheTool("tree")
	if err != nil || tree == "" {
		return
	}
	r.tree = tree
	rows, _ := r.cacheTool("runplan", m, tree, r.jobsFile(), r.dir+"/rr")
	n, oldest, at, from := 0, "", "", ""
	r.each(rows, 4, func(i int, j *job, f []string) {
		if j.seen || os.Rename(fmt.Sprintf("%s/rr/%d.out", r.dir, i), fmt.Sprintf("%s/%d.out", r.dir, i)) != nil {
			return
		}
		r.replayed(j, i, strings.Join(f[4:], ""))
		n++
		if oldest == "" || f[2] < oldest {
			oldest, at = f[2], f[1]
		}
		if from == "" || from == f[3] {
			from = f[3]
		} else {
			from = "mixed"
		}
	})
	if n == 0 {
		return
	}
	r.replays = n
	left := 0
	for _, j := range r.jobs {
		if !j.seen {
			left++
		}
	}
	r.sayf("runner: replayed %d green jobs from the red run of %s; running %d\n", n, at, left)
	if p := r.apart(r.getenv("HW_TEST_REPLAYED")); p != "" {
		os.WriteFile(p, fmt.Appendf(nil, "n=%d\nat=%s\nfrom_tree=%s\n", n, oldest, from), 0o644)
	}
}

// store keeps a green that ran.
func (r *run) store(j *job) {
	if j.key == "" || !j.ranIt {
		return
	}
	desc := string(j.Kind) + ":" + j.Name + fmt.Sprintf(" wall_s=%d", j.secs())
	if _, err := r.cacheTool("put", j.key, "0", j.ran.Out, desc); err == nil {
		r.stored = append(r.stored, j.key)
	}
}

// keepGreens keeps a red run's greens for a re-run of the same tree. A run that replayed keeps nothing: one hop.
func (r *run) keepGreens(witness bool) {
	if r.tree == "" || r.replays > 0 {
		return
	}
	if witness {
		r.sayf("runner: this run is red and a job reached the herdr witness socket: kept no green for a re-run\n")
		return
	}
	for i, j := range r.jobs[:r.next] { // the judged ones: a stopped run has finished jobs it never checked
		if j.out.why != "" {
			continue
		}
		if b, err := os.ReadFile(j.ran.Out); err == nil {
			os.WriteFile(fmt.Sprintf("%s/%d.green", r.dir, i), b, 0o600)
			took := ""
			if j.ranIt {
				took = fmt.Sprint(j.secs())
			}
			os.WriteFile(fmt.Sprintf("%s/%d.status", r.dir, i), []byte("elapsed="+took+"\n"), 0o600)
		}
	}
	r.cacheTool("runstore", r.mode(), r.tree, r.jobsFile(), r.dir)
}

func (r *run) clearGreens() {
	if r.tree != "" {
		r.cacheTool("runclear", r.mode(), r.tree, r.jobsFile())
	}
}

// reached is the witness's finding, "" when no job reached it; a run that did vouches for none of its greens.
func (r *run) reached() string {
	b, _ := os.ReadFile(r.dir + "/herdr-witness.log")
	if len(b) == 0 {
		return ""
	}
	for _, k := range r.stored {
		r.cacheTool("forget", k)
	}
	first, _, _ := strings.Cut(string(b), "\n")
	return fmt.Sprintf("\nnot ok - runner: %d connection(s) reached the herdr WITNESS socket that stood where the live pane's address was — some job addressed the pane it was started from, which on a live pane is a write onto somebody's session. First request: %s\n",
		bytes.Count(b, []byte("\n")), first)
}

// record is what a run leaves for others to trust: the fast verdict, the executor's verdict and the receipt's row.
type record struct {
	r                          *run
	live, head, tree, pin, why string
	source, fastTree           string
	receipt                    io.WriteCloser
	done                       *exec.Cmd
}

func (r *run) git(live string, args ...string) (string, error) {
	return r.tool("git", append([]string{"-C", live}, args...)...)
}

func (r *run) clean(live string) (head string, ok bool) {
	head, err := r.git(live, "rev-parse", "--verify", "-q", "HEAD^{commit}")
	dirty, err2 := r.git(live, "status", "--porcelain", "--untracked-files=normal")
	return head, err == nil && err2 == nil && dirty == ""
}

// freshPaths says the paths file is the branch's diff against main, byte for byte.
func (r *run) freshPaths(live, file string) bool {
	base, err := r.git(live, "merge-base", "HEAD", "main")
	if err != nil {
		return false
	}
	diff, err := r.git(live, "diff", "--name-only", base)
	b, err2 := os.ReadFile(file)
	return err == nil && err2 == nil && strings.TrimSuffix(string(b), "\n") == diff
}

// open decides, before anything runs, what this run may record.
func (r *run) open() *record {
	rec := &record{r: r, live: r.getenv("TEST_HW_LIVE_ROOT")}
	if rec.live == "" {
		rec.live = r.root
	}
	r.began = time.Now()
	changed, keep := r.getenv("HW_TEST_CHANGED"), ""
	if r.KeepGoing {
		keep = " --keep-going"
	}
	if r.fast {
		rec.openFast()
		rec.openExec(changed, keep)
	}
	receipt := r.sub("gate-receipt.sh")
	if !r.has("gate-receipt.sh") || r.Shadow || r.getenv("HW_TEST_ONLY") != "" || changed != "" && !r.Executor {
		return rec
	}
	line, paths := "HW_TEST_GATE=full bash setup/test-hw"+keep, ""
	if r.fast {
		line = "HW_TEST_GATE=fast bash setup/test-hw" + keep
		if changed != "" {
			line, paths = "HW_TEST_GATE=fast HW_TEST_CHANGED="+changed+" bash setup/test-hw"+keep, changed
		}
	}
	// one shell holds the script's state from the start of the run to its exit status
	rec.done = exec.Command("bash", "-c", `. "$1"; gate_receipt_begin "$2" "$3" "$4"; echo; read -r rc; gate_receipt_end "$rc"`, "_", receipt, rec.live, line, paths)
	rec.done.Env = r.env
	in, err := rec.done.StdinPipe()
	out, err2 := rec.done.StdoutPipe()
	if err != nil || err2 != nil || rec.done.Start() != nil {
		rec.done = nil
		return rec
	}
	out.Read(make([]byte, 1)) // it has read the checkout
	rec.receipt = in
	return rec
}

// openFast names the tree a green whole fast gate would be recorded for: the bytes under test.
func (rec *record) openFast() {
	r := rec.r
	pattern, err := r.tool("bash", "-c", `. "$1" && printf %s "$SUITE_TRIGGER_PATTERN"`, "_", r.sub("hooks/suite-trigger-pattern.sh"))
	if err != nil || pattern == "" {
		rec.why = "setup/hooks/suite-trigger-pattern.sh is absent or names nothing"
		return
	}
	dirty, err := r.git(rec.live, "diff", "--name-only", "HEAD")
	rx, err2 := regexp.CompilePOSIX(pattern)
	if err != nil || err2 != nil {
		rec.why = "could not compute which tracked paths are dirty"
		return
	}
	rec.source = "head"
	for _, p := range strings.Split(dirty, "\n") {
		if p != "" && rx.MatchString(p) {
			rec.source = "worktree"
		}
	}
	rec.fastTree = machine.WorkTree(rec.live)
	if rec.source == "head" {
		rec.head, _ = r.git(rec.live, "rev-parse", "HEAD^{tree}")
	}
}

// openExec is the pinned verification of an executor: the touched form on a clean checkout, the line byte for byte.
func (rec *record) openExec(changed, keep string) {
	r := rec.r
	art := r.getenv("HW_ARTIFACTS")
	if !r.Executor || changed != art+"/changed" {
		return
	}
	b, err := os.ReadFile(r.getenv("HW_WORKDIR") + "/.hw/" + r.getenv("HW_RUN") + "/verify")
	line := strings.TrimSpace(string(b))
	want := `git diff --name-only "$(git merge-base HEAD main)" > "$HW_ARTIFACTS/changed"; HW_TEST_CHANGED="$HW_ARTIFACTS/changed" HW_TEST_GATE=fast bash setup/test-hw` + keep
	if err != nil || line != want || !r.freshPaths(rec.live, changed) {
		return
	}
	if _, ok := r.clean(rec.live); !ok {
		return
	}
	if rec.tree, err = r.git(rec.live, "rev-parse", "HEAD^{tree}"); err == nil {
		rec.pin = line
	}
}

// write puts a verdict at path by a rename.
func (rec *record) write(path, body string) bool {
	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	os.MkdirAll(filepath.Dir(path), 0o755)
	if os.WriteFile(tmp, []byte(body), 0o644) != nil {
		return false
	}
	return rec.publish(tmp, path)
}

// publish renames a staged verdict into place; under the snapshot it stays staged, and the snapshot renames it once its own
// check passes.
func (rec *record) publish(tmp, path string) bool {
	if handoff := rec.r.getenv("TEST_HW_FAST_VERDICT_HANDOFF"); handoff != "" && !rec.r.Shadow {
		parts := strings.Split(filepath.Base(path), ".")
		tree := parts[0]
		if len(parts) > 1 && parts[1] != "fast" {
			tree = parts[1]
		}
		return os.WriteFile(handoff, []byte(tmp+"\n"+path+"\n"+tree+"\n"), 0o644) == nil
	}
	return os.Rename(tmp, path) == nil
}

func (rec *record) common() (string, error) {
	return rec.r.git(rec.live, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

// fastVerdict records `<tree>.fast` for a whole, green fast gate; a selected one is not the gate.
func (r *run) fastVerdict(headline string) {
	if r.fast && !r.Selected {
		r.fastLine = headline
	} else if r.Selected {
		r.sayf("runner: no fast-gate verdict cached — a SELECTED run is not the whole fast gate\n")
	}
}

// close records what the exit status allows and returns it.
func (rec *record) close(code int) int {
	if code == 0 {
		common, err := rec.common()
		rec.fastGate(common, err)
		if err == nil {
			rec.execVerdict(common)
		}
	}
	rec.receiptEnd(code)
	return code
}

// fastGate writes `<tree>.fast` for the headline a green whole fast gate left.
func (rec *record) fastGate(common string, err error) {
	r := rec.r
	if r.fastLine == "" {
		return
	}
	switch {
	case err != nil || rec.fastTree == "":
		r.sayf("runner: no fast-gate verdict cached — %s\n", cmp.Or(rec.why, rec.live+" is not a git checkout with a HEAD"))
	case rec.source == "worktree" && machine.WorkTree(rec.live) != rec.fastTree:
		r.sayf("runner: no fast-gate verdict cached — the working tree changed while the gate ran, so the tree it named is not the one tested\n")
	default:
		tree := rec.fastTree
		if rec.source == "head" {
			tree = rec.head
		}
		commit, _ := r.git(rec.live, "rev-parse", "HEAD")
		host, _ := os.Hostname()
		impl, suffix := "go", ""
		if r.Shadow {
			impl, suffix = "shadow", ".shadow"
		}
		tmp, path, err := verdict.Store{Common: common}.Stage(verdict.New("commit", commit, "tree", tree, "source", rec.source,
			"gate", "fast", "impl", impl, "verified_at", stamp(), "headline", r.fastLine, "host", host), suffix)
		if err == nil && rec.publish(tmp, path) {
			r.sayf("runner: fast-gate verdict cached for tree %s (gate=fast) — pre-push and the release cut accept it for the exact tree\n", tree)
		} else {
			if err != nil { // Stage failed: it has no path to name
				path = err.Error()
			}
			r.sayf("runner: could not write the fast-gate verdict at %s — a push will ask for one\n", path)
		}
	}
}

// execVerdict writes the verdict of the executor's pinned line.
func (rec *record) execVerdict(common string) {
	r := rec.r
	if rec.pin == "" {
		return
	}
	tree, terr := r.git(rec.live, "rev-parse", "HEAD^{tree}")
	if _, ok := r.clean(rec.live); ok && terr == nil && tree == rec.tree {
		rec.write(r.apart(machine.VerdictFile(common, rec.tree, rec.pin)), machine.VerdictBody(rec.tree, rec.pin, time.Now()))
	}
}

func (rec *record) receiptEnd(code int) {
	if rec.done != nil {
		fmt.Fprintln(rec.receipt, code)
		rec.receipt.Close()
		rec.done.Wait()
	}
}

func stamp() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// timingsPath is HW_TEST_TIMINGS; a whole fast gate started by hand keeps them without being asked.
func (r *run) timingsPath() string {
	p := r.getenv("HW_TEST_TIMINGS")
	if p == "" && r.fast && r.getenv("HW_TEST_CHANGED") == "" && r.getenv("TEST_HW_NESTED") == "" && r.getenv("HW_TEST_NO_TIMINGS") == "" {
		p = fmt.Sprintf("%s/fast-gate-timings.%s.tsv", strings.TrimSuffix(cmp.Or(r.getenv("TMPDIR"), "/tmp"), "/"), filepath.Base(r.root))
	}
	return p
}
