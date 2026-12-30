package main

// In-process tests of channel-send (channel_send*.go): the cases the bash subjects cover (setup/tests/05, 26, 41,
// 42, 66, 101, 111, 135) over a world of stub programs (herdr, herdr-rpc, holdfacts).
// A mutant of a line the source marks as a mutation anchor must turn one of these red; setup/tests/1016 builds
// each mutant and says which test killed it.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hwcore/internal/warmexec"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type csWorld struct {
	t    *testing.T
	dir  string // the world: bin/, stub/, tmp/
	bin  string
	stub string
	env  map[string]string
}

// newCSWorld builds a bin/ of stubs and puts it first on PATH.
func newCSWorld(t *testing.T) *csWorld {
	t.Helper()
	dir := t.TempDir()
	w := &csWorld{t: t, dir: dir, bin: dir + "/bin", stub: dir + "/stub", env: map[string]string{}}
	os.MkdirAll(w.bin, 0o755)
	os.MkdirAll(w.stub, 0o755)
	os.MkdirAll(dir+"/tmp", 0o755)
	script := func(name, body string) {
		if err := warmexec.WriteFile(w.bin+"/"+name, []byte("#!/bin/bash\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// herdr answers from files in $STUB_DIR; every call is logged.
	script("herdr", `printf '%s\n' "$*" >> "$STUB_DIR/calls"
case "$1 $2" in
  "agent get") cat "$STUB_DIR/agent-get.json" 2>/dev/null; exit 0 ;;
  "agent list") cat "$STUB_DIR/agent-list.json" 2>/dev/null; exit 0 ;;
  "agent prompt") [ -z "$STUB_PROMPT_SLEEP" ] || sleep "$STUB_PROMPT_SLEEP"; [ ! -f "$STUB_DIR/prompt-out" ] || cat "$STUB_DIR/prompt-out"; exit "${STUB_PROMPT_RC:-0}" ;;
  "pane send-text") [ -z "$STUB_SENDTEXT_RC" ] || { echo "send-text failed"; exit "$STUB_SENDTEXT_RC"; }; exit 0 ;;
  "pane send-keys") [ -z "$STUB_SENDKEYS_RC" ] || { echo "send-keys failed"; exit "$STUB_SENDKEYS_RC"; }; exit 0 ;;
  "pane process-info") cat "$STUB_DIR/process-info.json" 2>/dev/null; exit 0 ;;
esac
exit 0
`)
	script("herdr-rpc", `printf 'rpc %s\n' "$*" >> "$STUB_DIR/calls"
[ -z "$STUB_RPC_MOVING" ] || [ "$2" != pane.read ] || { n=$(cat "$STUB_DIR/moving" 2>/dev/null || echo 0); echo $((n+1)) > "$STUB_DIR/moving"; printf '{"read":{"text":"frame %s"}}\n' "$n"; exit 0; }
[ "$1" != call ] || { [ ! -f "$STUB_DIR/rpc-call-out" ] || cat "$STUB_DIR/rpc-call-out"; exit "${STUB_RPC_CALL_RC:-0}"; }
exit "${STUB_RPC_RC:-0}"
`)
	// hc knows no terminal unless a test installs its own: the claude route asks it before it refuses, and the real one is the machine's.
	script("hc", `printf 'hc %s\n' "$*" >> "$STUB_DIR/calls"
case "$1" in ls) echo '{"terminals":[]}'; exit 0 ;; esac
echo '{"error":{"kind":"not_found"}}'; exit 3
`)
	script("holdfacts", `printf 'holdfacts %s\n' "$*" >> "$STUB_DIR/calls"
n=$(cat "$STUB_DIR/hold-undelivered" 2>/dev/null || echo 0)
[ "$n" -le 0 ] || { echo $((n-1)) > "$STUB_DIR/hold-undelivered"; echo "holdfacts: x/pending-reply-1: state=undelivered, expected delivered"; exit 1; }
[ -z "$STUB_HOLD_ERR" ] || { echo "$STUB_HOLD_ERR"; exit 1; }
exit 0
`)
	t.Setenv("PATH", w.bin+":"+os.Getenv("PATH"))
	t.Setenv("STUB_DIR", w.stub)
	t.Setenv("TMPDIR", dir+"/tmp")
	t.Setenv("HW_CORE_BIN_DIR", w.bin)
	// A budget under one slice is one plain wait: the cross-check loop (and its seconds of sampling) is for the
	// tests that ask for it.
	t.Setenv("WITNESS_SLICE_MS", "100000000")
	t.Setenv("WITNESS_SAMPLES", "2")
	t.Setenv("WITNESS_INTERVAL_S", "0")
	for _, k := range []string{"HW_INVOKER_WAIT_MS", "HW_AWAITING_CHILD_PROBE_MS", "HW_REPORT_LOCK_WAIT_S", "STUB_RPC_RC", "STUB_PROMPT_RC",
		"HW_LOCK_DIR", "HW_PROJECTS_JSON", "HW_BRAIN_ROOT", "HW_CORE", "HW_IMPL", "HW_IMPL_CHANNEL_SEND", "STUB_HOLD_ERR", "STUB_PROMPT_SLEEP", "STUB_RPC_CALL_RC", "STUB_RPC_MOVING", "STUB_SENDTEXT_RC", "STUB_SENDKEYS_RC", "HW_OPERATOR", "CLAUDE_PANE", "HERDR_PANE_ID", "HERDR_SOCKET_PATH", "HC_TERMINAL_ID", "HERDR_APP_HOME"} {
		t.Setenv(k, "")
	}
	return w
}

func (w *csWorld) set(k, v string) { w.t.Setenv(k, v) }

func (w *csWorld) agent(status string, tokens map[string]string, session ...string) {
	tk := map[string]string{}
	for k, v := range tokens {
		tk[k] = v
	}
	a := map[string]any{"agent_status": status, "tokens": tk}
	if len(session) != 0 {
		a["agent_session"] = map[string]string{"value": session[0]}
	}
	b, _ := json.Marshal(map[string]any{"result": map[string]any{"agent": a}})
	os.WriteFile(w.stub+"/agent-get.json", b, 0o644)
}

func (w *csWorld) calls() string {
	b, _ := os.ReadFile(w.stub + "/calls")
	return string(b)
}

type csResult struct {
	rc       int
	out, err string
}

// cs runs channel-send with stdout not a terminal (a pipe, as every caller has it) and no stdin.
func (w *csWorld) cs(args ...string) csResult { return w.csIO("", false, false, args...) }

func (w *csWorld) csIO(stdin string, outTTY, inTTY bool, args ...string) csResult {
	var o, e bytes.Buffer
	rc := runChannelSend(args, &o, &e, os.Getenv, strings.NewReader(stdin), outTTY, inTTY)
	return csResult{rc, o.String(), e.String()}
}

func (r csResult) has(t *testing.T, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(r.err+r.out, s) {
			t.Errorf("output lacks %q:\n%s", s, r.err+r.out)
		}
	}
}

func (r csResult) lacks(t *testing.T, bad ...string) {
	t.Helper()
	for _, s := range bad {
		if strings.Contains(r.err+r.out, s) {
			t.Errorf("output has %q:\n%s", s, r.err+r.out)
		}
	}
}

func (r csResult) rcIs(t *testing.T, want int) {
	t.Helper()
	if r.rc != want {
		t.Errorf("exit %d, want %d:\n%s%s", r.rc, want, r.out, r.err)
	}
}

// ── the command line, the help, the exit guard (66) ─────────────────────────

func TestChannelSendHelp(t *testing.T) {
	w := newCSWorld(t)
	for _, f := range []string{"--help", "-h"} {
		r := w.cs(f)
		r.rcIs(t, 0)
		if r.out != channelSendHelp || !strings.HasPrefix(r.out, "usage: channel-send ") {
			t.Errorf("%s: help does not open with the usage line: %q", f, r.out[:60])
		}
		if r.err != "" {
			t.Errorf("%s: help spoke on stderr: %q", f, r.err)
		}
	}
}

func TestChannelSendRefusals(t *testing.T) {
	w := newCSWorld(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"require-missing", []string{"--require"}, "channel-send: --require needs admitted or processed\n"},
		{"require-bad", []string{"--require", "x", "herdr", "p", "-", "m"}, "channel-send: --require must be admitted or processed (got: x)\n"},
		{"id-empty", []string{"--id", "", "herdr", "p", "-", "m"}, "channel-send: --id must not be empty\n"},
		{"report-ruling", []string{"--report", "--ruling", "herdr", "p", "-", "m"}, "channel-send: --report and --ruling are different delivery contracts and cannot be combined\n"},
		{"turn-ended-ruling", []string{"--allow-turn-ended", "--ruling", "herdr", "p", "-", "m"}, "channel-send: --allow-turn-ended cannot make a ruling ordered; use --ruling alone\n"},
		{"endpoint-is-an-option", []string{"herdr", "p", "--report", "-", "m"}, "channel-send: endpoint --report looks like an option: options go BEFORE the vendor"},
		{"usage", []string{"herdr", "p"}, "channel-send: usage: channel-send [--require admitted|processed]"},
		{"empty-message", []string{"herdr", "p", "-", ""}, "channel-send: message is empty\n"},
		{"unknown-vendor", []string{"nope", "p", "-", "m"}, "channel-send: unknown vendor: nope\n"},
		{"hold-needs-intent", []string{"--reply-hold", "/x", "herdr", "p", "-", "m"}, "channel-send: --reply-hold is valid only for a declared --report answer or --ruling\n"},
		{"hold-relative", []string{"--report", "--reply-hold", "x", "herdr", "p", "-", "m"}, "channel-send: --reply-hold must be an absolute path\n"},
		{"report-state-alone", []string{"--report-state", "/x", "herdr", "p", "-", "m"}, "channel-send: --report-state is valid only with --report\n"},
		{"report-state-relative", []string{"--report", "--report-state", "x", "herdr", "p", "-", "m"}, "channel-send: --report-state must be an absolute path\n"},
	}
	for _, c := range cases {
		r := w.cs(c.args...)
		r.rcIs(t, 1)
		if !strings.HasPrefix(r.err, c.want) {
			t.Errorf("%s: stderr %q does not start with %q", c.name, r.err, c.want)
		}
		if r.out != "" {
			t.Errorf("%s: stdout is not left alone: %q", c.name, r.out)
		}
	}
}

// 66: a non-zero exit speaks twice on stderr when stdout is not a terminal, and never touches stdout.
func TestChannelSendExitGuard(t *testing.T) {
	w := newCSWorld(t)
	r := w.cs("herdr", "p", "-", "")
	r.rcIs(t, 1)
	lines := strings.Split(strings.TrimSuffix(r.err, "\n"), "\n")
	if len(lines) != 3 { // the die, then the banner's two lines
		t.Fatalf("stderr is %d lines: %q", len(lines), r.err)
	}
	if lines[1] != "channel-send: ══ MY EXIT CODE IS 1: NOT DELIVERED — nothing landed, nothing was lost, retry is free ══" {
		t.Errorf("first banner line: %q", lines[1])
	}
	if !strings.Contains(lines[2], "my stdout is NOT a terminal") || !strings.Contains(lines[2], "it is 1. Either way the delivery fact is 1,") {
		t.Errorf("second banner line: %q", lines[2])
	}
	if strings.Count(r.err, "MY EXIT CODE") != 1 {
		t.Errorf("the banner spoke more than once:\n%s", r.err)
	}
	// on a terminal it stays silent: the caller can see the status
	tty := w.csIO("", true, false, "herdr", "p", "-", "")
	tty.rcIs(t, 1)
	tty.lacks(t, "MY EXIT CODE")
	// exit 0 never warns
	ok := w.cs("--help")
	ok.lacks(t, "MY EXIT CODE")
	// every code has its own meaning
	for rc, want := range map[int]string{4: "DELIVERED and provably in the receiver", 5: "ADMITTED, NOT CONFIRMED YET", 9: "a failure, not a delivery"} {
		if !strings.Contains(csExitMeaning(rc), want) {
			t.Errorf("meaning of %d: %q", rc, csExitMeaning(rc))
		}
	}
}

// 135: the message may come from stdin through a lone '-'.
func TestChannelSendMessageFromStdin(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	r := w.csIO("the fix touches `deny-repo-writes.py`; cost is $0\n\n", false, false, "herdr", "w1:p1", "-", "-")
	r.rcIs(t, 0)
	if !strings.Contains(w.calls(), "agent prompt w1:p1 the fix touches `deny-repo-writes.py`; cost is $0\n") {
		t.Errorf("the message did not arrive byte for byte (trailing newlines stripped): %s", w.calls())
	}
	both := w.csIO("x", false, false, "herdr", "w1:p1", "-", "-", "more")
	both.rcIs(t, 1)
	both.has(t, "message given twice: as '-' for stdin AND as more argv text after it")
	tty := w.csIO("", false, true, "herdr", "w1:p1", "-", "-")
	tty.rcIs(t, 1)
	tty.has(t, "message is '-' (read from stdin), but stdin is a terminal")
	empty := w.csIO("", false, false, "herdr", "w1:p1", "-", "-")
	empty.rcIs(t, 1)
	empty.has(t, "stdin for '-' produced no bytes")
	// `<target> -` with no endpoint slot: the endpoint is always `-`, so the lone `-` is the stdin message (OLD: usage, exit 1)
	short := w.csIO("from a file\n", false, false, "herdr", "w1:p1", "-")
	short.rcIs(t, 0)
	if !strings.Contains(w.calls(), "agent prompt w1:p1 from a file\n") {
		t.Errorf("`herdr w1:p1 -` did not read the message from stdin: %s", w.calls())
	}
	argv := w.cs("herdr", "w1:p1", "-", "two", "words")
	argv.rcIs(t, 0)
	if !strings.Contains(w.calls(), "agent prompt w1:p1 two words\n") {
		t.Errorf("argv words are joined with a space: %s", w.calls())
	}
}

// ── the herdr route: the budget, queued vs steered vs failed (05) ───────────

func TestChannelSendHerdrBudget(t *testing.T) {
	w := newCSWorld(t)
	w.agent("working", nil)
	w.set("STUB_RPC_RC", "2")
	r := w.cs("--wait", "herdr", "wT:p1", "-", "probe")
	r.rcIs(t, 1)
	r.has(t, "HW_INVOKER_WAIT_MS=540000", "wT:p1 was still working after 90s, so NOTHING was sent")
	// 3 is a dead socket, not a busy target
	w.set("STUB_RPC_RC", "3")
	d := w.cs("--wait", "herdr", "wT:p1", "-", "probe")
	d.rcIs(t, 1)
	d.has(t, "could not wait on wT:p1 (herdr-rpc exit 3 — see its message above). Nothing was sent.")
	d.lacks(t, "still working after")
	// an executor (hw_task token) gets the raised budget, announced before the wait
	w.agent("working", map[string]string{"hw_task": "go-x"})
	w.set("STUB_RPC_RC", "2")
	e := w.cs("--wait", "herdr", "wT:p1", "-", "probe")
	e.has(t, "wT:p1 is an hw executor (task go-x), so the wait budget defaults to 540s instead of 90s", "THIS CALL CAN THEREFORE TAKE UP TO 540s. Give it a caller timeout of at least 555000 ms")
	// the caller's own budget wins, and a junk one is not announced as an executor's
	w.set("HW_INVOKER_WAIT_MS", "5000")
	f := w.cs("--wait", "herdr", "wT:p1", "-", "probe")
	f.has(t, "still working after 5s")
	f.lacks(t, "is an hw executor")
}

func TestChannelSendHerdrLandings(t *testing.T) {
	w := newCSWorld(t)
	w.agent("working", nil)
	r := w.cs("herdr", "wT:p1", "-", "probe")
	r.rcIs(t, 0)
	r.has(t, "wT:p1 was MID-TURN when this was sent, so WHERE it landed was not your choice.", "it was acted on — mid-turn delivery is not a loss")
	w.agent("idle", nil)
	q := w.cs("herdr", "wT:p1", "-", "probe")
	q.rcIs(t, 0)
	if q.err != "" {
		t.Errorf("a between-turns delivery is silent, got %q", q.err)
	}
	w.agent("mystery", nil)
	u := w.cs("herdr", "wT:p1", "-", "probe")
	u.has(t, "could not read wT:p1 status before sending (got mystery), so whether this steered or queued is unknown.")
	// no answer from herdr at all is "unknown", not a crash
	os.Remove(w.stub + "/agent-get.json")
	n := w.cs("herdr", "wT:p1", "-", "probe")
	n.rcIs(t, 0)
	n.has(t, "(got )") // herdr answered nothing: jq read fine and printed nothing, and the bash says so as it is
	// refuses what herdr does not expose
	w.cs("--id", "k", "herdr", "p", "-", "m").has(t, "herdr does not expose idempotent caller-supplied delivery ids")
	w.cs("--require", "processed", "herdr", "p", "-", "m").has(t, "herdr does not expose causal processed receipt proof")
	w.cs("herdr", "", "-", "m").has(t, "Herdr target pane is empty")
}

// a failed prompt names what herdr said; nothing is sent, so nothing is marked sent.
func TestChannelSendHerdrPromptFails(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	w.set("STUB_PROMPT_RC", "3")
	os.WriteFile(w.stub+"/prompt-out", []byte("boom\n"), 0o644)
	r := w.cs("herdr", "wT:p1", "-", "probe")
	r.rcIs(t, 1)
	r.has(t, "channel-send: herdr agent prompt rejected delivery to wT:p1 (exit 3): boom\n", "herdr agent prompt failed before delivery to wT:p1. NOTHING was sent.")
}

// ── the ruling gate (41) ────────────────────────────────────────────────────

func TestChannelSendRulingGate(t *testing.T) {
	w := newCSWorld(t)
	w.agent("working", nil)
	r := w.cs("--ruling", "herdr", "wR:p1", "-", "fix it")
	r.rcIs(t, 1)
	r.has(t, "--ruling REFUSED before delivery: wR:p1 is working (herdr agent_status=working), not at a clean idle/done boundary.", "`hw ruling wR:p1 \"<the correction>\"` queues it", "DO NOT run `hw done` to reach exit 3.")
	if strings.Contains(w.calls(), "agent prompt") {
		t.Errorf("a refused ruling was sent: %s", w.calls())
	}
	// the same pane, a plain redirect, is not a ruling: the generic gate waits and delivers
	g := w.cs("herdr", "wR:p1", "-", "go on")
	g.rcIs(t, 0)
	g.lacks(t, "--ruling REFUSED")
	// a clean idle boundary delivers exactly once
	w.agent("idle", nil)
	os.Remove(w.stub + "/calls")
	ok := w.cs("--ruling", "herdr", "wR:p1", "-", "fix it")
	ok.rcIs(t, 0)
	if n := strings.Count(w.calls(), "agent prompt wR:p1 fix it\n"); n != 1 {
		t.Errorf("the ruling was delivered %d times", n)
	}
	// a child the pane is awaiting is named, and agent_status is not read
	w.agent("working", map[string]string{"turn_state": "ended_awaiting_child", "children_running": "1 subagent"})
	a := w.cs("--ruling", "herdr", "wR:p1", "-", "fix it")
	a.rcIs(t, 1)
	a.has(t, "awaiting_child (turn_state=ended_awaiting_child, children_running=1 subagent; herdr agent_status=working flaps here, so it is not read)")
	// herdr knowing no such pane
	os.Remove(w.stub + "/agent-get.json")
	n := w.cs("--ruling", "herdr", "wR:p1", "-", "fix it")
	n.has(t, "wR:p1 is in an unreadable state, not at a clean idle/done boundary")
	// the bare pane, never the claude display string, goes into the queue command
	w.agent("working", nil)
	if !strings.Contains(w.cs("--ruling", "herdr", "wR:p1", "-", "x").err, "`hw ruling wR:p1 \"<the correction>\"`") {
		t.Error("the queue command is not runnable")
	}
}

// ── the awaiting-child probe (111) ──────────────────────────────────────────

func TestChannelSendAwaitingChildProbe(t *testing.T) {
	w := newCSWorld(t)
	tokens := map[string]string{"turn_state": "ended_awaiting_child", "children_running": "1 subagent", "turn_ended_at": "23:26:41Z"}
	w.agent("working", tokens)
	w.set("STUB_RPC_RC", "2")
	w.set("HW_INVOKER_WAIT_MS", "540000")
	r := w.cs("--wait", "herdr", "w9:p9", "-", "redirect")
	r.rcIs(t, 1)
	r.has(t, "w9:p9 has WARNED that idle may be far off — its own tokens say turn_state=ended_awaiting_child with children_running=1 subagent. Waiting 30s instead of 540s",
		"REFUSED AFTER A BOUNDED PROBE, and NOTHING was sent: w9:p9 did not reach idle in 30s",
		"turn_ended_at=23:26:41Z", "DO NOT raise HW_INVOKER_WAIT_MS", "THE ORDERED ROUTE", "herdr agent get w9:p9 | jq", "IF IT MUST LAND NOW, --allow-turn-ended")
	r.lacks(t, "still working after")
	// the probe is the one the caller sets, and junk is said once and ignored
	w.set("HW_AWAITING_CHILD_PROBE_MS", "12000")
	p := w.cs("--wait", "herdr", "w9:p9", "-", "redirect")
	p.has(t, "Waiting 12s instead of 540s", "did not reach idle in 12s")
	w.set("HW_AWAITING_CHILD_PROBE_MS", "soon")
	j := w.cs("--wait", "herdr", "w9:p9", "-", "redirect")
	j.has(t, "channel-send: HW_AWAITING_CHILD_PROBE_MS=soon is not a number of milliseconds; using 30000.\n", "Waiting 30s instead of 540s")
	w.set("HW_AWAITING_CHILD_PROBE_MS", "")
	// a pane already idle is at the boundary: nothing to shorten
	w.set("STUB_RPC_RC", "0")
	w.agent("idle", tokens)
	i := w.cs("--wait", "herdr", "w9:p9", "-", "redirect")
	i.rcIs(t, 0)
	i.lacks(t, "WARNED")
	// no ended turn, or no child named, is not a warning
	w.set("STUB_RPC_RC", "2")
	w.agent("working", map[string]string{"turn_state": "running", "children_running": "1 subagent"})
	w.cs("--wait", "herdr", "w9:p9", "-", "x").lacks(t, "WARNED")
	w.agent("working", map[string]string{"turn_state": "ended_awaiting_child"})
	w.cs("--wait", "herdr", "w9:p9", "-", "x").lacks(t, "WARNED")
	// a budget at or under the probe is not shortened further
	w.agent("working", tokens)
	w.set("HW_INVOKER_WAIT_MS", "30000")
	w.cs("--wait", "herdr", "w9:p9", "-", "x").lacks(t, "WARNED")
	// --report skips the wait, so it has nothing to shorten
	w.set("HW_INVOKER_WAIT_MS", "540000")
	rep := w.cs("--report", "herdr", "w9:p9", "-", "x")
	rep.rcIs(t, 0)
	rep.lacks(t, "WARNED")
	rep.has(t, "--report: not waiting for w9:p9 to be idle")
}

// the lock budget is derived from the UNSHORTENED wait (111-M08): a contended sender keeps its long wait.
func TestChannelSendLockBudgetIsTheUnshortenedWait(t *testing.T) {
	w := newCSWorld(t)
	tokens := map[string]string{"turn_state": "ended_awaiting_child", "children_running": "1 subagent"}
	w.agent("working", tokens)
	w.set("STUB_RPC_RC", "2")
	w.set("HW_INVOKER_WAIT_MS", "540000")
	lock := w.dir + "/tmp/hw-deliver-w8_p8.lock"
	os.MkdirAll(lock, 0o755)
	me := fmt.Sprint(os.Getpid())
	os.WriteFile(lock+"/owner.pid", []byte(me+"\n"), 0o644)
	os.WriteFile(lock+"/owner.start", []byte(procStart(me)+"\n"), 0o644)
	var o, e syncBuf
	c := newChanSend(&o, &e, os.Getenv, strings.NewReader(""), false, false)
	done := make(chan int, 1)
	go func() { done <- c.runGuarded([]string{"--wait", "herdr", "w8:p8", "-", "x"}) }()
	// the sender says what it waits on; only then does the holder let go
	for i := 0; i < 600 && !strings.Contains(e.String(), "another sender holds the delivery lock"); i++ {
		sleepSeconds(0.05)
	}
	os.Remove(lock + "/owner.pid")
	os.Remove(lock + "/owner.start")
	os.Remove(lock)
	<-done
	got := e.String()
	for _, want := range []string{"another sender holds the delivery lock on w8:p8", "Waiting up to 545s for it; nothing has been sent yet."} {
		if !strings.Contains(got, want) {
			t.Errorf("stderr lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Waiting up to 35s") {
		t.Errorf("the lock wait was derived from the probe:\n%s", got)
	}
}

// syncBuf is a buffer a test can read while the sender still writes to it.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// ── the delivery lock (05, 101) ─────────────────────────────────────────────

func TestChannelSendLock(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	lk := w.dir + "/tmp/hw-deliver-wL_p1.lock"
	// a lock whose recorded holder is dead is broken AT ONCE
	os.MkdirAll(lk, 0o755)
	os.WriteFile(lk+"/owner.pid", []byte("999999\n"), 0o644)
	r := w.cs("--wait", "herdr", "wL:p1", "-", "probe")
	r.rcIs(t, 0)
	r.has(t, "breaking a delivery lock on wL:p1 whose holder is gone ("+lk+", pid 999999).")
	if _, err := os.Stat(lk); err == nil {
		t.Error("the lock outlived the delivery")
	}
	// a live holder is respected, and SAID, and named; a plain sender gives up with its own diagnosis
	os.MkdirAll(lk, 0o755)
	me := fmt.Sprint(os.Getpid())
	os.WriteFile(lk+"/owner.pid", []byte(me+"\n"), 0o644)
	os.WriteFile(lk+"/owner.start", []byte(procStart(me)+"\n"), 0o644)
	w.set("HW_INVOKER_WAIT_MS", "1000")
	l := w.cs("--wait", "herdr", "wL:p1", "-", "probe")
	l.rcIs(t, 1)
	l.has(t, "another sender holds the delivery lock on wL:p1 ("+lk+", pid "+me+", alive). Waiting up to 6s for it", "has held the delivery lock on wL:p1 for over 6s", "Nothing was sent, so nothing was lost — retry, or investigate that process.")
	// a report waits a bounded window, then goes WITHOUT the lock rather than deadlock its receiver
	w.set("HW_REPORT_LOCK_WAIT_S", "1")
	rep := w.cs("--report", "herdr", "wL:p1", "-", "probe")
	rep.rcIs(t, 0)
	rep.has(t, "reply/report: another sender has held "+lk+" for 1s (pid "+me+"), so this expected reply is being SENT WITHOUT THE LOCK.")
	// 101: the same pid with another start time is a reused pid, and the lock is broken
	os.WriteFile(lk+"/owner.start", []byte("Thu Jan  1 00:00:00 1970\n"), 0o644)
	re := w.cs("--wait", "herdr", "wL:p1", "-", "probe")
	re.rcIs(t, 0)
	re.has(t, "whose holder pid was REUSED ("+lk+", pid "+me+" is alive but started "+procStart(me)+", and the sender that took this lock started Thu Jan  1 00:00:00 1970).")
	// no recorded start: the name check — a holder that is not a channel-send is not a sender
	os.MkdirAll(lk, 0o755)
	os.WriteFile(lk+"/owner.pid", []byte(me+"\n"), 0o644)
	os.Remove(lk + "/owner.start")
	nm := w.cs("--wait", "herdr", "wL:p1", "-", "probe")
	nm.rcIs(t, 0)
	nm.has(t, "whose holder is NOT a sender ("+lk+", pid "+me+" is alive but its command is `")
	// a delivery that DIES holding the lock (the prompt fails) still releases it: the exit path's own release
	os.RemoveAll(lk)
	w.set("STUB_PROMPT_RC", "1")
	die := w.cs("--wait", "herdr", "wL:p1", "-", "probe")
	die.rcIs(t, 1)
	if _, err := os.Stat(lk); err == nil {
		t.Error("a delivery that died left its lock behind")
	}
}

// ── the herdr blocked-pane fallbacks (42) ───────────────────────────────────

func holdFile(t *testing.T, dir string) string {
	p := dir + "/pending-reply-1"
	os.WriteFile(p, []byte("version=1\nstate=pending\nintent=ruling\nroute=herdr\ntarget=wH:p1\nlogical_id=lid-9\npane=wH:p1\nrun=r\n"), 0o644)
	return p
}

func TestChannelSendHeldReplyFallsBackToRawInput(t *testing.T) {
	w := newCSWorld(t)
	w.agent("working", nil)
	w.set("STUB_PROMPT_RC", "1")
	os.WriteFile(w.stub+"/prompt-out", []byte(`{"error":{"code": "agent_blocked"}}`+"\n"), 0o644)
	hold := holdFile(t, w.dir)
	// a proved held ruling: no idle wait, raw pane input, and exit 5 — the hold stays
	r := w.cs("--ruling", "--reply-hold", hold, "herdr", "wH:p1", "-", "the answer")
	r.rcIs(t, 5)
	r.has(t, "--ruling: not waiting for wH:p1 to become idle because its delivered challenge is still outstanding in "+hold,
		"rejected the proved held ruling with agent_blocked (exit 1)", "falling back ONLY for this receiver-owned reply hold to raw pane input",
		"held ruling was submitted to wH:p1 through the blocked-pane fallback after agent_blocked, and is not confirmed yet. The reply hold remains")
	if !strings.Contains(w.calls(), "pane send-text wH:p1 the answer\n") || !strings.Contains(w.calls(), "pane send-keys wH:p1 enter\n") {
		t.Errorf("raw input was not sent:\n%s", w.calls())
	}
	if _, err := os.Stat(hold); err != nil {
		t.Error("the hold was cleared by a delivery that is only UNCONFIRMED")
	}
	if !strings.Contains(w.calls(), "holdfacts match "+hold+" --intent ruling --route herdr --target wH:p1\n") {
		t.Errorf("holdfacts was not asked: %s", w.calls())
	}
	// an answer (a --report with the hold) is the second spelling, and the same exit
	ans := w.cs("--report", "--reply-hold", hold, "--id", "lid-9", "herdr", "wH:p1", "-", "x")
	ans.rcIs(t, 1) // herdr takes no --id; the hold is checked first and proved, then the route refuses
	ans.has(t, "herdr does not expose idempotent caller-supplied delivery ids")
	ans2 := w.cs("--report", "--reply-hold", hold, "herdr", "wH:p1", "-", "x")
	ans2.rcIs(t, 5)
	ans2.has(t, "rejected the proved held ask answer with agent_blocked", "held answer was submitted to wH:p1 through the blocked-pane fallback after agent_blocked, and is not confirmed yet")
	// the fallback's own failures
	w.set("STUB_SENDTEXT_RC", "9")
	f := w.cs("--ruling", "--reply-hold", hold, "herdr", "wH:p1", "-", "x")
	f.rcIs(t, 1)
	f.has(t, "agent_blocked was diagnosed, but the proved-ruling fallback failed before input reached wH:p1 (pane send-text exit 9: send-text failed). NOTHING was sent.")
	w.set("STUB_SENDTEXT_RC", "")
	w.set("STUB_SENDKEYS_RC", "8")
	k := w.cs("--ruling", "--reply-hold", hold, "herdr", "wH:p1", "-", "x")
	k.rcIs(t, 5)
	k.has(t, "pane send-text reached wH:p1 after agent_blocked, but pane send-keys enter failed (exit 8: send-keys failed). The ruling is in the input buffer, not confirmed yet;")
	// a hold holdfacts refuses stops before anything is sent
	w.set("STUB_SENDKEYS_RC", "")
	w.set("STUB_HOLD_ERR", "hold is for another route")
	h := w.cs("--ruling", "--reply-hold", hold, "herdr", "wH:p1", "-", "x")
	h.rcIs(t, 1)
	h.has(t, "--reply-hold REFUSED before delivery: hold is for another route. NOTHING was sent.")
}

// a blocked pane gives an unproved report or ruling NOTHING; a plain message is refused too.
func TestChannelSendBlockedPaneWithoutProof(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	w.set("STUB_PROMPT_RC", "1")
	os.WriteFile(w.stub+"/prompt-out", []byte(`{"error":{"code":"agent_blocked"}}`+"\n"), 0o644)
	for _, args := range [][]string{{"--report", "herdr", "wB:p1", "-", "r"}} {
		r := w.cs(args...)
		r.rcIs(t, 1)
		r.has(t, "herdr agent prompt failed before delivery to wB:p1. NOTHING was sent.", "rejected delivery to wB:p1 (exit 1):")
		if strings.Contains(w.calls(), "send-text") {
			t.Errorf("an unproved report reached the raw pane: %s", w.calls())
		}
	}
	// a plain message refuses rather than guessing: nothing can read whether a prompt is pending
	p := w.cs("herdr", "wB:p1", "-", "hello")
	p.rcIs(t, 1)
	p.has(t, "and nothing can read whether a prompt is pending there")
	if strings.Contains(w.calls(), "send-text") {
		t.Errorf("a plain message reached the raw pane with nothing proving it safe: %s", w.calls())
	}
}

// ── --report-state: the proof that licenses a blocked-pane report (42) ──────

// reportWorld lays out <work>/.hw/<run>/{env,...} the way hw does.
func reportWorld(t *testing.T, w *csWorld, pane string) (state string) {
	work := w.dir + "/work"
	run := work + "/.hw/run1"
	os.MkdirAll(run, 0o755)
	os.WriteFile(run+"/env", []byte("HW_WORKDIR='"+work+"'\nHW_RUN='run1'\nHW_INVOKER_PANE='"+pane+"'\n"), 0o644)
	return run
}

func TestChannelSendReportState(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	run := reportWorld(t, w, "wP:p1")
	ok := w.cs("--report", "--report-state", run, "herdr", "wP:p1", "-", "done")
	ok.rcIs(t, 0)
	// the pane the env names must be the pane being sent to
	bad := w.cs("--report", "--report-state", run, "herdr", "wP:p2", "-", "done")
	bad.rcIs(t, 1)
	bad.has(t, "--report-state REFUSED before delivery: dispatch env has HW_INVOKER_PANE=wP:p1, expected wP:p2.")
}

func TestChannelSendReportStateRefusals(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	run := reportWorld(t, w, "wP:p1")
	refuse := func(state, pane, want string) {
		t.Helper()
		r := w.cs("--report", "--report-state", state, "herdr", pane, "-", "done")
		r.rcIs(t, 1)
		r.has(t, "channel-send: --report-state REFUSED before delivery: "+want+". The blocked-pane bypass is NOT authorized and NOTHING was sent.\n")
	}
	refuse(w.dir+"/nowhere", "wP:p1", "task state directory does not exist")
	refuse(w.dir+"/work", "wP:p1", "task state is not a run root or one direct tN task directory")
	refuse(run, "wP:p2", "dispatch env has HW_INVOKER_PANE=wP:p1, expected wP:p2")
	// a done marker means the task already reported: the bypass is not for a second report
	os.WriteFile(run+"/done", nil, 0o644)
	refuse(run, "wP:p1", "task state already has a done marker")
	os.Remove(run + "/done")
	// the env must reconstruct this exact run
	os.WriteFile(run+"/env", []byte("HW_WORKDIR='"+w.dir+"/elsewhere'\nHW_RUN='run1'\nHW_INVOKER_PANE='wP:p1'\n"), 0o644)
	refuse(run, "wP:p1", "dispatch env does not reconstruct this exact run directory")
	os.WriteFile(run+"/env", []byte("HW_RUN='run1'\nHW_RUN='run2'\n"), 0o644)
	refuse(run, "wP:p1", "dispatch env repeats HW_RUN")
	os.WriteFile(run+"/env", []byte("not a row\n"), 0o644)
	refuse(run, "wP:p1", "dispatch env contains a row outside its fixed KEY='value' grammar")
	os.Remove(run + "/env")
	real, _ := filepath.EvalSymlinks(run) // python resolves the state directory: the path it names is the real one
	refuse(run, "wP:p1", "cannot read dispatch env: [Errno 2] No such file or directory: '"+real+"/env'")
}

// a blocked pane takes a PROVED report raw — and only that.
func TestChannelSendProvedReportFallsBack(t *testing.T) {
	w := newCSWorld(t)
	w.agent("blocked", nil)
	run := reportWorld(t, w, "wP:p1")
	w.set("STUB_PROMPT_RC", "1")
	os.WriteFile(w.stub+"/prompt-out", []byte(`{"error":{"code":"agent_blocked"}}`+"\n"), 0o644)
	// state-witness reads the screen: with herdr-rpc silent it is unreadable, so the proof cannot be completed
	r := w.cs("--report", "--report-state", run, "herdr", "wP:p1", "-", "done")
	r.rcIs(t, 1)
	r.has(t, "herdr agent prompt rejected this proved run report because wP:p1 is blocked, but state-witness could not prove whether raw input is safe: wP:p1 says agent_status=blocked, and the cross-check could NOT be made: its visible screen could not be read", "NOTHING was sent; retry only after the receiver state is readable.")
	if strings.Contains(w.calls(), "send-text") {
		t.Errorf("an unreadable witness licensed raw input: %s", w.calls())
	}
}

// ── a reply hold is cleared, and written into the transcript, once delivered ─

func TestChannelSendDeliveredHoldIsClearedAndLogged(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	runDir := w.dir + "/run"
	os.MkdirAll(runDir, 0o755)
	hold := holdFile(t, runDir)
	r := w.cs("--ruling", "--reply-hold", hold, "herdr", "wH:p1", "-", "line one\nline two")
	r.rcIs(t, 0)
	if _, err := os.Stat(hold); err == nil {
		t.Error("the hold survived its delivery")
	}
	b, _ := os.ReadFile(runDir + "/transcript.log")
	s := string(b)
	if !strings.Contains(s, "  RULING  envelope=lid-9\n    | line one\n    | line two\n") {
		t.Errorf("transcript: %q", s)
	}
}

// ── signals: being killed is an outcome (66's sibling, the 08-27 incident) ──

func TestChannelSendSignalOutcomes(t *testing.T) {
	for _, c := range []struct {
		name   string
		sent   int
		budget string
		want   []string
		rc     int
	}{
		{"nothing sent", csNotSent, "", []string{"channel-send: SIGTERM after ", "s — THIS IS YOUR CALLER KILLING IT (a Bash/harness timeout), not a channel-send failure. NOTHING WAS SENT to wX:p1 and nothing was lost: retry the identical command.\n"}, 1},
		{"nothing sent, with a budget", csNotSent, "540000", []string{"this call was allowed to wait up to 540s for wX:p1 to reach idle, so a caller timeout below 555000 ms will always kill it here."}, 1},
		{"already delivered", csSent, "", []string{"but wX:p1 ALREADY HAS THIS MESSAGE", "Exiting 0 because the delivery happened."}, 0},
		{"in flight", csInflight, "", []string{"WHILE THE SEND WAS IN FLIGHT to wX:p1", "not confirmed yet"}, 5},
	} {
		w := newCSWorld(t)
		var o, e bytes.Buffer
		got := -1
		cc := &chanSend{out: &o, err: &e, getenv: os.Getenv, exitProc: func(rc int) { got = rc }, sleep: func(float64) {}}
		cc.sent, cc.target, cc.budgetMS, cc.t0 = c.sent, "wX:p1", c.budget, nextEpoch()
		cc.onSignal("TERM")
		// the elapsed seconds are two `date +%s` forks apart (nextEpoch), so a loaded machine that crosses a second boundary between them
		// says "after 1s": the claim is the sentence around the number, and the number itself is only asserted to be one
		if got != c.rc {
			t.Errorf("%s: exit %d, want %d", c.name, got, c.rc)
		}
		for _, s := range c.want {
			if !strings.Contains(e.String(), s) {
				t.Errorf("%s: stderr lacks %q:\n%s", c.name, s, e.String())
			}
		}
		if es := e.String(); strings.Contains(es, "SIGTERM after ") {
			if i := strings.Index(es, "SIGTERM after "); !regexp.MustCompile(`^SIGTERM after [0-9]+s\b`).MatchString(es[i:]) {
				t.Errorf("%s: the elapsed seconds are not a number: %q", c.name, es[i:min(i+30, len(es))])
			}
		}
		// a signalled exit speaks the guard too: stdout is a pipe here, and the status is the delivery fact
		banner := strings.Contains(e.String(), fmt.Sprintf("MY EXIT CODE IS %d:", c.rc))
		if (c.rc != 0) != banner {
			t.Errorf("%s: exit %d and the guard's banner is %v", c.name, c.rc, banner)
		}
		_ = w
	}
}

// ── the claude route's refusals ─────────────────────────────────────────────

func TestChannelSendClaudeRoute(t *testing.T) {
	w := newCSWorld(t)
	r := w.cs("claude", "ses-1", "-", "m")
	r.rcIs(t, 1)
	r.has(t, "claude session ses-1 is live but is not in a herdr pane", "`channel-send hc <terminal-name> - <message>`", "`hc ls`")
	w.cs("--id", "k", "claude", "ses-1", "-", "m").has(t, "claude does not yet expose idempotent caller-supplied delivery ids")
	w.cs("--require", "processed", "claude", "ses-1", "-", "m").has(t, "claude does not yet expose processed receipt proof")
	// the pane is found by session id; --report is said not to apply; a wait that times out names the budget
	os.WriteFile(w.stub+"/agent-list.json", []byte(`{"result":{"agents":[{"agent":"claude","agent_session":{"value":"ses-1"},"pane_id":"wC:p4"}]}}`), 0o644)
	w.agent("working", nil)
	w.set("STUB_RPC_RC", "2")
	w.set("HW_INVOKER_WAIT_MS", "5000")
	t2 := w.cs("--report", "claude", "ses-1", "-", "m")
	t2.rcIs(t, 1)
	t2.has(t, "--report has NO effect on the claude route and the gate below still applies.", "wC:p4 (claude session ses-1) was still working after 5s, so NOTHING was sent.")
	// a ruling at a busy boundary is refused with the BARE pane in the queue command
	rl := w.cs("--ruling", "claude", "ses-1", "-", "m")
	rl.rcIs(t, 1)
	rl.has(t, "wC:p4 (claude session ses-1) is working (herdr agent_status=working)", "`hw ruling wC:p4 \"<the correction>\"`")
	// the awaiting-child warning is read from the BARE pane, never the display string
	w.agent("working", map[string]string{"turn_state": "ended_awaiting_child", "children_running": "2 shell"})
	w.set("HW_INVOKER_WAIT_MS", "540000")
	ac := w.cs("--wait", "claude", "ses-1", "-", "m")
	ac.rcIs(t, 1)
	ac.has(t, "wC:p4 has WARNED that idle may be far off", "REFUSED AFTER A BOUNDED PROBE, and NOTHING was sent: wC:p4 (claude session ses-1) did not reach idle in 30s",
		"THERE IS NO SEND-NOW TRADE ON THIS ROUTE", "send it over the herdr route against pane wC:p4, where a mid-turn delivery is at least acted on.", "herdr agent get wC:p4 | jq")
	// a session with no live record
	w.set("STUB_RPC_RC", "0")
	w.set("HW_INVOKER_WAIT_MS", "")
	w.agent("idle", nil)
	w.set("HOME", w.dir)
	nl := w.cs("claude", "ses-1", "-", "m")
	nl.rcIs(t, 1)
	nl.has(t, "claude session lookup returned 0 matches\n", "channel-send: claude session lookup failed\n")
}

func TestChannelSendClaudeBusyBrainerUsesHerdr(t *testing.T) {
	for _, tc := range []struct {
		name       string
		flags      []string
		tokens     map[string]string
		promptRC   string
		wantRC     int
		wantPrompt bool
	}{
		{name: "brainer", wantRC: 5, wantPrompt: true},
		{name: "prompt rejected", promptRC: "3", wantRC: 1, wantPrompt: true},
		{name: "explicit wait", flags: []string{"--wait"}, wantRC: 1},
		{name: "explicit receipt", flags: []string{"--require", "admitted"}, wantRC: 1},
		{name: "executor", tokens: map[string]string{"hw_task": "build"}, wantRC: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newCSWorld(t)
			if err := os.WriteFile(w.stub+"/agent-list.json", []byte(`{"result":{"agents":[{"agent":"claude","agent_session":{"value":"ses-1"},"pane_id":"wC:p4"}]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			w.agent("working", tc.tokens, "ses-1")
			w.set("STUB_RPC_RC", "2") // the brainer stays working past any idle budget
			w.set("HW_INVOKER_WAIT_MS", "1000")
			w.set("STUB_PROMPT_RC", tc.promptRC)
			r := w.cs(append(tc.flags, "claude", "ses-1", "-", "the message")...)
			r.rcIs(t, tc.wantRC)
			calls := w.calls()
			if tc.wantPrompt {
				if strings.Count(calls, "agent prompt wC:p4 the message\n") != 1 || strings.Contains(calls, "wait-agent") {
					t.Fatalf("want exactly one Herdr prompt and no idle wait:\n%s", calls)
				}
				if tc.wantRC == 5 {
					r.has(t, "accepted the prompt", "receipt is not confirmed")
				} else {
					r.has(t, "agent prompt failed before delivery", "NOTHING was sent")
				}
			} else {
				r.has(t, "NOTHING was sent", "Retry")
				if strings.Contains(calls, "agent prompt") || !strings.Contains(calls, "wait-agent wC:p4") {
					t.Fatalf("native ordered route changed:\n%s", calls)
				}
			}
		})
	}
}

func TestChannelSendClaudeLockedIdentity(t *testing.T) {
	w := newCSWorld(t)
	os.WriteFile(w.stub+"/agent-list.json", []byte(`{"result":{"agents":[{"agent":"claude","agent_session":{"value":"ses-1"},"pane_id":"wC:p4"}]}}`), 0o644)
	// The first status read still sees the resolved session. Further reads,
	// including at the delivery lock, see the replacement in the same pane.
	w.agent("working", nil, "ses-2")
	original, err := os.ReadFile(w.bin + "/herdr")
	if err != nil {
		t.Fatal(err)
	}
	stub := strings.Replace(string(original), `"agent get")`, `"agent get") if mkdir "$STUB_DIR/first-get" 2>/dev/null; then
	printf '%s\n' '{"result":{"agent":{"agent_status":"working","agent_session":{"value":"ses-1"}}}}'; exit 0
fi;`, 1)
	if err := warmexec.WriteFile(w.bin+"/herdr", []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	r := w.cs("claude", "ses-1", "-", "keep it in ses-1")
	r.rcIs(t, 1)
	r.has(t, "no longer hosts Claude session ses-1", "NOTHING was sent")
	if strings.Contains(w.calls(), "agent prompt") {
		t.Fatalf("prompt reached the replacement session:\n%s", w.calls())
	}
}

func TestChannelSendClaudeBusyReceiverReadsOnce(t *testing.T) {
	const message = "one retained message\nwith its exact body"
	for _, tc := range []struct {
		name string
		drop bool
		want int
	}{{"retained", false, 1}, {"accepted but dropped", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newCSWorld(t)
			if err := os.WriteFile(w.stub+"/agent-list.json", []byte(`{"result":{"agents":[{"agent":"claude","agent_session":{"value":"ses-1"},"pane_id":"wC:p4"}]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			w.agent("working", nil, "ses-1")
			w.set("HW_INVOKER_WAIT_MS", "25")
			w.set("STUB_RPC_RC", "2")
			// The stub only relays the RPC. The receiver owns admission, its queue, and what gets processed.
			var queue []string
			receiver := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
				body, err := io.ReadAll(req.Body)
				if err != nil {
					http.Error(res, err.Error(), http.StatusBadRequest)
					return
				}
				if !tc.drop {
					queue = append(queue, string(body))
				}
				res.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			w.set("CS_RECEIVER", receiver.URL)
			original, err := os.ReadFile(w.bin + "/herdr")
			if err != nil {
				t.Fatal(err)
			}
			stub := strings.Replace(string(original), `"agent prompt")`, `"agent prompt") exec curl --noproxy '*' -fsS --max-time 5 --data-binary "$4" "$CS_RECEIVER";`, 1)
			if err := warmexec.WriteFile(w.bin+"/herdr", []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
			turnEnded, processed := make(chan struct{}), make(chan []string, 1)
			go func() {
				<-turnEnded
				receiver.Close() // join the admission handler before draining the queue
				var seen []string
				for _, input := range queue {
					seen = append(seen, input)
				}
				processed <- seen
			}()
			spawns := 0
			csSettleSpawn = func(*exec.Cmd) error { spawns++; return nil }
			t.Cleanup(func() { csSettleSpawn = nil })
			r := w.cs("claude", "ses-1", "-", message)
			close(turnEnded)
			seen := <-processed
			r.rcIs(t, 5)
			r.has(t, "accepted the prompt", "receipt is not confirmed")
			r.lacks(t, "it was acted on")
			if spawns != 0 {
				t.Errorf("accepted Claude prompt started %d delivery watcher(s), want 0", spawns)
			}
			if len(seen) != tc.want || tc.want == 1 && seen[0] != message {
				t.Errorf("receiver processed %q after the turn, want %d copies of %q", seen, tc.want, message)
			}
			if calls := w.calls(); strings.Count(calls, "agent prompt wC:p4 ") != 1 || strings.Contains(calls, "wait-agent") {
				t.Fatalf("want exactly one prompt without an idle wait:\n%s", calls)
			}
		})
	}
}

func TestChannelSendLaunchOnlyPiOutboxStaysPending(t *testing.T) {
	w := newCSWorld(t)
	w.set("HOME", w.dir)
	w.set("PI_CODING_AGENT_DIR", w.dir+"/.pi/agent")
	const id = "11111111-2222-4333-8444-555555555555"
	const other = "11111111-2222-4333-8444-555555555556"
	const message = "report\nEnvelope: run:done.\nExact body"
	dir := w.dir + "/.pi/agent/sessions/lane"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC()
	meta := w.dir + "/e.meta"
	if err := os.WriteFile(w.dir+"/e.offer", []byte(fmt.Sprintf("typed_pi=true\ntyped_session=%s\ntyped_at=%d\ntyped_digest=%s\n", id, stamp.UnixMilli(), assignmentDigest(message))), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, session, text, verdict string
		at                           time.Time
	}{
		{"matching payload in another session", other, message, "held", stamp},
		{"old matching payload", id, message, "held", stamp.Add(-time.Second)},
		{"near match after send", id, message + " (edited)", "held", stamp},
		{"exact wrapped payload in stale launch session", id, `<hc from="t2 sender">` + message + `</hc>`, "held", stamp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := fmt.Sprintf(`{"type":"message","timestamp":%q,"message":{"role":"user","content":[{"type":"text","text":%q}]}}`+"\n", tc.at.Format(time.RFC3339Nano), tc.text)
			if err := os.WriteFile(dir+"/date_"+tc.session+".jsonl", []byte(line), 0o600); err != nil {
				t.Fatal(err)
			}
			tt := &t3{app: &app{getenv: os.Getenv}}
			if got, why := tt.outboxResolve(meta, "hc", "reopened-terminal"); got != tc.verdict {
				t.Fatalf("launch-only typed Pi offer: got %s, want %s (%s)", got, tc.verdict, why)
			}
			t.Logf("launch-only typed Pi offer: %s (%s)", tc.verdict, tc.name)
		})
	}
}

// OLD: the claude route read a failed `--mark` as an empty watermark ("none"), so an EARLIER send of the same bytes in the
// transcript counted as PROVEN delivery. NEW: no watermark, no send, no false receipt (the same rule as the hc route).
func TestChannelSendClaudeFailedMarkSendsNothing(t *testing.T) {
	w := newCSWorld(t)
	const sid, msg = "ses-1", "the payload"
	os.WriteFile(w.stub+"/agent-list.json", []byte(`{"result":{"agents":[{"agent":"claude","agent_session":{"value":"`+sid+`"},"pane_id":"wC:p4"}]}}`), 0o644)
	w.agent("idle", nil)
	w.set("HOME", w.dir)
	os.MkdirAll(w.dir+"/.claude/sessions", 0o755)
	os.WriteFile(w.dir+"/.claude/sessions/1.json", []byte(fmt.Sprintf(`{"sessionId":"%s","name":"n","pid":%d}`, sid, os.Getpid())), 0o644)
	os.MkdirAll(w.dir+"/.claude/projects/p", 0o755)
	os.WriteFile(w.dir+"/.claude/projects/p/"+sid+".jsonl", []byte(`{"type":"queue-operation","operation":"enqueue","content":"`+msg+`"}`+"\n"), 0o644)
	real, err := os.ReadFile("../bin/claude-delivery-receipt.py")
	if err != nil {
		t.Fatal(err)
	}
	warmexec.WriteFile(w.bin+"/claude-delivery-receipt-real.py", real, 0o755)
	warmexec.WriteFile(w.bin+"/claude-delivery-receipt.py", []byte("import os, sys\nif '--mark' in sys.argv[1:]:\n    sys.exit(1)\nsys.argv[0] = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'claude-delivery-receipt-real.py')\nexec(compile(open(sys.argv[0]).read(), sys.argv[0], 'exec'))\n"), 0o755)
	warmexec.WriteFile(w.bin+"/claude", []byte("#!/bin/bash\necho sent >> \"$STUB_DIR/claude-ran\"\necho CHANNEL_SENT\n"), 0o755)
	w.set("HW_CLAUDE_LAND_MS", "500")
	r := w.cs("claude", sid, "-", msg)
	r.rcIs(t, 1)
	r.has(t, "transcript watermark could not be taken", "NOTHING was sent")
	if _, err := os.Stat(w.stub + "/claude-ran"); err == nil {
		t.Error("the sender ran although no watermark could be taken")
	}
}

// ── pieces ──────────────────────────────────────────────────────────────────

func TestChannelSendPySplitLines(t *testing.T) {
	got := pySplitLines("a\nb\r\nc\rd\x0be\x0cf\u2028g\n")
	if strings.Join(got, "|") != "a|b|c|d|e|f|g" {
		t.Errorf("%q", got)
	}
	if len(pySplitLines("")) != 0 {
		t.Error("an empty text has no lines")
	}
}

// a proved report to a blocked pane: a screen that moves is live and takes the raw fallback; a static one proves nothing, so
// nothing is sent (no authority reads whether a prompt is outstanding).
func TestChannelSendProvedReportToABlockedPane(t *testing.T) {
	w := newCSWorld(t)
	w.agent("blocked", nil)
	run := reportWorld(t, w, "wP:p1")
	w.set("STUB_PROMPT_RC", "1")
	os.WriteFile(w.stub+"/prompt-out", []byte(`{"error":{"code":"agent_blocked"}}`+"\n"), 0o644)
	os.WriteFile(w.stub+"/rpc-call-out", []byte(`{"read":{"text":"static"}}`), 0o644)
	h := w.cs("--report", "--report-state", run, "herdr", "wP:p1", "-", "done")
	h.rcIs(t, 1)
	h.has(t, "state-witness could not prove whether raw input is safe:", "its visible screen was STATIC", "NOTHING was sent")
	if strings.Contains(w.calls(), "send-text") {
		t.Errorf("a report reached the raw pane with nothing proving it safe: %s", w.calls())
	}
	w.set("STUB_RPC_MOVING", "1")
	r := w.cs("--report", "--report-state", run, "herdr", "wP:p1", "-", "done")
	r.rcIs(t, 0)
	r.has(t, "state-witness classified wP:p1 as live rather than waiting for a person:", "falling back ONLY for this dispatch-bound unreported run to raw pane input", "proved run report submitted to wP:p1 through the blocked-pane fallback after agent_blocked.")
	if !strings.Contains(w.calls(), "pane send-text wP:p1 done\n") || !strings.Contains(w.calls(), "pane send-keys wP:p1 enter\n") {
		t.Errorf("raw input was not sent:\n%s", w.calls())
	}
}

// the send is marked in flight BEFORE herdr is asked, so a kill that lands while it runs says exit 5 (42-M04).
func TestChannelSendTheSendIsInFlightWhileHerdrIsAsked(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	w.set("STUB_PROMPT_SLEEP", "5")
	var o, e bytes.Buffer
	c := newChanSend(&o, &e, os.Getenv, strings.NewReader(""), false, false)
	got := -1
	c.exitProc = func(rc int) { got = rc }
	c.sleep = func(float64) {}
	done := make(chan int, 1)
	go func() { done <- c.runGuarded([]string{"herdr", "wF:p1", "-", "go"}) }()
	// a deadline, not an iteration count: a loaded machine slows the steps before the prompt, and a timeout is named as one
	deadline := time.Now().Add(60 * time.Second)
	for !strings.Contains(w.calls(), "agent prompt") {
		if time.Now().After(deadline) {
			t.Fatalf("herdr was never asked (no agent prompt call) within 60 s:\n%s", e.String())
		}
		sleepSeconds(0.05)
	}
	c.mu.Lock()
	state := c.sent
	c.mu.Unlock()
	if state != csInflight {
		t.Errorf("while herdr was being asked the send was marked %d, want in flight (%d)", state, csInflight)
	}
	c.onSignal("TERM")
	if got != 5 {
		t.Errorf("a kill while the send was in flight exited %d, want 5:\n%s", got, e.String())
	}
	<-done
}

// A kill that lands while the gate waits: onSignal kills the herdr-rpc child, and the waiter sees it die. The waiter
// must not report that death as its own failure — the signal path speaks for the process. The seam holds the signal
// path after it has killed the child until the waiter has had every chance to speak first (the order the parity
// test lost on a loaded machine).
func TestChannelSendTheWaiterDoesNotReportTheDeathOurOwnKillCaused(t *testing.T) {
	w := newCSWorld(t)
	w.agent("working", nil)
	warmexec.WriteFile(w.bin+"/herdr-rpc", []byte("#!/bin/bash\nexec sleep 30\n"), 0o755)
	var o, e syncBuf
	c := newChanSend(&o, &e, os.Getenv, strings.NewReader(""), false, false)
	got := -1
	var once sync.Once
	c.exitProc = func(rc int) { once.Do(func() { got = rc }) }
	c.sleep = func(float64) {}
	c.afterKill = func() {
		deadline := time.Now().Add(2 * time.Second)
		for !strings.Contains(e.String(), "could not wait on") && time.Now().Before(deadline) {
			sleepSeconds(0.01)
		}
	}
	done := make(chan int, 1)
	go func() { done <- c.runGuarded([]string{"--wait", "herdr", "wS:p1", "-", "go"}) }()
	deadline := time.Now().Add(60 * time.Second)
	for {
		c.mu.Lock()
		waiting := c.child != nil
		c.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the gate never started waiting:\n%s", e.String())
		}
		sleepSeconds(0.01)
	}
	c.onSignal("TERM")
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the run did not return after the signal")
	}
	if strings.Contains(e.String(), "could not wait on") {
		t.Errorf("the waiter reported our own kill as a wait failure:\n%s", e.String())
	}
	if !strings.Contains(e.String(), "THIS IS YOUR CALLER KILLING IT") || got != 1 {
		t.Errorf("the signal path did not speak for the run (exit %d):\n%s", got, e.String())
	}
}

// 73: each non-zero status of channel-send names its exact meaning on the banner, never the fallback of an unknown code. The
// label mutants 73-G01..G02 (core/channel_send.go, setup/tests/contract-hw/mutants-cs) turn the case of 4 and 5 into an unknown code.
func TestChannelSendExitMeanings(t *testing.T) {
	for _, c := range []struct {
		rc   int
		want string
	}{
		{4, "DELIVERED and provably in the receiver, but its TURN failed — do NOT resend"},
		{5, "ADMITTED, NOT CONFIRMED YET — the delivery settler reports if it did not land; do NOT resend"},
		{6, "RECEIVER UNUSABLE — nothing was sent, and retrying cannot succeed"},
	} {
		got := csExitMeaning(c.rc)
		if got != c.want {
			t.Errorf("channel-send exit %d lost its exact meaning; got: %q", c.rc, got)
		}
		if strings.Contains(got, "a failure, not a delivery") {
			t.Errorf("channel-send exit %d fell through to the fallback meaning: %q", c.rc, got)
		}
	}
}

// herdr-app-reopen-gaps (QA row 4, gap C): a reply sent while ask-invoker's hold was still state=undelivered was refused;
// the retry a second later worked. The hold is waited for up to HW_HC_PROOF_MS.
func TestReplyHoldWaitsForTheAskToProveDelivery(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	hold := w.stub + "/pending-reply-1"
	os.WriteFile(w.stub+"/hold-undelivered", []byte("2\n"), 0o644)
	w.set("HW_HC_PROOF_MS", "10000")
	ok := w.cs("--report", "--reply-hold", hold, "hc", "t7", "-", "x")
	if strings.Contains(ok.err+ok.out, "REFUSED") {
		t.Fatalf("a hold that turned delivered inside the bound was refused: %s", ok.out)
	}
	os.WriteFile(w.stub+"/hold-undelivered", []byte("1000\n"), 0o644)
	w.set("HW_HC_PROOF_MS", "1000")
	bad := w.cs("--report", "--reply-hold", hold, "hc", "t7", "-", "x")
	bad.rcIs(t, 1)
	bad.has(t, "--reply-hold REFUSED before delivery: holdfacts: x/pending-reply-1: state=undelivered, expected delivered. NOTHING was sent.")
	// herdr is byte-identical: refused at once, no wait
	os.WriteFile(w.stub+"/hold-undelivered", []byte("1\n"), 0o644)
	w.set("HW_HC_PROOF_MS", "60000")
	start := time.Now()
	h := w.cs("--report", "--reply-hold", hold, "herdr", "wH:p1", "-", "x")
	h.rcIs(t, 1)
	if time.Since(start) > 30*time.Second {
		t.Fatalf("a herdr hold waited: %v", time.Since(start))
	}
}

// hcClaudeReplyTranscript pins the fake terminal to a real reader of its transcript.
func (w *csWorld) hcClaudeReplyTranscript() {
	w.t.Helper()
	const sid = "11111111-2222-4333-8444-555555555555"
	w.set("HOME", w.dir)
	session := w.dir + "/.claude/projects/demo/" + sid + ".jsonl"
	receipt, err := os.ReadFile("../bin/claude-delivery-receipt.py")
	if err != nil {
		w.t.Fatal(err)
	}
	for path, body := range map[string]string{
		w.dir + "/.claude/sessions/222.json": fmt.Sprintf(`{"sessionId":%q,"cwd":%q}`, sid, w.dir),
		session:                              "",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			w.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
	if err := warmexec.WriteFile(w.bin+"/claude-delivery-receipt.py", receipt, 0o755); err != nil {
		w.t.Fatal(err)
	}
	w.set("STUB_CLAUDE_TRANSCRIPT", session)
	w.set("STUB_CLAUDE_CWD", w.dir)
}

const hcAnswerReceipt = `printf '%s\n' '{"type":"user","message":{"role":"user","content":"the answer"}}' >> "$STUB_CLAUDE_TRANSCRIPT" || exit 1`

// rc1-app-live-qa F6: an hc terminal keeps its labels, so after the answer of a delivered ask `hc get` still read
// hw_ask_state=delivered. The reply that clears the hold also labels the executor's terminal answered; a report
// without a hold, and a reply that was never delivered, leave the labels alone.
func TestReplyToAnHCTerminalMarksTheAskAnswered(t *testing.T) {
	w := newCSWorld(t)
	w.hcClaudeReplyTranscript()
	hcStub := `printf 'hc %s\n' "$*" >> "$STUB_DIR/calls"
case "$1" in
  get) n=$(cat "$STUB_DIR/hc-turn" 2>/dev/null || echo 0)
       printf '{"address":"%s","state":"live","turn":%s,"pid":222,"cwd":"%s","status":{"app":"claude-code","state":"idle"},"labels":{"hw_ask_state":"delivered"}}\n' "$2" "$n" "$STUB_CLAUDE_CWD" ;;
  send) n=$(cat "$STUB_DIR/hc-turn" 2>/dev/null || echo 0); echo $((n+1)) > "$STUB_DIR/hc-turn"; ` + hcAnswerReceipt + ` ;;
  label) ;;
esac
exit 0
`
	if err := warmexec.WriteFile(w.bin+"/hc", []byte("#!/bin/bash\n"+hcStub), 0o755); err != nil {
		t.Fatal(err)
	}
	w.set("HW_HC_PROOF_MS", "3000")
	hold := w.stub + "/pending-reply-1"
	os.WriteFile(hold, []byte("logical_id=x\n"), 0o644)
	r := w.cs("--report", "--reply-hold", hold, "hc", "t7", "-", "the answer")
	r.rcIs(t, 0)
	if !strings.Contains(w.calls(), "hc label t7 hw_ask_state=answered\n") {
		t.Errorf("the answer was delivered but the ask was not marked answered; calls:\n%s", w.calls())
	}
	// no hold, no label: a plain report to an hc terminal is not an answer
	os.WriteFile(w.stub+"/calls", nil, 0o644)
	r = w.cs("--report", "hc", "t7", "-", "a report")
	r.rcIs(t, 0)
	if strings.Contains(w.calls(), "hc label") {
		t.Errorf("a report with no reply hold labelled the terminal; calls:\n%s", w.calls())
	}
	// A counter moves but no new receipt arrives: the earlier identical receipt does not count.
	os.WriteFile(w.stub+"/calls", nil, 0o644)
	warmexec.WriteFile(w.bin+"/hc", []byte("#!/bin/bash\n"+strings.Replace(hcStub, hcAnswerReceipt, `:`, 1)), 0o755)
	w.set("HW_HC_LAND_MS", "0")
	w.set("HW_HC_PROOF_MS", "300")
	os.WriteFile(hold, []byte("logical_id=x\n"), 0o644)
	r = w.cs("--report", "--reply-hold", hold, "hc", "t7", "-", "the answer")
	r.rcIs(t, 5)
	if strings.Contains(w.calls(), "hc label") {
		t.Errorf("an unconfirmed delivery marked the ask answered; calls:\n%s", w.calls())
	}
}

// OLD: a report to an hc brainer that is MID-TURN was proven only by the terminal's counters (status, turn, hw_turns), which cannot
// move until that turn ends — so channel-send said exit 5 after 15 s for a message that claude had already queued (done-invoker
// then left the executor without a legal end of turn: t71 and t6x, 2026-11-13). NEW: the receiver's own transcript is asked first
// (claude writes a queue-operation record at once), with the watermark that keeps an earlier send of the same bytes from counting.
func TestHCDeliveryIsProvenFromTheReceiversTranscriptWhileItsTurnRuns(t *testing.T) {
	const sid = "11111111-2222-4333-8444-555555555555"
	const msg = "REPORT mid long turn"
	for _, tc := range []struct {
		name, acct string // the account folder under HOME that holds the session and its transcript
		enqueue    bool   // whether claude writes the queue record on the send
		idle       bool   // the receiver is IDLE: claude records the message as a user record (a pasted prompt), never a queue record
		session    bool   // whether a sessions/<pid>.json names this terminal's claude
		old        bool   // an EARLIER send of the same bytes is already in the transcript
		rc         int
		note       string
		badMark    bool // the watermark could not be taken (--mark fails)
	}{
		{"default account", ".claude", true, false, true, false, 0, "delivery PROVEN in receiver session " + sid, false},
		{"a personal account", ".claude-personal", true, false, true, false, 0, "delivery PROVEN in receiver session " + sid, false},
		{"an earlier send of the same bytes is not a receipt", ".claude", false, false, true, true, 5, "NOT CONFIRMED YET", false},
		{"claude never queued it", ".claude", false, false, true, false, 5, "NOT CONFIRMED YET", false},
		{"not a claude session: the counters decide, as they did", ".claude", true, false, false, false, 5, "NOT CONFIRMED YET", false},
		{"an unreadable watermark is not an empty one: an earlier send of the same bytes must not count", ".claude", false, false, true, true, 5, "NOT CONFIRMED YET", true},
		{"an idle receiver records it as a user record, and its counters never moved", ".claude", false, true, true, false, 0, "delivery PROVEN in receiver session " + sid, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newCSWorld(t)
			w.set("HOME", w.dir)
			cwd := w.dir + "/cwd"
			os.MkdirAll(cwd, 0o755)
			tr := w.dir + "/" + tc.acct + "/projects/p/" + sid + ".jsonl"
			os.MkdirAll(filepath.Dir(tr), 0o755)
			rec := `{"type":"queue-operation","operation":"enqueue","content":"<hc from=\"t1 x\">` + msg + `</hc>"}` + "\n"
			os.WriteFile(tr, []byte(`{"type":"user"}`+"\n"), 0o644)
			if tc.old {
				os.WriteFile(tr, []byte(rec), 0o644)
			}
			if tc.session {
				os.MkdirAll(w.dir+"/"+tc.acct+"/sessions", 0o755)
				os.WriteFile(w.dir+"/"+tc.acct+"/sessions/222.json", []byte(`{"pid":222,"sessionId":"`+sid+`","cwd":"`+cwd+`"}`), 0o644)
			}
			receipt, err := os.ReadFile("../bin/claude-delivery-receipt.py")
			if err != nil {
				t.Fatal(err)
			}
			if tc.badMark { // the real script on every call but --mark, which fails
				warmexec.WriteFile(w.bin+"/claude-delivery-receipt-real.py", receipt, 0o755)
				receipt = []byte("import os, sys\nif '--mark' in sys.argv[1:]:\n    sys.exit(1)\nsys.argv[0] = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'claude-delivery-receipt-real.py')\nexec(compile(open(sys.argv[0]).read(), sys.argv[0], 'exec'))\n")
			}
			warmexec.WriteFile(w.bin+"/claude-delivery-receipt.py", receipt, 0o755)
			enq := ":"
			if tc.enqueue {
				enq = `printf '%s\n' '` + strings.TrimSuffix(rec, "\n") + `' >> '` + tr + `'`
			}
			state := "working"
			if tc.idle { // MEASURED in brain-setup's transcript: a report to an idle brainer is {"type":"user","message":{"content":"\n\n<pasted_content id=..>\n<payload>…"}}
				state = "idle"
				user := `{"type":"user","message":{"role":"user","content":"\n\n<pasted_content id=\"ab12\">\n` + msg + `\n</pasted_content>"}}`
				enq = `printf '%s\n' '` + user + `' >> '` + tr + `'`
			}
			// the receiver's counters never move: only the transcript can say
			warmexec.WriteFile(w.bin+"/hc", []byte(`#!/bin/bash
case "$1" in
  get) printf '{"address":"%s","state":"live","pid":111,"cwd":"`+cwd+`","foreground":{"pid":222},"turn":5,"status":{"app":"claude-code","state":"`+state+`"},"labels":{}}\n' "$2" ;;
  send) `+enq+` ;;
esac
exit 0
`), 0o755)
			w.set("HW_HC_PROOF_MS", "400")
			w.set("HW_HC_LAND_MS", "1500")
			r := w.cs("--report", "hc", "t7", "-", msg)
			r.rcIs(t, tc.rc)
			r.has(t, tc.note)
			if tc.rc == 0 && !tc.idle {
				r.has(t, "was MID-TURN when this was sent") // the receiver was working: the caller is told where it landed
			}
		})
	}
}

// R10: a --reply-hold after an earlier prompt retired the hold is delivered as a plain report; a missing hold with
// no HOLD-RETIRED record (a wrong path) still refuses.
func TestReplyHoldAfterRetirementDelivers(t *testing.T) {
	w := newCSWorld(t)
	w.agent("idle", nil)
	w.set("STUB_HOLD_ERR", "holdfacts: no such hold file") // what the real holdfacts says about a missing file
	hold := w.stub + "/pending-reply-1"
	miss := w.cs("--report", "--reply-hold", hold, "--id", "lid-9", "hc", "t7", "-", "x")
	miss.rcIs(t, 1)
	miss.has(t, "--reply-hold REFUSED before delivery")
	os.WriteFile(w.stub+"/transcript.log", []byte("2026-11-17T00:00:00Z  HOLD-RETIRED  envelope=other\n    | x\n"), 0o644)
	wrong := w.cs("--report", "--reply-hold", hold, "--id", "lid-9", "hc", "t7", "-", "x")
	wrong.rcIs(t, 1) // a record for another logical id is no record
	os.WriteFile(w.stub+"/transcript.log", []byte("2026-11-17T00:00:00Z  HOLD-RETIRED  envelope=lid-9\n    | x\n"), 0o644)
	w.set("HW_HC_PROOF_MS", "3000")
	r := w.cs("--report", "--reply-hold", hold, "--id", "lid-9", "hc", "t7", "-", "x")
	if strings.Contains(r.err+r.out, "REFUSED") {
		t.Fatalf("a hold retired as answered refused the reply: %s%s", r.out, r.err)
	}
	r.has(t, "was already retired as answered")
}

// OLD: `channel-send claude t19s` (the hc terminal of brain-setup) was refused with "is not in a herdr pane … use the herdr
// route", a route brainers in hc terminals do not have. NEW: a claude target that is live in an hc
// terminal — named by address, name or session id — is delivered through the hc route, and one that is in none says which form works.
func TestChannelSendClaudeTargetInAnHCTerminalIsRoutedThroughHC(t *testing.T) {
	const sid = "11111111-2222-4333-8444-555555555555"
	hcStub := `printf 'hc %s\n' "$*" >> "$STUB_DIR/calls"
rec() { printf '{"address":"%s","name":"%s","state":"live","pid":%s,"cwd":"%s","turn":%s,"status":{"app":"%s","state":"idle"}}\n' "$1" "$2" "$3" "$STUB_CWD" "$(cat "$STUB_DIR/hc-turn" 2>/dev/null || echo 0)" "$4"; }
case "$1" in
  get) case "$2" in
         t7|brain-setup) rec t7 brain-setup "$STUB_PID" claude-code ;;
         t8|plain-shell) rec t8 plain-shell 1 zsh ;;
         *) echo '{"error":{"kind":"not_found"}}'; exit 3 ;;
       esac ;;
  ls) echo '{"terminals":[{"address":"t8","agent":"zsh","name":"plain-shell","state":"live"},{"address":"t7","agent":"claude-code","name":"brain-setup","state":"live"}]}' ;;
  send) n=$(cat "$STUB_DIR/hc-turn" 2>/dev/null || echo 0); echo $((n+1)) > "$STUB_DIR/hc-turn" ;;
esac
exit 0
`
	w := newCSWorld(t)
	if err := warmexec.WriteFile(w.bin+"/hc", []byte("#!/bin/bash\n"+hcStub), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := w.dir + "/cwd"
	os.MkdirAll(cwd, 0o755)
	os.MkdirAll(w.dir+"/.claude/sessions", 0o755)
	pid := os.Getpid()
	os.WriteFile(fmt.Sprintf("%s/.claude/sessions/%d.json", w.dir, pid), []byte(fmt.Sprintf(`{"sessionId":"%s","cwd":"%s","pid":%d}`, sid, cwd, pid)), 0o644)
	w.set("HOME", w.dir)
	w.set("STUB_CWD", cwd)
	w.set("STUB_PID", fmt.Sprint(pid))
	w.set("HW_HC_PROOF_MS", "3000")
	for _, target := range []string{"brain-setup", "t7", sid} {
		os.WriteFile(w.stub+"/calls", nil, 0o644)
		os.Remove(w.stub + "/hc-turn")
		r := w.cs("claude", target, "-", "the message")
		r.rcIs(t, 0)
		r.has(t, "routed via hc terminal t7 (brain-setup)")
		if !strings.Contains(w.calls(), "hc send -- t7 the message\n") {
			t.Errorf("%s: the message did not go through hc send; calls:\n%s", target, w.calls())
		}
	}
	// The Herdr pane wins over a same-name HC terminal; its busy brainer uses the pane prompt.
	os.WriteFile(w.stub+"/agent-list.json", []byte(`{"result":{"agents":[{"agent":"claude","agent_session":{"value":"brain-setup"},"pane_id":"wC:p4"}]}}`), 0o644)
	os.WriteFile(w.stub+"/calls", nil, 0o644)
	w.agent("working", nil, "brain-setup")
	w.set("STUB_RPC_RC", "2")
	w.set("HW_INVOKER_WAIT_MS", "5000")
	pr := w.cs("claude", "brain-setup", "-", "the message")
	pr.rcIs(t, 5)
	pr.has(t, "Herdr accepted the prompt", "receipt is not confirmed")
	if calls := w.calls(); !strings.Contains(calls, "agent prompt wC:p4 the message\n") || strings.Contains(calls, "hc send") {
		t.Errorf("the Herdr pane did not take precedence over HC; calls:\n%s", calls)
	}
	os.Remove(w.stub + "/agent-list.json")
	w.set("STUB_RPC_RC", "0")
	w.set("HW_INVOKER_WAIT_MS", "")
	// a terminal that is not running claude is not a claude target, and a name nothing holds names the working form
	for _, target := range []string{"plain-shell", "nobody"} {
		os.WriteFile(w.stub+"/calls", nil, 0o644)
		r := w.cs("claude", target, "-", "the message")
		r.rcIs(t, 1)
		r.has(t, "is live but is not in a herdr pane, and no live hc terminal holds it either", "`channel-send hc <terminal-name> - <message>`", "`hc ls`")
		if strings.Contains(w.calls(), "hc send") {
			t.Errorf("%s: something was sent to a target that is no claude terminal; calls:\n%s", target, w.calls())
		}
	}
}

// OLD: the claude->hc reroute happened inside routeClaude, after --reply-hold had been checked against vendor "claude", so
// `channel-send --report --reply-hold <hold> claude <hc terminal>` was refused (holdfacts: "unknown route") although the same answer
// sent with `hc <terminal>` is delivered and clears its ask. NEW: the target is normalised to hc before the hold is read, so every
// flag the hc route takes works on it.
func TestChannelSendClaudeTargetInAnHCTerminalTakesReplyHold(t *testing.T) {
	w := newCSWorld(t)
	w.hcClaudeReplyTranscript()
	hcStub := `printf 'hc %s\n' "$*" >> "$STUB_DIR/calls"
n() { cat "$STUB_DIR/hc-turn" 2>/dev/null || echo 0; }
case "$1" in
  ls) echo '{"terminals":[{"address":"t7","agent":"claude-code","name":"","state":"live"}]}' ;;
  get) case "$2" in t7) printf '{"address":"t7","state":"live","turn":%s,"pid":222,"cwd":"%s","status":{"app":"claude-code","state":"idle"},"labels":{"hw_ask_state":"delivered"}}\n' "$(n)" "$STUB_CLAUDE_CWD" ;; *) exit 3 ;; esac ;;
  send) echo $(( $(n)+1 )) > "$STUB_DIR/hc-turn"; ` + hcAnswerReceipt + ` ;;
  label) ;;
esac
exit 0
`
	warmexec.WriteFile(w.bin+"/hc", []byte("#!/bin/bash\n"+hcStub), 0o755)
	// the holdfacts stub refuses a hold whose route is not hc, as bin/holdfacts does for any route it does not know
	warmexec.WriteFile(w.bin+"/holdfacts", []byte(`#!/bin/bash
printf 'holdfacts %s\n' "$*" >> "$STUB_DIR/calls"
case "$*" in *"--route hc"*) exit 0 ;; esac
echo "holdfacts: unknown route"; exit 1
`), 0o755)
	w.set("HW_HC_PROOF_MS", "3000")
	hold := w.stub + "/pending-reply-1"
	os.WriteFile(hold, []byte("logical_id=x\n"), 0o644)
	r := w.cs("--report", "--reply-hold", hold, "claude", "t7", "-", "the answer")
	r.rcIs(t, 0)
	r.has(t, "routed via hc terminal t7 (unnamed)") // R4: the unnamed fallback
	if !strings.Contains(w.calls(), "hc label t7 hw_ask_state=answered\n") {
		t.Errorf("the answer went through the reroute but the ask was not marked answered; calls:\n%s", w.calls())
	}
	// R4: an hc ls that fails leaves the refusal as it was, naming the working form
	warmexec.WriteFile(w.bin+"/hc", []byte("#!/bin/bash\nexit 1\n"), 0o755)
	f := w.cs("claude", "t7", "-", "the answer")
	f.rcIs(t, 1)
	f.has(t, "is live but is not in a herdr pane", "`channel-send hc <terminal-name> - <message>`")
}

// claudeRouteWorld is a claude receiver whose transcript holds `landed` (or nothing) and whose sender stub is `claudeBody`.
func claudeRouteWorld(t *testing.T, claudeBody string, landed bool) *csWorld {
	t.Helper()
	w := newCSWorld(t)
	const sid, msg = "ses-1", "the payload"
	os.WriteFile(w.stub+"/agent-list.json", []byte(`{"result":{"agents":[{"agent":"claude","agent_session":{"value":"`+sid+`"},"pane_id":"wC:p4"}]}}`), 0o644)
	w.agent("idle", nil)
	w.set("HOME", w.dir)
	os.MkdirAll(w.dir+"/.claude/sessions", 0o755)
	os.WriteFile(w.dir+"/.claude/sessions/1.json", []byte(fmt.Sprintf(`{"sessionId":"%s","name":"n","pid":%d}`, sid, os.Getpid())), 0o644)
	os.MkdirAll(w.dir+"/.claude/projects/p", 0o755)
	tr := w.dir + "/.claude/projects/p/" + sid + ".jsonl"
	os.WriteFile(tr, []byte(`{"type":"user"}`+"\n"), 0o644)
	if landed { // the sender stub appends the record after the watermark was taken
		claudeBody = `printf '%s\n' '{"type":"queue-operation","operation":"enqueue","content":"` + msg + `"}' >> "$HOME/.claude/projects/p/` + sid + `.jsonl"` + "\n" + claudeBody
	}
	script := "#!/bin/bash\n" + claudeBody + "\n"
	if strings.HasPrefix(claudeBody, "#!") { // a whole script of its own (a bad interpreter: the sender cannot start)
		script = claudeBody
	}
	warmexec.WriteFile(w.bin+"/claude", []byte(script), 0o755)
	real, err := os.ReadFile("../bin/claude-delivery-receipt.py")
	if err != nil {
		t.Fatal(err)
	}
	warmexec.WriteFile(w.bin+"/claude-delivery-receipt.py", real, 0o755)
	w.set("HW_CLAUDE_LAND_MS", "500")
	return w
}

// OLD: a `claude -p` that died (or said anything but CHANNEL_SENT) was exit 1, "NOTHING was sent, retry is free", without asking
// the receiver's transcript: a message that landed was reported lost and a blind retry sent it twice. NEW: only CHANNEL_FAILED is
// "not sent"; every other outcome is judged by the transcript (0 if the bytes are there, 5 if not).
func TestChannelSendClaudeSenderFailureIsJudgedByTheTranscript(t *testing.T) {
	for _, c := range []struct {
		name, body string
		landed     bool
		rc         int
		say        string
	}{
		{"died after sending", "exit 1", true, 0, "delivery PROVEN"},
		{"died, nothing there", "exit 1", false, 5, "This is exit 5"},
		{"garbled output after sending", "echo what", true, 0, "delivery PROVEN"},
		{"garbled output, nothing there", "echo what", false, 5, "This is exit 5"},
		{"said it failed", "echo CHANNEL_FAILED", false, 1, "Nothing was delivered."},
		// a sender that cannot even start sent nothing: not "in flight", exit 1 (hw next must not book it as dispatched)
		{"cannot start", "#!/nonexistent/interpreter-for-the-sender\n", false, 1, "could not be started"},
	} {
		r := claudeRouteWorld(t, c.body, c.landed).cs("claude", "ses-1", "-", "the payload")
		r.rcIs(t, c.rc)
		r.has(t, c.say)
		_ = c.name
	}
}

// OLD: the claude route never marked the send in flight, so a SIGTERM during `claude -p` said "NOTHING WAS SENT" (exit 1) while the
// message may still land. NEW: exit 5, as on the herdr route.
func TestChannelSendClaudeSendIsInFlightWhileTheSenderRuns(t *testing.T) {
	w := claudeRouteWorld(t, "touch \"$STUB_DIR/claude-ran\"; sleep 5; echo CHANNEL_SENT", false)
	var o, e bytes.Buffer
	c := newChanSend(&o, &e, os.Getenv, strings.NewReader(""), false, false)
	got := -1
	c.exitProc = func(rc int) { got = rc }
	c.sleep = func(float64) {}
	done := make(chan int, 1)
	go func() { done <- c.runGuarded([]string{"claude", "ses-1", "-", "the payload"}) }()
	deadline := time.Now().Add(60 * time.Second)
	for !isFile(w.stub + "/claude-ran") {
		if time.Now().After(deadline) {
			t.Fatalf("the sender was never started within 60 s:\n%s", e.String())
		}
		sleepSeconds(0.05)
	}
	c.onSignal("TERM")
	if got != 5 {
		t.Errorf("a kill while claude -p was sending exited %d, want 5:\n%s%s", got, o.String(), e.String())
	}
	<-done
}

// OLD: the send was marked in flight only after the sender had started, so a SIGTERM that landed in between said "NOTHING WAS SENT"
// (exit 1) while the sender, already started, could still deliver: a retry sent it twice. NEW: marked before the child exists, under the
// lock the signal handler reads it by, so such a signal is exit 5. A sender that cannot start is still exit 1 (the "cannot start" case above).
func TestChannelSendClaudeSignalWhileTheSenderStartsIsInFlight(t *testing.T) {
	w := claudeRouteWorld(t, "sleep 5; echo CHANNEL_SENT", false)
	var o, e bytes.Buffer
	c := newChanSend(&o, &e, os.Getenv, strings.NewReader(""), false, false)
	got := -1
	c.exitProc = func(rc int) { got = rc }
	c.sleep = func(float64) {}
	orig := csStart
	defer func() { csStart = orig }()
	csStart = func(cmd *exec.Cmd) error {
		if strings.HasSuffix(cmd.Path, "/claude") {
			go c.onSignal("TERM") // the signal lands while the sender is being started
			time.Sleep(300 * time.Millisecond)
		}
		return orig(cmd)
	}
	_ = w
	c.runGuarded([]string{"claude", "ses-1", "-", "the payload"})
	if got != 5 {
		t.Errorf("a signal while the claude sender was starting exited %d, want 5 (in flight):\n%s%s", got, o.String(), e.String())
	}
}

// A target with no transport word is resolved the way hw resolves an executor's: a herdr pane id (it carries a colon) is herdr
// and delivers; a bare word no mux knows stays a usage refusal. OLD: both printed usage.
//
//	go test ./core/ -run TestChannelSendResolvesABareTarget -v
func TestChannelSendResolvesABareTarget(t *testing.T) {
	w := newCSWorld(t)
	r := w.cs("w1:p1", "two", "words")
	r.rcIs(t, 0)
	if !strings.Contains(w.calls(), "agent prompt w1:p1 two words\n") {
		t.Errorf("a bare herdr pane id did not deliver: %s", w.calls())
	}
	stdin := w.csIO("from a file\n", false, false, "w1:p1", "-")
	stdin.rcIs(t, 0)
	if !strings.Contains(w.calls(), "agent prompt w1:p1 from a file\n") {
		t.Errorf("a bare pane with a '-' message did not read stdin: %s", w.calls())
	}
	u := w.cs("nosuchword", "msg")
	u.rcIs(t, 1)
	if !strings.HasPrefix(u.err, "channel-send: usage: channel-send") {
		t.Errorf("an unknown bare target must still print usage: %q", u.err)
	}
}

// OLD: a plain message to a working brainer waited for its idle and was dropped. A terminal with no hw_task label reads between
// steps, so it is sent at once, on both routes' one rule.
func TestChannelSendBusyNonExecutorIsSentAtOnce(t *testing.T) {
	w := newCSWorld(t)
	w.agent("working", nil)
	w.set("STUB_RPC_RC", "2") // an idle wait would fail
	w.set("HW_INVOKER_WAIT_MS", "1000")
	r := w.cs("herdr", "brain-x", "-", "the message")
	r.rcIs(t, 0)
	r.has(t, "is not an hw executor: sending now")
	if c := w.calls(); !strings.Contains(c, "agent prompt brain-x the message") || strings.Contains(c, "wait-agent") {
		t.Errorf("not sent at once:\n%s", c)
	}
}

func TestChannelSendBlockedReceiverIsNeverTypedInto(t *testing.T) {
	w := newCSWorld(t)
	for _, tokens := range []map[string]string{nil, {"hw_task": "probe"}} {
		w.agent("blocked", tokens)
		r := w.cs("herdr", "brain-x", "-", "m")
		r.rcIs(t, 1)
		r.has(t, "brain-x is BLOCKED on a person")
	}
	if c := w.calls(); strings.Contains(c, "agent prompt") || strings.Contains(c, "send-text") || strings.Contains(c, "wait-agent") {
		t.Errorf("a blocked terminal was waited for or typed into:\n%s", c)
	}
}

// Two senders at once: both arrive, whichever holds the lock.
func TestChannelSendTwoSendersBothArrive(t *testing.T) {
	w := newCSWorld(t)
	w.agent("working", nil)
	w.set("STUB_PROMPT_SLEEP", "1")
	done := make(chan csResult, 2)
	for _, msg := range []string{"first", "second"} {
		go func() { done <- w.cs("herdr", "brain-x", "-", msg) }()
	}
	for range 2 {
		(<-done).rcIs(t, 0)
	}
	if c := w.calls(); !strings.Contains(c, "brain-x first") || !strings.Contains(c, "brain-x second") {
		t.Errorf("a message was lost:\n%s", c)
	}
}

// The hc half of the brief's case: a working brainer (no hw_task) takes `hc send` and nothing waits. A receiver hc cannot
// classify is typed into too, but a turn change is no proof of a mid-turn send: exit 5.
func TestChannelSendBusyHCBrainerIsSentWithoutWaiting(t *testing.T) {
	for _, tc := range []struct {
		name, app string
		rc        int
	}{{"claude brainer", "claude-code", 0}, {"unclassified receiver", "unknown", 5}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newCSWorld(t)
			w.set("HOME", w.dir)
			warmexec.WriteFile(w.bin+"/hc", []byte(`#!/bin/bash
printf 'hc %s\n' "$*" >> "$STUB_DIR/calls"
case "$1" in
  get) n=$(wc -l < "$STUB_DIR/turn" 2>/dev/null || echo 0); printf '{"address":"%s","name":"brain-x","state":"live","pid":111,"turn":%d,"status":{"app":"`+tc.app+`","state":"working"},"labels":{}}\n' "$2" "$n" ;;
  send) echo x >> "$STUB_DIR/turn" ;;
esac
exit 0
`), 0o755)
			w.set("HW_INVOKER_WAIT_MS", "1000")
			w.set("HW_HC_PROOF_MS", "400")
			r := w.cs("hc", "t7", "-", "the message")
			r.rcIs(t, tc.rc)
			if c := w.calls(); !strings.Contains(c, "hc send -- t7 the message") || strings.Contains(c, "hc wait") {
				t.Errorf("not sent at once:\n%s", c)
			}
		})
	}
}
