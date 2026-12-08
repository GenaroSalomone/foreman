package main

// The Antigravity CLI (`agy`) as an executor vendor, beside claude and pi (the operator's order of 2026-11-28; setup/decisions.md).
//
// Everything foreman hands an agy executor rides ONE per-run agy plugin, <workdir>/.hw/<run>/agy/foreman:
//   - hooks.json      setup/guards/agy_hook.py on PreToolUse (every Claude PreToolUse hook that applies, the brain guard
//                     through --plugin when a claude executor would get --plugin-dir), PreInvocation (the session, the
//                     inputs' sha256 — the processed proof — and a queued ruling) and Stop (the turn end);
//   - rules/          the executor rules a claude executor loads by traversal, generated from those files at launch.
// engram is not in it: agy loads a plugin's MCP servers only after its login is read (agyEngramCheck).
// The worktree gets one file, .agents/plugins.json, naming that directory, and the checkout's info/exclude names it.
// MEASURED on agy 1.5.19 (docs/antigravity-vendor.md): the plugin a workspace plugins.json names must sit INSIDE the
// workspace (one outside is logged "escapes workspace root" and runs no hook), which is why it lives under <workdir>/.hw;
// a hook's deny holds under --dangerously-skip-permissions. agy 1.5.19 failed closed on a hook's non-zero exit, bad JSON and
// timeout; agy >= 1.5.25 FAILS OPEN on them (MEASURED 2026-12-07, a workspace plugin), so agy_hook.py pre answers its own deny
// inside agyPreBudget.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	agyVendor = "antigravity" // the --agent word and the lane's vendor
	agyExe    = "agy"         // the executable, herdr's kind and hc's agent name
)

