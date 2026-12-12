# THE GO BUILD CACHE OF THE TEST SUITE — where it lives, what a mutant may write into it, and when it is trimmed.
# Sourced by tests/_common.sh (every subject) and by test-hw (the end of a full run). Held by tests/1004.
#
# MEASURED 2026-10-15: ~/.cache/hw-test-501/hw-go-cache was 168 GB. Every mutation anchor builds a mutated copy of
# core/; that build writes ~19 MB (the compiled package and the linked binary, 6 entries, 8-9 s) under a key no
# other build ever asks for again, and Go trims only entries unused for 5 days. A full run builds ~300 mutants.
#
# So the mutants do not write into the shared cache. A subject that builds mutants calls `gocache_seed_mutants`
# right after its control build (the shared cache is warm there: std, deps, the control's own objects) and builds
# each mutant with GOCACHE="${MUT_GOCACHE:-$GOCACHE}". The seed is a clone (APFS clonefile, no bytes copied until
# written) inside the subject's own $TMP, so the mutants still hit every unmutated package and the whole lot is
# removed with the subject. The shared cache then only grows by what is built from the real tree.
#
# The shared cache is also capped. EVERY run trims it at its START (`gocache_trim_start`, below: the oldest entries go
# until it is under the cap, an entry in use never does); at the end of a FULL run `gocache_trim` empties it when it is over the cap, and
# only when no other run holds the machine (the pool of test-hw). The default directory has its own name
# (`hw-go-cache.v2`) so that the old, enormous one is never cloned; `gocache_trim` removes it the first time the
# machine is quiet.

