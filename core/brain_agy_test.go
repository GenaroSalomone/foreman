package main

// `brain <lane> --agent antigravity` (setup/briefs/vendor-parity-2.md): the agy brainer's launch on the app, its resume, its
// relaunch, the plugin its lane gets and the refusals. OLD: `--agent antigravity` was refused ("no brainer measured on agy yet",
// rc 64), a lane's `vendor: antigravity` was coerced to claude without a word, and `brain relaunch` skipped every agy terminal.

import (
	"encoding/json"
	"hwcore/internal/warmexec"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const agySID = "95fc5c5e-8efe-45d9-b7dd-a4e80d47efcf" // agy 1.5.25's own shape (a UUID)

// agyBrainerWorld is absentWorld (herdr down, the app's core up) with agy on disk where its installer puts it and `agy models`
// answered by agyTestRoster (agy 1.5.25's four gemini slugs plus the non-Gemini ones an older agy listed).
func agyBrainerWorld(t *testing.T) (*blW, *[]string) {
	t.Helper()
	l, calls := absentWorld(t, `{"terminals":[]}`)
	l.write(l.home+"/.local/bin/agy", "#!/bin/sh\n", 0o755)
	agyStubRoster(t, "1.5.25", agyTestRoster...)
	return l, calls
}

// agyConversation puts the transcript agy keeps for a conversation that had a turn.
func agyConversation(l *blW, id string) {
	l.write(agyTranscriptPath(l.home, id), `{"type":"PLANNER_RESPONSE","content":"hi"}`+"\n", 0o644)
}

// agyHcAnswers makes the world's hc answer `ls` with the lane's one terminal t5 and `get` with rec, recording its calls; the hc on
// PATH answers the same record (hcAgentRead asks it).
func agyHcAnswers(t *testing.T, l *blW, calls *[]string, rec string) {
	t.Helper()
	stub := t.TempDir()
	warmexec.WriteFile(filepath.Join(stub, "hc"), []byte("#!/bin/sh\ncat <<'EOF'\n"+rec+"\nEOF\n"), 0o755)
	t.Setenv("PATH", stub+":"+os.Getenv("PATH"))
	l.progs["hc"] = func(a []string) brainRes {
		*calls = append(*calls, strings.Join(a, " "))
		switch a[0] {
		case "ls":
			return brainRes{Out: `{"terminals":[{"address":"t5","cwd":"` + l.brain + `/demo"}]}`}
		case "get":
			return brainRes{Out: rec}
		}
		return brainRes{}
	}
}

// agyTerminal is the `hc get` record of the lane's open brainer t5: app is the status app (claude-code, antigravity), argv its words.
func agyTerminal(l *blW, app, argv string) string {
	return `{"address":"t5","state":"live","cwd":"` + l.brain + `/demo","labels":{"label":"brain"},"status":{"app":"` + app + `","state":"idle"},"argv":[` + argv + `]}`
}

func TestBrainAgentAgyOpensAnAgyBrainerOnTheApp(t *testing.T) {
	l, calls := agyBrainerWorld(t)
	l.write(l.brain+"/demo/CLAUDE.md", "the demo lane's rules\n", 0o644)
	out, errs, rc := l.run("demo", "--agent", "antigravity")
	if rc != 0 || !strings.Contains(out, "opened demo-space / brainer (t7, antigravity)") {
		t.Fatalf("rc %d out %q err %q", rc, out, errs)
	}
	run := hcRunOf(*calls)
	// the lane directory as brain is given it (HW_BRAIN_ROOT + lane), never its symlink-resolved form: brain does not resolve it, and
	// on macOS t.TempDir() under the default TMPDIR (/var/folders -> /private/var/folders) differs from its EvalSymlinks
	dir := l.brain + "/demo"
	for _, want := range []string{
		"--name brain-demo", "--label label=brain", "ENGRAM_PROJECT=demo", "HW_BRAIN_ROOT=" + l.brain,
		" " + l.home + `/.local/bin/agy --dangerously-skip-permissions --model gemini-4-hydrogen-high --settings {"trustedWorkspaces":["` + dir + `"]}`,
	} {
		if !strings.Contains(run, want) {
			t.Errorf("hc run lacks %q:\n%s", want, run)
		}
	}
	for _, not := range []string{" claude ", "--mcp-config", "--plugin-dir", "--conversation", " -i "} {
		if strings.Contains(run, not) {
			t.Errorf("an agy brainer was given %q:\n%s", not, run)
		}
	}
	// the plugin the lane's workspace names: three hooks, the guard on the lane, the rules of the lane's CLAUDE.md chain
	var ptr struct{ Entries []struct{ Path string } }
	data, _ := os.ReadFile(dir + "/.agents/plugins.json")
	if json.Unmarshal(data, &ptr) != nil || len(ptr.Entries) != 1 || ptr.Entries[0].Path != dir+"/.hw-agy" {
		t.Fatalf(".agents/plugins.json does not name the one plugin %s/.hw-agy: %s", dir, data)
	}
	hooks, _ := os.ReadFile(dir + "/.hw-agy/foreman/hooks.json")
	for _, want := range []string{
		"env HW_WORKDIR=" + dir + " python3 -I ", "setup/guards/agy_hook.py pre --budget 150", `"timeout": 180`,
		"agy_hook.py brainer-invocation --project " + dir, "agy_hook.py brainer-stop --project " + dir, agyHookMatcher,
	} {
		if !strings.Contains(string(hooks), want) {
			t.Errorf("hooks.json lacks %q:\n%s", want, hooks)
		}
	}
	rules, _ := filepath.Glob(dir + "/.hw-agy/foreman/rules/*.md")
	found := false
	for _, r := range rules {
		b, _ := os.ReadFile(r)
		found = found || (strings.Contains(string(b), "the demo lane's rules") && strings.HasPrefix(string(b), "---\ntrigger: always_on\n---\n"))
	}
	if !found {
		t.Errorf("the lane's CLAUDE.md is not among the generated rules: %v", rules)
	}
	// a lane's brainer never commits its plugin: the brain's .gitignore names both paths
	ig, _ := os.ReadFile("../.gitignore")
	for _, want := range []string{"*/.hw-agy/", "*/.agents/plugins.json"} {
		if !strings.Contains(string(ig), want) {
			t.Errorf(".gitignore lacks %q: the generated plugin would show in git status", want)
		}
	}
}

// The brainer's plugin carries what a Claude brainer of the lane sees: the lane's own .claude/skills and agents, then the brain's
// (OLD: neither: agy reads no .claude/skills or .claude/agents, so every skill of the lane and of brain was absent), the nearer one
// winning a name, and a relaunch replaces the last launch's copy. And a brainer runs on the top tier agy lists, not the cheapest
// an executor gets (the setup brainer's ruling of 2026-12-07).
func TestBrainAgyPluginCarriesTheBrainerSkillsAndAgents(t *testing.T) {
	l, calls := agyBrainerWorld(t)
	put := func(rel, body string) { l.write(l.brain+"/"+rel, body, 0o644) }
	put("demo/.claude/skills/lane-skill/SKILL.md", "lane\n")
	put("demo/.claude/skills/lane-skill/refs/a.md", "ref\n")
	put(".claude/skills/brain-skill/SKILL.md", "brain\n")
	put(".claude/skills/lane-skill/SKILL.md", "the brain's copy of a name the lane has: the lane's wins\n")
	put("demo/.claude/agents/lane-agent.md", "---\nname: lane-agent\ndescription: d\ntools: Read\nmodel: sonnet\n---\nbody\n")
	put(".claude/agents/brain-explorer.md", "---\nname: brain-explorer\ndescription: d\n---\nreads\n")
	if _, errs, rc := l.run("demo", "--agent", "antigravity"); rc != 0 {
		t.Fatalf("rc %d err %q", rc, errs)
	}
	plug := l.brain + "/demo/.hw-agy/foreman"
	files := func() string {
		var out []string
		filepath.WalkDir(plug, func(p string, e os.DirEntry, err error) error {
			if rel, _ := filepath.Rel(plug, p); err == nil && !e.IsDir() && (strings.HasPrefix(rel, "skills/") || strings.HasPrefix(rel, "agents/")) {
				out = append(out, rel)
			}
			return nil
		})
		return strings.Join(out, " ")
	}
	if got, want := files(), "agents/brain-explorer.md agents/lane-agent.md skills/brain-skill/SKILL.md skills/lane-skill/SKILL.md skills/lane-skill/refs/a.md"; got != want {
		t.Errorf("the brainer's plugin:\n got %s\nwant %s", got, want)
	}
	if b, _ := os.ReadFile(plug + "/skills/lane-skill/SKILL.md"); string(b) != "lane\n" {
		t.Errorf("a name both have is the lane's: %q", b)
	}
	if b, _ := os.ReadFile(plug + "/agents/lane-agent.md"); string(b) != "---\nname: lane-agent\ndescription: d\n---\nbody\n" {
		t.Errorf("a specialist travels as name, description and body: %q", b)
	}
	// the brainer's model: the top tier of agy 1.5.25's roster, and `agy models` lists the cheaper slugs it did not pick
	if run := hcRunOf(*calls); !strings.Contains(run, " --model gemini-4-hydrogen-high ") || strings.Contains(run, "hydrogen-low") || strings.Contains(run, "xhigh") {
		t.Errorf("an agy brainer's model:\n%s", run)
	}
	// a skill the lane dropped is gone at the next launch: the plugin is the lane's state now, not an accumulation
	if err := os.RemoveAll(l.brain + "/demo/.claude/skills/lane-skill"); err != nil {
		t.Fatal(err)
	}
	if _, errs, rc := l.run("demo", "--agent", "antigravity"); rc != 0 {
		t.Fatalf("second launch: rc %d err %q", rc, errs)
	}
	if got := files(); strings.Contains(got, "refs/a.md") || !strings.Contains(got, "skills/lane-skill/SKILL.md") {
		t.Errorf("after the lane dropped its lane-skill the brain's copy takes the name and the lane's files are gone: %s", got)
	}
}

func TestBrainAgentAgyResumesItsConversation(t *testing.T) {
	l, calls := agyBrainerWorld(t)
	agyConversation(l, agySID)
	out, errs, rc := l.run("demo", "--agent", "antigravity", "--resume", agySID)
	if rc != 0 || !strings.HasSuffix(hcRunOf(*calls), "--conversation "+agySID) || strings.Contains(errs, "NEW") {
		t.Fatalf("rc %d out %q err %q run %q", rc, out, errs, hcRunOf(*calls))
	}
	// a conversation agy holds no transcript for never had a turn: a new one, said out loud, never the given id
	l, calls = agyBrainerWorld(t)
	_, errs, rc = l.run("demo", "--agent", "antigravity", "--resume", agySID)
	if rc != 0 || !strings.Contains(errs, agySID+" is no agy conversation") || strings.Contains(hcRunOf(*calls), "--conversation") {
		t.Fatalf("a missing agy conversation: rc %d err %q run %q", rc, errs, hcRunOf(*calls))
	}
}

// `brain relaunch` on the app: an agy brainer is relaunched resuming the conversation its argv names, or the one its first
// PreInvocation recorded for that terminal, as `--agent antigravity`; another terminal's record is not its conversation.
func TestBrainRelaunchResumesAnAgyBrainer(t *testing.T) {
	agy := `"env","PATH=x","%s/.local/bin/agy"`
	for _, tc := range []struct {
		name, argv, record string // the argv's own words after agy; the session.json the first PreInvocation wrote ("" = none)
		relaunched         bool
	}{
		{"argv", `,"--conversation","` + agySID + `"`, "", true},
		{"record of this terminal", `,"--model","gemini-4-hydrogen-low"`, `{"conversationId":"` + agySID + `","terminal":"t5"}`, true},
		{"record of another terminal", ``, `{"conversationId":"` + agySID + `","terminal":"t9"}`, false},
	} {
		l, calls := agyBrainerWorld(t)
		agyConversation(l, agySID)
		if tc.record != "" {
			l.write(l.brain+"/demo/.hw-agy/session.json", tc.record, 0o644)
		}
		agyHcAnswers(t, l, calls, agyTerminal(l, "antigravity", strings.Replace(agy, "%s", l.home, 1)+tc.argv))
		var relaunched []string
		l.progs["brain"] = func(a []string) brainRes { relaunched = a; return brainRes{} }
		out, errs, rc := l.run("relaunch", "demo")
		got := strings.Join(relaunched, " ")
		if tc.relaunched && (rc != 0 || got != "demo --resume "+agySID+" --agent antigravity" || !strings.Contains(out, "relaunched t5 (demo) resuming "+agySID)) {
			t.Errorf("%s: rc %d out %q err %q brain %q", tc.name, rc, out, errs, relaunched)
		}
		if !tc.relaunched && (relaunched != nil || !strings.Contains(out, "no session id could be read")) {
			t.Errorf("%s: another terminal's record was used: brain %q out %q", tc.name, relaunched, out)
		}
	}
}

// The herdr TUI has no antigravity brainer; a lane's `vendor: antigravity` is no longer coerced to claude in silence; an open
// brainer of another agent is refused by name, and the one that is asked for is focused.
func TestBrainAgentAgyRefusalsAndTheLaneVendor(t *testing.T) {
	l := newBlWorld(t)
	_, errs, rc := l.run("demo", "--agent", "antigravity")
	if rc != 1 || !strings.Contains(errs, "an antigravity brainer runs on the herdr app") {
		t.Fatalf("the TUI: rc %d err %q", rc, errs)
	}
	for _, c := range l.herdrCalls() {
		if strings.Contains(c, "create") || strings.Contains(c, "agent start") {
			t.Errorf("a refused antigravity brainer built something: %s", c)
		}
	}
	// agy is not installed: no brainer without its guard
	l, calls := absentWorld(t, `{"terminals":[]}`)
	agyStubRoster(t, "1.5.25", agyTestRoster...)
	_, errs, rc = l.run("demo", "--agent", "antigravity")
	if rc == 0 || !strings.Contains(errs, "agy is neither on PATH nor at ~/.local/bin/agy") || hcRunOf(*calls) != "" {
		t.Errorf("no agy: rc %d err %q hc %q", rc, errs, *calls)
	}
	// a lane whose vendor is antigravity: the brainer is claude, and the launch says why; asking for agy is the way to an agy one
	const table = `{"work": "~/work", "lanes": {"demo": {"space": "demo-space", "engram": "demo", "vendor": "antigravity"}}}`
	l, calls = agyBrainerWorld(t)
	l.write(l.brain+"/projects.json", table, 0o644)
	if out, errs, rc := l.run("demo"); rc != 0 || !strings.Contains(out, "opened demo-space / brainer (t7, claude)") ||
		!strings.Contains(errs, "demo's vendor is antigravity, which names who runs its EXECUTORS: this brainer is Claude Code") || !strings.Contains(hcRunOf(*calls), " claude ") {
		t.Errorf("lane vendor: rc %d out %q err %q run %q", rc, out, errs, hcRunOf(*calls))
	}
	l, _ = agyBrainerWorld(t)
	l.write(l.brain+"/projects.json", table, 0o644)
	if out, errs, rc := l.run("demo", "--agent", "antigravity"); rc != 0 || !strings.Contains(out, "(t7, antigravity)") || strings.Contains(errs, "this brainer is Claude Code") {
		t.Errorf("lane vendor with --agent antigravity: rc %d out %q err %q", rc, out, errs)
	}
	// the open brainer decides: agy asked over a Claude one is refused naming the pane; agy over agy is focused
	for _, tc := range []struct {
		name, open string
		args       []string
		focused    bool
	}{
		{"agy asked, claude open", "claude", []string{"demo", "--agent", "antigravity"}, false},
		{"claude asked, agy open", "agy", []string{"demo", "--agent", "claude"}, false},
		{"agy asked, agy open", "agy", []string{"demo", "--agent", "antigravity"}, true},
	} {
		l, calls := agyBrainerWorld(t)
		rec := agyTerminal(l, "claude-code", `"env","claude"`)
		if tc.open == "agy" {
			rec = agyTerminal(l, "antigravity", `"env","`+l.home+`/.local/bin/agy","--model","gemini-4-hydrogen-low"`)
		}
		agyHcAnswers(t, l, calls, rec)
		out, errs, rc := l.run(tc.args...)
		if tc.focused {
			if rc != 0 || !strings.Contains(out, "focused demo-space / brainer (t5, antigravity)") {
				t.Errorf("%s: rc %d out %q err %q", tc.name, rc, out, errs)
			}
			continue
		}
		if rc == 0 || strings.Contains(out, "focused") || !strings.Contains(errs, "t5") || !strings.Contains(errs, "Nothing was started") || hcRunOf(*calls) != "" {
			t.Errorf("%s: rc %d out %q err %q hc %q", tc.name, rc, out, errs, *calls)
		}
	}
}

// THE CONTRACT SUBJECT'S WINDOW ON THE REAL HOOKS (setup/tests/1478): with HW_AGY_BRAINER_HOOKS_OUT set it writes the hooks.json hw
// generates for a lane (HW_AGY_BRAINER_SCRIPT the translator, HW_AGY_BRAINER_LANE the lane directory), so the subject drives the
// commands hw registers, not a copy of them. Without it, it checks only that the file is the one agyBrainerPlugin writes.
func TestAgyBrainerHooksForTheContractSubject(t *testing.T) {
	out := os.Getenv("HW_AGY_BRAINER_HOOKS_OUT")
	script, lane := os.Getenv("HW_AGY_BRAINER_SCRIPT"), os.Getenv("HW_AGY_BRAINER_LANE")
	if out == "" {
		l, _ := agyBrainerWorld(t)
		l.run("demo", "--agent", "antigravity")
		dir := l.brain + "/demo" // unresolved, as brain is given it
		got, _ := os.ReadFile(dir + "/.hw-agy/foreman/hooks.json")
		// literal expectations: the guard is the physical <brain>/setup/guards/agy_hook.py (bash `cd -P`), the lane the path brain was given
		script := blReal(t, l.brain) + "/setup/guards/agy_hook.py"
		py := "python3 -I " + script
		want := `{
  "foreman": {
    "PreInvocation": [
      {
        "command": "` + py + ` brainer-invocation --project ` + dir + `",
        "timeout": 60,
        "type": "command"
      }
    ],
    "PreToolUse": [
      {
        "hooks": [
          {
            "command": "env HW_WORKDIR=` + dir + ` ` + py + ` pre --budget 150",
            "timeout": 180,
            "type": "command"
          }
        ],
        "matcher": "*"
      }
    ],
    "Stop": [
      {
        "command": "` + py + ` brainer-stop --project ` + dir + `",
        "timeout": 60,
        "type": "command"
      }
    ]
  }
}`
		if strings.TrimSpace(string(got)) != want {
			t.Fatalf("the plugin's hooks.json:\n got %s\nwant %s", got, want)
		}
		return
	}
	body, _ := json.MarshalIndent(agyBrainerHooks(script, lane), "", "  ")
	if err := os.WriteFile(out, append(body, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
