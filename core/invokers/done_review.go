package invokers

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The build side of the independent review (design §8 C4, §6 brief 3). Two edges of done-invoker, each read-only toward GitHub:
//   - draftPRGate, before the gates: a build that owes the review, on a product lane, does not close while its open PR is ready for
//     review. The PR is opened as a draft and `hw done` prints `gh pr ready` only for an approved head.
//   - reviewDispatch, before the report is delivered: `hw review <lane> <task> --wait` (detached: it holds for the load cap and retries)
//     dispatches the reviewer, and the report says what happened (review_owed=1 stands in the receipt until a review_run is recorded).

// laneEntry is the lane's row in the lane table, nil when the table or the lane is missing.
func (c *Ctx) laneEntry(lane string) map[string]any {
	doc := c.laneTableDoc()
	if doc == nil {
		return nil
	}
	lanes, _ := doc["lanes"].(map[string]any)
	v, _ := lanes[lane].(map[string]any)
	return v
}

// productLane is the lane's `product_repo` in the lane table.
func (c *Ctx) productLane(project string) bool {
	b, _ := c.laneEntry(project)["product_repo"].(bool)
	return b
}

// draftPRGate refuses a done report of a build that owes the review while its pull request is not a draft. It acts only for a
// product lane and a receipt that says review_owed; `gh` failing (no PR yet, not logged in) is not a refusal: nothing says the PR is
// ready for review.
func (c *Ctx) draftPRGate(receipt, status, project, workdir string, preflight *[]string) error {
	if status != "done" || receiptValue(receipt, "review_owed") == "" || !c.productLane(project) {
		return nil
	}
	var b bytes.Buffer
	gh := func(args ...string) (string, int) {
		b.Reset()
		rc := c.run(runOpts{stdout: &b}, "sh", append([]string{"-c", `cd "$1" && shift && exec gh "$@"`, "sh", workdir}, args...)...)
		return b.String(), rc
	}
	var head bytes.Buffer
	c.run(runOpts{stdout: &head}, "git", "-C", workdir, "rev-parse", "HEAD")
	// the PR the head was pushed to, whatever the worktree branch is called; none found: the branch's own PR, as before
	view := []string{"pr", "view"}
	if ref := ResolvePR(gh, strings.TrimSpace(head.String()), "", ""); ref != "" {
		view = append(view, ref)
	}
	_, rc := gh(append(view, "--json", "isDraft,number,state")...)
	if rc != 0 {
		*preflight = append(*preflight, "pr draft: not checked (gh pr view exit "+itoa(rc)+": no PR, or gh is not usable here)")
		return nil
	}
	var pr struct {
		IsDraft *bool  `json:"isDraft"`
		Number  int    `json:"number"`
		State   string `json:"state"`
	}
	if json.Unmarshal(b.Bytes(), &pr) != nil || pr.IsDraft == nil {
		*preflight = append(*preflight, "pr draft: not checked (gh printed no isDraft)")
		return nil
	}
	if pr.State == "MERGED" || pr.State == "CLOSED" { // a PR that is no longer open cannot be converted to a draft: the demand is impossible
		*preflight = append(*preflight, "pr draft: #"+itoa(pr.Number)+" is "+pr.State+", not asked")
		return nil
	}
	if !*pr.IsDraft {
		return die("this build owes the independent review, and its pull request #%d is ready for review, not a draft. A PR becomes ready only after the reviewer approves its head: convert it with `gh pr ready --undo %d`, then close again. NOTHING was sent or marked.", pr.Number, pr.Number)
	}
	*preflight = append(*preflight, "pr draft: #"+itoa(pr.Number)+" is a draft")
	return nil
}

// KnownAccount is whether hw knows `name` as an account: the names `--account` accepts. It mirrors dsp.accountConfigDirOf in the
// core package (this one cannot import it), and a test there holds the two together.
func KnownAccount(name string) bool { return name == "default" || name == "personal" }

const findingsPrefix = "Findings:"

