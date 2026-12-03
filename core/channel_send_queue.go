package main

// channel-send --queue: hand a WORKING hw executor a message without holding the caller for the idle gate (up to 540 s).
// The message is written into the executor's run directory (the ruling queue: core/t3_ruling.go) and handed over by its
// own Stop hook at its next turn end, or by its done-invoker if it reports first — the same boundary the gate waits for,
// so it never lands mid-turn, once, in order. A target that is not working has no gate to wait for: it is sent as usual.

import "fmt"

// queueToExecutor queues the message and says so; false when the target is not a working executor and the plain send applies.
func (c *chanSend) queueToExecutor() bool {
	if c.vendor != "herdr" && c.vendor != "hc" {
		c.die("--queue reaches an executor by its pane: use the herdr or hc vendor")
	}
	if c.isReport || c.isRuling || c.allowTurnEnded || c.deliveryKey != "" || c.replyHold != "" || c.required != "admitted" {
		c.die("--queue is a plain message to a working executor: it cannot be combined with --report, --ruling, --allow-turn-ended, --id, --reply-hold or --require processed")
	}
	t := &t3{app: c.a, fs: newFsx(c.getenv)}
	st := t.executorState(c.tgt)
	switch st.verdict {
	case "working", "awaiting_child":
	case "reporting":
		c.die(t3RulingRefusal(st.verdict, st.status, st.seq, c.tgt) + " Send it without --queue.")
	default:
		c.printf("channel-send: --queue: %s is %s, not a working executor, so there is no gate to wait for: sending now.\n", c.tgt, st.verdict)
		return false
	}
	if st.vendor == "pi" || st.vendor == agyVendor { // pi is steered mid-call and antigravity drains before every model call: neither is a turn end
		c.die(fmt.Sprintf("--queue serves claude executors: %s runs %q, whose queue is not drained at a turn end. NOTHING was sent; send without --queue to wait for its idle.", c.tgt, st.vendor))
	}
	if why := t3RulingScopeRefusal(c.tgt, st.cwd, st.rundir); why != "" {
		c.die(why + " Send it without --queue.")
	}
	entry, pos, code := t.queueAdd(st.rundir, t3QueuedMark+"\n"+c.message)
	switch code {
	case 0:
	case 3:
		c.die(fmt.Sprintf("%s already has %d undelivered messages queued in %s (pending-ruling.*), the cap. NOTHING was sent: it has not reached a turn end for that many; read what is queued, or wait for its idle without --queue.", c.tgt, t3RulingQueueCap, st.rundir))
	default:
		c.die("could not queue the message in " + st.rundir + ". NOTHING was sent.")
	}
	if reporting, takenBack := t.queueRaced(st.rundir, entry); reporting {
		if takenBack {
			c.die(c.tgt + " began reporting task " + st.seq + " while this was being queued, so it was taken back rather than left where nothing reads it. NOTHING was sent; it has no turn end left to deliver into.")
		}
		c.printf("channel-send: QUEUED and already claimed by %s's reporting done-invoker, which shows it to the executor before it can report.\n", c.tgt)
		return true
	}
	num := entry[len(st.rundir+"/pending-ruling."):]
	t.transcriptAppend(st.rundir, "RULING-QUEUED", "ruling:"+num+" task="+st.seq+" via=channel-send --queue", c.message)
	c.printf("channel-send: QUEUED, NOT DELIVERED YET (exit 0 means queued): %s is %s (task %s). The message waits as number %d in %s, and is handed to it at its next turn end — never mid-turn — or by its done-invoker if it reports first. See it: ls %s/pending-ruling.*; %s/ruling-delivered.%s records it once it lands.\n",
		c.tgt, st.verdict, st.seq, pos, entry, st.rundir, st.rundir, num)
	return true
}
