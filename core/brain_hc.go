package main

// THE BRAINER IN THE HERRD APP (herdr-app-brain, step 2 of «foreman en la herdr app»).
//
// `brain <lane>` run from an herdr-core (`hc`) terminal builds the brainer as an
// hc terminal instead of a herdr workspace tab, and that terminal is a valid
// return address for the executors the brainer dispatches:
//
//   - the label `label=brain` — the TUI's `pane rename … brain`, written as a
//     key=value because hc labels are a map;
//   - its cwd is the lane's brain directory, so one lane cannot be mistaken for
//     another;
//   - `herdr.space=<the lane's space>` opts it into the app's window (MEASURED
//     2026-11-09: an id the app does not know becomes a new space; `herdr-app do
//     agent.focus --terminal <t>` answers `{"ok":true}`, and `herdr-app status`
//     then names that space, tab and pane).
//
// The backend is core/internal/mux's choice — the same one the turn-end tokens
// make, not a second one. A TUI pane takes the path it always took, byte for
// byte: nothing here runs with no HC_TERMINAL_ID.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hwcore/internal/mux"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// hcBackend is the one question this file asks.
func (b *brainRun) hcBackend() bool { return b.viaHC || mux.Backend(b.getenv) == mux.HC }

// isHCAddr is mux.IsHCAddress for this run: an hc address is `t7` or `machine/t7`, never a herdr pane id (those carry a colon).
func (b *brainRun) isHCAddr(addr string) bool {
	return addr != "" && !strings.Contains(addr, ":") && b.hcBackend()
}

// herdrGone says whether herdr has no server AND the app's core can run the brainer instead: the herdr TUI server is off since
// the root move, and its refusal must not stop a caller that is not itself an app terminal (a plain shell, after a reboot)
// from using the core that is up. Any other failure of herdr, and a core that does not answer, are not "gone": the caller
// refuses as it always did. It never starts the herdr server.
//
// THE ONE PLACE this is decided (launch, relaunch and restore each pass the herdr reply they got). Every reply is judged on its
// own: one that did not fail, or failed for another reason, is never "gone", whatever was decided before, so no caller needs its
// own failure guard. Only the question to the core is memoized: the first reply that says "no server" asks it, once per process,
// and the app route (viaHC) is taken on that answer and kept.
func (b *brainRun) herdrGone(r brainRes) bool {
	if r.RC == 0 || !proc.HerdrNoServer(r.Out+r.Err) {
		return false
	}
	if !b.herdrChecked {
		b.herdrChecked = true
		_, answered := hcLsTerminals(b.hc(brainCmd{KeepErr: true}, "ls", "--json").Out)
		b.viaHC = answered
	}
	return b.viaHC
}

// hc runs `hc <args>` through the same seam as herdr.
func (b *brainRun) hc(c brainCmd, args ...string) brainRes {
	c.Name, c.Args = "hc", args
	return b.run(c)
}

// herdrApp runs `herdr-app <args>`: the app's own commands (showing a terminal).
func (b *brainRun) herdrApp(c brainCmd, args ...string) brainRes {
	c.Name, c.Args = "herdr-app", args
	return b.run(c)
}

// hcAppFn is `herdr-app <args>` as the helpers shared with hw take it: (stdout, exit status).
func (b *brainRun) hcAppFn() func(args ...string) (string, int) {
	return func(a ...string) (string, int) { r := b.herdrApp(brainCmd{}, a...); return r.Out, r.RC }
}

// hcStr is one string field of an hc reply, "" when absent.
func hcStr(m jsonval.Jmap, k string) string {
	if jsonval.PyTruthy(m[k]) {
		return jsonval.PyStr(m[k])
	}
	return ""
}

// hcTerm is the part of `hc ls` TerminalInfo the brainer lookup reads.
type hcTerm struct{ addr, cwd string }

