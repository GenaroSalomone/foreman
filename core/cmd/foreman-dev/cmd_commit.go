package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"hwcore/internal/gate"
)

const commitUsage = `usage: foreman-dev commit-tree [--onto <ref>] -m <msg>|-F <file> <path>...
  a named file is committed whole: an unstaged hunk another agent left in it rides along. Name only files you own.`

func init() {
	commands["commit-tree"] = commitTree
	hookCmds["pre-commit"] = preCommit
}

func preCommit(_ []string, _ io.Reader, stderr io.Writer) int {
	return refused("pre-commit", gate.PreCommit("", stderr), stderr)
}

// refused says why, and the exit: any error refuses.
func refused(who string, err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var no *gate.Refusal
	if errors.As(err, &no) {
		fmt.Fprintf(stderr, "%s: refused [%s] — %s\n", who, no.Question, no.Msg)
	} else {
		fmt.Fprintf(stderr, "%s: refused, a question could not be asked — %v\nFix what it names and ask again.\n", who, err)
	}
	return 1
}

// appendMessage adds one more -m as git commit does: a paragraph of its own, blank lines at the seam dropped.
func appendMessage(message, paragraph string) string {
	head, body := strings.TrimRight(message, " \t\n"), paragraph
	for line, rest, more := strings.Cut(body, "\n"); more && strings.TrimSpace(line) == ""; line, rest, more = strings.Cut(body, "\n") {
		body = rest
	}
	switch {
	case head == "":
		return paragraph
	case strings.TrimSpace(body) == "":
		return message
	}
	return head + "\n\n" + body
}

// commitArgs reads the command line; ok is false for one that is not a call.
func commitArgs(args []string) (o gate.CommitTree, ok bool) {
	haveMessage := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		value := func() string {
			if i+1 >= len(args) {
				ok = false
				return ""
			}
			i++
			return args[i]
		}
		ok = true
		switch {
		case a == "--onto":
			o.Onto = value()
		case strings.HasPrefix(a, "--onto="):
			o.Onto = strings.TrimPrefix(a, "--onto=")
		case a == "-m":
			o.Message, haveMessage = appendMessage(o.Message, value()), true
		case a == "-F":
			o.File, haveMessage = value(), true
		case a == "--":
			o.Paths = append(o.Paths, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(a, "-"):
			return o, false
		default:
			o.Paths = append(o.Paths, a)
		}
		if !ok {
			return o, false
		}
	}
	return o, haveMessage && len(o.Paths) > 0
}

func commitTree(args []string) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println(commitUsage)
		return 0
	}
	o, ok := commitArgs(args)
	if !ok {
		fmt.Fprintln(os.Stderr, commitUsage)
		return 2
	}
	o.Getenv, o.Out = os.Getenv, os.Stderr
	commit, err := o.Run()
	if err == nil {
		fmt.Println(commit)
	}
	return refused("commit-tree", err, os.Stderr)
}
