// Package suite is the Go suite runner (setup/plan-2.5.md step 7). Part 1 builds the job list; nothing runs it yet.
package suite

import (
	"os"
	"regexp"
	"strings"
	"time"
)

// Kind is the `kind` column of HW_TEST_RESULTS and HW_TEST_TIMINGS.
type Kind string

const (
	Subject     Kind = "subject"
	GoTest      Kind = "go-test"
	GuardNode   Kind = "guard-node"
	GuardMutate Kind = "guard-mutate"
)

// Job is one row of the job table. The Child field of the design is part 2's type.
type Job struct {
	Name    string // the `job` column
	Kind    Kind
	Tracked bool
	Budget  time.Duration // 0: none
	Expect  time.Duration // last measured time, for the order
	NoRetry bool          // does not parse, mutation arm
}

var exclusiveHeader = regexp.MustCompile(`^# suite-lane: exclusive([^A-Za-z0-9_-]|$)`)

// Exclusive says whether a subject declares, in the comment block above its first command, that it runs alone.
func Exclusive(path string) bool {
	b, _ := os.ReadFile(path)
	for i, l := range strings.Split(string(b), "\n") {
		switch {
		case i == 0 && strings.HasPrefix(l, "#!"):
		case exclusiveHeader.MatchString(l):
			return true
		case strings.HasPrefix(l, "#") || strings.TrimSpace(l) == "":
		default:
			return false
		}
	}
	return false
}
