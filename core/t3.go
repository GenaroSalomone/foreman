package main

// Train T3: the verbs that WRITE the markers hooks and invokers read —
// ruling, human-boundary, executor-turn-end, chaining-lease-start/-expire,
// outbox flush, output and stage. The bytes they leave on disk are the
// contract (setup/contracts/hw.md §1): a marker that differs by a byte is a
// hook that reads something else.
//
// Every write goes through fsx, never through os directly: with HW_CORE_READONLY=1
// and HW_CORE_PLAN=<file> it performs nothing and records what it would have done
// (the tests read that plan).

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

func t3NowUTC() time.Time { return time.Now().UTC() }

// t3Verbs are the verbs of this train; the value is whether an executor may
// run it (bin/hw's _executor_refuse gate, in Go since executor_gate.go: runWith refuses the others, with bash's words,
// when HW_TASK or HW_RUN is set).
var t3Verbs = map[string]bool{
	"ruling": false, "ruling-receive": true, "human-boundary": true, "executor-turn-end": true,
	"chaining-lease-start": true, "chaining-lease-expire": true, "chaining-lease-verdict": true,
	"outbox-flush": false, "output": true, "stage": true, "docker-hold": true,
}

func isT3Verb(v string) bool { _, ok := t3Verbs[v]; return ok }

// ── the file system, with a plan ─────────────────────────────────────────────

type fsOp struct {
	Op   string `json:"op"` // write | append | remove | rename | mkdir | symlink | exec
	Path string `json:"path"`
	To   string `json:"to,omitempty"`
	Data string `json:"data,omitempty"` // base64
	Mode uint32 `json:"mode,omitempty"`
}

type fsx struct {
	readonly bool
	planPath string
	ops      []fsOp
}

func newFsx(getenv func(string) string) *fsx {
	return &fsx{readonly: getenv("HW_CORE_READONLY") != "", planPath: getenv("HW_CORE_PLAN")}
}

func (f *fsx) rec(op fsOp) {
	if f.planPath != "" {
		f.ops = append(f.ops, op)
	}
}

// flush writes the plan, once, when the verb is over.
func (f *fsx) flush() {
	if !f.readonly || f.planPath == "" {
		return
	}
	var b bytes.Buffer
	for _, op := range f.ops {
		j, _ := json.Marshal(op)
		b.Write(j)
		b.WriteByte('\n')
	}
	os.WriteFile(f.planPath, b.Bytes(), 0o600)
}

func t3B64(d []byte) string { return base64.StdEncoding.EncodeToString(d) }

func (f *fsx) mkdirAll(p string) error {
	if f.readonly {
		f.rec(fsOp{Op: "mkdir", Path: p})
		return nil
	}
	return os.MkdirAll(p, 0o777)
}

// write is `printf … > file`: create or truncate; an existing file keeps its mode.
func (f *fsx) write(p string, data []byte, mode os.FileMode) error {
	if f.readonly {
		f.rec(fsOp{Op: "write", Path: p, Data: t3B64(data), Mode: uint32(mode)})
		return nil
	}
	return os.WriteFile(p, data, mode)
}

// writeAtomic is write through a temp file and a rename: like write, an existing file keeps its mode; a new one gets `mode`
// (chmod, no umask) without the group and other write bits: `>` left 0644 here, and a run's markers are nobody else's to write. A plan records the fixed name `.hw-tmp`.
func (f *fsx) writeAtomic(p string, data []byte, mode os.FileMode) error {
	if f.readonly {
		tmp := p + ".hw-tmp"
		if err := f.write(tmp, data, mode); err != nil {
			return err
		}
		return f.rename(tmp, p)
	}
	t, err := os.CreateTemp(filepath.Dir(p), filepath.Base(p)+".tmp-")
	if err != nil {
		return err
	}
	_, err = t.Write(data)
	if cerr := t.Close(); err == nil {
		err = cerr
	}
	if old, serr := os.Stat(p); serr == nil {
		mode = old.Mode().Perm()
	} else {
		mode &^= 0o022
	}
	if err == nil {
		err = os.Chmod(t.Name(), mode)
	}
	if err == nil {
		err = os.Rename(t.Name(), p)
	}
	if err != nil {
		os.Remove(t.Name())
	}
	return err
}

// appendTo is `printf … >> file`.
func (f *fsx) appendTo(p string, data []byte, mode os.FileMode) error {
	if f.readonly {
		f.rec(fsOp{Op: "append", Path: p, Data: t3B64(data), Mode: uint32(mode)})
		return nil
	}
	fh, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer fh.Close()
	_, err = fh.Write(data)
	return err
}

// remove is `rm -f`.
func (f *fsx) remove(p string) error {
	if f.readonly {
		f.rec(fsOp{Op: "remove", Path: p})
		return nil
	}
	return os.Remove(p)
}

// symlink is `ln -s target link`.
func (f *fsx) symlink(target, link string) error {
	if f.readonly {
		f.rec(fsOp{Op: "symlink", Path: link, To: target})
		return nil
	}
	return os.Symlink(target, link)
}