// hcTerminals is `hc ls --json --label <k=v>…` — `hc ls` lists the live terminals
// (careful: `--all` would add finished ones) carrying every one of those labels.
// false is a refusal and not an empty list — a failed `hc ls`
// is not evidence that no brainer exists, and reading it as one builds a second.
func (b *brainRun) hcTerminals(labels ...string) ([]hcTerm, bool) {
	args := []string{"ls", "--json"}
	for _, l := range labels {
		args = append(args, "--label", l)
	}
	r := b.hc(brainCmd{KeepErr: true}, args...)
	raw := proc.BrTrimNL(r.Out)
	if r.RC != 0 {
		b.errf("brain: `hc ls` failed (exit %d), so whether the %s brainer is open is UNKNOWN.\n", r.RC, b.proj)
		b.errf("brain: refusing to continue — reading a failed query as \"nothing found\" is how one lane\n")
		b.errf("brain: ends up with two brainers. hc said: %s\n", headLinesSpaced(r.Err+raw, 2))
		return nil, false
	}
	v, ok := proc.BjParse(raw)
	list, isList := proc.BjGet(v, "terminals").([]any)
	if !ok || !isList {
		b.errf("brain: `hc ls --json` exited 0 but its reply has no terminals array, so it cannot be read as\n")
		b.errf("brain: \"none\". Refusing to continue. It said: %s\n", headLinesSpaced(raw, 2))
		return nil, false
	}
	out := make([]hcTerm, 0, len(list))
	for _, e := range list {
		m, isMap := e.(jsonval.Jmap)
		if !isMap {
			continue
		}
		out = append(out, hcTerm{addr: hcStr(m, "address"), cwd: hcStr(m, "cwd")})
	}
	return out, true
}

// hcUnsupported names the flag the app route does not run, "" when none. --self and --await-idle run (brain_hc_self.go).
func (b *brainRun) hcUnsupported() string {
	if b.inPane != "" {
		return "--in-pane"
	}
	return ""
}

// hcTabName is the name of the brainer's tab in the app, whatever the vendor: one brainer per lane (`label=brain`), so the
// TUI's `brainer:oc` split has no counterpart here.
const hcTabName = "brain"

// hcName is the terminal's name. `hc run --name` takes 1-32 of a-z 0-9 - _ and
// refuses a name already live; both are the core's to enforce, so nothing here
// truncates into a name another lane could collide with.
func (b *brainRun) hcName() string { return "brain-" + b.proj }

// hcGet is `hc get <addr> --json`: the terminal's own fields (labels, cwd), and
// false when it cannot be read.
func (b *brainRun) hcGet(addr string) (jsonval.Jmap, bool) {
	res := b.hc(brainCmd{}, "get", addr, "--json")
	v, ok := proc.BjParse(proc.BrTrimNL(res.Out))
	m, isMap := v.(jsonval.Jmap)
	return m, ok && isMap && res.RC == 0 // a record printed with a failing exit is not an answer (hcAgentRead's rule)
}

// hcListed is the addresses `hc ls` lists; nil when it could not say ("not answered", never "none": an answer with no terminals is an empty map).
func (b *brainRun) hcListed() (listed map[string]bool) {
	res := b.hc(brainCmd{}, "ls", "--json")
	terms, ok := hcLsTerminals(res.Out)
	if !ok || res.RC != 0 {
		return nil
	}
	listed = map[string]bool{}
	for _, e := range terms {
		if m, isMap := e.(jsonval.Jmap); isMap {
			listed[hcStr(m, "address")] = true
		}
	}
	return listed
}

// sameDir is two paths naming one directory, and "" names none of them:
// jsonval.PyRealpath("") is the process's own cwd, which would make a reply without a cwd
// compare equal to whatever brain was started from.
func sameDir(a, b string) bool {
	return a != "" && b != "" && jsonval.PyRealpath(a) == jsonval.PyRealpath(b)
}

