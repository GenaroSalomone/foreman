package main

// A hold a plain prompt answered. `channel-send --reply-hold` removes its hold itself; a prompt that arrives any other way
// (a brainer's `hc send`, a person typing) never did, and the row stayed «ask unanswered» and every later turn end stayed
// a legal wait (measured 2026-11-17). The witness that a prompt arrived is the executor's own session transcript, which
// Claude Code writes with the origin of every user row: `human` for a prompt typed or sent to the pane, `task-notification`
// for a background job's wake, `auto-continuation` for the harness's own. A turn end that a Stop hook blocks (a ruling, a
// handback) continues the SAME turn and writes no user row. The mtime of `turns` is none of these: it moves at every turn
// end, so it retired an unanswered hold after a ruling or a background wake (review of 03e5fc229, R1/R2).

import (
	"bytes"
	"encoding/json"
	"hwcore/internal/runstate"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/mux"
	"hwcore/internal/runlock"
)

// holdWitnessWindow is how much of the transcript's tail is read: a prompt after the hold is recent, and a row larger than
// the window is not read at all, which keeps the hold (the side that fails safe).
const holdWitnessWindow = 2 << 20

// humanPromptAfter reports whether the transcript holds a `human` user row stamped after `after`. The delivery settler's
// notice is no prompt: it answers nothing.
func humanPromptAfter(transcript string, after time.Time) bool {
	at, _, found := newestHumanRow(transcript, false)
	return found && at.After(after)
}

// lastPromptIsNotice: the newest human row is the delivery settler's notice, so the turn that just ended is its own.
func lastPromptIsNotice(transcript string) bool {
	_, notice, _ := newestHumanRow(transcript, true)
	return notice
}

// isSettleNotice: a user row's content is text, and that text is the settler's notice and nothing else.
func isSettleNotice(content json.RawMessage) bool {
	if !bytes.Contains(content, []byte(csSettleMark)) {
		return false
	}
	var text string
	if json.Unmarshal(content, &text) != nil {
		var parts []struct{ Type, Text string }
		if json.Unmarshal(content, &parts) != nil {
			return false
		}
		for _, p := range parts {
			if p.Type != "text" {
				return false
			}
			text += p.Text
		}
	}
	return reSettleNotice.MatchString(text)
}

