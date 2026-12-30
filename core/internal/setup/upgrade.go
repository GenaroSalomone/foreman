// upgrade: the same install again, from the newest (or a chosen) release. The install records its flags in
// <brain>/.foreman/install.json; upgrade replays them through the target release's own install.sh, runs --check and
// prints that release's "Highlights". The target is a Homebrew keg, this copy (piped or already fetched), or the
// release tarball. FOREMAN_LATEST_URL and FOREMAN_TARBALL_BASE point the lookups elsewhere.
package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"hwcore/internal/claudecfg"
	"hwcore/internal/deps"
	"hwcore/internal/proc"
)

const (
	recordRel   = ".foreman/install.json" // latest_url is recorded for bin/release-check, which names no repository itself
	latestURL   = "https://api.github.com/repos/GenaroSalomone/foreman/releases/latest"
	tarballBase = "https://github.com/GenaroSalomone/foreman/archive/refs/tags"
	// floorFrom is the oldest recorded version this installer upgrades; under it, the person goes through viaVersion.
	floorFrom, floorTo, viaVersion = "2.0.0", "2.5.0", "2.4.0"
)

var tagRE = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// Upgrade is one `upgrade` run.
type Upgrade struct {
	Env        Vars
	Src        string // this copy
	Brain      string // --brain, resolved
	InstallCmd string
	Version    string // of this copy: its tag, else its short sha
	To         string // --to
	DryRun     bool
	Out, Err   io.Writer
}

// installRecord is <brain>/.foreman/install.json: what Record writes and upgrade replays.
type installRecord struct {
	Version     string       `json:"version"`
	Date        string       `json:"date"`
	LatestURL   string       `json:"latest_url"`
	BinDir      string       `json:"bin_dir,omitempty"`
	WithJD      bool         `json:"with_judgment_day,omitempty"`
	WithPlugins bool         `json:"with_review_plugins,omitempty"`
	Permissions string       `json:"permissions,omitempty"`
	Lanes       []laneRecord `json:"lanes,omitempty"`
}

type laneRecord struct {
	Lane string `json:"lane"`
	Repo string `json:"repo"`
	Base string `json:"base,omitempty"`
}

// replay is one install command line per recorded lane. What a lane's row declares is read from projects.json by the
// install itself, so it is never replayed from the record.
func (u *Upgrade) replay(r installRecord) (lines [][]string) {
	g := []string{"--brain", u.Brain}
	if r.BinDir != "" {
		g = append(g, "--bin-dir", r.BinDir)
	}
	if r.WithJD {
		g = append(g, "--with-judgment-day")
	}
	if r.WithPlugins {
		g = append(g, "--with-review-plugins")
	}
	if _, err := os.Lstat(claudecfg.PermissionsFile(u.Env.Get)); r.Permissions != "" && err != nil {
		g = append(g, "--permissions", r.Permissions)
	}
	for _, l := range r.Lanes {
		a := append(append([]string{}, g...), "--lane", l.Lane, "--repo", l.Repo)
		if l.Base != "" {
			a = append(a, "--base", l.Base)
		}
		lines = append(lines, a)
	}
	if len(lines) == 0 {
		lines = [][]string{g}
	}
	return lines
}

// shlexJoin is python's shlex.join: how the plan shows a command line.
func shlexJoin(args []string) string {
	safe := regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)
	out := make([]string, len(args))
	for i, a := range args {
		if safe.MatchString(a) {
			out[i] = a
		} else {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'"'"'`) + "'"
		}
	}
	return strings.Join(out, " ")
}

// under is "version a is a version, and older than b".
func under(a, b string) bool {
	return isVersion(a) && !deps.AtLeast(strings.SplitN(strings.TrimPrefix(a, "v"), "-", 2)[0], b)
}

// isVersion: a is a version, not the short sha or "unknown" an untagged checkout records.
func isVersion(a string) bool { return tagRE.MatchString("v" + strings.TrimPrefix(a, "v")) }

