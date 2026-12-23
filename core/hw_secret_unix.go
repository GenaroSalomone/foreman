//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// hsLock is an exclusive flock on dir/bw.lock, waited for at most wait. The kernel drops it with its last holder.
func hsLock(dir string, wait time.Duration) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("no bw lock, so bw was not run: %w", err)
	}
	for deadline := time.Now().Add(wait); ; time.Sleep(50 * time.Millisecond) {
		f, held, err := tryLockFile(dir + "/bw.lock")
		if held {
			return f, nil
		}
		if err != nil {
			return nil, fmt.Errorf("no bw lock, so bw was not run: %w", err)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("another bw is running (%s/bw.lock was not free within %s), so bw was not run: try again", dir, wait)
		}
	}
}

// hsOwnGroup puts c in a process group of its own and makes its cancel kill the whole group, children included.
func hsOwnGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
}

// hsUnlock releases the lock even if a child of bw still holds a copy of the descriptor.
func hsUnlock(f *os.File) {
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	f.Close()
}

// hsDetach starts c in a session of its own: it outlives the terminal and the process that started it.
func hsDetach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// hsUmask077 is the bash's `umask 077`: what the child creates is 0600 too.
func hsUmask077() { syscall.Umask(0o077) }

func hsIsExec(p string) bool { return syscall.Access(p, 1) == nil }

// hsLookPath is `command -v name` against the PATH of env: the first executable regular file, "" when none.
func hsLookPath(name string, env []string) string {
	if strings.Contains(name, "/") {
		if hsIsExec(name) {
			return name
		}
		return ""
	}
	path := "/usr/bin:/bin"
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			path = kv[5:]
		}
	}
	for _, d := range strings.Split(path, ":") {
		if d == "" { // never the current directory: a planted ./bw or ./security must not run with the vault's session
			continue
		}
		p := d + "/" + name
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && hsIsExec(p) {
			return p
		}
	}
	return ""
}

// hsExecProcess is `exec "$@"`: this process becomes the command, found on the PATH of the child's environment.
// It returns only when that failed: 127 for a command not found, 126 for one that cannot run.
func hsExecProcess(argv, env []string) (int, string) {
	path := hsLookPath(argv[0], env)
	if path == "" {
		if strings.Contains(argv[0], "/") {
			if _, err := os.Stat(argv[0]); err != nil {
				return 127, "cannot execute: No such file or directory"
			}
			if st, _ := os.Stat(argv[0]); st.IsDir() {
				return 126, "cannot execute: Is a directory"
			}
			return 126, "cannot execute: Permission denied"
		}
		return 127, "not found"
	}
	err := syscall.Exec(path, argv, env)
	if errors.Is(err, syscall.ENOEXEC) { // no #! line: the bash runs such a file as a shell script
		err = syscall.Exec("/bin/sh", append([]string{"sh", path}, argv[1:]...), env)
	}
	return 126, "cannot execute: " + strings.TrimPrefix(err.Error(), "exec format error")
}
