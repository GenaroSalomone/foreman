package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"hwcore/internal/lifecycle"
)

func (t *t3) resumeOwnedPi(o *lifecycle.Owner, pane, state, seq, text string) int {
	if pane != o.Terminal {
		t.die("ruling receiver is not the provisioned Pi terminal")
	}
	term := hcDoc(pane)
	if hcStr(term, "state") != "live" || !hcRunsPi(term) {
		t.die("ruling receiver identity is unknown; no legacy fallback")
	}
	conn, err := net.DialTimeout("unix", o.Socket, time.Second)
	if err != nil {
		t.die("the provisioned Pi receiver cannot prove ruling capability; nothing sent")
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	dec := json.NewDecoder(conn)
	var hello struct {
		Version  int
		Terminal string
		Pid      int
		Run      string
	}
	fg, _ := term["foreground"].(jmap)
	if err = dec.Decode(&hello); err != nil || hello.Version != 1 || hello.Terminal != pane || hello.Run != o.Run || hello.Pid < 1 || (strconv.Itoa(hello.Pid) != bjRaw(term["pid"]) && strconv.Itoa(hello.Pid) != bjRaw(fg["pid"])) {
		t.die("Pi ruling capability did not match the current terminal; nothing sent")
	}
	t.dockerResumeTask(filepath.Dir(filepath.Dir(o.Run)))
	id, err := t.prepareOwnedRuling(o, state, seq, text)
	if err != nil {
		t.die("could not prepare the Pi ruling: " + err.Error())
	}
	var ack struct{ ID string }
	if err = json.NewEncoder(conn).Encode(struct {
		ID string `json:"id"`
	}{id}); err == nil {
		err = dec.Decode(&ack)
	}
	r, readErr := lifecycle.ReadRuling(state)
	if readErr != nil || r.ID != id || r.Phase != "admitted" {
		t.warn("ruling handoff unconfirmed; prepared intent and report evidence kept, no fallback or automatic resend")
		return 1
	}
	if err != nil || ack.ID != id {
		t.warn("receiver committed admission; model presentation is not acknowledged")
	}
	t.ok(pane + " RESUMED: Pi durably admitted ruling " + id)
	return 0
}

func (t *t3) prepareOwnedRuling(o *lifecycle.Owner, state, seq, text string) (string, error) {
	unlock, err := o.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if mkTaskDir(o.Run) != state || doneCurrentTask(o.Run) != seq {
		return "", fmt.Errorf("task changed")
	}
	inc, err := o.Incarnation()
	if err != nil {
		return "", err
	}
	msg := "RULING FROM YOUR BRAINER, answering your --blocked report. It resumes the same task. Read it before your next step, then report again without --retask.\n\n" + text
	r, err := lifecycle.ReadRuling(state)
	if err != nil {
		return "", err
	}
	if r.Phase == "prepared" && r.Incarnation == inc {
		if r.Message != msg {
			return "", fmt.Errorf("another ruling is unresolved")
		}
		return r.ID, nil // only a repeated explicit request, on the same native ID
	}
	if !isFile(state+"/blocked-waiting") || !isFile(state+"/done") {
		return "", fmt.Errorf("task is not waiting for a ruling")
	}
	before, err := lifecycle.Generation(state, o.Run, inc)
	if err != nil {
		return "", err
	}
	if doneFirstKey(state+"/blocked-waiting", "envelope") != before {
		return "", fmt.Errorf("blocked report is not scoped to this ownership")
	}
	id, err := lifecycle.ID()
	if err != nil {
		return "", err
	}
	err = lifecycle.WriteRuling(state, lifecycle.Ruling{ID: id, Incarnation: inc, Before: before, After: lifecycle.Envelope(state, o.Run) + ":i" + inc + ":a" + id, Message: msg, Phase: "prepared"})
	return id, err
}

// Called only by the receiving extension. A recovery read may finish an
// admitted intent, but it cannot turn an unsent preparation into admission.
func (t *t3) admitOwnedRuling() int {
	if len(t.args) != 2 || t.fs.readonly {
		return 1
	}
	run, id := t.args[0], t.args[1]
	o, err := lifecycle.Open(run, false)
	if err != nil || o == nil || t.getenv("HW_RUN") != filepath.Base(run) || filepath.Join(t.getenv("HW_WORKDIR"), ".hw", t.getenv("HW_RUN")) != run || t.getenv("HC_TERMINAL_ID") != o.Terminal {
		t.warn("unestablished receiver ownership or launch identity")
		return 1
	}
	term := hcDoc(o.Terminal)
	fg, _ := term["foreground"].(jmap)
	pid := strconv.Itoa(os.Getppid())
	if hcStr(term, "state") != "live" || !hcRunsPi(term) || (pid != bjRaw(term["pid"]) && pid != bjRaw(fg["pid"])) {
		t.warn("the receiving adapter process is not the positively identified Pi terminal")
		return 1
	}
	if id == "capability" {
		return 0
	}
	unlock, err := o.Lock()
	if err != nil {
		return 1
	}
	defer unlock()
	state := mkTaskDir(run)
	inc, err := o.Incarnation()
	if err != nil {
		return 1
	}
	r, err := lifecycle.ReadRuling(state)
	if err != nil || r.ID == "" || r.Incarnation != inc {
		return 1
	}
	if id != "recover" && id != r.ID {
		return 1
	}
	if r.Phase == "prepared" {
		if id == "recover" {
			return 1
		}
		r.Phase = "admitted"
		if lifecycle.WriteRuling(state, r) != nil {
			return 1
		}
	}
	// Durable generation is committed. Recovery projects only predecessor
	// markers, never a successor published after admission.
	waiting := doneFirstKey(state+"/blocked-waiting", "envelope") == r.Before
	if waiting {
		for _, name := range []string{"turns-post-report", "clock-due"} {
			if e := os.Remove(filepath.Join(run, name)); e != nil && !os.IsNotExist(e) {
				return 1
			}
		}
	}
	for _, name := range []string{"queued", "delivery-uncertain", "done", "blocked-waiting"} {
		p := filepath.Join(state, name)
		if doneFirstKey(p, "envelope") == r.Before {
			if e := os.Remove(p); e != nil && !os.IsNotExist(e) {
				return 1
			}
		}
	}
	if json.NewEncoder(t.out).Encode(r) != nil {
		return 1
	}
	return 0
}
