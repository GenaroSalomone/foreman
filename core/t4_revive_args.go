package main

// What hw revive hands the agent: the machine's permissions policy, the env file read back,
// the workspace the tab goes into, and the args the recorded `resume` never carried because they are POLICY and
// not identity (the permissions flag, the brain guard, the engram label proxy, the artifact tools).

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

// reviveResolvePermissions is hw_permissions_resolve "" (bin/project-spaces.sh) followed by its caller's
// `|| _revive_die "$PERMISSIONS_ERR"`: ask|skip, from HW_PERMISSIONS, the machine file, or the default.
func (a *app) reviveResolvePermissions(st *reviveRunState) {
	cfg := a.getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = a.getenv("HOME") + "/.config"
	}
	f := cfg + "/hw/permissions"
	v, src := "", ""
	if p := a.getenv("HW_PERMISSIONS"); p != "" {
		v, src = p, "HW_PERMISSIONS"
	} else if isFile(f) {
		if b, err := os.ReadFile(f); err == nil {
			v = strings.Map(func(r rune) rune {
				if unicode.IsSpace(r) {
					return -1
				}
				return r
			}, string(b))
		}
		src = "machine config " + f
	} else {
		v, src = "skip", "default (recommended)"
	}
	switch v {
	case "ask", "skip":
		st.permissions, st.permSrc = v, src
		return
	}
	st.permissions, st.permSrc = "skip", src
	a.reviveDie("permissions must be ask or skip (got: '" + v + "', from " + src + ")")
}

// reviveEnvAllowed reports whether `hw revive` may replay a name from the run env. The file sits in the
// executor-writable workdir, and the replay starts the pane's shell with whatever that file says, so
// only the names _write_run_env writes (core/t5l_env.go) pass, by exact name: BASH_ENV, ZDOTDIR, ENV, PATH, DYLD_*,
// HW_CORE and every other HW_*/ENGRAM_* name hw never wrote are refused.
var reviveEnvAllowedNames = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`HW_PROJECT HW_TASK HW_WORKDIR HW_RUN HW_ARTIFACTS TMPDIR HW_LOCK_DIR HW_BRAIN_ROOT ENGRAM_PROJECT
		HW_EXECUTOR_VENDOR HW_INVOKER_VENDOR HW_INVOKER_SESSION HW_INVOKER_ENDPOINT
		HW_PORT_WEB HW_PORT_API AGENT_BROWSER_NAMESPACE HW_BROWSER_PROFILE AGENT_BROWSER_PROFILE HW_REVIEW_BASE_REF HW_REVIEW_BASE_BRANCH
		CLAUDE_CONFIG_DIR CLAUDE_CODE_DISABLE_AUTO_MEMORY CLAUDE_CODE_SUBAGENT_MODEL
		HW_NEXT_WAIT_MS HW_PI_BRAIN_GUARD
		HW_PI_FALLBACK_MODEL HW_PI_FALLBACK_THINKING HW_PI_ASKED_MODEL HW_PI_SUBAGENTS_DIR HW_PI_SUBAGENT_MODELS HW_PI_PROFILE
		HW_PI_EXPLORE_AGENT HW_PI_CLAUDE_AGENT_DIRS HW_PI_PLUGIN_AGENT_DIRS PI_SUBAGENT_EXTRA_AGENT_DIRS HW_INVOKER_PANE
		PI_CODING_AGENT_DIR HW_PI_REAL_AGENT_DIR HW_PI_VERBOSE_TRANSCRIPT
		HW_NO_REPORT HW_CHAINING_ENABLED HW_CHAINING_LEASE_SECONDS HW_CHAINING_LEASE_REASON HW_CHAINING_LEASE_HOLDER
		HW_LAUNCH_MODE`) {
		reviveEnvAllowedNames[k] = true
	}
}

func reviveEnvAllowed(key string) bool { return reviveEnvAllowedNames[key] }

// reviveEnvRecords is `runenv dump --nul` (strict): the run's env as KEY=value records, or the diagnostic
// runenv prints for a file outside the grammar.
func (a *app) reviveEnvRecords(file string) ([]KV, string) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, "runenv: cannot read " + file + ": " + reviveErrno(err)
	}
	kvs, perr := ParseEnv(data, false, false)
	if perr == nil {
		return kvs, ""
	}
	// the words are runenv's (a Python repr of the line, the codec's own account of a bad byte): ask it
	var stderr bytes.Buffer
	cmd := exec.Command(a.reviveBinDir()+"/runenv", "dump", "--nul", file)
	cmd.Stderr = &stderr
	if cmd.Run() != nil && stderr.Len() > 0 {
		return nil, bashSub(stderr.String())
	}
	return nil, "runenv: " + perr.Error()
}

