package main

// The manifest of the dispatch (bin/hw `_dispatch_manifest`) and the helpers only it reads: `_deps_line`,
// `_deps_contending_others`, `_intended_workdir`, `_task_base`. The text is bash's, byte for byte;
// it is the contract the suite and the brainers read. A DRY RUN prints the short form of it (t5_manifest_short.go) unless
// --dry-run=full asks for the whole text; the launch prints, and writes to the run directory, the whole text always.

import (
	"hwcore/internal/claudecfg"
	"path/filepath"
	"regexp"
	"strings"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

func trimNL(s string) string { return strings.TrimRight(s, "\n") }

// effortShownAndMark is THE one naming of an effort level, in the same words on every vendor (setup/decisions.md
// 2026-11-08, «las mismas palabras en el dry-run»): the value the dispatch will ask for, and where it came from.
//
//	chosen                 — the operator asked, with --effort
//	brief                  — nothing was asked, and the brief's `effort:` supplied the level
//	default; <source>      — nothing was asked, and the level comes from hw: the lane's declared default for that vendor
//	                         where one exists (pi's roster picks it by the brief's kind, the only vendor whose level hw
//	                         declares), else `the vendor's own`, which is what runs when hw passes no level at all
//
// The value stays each vendor's own (`pi` keeps low) — what is one is the rule and the words a brainer reads.
func (d *dsp) effortShownAndMark() (string, string) {
	if d.effort == "" {
		return "<agent default>", "default; the vendor's own"
	}
	if d.effortSrc == "brief" {
		return d.effort, "brief"
	}
	if d.effortSrc != "" {
		return d.effort, "default; " + d.effortSrc
	}
	return d.effort, "chosen" // # MUTATION-ANCHOR: 844-M26
}

// laneBase is `_lane_base`.
func (d *dsp) laneBase() string { return d.c.T.Get(d.proj, "base") }

// laneBaseRefPrefix is `_lane_base_ref_prefix`: lane_get succeeds for a known lane, whose loader defaults the field.
func (d *dsp) laneBaseRefPrefix() string {
	if !d.c.T.Known(d.proj) {
		return "origin/" // `v="$(lane_get …)" || v='origin/'`
	}
	return d.c.T.Get(d.proj, "base_ref_prefix")
}

// shaBase is a base that names a commit, as `hw review --at` passes one: a ref nobody prefixes with the lane's remote.
var shaBase = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// baseRef is the ref a new worktree is cut from: the lane's remote prefix on a branch name, a commit as given.
func (d *dsp) baseRef() string {
	b := d.taskBase()
	if shaBase.MatchString(b) {
		return b
	}
	return d.laneBaseRefPrefix() + b
}

// taskBase is `_task_base`: an explicit --base wins, the lane's otherwise.
func (d *dsp) taskBase() string {
	if d.baseOverride != "" { // # MUTATION-ANCHOR: 844-M36
		return d.baseOverride
	}
	return d.laneBase()
}

func (d *dsp) laneHasRepo() bool { return d.c.Checkout(d.proj) != "" }

// taskBranch is the branch a task's worktree is on: the lane's template, task/<task> for a lane the table lacks.
func (d *dsp) taskBranch() string {
	if !d.c.T.Known(d.proj) {
		return "task/" + d.task
	}
	return d.c.LanePath(d.proj, "branch", d.task)
}

// newWorktreeText says what a worktree not yet built will be cut from, the truth the dispatch will act on:
// a branch of the task's name left over from before is named, with what becomes of it.
func (d *dsp) newWorktreeText() string {
	ref, branch := d.baseRef(), d.taskBranch()
	main := d.worktreeAddMain(builderName(d.c.T.Get(d.proj, "build")))
	sha, ahead := "", 0
	if main != "" {
		sha, ahead = d.existingBranch(main, branch, ref)
	}
	switch {
	case sha == "":
		return "new, own branch off " + ref
	case ahead == 0:
		return "new, branch " + branch + " already exists at " + sha + " with no commit of its own: cut again at " + ref
	default:
		return branchReuseText(branch, sha, ahead, ref) + " — --base cannot rebase it"
	}
}

// intendedWorkdir is `_intended_workdir`.
func (d *dsp) intendedWorkdir() string {
	if !d.wantWT {
		return d.c.Work + "/" + d.proj + "/" + d.task
	}
	if wt := d.c.LanePath(d.proj, "worktree", d.task); wt != "" {
		return wt
	}
	return d.c.Work + "/" + d.proj + "/" + d.task
}

// depsContendingOthers is `_deps_contending_others`: the live, unreported executors of the lane, one line each;
// ok=false is bash's `return 1` (herdr or jq failed).
func (d *dsp) depsContendingOthers(proj string) (string, bool) {
	h := proc.HerdrClient{Getenv: d.getenv, Env: d.environ()}
	agents, okList := h.Stdout("agent", "list")
	if !okList {
		return "", false
	}
	if agents == "" || trimNL(agents) == "" {
		return "", true // `[ -n "$agents" ] || return 0` ($(…) strips the newlines)
	}
	vals, err := jsonval.ParseStream([]byte(agents))
	if err != nil && len(vals) == 0 {
		return "", false
	}
	type cand struct{ pane, task string }
	var cands []cand
	for _, v := range vals {
		list, okIter := depsIter(v, "result", "agents")
		if !okIter {
			return "", false
		}
		for _, a := range list {
			tk, _ := a.Get("tokens")
			hp := ""
			if tk != nil {
				if x, ok := tk.Get("hw_project"); ok && x.Truthy() {
					hp = x.Raw()
				}
			}
			if hp != proj {
				continue
			}
			var elems []string
			if x, ok := a.Get("pane_id"); ok && x.Truthy() {
				elems = append(elems, tsvEscape(x.Raw()))
			}
			if tk != nil {
				if x, ok := tk.Get("hw_task"); ok && x.Truthy() {
					elems = append(elems, tsvEscape(x.Raw()))
				}
			}
			line := strings.Join(elems, "\t")
			parts := strings.SplitN(line, "\t", 2)
			c := cand{pane: parts[0]}
			if len(parts) == 2 {
				c.task = parts[1]
			}
			cands = append(cands, c)
		}
	}
	var out []string
	for _, c := range cands {
		if c.pane == "" {
			continue
		}
		info, _ := h.Stdout("agent", "get", c.pane)
		if info == "" {
			continue
		}
		cwd := jqRawOr(info, "", "result", "agent", "cwd")
		if cwd == "" {
			continue
		}
		rundir, _ := nextRunDir(cwd)
		if rundir == "" {
			continue
		}
		if isFile(doneMarker(rundir)) {
			continue
		}
		task := c.task
		if task == "" {
			task, _ = d.runEnvValue(rundir, "HW_TASK")
		}
		if task == "" {
			task = "unknown"
		}
		out = append(out, "pane "+c.pane+" (task "+task+")")
	}
	return strings.Join(out, "\n"), true
}

// depsIter is `(.a.b // [])[]`: the elements jq would iterate, false for what it cannot iterate.
func depsIter(v *jsonval.Jval, path ...string) ([]*jsonval.Jval, bool) {
	cur := v
	for _, p := range path {
		x, ok := cur.Get(p)
		if !ok || x == nil {
			return nil, true
		}
		cur = x
	}
	if !cur.Truthy() {
		return nil, true
	}
	switch cur.Kind {
	case jsonval.VArr:
		return cur.Arr, true
	case jsonval.VObj:
		var vs []*jsonval.Jval
		for _, m := range cur.Obj {
			vs = append(vs, m.V)
		}
		return vs, true
	}
	return nil, false
}

// tsvEscape is jq's @tsv for a string.
func tsvEscape(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r")
	return r.Replace(s)
}

// depsLineFor is `_deps_line`: DEPS_LINE, from what the lane declares and who else is live on it.
func (d *dsp) depsLineFor(proj string) {
	base := d.c.T.Get(proj, "deps_line")
	if base == "" {
		if d.c.T.Get(proj, "repoless") == "1" {
			d.depsLine = "none (" + proj + " is repo-less)"
		} else {
			d.depsLine = "not declared for " + proj + " — bin/hw names no dependency sharing for this lane"
		}
		return
	}
	if d.c.T.Get(proj, "deps_contention") != "1" {
		d.depsLine = base
		return
	}
	others, ok := d.depsContendingOthers(proj)
	others = trimNL(others)
	switch {
	case !ok:
		d.depsLine = base + " Other live executors on this project could NOT be established (herdr/jq lookup failed) — check by hand before installing anything."
	case others != "":
		j := strings.ReplaceAll(strings.ReplaceAll(others, "\n", ";"), ";", ", ")
		j = strings.TrimSuffix(j, ", ")
		d.depsLine = base + " Currently working (not yet reported), so an install there breaks this task's suite too: " + j
	default:
		d.depsLine = base + " No other live executor found on this project right now."
	}
}

// cutChars is `cut -c1-N` per line: the system's own cut, so a UTF-8 locale counts characters and C counts bytes.
func (d *dsp) cutChars(s string, n int) string { return brCutChars(s, n, d.vdUTF8()) }

// dispatchManifest is `_dispatch_manifest`: builds the text, prints it, then runs every gate a launch would run
// before anything is built, and on a dry run says so and ends.
func (d *dsp) dispatchManifest(dir string) {
	// what will be run at close
	d.verifyFullSuite = false
	verifyCmds := d.briefVerifyCmds(d.brief)
	var verifyLine string
	if verifyCmds != "" {
		verifyLine = strings.SplitN(verifyCmds, "\n", 2)[0]
		if n := len(strings.Split(verifyCmds, "\n")); n > 1 {
			verifyLine += "  (+" + proc.Itoa(n-1) + " more)" // # MUTATION-ANCHOR: 844-M20
		}
		verifyLine += "  (hw runs this at close; the exit code goes to the receipt)" // # MUTATION-ANCHOR: 844-M21
		for _, vc := range strings.Split(verifyCmds, "\n") {
			if vc == "" {
				continue
			}
			if d.verifyNamesFullSuite(vc) { // # MUTATION-ANCHOR: 844-141-M01
				d.verifyFullSuite = true
			}
		}
		if d.verifyFullSuite { // # MUTATION-ANCHOR: 844-M22
			verifyLine += "\n              WILL TIME OUT AT CLOSE: this names the full suite (~1000s) without HW_TEST_GATE=fast, against hw done's " + brVerifyTimeout() + "s timeout. Edit the brief now: HW_TEST_GATE=fast bash setup/test-hw"
		}
	} else if d.brief == "" {
		verifyLine = "none — no brief, so nothing to run and nothing measured at close"
	} else if k := d.briefKindForClose(); d.proj == d.c.T.SelfLane() && (k == "" || k == "build") {
		// a setup build closes with NOT VERIFIED and a done-invoker that wants checks, and a plain "none" line here was read by no one: the retro of 2026-11-11 met it only at `hw done`
		verifyLine = "! setup build with no fence: paste the BRIEF-TEMPLATE Done-when fence"
	} else {
		verifyLine = "none — the brief has no runnable command in its Testing/Verification section"
	}

	mark := "inherited"
	if d.model != "" {
		mark = d.modelSrc
		if mark == "" {
			mark = "chosen"
		}
	}
	modelShown := d.model
	if modelShown == "" {
		modelShown = "<agent default>"
	}
	modelLine := "model=" + modelShown + "  (" + mark + ")" + d.modelSuggestionNote()
	if d.modelPinned != "" {
		modelLine += "  — the lane pins the alias " + d.model + " to " + d.modelPinned + " (projects.json model_pins), so the CLI gets --model " + d.modelPinned
	}
	effortShown, effortMark := d.effortShownAndMark()
	effortLine := "effort=" + effortShown + "  (" + effortMark + ")"
	// A pi model CLAMPS a level it does not expose, so the level asked for is a request: the dry run says which one the
	// session will really run at, and warns when that is not what was asked, or when it is above what the lane's ruling
	// decided (2026-11-04: a dispatch asked --effort high for a requested "max" and nothing said what pi would do).
	if d.agent == "pi" {
		runs, measured := piThinkingRuns(d.model, d.effort)
		switch {
		case d.effort == "":
			effortLine += "\n  pi runs      pi's own default — no --thinking is passed, so the session decides; the receipt's thinking_running says what ran"
		case measured:
			effortLine += "\n  pi runs      thinking=" + runs + " (asked " + d.effort + ") — measured 2026-11-04 with pi's get_state on " + d.model
			if runs != d.effort {
				d.Warn("pi CLAMPS thinking: asked " + d.effort + ", " + d.model + " runs " + runs + " — this model has no " + d.effort + " rung")
			}
			if piThinkingAboveRuling(d.effort) {
				d.Warn("--effort " + d.effort + " is ABOVE the pi-roster ruling (build low, design/audit high, 2026-11-01) and runs as " + runs + " there: xhigh and max were measured on 2026-11-04 and are real, but nothing has measured them for this lane's work. A live session changes its level in place (`/thinking`, shift+tab), no relaunch needed.")
			}
		default:
			effortLine += "\n  pi runs      UNESTABLISHED — no measured level map for " + d.model + "; the receipt's thinking_running says what really ran"
		}
	}

	var placement, dbLine, chainingLine, devserverLine string
	switch {
	case d.here:
		placement = "here (splits the brainer pane)"
	case d.onHC():
		placement = "herdr-core terminal (`hc run --bg --no-parent`) labelled herdr.space=" + d.c.T.Get(d.proj, "space") + " — no herdr workspace, tab or layout"
	case d.tab:
		placement = "own tab in space " + d.c.T.Get(d.proj, "space") // # MUTATION-ANCHOR: 844-M28
	default:
		placement = "own workspace (legacy model)"
	}
	placement += "  (" + d.hereSrc + ")"
	dbText := d.c.T.Get(d.proj, "db_line")
	dbNoWT := d.c.T.Get(d.proj, "db_no_worktree")
	switch {
	case d.c.T.Get(d.proj, "db_provisioned") == "1":
		if !d.wantWT {
			dbLine = dbNoWT + "  (" + d.wtSrc + ")"
		} else if d.wantDB {
			dbLine = "own, provisioned per worktree  (" + d.dbSrc + ")" // # MUTATION-ANCHOR: 844-M29
			if seed := d.reviewSeedCmd(); seed != "" {
				dbLine += "; seeded for the reviewer by `" + seed + "` (projects.json review_seed; a failure is printed, the review goes on)"
			}
		} else {
			dbLine = "NO — shares the main checkout's database  (" + d.dbSrc + ")" // # MUTATION-ANCHOR: 844-M30
		}
	case dbText != "":
		if !d.wantWT && dbNoWT != "" {
			dbLine = dbNoWT + "  (" + d.wtSrc + ")"
		} else {
			dbLine = dbText
			if !d.wantDB && d.c.T.Get(d.proj, "db_no_db_inert") == "1" {
				dbLine += " (--no-db has no effect)"
			}
		}
	case d.c.T.Get(d.proj, "repoless") == "1":
		dbLine = "none (" + d.proj + " is repo-less)"
	default:
		dbLine = "none — bin/hw provisions no database for " + d.proj
	}
	switch dev := devServerMode(d.c, d.proj); dev {
	case "always", "opt-in":
		switch {
		case !d.wantWT:
			devserverLine = "none — no worktree to run one in  (" + d.wtSrc + ")"
		case d.here:
			devserverLine = "none — --placement here exits before a dev server would start  (" + d.hereSrc + ")" // # MUTATION-ANCHOR: 844-171-M05
		case dev == "always":
			devserverLine = "always started (this lane has no opt-out)"
		case d.wantDevserver: // # MUTATION-ANCHOR: 844-M32
			devserverLine = d.c.T.Get(d.proj, "devserver_line") + "  (" + d.devserverSrc + ")"
		default:
			devserverLine = d.c.T.Get(d.proj, "devserver_off") + "  (" + d.devserverSrc + ")" // # MUTATION-ANCHOR: 844-M31
		}
	default:
		devserverLine = "n/a (" + d.proj + " has no dev server)"
	}
	d.depsLineFor(d.proj)
	d.resolveAccount()
	d.resolveSubagentModel()
	agentLine := d.agent + "  (" + d.agentSrc + ")"
	if d.keepPane { // # MUTATION-ANCHOR: go-67-M06
		kf := d.keepPaneFor
		if kf == "" {
			kf = "4h"
		}
		chainingLine = "enabled — leased for " + d.keepPaneSeconds + "s  (" + func() string { // # MUTATION-ANCHOR: 844-37-M02
			if d.keepPaneDefault {
				return "default for a build that owes the independent review"
			}
			return "chosen by --keep-pane " + kf
		}() + "; expiry closes the pane)\n  chaining why  " + d.keepPaneWhy // # MUTATION-ANCHOR-END: 844-37-M02
	} else {
		chainingLine = "disabled  (default; a done report closes the owned pane, a --blocked one keeps it waiting)"
		if !d.here {
			chainingLine += " — ONE-WAY FROM HERE: HW_CHAINING_ENABLED is baked into the executor's environment at spawn, so `hw next` cannot re-task this pane afterwards" // # MUTATION-ANCHOR: 844-67-M04
		}
	}

	// the worktree
	var wtLine string
	if d.laneHasRepo() {
		switch {
		case !d.wantWT:
			wtLine = "none — a plain work directory, no branch, no ports, no database  (" + d.wtSrc + ")"
		case isDir(dir) && !isDir(dir+"/.git") && !isFile(dir+"/.git"): // # MUTATION-ANCHOR: 844-M34
			wtLine = dir + "  (REUSED as a PLAIN DIRECTORY — it exists and is not a git worktree, so this task gets no branch and no isolation; that is what a pre-worktree " + d.proj + " task left behind)"
		case isDir(dir+"/.git") || isFile(dir+"/.git"): // # MUTATION-ANCHOR: 844-M35
			head := "detached"
			if out, err := childCmd("git", "-C", dir, "symbolic-ref", "--short", "HEAD").Output(); err == nil {
				head = trimNL(string(out))
			}
			wtLine = dir + "  (REUSED — it already exists, with whatever branch and uncommitted state it holds; HEAD is " + head + ", and --base cannot rebase it)"
		default:
			wtLine = dir + "  (" + d.newWorktreeText() + ")"
		}
	} else {
		wtLine = "none (" + d.proj + " is repo-less: no worktree, no branch, no ports)"
	}

	var baseLine string
	switch {
	case d.laneBase() == "" && d.baseOverride == "":
		baseLine = "none (" + d.proj + " is repo-less)"
	case !d.wantWT:
		baseLine = d.baseRef() + "  (" + d.baseSrc + ") — no worktree is built, so nothing is checked out from it" // # MUTATION-ANCHOR: 844-M37
	default:
		baseLine = d.baseRef() + "  (" + d.baseSrc + ")"
	}

	permissionsLine := ""
	switch d.agent + ":" + d.permissions {
	case "claude:skip":
		permissionsLine = "skip  (" + d.permissionsSrc + ") — --dangerously-skip-permissions" // # MUTATION-ANCHOR: 844-M38
	case "claude:ask":
		permissionsLine = "ask  (" + d.permissionsSrc + ") — no skip flag; every permission dialog of the executor is REFUSED, since nobody is at its pane"
	case "pi:skip":
		permissionsLine = "skip  (" + d.permissionsSrc + ") — pi has no permission prompts; hw's write guard is the tool_call veto in setup/pi/hw-executor.ts"
	case "antigravity:skip":
		permissionsLine = "skip  (" + d.permissionsSrc + ") — --dangerously-skip-permissions; hw's guards are the PreToolUse hooks of the run's agy plugin, whose deny holds under it (measured)"
	case "antigravity:ask":
		permissionsLine = "ask  (" + d.permissionsSrc + ") — no skip flag; the executor WAITS on every agy permission prompt, and nothing answers it in an unattended pane"
	}
	providerLine := "n/a (" + d.agent + " resolves its own)"

	d.invokerPaneInit()
	var invokerLine string
	switch {
	case !d.wantReport:
		invokerLine = "DISABLED by --no-report — deliberate fire-and-forget; status will classify an unreported finished task"
	case d.invokerPane() != "":
		if d.reportToChosen { // # MUTATION-ANCHOR: 844-M41
			invokerLine = d.invokerPane() + "  (chosen by --report-to; foreign routing deliberately permitted)"
		} else {
			invokerLine = d.invokerPane() + "  (resolved by " + d.invokerHowWord() + "; verified as label=brain cwd=" + d.c.Brain + "/" + d.proj + ")"
		}
	default:
		invokerLine = "UNRESOLVED — ask-invoker and done-invoker will refuse, so this executor could not report back"
	}

	var routeLine string
	runLabel := d.hwRun
	if d.dispatchRoute == "reuse" {
		runLabel = basename(d.reuseRundir) + " (the reused session's run, not a new one)"
		routeLine = "REUSE — the brief goes to the LIVE executor on pane " + d.reusePane + " (prior task: " + orDefaultStr(d.reuseTask, "unknown") + "; " + d.reuseWhy + ")\n              NOTHING IS BUILT: no worktree, no branch, no database, no ports, no pane. Its prior context and worktree carry into this task.\n              Launch fresh instead with --fresh."
		placement = "n/a — reuse adds no pane; the work lands in " + d.reusePane + " where it already is"
		dbLine = "n/a — reuse provisions nothing; this task uses whatever database that session already has"
		devserverLine = "n/a — reuse starts nothing; this task uses whatever dev server that session already has (or lacks)"
		d.depsLine = "n/a — reuse builds nothing; this task runs in " + d.reusePane + "'s existing worktree and inherits whatever dependency contention already applies to it"
		wtLine = "n/a — reuse creates none; this task inherits the reused session's worktree and its uncommitted state"
		baseLine = "n/a — the reused session's worktree was built on its own base at ITS launch; --base cannot change it from here"
		chainingLine = "governed by the REUSED pane's own lease, baked at ITS launch — --keep-pane cannot change it from here"
		d.reuseMeasureAccount()
		d.accountLine = d.reuseAccountFieldLine()
		d.subagentModelLine = d.reuseSubagentModelFieldLine()
		d.explorerLine = d.reuseExplorerFieldLine()
		d.artifactsLine = "the REUSED session's own, fixed at ITS launch — hw next cannot add or remove a tool"
		permissionsLine = "the REUSED session's own, fixed at ITS launch — --permissions cannot change a live session"
		d.reuseModel = d.nextDispatchModel(d.reuseRundir)
		d.reuseEffort = d.nextDispatchEffort(d.reuseRundir)
		hv, _ := proc.HerdrClient{Getenv: d.getenv, Env: d.environ()}.Stdout("agent", "get", d.reusePane)
		d.reuseVendor = jqRawOr(hv, "", "result", "agent", "agent")
		modelLine = d.reuseModelFieldLine()
		effortLine = d.reuseEffortFieldLine()
		agentLine = d.reuseAgentFieldLine()
	} else {
		routeLine = "fresh executor — a new one is built (" + d.reuseLine + ")"
		if d.dispatchDry && d.checkReuse { // # MUTATION-ANCHOR: 844-M50
			routeLine += "\n              FROZEN by this dry run: still a read of live state, but if a reusable pane appears before you launch, the launch REFUSES and names the change rather than taking the other route. --fresh binds it without a dry run."
		}
	}

	designLine := ""
	if d.designGateApplies() {
		designLine = "judged before code — boundary: " + trimNL(d.cutChars(d.briefBoundary(), 96)) + "  (done-invoker refuses done without an APPROVED design-judgment.md)"
	}

	guardLine := ""
	if d.brainGuardApplies() && !d.brainGuardPresent() {
		guardLine = "\n  brain guard MISSING under " + d.brainGuardDir() + " — a launch refuses"
	} else if d.brainGuardApplies() {
		why := "(a product executor does not write in brain, work from it, or commit a path into it)"
		var gl string
		switch d.agent {
		case "claude":
			gl = "--plugin-dir " + d.brainGuardClaudePlugin() + "  " + why
		case "pi":
			gl = "HW_PI_BRAIN_GUARD=1 (setup/pi/hw-executor.ts asks " + d.brainGuardDir() + "/deny_brain_writes.py in tool_call)  " + why // # MUTATION-ANCHOR: 844-M51
		case agyVendor:
			gl = "--plugin " + d.brainGuardClaudePlugin() + " in the PreToolUse hook of the run's agy plugin (agy_hook.py asks the guard's hooks.json for every call)  " + why
		default:
			gl = "NOT APPLIED — " + d.agent + " loads none, so nothing stops this executor writing in brain"
		}
		guardLine = "\n  brain guard " + gl
	}

	briefShown := d.brief
	if briefShown == "" {
		briefShown = "<none>"
	}
	contract := d.briefDeclared
	if contract == "" {
		contract = "none"
	}
	var sb strings.Builder
	sb.WriteString("dispatch " + d.proj + ":" + d.task + "  run=" + runLabel + "\n")
	sb.WriteString("  route       " + routeLine + "\n")
	sb.WriteString("  " + modelLine)
	if d.modelFloorLine != "" {
		sb.WriteString("\n  floor       " + d.modelFloorLine)
	}
	if d.topTierLine != "" {
		sb.WriteString("\n  ceiling     " + d.topTierLine)
	}
	if d.afterLine != "" {
		sb.WriteString("\n  after       " + d.afterLine)
	}
	if d.loadLine != "" {
		sb.WriteString("\n  load        " + d.loadLine)
	}
	sb.WriteString("\n")
	sb.WriteString("  " + effortLine + "\n")
	sb.WriteString("  agent       " + agentLine + "\n")
	sb.WriteString("  account     " + d.accountLine + "\n")
	sb.WriteString("  subagents   " + d.subagentModelLine + "\n")
	if d.explorerLine != "" {
		sb.WriteString("  explorer    " + d.explorerLine + "\n")
	}
	var piLines string
	if d.agent == "pi" { // bash: ${PI_LINES}, between the explorer and the plugins
		piLines = d.piManifestLines(dir)
		sb.WriteString(piLines[1:] + "\n")
	}
	pl := d.pluginsLines() + d.reviewLines()
	if pl != "" {
		sb.WriteString(pl[1:] + "\n")
	}
	sb.WriteString("  permissions " + permissionsLine + "\n")
	sb.WriteString("  artifacts   " + d.artifactsLine + guardLine + "\n")
	sb.WriteString("  provider    " + providerLine + "\n")
	sb.WriteString("  placement   " + placement + "\n")
	sb.WriteString("  database    " + dbLine + "\n")
	sb.WriteString("  dev server  " + devserverLine + "\n")
	sb.WriteString("  dependencies " + d.depsLine + "\n")
	sb.WriteString("  worktree    " + wtLine + "\n")
	sb.WriteString("  base        " + baseLine + "\n")
	sb.WriteString("  brief       " + briefShown + "\n")
	sb.WriteString("  contract    " + contract + "  (which dispatch fields the brief declared, and hw verified)\n")
	sb.WriteString("  lane_rules  " + d.laneRulesLine() + "\n")
	sb.WriteString("  requested   " + trimNL(d.requestedLine()) + "\n")
	sb.WriteString("  authorizes  " + trimNL(d.authorizesLine()))
	if d.brSecrets != "" {
		sb.WriteString("\n  secrets     " + d.secretsLine())
	}
	if designLine != "" {
		sb.WriteString("\n  design      " + designLine)
	}
	sb.WriteString("\n")
	sb.WriteString("  verify      " + verifyLine + "\n")
	sb.WriteString("  workdir     " + dir + "\n")
	sb.WriteString("  invoker     " + invokerLine)
	sb.WriteString("\n")
	ep := d.engramProxyLine
	if ep == "" {
		ep = "nothing"
	}
	sb.WriteString("  engram      " + trimNL(d.engramLabel(d.proj)) + "  (the label of the lane, not of the brainer: --report-to routes reports, never memory; held by bin/engram-label-proxy via " + ep + ")\n")
	sb.WriteString("  chaining    " + chainingLine + "\n")
	sb.WriteString("  reuse check " + d.reuseCheckField())
	d.dispatchText = trimNL(sb.String()) // DISPATCH_TEXT="$(cat <<EOF … EOF)"

	if d.dispatchDry {
		d.Step("0/3  dispatch (dry run)")
	} else {
		d.Step("0/3  dispatch")
	}
	shown := d.dispatchText
	if d.dispatchDry && !d.dispatchFull {
		shown = d.shortManifest(runLabel, routeLine, modelLine, effortLine, agentLine, permissionsLine, invokerLine, dbLine, wtLine, baseLine, verifyLine, guardLine+piLines+pl)
	}
	for _, l := range strings.Split(shown, "\n") {
		d.Printf("  %s%s%s\n", d.CDim, l, d.C0)
	}
	if d.verifyFullSuite {
		d.Warn("this brief's verification names the full suite without HW_TEST_GATE=fast")
		d.Warn("hw runs it itself at close, bounded at " + brVerifyTimeout() + "s; the full suite is ~1000s, so it will exit 124 and read as a FAILED verification, not a slow one")
		d.Warn("full-suite coverage is already mandatory at push (setup/hooks/pre-push). Fix the brief now — it is free until this launches: HW_TEST_GATE=fast bash setup/test-hw")
	}
	if d.dispatchRoute == "reuse" {
		return
	}
	if d.spaceExplicit { // # MUTATION-ANCHOR: 844-M44
		d.Warn("--placement legacy-space selects the LEGACY placement model")
		d.Warn("this task consumes a whole workspace instead of a tab in the project's " + d.c.T.Get(d.proj, "space") + " space")
		d.Warn("prefer --placement project-tab unless this task specifically requires a separate workspace")
	}
	d.refuseUnestablishedAccount()
	if d.account != "default" && !d.accountApplies && d.agent != "claude" {
		d.Warn("account '" + d.account + "' does NOT apply to " + aOrAn(d.agent) + " executor — only Claude Code reads CLAUDE_CONFIG_DIR")
		d.Warn("this executor runs under whatever account " + d.agent + " is signed into. If the account matters, launch it with --agent claude.")
	}
	if d.agent == "claude" && d.accountVerdict != "refused" {
		if pend := claudecfg.FirstRunPending(d.accountConfigDir, d.env("HOME")); len(pend) > 0 {
			d.Warn("Claude Code's first run is not finished in this account (" + strings.Join(pend, " ") + ") — this executor will stop on it, and finishing it is yours:")
			d.Warn("  run once in a terminal: " + claudecfg.FirstRunCommand(d.accountConfigDir) + "  — finish the welcome and login, accept the Bypass Permissions warning, /exit")
		}
	}
	if !d.keepPane && d.wantReport && !d.here { // # MUTATION-ANCHOR: 844-67-M01
		d.Warn("no --keep-pane: this executor's pane CLOSES on its proved report, and that is IRREVERSIBLE")
		d.Warn("HW_CHAINING_ENABLED is baked in at spawn — it cannot be turned on afterwards, so") // # MUTATION-ANCHOR: 844-67-M02
		d.Warn("`hw next` will have no pane to re-task and new scope means a fresh session that")
		d.Warn("has learned nothing about this repo. Decide it NOW, while it is still free:")
		d.Warn("  --keep-pane [4h] --why \"<who or what will re-task it>\"") // # MUTATION-ANCHOR: 844-67-M03
	}
	if d.brief != "" {
		bb := strings.TrimSuffix(basename(d.brief), ".md")
		if bb != d.task { // # MUTATION-ANCHOR: 844-M47
			d.Warn("the brief is named '" + bb + "' but the task is '" + d.task + "' — deliberate, or a copy-paste?")
			d.Warn("everything else (worktree, branch, engram, hw done) will say '" + d.task + "'")
		}
	}
	d.refuseUnrunnableVerification(verifyCmds) // the lint's "verification" gate (t5_brief_lint.go): printed after the manifest, as it always was
	if verifyCmds == "" && d.brief != "" {
		d.Warn("nothing in this brief can be RUN to verify the work: hw will measure nothing at close")
		d.Warn("put the command in a fenced block under Testing/Verification and hw runs it in hw done")
	}

	if d.dispatchDry {
		if !d.checkReuse { // # MUTATION-ANCHOR: 844-M49
			d.routeForecastDrop(d.proj, d.task)
			fs := d.freshSource
			if fs == "" {
				fs = "--fresh"
			}
			d.Info("route BOUND as fresh by " + fs + " itself; nothing was recorded to bind a later launch, and any earlier forecast for " + d.proj + ":" + d.task + " was dropped")
		} else {
			if rf := d.routeForecastWrite(d.proj, d.task, "fresh", d.reuseLine); rf != "" {
				if d.dispatchFull {
					d.Info("route FROZEN as fresh for the next " + d.routeForecastTTL + " s (" + rf + "). If a reusable pane appears before you launch, the launch REFUSES and names the change instead of switching routes.")
				} else {
					d.Info("route FROZEN as fresh for the next " + d.routeForecastTTL + " s: a reusable pane appearing before you launch makes the launch refuse (--fresh binds it)")
				}
			}
		}
		if d.dispatchFull {
			d.Ok("dry run — nothing created, no agent started (except the route forecast named above)")
		} else {
			d.Ok("dry run — nothing created, no agent started (except the route forecast named above). --dry-run=full prints the whole manifest")
		}
		return
	}

}

func basename(p string) string { return filepath.Base(p) }
