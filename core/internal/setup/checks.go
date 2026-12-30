// Package setup is the installer. checks.go is its one list of what a machine needs: Inspect evaluates it in the
// order the fixes must be done, prints it as install.sh --check did, and keeps the results for the closing.
package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"hwcore/internal/claudecfg"
	"hwcore/internal/deps"
	"hwcore/internal/jsonval"
)

// Vars is the environment the installer runs under, and hands to every program it asks.
type Vars map[string]string

// OSVars is this process's environment.
func OSVars() Vars {
	v := Vars{}
	for _, kv := range os.Environ() {
		if k, val, ok := strings.Cut(kv, "="); ok {
			v[k] = val
		}
	}
	return v
}

func (v Vars) Get(k string) string { return v[k] }

// which is `type -P`.
func (v Vars) which(name string) string { return deps.LookPath(v.Get, name) }

// command runs a program found on v's PATH with v as its environment.
func (v Vars) command(name string, args ...string) *exec.Cmd {
	bin := v.which(name)
	if bin == "" { // never exec.Command's own lookup: it would search this process's PATH, not v's
		bin = "/nonexistent/" + name
	}
	c := exec.Command(bin, args...)
	c.Env = v.environ()
	return c
}

func (v Vars) environ() (env []string) {
	for k, val := range v {
		env = append(env, k+"="+val)
	}
	return env
}

func (v Vars) out(name string, args ...string) string {
	b, _ := v.command(name, args...).Output()
	return string(b)
}

func (v Vars) runs(name string, args ...string) bool { return v.command(name, args...).Run() == nil }

// required is what every run needs; --check and --with-recommended read this one table. brew "" is not Homebrew's.
var required = []struct{ name, brew, why, url string }{
	{"git", "", "worktrees and branches", ""},
	{"python3", "", "the guards and the JSON merges", ""},
	{"herdr", "herdr", "every brainer and executor is a herdr pane", "https://herdr.dev"},
}

// installHint is how a required tool is got by hand.
func installHint(name, url string, linux bool) string {
	switch {
	case url != "":
		return url
	case linux:
		return "apt install " + name
	}
	return "xcode-select --install"
}

// agentCLIs are the supported agents: ONE of them is enough.
var agentCLIs = []string{"claude", "pi", "agy"}

// State is what a check found.
type State int

const (
	Note State = iota // said, nothing to do
	OK
	Missing // stops a real run
	Warn
	Pending // the person's to do
)

// The kinds of fix, in the order the closing names them; the steps the options add are the closing's own.
const (
	FixTool = iota + 1
	FixFirstRun
	FixIntegration
	FixEngram // not installed: installed, then wired
	FixWire   // installed, not wired into Claude Code
	FixPath
)

// Check is one line of the list: Text is printed as it is; Fix is the step the closing names, of kind Order.
type Check struct {
	Name  string
	State State
	Text  string
	Fix   string
	Order int
}

// Options is what one run of the list is told. The optional parts that are not this file's (hw-core, Judgment Day,
// the review plugins) arrive as their own lines.
type Options struct {
	Env        Vars
	Src        string   // the tree being installed
	BrainDir   string   // --brain as typed, for the commands the person copies
	Brain      string   // the same, resolved
	BinDir     string   // --bin-dir, else ~/.local/bin
	InstallCmd string   // how the person runs the installer again
	Args       []string // the arguments of this run, for the replay step
	Lane       string
	WithJD     bool
	WithRec    bool
	Check      bool
	OS         string // `uname -s`; "" is this one
	Permission string // --permissions

	Core    []Check // the hw-core line(s), after the tool floors
	JDState string  // off | partial | …

	BeforeAccount     func()        // after the prerequisites: where a new lane is asked about
	ChoosePermissions func() string // set when a person can be asked; "" answers skip

	versionProbeBound time.Duration
}

// Report is the evaluated list.
type Report struct {
	o          Options
	w          io.Writer
	Checks     []Check
	Missing    bool
	Permission string // the choice to write, "" when nobody made one
}

func (r *Report) add(c Check) {
	r.Checks = append(r.Checks, c)
	if c.State == Missing {
		r.Missing = true
	}
	fmt.Fprintln(r.w, c.Text)
}

func (r *Report) ok(name, format string, a ...any) {
	r.add(Check{Name: name, State: OK, Text: "  ok    " + fmt.Sprintf(format, a...)})
}

func (r *Report) say(name string, s State, format string, a ...any) {
	r.add(Check{Name: name, State: s, Text: "  " + fmt.Sprintf(format, a...)})
}