// reviveWorkspaceByLabel is _ws_id_by_label: herdr workspace list | jq … | head -1.
func (a *app) reviveWorkspaceByLabel(label string) string {
	out, _ := herdrClient{getenv: a.getenv}.stdout("workspace", "list")
	vals, _ := parseStream([]byte(out))
	var outs []string
docs:
	for _, v := range vals {
		res, ok := reviveJqPath(v, "result", "workspaces")
		if !ok {
			continue
		}
		var items []*jval
		switch res.kind {
		case vArr:
			items = res.arr
		case vObj:
			for _, m := range res.obj {
				items = append(items, m.v)
			}
		default:
			continue docs // Cannot iterate
		}
		for _, w := range items {
			l, ok := reviveJqPath(w, "label")
			if !ok {
				continue docs
			}
			if l.kind == vStr && l.s == label {
				id, ok := reviveJqPath(w, "workspace_id")
				if !ok {
					continue docs
				}
				outs = append(outs, reviveRaw(id))
			}
		}
	}
	if len(outs) == 0 {
		return ""
	}
	first := outs[0]
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	return first
}

// reviveProjectWorkspace is _project_workspace: the project's workspace, created on demand and never closed.
func (a *app) reviveProjectWorkspace(proj, workdir string) (string, bool) {
	if !a.c.t.known(proj) {
		a.warn("no workspace label for lane '" + proj + "'")
		return "", false
	}
	label, _, _ := a.reviveLaneFields(proj)
	if ws := a.reviveWorkspaceByLabel(label); ws != "" {
		return ws, true
	}
	raw, rc := herdrClient{getenv: a.getenv}.capture("workspace", "create", "--cwd", workdir, "--label", label, "--no-focus")
	raw = bashSub(raw)
	if rc != 0 {
		a.warn("herdr workspace create failed for " + label + ": " + reviveHead(raw, 1))
		return "", false
	}
	// jq -r '.result.workspace.workspace_id // .result.workspace_id': the last alternative prints even a null
	vals, _ := parseStream([]byte(raw))
	var outs []string
docs:
	for _, v := range vals {
		for i, p := range [][]string{{"result", "workspace", "workspace_id"}, {"result", "workspace_id"}} {
			cur, ok := reviveJqPath(v, p...)
			if !ok {
				continue docs
			}
			if cur.truthy() || i == 1 {
				outs = append(outs, reviveRaw(cur))
				continue docs
			}
		}
	}
	ws := bashSub(strings.Join(outs, "\n"))
	if ws == "" || ws == "null" {
		a.warn("herdr workspace create returned no id for " + label)
		return "", false
	}
	return ws, true
}

// reviveEngramProxy is _engram_proxy_args (bin/hw:4641) for a revive (never a dry run): the args that put the
// engram label proxy in front of `engram mcp`, as claude's --mcp-config. It starts from an empty AGENT_ARGS.
func (a *app) reviveEngramProxy(proj string) string {
	label := a.c.t.get(proj, "engram")
	if label == "" {
		label = "brain"
	}
	proxy := a.reviveBrainRoot() + "/bin/engram-label-proxy"
	eng := "engram"
	if p, err := exec.LookPath("engram"); err == nil {
		eng = p
	}
	cache := a.getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = a.getenv("HOME") + "/.cache"
	}
	file := cache + "/hw/engram-mcp-" + label + ".json"
	if label == "" || strings.Trim(label, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-") != "" {
		a.die("engram label '" + label + "' cannot travel as one word to the engram proxy")
	}
	if strings.IndexFunc(proxy+eng+file, unicode.IsSpace) >= 0 {
		a.die("the engram proxy cannot be passed as one word: a path has whitespace (" + proxy + ", " + eng + ", " + file + ")")
	}
	if st, err := os.Stat(proxy); err != nil || st.Mode()&0o111 == 0 {
		a.die("the engram label proxy is not on disk at " + proxy + ", and an executor is not launched with an unguarded engram")
	}
	doc := "{\n  \"mcpServers\": {\n    \"engram\": {\n      \"command\": " + reviveJSONString(proxy) + ",\n      \"args\": [\n        \"--label\",\n        " +
		reviveJSONString(label) + ",\n        \"--\",\n        " + reviveJSONString(eng) + ",\n        \"mcp\",\n        \"--tools=agent\"\n      ]\n    }\n  }\n}\n"
	if os.MkdirAll(filepath.Dir(file), 0o777) != nil || os.WriteFile(file, []byte(doc), 0o666) != nil {
		a.die("could not write the engram proxy's --mcp-config at " + file)
	}
	return "--mcp-config " + file
}

