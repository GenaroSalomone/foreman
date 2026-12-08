package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// agyStubRoster answers agy for the test: `agy --version` is ver, `agy models` lists slugs (after agy's own "Fetching" line); the
// number of `agy models` calls is counted. ver "" is an agy that cannot be run.
func agyStubRoster(t *testing.T, ver string, slugs ...string) *int {
	t.Helper()
	orig, asked := agyAsk, 0
	agyAsk = func(args ...string) (string, bool) {
		switch {
		case ver == "":
			return "", false
		case args[0] == "--version":
			return ver + "\n", true
		}
		asked++
		out := "Fetching available models...\n"
		for _, s := range slugs {
			out += s + "\tName of " + s + "\n"
		}
		return out, true
	}
	t.Cleanup(func() { agyAsk = orig })
	return &asked
}

// the roster agy 1.5.25 lists, plus the non-Gemini slugs older agys billed (to keep the refusal of those under test)
var agyTestRoster = []string{"gemini-4-hydrogen-high", "gemini-4-hydrogen-xhigh", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-low", "claude-sonnet-4-6", "gpt-oss-120b-medium"}

// antigravity on the herdr app: the executable is `agy` (not the vendor word), the workdir is trusted for this session only,
// and the brief is the first turn through -i (agy takes no positional prompt). MEASURED on agy 1.5.19 (docs/antigravity-vendor.md).
func TestHCAntigravityLaunchesAgyTrustedWithTheBriefAsItsFirstTurn(t *testing.T) {
	l, _ := hcFake(t, map[string]string{"HC_TERMINAL_ID": "t0"})
	l.agent, l.agentArgs, l.briefText = agyVendor, "--dangerously-skip-permissions", "do the thing"
	got := strings.Join(l.hcRunArgs(l.hwWorkdir), " ")
	want := ` agy --dangerously-skip-permissions --settings {"trustedWorkspaces":["` + l.hwWorkdir + `"]} -i do the thing`
	if !strings.HasSuffix(got, want) {
		t.Fatalf("argv does not end with %q:\n%s", want, got)
	}
	if strings.Contains(got, " antigravity ") || strings.Contains(got, "CLAUDE_CODE_FORCE_SESSION_PERSISTENCE") {
		t.Fatalf("antigravity got the vendor word as a program, or claude's env: %s", got)
	}
}

// The model is checked against `agy models`, defaults to the cheapest gemini slug it lists (gemini-4-hydrogen-low on agy 1.5.25, setup/decisions.md 2026-11-29) at its slug's level, and a
// non-Gemini slug agy bills is refused until the operator asks (setup/decisions.md 2026-11-28). A slug that names its level
// carries it: a different --effort is refused, none is added. --effort goes through the one door (effortRefusal), and a
// review brief or a brief's own plugins: are refused until a reader proves them.
func TestAgyBuildArgsRosterEffortAndRefusals(t *testing.T) {
	agyStubRoster(t, "1.5.25", agyTestRoster...)
	d, _, errb, _ := vdEnv(t, "alpha", nil)
	d.agent = agyVendor
	for _, c := range []struct{ model, effort, args, effortWant, refused string }{
		{"", "", "--dangerously-skip-permissions --model gemini-4-hydrogen-low", "low", ""},
		{"gemini-4-hydrogen-high", "", "--dangerously-skip-permissions --model gemini-4-hydrogen-high", "high", ""}, // an explicit --model wins over the cheap default
		{"gemini-4-hydrogen-low", "", "--dangerously-skip-permissions --model gemini-4-hydrogen-low", "low", ""},
		{"gemini-4-hydrogen-low", "low", "--dangerously-skip-permissions --model gemini-4-hydrogen-low", "low", ""},
		{"gemini-4-hydrogen-low", "high", "", "", "carries the level low"},
		{"gemini-3.8-flash-low", "", "", "", "agy models"}, // the slug agy 1.5.19 listed and 1.5.25 refuses
		{"claude-sonnet-4-6", "", "", "", "not Gemini"},
		{"gpt-oss-120b-medium", "", "", "", "not Gemini"},
		{"opus", "", "", "", "agy models"},
		{"anthropic/claude-opus", "", "", "", "agy models"},
		{"gemini-9", "", "", "", "agy models"},
		{"", "bogus", "", "", "(got: bogus)"},
	} {
		d.agentArgs, d.model, d.effort, d.effortSrc = "", c.model, c.effort, ""
		errb.Reset()
		rc := vdDie(func() { d.agyBuildArgs("skip") })
		if c.refused != "" {
			if rc == 0 || !strings.Contains(errb.String(), c.refused) {
				t.Errorf("model %q effort %q: not refused with %q: %s", c.model, c.effort, c.refused, errb.String())
			}
			continue
		}
		if rc != 0 || d.agentArgs != c.args || d.effort != c.effortWant {
			t.Errorf("model %q effort %q: rc=%d args %q effort %q, want %q %q: %s", c.model, c.effort, rc, d.agentArgs, d.effort, c.args, c.effortWant, errb.String())
		}
	}
	// no level in the slug name: the default effort is high, passed as --effort
	agyStubRoster(t, "1.5.25", append(agyTestRoster, "gemini-test-nolevel")...)
	d.agentArgs, d.model, d.effort, d.effortSrc = "", "gemini-test-nolevel", "", ""
	if rc := vdDie(func() { d.agyBuildArgs("ask") }); rc != 0 || strings.TrimSpace(d.agentArgs) != "--model gemini-test-nolevel --effort high" { // buildAgentArgs trims the leading space
		t.Errorf("a slug with no level: rc=%d args %q", rc, d.agentArgs)
	}
}

// A rule file stays under agy's 24,000-byte cap, splitting at line boundaries and losing nothing.
func TestAgyRuleChunksStayUnderTheCapAndLoseNothing(t *testing.T) {
	text := strings.Repeat("a line of rules, the kind CLAUDE.md is made of\n", 1200) + strings.Repeat("x", 30000) + "\nend\n"
	chunks := agyRuleChunks(text, agyRuleMax)
	if strings.Join(chunks, "") != text {
		t.Fatal("the chunks do not add up to the source")
	}
	for i, c := range chunks {
		if len(c) > agyRuleMax {
			t.Fatalf("chunk %d is %d bytes", i, len(c))
		}
	}
	if len(chunks) < 3 {
		t.Fatalf("a %d-byte source in %d chunks", len(text), len(chunks))
	}
}

// The rules agy gets are the CLAUDE.md files a claude executor in the same directory loads: the user's, then every
// ancestor's CLAUDE.md and .claude/CLAUDE.md from the top down. agy reads none of them (it reads AGENTS.md/GEMINI.md, and
// only up to the repository root), so they are generated into the run's plugin.
func TestAgyRuleSourcesAreTheClaudeChain(t *testing.T) {
	l, _ := hcFake(t, nil)
	home := l.env("HOME")
	top := filepath.Join(filepath.Dir(l.hwWorkdir), "org")
	wd := filepath.Join(top, "work", "task")
	for _, f := range []string{filepath.Join(home, ".claude", "CLAUDE.md"), filepath.Join(top, "CLAUDE.md"), filepath.Join(wd, "CLAUDE.md"), filepath.Join(wd, ".claude", "CLAUDE.md")} {
		vdWrite(t, f, "rules of "+f+"\n", 0o644)
	}
	var got []string // the test's tree only: the real home above the temp dir may carry a .claude/CLAUDE.md of its own
	for _, s := range l.agyRuleSources(wd) {
		if strings.HasPrefix(s, filepath.Dir(home)) {
			got = append(got, s)
		}
	}
	want := []string{filepath.Join(home, ".claude", "CLAUDE.md"), filepath.Join(top, "CLAUDE.md"), filepath.Join(wd, "CLAUDE.md"), filepath.Join(wd, ".claude", "CLAUDE.md")}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sources:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// agyPrepare: the plugin's hooks.json runs this checkout's translator on the three events, rules/ carries the chain, and the
// worktree gets only .agents/plugins.json naming the run's plugin directory.
func TestAgyPrepareWritesThePluginAndOnePointer(t *testing.T) {
	l, _ := hcFake(t, nil)
	l.agent, l.readonly = agyVendor, false
	wd := l.hwWorkdir
	os.MkdirAll(wd, 0o755)
	vdWrite(t, filepath.Join(wd, "CLAUDE.md"), "the worktree's rules\n", 0o644)
	l.hwRun = "20261128-090000-1"
	if !l.agyPrepare(wd) {
		t.Fatal("agyPrepare failed")
	}
	l.fs.flush()
	ptr, _ := os.ReadFile(filepath.Join(wd, ".agents", "plugins.json"))
	if !strings.Contains(string(ptr), wd+"/.hw/20261128-090000-1/agy") {
		t.Fatalf(".agents/plugins.json: %s", ptr)
	}
	hooks, _ := os.ReadFile(filepath.Join(wd, ".hw", "20261128-090000-1", "agy", "foreman", "hooks.json"))
	for _, w := range []string{"agy_hook.py pre", "agy_hook.py invocation", "agy_hook.py stop", agyHookMatcher} {
		if !strings.Contains(string(hooks), w) {
			t.Errorf("hooks.json lacks %q:\n%s", w, hooks)
		}
	}
	rules, _ := filepath.Glob(filepath.Join(wd, ".hw", "20261128-090000-1", "agy", "foreman", "rules", "*.md"))
	found := false
	for _, r := range rules {
		if b, _ := os.ReadFile(r); strings.Contains(string(b), "the worktree's rules") && strings.HasPrefix(string(b), "---\ntrigger: always_on\n---\n") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the worktree's CLAUDE.md is not among the generated rules: %v", rules)
	}
}

// The lane's specialists reach agy as the plugin's agents/ (OLD: nothing: agy reads no .claude/agents, and the specialist was
// silently absent). `tools:` (a Claude list string agy's loader rejects) and `model:` are dropped; name, description, body stay.
func TestAgyPrepareWritesTheLaneSpecialistsAsAgents(t *testing.T) {
	l, _ := hcFake(t, nil)
	l.agent, l.readonly = agyVendor, false
	wd := l.hwWorkdir
	vdWrite(t, filepath.Join(wd, ".claude", "agents", "brain-explorer.md"),
		"---\nname: brain-explorer\ndescription: >\n  Reads the brain.\n  Read-only.\ntools: Bash, Read, Glob, Grep\nmodel: sonnet\ncolor: blue\n---\nYou read the brain.\n", 0o644)
	vdWrite(t, filepath.Join(wd, ".claude", "agents", "bare.md"), "just a prompt\n", 0o644)
	l.hwRun = "20261129-090000-1"
	if !l.agyPrepare(wd) {
		t.Fatal("agyPrepare failed")
	}
	l.fs.flush()
	dir := filepath.Join(wd, ".hw", "20261129-090000-1", "agy", "foreman", "agents")
	got, _ := os.ReadFile(filepath.Join(dir, "brain-explorer.md"))
	want := "---\nname: brain-explorer\ndescription: >\n  Reads the brain.\n  Read-only.\n---\nYou read the brain.\n"
	if string(got) != want {
		t.Errorf("brain-explorer.md:\n%s\nwant:\n%s", got, want)
	}
	bare, _ := os.ReadFile(filepath.Join(dir, "bare.md"))
	if string(bare) != "---\nname: bare\ndescription: bare\n---\njust a prompt\n" {
		t.Errorf("a definition with no frontmatter takes its file's name:\n%s", bare)
	}
}

// agyPlugin is the run's agy plugin directory of an agyPrepare(wd) with the run id agyRun.
func agyPlugin(wd string) string { return filepath.Join(wd, ".hw", agyRun, "agy", "foreman") }

const agyRun = "20261207-090000-1"

// agyFiles lists the regular files under dir, relative and sorted.
func agyFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

// The skills a Claude executor of the lane sees reach agy as the plugin's skills/ (OLD: none: agy reads no .claude/skills, MEASURED,
// so every lane skill was silently absent): the worktree's own and the lane's linked ones, each whole, plus the brief's `skills:`
// wherever the executor would find them (a user-level one included). Nothing is written into the product tree.
func TestAgyPrepareWritesTheLaneSkills(t *testing.T) {
	l, _ := hcFake(t, nil)
	l.agent, l.readonly, l.hwRun = agyVendor, false, agyRun
	wd, home := l.hwWorkdir, l.env("HOME")
	l.wt = wd // the receipt is written only with both a worktree and a run
	vdWrite(t, filepath.Join(wd, ".claude", "skills", "lane-skill", "SKILL.md"), "---\nname: lane-skill\ndescription: d\n---\nbody\n", 0o644)
	vdWrite(t, filepath.Join(wd, ".claude", "skills", "lane-skill", "scripts", "run.sh"), "#!/bin/sh\n", 0o755)
	vdWrite(t, filepath.Join(wd, ".claude", "skills", ".hidden", "SKILL.md"), "x", 0o644)
	vdWrite(t, filepath.Join(wd, ".claude", "skills", "not-a-skill", "README.md"), "x", 0o644)
	// a skill the lane links in is a symlink to a directory of the brain: it is copied through
	vdWrite(t, filepath.Join(home, "elsewhere", "linked-skill", "SKILL.md"), "linked\n", 0o644)
	if err := os.Symlink(filepath.Join(home, "elsewhere", "linked-skill"), filepath.Join(wd, ".claude", "skills", "linked-skill")); err != nil {
		t.Fatal(err)
	}
	// the account's user-level skills: only the one the brief names is the executor's
	vdWrite(t, filepath.Join(home, ".claude", "skills", "named-skill", "SKILL.md"), "named\n", 0o644)
	vdWrite(t, filepath.Join(home, ".claude", "skills", "unnamed-skill", "SKILL.md"), "unnamed\n", 0o644)
	l.brief = filepath.Join(wd, "brief.md")
	vdWrite(t, l.brief, "---\nkind: build\nskills: [named-skill, lane-skill]\n---\n# t\n", 0o644)
	before := agyFiles(t, filepath.Join(wd, ".claude"))
	if !l.agyPrepare(wd) {
		t.Fatal("agyPrepare failed")
	}
	l.fs.flush()
	got := strings.Join(agyFiles(t, filepath.Join(agyPlugin(wd), "skills")), " ")
	want := "linked-skill/SKILL.md lane-skill/SKILL.md lane-skill/scripts/run.sh named-skill/SKILL.md"
	if g, w := sortedWords(got), sortedWords(want); g != w {
		t.Errorf("the plugin's skills/:\n got %s\nwant %s", g, w)
	}
	if b, _ := os.ReadFile(filepath.Join(agyPlugin(wd), "skills", "lane-skill", "SKILL.md")); !strings.Contains(string(b), "name: lane-skill") {
		t.Errorf("lane-skill/SKILL.md was not copied whole: %q", b)
	}
	if fi, err := os.Stat(filepath.Join(agyPlugin(wd), "skills", "lane-skill", "SKILL.md")); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Errorf("a skill is a copy in the run's plugin, never a link into a tree that may move: %v %v", fi, err)
	}
	// the product tree's own .claude and .agents are untouched: the per-run plugin only
	if after := agyFiles(t, filepath.Join(wd, ".claude")); strings.Join(after, " ") != strings.Join(before, " ") {
		t.Errorf("agyPrepare wrote into the worktree's .claude:\n before %v\n after %v", before, after)
	}
	if ag := agyFiles(t, filepath.Join(wd, ".agents")); strings.Join(ag, " ") != "plugins.json" {
		t.Errorf("the worktree's .agents holds more than the pointer: %v", ag)
	}
	if rec, _ := os.ReadFile(filepath.Join(wd, ".hw", agyRun, "receipt.jsonl")); !strings.Contains(string(rec), "3 skills of .claude/skills") {
		t.Errorf("the receipt does not count the skills: %s", rec)
	}
}

func sortedWords(s string) string {
	w := strings.Fields(s)
	sort.Strings(w)
	return strings.Join(w, " ")
}

// cheap-explorer reaches agy as the plugin's agents/cheap-explorer.md (OLD: "NOT INJECTED", so a brief's `requires:
// cheap-explorer` was warned and the explorer never delegable), and the manifest's line says REGISTERED. Its `model:` and `tools:`
// are dropped: MEASURED agy 1.5.25, no `model:` runs the subagent on the parent's slug and `model: flash` ran gemini-4-hydrogen-tiered-high.
func TestAgyPrepareWritesTheCheapExplorer(t *testing.T) {
	l, _ := hcFake(t, nil)
	l.agent, l.readonly, l.hwRun = agyVendor, false, agyRun
	wd := l.hwWorkdir
	role := filepath.Join(l.vdRoot(), "_agents", "cheap-explorer.md")
	vdWrite(t, role, "---\nname: cheap-explorer\ndescription: >\n  Read-only search.\n  Cheap.\nmodel: haiku\ntools: Read, Glob, Grep, Bash\n---\n\nYou are a read-only explorer.\n", 0o644)
	if !l.agyPrepare(wd) {
		t.Fatal("agyPrepare failed")
	}
	l.fs.flush()
	got, _ := os.ReadFile(filepath.Join(agyPlugin(wd), "agents", "cheap-explorer.md"))
	if want := "---\nname: cheap-explorer\ndescription: >\n  Read-only search.\n  Cheap.\n---\n\nYou are a read-only explorer.\n"; string(got) != want {
		t.Errorf("agents/cheap-explorer.md:\n%s\nwant:\n%s", got, want)
	}
	l.explorerResolve()
	if !l.explorerInjected || !strings.Contains(l.explorerLine, "cheap-explorer REGISTERED") || strings.Contains(l.explorerLine, "NOT INJECTED") {
		t.Errorf("the manifest's explorer line: injected %v %q", l.explorerInjected, l.explorerLine)
	}
	// a role file hw cannot read: no agent, and the line says so instead of REGISTERED
	vdWrite(t, role, "no frontmatter\n", 0o644)
	l2, _ := hcFake(t, nil)
	l2.agent, l2.readonly, l2.hwRun = agyVendor, false, agyRun
	vdWrite(t, filepath.Join(l2.vdRoot(), "_agents", "cheap-explorer.md"), "no frontmatter\n", 0o644)
	if !l2.agyPrepare(l2.hwWorkdir) {
		t.Fatal("agyPrepare failed")
	}
	l2.fs.flush()
	if _, err := os.Stat(filepath.Join(agyPlugin(l2.hwWorkdir), "agents", "cheap-explorer.md")); err == nil {
		t.Error("a malformed role file was registered")
	}
	if l2.explorerResolve(); l2.explorerInjected || !strings.Contains(l2.explorerLine, "NOT INJECTED") {
		t.Errorf("a malformed role file: injected %v %q", l2.explorerInjected, l2.explorerLine)
	}
}

// The executor's default stays the cheapest listed gemini slug and a brainer's is the top tier agy lists (the setup brainer's
// ruling of 2026-12-07), whatever the list's order.
func TestAgyTopTierIsTheBrainersAndTheCheapestTheExecutors(t *testing.T) {
	for _, tc := range []struct {
		top, cheap string
		roster     []string
	}{
		{"gemini-4-hydrogen-high", "gemini-4-hydrogen-low", []string{"gemini-4-hydrogen-xhigh", "gemini-4-hydrogen-high", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-low"}},
		{"gemini-4-hydrogen-high", "gemini-4-hydrogen-low", []string{"claude-opus-9-low", "gemini-4-hydrogen-low", "gemini-4-hydrogen-high"}},
		{"gemini-5-neon-xhigh", "gemini-5-neon-medium", []string{"gemini-5-neon-medium", "gemini-5-neon-xhigh"}}, // none at the default level: the highest
		{"gemini-5-neon", "gemini-5-neon", []string{"gemini-5-neon"}},                                            // a slug naming no level counts as the default
		{"", "", []string{"claude-opus-9-low"}},
	} {
		if g := agyTopTier(tc.roster); g != tc.top {
			t.Errorf("agyTopTier(%v) = %q, want %q", tc.roster, g, tc.top)
		}
		if g := agyCheapest(tc.roster); g != tc.cheap {
			t.Errorf("agyCheapest(%v) = %q, want %q", tc.roster, g, tc.cheap)
		}
	}
	// the executor's dispatch, end to end: the cheapest of agy 1.5.25's roster, never the brainer's
	agyStubRoster(t, "1.5.25", "gemini-4-hydrogen-xhigh", "gemini-4-hydrogen-high", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-low")
	d, _, _, _ := vdEnv(t, "alpha", nil)
	d.agent, d.dispatchDry = agyVendor, true
	if rc := vdDie(func() { d.agyBuildArgs("skip") }); rc != 0 || d.model != "gemini-4-hydrogen-low" {
		t.Errorf("an agy executor's default model: rc=%d %q", rc, d.model)
	}
}

// The roster and the default come from what agy lists, not from a list in hw: a roster change in agy is a named refusal at
// dispatch (OLD: a static list, so the default gemini-3.8-flash-low was launched on an agy that refuses it and died there).
func TestAgyRosterFollowsAgyModels(t *testing.T) {
	build := func(ver, model string, dry bool, slugs ...string) (*dsp, int, string, *int) {
		asked := agyStubRoster(t, ver, slugs...)
		d, _, errb, _ := vdEnv(t, "alpha", nil)
		d.agent, d.model, d.dispatchDry = agyVendor, model, dry
		rc := vdDie(func() { d.agyBuildArgs("skip") })
		return d, rc, errb.String(), asked
	}
	// the default is the cheapest listed gemini slug, whatever the list's order or names
	d, rc, _, _ := build("2.0.0", "", true, "gemini-5-neon-high", "gemini-5-neon-medium", "gemini-5-neon-low", "claude-opus-9-low")
	if rc != 0 || d.model != "gemini-5-neon-low" || !strings.Contains(d.agentArgs, "--model gemini-5-neon-low") {
		t.Errorf("default on a new roster: rc=%d model %q args %q", rc, d.model, d.agentArgs)
	}
	if !strings.Contains(d.modelSrc, "agy 2.0.0") {
		t.Errorf("the default does not say which agy it came from: %q", d.modelSrc)
	}
	// a slug the roster lists is accepted (an explicit --model wins over the default); one it does not is a named refusal
	if d, rc, _, _ = build("2.0.0", "gemini-5-neon-high", true, "gemini-5-neon-high", "gemini-5-neon-low"); rc != 0 || d.model != "gemini-5-neon-high" {
		t.Errorf("a listed slug: rc=%d model %q", rc, d.model)
	}
	for _, gone := range []string{"gemini-4-hydrogen-low", "gemini-3.8-flash-low"} { // the slugs of the agys before 2.0.0
		if _, rc, errs, _ := build("2.0.0", gone, true, "gemini-5-neon-high", "gemini-5-neon-low"); rc == 0 || !strings.Contains(errs, "must be one of `agy models` of agy 2.0.0: gemini-5-neon-high gemini-5-neon-low") {
			t.Errorf("%s on a roster that dropped it: rc=%d %s", gone, rc, errs)
		}
	}
	// a roster with no gemini slug has no default: refused, named
	if _, rc, errs, _ := build("2.0.0", "", true, "claude-opus-9-low"); rc == 0 || !strings.Contains(errs, "lists no gemini-* slug") {
		t.Errorf("no gemini slug: rc=%d %s", rc, errs)
	}
	// agy cannot be asked: the static fallback, named in a warning
	d, rc, errs, _ := build("", "", true)
	if rc != 0 || d.model != "gemini-4-hydrogen-low" || !strings.Contains(errs, "the static fallback roster") || !strings.Contains(d.modelSrc, "static fallback") {
		t.Errorf("agy not askable: rc=%d model %q src %q warn %q", rc, d.model, d.modelSrc, errs)
	}
	// `agy models` is asked once per agy version (cached), never by a dry run; a new version asks again
	home := t.TempDir()
	run := func(ver string, dry bool) *int {
		asked := agyStubRoster(t, ver, "gemini-5-neon-low")
		d, _, _, _ := vdEnv(t, "alpha", map[string]string{"XDG_CACHE_HOME": home})
		d.agent, d.dispatchDry = agyVendor, dry
		d.agyBuildArgs("skip")
		return asked
	}
	if n := run("2.0.0", true); *n != 1 {
		t.Errorf("dry run, first: asked %d times", *n)
	}
	if _, err := os.Stat(filepath.Join(home, "hw", "agy-models")); err == nil {
		t.Error("a dry run wrote the cache")
	}
	if n := run("2.0.0", false); *n != 1 {
		t.Errorf("dispatch, first: asked %d times", *n)
	}
	if n := run("2.0.0", false); *n != 0 {
		t.Errorf("same agy version: asked %d times, want it from the cache", *n)
	}
	if n := run("2.0.1", false); *n != 1 {
		t.Errorf("a new agy version: asked %d times, want 1", *n)
	}
}

// hooks.json registers the PreToolUse hook with a timeout, and the translator is told a budget below it from the same constant
// (agy >= 1.5.25 lets a hook that reached no verdict through, so the deny must arrive before agy's own timeout).
func TestAgyPreHookBudgetIsBelowTheTimeoutItIsRegisteredWith(t *testing.T) {
	l, _ := hcFake(t, nil)
	l.agent, l.readonly = agyVendor, false
	wd := l.hwWorkdir
	os.MkdirAll(wd, 0o755)
	l.hwRun = "20261207-090000-1"
	if !l.agyPrepare(wd) {
		t.Fatal("agyPrepare failed")
	}
	l.fs.flush()
	raw, _ := os.ReadFile(filepath.Join(wd, ".hw", "20261207-090000-1", "agy", "foreman", "hooks.json"))
	var doc struct {
		Foreman struct {
			Pre []struct {
				Hooks []struct {
					Command string
					Timeout int
				} `json:"hooks"`
			} `json:"PreToolUse"`
		} `json:"foreman"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Foreman.Pre) != 1 || len(doc.Foreman.Pre[0].Hooks) != 1 {
		t.Fatalf("hooks.json: %v %s", err, raw)
	}
	h := doc.Foreman.Pre[0].Hooks[0]
	m := regexp.MustCompile(`--budget (\d+)`).FindStringSubmatch(h.Command)
	if m == nil {
		t.Fatalf("the pre hook is not told a budget: %s", h.Command)
	}
	if b, _ := strconv.Atoi(m[1]); b != agyPreBudget || h.Timeout != agyPreTimeout || h.Timeout <= b {
		t.Errorf("budget %d (agyPreBudget %d), timeout %d (agyPreTimeout %d): the timeout must be above the budget", b, agyPreBudget, h.Timeout, agyPreTimeout)
	}
	if strings.Count(string(raw), "--budget") != 1 {
		t.Errorf("only the pre hook takes a budget:\n%s", raw)
	}
}
