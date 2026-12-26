package main

// wait, wait-one and wait-monitor (train T2): the witness-backed way to wait for an executor, with the exit
// contract of bin/hw:11066 — 0 reached idle/done, 2 the budget was spent, 6 a person is waited on,
// 7 ended without delivering its report, 8 handback refused, and herdr-rpc's own 3 and 4 passed through.
//
// Ports of cmd_wait_one, cmd_wait_monitor, cmd_wait (bin/hw:10932-11120) and of the bash state witness (the cross-check:
// can this state still change?). Nothing here writes to a pane. `hw wait` asks herdr for one tab and one command in it
// (the monitor), which is the only thing hw-core does to herdr in T2.
//
// Two programs are still run as the bash runs them, because they ARE the contract and not code to port: herdr-rpc
// (`wait-agent`, which opens one events.wait per status, and `call pane.read`). It is found beside the hw that started hw-core (HW_CORE_BIN_DIR), exactly where the bash state witness finds
// them. Their exit codes are the ones the verbs report.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"hwcore/internal/mux"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// the exit contract of the wait family (bin/hw cmd_wait_one): one code per fact. 3 and 4 are herdr-rpc's own
// (could not connect / rpc error) and pass through unchanged.
const (
	rcTimeout  = 2 // # MUTATION-ANCHOR: 871-G24
	rcHuman    = 6
	rcStranded = 7 // # MUTATION-ANCHOR: 871-G21
	rcRefused  = 8 // # MUTATION-ANCHOR: 871-G20
)

// binDir is HW_BIN_DIR: where the hw that started this process lives (the shim hands it down).
func (a *app) binDir() string {
	if d := a.getenv("HW_CORE_BIN_DIR"); d != "" {
		return d
	}
	return filepath.Join(a.c.Brain, "bin")
}

// operator is ${HW_OPERATOR:-<the table's operator>}.
func (a *app) operator() string {
	if o := a.getenv("HW_OPERATOR"); o != "" {
		return o
	}
	return a.c.T.Operator
}

// nowSec is `date +%s`; a variable so the loop of witness.wait can be driven by a clock a test owns.
var nowSec = func() int64 { return time.Now().Unix() }

// envInt is `: "${NAME:=default}"` read as a number; anything else is the default.
func (a *app) envInt(name string, def int64) int64 {
	v := a.getenv(name)
	if v == "" {
		return def
	}
	n, ok := jsonval.PyInt64(v)
	if !ok {
		return def
	}
	return n
}

// ── herdr agent get ─────────────────────────────────────────────────────────

// agentGet is `herdr agent get <pane> 2>/dev/null || true`.
func (a *app) agentGet(pane string) string {
	if a.nextHC(pane) { // an executor in the herdr app: hc get in herdr's shape, never the herdr socket
		return a.nextAgentGet(pane)
	}
	out, _ := herdrOut(0, "agent", "get", pane)
	return bashSub(out)
}

// jqE is `printf '%s' text | jq -e <path>` as a condition: the last document's value at the path is neither
// null nor false, and every document parsed.
func jqE(text string, path ...string) bool {
	vals, err := jsonval.ParseStream([]byte(text))
	if err != nil || len(vals) == 0 {
		return false
	}
	cur := vals[len(vals)-1]
	for _, p := range path {
		next, ok := cur.Get(p)
		if !ok {
			return false
		}
		cur = next
	}
	return cur.Truthy()
}

func tokenOf(info, key string) string { return jqRawOr(info, "", "result", "agent", "tokens", key) }

// waitFalsePair is _wait_false_pair: a description when the pane carries BOTH halves of the broken state.
func waitFalsePair(info string) string {
	if tokenOf(info, "turn_state") != "ended_unreported" || tokenOf(info, "done_state") != "undelivered" {
		return ""
	}
	doneStatus, turnAt := tokenOf(info, "done_status"), tokenOf(info, "turn_ended_at")
	if doneStatus == "" {
		doneStatus = "absent"
	}
	at := ""
	if turnAt != "" {
		at = " at " + turnAt
	}
	return "it published done_status=" + doneStatus + " with done_state=undelivered — so the report exists and did NOT reach the brainer — and its turn-end adapter published turn_state=ended_unreported" + at + ", so the turn that would have retried the delivery is over"
}