// hcRefuse is the one flag the app route does not run, refused with the reason that was measured: --in-pane restarts a
// brainer INSIDE an existing herdr pane by typing into the shell under it, and an app terminal has no shell under the agent
// (`hc run … env … claude`: `hc ls` names the terminal's program as the launch argv, measured 2026-11-12).
func (b *brainRun) hcRefuse(what string) int {
	lane := "<lane>"
	if b.proj != "" {
		lane = b.proj
	}
	b.errf("brain: %s restarts a brainer inside an existing herdr pane by typing the new command into the\n", what)
	b.errf("brain: shell under it, and an app terminal has no shell under the agent: `hc run` starts the agent as\n")
	b.errf("brain: the terminal's own program, so there is nothing to type into. Nothing was sent and nothing was\n")
	b.errf("brain: restarted. On the app the same job ends the terminal and starts a new one:\n")
	b.errf("brain:   brain %s --resume <session id>   (or `brain relaunch %s`, which reads the session itself)\n", lane, lane)
	return 1
}

// launchHC is `brain <lane>` on herdr-core: focus this lane's brainer terminal or
// start one, then show it. What the TUI needs a workspace and a tab for, hc states
// as labels on one terminal.
//
// Reports that never reached the lane's brainer wait in `.hw/<run>/outbox/`; once the terminal is up they are handed to it
// through `hw outbox flush`, which delivers with channel-send's hc route.
func (b *brainRun) launchHC() int {
	if flag := b.hcUnsupported(); flag != "" {
		return b.hcRefuse(flag)
	}
	// `brain` is a brainer's verb: a run identity in its environment came from the app's launcher (QA5 G2), and the `hw outbox flush`
	// below would be refused as an executor's. The brainer it starts is cleared of it too (hcStartBrainer).
	for _, k := range hcRunIdentity {
		b.unsetenv(k)
	}
	terms, ok := b.hcTerminals("label=brain")
	if !ok {
		return 1
	}
	addr := ""
	for _, t := range terms {
		if sameDir(t.cwd, b.dir) {
			addr = t.addr
			break
		}
	}
	if b.self { // the brainer resetting ITSELF: armed now, performed by a detached process once this turn ends (brain_hc_self.go)
		return b.hcArmSelfReset(addr)
	}
	if b.awaitPane != "" { // that detached process, waiting out the turn that armed it
		if rc := b.hcAwaitIdle(addr); rc != 0 {
			return rc
		}
	}
	// --reset and --resume REPLACE the brainer: its terminal is ended and started again (brain_hc_reset.go).
	// ONLY A START needs the account and the environment: focusing the brainer that is already open must not fail
	// on them (the TUI focus path does not). A replacement resolves them BEFORE the old terminal is ended, so a
	// refusal there leaves the lane's brainer alive.
	replaced := false // # MUTATION-ANCHOR: go-1340-M02
	ended := ""       // the terminal hcEnd ended, for repointRuns
	var plan brainerLaunch
	if addr == "" || b.reset || b.resume != "" {
		var planOK bool
		if plan, planOK = b.planBrainer(b.proj); !planOK {
			return 1
		}
	}
	replacing := addr != "" && (b.reset || b.resume != "")
	if addr != "" && !replacing && b.agentAsked != "" && !b.hcOpenIsAsked(addr) {
		return 1
	}
	if replacing {
		if !b.permissionsResolve() {
			b.errf("brain: %s\n", b.permissionsErr)
			return 1
		}
		if b.resume == "" && !b.hcBlockerGate(addr) { // a resume keeps the conversation: only a reset is gated, as on herdr
			return 1
		}
		// every refusal of the start is asked BEFORE the old terminal is ended
		// Claude's arm refuses only on a failed write of its own cache files, and it writes folder trust: not asked.
		if b.kind != "claude" {
			if _, rc := b.brainerAgentArgs(plan, "", "", true); rc != 0 {
				return rc
			}
		}
		if !b.hcEnd(addr) {
			return 1
		}
		ended, addr, replaced = addr, "", true
	}
	if addr != "" && !replaced {
		b.engramRegister() // focusing the open brainer: no refusal is left, and the session is renewed as it always was
	}
	opened := false
	if addr == "" {
		var rc int
		if addr, rc = b.hcStartReporting(plan); rc != 0 {
			return rc
		}
		opened = true
	}
	// agent.focus races a terminal `hc run` has just started (measured 3/3 on 0.8.0-rc.1): it is retried, and a
	// focus that never lands does not skip the outbox flush — the report is owed to the brainer whether or not it is shown.
	focused := b.hcFocus(addr)
	b.repointRuns(addr, ended)
	b.cockpitWriter(b.kind, addr) // one writer for all brainers (its lock): a re-run, a focus or a reset never stacks writers; it drops this one when `hc get` says the terminal is gone
	if replaced {
		how := "NEW conversation"
		if b.resume != "" && !b.noConversation {
			how = "resuming " + b.resume
		}
		b.outf("restarted %s / %s (%s, %s) — %s — cwd %s\n", b.space, b.tabLabel, addr, b.kind, how, b.dir)
	} else if opened {
		b.outf("opened %s / %s (%s, %s) — cwd %s\n", b.space, b.tabLabel, addr, b.kind, b.dir)
	} else {
		// a brainer opened before the tabs were named (or whose rename missed) is named now; a name a person gave it is left (hcNameTab)
		hcNameTab(b.hcAppFn(), b.sleep, addr, hcTabName)
		b.outf("focused %s / %s (%s, %s) — cwd %s\n", b.space, b.tabLabel, addr, b.kind, b.dir)
	}
	b.flushOutbox(b.proj, addr)
	if !focused {
		b.errf("brain: %s is running but the app could not be told to show it; it is in the %s space.\n", addr, b.space)
		return 1
	}
	return 0
}

