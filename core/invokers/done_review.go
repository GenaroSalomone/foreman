package invokers

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// The build side of the independent review (design §8 C4, §6 brief 3). Two edges of done-invoker, each read-only toward GitHub:
//   - draftPRGate, before the gates: a build that owes the review, on a product lane, does not close while its open PR is ready for
//     review. The PR is opened as a draft and `hw done` prints `gh pr ready` only for an approved head.
//   - reviewAfterDelivery, after the report is delivered: `hw review <lane> <task> --wait` (detached: it holds for the load cap) dispatches the reviewer, and a failure prints
//     the command for the brainer and sends it to the brainer, or owes it in the lane ledger (review_owed=1 stands in the receipt, so
//     nothing reads the failure as «nothing owed»).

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

func (c *Ctx) personalPiReview(receipt string) bool {
	return (receiptValue(receipt, "pi_roster") == "personal" || c.get("HW_PI_PROFILE") == "personal") &&
		receiptValue(receipt, "review_of_t"+c.taskSeq()) != ""
}

func (c *Ctx) reviewPluginProof(receipt, skills, summary string, proof *TranscriptProof, why string) (string, error) {
	if c.personalPiReview(receipt) && (proof == nil || proof.Vendor != "pi") {
		return "", die("personal Pi reviewer: no usable Pi transcript (%s); close with done-invoker --blocked. NOTHING was sent or marked.", why)
	}
	return PluginReviewGate(skills, summary, proof, why)
}

