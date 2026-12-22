package main

// The other half of `ask-invoker --secret` (core/invokers/ask_secret_test.go): `hw secret give` of a name an executor asked for wakes
// that executor through its hold with a fixed line, and `hw secret read` prints a value only where the ask said --read. The index
// entry the ask leaves is written here with chanidx, the one place its shape lives; the executor's pane is a channel-send stub
// that logs its argv and stdin. The keychain is the throwaway file of newChanT.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hwcore/internal/chanidx"
)

type askT struct {
	*chanT
	hold, log, rcFile string
}

// newAskT is a chanT whose channel-send is a stub, and a task `ta` that asked for `name` (read says --read) through a live hold.
func newAskT(t *testing.T, name string, read bool) *askT {
	t.Helper()
	c := newChanT(t)
	dir := t.TempDir() // outside HOME: the leak sweep must not read the stub's own log as a leak
	a := &askT{chanT: c, hold: filepath.Join(dir, "pending-reply-1"), log: filepath.Join(dir, "cs.log"), rcFile: filepath.Join(dir, "cs.rc")}
	a.writeHold(secretLogicalID)
	// The stub answers as channel-send does before it delivers a --reply-hold: bin/holdfacts match, with the --logical-id of
	// --id when one is given, and a refusal (exit 1, nothing logged as sent) when the hold is not the one named.
	hf, err := filepath.Abs("../bin/holdfacts")
	if err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(dir, "channel-send")
	c.shim(stub, "hold=; id=; while [ $# -gt 0 ]; do case \"$1\" in --report) shift;; --reply-hold) hold=$2; shift 2;; --id) id=$2; shift 2;; *) break;; esac; done\n"+
		"route=$1; pane=$2\n"+
		"python3 '"+hf+"' match \"$hold\" --intent answer --route \"$route\" --target \"$pane\" ${id:+--logical-id \"$id\"} >&2 || exit 1\n"+
		"{ printf 'hold<<%s>> id<<%s>> route<<%s>> pane<<%s>> msg<<%s>>\\n' \"$hold\" \"$id\" \"$route\" \"$pane\" \"$4\"; printf 'stdin<<%s>>\\n' \"$(cat)\"; } >> '"+a.log+"'\n"+
		"rc=0; [ ! -f '"+a.rcFile+"' ] || rc=$(cat '"+a.rcFile+"')\nexit \"$rc\"")
	c.set("HW_CHANNEL_SEND", stub)
	a.ask(name, read)
	return a
}

const secretLogicalID = "run:secret:1:reply"

// writeHold writes the hold file of the executor `wT:p1` of run `run`, as ask-invoker leaves it, for that logical id.
func (a *askT) writeHold(logicalID string) {
	a.t.Helper()
	body := "version=1\nstate=delivered\nintent=answer\nroute=herdr\ntarget=wT:p1\nlogical_id=" + logicalID + "\npane=wT:p1\nrun=run\n"
	if err := os.WriteFile(a.hold, []byte(body), 0o600); err != nil {
		a.t.Fatal(err)
	}
}

// ask is what ask-invoker --secret leaves in the index.
func (a *askT) ask(name string, read bool) {
	a.t.Helper()
	err := chanidx.Put(a.w.secretDir(), "setup", "ta", chanidx.Entry{Name: name, Dir: "to-agent", Why: "the deploy needs it", Read: read, State: "asked",
		At: "2026-12-02T00:00:00Z", PendingReply: a.hold, LogicalID: secretLogicalID, Route: "herdr", Pane: "wT:p1"})
	if err != nil {
		a.t.Fatal(err)
	}
}

func (a *askT) sentLog() string { b, _ := os.ReadFile(a.log); return string(b) }
func (a *askT) csRC(rc string)  { os.WriteFile(a.rcFile, []byte(rc), 0o644) }

func (a *askT) entry(name string) chanidx.Entry {
	a.t.Helper()
	for _, e := range a.w.chanLoad("setup", "ta") {
		if e.Name == name {
			return e
		}
	}
	a.t.Fatalf("no index entry %q", name)
	return chanidx.Entry{}
}

const readyLine = "tok is ready: hw secret run tok --as … -- <cmd>"

func TestAskGiveWakesTheExecutorWithAFixedLineAndNoValue(t *testing.T) {
	a := newAskT(t, "tok", false)
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 0 {
		t.Fatalf("give exited %d: %s", rc, a.err)
	}
	want := "hold<<" + a.hold + ">> id<<" + secretLogicalID + ">> route<<herdr>> pane<<wT:p1>> msg<<" + readyLine + ">>\nstdin<<>>\n"
	if got := a.sentLog(); got != want {
		t.Fatalf("channel-send got\n%s\nwant\n%s", got, want)
	}
	if a.out.String() != "given tok\nexecutor told\n" {
		t.Errorf("give printed %q", a.out)
	}
	if strings.Contains(a.sentLog(), "CHAN-SENTINEL") {
		t.Errorf("the value reached the delivered text")
	}
	if bad := a.leaks(); len(bad) != 0 {
		t.Errorf("the value is in %v", bad)
	}
	if e := a.entry("tok"); e.State != "given" || e.PendingReply != "" || e.Route != "" || e.Pane != "" || e.Dir != "to-agent" || e.Why != "the deploy needs it" {
		t.Errorf("the entry after delivery: %+v", e)
	}
}

