package main

// The retro batch: `hw done` of a setup build that leaves >= retroBatchMin retros owed dispatches ONE read-only
// `retro-batch-<yyyymmdd>` executor over the owed tasks, so a retro does not wait for a brainer to remember it.
// Its brief is the fixed template below; the list of owed tasks goes into the brief as the command that writes
// $HW_ARTIFACTS/tasks.txt (the batch has no worktree: that is its work directory), and the batch's OWN close clears every task in that file from retro-pending and leaves
// one Owed line in the setup ledger (the fixes it proposes), written by bin/ledger and not by a prose rule.
//
// shortcut: "live executors" is the lanes' ledgers' un-reported `running in` lines (bin/ledger, written by the dispatch), so a
// review run, which writes none, is not counted; "a batch is live" is a work/setup/retro-batch-* directory whose newest run
// `hw done` has not closed. One batch per calendar day: its brief file is the claim (O_EXCL), so two closes at once
// dispatch one, and a day's second batch waits for tomorrow's name.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	retroBatchPrefix  = "retro-batch-"
	retroBatchMin     = 10 // owed retros that start a batch
	retroBatchMaxLive = 10 // live executors at or over which nothing is launched (brain/CLAUDE.md, One heavy run at a time)
	retroBatchMaxLoad = 40.0
)

// retroBatchKey is the engram topic_key of a batch's findings, named in its brief and in the ledger line its close writes.
func retroBatchKey(batch string) string { return "setup/retro/" + strings.TrimPrefix(batch, "retro-") }

func isRetroBatch(task string) bool { return strings.HasPrefix(task, retroBatchPrefix) }

// retroLoad1 is the machine's 1-minute load average; ok false when it cannot be read (a machine that cannot say is not held).
// A var: the unit tests answer it. HW_LOAD1=<n> pins the reading (every test subject exports 0, setup/tests/_common.sh, so a loaded
// machine does not refuse the dispatches a subject rehearses); a value that is no number pins "cannot say".
var retroLoad1 = func() (float64, bool) {
	if pin := os.Getenv("HW_LOAD1"); pin != "" {
		v, err := strconv.ParseFloat(pin, 64)
		return v, err == nil
	}
	out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output() // `{ 3.49 3.12 2.80 }`
	f := strings.Fields(strings.Trim(string(out), "{} \n"))
	if err != nil || len(f) == 0 {
		b, err := os.ReadFile("/proc/loadavg")
		if err != nil {
			return 0, false
		}
		f = strings.Fields(string(b))
	}
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(f[0], ",", "."), 64)
	return v, err == nil
}

var retroDropEnv = map[string]bool{"HW_TASK": true, "HW_RUN": true, "HW_PROJECT": true, "HW_WORKDIR": true, "HW_ARTIFACTS": true,
	"HW_NO_REPORT": true, "HW_LAUNCH_MODE": true, "HW_PORT_WEB": true, "HW_PORT_API": true, "ENGRAM_PROJECT": true}

// retroBatchStart runs `<hw> <lane> <task> --brief <brief>` niced, detached, its output in log. A var: the unit tests answer it.
var retroBatchStart = func(hw, lane, task, brief, log string) error {
	nice, err := exec.LookPath("nice")
	if err != nil {
		return err
	}
	env := envWithout(os.Environ(), func(k string) bool { // a dispatch, not a child of the run that is closing: nothing of that run's identity goes along
		return retroDropEnv[k] || strings.HasPrefix(k, "HW_CHAINING_")
	})
	os.Remove(log)
	_, err = realDetach(nice, []string{"-n", "10", hw, lane, task, "--brief", brief}, env, log)
	return err
}

var retroLiveLine = regexp.MustCompile(`(?m)^- \S+ running in \S+ \(auto since \d{4}-\d{2}-\d{2}\)$`)

