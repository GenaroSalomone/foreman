//go:build !windows

package proc

import "syscall"

// PidAlive is `kill -0 <pid>`: the shell's answer, so a process of another user (EPERM) is not alive.
func PidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }
