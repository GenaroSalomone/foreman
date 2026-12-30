package main

// channel-send's hc route: delivery to an agent in an herdr-core terminal, with the herdr route's contract (exits 0/1/4/5).
// Measured facts it rests on (design 0b P11): `hc send --if idle` refuses a finished Claude (`done`, not `idle`), so the gate
// is foreman's; `--force` may answer a dialog, so it is never used. Delivery is proven from the receiver, never from the send.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

func (c *chanSend) agentGet(t string) (string, bool) {
	if c.vendor == "hc" {
		return hcAgentGetJSON(t)
	}
	return c.herdr().Stdout("agent", "get", t)
}

type hcState struct{ status, turn, turns, endedAt string }

func (c *chanSend) hcState(t string) (hcState, bool) {
	info, ok := c.agentGet(t)
	if !ok {
		return hcState{}, false
	}
	return hcState{
		status:  jqRawOr(info, "", "result", "agent", "agent_status"),
		turn:    jqRawOr(info, "", "result", "agent", "turn"),
		turns:   jqRawOr(info, "", "result", "agent", "tokens", "hw_turns"),
		endedAt: jqRawOr(info, "", "result", "agent", "tokens", "hw_turn_ended_at"),
	}, true
}

// hcMoved: the receiver did something after the state `before` that a delivered prompt explains.
// shortcut: a turn that was already ending when the send went in also moves turn/labels, so a mid-turn send can be
// proved by the old turn's end; the text is still typed and acted on, only WHERE it landed is unproven (the caller is told).
func hcMoved(before, now hcState) bool {
	if now.status == "working" && before.status != "working" {
		return true
	}
	return now.turn != before.turn || now.turns != before.turns || now.endedAt != before.endedAt
}

// hcSession is the claude session id of the program in terminal t, "" when it cannot be established (not claude, or no
// record): the pid `hc get` names for the terminal's foreground program (a shell the core revived and a person typed
// `claude --resume` into), else the terminal's own, looked up in every account's sessions folder.
func (c *chanSend) hcSession(t string) string { return hcSessionOf(c.getenv, t) }

// hcSessionOf is hcSession for a caller that is not channel-send (the outbox resolver).
func hcSessionOf(getenv func(string) string, t string) string {
	return hcSessionIn(getenv, hcDoc(t))
}

// hcDoc is what hc says of terminal t, nil when it cannot answer.
func hcDoc(t string) jsonval.Jmap {
	raw, ok := hcOut(hcReadTimeout, "get", t, "--json")
	m, _ := bjParseMap(raw, ok)
	return m
}

// hcSessionIn is hcSessionOf on a terminal already read.
func hcSessionIn(getenv func(string) string, m jsonval.Jmap) string {
	if m == nil || hcRunsPi(m) { // a claude a pi started in its own terminal is not the receiver: its transcript proves nothing for the pi
		return ""
	}
	home := getenv("HOME")
	dirs := claudeAccountDirs(home, getenv("CLAUDE_CONFIG_DIR"))
	fg, _ := m["foreground"].(jsonval.Jmap)
	for _, pid := range []string{bjRaw(fg["pid"]), bjRaw(m["pid"])} {
		if sid := claudeSessionOf(pid, hcStr(m, "cwd"), dirs...); sid != "" {
			return sid
		}
	}
	return ""
}

// transcriptMark (the hc and claude routes' one rule) is the watermark of the receiver's transcript before the send (claude-delivery-receipt.py --mark): "none"
// when there is no transcript yet, ok=false when the mark could not be taken (an unreadable watermark is not an empty one:
// scanning from byte 0 would let an earlier send of the same bytes count).
func (c *chanSend) transcriptMark(sid string) (string, bool) {
	cmd := exec.Command("python3", c.binDir+"/claude-delivery-receipt.py", "--mark")
	cmd.Env = append(os.Environ(), "CHANNEL_TARGET="+sid)
	var out bytes.Buffer
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return "", false
	}
	if m := bashSub(out.String()); m != "" {
		return m, true
	}
	return "none", true
}