// ── the witness (the bash state witness) ──────────────────────────────────────

type witness struct {
	a       *app
	rpc     string
	verdict string
	detail  string
	// onVerdict is WITNESS_ON_VERDICT: told what each round decided, never able to end the wait
	onVerdict func(verdict, detail string, elapsed, remaining int64)
	// rpcFn and stateFn stand in for herdr-rpc and the witness's observation in a unit test of the loop
	rpcFn   func(pane string, ms int64) int
	stateFn func(w *witness, pane string)
}

func (a *app) newWitness() *witness {
	return &witness{a: a, rpc: filepath.Join(a.binDir(), "herdr-rpc")}
}

// screenHash is witness_screen_hash: one hash of the pane's visible screen, or false when the read did not succeed.
func (w *witness) screenHash(pane string) (string, bool) {
	if w.a.nextHC(pane) { // hc read: an empty read is not a screen
		text := w.a.nextReadText(pane, orStr(w.a.getenv("WITNESS_READ_LINES"), "40"))
		if text == "" {
			return "", false
		}
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])[:16], true
	}
	params := fmt.Sprintf(`{"pane_id":"%s","source":"visible","lines":%s}`, pane, orStr(w.a.getenv("WITNESS_READ_LINES"), "40"))
	cmd := exec.Command(w.rpc, "call", "pane.read", params)
	outb, err := cmd.Output()
	if err != nil {
		return "", false
	}
	out := bashSub(string(outb))
	if out == "" {
		return "", false
	}
	vals, perr := jsonval.ParseStream([]byte(out))
	if perr != nil || len(vals) == 0 {
		return "", false
	}
	root := vals[len(vals)-1]
	if root.Kind != jsonval.VObj {
		return "", false
	}
	read, ok := root.Get("read")
	if !ok || read.Kind != jsonval.VObj {
		return "", false
	}
	for _, m := range root.Obj {
		if m.K == "read" {
			read = m.V
		}
	}
	var text *jsonval.Jval
	for _, m := range read.Obj {
		if m.K == "text" {
			text = m.V
		}
	}
	if text == nil || text.Kind != jsonval.VStr {
		return "", false
	}
	// `jq -j '.read.text'` prints the text of EVERY document of the stream, run together: a first
	// document that moved while the last stayed put is still a screen that moved. A document jq
	// would error on contributes nothing, as there.
	var all strings.Builder
	for _, doc := range vals {
		r, ok := doc.Get("read")
		if !ok {
			continue
		}
		t, ok := r.Get("text")
		if !ok {
			continue
		}
		all.WriteString(t.Raw())
	}
	sum := sha256.Sum256([]byte(all.String()))
	return hex.EncodeToString(sum[:])[:16], true
}

// screen is witness_screen: "moved <hash>" or "static <hash>"; false when ANY sample failed to read.
func (w *witness) screen(pane string) (string, string, bool) {
	samples := w.a.envInt("WITNESS_SAMPLES", 3)
	first, ok := w.screenHash(pane)
	if !ok {
		return "", "", false
	}
	for i := int64(1); i < samples; i++ {
		if s, err := strconv.ParseFloat(orStr(w.a.getenv("WITNESS_INTERVAL_S"), "2"), 64); err == nil && s > 0 {
			time.Sleep(time.Duration(s * float64(time.Second)))
		}
		now, ok := w.screenHash(pane)
		if !ok {
			return "", "", false
		}
		if now != first {
			return "moved", first, true
		}
	}
	return "static", first, true
}

