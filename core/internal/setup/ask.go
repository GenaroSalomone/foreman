package setup

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"hwcore/internal/proc"
)

// terminal is where questions are asked: stdin if it is a terminal, else /dev/tty (under `curl | bash` stdin is the script).
type terminal struct {
	in  *bufio.Reader
	err io.Writer
}

func openTerminal(errw io.Writer) *terminal {
	if proc.IsTerminal(os.Stdin) {
		return &terminal{bufio.NewReader(os.Stdin), errw}
	}
	f, err := os.Open("/dev/tty")
	if err != nil {
		return nil
	}
	return &terminal{bufio.NewReader(f), errw}
}

func (t *terminal) line() (string, bool) {
	s, err := t.in.ReadString('\n')
	return strings.TrimSuffix(s, "\n"), err == nil
}

// ask answers "" for Enter or the end of input, else a valid answer.
func (t *terminal) ask(prompt, def string, valid func(string) bool) string {
	for {
		fmt.Fprintf(t.err, "  %s [%s]: ", prompt, def)
		s, ok := t.line()
		if !ok {
			fmt.Fprintln(t.err)
			return ""
		}
		if s == "" || valid(s) {
			return s
		}
		fmt.Fprint(t.err, "  not valid — try again, or press Enter for the default\n")
	}
}

func (t *terminal) confirm(prompt string) bool {
	if t == nil {
		return false
	}
	fmt.Fprintf(t.err, "  %s [y/N] ", prompt)
	s, _ := t.line()
	switch s {
	case "y", "Y", "yes", "YES":
		return true
	}
	return false
}
