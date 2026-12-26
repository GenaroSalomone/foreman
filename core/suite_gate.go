package main

// The verb bin/suite-gate's sg_take calls: `__suite-gate <work> <caller pid> <what> <priority>` waits in the caller's place and
// takes the slot in its name, then prints `<status> <marker or -> <behind>` (0 held or ridden, 1 past the ceiling, 2 no gate).

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"hwcore/internal/machine"
)

const gateVerb = "__suite-gate"

// init, not a verb of the app, like watchVerb: a test's binary serves it too.
func init() {
	if len(os.Args) != 6 || os.Args[1] != gateVerb {
		return
	}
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
