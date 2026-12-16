package main

// The cheap explorer every executor is handed, and the tier table the prompt states: the Go half of
// lib/hw/explorer.sh (_explorer_role_json, _explorer_claude_args,
// _explorer_resolve, _explorer_tier_note), plus _check_top_tier_ceiling and model_is_top_tier. Byte for byte what
// bash prints: the contract goldens come from bash, and a launch under HW_IMPL=go must hand the same words to the
// vendor. pi's arm is t6_pi.go's (the pi directory list the explorer rides in), the rest is here.

import (
	"os"
	"regexp"
	"strings"
)

const (
	// explorerSpace is a space spelt the way JSON reads back as a space: the launch words are split on whitespace.
	explorerSpace       = "\\u0020"
	explorerName        = "cheap-explorer"
	explorerModelClaude = "haiku"
)

// explorerRole is the parsed `_agents/cheap-explorer.md`: its frontmatter and its body.
type explorerRole struct {
	name, description, prompt string
	tools                     []string
}

// explorerSrc is what the explorer functions read: the brain's root (bash's _brain_root) and the lane's pin of
// haiku (model_pins, "" when none). Shared by the dispatch, the launch and the re-task, which hold different types.
type explorerSrc struct{ root, haikuPin, piHome, piModel string } // piHome: pi's agent dir (PI_CODING_AGENT_DIR, else ~/.pi/agent)

func (d *dsp) explorer() explorerSrc {
	return explorerSrc{root: d.vdRoot(), haikuPin: d.modelPinFor(explorerModelClaude), piHome: d.piAgentDir(), piModel: d.piExecutorRoster().explorer}
}

func (x explorerSrc) roleFile() string { return x.root + "/_agents/" + explorerName + ".md" }

var explorerFmKV = regexp.MustCompile(`^([A-Za-z_-]+):\s*(.*)$`)

// roleParse is _explorer_role_json: ok is false on a role file that is missing or malformed.
func (x explorerSrc) roleParse() (explorerRole, bool) {
	data, err := os.ReadFile(x.roleFile())
	if err != nil {
		return explorerRole{}, false
	}
	src := string(data)
	if !strings.HasPrefix(src, "---\n") {
		return explorerRole{}, false
	}
	rest := src[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return explorerRole{}, false
	}
	fm, body := rest[:end], strings.TrimSpace(rest[end+len("\n---\n"):])
	vals := map[string]string{}
	key := ""
	for _, line := range strings.Split(fm, "\n") {
		if kv := explorerFmKV.FindStringSubmatch(line); kv != nil && !strings.HasPrefix(line, " ") {
			key = kv[1]
			v := strings.TrimSpace(kv[2])
			if v == ">" || v == "|" {
				v = ""
			}
			vals[key] = v
		} else if key != "" && strings.TrimSpace(line) != "" {
			vals[key] = strings.TrimSpace(vals[key] + " " + strings.TrimSpace(line))
		}
	}
	for _, need := range []string{"name", "description", "tools"} {
		if vals[need] == "" {
			return explorerRole{}, false
		}
	}
	var tools []string
	for _, t := range strings.Split(vals["tools"], ",") {
		if t = strings.TrimSpace(t); t != "" {
			tools = append(tools, t)
		}
	}
	return explorerRole{name: vals["name"], description: vals["description"], tools: tools, prompt: body}, true
}

