package main

import (
	"errors"
	"fmt"
	"os"

	"hwcore/internal/devtools"
	"hwcore/internal/devtools/lint"
	"hwcore/internal/gate"
)

func init() {
	commands["safe-mutate"] = func(a []string) int { return devtools.SafeMutate(a, os.Stdin, os.Stdout, os.Stderr) }
	commands["lint-shell"] = func(a []string) int { return lint.Run(a, os.Stdout, os.Stderr) }
	commands["shell-lint"] = shellLint
	commands[devtools.GuardMutateJob] = func(a []string) int {
		if len(a) != 0 {
			fmt.Fprintln(os.Stderr, "usage:", devtools.GuardMutateJob)
			return 2
		}
		return devtools.GuardMutate(".", os.Stdout)
	}
}

func shellLint(args []string) int {
	c := gate.Change{Out: os.Stderr}
	if len(args) >= 2 {
		c.Parent, c.Tree = args[0], args[1]
		args = args[2:]
	} else {
		args = nil
	}
	err := gate.LintShell(c, args)
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, err)
	var finding *gate.Refusal
	if errors.As(err, &finding) {
		return 1
	}
	return 2
}
