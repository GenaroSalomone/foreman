package main

// Train T5: `hw <lane> <task> … --dry-run`, the dispatch's read half — everything bin/hw does between its arguments
// and the line "dry run — nothing created, no agent started". The launch (a worktree, a database, a pane, the
// brief delivered) stays bash: bin/hw hands hw-core a dispatch ONLY when --dry-run is among its arguments, and
// hw-core refuses one that is not (see cmdDispatch). The order of the calls below is the order of bin/hw's, because
// the order is the contract: a refusal that comes earlier is a refusal that costs less.
//
// The manifest (t5_manifest.go) is the text of `_dispatch_manifest` and never changes by a byte; the four areas
// of the port are t5_brief*.go, t5_vendor*.go and t5_reuse*.go / t5_sdd*.go (their bash functions are named in
// the first comment of each file).

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (a *app) cmdDispatch() int {
	if len(a.args) < 2 {
		// bin/hw `[ $# -ge 2 ] || { _usage_short >&2; exit 64; }`: one word (or `-x`) is the usage, not a launch
		fmt.Fprint(a.err, helpText("short-1"))
		return 64
	}
	t5FillLaneFields(a.c.t, a.c.home)
	d := &dsp{app: a}
	d.readonly = a.getenv("HW_CORE_READONLY") == "1"
	d.run(a.args)
	return 0
}

// needVal is bash's `_need_val "$@"`: an option that takes a value and has none.
func (d *dsp) needVal(rest []string) {
	if len(rest) < 2 {
		d.die(rest[0] + " needs a value")
	}
}

// supportedVendor is the one predicate of what `--agent` (and a lane's vendor) may be; unsupportedVendorWords is what
// both the dispatch refusal and `hw help launch` say about anything else.
func supportedVendor(v string) bool { return v == "claude" || v == "pi" || v == agyVendor }

const unsupportedVendorWords = "Codex and OpenCode are no longer supported; foreman runs Claude Code, pi and Antigravity CLI only."

// dispatchDefaults is the state of a dispatch typed with no flag: the lane's own vendor, model and account, every axis at its
// default. `hw-core brief-lint` starts from here too, so the gates it runs see what a bare dispatch would.
func (d *dsp) dispatchDefaults(argv []string) {
	// bin/hw "_need_val "$@"" / PROJ=… / TASK=…
	d.proj = d.c.t.canonProject(argv[0])
	d.task = argv[1]
	d.agent = orDefaultStr(d.c.t.get(d.proj, "vendor"), "claude")
	d.model = d.c.t.get(d.proj, "model")
	d.modelSrc = "default"
	d.agentExplicit = false
	if d.model != "" {
		d.modelSrc = "lane default for " + d.proj
	}
	d.account = orDefaultStr(d.c.t.get(d.proj, "account"), "default")
	d.accountSrc = "lane default for " + d.proj
	d.subagentModel = orDefaultStr(d.c.t.get(d.proj, "subagent_model"), "inherit") // # MUTATION-ANCHOR: 844-232-M08
	d.subagentModelSrc = "lane default for " + d.proj
	d.wantDB = true
	d.wantReport = true
	d.wantWT = true
	d.wtSrc = "default"
	d.dbSrc = "default"
	d.hereSrc = "default"
	d.devserverSrc = "default"
	d.agentSrc = "lane default for " + d.proj
	if d.piPersonal() {
		d.agent, d.agentSrc = "pi", "projects.json pi_profile: personal"
		// The lane's vendor/model still belong to its brainer and explicit legacy dispatches.
		if d.c.t.get(d.proj, "vendor") != "pi" {
			d.model, d.modelSrc = "", "default"
		}
	}
	d.tab = true
	d.checkHandles = true
	d.checkReuse = true
	d.baseSrc = "lane default"
	d.dispatchRoute = "fresh"
	d.reuseLine = "no live reusable executor found in this lane (default)"
	d.routeForecastTTL = d.env("HW_ROUTE_FORECAST_TTL")
	if d.routeForecastTTL == "" {
		d.routeForecastTTL = "3600"
	}
}