// retroLiveExecutors counts every lane's ledger line still `running` (not marked done, blocked or closed).
func (a *app) retroLiveExecutors() int {
	files, _ := filepath.Glob(a.c.brain + "/*/ledger.md")
	n := 0
	for _, f := range files {
		if body, ok := readText(f); ok {
			n += len(retroLiveLine.FindAllString(body, -1))
		}
	}
	return n
}

// retroBatchLive names a retro-batch work directory whose newest run has not been closed by `hw done` (no closed-by-hand marker),
// or has no run yet (a dispatch in flight). A closed audit leaves its work directory behind, so the directory alone says nothing.
func (a *app) retroBatchLive() string {
	dirs, _ := filepath.Glob(a.c.work + "/" + a.retroLane() + "/" + retroBatchPrefix + "*")
	for _, dir := range dirs {
		if !isDir(dir) {
			continue
		}
		runs := runsNewestFirst(dir + "/.hw")
		if len(runs) == 0 || closedByHand(dir+"/.hw/"+runs[0]) == nil {
			return filepath.Base(dir)
		}
	}
	return ""
}

// retroBatch is what `hw done` does for the retro batch after it recorded the close of a setup run: a batch's own close clears
// what it covered, any other close may start one. It says what it did or why it did not.
func (d *doneRun) retroBatch(proj, task, rundir string) {
	a := d.app
	if proj != a.retroLane() || a.c == nil {
		return
	}
	if isRetroBatch(task) {
		if retroReported(rundir) {
			wt := a.c.lanePath(proj, "worktree", task)
			if wt == "" {
				wt = a.c.work + "/" + proj + "/" + task
			}
			d.retroBatchClose(task, wt)
		}
		return
	}
	if a.getenv("HW_HOUSEKEEPING") == "0" || len(a.retroPending()) < retroBatchMin { // the count is a directory read; engram is asked only past it
		return
	}
	open, _ := a.retroOpen()
	if len(open) < retroBatchMin {
		return
	}
	n := itoa(len(open))
	if live := a.retroBatchLive(); live != "" {
		a.info("retro batch: " + n + " retros owed, " + live + " is already running — no second one")
		return
	}
	if live := a.retroLiveExecutors(); live >= retroBatchMaxLive {
		a.warn("retro batch SKIPPED: " + n + " retros owed but " + itoa(live) + " executors are live (cap " + itoa(retroBatchMaxLive) + ")")
		return
	}
	if l, ok := retroLoad1(); ok && l > retroBatchMaxLoad {
		a.warn(fmt.Sprintf("retro batch SKIPPED: %s retros owed but load1 is %.1f (cap %.0f)", n, l, retroBatchMaxLoad))
		return
	}
	batch := retroBatchPrefix + time.Now().Format("20060102")
	brief := a.c.brain + "/" + a.retroLane() + "/briefs/" + batch + ".md"
	f, err := os.OpenFile(brief, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		if os.IsExist(err) {
			a.info("retro batch: " + n + " retros owed, today's batch (" + batch + ") already ran — the next one waits for tomorrow's name")
		}
		return
	}
	_, err = f.WriteString(retroBatchBrief(batch, filepath.Dir(a.c.brain)+"/archive/"+a.retroLane(),
		reProjectDirChar.ReplaceAllString(pyRealpath(a.c.work+"/"+a.retroLane()), "-"), open))
	f.Close()
	if err == nil {
		err = retroBatchStart(d.binDir+"/hw", a.retroLane(), batch, brief, filepath.Join(a.c.brain, ".hw-retro-batch.log"))
	}
	if err != nil {
		os.Remove(brief) // the claim goes with the failure, so the next close tries again
		a.warn("retro batch NOT started: " + n + " retros owed, " + batch + " could not be dispatched (" + err.Error() + ")")
		return
	}
	a.info("retro batch: " + n + " retros owed — dispatched " + batch + " (read-only sonnet); its own close clears them")
}

