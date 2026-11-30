package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

// The model is checked against `agy models`, defaults to the cheapest agy model (gemini-3.8-flash-low, setup/decisions.md 2026-11-29) at its slug's level, and a
// non-Gemini slug agy bills is refused until the operator asks (setup/decisions.md 2026-11-28). A slug that names its level
// carries it: a different --effort is refused, none is added. --effort goes through the one door (effortRefusal), and a
// review brief or a brief's own plugins: are refused until a reader proves them.
func TestAgyBuildArgsRosterEffortAndRefusals(t *testing.T) {
	d, _, errb, _ := vdEnv(t, "alpha", nil)
	d.agent = agyVendor
	for _, c := range []struct{ model, effort, args, effortWant, refused string }{
		{"", "", "--dangerously-skip-permissions --model gemini-3.8-flash-low", "low", ""},
		{"gemini-4-hydrogen-high", "", "--dangerously-skip-permissions --model gemini-4-hydrogen-high", "high", ""}, // an explicit --model wins over the cheap default
		{"gemini-3.8-flash-low", "", "--dangerously-skip-permissions --model gemini-3.8-flash-low", "low", ""},
		{"gemini-3.8-flash-low", "low", "--dangerously-skip-permissions --model gemini-3.8-flash-low", "low", ""},
		{"gemini-3.8-flash-low", "high", "", "", "carries the level low"},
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
	agyModels = append(agyModels, "gemini-test-nolevel")
	defer func() { agyModels = agyModels[:len(agyModels)-1] }()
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
