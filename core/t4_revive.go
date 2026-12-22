package main

// hw revive <lane> <task> [--run <id>] [--dry-run] — a port of cmd_revive (bin/hw:7985-8328) and of the
// argument block that calls it (_usage_revive and `if [ "${1:-}" = revive ]`, bin/hw:12106-12137), byte for
// byte: the same words, the same refusals in the same order, and the same calls to herdr, in the same order.
//
// What it does: repeats a run's RECORDED cwd, env and session resume in a new tab, refusing whatever was not
// recorded. A fact that is not on disk is a refusal, never an inference. It touches the run directory (the
// `tab` file, receipt lines, the `reopened` marker) and creates one tab through herdr.
//
// Every top-level name of the verb starts with `revive` (the packages of the four writers of train T4 merge).

import (
	"hwcore/internal/lifecycle"

	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"hwcore/internal/mux"
)

const reviveUsage = "usage: hw revive <lane> <task> [--run <id>] [--dry-run]  (hw revive --help)"

const reviveHelp = `hw revive <lane> <task> [--run <id>] [--dry-run]

  Repeat a run's recorded cwd, env and session resume in a new tab; refuses
  anything not recorded (cwd gone, no session, no env).

  --run <id>   revive that run (a directory name under the task's .hw/, e.g.
               20261006-153531-98770) instead of the task's latest one. Refused
               for an unknown id (the runs that exist are named) and for a run
               whose session is still live in a pane (the pane is named).
  --dry-run    print what would be repeated; the output says which run was
               chosen and whether --run chose it or it was defaulted to the latest.
`

// reviveRun is the state cmd_revive keeps in its locals and in the globals its helpers read.
type reviveRunState struct {
	proj, task  string
	rundir      string
	cwd         string
	agentArgs   string // AGENT_ARGS
	piPersonal  bool   // recorded personal Pi profile, not the current lane or ambient environment
	explorerArm bool   // EXPLORER_ARM: the revived claude gets the cheap explorer by file + function (EXPLORER_RUNDIR is rundir)
	permissions string // PERMISSIONS
	permSrc     string
}

// reviveDie is _revive_die: the refusal, on stderr, and status 1.
func (a *app) reviveDie(msg string) {
	a.err.Write([]byte(a.cErr + "hw revive REFUSED:" + a.c0 + " " + msg + "\n"))
	panic(exitNow{1})
}

func (a *app) cmdRevive() int {
	// bin/hw runs `need herdr; need git` before anything
	for _, c := range []string{"herdr", "git"} {
		if c == "herdr" && mux.Backend(a.getenv) == mux.HC { // an app run needs hc, not herdr; a TUI run on this machine finds out below
			continue
		}
		if _, err := exec.LookPath(c); err != nil {
			a.die("missing required command: " + c)
		}
	}
	args := a.args
	dry, wantRun := false, ""
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			a.printf("%s", reviveHelp)
			return 0
		}
	}
	if len(args) < 2 {
		a.die(reviveUsage)
	}
	proj, task := args[0], args[1]
	rest := args[2:]
	for len(rest) > 0 {
		switch {
		case rest[0] == "--dry-run":
			dry = true
		case rest[0] == "--run":
			if len(rest) < 2 || rest[1] == "" {
				a.die("--run needs a run id. " + reviveUsage)
			}
			wantRun = rest[1]
			rest = rest[1:]
		case strings.HasPrefix(rest[0], "--run="):
			wantRun = strings.TrimPrefix(rest[0], "--run=")
			if wantRun == "" {
				a.die("--run needs a run id. " + reviveUsage)
			}
		default:
			a.die(reviveUsage)
		}
		rest = rest[1:]
	}
	a.reviveCmd(a.c.t.canonProject(proj), task, dry, wantRun)
	return 0
}