# tmp_is_dirhelper_cleaned <dir> — on macOS, <dir> is the user's /private/var/folders/*/T or under it: com.apple.bsd.dirhelper deletes
# what is older than 3 days there at 03:35 daily (tests/961, 1474). THE ONE SHELL COPY of the rule: gocache_default and test-hw use it.
# Twins that cannot: tests/_common.sh (961 runs its block alone; 145 copies only that file) and test-hw-snapshot.py (Python).
tmp_is_dirhelper_cleaned() {
  [ "$(uname -s)" = Darwin ] || return 1
  case "$(cd -P "$1" 2>/dev/null && pwd)" in
    /private/var/folders/*/T|/private/var/folders/*/T/*) return 0 ;;
  esac
  return 1
}

# gocache_default — the shared cache directory when the caller did not set GOCACHE. Subjects run with TMPDIR already
# moved off /var/folders (tests/_common.sh), test-hw does not: the same rule (tmp_is_dirhelper_cleaned) is applied here, so the two agree.
gocache_default() {
  local root="${TMPDIR:-/tmp}" safe art
  # hw's per-run TMPDIR is <cache>/hw-run-tmp/<run> (core/run_tmp.go; older runs: $HW_ARTIFACTS/tmp): per run, so a cache there is
  # cold. The shared cache stays shared whatever TMPDIR is.
  case "$(cd -P "$root" 2>/dev/null && pwd)" in
    */hw-run-tmp|*/hw-run-tmp/*)
      safe="${HW_TEST_TMPROOT:-${XDG_CACHE_HOME:-$HOME/.cache}/hw-test-$(id -u)}"
      if mkdir -p "$safe" 2>/dev/null && chmod 700 "$safe" 2>/dev/null && [ -w "$safe" ]; then printf '%s/hw-go-cache.v2' "$safe"; return 0; fi ;;
  esac
  art="$(cd -P "${HW_ARTIFACTS:-/nonexistent}" 2>/dev/null && pwd)"
  if [ -n "$art" ]; then
    case "$(cd -P "$root" 2>/dev/null && pwd)" in
      "$art"|"$art"/*)
        safe="${HW_TEST_TMPROOT:-${XDG_CACHE_HOME:-$HOME/.cache}/hw-test-$(id -u)}"
        if mkdir -p "$safe" 2>/dev/null && chmod 700 "$safe" 2>/dev/null && [ -w "$safe" ]; then printf '%s/hw-go-cache.v2' "$safe"; return 0; fi ;;
    esac
  fi
  if tmp_is_dirhelper_cleaned "$root"; then
    safe="${HW_TEST_TMPROOT:-${XDG_CACHE_HOME:-$HOME/.cache}/hw-test-$(id -u)}"
    if mkdir -p "$safe" 2>/dev/null && chmod 700 "$safe" 2>/dev/null && [ -w "$safe" ]; then root="$safe"; fi
  fi
  printf '%s/hw-go-cache.v2' "$root"
}

# gocache_seed_plain <src> <dest> — the seed where `cp -c` (a copy-on-write clone) is not there: GNU cp has no -c, so the
# copy is real, and a real copy of a cache of tens of GB (a full run on Linux leaves 15-20 GB, over its cap, until the trim
# at the start of the next run) outlasted the 125 s ceiling of 960 and 962 — measured 2026-10-18 in the Linux container:
# `cp -cR` dies with "invalid option -- 'c'" and `cp -R` then copies the whole cache. A cold build of core/ costs ~5 s, so
# over HW_TEST_MUTSEED_MAX_MB (default 1024) the mutant gets an empty cache instead and builds what it needs.
gocache_seed_plain() {
  local kb; kb="$(du -sk "$1" 2>/dev/null | cut -f1)"
  case "$kb" in ''|*[!0-9]*) return 0 ;; esac
  [ "$kb" -le $((${HW_TEST_MUTSEED_MAX_MB:-1024} * 1024)) ] || return 0   # MUTATION-ANCHOR: 1004-M14
  cp -R "$1/." "$2/" 2>/dev/null || true
}

# gocache_seed_mutants <dir> — MUT_GOCACHE, a throwaway copy of the shared cache for the mutants of one subject.
gocache_seed_mutants() {
  local dest="$1" src="${GOCACHE:-${HW_GOCACHE_DEFAULT:-}}"
  mkdir -p "$dest" || return 0
  if [ -d "$src" ]; then
    cp -cR "$src/." "$dest/" 2>/dev/null || gocache_seed_plain "$src" "$dest"   # MUTATION-ANCHOR: 1004-M01
  fi
  MUT_GOCACHE="$dest"; export MUT_GOCACHE
}

# gocache_trim_mutants <dir> <cap-mb> — the mutant test binaries (core/mutant_cache_test.go; setup/go-test-core.sh puts them beside the go cache) are
# ~11 MB each and a full run keeps ~300-500: over <cap-mb> the least recently used go first (a hit refreshes the mtime). Unlike the go cache, an
# entry in use may go at any time: a binary is copied out whole, and an open file survives its removal. Never fails.
gocache_trim_mutants() {
  local dir="$1" cap="$2" list total over
  case "$cap" in ''|*[!0-9]*) cap=4096 ;; esac
  [ -d "$dir" ] || return 0
  # Sizes are the files' own, not `du -sk` of the directory: on Linux du also counts the directory's own block (4 KB),
  # which APFS does not, so five 1 MB files over a 3 MB cap read as 2.004 MB over and a third file went (1103a, MEASURED Linux 2026-10-22).
  # GNU stat first: it reads BSD's -f as --file-system and exits 0.
  list="$({ stat -c '%Y %s %n' /dev/null >/dev/null 2>&1 && find "$dir" -type f -exec stat -c '%Y %s %n' {} + 2>/dev/null \
      || find "$dir" -type f -exec stat -f '%m %z %N' {} + 2>/dev/null; } | sort -n)" || list=""
  total="$(printf '%s\n' "$list" | awk '{ t += $2 } END { print t + 0 }')"
  over=$(( total - cap * 1024 * 1024 ))
  [ "$over" -gt 0 ] || return 0
  printf '%s\n' "$list" \
    | awk -v need="$over" '{ if (got >= need) exit; got += $2; sub(/^[0-9]+ [0-9]+ /, ""); printf "%s%c", $0, 0 }' \
    | xargs -0 rm -f 2>/dev/null || true
  printf 'runner: mutant binaries %s were %s MB, over their %s MB cap — least recently used removed\n' "$dir" "$((total / 1048576))" "$cap" >&2
  return 0
}

# gocache_pool_busy <pool-dir> — 0 when another runner holds a slot, the exclusive, or waits for one. A holder that
# cannot be read counts as alive: the cost of a wrong "busy" is one skipped trim, the cost of a wrong "idle" is a
# cache emptied under a build.
gocache_pool_busy() {
  local d pid
  for d in "$1"/slot.* "$1"/exclusive "$1"/wait.*; do
    [ -e "$d" ] || continue
    case "$d" in *.part) continue ;; esac
    if [ -d "$d" ]; then pid="$(cat "$d/owner.pid" 2>/dev/null || true)"; else pid="${d##*.}"; fi
    case "$pid" in ''|*[!0-9]*) return 0 ;; esac
    [ "$pid" = "$$" ] && continue
    kill -0 "$pid" 2>/dev/null && return 0   # MUTATION-ANCHOR: 1004-M02
  done
  return 1
}

# gocache_trim <cache> <cap-mb> <pool-dir> [<old-dir>…] — empty <cache> when it is over <cap-mb>, and remove the
# <old-dir>s; both only while nobody else is running. Says what it did (or why it did not) on stderr; never fails.
gocache_trim() {
  local cache="$1" cap="$2" pool="$3" old kb; shift 3
  case "$cap" in ''|*[!0-9]*) cap=12288 ;; esac
  if [ -n "$pool" ] && gocache_pool_busy "$pool"; then   # MUTATION-ANCHOR: 1004-M03
    printf 'runner: go cache not trimmed — another run holds the machine\n' >&2; return 0
  fi
  for old in "$@"; do
    [ -d "$old" ] && [ "$old" != "$cache" ] || continue
    printf 'runner: removing the old go cache %s (replaced by %s)\n' "$old" "$cache" >&2
    ( rm -rf "$old" >/dev/null 2>&1 & )
  done
  gocache_trim_mutants "$(dirname "$cache")/hw-mutant-bins.v1" "${HW_TEST_MUTCACHE_CAP_MB:-4096}"
  [ -d "$cache" ] || return 0
  kb="$(du -sk "$cache" 2>/dev/null | cut -f1)" || kb=""   # an unreadable entry must not abort an EXIT trap under set -e/pipefail # MUTATION-ANCHOR: 1004-M06
  case "$kb" in ''|*[!0-9]*) return 0 ;; esac
  if [ "$kb" -gt $((cap * 1024)) ]; then   # MUTATION-ANCHOR: 1004-M04
    printf 'runner: go cache %s is %s MB, over its %s MB cap — emptied\n' "$cache" "$((kb / 1024))" "$cap" >&2
    GOCACHE="$cache" go clean -cache >/dev/null 2>&1 || rm -rf "$cache" 2>/dev/null || true
  fi
  return 0
}

# gocache_trim_start <cache> <cap-mb> — EVERY run, at its start, brings <cache> under <cap-mb> by deleting its OLDEST
# entries (mtime). Go does NOT touch an entry each time a build uses it: cmd/go refreshes an entry's mtime only when
# it is more than an hour old (mtimeInterval = 1h in cmd/go/internal/cache), so an entry in constant use can show an
# mtime up to 60 minutes old. MEASURED 2026-10-17: a threshold of 10 minutes deleted the stdlib entries a running
# build was importing ("could not import os (open …/hw-go-cache.v2/15/…-d: no such file or directory)", m844-1/7/8,
# m848-1). So the tiers below say "unused for N minutes" and the find threshold is N plus Go's 60-minute mtime
# granularity (GOCACHE_MTIME_SLACK_MIN): an entry whose mtime is younger than 60+N minutes may be in use.
# MEASURED 2026-10-16: the end-of-full-run trim above almost never fires (a whole quiet full run is rare), so
# hw-go-cache.v2 reached 192 GB and filled the disk. Entries unused for GOCACHE_OLD_MIN (60) minutes go first; only
# if that is not enough, those unused for GOCACHE_USED_MIN (10); anything younger is in use and is never deleted (the
# cap is then soft). One trimmer at a time (a lock directory) and at most one look a minute (a stamp beside the
# cache, so the ~40 go-test-core partitions of a gate do not each walk it). Never fails. Held by tests/1004
# (S-claims `start:*`).
gocache_trim_start() {
  local cache="$1" cap="$2" stamp lock kb over tier min order=-n   # MUTATION-ANCHOR: 1004-M09
  case "$cap" in ''|*[!0-9]*) cap=12288 ;; esac
  [ -d "$cache" ] || return 0
  stamp="$cache.trimmed"; lock="$cache.trimming"
  if [ -f "$stamp" ] && [ -z "$(find "$stamp" -mmin +1 2>/dev/null)" ]; then return 0; fi
  if ! mkdir "$lock" 2>/dev/null; then
    [ -z "$(find "$lock" -maxdepth 0 -mmin +30 2>/dev/null)" ] || rmdir "$lock" 2>/dev/null || true   # a dead trimmer's lock
    return 0
  fi
  : > "$stamp" 2>/dev/null || true
  gocache_trim_mutants "$(dirname "$cache")/hw-mutant-bins.v1" "${HW_TEST_MUTCACHE_CAP_MB:-4096}"   # trimmed with the cache, on the same look
  kb="$(du -sk "$cache" 2>/dev/null | cut -f1)" || kb=""
  case "$kb" in ''|*[!0-9]*) rmdir "$lock" 2>/dev/null || true; return 0 ;; esac
  if [ "$kb" -gt $((cap * 1024)) ]; then   # MUTATION-ANCHOR: 1004-M08
    printf 'runner: go cache %s is %s MB, over its %s MB cap — deleting its oldest entries\n' "$cache" "$((kb / 1024))" "$cap" >&2
    for tier in "${GOCACHE_OLD_MIN:-60}" "${GOCACHE_USED_MIN:-10}"; do   # MUTATION-ANCHOR: 1004-M10
      over=$(( (kb - cap * 1024) * 1024 ))
      min=$((tier + ${GOCACHE_MTIME_SLACK_MIN:-60}))   # MUTATION-ANCHOR: 1004-M13
      # GNU stat first: it reads BSD's -f as --file-system and exits 0, so asking -f first fed the sort garbage on Linux
      { stat -c '%Y %s %n' /dev/null >/dev/null 2>&1 && find "$cache" -type f -mmin "+$min" -exec stat -c '%Y %s %n' {} + 2>/dev/null \
          || find "$cache" -type f -mmin "+$min" -exec stat -f '%m %z %N' {} + 2>/dev/null; } \
        | sort "$order" \
        | awk -v need="$over" '{ if (got >= need) exit; got += $2; sub(/^[0-9]+ [0-9]+ /, ""); printf "%s%c", $0, 0 }' \
        | xargs -0 rm -f 2>/dev/null || true
      kb="$(du -sk "$cache" 2>/dev/null | cut -f1)" || kb=""
      case "$kb" in ''|*[!0-9]*) break ;; esac
      [ "$kb" -gt $((cap * 1024)) ] || break
    done
  fi
  rmdir "$lock" 2>/dev/null || true
  return 0
}

# ── A GATE ON A FULL DISK FAILS FOR REASONS THAT ARE NOT THE CODE'S (cold-gate-starvation, 2026-12-01) ──
# MEASURED 2026-12-01: the disk reached 100% (5 GB free) during the rc.3 cold gates. ~/Library/Caches/go-build (the cache of a plain
# `go test`, run by executors by hand: not the suite's capped hw-go-cache.v2) held 31 GB, 24 GB of it unused for over a day, and
# ~/.cache/hw-test-501 held 20 GB, 6.5 GB of it older than 5 h (hw-test-prune keeps 24 h). So, before a gate starts and ONLY when the
# volume is under HW_TEST_DISK_LOW_GB free (30), the runner trims what is stale and says what it freed:
#   * go-build entries unused for over HW_TEST_GOBUILD_STALE_MIN minutes (a day; Go refreshes an entry's mtime hourly, so an entry in
#     use is never that old) and that no live process has open (one lsof; no lsof answer, nothing removed — it never guesses);
#   * hw's per-run TMPDIRs (~/.cache/hw-run-tmp, 94 GB on 2026-12-01 at 23:10): runs that are over (untouched for a day, held by no process, carried as no live process's TMPDIR);
#   * the suite's temp root, through hw-test-prune with HW_TEST_DISK_LOW_HOURS (3 h: longer than the longest full gate measured,
#     2 h 26 on 2026-10-14) — it keeps what a live process holds.
# Held by tests/1004 (S3).

# disk_free_kb <dir> — free KB on the volume holding <dir>; empty when it cannot be read.
disk_free_kb() { df -Pk "$1" 2>/dev/null | awk 'NR==2 { print $4 }'; }

# gobuild_dir — the cache a plain `go` uses when nobody set GOCACHE.
gobuild_dir() {
  if [ "$(uname -s)" = Darwin ]; then printf '%s/Library/Caches/go-build' "$HOME"; else printf '%s/go-build' "${XDG_CACHE_HOME:-$HOME/.cache}"; fi
}

# _gc_held <dir> <outfile> — writes the paths under <dir> that a live process has open (an open file, a cwd, a mapped binary).
# 1 when lsof cannot be run or listed nothing at all: not a licence to delete, so the callers remove nothing then.
_gc_held() {
  local raw
  command -v lsof >/dev/null 2>&1 || return 1
  raw="$(mktemp "${TMPDIR:-/tmp}/hw-held.XXXXXX")" || return 1
  lsof -nP -w -Fn > "$raw" 2>/dev/null || true
  if [ ! -s "$raw" ]; then rm -f "$raw"; return 1; fi   # MUTATION-ANCHOR: 1004-M17
  awk -v d="$1/" 'substr($0,1,1)=="n" && index($0, "n" d)==1 { print substr($0, 2) }' "$raw" > "$2"
  rm -f "$raw"
}

# gobuild_trim_stale <dir> <minutes> — removes the files of <dir> unused for <minutes> that no live process has open; prints the MB removed.
gobuild_trim_stale() {
  local dir="$1" min="$2" held list kb
  case "$dir" in ''|/) echo 0; return 0 ;; esac
  case "$min" in ''|*[!0-9]*) echo 0; return 0 ;; esac
  [ -d "$dir" ] || { echo 0; return 0; }
  held="$(mktemp "${TMPDIR:-/tmp}/hw-gobuild.XXXXXX")" || { echo 0; return 0; }
  list="$held.list"
  _gc_held "$dir" "$held" || { rm -f "$held"; echo 0; return 0; }
  # GNU stat first: it reads BSD's -f as --file-system and exits 0
  kb="$({ stat -c '%s %n' /dev/null >/dev/null 2>&1 && find "$dir" -type f -mmin "+$min" -exec stat -c '%s %n' {} + 2>/dev/null \
      || find "$dir" -type f -mmin "+$min" -exec stat -f '%z %N' {} + 2>/dev/null; } \
    | awk -v hf="$held" -v out="$list" 'BEGIN { while ((getline l < hf) > 0) h[l] = 1 }
        { s = $1; sub(/^[0-9]+ /, ""); if (!($0 in h)) { kb += s; printf "%s%c", $0, 0 > out } }   # MUTATION-ANCHOR: 1004-M18
        END { print int(kb / 1048576) }' 2>/dev/null)" || kb=0
  [ ! -s "$list" ] || xargs -0 rm -f < "$list" 2>/dev/null || true
  case "$kb" in ''|*[!0-9]*) kb=0 ;; esac
  rm -f "$held" "$list"
  echo "$kb"
}

# _gc_envs <outfile> — the command line AND environment of every live process of this user, one line each (Linux: /proc, one
# NAME=value per line). 1 when nothing could be listed: the callers then remove nothing, as with lsof.
_gc_envs() {
  if [ -d /proc/self ]; then cat /proc/[0-9]*/environ 2>/dev/null | tr '\0' '\n' > "$1"; else ps -wwE -A -o command= > "$1" 2>/dev/null; fi
  [ -s "$1" ]
}