// explorerJSONString is python's json.dumps for one string (ensure_ascii), then every space spelt  .
func explorerJSONString(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			sb.WriteString(`\"`)
		case r == '\\':
			sb.WriteString(`\\`)
		case r == '\n':
			sb.WriteString(`\n`)
		case r == '\r':
			sb.WriteString(`\r`)
		case r == '\t':
			sb.WriteString(`\t`)
		case r == '\b':
			sb.WriteString(`\b`)
		case r == '\f':
			sb.WriteString(`\f`)
		case r < 0x20 || r > 0x7e && r < 0xa0 || r == 0x7f:
			sb.WriteString(explorerUEsc(r))
		case r > 0x7e:
			if r > 0xffff {
				r -= 0x10000
				sb.WriteString(explorerUEsc(0xd800 + (r >> 10)))
				sb.WriteString(explorerUEsc(0xdc00 + (r & 0x3ff)))
			} else {
				sb.WriteString(explorerUEsc(r))
			}
		case r == ' ':
			sb.WriteString(explorerSpace)
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

func explorerUEsc(r rune) string {
	const hexd = "0123456789abcdef"
	return `\u` + string([]byte{hexd[r>>12&0xf], hexd[r>>8&0xf], hexd[r>>4&0xf], hexd[r&0xf]})
}

// model is _explorer_model.
func (x explorerSrc) model(vendor string) string {
	switch vendor {
	case "claude":
		if x.haikuPin != "" {
			return x.haikuPin
		}
		return explorerModelClaude
	case "pi":
		return orDefaultStr(x.piModel, piExplorerModel)
	}
	return ""
}

// claudeJSON is _explorer_claude_json: the `--agents` JSON, or "" when the role cannot be read. It is NOT a launch
// word: the launch line is typed, and 2KB of JSON on it broke opus (see explorerClaudeFunction).
func (x explorerSrc) claudeJSON() string {
	r, ok := x.roleParse()
	if !ok {
		return ""
	}
	tools := make([]string, len(r.tools))
	for i, t := range r.tools {
		tools[i] = explorerJSONString(t)
	}
	return `{` + explorerJSONString(r.name) + `:{"description":` + explorerJSONString(r.description) + `,"prompt":` + explorerJSONString(r.prompt) +
		`,"tools":[` + strings.Join(tools, ",") + `],"model":` + explorerJSONString(x.model("claude")) + `}}`
}

// explorerRundirOK is bash's `case "$rundir" in /*/.hw/?*)`: an absolute path with a `/.hw/` segment and something after it.
func explorerRundirOK(rundir string) bool {
	if !strings.HasPrefix(rundir, "/") {
		return false
	}
	j := strings.Index(rundir[1:], "/.hw/")
	return j >= 0 && len(rundir) > 1+j+len("/.hw/")
}

// explorerClaudeFile is _explorer_claude_file: where the JSON lives for a run (rundir is .hw/<run>).
func explorerClaudeFile(rundir string) string { return rundir + "/explorer-agents.json" }

// explorerClaudeFunction is _explorer_claude_function: the shell text typed into the pane so the `claude` herdr types
// carries `--agents "$(cat <file>)"`. herdr single-quotes every word it types, so the substitution has to be the
// shell's own; `command claude` skips the function and runs the real binary.
func explorerClaudeFunction(file string) string {
	return `claude() { command claude --agents "$(cat '` + strings.ReplaceAll(file, `'`, `'\''`) + `')" "$@"; }`
}

// explorerResolve is _explorer_resolve: what the manifest says, decided AFTER the launch words are built and
// checked against them. Sets d.explorerLine and d.explorerInjected.
func (d *dsp) explorerResolve() {
	d.explorerLine, d.explorerInjected, d.explorerArm = "", false, false
	x := d.explorer()
	m := x.model(d.agent)
	switch d.agent {
	case "claude":
		if x.claudeJSON() != "" {
			d.explorerInjected, d.explorerArm = true, true
			d.explorerLine = explorerName + " on " + m + " — claude --agents (JSON from _agents/" + explorerName + ".md in the run directory's explorer-agents.json, read by a shell function typed into the pane; nothing written into the repo)"
		} else {
			d.explorerLine = "NOT INJECTED — " + x.roleFile() + " is missing or malformed, so no --agents reached the launch"
		}
	case "pi":
		d.piExplorerResolve(m) // t6_pi.go
	case agyVendor:
		if _, ok := x.roleParse(); ok {
			d.explorerInjected = true
			d.explorerLine = explorerName + " REGISTERED — agents/" + explorerName + ".md of the run's agy plugin (agy takes no --agents JSON); it runs on the executor's own model, which an agy subagent with no `model:` inherits (docs/antigravity-vendor.md)"
		} else {
			d.explorerLine = "NOT INJECTED — " + x.roleFile() + " is missing or malformed, so no " + explorerName + " reached the run's agy plugin"
		}
	default:
		d.explorerLine = "not applicable — unknown vendor '" + d.agent + "'"
	}
}

// explorerTier is what the prompt's tier note needs of the explorer: its model, how this vendor calls it, and who does the
// defined edits there. ok is false when the explorer is not on this executor.
type explorerTier struct{ model, call, implement string }

func (x explorerSrc) tier(vendor string) (t explorerTier, ok bool) {
	t.model = x.model(vendor)
	switch vendor {
	case "claude":
		if x.claudeJSON() == "" {
			return t, false
		}
		t.call = `the Agent tool with subagent_type "` + explorerName + `"`
		t.implement = `a sonnet subagent (the Agent tool, model "sonnet")`
	case "pi":
		if x.piAgentDirOK() == "" || !x.piSubagentsReady() {
			return t, false
		}
		t.call = `the subagent tool with agent "` + explorerName + `"`
	default:
		return t, false
	}
	return t, true
}

// modelIsTopTier is model_is_top_tier: the top rung of modelTier (opus, fable). Models hw cannot rank are not top tier.
func modelIsTopTier(model string) bool { return modelTier(model) == "3" }

// checkTopTierCeiling is _check_top_tier_ceiling. It holds kind build, and kind design that asked to build (a design
// the executor then implements is a build that chose its own kind: 18 of 39 design briefs ran opus with no reason,
// setup/decisions.md 2026-11-18).
func (d *dsp) checkTopTierCeiling() {
	if d.model == "" || d.reusePane != "" || !modelIsTopTier(d.model) {
		return
	}
	what := "kind=" + d.taskKind
	if d.taskKind == "design" {
		what += " with asked: build"
	}
	why, src := d.topTierWhy, "--top-tier-why"
	if why == "" {
		why, src = briefFmValue("top_tier_why", d.brief), "the brief's top_tier_why"
	}
	if why == "" {
		relaunch := "Launch with --model sonnet (or no --model: a claude executor runs sonnet)"
		if d.taskKind == "design" {
			relaunch = "Launch with --model sonnet, or split it: a consultant is kind: design + asked: investigate, and the build is its own brief"
		}
		d.die("this task is declared " + what + " and " + d.model + " is the top tier. A build implements what was already decided, and the top tier reading files itself is the cost this ceiling exists to stop (road-pace-build ran on opus, kind build, 2026-10-14). NOTHING was built. " + relaunch + ", or, if this build really needs " + d.model + ", say why with --top-tier-why \"<reason>\" or a top_tier_why: line in the brief's frontmatter — it is written to the manifest and the receipt.")
	}
	if strings.Contains(why, "\n") {
		d.die("--top-tier-why must be one line so the manifest and the receipt stay parseable")
	}
	d.topTierWhy = why
	d.topTierLine = d.model + " is top tier on kind " + d.taskKind + " — allowed by " + src + ": " + why
	d.warn("model ceiling: " + d.model + " is the top tier on a " + what + " task; launching on the stated reason: " + why)
}

// checkTopTierDecision is the ceiling's mirror for what is not a build: opus or fable on explore, audit or design must
// name the open decision (`decision:` in the brief, or --model-why), because the top tier is for an uncertainty and this is
// how one is stated. The consultants with no decision named were the ones that produced nothing (setup/decisions.md
// 2026-11-18). A model hw cannot rank is not top tier, so a pi roster id is never refused here.
func (d *dsp) checkTopTierDecision() {
	if d.model == "" || d.reusePane != "" || !modelIsTopTier(d.model) {
		return
	}
	if d.modelWhy != "" || briefFmValue("decision", d.brief) != "" {
		return
	}
	// Who chose the model (modelSrc) and the way out (the floor), composed once. A floor at the top tier refuses a bare
	// --model sonnet whatever chose the model, so its way out is --below-floor-why (review of consult-role-build, R2/R7).
	head := "this task is declared kind=" + d.taskKind + " and " + d.model + " is the top tier, with no open decision named. The top tier is for an uncertainty: a consultant is kind: design + asked: investigate + decision: <what is undecided>, and a task with nothing undecided runs on sonnet."
	lower := "or launch with --model sonnet"
	who, named := "", "Name it with a decision: line in the brief's frontmatter (or --model-why \"<the open decision>\")"
	switch {
	case strings.HasPrefix(d.modelSrc, "default"):
		who, lower = "hw's default for kind "+d.taskKind, "or pass --model sonnet"
	case strings.HasPrefix(d.modelSrc, "floor of "):
		who = d.proj + "'s floor"
	case strings.HasPrefix(d.modelSrc, "lane default for "):
		who, lower = d.proj+"'s lane default", "or pass --model sonnet"
	}
	if who != "" {
		head = who + " is " + d.model + ", the top tier, and no open decision is named. The top tier is for an uncertainty:"
		named = "the brief needs a `decision:` line naming what is undecided (or --model-why \"<the open decision>\")"
	}
	if floor := d.projectModelFloor(d.proj); floor != "" && modelIsTopTier(floor) {
		lower = "or, if this task really must run lower, --model sonnet with --below-floor-why \"<reason>\""
	}
	if who == "" { // the generic wording keeps its order: what was refused, then the way out
		d.die(head + " NOTHING was built. " + named + ", " + lower + ".")
	}
	d.die(head + " " + named + ", " + lower + ". NOTHING was built.")
}

// explorerFor is the explorer's source for a re-task or a revive, which hold no dispatch state: the brain's root and
// the lane's pin of haiku, read from the lane table the way lane_get reads model_pins ("" when the lane pins none).
func (a *app) explorerFor(proj string) explorerSrc {
	x := explorerSrc{root: a.reviveBrainRoot(), piHome: piAgentDirOf(a.getenv), piModel: a.c.t.piRoster().explorer}
	if proj == "" || !a.c.t.known(proj) {
		return x
	}
	data, err := os.ReadFile(a.c.t.file)
	if err != nil {
		return x
	}
	vals, _ := parseStream(data)
	if len(vals) == 0 {
		return x
	}
	if v, ok := nextPath(vals[0], "lanes", proj, "model_pins", explorerModelClaude); ok && v.kind == vStr {
		x.haikuPin = v.s
	}
	return x
}