// agyModelsFallback is the roster of `agy models` on agy 1.5.25 (2026-12-07), used ONLY when agy cannot be asked (agyRoster):
// the live roster is what a dispatch checks --model against and takes its default from, because a static list went stale once in
// 8 days (1.5.19 → 1.5.25 dropped gemini-3.8-flash-* and the Claude/GPT slugs) and refused every default dispatch at launch.
var agyModelsFallback = []string{"gemini-4-hydrogen-low", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-high", "gemini-4-hydrogen-xhigh"}

// agyAsk runs `agy <args>` and returns its stdout and whether it ran clean; a variable so tests answer it without agy.
var agyAsk = func(args ...string) (string, bool) {
	r := extRun(extCall{Name: agyExe, Args: args, Timeout: 30 * time.Second})
	return r.Out, r.RC == 0
}

// agyListedSlugs reads the slugs of `agy models` output: the first tab-separated field of each line that has one (agy's
// "Fetching available models..." line has none).
func agyListedSlugs(out string) []string {
	var slugs []string
	for _, ln := range strings.Split(out, "\n") {
		if slug, _, ok := strings.Cut(ln, "\t"); ok && strings.TrimSpace(slug) != "" {
			slugs = append(slugs, strings.TrimSpace(slug))
		}
	}
	return slugs
}

// agyRoster is the models agy lists, and where they came from. `agy models` goes to the network (~2 s), so the answer is kept
// per agy version in <XDG_CACHE_HOME or ~/.cache>/hw/agy-models (first line the version, then one slug a line); a dry run reads
// that file and never writes it. When agy cannot be asked (no agy, no version, no slugs) the roster is agyModelsFallback and
// asked is false.
func agyRosterOf(env func(string) string, dry bool) (roster []string, src string, asked bool) {
	ver, ok := agyAsk("--version")
	ver = strings.TrimSpace(ver)
	if !ok || ver == "" {
		return agyModelsFallback, "the static fallback roster (agy could not be asked for its version)", false
	}
	cache := orDefaultStr(env("XDG_CACHE_HOME"), env("HOME")+"/.cache") + "/hw/agy-models"
	if body, err := os.ReadFile(cache); err == nil {
		head, rest, _ := strings.Cut(string(body), "\n")
		if slugs := strings.Fields(rest); head == ver && len(slugs) > 0 {
			return slugs, "`agy models` of agy " + ver + " (cached)", true
		}
	}
	out, ok := agyAsk("models")
	slugs := agyListedSlugs(out)
	if !ok || len(slugs) == 0 {
		return agyModelsFallback, "the static fallback roster (`agy models` of agy " + ver + " gave no roster)", false
	}
	if !dry {
		os.MkdirAll(filepath.Dir(cache), 0o755)
		os.WriteFile(cache, []byte(ver+"\n"+strings.Join(slugs, "\n")+"\n"), 0o644)
	}
	return slugs, "`agy models` of agy " + ver, true
}

// agyCheapest is the listed gemini slug of the lowest level (low < medium < high < xhigh; a slug naming none counts as
// agyDefaultEffort), the first listed among equals; "" when agy lists no gemini slug.
func agyCheapest(roster []string) string {
	best := ""
	for _, slug := range roster {
		if strings.HasPrefix(slug, "gemini-") && (best == "" || agyLevelRank(slug) < agyLevelRank(best)) {
			best = slug
		}
	}
	return best
}

// agyTopTier is the slug an agy BRAINER runs on (the setup brainer's ruling of 2026-12-07: its judgment drives every lane, so it
// is not the cheapest): the first listed gemini slug at agyDefaultEffort, today gemini-4-hydrogen-high, which is agy's own
// default (xhigh is the effort an operator asks for, never a default); a roster with none at that level gives its highest.
func agyTopTier(roster []string) string {
	best := ""
	for _, slug := range roster {
		switch {
		case !strings.HasPrefix(slug, "gemini-"):
		case agyLevelRank(slug) == agyLevelRank(""):
			return slug
		case best == "" || agyLevelRank(slug) > agyLevelRank(best):
			best = slug
		}
	}
	return best
}

// agyLevelRank orders a slug by the level it carries (low < medium < high < xhigh; none counts as agyDefaultEffort).
func agyLevelRank(slug string) int {
	return strings.Index("low medium high xhigh", orDefaultStr(agySlugLevel(slug), agyDefaultEffort))
}

// THE DEFAULT is the cheapest gemini slug agy lists (setup/decisions.md 2026-11-29: test agy on the cheapest model): agy's own
// default, gemini-4-hydrogen-high (MEASURED 2026-11-28, a headless `agy -p` with no --model, transcript step 1), spent the
// account's Gemini quota on a probe (429, ~138 h). The slug carries its level, so no --effort is added; agyDefaultEffort is the
// level of a slug that names none. The non-Gemini slugs agy bills run only when the operator asks, and so does any dearer
// Gemini slug: an explicit --model always wins.
const agyDefaultEffort = "high"

// canonVendor is hw's vendor word for the agent name herdr and hc publish: `agy` is antigravity (vendorExe's inverse).
func canonVendor(v string) string {
	if v == agyExe {
		return agyVendor
	}
	return v
}

// agySlugLevel is the reasoning level an agy slug carries in its name ("gemini-3.8-flash-low" → "low"), "" when none.
func agySlugLevel(slug string) string {
	for _, l := range []string{"xhigh", "high", "medium", "low"} {
		if strings.HasSuffix(slug, "-"+l) {
			return l
		}
	}
	return ""
}

// agyAccountNote: agy has one Google login per machine and no profile flag (`agy --help`, 1.5.19), so --account maps to nothing.
func agyAccountNote(v string) string {
	if v != agyVendor {
		return ""
	}
	return " (agy's own Google login: it has no profile flag, so no --account maps onto it)"
}

// aOrAn is the article before a vendor word in a sentence.
func aOrAn(w string) string {
	if w != "" && strings.ContainsRune("aeiou", rune(w[0])) {
		return "an " + w
	}
	return "a " + w
}

// vendorExe is the program a vendor runs as: the vendor word itself, except antigravity's `agy`.
func vendorExe(v string) string {
	if v == agyVendor {
		return agyExe
	}
	return v
}

// agyBuildArgs is the antigravity arm of buildAgentArgs.
func (d *dsp) agyBuildArgs(perm string) {
	// Refused until proven (brainer's ruling, 2026-11-28): hw has no reader that proves a skill ran in an agy transcript, so
	// a review, or a brief's own plugins:, would close on gates that cannot read it. A build's review: list stays: the
	// builder runs no review skill, and the independent review that list is for runs on claude (hw review).
	if d.vdBriefKind() == "review" {
		d.die("--agent antigravity cannot run a kind: review brief: no reader proves from an agy transcript that a review skill ran, so its gates could not close. Dispatch it with --agent claude. NOTHING was built.")
	}
	if p := pluginsOfValue(d.briefDecl("plugins")); len(p) > 0 {
		d.die("--agent antigravity cannot load the brief's plugins: (" + strings.Join(p, ", ") + "): agy has no per-session plugin flag hw has proved, and no reader proves their skills ran. Drop plugins: or use --agent claude. NOTHING was built.")
	}
	if perm == "skip" {
		d.agentArgs = "--dangerously-skip-permissions"
	}
	roster, rosterSrc, asked := agyRosterOf(d.env, d.dispatchDry)
	if !asked {
		d.warn("antigravity: " + rosterSrc + ": --model is checked against a list that may be stale")
	}
	if d.model == "" {
		if d.model = agyCheapest(roster); d.model == "" {
			d.die("antigravity: " + rosterSrc + " lists no gemini-* slug (" + strings.Join(roster, " ") + "), so there is no default model. Nothing was built or sent.")
		}
		d.modelSrc = "default; the cheapest gemini slug of " + rosterSrc + " (setup/decisions.md 2026-11-29)"
	}
	if !has(roster, d.model) {
		d.die("antigravity --model must be one of " + rosterSrc + ": " + strings.Join(roster, " ") + " (got: " + d.model + "). A Claude alias (opus, sonnet) or a provider/id is another vendor's form, and a slug an older agy listed may be gone. Nothing was built or sent.")
	}
	if !strings.HasPrefix(d.model, "gemini-") {
		d.die("antigravity --model " + d.model + " is a model agy bills that is not Gemini: foreman runs it only when the operator asks for it (setup/decisions.md 2026-11-28). Dispatch a gemini-* slug of `agy models`, or --agent claude. Nothing was built or sent.")
	}
	d.agentArgs += " --model " + d.model
	if msg := effortRefusal(d.agent, d.effort); msg != "" {
		d.die(msg)
	}
	// a slug that names its level already carries it: a different --effort is refused, and no --effort is added
	lvl := agySlugLevel(d.model)
	if lvl != "" && d.effort != "" && d.effort != lvl {
		d.die("antigravity --model " + d.model + " carries the level " + lvl + " in its name, and --effort asks " + d.effort + ": which one agy applies was not measured. Pick the slug of the level you want (`agy models`), or drop --effort. Nothing was built or sent.")
	}
	if d.effort == "" {
		d.effort, d.effortSrc, _ = d.effortDeclaredDefault()
	}
	if lvl == "" {
		d.agentArgs += " --effort " + d.effort
	}
}

// agyHwRun is the run dir the receipts use, where agy_hook.py writes agy-session.json and agy-inputs.jsonl.
func (l *lch) agyHwRun() string { return l.workdir() + "/.hw/" + l.runID() }

// agyRunDir is the directory plugins.json names: the run's agy plugin lives in it.
func (l *lch) agyRunDir() string { return l.agyHwRun() + "/agy" }

// agyTrustWords is the session-only setting that keeps agy's "Do you trust this folder?" screen (MEASURED: a fresh folder
// opens on it, blocked) off a launch, without writing the operator's settings.json.
func agyTrustWords(cwd string) []string {
	b, _ := json.Marshal(map[string][]string{"trustedWorkspaces": {cwd}})
	return []string{"--settings", string(b)}
}

// agyPreTimeout is the timeout (s) hooks.json registers for the PreToolUse hook, and agyPreBudget the whole answer agy_hook.py pre
// gives inside it (--budget). agy >= 1.5.25 lets a hook through that reached no verdict, a timeout included (MEASURED
// 2026-12-07), so the translator's own deny has to arrive first: one constant, the budget derived from the timeout.
const (
	agyPreTimeout = 180
	agyPreBudget  = agyPreTimeout - 30
)

// agyHookCommand is one hooks.json command: the translator in the dispatching checkout, with its mode and plugins.
func (l *lch) agyHookCommand(mode string) string {
	cmd := "python3 -I " + l.vdRoot() + "/setup/guards/agy_hook.py " + mode
	if mode == "pre" && l.brainGuardOn() {
		cmd += " --plugin " + l.brainGuardClaudePlugin()
	}
	if mode == "pre" {
		cmd += " --budget " + strconv.Itoa(agyPreBudget)
	}
	return cmd
}

// agyRuleSources are the files a claude executor in cwd loads as its rules, in Claude Code's order: the user's
// CLAUDE.md, then CLAUDE.md and .claude/CLAUDE.md of every directory from / down to cwd, then the lane's executor rules
// when cwd has no .claude/CLAUDE.md of its own (laneRules links it there for claude).
func (l *lch) agyRuleSources(cwd string) []string {
	return agyRuleSourcesOf(l.env, l.c.brain, l.proj, cwd)
}

// agyRuleSourcesOf is agyRuleSources for any launcher: an executor's (lch) or a brainer's (brainRun).
func agyRuleSourcesOf(env func(string) string, brain, proj, cwd string) []string {
	cfg := orDefaultStr(env("CLAUDE_CONFIG_DIR"), env("HOME")+"/.claude")
	out := []string{}
	add := func(p string) {
		if isFile(p) && !has(out, p) {
			out = append(out, p)
		}
	}
	add(cfg + "/CLAUDE.md")
	var dirs []string
	for d := filepath.Clean(cwd); ; d = filepath.Dir(d) {
		dirs = append([]string{d}, dirs...)
		if d == filepath.Dir(d) {
			break
		}
	}
	for _, d := range dirs {
		add(filepath.Join(d, "CLAUDE.md"))
		add(filepath.Join(d, ".claude", "CLAUDE.md"))
	}
	if lane := laneRulesFile(brain, proj); lane != "" && !isFile(filepath.Join(cwd, ".claude", "CLAUDE.md")) {
		add(lane)
	}
	return out
}

// agyRuleMax is a rule file's body under agy's 24,000-byte cap per file (its rules doc: a bigger file is demoted to a
// path pointer), with room for the generated header; a source is split at line boundaries into as many files as it needs.
const agyRuleMax = 22800

// agyRuleChunks splits text at line boundaries into pieces of at most max bytes (a single longer line is cut).
func agyRuleChunks(text string, max int) []string {
	var out []string
	var b strings.Builder
	for _, ln := range strings.SplitAfter(text, "\n") {
		for len(ln) > max {
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
			out = append(out, ln[:max])
			ln = ln[max:]
		}
		if b.Len()+len(ln) > max {
			out = append(out, b.String())
			b.Reset()
		}
		b.WriteString(ln)
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

// agyRuleFile is one generated rules/ file of an agy plugin.
type agyRuleFile struct {
	name string
	body []byte
}

// agyRuleFiles is the plugin's rules/ for the given sources, in order: every source split under agyRuleMax, each part an
// always_on rule naming where it came from (an executor's plugin and a brainer's are generated the same way).
func agyRuleFiles(sources []string) []agyRuleFile {
	var out []agyRuleFile
	for _, src := range sources {
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		for i, chunk := range agyRuleChunks(string(data), agyRuleMax) {
			head := "---\ntrigger: always_on\n---\n<!-- generated by hw at launch from " + src + " (part " + strconv.Itoa(i+1) + "); edit the source, never this copy -->\n"
			out = append(out, agyRuleFile{strconv.Itoa(101+len(out)) + ".md", []byte(head + chunk)})
		}
	}
	return out
}

// agyPrepare writes the run's agy plugin and the worktree's .agents/plugins.json, and names the latter in the checkout's
// info/exclude. false (with a warning) when a file could not be written: agy would start with no guard.
func (l *lch) agyPrepare(cwd string) bool {
	plug := l.agyRunDir() + "/foreman"
	put := func(p string, data []byte) bool {
		if l.fs.mkdirAll(filepath.Dir(p)) != nil || l.fs.write(p, data, 0o644) != nil {
			l.warn("could not write " + p + ": the antigravity executor would start without foreman's hooks or rules")
			return false
		}
		return true
	}
	putJSON := func(p string, v any) bool {
		b, _ := json.MarshalIndent(v, "", "  ")
		return put(p, append(b, '\n'))
	}
	hooks := map[string]any{"foreman": map[string]any{
		"PreToolUse":    []any{map[string]any{"matcher": agyHookMatcher, "hooks": []any{map[string]any{"type": "command", "command": l.agyHookCommand("pre"), "timeout": agyPreTimeout}}}},
		"PreInvocation": []any{map[string]any{"type": "command", "command": l.agyHookCommand("invocation"), "timeout": 60}},
		"Stop":          []any{map[string]any{"type": "command", "command": l.agyHookCommand("stop"), "timeout": 60}},
	}}
	if !putJSON(plug+"/plugin.json", map[string]string{"name": "foreman"}) || !putJSON(plug+"/hooks.json", hooks) {
		return false
	}
	rules := agyRuleFiles(l.agyRuleSources(cwd))
	n := len(rules)
	for _, r := range rules {
		if !put(plug+"/rules/"+r.name, r.body) {
			return false
		}
	}
	// THE LANE'S SPECIALISTS, SKILLS AND THE CHEAP EXPLORER, as the plugin's own agents/ and skills/ (agy reads no .claude/agents and
	// no .claude/skills, MEASURED 1.5.20/1.5.25: only a plugin's). The worktree's .claude (a repo-less lane has the brain's linked there
	// at launch) and the brief's `skills:` become the plugin's; the explorer is hw's own role file.
	agents := agyAgentFiles(filepath.Join(cwd, ".claude", "agents"))
	skills := agySkillFiles(append(agySkillsIn(filepath.Join(cwd, ".claude", "skills")), l.briefSkills()...))
	extras := append(append(agents, skills...), agyExplorerFile(l.explorer())...)
	for _, f := range extras {
		if !put(plug+"/"+f.name, f.body) {
			return false
		}
	}
	nAgents, nSkills := len(agents), agyCountSkills(skills)
	// the pointer last: a worktree never names a plugin that is not whole
	if !putJSON(cwd+"/.agents/plugins.json", map[string]any{"entries": []any{map[string]string{"path": l.agyRunDir()}}}) {
		return false
	}
	l.receipt("agy_plugin", plug, "hooks.json, rules/ ("+strconv.Itoa(n)+" files from the CLAUDE.md chain), agents/ ("+strconv.Itoa(nAgents)+" specialists of .claude/agents, "+strconv.Itoa(nSkills)+" skills of .claude/skills and the brief's skills:, and the cheap explorer when its role file reads) — loaded through "+cwd+"/.agents/plugins.json")
	l.agyExclude(cwd)
	return true
}

// agyAgentFiles are the plugin's agents/ for the specialists in dirs (a .claude/agents each; the first directory naming a file
// wins), as agyAgentFile writes them: agy's loader skips a file whose `tools:` is not a list, so only name and description travel.
func agyAgentFiles(dirs ...string) []agyRuleFile {
	var out []agyRuleFile
	seen := map[string]bool{}
	for _, dir := range dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*.md")) // sorted by Glob
		for _, src := range files {
			data, err := os.ReadFile(src)
			if base := filepath.Base(src); err == nil && !seen[base] {
				seen[base] = true
				out = append(out, agyRuleFile{"agents/" + base, []byte(agyAgentFile(strings.TrimSuffix(base, ".md"), string(data)))})
			}
		}
	}
	return out
}

// agySkill is one skill of a plugin's skills/: its name and the directory that holds its SKILL.md.
type agySkill struct{ name, dir string }

// agySkillsIn lists the skills under dir (<dir>/<name>/SKILL.md; an entry may be a link), in name order.
func agySkillsIn(dir string) []agySkill {
	ents, _ := os.ReadDir(dir)
	var out []agySkill
	for _, e := range ents {
		if n := e.Name(); !strings.HasPrefix(n, ".") && isFile(filepath.Join(dir, n, "SKILL.md")) {
			out = append(out, agySkill{n, filepath.Join(dir, n)})
		}
	}
	return out
}

// agySkillFiles are the plugin's skills/ for the given skills, each directory copied whole (a skill carries its scripts and
// references; it is run by reading its SKILL.md, MEASURED), the first skill of a name winning. Copies, not links: the plugin is
// the run's, and what agy reads must not move under it.
func agySkillFiles(skills []agySkill) []agyRuleFile {
	var out []agyRuleFile
	seen := map[string]bool{}
	for _, sk := range skills {
		root, err := filepath.EvalSymlinks(sk.dir)
		if err != nil || seen[sk.name] {
			continue
		}
		seen[sk.name] = true
		filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			rel, rerr := filepath.Rel(root, p)
			if err != nil || rerr != nil {
				return nil
			}
			if e.IsDir() {
				if rel != "." && strings.HasPrefix(e.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if data, rerr := os.ReadFile(p); rerr == nil { // a link to a file is read through
				out = append(out, agyRuleFile{"skills/" + sk.name + "/" + filepath.ToSlash(rel), data})
			}
			return nil
		})
	}
	return out
}

// agyCountSkills is how many skills the files of agySkillFiles make (one SKILL.md each).
func agyCountSkills(files []agyRuleFile) int {
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f.name, "/SKILL.md") && strings.Count(f.name, "/") == 2 {
			n++
		}
	}
	return n
}