func TestAskGiveDeclineSaysDeclinedAndStoresNothing(t *testing.T) {
	a := newAskT(t, "tok", false)
	if rc := a.give("ta", "tok", "", true); rc != 0 {
		t.Fatalf("decline exited %d: %s", rc, a.err)
	}
	if got := a.sentLog(); !strings.Contains(got, "msg<<tok was declined>>") || strings.Contains(got, "is ready") {
		t.Errorf("a decline said: %s", got)
	}
	if _, ok := a.item("ta", "tok"); ok {
		t.Errorf("a declined ask left a value")
	}
	if a.entry("tok").State != "declined" {
		t.Errorf("entry: %+v", a.entry("tok"))
	}
}

func TestAskGiveOfANameNobodyAskedForTellsNobody(t *testing.T) {
	a := newAskT(t, "tok", false)
	if rc := a.give("ta", "other", chanSentinel, true); rc != 0 {
		t.Fatalf("give exited %d", rc)
	}
	if a.sentLog() != "" || a.out.String() != "given other\n" || a.err.String() != "" {
		t.Errorf("an unasked give woke someone: %q / %q", a.sentLog(), a.out)
	}
	if a.entry("tok").State != "asked" {
		t.Errorf("another name's ask changed: %+v", a.entry("tok"))
	}
}

// Review blocker B1: pending-reply-<seq> is shared across ask kinds, so a secret entry whose hold the brainer already consumed
// can find an UNRELATED ask's hold at the same path. The wake names the secret ask's own logical id, so it releases only that hold.
func TestAskGiveNeverReleasesAnUnrelatedAsksHold(t *testing.T) {
	a := newAskT(t, "tok", false)
	a.writeHold("run:ask:1:reply") // the executor's later ask #1 now sits where secret #1's hold was
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 1 {
		t.Fatalf("a wake against another ask's hold exited %d, want channel-send's refusal (1): %s", rc, a.err)
	}
	if a.sentLog() != "" || strings.Contains(a.out.String(), "executor told") {
		t.Errorf("the unrelated ask was answered: %q / %q", a.sentLog(), a.out)
	}
	if b, err := os.ReadFile(a.hold); err != nil || !strings.Contains(string(b), "logical_id=run:ask:1:reply") {
		t.Errorf("the unrelated ask's hold was consumed or changed: %v %q", err, b)
	}
}

// Review N1: after a second ask took the slot over (chanidx.Release), a late give of the FIRST name wakes nobody and leaves the
// second asker's live hold alone; the second name still wakes its own asker.
func TestAskGiveOfAnEntryWhoseSlotWasTakenOverWakesNobody(t *testing.T) {
	a := newAskT(t, "second", false) // the live hold is the second asker's
	if err := chanidx.Put(a.w.secretDir(), "setup", "ta", chanidx.Entry{Name: "first", Dir: chanidx.DirToAgent, Why: "w", State: chanidx.StateAsked,
		At: "2026-12-02T00:00:00Z", PendingReply: a.hold, LogicalID: secretLogicalID, Route: "herdr", Pane: "wT:p1"}); err != nil {
		t.Fatal(err)
	}
	if err := chanidx.Release(a.w.secretDir(), "setup", "ta", a.hold); err != nil { // what the second ask-invoker does when it writes the hold
		t.Fatal(err)
	}
	a.ask("second", false)
	if rc := a.give("ta", "first", chanSentinel, true); rc != 0 || a.sentLog() != "" {
		t.Fatalf("a late give of the first name woke someone: rc=%d sent=%q", rc, a.sentLog())
	}
	if b, err := os.ReadFile(a.hold); err != nil || !strings.Contains(string(b), "logical_id="+secretLogicalID) {
		t.Fatalf("the second asker's hold did not survive: %v %q", err, b)
	}
	if rc := a.give("ta", "second", chanSentinel, true); rc != 0 || strings.Count(a.sentLog(), "hold<<") != 1 {
		t.Fatalf("the second name must wake its own asker: rc=%d sent=%q", rc, a.sentLog())
	}
}

func TestAskGiveWithAnEntryThatNamesNoLogicalIDSendsNothing(t *testing.T) {
	a := newAskT(t, "tok", false)
	e := a.entry("tok")
	e.LogicalID = ""
	chanidx.Put(a.w.secretDir(), "setup", "ta", e)
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 1 || a.sentLog() != "" {
		t.Errorf("rc=%d sent=%q: an entry that cannot name its hold must not release one", rc, a.sentLog())
	}
}

