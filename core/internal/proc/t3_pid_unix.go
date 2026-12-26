//go:build !windows

package proc

import "syscall"

// T3PidAlive is `kill -0 <pid>`: the process exists and this one may signal it.
func T3PidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }
