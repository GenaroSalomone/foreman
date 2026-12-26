package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

const dispositionPrefix = "disposition-"
const dispositionReadLimit = 750 * time.Millisecond

var dispositionTerminal = regexp.MustCompile(`^t[0-9a-z]+$`)

// A disposition is a reconciliation obligation, not authority to close. The
// idle reader supplies pane evidence; settlement only checks the recorded run
// and uses the existing assignment epoch/wake budget. Never write a run marker.
type idleDisposition struct {
	Seq, Marker, Evidence, Reason, Backend string
	Stamp                                  int64
	Visible                                bool
	PiRuntime                              string `json:",omitempty"`
}

type dispositionOwner struct{ pane, backend string }

func dispositionAuthority(g func(string) string) dispositionOwner {
	if g("HC_TERMINAL_ID") != "" {
		return dispositionOwner{assignmentAddress(g), "hc:" + hcCoreID(g)}
	}
	return dispositionOwner{assignmentAddress(g), "herdr:" + g("HERDR_SOCKET_PATH")}
}

func (o dispositionOwner) owns(i *assignmentItem) bool {
	return o.pane != "" && i != nil && i.Disposition != nil && i.Owner == o.pane && i.Disposition.Backend == o.backend
}

func (d *idleDisposition) current(dir string) bool {
	if !d.Visible || assignmentGeneration(dir) != d.Seq {
		return false
	}
	state := dispositionTaskDir(dir, d.Seq)
	if isFile(state+"/closed-ok") || isFile(state+"/reopened") {
		return false
	}
	st, err := os.Stat(filepath.Join(state, d.Marker))
	return err == nil && st.Mode().IsRegular() && st.ModTime().UnixNano() == d.Stamp && assignmentGeneration(dir) == d.Seq
}

const dispositionLegacyPi = "legacy"
const dispositionPiWithPID = "with-pid"

// This is adapter metadata, never an editor attestation. In particular, a
// missing or unreadable runtime file is not evidence of a legacy adapter.
func dispositionPiRuntime(dir string, closeFailed bool) string {
	if vendor, _ := doneReceiptLast(dir+"/receipt.jsonl", "session_vendor"); vendor != "pi" {
		return ""
	}
	var runtime struct {
		SessionID string          `json:"session_id"`
		PID       json.RawMessage `json:"pid"`
	}
	// Only the omitted field identifies the old record format. Null or a
	// malformed/invalid PID is not an observation of either format.
	b, err := os.ReadFile(dir + "/pi-runtime.json")
	if err != nil || json.Unmarshal(b, &runtime) != nil || runtime.SessionID == "" {
		return ""
	}
	var pid int
	if json.Unmarshal(runtime.PID, &pid) == nil && pid > 0 {
		return dispositionPiWithPID
	}
	if closeFailed && runtime.PID == nil {
		return dispositionLegacyPi
	}
	return ""
}

func dispositionTaskDir(dir, seq string) string {
	if seq == "1" {
		return dir
	}
	return filepath.Join(dir, "t"+seq)
}

func (d *idleDisposition) ask(id string, i *assignmentItem) string {
	message := fmt.Sprintf("%s/executor: %s in %s, run %s task generation %s, reported and still open (%s). Reconcile with the current receipt and pane. Do not close on this observation: protect pending review, human input and unconfirmed or queued delivery. Use only an authorized ruling/next or ordinary guarded hw done if verified appropriate and the worktree will be preserved; plain hw done can reap a worktree. No force or reap.", id, i.Task, i.Pane, i.Run, d.Seq, d.Evidence)
	if i.Lapsed {
		return message + " The hold expired; recheck: " + d.Reason + ". Do not renew this hold."
	}
	return message + " To keep it, use turn_close wait with '<observed evidence>: <what to recheck>' and an RFC3339 deadline within one hour. The same report gets one hold."
}

