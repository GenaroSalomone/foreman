// Package isolated holds the programs that stand apart from the harness: the two shims in front of a real program on PATH
// (docker, agent-browser) and herdr-isolated.
package isolated

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// isShim says whether p is a copy of a shim and not the real program: any build of this binary (a link to it or a copy), or
// one of the Bash shims another checkout still holds. Taking a copy for the real one makes the two exec each other for ever.
func isShim(p string) bool {
	// this very binary, by a link or a second PATH entry, needs no reading: the shims run on every call
	self, _ := os.Executable()
	mine, err := os.Stat(self)
	if st, serr := os.Stat(p); err == nil && serr == nil && os.SameFile(mine, st) {
		return true
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 400)
	n, _ := io.ReadFull(f, head)
	if s := string(head[:n]); strings.HasPrefix(s, "#!") {
		return strings.Contains(s, "\n# agent-browser-shim") || strings.Contains(s, "the shim in front of the real docker")
	}
	info, err := buildinfo.ReadFile(p)
	return err == nil && info.Path == "hwcore"
}

func realProgram(name string, dirs []string) string {
	for _, d := range dirs {
		if d == "" {
			continue
		}
		p := d + "/" + name
		if st, err := os.Stat(p); err == nil && st.Mode()&0o111 != 0 && !isShim(p) {
			return p
		}
	}
	return ""
}

// become is the shell's exec: the same pid, stdin, signals and exit status.
func become(path string, args []string) int {
	err := syscall.Exec(path, append([]string{path}, args...), os.Environ())
	fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
	return 126
}

// AgentBrowser is bin/agent-browser: an `open` of an hw run takes a browser slot first. bin is the directory it was found in.
func AgentBrowser(bin string, args []string) int {
	home := os.Getenv("HOME")
	dirs := append(strings.Split(os.Getenv("PATH"), ":"), home+"/.npm-global/bin", "/opt/homebrew/bin", "/usr/local/bin", home+"/.bun/bin", home+"/.local/bin")
	path := realProgram("agent-browser", dirs)
	if path == "" {
		fmt.Fprintln(os.Stderr, "agent-browser: no real agent-browser on PATH, only copies of this shim")
		return 127
	}
	guard := bin + "/../setup/guards/browser-lease.py"
	if st, err := os.Stat(guard); os.Getenv("HW_RUN") != "" && err == nil && st.Mode().IsRegular() && strings.Contains(" "+strings.Join(args, " ")+" ", " open ") {
		take := exec.Command("python3", guard, "--take")
		take.Stdin, take.Stdout, take.Stderr = os.Stdin, os.Stdout, os.Stderr
		var exit *exec.ExitError // only the guard's own refusal stops a launch; a python that will not start does not
		if errors.As(take.Run(), &exit) && exit.ExitCode() == 2 {
			return 2
		}
	}
	return become(path, args)
}

// labelled is args with `--label hw.run=<run>` after the word that creates a container, a volume or a network.
func labelled(args []string, run string) []string {
	sub, skip := "", false
	for i, a := range args {
		switch {
		case skip:
			skip = false
		case sub == "" && slices.Contains([]string{"-H", "--host", "-c", "--context", "-l", "--log-level", "--config", "--tlscacert", "--tlscert", "--tlskey"}, a):
			skip = true
		case strings.HasPrefix(a, "-"):
		case sub == "" && (a == "container" || a == "volume" || a == "network"):
			sub = a
		case a == "create" || a == "run" && (sub == "" || sub == "container"):
			return slices.Insert(slices.Clone(args), i+1, "--label", "hw.run="+run)
		default:
			return args
		}
	}
	return args
}

// Docker is bin/docker: the real docker, with the run's label on what an executor creates.
func Docker(args []string) int {
	path := realProgram("docker", filepath.SplitList(os.Getenv("PATH")))
	if path == "" {
		fmt.Fprintln(os.Stderr, "docker: command not found")
		return 127
	}
	if run := os.Getenv("HW_RUN"); run != "" {
		args = labelled(args, run)
	}
	return become(path, args)
}
