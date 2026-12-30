package main

import (
	"fmt"
	"os"

	"hwcore/internal/gate"
	"hwcore/internal/verdict"
)

const mergeUsage = "usage: setup/merge-task <branch> [-m <msg>]\n       setup/merge-task --base <branch> --advance <old> <new>\n"

func init() {
	commands["merge-task"] = mergeTask
	commands["verify-for-push"] = verifyForPush
}

func parseMerge(args []string) (m gate.Merge, help bool, err error) {
	empty := "" // the flag given an empty value: a caller's unset variable, never the default
	for i := 0; i < len(args); i++ {
		flag := args[i]
		next := func() string {
			i++
			if args[i] == "" {
				empty = flag
			}
			return args[i]
		}
		switch a := args[i]; {
		case a == "-h" || a == "--help":
			return m, true, nil
		case (a == "-m" || a == "--base") && i+1 >= len(args):
			return m, false, fmt.Errorf("%s needs a value", a)
		case a == "--advance" && i+2 >= len(args):
			return m, false, fmt.Errorf("--advance needs <old> <new>")
		case a == "-m":
			m.Msg = appendMessage(m.Msg, next())
		case a == "--base":
			m.Base = next()
		case a == "--advance":
			m.AdvOld, m.AdvNew = next(), next()
		case len(a) > 0 && a[0] == '-':
			return m, false, fmt.Errorf("unknown option %s", a)
		case m.Branch != "":
			return m, false, fmt.Errorf("one branch only (got %s and %s)", m.Branch, a)
		default:
			m.Branch = a
		}
	}
	switch {
	case empty != "":
		return m, false, fmt.Errorf("%s has an empty value", empty)
	case m.AdvOld != "" && (m.Branch != "" || m.Msg != ""):
		return m, false, fmt.Errorf("--advance takes no branch and no -m")
	case m.AdvOld == "" && m.Branch == "":
		return m, false, fmt.Errorf("name the branch to merge")
	}
	if m.Base != "" {
		if _, err := (verdict.Repo{}).Git("check-ref-format", "--branch", m.Base); err != nil {
			return m, false, fmt.Errorf("--base: %s is not a branch name", m.Base)
		}
	}
	return m, false, nil
}

func mergeTask(args []string) int {
	m, help, err := parseMerge(args)
	if help {
		fmt.Fprint(os.Stderr, mergeUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "merge-task: %v\n%s", err, mergeUsage)
		return 2
	}
	m.Out, m.Errs = os.Stdout, os.Stderr
	return m.Run()
}

func verifyForPush(args []string) int {
	gate.Scrub()
	root, err := verdict.Repo{}.Git("rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintf(os.Stderr, "verify-for-push: refusing: not in a git checkout: %v\n", err)
		return 1
	}
	v := gate.Verify{Root: root, Out: os.Stdout, Errs: os.Stderr}
	for _, a := range args {
		if a != "--full" {
			fmt.Fprintf(os.Stderr, "verify-for-push: unknown argument %s (the only one is --full)\n", a)
			return 2
		}
		v.Full = true
	}
	return v.Run()
}
