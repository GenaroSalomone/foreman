package main

// Starting the agent in the revived pane: _agent_start and what it calls (bin/hw:1869-2038, and
// the session-env prep, the startup dialog and its advice).
// Every herdr call keeps its argv and its place.

import (
	"os"
	"os/exec"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

func (a *app) reviveHerdr() proc.HerdrClient { return proc.HerdrClient{Getenv: a.getenv} }

// reviveAgentIs is `.result.agent | .pane_id == $pane and .name == $name and .agent == $kind`.
func reviveAgentIs(text, pane, name, kind string) bool {
	return reviveJqTrue(bashSub(text), func(v *jsonval.Jval) (bool, bool) {
		ag, ok := reviveJqPath(v, "result", "agent")
		if !ok {
			return false, false
		}
		for _, kv := range [][2]string{{"pane_id", pane}, {"name", name}, {"agent", kind}} {
			m, ok := ag.Get(kv[0])
			if !ok {
				return false, false
			}
			if !reviveStrEq(m, kv[1]) {
				return false, true
			}
		}
		return true, true
	})
}

// reviveAgentReady is `.result.agent as $a | $a.interactive_ready == true and (["idle","done"] | index($a.agent_status) != null)`.
func reviveAgentReady(text string) bool {
	return reviveJqTrue(bashSub(text), func(v *jsonval.Jval) (bool, bool) {
		ag, ok := reviveJqPath(v, "result", "agent")
		if !ok {
			return false, false
		}
		r, ok := ag.Get("interactive_ready")
		if !ok {
			return false, false
		}
		if !(r.Kind == jsonval.VBool && r.B) {
			return false, true
		}
		s, ok := ag.Get("agent_status")
		if !ok {
			return false, false
		}
		return reviveStrEq(s, "idle") || reviveStrEq(s, "done"), true
	})
}

// reviveDetection is `herdr agent read <target> --source detection --lines 80 2>/dev/null || true`.
func (a *app) reviveDetection(target string) string {
	out, _ := a.reviveHerdr().Stdout("agent", "read", target, "--source", "detection", "--lines", "80")
	return bashSub(out)
}

// reviveHerdrQuiet runs `herdr <args> >/dev/null 2>&1`: whether it succeeded.
func (a *app) reviveHerdrQuiet(args ...string) bool {
	_, rc := a.reviveHerdr().Capture(args...)
	return rc == 0
}

// reviveClaudeSessionPrep types into the pane shell what makes a claude launched by hw never a child session. fn is
// what the pane's shell runs after the settings (hw: the explorer's function), "" for none.
func (a *app) reviveClaudeSessionPrep(pane, fn string) {
	if pane == "" {
		return
	}
	if out, ok := a.reviveHerdr().Stdout("agent", "get", pane); ok && reviveJqTrue(bashSub(out), func(v *jsonval.Jval) (bool, bool) {
		ag, k := reviveJqPath(v, "result", "agent")
		return k && ag.Kind != jsonval.VNull, k
	}) {
		return
	}
	if !a.reviveHerdrQuiet("pane", "run", pane, claudeSessionEnvPrepText(fn)) {
		a.Err.Write([]byte("claude: could not clear CLAUDE_CODE_CHILD_SESSION in " + pane + "; Claude may report 'Transcript saving is off'.\n"))
	}
}

// reviveClaudeReady is _claude_startup_ready.
func (a *app) reviveClaudeReady(target string) bool {
	dialog := claudeStartupDialog(a.reviveDetection(target))
	switch dialog {
	case "":
		return true
	case "fullscreen-offer":
		a.Info("claude opened on its fullscreen-renderer offer — answering \"Not now\" (Esc), which keeps the renderer as it is")
		if !a.reviveHerdrQuiet("agent", "send-keys", target, "esc") {
			return false
		}
		time.Sleep(2 * time.Second)
		return true
	}
	a.Err.Write([]byte("claude is waiting on a first-run screen (" + dialog + "): " + claudeDialogAdvice(dialog, "", a.getenv("HOME")) + "\n"))
	return false
}

// revivePiSkillsPrepare is _pi_project_skills_prepare: the directory of symlinks the one `--skill` argument names, made
// before the agent starts (it never exists yet on a revive's first start of a set). True also when there are none. A link
// already pointing at the skill is kept; `ln -sfn` replaces any other and never follows an existing link into the
// skill's own directory.
func (a *app) revivePiSkillsPrepare(proj string) bool {
	d := &dsp{app: a, proj: proj}
	dir, ok := d.piProjectSkillDir()
	if !ok {
		return true
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		a.Warn("pi project skills: cannot create " + dir)
		return false
	}
	for _, s := range d.piProjectSkills(true) {
		link := dir + "/" + s.name
		if to, err := os.Readlink(link); err == nil && to == s.dir {
			continue
		}
		if exec.Command("ln", "-sfn", s.dir, link).Run() != nil {
			a.Warn("pi project skills: cannot link " + s.dir + " into " + dir)
			return false
		}
	}
	return true
}

// revivePiReady is _pi_startup_ready: the one screen answered is the deprecation notice (any key dismisses it, enter
// changes nothing); every other one is a person's.
func (a *app) revivePiReady(target string) bool {
	dialog := piStartupDialog(a.reviveDetection(target))
	switch dialog {
	case "":
		return true
	case "press-any-key": // # MUTATION-ANCHOR: 863-G30
		a.Info("pi opened on a deprecation notice (\"Press any key to continue\") — answering enter, which changes nothing")
		if !a.reviveHerdrQuiet("agent", "send-keys", target, "enter") { // # MUTATION-ANCHOR: 863-G33
			return false
		}
		time.Sleep(2 * time.Second)
		return true
	}
	a.Err.Write([]byte("pi is waiting on a startup screen (" + dialog + ") that only a person may answer: clear it on " + target + ", then re-deliver\n"))
	return false
}

// reviveStartFailureScreen is _claude_start_failure_screen: what the pane was showing when hw gave up.
func (a *app) reviveStartFailureScreen(target string) {
	screen := a.reviveDetection(target)
	if screen == "" {
		return
	}
	var w strings.Builder
	w.WriteString("what the pane was showing when hw gave up (last lines):\n")
	var keep []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimLeft(l, " \t\r\v\f") != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) > 8 {
		keep = keep[len(keep)-8:]
	}
	for _, l := range keep {
		w.WriteString("    " + l + "\n")
	}
	a.Err.Write([]byte(w.String()))
}

