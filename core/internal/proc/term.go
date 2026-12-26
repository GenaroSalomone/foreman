package proc

// The output vocabulary of bin/hw (bin/hw:655-672): `info` is "  · " on stdout,
// `warn` is "  ! " on stderr, `die` is "  ✗ " on stderr and ends the process.
// The failure glyph has exactly one site, here, as in bash.

import (
	"fmt"
	"io"
)

type Term struct {
	Out, Err io.Writer
	// Colour: off under NO_COLOR (any non-empty value), TERM=dumb, and whenever
	// stdout or stderr is not a terminal.
	COK, CWarn, CErr, CDim, CB, C0 string
}

func NewTerm(out, err io.Writer, color bool) *Term {
	t := &Term{Out: out, Err: err}
	if color {
		t.COK, t.CWarn, t.CErr, t.CDim, t.CB, t.C0 = "\033[32m", "\033[33m", "\033[31m", "\033[2m", "\033[1m", "\033[0m"
	}
	return t
}

func (t *Term) Ok(msg string)   { fmt.Fprintf(t.Out, "  %s✓%s %s\n", t.COK, t.C0, msg) }
func (t *Term) Info(msg string) { fmt.Fprintf(t.Out, "  %s·%s %s\n", t.CDim, t.C0, msg) }
func (t *Term) Warn(msg string) { fmt.Fprintf(t.Err, "  %s!%s %s\n", t.CWarn, t.C0, msg) } // # MUTATION-ANCHOR: 816-G26
func (t *Term) Step(msg string) { fmt.Fprintf(t.Out, "\n%s%s%s\n", t.CB, msg, t.C0) }

// ExitNow unwinds to main with the status the verb ends with.
type ExitNow struct{ Code int }

func (t *Term) DieRC(rc int, msg string) {
	fmt.Fprintf(t.Err, "  %s✗%s %s\n", t.CErr, t.C0, msg)
	panic(ExitNow{rc})
}

func (t *Term) Die(msg string) { t.DieRC(1, msg) }

func (t *Term) Printf(format string, args ...any) { fmt.Fprintf(t.Out, format, args...) }
func (t *Term) Errf(format string, args ...any)   { fmt.Fprintf(t.Err, format, args...) }