// state is witness_state: sets verdict and detail. It never fails.
func (w *witness) state(pane string) {
	a := w.a
	info := a.agentGet(pane)
	status := jqRawOr(info, "", "result", "agent", "agent_status")
	reason := jqRawOr(info, "", "result", "agent", "tokens", "blocked_reason")
	scope := jqRawOr(info, "", "result", "agent", "tokens", "blocked_scope")
	claim := "agent_status=" + orStr(status, "unreadable")
	if reason != "" {
		claim += "/" + reason
		if scope != "" {
			claim += ":" + scope
		}
	}
	samples, interval := proc.Itoa(int(a.envInt("WITNESS_SAMPLES", 3))), orStr(a.getenv("WITNESS_INTERVAL_S"), "2")
	screenState, _, ok := w.screen(pane)
	if !ok {
		screenState = "unreadable"
	}
	w.verdict, w.detail = witnessVerdict(pane, claim, screenState, samples, interval)
}

// witnessVerdict is the one rule both witnesses (hw wait here, the next gate in t4_next_gate.go) apply to a screen
// reading: a screen that moved is live; static or unreadable is unknown, because neither proves the pane stale.
func witnessVerdict(pane, claim, screenState, samples, interval string) (verdict, detail string) {
	switch screenState {
	case "moved":
		return "live", pane + " says " + claim + ", but its own visible screen CHANGED between samples " + interval + "s apart (pane.read source=visible), so that pane is doing work whatever the status field says. This is a real wait and it keeps its full budget."
	case "unreadable":
		return "unknown", pane + " says " + claim + ", and the cross-check could NOT be made: its visible screen could not be read (pane.read source=visible failed or returned no text field). That is not evidence the pane is live and not evidence it is stale, so the gate keeps its normal budget."
	}
	return "unknown", pane + " says " + claim + " and its visible screen was STATIC across " + samples + " samples " + interval + "s apart, but a static screen alone does not distinguish a stale state from a pane holding a modal this check cannot see, so the gate keeps its normal budget."
}

// rpcWait is witness_rpc_wait: one `wait-agent`, its status.
func (w *witness) rpcWait(pane string, ms int64) int {
	if w.rpcFn != nil {
		return w.rpcFn(pane, ms)
	}
	if w.a.nextHC(pane) { // hc wait at the turn boundary: 0 reached, 2 budget spent, 3 gone, 6 blocked on a person
		return w.a.nextWaitIdle(pane, ms)
	}
	cmd := exec.Command(w.rpc, "wait-agent", pane, "idle,done", "--timeout-ms", strconv.FormatInt(ms, 10))
	return proc.ExitStatus(cmd.Run())
}

// wait is witness_wait: 0 idle/done, 2 the budget was spent, 6 a person is waited on, else herdr-rpc's own.
func (w *witness) wait(pane string, totalMS int64) int {
	a := w.a
	w.verdict, w.detail = "", ""
	sliceMS := a.envInt("WITNESS_SLICE_MS", 20000)
	// a budget smaller than one slice is a caller that has already decided it will not wait long
	if totalMS <= sliceMS {
		return w.rpcWait(pane, totalMS)
	}
	deadline := nowSec() + totalMS/1000
	for {
		now := nowSec()
		remaining := (deadline - now) * 1000
		if remaining <= 0 {
			return rcTimeout
		}
		slice := sliceMS
		if slice > remaining {
			slice = remaining
		}
		rc := w.rpcWait(pane, slice)
		// ONLY A TIMEOUT IS WORTH ANOTHER SLICE: 3 and 4 are facts about the transport, passed straight back
		switch rc {
		case 0:
			return 0
		case 2:
		default:
			return rc
		}
		// spend nothing on a witness whose answer can no longer change the outcome
		if nowSec() >= deadline {
			return rcTimeout
		}
		if w.stateFn != nil {
			w.stateFn(w, pane)
		} else {
			w.state(pane)
		}
		if w.onVerdict != nil {
			w.onVerdict(w.verdict, w.detail, nowSec()-(deadline-totalMS/1000), deadline-nowSec())
		}
	}
}

// ── hw wait-one ─────────────────────────────────────────────────────────────

type waitProgress struct {
	a        *app
	pane     string
	printed  bool
	lastText string
}

