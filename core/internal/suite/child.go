package suite

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"hwcore/internal/machine"
	"hwcore/internal/proc"
)

// Child is how one job runs.
type Child struct {
	Argv, Env []string // a nil Env is the runner's
	Dir       string
	Cap       time.Duration // counted in loaded run time: see machine.Host.Stretch; a frozen child does not spend it
	Exclusive bool
	Merge     bool // stderr goes where stdout goes
	Weight    int  // the workers it takes and its GOMAXPROCS; 0 is one worker and leaves GOMAXPROCS alone

	Tmp            string    // its TMPDIR, the caller's to keep; empty: base.tmp, removed after
	Stdout, Stderr io.Writer // nil: base.out and base.err
}

// Ran is what a child left.
type Ran struct {
	Code       int
	Started    bool // the process was created
	Cut        bool // ended by Cap
	Start, End time.Time
	CPU        time.Duration // from Wait4, the whole reaped tree
	Out, Err   string        // paths
}

// Run runs c to its end. Its outputs are base.out and base.err, its TMPDIR base.tmp, removed after. A closed stop ends its
// whole tree.
func (c Child) Run(h *machine.Host, base string, stop <-chan struct{}) (r Ran) {
	r = Ran{Code: 126, Start: h.Now(), Out: base + ".out", Err: base + ".err"}
	defer func() { r.End = h.Now() }()
	out, err := os.Create(r.Out)
	if err != nil {
		return r
	}
	defer out.Close()
	errs, err := os.Create(r.Err)
	if err != nil {
		return r
	}
	defer errs.Close()
	tmp := c.Tmp
	if tmp == "" {
		tmp = base + ".tmp"
		if err := os.MkdirAll(tmp, 0o700); err != nil {
			fmt.Fprintln(errs, err)
			return r
		}
		defer removeTree(tmp)
	}

	cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = c.Dir, cmp.Or[io.Writer](c.Stdout, out), cmp.Or[io.Writer](c.Stderr, errs) // files, so a grandchild that keeps them holds nobody
	if c.Merge {
		cmd.Stderr = cmd.Stdout
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = c.Env
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(slices.Clone(cmd.Env), "TMPDIR="+tmp)
	if c.Weight > 0 {
		cmd.Env = append(cmd.Env, "GOMAXPROCS="+strconv.Itoa(c.Weight))
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(errs, err)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			r.Code = 127
		}
		return r
	}
	r.Started = true
	pid, exited := cmd.Process.Pid, make(chan struct{})
	var ended error
	go func() { ended = cmd.Wait(); close(exited) }()
	r.Cut = c.watch(h, pid, exited, stop)
	<-exited
	syscall.Kill(-pid, syscall.SIGKILL) // nothing of its group outlives it
	r.Code = proc.DoneExit(ended)
	r.CPU = cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
	return r
}

// watch stays with the child until it exits, or ends its tree: on stop, or past its cap (true).
func (c Child) watch(h *machine.Host, pid int, exited, stop <-chan struct{}) bool {
	grace := h.KillGrace()
	every := min(max(c.Cap/20, 50*time.Millisecond), 5*time.Second)
	var ran time.Duration
	for last := h.Now(); ; {
		var tick <-chan time.Time
		if c.Cap > 0 {
			tick = time.After(every)
		}
		select {
		case <-exited:
			return false
		case <-stop:
			h.EndTree(pid, grace)
			return false
		case <-tick:
			now := h.Now()
			if !h.Frozen(pid) {
				ran += time.Duration(float64(now.Sub(last)) / h.Stretch())
			}
			if last = now; ran >= c.Cap {
				h.EndTree(pid, grace)
				return true
			}
		}
	}
}

// removeTree deletes a child's TMPDIR, read-only directories (a Go module cache) included.
func removeTree(dir string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			os.Chmod(p, 0o700)
		}
		return nil
	})
	os.RemoveAll(dir)
}
