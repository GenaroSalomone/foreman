package suite

import (
	"os"
	"path/filepath"
	"strconv"
	"time"

	"hwcore/internal/machine"
)

// UnderHeavy is the command a full run started outside setup/heavy becomes, nil to run here: so that it waits its turn on
// the heavy ticket. CI and a nested run have no queue to wait in.
func UnderHeavy(getenv func(string) string, root string, run []string) []string {
	heavy := filepath.Join(root, "setup/heavy")
	if !machine.FullTurn || !machine.FullGate(getenv) || getenv("HW_HEAVY_RUNNING") == "1" || getenv("CI") == "true" || !executable(heavy) {
		return nil
	}
	return append([]string{"bash", heavy, "--tag", "suite", "--"}, run...)
}

// turn holds the full-suite turn of the old runners still alive in other worktrees, <work>/.locks/suite-queue/running, for
// a full run once the heavy ticket has let it through. It returns the release, or the signal that ended the wait.
// Delete with the old runner.
func (r *run) turn() (func(), os.Signal) {
	none := func() {}
	if !machine.FullTurn || !machine.FullGate(r.getenv) || r.getenv("TEST_HW_SUITE_QUEUE") == "off" {
		return none, nil
	}
	work := r.work()
	if work == "" {
		return none, nil
	}
	dir := work + "/.locks/suite-queue/running"
	if os.MkdirAll(filepath.Dir(dir), 0o755) != nil { // as the old runner: no queue to make, no queue to wait in
		return none, nil
	}
	gate, pid := &machine.Gate{Host: r.host, Start: machine.ProcStart}, strconv.Itoa(os.Getpid())
	for said := false; os.Mkdir(dir, 0o755) != nil; {
		if !gate.HolderAlive(dir) {
			os.RemoveAll(dir)
			continue
		}
		if !said {
			said = true
			r.sayf("runner: WAITING for the full-suite turn of an old runner, pid %s. Nothing is being killed.\n", machine.FirstLine(dir+"/owner.pid"))
		}
		select {
		case sig := <-r.Stop:
			return nil, sig
		case <-time.After(time.Second):
		}
	}
	machine.Owner{PID: pid, Start: machine.ProcStart(pid), Task: r.getenv("HW_TASK"), Cmd: "a full suite", At: strconv.FormatInt(time.Now().Unix(), 10)}.Write(dir)
	return func() {
		if machine.FirstLine(dir+"/owner.pid") == pid {
			os.RemoveAll(dir)
		}
	}, nil
}