// Run answers the exit status; an error is a refusal to be said as `install: <error>`.
func (u *Upgrade) Run() (int, error) {
	v := u.Env
	path := filepath.Join(u.Brain, recordRel)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		u.noRecord()
		return 1, nil
	}
	var rec installRecord
	if err != nil || json.Unmarshal(data, &rec) != nil || !strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		return 1, fmt.Errorf("upgrade: %s is not a readable install record — nothing was changed", path)
	}
	cur := orElse(rec.Version, "unknown")

	apply := v.Get("FOREMAN_INSTALLED_FROM") != "" || v.Get("FOREMAN_UPGRADE_TARGET") == "1"
	tag, how, url, get := u.Version, "apply", "", "this copy is the target"
	if !apply {
		if u.To != "" {
			if tag = "v" + strings.TrimPrefix(u.To, "v"); !tagRE.MatchString(tag) {
				return 1, fmt.Errorf("--to wants a version like 0.3.0 (got: %s)", u.To)
			}
		} else if tag = u.latest(); tag == "" {
			if !u.DryRun {
				return 1, errors.New("upgrade: cannot find the newest release (offline?) — nothing was changed; --to VERSION names one")
			}
			tag = "(newest release: not reachable now)"
		}
		if u.To == "" && v.Get("FOREMAN_INSTALL_CMD") == "foreman-setup" && v.which("brew") != "" {
			how, get = "brew", "brew upgrade foreman, then the new keg reinstalls"
		} else {
			how = "tarball"
			url = orElse(v.Get("FOREMAN_TARBALL_BASE"), tarballBase) + "/" + tag + ".tar.gz"
			get = "download " + url
		}
	}
	note := ""
	if !under(tag, floorTo) {
		way := u.InstallCmd + " upgrade --brain " + shlexJoin([]string{u.Brain}) + " --to " + viaVersion
		if under(cur, floorFrom) {
			return 1, fmt.Errorf("upgrade: %s was installed by foreman %s, and this release upgrades from %s or newer — nothing was changed. Go through %s first, then upgrade again:\n  %s",
				u.Brain, cur, floorFrom, viaVersion, way)
		}
		if !isVersion(cur) {
			note = fmt.Sprintf("  note       the recorded version %s cannot be compared with %s: if this brain is older, go through %s first:\n             %s\n", cur, floorFrom, viaVersion, way)
		}
	}

	dry := ""
	if u.DryRun {
		dry = " (dry run: nothing is fetched, written or run)"
	}
	fmt.Fprintf(u.Out, "upgrade%s\n  brain      %s\n  recorded   %s\n  target     %s\n", dry, u.Brain, cur, tag)
	fmt.Fprintf(u.Out, "  get it     %s\n", get)
	fmt.Fprint(u.Out, note)
	lines := u.replay(rec)
	fmt.Fprint(u.Out, "  reinstall  with the recorded flags, once per recorded install:\n")
	for _, l := range lines {
		fmt.Fprintf(u.Out, "               install.sh %s\n", shlexJoin(l))
	}
	fmt.Fprintf(u.Out, "  then       install.sh --brain %s --check, and the \"Highlights\" of %s\n", u.Brain, tag)
	if u.DryRun {
		return 0, nil
	}
	switch how {
	case "brew":
		if u.run(v.command("brew", "upgrade", "foreman")) != 0 {
			return 1, errors.New("upgrade: brew upgrade foreman failed — nothing of the brain was changed")
		}
		if v.which("foreman-setup") == "" {
			return 1, errors.New("upgrade: foreman-setup is not on PATH after the brew upgrade")
		}
		c := v.command("foreman-setup", "upgrade", "--brain", u.Brain)
		c.Env = append(c.Env, "FOREMAN_UPGRADE_TARGET=1")
		return u.run(c), nil
	case "tarball":
		return u.tarball(tag, url)
	}
	return u.apply(lines, cur, tag)
}

// run runs a command on the person's terminal and answers its exit status.
func (u *Upgrade) run(c *exec.Cmd) int {
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, u.Out, u.Err
	err := c.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		fmt.Fprintln(u.Err, err)
		return 127
	}
	return proc.ExitStatus(err)
}

