package main

// channel-send never makes its caller wait for a BUSY receiver. A plain message to a receiver whose herdr/hc status is `working`
// (the 12-03 case: brain-portal sat 6m20s in `HW_INVOKER_WAIT_MS=540000 channel-send hc t2k7 …`) is handed to a detached copy of
// this same command, run with --wait: the gate, the delivery and the proof are the code below it, unchanged. The caller gets exit 0
// and QUEUED at once, and the file the copy writes its streams and its last line to (OUTCOME exit=<n>). An idle receiver is sent
// to inline as ever, and so is every send whose caller branches on the proof (--report, --ruling, --reply-hold, --id,
// --allow-turn-ended, --require processed, or --wait itself, which hw next, the brief delivery and a resumed ruling pass).

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
)

// csOutcomeEnv names the outcome file in the detached copy's environment: it is how that copy knows it is detached.
const csOutcomeEnv = "HW_CS_OUTCOME"

// csDetachWaitMS is the budget the detached copy waits for the receiver's idle: the old ceiling of a call to an executor, which
// nobody is blocked on any more.
const csDetachWaitMS = 540000

// csSpawn starts the detached copy. Inside a test binary the default refuses (the send then goes on inline, as before this
// file existed): os.Executable() there is the go test binary, and re-exec'ing it detached leaves orphans that outlive the run.
// A test that wants the detached path injects its own spawner.
var csSpawn = func(cmd *exec.Cmd) error {
	if testing.Testing() {
		return errors.New("no detached copy inside a test binary")
	}
	t3Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// detachIfBusy hands a plain message to a working receiver to a detached copy; false when the send must go on inline.
func (c *chanSend) detachIfBusy() bool {
	if c.wait || c.isReport || c.isRuling || c.allowTurnEnded || c.replyHold != "" || c.deliveryKey != "" || c.required != "admitted" {
		return false
	}
	if c.vendor != "herdr" && c.vendor != "hc" && c.vendor != "claude" { // route() refuses any other: no status to read
		return false
	}
	target := c.tgt
	if c.vendor == "claude" {
		if target = c.claudePane(); target == "" {
			return false
		}
	}
	info, _ := c.agentGet(target)
	if jqRawOr(info, "", "result", "agent", "agent_status") != "working" {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	out := fmt.Sprintf("%s/hw-send-%d-%d.out", sharedLockDir(c.getenv), nextEpoch(), os.Getpid())
	f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return false
	}
	defer f.Close()
	cmd := exec.Command(exe, "channel-send", "--wait", c.vendor, c.tgt, c.endpoint, c.message)
	cmd.Stdout, cmd.Stderr = f, f
	env := childEnv() // nil: the process's own environment
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(env, csOutcomeEnv+"="+out, "HW_CORE_BIN_DIR="+c.binDir)
	if c.getenv("HW_INVOKER_WAIT_MS") == "" {
		cmd.Env = append(cmd.Env, "HW_INVOKER_WAIT_MS="+strconv.Itoa(csDetachWaitMS))
	}
	if csSpawn(cmd) != nil {
		os.Remove(out)
		return false
	}
	c.printf("channel-send: QUEUED, NOT DELIVERED YET (exit 0 means handed over, not delivered): %s is working, so a detached copy of this command waits for its idle (up to %ds) and delivers then, with the same proof as an inline send. You are not blocked and have nothing to retry. The outcome is in %s — its last line is `OUTCOME exit=<n>`: 0 delivered, 1 NOT DELIVERED, 4 delivered but its turn failed, 5 unconfirmed (see --help for the table).\n",
		target, csDetachWaitMS/1000, out)
	return true
}

// outcomeLine is the last line of the outcome file, written by the detached copy when it ends on its own.
func (c *chanSend) outcomeLine(rc int) {
	if c.getenv(csOutcomeEnv) == "" {
		return
	}
	meaning := "DELIVERED"
	if rc != 0 {
		meaning = csExitMeaning(rc)
	}
	fmt.Fprintf(c.err, "OUTCOME exit=%d %s\n", rc, meaning)
}
