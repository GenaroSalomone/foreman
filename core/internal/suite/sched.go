package suite

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/machine"
)

// Sched runs children on the machine's pool. Workers are taken only to start a child, as many as its Weight, so a run never
// holds one while it waits or prepares.
type Sched struct {
	Host    *machine.Host
	Pool    *machine.Pool // nil takes no worker
	Who     machine.Worker
	Jobs    int    // this run's own number
	Follow  bool   // the number follows the load (HW_TEST_JOBS unset)
	Base    string // child i writes Base/<i>.out and .err
	Prepare *Child // before the first worker is taken: compiling
	Poll    time.Duration
	Waited  *[2]time.Duration // when set, adds the time the machine refused a worker (0) or the machine alone (1)
	started *bool             // also counts children stopped by the wall, which do not have a verdict
}

type ended struct {
	i     int
	ran   Ran
	lease machine.Lease
}

// Run runs every child, the exclusive ones last and alone, in the order given otherwise, and calls done with each one's index.
// A signal from stop ends every running tree, frees every worker and is returned.
func (s Sched) Run(children []Child, done func(int, Ran), stop <-chan os.Signal) (os.Signal, error) {
	// a runner started by a job runs on its parent's worker, one at a time: a worker of its own would wait on its parent's
	if s.Host.Getenv("TEST_HW_NESTED") != "" {
		s.Pool, s.Jobs, s.Follow = nil, 1, false
	}
	os.MkdirAll(s.Base, 0o700)
	halt := make(chan struct{})
	if s.Prepare != nil {
		r, sig := unless(*s.Prepare, s.Host, s.Base+"/prepare", stop)
		if sig != nil {
			return sig, nil
		}
		if r.Code != 0 || r.Cut {
			return nil, fmt.Errorf("the preparation ended %d: see %s", r.Code, r.Err)
		}
	}
	if s.Poll == 0 {
		s.Poll = time.Second
	}
	var pooled, alone []int
	for i, c := range children {
		if c.Exclusive {
			alone = append(alone, i)
		} else {
			pooled = append(pooled, i)
		}
	}
	var (
		running, jobs      int
		read, said, looked time.Time
		saidWho            string
		exclusive          machine.Lease
		ends               = make(chan ended)
		launch             = func(i int, l machine.Lease) {
			c := children[i]
			if c.Env == nil {
				c.Env = os.Environ()
			}
			c.Env = append(c.Env[:len(c.Env):len(c.Env)], "TEST_HW_NESTED=1")
			running++
			go func() { ends <- ended{i, c.Run(s.Host, s.Base+"/"+strconv.Itoa(i), halt), l} }()
		}
	)
	defer func() {
		exclusive.Release()
		if s.Pool != nil {
			s.Pool.Leave(s.Who.PID)
		}
	}()
	reaped := func(e ended) {
		e.lease.Release()
		if s.started != nil && e.ran.Started {
			*s.started = true
		}
	}
	end := func(sig os.Signal) (os.Signal, error) {
		close(halt)
		for ; running > 0; running-- {
			reaped(<-ends)
		}
		return sig, nil
	}
	for left := len(children); left > 0; {
		select {
		case sig := <-stop:
			return end(sig)
		default:
		}
		if s.Host.Now().Sub(read) >= 30*time.Second {
			jobs, read = s.jobs(jobs), s.Host.Now()
		}
		refused := false
		began := s.Host.Now()
		for running < jobs && len(pooled) > 0 {
			var l machine.Lease
			if s.Pool != nil {
				var ok bool
				if l, ok = s.Pool.Take(s.worker(children[pooled[0]]), children[pooled[0]].Weight, running > 0); !ok {
					refused = true
					break
				}
			}
			launch(pooled[0], l)
			pooled = pooled[1:]
		}
		if len(pooled) == 0 && running == 0 && len(alone) > 0 {
			if s.Pool != nil && !exclusive.Held() { // kept between two exclusive children, so they run back to back
				exclusive, _ = s.Pool.Alone(s.worker(children[alone[0]]))
			}
			if s.Pool == nil || exclusive.Held() {
				launch(alone[0], machine.Lease{})
				alone = alone[1:]
			} else {
				refused = true
			}
		}
		if refused && running == 0 && s.Host.Now().Sub(looked) >= 30*time.Second {
			looked = s.Host.Now()
			if who := holders(s.Pool.Used()); who != saidWho || s.Host.Now().Sub(said) >= 5*time.Minute {
				saidWho, said = who, s.Host.Now()
				fmt.Fprintf(s.Host.Err, "runner: WAITING for a machine worker: %s. Nothing is being killed.\n", who)
			}
		}
		waited := -1
		if refused && s.Waited != nil {
			waited = 0
			if len(pooled) == 0 {
				waited = 1
			}
		}
		select {
		case sig := <-stop:
			return end(sig)
		case e := <-ends:
			running--
			left--
			reaped(e)
			read = time.Time{}
			done(e.i, e.ran)
		case <-time.After(s.Poll):
		}
		if waited >= 0 {
			s.Waited[waited] += s.Host.Now().Sub(began)
		}
	}
	return nil, nil
}

// unless runs c to its end, unless a signal from stop comes first: its whole tree ends and the signal is returned.
func unless(c Child, h *machine.Host, base string, stop <-chan os.Signal) (Ran, os.Signal) {
	select {
	case sig := <-stop:
		return Ran{}, sig
	default:
	}
	halt, ran := make(chan struct{}), make(chan Ran, 1)
	go func() { ran <- c.Run(h, base, halt) }()
	select {
	case sig := <-stop:
		close(halt)
		<-ran
		return Ran{}, sig
	case r := <-ran:
		return r, nil
	}
}

func (s Sched) worker(c Child) machine.Worker {
	w := s.Who
	w.Job = c.Argv[len(c.Argv)-1]
	return w
}

func holders(used []machine.Worker) string {
	out := make([]string, len(used))
	for i, w := range used {
		out[i] = fmt.Sprintf("pid %d, task %s, running %s", w.PID, w.Task, w.Job)
	}
	if len(out) == 0 {
		return "another run is ahead in the line, or wants the machine alone"
	}
	return strings.Join(out, "; ")
}

// jobs is how many this run starts at once: its own number, fewer in proportion above a load of twice the cpus, never under 1.
// A running child is never stopped for it.
func (s Sched) jobs(now int) int {
	n := max(s.Jobs, 1)
	if !s.Follow || n == 1 {
		return n
	}
	load, ok := s.Host.Load1()
	cpus := s.Host.Read().CPUs
	if ok && cpus > 0 && load > float64(2*cpus) {
		n = max(1, min(n-1, int(float64(n*2*cpus)/load)))
	}
	if now != 0 && n != now {
		fmt.Fprintf(s.Host.Err, "runner: load average %.2f on %d cpus — this run takes %d job(s) at once, not %d\n", load, cpus, n, now)
	}
	return n
}
