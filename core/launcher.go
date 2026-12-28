package main

// The names of bin/. Each bin/<name> is a tracked link to core/dist/native/hw-core, and the name it was called by picks
// what runs: the environment, the argument rules and the early exits the Bash launcher of that name had. Under any other
// name this binary is hw-core. HW_CORE (HW_INVOKERS for ask-invoker and done-invoker) still names another binary to run
// instead, and such a binary is never rebuilt.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/ghattach"
	"hwcore/internal/isolated"
	"hwcore/internal/proc"
	"hwcore/invokers"
)

const binaryName = "hw-core"

var launcherVerbs = map[string]string{"hw": "", "brain": "brain", "brain-archive": "brain-archive", "browser-close": "browser-close",
	"hw-reconcile": "hw-reconcile", "hw-secret": "hw-secret", "secret-unlock": "secret-unlock", "stall-watch": "stall-watch",
	"channel-send": "channel-send", "gh-attach": "", "ask-invoker": "", "done-invoker": "", "hw-stop-hook.sh": "stop-hook", "core-rebuild": "",
	"statusline-usage-tee": "", "statusline-seg": "", "opencode-usage-tee": "",
	"herdr-isolated": "", "agent-browser": "", "docker": "", "claude": ""}

// selfExe is this binary, never the bin/<name> link it was called through: a child started from it must not be read as that name.
func selfExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}

type launcher struct {
	name, argv0 string
	bin         string // the real bin/ directory the name lives in
	root        string // the brain above it, spelled as it was reached
	args        []string
}

// newLauncher follows the links of the invocation up to the last one, the one that points at the binary: that one's name is
// the command, whatever the links that led to it are called.
func newLauncher(argv []string) *launcher {
	argv0 := argv[0]
	if !strings.Contains(argv0, "/") {
		if p, err := exec.LookPath(argv0); err == nil || errors.Is(err, exec.ErrDot) {
			argv0 = p
		} else if self, err := selfExe(); err == nil { // not on its own PATH: the bin/ of the brain this binary lives in
			argv0 = filepath.Join(filepath.Dir(self), "../../../bin", argv0)
		}
	}
	src := argv0
	for i := 0; i < 40; i++ {
		to, err := os.Readlink(src)
		if err != nil || filepath.Base(to) == binaryName {
			break
		}
		if !filepath.IsAbs(to) {
			to = physDir(filepath.Dir(src)) + "/" + to
		}
		src = to
	}
	name := filepath.Base(src)
	if _, ok := launcherVerbs[name]; !ok {
		return nil
	}
	root := ""
	if i := strings.LastIndexByte(src, '/'); filepath.IsAbs(src) {
		root = src[:max(strings.LastIndexByte(src[:i], '/'), 0)]
	} else {
		root, _ = filepath.Abs(filepath.Dir(src) + "/..")
	}
	return &launcher{name: name, argv0: argv0, bin: physDir(filepath.Dir(src)), root: root, args: argv[1:]}
}

