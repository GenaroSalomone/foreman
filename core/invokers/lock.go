package invokers

import (
	"hwcore/internal/runlock"
)

// procStart is _invoker_proc_start: `ps -o lstart= -p PID` with runs of spaces
// squeezed and the ends trimmed ("" when ps says nothing).
func (c *Ctx) procStart(pid string) string {
	out, _ := c.out("ps", "-o", "lstart=", "-p", pid)
	return runlock.Squeeze(out)
}

// lockDir is the shared lock root: HW_LOCK_DIR (carried into every executor pane),
// else TMPDIR, else /tmp. Never the executor's per-run TMPDIR on its own (same rule as
// sharedLockDir in core/app.go; the invokers are a separate package).
func (c *Ctx) lockDir() string {
	if v := c.get("HW_LOCK_DIR"); v != "" {
		return v
	}
	return c.tmpdir()
}

func (c *Ctx) runLockPath() string { return runlock.Path(c.lockDir(), c.or("HW_RUN", "norun")) }

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// releaseRunLock is invoker_release_run_lock: BY IDENTITY, never by path.
func (c *Ctx) releaseRunLock() { runlock.Release(c.runLock, itoa(c.Pid)) }

// runLockAcquire is invoker_run_lock: one invoker at a time per run, by the protocol every taker of this lock shares.
func (c *Ctx) runLockAcquire() error {
	lock := c.runLockPath()
	err := runlock.Env{Prog: c.Prog, Pid: itoa(c.Pid), Now: c.Now, Sleep: c.Sleep, Wait: c.LockWait, ProcStart: c.procStart,
		Say: func(f string, a ...any) { c.errf(f, a...) }}.Acquire(lock)
	if err != nil {
		return die("%s", err.Error())
	}
	c.runLock = lock
	return nil
}