// reviveExplorerArm is _explorer_claude_arm for a revived run: the file goes to the run's own directory, and "" (with a
// warning) when it cannot be written. Called only for claude, and only when the revive decided on the explorer.
func (a *app) reviveExplorerArm(st *reviveRunState, pane string) string {
	if !st.explorerArm {
		return ""
	}
	file := explorerClaudeFile(st.rundir)
	json := a.explorerFor(st.proj).claudeJSON()
	if !explorerRundirOK(st.rundir) || json == "" || os.MkdirAll(st.rundir, 0o777) != nil || os.WriteFile(file, []byte(json+"\n"), 0o600) != nil {
		a.Warn("the cheap explorer could not be armed for " + pane + " (no run directory, or the role is unreadable): this executor starts without it")
		return ""
	}
	return explorerClaudeFunction(file)
}

// reviveAgentStart is _agent_start: start an agent, retrying while the pane is still coming up.
func (a *app) reviveAgentStart(st *reviveRunState, pane, name, kind string) bool {
	if kind == "pi" && !st.piPersonal && !a.revivePiSkillsPrepare(st.proj) {
		return false
	}
	h := a.reviveHerdr()
	if kind == "claude" {
		a.reviveClaudeSessionPrep(pane, a.reviveExplorerArm(st, pane)) // # MUTATION-ANCHOR: 863-G15
	}
	tries, registered := 0, false
	for tries < 15 {
		if registered {
			// agent_not_ready keeps the registration: poll that exact agent, a second creation would collide
			probe, _ := h.Stdout("agent", "get", pane)
			probe = bashSub(probe)
			if !reviveAgentIs(probe, pane, name, kind) {
				a.Err.Write([]byte(probe + "\n"))
				return false
			}
			if kind == "claude" && !a.reviveClaudeReady(pane) {
				return false
			}
			if kind == "pi" && !a.revivePiReady(pane) { // # MUTATION-ANCHOR: 863-G28
				return false
			}
			if reviveAgentReady(probe) {
				return true
			}
			time.Sleep(2 * time.Second)
			tries++
			continue
		}
		argv := []string{"agent", "start", name, "--kind", kind, "--pane", pane, "--timeout", "60000"}
		if st.agentArgs != "" {
			argv = append(argv, "--")
			argv = append(argv, reviveSplitWords(st.agentArgs)...)
		}
		out, rc := h.Capture(argv...)
		out = bashSub(out)
		if rc == 0 && reviveJqTrue(out, func(v *jsonval.Jval) (bool, bool) {
			r, ok := reviveJqPath(v, "result", "agent", "interactive_ready")
			return ok && r.Kind == jsonval.VBool && r.B, ok
		}) {
			// ready can be reported with a dialog still on screen, and the brief would land in it
			if kind == "claude" && !a.reviveClaudeReady(pane) {
				return false
			}
			// pi's pane reports ready while a startup screen can still own stdin
			if kind == "pi" && !a.revivePiReady(pane) { // # MUTATION-ANCHOR: 863-G27
				return false
			}
			return true
		}
		switch {
		case strings.Contains(out, "agent_pane_busy"):
		case strings.Contains(out, "agent_not_ready"):
			registered = true
		// A startup timeout is a busted BUDGET, not a busted agent: the name stays available.
		case strings.Contains(out, "timed out waiting for agent startup"): // # MUTATION-ANCHOR: 863-G16
			registered = true
		default:
			a.Err.Write([]byte(out + "\n"))
			return false
		}
		time.Sleep(2 * time.Second)
		tries++
	}
	if kind == "claude" {
		a.reviveStartFailureScreen(pane)
	}
	return false
}
