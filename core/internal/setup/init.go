package setup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hwcore/internal/claudecfg"
	"hwcore/internal/deps"
	"hwcore/internal/engramhealth"
	"hwcore/internal/jsonval"
)

const sampleTask = "hello"

type initRun struct {
	env              Vars
	src              string
	out, err         io.Writer
	brain, lane, bin string
	repo             string
	yes, dry, rp     bool
	tty              *terminal
	changes          int
	yours            []string
}

func (in *initRun) say(f string, a ...any)   { fmt.Fprintf(in.out, "  "+f+"\n", a...) }
func (in *initRun) ok(f string, a ...any)    { in.say("ok    "+f, a...) }
func (in *initRun) warn(f string, a ...any)  { in.say("WARN  "+f, a...) }
func (in *initRun) would(f string, a ...any) { in.say("would "+f, a...) }
func (in *initRun) chg(f string, a ...any)   { in.say("+     "+f, a...); in.changes++ }
func (in *initRun) stage(n int, title string) {
	fmt.Fprintf(in.out, "\n[%d/7] %s\n", n, title)
}

// confirm: --yes answers it, and no terminal is a no.
func (in *initRun) confirm(q string) bool { return in.yes || in.tty.confirm(q) }

// runInit is `install.sh init`: from a fresh install to a first dry-run dispatch. It exits 0 when that dispatch succeeds,
// 1 when something is missing, refused or failed.
func runInit(a Args, env Vars, src string, out, errw io.Writer) int {
	in := &initRun{env: env, src: src, out: out, err: errw, lane: orElse(a.Lane, "demo"), yes: a.Yes, dry: a.DryRun, rp: a.Plugins}
	in.brain = env.abs(orElse(a.Brain, env.Get("HOME")+"/brain"))
	in.bin = env.abs(orElse(a.BinDir, env.Get("HOME")+"/.local/bin"))
	if a.Repo != "" {
		in.repo = env.abs(a.Repo)
	}
	in.tty = openTerminal(errw)
	if err := in.steps(installCmd(env) + " init"); err != nil {
		fmt.Fprintf(errw, "\ninit: %v\n", err)
		return 1
	}
	return 0
}

