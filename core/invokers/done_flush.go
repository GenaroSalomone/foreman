package invokers

import (
	"os"
	"os/exec"
	"path/filepath"
)

// flushScript is what delivers a report queued for a brainer stuck on a dialog: after the invoker exits, `hw outbox flush` is
// retried every $every seconds until the outbox entry is gone (delivered, or the brainer's reopen delivered it), held as
// uncertain (a retry could duplicate it; one offered to a pi adapter cannot, its id is known there), or $max tries pass. A flush into a pane still on its dialog sends nothing (channel-send
// exit 7) and leaves the entry, so the pane being free again is exactly what lets the next try land.
const flushScript = `
pid="$1"; meta="$2"; hw="$3"; lane="$4"; pane="$5"; every="$6"; max="$7"
n=0
while kill -0 "$pid" 2>/dev/null && [ "$n" -lt 300 ]; do sleep 0.1; n=$((n + 1)); done
n=0
while [ -f "$meta" ] && [ "$n" -lt "$max" ]; do
  "$hw" outbox flush "$lane" --to "$pane" || :
  [ -f "$meta" ] || break
  ! grep -q '^state=uncertain' "$meta" || grep -q '^session=/' "${meta%.meta}.offer" 2>/dev/null || break
  sleep "$every"; n=$((n + 1))
done
`

// flushEvery is the seconds between flush tries (HW_QUEUED_FLUSH_EVERY_S, default 30), at least 1.
func (c *Ctx) flushEvery() int { return max(1, atoi10(c.or("HW_QUEUED_FLUSH_EVERY_S", "30"))) }

// flushWhenUnblocked starts the detached flush for the queued report `envelope`. Best effort: without it the report still waits in
// the outbox for `brain <lane>` or a manual `hw outbox flush`. It gives up after HW_BLOCKED_WAIT_HOURS (default 24), the time `hw reap`
// gives a waiting executor.
func (c *Ctx) flushWhenUnblocked(state, envelope, project string) {
	bash, ok := c.lookPath("bash")
	if !ok {
		return
	}
	logf, err := os.OpenFile(state+"/outbox-flush.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return
	}
	defer logf.Close()
	every := c.flushEvery()
	tries := atoi10(c.or("HW_BLOCKED_WAIT_HOURS", "24")) * 3600 / every
	meta := c.outboxDir() + "/" + outboxKey(envelope) + ".meta"
	cmd := exec.Command(bash, "-c", flushScript, "_", itoa(c.Pid), meta, c.BinDir+"/hw", project, c.get("HW_INVOKER_PANE"), itoa(every), itoa(tries))
	cmd.Dir = c.Cwd
	// `outbox` is a brainer verb: bin/hw refuses it where HW_TASK/HW_RUN are set (an executor's shell), and this process is the
	// invoker's own, as done_review.go's. Caught by the real probe: the flush the executor's env started was refused.
	exclude := []string{"HW_TASK=", "HW_RUN="}
	if c.ownedCore != "" {
		exclude = append(exclude, "HW_CORE=")
	}
	cmd.Env = append(c.environWithout(exclude...), "HW_BRAIN_ROOT="+filepath.Dir(filepath.Clean(c.BinDir)))
	if c.ownedCore != "" {
		cmd.Env = append(cmd.Env, "HW_CORE="+c.ownedCore)
	}
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = detachedAttr()
	if cmd.Start() != nil {
		return
	}
	go cmd.Wait() // never waited for by the invoker's exit; reaps in tests
}