// hcLanded asks the RECEIVER's own transcript whether the payload is in it: claude writes a prompt that arrives mid-turn as a
// queue-operation record at once, while the terminal's counters (status, turn, hw_turns) cannot move until that turn ends —
// minutes for a brainer that is working. Same witness as the claude route (bin/claude-delivery-receipt.py), whose watermark
// keeps an earlier send of the same bytes from counting.
func (c *chanSend) hcLanded(sid, since string, ms int64) (string, bool) {
	return c.hcPayloadLanded(c.message, sid, since, ms)
}

func (c *chanSend) hcPayloadLanded(payload, sid, since string, ms int64) (string, bool) {
	cmd := exec.Command("python3", c.binDir+"/claude-delivery-receipt.py")
	cmd.Env = append(os.Environ(), "CHANNEL_TARGET="+sid, "CHANNEL_MESSAGE="+payload, "CHANNEL_LAND_MS="+strconv.FormatInt(ms, 10), "CHANNEL_SINCE="+since,
		"CHANNEL_HELD_REPLY="+strconv.FormatBool(c.holdProven))
	var out bytes.Buffer
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return "", false
	}
	return bashSub(out.String()), true
}

// hcProofMS is how long an hc receiver has to prove a delivery.
func (c *chanSend) hcProofMS() int64 {
	if n, ok := csMS(c.env("HW_HC_PROOF_MS", "15000")); ok {
		return n
	}
	return 15000
}

// hcWaitIdle returns 0 at a turn boundary, 2 budget spent, 3 terminal gone, 6 blocked on a person.
func (c *chanSend) hcWaitIdle(t string, totalMS int64) int {
	return hcWaitBoundary(
		func() (string, bool) { st, ok := c.hcState(t); return st.status, ok },
		func(secs int64) int {
			return c.csChildWait(exec.Command("hc", "wait", t, "--timeout", strconv.FormatInt(secs, 10)))
		},
		func() { c.sleep(1) }, totalMS, "idle", "done", "error")
}

// hcBlockedRE is hc's own refusal to type into a permission/auth dialog (`hc send` exit 9, measured 2026-12-11).
var hcBlockedRE = regexp.MustCompile(`"kind"[[:space:]]*:[[:space:]]*"blocked"`)

