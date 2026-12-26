package main

import (
	"time"

	"hwcore/invokers"

	"hwcore/internal/proc"
)

// resolvePRRef is invokers.ResolvePR run through gh in dir (HW_GH when set): the `gh pr view` argument of the PR the build's work
// lives in. Read-only; a gh that is missing or fails leaves the base/branch fallback.
func resolvePRRef(getenv func(string) string, dir, sha, base, branch string) string {
	gh := getenv("HW_GH")
	if gh == "" {
		gh = "gh"
	}
	return invokers.ResolvePR(func(args ...string) (string, int) {
		r := proc.ExtRun(proc.ExtCall{Dir: dir, Name: gh, Args: args, Timeout: 60 * time.Second})
		return r.Out, r.RC
	}, sha, base, branch)
}
