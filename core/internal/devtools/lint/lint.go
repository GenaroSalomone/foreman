// Package lint runs the manual shell hazard analyzer and reports what was checked.
package lint

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

//go:embed hazards.py
var analyzer string

var messages = map[string]string{
	"assignment":  "assignment may inherit a non-zero status — add || true",
	"conditional": "$( [ … ] && … ) returns 1 when the test is false — use if/else",
	"shift":       "shift 2 returns 1 when only one argument is left",
	"unmeasured":  "a discarded stderr decides this — an empty result from a FAILED command is the same bytes as a real negative answer",
}

func Run(files []string, out, errs io.Writer) int {
	if len(files) == 0 {
		fmt.Fprintln(errs, "lint-shell: no files given — nothing was checked, so nothing is clean")
		fmt.Fprintln(errs, "usage: lint-shell <file>...")
		return 64
	}
	var read, hits int
	var unreadable, failed, skipped []string
	for _, file := range files {
		if st, err := os.Stat(file); err != nil || !st.Mode().IsRegular() {
			unreadable = append(unreadable, file)
			continue
		}
		// Diagnose inaccessible inputs separately from a crashed analyzer.
		f, err := os.Open(file)
		if err != nil {
			unreadable = append(unreadable, file)
			continue
		}
		f.Close()
		cmd := exec.Command("python3", "-c", analyzer, file)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		data, err := cmd.Output()
		if err != nil {
			detail := strings.ReplaceAll(stderr.String(), "\n", " ")
			if _, exited := err.(*exec.ExitError); !exited && detail == "" {
				detail = err.Error()
			}
			failed = append(failed, file+": "+limit(detail, 160))
			continue
		}
		if string(data) == ":compiled:\n" {
			skipped = append(skipped, file)
			continue
		}
		read++
		for _, line := range strings.Split(string(data), "\n") {
			n, rest, _ := strings.Cut(line, ":")
			kind, source, _ := strings.Cut(rest, ":")
			if msg, ok := messages[kind]; ok {
				fmt.Fprintf(out, "%s:%s: %s\n    %s\n", file, n, msg, limit(strings.TrimLeft(source, " \t\r\f\v"), 88))
				hits++
			}
		}
	}
	list := func(names []string) {
		for _, name := range names {
			fmt.Fprintf(errs, "    %s\n", strings.ReplaceAll(name, "\n", "\n    "))
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(errs, "\nlint-shell: the analyser FAILED on %d file(s), so they were not checked:\n", len(failed))
		list(failed)
	}
	if len(unreadable) > 0 {
		fmt.Fprintf(errs, "\nlint-shell: %d of %d argument(s) could NOT be read, so they were not checked:\n", len(unreadable), len(files))
		list(unreadable)
	}
	if len(skipped) > 0 {
		fmt.Fprintf(errs, "lint-shell: %d file(s) skipped: compiled binaries\n", len(skipped))
		list(skipped)
	}
	if hits > 0 {
		fmt.Fprintf(errs, "\n%d finding(s) in %d file(s) read. Each is a way for this script to die without saying anything.\n", hits, read)
	}
	switch {
	case len(failed)+len(unreadable) > 0:
		if hits == 0 {
			fmt.Fprintf(errs, "lint-shell: %d file(s) read and clean, but the arguments above were never checked — this is NOT a clean bill for them.\n", read)
		}
		return 65
	case hits > 0:
		return 1
	case read == 0:
		fmt.Fprintln(errs, "lint-shell: every argument was skipped — nothing was checked, so nothing is clean")
		return 65
	}
	fmt.Fprintf(out, "clean: no silent-exit shapes in %d file(s)\n", read)
	return 0
}

func limit(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}
