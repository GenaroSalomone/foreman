package main

// AN ANTIGRAVITY BRAINER (`brain <lane> --agent antigravity`, setup/briefs/vendor-parity-2.md): the same terminal, label and lane
// directory as a Claude brainer, running agy with ONE per-lane plugin whose hooks hand every question to what the Claude and pi
// brainers already run:
//   PreToolUse     agy_hook.py pre, with HW_WORKDIR = the lane dir: the lane's own .claude settings judge each call (the guard);
//   PreInvocation  agy_hook.py brainer-invocation: bin/ledger hook, injected at the first call, at each new input and after a
//                  compaction (a CHECKPOINT record appears in the transcript; agy has no event for it), and the root
//                  conversation recorded for `--resume` and `brain relaunch`;
//   Stop           agy_hook.py brainer-stop: the last reply goes to bin/hw-stop-hook.sh stop, whose brainer branch refuses a handback.
// The plugin must sit INSIDE the workspace (docs/antigravity-vendor.md), and the workspace is the tracked lane directory of the
// brain: so <lane>/.hw-agy/ and <lane>/.agents/plugins.json are generated at every launch and ignored by git (the brain's
// .gitignore), never committed.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// agyBrainerDir is where a lane's agy brainer plugin and its records live.
func (b *brainRun) agyBrainerDir() string { return b.dir + "/.hw-agy" }

// agyExePath is agy on the PATH brain runs with, else where its installer puts it (~/.local/bin/agy); "" when neither has it.
func agyExePath(path, home string) string {
	if p := hsLookPath(agyExe, []string{"PATH=" + path}); p != "" {
		return p
	}
	if p := home + "/.local/bin/agy"; hsIsExec(p) {
		return p
	}
	return ""
}

// agyArgvOpen says whether a terminal's argv runs agy (the program's own name, as piArgvSession reads pi's).
func agyArgvOpen(argv []any) bool {
	for _, a := range argv {
		if s, _ := a.(string); filepath.Base(s) == agyExe {
			return true
		}
	}
	return false
}

// agyArgvConversation is the conversation id a terminal's argv resumes with (`--conversation <id>`), "" when it names none.
func agyArgvConversation(argv []any) string {
	for i, a := range argv {
		if s, _ := a.(string); s == "--conversation" && i+1 < len(argv) {
			id, _ := argv[i+1].(string)
			return id
		}
	}
	return ""
}

// agyConversationExists says whether agy holds a transcript for the conversation: one that never had a turn has nothing to resume.
func (b *brainRun) agyConversationExists(id string) bool {
	return reUUID.MatchString(id) && isFile(agyTranscriptPath(b.home, id))
}

// agyBrainerSession is the root conversation of the agy brainer in terminal addr: its argv names it when it was started by
// `--conversation`; a fresh one is named by the record the first PreInvocation wrote, which counts only for the terminal that wrote it.
func (b *brainRun) agyBrainerSession(addr, dir string, argv []any) string {
	if id := agyArgvConversation(argv); id != "" {
		return id
	}
	var rec struct{ ConversationId, Terminal string }
	data, err := os.ReadFile(dir + "/.hw-agy/session.json")
	if err != nil || json.Unmarshal(data, &rec) != nil || rec.Terminal != addr {
		return ""
	}
	return rec.ConversationId
}

// agyBrainerHooks is the hooks.json of a lane's plugin: script is setup/guards/agy_hook.py, dir the lane directory.
func agyBrainerHooks(script, dir string) map[string]any {
	cmd := func(mode, extra string) string { return "python3 -I " + script + " " + mode + extra }
	return map[string]any{"foreman": map[string]any{
		"PreToolUse": []any{map[string]any{"matcher": agyHookMatcher, "hooks": []any{map[string]any{"type": "command",
			"command": "env HW_WORKDIR=" + dir + " " + cmd("pre", " --budget "+itoa(agyPreBudget)), "timeout": agyPreTimeout}}}},
		"PreInvocation": []any{map[string]any{"type": "command", "command": cmd("brainer-invocation", " --project "+dir), "timeout": 60}},
		"Stop":          []any{map[string]any{"type": "command", "command": cmd("brainer-stop", " --project "+dir), "timeout": 60}},
	}}
}

