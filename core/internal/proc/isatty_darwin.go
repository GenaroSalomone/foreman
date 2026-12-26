//go:build darwin || freebsd || netbsd || openbsd

package proc

import "syscall"

const ioctlReadTermios = syscall.TIOCGETA