// progress is _wait_progress: the evidence is said once, then short heartbeats.
func (p *waitProgress) progress(verdict, detail string, elapsed, remaining int64) {
	a, s, r := p.a, strconv.FormatInt(elapsed, 10), strconv.FormatInt(remaining, 10)
	target := orStr(p.pane, "target")
	if p.printed {
		switch verdict {
		case "live":
			a.Info(target + ": still LIVE after " + s + "s (" + r + "s left)")
		case "unknown":
			a.Info(target + ": cross-check still unavailable after " + s + "s (" + r + "s left)")
		}
		return
	}
	p.lastText = detail
	p.printed = true
	switch verdict {
	case "live":
		a.Info("still LIVE after " + s + "s (" + r + "s of budget left) — its screen moved between samples, so this is a real wait. " + detail)
	case "unknown":
		a.Info("cross-check UNAVAILABLE after " + s + "s (" + r + "s left) — keeping the ordinary budget. " + detail)
	}
}

// timeoutSummary is _wait_timeout_summary.
func timeoutSummary(w *witness, p *waitProgress, pane string, waitMS int64) string {
	secs := strconv.FormatInt(waitMS/1000, 10)
	if w.detail != "" && p.printed {
		switch w.verdict {
		case "live":
			return "budget of " + secs + "s spent and " + pane + " never reached idle/done. Last cross-check: LIVE — its screen was still moving; full witness reasoning is above."
		case "unknown":
			return "budget of " + secs + "s spent and " + pane + " never reached idle/done. Last cross-check: UNAVAILABLE — a required reader still could not be trusted; full witness reasoning is above."
		}
		return "budget of " + secs + "s spent and " + pane + " never reached idle/done. Last cross-check: " + orStr(w.verdict, "unknown") + " — full witness reasoning is above."
	}
	last := ""
	if w.detail != "" {
		last = " Last cross-check: " + w.detail
	}
	return "budget of " + secs + "s spent and " + pane + " never reached idle/done." + last
}

func (a *app) waitMS() string { return orStr(a.getenv("HW_WAIT_MS"), "900000") }