func (c *chanSend) routeHC() {
	if c.deliveryKey != "" {
		c.die("hc does not expose idempotent caller-supplied delivery ids")
	}
	if c.required != "admitted" {
		c.die("hc does not expose causal processed receipt proof")
	}
	if c.tgt == "" {
		c.die("hc target terminal is empty")
	}
	if c.isRuling && !c.holdProven {
		c.rulingGate(c.tgt, c.tgt)
	}
	direct := c.direct() // a plain message never waits, so it has no budget to announce
	var waitMS int64
	budget := func() {
		waitS := c.waitBudgetFor(c.tgt)
		waitMS, _ = csMS(waitS)
		c.setBudgetText(waitS)
	}
	if !direct {
		budget()
	}
	skipWait := false
	if c.isReport {
		skipWait = true
		c.printf("channel-send: --report: not waiting for %s to be idle. A report is not a redirect — the receiver is waiting for it, and the idle gate is what deadlocks a brainer against its own executor.\n", c.tgt)
	}
	if c.isRuling && c.holdProven {
		skipWait = true
		c.printf("channel-send: --ruling: not waiting for %s to become idle because its delivered challenge is still outstanding in %s. This reply is the work it is holding for, not a redirect into work in flight.\n", c.tgt, c.replyHold)
	}
	if !c.isReport && c.allowTurnEnded {
		if st, ok := c.turnHasEnded(c.tgt); ok {
			skipWait = true
			c.printf("channel-send: --allow-turn-ended: %s is `working`, but its own Stop hook published turn_state=%s, so a turn has ENDED there. Sending now instead of waiting.\n", c.tgt, st)
		} else {
			c.printf("channel-send: --allow-turn-ended: %s publishes no ended turn_state, so the gate applies as normal.\n", c.tgt)
		}
	}
	var lockS int64
	if c.isReport || c.holdProven || direct {
		lockS = 15
		if v := c.getenv("HW_REPORT_LOCK_WAIT_S"); v != "" {
			lockS, _ = csMS(v)
		}
	} else {
		lockS = waitMS/1000 + 5
	}
	c.takeLock(lockS)
	if c.turnNotice != nil {
		c.checkTurnNoticePending()
	}
	if direct {
		if c.skipsGate() {
			skipWait = true
		} else {
			budget()
		}
	}

	if !skipWait {
		switch rc := c.hcWaitIdle(c.tgt, waitMS); rc {
		case 0:
		case 6:
			c.releaseLock()
			c.die(fmt.Sprintf("%s is BLOCKED on a person (a permission, question or auth prompt). NOTHING was sent, so nothing was lost — and `hc send --force` would type into that prompt, so this route never uses it. Answer it on that terminal (or have %s answer it), then re-run this identical command.", c.tgt, c.operator()))
		case 3:
			c.releaseLock()
			c.die(fmt.Sprintf("hc knows no live terminal %s (or `hc get` could not answer). Nothing was sent.", c.tgt))
		default:
			c.releaseLock()
			c.die(fmt.Sprintf("%s was still working after %ds, so NOTHING was sent. A prompt delivered mid-turn IS acted on — it is not dropped — but not necessarily where you meant it: it lands wherever the receiver's loop is, which may be after the work you were trying to change. This gate is what keeps that from happening silently. Nothing was lost; retry, or give it a longer budget with a matching Bash timeout: HW_INVOKER_WAIT_MS=540000 channel-send …", c.tgt, waitMS/1000))
		}
	}
	before, ok := c.hcState(c.tgt)
	if !ok {
		c.releaseLock()
		c.die(fmt.Sprintf("hc knows no live terminal %s (or `hc get` could not answer). Nothing was sent.", c.tgt))
	}
	term := hcDoc(c.tgt)
	old := readPiOffer(c.getenv(deliveryOfferEnv))
	if c.isReport && old.typedPi {
		c.releaseLock()
		c.printf("channel-send: the previous Pi typed report remains unconfirmed; nothing sent again.\n")
		c.exit(5)
	}
	if c.handToPi(term, old) {
		if c.turnNotice == nil {
			c.releaseLock()
		}
		return
	}
	if c.isReport && old.session != "" {
		c.releaseLock()
		c.printf("channel-send: the previous Pi offer is still unconfirmed and no adapter answered; kept its receipt identity, nothing typed.\n")
		c.exit(5)
	}
	// The counter snapshot alone cannot classify its receiver. A failed identity
	// read must not turn a Pi report into a legacy counter-proved send.
	app, _ := proc.BjGet(term, "status", "app").(string)
	knownNonPi := hcStr(term, "state") == "live" && !hcRunsPi(term) &&
		((app != "" && app != "unknown") || filepath.Base(hcFirstArg(term)) == "claude")
	requiresReceipt := (c.isReport || c.atOnce || c.holdProven) && !knownNonPi
	sid := ""
	if !requiresReceipt {
		sid = hcSessionIn(c.getenv, term)
	}
	since := ""
	c.settleTyped = time.Now()
	if sid == "" { // record the attempt before typing, so a dead sender's report is not typed twice
		// Launch arguments can name a conversation the live Pi has already left.
		c.recordOffer(piOffer{typedPi: requiresReceipt})
	}
	if sid != "" {
		if c.turnNotice != nil {
			// The generation key identifies earlier copies even if the question's wording changed.
			// Reconcile the whole receiver transcript before sending again after a crash.
			if _, ok := c.hcPayloadLanded(c.turnNotice.marker(), sid, "none", 1); ok {
				c.setSent(csSent)
				c.printf("channel-send: turn notice already proven in receiver session %s\n", sid)
				return
			}
		}
		var ok bool
		if since, ok = c.transcriptMark(sid); !ok {
			sid = "" // no watermark, no transcript proof; a held reply stays unconfirmed
		}
	}
	c.settleSid, c.settleMark = sid, since
	c.setSent(csInflight)
	r := proc.ExtRun(proc.ExtCall{Name: "hc", Args: []string{"send", "--", c.tgt, c.message}, Env: childEnv(), Merge: true})
	if r.RC != 0 {
		c.setSent(csNotSent)
		c.forgetOffer()
		out := bashSub(r.Out)
		if out != "" {
			c.printf("channel-send: hc send rejected delivery to %s (exit %d): %s\n", c.tgt, r.RC, out)
		}
		if r.RC == 9 && hcBlockedRE.MatchString(out) { // hc refuses to type into a dialog: nothing was sent, and it clears when a person answers
			c.exit(7)
		}
		c.die(fmt.Sprintf("hc send failed before delivery to %s. NOTHING was sent.", c.tgt))
	}
	if c.turnNotice == nil {
		c.releaseLock()
	}
	if requiresReceipt {
		c.printf("channel-send: hc typed the message to %s, but its receiver is Pi or unclassified and no receipt adapter answered: ADMITTED, NOT CONFIRMED. A turn change is not proof. Do NOT resend.\n", c.tgt)
		c.exit(5)
	}
	proofMS := c.hcProofMS()
	if sid != "" { // the receiver's transcript first: it answers in a second what the counters answer when the turn ends
		landMS := int64(3000)
		if n, ok := csMS(c.env("HW_HC_LAND_MS", "3000")); ok {
			landMS = n
		}
		if how, ok := c.hcLanded(sid, since, landMS); ok {
			c.setSent(csSent)
			if before.status == "working" {
				c.printf("channel-send: %s was MID-TURN when this was sent, so WHERE it landed was not your choice: it is queued behind the work in flight (or a new turn interleaved with it). To re-task properly use `hw next`.\n", c.tgt)
			}
			c.printf("channel-send: delivery PROVEN in receiver session %s's own transcript (%s)\n", sid, how)
			return
		}
	}
	deadline := nextEpoch()*1000 + proofMS
	for {
		now, got := c.hcState(c.tgt)
		if got && !c.holdProven && hcMoved(before, now) {
			c.setSent(csSent)
			if before.status == "working" {
				c.printf("channel-send: %s was MID-TURN when this was sent, so WHERE it landed was not your choice: either a new turn interleaved with the work in flight, or queued until that turn ended. To re-task properly use `hw next`.\n", c.tgt)
			}
			if now.status == "error" {
				c.printf("channel-send: %s took the message (its turn counter moved) but its turn ended in error. Do NOT resend.\n", c.tgt)
				c.exit(4)
			}
			return
		}
		if nextEpoch()*1000 >= deadline {
			break
		}
		c.sleep(0.5)
	}
	// ONE LAST LOOK: the counters can stay still while the payload lands (a receiver mid-/compact writes it when that ends)
	if sid != "" {
		if how, ok := c.hcLanded(sid, since, 1); ok { // MUTATION-ANCHOR: cs-hc-last-look
			c.setSent(csSent)
			c.printf("channel-send: delivery PROVEN in receiver session %s's own transcript (%s)\n", sid, how)
			return
		}
	}
	c.printf("channel-send: hc send to %s went in (exit 0), but no receiver signal proved delivery within %dms (status was %q, turn %s, hw_turns %q): ADMITTED, NOT CONFIRMED YET; %s.\n",
		c.tgt, proofMS, strings.TrimSpace(before.status), before.turn, before.turns, c.settleNote())
	c.exit(5)
}