// A live record and its exact run directory must agree. Labels alone can
// outlive a re-task; only the current generation's report marker counts.
func dispositionObservation(lane, pane, cwd, status string, tokens jsonval.Jmap, app bool, owner dispositionOwner) *assignmentItem {
	if pane == "" || pane == owner.pane || hcStr(tokens, "hw_project") != lane || hcStr(tokens, "hw_invoker") != owner.pane || hcStr(tokens, "hw_role") != "" {
		return nil
	}
	if status != "idle" && status != "done" && status != "stopped" && status != "blocked" {
		return nil // includes working, retry and unreadable status
	}
	for _, k := range []string{"hw_children_running", "children_running"} {
		if v := hcStr(tokens, k); v != "" && v != "0" {
			return nil
		}
	}
	task, run := hcStr(tokens, "hw_task"), hcStr(tokens, "hw_run")
	if !assignmentID.MatchString(task) || !RunIDPattern.MatchString(run) || !filepath.IsAbs(cwd) {
		return nil
	}
	dir := t3WitnessRunDir(cwd, run)
	if dir == "" {
		return nil
	}
	if app {
		if mark, _ := doneReadTrim(dir + "/hc"); !slices.Equal(strings.Fields(mark), []string{lane, task, pane}) {
			return nil
		}
		if recorded, _ := hcRunCore(dir, ""); recorded != "" && "hc:"+recorded != owner.backend {
			return nil
		}
	} else if recorded, _ := doneReceiptLast(dir+"/receipt.jsonl", "pane"); recorded != pane {
		return nil
	}
	seq := assignmentGeneration(dir)
	if seq == "" {
		return nil
	}
	state := dispositionTaskDir(dir, seq)
	if t3ReportingLive(state+"/reporting") || isFile(state+"/reopened") || isFile(state+"/closed-ok") {
		return nil
	}
	if lease := chainingLeaseOf(dir); lease != nil && lease.live && lease.vals["task"] == seq || previewLeaseState(dir) == 0 {
		return nil
	}
	marker := "done"
	if isFile(state + "/queued") {
		marker = "queued"
	}
	st, err := os.Stat(state + "/" + marker)
	if err != nil || !st.Mode().IsRegular() || seq != assignmentGeneration(dir) {
		return nil
	}
	evidence := []string{marker}
	// blocked-closed is not proof: legacy hw done ends blocked waiting
	// before it knows whether the terminal close succeeded.
	for _, m := range []string{"blocked-waiting", "blocked-closed", "close-failed"} {
		if isFile(state + "/" + m) {
			evidence = append(evidence, m)
		}
	}
	if piInputAfterReport(state, marker) {
		evidence = append(evidence, "pi-input-after-report")
	}
	if isFile(state+"/delivery-uncertain") || doneFirstKey(state+"/done", "state") == "uncertain" {
		evidence = append(evidence, "delivery-uncertain")
	} else if hcStr(tokens, "hw_done_state") == "undelivered" || hcStr(tokens, "done_state") == "undelivered" {
		evidence = append(evidence, "delivery-unconfirmed")
	}
	post, _ := doneReadTrim(dir + "/turns-post-report")
	if fields := strings.Fields(post); len(fields) == 2 && fields[0] == seq && assignmentPositiveSeq(fields[1]) {
		evidence = append(evidence, "turns-post-report")
	}
	if len(receiptValues(dir, "review_run")) != 0 {
		evidence = append(evidence, "review_run") // dispatched, not a verdict or permission to close
	}
	d := &idleDisposition{Seq: seq, Marker: marker, Stamp: st.ModTime().UnixNano(), Evidence: strings.Join(evidence, ", "), Visible: true, Backend: owner.backend}
	if marker == "done" {
		d.PiRuntime = dispositionPiRuntime(dir, slices.Contains(evidence, "close-failed"))
	}
	return &assignmentItem{State: "open", Run: run, Dir: dir, Pane: pane, Owner: owner.pane, Task: task, Due: true, Disposition: d}
}

// Only the idle tick does discovery, and only within its verified lane/owner.
// HC listing is label-filtered; even there, get must verify the labels again.
func dispositionScan(lane string, g func(string) string, owner dispositionOwner, only string) []*assignmentItem {
	if g("HC_TERMINAL_ID") == "" {
		if g("HERDR_SOCKET_PATH") == "" {
			return nil
		}
		raw, ok := herdrOut(dispositionReadLimit, "agent", "list")
		m, valid := bjParseMap(raw, ok)
		if !valid {
			return nil
		}
		list, _ := proc.BjGet(m, "result", "agents").([]any)
		var out []*assignmentItem
		for _, row := range list {
			a, _ := row.(jsonval.Jmap)
			pane := hcStr(a, "pane_id")
			if only != "" && pane != only {
				continue
			}
			tokens, _ := a["tokens"].(jsonval.Jmap)
			if i := dispositionObservation(lane, pane, hcStr(a, "cwd"), hcStr(a, "agent_status"), tokens, false, owner); i != nil {
				out = append(out, i)
			}
		}
		return out
	}
	if !dispositionTerminal.MatchString(owner.pane) {
		return nil
	}
	panes := []string{only}
	if only == "" {
		raw, ok := hcOut(dispositionReadLimit, "ls", "--json", "--label", "hw_project="+lane, "--label", "hw_invoker="+owner.pane)
		list, listed := hcLsTerminals(raw)
		if !ok || !listed {
			return nil
		}
		panes = nil
		seen := map[string]bool{owner.pane: true}
		for _, row := range list {
			m, _ := row.(jsonval.Jmap)
			if p := hcStr(m, "address"); dispositionTerminal.MatchString(p) && !seen[p] {
				seen[p] = true
				panes = append(panes, p)
			}
		}
	}
	out := make([]*assignmentItem, len(panes))
	proc.ForEachWide(proc.WarmWidth, len(panes), func(n int) {
		p := panes[n]
		if !dispositionTerminal.MatchString(p) {
			return
		}
		raw, ok := hcOut(dispositionReadLimit, "get", p, "--json")
		m, valid := bjParseMap(raw, ok)
		if valid && hcStr(m, "address") == p && hcStr(m, "state") == "live" {
			tokens, _ := m["labels"].(jsonval.Jmap)
			status, _ := m["status"].(jsonval.Jmap)
			out[n] = dispositionObservation(lane, p, hcStr(m, "cwd"), hcStr(status, "state"), tokens, true, owner)
		}
	})
	return slices.DeleteFunc(out, func(i *assignmentItem) bool { return i == nil })
}