func (a *app) cmdWaitOne() int {
	pane, waitMS, dry := "", a.waitMS(), false
	usageOne := "usage: hw wait <pane> [--timeout-ms <ms>] [--dry-run]"
	args := a.args
	for len(args) > 0 {
		switch {
		case args[0] == "--dry-run":
			dry = true
			args = args[1:]
		case args[0] == "--timeout-ms":
			args = args[1:]
			if len(args) == 0 {
				a.Die(usageOne)
			}
			waitMS = args[0]
			args = args[1:]
		case strings.HasPrefix(args[0], "-"):
			a.Die("unknown option: " + args[0] + " (" + usageOne + ")")
		default:
			if pane != "" {
				a.Die(usageOne + " — one pane at a time")
			}
			pane = args[0]
			args = args[1:]
		}
	}
	if pane == "" {
		a.Die(usageOne + " — the pane of the executor you are waiting on, e.g. `hw wait w41:p7B`")
	}
	if !allDigits(waitMS) {
		a.Die("--timeout-ms must be a whole number of milliseconds, got: " + waitMS)
	}
	ms, _ := jsonval.PyInt64(waitMS)
	info := a.agentGet(pane)
	// an unreadable pane is a REFUSAL, not a verdict: hw never waited, so it has nothing to report about the target
	if !jqE(info, "result", "agent") {
		a.Die(pane + " is not an agent pane herdr can read (herdr agent get returned nothing usable). Nothing was waited on. Check the id with `herdr agent list`.")
	}
	if tokenOf(info, "turn_state") == "handback_refused" {
		a.Warn(pane + " ended a turn with no report, no delivered ask/challenge outstanding, and no named human-boundary exception.")
		a.DieRC(rcRefused, "HAND-BACK REFUSED: no wait was started. The executor has every legal exit in front of it: continue working; report with `done-invoker`; report the blocking question with `done-invoker --blocked \"<question and what would unblock it>\"`; or, only for money/third-party/irreversible-outward/priority decisions, record `hw human-boundary \"<specific boundary and why only "+a.operator()+" can decide>\"` before ending the turn.")
	}
	// BEFORE ANY BUDGET IS SPENT: the one state where waiting is provably pointless
	if pair := waitFalsePair(info); pair != "" {
		a.Warn(pane + " ENDED AND NEVER REPORTED: " + pair + ".")
		a.DieRC(rcStranded, "no wait was started, because none can end well: nothing inside that pane is going to deliver the report. Read what it established with `herdr agent get "+pane+"` (tokens sum/sum2/…) and its engram observations, then close it with `hw done`. Do NOT reach for a larger budget — the work is finished, only the delivery failed.")
	}
	w := a.newWitness()
	if dry {
		w.state(pane)
		switch w.verdict {
		case "live":
			a.Info("WOULD WAIT, and correctly. " + w.detail)
			return 0
		}
		a.Info("UNDETERMINED, so a real `hw wait` would keep its ordinary " + waitMS + "ms budget and say the cross-check was unavailable. " + w.detail)
		return rcTimeout
	}
	slice := a.getenv("WITNESS_SLICE_MS")
	if slice == "" {
		slice = "20000"
	}
	sliceN, _ := jsonval.PyInt64(slice)
	a.Info("waiting on " + pane + " for up to " + strconv.FormatInt(ms/1000, 10) + "s, cross-checked every " + strconv.FormatInt(sliceN/1000, 10) + "s. Ctrl-C is safe: nothing is sent to that pane, ever.")
	prog := &waitProgress{a: a, pane: pane}
	w.onVerdict = prog.progress
	rc := w.wait(pane, ms)
	w.onVerdict = nil
	switch rc {
	case 0:
		a.Ok(pane + " reached idle/done. It is ready for `hw next`, or for you to read its report.")
		return 0
	case rcHuman:
		if !prog.printed {
			a.Warn(w.detail)
		}
		a.Warn(pane + " is blocked on a prompt: a person has to answer it on the pane — or have " + a.operator() + " answer it — and then re-run this identical command. No budget answers a question.")
		return rcHuman
	case 2:
		a.Warn(timeoutSummary(w, prog, pane, ms))
		return rcTimeout
	}
	// herdr-rpc's own transport codes, passed through exactly as the raw wait would: facts about the multiplexer
	a.Warn("the wait itself failed (herdr-rpc exit " + proc.Itoa(rc) + ": 3 = could not connect, 4 = rpc error). That is a fact about herdr, NOT about " + pane + ", and nothing was established about that executor.")
	return rc
}

// ── hw wait-monitor ─────────────────────────────────────────────────────────

func (a *app) hwBin() string { return filepath.Join(a.binDir(), "hw") }

// waitMonitorOne is _wait_monitor_one: one target in the monitor tab, its own process.
func (a *app) waitMonitorOne(pane, waitMS string) int {
	cmd := exec.Command(a.hwBin(), "_wait-one", pane, "--timeout-ms", waitMS)
	cmd.Stdout, cmd.Stderr = a.Out, a.Err
	return proc.ExitStatus(cmd.Run())
}

func (a *app) cmdWaitMonitor() int {
	waitMS := ""
	var panes []string
	usage := "usage: hw _wait-monitor --timeout-ms <ms> <pane> [pane ...]"
	args := a.args
	for len(args) > 0 {
		switch {
		case args[0] == "--timeout-ms":
			args = args[1:]
			if len(args) == 0 {
				a.Die(usage)
			}
			waitMS = args[0]
			args = args[1:]
		case strings.HasPrefix(args[0], "-"):
			a.Die("unknown internal wait-monitor option: " + args[0])
		default:
			panes = append(panes, args[0])
			args = args[1:]
		}
	}
	if waitMS == "" || len(panes) == 0 {
		a.Die(usage)
	}
	a.Printf("Monitoring %d executor(s) concurrently. This tab owns the waits; the brainer remains reachable.\n", len(panes))
	rcs := make([]int, len(panes))
	var wg sync.WaitGroup
	for i, p := range panes {
		wg.Add(1)
		go func(i int, p string) {
			defer wg.Done()
			rcs[i] = a.waitMonitorOne(p, waitMS)
		}(i, p)
	}
	wg.Wait()
	rc := 0
	for _, c := range rcs {
		if c != 0 {
			rc = c
		}
	}
	a.Printf("Monitor complete: every target reached a verdict. Close this tab when you have read it.\n")
	a.removeOwnHCTerminal()
	return rc
}

