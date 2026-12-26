package main

import (
	"os"

	"hwcore/internal/devtools"
)

func init() {
	commands["safe-mutate"] = func(a []string) int { return devtools.SafeMutate(a, os.Stdin, os.Stdout, os.Stderr) }
}
