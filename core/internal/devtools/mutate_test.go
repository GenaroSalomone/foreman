package devtools

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The test binary is safe-mutate itself when asked: a signal has to reach a process of its own.
func TestMain(m *testing.M) {
	if os.Getenv("DEVTOOLS_SAFE_MUTATE") == "1" {
		os.Exit(SafeMutate(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func TestSafeMutate(t *testing.T) {
	for _, c := range []struct {
		name, script string
		rc           int
	}{
		{"success", "echo MUT > f", 0},
		{"failure passes its status", "echo MUT > f; exit 3", 3},
		{"deleted file", "rm f", 0},
		{"mode changed", "echo MUT > f; chmod 644 f", 0},
		{"INT", "echo MUT > f; kill -INT $PPID", 130},
		{"TERM", "echo MUT > f; kill -TERM $PPID", 143},
		{"HUP", "echo MUT > f; kill -HUP $PPID", 129},
		{"command killed", "echo MUT > f; kill -KILL $$", 137},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			os.WriteFile(dir+"/f", []byte("dirty\n"), 0o755)
			os.Chmod(dir+"/f", 0o755)
			cmd := exec.Command(os.Args[0], "f", "--", "sh", "-c", c.script)
			cmd.Dir, cmd.Env = dir, append(os.Environ(), "DEVTOOLS_SAFE_MUTATE=1", "TMPDIR="+t.TempDir())
			cmd.Run()
			if got := cmd.ProcessState.ExitCode(); got != c.rc {
				t.Errorf("status %d, want %d", got, c.rc)
			}
			b, _ := os.ReadFile(dir + "/f")
			st, err := os.Stat(dir + "/f")
			if string(b) != "dirty\n" || err != nil || st.Mode().Perm() != 0o755 {
				t.Errorf("not put back: %q %v", b, st)
			}
		})
	}
}

// Rule: a failed restore exits 1, names the file and keeps the only copy. Rule: no copy, no run.
func TestSafeMutateKeepsTheCopy(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads an unreadable file")
	}
	for _, c := range []struct {
		name, script, says, copied string
		mode                       os.FileMode
	}{
		{"restore fails", "rm f; mkdir f", "safe-mutate: could NOT restore f", "dirty\n", 0o644},
		{"copy fails", "touch ran", "permission denied", "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tmp := t.TempDir(), t.TempDir()
			os.WriteFile(dir+"/f", []byte("dirty\n"), c.mode)
			cmd := exec.Command(os.Args[0], "f", "--", "sh", "-c", c.script)
			cmd.Dir, cmd.Env = dir, append(os.Environ(), "DEVTOOLS_SAFE_MUTATE=1", "TMPDIR="+tmp)
			out, _ := cmd.CombinedOutput()
			if got := cmd.ProcessState.ExitCode(); got != 1 || !strings.Contains(string(out), c.says) {
				t.Errorf("status %d, %q", got, out)
			}
			copies, _ := filepath.Glob(tmp + "/safe-mutate.*/1")
			var b []byte
			if len(copies) == 1 {
				b, _ = os.ReadFile(copies[0])
			}
			if string(b) != c.copied {
				t.Errorf("the copy holds %q (%v), want %q", b, copies, c.copied)
			}
			if _, err := os.Stat(dir + "/ran"); err == nil {
				t.Error("the command ran without a copy")
			}
		})
	}
}

func TestSafeMutateRefusesBeforeItRuns(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(wd)
	for args, want := range map[string]string{
		"":                  "usage:",
		"f":                 "usage:",
		"-- true":           "usage:",
		"absent -- touch x": "safe-mutate: absent is not a file",
	} {
		var errw strings.Builder
		if rc := SafeMutate(strings.Fields(args), nil, io.Discard, &errw); rc != 2 || !strings.Contains(errw.String(), want) {
			t.Errorf("%q: status %d, %q", args, rc, errw.String())
		}
	}
	if _, err := os.Stat("x"); err == nil {
		t.Error("the command ran")
	}
}