// hcOpenIsAsked says whether the brainer open at addr runs the agent this launch named with --agent. Focusing it is all an open
// brainer gets, so a launch that asked for the other agent started nothing: refused, naming the pane (the answer printed
// "focused … (t5, pi)" for a Claude brainer). A terminal `hc get` cannot read is not known to be the asked one.
func (b *brainRun) hcOpenIsAsked(addr string) bool {
	open := "claude"
	m, ok := b.hcGet(addr)
	if ok {
		argv, _ := m["argv"].([]any)
		if piArgvSession(argv) != "" {
			open = "pi"
		} else if agyArgvOpen(argv) {
			open = agyVendor
		}
	}
	if ok && open == b.agentAsked {
		return true
	}
	why := "runs " + open
	if !ok {
		why = "could not be read, so what it runs is UNKNOWN"
	}
	b.errf("brain: %s is the open brainer of %s and %s; --agent %s would not start a second one beside it. Nothing was started.\n", addr, b.proj, why, b.agentAsked)
	b.errf("brain: `brain %s` focuses it; `brain %s --reset --agent %s` ends it and starts a new conversation on %s.\n", b.proj, b.proj, b.agentAsked, b.agentAsked)
	return false
}

// hcFocus is `herdr-app do agent.focus`, tried up to 5 times a second apart: true once the app showed the terminal.
func (b *brainRun) hcFocus(addr string) bool {
	for i := 0; i < 5; i++ {
		if i > 0 {
			b.sleep(1 * time.Second)
		}
		if r := b.herdrApp(brainCmd{NoOut: true, ErrTo: true}, "do", "agent.focus", "--terminal", addr); r.RC == 0 {
			return true
		}
	}
	return false
}

// hcWaitReady holds a started brainer until its program has said a status (up to 60s), as waitThenFlush does on the TUI.
// 60s is MEASURED (2026-11-17: 12 claudes started together at load 23-39, 6 of them `--resume` of the largest sessions): the first
// status came 4.9-11.0s after `hc run` and none stayed silent, so 60s is 5x the slowest boot seen. Silence cannot be told sooner:
// the 2s probe window is claude's own, it opens when claude starts, and nothing outside claude says it was missed. A report typed
// into claude before it is up is lost:
// a report typed into claude before it is up is lost. It says whether the program answered; a brainer that never does is flushed to
// anyway (the report may then be typed in before claude is up, and a flush that fails keeps it in the outbox).
func (b *brainRun) hcWaitReady(addr string) bool {
	for i := 0; i < 60; i++ {
		if m, ok := b.hcGet(addr); ok && hcStr(m, "state") == "live" { // the one seam hcClaudeUp reads through, so one decision is not made on two readers
			if st, _ := m["status"].(jsonval.Jmap); hcStr(st, "state") != "" {
				return true
			}
		}
		b.sleep(1 * time.Second)
	}
	return false
}

