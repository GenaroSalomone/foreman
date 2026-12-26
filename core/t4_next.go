package main

// hw next — re-task a live executor (lib/hw/next.sh, cmd_next and its _next_* helpers), byte for byte.
//
// The helpers cmd_next reaches in bin/hw, lib/hw/ledger.sh, bin/invoker-common.sh and the bash state witness are
// in t4_next_*.go under next… names (see t4_next_util.go): the gate (witness_wait, the question modal, the
// route), the message (the preamble, the epistemic safeguard, the authorization, the brief
// (its frontmatter), the run (env, markers, lease, receipt, ledger) and the refusals. The external commands
// are the bash's, in the bash's order, with the bash's argv: herdr, herdr-rpc, curl, git, channel-send,
// security, python3 (the two walks bash runs in Python, run verbatim), bin/runenv for a damaged env.

import (
	"hwcore/internal/runstate"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"hwcore/internal/mux"

	"hwcore/internal/proc"
)

// nextState is cmd_next's locals, and the globals its helpers set.
type nextState struct {
	pane, brief, text, waitMS string
	force, dry                bool

	info, cwd, vendor, status string
	rundir, wtdir             string
	reopened                  bool
	reopenedMarker            string
	requestedBy               string
	authorizes                []string
	seq, marker               string

	route, target, endpoint string
}

const nextPaneMistake = "hw next takes a PANE (e.g. t2xx); for a re-task pass --brief <path>"

// nextNamesABrief: the task text is one bare token that names a brief, `<brain>/<lane>/briefs/<token>.md`.
func (a *app) nextNamesABrief(text string) bool {
	if text == "" || strings.ContainsAny(text, " \t\n/*?[\\") || strings.HasPrefix(text, ".") {
		return false
	}
	m, _ := filepath.Glob(a.c.Brain + "/*/briefs/" + text + ".md")
	return len(m) > 0
}

func (a *app) cmdNext() int {
	// `hw next -h|--help` is the `commands` topic of help (bin/hw: exec "$0" help commands).
	if len(a.args) > 0 && (a.args[0] == "-h" || a.args[0] == "--help") {
		a.args = []string{"commands"}
		a.cmdHelp()
		return 0
	}
	s := &nextState{}
	args := a.args
	if len(args) > 0 {
		s.pane, args = args[0], args[1:]
	}
	if s.pane == "" {
		a.Die("usage: hw next <executor-pane> [--force] [--dry-run] \"<next task>\" | --brief <path>  (flags may appear before or after the task text). Exit 0 means DELIVERED and the counter advanced; every refusal — a gate that would not open, an unknown pane, a task that has not reported — exits 1 and moves nothing.")
	}
	if a.c != nil && a.c.T != nil && a.c.T.Known(s.pane) { // `hw next setup <task>`: a LANE where the PANE goes (twice in 17 h, retro 12-06)
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			a.Die(nextPaneMistake)
		}
		pane, why := a.nextLiveExecutor(s.pane, args[0])
		if why != "" {
			a.Die(why)
		}
		a.Info("hw next " + s.pane + " " + args[0] + " → " + pane)
		s.pane, args = pane, args[1:]
	}
	if why := mux.OutsideAppRefusal(a.getenv, s.pane); why != "" {
		a.Die(why)
	}
	needVal := func() string {
		if len(args) < 2 {
			a.Die(args[0] + " needs a value")
		}
		v := args[1]
		args = args[2:]
		return v
	}
	addText := func(t string) {
		if s.text != "" {
			s.text += " " + t
		} else {
			s.text = t
		}
	}
