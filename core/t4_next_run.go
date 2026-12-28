package main

// The two ends of `hw next`: the dry run (everything except the send and the counter) and the delivery (the
// task directory, the lease, channel-send, the receipts, the counter, the ledger) — and the
// refusals and readings on the way there that live outside next.sh: the missing pane's diagnosis
// (_next_missing_pane_message, _next_autoclosed_run_for_pane), stale hooks (_refuse_if_stale_hooks), the context line
// (_report_pane_context), the report evidence and the ledger (_ledger_next). Dispatch helpers (T5), copied.

import (
	"bytes"
	"hwcore/internal/runstate"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/mux"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// ── the dry run ─────────────────────────────────────────────────────────────

func (a *app) nextDryRun(s *nextState, nextSeq string, waitMS int64) int {
	a.nextAssignmentPlan(s)
	seconds, _ := a.nextRunEnv(s.rundir, "HW_CHAINING_LEASE_SECONDS", true)
	seconds = bashSub(seconds)
	if seconds != "" && !s.reopened {
		if st := nextLeaseEligibility(s.rundir, s.seq); st != "live" { // # MUTATION-ANCHOR: 862-G20
			a.Die(nextLeaseIneligible(st, s.seq, s.rundir))
		}
	}
	a.Ok("dry run: " + s.pane + " is reachable, on task " + s.seq + " of " + nextBasename(s.rundir) + " — NOTHING was sent and the pane was not touched")
	ep := ""
	if s.endpoint != "" {
		ep = " (endpoint " + s.endpoint + ")"
	}
	a.Info("route " + s.route + " -> " + s.target + ep)
	msg := bashSub(a.nextMessage(s, nextSeq))
	a.Info("would create " + s.rundir + "/t" + nextSeq + " and deliver " + nextWc(msg) + " bytes as task " + nextSeq + " (" + nextWc(s.text) + " of them the task text; the rest is the preamble hw prepends)")
	if s.reopened {
		a.Info("run was revived (reopened): hw revive is the authority for this re-task, so its spent chaining lease is not consulted; task " + nextSeq + " gets its own done-invoker with no --retask")
	}
	if seconds != "" && !s.reopened {
		a.Info("this one use would be consumed only after successful delivery; dry-run lease state is volatile and was not touched")
	}
	switch {
	case nextFinishedStaleStuck(s.info):
		a.Ok("the delivery gate WOULD OPEN: " + s.pane + " has authoritative delivered completion tokens; its blocked/stuck lifecycle token is stale (budget " + s.waitMS + "ms, unspent)")
	case s.status == "idle" || s.status == "done":
		a.Ok("the delivery gate WOULD OPEN: herdr reports " + s.pane + " " + s.status + ", so a prompt would be read now (budget " + s.waitMS + "ms, unspent)")
	default:
		a.Info("herdr reports " + s.pane + " " + s.status + ", so the gate would wait (budget " + s.waitMS + "ms). Cross-checking whether that state can still change — this does not send, dismiss or wait:")
		var w nextWitness
		if a.nextHC(s.pane) { // the screen witness reads herdr; an app terminal has only `hc get`
			w.detail = "an app terminal has no screen witness; `hc get` is the only reading."
		} else {
			a.nextWitnessState(s.pane, &w)
		}
		switch w.verdict {
		case "live":
			a.Info("gate verdict: WOULD WAIT, and correctly. " + w.detail)
		default:
			a.Info("gate verdict: UNDETERMINED. " + w.detail)
		}
	}
	return 0
}

// ── the delivery ────────────────────────────────────────────────────────────

func (a *app) nextAssignmentPlan(s *nextState) (d *dsp, physical string, reviewer bool) {
	if s.brief == "" {
		return nil, "", false
	}
	lane := a.nextEnvVal(s.rundir, "HW_PROJECT")
	if a.c.T.Get(lane, "turn_close") != "enforce" && !obligationEnabled(a.c.Brain, lane) {
		return nil, "", false
	}
	physical = a.nextEnvVal(s.rundir, "HW_TASK")
	d = &dsp{app: a}
	d.brief, d.proj, d.task = s.brief, lane, strings.TrimSuffix(filepath.Base(s.brief), ".md")
	reviewer = d.independentReviewer() != ""
	if !reviewer && (d.briefDecl("next") != "" || briefIsBuild(s.brief)) {
		d.parseBriefNext()
	}
	return d, physical, reviewer
}

func (a *app) nextAssignmentBeforeBrief(s *nextState, seq string, d *dsp, physical string, reviewer bool) (func() error, error) {
	if d == nil || a.getenv("HW_CORE_READONLY") == "1" || d.nextTask == "" && d.task == physical && !reviewer || obligationEnabled(a.c.Brain, d.proj) {
		return nil, nil
	}
	return assignmentStage(a.c.Brain, d.proj, filepath.Base(s.rundir), seq, s.rundir, s.pane, a.nextEnvVal(s.rundir, "HW_INVOKER_PANE"), d.task, physical, a.getenv, d.nextTask, d.nextOrder, reviewer)
}

func (a *app) nextDeliver(s *nextState, nextSeq string) int {
	dispatch, physical, reviewer := a.nextAssignmentPlan(s)
	tdir := s.rundir + "/t" + nextSeq
	msg := bashSub(a.nextMessage(s, nextSeq))
	a.nextRestartDevServers(s) // the brief lands on a server that serves this head

	// The lease: held under the run's lock across delivery, consumption and the counter.
	seconds, _ := a.nextRunEnv(s.rundir, "HW_CHAINING_LEASE_SECONDS", true)
	seconds = bashSub(seconds)
	if s.reopened {
		seconds = ""
	}
	// Always under the run's lock (the invokers' own spelling of it): two `hw next`, or one and a `--retask`, cannot both claim task N+1.
	lock, ok := a.nextLockTake(s.rundir)
	if !ok {
		a.Die("could not acquire the run/task lock before delivering the next task")
	}
	release := func() {
		if lock != "" {
			nextLockRelease(lock)
			lock = ""
		}
	}
	defer release()
	if cur := mkTaskSeq(s.rundir); cur != s.seq {
		release()
		a.Die("task " + cur + " was claimed on this run while this call waited (the counter was " + s.seq + "). NOTHING was sent; read the pane and re-run if it still needs this task.")
	}
	if seconds != "" {
		if st := nextLeaseEligibility(s.rundir, s.seq); st != "live" {
			release()
			a.Die(nextLeaseIneligible(st, s.seq, s.rundir))
		}
	}

	if os.MkdirAll(tdir, 0o777) != nil { // after the lease gate: a refusal leaves the run directory untouched
		release()
		a.Die("cannot create " + tdir)
	}
	lane := a.nextEnvVal(s.rundir, "HW_PROJECT")
	identity := workIdentity{filepath.Base(s.rundir), nextSeq, s.rundir, s.pane, a.nextEnvVal(s.rundir, "HW_INVOKER_PANE"), a.nextEnvVal(s.rundir, "HW_TASK")}
	slug := strings.TrimSuffix(filepath.Base(s.brief), ".md")
	opts := workLaunchOptions{}
	if dispatch != nil && obligationEnabled(a.c.Brain, lane) {
		opts.Base, opts.RoundOf, opts.Checkout = dispatch.taskBase(), dispatch.briefDecl("round_of"), a.c.Checkout(lane)
		opts.ReviewOf, opts.Reviewer = dispatch.independentReviewer(), reviewer
		if dispatch.nextTask != "" {
			opts.Next = &workPlan{dispatch.nextTask, dispatch.nextOrder}
		}
	}
	ticket, err := prepareWorkDispatch(a.c.Brain, lane, slug, identity, s.brief != "", opts, obligationNow(), a.getenv)
	if err != nil {
		os.Remove(tdir)
		release()
		a.Die("work reservation: " + err.Error() + "; NOTHING was sent")
	}
	rollback, err := a.nextAssignmentBeforeBrief(s, nextSeq, dispatch, physical, reviewer)
	if err != nil {
		os.Remove(tdir)
		release()
		a.Die("assignment gate: " + err.Error() + "; NOTHING was sent")
	}
	a.dockerResumeTask(s.wtdir) // the database of the task it reported is up before the brief lands
	fs := newFsx(a.getenv)
	counter := filepath.Join(s.rundir, "task")
	digest := assignmentDigest(msg)
	var oldCounter []byte
	var oldCounterErr error
	if ticket != nil {
		refuseBeforeSend := func(reason string) {
			if err := ticket.save("not-sent", reason); err != nil {
				a.Warn("work receipt not committed: " + err.Error())
			}
			if rollback != nil {
				if err := rollback(); err != nil {
					a.Warn("assignment gate: " + err.Error())
				}
			}
			a.Die(reason + "; NOTHING was sent")
		}
		// Expose the reserved generation and its report contract before the
		// receiver can process the prompt. A crash is not proof of non-send.
		oldCounter, oldCounterErr = os.ReadFile(counter)
		if oldCounterErr != nil && !os.IsNotExist(oldCounterErr) {
			refuseBeforeSend("cannot read prior task counter: " + oldCounterErr.Error())
		}
		a.nextRecordContract(s, nextSeq)
		if err := fs.writeAtomic(filepath.Join(tdir, "next-prompt-sha256"), []byte(digest+"\n"), 0600); err != nil {
			refuseBeforeSend("cannot record reserved prompt: " + err.Error())
		}
		if err := fs.writeAtomic(counter, []byte(nextSeq+"\n"), 0o666); err != nil {
			refuseBeforeSend("cannot publish reserved task counter: " + err.Error())
		}
		os.Remove(filepath.Join(s.rundir, "clock-due"))
	}
	clearReport := a.holdReport(s.pane)
	bin := a.nextBinDir()
	cmd := exec.Command(bin+"/channel-send", "--wait", s.route, s.target, s.endpoint, msg)
	if ticket != nil {
		cmd.Env = append(os.Environ(), deliveryOfferEnv+"="+filepath.Join(tdir, "next-prompt.offer"))
	}
	cmd.Stderr = a.Err
	sendRC := proc.ExitStatus(cmd.Run()) // stdout to /dev/null, as bash sends it
	delivered, uncertain := mux.DeliveredRC(s.route, sendRC)
	if ticket != nil {
		kind, evidence := "not-sent", "hw next transport refused submission (exit "+proc.Itoa(sendRC)+")"
		switch {
		case uncertain:
			// The receiver may already have task N+1. Publish its generation
			// below so its authenticated report can reach the reserved attempt.
			kind, evidence = "uncertain", "hw next did not confirm admission (exit "+proc.Itoa(sendRC)+")"
		case delivered:
			kind, evidence = "admitted", "hw next admitted to "+s.pane+"; prompt_sha256="+digest
		}
		if err := ticket.save(kind, evidence); err != nil {
			a.Warn("work receipt not committed: " + err.Error() + "; reconcile the attempt; do not resend")
			if kind == "not-sent" {
				// An authenticated t2 report may have won the race. Never
				// rewind its public generation on conflicting evidence.
				uncertain = true
			}
		}
	}
	switch {
	case uncertain:
		a.Warn("delivery to " + s.pane + " is not confirmed yet (channel-send exit 5), so the task is counted as dispatched: " + csSettleNote + ".")
	case delivered && sendRC != 0:
		a.Warn("delivery to " + s.pane + " reached its session but its turn failed (channel-send exit " + proc.Itoa(sendRC) + "): the executor HAS the task, so it is counted as dispatched. Do not send it again.")
	}
	if !delivered && !uncertain {
		if rollback != nil {
			if err := rollback(); err != nil {
				a.Warn("assignment gate: " + err.Error())
			}
		}
		if ticket != nil {
			var err error
			if os.IsNotExist(oldCounterErr) {
				err = os.Remove(counter)
			} else {
				err = fs.writeAtomic(counter, oldCounter, 0o666)
			}
			if err != nil {
				a.Die("delivery did not land, but restoring the prior task counter failed: " + err.Error())
			}
		}
		os.Remove(tdir) // rmdir: only an empty directory goes
		release()
		if ticket != nil {
			a.Die("delivery did not land (exit " + proc.Itoa(sendRC) + "); the task counter was not advanced. Use a fresh run for any re-dispatch after checking the work book.")
		}
		a.Die("delivery to " + s.pane + " failed via " + s.route + " (exit " + proc.Itoa(sendRC) + "). The task counter was NOT advanced, so the executor is still on task " + s.seq + " and its next done-invoker still refers to the task it actually ran. The pane is untouched and still usable — a failed delivery is not a reason to close an executor; fix the transport and retry.")
	}
	clearReport()

	if seconds != "" {
		by := a.nextEnvOr("HERDR_PANE_ID", "unknown")
		f, err := os.OpenFile(s.rundir+"/chaining-lease", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
		if err == nil {
			_, err = f.WriteString("state=consumed\nconsumed_at=" + nextDateUTC() + "\nconsumed_by=" + by + "\n") // # MUTATION-ANCHOR: 862-G23
			f.Close()
		}
		if err != nil {
			release()
			a.Die("task delivered, but its chaining lease could not be marked consumed; refusing to advance the counter")
		}
		// A consumed lease has nothing left to expire: its timer (a bash and a 3600 s sleep) is ended now, not left until
		// `hw done` (herdr-app-gaps-fix N-D). The lease file keeps its state=consumed, which is what `hw next` reads.
		for _, pid := range cancelLeaseTimers(s.rundir) {
			a.Info("ended the chaining lease timer of task " + s.seq + " (pid " + proc.Itoa(pid) + "): its lease is consumed")
		}
	}
	if ticket == nil {
		a.nextRecordContract(s, nextSeq)
		if err := os.WriteFile(s.rundir+"/task", []byte(nextSeq+"\n"), 0o666); err != nil { // # MUTATION-ANCHOR: 862-G24
			release()
			a.Die("delivered, but could not write " + s.rundir + "/task — the executor is on task " + nextSeq + " and its invokers still think " + s.seq + ". Write that file by hand before it reports.")
		}
	}
	os.Remove(s.rundir + "/clock-due") // the done of the last task parked it far out; the new task's clock starts due
	if s.reopened {
		os.Remove(s.reopenedMarker) // # MUTATION-ANCHOR: 862-G25
	}
	release()
	a.nextLedger(s.pane, s.rundir, nextSeq, s.brief, ticket == nil || delivered)
	v := s.vendor
	if v == "" {
		v = "unknown"
	}
	if ticket != nil && uncertain {
		a.Info("task " + nextSeq + " reserved for " + s.pane + "; reconcile admission without resending")
	} else {
		a.Ok("task " + nextSeq + " dispatched to " + s.pane + " via " + s.route + " (" + v + " executor, " + nextWc(msg) + " bytes)")
	}
	a.Info("state for it: " + tdir + " — fresh ask budget, no done marker")
	return 0
}

func (a *app) nextRecordContract(s *nextState, nextSeq string) {
	if s.brief == "" {
		return
	}
	if nextDesignGate(s.brief) {
		a.receiptInto(s.rundir, "design_boundary_t"+nextSeq, nextFmValue("boundary", s.brief),
			"brief frontmatter boundary: in "+s.brief+" at hw next — done-invoker requires an APPROVED design judgment")
	}
	if nextChecksGate(s.brief) {
		a.receiptInto(s.rundir, "checks_required_t"+nextSeq, "required",
			"kind build (declared or undeclared) at hw next — done-invoker requires $HW_ARTIFACTS/checks.md")
	}
	a.nextPluginReviewReceipt(s.rundir, "plugin_review_t"+nextSeq, s.brief, s.vendor)
	a.nextJdAgentsReceipt(s.rundir, "jd_agents_t"+nextSeq, s.brief, s.vendor, s.wtdir)
	a.nextReviewReceipt(s.rundir, "review_t"+nextSeq, s.brief)
	a.nextReviewerReceipts(s.rundir, nextSeq, s.brief)
	if parent := nextFmValue("round_of", s.brief); parent != "" && a.c.T.Get(a.nextEnvVal(s.rundir, "HW_PROJECT"), "turn_close") == "enforce" {
		a.receiptInto(s.rundir, "round_of_t"+nextSeq, parent, "brief frontmatter at hw next")
	}
}

// ── readings on the way ─────────────────────────────────────────────────────

// nextWaitFromRun is _next_wait_from_run: the run's own HW_NEXT_WAIT_MS, when it is a decimal.
func (a *app) nextWaitFromRun(rundir string) string {
	v, rc := a.nextRunEnv(rundir, "HW_NEXT_WAIT_MS", true)
	v = bashSub(v)
	if rc != 0 || v == "" || strings.Trim(v, "0123456789") != "" {
		return ""
	}
	return v
}

// nextReportPaneContext is _report_pane_context.
func (a *app) nextReportPaneContext(pane string) {
	state, tok, pct := a.paneContext(pane)
	warnAt := a.nextEnvOr("HW_NEXT_CTX_WARN_TOKENS", "300000")
	switch state {
	case "measured":
		t, err1 := strconv.ParseInt(tok, 10, 64)
		w, err2 := strconv.ParseInt(warnAt, 10, 64)
		if err1 == nil && err2 == nil && t >= w { // # MUTATION-ANCHOR: 862-G28
			ps := ""
			if pct != "" {
				ps = " (" + pct + "% of its window)"
			}
			a.Warn("this session has already burned " + tok + " tokens of context" + ps + ". " + a.nextOperator() + "'s rule is not to re-task past " + warnAt + ": the next task would start compacted, which costs more than a fresh executor. Re-tasking anyway is a deliberate choice, not a default.")
		} else {
			ps := ""
			if pct != "" {
				ps = " (" + pct + "% of the window)"
			}
			a.Info("context: " + tok + " tokens used" + ps + ", under the " + warnAt + " re-task threshold")
		}
	case "no-statusline":
		a.Warn("context: NOT MEASURED — the pane responded but rendered no `Ctx:` statusline row (no statusline configured, or it is scrolled out of the viewport). This is not 'a fresh session'; it is no reading at all, and the +" + warnAt + " rule cannot be applied to this pane from here.")
	default:
		a.Warn("context: NOT MEASURED — `herdr agent read " + pane + " --source visible` returned nothing readable. This is not 'a fresh session'; it is no reading at all.")
	}
}

// nextReportEvidence is _report_evidence: "marker", "token <status> <state>" or "none".
func (a *app) nextReportEvidence(pane, rundir string) string {
	if isFile(doneMarker(rundir)) {
		return "marker"
	}
	info := a.nextAgentGet(pane)
	switch tok := jqRawOr(info, "", "result", "agent", "tokens", "done_status"); tok {
	case "done", "blocked":
		st := jqRawOr(info, "unknown", "result", "agent", "tokens", "done_state")
		if st == "" {
			st = "unknown"
		}
		return "token " + tok + " " + st
	}
	return "none"
}

// holdReport notes the report on pane BEFORE a send that opens its task again, and returns what takes its done_* labels
// off once the send landed: six readers trust them with no done marker on disk, so the new work read as finished. A report
// filed while the send waited has another done_at and stays. A failed clear only warns: the dispatch already happened.
func (a *app) holdReport(pane string) (clear func()) {
	info := a.nextAgentGet(pane)
	read, before := info != "", tokenOf(info, "done_at") // not info: the send below can last a turn
	return func() {
		failed := !read
		if before != "" {
			if now := a.nextAgentGet(pane); now == "" {
				failed = true
			} else if tokenOf(now, "done_at") == before {
				if a.nextHC(pane) {
					failed = hcExec(10*time.Second, []string{"label", pane, "hw_done_status=", "hw_done_state=", "hw_done_at="}).RC != 0
				} else { // herdr drops a null token whichever source wrote it (measured on herdr 0.9.5)
					_, rc := a.nextRPC("call", "pane.report_metadata",
						`{"pane_id":`+strconv.Quote(pane)+`,"source":"hw:retask","tokens":{"done_status":null,"done_state":null,"done_at":null}}`)
					failed = rc != 0
				}
			}
		}
		if failed {
			a.Warn("could not clear the done_* labels of the earlier report on " + pane + ": it may still read as finished")
		}
	}
}

// nextReportEvidenceExplain is _report_evidence_explain.
func (a *app) nextReportEvidenceExplain(pane, verdict, marker string) {
	if !strings.HasPrefix(verdict, "token") {
		return
	}
	f := strings.Fields(verdict)
	for len(f) < 3 {
		f = append(f, "")
	}
	a.Warn("no " + marker + ", but " + pane + "'s own tokens say the executor reported: done_status=" + f[1] + ", done_state=" + f[2])
	a.Warn("the report was made and its delivery to you failed — that is a transport fact, not an unfinished task")
}

// ── the missing pane ────────────────────────────────────────────────────────

// nextMissingPaneMessage is _next_missing_pane_message.
func (a *app) nextMissingPaneMessage(pane string) string {
	if a.nextHC(pane) {
		return "hc knows no live terminal " + pane + " (or `hc get` could not answer), so hw cannot re-task it"
	}
	generic := "herdr does not know pane " + pane + " (or herdr is unreachable on $HERDR_SOCKET_PATH)"
	panes, _ := herdrOut(0, "pane", "list")
	vals, perrE := jsonval.ParseStream([]byte(panes))
	perr := perrE != nil
	if perr || len(vals) == 0 {
		return generic
	}
	isArr := false
	found := false
	for _, v := range vals { // jq -e: the status is the last output's
		arr, ok := nextPath(v, "result", "panes")
		isArr = ok && arr.Kind == jsonval.VArr
		if !isArr {
			continue
		}
		for _, p := range arr.Arr {
			if id, ok := p.Get("pane_id"); ok && id.Kind == jsonval.VStr && id.S == pane {
				found = true
			}
		}
	}
	if !isArr {
		return generic
	}
	if found {
		return "herdr pane " + pane + " exists but has no agent record, so hw cannot re-task it"
	}
	if ev := a.nextAutoclosedRun(pane); ev != "" {
		return "pane " + pane + " belonged to completed " + ev + " and was launched with automatic close. Chaining is a launch-time decision: launch with `hw ... --keep-pane` when this executor must survive its report for `hw next`."
	}
	return generic
}

// nextAutoclosedScript is _next_autoclosed_run_for_pane's walk, run as bash runs it: python3 over the roots,
// loading bin/runenv.
const nextAutoclosedScript = `import importlib.machinery, importlib.util, json, os, sys

sys.dont_write_bytecode = True  # never a __pycache__ beside bin/runenv
pane = os.environ["HW_NEXT_PANE"]
roots = [r for r in os.environ.get("HW_NEXT_ROOTS", "").split("\n") if r]

# bin/runenv is the one reader of a run's env file; loaded, not re-implemented.
_loader = importlib.machinery.SourceFileLoader("runenv", os.environ["HW_RUNENV"])
runenv = importlib.util.module_from_spec(importlib.util.spec_from_loader("runenv", _loader))
_loader.exec_module(runenv)

def env_value(path, key):
    try:
        values = runenv.read(path, lenient=True, bare=True)
    except runenv.Unusable:
        return None
    return None if values is None else values.get(key)

def receipt_pane(path):
    found = None
    try:
        lines = open(path, encoding="utf-8")
    except OSError:
        return None
    with lines:
        for line in lines:
            try:
                rec = json.loads(line)
            except ValueError:
                continue
            if rec.get("key") == "pane" and rec.get("value"):
                found = rec["value"]
    return found

for root in roots:
    if not os.path.isdir(root):
        continue
    for directory, dirs, files in os.walk(root):
        if "receipt.jsonl" not in files or os.path.basename(os.path.dirname(directory)) != ".hw":
            continue
        if receipt_pane(os.path.join(directory, "receipt.jsonl")) != pane:
            continue
        if env_value(os.path.join(directory, "env"), "HW_CHAINING_ENABLED") != "0":
            continue
        if not any(os.path.isfile(os.path.join(directory, k)) for k in ("tab", "workspace")):
            continue
        seq = "1"
        try:
            raw = open(os.path.join(directory, "task"), encoding="utf-8").read()
            digits = "".join(c for c in raw if c.isdigit())
            if digits and digits != "0":
                seq = digits
        except OSError:
            pass
        marker = (os.path.join(directory, "done") if seq == "1" else
                  os.path.join(directory, "t" + seq, "done"))
        if not os.path.isfile(marker):
            continue
        project = env_value(os.path.join(directory, "env"), "HW_PROJECT") or "unknown-project"
        task = env_value(os.path.join(directory, "env"), "HW_TASK") or "unknown-task"
        print("%s:%s (run %s, task %s)" % (project, task, os.path.basename(directory), seq))
        raise SystemExit(0)
`

// nextAutoclosedRun is _next_autoclosed_run_for_pane: the completed, auto-closing run that owned the pane.
func (a *app) nextAutoclosedRun(pane string) string {
	roots := a.getenv("HW_NEXT_EVIDENCE_ROOTS")
	if roots == "" {
		roots = a.c.Work
		if derived := a.nextLaneRoots(); len(derived) > 0 {
			roots = a.c.Work + "\n" + strings.Join(derived, "\n")
		}
	}
	cmd := exec.Command("python3", "-")
	cmd.Stdin = strings.NewReader(nextAutoclosedScript)
	cmd.Env = append(os.Environ(), "HW_NEXT_PANE="+pane, "HW_NEXT_ROOTS="+roots, "HW_RUNENV="+a.nextBinDir()+"/runenv")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Run()
	return bashSub(out.String())
}

// ── stale hooks ─────────────────────────────────────────────────────────────

const nextStaleHookScript = `import json, os, re, shlex, shutil, sys

wt = sys.argv[1]

def find_commands(obj):
    out = []
    if isinstance(obj, dict):
        if obj.get("type") == "command" and isinstance(obj.get("command"), str):
            out.append(obj["command"])
        for v in obj.values():
            out.extend(find_commands(v))
    elif isinstance(obj, list):
        for v in obj:
            out.extend(find_commands(v))
    return out

def expand_known(cmd):
    for name in ("CLAUDE_PROJECT_DIR", "PWD"):
        cmd = cmd.replace("${" + name + "}", wt).replace("$" + name, wt)
    return cmd

def missing_binary(cmd):
    cmd = expand_known(cmd)
    try:
        tokens = shlex.split(cmd)
    except ValueError:
        return None
    while tokens and re.match(r'^[A-Za-z_][A-Za-z0-9_]*=', tokens[0]):
        tokens = tokens[1:]
    if not tokens:
        return None
    b = tokens[0]
    if "$" in b:
        return None
    if b.startswith("/"):
        ok = os.path.isfile(b) and os.access(b, os.X_OK)
    elif "/" in b:
        p = os.path.join(wt, b)
        ok = os.path.isfile(p) and os.access(p, os.X_OK)
    else:
        ok = shutil.which(b) is not None
    return None if ok else b

for path in sys.argv[2:]:
    try:
        with open(path, encoding="utf-8") as fh:
            data = json.load(fh)
    except (OSError, json.JSONDecodeError):
        continue
    seen = set()
    for cmd in find_commands(data):
        if cmd in seen:
            continue
        seen.add(cmd)
        binname = missing_binary(cmd)
        if binname:
            print(f"{path}\t{cmd}\t{binname}")
`

// nextRefuseIfStaleHooks is _refuse_if_stale_hooks for `hw next` (no main checkout, no base, and nothing this
// route created to roll back): it returns when the worktree's hook settings are sound and dies otherwise.
func (a *app) nextRefuseIfStaleHooks(wt string) {
	var files []string
	for _, f := range []string{wt + "/.claude/settings.json", wt + "/.claude/settings.local.json"} {
		if isFile(f) {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return
	}
	cmd := exec.Command("python3", append([]string{"-", wt}, files...)...)
	cmd.Stdin = strings.NewReader(nextStaleHookScript)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = a.Err
	if err := cmd.Run(); err != nil {
		panic(proc.ExitNow{Code: proc.ExitStatus(err)}) // `report="$(…)"` under set -e
	}
	report := bashSub(out.String())
	if report == "" {
		return
	}
	lines := strings.Split(report, "\n")
	var fs []string
	for _, l := range lines {
		f, _, _ := strings.Cut(l, "\t")
		fs = append(fs, f)
	}
	list := strings.Join(nextSortedUnique(fs), " ")
	each := func() {
		for _, l := range lines {
			f := strings.SplitN(l, "\t", 3)
			for len(f) < 3 {
				f = append(f, "")
			}
			a.Warn("  " + f[0] + ": '" + f[1] + "' -> '" + f[2] + "' not found")
		}
	}
	a.Warn("this worktree's VERSIONED hook settings invoke a binary hw cannot find on this machine:")
	each()
	if _, err := os.Stat(wt + "/.git"); err != nil {
		a.Die("refusing to hand a brief to " + wt + ": its versioned hook settings (" + list + ") invoke a binary that is not on PATH — see above. " + wt + " is not a git worktree (no .git), so there is no branch to merge and nothing to remove with `git worktree remove`. Fix the file(s) directly, or dispatch under a task name with no existing directory so hw builds a real worktree.")
	}
	branch, _ := nextGitOut(wt, "symbolic-ref", "--short", "HEAD")
	_ = branch
	a.Die("refusing to hand a brief to " + wt + ": its versioned hook settings (" + list + ") invoke a binary that is not on PATH — see above. This branch predates the cleanup that dropped it. Fix: git -C '" + wt + "' merge <this lane's base branch> — brings the base's current settings into this branch. Or start over: remove the worktree AND its branch — both, or the next dispatch reuses the branch and hits this same refusal again — then dispatch again so hw builds a fresh worktree off the base.")
}

// ── the ledger (lib/hw/ledger.sh) ───────────────────────────────────────────

// nextBriefSha is the git blob hash the ledger records for a brief ("" when there is none or git cannot hash it).
func nextBriefSha(brief string) string {
	if brief == "" || !isFile(brief) {
		return ""
	}
	out, err := exec.Command("git", "hash-object", "--", brief).Output()
	if err != nil {
		return ""
	}
	return bashSub(string(out))
}

func (a *app) nextLedgerDir() string {
	return a.nextEnvOr("HW_LEDGER_DIR", nextOr(a.c.Work, a.c.Home+"/work")+"/.hw-ledger")
}

// nextDeliveredBriefSha is the brief_sha the ledger holds for the run's current task (s.seq) — what that task was handed
// ("" when the ledger has no such line, or it was a task text).
func (a *app) nextDeliveredBriefSha(s *nextState) string {
	proj := a.nextEnvVal(s.rundir, "HW_PROJECT")
	if proj == "" {
		return ""
	}
	rows, _, _ := ledgerRecs(a.nextLedgerDir() + "/" + proj + ".jsonl")
	run := nextBasename(s.rundir)
	for i := len(rows) - 1; i >= 0; i-- { // the last line for this run and seq is what the task was handed
		r := rows[i]
		if v := ledgerGet(r, "run"); v.Kind == jsonval.VStr && v.S == run && ledgerSeq(r).S == s.seq {
			if v := ledgerGet(r, "brief_sha"); v.Kind == jsonval.VStr {
				return v.S
			}
			return ""
		}
	}
	return ""
}

// nextLedger is _ledger_next: one JSONL line for this re-task, the lane and task from the run, the brief from
// the call (and committed to the brain's main first, when it is one of its briefs and is not).
func (a *app) nextLedger(pane, rundir, seq, brief string, delivered bool) {
	run := nextBasename(rundir)
	proj := a.nextEnvVal(rundir, "HW_PROJECT")
	task := a.nextEnvVal(rundir, "HW_TASK")
	if brief != "" {
		task = strings.TrimSuffix(nextBasename(brief), ".md")
	}
	if proj == "" || task == "" { // # MUTATION-ANCHOR: 862-G30
		return
	}
	model := nextDispatchModel(rundir)
	effort := nextDispatchEffort(rundir)
	vendor := a.nextEnvVal(rundir, "HW_EXECUTOR_VENDOR")
	// the pane's own subagent model, from its env; no line there means it inherits (bash `SUBAGENT_MODEL=${…:-inherit}`)
	subagent := a.nextEnvVal(rundir, "CLAUDE_CODE_SUBAGENT_MODEL")
	if subagent == "" {
		subagent = "inherit"
	}
	commit := a.nextCommitBrief(brief, proj, task)
	// _ledger_dispatch
	sha := nextBriefSha(brief)
	base := a.c.T.Get(proj, "base")
	dir := a.nextLedgerDir()
	f := dir + "/" + proj + ".jsonl"
	if os.MkdirAll(dir, 0o777) != nil {
		a.Warn("ledger: cannot create " + dir + "; this dispatch is NOT recorded")
		return
	}
	n, _ := strconv.ParseInt(seq, 10, 64)
	nul := func(s string) *jsonval.Jval {
		if s == "" {
			return &jsonval.Jval{Kind: jsonval.VNull}
		}
		return jsonval.Jstr(s)
	}
	obj := &jsonval.Jval{Kind: jsonval.VObj, Obj: []jsonval.Member{
		{K: "v", V: &jsonval.Jval{Kind: jsonval.VNum, S: "1"}}, {K: "ts", V: jsonval.Jstr(nextDateUTC())}, {K: "lane", V: jsonval.Jstr(proj)}, {K: "task", V: jsonval.Jstr(task)},
		{K: "run", V: jsonval.Jstr(run)}, {K: "seq", V: &jsonval.Jval{Kind: jsonval.VNum, S: strconv.FormatInt(n, 10)}},
		{K: "brief", V: nul(brief)}, {K: "brief_sha", V: nul(sha)}, {K: "brief_commit", V: nul(commit)},
		{K: "account", V: jsonval.Jstr(a.getenv("ACCOUNT"))}, {K: "model", V: jsonval.Jstr(model)}, {K: "effort", V: jsonval.Jstr(effort)}, {K: "vendor", V: jsonval.Jstr(vendor)},
		{K: "base", V: jsonval.Jstr(base)}, {K: "subagent_model", V: jsonval.Jstr(nextSubagentModelReceipt(vendor, subagent))},
		{K: "pane", V: jsonval.Jstr(pane)}, {K: "rundir", V: jsonval.Jstr(rundir)},
		{K: "delivered", V: &jsonval.Jval{Kind: jsonval.VBool, B: delivered}},
	}}
	fh, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		a.Warn("ledger: could not append to " + f + "; this dispatch is NOT recorded")
		return
	}
	defer fh.Close()
	fh.WriteString("\n" + obj.ToJSON() + "\n")
}

// nextSubagentModelReceipt is _subagent_model_receipt_value as _ledger_next calls it, with AGENT the run's vendor and
// SUBAGENT_MODEL the run's CLAUDE_CODE_SUBAGENT_MODEL: only claude reads it, and `inherit` exports nothing.
func nextSubagentModelReceipt(vendor, model string) string {
	if vendor != "claude" {
		if vendor == "" {
			vendor = "unknown"
		}
		return "NOT APPLIED — " + vendor + " does not read CLAUDE_CODE_SUBAGENT_MODEL (asked: " + model + ")"
	}
	if model != "" && model != "inherit" {
		return model
	}
	return "inherit"
}

func nextOr(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// nextDispatchEffort is _next_dispatch_effort's reading for the ledger: the `effort=` value, the manifest's
// tail from its first `  ` taken off.
func nextDispatchEffort(rundir string) string {
	b, err := os.ReadFile(rundir + "/dispatch")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		t := strings.TrimLeft(l, " \t\v\f\r")
		if !strings.HasPrefix(t, "effort=") {
			continue
		}
		line := t[len("effort="):]
		if m := nextReMark.FindStringIndex(line); m != nil {
			line = line[:m[0]]
		}
		return line
	}
	return ""
}

// nextCommitBrief is _ledger_commit_brief: a brief of the brain's own (<brain>/*/briefs/*.md), committed to
// its main by the private-index recipe when it is not, or the last commit that touched it when it is clean.
func (a *app) nextCommitBrief(brief, proj, task string) string {
	if brief == "" || !isFile(brief) {
		return ""
	}
	dir, err := nextPhysDir(nextDirname(brief))
	if err != nil {
		return ""
	}
	abs := dir + "/" + nextBasename(brief)
	brain, err := nextPhysDir(a.c.Brain)
	if err != nil {
		brain = ""
	}
	rel0 := strings.TrimPrefix(abs, brain+"/")
	if brain == "" || rel0 == abs || !nextBriefShape(rel0) {
		return ""
	}
	topOut, err := nextGitOut(a.c.Brain, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	top, err := nextPhysDir(bashSub(topOut))
	if err != nil {
		return ""
	}
	rel := strings.TrimPrefix(abs, top+"/")
	if rel == abs {
		return ""
	}
	dirty, err := nextGitOut(top, "status", "--porcelain", "--", rel)
	if err != nil {
		return ""
	}
	if bashSub(dirty) == "" {
		c, _ := nextGitOut(top, "log", "-1", "--format=%H", "--", rel)
		return bashSub(c)
	}
	branch, _ := nextGitOut(top, "symbolic-ref", "--short", "-q", "HEAD")
	branch = bashSub(branch)
	if branch != "main" {
		b := branch
		if b == "" {
			b = "a detached HEAD"
		}
		a.Warn("brief " + rel + " is not committed and the brain checkout is on '" + b + "', not main: left uncommitted")
		return ""
	}
	oldOut, err := nextGitOut(top, "rev-parse", "-q", "--verify", "refs/heads/main")
	if err != nil {
		return ""
	}
	old := bashSub(oldOut)
	idxf, err := os.CreateTemp(a.nextEnvOr("TMPDIR", "/tmp"), "hw-brief-idx.")
	if err != nil {
		return ""
	}
	idx := idxf.Name()
	idxf.Close()
	os.Remove(idx)
	blobOut, err := nextGitOut(top, "hash-object", "-w", "--", rel)
	if err != nil {
		os.Remove(idx)
		a.Warn("brief commit: could not hash " + rel)
		return ""
	}
	blob := bashSub(blobOut)
	mode := "100644"
	if nextExecutable(abs) {
		mode = "100755"
	}
	gidx := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", top}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+idx)
		var out bytes.Buffer
		cmd.Stdout = &out
		err := cmd.Run()
		return out.String(), err
	}
	built := false
	if _, err := gidx("read-tree", old); err == nil {
		if _, err := gidx("update-index", "--add", "--cacheinfo", mode+","+blob+","+rel); err == nil {
			built = true
		}
	}
	newtree := ""
	if built {
		out, err := gidx("write-tree")
		if err != nil {
			built = false
		}
		newtree = bashSub(out)
	}
	if !built {
		os.Remove(idx)
		a.Warn("brief commit: could not build the private index for " + rel + "; left uncommitted")
		return ""
	}
	os.Remove(idx)
	changed, _ := nextGitOut(top, "diff-tree", "-r", "--name-only", old+"^{tree}", newtree)
	if bashSub(changed) != rel {
		a.Warn("brief commit REFUSED: the tree it built differs from HEAD in more than " + rel + "; left uncommitted")
		return ""
	}
	cOut, err := nextGitOut(top, "commit-tree", newtree, "-p", old, "-m", "docs(briefs): "+nextOr(proj, "lane")+"/"+nextOr(task, "task")+" brief, committed at dispatch")
	if err != nil {
		a.Warn("brief commit: commit-tree failed (is user.name/user.email set?); " + rel + " left uncommitted")
		return ""
	}
	c := bashSub(cOut)
	if nextGit(top, "update-ref", "refs/heads/main", c, old) != nil {
		a.Warn("brief commit: main moved while the commit was being written; " + rel + " left uncommitted (nothing was undone)")
		return ""
	}
	if nextGit(top, "reset", "-q", "--", rel) != nil {
		a.Warn("brief commit: committed, but 'git reset -- " + rel + "' failed on the real index; run it by hand")
	}
	short := c
	if len(short) > 8 {
		short = short[:8]
	}
	a.Ok("brief committed at dispatch: " + short + " (" + rel + ")")
	return c
}

// nextBriefShape is the case pattern */briefs/*.md under the brain (a `*` crosses slashes).
func nextBriefShape(rel string) bool {
	i := strings.Index(rel, "/briefs/")
	return i >= 0 && strings.HasSuffix(rel[i+len("/briefs/"):], ".md") && len(rel[i+len("/briefs/"):]) >= 3
}

// nextPhysDir is `cd <dir> && pwd -P`.
func nextPhysDir(d string) (string, error) {
	abs, err := filepath.Abs(d)
	if err != nil {
		return "", err
	}
	if !isDir(abs) {
		return "", os.ErrNotExist
	}
	return filepath.EvalSymlinks(abs)
}

// nextLiveExecutor is the one live executor pane of <lane> <task>: the pane each of the task's runs recorded, kept when the
// mux still knows it. "" and a refusal naming the candidates when there are none or more than one.
func (a *app) nextLiveExecutor(lane, task string) (pane, refusal string) {
	base := a.c.LanePath(lane, "worktree", task)
	if base == "" || !isDir(base+"/.hw") {
		base = a.c.Work + "/" + lane + "/" + task
	}
	var live, seen []string
	for _, id := range RunIDs(base + "/.hw") {
		p, _ := runstate.Pane(base + "/.hw/" + id)
		if p == "" || slices.Contains(seen, p) {
			continue
		}
		seen = append(seen, p)
		if a.nextAgentGet(p) != "" {
			live = append(live, p)
		}
	}
	switch len(live) {
	case 1:
		return live[0], ""
	case 0:
		if len(seen) == 0 { // no such task: the lane was a mistake for a pane
			return "", nextPaneMistake
		}
		return "", "hw next " + lane + " " + task + ": no live executor — the panes its runs recorded (" + strings.Join(seen, ", ") + ") are gone; for a re-task pass --brief <path>"
	}
	return "", "hw next " + lane + " " + task + " is ambiguous: live executors " + strings.Join(live, ", ") + " — name the pane"
}
