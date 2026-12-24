package invokers

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Auto-land: the reviewer's own done-invoker, on an `approve`, puts the build it judged on its lane's train and starts a detached
// `hw train push`. It sits beside leaseByVerdict, which acts on the same verdict (train add first, then the builder's lease ends), and it
// runs whether or not the brainer is there: the report is safe by then, and the landing needs nobody. ReviewerGate has already passed in
// this process (review.md bound to the SHA the reviewer judged, `approve` carrying no blocker row), and `hw train add` asks the `hw done`
// merge gate again, so a head that moved since is refused there. A red push is `hw train push`'s own hold (`<lane>.held`): the detached
// copy tells the brainer, or owes it in the lane ledger, and later approvals do not push that same tree again.

// environWithout is the context's environment minus the variables that begin with any of prefixes (`HW_TASK=`): a brainer verb run
// by hw's own invoker runs without the executor's identity, which bin/hw would otherwise refuse (setup/tests/1338).
func (c *Ctx) environWithout(prefixes ...string) []string {
	var env []string
next:
	for _, kv := range c.environ() {
		for _, p := range prefixes {
			if strings.HasPrefix(kv, p) {
				continue next
			}
		}
		env = append(env, kv)
	}
	return env
}

// reviewVerdict is the verdict on review.md's first line ("approve", "changes-needed"), "" when there is none.
func reviewVerdict(artifacts string) string {
	b, err := os.ReadFile(artifacts + "/review.md")
	if err != nil {
		return ""
	}
	m := reviewHeadRe.FindStringSubmatch(strings.TrimRight(strings.SplitN(string(b), "\n", 2)[0], "\r"))
	if m == nil {
		return ""
	}
	return EffectiveVerdict(string(b), m[1])
}

// trainLane is whether the lane has a train: the lane whose checkout is brain itself (`hw train` refuses every other).
func (c *Ctx) trainLane(lane string) bool {
	co, _ := c.laneEntry(lane)["checkout"].(string)
	return co == "{brain}"
}

// landAfterDelivery lands the build an `approve` judged. A failed add never changes the report: it is told to the brainer, and owed in
// the lane ledger.
func (c *Ctx) landAfterDelivery(hwBin, reviewOf, artifacts, status string) {
	if status != "done" || reviewOf == "" || reviewVerdict(artifacts) != "approve" {
		return
	}
	lane, task, ok := strings.Cut(strings.SplitN(reviewOf, "@", 2)[0], ":")
	if !ok || !c.trainLane(lane) {
		return
	}
	env := c.environWithout("HW_TASK=", "HW_RUN=") // `train` is a brainer verb, as `review` is
	var out bytes.Buffer
	rc := c.run(runOpts{stdout: &out, stderr: &out, env: env}, hwBin, "train", "add", lane, task)
	// The add can eject another task before landScript starts counting events. Keep its delivery result, not the status recap; one its
	// executor did not get is the brainer's: told and owed, as a push does.
	for _, line := range strings.Split(out.String(), "\n") {
		ejected, ok := strings.CutPrefix(line, "hw train: EJECTED ")
		if !ok || !strings.Contains(line, " from train-") {
			continue
		}
		c.printf(c.Stdout, "%s\n", line)
		if strings.Contains(line, "could NOT be told") {
			other, _, _ := strings.Cut(ejected, " ")
			c.owe(lane, lane+": "+line, sprintf("%s EJECTED from the %s train by adding %s: fix it, then hw train add %s %s task:%s", other, lane, task, lane, other, other))
		}
	}
	if rc != 0 {
		why := strings.TrimSpace(out.String())
		c.printf(c.Stdout, "THE REPORT IS DELIVERED AND SAFE, but auto-land did NOT add %s:%s to the train (hw train add exit %d): %s\n", lane, task, rc, why)
		c.owe(lane, sprintf("%s: auto-land did NOT add %s to the train (hw train add exit %d): %s", lane, task, rc, strings.SplitN(why, "\n", 2)[0]), sprintf("run hw train add %s %s, then hw train push %s (exit %d) task:%s", lane, task, lane, rc, task))
		return
	}
	argv := []string{"-c", landScript, "_", hwBin, c.channelSend(), c.BinDir + "/ledger", lane, c.route(), c.get("HW_INVOKER_PANE"), c.brainRoot(), task}
	bash, found := c.lookPath("bash")
	cmd := exec.Command(bash, argv...)
	cmd.Dir = c.brainRoot()
	// the push outlives this reviewer, whose close removes its per-run TMPDIR: it must not inherit it (landScript makes its own)
	cmd.Env = append(c.environWithout("HW_TASK=", "HW_RUN=", "TMPDIR="), "HW_BRAIN_ROOT="+filepath.Clean(c.brainRoot()))
	if !found || reviewSpawn(cmd) != nil {
		c.printf(c.Stdout, "auto-land: %s:%s is on the train, but its push could not be started: run `hw train push %s`.\n", lane, task, lane)
		c.owe(lane, sprintf("%s: auto-land added %s but could not start its push: run `hw train push %s`", lane, task, lane), sprintf("run hw train push %s (%s is on the train) task:%s", lane, task, task))
		return
	}
	c.printf(c.Stdout, "auto-land: %s:%s is on the %s train; a detached `hw train push %s` lands it (a held train is pushed by it only when the tree changed since the red).\n", lane, task, lane, lane)
}