// agyExplorerFile is cheap-explorer as the plugin's agents/ file, none when hw's role file is missing or malformed. Its `model:`
// is dropped, so the subagent runs on the executor's own model: MEASURED agy 1.5.25, no `model:` ran on the parent's slug
// (gemini-4-hydrogen-low), and `model: flash` under a high parent ran on gemini-4-hydrogen-tiered-high, neither cheap nor
// the parent's. An executor's default model is the cheapest slug listed, so the inherited one is the cheap tier.
func agyExplorerFile(x explorerSrc) []agyRuleFile {
	if _, ok := x.roleParse(); !ok {
		return nil
	}
	data, _ := os.ReadFile(x.roleFile())
	return []agyRuleFile{{"agents/" + explorerName + ".md", []byte(agyAgentFile(explorerName, string(data)))}}
}

// briefSkills are the skills a brief's `skills:` names, resolved where the executor would find them (its work dir, the lane's
// checkout, the account's user-level skills): a Claude executor loads them from there, an agy one from its plugin. A revive carries
// no brief and so none.
func (d *dsp) briefSkills() []agySkill {
	if d.brief == "" {
		return nil
	}
	var out []agySkill
	for _, l := range strings.Split(brBriefDeclares(d.brief), "\n") {
		if f := strings.SplitN(l, "\t", 2); f[0] == "skills" && len(f) == 2 {
			names, _ := parseSecretsValue(f[1])
			for _, n := range names {
				if p, ok := d.skillSource(n); ok {
					out = append(out, agySkill{n, filepath.Dir(p)})
				}
			}
		}
	}
	return out
}

