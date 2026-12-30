package main

// Train T5, area B: the brain guard, the engram label proxy, the artifact tools.
// bin/hw: _brain_guard_applies/_dir/_claude_plugin/_present/_check/_args, _engram_label,
// _engram_proxy_bin/_mcp_bin/_mcp_claude_file, _engram_proxy_args, _artifacts_verdict, _artifacts_args.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"hwcore/internal/jsonval"
	"hwcore/internal/lanes"
)

// vdRoot is bash's $_brain_root: the install root the shim hands down.
func (d *dsp) vdRoot() string { return d.env("HW_CORE_ROOT") }

// vdSpace is `*[[:space:]]*`.
func vdSpace(s string) bool { return strings.ContainsAny(s, " \t\n\v\f\r") }

// vdPhysDir is `$(cd -P "$p" 2>/dev/null && pwd)`.
func vdPhysDir(p string) (string, bool) {
	if !isDir(p) {
		return "", false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	return abs, true
}

// vdCommandV is `command -v NAME` for a name that is not a builtin: the first executable file on PATH.
func (d *dsp) vdCommandV(name string) string {
	for _, dir := range strings.Split(d.getenv("PATH"), ":") {
		if dir == "" {
			dir = "."
		}
		p := dir + "/" + name
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0111 != 0 {
			return p
		}
	}
	return ""
}

// Pi asks config(HW_PROJECT) before every write; Claude and Antigravity's
// executor hook uses config("brain"). Reuse does not start a new guard.
func (d *dsp) guardRowPreflight() {
	if d.agent != "pi" || d.routeNow != "fresh" || !d.c.T.Known(d.proj) {
		return
	}
	root := brainRoot(d.getenv) // HW_BRAIN_ROOT is passed to the Pi adapter
	if module, err := filepath.EvalSymlinks(filepath.Join(root, "setup/guards/deny_repo_writes.py")); err == nil {
		root = filepath.Dir(filepath.Dir(filepath.Dir(module))) // match Python's POLICY_PATH
	}
	policy := filepath.Join(root, "guards.json")
	var doc struct{ Lanes map[string]*json.RawMessage }
	// This checks for a missing row, not the guard's policy schema.
	if b, err := os.ReadFile(policy); err == nil && json.Unmarshal(b, &doc) == nil && doc.Lanes != nil && doc.Lanes[d.proj] == nil {
		d.Die("lane " + d.proj + " has no guard row in " + policy + " — add lanes." + d.proj + " with repo, worktrees, write_here and where; a Pi executor would refuse every write. Nothing was built.")
	}
}

func (d *dsp) brainGuardApplies() bool { return d.vdLane(d.proj, "brain_guard") != "0" } // # MUTATION-ANCHOR: 844-B68

func (d *dsp) brainGuardDir() string { return d.vdRoot() + "/setup/guards" }

func (d *dsp) brainGuardClaudePlugin() string { return d.brainGuardDir() + "/brain-guard" }

// brainGuardFiles are the files of the brain guard under setup/guards: the plugin, the
// guard and the three modules it imports (without any of them it fails closed on every call). Dispatch, revive and hw done's
// leak scan each require all of them.
var brainGuardFiles = []string{"brain-guard/hooks/hooks.json", // # MUTATION-ANCHOR: 844-B69
	"deny_brain_writes.py", "deny_brain_writes_shell.py", "deny_brain_writes_main.py", "deny_repo_writes.py"}

// brainGuardFilesIn reports whether every file of the brain guard is on disk under dir.
func brainGuardFilesIn(dir string) bool {
	for _, f := range brainGuardFiles {
		if !isFile(dir + "/" + f) {
			return false
		}
	}
	return true
}

// brainGuardPresent is _brain_guard_present: the files of the guard are on disk.
func (d *dsp) brainGuardPresent() bool {
	return brainGuardFilesIn(d.brainGuardDir())
}

// brainGuardCheck is _brain_guard_check: a launch refuses what a dry run warns about.
func (d *dsp) brainGuardCheck() {
	if !d.brainGuardApplies() {
		return
	}
	work := d.c.Work
	cdWork := orDefaultStr(work, "/nonexistent")
	bgWork, ok := vdPhysDir(cdWork)
	if !ok {
		bgWork = work // # MUTATION-ANCHOR: 844-B70
	}
	bgBrain, ok := vdPhysDir(d.c.Brain)
	if !ok {
		bgBrain = d.c.Brain
	}
	if strings.HasPrefix(bgWork+"/", bgBrain+"/") { // # MUTATION-ANCHOR: 844-B71
		if d.dispatchDry { // # MUTATION-ANCHOR: 844-B72
			d.Warn("work root " + work + " is inside the brain " + d.c.Brain + ": this dry run goes on, and a launch would refuse — the brain guard denies every command a product executor runs in its own worktree there. Set \"work\" in projects.json outside the brain")
		} else {
			d.Die("work root " + work + " is inside the brain " + d.c.Brain + ": the brain guard denies every command a product executor runs in its own worktree there, so it could execute nothing. Set \"work\" in projects.json to a directory outside the brain (install.sh puts it beside it), or declare the lane \"brain_guard\": false")
		}
	}
	if vdSpace(d.vdRoot()) {
		d.Die("the brain guard cannot be passed as one word: the checkout path has whitespace (" + d.vdRoot() + ")")
	}
	if d.brainGuardPresent() { // # MUTATION-ANCHOR: 844-B73
		return
	}
	if !d.dispatchDry {
		d.Die("the brain guard is not on disk under " + d.brainGuardDir() + ", and a product executor is not launched without it")
	}
	d.Warn("the brain guard is not on disk under " + d.brainGuardDir() + ": this dry run shows no guard, and a launch would refuse")
}

// brainGuardArgs is _brain_guard_args: the Claude half, onto the agent args.
func (d *dsp) brainGuardArgs() {
	if d.agent == "claude" && d.brainGuardApplies() && d.brainGuardPresent() {
		d.agentArgs = vdJoinArg(d.agentArgs, "--plugin-dir "+d.brainGuardClaudePlugin())
	}
}

// vdJoinArg is `${AGENT_ARGS:+$AGENT_ARGS }word`.
func vdJoinArg(args, word string) string {
	if args == "" {
		return word
	}
	return args + " " + word
}

// engramLabel is _engram_label: the label of the lane's memory, `brain` unless the lane names one.
func (d *dsp) engramLabel(proj string) string {
	return orDefaultStr(d.vdLane(proj, "engram"), "brain") // # MUTATION-ANCHOR: 844-B74
}

// engramProxyArgs is _engram_proxy_args: each vendor's way to launch `engram mcp` behind the label proxy. A dry
// run writes nothing (the claude --mcp-config file is the launch's), and Go only ever runs a dry dispatch.
func (d *dsp) engramProxyArgs() {
	d.engramProxyLine = ""
	label := d.engramLabel(d.proj)
	proxy := d.vdRoot() + "/bin/engram-label-proxy"
	eng := d.vdCommandV("engram")
	if eng == "" {
		eng = "engram"
	}
	cache := d.env("XDG_CACHE_HOME")
	if cache == "" {
		cache = d.env("HOME") + "/.cache" // # MUTATION-ANCHOR: 844-B75
	}
	file := cache + "/hw/engram-mcp-" + label + ".json"
	if label == "" || strings.Trim(label, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-") != "" { // # MUTATION-ANCHOR: 844-B76
		d.Die("engram label '" + label + "' cannot travel as one word to the engram proxy")
	}
	if vdSpace(proxy + eng + file) {
		d.Die("the engram proxy cannot be passed as one word: a path has whitespace (" + proxy + ", " + eng + ", " + file + ")")
	}
	if st, err := os.Stat(proxy); err != nil || st.Mode()&0111 == 0 { // # MUTATION-ANCHOR: 844-B77
		if !d.dispatchDry {
			d.Die("the engram label proxy is not on disk at " + proxy + ", and an executor is not launched with an unguarded engram")
		}
		d.Warn("the engram label proxy is not on disk at " + proxy + ": this dry run shows no proxy, and a launch would refuse")
		return
	}
	switch d.agent {
	case "claude":
		d.agentArgs = vdJoinArg(d.agentArgs, "--mcp-config "+file)
		d.engramProxyLine = "--mcp-config " + file // # MUTATION-ANCHOR: 844-B78
	case "pi":
		d.engramProxyLine = piEngramProxyLine // t6_pi.go: the extension registers hw_engram, nothing rides the launch line
	case agyVendor:
		d.agyEngramCheck(proxy, label) // t6_agy.go
	}
}

const vdArtifactTools = "Artifact,ArtifactComments,ArtifactData"

// vdDeadTools are the harness tools no executor called in proc-context-cost's 809 sessions (SendFeedback: 2 calls) and whose
// schemas every executor pays for on its first turn. They ride the same --disallowedTools as the Artifact tools, on every
// claude executor of every lane, on a fresh launch and on a revive.
const vdDeadTools = "AskUserQuestion,Monitor," + vdDeadCommon

// vdDeadCommon is what neither an executor nor a brainer calls. A brainer keeps AskUserQuestion and Artifact (7 of 16 brainer
// sessions read or published one in 14 days, 2026-12-11) and also drops Workflow and ScheduleWakeup, which no brainer called.
const vdDeadCommon = "SendFeedback,ReportFindings,ShareOnboardingGuide"

// brainerDeadTools is the --disallowedTools value of a claude brainer, on every launch path (brainerAgentArgs).
const brainerDeadTools = "Workflow,ScheduleWakeup," + vdDeadCommon

// vdDisallowed is the --disallowedTools value of a claude executor: the dead tools always, the Artifact tools unless the lane
// opted in. One source for a fresh launch and a revive.
func vdDisallowed(denyArtifacts bool) string {
	if denyArtifacts {
		return vdArtifactTools + "," + vdDeadTools
	}
	return vdDeadTools
}

// vdArtifactsVerdict is _artifacts_verdict: `allow`, or the reason for deny.
func (d *dsp) vdArtifactsVerdict(lane, account string) string {
	want := d.projectArtifacts(lane)
	if want == "deny" { // # MUTATION-ANCHOR: 844-B81
		return "the lane has not opted in: artifacts is deny or absent (an account in projects.json opts in)"
	}
	if want != account { // # MUTATION-ANCHOR: 844-B82
		return "the lane publishes only to '" + want + "', and this executor runs under '" + account + "'"
	}
	return "allow"
}

// artifactsArgs is _artifacts_args: whether the claude.ai Artifact tools stay on the executor.
func (d *dsp) artifactsArgs() {
	if d.agent != "claude" { // # MUTATION-ANCHOR: 844-B83
		d.artifactsLine = "not governed — hw removes the claude.ai Artifact tools from Claude Code only; this executor is " + d.agent
		return
	}
	v := d.vdArtifactsVerdict(d.proj, d.account)
	tools := vdDisallowed(v != "allow")
	if v == "allow" {
		d.artifactsLine = "publish to '" + d.account + "' only (the account this executor runs under is the lane's); --disallowedTools " + tools
	} else {
		d.artifactsLine = "DENIED — --disallowedTools " + tools + " (" + v + ")"
	}
	d.agentArgs += " --disallowedTools " + tools
}

// vdHiddenPlugins and vdHiddenSkills are the skill listings no executor uses, left out of its first turn and a brainer's. MEASURED 2026-12-09
// (`claude -p`, empty directory, haiku): no executor transcript of ~1,375 invoked a cowork or the listed anthropic-skills skill;
// chrome-browser, computer-use and built-in-browser are the ones an executor did invoke, so they stay. A
// `--disallowedTools Skill(name)` rule does NOT hide a listing (first turn unchanged); `enabledPlugins` and `skillOverrides` do.
// skillOverrides takes no wildcard, so a new claude.ai skill shows until it is added here.
var vdHiddenPlugins = []string{"cowork-plugin-management@synced"}
var vdHiddenSkills = []string{"deep-research", "docs", "docx", "google-workspace", "import-memory", "morning", "pdf", "pptx", "skill-creator", "weekly-status", "xlsx"}

// brainRulesPath is the file a claude executor's worktree must not load: the root CLAUDE.md of a checkout of <brain> IS
// brain/CLAUDE.md (rules for dispatching executors, 3k tokens), which `brain/CLAUDE.md` itself says executors do not load.
// "" for any other lane, or a path that cannot travel as one word.
func brainRulesPath(lane *jsonval.Jval, workdir string) string {
	if c := lanes.Field(lane, "checkout"); c == nil || c.Tostring() != "{brain}" || vdSpace(workdir) {
		return ""
	}
	return workdir + "/CLAUDE.md"
}

// brainerHiddenPlugins is the plugin sources a lane that names `keep` leaves out of its brainer's first turn: a brainer hides only
// plugins (their tools and skill listings cost ~16k tokens of its first turn) and denies nothing.
func brainerHiddenPlugins(sources []lanes.VdMCPSource, keep []string) []string {
	var out []string
	for _, t := range sources {
		if t.Plugin != "" && !slices.Contains(keep, t.Name) {
			out = append(out, t.Plugin)
		}
	}
	return out
}

// executorSettings is the JSON of a claude executor's one `--settings` file, the declared tool sources gated by the lane's `mcp`
// object: {"<source>": "read"} loads it with the outward tools denied, "send" leaves them callable, "brainer" keeps it for the
// brainer alone. Absent, or "brainer", an executor does not load it. reviewerJD is claudeDoc's.
func executorSettings(compact string, sources []lanes.VdMCPSource, exclude string, lane *jsonval.Jval, reviewerJD ...bool) string {
	var hide, deny []string
	var denied []map[string]string
	for _, t := range sources {
		mode := ""
		if v := lanes.Field(lanes.Field(lane, "mcp"), t.Name); v != nil && v.Kind == jsonval.VStr {
			mode = v.S
		}
		if mode == "" || mode == "brainer" {
			if t.Plugin != "" {
				hide = append(hide, t.Plugin)
			}
			if t.Server != "" {
				denied = append(denied, map[string]string{"serverName": t.Server})
			}
		} else if mode != "send" { // "read", and any word that is not "send": the safe reading
			deny = append(deny, t.Outward...)
		}
	}
	m := claudeDoc(compact, exclude, hide, denied, deny, reviewerJD...)
	m["hooks"].(map[string]any)["PermissionRequest"] = []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "echo " + shq(denyPrompt), "timeout": 5}}}}
	return settingsJSON(m)
}

