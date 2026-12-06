package main

import (
	"os/exec"
	"strings"
	"testing"
)

// spawned swaps csSpawn for a recorder: the detached copy is described, never started.
func spawned(t *testing.T) *[]*exec.Cmd {
	var got []*exec.Cmd
	was := csSpawn
	csSpawn = func(cmd *exec.Cmd) error { got = append(got, cmd); return nil }
	t.Cleanup(func() { csSpawn = was })
	return &got
}

func TestChannelSendBusyReceiverIsHandedToADetachedCopy(t *testing.T) {
	w := newCSWorld(t)
	got := spawned(t)
	w.agent("working", nil)
	r := w.cs("herdr", "w1:p1", "-", "the message")
	r.rcIs(t, 0)
	r.has(t, "QUEUED, NOT DELIVERED YET", "hw-send-", "OUTCOME exit=")
	if len(*got) != 1 {
		t.Fatalf("detached copies started: %d, want 1", len(*got))
	}
	cmd := (*got)[0]
	if a := strings.Join(cmd.Args[1:], "|"); a != "channel-send|--wait|herdr|w1:p1|-|the message" {
		t.Errorf("the copy runs %q; it must be the same send with --wait (no second detach) and the message as one argv word", a)
	}
	env := strings.Join(cmd.Env, "\n")
	for _, want := range []string{"HW_CS_OUTCOME=", "HW_INVOKER_WAIT_MS=540000"} {
		if !strings.Contains(env, want) {
			t.Errorf("the copy's environment lacks %s", want)
		}
	}
	if c := w.calls(); strings.Contains(c, "agent prompt") || strings.Contains(c, "wait-agent") {
		t.Errorf("the caller itself waited or sent:\n%s", c)
	}
}

func TestChannelSendOnlyAPlainSendToABusyReceiverDetaches(t *testing.T) {
	w := newCSWorld(t)
	got := spawned(t)
	for _, tc := range []struct {
		name   string
		status string
		args   []string
	}{
		{"idle receiver", "idle", []string{"herdr", "w1:p1", "-", "m"}},
		{"--wait", "working", []string{"--wait", "herdr", "w1:p1", "-", "m"}},
		{"--report", "working", []string{"--report", "herdr", "w1:p1", "-", "m"}},
		{"--allow-turn-ended", "working", []string{"--allow-turn-ended", "herdr", "w1:p1", "-", "m"}},
	} {
		w.agent(tc.status, nil)
		w.set("HW_INVOKER_WAIT_MS", "1")
		w.cs(tc.args...)
		if len(*got) != 0 {
			t.Errorf("%s: a detached copy was started; this send's caller needs the proof inline", tc.name)
		}
	}
}

func TestChannelSendTheDetachedCopyWritesItsOutcomeAndWaitsTheWholeBudget(t *testing.T) {
	w := newCSWorld(t)
	w.set("HW_CS_OUTCOME", w.dir+"/outcome")
	w.agent("working", map[string]string{"turn_state": "ended", "children_running": "1"})
	w.set("STUB_RPC_RC", "2")
	r := w.cs("--wait", "herdr", "w1:p1", "-", "m")
	r.rcIs(t, 1)
	r.lacks(t, "REFUSED AFTER A BOUNDED PROBE") // no caller timeout to protect: the probe cut is not taken
	if last := r.err[strings.LastIndex(strings.TrimRight(r.err, "\n"), "\n")+1:]; !strings.HasPrefix(last, "OUTCOME exit=1 NOT DELIVERED") {
		t.Errorf("the outcome must be the file's last line, got %q in:\n%s", last, r.err)
	}
}

// The default spawner must refuse inside a test binary: os.Executable() there is the go test binary, and a detached re-exec of it
// outlives the run (37 orphans after the first build of this feature; parity 1015 and the mutants never build newCSWorld).
func TestChannelSendDefaultSpawnerIsInertInATestBinary(t *testing.T) {
	cmd := exec.Command("true")
	if err := csSpawn(cmd); err == nil {
		t.Fatal("the default spawner started a process from inside a test binary")
	}
	if cmd.Process != nil {
		t.Error("a process was started")
	}
}
