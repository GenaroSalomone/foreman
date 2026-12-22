package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"hwcore/internal/lifecycle"
	"hwcore/internal/mux"
	"hwcore/invokers"
)

const outboxCloseIncarnationEnv = "HW_OUTBOX_CLOSE_INCARNATION"

func (t *t3) flushOwned(o *lifecycle.Owner, state, key, meta, to string, by time.Time, claim *os.File) int {
	fail := func(err error) int { t.warn("owned outbox held: " + err.Error()); return 1 }
	phase, env := t3OutboxField(meta, "state"), t3OutboxField(meta, "envelope")
	inc := t3OutboxField(meta, "incarnation")
	p, task, status := t3OutboxField(meta, "project"), t3OutboxField(meta, "task"), t3OutboxField(meta, "status")
	switch phase {
	case "pending", "offering", "proven", "close-pending":
	default:
		return fail(fmt.Errorf("unknown owned report phase %q", phase))
	}
	if inc == "" || env == "" || p == "" || task == "" || (status != "done" && status != "blocked") {
		return fail(fmt.Errorf("missing owned report identity"))
	}
	receipt := key + ".close"
	if phase == "close-pending" && outboxCloseComplete(receipt) {
		t.outboxRetire(key, meta)
		return 0
	}
	setPhase := func(next string) error {
		b, err := os.ReadFile(meta)
		if err != nil {
			return err
		}
		old := []byte("\nstate=" + phase + "\n")
		if !bytes.Contains(b, old) {
			return fmt.Errorf("owned phase changed")
		}
		if err = lifecycle.Atomic(meta, bytes.Replace(b, old, []byte("\nstate="+next+"\n"), 1)); err != nil {
			return err
		}
		phase = next
		return nil
	}
	// No phase can touch report state unless the committed ruling generation
	// and the incarnation both still own it. Check again after transport.
	check := func() (bool, error) {
		current, err := o.Incarnation()
		if err != nil {
			return false, err
		}
		if current != inc || mkTaskDir(o.Run) != state {
			return false, nil
		}
		r, err := lifecycle.ReadRuling(state)
		if err != nil {
			return false, err
		}
		if r.Incarnation == inc && r.Phase == "prepared" {
			return false, fmt.Errorf("unresolved ruling preparation")
		}
		gen, err := lifecycle.Generation(state, o.Run, inc)
		return gen == env, err
	}
	unlock, err := o.Lock()
	if err != nil {
		return fail(err)
	}
	held := true
	release := func() {
		if held {
			unlock()
			held = false
		}
	}
	defer release()
	current, err := check()
	if err != nil {
		return fail(err)
	}
	if !current {
		t.outboxRetire(key, meta)
		return 0
	}
	vendor := "herdr"
	if mux.IsHCAddress(t.getenv, to) {
		vendor = "hc"
	}
	msg, err := os.ReadFile(key + ".msg")
	if err != nil {
		return fail(err)
	}
	// Older invokers could queue malformed bytes. Do not start a lossy new
	// handoff; leave already published offers to exact receipt verification.
	if phase == "pending" && !utf8.Valid(msg) {
		return fail(fmt.Errorf("pending report is not valid UTF-8; nothing sent"))
	}
	if phase == "pending" || phase == "offering" {
		retryReceipt := phase == "offering"
		if !retryReceipt {
			if vendor != "hc" {
				return fail(fmt.Errorf("owned report needs an HC Pi receipt adapter; nothing sent"))
			}
			if err = setPhase("offering"); err != nil {
				return fail(err)
			}
		}
		release()
		delivered, safeRetry := false, false
		exactReceipt := func() bool {
			offer := readPiOffer(key + ".offer")
			return !offer.typedPi && offer.received(func(text string) bool {
				// handToPi optionally surrounds the original payload with its HC sender.
				if wrapped, ok := strings.CutPrefix(text, `<hc from="`); ok {
					_, body, ok := strings.Cut(wrapped, `">`)
					unwrapped, closed := strings.CutSuffix(body, "</hc>")
					return ok && closed && unwrapped == string(msg)
				}
				return text == string(msg)
			})
		}
		if retryReceipt {
			delivered = exactReceipt() // no automatic resend on an unknown handoff
		} else {
			cmd := exec.Command(t.binDir()+"/channel-send", "--report", vendor, to, "-", string(msg))
			cmd.Env = append(os.Environ(), "HW_CORE="+o.Core, deliveryOfferEnv+"="+key+".offer", deliveryPiRequiredEnv+"=1")
			rc := exitStatus(cmd.Run())
			// An older receiver can return success from counters alone. Only
			// the receiver's causal record for this payload can advance settlement.
			delivered = exactReceipt()
			safeRetry = rc == 7 // blocked dialog or unavailable adapter; nothing was sent
		}
		unlock, err = o.Lock()
		if err != nil {
			return fail(err)
		}
		held = true
		if delivered {
			if err = setPhase("proven"); err != nil {
				return fail(err)
			}
		} else if safeRetry {
			if err = setPhase("pending"); err != nil {
				return fail(err)
			}
			return fail(fmt.Errorf("Pi receipt transport is temporarily unavailable; nothing sent"))
		} else {
			return fail(fmt.Errorf("exact Pi receiver receipt is absent; not redelivered"))
		}
		current, err = check()
		if err != nil {
			return fail(err)
		}
		if !current {
			t.outboxRetire(key, meta)
			return 0
		}
	}
	if phase == "proven" {
		if run, seq, approval, eligible := t.outboxAssignmentReport(state, meta, p, status); eligible {
			// A reservation event is downstream of exact Pi proof, never a
			// substitute for it. If the write fails, retry from proven.
			if err := invokers.ConfirmAssignmentReport(t.c.brain, p, run, seq, env, approval); err != nil {
				return fail(err)
			}
		}
		turn := "envelope=" + env + "\n"
		if v := t3OutboxField(meta, "pi_report_turn"); v != "" {
			turn += "pi_report_turn=" + v + "\n"
		}
		if err = t.outboxSettleLocal(state, status, env, p, task, turn, meta); err != nil {
			return fail(err)
		}
		// Replay after a crash between audit append and phase commit is keyed
		// to the exact envelope header, never to user text in the report body.
		audit := o.Run + "/transcript.log"
		if !outboxAudited(state, env) {
			t.transcriptAppend(state, "REPORT", env, string(msg))
			if !outboxAudited(state, env) {
				return fail(fmt.Errorf("could not confirm report audit"))
			}
		}
		for _, path := range []string{audit, state + "/done", state} {
			f, err := os.Open(path)
			if err != nil {
				return fail(err)
			}
			err = f.Sync()
			f.Close()
			if err != nil {
				return fail(err)
			}
		}
		if vendor == "hc" {
			t.hcMarkDelivered(p, task, to)
		}
		if status == "blocked" || t.outboxKeepsPane(state, status, p, task) {
			t.outboxRetire(key, meta)
			return 0
		}
		if err = setPhase("close-pending"); err != nil {
			return fail(err)
		}
	}
	release()
	settled, err := t.outboxClose(state, receipt, status, p, task, by, claim, o, inc)
	if err != nil {
		return fail(err)
	}
	if settled {
		t.outboxRetire(key, meta)
	}
	return 0
}
