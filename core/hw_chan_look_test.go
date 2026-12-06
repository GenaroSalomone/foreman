package main

// `hw secret leave` and `hw secret look` (core/hw_chan_look.go), in process and on no real Keychain: the channel's python helper is
// a shell shim that keeps one file per item, the terminal is a buffer the test reads back, and pbcopy/pbpaste are shims over a file.
// setup/tests/1078 builds the mutants of core/hw_chan_look.go (1510-*) and kills each with one of these tests; setup/tests/1009
// runs look on a real pty.

import (
	"bytes"
	"hwcore/internal/warmexec"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hwcore/internal/chanidx"
)

const leaveSentinel = "LEAVE-SENTINEL-Qx7"

type leaveT struct {
	*hsT
	store, kc string
	screen    *bytes.Buffer
}

type fakeTTY struct {
	io.Reader
	io.Writer
}

func newLeaveT(t *testing.T) *leaveT {
	t.Helper()
	h := newHsT(t)
	dir := t.TempDir()
	l := &leaveT{hsT: h, store: filepath.Join(dir, "items"), kc: filepath.Join(dir, "kc"), screen: &bytes.Buffer{}}
	os.MkdirAll(l.store, 0o755)
	os.WriteFile(l.kc, nil, 0o600)
	shim := func(name, body string) string {
		p := filepath.Join(h.stubBin, name)
		if err := warmexec.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// argv: -I -c <helper> <op> <service> <account> [keychain]; the value is stdin (write) or stdout (read)
	py := shim("fake-python", `f="$FAKE_STORE/$(printf %s "$6" | tr / _)"
case "$4" in
write) cat > "$f" ;;
read) [ -s "$f" ] && cat "$f" || exit 1 ;;
delete) rm -f "$f" ;;
esac`)
	shim("pbcopy", `cat > "$CLIP"`)
	shim("pbpaste", `cat "$CLIP"`)
	old := hsChanPython
	hsChanPython = py
	t.Cleanup(func() { hsChanPython = old })
	for k, v := range map[string]string{"HW_BW_KEYCHAIN": l.kc, "FAKE_STORE": l.store, "HW_PROJECT": "setup", "HW_TASK": "ta", "CLIP": filepath.Join(dir, "clip")} {
		h.w.env = envSet(h.w.env, k, v)
	}
	if bad := realClipboard(h.w.env, h.stubBin); bad != "" {
		t.Fatal(bad)
	}
	return l
}

// realClipboard says which of pbcopy and pbpaste would resolve outside stubBin for env: a test must never read or clear the
// person's own clipboard (the detached clear children outlive the test and run whatever their PATH finds).
func realClipboard(env []string, stubBin string) string {
	for _, tool := range []string{"pbcopy", "pbpaste"} {
		if p := hsLookPath(tool, env); !strings.HasPrefix(p, stubBin+"/") {
			return tool + " resolves to " + p + ", not the stub in " + stubBin + ": this test would touch the real clipboard"
		}
	}
	return ""
}

// leave is `printf <value> | hw secret leave <name> <what>`
func (l *leaveT) leave(value, name, what string) int {
	l.w.in = strings.NewReader(value)
	return l.run("leave", name, what)
}

// look is `hw secret look setup/ta <name>` on a terminal that types keys; ok false is a machine with no terminal.
func (l *leaveT) look(keys, name string, ok bool) int {
	l.screen.Reset()
	l.w.lookIO = func() (io.ReadWriter, bool) { return fakeTTY{strings.NewReader(keys), l.screen}, ok }
	return l.run("look", "setup/ta", name)
}

func (l *leaveT) entry(name string) chanidx.Entry {
	e, _ := chanidx.Find(l.w.chanLoad("setup", "ta"), name)
	return e
}

// OLD: no way for an agent to hand a person a value. NEW: leave stores it in the channel for the person and prints one line.
func TestHwSecretLeaveStoresForThePerson(t *testing.T) {
	l := newLeaveT(t)
	if rc := l.leave(leaveSentinel+"\n", "db-pass", "the staging db"); rc != 0 || l.out.String() != "left for the person: db-pass\n" {
		t.Fatalf("rc=%d out=%q err=%q", rc, l.out, l.err)
	}
	if v, ok := l.w.chanRead(hsChanPython, l.w.chanAccount("setup", "ta", "db-pass")); !ok || v != leaveSentinel {
		t.Fatalf("the channel holds %q (%v), not the piped value minus its newline", v, ok)
	}
	e := l.entry("db-pass")
	if e.Dir != chanidx.DirToPerson || e.State != chanidx.StateLeft || e.Why != "the staging db" || e.At == "" {
		t.Fatalf("the index entry is %+v", e)
	}
	if b, _ := os.ReadFile(l.w.chanIndex("setup", "ta")); strings.Contains(string(b), leaveSentinel) {
		t.Fatal("the index holds the value")
	}
	if strings.Contains(l.out.String()+l.err.String(), leaveSentinel) {
		t.Fatal("leave printed the value")
	}
	if got := l.w.chanUnseen("setup", "ta"); len(got) != 1 || got[0] != "db-pass" {
		t.Fatalf("unseen is %v", got)
	}
	// a name that carries a value for the agent is not overwritten
	chanidx.Put(l.w.secretDir(), "setup", "ta", chanidx.Entry{Name: "tok", Dir: chanidx.DirToAgent, State: chanidx.StateGiven})
	if rc := l.leave("x", "tok", "w"); rc == 0 || l.entry("tok").Dir != chanidx.DirToAgent {
		t.Fatalf("leave overwrote a value given to the agent: rc=%d %+v", rc, l.entry("tok"))
	}
}

// Rule: leave takes a value only from a pipe — a file, /dev/null, an argv value and an empty pipe are refused and store nothing.
func TestHwSecretLeaveRefusals(t *testing.T) {
	l := newLeaveT(t)
	file := filepath.Join(t.TempDir(), "v")
	os.WriteFile(file, []byte(leaveSentinel), 0o600)
	f, _ := os.Open(file)
	defer f.Close()
	null, _ := os.Open("/dev/null")
	defer null.Close()
	for name, in := range map[string]io.Reader{"a regular file": f, "/dev/null": null} {
		l.w.in = in
		if rc := l.run("leave", "n1", "w"); rc == 0 || !strings.Contains(l.err.String(), "not a pipe") {
			t.Errorf("%s: rc=%d err=%q", name, rc, l.err)
		}
	}
	if rc := l.leave("", "n1", "w"); rc == 0 || !strings.Contains(l.err.String(), "empty") {
		t.Errorf("an empty pipe: rc=%d err=%q", rc, l.err)
	}
	if rc := l.leave("\n", "n1", "w"); rc == 0 {
		t.Errorf("a bare newline was left (rc=%d)", rc)
	}
	l.w.in = strings.NewReader("x")
	if rc := l.run("leave", "n1", "what", leaveSentinel); rc == 0 || strings.Contains(l.err.String(), leaveSentinel) {
		t.Errorf("a value in argv: rc=%d err=%q", rc, l.err)
	}
	if rc := l.leave("x", "bad name", "w"); rc == 0 {
		t.Errorf("a bad name was accepted")
	}
	if es := l.w.chanLoad("setup", "ta"); len(es) != 0 {
		t.Errorf("a refusal left an index entry: %+v", es)
	}
	if ents, _ := os.ReadDir(l.store); len(ents) != 0 {
		t.Errorf("a refusal stored something: %v", ents)
	}
}

// Rule: look writes the value only between smcup and rmcup, a key ends it, and it is then seen. Nothing goes to stdout or stderr.
func TestHwSecretLookAlternateScreen(t *testing.T) {
	l := newLeaveT(t)
	l.leave(leaveSentinel, "db-pass", "the staging db")
	if rc := l.look("x", "db-pass", true); rc != 0 || l.out.String() != "seen db-pass\n" {
		t.Fatalf("rc=%d out=%q err=%q", rc, l.out, l.err)
	}
	s := l.screen.String()
	in, at, out := strings.Index(s, hsSmcup), strings.Index(s, leaveSentinel), strings.LastIndex(s, hsRmcup)
	if in != 0 || at < in+len(hsSmcup) || out < at || !strings.HasSuffix(s, hsRmcup) || strings.Count(s, leaveSentinel) != 1 {
		t.Fatalf("the value is not between smcup and rmcup: %q", s)
	}
	if !strings.Contains(s, "db-pass") || !strings.Contains(s, "the staging db") {
		t.Errorf("the screen does not name the entry and say what it is: %q", s)
	}
	if strings.Contains(l.out.String()+l.err.String(), leaveSentinel) {
		t.Error("look wrote the value outside the screen")
	}
	if l.entry("db-pass").State != chanidx.StateSeen || len(l.w.chanUnseen("setup", "ta")) != 0 {
		t.Errorf("a key did not mark it seen: %+v", l.entry("db-pass"))
	}
	if b, _ := os.ReadFile(l.w.chanIndex("setup", "ta")); strings.Contains(string(b), leaveSentinel) {
		t.Fatal("the index holds the value")
	}
}

// A value that carries an escape sequence cannot leave the alternate screen early (the rest would land in the scrollback).
func TestHwSecretLookValueCannotLeaveTheScreen(t *testing.T) {
	l := newLeaveT(t)
	l.leave("A\x1b[?1049lB\u009bC\x07", "evil", "w\x1b[2J")
	l.look("x", "evil", true)
	s := l.screen.String()
	if strings.Count(s, hsRmcup) != 1 || strings.ContainsAny(strings.ReplaceAll(strings.TrimSuffix(s, hsRmcup), hsSmcup, ""), "\x1b\u009b\x07") {
		t.Fatalf("the value carried a control sequence to the terminal: %q", s)
	}
}

// No key (the terminal went away) and no terminal at all: the entry stays unseen and nothing is shown.
func TestHwSecretLookNeedsAPerson(t *testing.T) {
	l := newLeaveT(t)
	l.leave(leaveSentinel, "db-pass", "w")
	if rc := l.look("", "db-pass", true); rc == 0 || l.entry("db-pass").State != chanidx.StateLeft {
		t.Errorf("a look with no key marked it seen: rc=%d %+v", rc, l.entry("db-pass"))
	}
	if rc := l.look("x", "db-pass", false); rc == 0 || l.screen.Len() != 0 || !strings.Contains(l.err.String(), "no terminal") {
		t.Errorf("look with no terminal: rc=%d screen=%q err=%q", rc, l.screen, l.err)
	}
	if rc := l.look("x", "absent", true); rc == 0 || l.screen.Len() != 0 {
		t.Errorf("look at what nobody left: rc=%d screen=%q", rc, l.screen)
	}
	chanidx.Put(l.w.secretDir(), "setup", "ta", chanidx.Entry{Name: "tok", Dir: chanidx.DirToAgent, State: chanidx.StateGiven})
	l.w.chanStore(hsChanPython, l.w.chanAccount("setup", "ta", "tok"), leaveSentinel)
	if rc := l.look("x", "tok", true); rc == 0 || l.screen.Len() != 0 {
		t.Errorf("look showed a value that is the agent's, not the person's: rc=%d screen=%q", rc, l.screen)
	}
}

func (l *leaveT) clip() string {
	b, _ := os.ReadFile(l.w.getenv("CLIP"))
	return string(b)
}

// Rule: only `c` copies.
func TestHwSecretLookCopiesOnlyOnC(t *testing.T) {
	l := newLeaveT(t)
	l.leave(leaveSentinel, "db-pass", "w")
	hsClipClearSecs = 5
	t.Cleanup(func() { hsClipClearSecs = 30 })
	if l.look("x", "db-pass", true); l.clip() != "" {
		t.Fatalf("a key other than c copied: %q", l.clip())
	}
	l.leave(leaveSentinel, "db-pass", "w")
	if rc := l.look("c", "db-pass", true); rc != 0 || l.clip() != leaveSentinel {
		t.Fatalf("c did not copy the value: rc=%d clip=%q err=%q", rc, l.clip(), l.err)
	}
	if !strings.Contains(l.out.String(), "copied") || strings.Contains(l.out.String(), leaveSentinel) {
		t.Errorf("look did not say it copied, or printed the value: %q", l.out)
	}
	if l.entry("db-pass").State != chanidx.StateSeen {
		t.Error("c did not mark it seen")
	}
}

// Rule: the clipboard is cleared after the delay only if it still holds the value.
func TestHwSecretLookClipboardClearsOnlyWhatItCopied(t *testing.T) {
	l := newLeaveT(t)
	hsClipClearSecs = 1
	t.Cleanup(func() { hsClipClearSecs = 30 })
	clipA, clipB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	l.leave(leaveSentinel, "db-pass", "w")
	l.w.env = envSet(l.w.env, "CLIP", clipA)
	l.look("c", "db-pass", true)
	l.w.env = envSet(l.w.env, "CLIP", clipB)
	l.look("c", "db-pass", true)
	if a, _ := os.ReadFile(clipA); string(a) != leaveSentinel {
		t.Fatalf("the clipboard did not get the value: %q", a)
	}
	os.WriteFile(clipB, []byte("what the person copied since"), 0o600) // not the value any more
	var a []byte
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if a, _ = os.ReadFile(clipA); len(a) == 0 {
			break
		}
	}
	time.Sleep(500 * time.Millisecond) // the other child has had its turn too
	if len(a) != 0 {
		t.Errorf("the clipboard still holds the value %s after its delay: %q", "(1 s)", a)
	}
	if b, _ := os.ReadFile(clipB); string(b) != "what the person copied since" {
		t.Errorf("the child cleared a clipboard that no longer held the value: %q", b)
	}
}

