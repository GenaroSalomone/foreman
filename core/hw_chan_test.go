package main

// The secure channel's store (core/hw_chan.go), in process: `hw secret give` (the typed value through the typeIn seam), `hw secret
// run` reading it before Bitwarden, and the close deleting it. The keychain is a throwaway FILE (never the login one), and a
// PATH shim in front of the real python3 (the helper's interpreter) logs its argv. setup/tests/1009 proves what only a terminal
// and a real `hw done` can.

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hwcore/internal/chanidx"
	"hwcore/internal/lanes"
	"hwcore/internal/warmexec"
)

func (w *hsWorld) chanIndex(proj, task string) string { return chanidx.Path(w.secretDir(), proj, task) }

func (w *hsWorld) chanSave(proj, task string, es []hsChanEntry) error {
	return chanidx.Update(w.secretDir(), proj, task, func([]hsChanEntry) ([]hsChanEntry, bool) { return es, true })
}

const chanSentinel = "CHAN-SENTINEL-Zq9\nsecond line"

type chanT struct {
	*hsT
	kc, argv string
	real     string
}

func newChanT(t *testing.T) *chanT {
	t.Helper()
	sec, err := exec.LookPath("security")
	if err != nil {
		t.Skip("no security(1): the channel's store is the macOS Keychain")
	}
	apple := hsChanPython
	if _, err := os.Stat(apple); err != nil {
		t.Skip("no " + apple + ": the channel's helper needs it")
	}
	h := newHsT(t)
	c := &chanT{hsT: h, real: filepath.Join(h.stubBin, "chan-python")}
	dir := t.TempDir()
	c.kc, c.argv = filepath.Join(dir, "chan.keychain-db"), filepath.Join(dir, "helper-argv.log")
	if out, err := exec.Command(sec, "create-keychain", "-p", "tpw", c.kc).CombinedOutput(); err != nil {
		t.Fatalf("create-keychain: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command(sec, "delete-keychain", c.kc).Run() })
	exec.Command(sec, "unlock-keychain", "-p", "tpw", c.kc).Run()
	exec.Command(sec, "set-keychain-settings", c.kc).Run()
	c.shim(c.real, "printf '%s\\n' \"$*\" >> '"+c.argv+"'\nexec '"+apple+"' \"$@\"")
	old := hsChanPython
	hsChanPython = c.real // the channel's interpreter is the logging shim of /usr/bin/python3
	t.Cleanup(func() { hsChanPython = old })
	c.set("HW_BW_KEYCHAIN", c.kc)
	c.set("HW_PROJECT", "setup")
	c.set("HW_TASK", "ta")
	return c
}

func (c *chanT) shim(path, body string) {
	c.t.Helper()
	if err := warmexec.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		c.t.Fatal(err)
	}
}

func (c *chanT) set(k, v string) { c.w.env = envSet(c.w.env, k, v) }

// give is `hw secret give setup/<task> <name>` with value typed (ok false: no terminal).
func (c *chanT) give(task, name, typed string, ok bool, extra ...string) int {
	c.w.typeIn = func(string, bool) (string, bool) { return typed, ok }
	return c.run(append([]string{"give", "setup/" + task, name}, extra...)...)
}

// runAs is `hw secret run tok --as V -- cmd` as the task, and the V its child got ("" when nothing was exec'd).
func (c *chanT) runAs(proj, task, name string) (rc int, got string) {
	c.set("HW_PROJECT", proj)
	c.set("HW_TASK", task)
	n := len(c.execs)
	rc = c.run("run", name, "--as", "V", "--", "cmd")
	if len(c.execs) > n {
		got = c.envOf(len(c.envs) - 1)["V"]
	}
	return
}

func (c *chanT) item(task, name string) (string, bool) {
	return c.w.chanRead(c.real, c.w.chanAccount("setup", task, name))
}

func (c *chanT) argvLog() string {
	b, _ := os.ReadFile(c.argv)
	return string(b)
}

// leaks lists every place that spells the value or its base64: outputs, the index, files of HOME and the helper's argv.
func (c *chanT) leaks() []string {
	enc := base64.StdEncoding.EncodeToString([]byte(chanSentinel))
	var bad []string
	has := func(where, s string) {
		if strings.Contains(s, chanSentinel) || strings.Contains(s, enc) || strings.Contains(s, "CHAN-SENTINEL") {
			bad = append(bad, where)
		}
	}
	has("stdout", c.out.String())
	has("stderr", c.err.String())
	has("the helper's argv", c.argvLog())
	filepath.Walk(c.home, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			has(p, string(b))
		}
		return nil
	})
	return bad
}

