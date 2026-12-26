package main

// The body of bin/brain once a lane is chosen: the flags, the lookup of the space and the tab, the three things that
// can happen to a brainer that is already there (focus it, replace its agent, revive a bare shell), and the creation
// and start of one that is not.

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// launch is everything after `proj=…` in bin/brain. args are the arguments after the lane.
func (b *brainRun) launch(args []string) int {
	proj := b.proj
	b.kind = b.tab.Get(proj, "vendor")
	if b.kind == "" {
		b.kind = "claude"
	}
	// A lane whose vendor is a retired one (opencode, codex: what the released install.sh --vendor wrote), antigravity or pi
	// names who runs its EXECUTORS: the brainer is Claude Code unless this launch asks for pi or antigravity (`--agent`), so no
	// lane setting turns every brainer of a lane into pi or agy at once. Antigravity says so, as it is no retired word.
	laneAgy := b.kind == agyVendor
	if b.kind == "opencode" || b.kind == "codex" || b.kind == agyVendor || b.kind == "pi" {
		b.kind = "claude"
	}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--claude", "-c":
			b.kind = "claude"
		case "--agent": // hw's word for the same choice (setup/decisions.md, the one-door ruling)
			i++
			v := ""
			if i < len(args) {
				v = args[i]
			}
			switch v {
			case "claude", "pi", agyVendor:
				b.kind, b.agentAsked = v, v
			default:
				b.errf("brain: --agent takes claude, pi or antigravity (got %q)\n", v)
				return 64
			}
		case "--no-cockpit":
			b.noCockpit = true
		case "--resume":
			i++
			if i < len(args) {
				b.resume = args[i]
			} else {
				b.resume = ""
			}
			if b.resume == "" {
				b.errf("--resume needs a session id\n")
				return 64
			}
		case "--in-pane":
			i++
			if i < len(args) {
				b.inPane = args[i]
			} else {
				b.inPane = ""
			}
			if b.inPane == "" {
				b.errf("--in-pane needs a pane id\n")
				return 64
			}
		case "--reset":
			b.reset = true
		case "--force":
			b.force = true
		case "--self":
			b.self = true
		case "--await-idle":
			i++
			if i < len(args) {
				b.awaitPane = args[i]
			} else {
				b.awaitPane = ""
			}
			if b.awaitPane == "" {
				b.errf("--await-idle needs a pane id\n")
				return 64
			}
		default:
			b.errf("unknown flag: %s  (try: --claude, --no-cockpit, --resume, --reset, --self, --force)\n", args[i])
			return 64
		}
	}
	if laneAgy && b.agentAsked == "" {
		b.errf("brain: %s's vendor is %s, which names who runs its EXECUTORS: this brainer is Claude Code. `brain %s --agent %s` opens an agy brainer.\n", proj, agyVendor, proj, agyVendor)
	}
	if b.resume != "" && (b.reset || b.self || b.awaitPane != "") {
		b.errf("--resume replaces the agent keeping its conversation; it does not combine with --reset, --self or --await-idle\n")
		return 64
	}
	if b.inPane != "" && b.resume == "" {
		b.errf("--in-pane means nothing without --resume\n")
		return 64
	}
	if b.force && !b.reset {
		b.errf("--force means nothing without --reset\n")
		return 64
	}
	if b.self && !b.reset {
		b.errf("--self means nothing without --reset\n")
		return 64
	}
	if b.awaitPane != "" && !b.reset {
		b.errf("--await-idle means nothing without --reset\n")
		return 64
	}
	// THE DETACHED ARM IS NOT ITSELF A SELF-RESET.
	if b.self && b.awaitPane != "" {
		b.errf("--self and --await-idle are the two halves of one reset, not one call\n")
		return 64
	}

	// A SESSION WITH NO TRANSCRIPT HAS NO CONVERSATION: decided before any key is sent.
	if b.resume != "" {
		// # MUTATION-ANCHOR: go-896-M01
		_, has := b.sessionTranscript(b.resume, b.laneAccountDir(proj))
		if !has {
			b.noConversation = true
		}
		// # MUTATION-ANCHOR-END: go-896-M01
		if b.kind == "pi" {
			if b.noConversation = b.piSessionFile(b.resume) == ""; b.noConversation {
				b.errf("brain: %s is no pi session under %s, so there is no conversation to resume — starting a NEW one.\n", b.resume, piSessionsRootOf(b.getenv))
			}
		} else if b.kind == agyVendor {
			if b.noConversation = !b.agyConversationExists(b.resume); b.noConversation {
				b.errf("brain: %s is no agy conversation with a transcript under %s, so there is no conversation to resume — starting a NEW one.\n", b.resume, b.home+"/.gemini/antigravity-cli/brain")
			}
		} else if b.noConversation {
			b.errf("brain: session %s has no transcript under any account on this machine (it never had a turn), so there is no conversation to resume — starting a NEW one in the same pane.\n", b.resume)
		}
	}

	b.dir = b.brain + "/" + proj
	if !brFileExists(b.dir + "/CLAUDE.md") {
		b.errf("no brainer at %s\n", b.dir)
		return 1
	}

	// THE ENGRAM LABEL IS PINNED HERE: the lane's `engram` field, `brain` when it has none.
	b.engramLabel = b.tab.Get(proj, "engram")
	if b.engramLabel == "" {
		b.engramLabel = "brain"
	}
	// The session is registered where the launch is certain (withEngramSession), never here: a refusal that says "Nothing was
	// sent and nothing was restarted" has posted nothing to engram either.

	b.space = b.tab.Get(proj, "space") // # MUTATION-ANCHOR: go-1340-M01
	b.tabLabel = "brainer"

	// THE HERRD APP IS A SECOND BACKEND, chosen once (core/internal/mux) and shared
	// with the turn-end tokens: an herdr-core terminal has no workspace and no tab.
	if b.hcBackend() {
		return b.launchHC()
	}

	wsList := b.herdr(brainCmd{KeepErr: true}, "workspace", "list")
	if b.herdrGone(wsList) { // herdr has no server and the app's core is up: the same launch, on the core
		return b.launchHC()
	}
	ws, listed := b.herdrListReply(wsList, "a workspace labelled "+b.space, []string{"result", "workspaces"},
		func(m jsonval.Jmap) (string, bool) {
			if l, ok := m["label"].(string); ok && l == b.space {
				return bjRaw(m["workspace_id"]), true
			}
			return "", false
		}, "workspace", "list")
	if !listed {
		b.exit(1)
	}
	if b.kind == "pi" || b.kind == agyVendor {
		b.errf("brain: %s brainer runs on the herdr app (herdr-core): the herdr TUI types an agent's launch line into a shell and no %s brainer was measured there. Run brain from an app terminal. Nothing was started.\n", aOrAn(b.kind), b.kind)
		return 1
	}

	// `--in-pane <pane>` (brain relaunch): the workspace and tab are the pane's own, read from herdr.
	inTab := ""
	if b.inPane != "" {
		inJSON := b.mustJSON("the panes of "+b.inPane, []string{"result", "panes"}, "pane", "list")
		v, _ := proc.BjParse(inJSON)
		ids := ""
		list, _ := proc.BjGet(v, "result", "panes").([]any)
		for _, e := range list {
			p, isMap := e.(jsonval.Jmap)
			if !isMap {
				continue
			}
			if id, _ := p["pane_id"].(string); id == b.inPane {
				ids = bjRaw(p["workspace_id"]) + "\t" + bjRaw(p["tab_id"])
				break
			}
		}
		if ids == "" {
			b.errf("brain: %s is not a pane herdr knows. Nothing was sent and nothing was restarted.\n", b.inPane)
			return 1
		}
		i := strings.Index(ids, "\t")
		ws, inTab = ids[:i], ids[i+1:]
	}

	var tab, pane, resetPane, resetTab string
	revive := false
	resetCwdUnfixed := false
	var paneAgent, paneStatus string

	// Already open? Focus the brainer's TAB, not the space.
	if ws != "" {
		if inTab != "" {
			tab = inTab
		} else {
			tab = b.mustList("the "+b.tabLabel+" tab in "+ws, []string{"result", "tabs"},
				func(m jsonval.Jmap) (string, bool) {
					w, _ := m["workspace_id"].(string)
					l, _ := m["label"].(string)
					if w == ws && l == b.tabLabel {
						return bjRaw(m["tab_id"]), true
					}
					return "", false
				}, "tab", "list")
		}
		if tab != "" {
			panesJSON := b.mustJSON("the panes of "+tab, []string{"result", "panes"}, "pane", "list")
			tp, _ := brainTabPane(panesJSON, tab)
			pane, b.paneCwd, paneAgent, paneStatus = tp.pane, tp.cwd, tp.agent, tp.status
			b.verdict = ""
			if pane != "" {
				b.verdict = brainerVerdict(panesJSON, pane, b.dir)
			}
			// A RESUME OF AN OPEN BRAINER IS A REPLACEMENT OF ITS AGENT, in its own pane.
			if b.resume != "" && pane != "" {
				if b.inPane != "" && b.inPane != pane {
					b.errf("brain: %s is not the brainer pane of its tab (that is %s). Nothing was sent and nothing was restarted.\n", b.inPane, pane)
					return 1
				}
				b.reset = true
			}

			switch {
			case b.reset:
				if pane == "" {
					b.errf("brain: %s / %s (%s) has no single pane labelled `brain`, so there is no one agent to\n", b.space, b.tabLabel, tab)
					b.errf("brain: replace. Nothing was sent and nothing was restarted. Look at that tab first.\n")
					return 1
				}
				if b.awaitPane != "" {
					var rc int
					panesJSON, tp, rc = b.awaitIdle(tab, pane, panesJSON)
					if rc != 0 {
						return rc
					}
					pane, b.paneCwd, paneAgent, paneStatus = tp.pane, tp.cwd, tp.agent, tp.status
				}
				if b.self {
					return b.armSelfReset(pane, panesJSON)
				}
				if rc := b.livenessGate(pane, paneAgent, paneStatus); rc != 0 {
					return rc
				}
				// A RESUME KEEPS THE CONVERSATION the executors report to, so the gate has nothing to refuse.
				if b.resume == "" && !b.blockerGate(proj, pane, "--reset", panesJSON) {
					return 1
				}
				// CAPTURE IS NOT AUTHORITY: the status is re-read immediately before the first key.
				// # MUTATION-ANCHOR: go-137-M06
				now := b.agentGet(pane)
				nowStatus := bjRawOr(now, "result", "agent", "agent_status")
				switch {
				case agentNotFound(now):
					paneAgent = ""
				case nowStatus != "":
					if nowStatus != "idle" && nowStatus != "done" {
						ps := paneStatus
						if ps == "" {
							ps = "absent"
						}
						b.errf("brain: %s was %s when the pane list was read and is %s now — brain --reset refuses\n", pane, ps, nowStatus)
						b.errf("brain: on the fresher reading. Nothing was sent and nothing was restarted.\n")
						return 1
					}
					if paneAgent == "" {
						paneAgent = "agent"
					}
				default:
					b.errf("brain: %s could not be read by `herdr agent get` immediately before the reset, so\n", pane)
					b.errf("brain: whether anything is running in it is UNKNOWN. An unreachable reader is not\n")
					b.errf("brain: evidence that a restart is safe.\n")
					b.errf("brain: Nothing was sent and nothing was restarted.\n")
					return 1
				}
				// # MUTATION-ANCHOR-END: go-137-M06
				// A DRAFT IN THE INPUT BOX TURNS /exit INTO TEXT: refused before any key is sent.
				if paneAgent != "" && b.kind == "claude" {
					// # MUTATION-ANCHOR: go-894-M01
					draft, ok := b.inputDraft(pane)
					if !ok {
						b.errf("brain: the input box of %s could not be read, so whether it holds an unsent draft is UNKNOWN —\n", pane)
						b.errf("brain: /exit would be appended to it. Nothing was sent and nothing was restarted.\n")
						return 1
					}
					if draft != "" {
						b.errf("brain: %s has an unsent draft in its input box («%s») and /exit typed after it would be SUBMITTED with it as one message, not run.\n", pane, brainCutChars(draft, 60))
						b.errf("brain: send or clear that draft in the pane, then relaunch. Nothing was sent and nothing was restarted.\n")
						return 1
					}
					// # MUTATION-ANCHOR-END: go-894-M01
				}
				if paneAgent != "" {
					if rc := b.startRefused(proj); rc != 0 {
						return rc
					}
					if rc := b.replaceAgent(pane, paneAgent); rc != 0 {
						return rc
					}
				} else {
					b.ownPaneGate(pane)
					b.errf("brain: %s is a bare shell (no agent) — starting the %s brainer in it.\n", pane, b.kind)
				}
				resetCwdUnfixed = b.relocate(pane, tab)
				// THE HANDLES, RE-ASSERTED.
				b.herdrOK("tab", "rename", tab, b.tabLabel)
				b.herdrOK("pane", "rename", pane, "brain")
				resetPane, resetTab = pane, tab
			case pane != "" && b.verdict == "ok" && agentNotFound(b.agentGet(pane)): // # MUTATION-ANCHOR: go-188-M02
				// THE TAB IS THERE AND THE BRAINER IS NOT.
				b.ownPaneGate(pane)
				b.errf("brain: %s is a bare shell — the %s brainer's agent has exited. Starting a new one in the same pane.\n", pane, proj)
				resetPane, resetTab = pane, tab
				revive = true
			default:
				if r := b.herdr(brainCmd{NoOut: true, ErrTo: true}, "tab", "focus", tab); r.RC != 0 {
					return 1
				}
				b.outf("focused %s / %s (%s)\n", b.space, b.tabLabel, tab)
				// # MUTATION-ANCHOR: go-137-M05
				if strings.HasPrefix(b.verdict, "mismatch") {
					b.errf("brain: WARNING — %s is NOT the %s brainer: %s\n", pane, proj, afterTab(b.verdict))
					b.errf("brain: expected label=brain cwd=%s. It loads the wrong lane's CLAUDE.md and guard\n", b.dir)
					b.errf("brain: rules, and `hw` refuses to dispatch from it. Fix it with: brain %s --reset\n", proj)
					return 3
				}
				// # MUTATION-ANCHOR-END: go-137-M05
				b.engramRegister() // a focus is no refusal and keeps its renewal of the session (after the wrong-lane refusal above)
				b.cockpitWriter(b.kind, pane)
				b.flushOutbox(proj, pane) // # MUTATION-ANCHOR: go-243-M01
				return 0
			}
		}
	}
	// A refusal that has already acted is worse than no refusal.
	if b.reset && resetPane == "" { // # MUTATION-ANCHOR: go-137-M04
		wsText := ws
		if wsText == "" {
			wsText = "the " + b.space + " space, which does not exist"
		}
		b.errf("brain: there is no %s brainer to reset (no %s tab in %s). Open one with: brain %s\n", proj, b.tabLabel, wsText, proj)
		b.errf("brain: Nothing was sent and nothing was restarted.\n")
		return 1
	}

	// THE ACCOUNT AND THE ENVIRONMENT OF THE BRAINER, resolved once for both backends.
	plan, planOK := b.planBrainer(proj)
	if !planOK {
		return 1
	}
	// THE LAST REFUSAL IS BEHIND US: from here the launch acts, so the engram session is registered now.
	plan = b.withEngramSession(plan)
	accountFlag, acctDir := plan.accountFlag, plan.acctDir
	var workspaceEnv []string
	for _, kv := range plan.pairs {
		workspaceEnv = append(workspaceEnv, "--env", kv)
	}

	switch {
	case b.reset || revive:
		tab, pane = resetTab, resetPane
		// THE ENV ABOVE IS NOT RE-APPLIED, and HW_COCKPIT_WORK is the one the mod cannot do without.
		if b.kind == "claude" && b.work != "" {
			if b.inproc {
				b.setenv("HW_COCKPIT_WORK", b.work) // # MUTATION-ANCHOR: go-892-M02
			} else if !b.herdrOK("pane", "run", pane, "export HW_COCKPIT_WORK="+reviveQuote(b.work)) { // # MUTATION-ANCHOR: go-804-M01
				b.errf("brain: could not give %s HW_COCKPIT_WORK; the cockpit mod may not find its state file there.\n", pane)
			}
		}
		// THE ACCOUNT TOO, FOR THE SAME REASON.
		if b.kind == "claude" && accountFlag != "" && b.inproc {
			b.setenv("CLAUDE_CONFIG_DIR", acctDir)
			b.errf("brain: %s runs under account CLAUDE_CONFIG_DIR=%s (the lane's default)\n", pane, acctDir)
		} else if b.kind == "claude" && accountFlag != "" { // # MUTATION-ANCHOR: go-829-M02
			if b.herdrOK("pane", "run", pane, "export CLAUDE_CONFIG_DIR="+reviveQuote(acctDir)) { // # MUTATION-ANCHOR: go-829-M01
				b.errf("brain: %s runs under account CLAUDE_CONFIG_DIR=%s (the lane's default)\n", pane, acctDir)
			} else {
				b.errf("brain: could not give %s CLAUDE_CONFIG_DIR=%s; refusing to start the brainer under another account.\n", pane, acctDir)
				return 1
			}
		}
	case ws != "":
		args := append([]string{"tab", "create", "--workspace", ws, "--cwd", b.dir}, workspaceEnv...)
		args = append(args, "--no-focus")
		raw := proc.BrTrimNL(b.herdr(brainCmd{Merge: true}, args...).Out)
		v, _ := proc.BjParse(raw)
		tab = rawOrEmpty(v, bjAlt(proc.BjGet(v, "result", "tab", "tab_id"), proc.BjGet(v, "result", "tab_id")))
		pane = rawOrEmpty(v, bjAlt(proc.BjGet(v, "result", "pane", "pane_id"), proc.BjGet(v, "result", "root_pane", "pane_id")))
		if tab == "" || tab == "null" {
			b.errf("herdr tab create failed in %s: %s\n", ws, brainFirstLines(raw, 2))
			return 1
		}
	default:
		args := append([]string{"workspace", "create", "--cwd", b.dir, "--label", b.space}, workspaceEnv...)
		args = append(args, "--no-focus")
		raw := proc.BrTrimNL(b.herdr(brainCmd{Merge: true}, args...).Out)
		v, _ := proc.BjParse(raw)
		ws = rawOrEmpty(v, proc.BjGet(v, "result", "workspace", "workspace_id"))
		if ws == "" || ws == "null" {
			b.errf("herdr workspace create failed: %s\n", brainFirstLines(raw, 2))
			return 1
		}
		tab = rawOrEmpty(v, bjAlt(proc.BjGet(v, "result", "tab", "tab_id"), proc.BjGet(v, "result", "root_pane", "tab_id")))
		pane = rawOrEmpty(v, bjAlt(proc.BjGet(v, "result", "root_pane", "pane_id"), proc.BjGet(v, "result", "pane", "pane_id")))
		if pane == "" || pane == "null" {
			pl := b.herdr(brainCmd{}, "pane", "list", "--workspace", ws)
			pv, _ := proc.BjParse(pl.Out)
			pane = ""
			if l, isArr := proc.BjGet(pv, "result", "panes").([]any); isArr && len(l) > 0 {
				pane = bjRaw(proc.BjGet(l[0], "pane_id"))
			}
		}
	}
	if pane == "" || pane == "null" {
		b.errf("no pane to start the brainer in (%s)\n", ws)
		return 1
	}
	// The TAB label is the handle.
	// # MUTATION-ANCHOR: go-102-M02
	if tab != "" && tab != "null" {
		r := b.herdr(brainCmd{Merge: true}, "tab", "rename", tab, b.tabLabel)
		if r.RC != 0 {
			b.errf("brain: `herdr tab rename %s %s` failed, so this tab has no queryable label and the\n", tab, b.tabLabel)
			b.errf("brain: next `brain %s` will not find it — it will build a second brainer beside it.\n", proj)
			b.errf("brain: herdr said: %s\n", headLinesSpaced(proc.BrTrimNL(r.Out), 2))
			return 1
		}
	}
	// # MUTATION-ANCHOR-END: go-102-M02
	if r := b.herdr(brainCmd{NoOut: true, ErrTo: true}, "pane", "rename", pane, "brain"); r.RC != 0 {
		return 1
	}
	// skip or ask, resolved as hw resolves it.
	if !b.permissionsResolve() {
		b.errf("brain: %s\n", b.permissionsErr)
		return 1
	}
	if b.permissions != "skip" { // # MUTATION-ANCHOR: go-561-M02
		b.errf("brain: permissions: ask (%s) — the brainer will stop on permission prompts; answer them in its pane.\n", b.permissionsSrc)
	}
	agentArgs, argRC := b.brainerAgentArgs(plan, pane, tab, false)
	if argRC != 0 {
		return argRC
	}
	// IN THIS PANE: no `agent start` (it types the command into the shell brain is holding).
	if b.inproc {
		b.herdr(brainCmd{NoOut: true}, "tab", "focus", tab)
		b.cockpitWriter(b.kind, pane)
		b.spawn(b.selfPath(), []string{"hw-core", "brain", "__flush", proj, pane}, b.env)
		how := "resuming " + b.resume
		if b.resume == "" {
			how = "resuming a new conversation"
		}
		if b.noConversation {
			how = "starting a new conversation (" + b.resume + " had no transcript)"
		}
		b.errf("%s in %s / %s (pane %s, %s) — exec in this pane — cwd %s\n", how, b.space, b.tabLabel, pane, b.kind, b.dir)
		if err := os.Chdir(b.dir); err != nil {
			return 1
		}
		path := b.a.lookPath("claude")
		if path == "" {
			b.errf("brain: exec: claude: not found\n")
			return 127
		}
		err := b.execve(path, append([]string{"claude"}, agentArgs[1:]...), b.env) // # MUTATION-ANCHOR: go-892-M04
		b.errf("brain: exec: claude: %v\n", err)
		return 126
	}
	var out string
	for tries := 0; tries < 15; tries++ {
		cmd := append([]string{"agent", "start", proj, "--kind", b.kind, "--pane", pane, "--timeout", "60000"}, agentArgs...)
		r := b.herdr(brainCmd{Merge: true}, cmd...)
		out = proc.BrTrimNL(r.Out)
		if r.RC == 0 && interactiveReady(out) {
			break
		}
		if !strings.Contains(out, "agent_pane_busy") {
			break
		}
		b.sleep(2 * time.Second)
	}
	startFailed := false
	// LOUD, not a note.
	if !interactiveReady(out) {
		// A FIRST-RUN SCREEN IS NOT A BARE SHELL.
		screen := ""
		if b.kind == "claude" {
			screen = proc.BrTrimNL(b.herdr(brainCmd{}, "agent", "read", pane, "--source", "detection", "--lines", "80").Out)
		}
		dialog := claudeStartupDialog(screen) // # MUTATION-ANCHOR: go-188-M03
		if dialog != "" {
			b.errf("brain: claude IS running in %s, stopped on a first-run screen (%s): %s.\n", pane, dialog, claudeDialogAdvice(dialog, acctDir, b.home))
			b.errf("brain: answer it in that pane — it is focused — and the brainer continues from there.\n")
		} else {
			b.errf("brain: %s did NOT start in %s — the tab is a bare shell, not a brainer.\n", b.kind, pane)
			last := out
			if last == "" {
				last = "<none>"
			}
			b.errf("brain: last reply from herdr: %s\n", headBytes(last, 200))
			if screen != "" {
				b.errf("brain: what the pane was showing (last lines):\n")
				for _, l := range lastNonBlank(screen, 8) {
					b.errf("    %s\n", l)
				}
			}
			b.errf("brain: start it by hand in that pane, or re-run once the pane is at its prompt.\n")
			startFailed = true
		}
	}
	if tab != "" && tab != "null" {
		if !b.herdrOK("tab", "focus", tab) {
			if r := b.herdr(brainCmd{NoOut: true, ErrTo: true}, "workspace", "focus", ws); r.RC != 0 {
				return 1
			}
		}
	} else if r := b.herdr(brainCmd{NoOut: true, ErrTo: true}, "workspace", "focus", ws); r.RC != 0 {
		return 1
	}
	// A RESUME THAT DID NOT START IS NOT "resumed".
	tabText := tab
	if tabText == "" {
		tabText = "?"
	}
	if startFailed && b.resume != "" {
		if !b.noConversation {
			b.errf("FAILED resuming %s in %s / %s (%s tab %s, pane %s, %s) — the pane is a bare shell; the conversation is untouched, and `brain %s --resume %s` retries\n", b.resume, b.space, b.tabLabel, ws, tabText, pane, b.kind, proj, b.resume)
			return 75
		}
		b.errf("FAILED starting a new conversation in %s / %s (%s tab %s, pane %s, %s) — the pane is a bare shell; `brain %s` starts a brainer in it\n", b.space, b.tabLabel, ws, tabText, pane, b.kind, proj)
		return 75
	}
	switch {
	case revive:
		b.outf("restarted %s / %s (%s tab %s, pane %s, %s) — same pane, new conversation, the old one had already exited — cwd %s\n", b.space, b.tabLabel, ws, tabText, pane, b.kind, b.dir)
	case b.noConversation && b.reset:
		b.outf("restarted %s / %s (%s tab %s, pane %s, %s) — same pane, NEW conversation: %s has no transcript (it never had a turn), so there was nothing to resume — cwd %s\n", b.space, b.tabLabel, ws, tabText, pane, b.kind, b.resume, b.dir)
	case b.resume != "" && b.reset:
		b.outf("resumed %s / %s (%s tab %s, pane %s, %s) — same pane, conversation %s — cwd %s\n", b.space, b.tabLabel, ws, tabText, pane, b.kind, b.resume, b.dir)
	case b.reset:
		b.outf("reset %s / %s (%s tab %s, pane %s, %s) — same pane, new conversation — cwd %s\n", b.space, b.tabLabel, ws, tabText, pane, b.kind, b.dir)
		if resetCwdUnfixed {
			b.errf("brain: but it is STILL in the wrong lane — see the warning above. `hw` will refuse to dispatch from it.\n")
			return 3
		}
	default:
		b.outf("opened %s / %s (%s tab %s, pane %s, %s) — cwd %s\n", b.space, b.tabLabel, ws, tabText, pane, b.kind, b.dir)
	}
	b.cockpitWriter(b.kind, pane)
	b.flushOutbox(proj, pane) // # MUTATION-ANCHOR: go-243-M02
	return 0
}