// FindingsIndex is shared by report preflight and both delivery paths.
func FindingsIndex(report string) (items []string, problem string, present bool) {
	var parts []string
	for _, line := range strings.Split(report, "\n") {
		if list, ok := strings.CutPrefix(strings.TrimSpace(line), findingsPrefix); ok {
			if parts != nil {
				return nil, "Findings index appears twice (use one line)", true
			}
			parts = strings.Split(list, "|")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
		}
	}
	if parts == nil {
		return nil, "Findings index missing (use Findings: none or list the items)", false
	}
	if len(parts) == 1 {
		if rest, ok := strings.CutPrefix(parts[0], "none"); ok &&
			(rest == "" || strings.IndexAny(strings.TrimSpace(rest), ".;,:-–—") == 0) {
			return nil, "", true
		}
	}
	for _, part := range parts {
		if part == "" {
			return nil, "Findings index has an empty item", true
		}
	}
	return parts, "", true
}

func reportFindings(summary, reviewOf, artifacts string) (string, string) {
	if reviewOf != "" {
		if raw, err := os.ReadFile(filepath.Join(artifacts, "review.md")); err == nil {
			var rows []string
			for _, line := range strings.Split(string(raw), "\n") {
				cells := SplitUnescapedPipes(strings.TrimPrefix(strings.TrimSpace(line), "|"))
				if len(cells) >= 3 && reviewIDRe.MatchString(strings.Trim(strings.TrimSpace(cells[0]), "` *")) && reviewLocRe.MatchString(cells[2]) {
					rows = append(rows, strings.ReplaceAll(strings.Join(cells, " — "), "|", "¦"))
				}
			}
			var body strings.Builder
			for _, line := range strings.Split(summary, "\n") {
				if !strings.HasPrefix(strings.TrimSpace(line), findingsPrefix) {
					body.WriteString(line + "\n")
				}
			}
			index := strings.Join(rows, " | ")
			if index == "" {
				index = "none"
			}
			return body.String() + findingsPrefix + " " + index, sprintf("Findings: %d rows from review.md", len(rows))
		}
	}
	_, note, _ := FindingsIndex(summary)
	return summary, note
}

func (c *Ctx) personalPiReview(receipt string) bool {
	return (receiptValue(receipt, "pi_roster") == "personal" || c.get("HW_PI_PROFILE") == "personal") &&
		receiptValue(receipt, "review_of_t"+c.taskSeq()) != ""
}

func (c *Ctx) reviewPluginProof(receipt, skills, summary string, proof *TranscriptProof, why string) (string, error) {
	if c.personalPiReview(receipt) && (proof == nil || proof.Vendor != "pi") {
		return "", die("personal Pi reviewer: no usable Pi transcript (%s); close with done-invoker --blocked. NOTHING was sent or marked.", why)
	}
	if proof != nil && proof.Vendor == "pi" && receiptValue(receipt, "review_of_t"+c.taskSeq()) != "" {
		scoped := *proof
		scoped.reviewSkillPaths = c.reviewSkillPaths()
		proof = &scoped
	}
	return PluginReviewGate(skills, summary, proof, why)
}

// reviewSkillPaths reads the dispatch brief, not a path or skill name supplied by the transcript.
func (c *Ctx) reviewSkillPaths() map[string]string {
	lane, task := c.get("HW_PROJECT"), c.get("HW_TASK")
	if !assignmentReportID.MatchString(lane) || !assignmentReportID.MatchString(task) {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(c.brainRoot(), lane, "briefs", task+".md"))
	if err != nil {
		return nil
	}
	_, section, _ := strings.Cut("\n"+string(raw), "\n## What you run, in this one session\n")
	section, _, _ = strings.Cut(section, "\n## ")
	paths := map[string]string{}
	for _, line := range strings.Split(section, "\n") {
		if bullet, ok := strings.CutPrefix(line, "- `"); ok {
			if name, value, ok := strings.Cut(bullet, "`: `"); ok {
				if path, ok := strings.CutSuffix(value, "`"); ok && filepath.IsAbs(path) && filepath.Base(path) == "SKILL.md" {
					paths[name] = path
				}
			}
		}
	}
	return paths
}