func dispositionKey(i *assignmentItem) string {
	return dispositionPrefix + assignmentDigest(strings.Join([]string{i.Owner, i.Disposition.Backend, i.Pane, i.Dir}, "\x00"))[:24]
}

func dispositionRefresh(brain, lane string, g func(string) string, owner dispositionOwner) error {
	seen := map[string]*assignmentItem{}
	for _, i := range dispositionScan(lane, g, owner, "") {
		seen[dispositionKey(i)] = i
	}
	return assignmentTxn(brain, lane, len(seen) != 0, func(b assignmentBook) (bool, error) {
		dirty := false
		for id, a := range b {
			old := a.Items["executor"]
			if !owner.owns(old) {
				continue
			}
			if seen[id] == nil && old.Disposition.Visible {
				// Loss of evidence is not closure. Keep the epoch and any hold
				// so a temporary failed read cannot keep asking about one report.
				old.Disposition.Visible, dirty = false, true
			}
		}
		for id, i := range seen {
			a := b[id]
			if a == nil {
				a = &assignment{Scope: "disposition", Items: map[string]*assignmentItem{}}
				b[id] = a
			}
			old := a.Items["executor"]
			if old != nil && old.Disposition == nil || a.Scope != "disposition" {
				return false, errors.New("reserved disposition ID already in use")
			}
			d := i.Disposition
			if old == nil || old.Disposition.Seq != d.Seq || old.Disposition.Marker != d.Marker || old.Disposition.Stamp != d.Stamp ||
				old.Disposition.PiRuntime == dispositionLegacyPi && d.PiRuntime == dispositionPiWithPID {
				a.Items["executor"], a.Wake, dirty = i, "", true
				a.Epoch++
			} else {
				p := old.Disposition
				if !p.Visible || p.Evidence != d.Evidence {
					p.Visible, p.Evidence, dirty = true, d.Evidence, true
				}
				// An absent or unreadable record cannot clear the block; nor
				// can an older-shaped snapshot undo observed PID metadata.
				if p.PiRuntime == "" && d.PiRuntime != "" {
					p.PiRuntime, dirty = d.PiRuntime, true
				}
			}
		}
		return dirty, nil
	})
}

// A hold must name an observed condition, not merely say "later". Verify it
// against a fresh pane/run read before persisting it under the assignment lock.
func dispositionHold(in turnCloseItem, i assignmentItem, lane string, now time.Time, g func(string) string) (time.Time, error) {
	until, err := time.Parse(time.RFC3339, in.Until)
	evidence, reason, _ := strings.Cut(in.Reason, ":")
	if in.State != "wait" || i.Disposition == nil || !i.Until.IsZero() || in.Terminal != "" || in.Run != "" || in.Lane != "" || err != nil || !until.After(now) || until.Sub(now) > time.Hour || strings.TrimSpace(reason) == "" || strings.ContainsAny(in.Reason, "\r\n") || len(in.Reason) > 300 {
		return time.Time{}, errors.New(in.ID + ": use the guarded disposition action or one bounded wait with observed evidence and a recheck reason")
	}
	for _, observed := range dispositionScan(lane, g, dispositionAuthority(g), i.Pane) {
		d, old := observed.Disposition, i.Disposition
		if old.PiRuntime == dispositionLegacyPi && d.PiRuntime == dispositionPiWithPID {
			continue // let refresh rearm this report before accepting a hold
		}
		if dispositionKey(observed) == dispositionKey(&i) && d.Seq == old.Seq && d.Marker == old.Marker && d.Stamp == old.Stamp && slices.Contains(strings.Split(d.Evidence, ", "), strings.TrimSpace(evidence)) {
			return until, nil
		}
	}
	return time.Time{}, errors.New(in.ID + ": this pane, report generation or reason was not verified; nothing held")
}
