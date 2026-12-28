package invokers

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hwcore/internal/mux"
	"hwcore/internal/runstate"
)

// RunTmpDir is the name of a per-run scratch directory directly under $HW_ARTIFACTS that the done count skips. hw no longer
// puts the executor's TMPDIR there (it is outside the repo now, core/run_tmp.go); runs dispatched before that still have one.
const RunTmpDir = "tmp"

const (
	doneMaxChars = 900
	doneTTLMs    = "86400000"
	doneChunks   = 7

	exitDeliveredNotClosed = 4
	exitDeliveryUncertain  = 5
	exitHeldForRuling      = 6
)

// doneUsage is the one-line shape a call with no argument prints; --help prints doneHelp, which starts with it.
const doneUsage = "Usage: done-invoker [--blocked] [--retask] \"<one paragraph>\" (at most 900 characters, counted as characters; artifacts are counted from $HW_ARTIFACTS, do not pass them)"

// doneHelp is what `done-invoker --help` prints: every shape it takes, and what --check does. A run that met an
// "unknown option: --help" (2026-11-04) asked for exactly this and got a refusal instead.
const doneHelp = doneUsage + `

FLAGS
  --blocked    file the task as blocked instead of done: only the summary and the engram id are checked. This is the
               close for work that did not meet a requirement: a done is refused while checks.md has a fail row
  --retask     claim the next task number, when the brainer re-tasked you WITHOUT hw next moving the counter
  --check      run every close gate the real call would run and print what they accept or refuse, WITHOUT
               delivering a report, writing the done marker or closing the pane. It validates the summary's
               900-character limit, checks.md (one row per requirement of the brief, verdict exactly pass,
               fail or unresolved; a fail row refuses a done, it closes --blocked), a brief's declared design boundary, and the plugin review proof.
               Same flags and summary as the real call: run it first, because a refusal found there costs nothing.
  --help, -h   this text, wherever it stands among the flags

EXIT CODES, because callers branch on them:
  0   reported (done, or blocked with the pane kept); with --check, every gate accepts
  1   NOT reported: a gate refused. Nothing was sent and no marker written; the message says what clears it.
  4   reported and SAFE, but the task's tab could not be closed. Do NOT re-run; close it with hw done.
  5   delivery PENDING: admitted, not confirmed yet. Do NOT re-run; the delivery settler says if it did not land.
  6   HELD FOR A RULING: the brainer queued one with hw ruling. Nothing was reported; act on it, then run again.
  64  no argument at all: the usage is printed
  130 killed by SIGINT, 143 by SIGTERM
`

// DoneReportHead opens a done report and nothing else: the delivery settler announces no landing of one.
const DoneReportHead = "[executor finished "

// reportMarkerNote names the marker the "already notified" refusal found: a `done` marker (blocked-waiting, the other kind, has its own
// refusal above) and when it was written, and, when `hw ruling` or `hw revive` reopened this task before it, that the report is the one filed AFTER the
// ruling (a blocked -> ruling -> done cycle read as a second completion cost an ask and three calls, retro 2026-12-02).
func reportMarkerNote(stateDir string) string {
	const stamp = "2006-01-02T15:04:05Z"
	note := "marker " + stateDir + "/done, a DONE report"
	if b, err := os.ReadFile(stateDir + "/done"); err == nil && strings.HasPrefix(string(b), "state=uncertain") {
		note += " whose delivery was not confirmed"
	}
	if st, err := os.Stat(stateDir + "/done"); err == nil {
		note += " written " + st.ModTime().UTC().Format(stamp)
	}
	rows := runstate.Resumes(stateDir)
	if n := len(rows); n > 0 {
		epoch, _, _ := strings.Cut(rows[n-1], " ")
		sec, _ := strconv.ParseInt(epoch, 10, 64)
		at := time.Unix(sec, 0).UTC().Format(stamp)
		if runstate.Revived(rows, n-1) {
			note += "; hw revive reopened this task at " + at + ", so this is the report filed after it"
		} else {
			rulings := n - strings.Count(strings.Join(rows, "\n"), runstate.RevivedRow)
			note += "; a ruling resumed this task " + itoa(rulings) + " time(s), the last at " + at + ", so this is the report filed after it, not a --blocked one"
		}
	}
	return note
}

// Done is bin/done-invoker.
func Done(c *Ctx, args []string) int {
	c.Prog = "done-invoker"
	var kickBlocked bool
	rc := c.finish(c.exitCode(c.done(args, &kickBlocked)))
	// The reporting guard and lock are gone. This best-effort projection is
	// not a cleanup: SIGTERM must be able to exit without running it again.
	if rc == 0 && kickBlocked {
		c.cockpitKick()
	}
	return rc
}

func notClosed(format string, a ...any) *Die {
	return &Die{Msg: sprintf(format, a...), Code: exitDeliveredNotClosed}
}

var engramIDRe = regexp.MustCompile(`#[0-9]+`)
var engramWriteTimeoutRe = regexp.MustCompile(`^Engram write missing: (?:mem_save|mem_update|mem_session_summary) (.+) \(MCP request timed out after [1-9][0-9]*ms\)$`)

var summaryFenceRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// Set the declaration aside so Findings normalization cannot change what the gate and the brainer see.
func splitEngramWriteTimeout(summary string) (body, declaration string) {
	lines := strings.Split(summary, "\n")
	var fence string
	for i, line := range lines {
		if mark := summaryFenceRe.FindStringSubmatch(line); mark != nil {
			if fence == "" {
				fence = mark[1]
			} else if strings.HasPrefix(mark[1], fence) && strings.TrimSpace(mark[2]) == "" {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		if match := engramWriteTimeoutRe.FindStringSubmatch(line); match != nil && strings.TrimSpace(match[1]) != "" {
			return strings.Join(append(lines[:i], lines[i+1:]...), "\n"), line
		}
	}
	return summary, ""
}

func hasNonSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if !posixSpace(s[i]) {
			return true
		}
	}
	return false
}

// laneEngram is `lane_get <project> engram` ("" for a lane the table does not have, or a table that does not load).
func (c *Ctx) laneEngram(project string) string {
	return tableEngram(c.laneTableDoc(), project) // a nil table has no lanes
}

func (c *Ctx) done(args []string, kickBlocked *bool) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		c.printf(c.Stdout, "%s\n", doneHelp)
		return nil
	}
	c.loadRoots()

	status := "done"
	retask := false
	checkOnly := false