// reviewDispatchedHere is whether done-invoker dispatches the independent review itself: a delivered build that owes it, at task 1.
func (c *Ctx) reviewDispatchedHere(receipt, status string) bool {
	return status == "done" && c.taskSeq() == "1" && receiptValue(receipt, "review_owed") != ""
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

// reviewAutoProbe asks `hw review <lane> <task> --auto --dry-run` whether a reviewer is owed again: a diff with no code, an approval that
// carries, and a fix round after an approve owe none (review-agility; the table is core/t6_review_auto.go's). It runs before the report is
// composed, so the report says what will happen, and before the review and the speculative suite are started. Any failure leaves the
// answer empty, which is today's behaviour: the review is dispatched.
func (c *Ctx) reviewAutoProbe(hwBin, receipt, status, project, task string) {
	if !c.reviewDispatchedHere(receipt, status) {
		return
	}
	var b bytes.Buffer
	if c.run(runOpts{stdout: &b, stderr: &b, env: c.environWithout("HW_TASK=", "HW_RUN=")}, hwBin, "review", project, task, "--auto", "--dry-run") != 0 {
		return
	}
	for _, l := range strings.Split(b.String(), "\n") {
		if rest, ok := strings.CutPrefix(l, ReviewAutoMarker); ok {
			if kind, note, _ := strings.Cut(rest, " "); kind == "skip" {
				c.autoSkip = note
			}
		}
	}
}

// reviewOwedNote is the last line of the report a brainer reads when done-invoker is about to dispatch the review: the report goes
// out before the dispatch, so it says what will happen, not that it happened, and a brainer that runs `hw review` by hand anyway
// meets the per-task dispatch lock. The reviewer's name is the one `hw review` will give it for the build's head; without a head
// (not a git checkout) the line names no reviewer.
func (c *Ctx) reviewOwedNote(receipt, status, workdir, task string) string {
	if !c.reviewDispatchedHere(receipt, status) {
		return ""
	}
	if c.autoSkip != "" {
		return "review: " + c.autoSkip
	}
	who := ""
	var b bytes.Buffer
	if rc := c.run(runOpts{stdout: &b}, "git", "-C", workdir, "rev-parse", "HEAD"); rc == 0 {
		if sha := strings.TrimSpace(b.String()); len(sha) >= reviewShortLen {
			who = " (reviewer " + ReviewTaskName(task, sha[:reviewShortLen]) + ")"
		}
	}
	return "review: done-invoker dispatches it right after this report" + who + " — do not run hw review; if hw status shows neither the reviewer nor a «waiting for the load cap» row in a few minutes, run it"
}

// reviewAfterDelivery runs `hw review <lane> <task> --wait` once the report is delivered: task 1 of a build that owes the review (a
// re-task's re-check is the brainer's `hw next` onto the kept reviewer pane). It never changes the report's outcome.
func (c *Ctx) reviewAfterDelivery(hwBin, receipt, status, project, task string) {
	if !c.reviewDispatchedHere(receipt, status) {
		return
	}
	if c.autoSkip != "" { // the report said why
		c.printf(c.Stdout, "independent review: %s\n", c.autoSkip)
		return
	}
	// `review` is a brainer verb: bin/hw refuses it for an executor (HW_TASK/HW_RUN set), so the invoker, which is hw's own, runs it
	// without them, as qaLedgerRow does for `ledger` (setup/tests/1338).
	env := c.environWithout("HW_TASK=", "HW_RUN=")
	args := []string{"review", project, task}
	// Only a Claude review inherits the build's Claude account. Pi chooses its login independently.
	if c.laneEntry(project)["pi_profile"] != "personal" {
		if account := receiptValue(receipt, "account"); KnownAccount(account) {
			args = append(args, "--account", account)
		} else if account != "" {
			c.errf("the receipt names account %q, which hw does not know: the review runs on the lane's own account.\n", account)
		}
	}
	// --wait: a machine over the load/memory cap holds the dispatch (hw status lists it as waiting) instead of leaving the review owed
	// for a brainer to re-run by hand. A wait is minutes, longer than this command may live (its Bash call is cut): a detached copy
	// carries it, and tells the brainer or the ledger when it still fails. Without a detached copy the wait runs here.
	args = append(args, "--wait")
	review := "hw " + strings.Join(args, " ") // what a brainer re-runs: a bare `hw review` always dispatches
	args = slices.Insert(args, 3, "--auto")   // what runs: a delivered build that touches a sensitive zone is dispatched as a full review (core/t6_review_auto.go)
	if c.reviewDetached(hwBin, env, project, review, args) {
		c.printf(c.Stdout, "independent review handed to a detached `%s`: it waits for the load cap if the machine is over it (hw status lists it as waiting) and dispatches when it clears.\n", review)
		return
	}
	if rc := c.run(runOpts{stdout: c.Stdout, stderr: c.Stderr, env: env}, hwBin, args...); rc != 0 {
		c.printf(c.Stdout, "THE REPORT IS DELIVERED AND SAFE, but the independent review was NOT dispatched (hw review exit %d; review_owed=1 stands in the receipt). Brainer: run `%s` once the cause above is fixed.\n", rc, review)
		c.tellReviewNotDispatched(project, review, rc)
		return
	}
	c.printf(c.Stdout, "independent review dispatched by `%s`.\n", review)
}

// reviewScript is the detached `hw review --wait`: it ends as tellReviewNotDispatched does (the brainer is told; when that fails, the lane ledger owes it).
const reviewScript = `
hw="$1"; cs="$2"; ledger="$3"; lane="$4"; review="$5"; route="$6"; pane="$7"; shift 7
rc=0; bt=$(printf '\140')
"$hw" "$@" || rc=$?
[ "$rc" = 0 ] && exit 0
"$cs" --report "$route" "$pane" - "$lane: the independent review was NOT dispatched (hw review exit $rc): run $bt$review$bt" ||
  "$ledger" --lane "$lane" add owed "run $review (exit $rc)"
`

// reviewDetached starts `hw review --wait` in a process of its own that outlives this one; false when it could not be started.
func (c *Ctx) reviewDetached(hwBin string, env []string, lane, review string, args []string) bool {
	bash, ok := c.lookPath("bash")
	if !ok {
		return false
	}
	argv := append([]string{"-c", reviewScript, "_", hwBin, c.channelSend(), c.BinDir + "/ledger", lane, review, c.route(), c.get("HW_INVOKER_PANE")}, args...)
	cmd := exec.Command(bash, argv...)
	cmd.Dir = c.Cwd
	cmd.Env = append(env, "HW_BRAIN_ROOT="+filepath.Dir(filepath.Clean(c.BinDir)))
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

// tellReviewNotDispatched puts the failed dispatch where the brainer will see it: the line above goes to this executor's stdout, in a
// pane nobody reads, after the report is already delivered. One line goes to the brainer; when that delivery fails too, the lane's
// ledger (bin/ledger, re-injected at start, resume and compaction) owes it.
func (c *Ctx) tellReviewNotDispatched(lane, review string, rc int) {
	if c.deliver(sprintf("%s: the independent review was NOT dispatched (hw review exit %d): run `%s`", lane, rc, review), "") == 0 {
		return
	}
	c.oweInLedger(lane, sprintf("run %s (exit %d)", review, rc))
}

// owe tells the brainer one line and, whether or not it heard, owes the same in the lane ledger: a closed brainer reads it at its start.
func (c *Ctx) owe(lane, line, row string) {
	c.deliver(line, "")
	c.oweInLedger(lane, row)
}

// oweInLedger is the lane ledger's owed row; the warning names it when even the ledger could not be marked.
func (c *Ctx) oweInLedger(lane, row string) {
	cmd := exec.Command(c.BinDir+"/ledger", "--lane", lane, "add", "owed", row)
	cmd.Env = append(os.Environ(), "HW_BRAIN_ROOT="+filepath.Dir(filepath.Clean(c.BinDir)))
	if out, err := cmd.CombinedOutput(); err != nil {
		c.errf("done-invoker: warning: the %s ledger could not be marked (%s): %s\n", lane, strings.TrimSpace(string(out)), row)
	}
}

// leaseByVerdict is the review's report, as the build sees it: `hw chaining-lease-verdict` reads this run's review.md and ends (approve)
// or shortens (changes-needed) the default lease of the build it judged. hw's own warning is the whole outcome: a report is never refused for it.
func (c *Ctx) leaseByVerdict(hwBin, reviewOf, status string) {
	if status == "done" && reviewOf != "" {
		c.run(runOpts{stdin: c.Stdin, stdout: c.Stdout, stderr: c.Stderr}, hwBin, "chaining-lease-verdict", c.runDir())
	}
}