func reviveJSONString(s string) string {
	var sb strings.Builder
	writeJSONString(&sb, s)
	return sb.String()
}

// reviveBrainGuardOn is _brain_guard_on: the lane is guarded AND the guard is on disk.
func (a *app) reviveBrainGuardOn(proj string) bool {
	if _, _, guard := a.reviveLaneFields(proj); !guard {
		return false
	}
	return brainGuardFilesIn(a.reviveBrainRoot() + "/setup/guards")
}

// revivePluginDirs is pluginsArgs for a run that already exists: one directory per plugin the run's receipt says the
// brief declared (`plugins`, written at dispatch), as <brain>/plugins/<name>, only where the pinned copy is installed.
func (a *app) revivePluginDirs(rundir string) []string {
	v, rc := reviveReceiptLast(rundir+"/receipt.jsonl", "plugins")
	if rc != 0 || v == "" || strings.HasPrefix(v, "NOT APPLIED") {
		return nil
	}
	var out []string
	for _, n := range strings.Split(v, ",") {
		dir := a.reviveBrainRoot() + "/plugins/" + n
		if n != "" && isFile(dir+"/.claude-plugin/plugin.json") {
			out = append(out, dir)
		}
	}
	return out
}

// reviveFrameworkArgs is the block of cmd_revive that, after the tab exists, adds to AGENT_ARGS what the
// recorded resume could not carry: INJECTED, NOT REPLAYED.
func (a *app) reviveFrameworkArgs(st *reviveRunState, vendor, cmdArgs, rundir string) {
	args := st.agentArgs
	// pi's guard, turn-end hook and engram proxy are its extensions: policy, appended exactly as a fresh launch does.
	if vendor == "pi" {
		if !reviveHasWord(args, "-e "+a.reviveBrainRoot()+"/setup/pi/hw-executor.ts") { // # MUTATION-ANCHOR: 863-G26
			ext, skills := a.revivePiArgs(st.proj, st.piPersonal)
			if st.piPersonal {
				ext += (&dsp{app: a, proj: st.proj}).piPersonalUIArgs()
			}
			args += " " + ext + " " + skills
		}
		// Work retains its appended lane rules; personal Pi scopes them inside the adapter.
		if add := piLaneRulesArgFor(a.c.brain, st.proj); !st.piPersonal && add != "" && !reviveHasWord(args, strings.TrimSpace(add)) {
			args += add
		}
	}
	// antigravity: the run's plugin (hooks, rules) is still where .agents/plugins.json names it, under this same run dir, so
	// what the resume cannot carry is the permission mode and the session-only trust of the workdir (agyTrustWords)
	if vendor == agyVendor {
		if !reviveHasWord(cmdArgs, "--dangerously-skip-permissions") && st.permissions == "skip" {
			args += " --dangerously-skip-permissions"
		}
		if !strings.Contains(args, "trustedWorkspaces") {
			args += " " + strings.Join(agyTrustWords(st.cwd), " ")
		}
	}
	if vendor == "claude" {
		if !reviveHasWord(cmdArgs, "--dangerously-skip-permissions") {
			if st.permissions == "skip" { // # MUTATION-ANCHOR: 863-G12
				args += " --dangerously-skip-permissions"
			}
		}
		if a.reviveBrainGuardOn(st.proj) {
			plugin := a.reviveBrainRoot() + "/setup/guards/brain-guard"
			if !reviveHasWord(args, "--plugin-dir "+plugin) {
				args += " --plugin-dir " + plugin
			}
		}
		// the brief's review plugins: the recorded `--resume` line carried them, and a hand-edited one may not
		for _, plugin := range a.revivePluginDirs(rundir) { // # MUTATION-ANCHOR: 1150-G06
			if !reviveHasWord(args, "--plugin-dir "+plugin) {
				args += " --plugin-dir " + plugin
			}
		}
		if !reviveHasWord(args, "--mcp-config") {
			rev := args
			args = rev + " " + a.reviveEngramProxy(st.proj)
		}
		// its artifact tools: the account is the one the revived pane will actually run under
		acct := "default"
		if cfg := a.reviveEnvValue(rundir, "CLAUDE_CONFIG_DIR"); cfg != "" {
			if cfg == a.getenv("HOME")+"/.claude-personal" {
				acct = "personal"
			} else {
				acct = "unknown:" + cfg
			}
		}
		_, want, _ := a.reviveLaneFields(st.proj)
		tools := vdDisallowed(false)
		if want == "deny" || want != acct { // # MUTATION-ANCHOR: 863-G13
			tools = vdDisallowed(true)
		}
		if !reviveHasWord(args, "--disallowedTools") {
			args += " --disallowedTools " + tools
		}
		// and the skill listings it never uses, plus the brainer rules a setup worktree's root CLAUDE.md would load: one --settings
		// file in the run's own directory, as at launch
		if file := executorSettingsFile(rundir); !reviveHasWord(args, "--settings") && !vdSpace(file) {
			lane := a.reviveLaneObj(st.proj)
			if os.WriteFile(file, []byte(executorSettings(compactFile(a.c.brain, "executor"), a.c.t.sources, brainRulesPath(lane, st.cwd), lane)+"\n"), 0o600) == nil {
				args += " --settings " + file
			} else {
				a.warn("the executor's settings file could not be written to " + file + ": this executor starts with every skill listed")
			}
		}
		// And its cheap explorer: policy too, the recorded `--resume` never carried it. It goes to the revived run's own
		// directory by file and function (reviveAgentStart), not by argument; a recorded line that already carries --agents
		// (hand-edited) is left alone rather than given the explorer twice.
		st.explorerArm = false
		if !reviveHasWord(args, "--agents") && a.explorerFor(st.proj).claudeJSON() != "" { // # MUTATION-ANCHOR: 1007-G02
			st.explorerArm = true
		}
	}
	st.agentArgs = args
}