func (u *Upgrade) tarball(tag, url string) (int, error) {
	v := u.Env
	if v.which("tar") == "" {
		return 1, errors.New("upgrade: tar is required and was not found on PATH")
	}
	tmp, err := os.MkdirTemp(v.Get("TMPDIR"), "foreman.")
	if err != nil {
		return 1, errors.New("upgrade: cannot create a temporary directory")
	}
	defer os.RemoveAll(tmp)
	// Ctrl-C reaches the whole group and would end this process before the deferred removal
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer func() { signal.Stop(stop); close(stop) }()
	go func() {
		if sig, ok := <-stop; ok {
			os.RemoveAll(tmp)
			os.Exit(128 + int(sig.(syscall.Signal)))
		}
	}()
	archive, src := tmp+"/release.tar.gz", tmp+"/src"
	if u.run(v.command("curl", "-fsSL", "--max-time", "120", url, "-o", archive)) != 0 {
		return 1, fmt.Errorf("upgrade: cannot download %s — nothing was changed", url)
	}
	ok := os.Mkdir(src, 0o777) == nil && v.command("tar", "-xzf", archive, "-C", src, "--strip-components=1").Run() == nil
	for _, f := range []string{"/install.sh", "/core/go.mod"} {
		st, err := os.Stat(src + f)
		ok = ok && err == nil && st.Mode().IsRegular()
	}
	if !ok {
		return 1, fmt.Errorf("upgrade: %s is not a foreman release — nothing was changed", url)
	}
	from := orElse(v.Get("FOREMAN_TARBALL_BASE"), "https://github.com/GenaroSalomone/foreman")
	c := v.command("bash", src+"/install.sh", "upgrade", "--brain", u.Brain)
	c.Env = append(c.Env, "FOREMAN_UPGRADE_TARGET=1", "FOREMAN_VERSION="+tag, "FOREMAN_INSTALLED_FROM="+from)
	return u.run(c), nil
}

// apply: this copy is the release being installed.
func (u *Upgrade) apply(lines [][]string, cur, tag string) (int, error) {
	env := Vars{}
	for k, val := range u.Env {
		if k != "FOREMAN_UPGRADE_TARGET" {
			env[k] = val
		}
	}
	install := func(args []string) int {
		return u.run(env.command("bash", append([]string{u.Src + "/install.sh"}, args...)...))
	}
	for _, l := range lines {
		if install(l) != 0 {
			return 1, fmt.Errorf("upgrade: the reinstall failed (above). %s may be half updated: run upgrade again, or go back with --to %s", u.Brain, cur)
		}
	}
	fmt.Fprint(u.Out, "\ncheck\n")
	rc := install([]string{"--brain", u.Brain, "--check"})
	fmt.Fprintf(u.Out, "\nupgraded %s -> %s\n", cur, tag)
	if note := highlights(u.Src + "/docs/RELEASE-NOTES.md"); note != "" {
		fmt.Fprintf(u.Out, "\nHighlights (%s)\n%s\n", tag, note)
	} else {
		fmt.Fprintf(u.Out, "\n%s has no \"Highlights\" section in its RELEASE-NOTES.md; the full notes are in docs/RELEASE-NOTES.md and CHANGELOG.md\n", tag)
	}
	if rc != 0 {
		fmt.Fprint(u.Err, "\nupgrade: installed, but --check found something to fix (above)\n")
	}
	return rc, nil
}

func highlights(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	m := regexp.MustCompile(`(?ms)^## Highlights[ \t]*\n(.*?)(^## |\z)`).FindSubmatch(data)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

func (u *Upgrade) latest() string {
	url := orElse(u.Env.Get("FOREMAN_LATEST_URL"), latestURL)
	var release struct {
		Tag string `json:"tag_name"`
	}
	if json.Unmarshal([]byte(u.Env.out("curl", "-fsSL", "--max-time", "15", url)), &release) != nil || !tagRE.MatchString(release.Tag) {
		return ""
	}
	return release.Tag
}

func (u *Upgrade) noRecord() {
	fmt.Fprintf(u.Err, "upgrade: %s has no install record (%s): it was installed before `upgrade` existed, or by hand.\n", u.Brain, recordRel)
	fmt.Fprint(u.Err, "Install once more with the flags you used. That run writes the record, and upgrades are one command from then on:\n")
	lanes := lanesWithCheckout(filepath.Join(u.Brain, "projects.json"))
	for _, l := range lanes {
		fmt.Fprintf(u.Err, "  %s --brain %s --lane %s --repo %s\n", u.InstallCmd, u.Brain, l[0], l[1])
	}
	if len(lanes) > 0 {
		fmt.Fprint(u.Err, "(a lane that exists keeps its rules; add --with-judgment-day or --bin-dir DIR if you used them)\n")
		return
	}
	fmt.Fprintf(u.Err, "  %s --brain %s --lane <name> --repo <path>   (plus --with-judgment-day or --bin-dir DIR if you used them)\n", u.InstallCmd, u.Brain)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