func newestHumanRow(transcript string, notices bool) (at time.Time, notice, found bool) {
	f, err := os.Open(transcript)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	start := int64(0)
	if st.Size() > holdWitnessWindow {
		start = st.Size() - holdWitnessWindow
	}
	buf := make([]byte, st.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return
	}
	if start > 0 { // the first line of a tail is cut
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	lines := bytes.Split(buf, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		// the cheap filter before a parse; an older Claude Code recorded a Stop hook's block as a user row
		if !bytes.Contains(lines[i], []byte(`"type":"user"`)) || bytes.Contains(lines[i], []byte("Stop hook feedback")) {
			continue
		}
		var row struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			IsMeta    bool   `json:"isMeta"`
			Origin    struct {
				Kind string `json:"kind"`
			} `json:"origin"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(lines[i], &row) != nil || row.Type != "user" || row.IsMeta || row.Origin.Kind != "human" {
			continue
		}
		if notice = isSettleNotice(row.Message.Content); notice && !notices {
			continue
		}
		at, err = time.Parse(time.RFC3339Nano, row.Timestamp)
		if err != nil {
			continue
		}
		return at, notice, true // rows run forward in time: the newest human row decides
	}
	return
}

// retireAnsweredHolds removes a valid `pending-reply-N` hold that a human prompt followed. `payload` is the hook's input,
// which names the session's transcript. Called at the turn end and at post-tool, the first boundary of the answered turn.
func (t *t3) retireAnsweredHolds(taskDir, payload string) {
	if !t.fs.readonly && mux.Backend(t.getenv) == mux.HC {
		unlock, err := runlock.LockReply(taskDir)
		if err != nil {
			return
		}
		defer unlock()
	}
	ents, _ := os.ReadDir(taskDir)
	transcript := ""
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), "pending-reply-") {
			continue
		}
		st, err := e.Info()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if transcript == "" {
			if transcript = jqRawOr(payload, "", "transcript_path"); transcript == "" {
				return // no session transcript to witness a prompt: the hold stays
			}
		}
		file := taskDir + "/" + e.Name()
		// the cheap witness first, the validator (a python process) only when it matters
		if !humanPromptAfter(transcript, st.ModTime()) || !t.replyFactsValid(file) {
			continue
		}
		if t.fs.readonly { // a shadow run records its plan and touches nothing else
			t.fs.remove(file)
			continue
		}
		facts := map[string]string{}
		if body, err := os.ReadFile(file); err == nil {
			for _, line := range strings.Split(string(body), "\n") {
				if k, v, ok := strings.Cut(line, "="); ok {
					facts[k] = v
				}
			}
		}
		hcTarget := ""
		if facts["route"] == "hc" {
			hcTarget = facts["target"]
		}
		consumeHold(file, "HOLD-RETIRED", facts["logical_id"], "a prompt reached the pane after the hold was written: the ask or challenge is treated as answered", hcTarget)
	}
}

// csSettleHold is the specific file that the sender validated. A reused slot can even have the same facts.
type csSettleHold struct {
	Path, Facts   string
	Device, Inode uint64
	Modified      int64
}

func readSettleHold(path string) csSettleHold {
	f, err := os.Open(path)
	if err != nil {
		return csSettleHold{}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return csSettleHold{}
	}
	facts, err := io.ReadAll(f)
	if err != nil {
		return csSettleHold{}
	}
	id := st.Sys().(*syscall.Stat_t)
	return csSettleHold{path, string(facts), uint64(id.Dev), uint64(id.Ino), st.ModTime().UnixNano()}
}

// retireDeliveredReply reconciles an exact delivery receipt against the generation
// validated before sending, not whatever hold happens to occupy that slot now.
func (c *chanSend) retireDeliveredReply(hold csSettleHold, target string, ruling bool) {
	dir := filepath.Dir(hold.Path)
	unlock, err := runlock.LockReply(dir)
	if err != nil {
		return
	}
	defer unlock()
	if hold.Facts == "" || readSettleHold(hold.Path) != hold || os.Remove(hold.Path) != nil {
		return
	}
	run, envelope, route := "", "-", ""
	for _, row := range strings.Split(hold.Facts, "\n") {
		k, v, _ := strings.Cut(row, "=")
		switch k {
		case "run":
			run = v
		case "logical_id":
			envelope = v
		case "route":
			route = v
		}
	}
	kind := "ANSWER"
	if ruling {
		kind = "RULING"
	}
	csTranscriptAppend(dir, kind, envelope, c.message)
	if route != "hc" {
		return
	}
	runDir := dir
	if filepath.Base(dir) != run {
		runDir = filepath.Dir(dir)
	}
	if runstate.Current(runDir) != dir {
		return // a retask owns the terminal now
	}
	if pendingReply(dir, func(file string) bool {
		return exec.Command(c.binDir+"/holdfacts", "check", file, "--run", run, "--pane", target).Run() == nil
	}) != "" {
		return // the pane still waits for a different reply
	}
	info, ok := hcAgentGetJSON(target)
	if !ok || jqRawOr(info, "", "result", "agent", "tokens", "hw_run") != run {
		return
	}
	args := []string{"label", target, "hw_ask_state=answered"}
	if jqRawOr(info, "", "result", "agent", "tokens", "turn_state") == "ended_holding" {
		// Withdraw only the stale claim. This is not a new turn end.
		args = append(args, "hw_turn_state=", "hw_hold_kind=")
	}
	t3HCLabel(args, 10*time.Second)
}

// consumeHold is called with the reply lock held on HC. A legacy hold ends: removed, recorded in the transcript, and the hc terminal's ask label set to
// answered. The reply route (clearReplyHold) and the retirement above both end here; when the retirement lost the race to
// the reply it records nothing, and the reply records its own text. True when this call removed the file.
func consumeHold(file, kind, envelope, text, hcTarget string) bool {
	removed := os.Remove(file) == nil
	if !removed && kind == "HOLD-RETIRED" {
		return false
	}
	if envelope == "" {
		envelope = "-"
	}
	csTranscriptAppend(filepath.Dir(file), kind, envelope, text)
	if hcTarget != "" {
		hcLabelAsked(hcTarget, "answered")
	}
	return removed
}
