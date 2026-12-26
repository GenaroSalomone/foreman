package main

// --hw-audit-refresh and --hw-clip-clear are this binary started again as a process of its own, which outlives the command
// that started it.

import "os"

// The dispatch is an init here, not a case of run(): under `go test` "this binary" is the test binary, which would ignore
// the word, run every test again and start itself once per look. Every build that can spawn a child compiles this file.
func init() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--hw-audit-refresh":
			os.Exit(auditRefresh(os.Args[2:]))
		case "--hw-clip-clear":
			os.Exit(clipClear(os.Args[2:], os.Stdin))
		}
	}
}
