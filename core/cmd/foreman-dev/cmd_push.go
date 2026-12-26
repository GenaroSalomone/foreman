package main

import (
	"fmt"
	"io"
	"os"

	"hwcore/internal/gate"
	"hwcore/internal/verdict"
)

// hookCmds is what `hook <name>` runs; `hooks install` installs gate.Hooks, a hook's stub once it is swapped.
var hookCmds = map[string]func(args []string, stdin io.Reader, stderr io.Writer) int{
	"pre-push":   prePush,
	"commit-msg": commitMsg,
}

func init() {
	commands["hook"] = hook
	commands["hooks"] = hooksCmd
}

func hook(args []string) int {
	if len(args) == 0 || hookCmds[args[0]] == nil {
		fmt.Fprintln(os.Stderr, "foreman-dev hook: no such hook")
		return 2
	}
	if err := gate.Freshen(verdict.Repo{}); err != nil {
		fmt.Fprintf(os.Stderr, "%s: refusing: %v\n", args[0], err)
		return 1
	}
	return hookCmds[args[0]](args[1:], os.Stdin, os.Stderr)
}

func prePush(args []string, stdin io.Reader, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "pre-push: refusing: no remote named")
		return 1
	}
	ok, report := verdict.DecidePush(verdict.Repo{}, args[0], stdin)
	fmt.Fprint(stderr, report)
	if !ok {
		return 1
	}
	return 0
}

func commitMsg(args []string, _ io.Reader, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "commit-msg: refusing: git passed no message file")
		return 1
	}
	msg, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "commit-msg: refusing: cannot read the message: %v\n", err)
		return 1
	}
	bad := verdict.Offending(verdict.Edited(string(msg)))
	if len(bad) == 0 {
		return 0
	}
	fmt.Fprintln(stderr, "commit-msg: refusing: this message carries AI attribution as a TRAILER.")
	for _, l := range bad {
		fmt.Fprintln(stderr, "    "+l)
	}
	fmt.Fprintln(stderr, "Only column 1 is refused; indent a quotation. If you are certain: git commit --no-verify")
	return 1
}

func hooksCmd(args []string) int {
	repo := verdict.Repo{}
	switch {
	case len(args) == 1 && args[0] == "install":
		if err := gate.Install(repo, gate.Hooks); err != nil {
			fmt.Fprintln(os.Stderr, "hooks install:", err)
			return 1
		}
		return 0
	case len(args) == 1 && args[0] == "check":
		wrong := gate.Check(repo, gate.Hooks)
		for _, w := range wrong {
			fmt.Fprintln(os.Stderr, "hooks check:", w)
		}
		if len(wrong) > 0 {
			return 1
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, "usage: foreman-dev hooks install|check")
	return 2
}