// removeOwnHCTerminal ends a monitor started by waitMonitorHC once its verdicts have been on screen for HW_WAIT_MONITOR_KEEP_S
// seconds (the brainer reads them with `hc read`): nobody else removes a finished app terminal (QA5 G5). Unset, it does nothing.
func (a *app) removeOwnHCTerminal() {
	keep, err := strconv.Atoi(a.getenv("HW_WAIT_MONITOR_KEEP_S"))
	id := a.getenv("HC_TERMINAL_ID")
	if err != nil || keep < 0 || id == "" {
		return
	}
	time.Sleep(time.Duration(keep) * time.Second)
	hcOut(10*time.Second, "rm", id)
}

// ── hw wait ─────────────────────────────────────────────────────────────────

// bashQ is printf's %q for the words a pane command carries: safe characters as they are, the rest backslashed.
func bashQ(s string) string {
	if s == "" {
		return "''"
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', strings.IndexByte("%+,-./:=@_^", c) >= 0, c >= 0x80:
			sb.WriteByte(c)
		default:
			sb.WriteByte('\\')
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

func (a *app) cmdWait() int {
	waitMS, dry := a.waitMS(), false
	var panes []string
	usage := "usage: hw wait <pane> [pane ...] [--timeout-ms <ms>] [--dry-run]"
	args := a.args
	for len(args) > 0 {
		switch {
		case args[0] == "--dry-run":
			dry = true
			args = args[1:]
		case args[0] == "--timeout-ms":
			args = args[1:]
			if len(args) == 0 {
				a.Die(usage)
			}
			waitMS = args[0]
			args = args[1:]
		case strings.HasPrefix(args[0], "-"):
			a.Die("unknown option: " + args[0] + " (" + usage + ")")
		default:
			panes = append(panes, args[0])
			args = args[1:]
		}
	}
	if len(panes) == 0 {
		a.Die(usage)
	}
	if !allDigits(waitMS) {
		a.Die("--timeout-ms must be a whole number of milliseconds, got: " + waitMS)
	}
	if dry {
		rc := 0
		for _, p := range panes {
			cmd := exec.Command(a.hwBin(), "_wait-one", p, "--timeout-ms", waitMS, "--dry-run")
			cmd.Stdout, cmd.Stderr = a.Out, a.Err
			if c := proc.ExitStatus(cmd.Run()); c != 0 {
				rc = c
			}
		}
		return rc
	}
	if mux.Backend(a.getenv) == mux.HC { // the app has no monitor tab: its monitor is a terminal of its own
		return a.waitMonitorHC(panes, waitMS)
	}
	ws := a.getenv("HERDR_WORKSPACE_ID")
	if a.getenv("HERDR_ENV") != "1" || ws == "" {
		a.Die("a non-blocking wait needs a Herdr-managed caller so hw can create a separate monitor tab. Run from the brainer pane, or use --dry-run for a synchronous one-shot verdict.")
	}
	// validate the complete set first: a typo must not leave a monitor watching N-1 targets
	for _, p := range panes {
		if !jqE(a.agentGet(p), "result", "agent") {
			a.Die(p + " is not an agent pane herdr can read. No monitor tab was created; fix the set and retry.")
		}
	}
	cwd, _ := os.Getwd()
	h := proc.HerdrClient{Getenv: a.getenv}
	raw, rc := h.Capture("tab", "create", "--workspace", ws, "--cwd", cwd, "--label", "wait · "+proc.Itoa(len(panes))+" executors", "--no-focus")
	raw = bashSub(raw)
	if rc != 0 {
		a.Die("could not create the wait monitor tab: " + head3(raw))
	}
	tab := firstOf(raw, [][]string{{"result", "tab", "tab_id"}, {"result", "tab_id"}})
	monitor := firstOf(raw, [][]string{{"result", "root_pane", "pane_id"}, {"result", "pane", "pane_id"}})
	if tab == "" || monitor == "" {
		a.Die("Herdr created no usable monitor tab/pane: " + head3(raw))
	}
	command := bashQ(a.hwBin()) + " _wait-monitor --timeout-ms " + bashQ(waitMS)
	for _, p := range panes {
		command += " " + bashQ(p)
	}
	if _, ok := h.Stdout("pane", "run", monitor, command); !ok {
		herdrOut(0, "tab", "close", tab)
		a.Die("created monitor tab " + tab + " but could not start its command, so hw closed the tab and started no wait")
	}
	a.Ok("monitoring " + proc.Itoa(len(panes)) + " executor(s) in tab " + tab + " (pane " + monitor + "); this brainer is NOT waiting and remains reachable")
	a.Info("targets: " + strings.Join(panes, " "))
	a.Info("the monitor prints each witness explanation once, then short heartbeats")
	return 0
}

// waitMonitorHC is the non-blocking wait on herdr-core: `hw wait-monitor` in a terminal of its own (`hc run --bg
// --no-parent`: its screen stays readable after it exits, and the caller stays reachable). The set is validated first,
// as on herdr: a typo must not leave a monitor watching N-1 targets.
func (a *app) waitMonitorHC(panes []string, waitMS string) int {
	for _, p := range panes {
		if !jqE(a.agentGet(p), "result", "agent") {
			a.Die(p + " is not a live app terminal hc can read. No monitor was started; fix the set and retry.")
		}
	}
	cwd, _ := os.Getwd()
	keepS := a.getenv("HW_WAIT_MONITOR_KEEP_S")
	if keepS == "" {
		keepS = "300"
	}
	args := []string{"run", "--bg", "--json", "--no-parent", "--no-notify",
		"--name", "wait-" + proc.Itoa(os.Getpid()), "--cwd", cwd, "--label", "hw_wait=1", "--",
		"env", "-u", "HERDR_ENV", "-u", "HERDR_PANE_ID", "-u", "HERDR_SOCKET_PATH", "-u", "HERDR_TAB_ID", "-u", "HERDR_WORKSPACE_ID", "-u", "HW_INVOKER_PANE",
		"HW_WAIT_MONITOR_KEEP_S=" + keepS,
		hcPathWord(a.binDir(), a.getenv("PATH")), a.hwBin(), "_wait-monitor", "--timeout-ms", waitMS}
	raw, ok := hcOut(10*time.Second, append(args, panes...)...)
	v, _ := proc.BjParse(proc.BrTrimNL(raw))
	m, _ := v.(jsonval.Jmap)
	addr := hcStr(m, "address")
	if !ok || addr == "" {
		a.Die("could not start the wait monitor on herdr-core (`hc run`): " + head3(raw) + " — no wait was started")
	}
	a.Ok("monitoring " + proc.Itoa(len(panes)) + " executor(s) in terminal " + addr + "; this brainer is NOT waiting and remains reachable")
	a.Info("targets: " + strings.Join(panes, " "))
	a.Info("read its verdicts with `hc read " + addr + "` (also once it has finished); it removes itself " + keepS + "s after its last verdict (HW_WAIT_MONITOR_KEEP_S), or `hc rm " + addr + "` now")
	return 0
}

// head3 is `head -3`.
func head3(s string) string {
	lines := strings.SplitAfter(s, "\n")
	if len(lines) > 3 {
		lines = lines[:3]
	}
	return strings.TrimRight(strings.Join(lines, ""), "\n")
}

// firstOf is `jq -r '.a.b // .c.d // empty'` for paths of plain keys.
func firstOf(text string, paths [][]string) string {
	for _, p := range paths {
		if v := jqRawOr(text, "", p...); v != "" {
			return v
		}
	}
	return ""
}
