package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// queueWorld is a channel-send world whose herdr names a claude executor of an hw run in the given state, and the stop-hook world
// that owns that run's directory: what `channel-send --queue` writes, the executor's own hooks read.
func queueWorld(t *testing.T, status string) (*csWorld, *shWorld) {
	t.Helper()
	cw, sw := newCSWorld(t), newShWorld(t)
	queueAgent(cw, status, sw.work)
	return cw, sw
}

func queueAgent(cw *csWorld, status, cwd string) { queueVendor(cw, "claude-code", status, cwd) } // what hc and herdr both publish for claude

func queueVendor(cw *csWorld, vendor, status, cwd string) {
	b, _ := json.Marshal(map[string]any{"result": map[string]any{"agent": map[string]any{
		"agent_status": status, "agent": vendor, "cwd": cwd,
		"tokens": map[string]string{"hw_task": "probe", "hw_run": "run"}}}})
	os.WriteFile(cw.stub+"/agent-get.json", b, 0o644)
}

func (w *shWorld) postToolOut() string {
	return w.run(w.execEnv(nil), stopEvent(w.work, "", map[string]any{"hook_event_name": "PostToolUse"}), "post-tool")
}

func (w *shWorld) turnEndOut() string { return w.run(w.execEnv(nil), stopEvent(w.work, "x", nil)) }

// A message queued to a working executor returns at once and says so; PostToolUse never hands it over (that is mid-turn); the
// turn end hands it over once, and neither a second turn end nor a later tool call finds it again.
func TestChannelSendQueueIsDeliveredAtTheTurnEndOnlyAndOnce(t *testing.T) {
	cw, sw := queueWorld(t, "working")
	t0 := time.Now()
	r := cw.cs("--queue", "herdr", "wT:p1", "-", "constraint: keep the diff small")
	r.rcIs(t, 0)
	r.has(t, "QUEUED, NOT DELIVERED YET", "never mid-turn", sw.state+"/pending-ruling.1", "ruling-delivered.1")
	if d := time.Since(t0); d > 2*time.Second {
		t.Errorf("a queued send took %s", d)
	}
	for _, c := range []string{"agent prompt", "pane send-text", "wait-agent"} {
		if strings.Contains(cw.calls(), c) {
			t.Errorf("a queued send touched the receiver (%q):\n%s", c, cw.calls())
		}
	}
	if got := sw.file("pending-ruling.1"); !strings.HasPrefix(got, t3QueuedMark+"\nconstraint: keep the diff small") {
		t.Fatalf("the queue file is not the marked message: %q", got)
	}

	// mid-turn: a tool call finishes, the message is NOT handed over; a ruling queued behind it IS
	if out := sw.postToolOut(); out != "" {
		t.Fatalf("PostToolUse handed a queued message over mid-turn: %q", out)
	}
	os.WriteFile(sw.state+"/pending-ruling.2", []byte("a ruling\n"), 0o644)
	out := sw.postToolOut()
	if !strings.Contains(out, "a ruling") || strings.Contains(out, "keep the diff small") {
		t.Fatalf("PostToolUse must deliver the ruling and only the ruling: %q", out)
	}
	if sw.file("pending-ruling.1") == "<absent>" {
		t.Fatal("PostToolUse consumed the queued message")
	}

	// the turn end: once
	out = sw.turnEndOut()
	if !strings.Contains(out, "keep the diff small") || !strings.Contains(out, `"decision":"block"`) {
		t.Fatalf("the turn end did not hand the queued message over: %q", out)
	}
	if got := sw.file("ruling-delivered.1"); !strings.Contains(got, "via=turn-end") {
		t.Errorf("no delivery record: %q", got)
	}
	if out := sw.turnEndOut(); strings.Contains(out, "keep the diff small") {
		t.Errorf("a second turn end delivered the message again: %q", out)
	}
	if out := sw.postToolOut(); out != "" {
		t.Errorf("a later tool call delivered something: %q", out)
	}
}

// A target that is not working has no gate to wait for: --queue sends as usual and leaves nothing in a queue.
func TestChannelSendQueueToAnIdleTargetSendsNow(t *testing.T) {
	cw, sw := queueWorld(t, "idle")
	r := cw.cs("--queue", "herdr", "wT:p1", "-", "hello")
	r.has(t, "not a working executor", "sending now")
	if _, err := os.Stat(sw.state + "/pending-ruling.1"); err == nil {
		t.Error("an idle target got a queued message")
	}
}

func TestChannelSendQueueRefusals(t *testing.T) {
	cw, sw := queueWorld(t, "working")
	cw.cs("--queue", "--ruling", "herdr", "wT:p1", "-", "x").has(t, "cannot be combined")
	cw.cs("--queue", "claude", "wT:p1", "-", "x").has(t, "herdr or hc")
	// pi is steered mid-call, so its queue is not a turn end
	queueVendor(cw, "pi", "working", sw.work)
	cw.cs("--queue", "herdr", "wT:p1", "-", "x").has(t, "serves claude executors")
	queueAgent(cw, "working", sw.work)
	// a pane that is not an hw run has no turn end to deliver into: nothing sent, nothing queued
	queueAgent(cw, "working", "/")
	r := cw.cs("--queue", "herdr", "wT:p1", "-", "x")
	r.rcIs(t, 1)
	r.has(t, "Send it without --queue")
	// a run that has reported has no turn end left: not working, so it is sent as usual and nothing is queued
	queueAgent(cw, "working", sw.work)
	os.WriteFile(sw.state+"/done", nil, 0o644)
	cw.cs("--queue", "herdr", "wT:p1", "-", "x").has(t, "not a working executor")
	if _, err := os.Stat(sw.state + "/pending-ruling.1"); err == nil {
		t.Error("a reported executor got a queued message")
	}
}