func (in *initRun) steps(cmd string) error {
	env := in.env
	if within(in.src, in.brain) {
		return fmt.Errorf("--brain %s is (or contains) the checkout init runs from — choose another directory", in.brain)
	}
	if in.dry {
		fmt.Fprintln(in.out, "foreman-setup init — dry run: the plan, nothing is changed")
	} else {
		fmt.Fprintf(in.out, "foreman-setup init — brain %s, lane %s\n", in.brain, in.lane)
	}
	cfg := env.Get("CLAUDE_CONFIG_DIR")

	in.stage(1, "prerequisites (a missing one is named with its command; Homebrew's are installed only if you say yes)")
	report := func() (*Report, error) {
		r := &Report{o: Options{Env: env, Src: in.src, Check: true, OS: osName()}, w: in.out}
		return r, r.tools()
	}
	missing := func(r *Report) (n int, brewable bool) {
		for _, c := range r.Checks {
			if c.State == Missing && c.Order == FixTool {
				n++
				brewable = brewable || c.Name != "git" && c.Name != "python3"
			}
		}
		return
	}
	r, err := report()
	if err != nil {
		return err
	}
	if n, brewable := missing(r); n > 0 && brewable && env.which("brew") != "" && !in.dry &&
		in.confirm("install what Homebrew carries, one `brew install` each, printed before it runs ("+installCmd(env)+" --with-recommended)?") {
		Recommended(env, osName(), false, in.out)
		fmt.Fprint(in.out, "\n  prerequisites, again:\n")
		if r, err = report(); err != nil {
			return err
		}
	}
	if deps.GitIdentityMissing(func(a ...string) string { return env.out("git", a...) }) {
		in.yours = append(in.yours, "git identity: "+deps.GitIdentityFix)
	}
	if n, brewable := missing(r); n > 0 {
		if brewable && env.which("brew") != "" {
			fmt.Fprintf(in.out, "\n  Homebrew can install what it carries; then init again, in one line you can copy:\n    %s --with-recommended && %s\n", installCmd(env), cmd)
		}
		return fmt.Errorf("%d prerequisite(s) missing — nothing was written. Install them (commands above) and run `%s` again.", n, cmd)
	}

	in.stage(2, "the Claude account (the welcome, login and warning are yours: init names them, never answers them)")
	claude := env.which("claude") != ""
	if !claude {
		in.say("NOTE  Claude Code is not installed: nothing to finish here (it is only needed for the brainer)")
	} else {
		r.account()
		if len(r.firstRun()) > 0 {
			in.yours = append(in.yours, "Claude Code's first run, in a terminal: "+claudecfg.FirstRunCommand(cfg)+"   (finish the welcome and login, accept the warning, /exit)")
		}
	}

	in.stage(3, "herdr's Claude integration (needed) and engram (recommended)")
	if err := in.integrations(claude, cfg, cmd); err != nil {
		return err
	}
	in.memory(r.found("engram").Fix, claude, cfg)

	in.stage(4, "the brain and lane "+in.lane)
	existing := ""
	for _, l := range lanesWithCheckout(in.brain + "/projects.json") {
		if l[0] == in.lane {
			existing = l[1]
		}
	}
	if err := in.repository(existing); err != nil {
		return err
	}
	if err := in.brainAndLane(existing); err != nil {
		return err
	}

	in.stage(5, "a sample brief")
	brief := in.brain + "/" + in.lane + "/briefs/" + sampleTask + ".md"
	if err := in.sample(brief); err != nil {
		return err
	}

	in.stage(6, "a dry-run dispatch of the sample brief")
	if in.dry {
		in.would("run: hw %s %s --brief %s --dry-run", in.lane, sampleTask, brief)
	} else if err := in.dispatch(brief); err != nil {
		return err
	}

	in.stage(7, "what is left")
	p := &Report{o: Options{Env: env, Check: true, BinDir: in.bin}, w: io.Discard}
	p.path()
	pathFix := p.found("PATH").Fix
	if pathFix == "" {
		in.ok("%s is on your PATH", in.bin)
	} else {
		in.warn("%s is not on your PATH — brain and hw will not be found until it is", in.bin)
		in.yours = append(in.yours, "PATH: add it to your shell profile, open a new terminal, then restart herdr so its panes inherit it:   "+pathFix)
	}
	for _, y := range in.yours {
		in.say("yours: %s", y)
	}
	if len(in.yours) == 0 {
		in.ok("nothing of yours is pending")
	}
	switch {
	case in.dry:
		fmt.Fprintf(in.out, "\ninit: dry run — nothing was changed. Run `%s` to do it.\n", cmd)
	case in.changes == 0:
		fmt.Fprint(in.out, "\ninit: nothing to change — everything was already in place.\n")
	default:
		fmt.Fprintf(in.out, "\ninit: done — %d change(s).\n", in.changes)
	}
	fmt.Fprintf(in.out, "Next: brain %s   # opens the brainer; there, hw %s %s --brief %s\n", in.lane, in.lane, sampleTask, brief)
	return nil
}

func (in *initRun) integrations(claude bool, cfg, cmd string) error {
	env := in.env
	const fix = herdrClaudeFix
	switch {
	case !claude:
		in.say("NOTE  Claude Code is not installed: herdr's claude integration is not needed")
	case env.herdrClaudeCurrent():
		in.ok("herdr's claude integration")
	case in.dry:
		in.would("run: %s   (asks first; --yes answers it)", fix)
	case in.confirm("install herdr's Claude integration (" + fix + ")?"):
		if err := os.MkdirAll(env.claudeDir(), 0o777); err != nil {
			return err
		}
		if !env.runs("herdr", "integration", "install", "claude") {
			return fmt.Errorf("stopped before writing the brain: %s failed — run it yourself to see why, then run `%s` again", fix, cmd)
		}
		in.chg("%s", fix)
	default:
		return fmt.Errorf("stopped before writing the brain: herdr's Claude integration is missing and install.sh needs it — run: %s   (or let init: `%s --yes`)", fix, cmd)
	}
	return nil
}