// ── give ────────────────────────────────────────────────────────────────────

func TestChanGiveStoresInTheKeychainAndNamesItInTheIndex(t *testing.T) {
	c := newChanT(t)
	if rc := c.give("ta", "tok", chanSentinel, true, "--why", "to call the api", "--multiline"); rc != 0 {
		t.Fatalf("give exited %d: %s", rc, c.err)
	}
	if c.out.String() != "given tok\n" {
		t.Errorf("give printed more than `given tok`: %q", c.out)
	}
	if v, ok := c.item("ta", "tok"); !ok || v != chanSentinel {
		t.Errorf("the Keychain does not hold what was typed: %q %v", v, ok)
	}
	idx := c.w.chanIndex("setup", "ta")
	st, err := os.Stat(idx)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the index is missing or not 0600: %v %v", err, st)
	}
	if d, _ := os.Stat(filepath.Dir(idx)); d.Mode().Perm() != 0o700 {
		t.Errorf("the index dir is %v, not 0700", d.Mode().Perm())
	}
	es := c.w.chanLoad("setup", "ta")
	if len(es) != 1 || es[0].Name != "tok" || es[0].Why != "to call the api" || es[0].State != "given" || len(es[0].At) < 10 {
		t.Errorf("the index entry is wrong: %+v", es)
	}
	if bad := c.leaks(); len(bad) != 0 {
		t.Errorf("the value (or its base64) is in %v", bad)
	}
}

func TestChanGiveWithNoTerminalRefusesAndStoresNothing(t *testing.T) {
	c := newChanT(t)
	if rc := c.give("ta", "tok", "x", false); rc == 0 || !strings.Contains(c.err.String(), "no terminal") {
		t.Fatalf("give with no terminal: rc=%d err=%q", rc, c.err)
	}
	if _, ok := c.item("ta", "tok"); ok {
		t.Errorf("a value was stored with no terminal")
	}
	if _, err := os.Stat(c.w.chanIndex("setup", "ta")); err == nil {
		t.Errorf("an index was written with no terminal")
	}
}

func TestChanGiveEmptyDeclinesAndDropsAnOlderValue(t *testing.T) {
	c := newChanT(t)
	c.give("ta", "tok", "older", true)
	if rc := c.give("ta", "tok", "", true); rc != 0 || c.out.String() != "declined tok\n" {
		t.Fatalf("an empty value: rc=%d out=%q", rc, c.out)
	}
	if _, ok := c.item("ta", "tok"); ok {
		t.Errorf("declining a name left its older value resolving")
	}
	if es := c.w.chanLoad("setup", "ta"); len(es) != 1 || es[0].State != "declined" {
		t.Errorf("the index does not record declined: %+v", es)
	}
	c.give("ta", "never", "", true)
	if _, ok := c.item("ta", "never"); ok {
		t.Errorf("an empty value stored an item")
	}
}

// ── run ─────────────────────────────────────────────────────────────────────

// OLD: nothing resolved a value a person gave a task. NEW: it resolves for that task and project only, in the child's environment,
// with no vault at all; another task or project says it is in neither store.
func TestChanRunScopeAndTheChildsEnvironment(t *testing.T) {
	c := newChanT(t)
	c.give("ta", "tok", chanSentinel, true)
	c.out.Reset()
	c.err.Reset()
	c.set("HW_BW_BIN", filepath.Join(c.home, "no-such-bw")) // a channel hit needs no vault
	if rc, got := c.runAs("setup", "ta", "tok"); rc != 0 || got != chanSentinel {
		t.Fatalf("the task that was given the value did not get it: rc=%d got=%q err=%q", rc, got, c.err)
	}
	if bad := c.leaks(); len(bad) != 0 {
		t.Errorf("run spelled the value in %v", bad)
	}
	c.set("HW_BW_BIN", filepath.Join(c.stubBin, "bw"))
	c.unlocked()
	for _, who := range [][2]string{{"setup", "tb"}, {"other", "ta"}} {
		if rc, got := c.runAs(who[0], who[1], "tok"); rc == 0 || got != "" {
			t.Errorf("the value given for setup/ta resolved under %v (rc=%d got=%q)", who, rc, got)
		}
		if !strings.Contains(c.err.String(), "absent: tok (not in the channel, not in Bitwarden)") {
			t.Errorf("the miss does not say it is in neither store: %q", c.err)
		}
	}
}

