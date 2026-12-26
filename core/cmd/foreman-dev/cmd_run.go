package main

import (
	"cmp"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"hwcore/internal/suite"
)

func init() { commands["run"] = run }

// run is the gate: `run [--shadow] [--keep-going] [root]`, or `run --base <ref> <subject>...` on the current tree, the gate chosen by the environment as for setup/test-hw.
func run(args []string) int {
	o := suite.Options{Out: os.Stdout, Err: os.Stderr, Stop: make(chan os.Signal, 2)}
	for i, a := range args {
		switch {
		case a == "--base": // what follows the ref are its subjects
			if len(args) < i+2 || args[i+1] == "" {
				fmt.Fprintln(os.Stderr, "not ok - test-hw: --base takes <ref> <subject>...: setup/tests files run on that ref and on this tree")
				return 2
			}
			signal.Notify(o.Stop, syscall.SIGINT, syscall.SIGTERM)
			return suite.Base(cmp.Or(o.Root, treeRoot()), args[i+1], args[i+2:], os.Stderr, o.Stop)
		case a == "--shadow":
			o.Shadow = true
		case a == "--keep-going":
			o.KeepGoing = true
		case len(a) > 0 && a[0] != '-' && o.Root == "":
			o.Root = a
		default:
			fmt.Fprintf(os.Stderr, "not ok - runner: unknown argument %s (the only ones are --keep-going and --base <ref> <subject>...)\n", a)
			return 2
		}
	}
	self, err := os.Executable()
	code := 1
	if err == nil {
		full := append([]string{self, "run"}, args...) // no root: inside the copy it is the current directory
		code, err = suite.Start(o, slices.DeleteFunc(full, func(a string) bool { return a == o.Root }))
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "not ok - runner snapshot: %v\n", err)
	}
	return code
}