// reviewDispatchedHere is whether done-invoker dispatches the independent review itself: a delivered build that owes it, at task 1,
// or a re-task whose run pushed a branch other than its task's.
func (c *Ctx) reviewDispatchedHere(receipt, status string) bool {
	return reviewOwed(receipt, status) && (c.taskSeq() == "1" || c.pushed)
}

// reviewOwed is whether this report delivers a build that owes a review.
func reviewOwed(receipt, status string) bool {
	return status == "done" && receiptValue(receipt, "review_owed") != ""
}

// reviewTaskMax and reviewShortLen mirror core/t6_review.go (this package cannot import it); a test there holds the two together.
const (
	reviewShortLen = 7
	reviewTaskMax  = 32
)

// ReviewTaskName is core's reviewTaskName: `<task>-review-<short sha>`, the build's name cut so the whole fits herdr's cap.
func ReviewTaskName(task, short string) string {
	suffix := "-review-" + short
	if room := reviewTaskMax - len(suffix); len(task) > room {
		task = strings.TrimRight(task[:room], "-")
	}
	return task + suffix
}

// ReviewAutoMarker prefixes the line `hw review --auto` prints for done-invoker: `skip <note>` (no review is dispatched, and no suite
// runs for it) or `dispatch` (a reviewer is owed). core's `hw review` prints it with this constant.
const ReviewAutoMarker = "review-auto: "

// ReviewLocalOnlyMarker carries the manual command when the build's remote branch is missing.
const ReviewLocalOnlyMarker = ReviewAutoMarker + "local-only "

// reviewAutoProbe asks `hw review <lane> <task> --auto --dry-run` whether a reviewer is owed again: a diff with no code, an approval that
// carries, and a fix round after an approve owe none (review-agility; the table is core/t6_review_auto.go's). It runs before the report is
// composed, so the report says what will happen, and before the review is started. Any failure leaves the
// answer empty, which is today's behaviour: the review is dispatched.
func (c *Ctx) reviewAutoProbe(hwBin, receipt, status, project, task string) {
	if !reviewOwed(receipt, status) { // a re-task is probed too: hw says whether it pushed elsewhere
		return
	}
	var b bytes.Buffer
	rc := c.run(runOpts{stdout: &b, stderr: &b, env: c.environWithout("HW_TASK=", "HW_RUN=")}, hwBin, "review", project, task, "--auto", "--dry-run")
	skip := ""
	for _, l := range strings.Split(b.String(), "\n") {
		if rest, ok := strings.CutPrefix(l, ReviewAutoMarker); ok {
			switch kind, note, _ := strings.Cut(rest, " "); kind {
			case "pushed": // printed before the plan can fail, so a failed plan still reaches the dispatch and its «NOT dispatched»
				c.pushed = true
			case "skip":
				skip = note
			}
		}
	}
	if rc == 0 && c.reviewDispatchedHere(receipt, status) {
		c.autoSkip = skip
	}
}

