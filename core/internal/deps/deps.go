package deps

// Package deps: the version floors of the outside tools (lib/hw/deps.conf) and the one check against them: a port of
// the bash check that was beside it, as `hw preflight` uses it (deps_names, deps_row, deps_status, deps_message, deps_version_at_least).
// The version is cached by the binary's path, mtime and size ($XDG_CACHE_HOME/hw/deps/<name>) exactly as bash caches
// it, so the two implementations read and write one cache; the FLOOR is never cached.

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/proc"
)

// Getenv is the environment a caller runs under.
type Getenv func(string) string

// Row is one line of deps.conf.
type Row struct{ Name, Min, Match, Cmd, Needs, Basis, Update string }

// ConfPath is $DEPS_CONF: HW_DEPS_CONF, else deps.conf in bin/../lib/hw.
func ConfPath(getenv Getenv) string {
	if p := getenv("HW_DEPS_CONF"); p != "" {
		return p
	}
	if d := getenv("HW_CORE_BIN_DIR"); d != "" {
		return filepath.Join(d, "..", "lib", "hw", "deps.conf")
	}
	return ""
}

// Rows is the manifest in file order: one row per line that is not blank or a comment, fields split on '|'
// (the last takes the rest of the line, as `IFS='|' read` gives it).
func Rows(p string) []Row {
	if p == "" {
		return nil
	}
	body, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	// `while read … done < file` never sees a last line that has no newline
	text := string(body)
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	} else {
		text = ""
	}
	var rows []Row
	for _, line := range strings.Split(text, "\n") {
		f := strings.SplitN(line, "|", 7)
		for len(f) < 7 {
			f = append(f, "")
		}
		if f[0] == "" || strings.HasPrefix(f[0], "#") {
			continue
		}
		rows = append(rows, Row{f[0], f[1], f[2], f[3], f[4], f[5], f[6]})
	}
	return rows
}

// Find is deps_row: the FIRST row of that name.
func Find(rows []Row, name string) (Row, bool) {
	for _, r := range rows {
		if r.Name == name {
			return r, true
		}
	}
	return Row{}, false
}

// AtLeast is deps_version_at_least: A >= B, three numeric parts, a missing part is 0.
func AtLeast(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x, y := depsPart(pa, i), depsPart(pb, i)
		if x > y {
			return true
		}
		if x < y {
			return false
		}
	}
	return true
}

func depsPart(p []string, i int) int64 {
	if i >= len(p) || p[i] == "" {
		return 0
	}
	n, _ := strconv.ParseInt(p[i], 10, 64)
	return n
}

var reDepsVersion = regexp.MustCompilePOSIX(`[0-9]+\.[0-9]+(\.[0-9]+)?`)

// LookPath is `type -P`: the first executable regular file of that name on PATH (an empty entry is the current
// directory); a name with a slash is itself.
func LookPath(getenv Getenv, name string) string {
	if name == "" {
		return ""
	}
	exe := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0
	}
	if strings.Contains(name, "/") {
		if exe(name) {
			return name
		}
		return ""
	}
	for _, d := range strings.Split(getenv("PATH"), ":") {
		if d == "" {
			d = "."
		}
		if p := d + "/" + name; exe(p) {
			return p
		}
	}
	return ""
}

// Status is deps_status: DEPS_STATE (ok | below | absent | unknown) and DEPS_VERSION for a row, asked of the first
// word of its command on PATH.
func Status(getenv Getenv, r Row, env ...string) (state, version string) {
	return StatusWithin(0, getenv, r, env...)
}

