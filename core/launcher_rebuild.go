package main

// core-rebuild: bring a binary older than core/'s sources up to date, one build at a time, each file put in place by a
// rename so a caller that runs meanwhile meets the old one or the new one. Exit 0 it is fresh (silent), 2 the build
// failed, 3 it cannot be rebuilt here. On 2 and 3 the line to say comes back once per state of the binary (a hook calls
// this every turn), and a build that failed is not tried again until the sources or the binary change.

import (
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// newerSource is the modification time of a source under src newer than than; zero when there is none. With seen it walks
// them all and calls it for each, else it stops at the first.
func newerSource(src string, than time.Time, seen func(time.Time)) (found time.Time) {
	src += "/"
	filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		n := d.Name()
		if d.IsDir() {
			if n == "dist" && path != src {
				return filepath.SkipDir
			}
		} else if !strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, ".txt") && n != "go.mod" {
			return nil
		}
		if st, err := d.Info(); err == nil && !d.IsDir() && st.ModTime().After(than) {
			found = st.ModTime()
			if seen == nil {
				return filepath.SkipAll
			}
			seen(found)
		}
		return nil
	})
	return found
}

func mtimeKey(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return strconv.FormatInt(st.ModTime().Unix(), 10)
}

func stateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return d + "/hw"
	}
	home := os.Getenv("HOME")
	if home == "" {
		home = "/nonexistent"
	}
	return home + "/.local/state/hw"
}

func said(key string) bool {
	b, _ := os.ReadFile(stateDir() + "/warned")
	return slices.Contains(strings.Split(string(b), "\n"), key)
}

func remember(key string) {
	os.MkdirAll(stateDir(), 0o755)
	if f, err := os.OpenFile(stateDir()+"/warned", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		f.WriteString(key + "\n")
		f.Close()
	}
}

// lockRebuild takes the one-build-at-a-time lock and gives back its release. Without a state directory there is no lock.
func lockRebuild() (release func(), ok bool) {
	if os.MkdirAll(stateDir(), 0o755) != nil {
		return func() {}, true
	}
	lock := stateDir() + "/core-rebuild.lock"
	for i := 0; i < 180; i++ {
		if os.Mkdir(lock, 0o755) == nil {
			return func() { os.Remove(lock) }, true
		}
		if st, err := os.Stat(lock); err == nil && time.Since(st.ModTime()) > 10*time.Minute {
			os.Remove(lock) // a builder that died holds nothing
		}
		time.Sleep(time.Second)
	}
	return nil, false
}

func coreRebuild(bin, stale, prog string) (int, string) {
	root := bin + "/.."
	src, builder := root+"/core", root+"/setup/build-core"
	fail := func(code int, why, kind string) (int, string) {
		key := prog + ":" + kind + ":" + mtimeKey(stale)
		if said(key) {
			return code, ""
		}
		remember(key)
		return code, "hw-core is older than the sources in core/ and " + why + ", so the old one runs (said once; setup/build-core --native needs Go 1.22 or newer, https://go.dev/dl)"
	}
	_, goErr := exec.LookPath("go")
	if st, err := os.Stat(src); goErr != nil || !isExecutable(builder) || err != nil || !st.IsDir() {
		return fail(3, "it cannot be rebuilt here (no Go toolchain on PATH, or no setup/build-core beside bin/)", "stale")
	}
	isStale := func() bool {
		st, err := os.Stat(stale)
		return err != nil || !newerSource(src, st.ModTime(), nil).IsZero()
	}
	var since, newest time.Time // of the stale binary, and of the newest source after it
	if st, err := os.Stat(stale); err == nil {
		since = st.ModTime()
	}
	newerSource(src, since, func(t time.Time) {
		if t.After(newest) {
			newest = t
		}
	})
	if !since.IsZero() && newest.IsZero() {
		return 0, "" // a caller that got here first has already made it fresh
	}
	failed := prog + ":rebuild-failed:" + mtimeKey(stale) + ":" + strconv.FormatInt(newest.Unix(), 10)
	if said(failed) {
		return 2, ""
	}

	unlock, ok := lockRebuild()
	if !ok {
		return fail(3, "another rebuild held the lock for three minutes", "stale")
	}
	tmp, err := os.MkdirTemp("", "hw-core-rebuild.")
	clean := func() {
		os.RemoveAll(tmp)
		unlock()
	}
	defer clean()
	if err != nil {
		return fail(3, "no temporary directory to build in", "stale")
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(ch)
	go func() {
		if s, ok := <-ch; ok {
			clean()
			os.Exit(128 + int(s.(syscall.Signal)))
		}
	}()
	if !isStale() {
		return 0, "" // the lock was another caller's, and its build covered this one
	}

	var log strings.Builder
	cmd := exec.Command(builder, "--native", "--out", tmp+"/out")
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Run(); err != nil {
		lines := strings.Split(strings.TrimRight(log.String(), "\n"), "\n")
		last := lines[len(lines)-1]
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 75 {
			return fail(2, "setup/build-core --native was refused, not broken (exit 75: setup/heavy refused or gave up waiting — no process headroom or memory, this run already holds a heavy job, or its queue ticket was removed; the next call tries again): "+last, "refused")
		}
		remember(failed)
		return fail(2, "setup/build-core --native failed ("+last+")", "stale")
	}
	target := runtime.GOOS + "-" + runtime.GOARCH
	built := tmp + "/out/" + target + "/" + binaryName
	if _, err := os.Stat(built); err != nil {
		remember(failed)
		return fail(2, "the builder made no "+target+"/"+binaryName, "stale")
	}
	// Leave dist alone when the guard-recognized entry cannot be replaced.
	if err := placeFile(built, bin+"/hw"); err != nil {
		return fail(2, "the new "+bin+"/hw could not be put in place", "stale")
	}
	dist := root + "/core/dist/" + target
	os.MkdirAll(dist, 0o755)
	if err := placeFile(built, dist+"/"+binaryName); err != nil {
		return fail(2, "bin/hw was updated but the new "+dist+"/"+binaryName+" could not be put in place", "stale")
	}
	if _, err := os.Lstat(root + "/core/dist/native"); err != nil {
		os.Symlink(target, root+"/core/dist/native")
	}
	if isStale() {
		return fail(2, stale+" is still older after the rebuild (it lives outside core/dist)", "stale")
	}
	return 0, ""
}

// placeFile puts a new executable where dst is: never a write into it (macOS keeps a signature per file).
func placeFile(from, dst string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	next := dst + ".new." + strconv.Itoa(os.Getpid())
	out, err := os.OpenFile(next, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(next, dst)
	}
	if err != nil {
		os.Remove(next)
	}
	return err
}
