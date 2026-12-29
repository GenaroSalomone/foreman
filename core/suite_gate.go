package main

// Private entry points for the standalone tools that share machine's memory reading and suite slots.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"hwcore/internal/lanes"
	"hwcore/internal/machine"
	"hwcore/internal/proc"
)

const gateVerb = "__suite-gate"

// init, not a verb of the app, like watchVerb: a test's binary serves it too.
func init() {
	if len(os.Args) == 2 && os.Args[1] == "__memguard" {
		if line := machine.New(os.Getenv).Full(); line != "" {
			fmt.Println(line)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if (len(os.Args) == 3 || len(os.Args) >= 7) && os.Args[1] == gateVerb && os.Args[2] == "run" {
		if len(os.Args) == 3 { // capability check before replacing the Python caller
			os.Exit(0)
		}
		os.Exit(runInSuiteSlot(os.Args[3], os.Args[4], os.Args[5], os.Args[6:]))
	}
	if len(os.Args) != 6 || os.Args[1] != gateVerb {
		return
	}
	// Older checkouts still invoke the original request/reply protocol.
	pid, err := strconv.Atoi(os.Args[3])
	if err != nil {
		os.Exit(2)
	}
	g := machine.NewGate(os.Getenv, os.Args[2])
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sigs
		g.DropTickets(pid) // a caller that survives the signal must not be left heading the queue
		os.Exit(1)
	}()
	marker, behind, err := g.Take(pid, os.Args[4], os.Args[5])
	rc := 0
	switch {
	case errors.Is(err, machine.ErrNoGate):
		rc = 2
	case err != nil:
		rc = 1
	}
	if marker == "" {
		marker = "-"
	}
	fmt.Println(rc, marker, behind)
	os.Exit(0)
}

func runInSuiteSlot(root, what, priority string, args []string) int {
	work := os.Getenv("WORK")
	if work == "" {
		table, _ := lanes.LoadTable(filepath.Join(root, "projects.json"), os.Getenv("HOME"))
		if table == nil {
			fmt.Fprintln(os.Stderr, "suite-gate: hw-core could not resolve work-root; refusing to run without a suite slot")
			return 1
		}
		work = table.Work
	}
	g := machine.NewGate(os.Getenv, work)
	pid := os.Getpid()
	defer g.Release(pid)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	type result struct {
		marker string
		err    error
	}
	ready, stop := make(chan result, 1), make(chan struct{})
	go func() {
		marker, _, err := g.TakeUntil(pid, what, priority, stop)
		ready <- result{marker, err}
	}()
	var taken result
	select {
	case sig := <-sigs:
		close(stop)
		<-ready // settle acquisition before releasing anything
		return 128 + int(sig.(syscall.Signal))
	case taken = <-ready:
	}
	select {
	case sig := <-sigs:
		return 128 + int(sig.(syscall.Signal))
	default:
	}
	if taken.err != nil && !errors.Is(taken.err, machine.ErrCeiling) && !errors.Is(taken.err, machine.ErrNoGate) {
		return 2
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if taken.marker != "" {
		cmd.Env = append(os.Environ(), "HW_SUITE_GATE_HELD="+taken.marker)
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "suite-gate:", err)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return 127
		}
		return 126
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case sig := <-sigs:
			_ = cmd.Process.Signal(sig)
		case err := <-done:
			return proc.DoneExit(err)
		}
	}
}