// hcStartAttempts is how many times a brainer is started before a claude that never reports is accepted as it is.
const hcStartAttempts = 3

// hcStartReporting is hcStartBrainer that does not leave behind a claude the sidebar cannot see. Claude Code reports its status to herdr-core
// (OSC 7501) only if the core answered a probe it sends once at startup, within 2 s (MEASURED in the 2.1.326 binary: `programStatus` is
// settled "no" on the first miss and is never asked again); on a loaded machine the answer comes late, and the terminal then runs claude
// with status null for good (t16j, 2026-11-17; 2 of 6 simultaneous resumes under load 75 on 14 cores). Only a restart asks again, and a
// brainer that has just started has had no turn to cut, so a claude that is up but silent is ended and started again.
func (b *brainRun) hcStartReporting(plan brainerLaunch) (string, int) {
	for try := 1; ; try++ {
		addr, rc := b.hcStartBrainer(plan)
		if rc != 0 || b.hcWaitReady(addr) || b.kind != "claude" || !b.hcClaudeUp(addr) {
			return addr, rc
		}
		if try == hcStartAttempts {
			b.errf("brain: %s runs claude but it never reported a status (its startup probe went unanswered), so the app's sidebar shows no row for it. Replace it with `brain %s --resume <session id>` from another terminal.\n", addr, b.proj)
			return addr, 0
		}
		// hcEnd's working gate cannot see a turn here (a claude with no status never says "working"): it is safe only because the terminal has just started.
		if !b.hcEnd(addr) { // it said why; the silent terminal may still run, so this is not an "opened"
			b.errf("brain: %s runs claude with no sidebar row and could not be ended to start it again.\n", addr)
			return addr, 1
		}
	}
}

// hcClaudeUp says whether the terminal's foreground program is claude: the wait above ran out because claude is silent, not because it is not up yet.
func (b *brainRun) hcClaudeUp(addr string) bool {
	m, ok := b.hcGet(addr)
	fg, _ := m["foreground"].(jsonval.Jmap)
	argv, _ := fg["argv"].([]any)
	return ok && len(argv) > 0 && filepath.Base(jsonval.PyStr(argv[0])) == "claude"
}

