package setup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"hwcore/internal/claudecfg"
	"hwcore/internal/jsonval"
	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

// run is one invocation: its arguments, what it found, and what it planned before the first write.
type run struct {
	a        Args
	env      Vars
	argv     []string
	out, err io.Writer
	tty      *terminal // set when a person can be asked

	o        Brain
	own      bool // --brain is the checkout this runs from: only the person's files are written
	report   *Report
	jd       *JD
	links    []Link
	warnings []error
	hooks    []*Edit // the main account first
	agy      *Edit
}

// Main is `hw-core setup`: arguments, plan, apply. install.sh sets HW_SETUP_SRC (the tree being installed),
// HW_SETUP_STAGED (the directory holding this machine's <os>-<arch>/hw-core) and HW_SETUP_CORE (how it got it).
func Main(argv []string, env Vars, out, errw io.Writer) int {
	die := func(err error) int {
		if errors.As(err, new(usageError)) {
			fmt.Fprint(errw, usageText)
		}
		fmt.Fprintf(errw, "install: %v\n", err)
		return 1
	}
	if env.Get("HW_SETUP_SRC") == "" {
		return die(errors.New("HW_SETUP_SRC names no checkout to install from"))
	}
	src := jsonval.PyRealpath(env.Get("HW_SETUP_SRC"))
	a, err := ParseArgs(argv)
	if err != nil {
		return die(err)
	}
	r := &run{a: a, env: env, argv: argv, out: out, err: errw}
	if a.Help {
		fmt.Fprint(out, usageText)
		return 0
	}
	if a.Init {
		return runInit(a, env, src, out, errw)
	}
	version, commit := sourceVersion(env, src)
	if a.Version {
		fmt.Fprintf(out, "install.sh %s\n", version)
		return 0
	}
	if f, ok := out.(*os.File); ok && !a.Check && proc.IsTerminal(f) {
		r.tty = openTerminal(errw)
	}
	if a.Upgrade {
		u := &Upgrade{Env: env, Src: src, Brain: env.abs(a.Brain), InstallCmd: installCmd(env), Version: version, To: a.To, DryRun: a.DryRun, Out: out, Err: errw}
		rc, err := u.Run()
		if err != nil {
			return die(err)
		}
		return rc
	}
	if a.Recommended {
		ok := Recommended(env, osName(), a.Check, out)
		if a.Brain == "" {
			if !ok {
				return 1
			}
			return 0
		}
		fmt.Fprintln(out)
	}
	r.o = Brain{
		Source: src, Brain: env.abs(a.Brain), Lane: a.Lane, Base: a.Base, Operator: a.Operator, MinModel: a.MinModel,
		RequestedBy: a.ReqBy, JudgmentDay: a.JD, ReviewPlugins: a.Plugins, Version: version, Commit: commit,
		InstalledFrom: env.Get("FOREMAN_INSTALLED_FROM"), Staged: env.Get("HW_SETUP_STAGED"),
	}
	if a.Repo != "" {
		r.o.Repo = env.abs(a.Repo)
	}
	binDir := orElse(a.BinDir, env.Get("HOME")+"/.local/bin")
	if a.BinDir != "" {
		r.o.BinDir = env.abs(a.BinDir)
	}
	r.own = r.o.Brain == src
	if r.own && a.Lane != "" {
		return die(errors.New("--brain is the checkout being installed from: it has its own lanes, so --lane does not apply"))
	}
	rc, err := r.install(env.abs(binDir), binDir)
	if err != nil {
		return die(err)
	}
	return rc
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// abs is python's realpath(expanduser(p)).
func (v Vars) abs(p string) string { return jsonval.PyRealpath(lanes.ExpandHome(p, v.Get("HOME"))) }

// claudeDir is Claude Code's config folder.
func (v Vars) claudeDir() string { return orElse(v.Get("CLAUDE_CONFIG_DIR"), v.Get("HOME")+"/.claude") }

// osName is this machine as `uname -s` says it, the one spelling every hint reads.
func osName() string {
	name, _, _ := strings.Cut(host, "-")
	return unames[name]
}

func installCmd(env Vars) string {
	cmd := "./install.sh"
	if env.Get("FOREMAN_INSTALLED_FROM") != "" {
		cmd = "curl -fsSL https://raw.githubusercontent.com/GenaroSalomone/foreman/main/install.sh | bash -s --"
	}
	return orElse(env.Get("FOREMAN_INSTALL_CMD"), cmd)
}

// sourceVersion is the tag the checkout sits on, else its short sha, and its commit. A package has no .git and says its own.
func sourceVersion(env Vars, src string) (version, commit string) {
	git := func(a ...string) string {
		return strings.TrimSpace(env.out("git", append([]string{"-C", src}, a...)...))
	}
	commit = orElse(git("rev-parse", "HEAD"), "unknown")
	version = env.Get("FOREMAN_VERSION")
	for _, a := range [][]string{{"describe", "--tags", "--exact-match"}, {"rev-parse", "--short", "HEAD"}} {
		if version == "" {
			version = git(a...)
		}
	}
	return orElse(version, "unknown"), commit
}

func (r *run) install(binOut, binTyped string) (int, error) {
	a, env := r.a, r.env
	var operator string
	var rowSeen bool
	if a.Lane != "" {
		var floor, req string
		rowSeen, operator, floor, req = AdoptRow(r.o.Brain, a.Lane)
		if rowSeen {
			r.o.MinModel, r.o.RequestedBy = orElse(r.o.MinModel, floor), orElse(r.o.RequestedBy, req)
		}
	}
	if err := r.inspect(binTyped, operator, rowSeen); err != nil {
		return 1, err
	}
	r.o.Permissions = r.report.Permission
	if a.Check && r.report.Missing {
		r.report.Stopped()
		return 1, nil
	}

	cfg := env.claudeDir()
	if err := r.plan(binOut, cfg); err != nil {
		return 1, err
	}
	if a.Check {
		x := Would{Lane: a.Lane, Repo: r.o.Repo, Base: r.o.Base, Plugins: a.Plugins, OldForm: r.oldForm(false)}
		if a.JD {
			x.JDInto = cfg
		}
		r.report.Passed(x)
		return 0, nil
	}
	return 0, r.apply(binOut, cfg)
}

// inspect prints the one list of what the machine needs, asking a new lane what only the person can say.
func (r *run) inspect(binTyped, rowOperator string, rowSeen bool) error {
	a, env := r.a, r.env
	o := Options{
		Env: env, Src: r.o.Source, BrainDir: a.Brain, Brain: r.o.Brain, BinDir: binTyped, InstallCmd: installCmd(env),
		Args: r.argv, Lane: a.Lane, WithJD: a.JD, WithRec: a.Recommended, Check: a.Check, Permission: a.Permissions,
		Core: coreChecks(env, r.o.Source, a.Check),
	}
	if a.Lane != "" && !rowSeen {
		o.BeforeAccount = func() { r.askLane(rowOperator) }
	}
	if r.tty != nil {
		o.ChoosePermissions = func() string {
			return r.tty.ask("permissions", "skip", func(s string) bool { return slices.Contains(permModes, s) })
		}
	}
	cfg := env.claudeDir()
	if a.Check || a.JD {
		var err error
		if r.jd, err = PlanJD(r.o.Source, cfg, r.o.Brain); err != nil {
			return fmt.Errorf("could not evaluate Judgment Day: %v", err)
		}
	}
	var err error
	if r.report, err = Inspect(o, r.out); err != nil || !a.Check {
		return err
	}
	hint := o.InstallCmd + " --brain " + a.Brain + " --with-judgment-day"
	say := func(f string, v ...any) { fmt.Fprintf(r.out, f+"\n", v...) }
	say("\nJudgment Day (optional)")
	switch {
	case r.jd.Absent():
		say("  WARN  this checkout ships no Judgment Day (_skills/judgment-day, _agents/jd-*.md)")
	case r.jd.Active():
		r.report.o.JDState = "active"
		say("  ok    Judgment Day is active in %s (skills/judgment-day, agents/jd-*.md)", cfg)
	case len(r.jd.Refused()) > 0:
		say("  Judgment Day: a file of yours differs from this checkout's, so --with-judgment-day would refuse and overwrite nothing:")
		for _, f := range r.jd.Refused() {
			say("        %s", f)
		}
	case r.jd.Fresh():
		r.report.o.JDState = "off"
		say("  Judgment Day is not active — optional review by two blind judges; activate with: %s", hint)
	default:
		r.report.o.JDState = "partial"
		say("  Judgment Day is only partly active in %s — %s completes it", cfg, hint)
	}
	say("\nReview plugins (optional)\n%s", pluginsLine(r.o.Source, r.o.Brain, o.InstallCmd, a.Brain))
	return nil
}

func pluginsLine(src, brain, cmd, typed string) string {
	if _, names := vendored(src); len(names) == 0 {
		return "  this checkout ships no pinned review plugins (setup/vendor/plugins), so --with-review-plugins is not available"
	}
	hint := cmd + " --brain " + typed + " --with-review-plugins"
	switch PluginsState(src, brain) {
	case "installed":
		return "  ok    the review plugins are installed in " + brain + "/plugins (loaded only by a brief's review:)"
	case "partial":
		return "  the review plugins are only partly installed in " + brain + "/plugins — " + hint + " completes them"
	}
	return "  the review plugins are not installed — optional pinned copies of thermo, ponytail and pstack for a brief's review:; install with: " + hint
}

// coreChecks says how install.sh got hw-core, which it did before this program could run.
func coreChecks(env Vars, src string, check bool) (out []Check) {
	how := env.Get("HW_SETUP_CORE")
	switch {
	case how == "prebuilt":
		out = []Check{{Name: "hw-core", State: OK, Text: "  ok    hw-core (prebuilt, " + host + ": no Go needed)"}}
	case how != "":
		out = []Check{{Name: "go", State: OK, Text: "  ok    " + how + " (builds hw-core)"}}
	}
	if st, err := os.Lstat(src + "/bin/brain"); check && err == nil && st.Mode()&os.ModeSymlink != 0 {
		if _, err := os.Stat(src + "/bin/brain"); err != nil || !installedHW(src) {
			out = append(out, Check{Name: "unbuilt", State: Warn, Text: "  WARN  " + src + " is an unbuilt checkout — run " + src + "/setup/build-core --native to install its bin/ commands"})
		}
	}
	return out
}

// askLane asks what a new lane would otherwise leave generic, only for what no option gave.
func (r *run) askLane(rowOperator string) {
	needOp := r.o.Operator == "" && rowOperator == ""
	if needOp || r.o.MinModel == "" || r.o.RequestedBy == "" {
		if r.tty == nil {
			fmt.Fprintf(r.err, "lane %s: not asking (no terminal, or --check), defaults used for what no option gave (--operator, --min-model, --requested-by)\n", r.o.Lane)
			return
		}
		fmt.Fprintf(r.err, "\nlane %s: what only you can say (Enter keeps the default shown)\n", r.o.Lane)
		if needOp {
			r.o.Operator = r.tty.ask("your name, as hw's messages say it", "the operator", validOperator)
		}
		if r.o.MinModel == "" {
			r.o.MinModel = r.tty.ask("lowest Claude tier its executors may run without a reason (haiku, sonnet, opus)", "none", func(s string) bool { return slices.Contains(tiers, s) })
		}
		if r.o.RequestedBy == "" {
			r.o.RequestedBy = r.tty.ask("must every brief cite the request it answers (required, warn)", "none", func(s string) bool { return slices.Contains(reqRules, s) })
		}
	}
}

// plan decides every refusal, the brain's and the person's files', before the first write.
func (r *run) plan(binOut, cfg string) error {
	env := r.env
	r.o.MinModel, r.o.RequestedBy = orElse(r.o.MinModel, "none"), orElse(r.o.RequestedBy, "none")
	fmt.Fprintf(r.out, "\nchecks\n")
	var refused []string
	if !r.own {
		var err error
		refused, err = Preflight(&r.o, &Log{r.out})
		if err != nil {
			return err
		}
	}
	if r.a.Plugins { // in the checkout being installed from too: before the links and hooks
		if err := Plugins(&r.o, &Log{r.out}, false); err != nil {
			return err
		}
	}
	main := cfg + "/settings.json"
	edit, err := MergeHooks(main, r.o.Brain, true)
	if err != nil {
		refused = append(refused, strings.Split(err.Error(), "\n")...)
	}
	others, errs := PlanAccounts(r.o.Brain, env.Get("HOME"), main, r.own)
	for _, e := range errs {
		refused = append(refused, e.Error())
	}
	r.hooks = append([]*Edit{edit}, others...)
	// agy's merge is a real run's: --check reports it PENDING instead
	if agy, engram := env.which("agy"), env.which("engram"); !r.a.Check && agy != "" && engram != "" {
		config := orElse(env.Get("AGY_CONFIG_DIR"), env.Get("HOME")+"/.gemini/config") + "/mcp_config.json"
		e, warning, err := MergeAgy(config, r.o.Brain, engram, r.own)
		if err != nil {
			refused = append(refused, err.Error())
		}
		if warning != nil {
			r.warnings = append(r.warnings, warning)
		}
		r.agy = e
	}
	if len(refused) > 0 {
		for _, m := range refused {
			fmt.Fprintf(r.err, "  REFUSED %s\n", m)
		}
		return errors.New("nothing was written")
	}
	links, warnings, err := PlanLinks(r.o.Brain, binOut, r.own)
	if err != nil {
		return err
	}
	r.links, r.warnings = links, append(warnings, r.warnings...)
	if r.a.JD {
		for _, f := range r.jd.Refused() {
			fmt.Fprintf(r.err, "  REFUSED %s exists and is not a copy this installer made (or sits under a link) — move it or remove it; nothing is overwritten\n", f)
		}
		if len(r.jd.Refused()) > 0 {
			return errors.New("nothing was written")
		}
		if r.jd.Absent() {
			return errors.New("--with-judgment-day: this checkout ships no _skills/judgment-day or _agents/jd-*.md. Nothing was written")
		}
	}
	fmt.Fprintln(r.out, "  ok    no collision with an existing brain, lane, link or settings entry")
	return nil
}

// oldForm names the hooks still run through bash; byHand: only the file this installer never writes.
func (r *run) oldForm(byHand bool) (out []string) {
	var files []string
	for _, e := range r.hooks {
		if !byHand && HasOldForm(e.Path, r.o.Brain) {
			files = append(files, e.Path)
		}
	}
	if files != nil {
		out = append(out, "  OLD   hooks run through `bash` in "+strings.Join(files, ", ")+": a run rewrites them without it")
	}
	if codex := r.env.Get("HOME") + "/.codex/hooks.json"; HasOldForm(codex, r.o.Brain) {
		out = append(out, "  OLD   "+codex+" runs a hook through `bash`: drop `bash` by hand (this installer does not write that file)")
	}
	return out
}

func installedHW(root string) bool {
	st, err := os.Lstat(root + "/bin/hw")
	return err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0
}

func (r *run) apply(binOut, cfg string) error {
	o, env := &r.o, r.env
	log := Log{r.out}
	ok := func(f string, a ...any) { fmt.Fprintf(r.out, "  ok    "+f+"\n", a...) }
	chg := func(f string, a ...any) { fmt.Fprintf(r.out, "  +     "+f+"\n", a...) }
	warn := func(f string, a ...any) { fmt.Fprintf(r.out, "  WARN  "+f+"\n", a...) }
	if o.Permissions != "" {
		file := claudecfg.PermissionsFile(env.Get)
		changed, err := write(file, []byte(o.Permissions+"\n"), false)
		if err != nil {
			return fmt.Errorf("could not write %s", file)
		}
		if changed {
			chg("permissions: %s written to %s", o.Permissions, file)
		}
	}
	if r.own {
		// The links below point into this checkout's bin/.
		if _, err := os.Stat(o.Brain + "/core/dist/native/hw-core"); err != nil || !installedHW(o.Brain) {
			if err := installCore(o, &log); err != nil {
				return err
			}
		}
	} else {
		for _, step := range []func(*Brain, *Log) error{Mechanism, Record, Lane} {
			if err := step(o, &log); err != nil {
				return err
			}
		}
	}

	fmt.Fprintf(r.out, "\nuser config\n")
	for _, w := range r.warnings {
		warn("%s", strings.TrimSuffix(w.Error(), ". Nothing was written"))
	}
	for _, l := range r.links {
		if err := l.Make(); err != nil {
			return err
		}
		if l.Have {
			ok("%s", l.Path)
		} else {
			chg("%s → %s", l.Path, l.Target)
		}
	}
	if !strings.Contains(":"+env.Get("PATH")+":", ":"+binOut+":") {
		warn("%s is not on your PATH — add it, then restart herdr so its panes inherit it", binOut)
	}
	for i, e := range r.hooks {
		if err := e.Apply(); err != nil {
			return err
		}
		switch {
		case e.Found == Merged || i == 0 && e.Found == Rewritten:
			chg("%s — Stop, StopFailure and PostToolUse hooks merged (previous file kept as settings.json.bak-brain-install)", e.Path)
		case e.Found == Rewritten:
			chg("%s — its hooks no longer run through bash (previous file kept as settings.json.bak-brain-install)", e.Path)
		case i == 0:
			ok("%s already runs this brain's Stop, StopFailure and PostToolUse hooks", e.Path)
		}
	}
	for _, l := range r.oldForm(true) {
		fmt.Fprintln(r.out, l)
	}
	if r.agy != nil {
		if err := r.agy.Apply(); err != nil {
			return err
		}
		switch r.agy.Found {
		case Merged:
			chg("%s — engram through %s/bin/engram-label-proxy, for Antigravity CLI executors", r.agy.Path, o.Brain)
		case Ours:
			ok("%s already serves engram through this brain's label proxy (Antigravity CLI executors)", r.agy.Path)
		}
	}
	if r.a.JD {
		fmt.Fprintf(r.out, "\nJudgment Day → %s\n", cfg)
		if r.jd.Active() {
			ok("Judgment Day is already active (skills/judgment-day, agents/jd-*.md)")
		}
		written, err := r.jd.Apply()
		for _, f := range written {
			chg("%s", f)
		}
		if err != nil {
			return fmt.Errorf("could not install Judgment Day: %v", err)
		}
	}
	if r.a.Plugins {
		if err := Plugins(o, &log, true); err != nil {
			return err
		}
	}
	r.closing()
	return nil
}

func (r *run) closing() {
	o, w := &r.o, r.out
	fmt.Fprintf(w, "\ninstalled: %s\n", o.Brain)
	if p := r.report.firstRun(); len(p) > 0 {
		fmt.Fprintf(w, "\nfirst, yours — Claude Code has not finished its first run in this account (%s):\n  %s   # finish the welcome and login, accept the Bypass Permissions warning, /exit\n",
			strings.Join(p, " "), claudecfg.FirstRunCommand(r.env.Get("CLAUDE_CONFIG_DIR")))
	}
	if r.report.found("engram wired").State == Pending {
		fmt.Fprint(w, "\nand for memory: engram setup claude-code\n")
	}
	switch {
	case o.Lane != "":
		fmt.Fprintf(w, "\nnext:\n  brain %s                                     # open the %s brainer\n  $EDITOR %s/%s/briefs/<task>.md\n  hw %s <task> --brief %s/%s/briefs/<task>.md --dry-run\n",
			o.Lane, o.Lane, o.Brain, o.Lane, o.Lane, o.Brain, o.Lane)
	case !r.own:
		fmt.Fprintf(w, "\nnext: %s --brain %s --lane <name> --repo <path>\n", installCmd(r.env), o.Brain)
	}
}