// launch runs the name to its end and returns the exit status.
func (l *launcher) launch() int {
	switch l.name {
	case "gh-attach": // HW_CORE and HW_INVOKERS do not apply to this name; a stale binary is still rebuilt first
		if len(l.args) == 0 || l.args[0] != "--inner" { // --inner holds the token: nothing is built under it
			l.freshen(l.name, nil)
		}
		return ghattach.Run(l.bin+"/gh-attach", l.args, os.Stdout, os.Stderr)
	case "core-rebuild":
		if len(l.args) < 3 {
			os.Stderr.WriteString("usage: core-rebuild <bin-dir> <binary> <program>\n")
			return 64
		}
		rc, msg := coreRebuild(l.args[0], l.args[1], l.args[2])
		if msg != "" {
			os.Stdout.WriteString(msg + "\n")
		}
		return rc
	case "hw-stop-hook.sh":
		return l.stopHook()
	case "ask-invoker", "done-invoker":
		args := append([]string{"--bin-dir", l.bin, l.name}, l.args...)
		if p := os.Getenv("HW_INVOKERS"); p != "" {
			return l.other(p, args, "the Go invokers are")
		}
		l.freshen(l.name, nil)
		return runHere(args)
	case "hw":
		return l.hw()
	// the status line names (statusline.go) never rebuild: they run on every turn
	case "statusline-usage-tee":
		return usageTee(l.args)
	case "statusline-seg":
		return statusSeg(l.args, l.bin)
	case "opencode-usage-tee":
		opencodeTee()
		return 0
	case "docker": // a shim says and builds nothing of its own: the program behind it must not be able to tell
		return isolated.Docker(l.args)
	case "agent-browser":
		return isolated.AgentBrowser(l.bin, l.args)
	case "herdr-isolated":
		l.freshen(l.name, nil)
		self, _ := selfExe()
		return isolated.Herdr(filepath.Dir(l.bin), self, l.args)
	case "claude": // only an instance of herdr-isolated links this name to the binary
		return isolated.StandIn(l.args)
	}
	os.Setenv("HW_CORE_BIN_DIR", l.bin)
	switch l.name {
	case "brain":
		l.rootEnv()
	case "channel-send":
	default:
		os.Setenv("HW_WRAPPER_ARGV0", l.argv0)
	}
	args := append([]string{launcherVerbs[l.name]}, l.args...)
	if p := os.Getenv("HW_CORE"); p != "" {
		return l.other(p, args, "hw-core is")
	}
	l.freshen(l.name, nil)
	return runHere(args)
}

func (l *launcher) rootEnv() {
	if os.Getenv("HW_BRAIN_ROOT") == "" {
		os.Setenv("HW_BRAIN_ROOT", l.root)
	}
	os.Setenv("HW_CORE_ROOT", l.root)
}

func runHere(args []string) int {
	return proc.Traced(realGetenv, args, func() int { return run(args, os.Stdout, os.Stderr) })
}

// other becomes the binary HW_CORE or HW_INVOKERS names.
func (l *launcher) other(path string, args []string, what string) int {
	if isExecutable(path) {
		syscall.Exec(path, append([]string{path}, args...), os.Environ())
	}
	name := l.name
	if name == "hw-secret" {
		name = "hw secret"
	}
	os.Stderr.WriteString(name + ": " + what + " not built: run setup/build-core --native (it needs Go 1.22 or newer, https://go.dev/dl)\n")
	return 1
}

// freshen rebuilds a binary older than core/'s sources and becomes the new one; else the old one goes on, with one line.
func (l *launcher) freshen(prog string, read []byte) {
	self, err := selfExe()
	if err != nil {
		return
	}
	st, err := os.Stat(self)
	if err != nil || newerSource(l.bin+"/../core", st.ModTime(), nil).IsZero() {
		return
	}
	rc, msg := coreRebuild(l.bin, self, prog)
	if msg != "" {
		switch l.name {
		case "hw":
			mark := "!"
			if hwColor() {
				mark = "\x1b[33m!\x1b[0m"
			}
			os.Stderr.WriteString("  " + mark + " " + msg + "\n")
		default:
			os.Stderr.WriteString(l.name + ": " + msg + "\n")
		}
	}
	switch {
	case rc != 0:
	case len(read) == 0:
		syscall.Exec(self, append([]string{l.argv0}, l.args...), os.Environ())
	default: // an exec would lose what was already read of stdin: the new binary is a child, given all of it
		c := exec.Command(self, l.args...)
		c.Args[0] = l.argv0
		c.Stdin, c.Stdout, c.Stderr = io.MultiReader(bytes.NewReader(read), os.Stdin), os.Stdout, os.Stderr
		if c.Run(); c.ProcessState != nil {
			os.Exit(c.ProcessState.ExitCode())
		}
	}
}

func hwColor() bool {
	return os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && proc.IsTerminal(os.Stdout) && proc.IsTerminal(os.Stderr)
}