// denyPrompt answers every permission prompt of an executor: nobody is at its pane, and one opened by a background agent waits for
// good (an hour, 2026-12-25). Never a brainer's: a person sits there.
const denyPrompt = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Nobody can approve here: rewrite the command so that it needs no approval, or report blocked."}}}`

// compactFile is the standing instructions file of a session's compaction summary for a role ("brainer" or "executor"): text a
// person edits.
func compactFile(brain, role string) string { return brain + "/lib/compact/" + role + ".md" }

// compactHooks registers the PreCompact hook: Claude Code takes the stdout of one that exits 0 as the instructions of the
// summary, manual and auto, and `/compact <text>` still counts. A file that cannot be read says nothing and never blocks.
func compactHooks(file string) map[string]any {
	cmd := map[string]any{"type": "command", "command": "cat " + shq(file) + " 2>/dev/null || true", "timeout": 5}
	return map[string]any{"PreCompact": []any{map[string]any{"hooks": []any{cmd}}}}
}

func settingsJSON(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

// What no claude brainer of any lane used in the 30 days to 2026-12-23 (setup/compactacion-todos-los-brainers), left out of
// every brainer's first turn. A deny adds up across settings files and a lane cannot undo one, so a thing a single lane used is
// never here: it is switched off, where unused, in brain/<lane>/.claude/settings.json.
var brainerDeadConnectors = []string{"Asana", "Box", "Canva", "Claude Data", "Excalidraw", "Figma", "Gmail", "Google Calendar",
	"Google Docs", "Google Drive", "Google Sheets", "Google Slides", "HubSpot", "Intercom", "Microsoft 365", "monday.com", "Notion",
	"Ramp", "Slack"}

var brainerDeadEngram = []string{"capture_passive", "compare", "consolidate", "current_project", "doctor", "list_projects", "pin",
	"review", "save_prompt", "session_end", "session_finalize", "session_start", "suggest_topic_key", "unpin"}

var brainerDeadListings = []string{"EnterPlanMode", "ExitPlanMode", "EnterWorktree", "ExitWorktree", "NotebookEdit", "PublishPlugin",
	"SavePlugin", "RemoteTrigger", "PushNotification", "McpTaskCheck", "mcp__claude-code-remote", "Agent(statusline-setup)",
	"Agent(jd-fix-agent)"}

var brainerDeadSkills = []string{"agent-browser", "herdr", "issue-creation", "anthropic-skills:built-in-browser",
	"anthropic-skills:chrome-browser", "claude-approvals", "code-review", "eval-builder", "fewer-permission-prompts", "init",
	"keybindings-help", "loop", "plugin-authoring", "run", "schedule", "security-review", "ship", "simplify", "steward",
	"update-config", "workflow-authoring", "batch", "debug", "deep-research", "design-sync", "doctor", "run-skill-generator",
	"verify"}

// brainerSettings is a claude brainer's `--settings` file: claudeDoc plus the lists above, the plugins no lane used, and no
// summary computed ahead of a compaction (it stays queued in the context: 83.6k against 59.7k, measured in diseno.md).
func brainerSettings(compact string, hide []string) string {
	deny := slices.Clone(brainerDeadListings)
	for _, t := range brainerDeadEngram {
		deny = append(deny, "mcp__engram__mem_"+t)
	}
	var denied []map[string]string
	for _, c := range brainerDeadConnectors {
		denied = append(denied, map[string]string{"serverName": "claude.ai " + c})
	}
	m := claudeDoc(compact, "", append([]string{"engram@engram", "weekly-status@synced"}, hide...), denied, deny)
	skills := m["skillOverrides"].(map[string]string)
	delete(skills, "anthropic-skills:docs") // two lanes invoked it; an executor still hides it
	for _, s := range brainerDeadSkills {
		skills[s] = "off"
	}
	m["precomputeCompactionEnabled"] = false
	m["autoMemoryEnabled"] = false
	var pages []any
	for page := 1; page <= 4; page++ {
		pages = append(pages, map[string]any{"type": "command", "command": `"$CLAUDE_PROJECT_DIR/../bin/ledger" hook ` + strconv.Itoa(page)})
	}
	m["hooks"].(map[string]any)["SessionStart"] = []any{map[string]any{"matcher": "startup|resume|clear|compact", "hooks": pages}}
	return settingsJSON(m)
}

// claudeDoc is the content of a claude executor's or brainer's one `--settings` file: the last `--settings` on a line wins,
// they do not merge (measured), so the listings left out (and the plugins in hide), the brainer rules excluded (exclude, "" for
// none) and the denied servers and tools travel in the same file.
//
// reviewerJD is given for a reviewer only, true when its review declares judgment-day, and takes out what a reviewer never uses.
// MEASURED 2026-12-22 (`claude -p`, haiku, the pstack and ponytail plugins): the skill descriptions were ~8k tokens of the first
// turn (a reviewer is told each skill by name, and skillOverrides does not reach a plugin's skills), the claude.ai connectors ~6k
// (no reviewer called one), and ponytail's session-start mode text ~1.3k (the reviewer runs ponytail-review, a skill, not the mode).
func claudeDoc(compact, exclude string, hide []string, denied []map[string]string, deny []string, reviewerJD ...bool) map[string]any {
	plugins := map[string]bool{}
	for _, p := range append(slices.Clone(vdHiddenPlugins), hide...) {
		plugins[p] = false
	}
	skills := map[string]string{}
	for _, s := range vdHiddenSkills {
		skills["anthropic-skills:"+s] = "off"
	}
	m := map[string]any{"enabledPlugins": plugins, "skillOverrides": skills, "hooks": compactHooks(compact)}
	if len(reviewerJD) > 0 {
		m["skillListingMaxDescChars"] = 1
		m["env"] = map[string]string{"ENABLE_CLAUDEAI_MCP_SERVERS": "false", "PONYTAIL_DEFAULT_MODE": "off"}
		dead := vdReviewerDeadAgents
		if !reviewerJD[0] {
			dead = slices.Concat(dead, vdJudges)
		}
		for _, n := range dead {
			deny = append(deny, "Agent("+n+")")
		}
	}
	if len(denied) > 0 {
		m["deniedMcpServers"] = denied
	}
	if len(deny) > 0 {
		m["permissions"] = map[string][]string{"deny": deny}
	}
	if exclude != "" {
		m["claudeMdExcludes"] = []string{exclude}
	}
	return m
}

// vdReviewerDeadAgents are the agent listings no reviewer launched in 818 reviewer transcripts, the review brief and the shared
// rules do not name, and a reviewer (which changes nothing) has no use for. The judges go too when the review does not declare
// judgment-day. What a reviewer does use stays: the explorers, general-purpose, the lane specialists, comment-sicko.
var vdReviewerDeadAgents = []string{"Plan", "claude", "claude-code-guide", "statusline-setup", "jd-fix-agent",
	"pstack:effort-low", "pstack:effort-medium", "pstack:effort-high", "pstack:effort-xhigh", "pstack:effort-max",
	"pstack:poteto-agent", "pstack:poteto-agent-low", "pstack:poteto-agent-medium", "pstack:poteto-agent-high", "pstack:poteto-agent-xhigh", "pstack:poteto-agent-max",
	"pstack:thermo-nuclear-review-subagent", "pstack:thermo-nuclear-code-quality-review-subagent"}

var vdJudges = []string{"jd-judge-a", "jd-judge-b"}

// executorSettingsFile is where a run keeps it: the JSON would take ~700 B of a launch line, which a tty holds 1024 B of
// (piPluginsLineCheck), so the line carries the path and the file is written at launch (settingsArm).
func executorSettingsFile(rundir string) string { return rundir + "/executor-settings.json" }

// settingsArgs adds it to a fresh claude launch; the brainer rules are excluded only in a worktree (a workdir with no worktree
// holds no CLAUDE.md). A path that cannot travel as one word leaves the listings in rather than refusing the launch.
func (d *dsp) settingsArgs() {
	d.settingsFile, d.settingsDoc = "", ""
	if d.agent != "claude" {
		return
	}
	lane := d.vdLaneObj(d.proj)
	exclude := ""
	if d.wantWT {
		exclude = brainRulesPath(lane, d.intendedWorkdir())
	}
	file := executorSettingsFile(d.intendedWorkdir() + "/.hw/" + d.hwRun)
	if vdSpace(file) {
		d.Warn("the executor's settings file cannot be passed as one word (" + file + " has whitespace): this executor starts with every skill listed")
		return
	}
	var reviewerJD []bool
	if d.independentReviewer() != "" {
		reviewerJD = []bool{d.reviewMode() == "judgment-day"}
	}
	d.settingsFile, d.settingsDoc = file, executorSettings(compactFile(d.c.Brain, "executor"), d.c.T.Sources, exclude, lane, reviewerJD...)
	d.agentArgs = vdJoinArg(d.agentArgs, "--settings "+file)
	if exclude != "" {
		d.Info("brainer rules left out of this worktree's context: " + exclude)
	}
}

// sddRemoved is the one warning for the removed spec-driven flow (setup/decisions.md, 2026-11-16); each surface (flag, brief
// key, re-task flag, re-task brief) names itself in `what`. A warning, never a refusal: the old briefs still carry `sdd:`.
func sddRemoved(what string) string {
	return what + " — spec-driven development was removed from hw, so it is ignored"
}

// retiredBodyTokens is the one table of removed mechanisms a brief BODY may still name (briefs are written by copying older
// ones, so a retired instruction travels). The next removal adds a row here, not code.
var retiredBodyTokens = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`--sdd\b|\bsdd:`), "--sdd"},
}

// retiredBodyWarnings is one warning per brief-body line that names a retired token outside a fenced code block, with its
// line number. The frontmatter is not the body (its `sdd:` has its own warning). A warning, never a refusal.
func retiredBodyWarnings(brief string) []string {
	data, err := os.ReadFile(brief)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	start := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				start = i + 1
				break
			}
		}
	}
	var out []string
	fence := false
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		for _, t := range retiredBodyTokens {
			if t.re.MatchString(lines[i]) {
				out = append(out, sddRemoved("brief line "+strconv.Itoa(i+1)+" names "+t.what)+": delete it from the brief")
			}
		}
	}
	return out
}

// sandboxRemoved is the one message for the removed Seatbelt option: a dispatch that asked for confinement must not run without it.
func sandboxRemoved(what string) string {
	return what + " was removed: hw no longer runs an executor under a Seatbelt profile (setup/decisions.md, 2026-11-16). Dispatch without it. NOTHING was built."
}
