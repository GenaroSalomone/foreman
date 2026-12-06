package main

import (
	"fmt"
	"os"
	"time"
)

// traced is the one place HW_TRACE is read (v2 goal 4: "every non-waiting verb answers in p50 <= 100 ms, measured by HW_TRACE"). With
// HW_TRACE=<path> it appends ONE line when the verb returns: `ts<TAB>verb<TAB>wall_ms<TAB>cpu_ms<TAB>exit` (ts is RFC 3339 UTC; cpu_ms
// is this process plus the children it waited for). Unset, it is one Getenv and f() itself: no clock, no file. A path that cannot be
// opened is silent: a trace never changes what a verb prints or returns. A verb that exec's away or os.Exit's itself writes no line.
func traced(getenv func(string) string, args []string, f func() int) int {
	path := getenv("HW_TRACE")
	if path == "" {
		return f()
	}
	start := time.Now()
	rc := f()
	writeTrace(path, args, start, time.Now(), cpuMillis(), rc)
	return rc
}

func writeTrace(path string, args []string, start, end time.Time, cpu int64, rc int) {
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	line := fmt.Sprintf("%s\t%s\t%d\t%d\t%d\n", end.UTC().Format(time.RFC3339), verb, end.Sub(start).Milliseconds(), cpu, rc)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	f.WriteString(line) // one write on an O_APPEND file: two verbs tracing at once do not interleave
	f.Close()
}