// rename is `mv`: the claim that exactly one of several racing processes wins.
func (f *fsx) rename(from, to string) error {
	if f.readonly {
		f.rec(fsOp{Op: "rename", Path: from, To: to})
		return nil
	}
	return os.Rename(from, to)
}

// ── what the verbs share ─────────────────────────────────────────────────────

type t3 struct {
	*app
	fs *fsx
}

// binDir is HW_BIN_DIR: where cockpit-state, holdfacts, channel-send and hw live.
func (t *t3) binDir() string {
	if d := t.getenv("HW_CORE_BIN_DIR"); d != "" {
		return d
	}
	return filepath.Join(t.c.brain, "bin")
}

func (a *app) cmdT3(verb string) int {
	// bin/hw, for a caller that is an executor (HW_TASK or HW_RUN set), gives HW_PROJECT and HW_TASK a `?` before
	// any verb runs; a verb that reads them sees `?`, not an empty string.
	if a.getenv("HW_TASK") != "" || a.getenv("HW_RUN") != "" {
		inner := a.getenv
		a.getenv = func(k string) string {
			if v := inner(k); v != "" || (k != "HW_PROJECT" && k != "HW_TASK") {
				return v
			}
			return "?"
		}
		a.c.getenv = a.getenv
	}
	t := &t3{app: a, fs: newFsx(a.getenv)}
	defer t.fs.flush()
	switch verb {
	case "human-boundary":
		return t.humanBoundary()
	case "output":
		return t.output()
	case "stage":
		return t.stage()
	case "ruling":
		return t.ruling()
	case "ruling-receive": // private Pi adapter protocol; not a bin/hw verb
		return t.admitOwnedRuling()
	case "executor-turn-end":
		return t.executorTurnEnd()
	case "chaining-lease-start":
		return t.leaseStart()
	case "chaining-lease-expire":
		return t.leaseExpire()
	case "chaining-lease-verdict":
		return t.leaseVerdict()
	case "outbox-flush":
		return t.outboxFlush()
	case "docker-hold": // done-invoker's report: the run's containers stop (docker_hold.go)
		if wd := t.getenv("HW_WORKDIR"); wd != "" && !t.fs.readonly {
			t.dockerHoldTask(wd)
		}
		return 0
	}
	return 64
}

// executorStateDir is _executor_state_dir.
func (t *t3) executorStateDir() (string, bool) {
	wd, run := t.getenv("HW_WORKDIR"), t.getenv("HW_RUN")
	if wd == "" || run == "" {
		return "", false
	}
	return wd + "/.hw/" + run, true
}

// charLen is bash's ${#var}: characters in a UTF-8 locale, bytes otherwise.
func (t *t3) charLen(s string) int {
	loc := t.getenv("LC_ALL")
	if loc == "" {
		loc = t.getenv("LC_CTYPE")
	}
	if loc == "" {
		loc = t.getenv("LANG")
	}
	l := strings.ToLower(loc)
	if strings.Contains(l, "utf-8") || strings.Contains(l, "utf8") {
		return utf8.RuneCountInString(s)
	}
	return len(s)
}

// substr is bash's ${var:0:n}, by the same unit.
func (t *t3) substr(s string, n int) string {
	if t.charLen(s) == len(s) { // bytes, or pure ASCII
		if len(s) > n {
			return s[:n]
		}
		return s
	}
	i := 0
	for k := 0; k < n && i < len(s); k++ {
		_, sz := utf8.DecodeRuneInString(s[i:])
		i += sz
	}
	return s[:i]
}

// t3Digits is `tr -dc '0-9'`.
func t3Digits(s string) string { return digitsOnly(s) }

// mkTaskSeq is _chaining_current_task: the counter's digits, "1" when none or "0".
func mkTaskSeq(rundir string) string {
	n := ""
	if b, err := os.ReadFile(rundir + "/task"); err == nil {
		n = t3Digits(string(b))
	}
	if n == "" || n == "0" {
		n = "1"
	}
	return n
}

// mkTaskDir is witness_task_dir (and _run_done_marker's directory): the run
// directory for task 1, t<N>/ after it.
func mkTaskDir(rundir string) string {
	n := ""
	if b, err := os.ReadFile(rundir + "/task"); err == nil {
		n = t3Digits(string(b))
	}
	switch n {
	case "", "0", "1":
		return rundir
	}
	return rundir + "/t" + n
}

// mkReadSub is `$(cat file)`: NULs dropped, trailing newlines stripped.
func mkReadSub(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return bashSub(string(b))
}

func t3IsoNow() string { return t3NowUTC().Format("2006-01-02T15:04:05Z") }

// t3Lines is the text of a marker, one field to a line: each argument and its newline, in order.
func t3Lines(fields ...string) []byte {
	var b strings.Builder
	for _, f := range fields {
		b.WriteString(f)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}