# runtmp_trim_stale <root> <minutes> — <root> is hw's per-run TMPDIR parent (~/.cache/hw-run-tmp, core/run_tmp.go): one directory per
# run, named <YYYYMMDD-HHMMSS-pid>, removed by `hw done`/`hw reap` — and left behind by every run that ended another way (MEASURED
# 2026-12-01: 94 GB, one run's 60 GB). A run directory goes when the run is OVER: nothing in it was touched for <minutes> (a deep
# look, not the directory's own mtime), no live process holds a path in it, AND no live process carries it as its TMPDIR. The last is
# the run's liveness: an executor idle for days (blocked on a ruling, done and waiting for NEXT TASK) holds NO open file there and
# touches nothing, but its environment says TMPDIR=<root>/<run> (MEASURED 2026-12-02, in review: 3 live claude executors, 0 lsof
# paths each, ps -wwE shows their TMPDIR; it shows none for a SIP-protected system binary such as /bin/sleep, and the executor's own
# process is claude/node). The pid in the name is NOT a liveness test: it is the dispatching hw's,
# gone while the executor works (MEASURED: this run's 72122 is not running). A locked fixture subdirectory (a mode without u+w, e.g.
# hwwrap*/w/locked) is made writable first, or rm leaves it. Prints the MB removed.
runtmp_trim_stale() {
  local root="$1" min="$2" held envs d name kb total=0
  case "$root" in ''|/) echo 0; return 0 ;; esac
  case "$min" in ''|*[!0-9]*) echo 0; return 0 ;; esac
  [ -d "$root" ] || { echo 0; return 0; }
  held="$(mktemp "${TMPDIR:-/tmp}/hw-runtmp.XXXXXX")" || { echo 0; return 0; }
  envs="$held.envs"
  { _gc_held "$root" "$held" && _gc_envs "$envs"; } || { rm -f "$held" "$envs"; echo 0; return 0; }
  for d in "$root"/[0-9]*-[0-9]*-[0-9]*; do
    [ -d "$d" ] && [ ! -L "$d" ] || continue
    name="${d##*/}"
    case "$name" in *[!0-9-]*) continue ;; esac
    [ -z "$(find "$d" -mmin "-$min" -print -quit 2>/dev/null)" ] || continue   # MUTATION-ANCHOR: 1004-M20
    ! grep -qxF -- "$d" "$held" && ! grep -qF -- "$d/" "$held" || continue   # MUTATION-ANCHOR: 1004-M21
    ! grep -qF -- "${root##*/}/$name" "$envs" || continue   # a live process carries it as its TMPDIR: the run is not over   # MUTATION-ANCHOR: 1004-M23
    kb="$(du -sk "$d" 2>/dev/null | cut -f1)"; case "$kb" in ''|*[!0-9]*) kb=0 ;; esac
    chmod -R u+w "$d" 2>/dev/null || true   # MUTATION-ANCHOR: 1004-M22
    rm -rf "$d" 2>/dev/null || true
    [ -e "$d" ] || total=$((total + kb))
  done
  rm -f "$held" "$envs"
  echo $((total / 1024))
}