// reviveTaskRundirs is _task_rundirs: the run directories of a task under base, newest first. base is the
// directory reviveCmd resolved (the lane worktree, or the work directory when the worktree recorded no runs).
func reviveTaskRundirs(base string) []string {
	if !isDir(base + "/.hw") {
		return nil
	}
	var out []string
	for _, r := range RunIDs(base + "/.hw") {
		out = append(out, base+"/.hw/"+r)
	}
	return out
}

func reviveEnvGet(env []KV, key string) string {
	for _, kv := range env {
		if kv.Key == key {
			return kv.Value
		}
	}
	return ""
}

// Personal Pi resumes the recorded process selection, not the launch's original default nor Pi's cross-provider
// session recovery. Pi restores the session's thinking entry; the startup adapter checks exact identity and auth
// configuration after CLI resolution, which can fuzzy-match even with an explicit --provider.
func revivePersonalPi(rundir, cwd, sid, args string, env []KV) (string, []KV, error) {
	dir := filepath.Join(rundir, "pi-agent")
	info, statErr := os.Lstat(dir)
	if filepath.Dir(rundir) != filepath.Join(cwd, ".hw") || reviveEnvGet(env, "HW_PI_PROFILE") != piPersonalProfile ||
		reviveEnvGet(env, "PI_CODING_AGENT_DIR") != dir || statErr != nil || !info.IsDir() {
		return "", nil, fmt.Errorf("the recorded per-run personal Pi settings are unavailable at %s; refusing ambient model routing", dir)
	}
	settings := filepath.Join(dir, "settings.json")
	file, statErr := os.Lstat(settings)
	if statErr != nil || !file.Mode().IsRegular() {
		return "", nil, fmt.Errorf("the recorded personal Pi settings file is unavailable at %s", settings)
	}
	var snapshot struct {
		Subagents struct {
			ModelScope struct {
				Enforce, Strict bool
				Allow           []string
			}
		}
	}
	settingsBytes, readErr := os.ReadFile(settings)
	scope := &snapshot.Subagents.ModelScope
	if readErr != nil || json.Unmarshal(settingsBytes, &snapshot) != nil || !scope.Enforce || !scope.Strict || !(slices.Equal(scope.Allow, piPersonalModels) || slices.Equal(scope.Allow, piPersonalModels[:3])) { // the 3-model list is what runs launched before Astra stored
		return "", nil, fmt.Errorf("the recorded personal Pi settings have no usable strict model scope at %s", settings)
	}
	var runtime struct {
		SessionID string `json:"session_id"`
		Model     string `json:"model_ref"`
	}
	raw, err := os.ReadFile(filepath.Join(rundir, "pi-runtime.json"))
	if err != nil || json.Unmarshal(raw, &runtime) != nil || sid == "" || runtime.SessionID != sid {
		return "", nil, fmt.Errorf("no valid recorded personal Pi model for session %s; refusing provider fallback", sid)
	}
	// A Flash dispatch could only have been built with an explicit brief opt-in.
	// The dispatch record is independent of subsequent Pi model selections.
	if !has(piPersonalModels, runtime.Model) && !(runtime.Model == piPersonalFlash && nextDispatchModel(rundir) == piPersonalFlash) {
		return "", nil, fmt.Errorf("recorded model %q was not authorized for this personal Pi run; refusing provider fallback", runtime.Model)
	}
	if sid[0] == '-' || len(strings.Fields(sid)) != 1 || args != "--session "+sid {
		return "", nil, fmt.Errorf("personal Pi resume is not the recorded --session command; refusing to replay model arguments from it")
	}
	out := make([]KV, 0, len(env)+2)
	for _, kv := range env {
		switch kv.Key {
		case "HW_PI_ASKED_MODEL", "HW_PI_FALLBACK_MODEL", "HW_PI_FALLBACK_THINKING":
		default:
			out = append(out, kv)
		}
	}
	provider, _, _ := strings.Cut(runtime.Model, "/") // exact model allow-list checked above
	return args + " --provider " + provider + " --model " + runtime.Model, append(out,
		KV{"HW_PI_ASKED_MODEL", runtime.Model}, KV{"HW_PI_FALLBACK_MODEL", ""}, KV{"HW_PI_FALLBACK_THINKING", ""}), nil
}

