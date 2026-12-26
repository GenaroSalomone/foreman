package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"

	"hwcore/internal/suite"
)

func init() { commands["plan"] = plan }

// plan prints what a gate would run, one job per line, then the order the jobs start in. The environment selects the gate.
func plan(args []string) int {
	p, err := suite.Make(cmp.Or(append(args, ".")...), os.Getenv)
	for _, n := range p.Notes {
		fmt.Fprintln(os.Stderr, "plan: "+n)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "not ok - plan: "+err.Error())
		var r suite.Refusal
		if errors.As(err, &r) {
			return r.Code
		}
		return 1
	}
	for _, j := range p.Jobs {
		fmt.Printf("%s\t%s\t%s\t%d\t%.6g\t%t\t%t\n", j.Name, j.Kind, j.Lane(), j.Budget.Milliseconds(), j.Expect.Seconds(), j.Tracked, j.NoRetry)
	}
	fmt.Print("#start ", strings.Trim(fmt.Sprint(p.Start), "[]"))
	fmt.Printf("\n#go partitions %d of %d\n", p.GoRun, p.GoAll)
	return 0
}
