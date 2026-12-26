package machine

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/proc"
)

const isoLocal = "2006-01-02T15:04:05"

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(line + "\n")
}

// run is what one command left.
type run struct {
	start, end  time.Time
	rc          int
	load0, swap string
	out         string
	frozen      int64
}

// record writes the run's row in heavy.log and in waits.log. setup/evals reads both.
func (r *runner) record(p *place, x run) {
	tag := r.j.Tag
	switch {
	case r.j.Short:
		tag = "short:" + tag
	case r.j.Requeued:
		tag = "requeue:" + tag
	}
	out := ""
	if x.out != "" {
		out = " out=" + x.out
	}
	wall := x.end.Unix() - x.start.Unix()
	appendLine(filepath.Join(r.q.Dir, "heavy.log"), fmt.Sprintf("%s %s %d %d load1=%s/%s %s %s%s frozen=%d",
		x.start.Format(isoLocal), x.end.Format(isoLocal), wall, x.rc, x.load0, r.load1(), tag, strings.Join(r.j.Argv, " "), out, x.frozen))
	lane := cmp.Or(r.h.Getenv("HW_PROJECT"), "-")
	appendLine(filepath.Join(r.q.Dir, "waits.log"), fmt.Sprintf("%s queued=%s ended=%s load1=%s swap=%s frozen=%d holder=%s behind=%d wait=%d run=%d why=%s lane=%s tag=%s",
		x.start.Format(isoLocal), p.queued.Format(isoLocal), x.end.Format(isoLocal), x.load0, x.swap, x.frozen,
		p.holder, int64(p.behind.Seconds()), p.taken.Unix()-p.birth.Unix(), wall, p.why, lane, tag))
}

func git(env []string, args ...string) (string, bool) { return gitIn("", env, args...) }

func gitIn(dir string, env []string, args ...string) (string, bool) {
	_, c, cancel := proc.BoundedCmd(time.Minute, 2*time.Second, "git", args...) // the slot is held: a hung git is no verdict
	defer cancel()
	c.Dir, c.Env = dir, append(os.Environ(), env...)
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err == nil
}

// WorkTree is the tree id a commit of dir's working tree would record, "" outside a git checkout: `add -A` into a COPY of the index.
func WorkTree(dir string) string {
	index, ok := gitIn(dir, nil, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if !ok {
		return ""
	}
	tmp, err := os.CreateTemp("", "hw-heavy-index.*")
	if err != nil {
		return ""
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	env := []string{"GIT_INDEX_FILE=" + tmp.Name()}
	if b, err := os.ReadFile(index); err == nil {
		if os.WriteFile(tmp.Name(), b, 0o600) != nil {
			return ""
		}
	} else {
		os.Remove(tmp.Name())
		if _, ok := gitIn(dir, env, "read-tree", "HEAD"); !ok {
			return ""
		}
	}
	if _, ok := gitIn(dir, env, "add", "-A"); !ok { // the index would then name an older tree than the one that ran
		return ""
	}
	tree, _ := gitIn(dir, env, "write-tree")
	return tree
}

// recordVerdict says a green command ran on a tree it left byte for byte as it found it, keyed by the command and the tree:
// `hw done` reads it (core/t4_done_verify.go) instead of running it again.
func recordVerdict(before, cmd string, now time.Time) {
	if WorkTree(".") != before { // MUTATION: a tree that moved was tested by nobody
		return
	}
	if common, ok := git(nil, "rev-parse", "--path-format=absolute", "--git-common-dir"); ok {
		WriteVerdict(common, before, cmd, now)
	}
}

// VerdictFile is where the verdict of cmd on tree lives.
func VerdictFile(common, tree, cmd string) string {
	return filepath.Join(common, "hw-cmd-verified", fmt.Sprintf("%x.%s", sha256.Sum256([]byte(cmd)), tree))
}

// VerdictBody is what that file says.
func VerdictBody(tree, cmd string, now time.Time) string {
	return "tree=" + tree + "\ncmd=" + cmd + "\nverified_at=" + now.UTC().Format(isoLocal+"Z") + "\n"
}

// WriteVerdict is the one writer of the green verdict of cmd on tree, under the repository's common git directory.
func WriteVerdict(common, tree, cmd string, now time.Time) {
	f := VerdictFile(common, tree, cmd)
	if os.MkdirAll(filepath.Dir(f), 0o777) != nil {
		return
	}
	tmp := f + ".tmp." + strconv.Itoa(os.Getpid())
	if os.WriteFile(tmp, []byte(VerdictBody(tree, cmd, now)), 0o666) != nil || os.Rename(tmp, f) != nil {
		os.Remove(tmp)
	}
}