// Rule: the close deletes what was left, seen or not.
func TestHwSecretCloseDeletesWhatWasLeft(t *testing.T) {
	l := newLeaveT(t)
	l.leave(leaveSentinel, "seen-one", "w")
	l.leave(leaveSentinel, "unseen-one", "w")
	l.look("x", "seen-one", true)
	deleted, failed := l.w.chanDrop("setup", "ta")
	if len(deleted) != 2 || len(failed) != 0 {
		t.Fatalf("deleted %v failed %v", deleted, failed)
	}
	if ents, _ := os.ReadDir(l.store); len(ents) != 0 {
		t.Errorf("the close left items in the store: %v", ents)
	}
}

// TestHwSecretClipHelperProcess is the parent of TestHwSecretClipClearSurvivesTheParentExiting: `hw secret look` after `c`, with
// nothing after copyAndClear but the exit. It does nothing unless the test started it.
func TestHwSecretClipHelperProcess(t *testing.T) {
	if os.Getenv("HW_CLIP_HELPER") != "1" {
		t.Skip("started by TestHwSecretClipClearSurvivesTheParentExiting")
	}
	hsClipClearSecs = 1
	w := &hsWorld{env: os.Environ(), err: io.Discard, out: io.Discard}
	if !w.copyAndClear(leaveSentinel) {
		os.Exit(3)
	}
	os.Exit(0) // at once: nothing waits for a goroutine that copies the hash to the child
}