// agyBrainerPlugin is the lane's plugin files: hooks.json, plugin.json, and the rules the lane's Claude brainer loads by
// traversal, generated the way an executor's are. Written under dir, replacing the last launch's.
func (b *brainRun) agyBrainerPlugin(dir string) bool {
	plug := dir + "/.hw-agy/foreman"
	for _, sub := range []string{"rules", "skills", "agents"} {
		os.RemoveAll(plug + "/" + sub)
	}
	hooks := agyBrainerHooks(cleanJoin(b.binDir+"/..", "setup/guards/agy_hook.py"), dir)
	put := func(p string, v any) bool {
		body, _ := json.MarshalIndent(v, "", "  ")
		if os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, append(body, '\n'), 0o644) != nil {
			b.errf("brain: could not write %s: an antigravity brainer is not opened without its guard. Nothing was started.\n", p)
			return false
		}
		return true
	}
	if !put(plug+"/plugin.json", map[string]string{"name": "foreman"}) || !put(plug+"/hooks.json", hooks) {
		return false
	}
	for _, r := range agyRuleFiles(agyRuleSourcesOf(b.getenv, b.brain, b.proj, dir)) {
		if os.MkdirAll(plug+"/rules", 0o755) != nil || os.WriteFile(plug+"/rules/"+r.name, r.body, 0o644) != nil {
			b.errf("brain: could not write the rules of the antigravity brainer under %s. Nothing was started.\n", plug)
			return false
		}
	}
	// the skills and specialists a Claude brainer of the lane sees (the lane's own .claude, then the brain's: Claude Code reads
	// each directory from the lane up), as the plugin's skills/ and agents/ (agy reads no .claude/skills or .claude/agents)
	lane, brain := dir+"/.claude", b.brain+"/.claude"
	files := append(agyAgentFiles(lane+"/agents", brain+"/agents"), agySkillFiles(append(agySkillsIn(lane+"/skills"), agySkillsIn(brain+"/skills")...))...)
	for _, f := range files {
		if os.MkdirAll(filepath.Dir(plug+"/"+f.name), 0o755) != nil || os.WriteFile(plug+"/"+f.name, f.body, 0o644) != nil {
			b.errf("brain: could not write the skills and agents of the antigravity brainer under %s. Nothing was started.\n", plug)
			return false
		}
	}
	// the pointer last: a lane never names a plugin that is not whole
	return put(dir+"/.agents/plugins.json", map[string]any{"entries": []any{map[string]string{"path": dir + "/.hw-agy"}}})
}

// agyBrainerArgs is an antigravity brainer's argv after `--` (and the program, b.agyProgram): the plugin written, the model the
// roster of `agy models` tops (a brainer's judgment drives every lane: not the executors' cheapest), the lane directory trusted for this session only (never agy's settings.json), and the
// conversation to resume.
func (b *brainRun) agyBrainerArgs() ([]string, int) {
	exe := agyExePath(b.getenv("PATH"), b.home)
	if exe == "" {
		b.errf("brain: agy is neither on PATH nor at ~/.local/bin/agy. Install it (https://antigravity.google/cli/install.sh). Nothing was started.\n")
		return nil, 1
	}
	if !b.agyBrainerPlugin(b.dir) {
		return nil, 1
	}
	roster, src, asked := agyRosterOf(b.getenv, false)
	if !asked {
		b.errf("brain: antigravity: %s: the model is picked from a list that may be stale\n", src)
	}
	model := agyTopTier(roster)
	if model == "" {
		b.errf("brain: antigravity: %s lists no gemini-* slug (%s), so there is no model to start the brainer on. Nothing was started.\n", src, strings.Join(roster, " "))
		return nil, 1
	}
	b.agyProgram = exe
	args := []string{"--"}
	if b.permissions == "skip" {
		args = append(args, "--dangerously-skip-permissions")
	}
	args = append(args, "--model", model)
	args = append(args, agyTrustWords(b.dir)...)
	if b.resume != "" && !b.noConversation {
		args = append(args, "--conversation", b.resume)
	}
	return args, 0
}
