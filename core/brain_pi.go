package main

// A PI BRAINER (`brain <lane> --agent pi`, pi-brainer-launch): the same terminal, label and lane directory as a Claude brainer,
// running pi with setup/pi/hw-brainer.ts, which holds it to the lane's Claude settings (guard), hands it the ledger and refuses
// its handbacks. Opt-in per launch: a lane's `vendor` names who runs its executors, never its brainer.
//
// THE SESSION IS NAMED AT LAUNCH: pi takes `--session-id <id>` ("use the current directory's existing session with the ID,
// creating it otherwise"; MEASURED on pi 1.7.0: a second launch with the same id continued the first one's session). So the id
// is in the terminal's own argv (`hc get` keeps it), which is how `brain relaunch` finds the conversation to resume — pi
// keeps no record keyed by the process the way claude's sessions/<pid>.json is.

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"

	"hwcore/internal/lanes"
)

// piAgentDir is the pi agent directory the brainer's pi reads: the one whose sessions piSessionsRootOf names.
func (b *brainRun) piAgentDir() string { return filepath.Dir(piSessionsRootOf(b.getenv)) }

// piSessionFile is the session file pi holds for id, "" when there is none (or id is not a session id).
func (b *brainRun) piSessionFile(id string) string {
	if !reUUID.MatchString(id) {
		return ""
	}
	for _, root := range piSessionRoots(b.getenv) {
		if hits, _ := filepath.Glob(root + "/*/*_" + id + ".jsonl"); len(hits) > 0 {
			return hits[0]
		}
	}
	return ""
}

// piArgvSession is the session id of a terminal whose argv runs pi with `--session-id`, "" for any other program.
func piArgvSession(argv []any) string {
	isPi := false
	for i, a := range argv {
		s, _ := a.(string)
		if filepath.Base(s) == "pi" {
			isPi = true
		}
		if s == "--session-id" && isPi && i+1 < len(argv) {
			id, _ := argv[i+1].(string)
			return id
		}
	}
	return ""
}

// piNodeArgv recognizes the foreground argv, not a random "pi" word later
// in a command's arguments.
func piNodeArgv(argv []any) bool {
	if len(argv) < 2 {
		return false
	}
	node, _ := argv[0].(string)
	pi, _ := argv[1].(string)
	return filepath.Base(node) == "node" && filepath.IsAbs(pi) && filepath.Base(pi) == "pi"
}

func newPiSessionID() string {
	var u [16]byte
	rand.Read(u[:])
	u[6], u[8] = u[6]&0x0f|0x40, u[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:])
}

// piBrainerMCP sends selectors, never server definitions or credentials, to the Pi brainer adapter.
func (b *brainRun) piBrainerMCP(proj string) string {
	if b.tab.Get(proj, "account") != "personal" {
		return ""
	}
	keep := getList(b.tab, proj, "mcp")
	type selector struct {
		Server string `json:"server,omitempty"`
		Plugin string `json:"plugin,omitempty"`
	}
	var selected []selector
	for _, source := range b.tab.Sources {
		if !slices.Contains(keep, source.Name) {
			continue
		}
		selected = append(selected, selector{source.Server, source.Plugin})
	}
	if len(selected) == 0 {
		return ""
	}
	doc, _ := json.Marshal(selected) // a list of string pairs cannot fail to marshal
	return string(doc)
}

// piBrainerArgs is a pi brainer's argv after `--`, and the words that start pi (b.piProgram): the key wrapper the lane's roster
// needs (`hw secret run …`, as hw starts a pi executor) and pi by absolute path. The extension set is explicit (-ne -na): the
// adapter, pi-subagents where it can carry the guard to its children, and herdr's state integration where it is installed.
func (b *brainRun) piBrainerArgs() ([]string, int) {
	if b.permissions != "skip" {
		b.errf("brain: --permissions ask cannot be honoured on pi: pi has no permission prompts, only the tool_call veto the brainer's guard already uses.\n")
		return nil, 1
	}
	adapter := cleanJoin(b.binDir+"/..", "setup/pi/hw-brainer.ts")
	if !brFileExists(adapter) {
		b.errf("brain: the pi brainer adapter is not on disk at %s — a pi brainer is not opened without its guard. Nothing was started.\n", adapter)
		return nil, 1
	}
	exe := piExe(b.getenv("PATH"), b.home)
	if exe == "" {
		b.errf("brain: pi is neither on PATH nor at ~/.npm-global/bin/pi. Install it (npm -g). Nothing was started.\n")
		return nil, 1
	}
	b.piProgram = piLaunchWords(exe, b.binDir, piKeyItems(b.tab, "pi"))
	args := []string{"--", "-ne", "-na", "-e", "builtin:mcp", "-e", "builtin:codemode", "-e", "builtin:tool-search"}
	if ext := b.piAgentDir() + "/extensions/herdr-agent-state.ts"; brFileExists(ext) {
		args = append(args, "-e", ext)
	}
	if sub := b.piAgentDir() + "/npm/node_modules/pi-subagents"; brFileExists(sub + "/src/api/required-child-extensions.js") {
		args = append(args, "-e", sub+"/index.js")
	}
	personal := b.tab.Get(b.proj, "account") == "personal"
	if personal {
		// Personal TUI extensions are explicit because -ne disables discovery.
		// Brainer commands (including jobs when present) are registered by the adapter itself.
		for _, name := range []string{"shell-summary.ts", "readable-footer.ts"} {
			if ext := filepath.Join(filepath.Dir(adapter), name); brFileExists(ext) {
				args = append(args, "-e", ext)
			}
		}
	}
	args = append(args, "-e", adapter, "--exclude-tools", "mcp__engram__*")
	id := b.resume
	fresh := id == "" || b.noConversation
	if fresh {
		id = newPiSessionID()
	}
	// Personal brainers run Sol medium on fresh AND resume: the flag wins over the model a session stored.
	if !personal {
		args = append(args, "--model", piRosterOf(b.tab).design)
	} else {
		args = append(args, "--model", lanes.PiPersonalSol, "--thinking", "medium")
	}
	return append(args, "--session-id", id), 0
}