// reviveDoneMarker is _run_done_marker: the done marker of the run's CURRENT task.
func reviveDoneMarker(rundir string) string {
	seq := ""
	if readableFile(rundir + "/task") {
		if b, err := os.ReadFile(rundir + "/task"); err == nil {
			seq = digitsOnly(string(b))
		}
	}
	switch seq {
	case "", "0", "1":
		return rundir + "/done"
	}
	return rundir + "/t" + seq + "/done"
}

// reviveReopenedMarker is _run_reopened_marker: beside the done marker.
func reviveReopenedMarker(rundir string) string {
	return strings.TrimSuffix(reviveDoneMarker(rundir), "/done") + "/reopened"
}

func (a *app) reviveCmd(proj, task string, dry bool, wantRun string) {
	chosen := "defaulted: the task's latest run"
	if !a.c.t.known(proj) {
		a.die("unknown lane: " + proj + " — try: " + a.c.t.namesBar())
	}
	wt := a.c.lanePath(proj, "worktree", task)
	if wt == "" {
		wt = a.c.work + "/" + proj + "/" + task
	}
	// A --worktree none task in a repo lane recorded itself in the work directory.
	if !isDir(wt + "/.hw") {
		wt = a.c.work + "/" + proj + "/" + task // # MUTATION-ANCHOR: 863-G01
	}
	if !isDir(wt + "/.hw") {
		a.reviveDie("no hw runs for " + proj + ":" + task + " (looked in " + wt + "/.hw) — nothing recorded, nothing to repeat")
	}
	runs := reviveTaskRundirs(wt)
	if len(runs) == 0 {
		a.reviveDie("no run directory under " + wt + "/.hw")
	}
	rundir := runs[0]
	if wantRun != "" { // # MUTATION-ANCHOR: 863-G02
		found := ""
		for _, r := range runs {
			if filepath.Base(r) == wantRun {
				found = r
			}
		}
		if found == "" {
			var names strings.Builder
			for _, r := range runs {
				names.WriteString(filepath.Base(r) + " ")
			}
			a.reviveDie("no run '" + wantRun + "' for " + proj + ":" + task + " — the runs that exist: " + names.String())
		}
		rundir = found
		chosen = "chosen: --run " + wantRun
	}
	receipt := rundir + "/receipt.jsonl"
	if !readableFile(receipt) {
		a.reviveDie("the selected run " + filepath.Base(rundir) + " has no receipt.jsonl, so no session was ever recorded for it. Receipts start with the run that introduced them.")
	}

	// --sandbox was removed (setup/decisions.md, 2026-11-16): a run that was dispatched under it is revived WITHOUT confinement.
	if raw, err := os.ReadFile(receipt); err == nil && strings.Contains(string(raw), `"key":"sandbox"`) {
		a.warn("run " + filepath.Base(rundir) + " was launched under --sandbox, which was removed: it is revived UNCONFINED.")
	}

	// the three facts of the receipt; a jq that fails ends bash, silently, with its own status (pipefail + set -e)
	sid, rc := reviveReceiptLast(receipt, "session_id")
	if rc != 0 {
		panic(exitNow{rc})
	}
	vendor, rc := reviveReceiptLast(receipt, "session_vendor")
	if rc != 0 {
		panic(exitNow{rc})
	}
	resume, rc := reviveReceiptLast(receipt, "session_resume")
	if rc != 0 {
		panic(exitNow{rc})
	}
	if resume == "" { // # MUTATION-ANCHOR: 863-G03
		a.reviveDie("run " + filepath.Base(rundir) + " recorded no session_resume — its executor published no session id in time (see the session_id receipt line, if any), so the conversation is not addressable and hw will not guess at it by title. 58 of setup's 143 receipts are in this state; this is one of them.")
	}
	switch vendor {
	case "claude", "pi", agyVendor: // # MUTATION-ANCHOR: 863-G29
	default:
		shown := vendor
		if shown == "" {
			shown = "absent"
		}
		a.reviveDie("session_vendor is '" + shown + "', not one of claude|pi|antigravity — no agent kind is claimed for it")
	}
	// FACT 1 AND FACT 3 FROM ONE RECORD: `cd <dir> && <vendor> <args>[   # comment]`
	if !strings.HasPrefix(resume, "cd ") || !strings.Contains(resume[3:], " && ") {
		a.reviveDie("session_resume is not in the shape hw writes (cd <dir> && <vendor> …): " + resume)
	}
	restS := resume[3:]
	i := strings.Index(restS, " && ")
	cwd := restS[:i]
	restS = restS[i+len(" && "):]
	if j := strings.Index(restS, "   #"); j >= 0 { // the recorded line may carry a hint after three spaces
		restS = restS[:j]
	}
	cmdBin, cmdArgs := restS, restS
	if k := strings.IndexByte(restS, ' '); k >= 0 {
		cmdBin, cmdArgs = restS[:k], restS[k+1:]
	}
	if cmdBin != vendorExe(vendor) { // # MUTATION-ANCHOR: 863-G22 (antigravity's resume runs `agy`)
		a.reviveDie("session_resume runs '" + cmdBin + "' but session_vendor says '" + vendor + "' — two recorded facts disagree, and hw will not pick one")
	}
	if cmdArgs == restS {
		a.reviveDie("session_resume has no arguments after '" + cmdBin + "': " + resume)
	}
	if cwd == "" {
		a.reviveDie("session_resume has an empty cd target: " + resume)
	}
	if !isDir(cwd) { // # MUTATION-ANCHOR: 863-G21
		have := sid
		if have == "" {
			have = "it"
		}
		a.reviveDie("the session survives — " + vendor + " keeps " + have + " — but its directory does not: " + cwd + " is gone. That is what `git worktree remove` produces, and hw revive does not rebuild a worktree: a rebuilt directory would give the session a tree it never worked in.")
	}

	// FACT 2. Refused when absent; refused when a line is outside the grammar.
	if !readableFile(rundir + "/env") {
		a.reviveDie("no " + rundir + "/env — this run's environment was never persisted, and hw will not reassemble one from flags")
	}
	envKVs, envErr := a.reviveEnvRecords(rundir + "/env")
	if envErr != "" {
		a.reviveDie(rundir + "/env is not in the grammar _write_run_env writes: " + envErr)
	}
	var envShown []string
	var envArgs []string
	personalPi := vendor == "pi" && (nextReceiptValue(receipt, "pi_roster") == piPersonalProfile ||
		reviveEnvGet(envKVs, "HW_PI_PROFILE") == piPersonalProfile)
	if personalPi {
		var pinErr error
		cmdArgs, envKVs, pinErr = revivePersonalPi(rundir, cwd, sid, cmdArgs, envKVs)
		if pinErr != nil {
			a.reviveDie(pinErr.Error())
		}
	}
	for _, kv := range envKVs {
		if !reviveEnvAllowed(kv.Key) || (!personalPi && (kv.Key == "PI_CODING_AGENT_DIR" || kv.Key == piRealAgentDirEnv)) {
			a.reviveDie(rundir + "/env carries " + kv.Key + ", a name hw's run env writer never writes: the run dir is the executor's to write, so nothing is revived from this file")
		}
		rec := kv.Key + "=" + kv.Value
		envArgs = append(envArgs, "--env", rec)
		envShown = append(envShown, rec)
	}
	if personalPi {
		scope := "HW_PI_PRODUCT_CONTEXT=" + (&dsp{app: a, proj: proj}).piProductContext()
		envArgs = append(envArgs, "--env", scope)
		envShown = append(envShown, scope)
	}
	if len(envArgs) == 0 { // # MUTATION-ANCHOR: 863-G20
		a.reviveDie(rundir + "/env holds no variables")
	}
	// The env file's own idea of the work directory must be the receipt's cwd.
	envWorkdir := ""
	for _, rec := range envShown {
		if strings.HasPrefix(rec, "HW_WORKDIR=") {
			envWorkdir = strings.TrimPrefix(rec, "HW_WORKDIR=")
		}
	}
	if envWorkdir != "" && envWorkdir != cwd { // # MUTATION-ANCHOR: 863-G19
		a.reviveDie("the env file says HW_WORKDIR=" + envWorkdir + " and the receipt's resume says cd " + cwd + " — two recorded facts disagree, and hw will not pick one")
	}
	a.printf("\n  %srevive %s:%s%s  run %s  (%s)\n", a.cB, proj, task, a.c0, filepath.Base(rundir), chosen)
	a.printf("    cwd      %s\n", cwd)
	a.printf("    vendor   %s\n", vendor)
	shownSid := sid
	if shownSid == "" {
		shownSid = "<not in receipt>"
	}
	a.printf("    session  %s\n", shownSid)
	a.printf("    resume   %s %s\n", cmdBin, cmdArgs)
	a.printf("    env      %d variables from %s\n", len(envShown), rundir+"/env")
	for _, rec := range envShown {
		a.printf("      %s\n", rec)
	}
	a.printf("\n")

	st := &reviveRunState{proj: proj, task: task, rundir: rundir, cwd: cwd, piPersonal: personalPi}
	marker := reviveDoneMarker(rundir)
	if dry {
		if isFile(marker) {
			a.info("would mark the run reopened (" + reviveReopenedMarker(rundir) + "): it reported done, so a revived executor reports again without --retask")
		} else {
			a.info("the run never reported, so nothing to reopen")
		}
		if vendor == "claude" {
			a.reviveResolvePermissions(st)
			if reviveHasWord(cmdArgs, "--dangerously-skip-permissions") {
				a.info("the recorded resume already carries --dangerously-skip-permissions")
			} else if st.permissions == "ask" {
				a.info("permissions: ask (" + st.permSrc + ") — would NOT inject --dangerously-skip-permissions")
			} else {
				a.info("would inject --dangerously-skip-permissions (today's machine policy, not part of the recorded resume identity): " + cmdBin + " " + cmdArgs + " --dangerously-skip-permissions")
			}
		}
		a.ok("dry run — nothing created, no agent started")
		return
	}

	owner, err := lifecycle.Open(rundir, false)
	if err != nil {
		a.reviveDie("cannot establish revive writer: " + err.Error())
	}
	if owner != nil {
		unlock, err := owner.Lock()
		if err != nil {
			a.reviveDie("cannot fence revive against close: " + err.Error())
		}
		defer unlock() // spans replacement launch and incarnation publication
	}
	if isFile(rundir + "/hc") { // a run of the herdr app: its terminal is an `hc run`, not a tab
		if mux.Backend(a.getenv) != mux.HC { // outside an app the caller names no core: `hc` would answer from the default one
			a.reviveDie("this run lives in the herdr app, but this process is not running as a terminal of an app (HC_TERMINAL_ID is unset, or a herdr TUI is its ancestor), so it names no app and hw will not guess which core to ask. Run hw revive from a terminal of that app. Nothing was started.")
		}
		a.reviveOnHC(st, sid, vendor, cmdArgs, envShown, marker)
		return
	}
	// One directory, one agent. AND AN UNREAD LIST IS NOT AN EMPTY ONE: `_wt_occupants` answers with three values.
	occ := (&occupantsReader{h: herdrClient{getenv: a.getenv}, win: windowsPaths(a.getenv)}).of(cwd)
	if !occ.observed {
		a.reviveDie("could not read who is already working in " + cwd + " — " + occ.why + ". Refusing rather than reviving into a directory that may already have an agent: one directory with two agents is the shared-tree collision the worktree model exists to prevent, and it leaves no trace in any diff.")
	}
	if sid != "" { // # MUTATION-ANCHOR: 863-G04
		sp, ok := a.reviveSessionPanes(sid)
		if !ok {
			a.reviveDie("could not read whether session " + sid + " is live — " + sp + ". Refusing rather than resuming a session twice.")
		}
		if sp != "" {
			a.reviveDie("session " + sid + " of run " + filepath.Base(rundir) + " is still live in " + strings.ReplaceAll(sp, "\n", " ") + " — a live session is never resumed twice")
		}
	}
	if occ.list != "" { // # MUTATION-ANCHOR: 863-G05
		a.reviveDie("an agent is already running in " + cwd + " (" + strings.ReplaceAll(occ.list, "\n", " ") + ") — revive would give one directory two agents")
	}

	pw, ok := a.reviveProjectWorkspace(proj, cwd)
	if !ok {
		a.reviveDie("could not find or create the workspace for " + proj)
	}
	a.rotateReviveIncarnation(rundir) // before a replacement can exist
	targs := append([]string{"tab", "create", "--workspace", pw, "--cwd", cwd, "--label", proj + ":" + task, "--no-focus"}, envArgs...)
	raw, trc := herdrClient{getenv: a.getenv}.capture(targs...)
	raw = bashSub(raw)
	if trc != 0 {
		a.reviveDie("herdr tab create failed: " + reviveHead(raw, 3))
	}
	tab := reviveFirstTruthy(raw, []string{"result", "tab", "tab_id"}, []string{"result", "root_pane", "tab_id"}, []string{"result", "tab_id"})
	pane := reviveFirstTruthy(raw, []string{"result", "root_pane", "pane_id"}, []string{"result", "pane", "pane_id"})
	if tab == "" || pane == "" {
		a.reviveDie("herdr created no usable tab/pane: " + reviveHead(raw, 3))
	}
	// THE TAB RECORD IS REWRITTEN, not reconstructed: the old tab is the one `hw done` closed.
	if err := os.WriteFile(rundir+"/tab", []byte(tab+"\n"), 0o666); err != nil { // # MUTATION-ANCHOR: 863-G24
		a.err.Write([]byte("hw: " + rundir + "/tab: " + reviveErrno(err) + "\n"))
		panic(exitNow{1})
	}
	a.receiptInto(rundir, "revived_tab", tab, "herdr tab create --cwd "+cwd+" --label "+proj+":"+task+" with "+itoa(len(envShown))+" --env from "+rundir+"/env")
	a.receiptInto(rundir, "revived_pane", pane, "herdr tab create reply .result.root_pane.pane_id")

	st.agentArgs = cmdArgs
	a.reviveResolvePermissions(st)
	a.reviveFrameworkArgs(st, vendor, cmdArgs, rundir)
	if !a.reviveAgentStart(st, pane, task, vendor) {
		// _agent_start giving up is not proof the pane is dead: ask once more before recommending a close
		recheck, _ := herdrClient{getenv: a.getenv}.stdout("agent", "get", pane)
		if a.reviveAgentIdle(recheck, pane, task, vendor) { // # MUTATION-ANCHOR: 863-G08
			a.receiptInto(rundir, "revived_agent", "yes (recovered after a startup-refusal recheck)", "herdr agent get "+pane+", interactive_ready=true")
			a.warn("hw's own start budget gave up, but " + pane + " is alive and idle — continuing rather than closing a working pane")
		} else {
			a.receiptInto(rundir, "revived_agent", "failed", "herdr agent start "+task+" --kind "+vendor+" --pane "+pane+" -- "+st.agentArgs)
			a.reviveDie("tab " + tab + " (pane " + pane + ") exists with the recorded environment, but `" + vendor + " " + st.agentArgs + "` did not come up in it (rechecked with herdr agent get, still not ready). The tab is left for you to read; close it with: herdr tab close " + tab)
		}
	} else {
		a.receiptInto(rundir, "revived_agent", "yes", "herdr agent start "+task+" --kind "+vendor+" --pane "+pane+" -- "+st.agentArgs+", interactive_ready=true")
	}
	gotOut, _ := herdrClient{getenv: a.getenv}.stdout("agent", "get", pane)
	got := reviveFirstTruthy(gotOut, []string{"result", "agent", "agent_session", "value"})
	if sid != "" && got != "" && got != sid { // # MUTATION-ANCHOR: 863-G23
		a.warn("the agent came up with session " + got + ", not the recorded " + sid + " — reattachment is NOT claimed; read the pane")
		a.receiptInto(rundir, "revived_session", got+" (recorded: "+sid+") — MISMATCH", "herdr agent get "+pane+" | jq .result.agent.agent_session.value")
	} else if got != "" {
		a.receiptInto(rundir, "revived_session", got, "herdr agent get "+pane+" | jq .result.agent.agent_session.value")
	}

	a.reviveReopen(rundir, marker)
	a.ok("revived " + proj + ":" + task + " in tab " + tab + ", pane " + pane + " — " + vendor + " " + st.agentArgs + " in " + cwd)
	a.info("nothing was rebuilt: worktree, ports and database are whatever the directory still holds")
}