// Bitwarden is untouched: a name the channel lacks still comes from the vault under the same task, and a lane with no
// HW_TASK/HW_PROJECT never asks the channel (nor reaches the helper).
func TestChanRunLeavesBitwardenAlone(t *testing.T) {
	c := newChanT(t)
	c.unlocked()
	c.give("ta", "tok", "x", true)
	if rc, got := c.runAs("setup", "ta", "github-token"); rc != 0 || got != "S3CRET-GH" {
		t.Fatalf("a name the channel lacks no longer comes from Bitwarden: rc=%d got=%q err=%q", rc, got, c.err)
	}
	before := len(c.argvLog())
	c.set("HW_PROJECT", "")
	c.set("HW_TASK", "")
	n := len(c.execs)
	if rc := c.run("run", "github-token", "--as", "V", "--", "cmd"); rc != 0 || len(c.execs) != n+1 {
		t.Fatalf("run with no task identity: rc=%d err=%q", rc, c.err)
	}
	if len(c.argvLog()) != before {
		t.Errorf("run with no task identity reached the helper: %q", c.argvLog()[before:])
	}
	if rc := c.run("run", "no-such-item", "--as", "V", "--", "cmd"); rc == 0 || !strings.Contains(c.err.String(), "no-such-item is not in the Bitwarden folder agents") {
		t.Errorf("the Bitwarden miss message changed: rc=%d %q", rc, c.err)
	}
}

// OLD: with HW_BW_KEYCHAIN naming a file that did not exist, hw secret run reached the Keychain, and macOS opened a "Keychain Not
// Found - Reset To Defaults" dialog on the person's screen. NEW: no channel call reaches it with such a path.
func TestChanNeverReachesTheKeychainWithAMissingKeychain(t *testing.T) {
	c := newChanT(t)
	c.set("HW_BW_KEYCHAIN", filepath.Join(c.home, "never.keychain-db"))
	if sec := c.w.chanHelper(); sec != "" {
		t.Fatalf("chanHelper answered %q for a keychain file that does not exist", sec)
	}
	c.unlocked()
	if rc, _ := c.runAs("setup", "ta", "tok"); rc == 0 {
		t.Errorf("run resolved through a keychain that does not exist")
	}
	if rc := c.give("ta", "tok", "x", true); rc == 0 {
		t.Errorf("give stored into a keychain that does not exist")
	}
	c.w.chanSave("setup", "ta", []hsChanEntry{{Name: "tok", State: "given"}})
	if got, _ := c.w.chanDrop("setup", "ta"); len(got) != 0 {
		t.Errorf("chanDrop claimed to delete %v with no keychain", got)
	}
	if b := c.argvLog(); b != "" {
		t.Errorf("the helper was reached with a missing keychain file: %q", b)
	}
	if _, err := os.Stat(filepath.Join(c.home, "never.keychain-db")); err == nil {
		t.Errorf("something created the missing keychain file")
	}
}

// ── the close ───────────────────────────────────────────────────────────────

// OLD: nothing deleted what a person gave a task. NEW: the close of the task deletes every item its index names and the index —
// reapChannel is what `hw done` and both reap paths call, and it names what it deleted. Never another task's.
func TestChanCloseDeletesTheTasksItemsAndIndex(t *testing.T) {
	c := newChanT(t)
	c.give("ta", "tok", "v1", true)
	c.give("ta", "second", "v2", true)
	c.give("ta", "gone", "", true) // declined: no item, not named
	c.give("tb", "tok", "v3", true)
	a, out, errb, _ := retroH(t)
	t.Setenv("HOME", c.home)
	t.Setenv("HW_BW_KEYCHAIN", c.kc)
	t.Setenv("PATH", c.stubBin+":"+os.Getenv("PATH"))
	a.reapChannel("setup", "ta")
	for _, n := range []string{"tok", "second"} {
		if _, ok := c.item("ta", n); ok {
			t.Errorf("the close left the Keychain item %s", n)
		}
	}
	if _, err := os.Stat(c.w.chanIndex("setup", "ta")); err == nil {
		t.Errorf("the close left the index")
	}
	if v, ok := c.item("tb", "tok"); !ok || v != "v3" {
		t.Errorf("the close deleted another task's item (%q, %v)", v, ok)
	}
	if got := out.String() + errb.String(); !strings.Contains(got, "channel: deleted 2 (tok, second)") {
		t.Errorf("the close did not say what it deleted: %q", got)
	}
	out.Reset()
	errb.Reset()
	a.reapChannel("setup", "ta") // a task with nothing in the channel prints nothing
	if out.Len()+errb.Len() != 0 {
		t.Errorf("a task with nothing in the channel printed: %q %q", out, errb)
	}
}