// found is the check of that name, or the zero one.
func (r *Report) found(name string) Check {
	for _, c := range r.Checks {
		if c.Name == name {
			return c
		}
	}
	return Check{}
}

// firstRun is what is left of Claude Code's first run, login first.
func (r *Report) firstRun() (out []string) {
	for _, name := range []string{"login", "onboarding", "bypass"} {
		if r.found(name).State == Pending {
			out = append(out, name)
		}
	}
	return out
}

func (r *Report) head(title string) { fmt.Fprintln(r.w, title) }

func (r *Report) missing(name, fix, format string, a ...any) {
	r.add(Check{Name: name, State: Missing, Text: "  MISSING " + fmt.Sprintf(format, a...), Fix: fix, Order: FixTool})
}

// unames is uname -s by GOOS.
var unames = map[string]string{"darwin": "Darwin", "linux": "Linux"}

const herdrClaudeFix = "herdr integration install claude"

var herdrClaude = regexp.MustCompile(`(?m)^claude: current`)

func (v Vars) herdrClaudeCurrent() bool {
	return herdrClaude.MatchString(v.out("herdr", "integration", "status"))
}

// Inspect evaluates the list and prints it. An error is a stop: the run goes no further.
func Inspect(o Options, w io.Writer) (*Report, error) {
	if o.OS == "" {
		o.OS = osName()
	}
	r := &Report{o: o, w: w}
	if err := r.tools(); err != nil {
		return r, err
	}
	if o.BeforeAccount != nil {
		o.BeforeAccount()
	}
	r.account()
	if err := r.permissions(); err != nil {
		return r, err
	}
	r.memory()
	r.path()
	return r, nil
}

func (r *Report) tools() error {
	v := r.o.Env
	r.head("prerequisites")
	linux := r.o.OS == "Linux"
	// git and python3 must RUN: without Apple's Command Line Tools they are shims that exit 1.
	need := func(name, why, how string) bool {
		if v.which(name) != "" && (name != "git" && name != "python3" || v.runs(name, "--version")) {
			r.ok(name, "%s", name)
			return true
		}
		r.missing(name, how, "%s — %s. Install: %s", name, why, how)
		return false
	}
	ran := map[string]bool{}
	for _, t := range required {
		ran[t.name] = need(t.name, t.why, installHint(t.name, t.url, linux))
		if t.name == "git" && r.o.Check && ran["git"] && deps.GitIdentityMissing(func(a ...string) string { return v.out("git", a...) }) {
			r.add(Check{Name: "git identity", State: Warn, Text: "  WARN  " + deps.GitIdentityWarning, Fix: "git identity: " + deps.GitIdentityFix, Order: FixTool})
		}
	}
	// The agent is a choice among the supported ones, not a dependency: MISSING only when none is on PATH.
	var agents []string
	for _, a := range agentCLIs {
		if v.which(a) != "" {
			r.ok(a, "%s", a)
			agents = append(agents, a)
		}
	}
	if len(agents) == 0 {
		r.missing("agent", "a supported agent: https://claude.com/claude-code (or pi, agy)",
			"a supported agent — executors run on Claude Code (claude), pi or the Antigravity CLI (agy); install at least one. Install: https://claude.com/claude-code")
	}
	for _, name := range []string{"herdr", "claude"} {
		if err := r.floor(name, false, ""); err != nil {
			return err
		}
	}
	if v.which("claude") == "" && len(agents) > 0 {
		r.say("claude", Note, "NOTE  claude not found — the brainer (brain) runs on Claude Code today; executors run on: %s", strings.Join(agents, " "))
	}
	if err := r.floor("agy", true, " (optional: only --agent antigravity runs it)"); err != nil {
		return err
	}
	for _, c := range r.o.Core {
		r.add(c)
	}
	if !ran["python3"] {
		return errors.New("python3 is required to continue and does not run here (macOS: xcode-select --install; Linux: apt install python3)")
	}
	switch r.o.OS {
	case "Darwin":
		r.ok("os", "macOS")
	case "Linux":
		r.ok("os", "Linux (tested in a container; no macOS Keychain — see docs/KNOWN-LIMITATIONS.md)")
	default:
		r.say("os", Warn, "WARN  %s is not supported — macOS and Linux only", r.o.OS)
	}
	if v.which("herdr") != "" && v.which("claude") != "" { // only Claude Code is read through herdr's integration
		if v.herdrClaudeCurrent() {
			r.ok("herdr integration", "herdr's claude integration")
		} else {
			const fix = herdrClaudeFix
			r.add(Check{Name: "herdr integration", State: Missing, Fix: fix, Order: FixIntegration,
				Text: "  MISSING herdr's claude integration — hw reads an agent's state through it. Install: " + fix})
		}
	}
	engramFix := "brew install gentleman-programming/tap/engram"
	if linux {
		engramFix = "see https://github.com/Gentleman-Programming/engram/blob/main/docs/INSTALLATION.md"
	}
	for _, soft := range []struct {
		name, why, fix string
		order          int
	}{
		{"engram", "optional: persistent memory for brainers and executors (brew install gentleman-programming/tap/engram)", engramFix, FixEngram},
		{"fzf", "optional: only hw's interactive pickers use it (brew install fzf)", "", 0},
		{"rg", "optional: the shipped rules suggest it (brew install ripgrep)", "", 0},
	} {
		if v.which(soft.name) != "" {
			r.ok(soft.name, "%s", soft.name)
			continue
		}
		r.add(Check{Name: soft.name, State: Warn, Text: "  WARN  " + soft.name + " not found — " + soft.why, Fix: soft.fix, Order: soft.order})
	}
	if err := r.floor("engram", false, ""); err != nil {
		return err
	}
	if r.Missing {
		if !r.o.Check {
			return errors.New("install the missing prerequisites above and run this again; nothing was written")
		}
		r.say("stop", Note, "a real run would stop here — the rest is still checked, so every fix is named in one pass")
	}
	return nil
}