// reviveEnvValue is `runenv --bare get <rundir> KEY || true`.
func (a *app) reviveEnvValue(rundir, key string) string {
	data, err := os.ReadFile(rundir + "/env")
	if err != nil {
		return ""
	}
	kvs, perr := ParseEnv(data, true, true)
	if perr != nil {
		return ""
	}
	for _, kv := range kvs {
		if kv.Key == key {
			return kv.Value
		}
	}
	return ""
}

// reviveLaneObj is the lane's object in the table file, nil when the file or the lane is missing.
func (a *app) reviveLaneObj(proj string) *jval {
	data, err := os.ReadFile(a.c.t.file)
	if err != nil {
		return nil
	}
	vals, _ := parseStream(data)
	if len(vals) == 0 {
		return nil
	}
	return field(field(vals[0], "lanes"), proj)
}

// reviveLaneFields reads the three fields of a lane the lane table of hw-core does not keep, from the table the
// way lane_config_load emits them: `space` (tostring), `artifacts` (artifacts // "deny") and
// `brain_guard` (off only when the table says false).
func (a *app) reviveLaneFields(proj string) (space, artifacts string, guard bool) {
	guard = true
	v := a.reviveLaneObj(proj)
	if v == nil {
		return
	}
	space = orDefault(field(v, "space"), "")
	artifacts = orDefault(field(v, "artifacts"), "deny")
	if g := field(v, "brain_guard"); g != nil && g.kind == vBool && !g.b {
		guard = false
	}
	return
}

// revivePiArgs is `$(_pi_extension_args)` and `$(_pi_skill_args)` as cmd_revive calls them: the dispatch's own builders
// on a dispatch that holds the lane (cmd_revive sets PROJ) and no brief (BRIEF is never set). So a product lane's own
// skills ARE named, and the brief's plugins are not (`_plugins_declared` of no brief is empty). A die of the extension
// builder ends bash's subshell, which `|| _revive_die` then words; the builder's own message has already been said.
func (a *app) revivePiArgs(proj string, personal bool) (ext, skills string) {
	d := &dsp{app: a, proj: proj} // # MUTATION-ANCHOR: 863-G32
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(exitNow); ok {
					a.reviveDie("could not build pi's extension set") // # MUTATION-ANCHOR: 863-G31
				}
				panic(r)
			}
		}()
		ext = d.piExtensionArgs()
	}()
	return ext, d.piSkillArgsFor(personal)
}