// hcStartBrainer is `hc run`: the terminal is started in the lane's directory with
// the environment in its argv (the core runs the program with its own, P3) and
// without the inherited herdr variables (P12: they name somebody else's pane).
func (b *brainRun) hcStartBrainer(plan brainerLaunch) (string, int) {
	// skip or ask, resolved as hw resolves it.
	if !b.permissionsResolve() {
		b.errf("brain: %s\n", b.permissionsErr)
		return "", 1
	}
	if b.permissions != "skip" && !b.permsNoted { // once per brain run: a restart does not repeat it
		b.permsNoted = true
		b.errf("brain: permissions: ask (%s) — the brainer will stop on permission prompts; answer them in its terminal.\n", b.permissionsSrc)
	}
	agentArgs, argRC := b.brainerAgentArgs(plan, "", "", true)
	if argRC != 0 {
		return "", argRC
	}
	// THE LAST REFUSAL IS BEHIND US (hcEnd's, the permissions', the agent args'): the session is registered for a terminal that starts now.
	plan = b.withEngramSession(plan)
	argv := []string{"env",
		"-u", "HERDR_ENV", "-u", "HERDR_PANE_ID", "-u", "HERDR_SOCKET_PATH",
		"-u", "HERDR_TAB_ID", "-u", "HERDR_WORKSPACE_ID", "-u", "HW_INVOKER_PANE",
		// what sessionEnvPrep types into a TUI pane shell: there is no shell here to type into
		"-u", "CLAUDE_CODE_CHILD_SESSION",
	}
	// env stops reading options at its first NAME=VALUE word: every -u goes before the assignments
	if plan.accountFlag == "" { // the default account: trust and first-run were read from $HOME/.claude.json, so an inherited CLAUDE_CONFIG_DIR must not move the brainer elsewhere (hw clears it for executors too)
		argv = append(argv, "-u", "CLAUDE_CONFIG_DIR")
	}
	for _, k := range hcRunIdentity {
		argv = append(argv, "-u", k)
	}
	argv = append(argv, "CLAUDE_CODE_FORCE_SESSION_PERSISTENCE=1", "CLAUDE_CODE_BASH_EDIT_DIFF=0")
	argv = append(argv, plan.pairs...)
	if id := hcCoreID(b.getenv); id != "" { // the cockpit plugin in this terminal names its state file <core>.<address>.json
		argv = append(argv, "HW_COCKPIT_CORE="+id)
	}
	argv = append(argv, hcPathWord(b.binDir, b.getenv("PATH")))
	switch b.kind {
	case "pi":
		argv = append(argv, b.piProgram...)
	case agyVendor:
		argv = append(argv, b.agyProgram)
	default:
		argv = append(argv, b.kind)
	}
	argv = append(argv, agentArgs[1:]...) // agentArgs[0] is `agent start`'s `--`
	args := []string{"run", "--bg", "--json", "--no-parent", "--no-notify", "--keep",
		"--name", b.hcName(), "--cwd", b.dir,
		"--label", "label=brain", "--label", "herdr.space=" + b.space,
		"--"}
	args = append(args, argv...)
	app := b.hcAppFn()
	spaceNew := hcSpaceIsNew(app, b.space)
	raw := proc.BrTrimNL(b.hc(brainCmd{Merge: true}, args...).Out)
	v, _ := proc.BjParse(raw)
	addr := ""
	if m, isMap := v.(jsonval.Jmap); isMap {
		addr = hcStr(m, "address")
	}
	if addr == "" {
		b.errf("brain: `hc run` did not start the brainer: %s\n", brainFirstLines(raw, 2))
		return "", 1
	}
	// AN ADDRESS IS NOT A RETURN ADDRESS. `hc run` answering with one proves the
	// program started, not that the terminal is findable and provable by the two
	// facts the resolver checks. The TUI path refuses in the same place, when its
	// tab rename fails, because the next `brain <lane>` would build a second
	// brainer beside this one.
	m, got := b.hcGet(addr)
	labels, _ := m["labels"].(jsonval.Jmap)
	if got && hcStr(labels, "label") == "brain" && sameDir(hcStr(m, "cwd"), b.dir) {
		if spaceNew {
			hcNameSpace(app, b.sleep, b.space)
		}
		hcNameTab(app, b.sleep, addr, hcTabName) // the app would call the brainer's tab «1»
		return addr, 0
	}
	b.errf("brain: %s started but is not provably this lane's brainer (label=brain, cwd %s), so the next\n", addr, b.dir)
	b.errf("brain: `brain %s` would build a second one and `hw` could not report to it. End it with\n", b.proj)
	b.errf("brain: `hc kill %s` and re-run.\n", addr)
	return "", 1
}

// repointRunEnvs includes repoless runs, the lane's configured worktree root, and Git worktrees outside those roots.
func (b *brainRun) repointRunEnvs() []string {
	bases := []string{filepath.Join(b.work, b.proj)}
	checkout := ""
	if b.a != nil && b.a.c != nil {
		bases = b.a.workBases(b.proj)
		checkout = b.a.c.Checkout(b.proj)
	}
	var envs []string
	for _, base := range bases {
		paths, _ := filepath.Glob(escapeGlob(base) + "/*/.hw/*/env")
		envs = append(envs, paths...)
	}
	if checkout != "" && isDir(checkout) {
		if list, ok := gitOut(checkout, "worktree", "list", "--porcelain", "-z"); ok {
			for _, row := range strings.Split(list, "\x00") {
				if dir, ok := strings.CutPrefix(row, "worktree "); ok && filepath.IsAbs(dir) {
					paths, _ := filepath.Glob(escapeGlob(dir) + "/.hw/*/env")
					envs = append(envs, paths...)
				}
			}
		}
	}
	return envs
}