func (d *dsp) run(argv []string) {
	defer func() {
		if d.fsShared != nil {
			d.fsShared.flush()
		}
	}()
	rest := argv[2:]
	d.dispatchDefaults(argv)

	d.parseFlags(rest)
	if d.waitMin > 0 && d.ignoreLoad != "" {
		d.die("--wait and --ignore-load contradict each other: --wait holds the launch until the cap is clear, --ignore-load launches although it is not. Pick one.")
	}

	if d.keepPane {
		if d.keepPaneWhy == "" { // # MUTATION-ANCHOR: 844-M01
			d.die("--keep-pane needs --why \"<who or what will re-task it>\". Retention without a named holder is an unbounded leak with nicer syntax.") // # MUTATION-ANCHOR: 844-37-M03
		}
		if !d.wantReport { // # MUTATION-ANCHOR: 844-M02
			d.die("--keep-pane and --no-report contradict each other: a chaining lease starts only after receiver-proved report delivery.")
		}
		if strings.Contains(d.keepPaneWhy, "\n") {
			d.die("--why must be one line so the run env and lease records remain parseable")
		}
		d.keepPaneSeconds = d.leaseSeconds(d.keepPaneFor) // # MUTATION-ANCHOR: 844-M03
	} else if d.keepPaneWhy != "" && !d.ignoreAfter {
		d.die("--why is only valid with --keep-pane or --ignore-after")
	}
	if d.ignoreAfter {
		if d.keepPaneWhy == "" {
			d.die("--ignore-after needs --why \"<why this dispatch must not wait for the brief's after: tasks>\". An override with no stated reason is the same as no check.")
		}
		if strings.Contains(d.keepPaneWhy, "\n") {
			d.die("--why must be one line so the manifest and the receipt stay parseable")
		}
		// --why is the --keep-pane lease reason too: with --ignore-after alone it is the override's, and must not reach the lease.
		d.ignoreAfterWhy = d.keepPaneWhy
		if !d.keepPane {
			d.keepPaneWhy = ""
		}
	}

	// An explicit --brief wins; otherwise brain/<lane>/briefs/<task>.md when it exists.
	if d.brief == "" {
		d.brief = d.inferBrief()
		if d.brief != "" {
			d.info("brief inferred: " + d.brief)
		} else {
			d.archivedBriefGate(d.proj, d.task)
		}
	}
	d.brieflessGate()
	if d.brief != "" {
		if !isFile(d.brief) {
			d.die("brief not found: " + d.brief)
		}
		data, err := os.ReadFile(d.brief)
		if err != nil {
			d.die("brief not found: " + d.brief)
		}
		d.briefText = strings.TrimRight(string(data), "\n") // BRIEF_TEXT="$(cat "$BRIEF")"
		if d.briefText == "" {
			d.die("brief is empty: " + d.brief)
		}
	}
	if of := d.independentReviewer(); workReviewRound(d.proj, d.task, of) {
		if existing := reportedWorkReview(d.c.brain, d.proj, of); existing != nil {
			d.die(existing.reviewAlreadyReported())
		}
	}
	if d.workSelection != "" && (d.brief == "" || !obligationEnabled(d.c.brain, d.proj)) {
		d.die("--work-claim requires a brief and a migrated work book")
	}
	// A build that owes the independent review is re-tasked by the brainer when the reviewer finds something (one fix round,
	// design 3.4): its pane has to outlive its report, and that cannot be turned on after the spawn.
	if !d.keepPane && d.wantReport && !d.here && d.reusePane == "" && d.independentReview() {
		d.keepPane, d.keepPaneDefault = true, true
		d.keepPaneWhy = "this build owes the independent review: the brainer re-tasks it with hw next if the reviewer asks for one fix round"
		d.keepPaneSeconds = d.leaseSeconds(d.keepPaneFor)
	}
	// An investigation writes nothing: no worktree unless --worktree new says otherwise (the brief's worktree: is only
	// compared, so it cannot choose), and none when the brief requires a repo or a database, which need the checkout.
	// Set here, before checkBriefContract compares the brief's declaration to it.
	if !d.wtExplicit && d.wantWT && d.briefAsked() == "investigate" && !d.briefRequires("repo") && !d.briefRequires("database") {
		d.wantWT, d.wtSrc = false, "default for asked: investigate"
	}
	if d.here && d.tabExplicit { // # MUTATION-ANCHOR: 844-M04
		d.die("--here and --tab are two different placements: --here splits your pane and drops the worktree, --tab gives the task its own tab and keeps it. Pick one.")
	}
	if d.here {
		d.tab = false
	}
	if !supportedVendor(d.agent) {
		d.die("--agent must be claude, pi or antigravity (got: " + d.agent + "). " + unsupportedVendorWords)
	}
	d.checkReusableExecutor(d.proj)
	d.routeNow = "fresh"
	if d.reusePane != "" {
		d.routeNow = "reuse"
	}
	// a dry run never checks or drops the forecast: that is the launch's (bin/hw "if [ "$DISPATCH_DRY" != 1 ]")
	if !d.dispatchDry {
		if !d.checkReuse {
			d.routeForecastDrop(d.proj, d.task)
		} else {
			d.routeForecastCheck(d.proj, d.task, d.routeNow, d.reuseLine)
		}
	}
	d.setEnv("HW_EXECUTOR_VENDOR", d.agent)
	d.resolveInvokerContext()
	if d.agentExplicit && d.modelSrc != "chosen" {
		if d.agent != orDefaultStr(d.c.t.get(d.proj, "vendor"), "claude") {
			d.model, d.modelSrc = "", "default"
		} else if d.piPersonal() && d.agent != "pi" {
			if m := d.c.t.get(d.proj, "model"); m != "" {
				d.model, d.modelSrc = m, "lane default for "+d.proj
			}
		}
	}
	d.applyModelDefault()
	// A reasoning level has ONE door, --effort, on every vendor (t5_vendor_agent.go modelEffortSuffixRefusal). This is
	// the dispatch door: the --model flag, the lane's default model, the pi roster's and the claude alias default all
	// resolve into d.model above, and a level written inside any of them is refused here, before anything is built.
	where := "from --model"
	if d.modelSrc != "chosen" {
		where = "from the lane's default model"
	}
	if msg := modelEffortSuffixRefusal(d.model, where); msg != "" {
		d.die(msg)
	}
	d.checkModelFloor()
	d.effortFromBrief()
	d.baseFromBrief()
	d.runBriefGates(true)
	if !d.permissionsResolve(d.permissionsFlag) {
		d.die(d.permissionsErr)
	}
	d.buildAgentArgs()
	d.brainGuardCheck()
	d.brainGuardArgs()
	d.pluginsArgs()
	d.engramProxyArgs()
	d.writeEngramMcp()
	d.artifactsArgs()
	d.runBriefGates(false)
	d.checkTask(d.task)
	if !d.dispatchDry { // a dry run builds nothing, so it neither waits nor is waited for
		defer d.dispatchLockTake()()
	}
	d.checkAgentNameFree(d.task)
	d.requireLane()
	if d.here && !d.wtExplicit { // # MUTATION-ANCHOR: 844-M10
		d.wantWT, d.wtSrc = false, "implied by --here"
	}
	if d.c.t.get(d.proj, "repoless") == "1" {
		d.wantWT, d.wtSrc = false, "n/a (repo-less lane)"
	}
	d.dispatchRoute = "fresh"
	if d.reusePane != "" {
		// THE MANIFEST FIRST, ON THIS PATH TOO (bin/hw "BEFORE anything is built"): printed, then the refusals
		d.dispatchRoute = "reuse"
		d.dispatchManifest(filepath.Dir(filepath.Dir(d.reuseRundir)))
		d.reuseRoute()
		return
	}
	if msg := d.hcRefusal(); msg != "" { // the launch asks again (hcLaneGate): what it would refuse, the dry run prints
		d.die(msg)
	}
	d.loadGate()
	defer d.loadGateRelease() // a --wait dispatch holds the load-gate lock until its pane is started: every exit path releases it
	d.credentialPreflight()
	d.hwRun = time.Now().Format("20060102-150405") + "-" + fmt.Sprint(os.Getpid())
	d.settingsArgs() // the file lives in the run's directory, so after the run has a name
	d.dispatchManifest(d.intendedWorkdir())
	if !d.dispatchDry {
		d.launch()
	}
	d.loadGateRelease()
	d.dispatchQA()
}

func orDefaultStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// parseFlags is the `while [ $# -gt 0 ]` loop of bin/hw, option for option.
func (d *dsp) parseFlags(rest []string) {
	for len(rest) > 0 {
		d.noteQACarry(rest)
		switch rest[0] {
		case "--agent":
			d.needVal(rest)
			d.agent, d.agentSrc, d.agentExplicit = rest[1], "chosen", true
			rest = rest[2:]
		case "--account":
			d.needVal(rest)
			d.account, d.accountSrc = rest[1], "chosen"
			rest = rest[2:]
		case "--subagent-model":
			d.needVal(rest)
			if !validSubagentModel(rest[1]) {
				d.die("--subagent-model '" + rest[1] + "' is not a model: inherit, an alias (haiku, sonnet, opus, fable) or a claude-* id. Nothing was built.")
			}
			d.subagentModel, d.subagentModelSrc = rest[1], "chosen" // # MUTATION-ANCHOR: 844-232-M07
			rest = rest[2:]
		case "--permissions":
			d.needVal(rest)
			d.permissionsFlag = rest[1]
			rest = rest[2:]
		case "--brief":
			d.needVal(rest)
			d.brief = rest[1]
			rest = rest[2:]
		case "--work-claim":
			d.needVal(rest)
			d.workSelection = rest[1]
			d.checkReuse, d.freshSource = false, "--work-claim" // next without the claim must not bypass the selected obligation
			rest = rest[2:]
		case "--no-brief":
			d.noBrief = true
			rest = rest[1:]
		case "--model":
			d.needVal(rest)
			d.model, d.modelSrc = rest[1], "chosen"
			rest = rest[2:]
		case "--model-why":
			d.needVal(rest)
			d.modelWhy, d.modelWhySrc = rest[1], "flag"
			rest = rest[2:]
		case "--requested-by":
			d.needVal(rest)
			d.requestedBy, d.requestedBySrc = rest[1], "flag"
			rest = rest[2:]
		case "--below-floor-why":
			d.needVal(rest)
			d.belowFloorWhy = rest[1]
			rest = rest[2:]
		case "--ignore-after":
			d.ignoreAfter = true
			rest = rest[1:]
		case "--ignore-load":
			d.needVal(rest)
			d.ignoreLoad = rest[1]
			rest = rest[2:]
		case "--wait":
			d.waitMin = defaultWaitMin
			rest = rest[1:]
		case "--top-tier-why":
			d.needVal(rest)
			d.topTierWhy = rest[1]
			rest = rest[2:]
		case "--effort":
			d.needVal(rest)
			d.effort = rest[1]
			rest = rest[2:]
		case "--sdd":
			d.needVal(rest)
			d.warn(sddRemoved("--sdd"))
			rest = rest[2:]
		case "--dry-run", "--dry-run=full":
			d.dispatchDry = true
			d.dispatchFull = d.dispatchFull || rest[0] == "--dry-run=full"
			rest = rest[1:]
		case "--sandbox":
			d.die(sandboxRemoved("--sandbox"))
		case "--no-db":
			d.wantDB, d.dbSrc = false, "chosen"
			rest = rest[1:]
		case "--dev-server":
			d.wantDevserver, d.devserverSrc = true, "chosen"
			rest = rest[1:]
		case "--no-report":
			d.wantReport = false
			rest = rest[1:]
		case "--report-to":
			d.needVal(rest)
			if d.callerIsAgent() {
				d.die("--report-to is a human's override: an agent session (an executor, HW_RUN, or a brainer pane, BRAIN_ENGRAM_SESSION) never routes reports to a pane of its choosing. Launch from the lane's own brainer so hw resolves the invoker itself, or ask your brainer. NOTHING was built.")
			}
			d.setEnv("HW_INVOKER_PANE", rest[1])
			d.reportToChosen = true
			rest = rest[2:]
		case "--keep-pane":
			d.keepPane = true
			rest = rest[1:]
			if len(rest) > 0 && rest[0] != "" && !strings.HasPrefix(rest[0], "--") {
				d.keepPaneFor = rest[0]
				rest = rest[1:]
			}
		case "--why":
			d.needVal(rest)
			d.keepPaneWhy = rest[1]
			rest = rest[2:]
		case "--here":
			d.here, d.hereSrc = true, "chosen"
			rest = rest[1:]
		case "--placement":
			d.needVal(rest)
			switch rest[1] {
			case "project-tab":
				d.tab, d.tabExplicit, d.here = true, true, false
			case "legacy-space":
				d.tab, d.spaceExplicit, d.here = false, true, false
			case "here":
				d.here = true
			default:
				d.die("--placement must be project-tab, legacy-space or here (got: " + rest[1] + ")")
			}
			d.hereSrc = "chosen"
			rest = rest[2:]
		case "--base":
			d.needVal(rest)
			if rest[1] == "" || strings.HasPrefix(rest[1], "-") {
				d.die("--base takes a branch name (got: " + rest[1] + ")")
			}
			d.baseOverride, d.baseSrc = rest[1], "chosen"
			rest = rest[2:]
		case "--worktree":
			d.needVal(rest)
			switch {
			case rest[1] == "new":
				d.wantWT = true
			case rest[1] == "none":
				d.wantWT = false
			case strings.HasPrefix(rest[1], "reuse:"):
				d.die("--worktree reuse:<task> is not implemented. It is the one axis value that needs an ownership check first — reusing another task's worktree binds this task to that branch and database, which is how a remediation task once ended up on the wrong lineage. Launch on its own worktree, or say what you actually need.")
			default:
				d.die("--worktree must be new or none (got: " + rest[1] + ")")
			}
			d.wtSrc, d.wtExplicit = "chosen", true
			rest = rest[2:]
		case "--tab":
			d.tab, d.tabExplicit, d.hereSrc = true, true, "chosen"
			rest = rest[1:]
		case "--space":
			d.tab, d.spaceExplicit, d.hereSrc = false, true, "chosen"
			rest = rest[1:]
		case "--no-handle-check":
			d.checkHandles = false
			rest = rest[1:]
		case "--allow-stale-hooks":
			d.allowStaleHooks = true
			rest = rest[1:]
		case "--fresh":
			d.checkReuse, d.freshSource = false, "--fresh" // # MUTATION-ANCHOR: 844-71-M02
			rest = rest[1:]
		default:
			if v, ok := strings.CutPrefix(rest[0], "--wait="); ok {
				m, err := strconv.Atoi(v)
				if err != nil || m < 1 {
					d.die("--wait=MIN needs a whole number of minutes, 1 or more (got: " + v + ")")
				}
				d.waitMin = m
				rest = rest[1:]
				continue
			}
			d.die("unknown option: " + rest[0])
		}
	}
}

// requireLane refuses a lane that does not exist, naming the lanes that do.
func (d *dsp) requireLane() {
	if !d.c.t.known(d.proj) {
		d.die("unknown lane: " + d.proj + " — try: " + d.c.t.namesBar())
	}
}