// StatusWithin checks the same floor with a caller-supplied probe bound; zero keeps the default.
func StatusWithin(bound time.Duration, getenv Getenv, r Row, env ...string) (state, version string) {
	words := strings.Fields(r.Cmd)
	cmd0 := ""
	var args []string
	if len(words) > 0 {
		cmd0, args = words[0], words[1:]
	}
	bin := LookPath(getenv, cmd0)
	if bin == "" {
		return "absent", ""
	}
	key := ""
	if st, err := os.Stat(bin); err == nil {
		key = strconv.FormatInt(st.ModTime().Unix(), 10) + "-" + strconv.FormatInt(st.Size(), 10)
	}
	home := getenv("HOME")
	if home == "" {
		home = "/nonexistent"
	}
	cache := getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = home + "/.cache"
	}
	cdir := cache + "/hw/deps"
	cfile := cdir + "/" + r.Name
	if getenv("DEPS_NO_CACHE") != "" {
		key = "" // no key: nothing read, nothing written
	}
	ver := ""
	if key != "" {
		if body, err := os.ReadFile(cfile); err == nil {
			line := string(body)
			if i := strings.IndexByte(line, '\n'); i >= 0 {
				line = line[:i]
			}
			if f := strings.SplitN(line, "\t", 4); len(f) == 4 && f[0] == bin && f[1] == key && f[2] == r.Cmd {
				ver = f[3]
			}
		}
	}
	if ver == "" {
		if bound == 0 {
			bound = 10 * time.Second
		}
		_, c, cancel := proc.BoundedCmd(bound, 0, bin, args...)
		c.Env = env   // none given: this process's
		c.Stdin = nil // /dev/null: a tool that reads stdin must not wait on the caller's
		out, _ := c.CombinedOutput()
		cancel()
		lines := strings.SplitAfter(string(out), "\n")
		if len(lines) > 5 {
			lines = lines[:5]
		}
		ver = reDepsVersion.FindString(strings.Join(lines, ""))
		if ver == "" {
			return "unknown", ""
		}
		// bash writes this cache; under shadow bash already did, and Go only reads
		if key != "" && getenv("HW_CORE_READONLY") == "" && os.MkdirAll(cdir, 0o777) == nil {
			tmp := cfile + "." + strconv.Itoa(os.Getpid())
			if os.WriteFile(tmp, []byte(bin+"\t"+key+"\t"+r.Cmd+"\t"+ver+"\n"), 0o666) == nil {
				if os.Rename(tmp, cfile) != nil {
					os.Remove(tmp)
				}
			}
		}
	}
	if AtLeast(ver, r.Min) {
		return "ok", ver
	}
	return "below", ver
}

// UpdateFor is _deps_update_for: the update command depends on HOW claude was installed, so it is read from
// the binary (symlinks followed), not assumed. `claude update` is the native installer's own command and does
// nothing for a Homebrew install; the stable cask trails the floor, so it is replaced by @latest. Any other path,
// and any other tool, keeps the manifest's command.
func UpdateFor(getenv Getenv, r Row) Row {
	if r.Name != "claude" {
		return r
	}
	bin := ""
	if w := strings.Fields(r.Cmd); len(w) > 0 {
		bin = LookPath(getenv, w[0])
	}
	if bin == "" {
		return r
	}
	real := bin
	if p, err := filepath.EvalSymlinks(bin); err == nil {
		real = p
	}
	switch {
	case strings.Contains(real, "/Caskroom/claude-code@latest/"):
		r.Update = "brew upgrade --cask claude-code@latest"
	case strings.Contains(real, "/Caskroom/claude-code/"):
		r.Update = "brew uninstall --cask claude-code && brew install --cask claude-code@latest"
	}
	return r
}

// Message is deps_message for the state Status returned.
func Message(r Row, state, ver string) string {
	switch state {
	case "below":
		return r.Name + " " + ver + " is below the floor " + r.Min + "; update: " + r.Update
	case "unknown":
		return "could not read " + r.Name + "'s version from `" + r.Cmd + "`"
	case "absent":
		return r.Name + " is not installed"
	}
	return r.Name + " " + ver + " (>= " + r.Min + ")"
}

// git's identity, asked and said the same way by init and --check: an executor's commit fails without it.
const (
	GitIdentityFix     = "git config --global user.name 'Your Name' && git config --global user.email you@example.com"
	GitIdentityWarning = "git has no user.name/user.email — an executor's commit fails without them. Set them: " + GitIdentityFix
)

// GitIdentityMissing asks git, through the caller's runner, whether either half is unset.
func GitIdentityMissing(output func(args ...string) string) bool {
	for _, k := range []string{"user.name", "user.email"} {
		if strings.TrimSpace(output("config", "--global", "--get", k)) == "" {
			return true
		}
	}
	return false
}
