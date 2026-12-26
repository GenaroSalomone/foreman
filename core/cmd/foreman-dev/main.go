// foreman-dev is the developer's side of the toolchain, built from the tree it works on and never shipped in core/dist.
package main

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
)

// commands is filled by each cmd_*.go.
var commands = map[string]func(args []string) int{}

// planned are the commands of the parts not built yet: each arrives in its own cmd_*.go.
var planned = []string{"clean-install", "docs-site", "export", "homebrew", "release", "rules", "site-check"}

func main() { os.Exit(dispatch(os.Args[1:])) }

func names() []string {
	var out []string
	for n := range commands {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func dispatch(args []string) int {
	if len(args) > 0 {
		if run := commands[args[0]]; run != nil {
			return run(args[1:])
		}
		if slices.Contains(planned, args[0]) {
			fmt.Fprintf(os.Stderr, "foreman-dev %s: not built yet\n", args[0])
			return 2
		}
	}
	fmt.Fprintf(os.Stderr, "usage: foreman-dev <command> [arguments]; commands: %s\n", strings.Join(names(), ", "))
	return 2
}
