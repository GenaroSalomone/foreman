package main

// The two python audits `hw status` ends with (engram-label-proxy --audit, memory-audit) cost 0.5-1.7 s each under load and used
// to be waited on by every status (measured 2026-12-11: two thirds of status-full's wall). Their answer is kept in
// <cache>/hw/status-audit-<script>-<hash of its path>: a status that finds it reads it, and when the entry is stale it still prints it
// and refreshes it in a detached process, so the wait is never a python spawn. Only a status that finds no entry (first run, or one over
// a day old) runs the audit itself, as before.
//
// An entry is FRESH (read, nothing spawned) while its key matches and it is under auditFreshTTL old. The key is what the audit
// reads that moves cheaply to check: the script (path, mtime, size), the engram store (db and WAL, size and mtime) and projects.json.
// What the memory audit reads beyond those (memory files, decisions.md) moves the answer within the TTL, not the key.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"hwcore/internal/lanes"
)

const (
	auditFreshTTL = 5 * time.Minute
	auditMaxAge   = 24 * time.Hour
	auditLockTTL  = 2 * time.Minute
)

// auditCacheFile is where the answer of the audit `sc` (script, then its args) is kept; "" when nothing is worth keeping: no cache
// directory, no script, or no engram store (the audit then answers at once, and a cache file would be one more thing in the tree).
func (a *app) auditCacheFile(sc []string) string {
	if !lanes.Readable(sc[0]) || !lanes.Readable(a.engramDir()+"/engram.db") {
		return ""
	}
	cache := a.getenv("XDG_CACHE_HOME")
	if cache == "" {
		home := a.getenv("HOME")
		if home == "" {
			return ""
		}
		cache = home + "/.cache"
	}
	h := sha256.Sum256([]byte(strings.Join(sc, "\x00")))
	return filepath.Join(cache, "hw", "status-audit-"+filepath.Base(sc[0])+"-"+hex.EncodeToString(h[:4]))
}

func (a *app) engramDir() string {
	return engramServe{getenv: a.getenv, home: a.getenv("HOME")}.storeDir()
}

// auditKey is what the cached answer was computed from (see the file header).
func (a *app) auditKey(sc []string) string {
	data := a.engramDir()
	projects := a.getenv("HW_PROJECTS_JSON")
	if projects == "" {
		projects = filepath.Join(a.c.Brain, "projects.json")
	}
	sig := func(p string) string {
		st, err := os.Stat(p)
		if err != nil {
			return p + ":-"
		}
		return fmt.Sprintf("%s:%d:%d", p, st.Size(), st.ModTime().UnixNano())
	}
	return strings.Join([]string{sig(sc[0]), sig(data + "/engram.db"), sig(data + "/engram.db-wal"), sig(projects)}, "|")
}

// readAuditCache is the entry's output, whether its key still matches and how old it is; ok is false when there is no usable entry.
func readAuditCache(file, key string) (out []byte, fresh, ok bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, false, false
	}
	st, err := os.Stat(file)
	if err != nil || time.Since(st.ModTime()) > auditMaxAge {
		return nil, false, false
	}
	line, body, found := strings.Cut(string(b), "\n")
	if !found {
		return nil, false, false
	}
	return []byte(body), line == key && time.Since(st.ModTime()) < auditFreshTTL, true
}

func writeAuditCache(file, key string, out []byte) {
	if os.MkdirAll(filepath.Dir(file), 0o755) != nil {
		return
	}
	tmp := fmt.Sprintf("%s.%d.tmp", file, os.Getpid())
	if os.WriteFile(tmp, append([]byte(key+"\n"), out...), 0o644) != nil || os.Rename(tmp, file) != nil {
		os.Remove(tmp)
	}
}

// refreshAuditDetached runs the audit in a process of its own that outlives this status, and writes its answer to the cache entry. One
// refresh at a time per entry: a lock younger than auditLockTTL means one is running.
func refreshAuditDetached(sc []string, file, key string) {
	lock := file + ".lock"
	if st, err := os.Stat(lock); err == nil && time.Since(st.ModTime()) < auditLockTTL {
		return
	}
	if os.MkdirAll(filepath.Dir(file), 0o755) != nil || os.WriteFile(lock, nil, 0o644) != nil {
		return
	}
	exe, err := selfExe()
	if err != nil {
		os.Remove(lock)
		return
	}
	cmd := exec.Command(exe, append([]string{"--hw-audit-refresh", file, key}, sc...)...)
	if csSpawn(cmd) != nil {
		os.Remove(lock)
	}
}

// auditRefresh is `--hw-audit-refresh <cache> <key> <script> [args...]`: the audit's answer, both streams, becomes the cache entry.
func auditRefresh(args []string) int {
	if len(args) < 3 {
		return 64
	}
	out, err := exec.Command("python3", args[2:]...).CombinedOutput()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		out = []byte(err.Error() + "\n")
	}
	writeAuditCache(args[0], args[1], out)
	os.Remove(args[0] + ".lock")
	return 0
}

// auditEntry is one audit's place in the cache; the zero value keeps nothing.
type auditEntry struct {
	file, key string
	stale     bool // read from an entry whose inputs or age no longer hold
}

func (a *app) auditEntryOf(sc []string) auditEntry {
	if f := a.auditCacheFile(sc); f != "" {
		return auditEntry{file: f, key: a.auditKey(sc)}
	}
	return auditEntry{}
}

func (e auditEntry) read() (out []byte, fresh, ok bool) { return readAuditCache(e.file, e.key) }

func (e auditEntry) keep(out []byte) {
	if e.file != "" {
		writeAuditCache(e.file, e.key, out)
	}
}

func (e auditEntry) renewIfStale(sc []string) {
	if e.stale {
		refreshAuditDetached(sc, e.file, e.key)
	}
}