// floor compares a tool that is there with lib/hw/deps.conf. An optional one below it is a WARN, never a stop; a
// version that cannot be read is a WARN too.
func (r *Report) floor(name string, optional bool, why string) error {
	v := r.o.Env
	conf := orElse(v.Get("HW_DEPS_CONF"), filepath.Join(r.o.Src, "lib", "hw", "deps.conf"))
	row, found := deps.Find(deps.Rows(conf), name)
	if !found {
		return fmt.Errorf("lib/hw/deps.conf has no row for %s", name)
	}
	getenv := func(k string) string {
		if k == "DEPS_NO_CACHE" { // --check writes nothing
			return "1"
		}
		return v.Get(k)
	}
	state, ver := deps.StatusWithin(r.o.versionProbeBound, getenv, row, v.environ()...)
	row = deps.UpdateFor(getenv, row)
	switch {
	case state == "ok":
		r.ok(name+" floor", "%s %s (>= %s)", name, ver, row.Min)
	case state == "absent":
	case state == "unknown":
		r.say(name+" floor", Warn, "WARN  %s — its floor is %s", deps.Message(row, state, ver), row.Min)
	case optional:
		r.say(name+" floor", Warn, "WARN  %s%s; the install goes on", deps.Message(row, state, ver), why)
	default:
		fix := row.Update
		if strings.HasPrefix(fix, "http") {
			fix = name + " >= " + row.Min + ": " + fix
		}
		r.missing(name+" floor", fix, "%s >= %s — found %s%s. Install: %s", name, row.Min, ver, why, row.Update)
	}
	return nil
}

func (r *Report) configDir() string { return r.o.Env.Get("CLAUDE_CONFIG_DIR") }

// account names Claude Code's once-per-account screens. They are the person's: nothing here answers them.
func (r *Report) account() {
	v := r.o.Env
	if v.which("claude") == "" {
		return
	}
	r.head("\nfirst run of Claude Code in this account (yours to do)")
	dir := r.configDir()
	pending := claudecfg.FirstRunPending(dir, v.Get("HOME"))
	var status struct{ LoggedIn *bool }
	_ = json.Unmarshal([]byte(v.out("claude", "auth", "status", "--json")), &status)
	if status.LoggedIn != nil && !*status.LoggedIn {
		pending = append([]string{"login"}, pending...)
	}
	has := func(step string) bool { return slices.Contains(pending, step) }
	steps := []struct{ name, done, todo string }{
		{"onboarding", "welcome completed", "the welcome (theme, then login) was never completed — `claude auth login` alone does not complete it, and the first interactive claude would show it again"},
		{"login", "logged in", "not logged in"},
		{"bypass", "Bypass Permissions warning accepted", "the Bypass Permissions warning was never accepted — every brainer and executor starts in that mode"},
	}
	for _, s := range steps {
		if !has(s.name) && (s.name != "login" || status.LoggedIn != nil) { // an unreadable answer is not "logged in"
			r.ok(s.name, "%s", s.done)
		}
	}
	for _, s := range steps {
		if has(s.name) {
			r.say(s.name, Pending, "PENDING %s", s.todo)
		}
	}
	if len(pending) > 0 {
		cmd := claudecfg.FirstRunCommand(dir)
		r.add(Check{Name: "first run", State: Pending, Fix: cmd, Order: FixFirstRun,
			Text: "    do it once, in a terminal: " + cmd + "   — finish the welcome and login, accept the warning, /exit"})
	}
}