// reviewDispatch starts the independent review and returns its outcome for the legacy report's last line. Legacy calls before
// delivery because a brainer that closes the build's pane on reading the report (`hw done --force`) can kill the invoker before
// it dispatches. Owned calls after durable publication and leaves the payload alone. The dispatch runs
// detached (`hw review --auto --wait`, reviewScript): this command waits reviewReportWait for its outcome, and when there is none yet the
// script tells the brainer the one line that follows. "" when no review is owed here (a re-task's re-check is the brainer's `hw next`).
func (c *Ctx) reviewDispatch(hwBin, receipt, status, workdir, project, task string) string {
	if !c.reviewDispatchedHere(receipt, status) {
		return ""
	}
	if c.autoSkip != "" { // the report says why
		c.printf(c.Stdout, "independent review: %s\n", c.autoSkip)
		return "review: " + c.autoSkip
	}
	// `review` is a brainer verb: bin/hw refuses it for an executor (HW_TASK/HW_RUN set), so the invoker, which is hw's own, runs it
	// without them, as qaLedgerRow does for `ledger` (setup/tests/1338). The run's TMPDIR goes with the run: a retry outlives it.
	env := c.environWithout("HW_TASK=", "HW_RUN=")
	if lock := c.get("HW_LOCK_DIR"); lock != "" {
		env = append(env, "TMPDIR="+lock)
	}
	args := []string{"review", project, task}
	// Only a Claude review inherits the build's Claude account. Pi chooses its login independently.
	lane := c.laneEntry(project)
	if !PersonalPiExecutors(jqStringOr(lane["pi_profile"], ""), jqStringOr(lane["vendor"], "claude"), jqStringOr(lane["account"], "default")) {
		if account := receiptValue(receipt, "account"); KnownAccount(account) {
			args = append(args, "--account", account)
		} else if account != "" {
			c.errf("the receipt names account %q, which hw does not know: the review runs on the lane's own account.\n", account)
		}
	}
	// --wait: a machine over the load/memory cap holds the dispatch (hw status lists it as waiting) instead of leaving the review owed
	args = append(args, "--wait")
	review := "hw " + strings.Join(args, " ") // what a brainer re-runs: a bare `hw review` always dispatches
	args = slices.Insert(args, 3, "--auto")   // what runs: a delivered build that touches a sensitive zone is dispatched as a full review (core/t6_review_auto.go)
	line := "review: " + c.reviewOutcome(hwBin, env, workdir, project, task, review, args)
	c.printf(c.Stdout, "independent %s\n", line)
	return line
}

// reviewOwedDir holds one file per build whose review done-invoker started, `<lane>.<task>`: the dispatch's state and the command that
// retries it. `hw status` lists it as «review owed, not running» until the build's receipt has a review_run (core/status_quiet.go).
func (c *Ctx) reviewOwedDir() string {
	work := c.get("WORK")
	if work == "" {
		work = expandHome(c.get("HOME"), tableWork(c.laneTableDoc()))
	}
	if work == "" {
		return c.runDir() // no lane table: the outcome is still readable, and there is no board to list it on
	}
	return work + "/.hw-review-owed"
}

// reviewReportWait is how long the report waits for the dispatch's outcome (a dispatch takes 5 to 20 s; the whole command has its Bash
// call's 120 s). reviewTries is the detached copy's own retry count; reviewRetryPause, a var, is shortened by this package's tests.
const (
	reviewReportWait = 60 * time.Second
	reviewTries      = "4"
)

var reviewRetryPause = "600"

