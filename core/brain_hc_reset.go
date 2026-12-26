package main

// --reset, --resume and `brain relaunch` ON HERDR-CORE (herdr-app-hc-parity, item 5).
//
// An app terminal has no pane to type /exit into, so the TUI's replace-in-place does not apply. The same three
// verbs are a kill and a start: `hc kill` + `hc rm` end the brainer's terminal, and `hcStartBrainer` starts it again
// with `claude --resume <id>` (--resume) or without (--reset). The conversation the new terminal resumes is named by
// the person (--resume) or read from the terminal's own claude: claude writes <config dir>/sessions/<pid>.json
// (MEASURED 2026-11-09: pid, sessionId, cwd, status), and `hc get` names the terminal's pid.
// A brainer is replaced, never typed into: --in-pane (typing into the shell under a pane) stays refused by name, and
// --reset --self is the same replacement armed by the brainer and performed from outside it (brain_hc_self.go).

import (
	"encoding/json"
	"os"
	"regexp"
	"time"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

var reHCAddr = regexp.MustCompile(`^t[0-9]+$`)

// hcEnd ends the brainer terminal addr, refusing one that is working (a turn would be cut) or blocked (a question waits for a
// person) unless --force says so.
func (b *brainRun) hcEnd(addr string) bool {
	// the TUI's ownPaneGate: brain does not end the terminal it runs in. The detached `--reset --await-idle` arm carries
	// that terminal's HC_TERMINAL_ID but runs in a session of its own, outside it (hcAwaitIdle proved it is the armed one).
	if addr == b.getenv("HC_TERMINAL_ID") && b.awaitPane != addr { // MUTATION-ANCHOR: hc-self-gate
		b.errf("brain: %s is the terminal brain is running in, and brain does not kill its own terminal. Nothing was sent and nothing was restarted. Run this from ANOTHER terminal.\n", addr)
		return false
	}
	m, read := b.hcGet(addr)
	if read && hcRecordGone(m, addr) {
		return true // already gone: positive evidence, a finished record
	}
	if !read || hcStr(m, "state") != "live" { // neither live nor gone: a second brainer must not be started beside a terminal that may live
		b.errf("brain: `hc get %s` is not a record of a live or a finished terminal, so whether it is still running is UNKNOWN. Nothing was ended or started.\n", addr)
		return false
	}
	st, _ := m["status"].(jsonval.Jmap) // the status of the read that just succeeded, not a second read that may fail
	if s := hcStr(st, "state"); (s == "working" || s == "blocked") && !b.force {
		b.errf("brain: %s is %s: replacing it would cut a turn in flight or drop the question it waits on. Wait for it, or add --force to --reset.\n", addr, s)
		return false
	}
	b.hc(brainCmd{NoOut: true}, "kill", addr)
	unread := false
	for i := 0; i < 10; i++ {
		_, live, read := hcAgentRead(addr)
		if read && !live { // only a finished record ends it: an unread terminal is not a gone one. `hc rm` removes a finished terminal, so it comes after: a read past the rm has no record to show
			b.hc(brainCmd{NoOut: true}, "rm", addr)
			return true
		}
		unread = !read
		b.sleep(500 * time.Millisecond)
	}
	if unread {
		b.errf("brain: after `hc kill`, `hc get %s` never showed a finished terminal, so whether it still runs is UNKNOWN; nothing was started beside it.\n", addr)
	} else {
		b.errf("brain: %s is still live after `hc kill`; nothing was started beside it.\n", addr)
	}
	return false
}

// hcBlockerGate is the TUI's blockerGate asked on the app: a --reset ends the conversation that knows what the brainer
// dispatched, so it is refused while executors that have not reported are addressed to this terminal, unless --force.
// The live agents are the app's executors (hcRunEntries, in herdr's pane shape); an hc that cannot answer refuses too,
// since an unread list is not an empty one.
func (b *brainRun) hcBlockerGate(addr string) bool {
	_, panes, answered := hcRunEntries()
	if !answered && !b.force {
		b.errf("brain: `hc ls` could not answer, so whether executors still report to %s is UNKNOWN. Nothing was sent and nothing was restarted. --force resets anyway.\n", addr)
		return false
	}
	raw, _ := json.Marshal(map[string]any{"result": map[string]any{"panes": panes}})
	return b.blockerGate(b.proj, addr, "--reset", string(raw))
}

// hcSessionOf is the claude session id of an app terminal, "" when it cannot be established: the pid `hc get` names,
// looked up in the account's sessions folder, accepted only when that file's cwd is the terminal's own.
func (b *brainRun) hcSessionOf(addr, acctDir string) string {
	m, ok := b.hcGet(addr)
	if !ok {
		return ""
	}
	// the lane's own account first, then every account on the machine: a lane declared `default` may run under personal
	return claudeSessionOf(bjRaw(m["pid"]), hcStr(m, "cwd"), append([]string{acctDir}, claudeAccountDirs(b.home, b.getenv("CLAUDE_CONFIG_DIR"))...)...)
}

// claudeSessionOf is the session id in <dir>/sessions/<pid>.json for the first config dir that has one whose cwd is the terminal's
// own ("" when none): the one reader of claude's own record, shared by `brain relaunch` and dispatch's session_resume.
func claudeSessionOf(pid, cwd string, dirs ...string) string {
	if !allDigits(pid) {
		return ""
	}
	for _, d := range dirs {
		raw, err := os.ReadFile(d + "/sessions/" + pid + ".json")
		if d == "" || err != nil {
			continue
		}
		v, parsed := proc.BjParse(string(raw))
		s, isMap := v.(jsonval.Jmap)
		if parsed && isMap && sameDir(hcStr(s, "cwd"), cwd) && reUUID.MatchString(hcStr(s, "sessionId")) {
			return hcStr(s, "sessionId")
		}
	}
	return ""
}

// relaunchHC is brain_relaunch for the app: each live claude brainer terminal ended and started again resuming the
// conversation it holds. A terminal that is working, or whose session cannot be established, is skipped by name.
func (b *brainRun) relaunchHC(args []string) int {
	all, dry, targets, rc, done := b.relaunchArgs(args)
	if done {
		return rc
	}
	terms, ok := b.hcTerminals("label=brain")
	if !ok {
		return 1
	}
	n, fails := 0, 0
	for _, t := range terms {
		lane := b.laneOfCwd(t.cwd)
		if !all {
			hit := false
			for _, x := range targets {
				hit = hit || x == "pane:"+t.addr || (lane != "" && x == "lane:"+lane)
			}
			if !hit {
				continue
			}
		}
		info, live := hcAgentGetJSON(t.addr)
		if t.addr == b.getenv("HC_TERMINAL_ID") {
			b.outf("skipped %s (%s): it is the terminal brain is running in\n", t.addr, lane)
			continue
		}
		// a pi brainer names its session in its own argv (`--session-id`, brain_pi.go); a claude one is found by its pid
		// an agy brainer names its conversation in its argv (`--conversation`) or in the record its first PreInvocation wrote (brain_agy.go)
		agent, piSid, agySid, isAgy := jqRawOr(info, "", "result", "agent", "agent"), "", "", false
		if live && (agent == "pi" || agent == agyExe || agent == agyVendor) {
			if m, ok := b.hcGet(t.addr); ok {
				argv, _ := m["argv"].([]any)
				piSid = piArgvSession(argv)
				if isAgy = agyArgvOpen(argv); isAgy {
					agySid = b.agyBrainerSession(t.addr, t.cwd, argv)
				}
			}
		}
		if !live || (agent != "claude-code" && piSid == "" && !isAgy) {
			continue
		}
		n++
		if lane == "" || !b.laneKnown(lane) {
			b.outf("skipped %s: its cwd (%s) is not a lane directory under %s\n", t.addr, t.cwd, b.brain)
			continue
		}
		sid := piSid
		if isAgy {
			sid = agySid
		}
		if sid == "" {
			sid = b.hcSessionOf(t.addr, b.laneAccountDir(lane))
		}
		if sid == "" {
			b.outf("skipped %s (%s): no session id could be read for it, so there is no conversation to resume\n", t.addr, lane)
			continue
		}
		if st := jqRawOr(info, "", "result", "agent", "agent_status"); st != "idle" && st != "done" {
			b.outf("skipped %s (%s): %s — a turn may be in flight, and a relaunch would cut it\n", t.addr, lane, orStr(st, "no status"))
			continue
		}
		args := []string{lane, "--resume", sid}
		var conv bool
		if piSid != "" {
			conv, args = b.piSessionFile(sid) != "", append(args, "--agent", "pi")
		} else if isAgy {
			conv, args = b.agyConversationExists(sid), append(args, "--agent", agyVendor)
		} else {
			_, conv = b.sessionTranscript(sid, b.laneAccountDir(lane))
		}
		if !conv { // never a fresh conversation in a brainer's place
			b.outf("FAILED %s (%s): %s has no transcript under any account, so there is no conversation to resume; the brainer was left running\n", t.addr, lane, sid)
			fails++
			continue
		}
		how := "resuming " + sid
		if dry {
			b.outf("would relaunch %s (%s) %s\n", t.addr, lane, how)
			continue
		}
		res := b.run(brainCmd{Name: b.binDir + "/brain", Args: args, Merge: true})
		if res.RC != 0 {
			b.outf("FAILED %s (%s): brain refused, rc=%d: %s\n", t.addr, lane, res.RC, tail2(proc.BrTrimNL(res.Out)))
			fails++
			continue
		}
		b.outf("relaunched %s (%s) %s\n", t.addr, lane, how)
	}
	if n == 0 {
		b.outf("brain relaunch: no open claude brainer matched.\n")
	}
	if fails != 0 {
		return 1
	}
	return 0
}