// reviveErrno is the strerror text bash prints for a failed redirect.
func reviveErrno(err error) string {
	if pe, ok := err.(*os.PathError); ok {
		err = pe.Err
	}
	s := err.Error()
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// reviveSessionPanes is _revive_session_panes: "<pane> (<agent>, <status>)" for each herdr agent whose
// agent_session.value is sid, or why the list could not be read (an unread list is not an empty one).
func (a *app) reviveSessionPanes(sid string) (string, bool) {
	raw, ok := herdrClient{getenv: a.getenv}.stdout("agent", "list")
	vals, perr := parseStream([]byte(bashSub(raw)))
	if !ok || perr != nil || len(vals) == 0 || !reviveJqTrue(bashSub(raw), func(v *jval) (bool, bool) {
		r, k := reviveJqPath(v, "result", "type")
		return k && reviveStrEq(r, "agent_list"), k
	}) {
		return "herdr agent list did not answer", false
	}
	var lines []string
	for _, v := range vals {
		res, k := reviveJqPath(v, "result", "agents")
		if !k {
			break
		}
		var items []*jval
		switch res.kind {
		case vArr:
			items = res.arr
		case vObj:
			for _, m := range res.obj {
				items = append(items, m.v)
			}
		case vNull:
		default:
			break
		}
		for _, ag := range items {
			val, k := reviveJqPath(ag, "agent_session", "value")
			if !k {
				break
			}
			if val.kind != vStr || val.s != sid { // (.agent_session.value // "") == $s
				continue
			}
			pid, _ := reviveJqPath(ag, "pane_id")
			ag1, _ := reviveJqPath(ag, "agent")
			as, _ := reviveJqPath(ag, "agent_status")
			lines = append(lines, reviveText(pid)+" ("+reviveOr(ag1, "?")+", "+reviveOr(as, "?")+")")
		}
	}
	return strings.Join(lines, "\n"), true
}

// reviveText is "\(x)" in a jq string interpolation: a string as itself, anything else as JSON.
func reviveText(v *jval) string {
	if v == nil {
		return "null"
	}
	if v.kind == vStr {
		return v.s
	}
	return v.toJSON()
}

// reviveOr is "\(x // def)".
func reviveOr(v *jval, def string) string {
	if v == nil || !v.truthy() {
		return def
	}
	return reviveText(v)
}