func interactiveReady(text string) bool {
	v, ok := proc.BjParse(text)
	if !ok {
		return false
	}
	r, _ := proc.BjGet(v, "result", "agent", "interactive_ready").(bool)
	return r
}

// rawOrEmpty is `jq -r <expr> 2>/dev/null || true` of a reply that may not be JSON at all.
func rawOrEmpty(doc any, v any) string {
	if doc == nil {
		return ""
	}
	return bjRaw(v)
}

func afterTab(s string) string {
	if i := strings.Index(s, "\t"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func brainCutChars(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func headBytes(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func brainFirstLines(s string, n int) string {
	l := strings.SplitN(s, "\n", n+1)
	if len(l) > n {
		l = l[:n]
	}
	return strings.Join(l, "\n")
}

// lastNonBlank is `sed '/^[[:space:]]*$/d' | tail -n`.
func lastNonBlank(s string, n int) []string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	return keep
}

func cleanJoin(dir, name string) string {
	// `cd -P "$BRAIN_BIN/.." && pwd` is the physical path of the directory above bin/.
	d := jsonval.PyRealpath(dir)
	return strings.TrimRight(d, "/") + "/" + name
}

// writeEngramMCP writes the claude brainer's --mcp-config the way `jq -n … > file.$$ && mv` does: pretty, with a
// closing newline, atomically.
func (b *brainRun) writeEngramMCP(file, proxy, engramBin string) error {
	type server struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	doc := struct {
		McpServers struct {
			Engram server `json:"engram"`
		} `json:"mcpServers"`
	}{}
	doc.McpServers.Engram = server{proxy, []string{"--label", b.engramLabel, "--", engramBin, "mcp", "--tools=agent"}} // # MUTATION-ANCHOR: go-422-M01
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	return writeFileAtomic(file, buf.Bytes())
}

// writeFileAtomic writes data to file through a temp file and a rename, creating its directory.
func writeFileAtomic(file string, data []byte) error {
	if err := os.MkdirAll(file[:strings.LastIndex(file, "/")], 0o777); err != nil {
		return err
	}
	tmp := file + "." + proc.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, data, 0o666); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// selfPath is the program that runs brain: what the in-pane start spawns for its detached flush.
func (b *brainRun) selfPath() string {
	if p, err := selfExe(); err == nil {
		return p
	}
	return "hw-core"
}

// waitThenFlush is the detached half of an in-pane start: wait (up to 60s) for claude to be up in the pane, then
// hand the pane its undelivered reports.
func (b *brainRun) waitThenFlush(proj, pane string) {
	for i := 0; i < 60; i++ {
		v, ok := proc.BjParse(b.agentGet(pane))
		if ok {
			if r, _ := proc.BjGet(v, "result", "agent", "interactive_ready").(bool); r || proc.BjGet(v, "result", "agent", "agent_status") != nil {
				break
			}
		}
		b.sleep(1 * time.Second)
	}
	b.flushOutbox(proj, pane)
}

// startRefused asks the refusals of a start BEFORE the running agent is sent /exit (0: none). The pane is not read for the
// account: that types into it, and the agent is still there.
func (b *brainRun) startRefused(proj string) int {
	inPane := b.inPane
	b.inPane = ""
	defer func() { b.inPane = inPane }()
	if _, ok := b.planBrainer(proj); !ok {
		return 1
	}
	if !b.permissionsResolve() {
		b.errf("brain: %s\n", b.permissionsErr)
		return 1
	}
	return 0
}
