package main

// A warm train push runs first the jobs its tasks reach and, on the first red it can pin on a task by eject's own question, stops
// the suite: the rest of the run could only say the same after the culprit is taken off.

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const trainRedPoll = 200 * time.Millisecond

var trainStopGrace = 30 * time.Second // a test shortens it

// watchSuite runs cmd telling the runner what to start first (HW_TEST_FIRST) and reading the reds as they happen (HW_TEST_RED_LIVE).
func (r *trainRun) watchSuite(cmd *exec.Cmd, w, c string) (int, []trainHit) {
	first, live := r.state+"/"+r.proj+".first", r.state+"/"+r.proj+".red-live"
	os.Remove(live)
	var jobs []string
	_, reach, _ := r.reach(w, c)
	for _, res := range reach {
		if reached, all := trainReachJobs(res.Out); res.RC == 0 {
			if all {
				reached = []string{"*"} // its diff can have moved any job
			}
			jobs = append(jobs, reached...)
		}
	}
	if err := os.WriteFile(first, []byte(strings.Join(jobs, "\n")+"\n"), 0o666); err != nil {
		r.say("cannot write %s (%v): the suite runs in its own order", first, err)
	}
	cmd.Env = append(cmd.Env, "HW_TEST_FIRST="+first, "HW_TEST_RED_LIVE="+live)

	// the suite's output and the reruns' report share the writers
	out, errw, mu := r.out, r.err, &sync.Mutex{}
	r.out, r.err = lockedWriter{mu, out}, lockedWriter{mu, errw}
	defer func() { r.out, r.err = out, errw }()
	cmd.Stdout, cmd.Stderr = r.out, r.err
	cmd.WaitDelay = trainStopGrace

	wait, err := r.startSuite(cmd)
	if err != nil {
		return exitStatus(err), nil
	}
	done := make(chan error, 1)
	go func() {
		err := wait()
		if errors.Is(err, exec.ErrWaitDelay) { // returned only in place of nil: the suite itself was green
			err = nil
		}
		done <- err
	}()
	tick := time.NewTicker(trainRedPoll)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return exitStatus(err), nil
		case <-tick.C:
		}
		red := trainLiveRed(live)
		if len(red) == 0 {
			continue
		}
		r.say("red job(s) %s while the suite runs: asking whose they are", strings.Join(red, " "))
		pinned := r.pin(w, c, red)
		select {
		case err := <-done: // it ended while we asked: its final .red decides (eject), not the live reds
			return exitStatus(err), nil
		default:
		}
		if pinned == nil {
			r.say("not every red job is pinned on a task: the suite runs to its end")
			return exitStatus(<-done), nil
		}
		if slices.ContainsFunc(trainLiveRed(live), func(j string) bool { return !slices.Contains(red, j) }) {
			continue // another went red meanwhile: ask again about all of them
		}
		r.say("stopping the suite: the red is pinned")
		trainStopTree(cmd.Process.Pid, done)
		return 1, pinned
	}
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

// pin is who eject would take off for red, when every one of those jobs is red alone on some task; else nil.
func (r *trainRun) pin(w, c string, red []string) []trainHit {
	hits, ok := r.hits(w, c, red)
	if !ok {
		return nil
	}
	ejected, _ := r.culprits(hits, true) // all green alone pins nothing: no hit is h.alone
	for _, j := range red {
		if !slices.ContainsFunc(ejected, func(h trainHit) bool { return h.log != "" && slices.Contains(h.jobs, j) }) {
			return nil
		}
	}
	return ejected
}

// trainLiveRed are the jobs the runner has reported red so far.
func trainLiveRed(path string) []string {
	b, _ := os.ReadFile(path)
	out := doneLinesOf(string(b)) // whole lines only
	slices.Sort(out)
	return slices.Compact(out)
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
		time.Sleep(trainRedPoll / 2)
	}
	for _, p := range tree {
		syscall.Kill(p, syscall.SIGKILL)
	}
	if done != nil {
		<-done
	}
}
