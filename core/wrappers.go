package main

// The small runtime wrappers of bin/, as verbs of hw-core: browser-close, brain-archive, secret-unlock,
// stall-watch and hw-reconcile (ported 2026-11-10, bash-justify-or-port and bash-port-rest). Each is a port of the bash it replaced — same stdout, stderr, exit status and on-disk effects.
// 0.7.0 removed those bash bodies: bin/<tool> is a shim that execs `hw-core <tool> "$@"`.
//
// The shim hands over `HW_WRAPPER_ARGV0` (the bash's own $0): the bash resolves the directory it lives in, and the files
// beside it (hw-secret, herdr-rpc, the brain root), from where it was started, so the Go does the same from that path.
//
// hw-reconcile is here although nothing on the runtime path calls it (it is the operator's detector): its bash read the lane table through
// project-spaces.sh and the witness through state-witness.sh, two more bash dependencies for a tool that only reads.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// wenv is what a wrapper runs against: its streams, its environment and the path the bash was started as.
type wenv struct {
	stdout, stderr io.Writer
	stdin          io.Reader
	stdinFile      *os.File // the real stdin, for the terminal test; nil in a unit test
	getenv         func(string) string
	argv0          string
}

var wrapperTools = map[string]func(*wenv, []string) int{
	"browser-close": bcRun,
	"brain-archive": baRun,
	"secret-unlock": suRun,
	"stall-watch":   swRun,
	"hw-reconcile":  hrRun,
}

func isWrapperTool(name string) bool { _, ok := wrapperTools[name]; return ok }

func runWrapper(tool string, args []string, stdout, stderr io.Writer, getenv func(string) string, stdin io.Reader, stdinFile *os.File) int {
	argv0 := getenv("HW_WRAPPER_ARGV0")
	if argv0 == "" {
		argv0 = tool
	}
	return wrapperTools[tool](&wenv{stdout: stdout, stderr: stderr, stdin: stdin, stdinFile: stdinFile, getenv: getenv, argv0: argv0}, args)
}

func (w *wenv) errf(format string, a ...any) { fmt.Fprintf(w.stderr, format, a...) }
func (w *wenv) outf(format string, a ...any) { fmt.Fprintf(w.stdout, format, a...) }

// selfDir is the directory a bash tool resolves for itself by following the links of its own file
// (`while [ -L "$src" ]; … cd -P "$(dirname "$src")" && pwd`).
func (w *wenv) selfDir() string {
	src := w.argv0
	for i := 0; i < 40; i++ {
		fi, err := os.Lstat(src)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			break
		}
		dir := physDir(filepath.Dir(src))
		to, err := os.Readlink(src)
		if err != nil || filepath.Base(to) == binaryName { // bin/<name> itself is the link to the binary
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		src = to
	}
	return physDir(filepath.Dir(src))
}

// physDir is `cd -P "$d" && pwd`: the directory with its own links followed, or the path as given when it does not resolve.
func physDir(d string) string {
	if abs, err := filepath.Abs(d); err == nil {
		d = abs
	}
	if r, err := filepath.EvalSymlinks(d); err == nil {
		return r
	}
	return d
}

// ownDir is `cd -P "$(dirname "${BASH_SOURCE[0]}")" && pwd` with NO link of the file itself followed.
func (w *wenv) ownDir() string { return physDir(filepath.Dir(w.argv0)) }
