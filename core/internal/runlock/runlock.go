// Package runlock is the lock of one run (`<lock dir>/hw-invoker-<run>.lock`), taken by the invokers and by `hw next` and the
// chaining-lease expiry alike: ONE protocol, so that none of them can reap or break what another holds.
//
// The lock is a directory holding the holder's identity (owner.pid, owner.start). A waiter breaks it only when the holder is
// provably gone (pid dead, or the pid reused by a process that started later), or when it records no holder at all and is
// over a minute old; the release goes by identity, never by path.
package runlock

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Env is what a holder is: its pid, a clock, how long it may wait and where it says what it did.
type Env struct {
	Prog      string // names the holder in what it says ("done-invoker", "hw")
	Pid       string
	Now       func() time.Time
	Sleep     func(time.Duration)
	Wait      time.Duration
	ProcStart func(pid string) string // "" means "could not ask"
	Say       func(format string, args ...any)
}

// Path is the lock of `run` under dir: every byte of the run outside [A-Za-z0-9_.-] becomes `_`.
func Path(dir, run string) string {
	key := []byte(run)
	for i, b := range key {
		if !(b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '.' || b == '-') {
			key[i] = '_'
		}
	}
	return dir + "/hw-invoker-" + string(key) + ".lock"
}

// PsStart is `ps -o lstart= -p PID` squeezed: a pid's start time, "" when ps says nothing.
func PsStart(pid string) string {
	out, _ := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
	return Squeeze(strings.TrimRight(string(out), "\n"))
}

// Squeeze collapses runs of spaces in each line and trims its ends.
func Squeeze(out string) string {
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		for strings.Contains(l, "  ") {
			l = strings.ReplaceAll(l, "  ", " ")
		}
		lines[i] = strings.Trim(l, " ")
	}
	return strings.Join(lines, "\n")
}

func readTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(b), "\n")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (e Env) olderThanMinute(path string) (old, ok bool) {
	st, err := os.Lstat(path)
	if err != nil {
		return false, false
	}
	return e.Now().Unix()-st.ModTime().Unix() > 60, true
}

// alive is `kill -0`: true only when it succeeds (EPERM is a failure there too).
func alive(pid string) bool {
	n, err := strconv.Atoi(pid)
	return err == nil && n > 0 && n <= 1<<30 && syscall.Kill(n, 0) == nil
}

// Release is invoker_release_run_lock: BY IDENTITY, never by path.
func Release(lock, pid string) {
	if lock == "" || readTrim(lock+"/owner.pid") != pid { // 101-M01
		return
	}
	os.Remove(lock + "/owner.pid")
	os.Remove(lock + "/owner.start")
	os.Remove(lock)
}

// Reap is _invoker_reap_run_lock: true when it removed the lock it had judged dead, while the holder it judged is still the one on disk.
func (e Env) Reap(lock, seenOwner, seenStart string) bool {
	reap := lock + ".reap"
	rc := false
	if err := os.Mkdir(reap, 0o777); err != nil {
		if old, ok := e.olderThanMinute(reap); ok && old {
			os.Remove(reap)
		}
		return false
	}
	nowOwner := readTrim(lock + "/owner.pid")
	nowStart := readTrim(lock + "/owner.start")
	if nowOwner == seenOwner && nowStart == seenStart { // 101-M06
		if !isDigits(seenOwner) {
			if old, ok := e.olderThanMinute(lock); ok && old {
				rc = true
			}
		} else {
			rc = true
		}
	}
	if rc {
		os.Remove(lock + "/owner.pid")
		os.Remove(lock + "/owner.start")
		os.Remove(lock)
	}
	os.Remove(reap)
	return rc
}

// Acquire is invoker_run_lock: one holder at a time per run. A nil error means the lock is held (a second Acquire by the same pid
// finds it its own); the error is what to tell the person when another live holder kept it for the whole wait.
func (e Env) Acquire(lock string) error {
	deadline := e.Now().Add(e.Wait)
	for {
		if err := os.Mkdir(lock, 0o777); err == nil {
			os.WriteFile(lock+"/owner.pid", []byte(e.Pid+"\n"), 0o666)
			start := e.ProcStart(e.Pid)
			if start != "" {
				start += "\n"
			}
			os.WriteFile(lock+"/owner.start", []byte(start), 0o666)
			return nil
		}
		owner := readTrim(lock + "/owner.pid")
		switch {
		case !isDigits(owner):
			old, ok := e.olderThanMinute(lock)
			if ok && old {
				claimStart := readTrim(lock + "/owner.start")
				if e.Reap(lock, owner, claimStart) { // 101-M07
					e.Say("%s: breaking an invoker lock that records no holder (%s, older than a minute). Nothing has been read or sent yet.\n", e.Prog, lock)
					continue
				}
			}
		case owner == e.Pid:
			return nil
		default:
			ownerStart := readTrim(lock + "/owner.start") // 101-M04
			if ownerStart != "" {
				live := e.ProcStart(owner)
				if live != "" && live != ownerStart && e.Reap(lock, owner, ownerStart) {
					e.Say("%s: breaking an invoker lock whose holder pid was REUSED (%s, pid %s started %s, the recorded holder started %s). The invoker that took this lock is gone.\n", e.Prog, lock, owner, live, ownerStart)
					continue
				}
			}
			if !alive(owner) && e.Reap(lock, owner, ownerStart) { // 101-M02
				e.Say("%s: breaking an invoker lock whose holder is gone (%s, pid %s). That is a crashed or killed invoker, not a busy one.\n", e.Prog, lock, owner)
				continue
			}
		}
		if !e.Now().Before(deadline) {
			who := owner
			if who == "" {
				who = "none recorded"
			}
			return fmt.Errorf("another invoker for this run has held %s for over 120s (pid %s, still alive). Nothing was sent. Retry.", lock, who)
		}
		e.Sleep(time.Second)
	}
}
