package devtools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"hwcore/internal/proc"
)

func TestGuardMutationVerdicts(t *testing.T) {
	for _, tc := range []struct {
		name, anchor string
		driver       guardDriver
		verdict      proc.ExtResult
		want         string
		calls        int
	}{
		{"missing anchor", "absent", decision, proc.ExtResult{RC: 1, Out: "not ok - unrelated failure"}, "expected exactly one replacement", 0},
		{"survives", "old", decision, proc.ExtResult{Out: "not ok - exit zero is not a kill"}, "survived", 1},
		{"startup failure", "old", decision, proc.ExtResult{RC: 1, Out: "SyntaxError"}, "VACUOUS", 1},
		{"decision kill", "old", decision, proc.ExtResult{RC: 1, Out: "not ok - first\nnot ok - later\n"}, "killed by decision test (not ok - first)", 1},
		{"filesystem kill", "old", filesystem, proc.ExtResult{RC: 1, Out: "not ok - first\n"}, "killed by filesystem test (not ok - first)", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, base := t.TempDir(), t.TempDir()
			path := filepath.Join(root, "guard.py")
			if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			liveHash := func() [32]byte {
				body, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return sha256.Sum256(body)
			}
			before := liveHash()
			calls := 0
			r := guardMutationRun{root: root, base: base, files: map[string]string{"guard.py": "old"}, exec: func(script string, env []string) proc.ExtResult {
				calls++
				dir := filepath.Join(base, "probe")
				brain := filepath.Join(dir, "brain")
				got, err := os.ReadFile(filepath.Join(brain, "guard.py"))
				if err != nil || string(got) != "new" || liveHash() != before || !slices.Contains(env, "DENY_GUARD_ROOT="+brain) {
					t.Errorf("driver did not receive an isolated mutant: %q %v", got, err)
				}
				wantScript, knob := "test-deny-repo-writes.mjs", "DENY_GUARD_FAIL_FAST=1"
				if tc.driver == filesystem {
					wantScript, knob = "test-deny-repo-writes-filesystem.mjs", "TMPDIR="+dir
				}
				if filepath.Base(script) != wantScript || !slices.Contains(env, knob) {
					t.Errorf("wrong driver or setting for %s: %s, missing %s", tc.driver, script, knob)
				}
				return tc.verdict
			}}
			got, err := r.one(guardMutant{"probe", "guard.py", tc.anchor, "new", tc.driver})
			if err != nil {
				got = err.Error()
			}
			if !strings.Contains(got, tc.want) || calls != tc.calls || liveHash() != before {
				t.Errorf("got %q with %d calls, want %q with %d calls and no live write", got, calls, tc.want, tc.calls)
			}
		})
	}
}

