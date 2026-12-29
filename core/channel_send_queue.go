package main

// A PLAIN MESSAGE NEVER WAITS FOR ITS RECEIVER. It ends delivered, stored where the receiver's own hook hands it over, or in
// an error: never exit 0 for a message that can still be lost. A brainer or any terminal that is not an hw executor (no
// hw_task label) reads between steps, so it is sent at once, as --report is. A claude executor mid-turn takes the ruling
// queue (core/t3_ruling.go), which its Stop hook hands over at the next turn end, or its done-invoker if it reports first.
// pi and antigravity take a message mid-run, and an executor whose turn ended on a background child would never drain a
// queue: both are sent at once. --ruling, --report, --wait and the flags that need their own proof keep the idle gate.

import (
	"fmt"
	"strconv"
)

// direct: a plain message, or --queue, which asks for what a plain message does anyway.
func (c *chanSend) direct() bool {
	return !c.isReport && !c.isRuling && !c.allowTurnEnded && c.replyHold == "" && c.deliveryKey == "" && c.required == "admitted" &&
		!c.assignmentDirect && (!c.wait || c.queue)
}

func (c *chanSend) checkQueueFlag() {
	if c.vendor != "herdr" && c.vendor != "hc" {
		c.die("--queue reaches an executor by its pane: use the herdr or hc vendor")
	}
	if c.isReport || c.isRuling || c.allowTurnEnded || c.deliveryKey != "" || c.replyHold != "" || c.required != "admitted" {
		c.die("--queue is a plain message to a working executor: it cannot be combined with --report, --ruling, --allow-turn-ended, --id, --reply-hold or --require processed")
	}
}

func csIsExecutor(info string) bool {
	return jqRawOr(info, "", "result", "agent", "tokens", "hw_task") != ""
}

// skipsGate reads the receiver once, under the delivery lock. true: send now. false: its state cannot be read, so the gate
// below says why. A blocked receiver ends here, and so does a queued message.
func (c *chanSend) skipsGate() bool {
	info, _ := c.agentGet(c.tgt)
	switch jqRawOr(info, "", "result", "agent", "agent_status") {
	case "idle", "done":
		return true
	case "blocked":
		c.die(fmt.Sprintf("%s is BLOCKED on a person (a permission, question or auth prompt). NOTHING was sent. Answer it on that terminal (or have %s answer it), then re-run this identical command.", c.tgt, c.operator()))
	case "working":
		if !csIsExecutor(info) {
			c.atOnce = true
			c.printf("channel-send: %s is mid-turn and is not an hw executor: sending now, as --report does. It reads between steps.\n", c.tgt)
			return true // # MUTATION-ANCHOR: cs-brainer-at-once
		}
		return c.queueToExecutor()
	}
	return false
}

// queueToExecutor queues the message for a claude executor mid-turn and exits 0; true when this one takes it now instead.
func (c *chanSend) queueToExecutor() bool {
	t := &t3{app: c.a, fs: newFsx(c.getenv)}
	// these two are published before the Stop hook looks for a background child, so a `working` terminal in one has one
	held := func(state string) bool { return state == "ended_holding" || state == "ended_human_boundary" }
	st := t.executorState(c.tgt)
	switch st.verdict {
	case "working":
		if held(st.turnState) {
			return true
		}
	case "reporting":
		c.die(t3RulingRefusal(st.verdict, st.status, st.seq, c.tgt) + " Send it again once it has reported.")
	default: // awaiting_child, reported, queued: no turn end is coming that would drain a queue
		return true
	}
	if st.vendor == "pi" || st.vendor == agyVendor { // steered mid-call, or drained before every model call: neither is a turn end
		c.atOnce = true
		return true
	}
	if why := t3RulingScopeRefusal(c.tgt, st.cwd, st.rundir); why != "" {
		c.die(why)
	}
	entry, pos, code := t.queueAdd(st.rundir, t3QueuedMark+"\n"+c.message)
	switch code {
	case 0:
	case 3:
		c.die(fmt.Sprintf("%s already has %d undelivered messages queued in %s (pending-ruling.*), the cap. NOTHING was sent: it has not reached a turn end for that many; read what is queued, or wait for its idle with --wait.", c.tgt, t3RulingQueueCap, st.rundir))
	default:
		c.die("could not queue the message in " + st.rundir + ". NOTHING was sent.")
	}
	if reporting, takenBack := t.queueRaced(st.rundir, entry); reporting {
		if takenBack {
			c.die(c.tgt + " began reporting task " + st.seq + " while this was being queued, so it was taken back rather than left where nothing reads it. NOTHING was sent; it has no turn end left to deliver into.")
		}
		c.printf("channel-send: QUEUED and already claimed by %s's reporting done-invoker, which shows it to the executor before it can report.\n", c.tgt)
		c.exit(0)
	}
	num := entry[len(st.rundir+"/pending-ruling."):]
	// a turn end since the first read may not have seen the entry
	if now := t.executorState(c.tgt); now.verdict != "working" || held(now.turnState) || now.endedAt != st.endedAt {
		if n, _ := strconv.ParseInt(num, 10, 64); t.queueRetract(st.rundir, n) {
			c.printf("channel-send: %s's turn ended while this was being queued, so it was taken back: sending now.\n", c.tgt)
			return true
		}
		c.printf("channel-send: DELIVERED: %s's turn ended while this was being queued, and its hook already handed it over (see %s/ruling-delivered.%s).\n", c.tgt, st.rundir, num)
		c.exit(0)
	}
	t.transcriptAppend(st.rundir, "RULING-QUEUED", "ruling:"+num+" task="+st.seq+" via=channel-send --queue", c.message)
	c.printf("channel-send: QUEUED, NOT DELIVERED YET (exit 0 means queued): %s is %s (task %s). The message waits as number %d in %s, and is handed to it at its next turn end — never mid-turn — or by its done-invoker if it reports first. See it: ls %s/pending-ruling.*; %s/ruling-delivered.%s records it once it lands.\n",
		c.tgt, st.verdict, st.seq, pos, entry, st.rundir, st.rundir, num)
	c.exit(0)
	return false
}
