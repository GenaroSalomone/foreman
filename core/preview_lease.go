package main

// A run's preview lease, <run>/lease: written by 1.x's `hw done --keep-preview`, still honoured until it expires.

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// previewNow is `date +%s`. It asks `date`, as bash does, so the clock of the contract world (a stub that answers
// HW_T4_NOW) is the clock of both implementations.
func previewNow() int64 {
	out, err := exec.Command("date", "+%s").Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	return n
}

// previewField is _lease_field: `sed -n "s/^<key>=//p" <run>/lease | head -1`.
func previewField(rundir, key string) string {
	data, err := os.ReadFile(rundir + "/lease")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(l, key+"=") {
			return strings.TrimPrefix(l, key+"=")
		}
	}
	return ""
}

// previewLeaseState is _lease_state: 0 a lease exists and has not expired, 1 none, 2 expired.
func previewLeaseState(rundir string) int {
	if !readableFile(rundir + "/lease") {
		return 1
	}
	until := previewField(rundir, "until")
	if until == "" || strings.Trim(until, "0123456789") != "" {
		return 2
	}
	n, err := strconv.ParseInt(until, 10, 64)
	if err != nil || previewNow() >= n {
		return 2
	}
	return 0
}