// retroBatchClose is the batch's own close: every task in its $HW_ARTIFACTS/tasks.txt leaves retro-pending, and the fixes it proposed
// (one line each in proposals.txt) become ONE Owed line of the setup ledger.
func (d *doneRun) retroBatchClose(task, wt string) {
	a := d.app
	body, ok := readText(wt + "/tasks.txt") // a batch has no worktree: $HW_ARTIFACTS is its work directory
	if !ok {
		a.warn("retro batch " + task + " closed without a tasks.txt in " + wt + ": no retro-pending record was cleared")
		return
	}
	cleared := 0
	for _, t := range strings.Fields(body) {
		if a.clearRetroPending(t) > 0 {
			cleared++
		}
	}
	a.info("retro batch " + task + ": " + itoa(cleared) + " retro-pending record(s) cleared")
	k := 0
	if p, ok := readText(wt + "/proposals.txt"); ok {
		for _, l := range strings.Split(p, "\n") {
			if strings.TrimSpace(l) != "" {
				k++
			}
		}
	}
	if k == 0 {
		return
	}
	msg := fmt.Sprintf("retro fixes owed: %s, %d proposals", retroBatchKey(task), k)
	if d.ledgerCall(a.retroLane(), "add", "owed", msg) {
		a.info("ledger: owed — " + msg)
	}
}

// retroBatchBrief is the fixed template, shaped like setup/briefs/retro-batch-1125.md; only the owed list varies.
func retroBatchBrief(batch, archive, transcripts string, open []retroRecord) string {
	tasks := make([]string, len(open))
	for i, r := range open {
		tasks[i] = r.task
	}
	sort.Strings(tasks)
	key := retroBatchKey(batch)
	return fmt.Sprintf(`---
kind: audit
base: main
model: sonnet
requested_by: "standing order: retro each closed batch; dispatched by hw done, %[1]d setup runs owe a retro"
asked: investigate
---
# %[2]s — one batched retro of the setup runs still owing one

%[1]d setup runs reported done and still owe a retro. Do ONE batched retro aimed at the environment, not at the code they built.

FIRST, write the list this retro covers (the close of this task clears exactly the tasks in that file; delete a line only for a run you could not read):

`+"```sh"+`
cat > "$HW_ARTIFACTS/tasks.txt" <<'EOF'
%[3]s
EOF
`+"```"+`

Mechanism: the `+"`retro`"+` skill (`+"`setup/.claude/skills/retro/SKILL.md`"+`), applied to a batch. Inputs per run: `+"`archive/setup/<task>/`"+` (`+"`.artifacts`"+`, `+"`.hw/*/`"+`), the transcript under `+"`~/.claude*/projects/%[6]s-<task>/`"+`, and engram (`+"`mem_search`"+`, `+"`all_projects: true`"+`, `+"`match_mode: \"any\"`"+`, the task name). Precheck: `+"`ls %[5]s | head`"+` lists dirs. If the archive dirs are missing, report blocked.

Grep every transcript for friction signals first (a refused command retried, `+"`--blocked`"+`, `+"`ask-invoker`"+`, timeouts, `+"`exit 75`"+`, WAITING, a red gate outside the diff, a guard deny, a stall alert) and read only the runs that show them. Also judge the brainer's picks per run (model, effort, review list): was the review round worth it, did a cheaper model fail?

## Done when
- engram `+"`mem_save`"+`, `+"`topic_key: %[4]s`"+`, type `+"`discovery`"+`: frictions ranked by runs affected × time lost, 2-3 runs as evidence each, ONE proposed environment fix each (file, smallest change), flagging proposals that ADD machinery. No prose-rule fixes: a proposal is a tool change or a deletion.
- `+"`$HW_ARTIFACTS/proposals.txt`"+`: one line per proposed fix (the close counts them into the ledger).
- Do NOT run `+"`hw retro-done`"+`: the close of this task clears the tasks in tasks.txt.
- No code or rule changes: this task investigates.

## Limits
Read-only except the engram save and the two files in $HW_ARTIFACTS. Never `+"`pkill -f`"+`. No remote operation.
`, len(open), batch, strings.Join(tasks, "\n"), key, archive, transcripts)
}