func (in *initRun) memory(how string, claude bool, cfg string) {
	env := in.env
	const wire = "engram setup claude-code   (answer y to its allowlist question)"
	if env.which("engram") == "" {
		in.warn("engram not found — recommended: without it nothing is saved between sessions (%s), then engram setup claude-code", how)
		return
	}
	r := &Report{o: Options{Env: env}, w: io.Discard}
	r.memory()
	switch {
	case !claude:
		in.say("NOTE  Claude Code is not installed: engram is not wired into it")
	case r.found("engram wired").State == OK:
		in.ok("engram is wired into Claude Code")
	case in.dry:
		in.would("run: engram setup claude-code   (asks first; answers its allowlist question y)")
	case in.confirm("wire engram into Claude Code (engram setup claude-code; its allowlist question is answered y)?"):
		c := env.command("engram", "setup", "claude-code")
		c.Stdin = strings.NewReader("y\n")
		if c.Run() == nil {
			in.chg("engram setup claude-code")
		} else {
			in.warn("engram setup claude-code failed — run it yourself to see why")
			in.yours = append(in.yours, wire)
		}
	default:
		in.say("PENDING engram is installed but Claude Code has no engram server, so reports never reach memory")
		in.yours = append(in.yours, wire)
	}
	url := orElse(env.Get("HW_ENGRAM_URL"), "http://127.0.0.1:"+orElse(env.Get("ENGRAM_PORT"), "7437"))
	var health struct{ Status, Version string }
	if res := engramhealth.Get(url+"/health", 2*time.Second); res.OK && json.Unmarshal([]byte(res.Body), &health) == nil && health.Status == "ok" {
		in.ok("engram serve answers at %s (version %s)", url, orElse(health.Version, "?"))
		return
	}
	in.warn("engram serve does not answer at %s — memory is not saved until it runs (init never starts it): engram serve", url)
	in.yours = append(in.yours, "engram serve   (in its own terminal; init does not start it)")
}

