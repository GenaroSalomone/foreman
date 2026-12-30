package suite

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const pruneLock = ".hw-test-prune.lock"

// directoryLock is nonblocking: another runner already doing the work is not a reason to wait.
// Lock the directory inode, not a path that a succeeding pruner could unlink and recreate.
func directoryLock(path string) (*os.File, bool) {
	i, err := os.Lstat(path)
	if err != nil || !i.IsDir() {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(i, opened) || syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, false
	}
	return f, true
}

// unlock lets go of the lock itself: a child forked meanwhile holds a copy of the descriptor until its exec, and closing ours would leave it locked.
func unlock(f *os.File) {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	f.Close()
}

// legacyPruneBusy also respects a lock held by the Bash pruner during the transition.
func legacyPruneBusy(root string) bool {
	link, err := os.Readlink(filepath.Join(root, pruneLock))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	pid, parseErr := strconv.Atoi(link)
	return err != nil || parseErr != nil || pid <= 0 || syscall.Kill(pid, 0) != syscall.ESRCH
}

func pruneRoot(root, home string) string {
	full, err := filepath.Abs(root)
	if root == "" || err != nil {
		return ""
	}
	i, err := os.Lstat(full)
	if err != nil || !i.IsDir() {
		return "" // specifically reject a symlink at the root
	}
	real := realDir(full)
	if real == "/" || real == "/tmp" || real == "/private/tmp" || real == realDir(home) {
		return ""
	}
	return real
}

type openPaths map[string]struct{}

func lsofPaths() openPaths {
	data, _ := exec.Command("lsof", "-nP", "-w", "-Fn").Output()
	paths := make(openPaths)
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if bytes.HasPrefix(line, []byte("n/")) {
			paths[string(line[1:])] = struct{}{}
		}
	}
	return paths
}

// entriesHeld projects lsof's paths onto immediate children without following links.
func (p openPaths) entriesHeld(root string) map[string]bool {
	out := make(map[string]bool)
	for name := range p {
		if child, ok := strings.CutPrefix(name, root+string(filepath.Separator)); ok && child != "" {
			first, _, _ := strings.Cut(child, string(filepath.Separator))
			out[first] = true
		}
	}
	return out
}

func keptEntry(name string) bool {
	versioned, _ := filepath.Match("*.v[0-9]", name)
	return name == pruneLock || versioned || strings.HasPrefix(name, "hw-go-cache")
}

// removePruneEntry never chmods through symlinks. The walker changes directory permissions only,
// not regular files (which could have hard links outside the tree).
func removePruneEntry(path string) bool {
	removeTree(path)
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func (c Cache) pruneSuite(root string, hours int64, list string, held openPaths) {
	root = pruneRoot(root, c.Env("HOME"))
	if root == "" || hours < 1 || len(held) == 0 {
		return
	}
	locked, ok := directoryLock(root)
	if !ok {
		return
	}
	defer unlock(locked)
	if legacyPruneBusy(root) {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	live, cutoff := held.entriesHeld(root), c.Now().Add(-time.Duration(hours)*time.Hour)
	var candidates []string
	for _, e := range entries {
		if keptEntry(e.Name()) || live[e.Name()] {
			continue
		}
		if i, err := e.Info(); err == nil && i.ModTime().Before(cutoff) {
			candidates = append(candidates, filepath.Join(root, e.Name()))
		}
	}
	if list != "" {
		var report []byte
		if len(candidates) > 0 {
			report, _ = exec.Command("du", append([]string{"-sk", "--"}, candidates...)...).Output()
		}
		_ = os.WriteFile(list, report, 0o600)
	}
	removed := 0
	for _, p := range candidates {
		if removePruneEntry(p) {
			removed++
		}
	}
	fmt.Fprintf(c.Err, "hw-test-prune: removed %d of %d entries older than %d h from %s (%d held by a live process, kept)\n", removed, len(candidates), hours, root, len(live))
}

func (c Cache) ordinaryGoCache() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(c.Env("HOME"), "Library", "Caches", "go-build")
	}
	return filepath.Join(c.cacheHome(), "go-build")
}

