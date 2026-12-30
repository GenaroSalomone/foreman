package main

import (
	"os"

	"hwcore/internal/gatereceipt"
	"hwcore/internal/verdict"
)

// receipt leaves an executor's own run in its receipt with the run's exit.
func receipt(root, line, paths string) func(int) {
	return gatereceipt.Begin(verdict.Repo{Dir: root}, os.Getenv, line, paths)
}