// repointRuns gives the lane's runs the brainer's NEW address: an executor's run env names the terminal that dispatched it,
// and the cockpit keys its rows on that name, so a reopened brainer (t2 -> t7) showed no executors while the old one's
// rows sat in a dead file. Only an hc address that is gone by evidence is replaced: hcRecordGone, an answered `hc ls` that does not list it (for a run whose hc-core names this core), or ended (a short-circuit for the reset that just removed it, and the verdict when `hc ls` cannot answer), the terminal this run's
// hcEnd just saw finished and removed (what `hc get` answers after `hc rm` is UNESTABLISHED on the real core, so it cannot say). A live
// one is somebody's, and one `hc get` does not answer with a known record is UNKNOWN, so it is left alone.
func (b *brainRun) repointRuns(addr, ended string) {
	envs := b.repointRunEnvs()
	type verdict struct{ gone, live bool } // what the terminal's OWN record said, once per address
	seen := map[string]verdict{}
	var listed map[string]bool // `hc ls`, read once and only when a terminal's own record settles nothing
	var lsRead bool
	mine := hcCoreID(b.getenv) // hcCoreID is defined in hc.go
	for _, f := range envs {
		// a run of ANOTHER core (a QA instance, a restart that recycles the numbers) names an address that means nothing here:
		// `hc get` would answer for whoever holds that number in THIS core, so its liveness is not this run's.
		core, other := hcRunCore(filepath.Dir(f), mine)
		if other {
			continue
		}
		ownsRun := core != "" && core == mine // positive evidence: the run names THIS core
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		m := reInvokerRow.FindSubmatch(raw)
		if m == nil || string(m[1]) == addr || !b.isHCAddr(string(m[1])) || !b.repointRunLane(f, raw) {
			continue
		}
		old := string(m[1])
		v, ok := seen[old]
		if !ok {
			if old == ended {
				v.gone = true
			} else {
				info, ok := b.hcGet(old)
				v = verdict{gone: ok && hcRecordGone(info, old), live: ok && hcStr(info, "state") == "live"}
			}
			seen[old] = v
		}
		gone := v.gone
		// an answered `hc ls` that does not list it is gone: hcPaneFree's rule, and what repoints after a failed start or a removal.
		// Only THIS core's ls speaks for a run that names this core: a run with no `hc-core` row (legacy, or written with no core id)
		// may be another core's terminal, and a listing here says nothing about it.
		if !gone && !v.live && ownsRun {
			if !lsRead {
				listed, lsRead = b.hcListed(), true
			}
			gone = listed != nil && !listed[old]
		}
		if gone {
			tmp := f + ".repoint" // rename, so a reader never sees half a row
			if os.WriteFile(tmp, reInvokerRow.ReplaceAllLiteral(raw, []byte("HW_INVOKER_PANE='"+addr+"'")), 0o600) == nil && os.Rename(tmp, f) != nil {
				os.Remove(tmp)
			}
		}
	}
}

// A product checkout can host runs from multiple lanes, so there the run names its lane. A run that names none is this
// lane's only under <work>/<lane>, the directory that belongs to it.
func (b *brainRun) repointRunLane(env string, raw []byte) bool {
	kvs, _ := ParseEnv(raw, true, true)
	for _, kv := range kvs {
		if kv.Key == "HW_PROJECT" {
			return kv.Value == b.proj
		}
	}
	return strings.HasPrefix(env, filepath.Join(b.work, b.proj)+"/")
}

var reInvokerRow = regexp.MustCompile(`(?m)^HW_INVOKER_PANE='([^'\n]*)'`)
