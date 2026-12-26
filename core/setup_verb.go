package main

// `hw-core setup …`: the installer, which install.sh execs once it holds this binary (internal/setup).

import (
	"io"

	"hwcore/internal/setup"
)

func runSetup(args []string, out, errw io.Writer) int {
	return setup.Main(args, setup.OSVars(), out, errw)
}
