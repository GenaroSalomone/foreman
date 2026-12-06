//go:build !windows

package main

import "syscall"

// cpuMillis is the user+system CPU of this process and of the children it has waited for, in ms.
func cpuMillis() int64 {
	var ms int64
	for _, who := range []int{syscall.RUSAGE_SELF, syscall.RUSAGE_CHILDREN} {
		var ru syscall.Rusage
		if syscall.Getrusage(who, &ru) == nil {
			ms += ru.Utime.Sec*1000 + int64(ru.Utime.Usec)/1000 + ru.Stime.Sec*1000 + int64(ru.Stime.Usec)/1000
		}
	}
	return ms
}
