package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"hwcore/internal/warmexec"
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
	if d := time.Since(t0); d > 15*time.Second { // it waits for nobody (the calls below prove it); 2 s was the load of a full suite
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

// A plain message needs no flag: a claude executor mid-turn gets it queued, and --wait still keeps the idle gate.
func TestChannelSendBusyClaudeExecutorIsQueued(t *testing.T) {
	cw, sw := queueWorld(t, "working")
	r := cw.cs("herdr", "wT:p1", "-", "hello")
	r.rcIs(t, 0)
	r.has(t, "QUEUED, NOT DELIVERED YET")
	if got := sw.file("pending-ruling.1"); !strings.Contains(got, "hello") {
		t.Errorf("not queued: %q", got)
	}
	cw.set("STUB_RPC_RC", "2")
	cw.set("HW_INVOKER_WAIT_MS", "1000")
	cw.cs("--wait", "herdr", "wT:p1", "-", "later").rcIs(t, 1)
	if strings.Contains(cw.calls(), "agent prompt") || sw.file("pending-ruling.2") != "<absent>" {
		t.Errorf("--wait queued or sent:\n%s", cw.calls())
	}
}

// No turn end is coming that would drain a queue (awaiting a background child, reported), or the executor takes a message
// mid-run (pi, antigravity): sent at once.
func TestChannelSendExecutorWithNoTurnEndToWaitForIsSentAtOnce(t *testing.T) {
	for _, tc := range []struct{ name, vendor, turn string }{
		{"awaiting a child", "claude-code", "ended_awaiting_child"},
		{"holding for a reply, a child running", "claude-code", "ended_holding"},
		{"at a human boundary, a child running", "claude-code", "ended_human_boundary"},
		{"pi mid-run", "pi", ""},
		{"antigravity mid-run", "antigravity", ""},
		{"idle", "claude-code", "idle"},
		{"its report queued", "claude-code", "queued"}, // the turn end of a queued report hands nothing over
	} {
		t.Run(tc.name, func(t *testing.T) {
			cw, sw := queueWorld(t, "working")
			status := "working"
			if tc.turn == "idle" {
				status = "idle"
			}
			if tc.turn == "queued" {
				rtWrite(t, sw.work+"/.hw/run/queued", "envelope=run:done\nstatus=done\n")
			}
			b, _ := json.Marshal(map[string]any{"result": map[string]any{"agent": map[string]any{"agent_status": status, "agent": tc.vendor, "cwd": sw.work,
				"tokens": map[string]string{"hw_task": "probe", "hw_run": "run", "turn_state": tc.turn, "children_running": "1 subagent"}}}})
			os.WriteFile(cw.stub+"/agent-get.json", b, 0o644)
			cw.set("STUB_RPC_RC", "2")
			cw.cs("herdr", "wT:p1", "-", "hello").rcIs(t, 0)
			if c := cw.calls(); !strings.Contains(c, "agent prompt wT:p1 hello") || strings.Contains(c, "wait-agent") {
				t.Errorf("not sent at once:\n%s", c)
			}
			if sw.file("pending-ruling.1") != "<absent>" {
				t.Error("it was queued")
			}
		})
	}
}

func TestChannelSendQueueRefusals(t *testing.T) {
	cw, sw := queueWorld(t, "working")
	cw.cs("--queue", "--ruling", "herdr", "wT:p1", "-", "x").has(t, "cannot be combined")
	cw.cs("--queue", "claude", "wT:p1", "-", "x").has(t, "herdr or hc")
	// a pane that is not an hw run has no turn end to deliver into: nothing sent, nothing queued
	queueAgent(cw, "working", "/")
	r := cw.cs("--queue", "herdr", "wT:p1", "-", "x")
	r.rcIs(t, 1)
	r.has(t, "Nothing was written")
	if sw.file("pending-ruling.1") != "<absent>" || strings.Contains(cw.calls(), "agent prompt") {
		t.Error("something was queued or sent")
	}
}

// The turn can end between the read that chose the queue and the write. The state is read again: the entry is taken back and
// sent, or, if the hook already claimed it, that is said. One delivery either way.
func TestChannelSendQueueRacedByTheTurnEnd(t *testing.T) {
	for _, claimed := range []bool{false, true} {
		cw, sw := queueWorld(t, "working")
		ended, _ := json.Marshal(map[string]any{"result": map[string]any{"agent": map[string]any{"agent_status": "working", "agent": "claude-code", "cwd": sw.work,
			"tokens": map[string]string{"hw_task": "probe", "hw_run": "run", "turn_state": "ended_unreported", "turn_ended_at": "10:00:00Z"}}}})
		os.WriteFile(cw.stub+"/ended.json", ended, 0o644)
		hook := ":"
		if claimed {
			hook = "rm -f '" + sw.state + "/pending-ruling.1'"
		}
		warmexec.WriteFile(cw.bin+"/herdr", []byte(`#!/bin/bash
printf '%s\n' "$*" >> "$STUB_DIR/calls"
[ "$1 $2" = "agent get" ] || exit 0
if [ -e '`+sw.state+`/pending-ruling.1' ]; then `+hook+`; touch "$STUB_DIR/over"; fi
if [ -e "$STUB_DIR/over" ]; then cat "$STUB_DIR/ended.json"; else cat "$STUB_DIR/agent-get.json"; fi
`), 0o755)
		r := cw.cs("herdr", "wT:p1", "-", "hello")
		r.rcIs(t, 0)
		if sent := strings.Contains(cw.calls(), "agent prompt wT:p1 hello"); sent == claimed {
			t.Errorf("claimed=%v: sent=%v\n%s%s", claimed, sent, r.err, cw.calls())
		}
		if sw.file("pending-ruling.1") != "<absent>" {
			t.Errorf("claimed=%v: the entry is still queued", claimed)
		}
		if claimed {
			r.has(t, "already handed it over")
		}
	}
}