// reviewOutcome spawns the dispatch and reads what it did within reviewReportWait. An answer that is not final leaves `told`, so the
// detached copy sends the brainer the one line that says it started; it writes the state BEFORE it looks for `told`, and this looks at
// the state again AFTER creating it, so a dispatch ending in between is never silent.
func (c *Ctx) reviewOutcome(hwBin string, env []string, workdir, lane, task, review string, args []string) string {
	state := c.reviewOwedDir() + "/" + lane + "." + task
	// one log and one `told` per dispatch: a re-run of this command (delivery rc 2) while the first dispatch is still queued for the cap
	// must not truncate its log or take its start line away
	log, told := c.runDir()+"/review-dispatch.log", c.runDir()+"/review-dispatch.told"
	if f, err := os.CreateTemp(c.runDir(), "review-dispatch.*.log"); err == nil {
		f.Close()
		log = f.Name()
		told = strings.TrimSuffix(log, ".log") + ".told"
	}
	who := "the reviewer"
	if sha, rc := c.out("git", "-C", workdir, "rev-parse", "HEAD"); rc == 0 && len(sha) >= reviewShortLen {
		who = "reviewer " + ReviewTaskName(task, sha[:reviewShortLen])
	}
	err := os.MkdirAll(filepath.Dir(state), 0o777)
	if err == nil {
		err = os.WriteFile(state, []byte("running\n"+review+"\n"), 0o666)
	}
	if err != nil { // the outcome must still be readable: it goes beside the run, where `hw status` does not look
		c.errf("done-invoker: warning: %s could not be written (%v): hw status will not list this review as owed.\n", state, err)
		state = c.runDir() + "/review-dispatch"
	}
	if !c.reviewDetached(hwBin, env, lane, task, review, state, log, told, args) {
		c.noteWork(lane, task, "review-dispatch", "Dispatch the independent review: "+review)
		return "NOT running — done-invoker could not start the dispatch, and nothing retries it: run `" + review + "`"
	}
	read := func() (string, bool) {
		raw, _ := os.ReadFile(state)
		first, command, _ := strings.Cut(string(raw), "\n")
		kind, rest, _ := strings.Cut(first, "\t")
		switch kind {
		case "ok":
			if note, ok := strings.CutPrefix(rest, "skip "); ok {
				return note, true
			}
			if name, ok := strings.CutPrefix(rest, "started "); ok {
				who = "reviewer " + strings.Replace(name, " pane ", " in pane ", 1)
			}
			return "dispatched — " + who + " is running; do not run hw review", true
		case "refused":
			return "NOT running — the dispatch was refused (" + strings.Replace(rest, "\t", ": ", 1) + "). done-invoker will not retry; `hw status` lists it as owed. For a local review, run `" + strings.TrimSpace(command) + "`", true
		case "failed":
			return "NOT running — the dispatch failed (" + strings.Replace(rest, "\t", ": ", 1) + "). done-invoker retries it every " + reviewRetryPause + " s and sends you one line when it starts or gives up; `hw status` lists it as owed. Once the cause is fixed you may run `" + review + "`", false
		}
		// a "held" answer is a re-run of this command meeting the first dispatch, which holds the review lock (queued or dispatching): nothing
		// here started the reviewer, and the first dispatch's own detached copy tells the brainer when it does
		raw, _ = os.ReadFile(log)
		queued := func(why string) (string, bool) {
			why, _, _ = strings.Cut(why, "\n")
			return "NOT running yet — " + who + " is queued for the load cap (" + why + "); it starts by itself when the machine clears and you get one line then. Do not run hw review", false
		}
		if _, held, ok := strings.Cut(string(raw), ReviewAutoMarker+"held "); ok {
			if _, why, ok := strings.Cut(held, ": "); ok {
				return queued(why)
			}
			return "NOT confirmed yet — " + who + " is being dispatched by an earlier run of this command; you get one line when it starts or fails. Do not run hw review", false
		}
		if _, why, ok := strings.Cut(string(raw), "waiting for the cap: "); ok {
			return queued(why)
		}
		return "", false
	}
	for end := time.Now().Add(reviewReportWait); ; time.Sleep(100 * time.Millisecond) {
		line, final := read()
		if line == "" && time.Now().Before(end) {
			continue
		}
		if final {
			return line
		}
		os.WriteFile(told, nil, 0o666)
		if again, _ := read(); again != "" {
			return again
		}
		return "NOT confirmed yet — " + who + " is still being dispatched; you get one line when it starts or fails. Do not run hw review"
	}
}

const appendDetachedFinding = `[ -z "$journal" ] || (umask 077; mkdir -p -- "${journal%/*}" && printf '%s' "$frame" >> "$journal")`