loop:
	for len(args) > 0 {
		switch w := args[0]; {
		case w == "--brief":
			s.brief = needVal()
		case w == "--force":
			s.force = true
			args = args[1:]
		case w == "--dry-run":
			s.dry = true
			args = args[1:]
		case w == "--wait-ms":
			a.Die("hw next --wait-ms was removed in 2.0 — use: HW_NEXT_WAIT_MS=<ms>")
		case w == "--sdd":
			needVal()
			a.Warn(sddRemoved("hw next --sdd"))
		case w == "--allow-stale-hooks":
			a.Die("hw next --allow-stale-hooks was removed in 2.0 — use: git merge <this lane's base branch> in the worktree, then run hw next again")
		case w == "--":
			if len(args) > 1 {
				addText(strings.Join(args[1:], " "))
			}
			break loop
		case strings.HasPrefix(w, "-"):
			a.Die("unknown option: " + w)
		default: // a flag is valid in ANY position relative to the task text
			addText(w) // # MUTATION-ANCHOR: 862-G04
			args = args[1:]
		}
	}

	s.info = a.nextAgentGet(s.pane)
	if s.info == "" {
		a.Die(a.nextMissingPaneMessage(s.pane))
	}
	s.cwd = jqRawOr(s.info, "", "result", "agent", "cwd")
	s.vendor = jqRawOr(s.info, "", "result", "agent", "agent")
	s.status = jqRawOr(s.info, "", "result", "agent", "agent_status")
	if s.cwd == "" {
		a.Die("herdr reports no cwd for " + s.pane + ", so hw cannot find its run directory")
	}
	rundir, found := nextRunDir(s.cwd)
	if !found {
		a.Die("no hw run directory at or above " + s.cwd + " — that pane was not launched by hw, so it has no task state to advance")
	}
	s.rundir = rundir

	if s.brief == "" && a.nextNamesABrief(s.text) { // `hw next t2xx <task>`: that task's brief in the pane's lane
		lane, _ := a.nextRunEnv(s.rundir, "HW_PROJECT", true)
		own := a.c.Brain + "/" + lane + "/briefs/" + s.text + ".md"
		if lane == "" || !isFile(own) {
			a.Die(nextPaneMistake)
		}
		s.brief, s.text = own, ""
	}
	if s.brief != "" {
		if s.text != "" {
			a.Die("pass a brief or a task text, not both")
		}
		if !nextReadable(s.brief) {
			a.Die("cannot read brief: " + s.brief)
		}
		b, err := os.ReadFile(s.brief)
		if err != nil { // `text="$(cat "$brief")"` under set -e: cat's own words, and the run ends
			a.nextCatFailed(s.brief, err)
		}
		s.text = bashSub(string(b))
	}
	if s.text == "" {
		a.Die("the next task is empty — there is nothing to send")
	}
	if s.brief != "" && (nextFmValue("release", s.brief) != "" || nextFmValue("rehearsal-of", s.brief) != "") {
		a.Die("a release: prod / rehearsal-of brief is dispatched, not re-tasked: its env diff, screens and QA are pinned by the dispatch (t5_release.go). NOTHING was sent.")
	}
	requested, entries, ok := a.nextAuthorization(s.brief)
	if !ok {
		a.Die("the re-task brief's authorization was refused above. NOTHING was sent.")
	}
	s.requestedBy, s.authorizes = requested, entries
	// THE REVIEW THE NEW BRIEF CHOSE is checked here too, before anything is sent: a bad value, or `plugins` with
	// nothing to name, refuses the re-task exactly as the launch does.
	a.nextRoundGate(s.brief, s.rundir)
	if s.brief != "" {
		a.nextReviewGate(s.brief)
		a.nextRetiredKeys(s.brief) // # MUTATION-ANCHOR: 862-G31
	}

	a.nextSetupIntake(s.brief, s.rundir, s.dry)
	s.reopenedMarker = runstate.Current(s.rundir) + "/reopened"
	s.reopened = isFile(s.reopenedMarker) // hw revive takes the done marker away with the reopen, so the marker alone says it

	s.wtdir = nextDirname(nextDirname(s.rundir))
	if !isDir(s.wtdir) {
		s.wtdir = s.cwd
	}
	a.nextRefuseIfStaleHooks(s.wtdir)
	// The model check of `hw next`, and the same ONE effort check the dispatch runs (t5_vendor_agent.go
	// modelEffortSuffixRefusal): a pane launched with a level inside its model id had that level dropped, and re-tasking
	// it would carry the loss forward in silence. A dispatch no longer produces such a model, so this only ever speaks
	// about a dispatch that predates the refusal — and it names the flag the level belongs in.
	model := nextDispatchModel(s.rundir)
	if msg := modelEffortSuffixRefusal(model, "the model this pane was launched with"); msg != "" {
		a.Die(msg)
	}
	a.nextCheckBriefModel(s.brief, s.pane, model)
	a.nextCheckBriefEffort(s.brief, s.vendor, s.pane, nextDispatchEffort(s.rundir))
	a.nextCheckBriefPlugins(s.brief, s.vendor, s.pane, s.rundir)

	a.nextReportPaneContext(s.pane)

	if s.waitMS == "" {
		s.waitMS = a.getenv("HW_NEXT_WAIT_MS")
		if s.waitMS == "" {
			s.waitMS = a.nextWaitFromRun(s.rundir)
		}
		if s.waitMS == "" {
			s.waitMS = "90000"
		}
	}
	if s.waitMS == "" || strings.Trim(s.waitMS, "0123456789") != "" {
		a.Die("HW_NEXT_WAIT_MS must be a positive integer in milliseconds (got: " + s.waitMS + ")")
	}
	waitMS, _ := nextArith(s.waitMS)

	s.seq = ""
	if nextReadable(s.rundir + "/task") {
		s.seq = nextTaskDigits(s.rundir)
	}
	if s.seq == "" || s.seq == "0" {
		s.seq = "1"
	}
	s.marker = doneMarker(s.rundir)

	// An unreported task is not a finished one (_report_evidence: the marker, or the pane's done tokens).
	unreported := !isFile(s.marker) && !s.reopened && !s.force
	if unreported { // # MUTATION-ANCHOR: 862-G07
		ev := a.nextReportEvidence(s.pane, s.rundir)
		if strings.HasPrefix(ev, "token") {
			a.nextReportEvidenceExplain(s.pane, ev, s.marker)
			a.Info("proceeding without --force; read its report with: herdr agent get " + s.pane)
		} else {
			a.Die("task " + s.seq + " of " + nextBasename(s.rundir) + " has not reported: no " + s.marker + ", and " + s.pane + " publishes no done token either — so there is no evidence it finished, from either source. Wait for its done-invoker, or override with --force if you are deliberately re-tasking an executor that will never report.")
		}
	}

	// The route, resolved BEFORE the gate so a dry run proves it too.
	a.nextResolveRoute(s)

	nextSeq, _ := nextArith(s.seq)
	nextSeqS := strconv.FormatInt(nextSeq+1, 10)

	if s.dry {
		return a.nextDryRun(s, nextSeqS, waitMS)
	}

	// The brief the pane is already running is not sent again: no wait can make it a different task. Only a pane the gate
	// would wait on is refused; an idle one (a report whose marker never arrived) may be sent it.
	if unreported && s.status != "idle" && s.status != "done" && !nextFinishedStaleStuck(s.info) {
		if sha := nextBriefSha(s.brief); sha != "" && sha == a.nextDeliveredBriefSha(s) {
			a.Die("task " + s.seq + " of " + nextBasename(s.rundir) + " is already this brief (" + s.brief + ", delivered to " + s.pane + ", which is still busy with it). NOTHING was sent and the counter did NOT move: do not resend it. Wait for its done-invoker, or re-run with --force if you deliberately mean to send it again.")
		}
	}

	// Gate BEFORE the counter moves.
	var w nextWitness
	gateRC := 0
	if nextFinishedStaleStuck(s.info) {
		a.Info(s.pane + " already reported with delivered completion tokens; ignoring its stale blocked/stuck lifecycle token and re-tasking without --force.")
	} else {
		gateRC = a.nextWitnessWait(s.pane, waitMS, &w) // # MUTATION-ANCHOR: 862-G08
	}
	if gateRC != 0 {
		busy := a.nextAgentGet(s.pane)
		if nextFinishedStaleStuck(busy) {
			a.Info(s.pane + " reported while the gate was checking it; delivered completion tokens now prove blocked/stuck is stale. Re-tasking without --force.")
			a.nextResolveRoute(s)
			return a.nextDeliver(s, nextSeqS)
		}
		if gateRC == 6 {
			a.Warn(w.detail)
			a.Die(s.pane + " is waiting for a PERSON, not for time: it is blocked on a prompt (see above). The task counter did NOT move and nothing was sent. Answer that prompt on the pane — or have " + a.nextOperator() + " answer it — and re-run this identical hw next. Do not raise the budget and do not reach for --force: neither answers a question.")
		}
		if w.detail != "" {
			a.Warn("cross-check: " + w.detail)
		}
		a.Die(nextBusyMessage(s.pane, waitMS, busy))
	}
	return a.nextDeliver(s, nextSeqS)
}

// nextReadable is `[ -r <path> ]`.
func nextReadable(p string) bool {
	_, err := os.Stat(p)
	if err != nil {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// nextCatFailed is `text="$(cat "$brief")"` failing under set -e: cat's message, and bin/hw ends with 1.
func (a *app) nextCatFailed(path string, err error) {
	msg := "Is a directory"
	if pe, ok := err.(*os.PathError); ok && !isDir(path) {
		msg = nextStrerror(pe.Err)
	}
	a.Err.Write([]byte("cat: " + path + ": " + msg + "\n"))
	panic(proc.ExitNow{Code: 1})
}

func nextStrerror(e error) string {
	s := e.Error()
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func nextDirname(p string) string {
	if i := strings.LastIndexByte(strings.TrimRight(p, "/"), '/'); i > 0 {
		return strings.TrimRight(p[:i], "/")
	} else if i == 0 {
		return "/"
	}
	return "."
}

func nextBasename(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// nextHerdrSub is `$(herdr <args> 2>/dev/null || true)`.
func nextHerdrSub(args ...string) string {
	out, _ := herdrOut(0, args...)
	return bashSub(out)
}