func TestGuardMutationInterruption(t *testing.T) {
	for _, supplied := range []bool{false, true} {
		name := "owned"
		if supplied {
			name = "caller-artifacts"
		}
		t.Run(name, func(t *testing.T) {
			dir, tmp, art := t.TempDir(), t.TempDir(), t.TempDir()
			ready, marker := filepath.Join(dir, "ready"), filepath.Join(art, "keep")
			if err := os.WriteFile(marker, []byte("caller data"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "node"), []byte("#!/bin/sh\n: > \"$MUTATION_TEST_READY\"\nexec sleep 30\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			base, artifacts := tmp, ""
			if supplied {
				base, artifacts = art, art
			}
			trees := func() []string {
				got, err := filepath.Glob(filepath.Join(base, "deny-repo-writes-mutants.*"))
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGuardMutationWorker$")
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"TMPDIR="+tmp, "HW_ARTIFACTS="+artifacts, "MUTATION_TEST_READY="+ready)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			var output bytes.Buffer
			cmd.Stdout, cmd.Stderr = &output, &output
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			pid := cmd.Process.Pid
			defer func() { _ = syscall.Kill(-pid, syscall.SIGKILL); _ = cmd.Wait() }()
			for {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				if ctx.Err() != nil {
					_ = syscall.Kill(-pid, syscall.SIGKILL)
					_ = cmd.Wait()
					t.Fatalf("driver never became ready: %s", &output)
				}
				time.Sleep(10 * time.Millisecond)
			}
			before := trees()
			if len(before) != 1 {
				t.Fatalf("expected one staged tree, got %v", before)
			}
			if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			code := proc.DoneExit(cmd.Wait())
			after := trees()
			t.Logf("exit %d, before %v, after %v", code, before, after)
			if code != 143 || (!supplied && len(after) != 0) || (supplied && !slices.Equal(before, after)) {
				t.Errorf("wrong interrupt status or cleanup: %s", &output)
			}
			if got, err := os.ReadFile(marker); err != nil || string(got) != "caller data" {
				t.Errorf("caller data changed: %q, %v", got, err)
			}
		})
	}
}

func TestGuardMutationWorkerTERMCleansDecisionScratch(t *testing.T) {
	bin, tmp, art := t.TempDir(), t.TempDir(), t.TempDir()
	ready, marker := filepath.Join(bin, "ready"), filepath.Join(art, "keep")
	if err := os.WriteFile(marker, []byte("caller data"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Match the decision driver's scratch ownership, but never run guard probes.
	driver := `#!/bin/sh
case "$1" in
  */test-deny-repo-writes.mjs)
    scratch=$(mktemp -d "$TMPDIR/deny-repo-writes-vec.XXXXXX") || exit 2
    printf '%s\n' "$scratch" >> "$MUTATION_TEST_READY"
    ;;
esac
exec sleep 30
`
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte(driver), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGuardMutationWorker$")
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TMPDIR="+tmp, "HW_ARTIFACTS="+art, "MUTATION_TEST_READY="+ready)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	defer func() { _ = syscall.Kill(-pid, syscall.SIGKILL); _ = cmd.Wait() }()
	var scratch string
	for scratch == "" {
		body, _ := os.ReadFile(ready)
		path, _, complete := strings.Cut(string(body), "\n")
		if complete {
			if st, err := os.Stat(path); err == nil && st.IsDir() {
				scratch = path
				break
			}
		}
		if ctx.Err() != nil {
			t.Fatal("decision driver never created scratch")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil { // signal only the worker, not its process group
		t.Fatal(err)
	}
	code := proc.DoneExit(cmd.Wait())
	left, err := filepath.Glob(filepath.Join(tmp, "deny-repo-writes-vec.*"))
	_, scratchErr := os.Stat(scratch)
	got, markerErr := os.ReadFile(marker)
	t.Logf("worker-only TERM: exit=%d caller TMPDIR decision dirs=%d scratch removed=%t caller data=%q",
		code, len(left), os.IsNotExist(scratchErr), got)
	if code != 143 || err != nil || len(left) != 0 || !os.IsNotExist(scratchErr) || markerErr != nil || string(got) != "caller data" {
		t.Fatal("want exit 143, no decision scratch and preserved caller data")
	}
}

func TestGuardMutationWorker(t *testing.T) {
	if os.Getenv("MUTATION_TEST_READY") != "" {
		os.Exit(GuardMutate("../../..", os.Stdout))
	}
}

func TestGuardMutationReportsInOrderAndStopsAtRed(t *testing.T) {
	r := guardMutationRun{base: t.TempDir(), files: map[string]string{"guard.py": "a"}, exec: func(string, []string) proc.ExtResult {
		return proc.ExtResult{RC: 1, Out: "not ok - first"}
	}}
	arms := []guardMutant{
		{"first", "guard.py", "a", "b", decision},
		{"red", "guard.py", "absent", "b", decision},
		{"last", "guard.py", "a", "c", filesystem},
	}
	var out bytes.Buffer
	if rc := r.report(context.Background(), arms, 2, &out); rc != 1 || !strings.HasPrefix(out.String(), "ok - mutant first ") ||
		!strings.Contains(out.String(), "\nnot ok - mutant red ") || strings.Contains(out.String(), "mutant last") {
		t.Fatalf("exit %d: %s", rc, out.String())
	}
}