loop:
	for len(args) > 0 {
		switch args[0] {
		case "--blocked":
			status = "blocked"
		case "--done":
		case "--retask":
			retask = true
		case "--check":
			checkOnly = true
		case "--help", "-h": // anywhere among the flags, not only first: that is how a run met "unknown option: --help"
			c.printf(c.Stdout, "%s\n", doneHelp)
			return nil
		default:
			break loop
		}
		args = args[1:]
	}

	if len(args) > 0 {
		switch {
		case args[0] == "--":
			args = args[1:]
		case args[0] == "-":
		case strings.HasPrefix(args[0], "-"):
			c.exitSpoken = true // nothing was attempted: the piped-exit-code paragraph would bury the one line that says what to do
			return die("unknown option: %s — done-invoker takes --blocked, --retask, --check and --help (done-invoker --help)", args[0])
		}
	}

	c.checking = checkOnly // the exit footer of a refused rehearsal must not read as a failed delivery
	var summary string
	if len(args) > 0 && args[0] == "-" {
		if len(args) != 1 { // 135-M02
			return die("the summary was given on argv AND as '-' for stdin — pass it ONE way, not both")
		}
		if c.StdinTTY {
			return die("'-' reads the summary from stdin, but stdin is a terminal — pipe or redirect the text in")
		}
		var b []byte
		var err error
		if c.Stdin != nil {
			b, err = io.ReadAll(c.Stdin)
		}
		if err != nil {
			return die("could not read the summary from stdin")
		}
		summary = strings.TrimRight(string(b), "\n")
		if !hasNonSpace(summary) {
			return die("stdin for '-' produced no bytes — an empty summary delivered would be worse than this refusal. NOTHING was sent or marked.")
		}
	} else {
		if len(args) < 1 {
			return die("usage: done-invoker [--blocked] [--retask] [--check] \"<one paragraph>\" | done-invoker [--blocked] [--retask] [--check] - (reads the paragraph from stdin)")
		}
		summary = strings.Join(args, " ")
		if !hasNonSpace(summary) {
			return die("summary is empty. A completion report needs a substantive one-paragraph pointer to what was established and its engram ids; zero artifacts is valid, an empty summary is not. NOTHING was sent or marked.")
		}
	}

	// --check validates and delivers nothing: it takes no run lock, and it does not need a brainer address.
	var reportingMarker string
	retaskKept := false  // set once the report is queued or admitted: only then the --retask counter stays moved
	brainerGone := false // the hc brainer this report is for is closed: it is queued, not failed
	if checkOnly {
		c.adoptEnvFile()
	} else {
		if c.has("HW_INVOKER_PANE") && c.get("HW_INVOKER_PANE") == "" { // 68-M01 68-M02
			return die("HW_INVOKER_PANE is set and EMPTY, so this call has been told there is no brainer to reach. REFUSING before the run lock, any counter and any delivery: nothing was sent, no ask was spent and no marker was written. That is deliberate — an explicitly empty address is how a test or a smoke run makes the live channel unreachable, and honouring it is why a probe can no longer reach a real brainer by accident (2026-09-02). To report for real, UNSET it (`unset HW_INVOKER_PANE`) so the run's .hw/<run>/env can supply the address, or export the pane id you mean.")
		}
		if err := c.refuseNestedHeadless(); err != nil {
			return err
		}
		c.adoptEnvFile()
		brainerGone = c.followBrainer()
		if err := c.runLockAcquire(); err != nil { // 66-M06
			return err
		}
		c.cleanups = append(c.cleanups, func() {
			if reportingMarker != "" {
				os.Remove(reportingMarker)
			}
		})
	}
	pane := c.get("HW_INVOKER_PANE")
	herdrPane := c.selfAddress()
	if !checkOnly {
		if pane == "" {
			return die("no HW_INVOKER_PANE — this pane was not launched by hw with --placement here, so there is no brainer to notify. Report to %s in this pane instead.", c.operator())
		}
		if herdrPane == "" {
			return die("no HERDR_PANE_ID — not running inside a herdr pane.")
		}
	}
	if err := c.refuseForeignPaneRun(); err != nil { // 1241-M01: the pane is this run's
		return err
	}

	task := c.or("HW_TASK", "unknown")
	project := c.or("HW_PROJECT", "unknown")
	workdir := c.or("HW_WORKDIR", "<unknown>")
	artifacts := c.or("HW_ARTIFACTS", workdir)

	// What --check prints when every gate accepted: one line per gate it actually ran, so the rehearsal says what it proved.
	var preflight []string
	// Every gate below is judged before any refusal is returned: an executor that fixes one and re-runs to meet the next
	// spent a call (and a turn) per gate (retro 2026-11-30: 12 refusals in 7 runs, 4 in 3 minutes). One refusal lists them all.
	var refusals []error
	refuse := func(err error) {
		if err != nil {
			refusals = append(refusals, err)
		}
	}
	if n := utf8.RuneCountInString(summary); n > doneMaxChars {
		refuse(die("summary is %d chars, limit is %d. This is a pointer, not the report — mem_save the report and name its id here.", n, doneMaxChars))
	} else {
		preflight = append(preflight, sprintf("summary: %d characters, limit %d", n, doneMaxChars))
	}
	if strings.Contains(summary, "```") {
		refuse(die("no code fences. The findings belong in engram, not in this message."))
	}

	receipt := c.runDir() + "/receipt.jsonl"
	refuse(c.draftPRGate(receipt, status, project, workdir, &preflight)) // C4: a build owing the review closes with a draft PR
	// A Pi MCP timeout can leave an otherwise finished task without its memory write. The executor names the
	// missing write and quotes the timeout in the delivered summary; this does not waive any other gate.
	reportSummary, missingWrite := summary, ""
	if status == "done" && (c.get("HW_EXECUTOR_VENDOR") == "pi" || receiptValue(receipt, "session_vendor") == "pi") {
		reportSummary, missingWrite = splitEngramWriteTimeout(summary)
	}
	if missingWrite != "" {
		preflight = append(preflight, "engram: missing write reported with an MCP timeout; report will be sent without memory verification")
	} else if status == "done" {
		refuse(func() error {
			if sess := receiptValue(receipt, "engram_session"); strings.HasPrefix(sess, "hw-") {
				label := c.get("ENGRAM_PROJECT")
				if label == "" {
					label = c.laneEngram(c.get("HW_PROJECT"))
				}
				if label == "" {
					label = project
				}
				var ids []string
				seen := map[string]bool{}
				for _, m := range engramIDRe.FindAllString(summary, -1) {
					id := m[1:]
					if !seen[id] {
						seen[id] = true
						ids = append(ids, id)
					}
				}
				url := c.engramServeURL()
				saved := false
				if len(ids) == 0 { // findings saved under the briefed topic_key count as named
					var unread string
					ids, unread = c.engramSavedIDs(url, label, project, task)
					saved = len(ids) > 0
					if !saved && unread != "" {
						return die("the summary names no engram observation, and whether one is saved under %s/%s could not be read: %s. Name it as #<id>, or run this again when engram answers. NOTHING was sent or marked.", project, task, unread)
					}
				}
				if len(ids) == 0 {
					return die("the summary names no engram observation. Name each one as #<id> (the id mem_save returned, saved with project: %s and session_id: %s). If every save was refused, that is a blocker: report it with --blocked and quote the refusal. NOTHING was sent or marked.", label, sess)
				}
				verdict, vrc := c.engramVerdict(url)
				if vrc != 0 {
					return die("cannot verify the observations you named: %s. A report whose engram ids cannot be checked is not accepted as done — report it with --blocked, naming this line. NOTHING was sent or marked.", verdict)
				}
				ok := false
				seenNote, unread := "", ""
				for _, id := range ids {
					proj, why := c.engramObservationProject(id, url)
					if proj == label {
						ok = true
						break
					}
					if proj == "" {
						proj = "missing"
						if why != "" {
							proj, unread = "unread", why
						}
					}
					seenNote += " #" + id + "=" + proj
				}
				if !ok && unread != "" {
					return die("could not read the observations you named (project %s:%s): %s. That is not the same as missing: do not save them again, run this again when engram answers. NOTHING was sent or marked.", label, seenNote, unread)
				}
				if !ok {
					return die("none of the observations you named exists under project %s:%s. A save that landed elsewhere (manual-save-*, another project) is not this lane's report. Save again with project: %s and session_id: %s, name the returned id as #<id>, and re-run. NOTHING was sent or marked.", label, seenNote, label, sess)
				}
				shown := ""
				for _, id := range ids {
					shown += " #" + id
				}
				if saved {
					summary += "\n\nengram (saved under the briefed topic_key):" + shown
					reportSummary = summary
				}
				preflight = append(preflight, sprintf("engram:%s exists under project %s", shown, label))
			} else {
				preflight = append(preflight, "engram: this run has no hw- session, so no observation id is owed")
			}
			return nil
		}())
	}

	// -- a task whose brief declared a boundary closes on an approved design
	if status == "done" {
		if boundary := receiptValue(receipt, "design_boundary_t"+c.taskSeq()); boundary != "" {
			if err := DesignGate(artifacts, boundary); err != nil {
				refuse(err)
			} else {
				preflight = append(preflight, "design: judged APPROVED for boundary "+boundary)
			}
		}
	}
	reviewOf := receiptValue(receipt, "review_of_t"+c.taskSeq()) // an independent reviewer: <lane>:<task>@<sha>
	content, findingNote := reportFindings(reportSummary, reviewOf, artifacts)
	if missingWrite != "" {
		content = strings.TrimRight(content, "\n") + "\n" + missingWrite
	}
	if findingNote != "" {
		preflight = append(preflight, findingNote)
	}
	// -- a build closes on checks.md
	checksNote := ""
	if status == "done" { // 818-M05
		if ck := receiptValue(receipt, "checks_required_t"+c.taskSeq()); ck != "" && reviewOf == "" { // 818-M04; a reviewer owes no rows, whatever an older receipt of it says
			n, err := ChecksGate(artifacts)
			refuse(err)
			if err == nil {
				checksNote = n
				preflight = append(preflight, "checks.md: "+strings.TrimPrefix(strings.TrimSpace(n), "checks.md:")+" (it has rows, every verdict is pass, fail or unresolved, and none is fail: a fail row closes --blocked, not done)")
			}
		} else {
			preflight = append(preflight, "checks.md: not owed by this task's brief")
		}
	}

	// -- an independent review closes on a review.md bound to the SHA it judged, and on its function table
	approval := ""
	turnClose := c.laneEntry(project)["turn_close"] == "enforce"
	if status == "done" && reviewOf != "" {
		note, verdict, err := c.reviewerOutcome(reviewOf, artifacts, workdir)
		if err == nil && turnClose && !strings.ContainsAny(reviewOf, "\r\n") {
			if verdict == "approve" {
				approval = reviewOf
			} else if verdict == "changes-needed" {
				approval = "changes-needed:" + reviewOf
			}
		}
		refuse(err)
		if err == nil {
			checksNote += "\n" + note
			preflight = append(preflight, note)
		}
		if receiptValue(receipt, "review_jd_t"+c.taskSeq()) != "" { // it ran Judgment Day: its counters are owed
			jd, err := ReviewerJDLine(artifacts)
			refuse(err)
			if err == nil {
				checksNote += "\n" + jd
				preflight = append(preflight, jd)
			}
		}
	}

	// -- a release: prod closes on a fresh env diff, its screens and its QA run
	if status == "done" {
		if raw := receiptValue(receipt, "release_t"+c.taskSeq()); raw != "" {
			note, err := c.ReleaseGate(raw, artifacts)
			refuse(err)
			if err == nil {
				preflight = append(preflight, note)
			}
		}
	}

	// -- a closing that named plugin review skills closes on each one's run, or its review-skip
	if status == "done" {
		if skills := receiptValue(receipt, "plugin_review_t"+c.taskSeq()); skills != "" { // # MUTATION-ANCHOR: 1150-G04
			key := "plugin_review_t" + c.taskSeq()
			refused := len(refusals)
			refuse(PluginSkipGate(skills, summary, c.pluginVendored(receipt))) // # MUTATION-ANCHOR: 1150-G19
			proof, why := c.ReadTranscriptProof(receipt, receiptAt(receipt, key))
			note, err := c.reviewPluginProof(receipt, skills, summary, proof, why)
			refuse(err)
			checksNote += note
			if reviewOf == "" { // a reviewer's pieces are proved by its transcript alone: it leaves no checks.md row per piece
				refuse(PluginEvidenceGate(skills, summary, artifacts))
			}
			if len(refusals) == refused {
				unverified := ""
				if proof == nil {
					unverified = " (unverified: no transcript reachable, so the report must name each skill)"
				}
				preflight = append(preflight, "plugin review: "+skills+" proved"+unverified)
			}
		} else {
			preflight = append(preflight, "plugin review: none owed by this task's closing")
		}
	}

	// -- a pi closing that declared Judgment Day closes on one call to each judge it named
	if status == "done" {
		if judges := receiptValue(receipt, "jd_agents_t"+c.taskSeq()); judges != "" {
			key := "jd_agents_t" + c.taskSeq()
			proof, why := c.ReadTranscriptProof(receipt, receiptAt(receipt, key))
			note, err := JudgmentDayGate(judges, summary, proof, why)
			refuse(err)
			checksNote += note
			pnote, perr := JudgmentDayProtocolGate(proof, summary) // the budget and the frozen ledger, off the same transcript
			refuse(perr)
			if strings.Contains(pnote, "accepted because") { // a breach let through by an ESCALATED report is said in the report itself
				checksNote += pnote
			} else if pnote != "" { // only a rehearsal (--check) prints it: a close that read nothing to hold is not a different close
				preflight = append(preflight, strings.TrimSpace(pnote))
			}
			if w := SerialJudgesWarning(judges, proof); w != "" { // 1247-M01: warns, never refuses
				c.errf("done-invoker: warning: %s\n", w)
				checksNote += "\njudgment day: WARNING — " + w
			}
		}
	}

	if err := joinRefusals(refusals); err != nil {
		return err
	}

	// -- an isolated herdr instance this run started and left alive: a warning, never a refusal (herdr-app-isolated)
	if w := c.herdrLeakWarning(workdir, artifacts); w != "" {
		c.errf("done-invoker: warning: %s\n", w)
		checksNote += "\nherdr: WARNING — " + w
	}

	// -- the refusals that write nothing run before the rehearsal returns: --check must not accept a call the real one refuses
	stateDir := c.stateDir()
	next, seq := "", c.taskSeq()
	if retask {
		if !isRegular(stateDir + "/done") {
			return die("--retask claims the NEXT task number, and task %s has not reported yet — so there is nothing to move past. Drop the flag: plain done-invoker is what reports this task.", seq)
		}
		next = itoa(atoi10(seq) + 1)
		stateDir = c.runDir() + "/t" + next
	}
	if isRegular(stateDir+"/done") && !isRegular(stateDir+"/reopened") {
		if isRegular(stateDir + "/blocked-waiting") {
			if !checkOnly && !brainerGone && status != "blocked" { // a repeated --blocked is still stuck; --check delivers nothing
				c.tellBrainerHeld(stateDir, project, task, herdrPane)
			}
			return die("your last report was `--blocked` and no ruling has resumed this task: this pane is waiting. Wait here for `hw ruling` from your brainer (it resumes this same task, and you report again with done-invoker). Never `--retask`: that would file the blocked task as a new one.")
		}
		return die("already notified the brainer for this task (%s). If your brainer re-tasked you AFTER that report and this is the new task's completion, the task counter never moved — only `hw next` advances it, and your brainer used something else. Claim it yourself and report: done-invoker --retask \"<same paragraph>\". Otherwise this is a second completion for one task: that is a message for %s, not a report.", reportMarkerNote(stateDir), c.operator())
	}
	// -- the close precondition, checked before anything is reported
	chainingLease, legacyKeep, closeOwed := false, false, false
	switch {
	case c.or("HW_CHAINING_ENABLED", "0") == "1" && c.get("HW_CHAINING_LEASE_SECONDS") != "":
		chainingLease = true
	case c.or("HW_CHAINING_ENABLED", "0") == "1" || c.or("HW_DONE_KEEP_PANE", "0") == "1":
		legacyKeep = true
	default:
		closeOwed = true
	}
	hwBin := c.BinDir + "/hw"
	if st, err := os.Stat(hwBin); (closeOwed || chainingLease) && (err != nil || st.IsDir() || st.Mode()&0o111 == 0) {
		return die("REFUSING BEFORE REPORTING — nothing was sent, nothing was marked, this pane still holds the only copy of your report. A delivered report must either close its owned task tab/workspace or establish its bounded chaining lease, and there is no executable `hw` beside this invoker (%s). Fix the install so brain/bin is complete, then re-run this exact command.", hwBin)
	}

	// --check IS THE REHEARSAL: every gate above ran, and nothing below runs at all.
	if checkOnly {
		c.printf(c.Stdout, "check ok — every close gate this task would run accepts the call:\n")
		for _, l := range preflight {
			c.printf(c.Stdout, "  · %s\n", l)
		}
		c.printf(c.Stdout, "NOTHING was sent, no done marker was written and nothing was closed: --check delivers nothing. Run the same command without --check to report.\n")
		return nil
	}

	retaskNote := ""
	if retask {
		runDir := c.runDir()
		old, oldErr := os.ReadFile(runDir + "/task")
		if err := os.MkdirAll(runDir+"/t"+next, 0o777); err != nil {
			return die("cannot create %s/t%s, so --retask cannot claim task %s", runDir, next, next)
		}
		if err := os.WriteFile(runDir+"/task", []byte(next+"\n"), 0o666); err != nil {
			return die("cannot write %s/task, so --retask cannot claim task %s", runDir, next)
		}
		// The counter moves with the report, not before it: every refusal or failed delivery below puts it back.
		c.cleanups = append(c.cleanups, func() {
			if retaskKept {
				return
			}
			if oldErr != nil {
				os.Remove(runDir + "/task")
			} else {
				os.WriteFile(runDir+"/task", old, 0o666)
			}
		})
		retaskNote = "NOTE — this executor claimed task " + next + " itself with `done-invoker --retask`,\n" +
			"because task " + seq + " had already reported and the counter had not moved. That means\n" +
			"the re-task did not go through `hw next`. If you did re-task it, this report is\n" +
			"task " + next + " and everything is consistent again. If you did NOT, this is a\n" +
			"duplicate report for task " + seq + " — say so and ignore it. Re-task with\n" +
			"`hw next <pane> \"…\"` and the counter moves on its own.\n\n"
	}

	if err := os.MkdirAll(stateDir, 0o777); err != nil {
		return &Die{Code: 1}
	}

	// -- a queued ruling is delivered before the task can close
	reportingMarker = stateDir + "/reporting"
	body := itoa(c.Pid) + "\n"
	if st := c.procStart(itoa(c.Pid)); st != "" {
		body += st + "\n"
	}
	if err := os.WriteFile(reportingMarker, []byte(body), 0o666); err != nil {
		return die("could not write %s, so a ruling queued now could not be told this task is closing. Nothing was reported; retry.", reportingMarker)
	}
	if isRegular(stateDir+"/done") && !isRegular(stateDir+"/reopened") {
		return die("the task's report gate changed while preparing this report (for example, a blocked ruling rolled back). Nothing was reported; check the current task state before retrying.")
	}
	rulingRun := c.runDir()
	if text, held := c.ClaimRulings(rulingRun, "done-invoker"); held { // 203-M01
		msg := "NOT REPORTED — RULING FROM YOUR BRAINER, queued with `hw ruling` while you were working. It changes the premise of your work, so your report was held and NOTHING was sent. Read it, act on it — and if it contradicts what you have already done, say so rather than quietly redoing it — then run done-invoker again.\n\n" + text
		// First AND last line name where the text is kept: a read cut by `| tail` or `| head` still finds it.
		ptr := "RULINGS HELD, full text kept in " + rulingRun + "/ruling-text.<n> — read every one before you act."
		msg = ptr + "\n" + msg
		c.printf(c.Stdout, "%s\n%s\n", msg, ptr)
		c.errf("done-invoker: %s\n", msg)
		c.exitTail = ptr // stderr ends with the exit-code guard, and a `2>&1 | tail -1` must still end on the pointer
		return &Die{Code: exitHeldForRuling}
	}

	files := countFiles(artifacts, c.get("HW_ARTIFACTS") != "")
	filesNote := ""
	if files == 0 {
		filesNote = " (none, which is correct when the output is a report)"
	}

	engramLabel := c.get("ENGRAM_PROJECT")
	if engramLabel == "" {
		engramLabel = c.laneEngram(project)
	}
	if engramLabel == "" {
		engramLabel = project
	}

	var head, tail string
	nfiles := itoa(files)
	switch {
	case status == "done":
		head = DoneReportHead + "— " + project + ":" + task + ", pane " + herdrPane + "]"
		memoryNote := "Report: in engram under project `" + engramLabel + "` — search it, or\n" +
			"mem_get_observation the ids named above.\n"
		distilNote := "Distil what is decision-grade into decisions.md; the raw report stays in engram.\n"
		if missingWrite != "" {
			memoryNote = "Report: use the summary above; engram was not verified after the reported MCP timeout.\n"
			distilNote = ""
		}
		tail = memoryNote + "Artifacts: " + nfiles + " file(s) in " + artifacts + filesNote + checksNote + "\n\n" +
			distilNote + "After the receiver admitted the report, done-invoker exits 0 and then, in a process of\n" +
			"its own, closes the hw-owned task tab or workspace through `hw done`. If the brainer launched this run with\n" +
			"`hw ... --keep-pane [duration] --why ...`, a bounded chaining lease keeps the pane\n" +
			"for `hw next` and expiry closes it automatically.\n" +
			"A failed close leaves the pane open and a `close-failed` file (and `close.log`) beside the\n" +
			"run's done marker — this report is delivered and safe and only the close failed, NOT lost."
	default:
		head = "[executor BLOCKED and waiting — " + project + ":" + task + ", pane " + herdrPane + "]"
		reapNote := "`hw reap`\ncloses it after " + c.or("HW_BLOCKED_WAIT_HOURS", "24") + "h (HW_BLOCKED_WAIT_HOURS)"
		expiry := "unanswered, " + reapNote + "."
		if chainingLease {
			expiry = "unanswered, its bounded chaining lease closes it when it expires (or " + reapNote + ", if that comes first); `hw next` re-tasks it."
		} else if legacyKeep {
			expiry = "unanswered, " + reapNote + "; `hw next` re-tasks it."
		}
		tail = "Partial output: " + nfiles + " file(s) in " + artifacts + "\n\n" +
			"It stopped rather than working around the blocker, which is correct. Decide\n" +
			"whether this is yours to unblock or " + c.operator() + "'s.\n" +
			"The pane and its session are KEPT, waiting: `hw ruling " + herdrPane + " \"<the unblock>\"`\n" +
			"resumes THIS task in the same session, and it reports again with its own\n" +
			"done-invoker. `hw done " + project + " " + task + " --blocked` closes it now; " + expiry
	}

	envelope := c.envelopePrefix() + ":done"
	if n := len(runstate.Resumes(stateDir)); n > 0 {
		envelope += ":r" + itoa(n)
	}
	reservationReport := turnClose && status == "done" && (approval != "" || reviewOf == "" && NoReviewReceipt(receipt, seq))
	if c.outboxConfirmed(envelope) || turnClose && HasAssignmentReport(c.brainRoot(), project, envelope) {
		return die("this report was already delivered. Do not send it again; ask the brainer to run hw outbox flush to finish local bookkeeping.")
	}
	msg := head + "\nEnvelope: " + envelope + ". Process this envelope even if your inbox coalesced it\nwith other messages.\n\n" +
		retaskNote + content + "\n\n" + tail
	c.reviewAutoProbe(hwBin, receipt, status, project, task)

	publishDone := func(state string) (int, error) {
		tokens, err := tokensJSON(append([]pair{
			{"hw_project", str(project)}, {"hw_task", str(task)}, {"hw_run", str(c.or("HW_RUN", "norun"))},
			{"hw_invoker", str(pane)}, {"done_status", str(status)}, {"done_state", str(state)},
			{"done_at", str(c.stamp())}, {"artifacts", str(nfiles)}, {"engram", str(engramLabel)},
		}, chunkTokens("sum", doneChunks, summary)...))
		if err != nil {
			return 0, err
		}
		rc, err := c.publish(doneTTLMs, tokens,
			`{"idle":"`+status+`: `+task+`","working":"`+status+`: `+task+`","blocked":"`+status+`: `+task+`"}`)
		c.cockpitKick()
		return rc, err
	}
	pubRC, err := publishDone("undelivered")
	if err != nil {
		return err
	}
	if pubRC != 0 {
		if pubRC == 3 {
			return die("cannot reach herdr on $HERDR_SOCKET_PATH, so neither the record nor the message could be delivered. Nothing was marked; retry, or tell %s in this pane that %s:%s ended %s.", c.operator(), project, task, status)
		}
		c.errf("done-invoker: warning: completion metadata is unverified (herdr-rpc exit %d); continuing to the brainer without a verified record.\n", pubRC)
	}
	pubNote := publicationNote(pubRC)
	// The report carries the review outcome and can close the pane on delivery.
	if note := c.reviewDispatch(hwBin, receipt, status, workdir, project, task); note != "" {
		msg += "\n" + note
	}

	route := c.route()
	if status == "blocked" && isRegular(stateDir+"/queued") && c.outboxSays(envelope, "status=done") { // only a done QUEUED for a closed brainer
		return die("your done report is QUEUED in %s for the brainer's reopen (same envelope %s). A --blocked now would replace it and the brainer would read finished work as blocked. Nothing was sent.", c.outboxDir(), envelope)
	}
	// Pi's root adapter exports the id of the input this turn answers. It says whose turn reported, never that the report landed, so
	// every record of the report carries it; only for the task that input opened.
	if turn := c.get("HW_PI_REPORT_TURN"); !retask {
		if task, nonce, ok := strings.Cut(turn, ":"); ok && task == seq && len(nonce) == 36 && !strings.ContainsAny(nonce, "\r\n") {
			c.piReportTurn = "pi_report_turn=" + turn + "\n"
		}
	}
	putErr := c.outboxPut(envelope, msg, status, approval)
	if putErr != nil {
		if reservationReport {
			return die("could not preserve the reservation report before delivery: %v. Nothing was sent.", putErr)
		}
		c.errf("done-invoker: warning: could not write the outbox copy under %s; the report is only in the message and the tokens.\n", c.outboxDir())
	}
	if c.IndexFindings != nil && c.get("HW_CORE_READONLY") != "1" { // before either sender offers the durable body
		if err := c.IndexFindings(c.brainRoot(), project, task, envelope, msg); err != nil {
			c.errf("done-invoker: findings for %s could not be written: %v; report delivery continues. See hw status.\n", envelope, err)
		}
	}
	// The run reported (or will, once `brain` delivers it): its containers stop, and `hw next` or a ruling starts them again.
	// Best effort, and after the report is safe: a failure here never un-reports.
	holdContainers := func() {
		c.run(runOpts{stdout: c.Stdout, stderr: c.Stderr}, c.BinDir+"/hw", "docker-hold")
	}
	// queueReport holds the report in the outbox for a brainer that cannot take it NOW (closed, or stuck on a dialog): it stays what it
	// is (done or blocked), pending, and the caller says who delivers it. The pane is kept (the outbox lives in this run's worktree).
	queueReport := func(why, deliveredBy string) error {
		if putErr != nil {
			return die("%s and the report could not be written to the outbox (%v). Nothing was reported; retry.", why, putErr)
		}
		if err := os.WriteFile(stateDir+"/queued", []byte("envelope="+envelope+"\nstatus="+status+"\nat="+c.stamp()+"\n"+c.piReportTurn), 0o666); err != nil {
			return die("%s and the report could not be marked queued (%v). Nothing was reported; retry.", why, err)
		}
		retaskKept = true
		holdContainers()
		c.landAfterDelivery(hwBin, reviewOf, artifacts, status) // a landing needs no brainer: the page it may owe goes to the ledger
		if status == "blocked" {
			c.printf(c.Stdout, "QUEUED, not delivered: %s. Your blocked report is held in %s and %s; then `hw ruling` resumes this task. Do NOT re-run done-invoker. END YOUR TURN and wait in this pane.\n", why, c.outboxDir(), deliveredBy)
			return nil
		}
		c.printf(c.Stdout, "QUEUED, not delivered: %s. Your %s report is held in %s and %s. Do NOT re-run done-invoker and do NOT send --blocked: the report is a %s. END YOUR TURN; this pane is kept, the brainer closes it with `hw done %s %s`.\n", why, status, c.outboxDir(), deliveredBy, status, project, task)
		return nil
	}
	if brainerGone {
		return queueReport("the brainer at "+pane+" is closed", "`brain "+project+"` delivers it when the brainer reopens")
	}
	blockedWaiting := func() string {
		return "since=" + itoa(int(c.Now().Unix())) + "\n" +
			"pane=" + herdrPane + "\nproject=" + project + "\ntask=" + task + "\nenvelope=" + envelope + "\n"
	}
	offer := c.outboxDir() + "/" + outboxKey(envelope) + ".offer"
	undo := c.outboxAttempt(envelope)
	rc := c.deliverOutcome(msg, stateDir, status, fmt.Sprintf("%x", sha256.Sum256([]byte(summary))), offer)
	if rc != 0 && rc != 5 && rc != mux.ReportProjectionPending {
		undo()
	}
	if rc == 7 { // channel-send: the brainer's pane sits on a permission/auth dialog and nothing was sent; retrying by hand idled executors 35-50 min
		sends := "a detached `hw outbox flush` delivers it within " + itoa(c.flushEvery()) + "s of the dialog being answered"
		if c.outboxSays(envelope, "state=uncertain") { // outboxResolve decides
			sends += ", but only if the brainer's transcript shows an earlier attempt did not land; where there is none to read (a herdr pane) it stays held"
		}
		if err := queueReport("the brainer at "+pane+" is blocked on a dialog (channel-send exit 7)", sends); err != nil {
			return err
		}
		c.flushWhenUnblocked(stateDir, envelope, project)
		return nil
	}
	if rc == 5 { // deliver already counted a received-but-failed-turn send (exit 4) as 0
		retaskKept = true // it may be in the brainer's session: the counter it claimed stays
		c.deliveryUncertain(envelope, route)
		// the report may have landed, so the run HAS reported: `hw done` and status read this marker, and a second report is refused
		os.WriteFile(stateDir+"/done", []byte("state=uncertain\nenvelope="+envelope+"\nroute="+route+"\nat="+c.stamp()+"\n"+c.piReportTurn), 0o666)
		if b, err := os.ReadFile(offer); err == nil && strings.Contains(string(b), "\nsession=/") { // its adapter can still say: ask again, then close
			c.flushWhenUnblocked(stateDir, envelope, project)
		}
		if status == "blocked" { // `hw ruling` resumes only from blocked-waiting; without it the report is "already reported" and stuck
			os.WriteFile(stateDir+"/blocked-waiting", []byte(blockedWaiting()), 0o666)
		}
		c.leaseByVerdict(hwBin, reviewOf, status) // the verdict is on disk and does not depend on the delivery proof
		told := "only if it has not landed in " + pane + " after 30 min"
		if status == "blocked" {
			told = "when it landed in " + pane + " (HH:MM), or that it did not after 30 min"
		}
		return &Die{Code: exitDeliveryUncertain, Msg: "delivery PENDING via " + route + " (channel-send exit 5): envelope " + envelope + " was admitted and is not confirmed yet. Do NOT re-run done-invoker: the delivery settler tells this terminal " + told + ", and then the outbox redelivers it. The done marker is written with state=uncertain (recorded in " + stateDir + "/delivery-uncertain). " + pubNote}
	}
	if rc == mux.ReportProjectionPending {
		retaskKept = true
		if err := c.outboxWriteMeta(envelope, "confirmed", status, approval); err != nil {
			return die("the brainer received %s but projection and the local confirmed marker failed: %v; do not resend", envelope, err)
		}
		if err := os.WriteFile(stateDir+"/queued", []byte("envelope="+envelope+"\nstatus="+status+"\nstate=confirmed\n"+c.piReportTurn), 0o666); err != nil {
			c.errf("done-invoker: the outbox is confirmed, but its local queue marker failed: %v\n", err)
		}
		c.flushWhenUnblocked(stateDir, envelope, project)
		return &Die{Code: exitDeliveryUncertain, Msg: "receiver proved delivery of " + envelope + "; local work projection is pending. The outbox retries projection only. Do not resend."}
	}
	if rc != 0 && route != "herdr" {
		return die("%s delivery proof failed (exit %d). %s The done marker was not written.", route, rc, pubNote)
	}
	if rc == 3 {
		return die("could not wait on %s: either herdr is unreachable on $HERDR_SOCKET_PATH or that pane no longer exists — herdr answers both the same way. %s The brainer was not told.%s Tell %s in this pane.", pane, pubNote, c.paneSourceNote(), c.operator())
	}
	if rc == 4 {
		return die("the brainer's pane %s no longer exists, so no message was sent. %s The done marker was not written. Correct the invoker target, then retry.", pane, pubNote)
	}
	if rc == 2 && route == "herdr" {
		return die("the brainer at %s was still working after %ds, so it was NOT told. A prompt sent mid-turn is not dropped — it would be acted on inside the turn the brainer is already in, against context that has nothing to do with your report — which is what this gate prevents. %s Re-run the same command to reach the brainer, or give it a longer budget with a matching Bash timeout: HW_INVOKER_WAIT_MS=540000 done-invoker …", pane, c.waitMs()/1000, pubNote)
	}
	if rc != 0 {
		return die("Herdr delivery failed (exit %d). %s The done marker was not written.", rc, pubNote)
	}

	var receiptNote string
	if route == "herdr" {
		receiptNote = "receiver ADMITTED envelope " + envelope + " (admission only: the prompt was accepted by the brainer's pane, not proof it was read)"
	} else {
		receiptNote = "receiver proved delivery of envelope " + envelope
	}

	// -- account only after the receiver admitted it
	retaskKept = true // the report landed: whatever fails from here on, the counter it claimed stays
	if putErr == nil {
		os.Remove(c.outboxDir() + "/" + outboxKey(envelope) + ".close") // an interrupted retirement can leave the old one beside a reused key
		c.outboxWriteMeta(envelope, "landed", status, approval)         // from here the flush finishes what this process leaves undone
	}
	if reservationReport {
		if err := ConfirmAssignmentReport(c.brainRoot(), project, c.runDir(), seq, envelope, approval); err != nil {
			if metaErr := c.outboxWriteMeta(envelope, "confirmed", status, approval); metaErr != nil {
				c.errf("done-invoker: could not record local confirmation either: %v\n", metaErr)
			}
			return die("the brainer was told, but reservation evidence could not be written: %v. Do NOT re-run done-invoker; ask the brainer to finalize via hw outbox flush.", err)
		}
	}
	if err := os.WriteFile(stateDir+"/done", []byte(c.piReportTurn), 0o666); err != nil {
		return die("the brainer was told, but %s/done could not be written, so a second report would not be refused. Do NOT re-run done-invoker; tell %s in this pane.", stateDir, c.operator())
	}
	os.Remove(stateDir + "/delivery-uncertain")
	os.Remove(stateDir + "/reopened")
	os.Remove(stateDir + "/queued") // a direct delivery after the reopen supersedes the queued one
	c.transcriptAppend(stateDir, "REPORT", envelope, summary)
	publishDone("delivered")
	if status != "blocked" { // this done replaced an older blocked report
		if err := os.Remove(stateDir + "/blocked-waiting"); err != nil && !errors.Is(err, os.ErrNotExist) {
			c.errf("done-invoker: warning: %v, so this done still reads as blocked.\n", err)
		}
	}
	holdContainers()
	c.landAfterDelivery(hwBin, reviewOf, artifacts, status) // an approve lands the build it judged, before its lease ends
	c.leaseByVerdict(hwBin, reviewOf, status)

	// -- close only after receiver-owned delivery proof
	closeNote := ""
	closeAfter := func(hwArgs ...string) int {
		vcmd := ""
		pin := c.runDir() + "/verify"
		if st, err := os.Stat(pin); status != "blocked" && err == nil && st.Size() > 0 {
			if b, err := os.ReadFile(pin); err == nil {
				vcmd = strings.SplitN(string(b), "\n", 2)[0]
			}
		}
		if c.closeAfterExit(stateDir, hwArgs...) { // 899-M06
			verify := ""
			if vcmd != "" {
				verify = ", after verifying: " + vcmd + " (up to " + c.or("HW_VERIFY_TIMEOUT_SECONDS", "900") + "s)"
			}
			closeNote = "the owned pane closes right after this command exits" + verify + "; the outcome is in close.log beside the done marker, and close-failed there says if it failed"
			return 0
		}
		if vcmd != "" {
			c.printf(c.Stdout, "reported — verifying before close: %s (up to %ss)\n", vcmd, c.or("HW_VERIFY_TIMEOUT_SECONDS", "900"))
		}
		return c.run(runOpts{stdin: c.Stdin, stdout: c.Stdout, stderr: c.Stderr}, hwBin, hwArgs...)
	}
	// A blocked report waits for a ruling whatever kind the task is and whether a lease or the legacy keep holds the pane.
	// A lease that cannot start must withdraw the marker before scheduling `hw done --blocked`.
	if status == "blocked" {
		if err := os.WriteFile(stateDir+"/blocked-waiting", []byte(blockedWaiting()), 0o666); err != nil {
			return notClosed("THE REPORT IS DELIVERED AND SAFE — %s — but %s/blocked-waiting could not be written, so `hw ruling` cannot resume this task. The pane is still open at %s. Do NOT re-run done-invoker.", receiptNote, stateDir, herdrPane)
		}
		*kickBlocked = true
	}
	c.outboxSettle(envelope) // last: until here a flush finishes what a death leaves undone
	if chainingLease {
		lrc := c.run(runOpts{stdin: c.Stdin, stdout: c.Stdout, stderr: c.Stderr}, hwBin, "chaining-lease", "start")
		if lrc != 0 {
			c.errf("done-invoker: THE REPORT IS DELIVERED AND SAFE, but bounded chaining lease setup failed (exit %d). Refusing silent unbounded retention; attempting the normal owner-aware close now.\n", lrc)
			doneArgs := []string{"done", project, task}
			if status == "blocked" {
				*kickBlocked = false
				// A detached close waits out its grace interval. Withdraw readiness
				// while reporting is still guarded, so even a heartbeat cannot offer it.
				if err := os.Remove(stateDir + "/blocked-waiting"); err != nil && !errors.Is(err, os.ErrNotExist) {
					return notClosed("THE REPORT IS DELIVERED AND SAFE — bounded chaining lease setup failed and %s/blocked-waiting could not be withdrawn (%v). No fallback close was scheduled. Close this pane with `hw done %s %s --blocked`.", stateDir, err, project, task)
				}
				doneArgs = append(doneArgs, "--blocked")
			}
			if closeAfter(doneArgs...) != 0 {
				return notClosed("THE REPORT IS DELIVERED AND SAFE — bounded chaining lease setup failed and the fallback close also failed. The done marker exists, but no retention authority was created. Do NOT re-run done-invoker; close this pane with `hw %s`.", strings.Join(doneArgs, " "))
			}
			c.printf(c.Stdout, "brainer notified; chaining lease setup failed, so hw closes the owned pane instead of retaining it without a bound (%s).\n", closeNote)
			return nil
		}
		c.printf(c.Stdout, "brainer notified via %s (%s, %s file(s)); %s; bounded chaining lease recorded and scheduled.\n", route, status, nfiles, receiptNote)
		return nil
	}
	if legacyKeep {
		c.printf(c.Stdout, "brainer notified via %s (%s, %s file(s)); %s; pane kept because chaining is enabled for compatibility with an already-running legacy dispatch.\n", route, status, nfiles, receiptNote)
		return nil
	}

	if status == "blocked" {
		c.printf(c.Stdout, "brainer notified via %s (blocked, %s file(s)); %s; pane KEPT, waiting: `hw ruling %s \"<the unblock>\"` resumes this task, `hw reap` closes it after %sh unanswered.\n",
			route, nfiles, receiptNote, herdrPane, c.or("HW_BLOCKED_WAIT_HOURS", "24"))
		return nil
	}

	if closeAfter("done", project, task) != 0 {
		return notClosed("THE REPORT IS DELIVERED AND SAFE — %s, and this run is marked done. What failed is the CLOSE: `hw done %s %s` could not close the owned task tab/workspace, so the pane is still open at %s (workdir %s). Do NOT re-run done-invoker — the report landed, and a second one is a second report for one task. Close it by hand with `hw done %s %s` once the cause above is fixed. (Exit %d means delivered-but-not-closed; exit 1 would have meant nothing was reported.)",
			receiptNote, project, task, herdrPane, workdir, project, task, exitDeliveredNotClosed)
	}
	if closeNote != "" {
		c.printf(c.Stdout, "brainer notified via %s (%s, %s file(s)); %s; %s.\n", route, status, nfiles, receiptNote, closeNote)
		return nil
	}
	c.printf(c.Stdout, "brainer notified via %s (%s, %s file(s)); %s; hw done returned without an owned task pane to close.\n", route, status, nfiles, receiptNote)
	return nil
}

