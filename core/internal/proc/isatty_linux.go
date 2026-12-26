//go:build linux

package proc

import "syscall"

const ioctlReadTermios = syscall.TCGETS