func (r *Report) permissions() error {
	v, o := r.o.Env, r.o
	r.head("\npermissions (hw and brain launch agents with prompts skipped, or asked)")
	opt := o.Permission
	value, src, err := claudecfg.Permissions(opt, v.Get)
	if err != nil {
		return err
	}
	_, serr := os.Stat(claudecfg.PermissionsFile(v.Get))
	if opt == "" && serr != nil && v.Get("HW_PERMISSIONS") == "" && !o.Check && o.ChoosePermissions != nil {
		r.say("permissions", Note, "skip (recommended): Claude Code runs with --dangerously-skip-permissions, so executors")
		r.say("permissions", Note, "never stop on a prompt. ask: that flag is left off, and an executor's permission prompts are REFUSED, since nobody is at its pane.")
		if opt = o.ChoosePermissions(); opt == "" {
			opt = "skip"
		}
		if value, src, err = claudecfg.Permissions(opt, v.Get); err != nil {
			return err
		}
	}
	r.Permission = opt
	if o.Check {
		r.say("permissions", Note, "permissions: %s (%s) — --check writes nothing", value, src)
	} else if opt == "" {
		r.say("permissions", Note, "permissions: %s (%s) — change with install.sh --permissions ask|skip, or hw --permissions ask|skip", value, src)
	}
	return nil
}

// memory: engram is declared, not installed; wiring it into Claude Code is engram's own command.
func (r *Report) memory() {
	v := r.o.Env
	dir, home := r.configDir(), v.Get("HOME")
	if v.which("engram") != "" {
		servers := jsonval.PyDict(claudecfg.LoadDict(claudecfg.AccountJSON(dir, home))["mcpServers"])
		plugins := jsonval.PyDict(claudecfg.LoadDict(claudecfg.Settings(dir, home))["enabledPlugins"])
		_, wired := servers["engram"]
		for k, on := range plugins {
			if name, _, _ := strings.Cut(k, "@"); name == "engram" && on == true {
				wired = true
			}
		}
		if wired {
			r.ok("engram wired", "engram is wired into Claude Code")
		} else {
			r.add(Check{Name: "engram wired", State: Pending, Fix: "engram setup claude-code", Order: FixWire,
				Text: "  PENDING engram is installed but Claude Code has no engram server, so reports never reach memory — run: engram setup claude-code"})
		}
	}
	// --check only: a real run registers it, and says so
	if r.o.Check && v.which("agy") != "" {
		cfg := orElse(v.Get("AGY_CONFIG_DIR"), home+"/.gemini/config")
		e := jsonval.PyDict(jsonval.PyDict(claudecfg.LoadDict(cfg + "/mcp_config.json")["mcpServers"])["engram"])
		if cmd, _ := e["command"].(string); strings.HasSuffix(cmd, "/bin/engram-label-proxy") {
			r.ok("agy engram", "engram is wired into the Antigravity CLI (foreman's label proxy)")
		} else {
			r.say("agy engram", Pending, "PENDING agy has no engram server through foreman's label proxy, so --agent antigravity refuses to launch — a real run of this installer registers it")
		}
	}
}

func (r *Report) path() {
	if !r.o.Check {
		return
	}
	bin := r.o.Env.abs(r.o.BinDir)
	for _, e := range strings.Split(r.o.Env.Get("PATH"), ":") {
		if e != "" && r.o.Env.abs(e) == bin {
			r.ok("PATH", "%s is on your PATH", bin)
			return
		}
	}
	p := bin
	if home := r.o.Env.abs(r.o.Env.Get("HOME")); strings.HasPrefix(p, home+"/") {
		p = "$HOME/" + p[len(home)+1:]
	}
	r.add(Check{Name: "PATH", State: Warn, Fix: `export PATH="` + p + `:$PATH"`, Order: FixPath,
		Text: "  WARN  " + bin + " is not on your PATH — brain and hw will not be found until it is"})
}