var agyFmKey = regexp.MustCompile(`^([A-Za-z_-]+):`)

// agyAgentFile is a Claude agent definition as an agy one: the frontmatter keeps `name` and `description` with their
// continuation lines (agy's `tools:` is a list and `model:` flash|pro|inherit, Claude's are neither, so they are dropped and agy
// defaults them), the body is the agent's prompt. A definition with no name takes its file's, with no description its name.
func agyAgentFile(stem, text string) string {
	lines := strings.SplitAfter(text, "\n")
	var fm []string
	body, keep, haveName, haveDesc := text, false, false, false
	if strings.TrimSpace(lines[0]) == "---" {
		i := 1
		for ; i < len(lines) && strings.TrimSpace(lines[i]) != "---"; i++ {
			if m := agyFmKey.FindStringSubmatch(lines[i]); m != nil {
				keep = m[1] == "name" || m[1] == "description"
				haveName, haveDesc = haveName || m[1] == "name", haveDesc || m[1] == "description"
			}
			if keep {
				fm = append(fm, strings.TrimSuffix(lines[i], "\n")+"\n")
			}
		}
		body = strings.Join(lines[min(i+1, len(lines)):], "")
	}
	if !haveName {
		fm = append([]string{"name: " + stem + "\n"}, fm...)
	}
	if !haveDesc {
		fm = append(fm, "description: "+stem+"\n")
	}
	return "---\n" + strings.Join(fm, "") + "---\n" + body
}