// countFiles is `find <root> -type f -not -path '*/.hw/*' | wc -l`, less <root>/tmp
// when skipTmp: the executor's per-run TMPDIR is scratch, not an artifact.
func countFiles(root string, skipTmp bool) int {
	n := 0
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if skipTmp && d.IsDir() && p == filepath.Join(root, RunTmpDir) {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() && !strings.Contains(p, "/.hw/") {
			n++
		}
		return nil
	})
	return n
}

// BareUsage is what a call with no argument at all prints for prog ("" for another program): its own usage, one line.
func BareUsage(prog string) string {
	switch prog {
	case "ask-invoker":
		return askUsage
	case "done-invoker":
		return doneUsage
	}
	return ""
}

// tellBrainerHeld is the one line a finished executor held by its own `--blocked` sends the brainer: the harness continued the session
// after a usage limit, the executor finished, and nothing but `hw ruling` resumes it (rr-b4, rr-b5, forbidden-source-challenge,
// guard-holes-repo-writes: 19 h of brainer idle). Once per held task: the marker is written only after a delivery, so a failed send retries.
func (c *Ctx) tellBrainerHeld(stateDir, project, task, herdrPane string) {
	marker := stateDir + "/blocked-held-told"
	if isRegular(marker) {
		return
	}
	if c.deliver(sprintf("%s:%s finished but is held by its own --blocked: hw ruling %s \"<go on>\"", project, task, herdrPane), "") != 0 {
		return
	}
	os.WriteFile(marker, nil, 0o666)
}

// joinRefusals is the one refusal for every gate that refused: nil for none, the gate's own error for one (its text, its code),
// and for several a numbered list under the code of the first.
func joinRefusals(refusals []error) error {
	switch len(refusals) {
	case 0:
		return nil
	case 1:
		return refusals[0]
	}
	code := 1
	var d *Die
	if errors.As(refusals[0], &d) {
		code = d.Code
	}
	var b strings.Builder
	b.WriteString(sprintf("%d gates refused this call; fix them all, then run it again:", len(refusals)))
	for i, err := range refusals {
		b.WriteString(sprintf("\n  %d. %s", i+1, err.Error()))
	}
	return &Die{Msg: b.String(), Code: code}
}