// OLD: the hash went to the clear child through a strings.Reader, which os/exec copies in a goroutine nothing waited for: a parent
// that exited first left the child with an empty read, and the clipboard was never cleared. NEW: an os.Pipe the parent filled and
// closed before the child ran. Setup 1009 cannot see this (its process outlives the copy); the helper process here exits at once.
func TestHwSecretClipClearSurvivesTheParentExiting(t *testing.T) {
	l := newLeaveT(t)
	for i := 0; i < 5; i++ { // the race is lost almost always, not always
		clip := filepath.Join(t.TempDir(), "clip")
		cmd := exec.Command(os.Args[0], "-test.run=^TestHwSecretClipHelperProcess$")
		cmd.Env = append(envSet(l.w.env, "CLIP", clip), "HW_CLIP_HELPER=1")
		if err := cmd.Run(); err != nil {
			t.Fatalf("the helper parent failed: %v", err)
		}
		if b, _ := os.ReadFile(clip); string(b) != leaveSentinel {
			t.Fatalf("the parent did not copy: %q", b)
		}
		var b []byte
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if b, _ = os.ReadFile(clip); len(b) == 0 {
				break
			}
		}
		if len(b) != 0 {
			t.Fatalf("run %d: the parent exited at once and the clear child never got its hash: the clipboard still holds %q", i, b)
		}
	}
}