func TestAskGiveReportsChannelSendsExitAndNeverRetriesAnUncertainOne(t *testing.T) {
	a := newAskT(t, "tok", false)
	a.csRC("5")
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 5 {
		t.Fatalf("exit 5 of channel-send came back as %d", rc)
	}
	if !strings.Contains(a.err.String(), "not confirmed yet") || !strings.Contains(a.err.String(), "Do NOT resend") {
		t.Errorf("stderr: %q", a.err)
	}
	if n := strings.Count(a.sentLog(), "hold<<"); n != 1 {
		t.Errorf("an uncertain delivery was sent %d times", n)
	}
	if e := a.entry("tok"); e.State != "given" || e.PendingReply != "" {
		t.Errorf("an uncertain delivery keeps its hold, so a second give would retry it: %+v", e)
	}
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 0 || strings.Count(a.sentLog(), "hold<<") != 1 {
		t.Errorf("a second give after exit 5 sent again: rc=%d sends=%d", rc, strings.Count(a.sentLog(), "hold<<"))
	}
}

func TestAskGiveAfterANotDeliveredExitCanRetry(t *testing.T) {
	a := newAskT(t, "tok", false)
	a.csRC("1")
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 1 {
		t.Fatalf("exit 1 came back as %d", rc)
	}
	if v, ok := a.item("ta", "tok"); !ok || v != chanSentinel {
		t.Errorf("the value was not kept for a retry")
	}
	if e := a.entry("tok"); e.PendingReply != a.hold || e.Pane != "wT:p1" {
		t.Errorf("the hold must stay after exit 1: %+v", e)
	}
	a.csRC("0")
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 0 || strings.Count(a.sentLog(), "hold<<") != 2 {
		t.Errorf("the retry: rc=%d sends=%d", rc, strings.Count(a.sentLog(), "hold<<"))
	}
}

func TestAskGiveWithTheHoldGoneStoresAndSendsNothing(t *testing.T) {
	a := newAskT(t, "tok", false)
	os.Remove(a.hold)
	if rc := a.give("ta", "tok", chanSentinel, true); rc != 0 {
		t.Fatalf("give exited %d", rc)
	}
	if a.sentLog() != "" || !strings.Contains(a.err.String(), "hold is gone") {
		t.Errorf("sent=%q stderr=%q", a.sentLog(), a.err)
	}
	if v, ok := a.item("ta", "tok"); !ok || v != chanSentinel {
		t.Errorf("the value was not stored")
	}
}

// ── read ────────────────────────────────────────────────────────────────────

func (a *askT) read(task, name string) (rc int, out, errs string) {
	a.set("HW_PROJECT", "setup")
	a.set("HW_TASK", task)
	rc = a.run("read", name)
	return rc, a.out.String(), a.err.String()
}

func TestSecretReadPrintsOnlyWhatTheAskDeclaredWithRead(t *testing.T) {
	a := newAskT(t, "tok", true)
	a.ask("plain", false)
	for _, n := range []string{"tok", "plain"} {
		if rc := a.give("ta", n, chanSentinel, true); rc != 0 {
			t.Fatalf("give %s: %d", n, rc)
		}
	}
	if rc, out, _ := a.read("ta", "tok"); rc != 0 || out != chanSentinel+"\n" {
		t.Fatalf("read of an item asked with --read: rc=%d %q", rc, out)
	}
	rc, out, errs := a.read("ta", "plain")
	if rc != 1 || out != "" || errs != "hw secret: plain was asked without --read: use it by name with hw secret run\n" {
		t.Fatalf("read without --read: rc=%d out=%q err=%q", rc, out, errs)
	}
	// a value a person gave for a name nobody asked for is not readable either: reading is declared, never default
	a.give("ta", "gift", chanSentinel, true)
	if rc, out, errs := a.read("ta", "gift"); rc != 1 || out != "" || !strings.Contains(errs, "gift was asked without --read") {
		t.Fatalf("read of an unasked gift: rc=%d out=%q err=%q", rc, out, errs)
	}
	// the same name in another task is not this task's
	if rc, out, _ := a.read("tb", "tok"); rc != 1 || out != "" {
		t.Fatalf("read crossed tasks: rc=%d %q", rc, out)
	}
	if rc, out, _ := a.read("ta", "nothing"); rc != 1 || out != "" {
		t.Fatalf("read of an unknown name: rc=%d %q", rc, out)
	}
}

func TestSecretReadBeforeTheGiftOrAfterADeclineHasNoValue(t *testing.T) {
	a := newAskT(t, "tok", true)
	if rc, out, errs := a.read("ta", "tok"); rc != 1 || out != "" || !strings.Contains(errs, "not given yet") {
		t.Fatalf("read before give: rc=%d out=%q err=%q", rc, out, errs)
	}
	a.give("ta", "tok", "", true)
	if rc, out, errs := a.read("ta", "tok"); rc != 1 || out != "" || !strings.Contains(errs, "was declined") {
		t.Fatalf("read after decline: rc=%d out=%q err=%q", rc, out, errs)
	}
}