// reap --apply of a task's WORKTREE is its own call site (the loose dir and `hw done` are driven end to end by setup/tests/1009).
func TestChanReapWorktreeDeletesTheTasksChannel(t *testing.T) {
	c := newChanT(t)
	a, out, errb, _ := retroH(t)
	hcLsStub(t, `{"terminals":[]}`)
	main, wt := mergedWorktree(t)
	task := filepath.Base(wt)
	c.give(task, "tok", "v1", true)
	c.give("other-task", "tok", "v2", true)
	t.Setenv("HOME", c.home)
	t.Setenv("HW_BW_KEYCHAIN", c.kc)
	t.Setenv("PATH", c.stubBin+":"+os.Getenv("PATH"))
	a.c = &lanes.Ctx{T: &lanes.Table{}, Work: t.TempDir(), Getenv: a.getenv}
	r := &reapApplyRun{wtEngine: wtEngine{a: a}}
	if r.disposition(main, wt, "task/x", "main"); r.verdict != "safe" {
		t.Fatalf("fixture: verdict %q, %s", r.verdict, r.why)
	}
	if !r.reapWorktree("setup", main, wt, "task/x", "main") || isDir(wt) {
		t.Fatalf("the worktree was not removed")
	}
	if _, ok := c.item(task, "tok"); ok {
		t.Errorf("reap left the Keychain item of the task")
	}
	if _, err := os.Stat(c.w.chanIndex("setup", task)); err == nil {
		t.Errorf("reap left the index of the task")
	}
	if v, ok := c.item("other-task", "tok"); !ok || v != "v2" {
		t.Errorf("reap deleted another task's item (%q, %v)", v, ok)
	}
	if got := out.String() + errb.String(); !strings.Contains(got, "channel: deleted 1 (tok)") {
		t.Errorf("reap did not say what it deleted: %q", got)
	}
}

// Whatever bytes a person types come back whole: nothing parses the value (it is the helper's stdin, not a command line).
func TestChanValueRoundTripsAwkwardValues(t *testing.T) {
	c := newChanT(t)
	acct := c.w.chanAccount("setup", "t", "n")
	for _, v := range []string{"plain", "a \"quoted\" \\ back", "line1\nline2\n", "ñandú ✓"} {
		if !c.w.chanStore(c.real, acct, v) {
			t.Fatalf("store %q failed", v)
		}
		if got, ok := c.w.chanRead(c.real, acct); !ok || got != v {
			t.Errorf("read back %q, want %q (ok=%v)", got, v, ok)
		}
	}
}

// OLD: the helper ran whatever python3 was on PATH, and the Keychain pins an item's ACL to the interpreter that wrote it, so a
// read or rewrite by another one raised a dialog that blocks an unattended run (throwaway keychain, ui off: -25293 at once).
// NEW: it fails fast with no prompt, and the close still deletes (delete does not decrypt) and says so.
func TestChanAnItemOfAnotherInterpreterFailsFastAndItsDeleteStillWorks(t *testing.T) {
	c := newChanT(t)
	apple, _ := filepath.EvalSymlinks("/usr/bin/python3")
	other := ""
	for _, p := range []string{"/opt/homebrew/bin/python3", "/usr/local/bin/python3"} {
		if r, err := filepath.EvalSymlinks(p); err == nil && r != apple {
			other = p
			break
		}
	}
	if other == "" {
		t.Skip("no second interpreter (a Homebrew or python.org python3) beside /usr/bin/python3")
	}
	acct := c.w.chanAccount("setup", "ta", "tok")
	c.give("ta", "tok", "v1", true)
	t0 := time.Now()
	if v, ok := c.w.chanRead(other, acct); ok {
		t.Errorf("another interpreter read the item: %q", v)
	}
	if c.w.chanStore(other, acct, "v2") {
		t.Errorf("another interpreter rewrote the item")
	}
	if d := time.Since(t0); d > 10*time.Second {
		t.Errorf("a refused access took %s: it waited on a prompt", d)
	}
	if v, ok := c.item("ta", "tok"); !ok || v != "v1" {
		t.Fatalf("the writer lost its own item: %q %v", v, ok)
	}
	old := hsChanPython
	hsChanPython = other
	deleted, failed := c.w.chanDrop("setup", "ta")
	hsChanPython = old
	if len(deleted) != 1 || len(failed) != 0 {
		t.Errorf("the other interpreter could not delete the item: deleted=%v failed=%v", deleted, failed)
	}
	if _, ok := c.item("ta", "tok"); ok {
		t.Errorf("the item is still there after the drop")
	}
}