// landScript is the detached push: `hw train push` itself decides what a hold stops (HW_TRAIN_AUTO); a push that ended red leaves the hold, and the brainer is told, or the
// lane ledger owes it (a closed brainer reads the ledger at its start). A task the push took off the train (eject) is told and owed the same way. A push that failed leaving no hold writes
// `<lane>.failed`, a status line, and nobody is owed anything; one already running (it takes this add through its drain) or nothing to push
// writes nothing.
const landScript = `
hw="$1"; cs="$2"; ledger="$3"; lane="$4"; route="$5"; pane="$6"; brain="$7"; task="$8"
root=/private/tmp; [ -d "$root" ] || root=/tmp # the short root of the per-run TMPDIRs: a socket path is 103 characters
if own=$(mktemp -d "$root/hw-land.XXXXXX"); then export TMPDIR="$own"; trap 'rm -rf "$own"' EXIT; fi
bt=$(printf '\140')
state=$(git -C "$brain" rev-parse --path-format=absolute --git-common-dir) || exit 0
state="$state/hw-train"; mkdir -p "$state"; held="$state/$lane.held"; log="$state/$lane.auto.log"
tell() { "$cs" --report "$route" "$pane" - "$1"; "$ledger" --lane "$lane" add owed "$2"; }   # the brainer now, and the ledger for a closed one
ev="$state/$lane.events"; n0=0; [ -f "$ev" ] && n0=$(wc -l <"$ev")
# already on main before the push: it has nothing to push. Asked before: a push that advanced main and then failed is a failure
empty=; git -C "$brain" merge-base --is-ancestor "train-$lane" HEAD 2>/dev/null && empty=1
before=$(cat "$held" 2>/dev/null)   # a hold this push did not write is not its red
HW_TRAIN_AUTO=1 "$hw" train push "$lane" >>"$log" 2>&1; rc=$?
# a task a red push took off the train (an eject event, appended by this push): the rest went on, this one goes back to the brainer
new=""; [ -f "$ev" ] && new=$(tail -n "+$((n0 + 1))" "$ev")
printf '%s\n' "$new" | awk '$2 == "eject"' | while read -r _ _ t _ jobs _; do
  # a told event: the push itself gave the red to the task's executor, so the brainer only hears that it did
  if printf '%s\n' "$new" | grep -qF " told $t "; then
    "$cs" --report "$route" "$pane" - "$lane: $t was ejected from the train (red $jobs) and its executor was told."
    continue
  fi
  tell "$lane: a red auto-land push took $t off the train: red $jobs (log $log); the rest of the train went on. Fix it, then ${bt}hw train add $lane $t${bt}." \
       "$t EJECTED from the $lane train (red $jobs, log $log): fix it, then hw train add $lane $t task:$t"
done
[ "$rc" = 0 ] && exit 0
if [ ! -e "$held" ] || [ "$(cat "$held")" = "$before" ]; then
  # a push already running takes this add through its drain, and one with nothing to push lands nothing: neither is a failure
  kill -0 "$(cat "$state/$lane.push.lock/pid" 2>/dev/null)" 2>/dev/null && exit 0
  [ -n "$empty" ] && exit 0
  echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $rc $log" >"$state/$lane.failed"   # the line hw status shows (trainNotes)
  exit 0
fi
tell "$lane: auto-land push went RED, main did not move, and the $lane train is HELD (the red is not run again by itself). Read $log, fix it, then run ${bt}hw train push $lane${bt}: a green push clears the hold." \
     "train $lane HELD after a red auto-land push (log $log): fix it, then hw train push $lane task:$task"
`