// agyHookMatcher sends EVERY agy tool call to agy_hook.py (agy reads "*" as all, MEASURED): the translator decides, and a
// tool it does not know is denied there, never allowed by not being asked.
const agyHookMatcher = "*"

// agyExclude names .agents/plugins.json in the checkout's info/exclude (every worktree of it shares the file), once,
// unless git tracks it — then git status shows hw's copy, and the warning says so.
func (l *lch) agyExclude(cwd string) {
	if o, rc := l.git(false, cwd, "ls-files", "--", ".agents/plugins.json"); rc == 0 && strings.TrimSpace(o) != "" {
		l.warn(cwd + " tracks its own .agents/plugins.json: hw's copy replaced it for this run and git status will show it")
		return
	}
	out, rc := l.git(false, cwd, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	ex := trimNL(out)
	if rc != 0 || ex == "" {
		return // not a checkout: nothing to exclude from
	}
	l.fs.mkdirAll(filepath.Dir(ex))
	if !l.excludeHas(ex, "/.agents/plugins.json") {
		l.fs.appendTo(ex, []byte("/.agents/plugins.json\n"), 0o644)
	}
}

// agyEngramCheck is engramProxyArgs for antigravity: agy loads no MCP server from a per-run plugin in an interactive
// start (MEASURED: "Not reloading plugin MCP servers: … not logged into Antigravity"), so engram is the global
// mcp_config.json entry install.sh registers, the label proxy with no --label (it reads ENGRAM_PROJECT, which hw sets on
// the pane). A launch without that entry is refused: an executor told to mem_save would have no engram.
func (d *dsp) agyEngramCheck(proxy, label string) {
	file := orDefaultStr(d.env("AGY_CONFIG_DIR"), d.env("HOME")+"/.gemini/config") + "/mcp_config.json"
	var cfg struct {
		MCPServers map[string]struct {
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	b, _ := os.ReadFile(file)
	if json.Unmarshal(b, &cfg) == nil && strings.HasSuffix(cfg.MCPServers["engram"].Command, "/bin/engram-label-proxy") {
		d.engramProxyLine = "the engram server of " + file + " (" + cfg.MCPServers["engram"].Command + ", label " + label + " from ENGRAM_PROJECT)"
		return
	}
	msg := file + " has no engram server through foreman's label proxy, so an antigravity executor would have no engram. Run install.sh (it registers " + proxy + " there)"
	if !d.dispatchDry {
		d.die(msg + ". NOTHING was built.")
	}
	d.warn(msg + ": a launch would refuse")
}

// agySession reads the executor's conversation from the run's agy-session.json (agy_hook.py invocation writes it at the
// first PreInvocation): (id, transcript path), "" until then.
func agySession(runDir string) (string, string) {
	var s struct {
		ConversationID string `json:"conversationId"`
		TranscriptPath string `json:"transcriptPath"`
	}
	b, err := os.ReadFile(runDir + "/agy-session.json")
	if err != nil || json.Unmarshal(b, &s) != nil {
		return "", ""
	}
	return s.ConversationID, s.TranscriptPath
}

// agyAdmitted reports whether the brief's sha256 is among the inputs the executor's own conversation received
// (agy-inputs.jsonl), polling HW_AGY_PROCESSED_WAIT_MS: the `processed` proof, as pi-inputs.jsonl is pi's.
func (l *lch) agyAdmitted(brief string) bool {
	sum := sha256.Sum256([]byte(brief))
	want := hex.EncodeToString(sum[:])
	budget := lrcMillis(l.env("HW_AGY_PROCESSED_WAIT_MS"), 20000)
	for waited := int64(0); ; waited += 1000 {
		if b, err := os.ReadFile(l.agyHwRun() + "/agy-inputs.jsonl"); err == nil && strings.Contains(string(b), want) {
			return true
		}
		if waited >= budget || l.readonly {
			return false
		}
		l.lrcSleep()
	}
}

// agyBriefReceipt is the brief_processed row: whether the brief's bytes reached the executor's own conversation.
func (l *lch) agyBriefReceipt(addr string) {
	const src = "agy-inputs.jsonl (agy_hook.py, PreInvocation lastUserInput)"
	if l.agyAdmitted(l.briefText) {
		l.receipt("brief_processed", "yes — the brief's sha256 is in the executor conversation's inputs", src)
		return
	}
	l.receipt("brief_processed", "unproved — the brief's sha256 is not in agy-inputs.jsonl", src)
	l.warn("the brief's bytes were not found in the antigravity conversation's recorded inputs: a turn opened, but whether it is the brief is unproved. Read it with `hc read " + addr + "`.")
}

// agyHcSession is hcSession for antigravity: the conversation agy_hook.py recorded, with its resume and transcript.
func (l *lch) agyHcSession(addr string) {
	run := l.agyHwRun()
	budget := lrcMillis(l.env("HW_SESSION_WAIT_MS"), 15000)
	sid, tp := "", ""
	for waited := int64(0); ; waited += 1000 {
		if sid, tp = agySession(run); sid != "" || waited >= budget || l.readonly {
			break
		}
		l.lrcSleep()
	}
	if sid == "" {
		l.receipt("session_id", "none — agy's first PreInvocation wrote no agy-session.json within "+strconv.FormatInt(budget/1000, 10)+"s", run+"/agy-session.json")
		l.warn("NO SESSION ID: this conversation is not addressable after the fact, and `hw revive` cannot resume it.")
		return
	}
	l.receipt("session_id", sid, run+"/agy-session.json (agy_hook.py, the executor's first PreInvocation)")
	if tp != "" {
		l.receipt("session_transcript", tp, "the PreInvocation payload's transcriptPath")
	}
	l.receiptResume(sid, agyVendor)
}