# disk_trim_low <hw-test-prune> [prune args…] — 1 (and nothing done) when the volume has enough room; 0 after trimming it when it does not.
# The caller then does NOT run its own 24 h prune: this one, at HW_TEST_DISK_LOW_HOURS, is the same prune with a shorter memory.
disk_trim_low() {
  local prune="$1" root free_kb low_kb gb_mb after_kb gb rt; shift
  root="${HW_TEST_TMPROOT:-${XDG_CACHE_HOME:-$HOME/.cache}}"; [ -d "$root" ] || root="$HOME"
  free_kb="$(disk_free_kb "$root")"
  case "$free_kb" in ''|*[!0-9]*) return 1 ;; esac
  low_kb=$((${HW_TEST_DISK_LOW_GB:-30} * 1048576))
  [ "$free_kb" -lt "$low_kb" ] || return 1   # MUTATION-ANCHOR: 1004-M15
  printf 'runner: the disk is low (%s MB free, under %s GB) — trimming stale caches before the gate starts\n' "$((free_kb / 1024))" "${HW_TEST_DISK_LOW_GB:-30}" >&2
  gb="$(gobuild_dir)"
  gb_mb="$(gobuild_trim_stale "$gb" "${HW_TEST_GOBUILD_STALE_MIN:-1440}")"
  printf 'runner: go build cache %s: freed %s MB unused for over %s min (entries open in a live process kept)\n' "$gb" "${gb_mb:-0}" "${HW_TEST_GOBUILD_STALE_MIN:-1440}" >&2
  # core/run_tmp.go: the short real root (/private/tmp, else /tmp) since fixes-1-7-1, a caller's XDG_CACHE_HOME when set, and ~/.cache for the runs that predate it
  for rt in "${XDG_CACHE_HOME:-$HOME/.cache}/hw-run-tmp" "$([ -d /private/tmp ] && echo /private/tmp || echo /tmp)/hw-run-tmp"; do
    printf 'runner: run temp dirs %s: freed %s MB of finished runs (untouched for over %s min, held by no process, TMPDIR of none)\n' "$rt" "$(runtmp_trim_stale "$rt" "${HW_TEST_RUNTMP_STALE_MIN:-1440}")" "${HW_TEST_RUNTMP_STALE_MIN:-1440}" >&2
  done
  [ ! -x "$prune" ] || bash "$prune" --hours "${HW_TEST_DISK_LOW_HOURS:-3}" "$@" >&2 || true   # MUTATION-ANCHOR: 1004-M16
  after_kb="$(disk_free_kb "$root")"
  case "$after_kb" in ''|*[!0-9]*) after_kb="$free_kb" ;; esac
  printf 'runner: the disk has %s MB free now (was %s MB)\n' "$((after_kb / 1024))" "$((free_kb / 1024))" >&2
  return 0
}