// reviewScript is the detached `hw review --wait`: it records its outcome in the state file, retries a failure by itself, and tells the
// brainer when it gives up, or when it started after the report said it had not. Status reads the recorded outcome.
const reviewScript = `
hw="$1"; cs="$2"; lane="$3"; task="$4"; review="$5"; route="$6"; pane="$7"; st="$8"; log="$9"; told="${10}"; pause="${11}"; tries="${12}"; journal="${13}"; frame="${14}"; shift 14
bt=$(printf '\140'); tab=$(printf '\t')
put() { printf '%s\n%s\n' "$1" "$review" > "$st.$$" && mv "$st.$$" "$st"; }
say() { "$cs" --report "$route" "$pane" - "$lane: $1"; }
n=0
while :; do
  n=$((n+1)); rc=0
  "$hw" "$@" > "$log" 2>&1 || rc=$?
  [ "$rc" = 0 ] && break
  why=$(grep -F '✗' "$log" | head -n 1 | sed 's/^.*✗[^ ]* *//')
  [ -n "$why" ] || why=$(grep -v '^[[:space:]]*$' "$log" | tail -n 1)
  why=$(printf '%s' "${why:-no output}" | cut -c1-300)
  local_review=$(sed -n 's/^` + ReviewLocalOnlyMarker + `//p' "$log" | head -n 1)
  kind=failed; attempts="$n tries"
  if [ -n "$local_review" ]; then
    review="$local_review"; kind=refused; tries=1; attempts="$n try; no retry"
  fi
  put "$kind${tab}hw review exit $rc${tab}$why"
  if [ "$n" -ge "$tries" ]; then
    if ! say "the independent review was NOT dispatched (hw review exit $rc, $attempts: $why): run $bt$review$bt"; then
      # The frame is already JSON; escape the command before filling its report.
      quoted=${review//\\/\\\\}; quoted=${quoted//\"/\\\"}
      for ((i=1; i<32; i++)); do
        printf -v hex '%02x' "$i"; printf -v char '%b' "\\x$hex"
        quoted=${quoted//"$char"/"\\u00$hex"}
      done
      frame=${frame/"Dispatch the independent review: REVIEW_COMMAND"/"Dispatch the independent review: $quoted"}
      ` + appendDetachedFinding + `
    fi
    exit 0
  fi
  sleep "$pause"
  grep -qs review_accepted "${log%/*}/receipt.jsonl" && exit 0
done
got=$(sed -n 's/^review-auto: \(started .*\)$/\1/p; s/^review-auto: \(skip .*\)$/\1/p' "$log" | tail -n 1)
if [ -z "$got" ] && grep -q '^review-auto: held ' "$log"; then exit 0; fi # a dispatch of this review is in flight: its own copy reports
put "ok${tab}$got"
if [ -e "$told" ]; then say "the independent review of $task is dispatched: ${got:-hw review exit 0}"; fi
`

// reviewDetached starts reviewScript in a process of its own that outlives this one and the pane; false when it could not be started.
func (c *Ctx) reviewDetached(hwBin string, env []string, lane, task, review, state, log, told string, args []string) bool {
	bash, ok := c.lookPath("bash")
	if !ok {
		return false
	}
	var journal, frame string
	if c.DeferFinding != nil && c.get("HW_CORE_READONLY") != "1" {
		journal, frame = c.DeferFinding(c.brainRoot(), lane, task, c.envelopePrefix()+":review-dispatch", "Findings: Dispatch the independent review: REVIEW_COMMAND")
	}
	argv := append([]string{"-c", reviewScript, "_", hwBin, c.channelSend(), lane, task, review, c.route(), c.get("HW_INVOKER_PANE"), state, log, told, reviewRetryPause, reviewTries, journal, frame}, args...)
	cmd := exec.Command(bash, argv...)
	cmd.Dir = filepath.Dir(filepath.Clean(c.BinDir)) // not the worktree: a close removes what runs in it
	cmd.Env = append(env, "HW_BRAIN_ROOT="+cmd.Dir)
	return reviewSpawn(cmd) == nil
}

// reviewSpawn starts the detached copy. A var: this package's tests run it in the foreground, to read what it did.
var reviewSpawn = func(cmd *exec.Cmd) error {
	cmd.SysProcAttr = detachedAttr()
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // never waited for by the invoker's exit
	return nil
}

func (c *Ctx) noteWork(lane, task, kind, line string) {
	c.deliver(line, "")
	if c.IndexFindings != nil {
		if err := c.IndexFindings(c.brainRoot(), lane, task, c.envelopePrefix()+":"+kind, "Findings: "+line); err != nil {
			c.errf("done-invoker: work list could not be marked: %v\n", err)
		}
	}
}

// leaseByVerdict is the review's report, as the build sees it: `hw chaining-lease-verdict` reads this run's review.md and ends (approve)
// or shortens (changes-needed) the default lease of the build it judged. hw's own warning is the whole outcome: a report is never refused for it.
func (c *Ctx) leaseByVerdict(hwBin, reviewOf, status string) {
	if status == "done" && reviewOf != "" {
		c.run(runOpts{stdin: c.Stdin, stdout: c.Stdout, stderr: c.Stderr}, hwBin, "chaining-lease", "verdict", c.runDir())
	}
}