// hwVerbs are the words bin/hw passed on as they are; any other first word is a dispatch.
const hwVerbs = " -V --version receipt log help ruling human-boundary executor-turn-end chaining-lease docker-hold output stage" +
	" review-range review-delta review preflight reports sweep reap wait _wait-one _wait-monitor train suite _ledger secret done next revive" +
	" outbox status-full handle worktrees wait-one wait-monitor ledger briefs cockpit-state preview chaining-lease-start" +
	" chaining-lease-expire chaining-lease-verdict retro-done "

func hwArgs(a []string) []string {
	switch {
	case a[0] == "status":
		return append([]string{"status-full"}, a[1:]...)
	case a[0] == "outbox" && len(a) > 1 && a[1] == "flush":
		return append([]string{"outbox-flush"}, a[2:]...)
	case !strings.ContainsRune(a[0], ' ') && a[0] != "" && strings.Contains(hwVerbs, " "+a[0]+" "):
		return a
	}
	for _, x := range a {
		if x == "-h" || x == "--help" {
			return []string{"help"}
		}
	}
	return append([]string{"dispatch"}, a...)
}

func (l *launcher) hw() int {
	for _, tool := range []string{"herdr", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			mark := "✗"
			if hwColor() {
				mark = "\x1b[31m✗\x1b[0m"
			}
			os.Stderr.WriteString("  " + mark + " missing required command: " + tool + "\n")
			return 1
		}
	}
	os.Setenv("HW_CORE_BIN_DIR", l.bin)
	l.rootEnv()
	core := os.Getenv("HW_CORE")
	if core == "" {
		l.freshen("hw", nil)
	} else if !isExecutable(core) {
		hint := ""
		if os.Getenv("HW_TASK")+os.Getenv("HW_RUN") != "" {
			hint = "; a worktree has no hw-core of its own (core/dist/ is gitignored): run the hw on PATH, not bin/hw"
		}
		os.Stderr.WriteString("  ✗ hw-core is not built: run setup/build-core --native (it needs Go 1.22 or newer, https://go.dev/dl)" + hint + "\n")
		return 1
	}
	call := func(args []string, stdout *os.File) int {
		if core == "" {
			return proc.Traced(realGetenv, args, func() int { return run(args, stdout, os.Stderr) })
		}
		c := exec.Command(core, args...)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, stdout, os.Stderr
		if err := c.Run(); err != nil {
			if c.ProcessState != nil {
				return c.ProcessState.ExitCode()
			}
			return 126
		}
		return 0
	}
	if os.Getenv("HW_TASK")+os.Getenv("HW_RUN") != "" {
		if rc := call(append([]string{"executor-gate"}, l.args...), os.Stdout); rc != 0 {
			return rc
		}
	}
	var args []string
	switch {
	case len(l.args) > 0:
		args = hwArgs(l.args)
	case proc.IsTerminal(os.Stdin) && proc.IsTerminal(os.Stdout):
		args = []string{"picker"}
	default:
		call([]string{"help"}, os.Stderr)
		return 2
	}
	if core != "" {
		return l.other(core, args, "hw-core is")
	}
	return call(args, os.Stdout)
}