// OLD: a delete the Keychain refused was reported "deleted" and the index was removed, leaving the value orphaned. NEW: it says
// FAILED, never deleted, and the index stays so the next close tries again.
func TestChanAFailedDeleteSaysFAILEDAndKeepsTheIndex(t *testing.T) {
	c := newChanT(t)
	c.give("ta", "tok", "v1", true)
	c.give("ta", "second", "v2", true)
	a, out, errb, _ := retroH(t)
	t.Setenv("HOME", c.home)
	t.Setenv("HW_BW_KEYCHAIN", c.kc)
	good := hsChanPython
	failing := filepath.Join(c.stubBin, "failing-python")
	c.shim(failing, "exit 1")
	hsChanPython = failing
	a.reapChannel("setup", "ta")
	hsChanPython = good
	got := out.String() + errb.String()
	if !strings.Contains(got, "channel: FAILED to delete 2 (tok, second)") || strings.Contains(got, "deleted") {
		t.Errorf("a failed delete was not reported as FAILED alone: %q", got)
	}
	if es := c.w.chanLoad("setup", "ta"); len(es) != 2 {
		t.Errorf("the index of a failed delete was dropped: %+v", es)
	}
	if v, ok := c.item("ta", "tok"); !ok || v != "v1" {
		t.Errorf("the item should still be there: %q %v", v, ok)
	}
	out.Reset()
	errb.Reset()
	a.reapChannel("setup", "ta") // the next close tries again, and now it works
	if got := out.String() + errb.String(); !strings.Contains(got, "channel: deleted 2 (tok, second)") {
		t.Errorf("the retry did not delete: %q", got)
	}
	if _, err := os.Stat(c.w.chanIndex("setup", "ta")); err == nil {
		t.Errorf("the retry left the index")
	}
}

// OLD: the helper ran the python3 on PATH, so a venv or a brew python3 first on PATH wrote items nothing else could read.
// NEW: the interpreter is /usr/bin/python3 whatever PATH says.
func TestChanHelperIsPinnedToAppleAndNotToPath(t *testing.T) {
	h := newHsT(t)
	fake := filepath.Join(h.stubBin, "python3")
	if err := warmexec.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.w.env = envSet(envSet(h.w.env, "PATH", h.stubBin+":"+os.Getenv("PATH")), "HW_BW_KEYCHAIN", "") // newHsT names a keychain that does not exist
	if got := h.w.chanHelper(); got != "/usr/bin/python3" {
		t.Errorf("the helper runs %q, not /usr/bin/python3", got)
	}
}

// OLD: the close deleted what an agent left for the person without a word. NEW: it names what nobody looked at, before deleting.
func TestChanCloseNamesWhatWasNeverLookedAt(t *testing.T) {
	c := newChanT(t)
	for _, n := range []string{"memo", "looked"} {
		c.w.in = strings.NewReader("v-" + n)
		if rc := c.run("leave", n, "what"); rc != 0 {
			t.Fatalf("leave %s: %d %s", n, rc, c.err)
		}
	}
	es := c.w.chanLoad("setup", "ta")
	es[1].State = "seen" // looked
	c.w.chanSave("setup", "ta", es)
	a, out, errb, _ := retroH(t)
	t.Setenv("HOME", c.home)
	t.Setenv("HW_BW_KEYCHAIN", c.kc)
	t.Setenv("PATH", c.stubBin+":"+os.Getenv("PATH"))
	a.reapChannel("setup", "ta")
	got := out.String() + errb.String()
	if !strings.Contains(got, "unseen for you: memo\n") || strings.Contains(got, "looked") && !strings.Contains(got, "deleted 2 (memo, looked)") {
		t.Errorf("the close did not name exactly what was never looked at: %q", got)
	}
	if strings.Index(got, "unseen for you") > strings.Index(got, "channel: deleted") {
		t.Errorf("unseen must be said before the delete: %q", got)
	}
}

func TestChanCloseOfATaskThatNeverAskedLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	if err := chanidx.Release(dir, "p", "t", "hold"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir + "/chan"); !os.IsNotExist(err) {
		t.Fatalf("a task with no index left files under %s/chan (stat err: %v)", dir, err)
	}
}
