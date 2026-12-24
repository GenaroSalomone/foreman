package main

// The suites a push runs, and how a signal to the push ends them.

import (
	"maps"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"
)

var trainStopGrace = 30 * time.Second // a test shortens it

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

// endSuites is TERM, grace, KILL on every suite still running, with trainStopTree; from here on none starts.
func (r *trainRun) endSuites() {
	r.mu.Lock()
	r.stopping = true
	running := maps.Clone(r.suites)
	r.mu.Unlock()
	var all sync.WaitGroup
	for pid, gone := range running {
		all.Add(1)
		go func() {
			defer all.Done()
			trainStopTree(pid, gone)
		}()
	}
	all.Wait()
}

// trainStopTree TERMs root and everything under it (CONT: a TERM stays pending on a stopped process), as setup/heavy ends a
// tree, waits for done and KILLs what outlived the grace.
func trainStopTree(root int, done <-chan error) {
	tree := doneTreePids(root)
	for _, p := range tree {
		syscall.Kill(p, syscall.SIGTERM)
		syscall.Kill(p, syscall.SIGCONT)
	}
	end := time.Now().Add(trainStopGrace)
	select {
	case <-done:
		done = nil
	case <-time.After(trainStopGrace):
	}
	for time.Now().Before(end) && slices.ContainsFunc(tree, pidAlive) { // the root is gone, what it started may not be
		time.Sleep(100 * time.Millisecond)
	}
	for _, p := range tree {
		syscall.Kill(p, syscall.SIGKILL)
	}
	if done != nil {
		<-done
	}
}