// stopHook is bin/hw-stop-hook.sh: it runs after every turn and every tool call, so what needs no work answers first, and
// nothing here may fail a session.
func (l *launcher) stopHook() (rc int) {
	defer func() {
		if recover() != nil {
			rc = 0
		}
	}()
	action := ""
	if len(l.args) > 0 {
		action = l.args[0]
	}
	if action != "stop" && action != "stop-failure" && action != "post-tool" {
		return 0
	}
	var head []byte
	if action == "post-tool" {
		var due bool
		if head, due = postToolDue(); !due {
			return 0
		}
	}
	if os.Getenv("HC_TERMINAL_ID") == "" && (os.Getenv("HERDR_ENV") != "1" || os.Getenv("HERDR_SOCKET_PATH") == "" || os.Getenv("HERDR_PANE_ID") == "") {
		return 0
	}
	bin := filepath.Dir(l.bin)
	os.Setenv("HW_CORE_BIN_DIR", l.bin)
	os.Setenv("HW_CORE_ROOT", bin)
	if os.Getenv("HW_BRAIN_ROOT") == "" {
		os.Setenv("HW_BRAIN_ROOT", bin)
	}
	args := append([]string{"stop-hook"}, l.args...)
	stdin := io.Reader(os.Stdin)
	if len(head) > 0 {
		stdin = io.MultiReader(bytes.NewReader(head), os.Stdin)
	}
	core := os.Getenv("HW_CORE")
	switch {
	case core == "":
		l.freshen("stop-hook", head)
		return proc.Traced(realGetenv, args, func() int { return runStopHook(args[1:], os.Stdout, realGetenv, stdin) })
	case !isExecutable(core):
		l.other(core, args, "hw-core is")
		return 0
	case len(head) > 0:
		c := exec.Command(core, args...)
		c.Stdin, c.Stdout, c.Stderr = stdin, os.Stdout, os.Stderr
		c.Run()
		return 0
	}
	l.other(core, args, "hw-core is")
	return 0
}

// postToolDue says whether a tool call leaves the hook anything to do, and hands back the stdin it read to say it.
func postToolDue() ([]byte, bool) {
	run, id := os.Getenv("HW_WORKDIR"), os.Getenv("HW_RUN")
	if id == "" && os.Getenv("HW_TASK") == "" { // a brainer: only the brief it just wrote
		head := make([]byte, 2048)
		n, _ := io.ReadFull(os.Stdin, head)
		s := string(head[:n])
		wrote := strings.Contains(s, `"tool_name":"Write"`) || strings.Contains(s, `"tool_name":"Edit"`) || strings.Contains(s, `"tool_name":"MultiEdit"`)
		i := strings.Index(s, "/briefs/")
		return head[:n], wrote && i >= 0 && strings.Contains(s[i+len("/briefs/"):], ".md")
	}
	if run == "" {
		run = "/nonexistent"
	}
	if id == "" {
		run += "/.hw/none"
	} else {
		run += "/.hw/" + id
		if st, err := os.Stat(run); err == nil && st.IsDir() { // the clock line
			b, _ := os.ReadFile(run + "/clock-due")
			line, _, _ := strings.Cut(string(b), "\n")
			if due, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64); err != nil || due <= time.Now().Unix() {
				return nil, true
			}
		}
	}
	turns, _ := os.ReadFile(run + "/turns")
	if line, _, _ := strings.Cut(string(turns), "\n"); strings.HasSuffix(line, " held") {
		return nil, true
	}
	for _, p := range []string{"/pending-ruling*", "/pending-reply-*", "/t[0-9]*/pending-reply-*"} {
		if m, _ := filepath.Glob(run + p); len(m) > 0 {
			return nil, true
		}
	}
	return nil, false
}

// runInvoker is ask-invoker and done-invoker: `--bin-dir <brain/bin> ask-invoker|done-invoker <args…>`.
func runInvoker(args []string, stderr io.Writer) int {
	if len(args) < 3 || args[0] != "--bin-dir" {
		io.WriteString(stderr, "usage: hw-core --bin-dir <brain/bin> ask-invoker|done-invoker <args…>\n")
		return 64
	}
	binDir, prog, rest := args[1], args[2], args[3:]
	if u := invokers.BareUsage(prog); len(rest) == 0 && u != "" { // a bare `ask-invoker` is the user's, not the dispatcher's, to answer
		io.WriteString(stderr, prog+": no argument — "+u+"\n")
		return 64
	}
	c := invokers.NewCtx(prog, binDir)
	c.IndexFindings, c.DeferFinding = indexFindings, deferFinding
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		s := <-ch
		code := 130
		if s == syscall.SIGTERM {
			code = 143
		}
		c.SignalExit(code)
	}()
	switch prog {
	case "ask-invoker":
		return invokers.Ask(c, rest)
	case "done-invoker":
		return invokers.Done(c, rest)
	}
	io.WriteString(stderr, "hw-core: unknown invoker "+strconv.Quote(prog)+"\n")
	return 64
}