// repository settles the lane's repo, making the toy one for the demo lane.
func (in *initRun) repository(existing string) error {
	env, toy := in.env, false
	switch {
	case in.repo != "":
	case existing != "":
		in.repo = existing
	case in.lane == "demo":
		in.repo, toy = jsonval.PyRealpath(env.Get("HOME")+"/code/toy"), true
	default:
		return fmt.Errorf("lane '%s' needs --repo PATH: the repository it plans for (only the demo lane gets a toy one)", in.lane)
	}
	if within(in.repo, in.brain) {
		return fmt.Errorf("the repository %s cannot live inside the brain", in.repo)
	}
	if !toy {
		return nil
	}
	if env.runs("git", "-C", in.repo, "rev-parse", "--git-dir") {
		in.ok("toy repository %s", in.repo)
		return nil
	}
	if ents, err := os.ReadDir(in.repo); err == nil && len(ents) > 0 {
		return fmt.Errorf("%s exists, is not empty and is not a git repository — pass --repo for the repository you mean", in.repo)
	}
	if in.dry {
		in.would("create the toy repository %s (a one-line README, one commit)", in.repo)
		return nil
	}
	failed := fmt.Errorf("could not create the toy repository %s", in.repo)
	if os.MkdirAll(in.repo, 0o777) != nil || !env.runs("git", "init", "-q", "-b", "main", in.repo) ||
		os.WriteFile(in.repo+"/README.md", []byte("toy: a throwaway repository for trying foreman.\n"), 0o666) != nil ||
		!env.runs("git", "-C", in.repo, "add", "README.md") ||
		!env.runs("git", "-C", in.repo, "-c", "user.name=foreman", "-c", "user.email=foreman@localhost", "commit", "-q", "-m", "init") {
		return failed
	}
	in.chg("toy repository %s", in.repo)
	return nil
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

// brainAndLane runs the install itself, its output kept: what changed is what it says it wrote.
func (in *initRun) brainAndLane(existing string) error {
	env := in.env
	args := []string{"--brain", in.brain, "--lane", in.lane, "--repo", in.repo, "--bin-dir", in.bin}
	if in.rp {
		args = append(args, "--with-review-plugins") // MUTATION-ANCHOR: 979-I05
	}
	// an existing lane keeps its row; a new one is answered here, so the install asks nothing
	if existing == "" {
		pj, _ := readDoc(in.brain + "/projects.json")
		args = append(args, "--operator", orElse(jstr(pj, "operator"), "the operator"), "--min-model", "none", "--requested-by", "none")
	}
	value, src, err := claudecfg.Permissions("", env.Get)
	if err != nil {
		return err
	}
	if in.dry {
		if existing != "" && jsonval.PyIsFile(in.brain+"/"+marker) {
			in.ok("brain %s has lane %s → %s (install.sh would refresh the mechanism and change nothing else)", in.brain, in.lane, existing)
		} else {
			in.would("run: install.sh %s", shlexJoin(args))
		}
		return nil
	}
	var log bytes.Buffer
	if rc := Main(args, env, &log, &log); rc != 0 {
		in.quote(log.String())
		return fmt.Errorf("install.sh failed (exit %d) — the output above says why.", rc)
	}
	in.say("permissions: %s (%s) — change with: hw --permissions ask|skip", value, src)
	if !strings.Contains(log.String(), "\n  +     ") {
		in.ok("brain %s and lane %s → %s were already in place: nothing changed", in.brain, in.lane, in.repo)
	} else {
		in.chg("brain %s, lane %s → %s (links in %s)", in.brain, in.lane, in.repo, in.bin)
	}
	return nil
}

// quote prints what a failed child said, indented and without colour.
func (in *initRun) quote(s string) {
	for _, l := range strings.Split(strings.TrimRight(ansi.ReplaceAllString(s, ""), "\n"), "\n") {
		fmt.Fprintln(in.out, "        "+l)
	}
}

// sample copies the sample brief, never over a file that is there.
func (in *initRun) sample(brief string) error {
	var template []byte
	for _, t := range []string{"/docs/examples/demo/briefs/hello.md", "/setup/export/overlay/docs/examples/demo/briefs/hello.md"} {
		if b, err := os.ReadFile(in.src + t); err == nil {
			template = b
			break
		}
	}
	switch {
	case template == nil:
		return fmt.Errorf("the sample brief (docs/examples/demo/briefs/hello.md) is not in %s", in.src)
	case exists(brief):
		in.ok("%s (left as it is)", brief) // MUTATION-ANCHOR: 824-M02
	case in.dry:
		in.would("copy the sample brief to %s", brief)
	default:
		if _, err := write(brief, template, false); err != nil {
			return fmt.Errorf("could not write %s", brief)
		}
		in.chg("%s", brief)
	}
	return nil
}

// dispatch is the proof. --no-report: a dry run builds nothing, and this terminal is not the lane's brainer.
func (in *initRun) dispatch(brief string) error {
	env := Vars{}
	for k, v := range in.env {
		env[k] = v
	}
	env["PATH"] = in.bin + ":" + env["PATH"]
	c := env.command(filepath.Join(in.bin, "hw"), in.lane, sampleTask, "--brief", brief, "--dry-run", "--no-report")
	c.Path, c.Err = filepath.Join(in.bin, "hw"), nil
	c.Dir = in.brain + "/" + in.lane
	raw, err := c.CombinedOutput()
	out := ansi.ReplaceAllString(string(raw), "")
	if err != nil || !strings.Contains(out, "dry run — nothing created") {
		in.quote(out)
		return fmt.Errorf("the dry-run dispatch failed (%v) — the output above says why.", err)
	}
	keep := regexp.MustCompile(`^  dispatch |^    (agent|worktree|base|brief|verify) `)
	for _, l := range strings.Split(out, "\n") {
		if keep.MatchString(l) {
			fmt.Fprintln(in.out, "  "+l)
		}
	}
	in.ok("dry run: hw %s %s", in.lane, sampleTask)
	return nil
}
