package suite

// The Go build cache of the suite: where it lives and when it is trimmed (setup/gocache.sh; its mutant seed stays
// there, only Bash subjects call it).

import (
	"cmp"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// executable says a file may be run.
func executable(path string) bool {
	i, err := os.Stat(path)
	return err == nil && i.Mode()&0o111 != 0
}

// Cache is the machine's scratch as the runner sees it.
type Cache struct {
	Env func(string) string
	Err io.Writer
	Now func() time.Time
}

func (c Cache) num(name string, def int64) int64 {
	if n, err := strconv.ParseInt(c.Env(name), 10, 64); err == nil && n >= 0 {
		return n
	}
	return def
}

func realDir(dir string) string {
	d, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	return d
}

func within(dir, root string) bool {
	return root != "" && (dir == root || strings.HasPrefix(dir, root+"/"))
}

// dirhelperCleaned says macOS deletes what is old under dir every night.
func dirhelperCleaned(dir string) bool {
	d := realDir(dir)
	rest, ok := strings.CutPrefix(d, "/private/var/folders/")
	p := strings.Split(rest, "/")
	return runtime.GOOS == "darwin" && ok && len(p) >= 3 && p[2] == "T"
}

func (c Cache) cacheHome() string {
	return cmp.Or(c.Env("XDG_CACHE_HOME"), c.Env("HOME")+"/.cache")
}

func (c Cache) tmpRoot() string {
	return cmp.Or(c.Env("HW_TEST_TMPROOT"), c.cacheHome()+"/hw-test-"+strconv.Itoa(os.Getuid()))
}

// Default is GOCACHE when the caller set none: under TMPDIR, unless TMPDIR is one run's own or one that is cleaned.
func (c Cache) Default() string {
	if d := c.Env("GOCACHE"); d != "" {
		return d
	}
	root := cmp.Or(c.Env("TMPDIR"), "/tmp")
	d, art := realDir(root), realDir(cmp.Or(c.Env("HW_ARTIFACTS"), "/nonexistent"))
	if strings.HasSuffix(d, "/hw-run-tmp") || strings.Contains(d, "/hw-run-tmp/") || within(d, art) || dirhelperCleaned(root) {
		if safe := c.tmpRoot(); os.MkdirAll(safe, 0o700) == nil && os.Chmod(safe, 0o700) == nil {
			root = safe
		}
	}
	return root + "/hw-go-cache.v2"
}

type entry struct {
	path  string
	size  int64
	mtime time.Time
}

// files lists the regular files under dir, oldest first.
func files(dir string) (out []entry, total int64) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, _ error) error {
		if d != nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				out = append(out, entry{p, i.Size(), i.ModTime()})
				total += i.Size()
			}
		}
		return nil
	})
	slices.SortStableFunc(out, func(a, b entry) int { return a.mtime.Compare(b.mtime) })
	return out, total
}

// inUse is what a running build may still read: Go refreshes an entry's mtime only once an hour.
const inUse = 70 * time.Minute

// mutantCache is where the mutant binaries live, beside the GOCACHE: what a partition fills and Trim caps.
func mutantCache(cache string) string { return filepath.Join(filepath.Dir(cache), "hw-mutant-bins.v1") }

// free is the room left on the volume of dir.
func free(dir string) (int64, bool) {
	var s syscall.Statfs_t
	err := syscall.Statfs(dir, &s)
	return int64(s.Bavail) * int64(s.Bsize), err == nil
}

// Trim is the one disk rule, at the start of a run: the oldest entries go until the cache (and the mutant binaries
// beside it) is under its cap and the volume has HW_TEST_DISK_LOW_GB free. One look a minute.
func (c Cache) Trim(cache string) {
	stamp := cache + ".trimmed"
	if i, err := os.Stat(stamp); err == nil && c.Now().Sub(i.ModTime()) <= time.Minute {
		return
	}
	os.WriteFile(stamp, nil, 0o666)
	for _, d := range []struct {
		dir string
		mb  int64
	}{{cache, c.num("HW_TEST_GOCACHE_CAP_MB", 12288)}, {mutantCache(cache), c.num("HW_TEST_MUTCACHE_CAP_MB", 4096)}} {
		list, total := files(d.dir)
		over := total - d.mb<<20
		if room, ok := free(filepath.Dir(cache)); ok {
			over = max(over, c.num("HW_TEST_DISK_LOW_GB", 30)<<30-room)
		}
		if over <= 0 || len(list) == 0 {
			continue
		}
		fmt.Fprintf(c.Err, "runner: %s is %d MB (cap %d MB) — deleting its oldest entries, %d MB to free\n", d.dir, total>>20, d.mb, over>>20)
		for _, e := range list {
			if over <= 0 || c.Now().Sub(e.mtime) < inUse {
				break
			}
			if os.Remove(e.path) == nil {
				over -= e.size
			}
		}
	}
}

// sweep is all a run deletes before it starts. A low disk gets setup/gocache.sh's disk_trim_low, which skips a live owner
// (go-build, hw-run-tmp, then the prune at 3 h); else the prune alone. Then the Go cache is held to its cap.
func (r *run) sweep() {
	if r.getenv("HW_TEST_PRUNE_DONE") == "" && r.has("hw-test-prune") {
		r.tool("bash", "-c", `l=(${HW_ARTIFACTS:+--list "$HW_ARTIFACTS/hw-test-pruned.txt"}); { [ -f "$1" ] && . "$1" && disk_trim_low "$2" "${l[@]}"; } || bash "$2" "${l[@]}"`,
			"_", r.sub("gocache.sh"), r.sub("hw-test-prune"))
		r.set("HW_TEST_PRUNE_DONE", "1")
	}
	if c := r.getenv("GOCACHE"); c != "" && r.has("gocache.sh") {
		Cache{Env: r.getenv, Err: r.Err, Now: r.host.Now}.Trim(c) // every run, with or without a Go partition to build
	}
}