// S2: every look test runs on the stub clipboard; the guard says so, and says it when PATH would find the real one.
func TestHwSecretLookTestsNeverReachTheRealClipboard(t *testing.T) {
	l := newLeaveT(t) // newLeaveT fails the test if either tool resolves outside its stub dir
	if bad := realClipboard(l.w.env, l.stubBin); bad != "" || realClipboard(l.w.env, "/nonexistent") == "" {
		t.Fatalf("the guard is blind: %q", bad)
	}
	if _, err := os.Stat("/usr/bin/pbcopy"); err == nil {
		if realClipboard(envSet(l.w.env, "PATH", "/usr/bin:/bin"), l.stubBin) == "" {
			t.Fatal("the guard did not notice /usr/bin/pbcopy")
		}
	}
	t.Logf("guard: pbcopy=%s pbpaste=%s (stub dir %s)", hsLookPath("pbcopy", l.w.env), hsLookPath("pbpaste", l.w.env), l.stubBin)
}

// OLD: give needed the name the agent asked for. NEW: with no name (the cockpit's Give on any row) the person types the name on
// the terminal first, then the value; a name that is not one stores nothing.
func TestHwSecretGiveAsksTheNameWhenNoneIsGiven(t *testing.T) {
	l := newLeaveT(t)
	var prompts []string
	answers := []string{" api-key ", leaveSentinel}
	l.w.typeIn = func(p string, _ bool) (string, bool) {
		prompts = append(prompts, p)
		a := answers[0]
		answers = answers[1:]
		return a, true
	}
	if rc := l.run("give", "setup/ta"); rc != 0 || l.out.String() != "given api-key\n" {
		t.Fatalf("rc=%d out=%q err=%q", rc, l.out, l.err)
	}
	if len(prompts) != 2 || !strings.HasPrefix(prompts[0], "name of the value for setup/ta") || !strings.HasPrefix(prompts[1], "value of api-key for setup/ta") {
		t.Fatalf("prompts: %q", prompts)
	}
	if v, ok := l.w.chanRead(hsChanPython, l.w.chanAccount("setup", "ta", "api-key")); !ok || v != leaveSentinel {
		t.Fatalf("the channel holds %q (%v)", v, ok)
	}
	if e := l.entry("api-key"); e.Dir != chanidx.DirToAgent || e.State != chanidx.StateGiven {
		t.Fatalf("the index entry is %+v", e)
	}
	answers = []string{"Not A Name", leaveSentinel}
	if rc := l.run("give", "setup/ta"); rc == 0 || !strings.Contains(l.err.String(), "not a name") {
		t.Fatalf("a bad name: rc=%d err=%q", rc, l.err)
	}
	answers = []string{""} // an empty name cancels: quiet, non-zero, nothing asked after it
	if rc := l.run("give", "setup/ta"); rc == 0 || !strings.Contains(l.err.String(), "cancelled, nothing stored") || len(answers) != 0 {
		t.Fatalf("an empty name: rc=%d err=%q", rc, l.err)
	}
	l.w.typeIn = func(string, bool) (string, bool) { return "", false }
	if rc := l.run("give", "setup/ta"); rc == 0 || !strings.Contains(l.err.String(), "no terminal") {
		t.Fatalf("no terminal: rc=%d err=%q", rc, l.err)
	}
}