func trimOrdinary(root, home string, cutoff time.Time, held openPaths) int64 {
	if len(held) == 0 {
		return 0
	}
	root = pruneRoot(root, home)
	if root == "" {
		return 0
	}
	lock, ok := directoryLock(root)
	if !ok {
		return 0
	}
	defer lock.Close()
	var removed int64
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if _, open := held[path]; open {
			return nil
		}
		if i, err := d.Info(); err == nil && i.ModTime().Before(cutoff) && os.Remove(path) == nil {
			removed += i.Size()
		}
		return nil
	})
	return removed
}

// tempOwners takes one snapshot. An empty snapshot is not permission to remove a run.
func tempOwners() []byte {
	if runtime.GOOS == "linux" {
		files, _ := filepath.Glob("/proc/[0-9]*/environ")
		var owners []byte
		for _, path := range files {
			data, _ := os.ReadFile(path)
			if len(data) != 0 && len(owners) == 0 {
				owners = append(owners, '\n') // a usable snapshot even when nobody sets TMPDIR
			}
			for _, line := range bytes.Split(data, []byte{0}) {
				if bytes.HasPrefix(line, []byte("TMPDIR=")) {
					owners = append(owners, line...)
					owners = append(owners, '\n')
				}
			}
		}
		return owners
	}
	data, _ := exec.Command("ps", "-wwE", "-A", "-o", "command=").Output()
	return data
}

func runTempName(name string) bool {
	a, b, ok := strings.Cut(name, "-")
	b, c, ok2 := strings.Cut(b, "-")
	return ok && ok2 && a != "" && b != "" && c != "" && strings.Trim(a+b+c, "0123456789") == ""
}

func staleTree(path string, cutoff time.Time) bool {
	return filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if !i.ModTime().Before(cutoff) {
			return errors.New("recent entry")
		}
		return nil
	}) == nil
}

func trimRunTemps(root, home string, cutoff time.Time, held openPaths, owners []byte) {
	root = pruneRoot(root, home)
	if root == "" || len(held) == 0 || len(owners) == 0 {
		return
	}
	lock, ok := directoryLock(root)
	if !ok {
		return
	}
	defer lock.Close()
	children, err := os.ReadDir(root)
	if err != nil {
		return
	}
	live := held.entriesHeld(root)
	for _, d := range children {
		name := d.Name()
		if !d.IsDir() || !runTempName(name) || live[name] || bytes.Contains(owners, []byte("hw-run-tmp/"+name)) {
			continue
		}
		if path := filepath.Join(root, name); staleTree(path, cutoff) {
			removePruneEntry(path)
		}
	}
}

type pruneProbes struct {
	free   func(string) (int64, bool)
	held   func() openPaths
	owners func() []byte
}

// prune runs just one lsof, reused when a low volume expands the sweep beyond the suite root.
func (c Cache) prune(root, list, shortRuns string, probes pruneProbes) {
	volume := root
	if i, err := os.Stat(volume); err != nil || !i.IsDir() {
		volume = c.Env("HOME")
	}
	room, measured := probes.free(volume)
	low := c.num("HW_TEST_DISK_LOW_GB", 30)
	hours := int64(24)
	held := probes.held()
	if measured && room < low<<30 {
		hours = c.num("HW_TEST_DISK_LOW_HOURS", 3)
		fmt.Fprintf(c.Err, "runner: the disk is low (%d MB free, under %d GB) — trimming stale caches before the gate starts\n", room>>20, low)
		home := c.Env("HOME")
		if home != "" { // never infer an ordinary cache from a missing HOME
			min := c.num("HW_TEST_GOBUILD_STALE_MIN", 1440)
			cache := c.ordinaryGoCache()
			freed := trimOrdinary(cache, home, c.Now().Add(-time.Duration(min)*time.Minute), held)
			fmt.Fprintf(c.Err, "runner: go build cache %s: freed %d MB unused for over %d min (entries open in a live process kept)\n", cache, freed>>20, min)
		}
		if len(held) > 0 {
			cutoff := c.Now().Add(-time.Duration(c.num("HW_TEST_RUNTMP_STALE_MIN", 1440)) * time.Minute)
			cachedRuns := filepath.Join(c.cacheHome(), "hw-run-tmp")
			if _, a := os.Stat(shortRuns); a == nil || (cachedRuns != "" && realDir(cachedRuns) != "") {
				owners := probes.owners()
				trimRunTemps(cachedRuns, home, cutoff, held, owners)
				if shortRuns != cachedRuns {
					trimRunTemps(shortRuns, home, cutoff, held, owners)
				}
			}
		}
	}
	c.pruneSuite(root, hours, list, held)
}
