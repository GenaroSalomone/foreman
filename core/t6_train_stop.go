package main

// The suites a push runs, and how a signal to the push ends them.

import (
	"maps"
	"os"
	"os/exec"
	"sync"
	"time"

	"hwcore/internal/machine"
)

var trainStopGrace = 30 * time.Second // a test shortens it

// pushEvent tracks the unmatched start and serializes normal verdicts with the signal handler.
func (r *trainRun) pushEvent(verb, sha string, verdict ...string) {
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		select {}
	}
	defer r.mu.Unlock()
	r.pendingPush = ""
	if verb == "push-start" {
		r.pendingPush = sha
	}
	r.event(verb, "", sha, verdict...)
}

// startSuite starts a suite the signal handler knows how to end. Its wait, and any later start, never return once the train is
// stopping: what a suite cut short said must move nothing.
func (r *trainRun) startSuite(cmd *exec.Cmd) (wait func() error, err error) {
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		select {}
	}
	defer r.mu.Unlock()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	gone := make(chan error)
	if r.suites == nil {
		r.suites = map[int]chan error{}
	}
	r.suites[cmd.Process.Pid] = gone
	return func() error {
		err := cmd.Wait()
		close(gone)
		r.mu.Lock()
		delete(r.suites, cmd.Process.Pid)
		stopping := r.stopping
		r.mu.Unlock()
		if stopping {
			select {}
		}
		return err
	}, nil
}

// runStartedSuite is cmd.Run for a suite.
func (r *trainRun) runStartedSuite(cmd *exec.Cmd) error {
	wait, err := r.startSuite(cmd)
	if err != nil {
		return err
	}
	return wait()
}

// endSuites is machine.EndTree on every suite still running, as setup/heavy ends a tree; from here on none starts.
func (r *trainRun) endSuites() {
	r.mu.Lock()
	r.stopping = true
	running := maps.Clone(r.suites)
	r.mu.Unlock()
	var all sync.WaitGroup
	host := machine.New(os.Getenv)
	for pid, gone := range running {
		all.Add(1)
		go func() {
			defer all.Done()
			host.EndTree(pid, trainStopGrace)
			<-gone // the suite's own Wait
		}()
	}
	all.Wait()
}
