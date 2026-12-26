package main

// hw-core: the verbs of bin/hw that run as a Go binary. T0 is the pilot:
// receipt, log, handle and help. Every one is a port of the bash it names,
// byte for byte; the contract is setup/contracts/hw.md.

import (
	"fmt"
	"hwcore/invokers"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"hwcore/internal/mux"

	"hwcore/internal/lanes"
	"hwcore/internal/machine"
	"hwcore/internal/proc"
)

type app struct {
	*proc.Term
	c      *lanes.Ctx
	args   []string
	getenv func(string) string
	stdin  io.Reader

	dockerDown bool // docker is absent or its daemon does not answer: said once, and not asked again by the next worktree of a reap
}

func realGetenv(k string) string { return os.Getenv(k) }

// sharedLockDir is where the locks every executor and every brainer must share live:
// HW_LOCK_DIR (the pane's host TMPDIR, carried into the run), else TMPDIR, else /tmp.
// The executor's own TMPDIR is per run and must never decide a shared lock's path.
// (invokers/lock.go lockDir is the same rule for the invokers.)
func sharedLockDir(getenv func(string) string) string {
	for _, k := range []string{"HW_LOCK_DIR", "TMPDIR"} {
		if v := getenv(k); v != "" {
			return v
		}
	}
	return "/tmp"
}

// brainRoot is bin/hw's BRAIN: HW_BRAIN_ROOT (the shim passes the root it
// resolved), else found from where this binary lives.
func brainRoot(getenv func(string) string) string {
	if b := getenv("HW_BRAIN_ROOT"); b != "" {
		return b
	}
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	d := filepath.Dir(exe)
	for _, up := range []string{"..", filepath.Join("..", "..", "..")} {
		cand := filepath.Clean(filepath.Join(d, up))
		if _, err := os.Stat(filepath.Join(cand, "projects.json")); err == nil {
			return cand
		}
	}
	return filepath.Clean(filepath.Join(d, ".."))
}

// run is main without the process: it returns the exit status.
func run(args []string, stdout, stderr *os.File) (rc int) {
	if len(args) > 0 && args[0] == "--bin-dir" { // ask-invoker and done-invoker (launcher.go)
		return runInvoker(args, stderr)
	}
	if len(args) > 0 && args[0] == "stop-hook" { // the Stop hook (stop_hook.go): its stdout is the hook's, its stderr is never written
		return runStopHook(args[1:], stdout, realGetenv, os.Stdin)
	}
	if len(args) >= 3 && args[0] == "assignment-ledger" {
		cwd, _ := os.Getwd()
		if args[2] == "work" {
			out, err := obligationCommand(brainRoot(realGetenv), args[1], cwd, args[3:], obligationNow(), realGetenv)
			if err != nil {
				fmt.Fprintln(stderr, "ledger:", err)
				return 1
			}
			fmt.Fprintln(stdout, string(out))
			return 0
		}
		if args[2] == "turn-close" || args[2] == "wake" {
			out, err := turnCloseCommand(brainRoot(realGetenv), args[1], cwd, args[2:], realGetenv)
			if err != nil {
				fmt.Fprintln(stderr, "ledger:", err)
				return 1
			}
			fmt.Fprintln(stdout, out)
			return 0
		}
		if err := assignmentCommand(brainRoot(realGetenv), args[1], cwd, args[2:], realGetenv); err != nil {
			fmt.Fprintln(stderr, "ledger:", err)
			return 1
		}
		return 0
	}
	if len(args) > 0 && args[0] == "channel-send" { // the delivery transport (channel_send.go): raw bytes, no colour, no lane table
		return runChannelSend(args[1:], stdout, stderr, realGetenv, os.Stdin, proc.IsTerminal(stdout), proc.IsTerminal(os.Stdin))
	}
	if len(args) > 0 && isWrapperTool(args[0]) { // the small runtime wrappers of bin/ (wrappers.go): raw bytes, no colour, no lane table
		return runWrapper(args[0], args[1:], stdout, stderr, realGetenv, os.Stdin, os.Stdin)
	}
	if len(args) > 0 && args[0] == "json" { // the lane table for the shell side (json_verb.go): raw bytes, no lane table
		return runJSON(args[1:], stdout, stderr, realGetenv)
	}
	if len(args) > 0 && args[0] == "restore-env" { // shell/hw-restore-env.zsh asks it in a restored pane (invokers/restore_env.go)
		return invokers.RestoreEnv(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "setup" { // the installer's Go half (setup_verb.go): raw bytes, no lane table
		return runSetup(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "hw-secret" { // the Bitwarden path (hw_secret.go): never prints a value, exec's the command
		return hwSecretMain(args[1:], stdout, stderr)
	}
	color := getenvColor(realGetenv, stdout, stderr)
	if color {
		proc.EnableVT(stdout)
		proc.EnableVT(stderr)
	}
	return runWith(args, stdout, stderr, color, realGetenv, os.Stdin)
}

func getenvColor(getenv func(string) string, out, err *os.File) bool {
	// bin/hw runs `worktrees --quiet` as a held job of `hw status` (its stdout is a file until the replay), so
	// the terminal it is looking at is not the one this process sees: HW_CORE_COLOR=1 hands down that bash
	// started on a terminal, and NO_COLOR and TERM=dumb still turn it off.
	if getenv("HW_CORE_COLOR") == "1" {
		return getenv("NO_COLOR") == "" && getenv("TERM") != "dumb"
	}
	return getenv("NO_COLOR") == "" && getenv("TERM") != "dumb" && proc.IsTerminal(out) && proc.IsTerminal(err) // # MUTATION-ANCHOR: 816-G23
}

func runWith(args []string, stdout, stderr io.Writer, color bool, getenv func(string) string, stdin io.Reader) (rc int) {
	t := proc.NewTerm(stdout, stderr, color)
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(proc.ExitNow); ok {
				rc = e.Code
				return
			}
			panic(r)
		}
	}()
	if len(args) == 0 {
		fmt.Fprintln(stderr, "hw-core: no verb (receipt, log, help, status, status-full, executor-gate, review-range, review-delta, preflight, outbox, reports, sweep, reap, wait, dispatch, done, next, revive, and the T3 writers)")
		return 64
	}
	verb := args[0]
	if verb == "executor-gate" && len(args) > 1 { // before the gate reads it as a dispatch
		refuseRemoved(t, args[1])
	}
	refuseRemoved(t, verb)
	if verb == "brain" { // bin/brain, ported (brain.go): its own --help and --version answer with no lane table
		return brainEntry(args[1:], stdout, stderr, getenv, stdin)
	}
	if verb == "heavy" && len(args) > 1 { // setup/heavy: its file execs this with the directory it is in
		return machine.Main(args[1], args[2:], getenv, stdout, stderr)
	}
	switch verb {
	case "receipt", "log", "help", "status", "executor-gate", "picker": // picker: `hw` with no arguments on a terminal (picker.go)
	case "review-range", "review-delta", "preflight", "outbox", "reports", "sweep", "reap", "wait", "_wait-one", "_wait-monitor", "status-full": // T2; status-full is all of `hw status`
		for _, tool := range []string{"herdr", "git"} { // bin/hw's `need herdr; need git`, before any verb
			if _, err := exec.LookPath(tool); err != nil {
				t.Die("missing required command: " + tool)
			}
		}
	default:
		if isT3Verb(verb) { // train T3, the marker writers (t3.go)
			break
		}
		if verb == "brief-lint" { // the dispatch's brief-only gates over a brief (t5_brief_lint.go): reads, builds nothing, needs neither herdr nor git
			break
		}
		if verb == "dispatch" { // train T5, the dispatch: its dry run (t5.go) and its launch (t5l*.go)
			for _, tool := range []string{"herdr", "git"} { // bin/hw:696 `need herdr; need git`, before any verb
				if _, err := exec.LookPath(tool); err != nil {
					t.Die("missing required command: " + tool)
				}
			}
			break
		}
		if isT4Verb(verb) { // train T4, the large writers (t4.go)
			break
		}
		if isT6Verb(verb) { // train T6, the verbs that were bash-only (t6.go)
			for _, tool := range []string{"herdr", "git"} { // bin/hw:696 `need herdr; need git`, before any verb
				if _, err := exec.LookPath(tool); err != nil {
					t.Die("missing required command: " + tool)
				}
			}
			break
		}
		fmt.Fprintf(stderr, "hw-core: %s is not a verb of hw-core (receipt, log, help, status, status-full, executor-gate, review-range, review-delta, preflight, outbox, reports, sweep, reap, wait, dispatch, done, next, revive, and the T3 writers: ruling, human-boundary, executor-turn-end, chaining-lease, docker-hold, outbox-flush, output, stage)\n", verb)
		return 64
	}
	if verb == "status" { // bin/hw's `need herdr`, not an empty "herdr unreachable: "
		if _, err := exec.LookPath("herdr"); err != nil {
			t.Die("missing required command: herdr")
		}
	}
	if verb == "-V" || verb == "--version" { // bin/hw:749, before the lane table: it answers from a brain whose table is broken
		return cmdVersion(t, brainRoot(getenv))
	}
	home := getenv("HOME")
	brain := brainRoot(getenv)
	file := getenv("HW_PROJECTS_JSON")
	if file == "" {
		file = filepath.Join(brain, "projects.json")
	}
	tab, errs := lanes.LoadTable(file, home)
	if tab == nil {
		for _, l := range errs {
			fmt.Fprintln(stderr, l)
		}
		t.Die("the lane table did not load, so no lane is known — fix " + brain + "/projects.json (the reason is above)")
	}
	work := getenv("WORK")
	if work == "" {
		work = tab.Work
	}
	a := &app{Term: t, args: args[1:], getenv: getenv, stdin: stdin}
	a.c = &lanes.Ctx{T: tab, Brain: brain, Work: work, Home: home, Getenv: getenv}
	// An executor does not have the brainer's verbs (bin/hw's gate, which comes after its lane table): refused here, in Go,
	// for every verb hw-core answers, and for the ones it does not by the shim's `executor-gate` call (executor_gate.go).
	if verb == "executor-gate" {
		a.executorGate(a.args)
		return 0
	}
	a.executorGate(gateArgv(verb, a.args))
	a.outsideAppGate(verb)
	switch verb {
	case "receipt":
		a.cmdReceiptArgs()
	case "log":
		a.cmdLogArgs()
	case "help":
		a.cmdHelp()
	case "picker":
		return a.cmdPicker()
	case "status":
		return a.cmdStatusArgs()
	case "status-full":
		return a.cmdStatusFull()
	case "review-range":
		return a.cmdReviewRange()
	case "review-delta":
		return a.cmdReviewDelta()
	case "preflight":
		return a.cmdPreflight()
	case "outbox":
		return a.cmdOutbox()
	case "reports":
		return a.cmdReports()
	case "reap": // the dry run and --apply are one run: the plan is what --apply would do; -h/--help is its usage
		return a.cmdReapApply()
	case "sweep":
		if hasApply(a.args) {
			return a.cmdSweepApply()
		}
		return a.cmdSweep()
	case "_wait-one":
		return a.cmdWaitOne()
	case "_wait-monitor":
		return a.cmdWaitMonitor()
	case "wait":
		return a.cmdWait()
	case "dispatch":
		return a.cmdDispatch()
	case "brief-lint":
		return a.cmdBriefLint()
	default: // a verb of T3, T4 or T6 (checked above)
		if isT3Verb(verb) {
			return a.cmdT3(verb)
		}
		if isT6Verb(verb) {
			return a.cmdT6(verb)
		}
		return a.cmdT4(verb)
	}
	return 0
}

func main() {
	if l := newLauncher(os.Args); l != nil {
		os.Exit(l.launch())
	}
	args := os.Args[1:]
	os.Exit(proc.Traced(realGetenv, args, func() int { return run(args, os.Stdout, os.Stderr) }))
}

// outsideAppGate refuses, before the verb runs, an app terminal address (`t3`, `machine/t3`) named from a process that is
// not an app terminal. Without HC_TERMINAL_ID the caller names no app, and every herdr call of the verb would land on the
// person's own server (QA6 N2). It lists, per verb, only the arguments that ARE addresses, so a task named `t3` is not one.
// The verbs that read their address themselves (next, ruling) keep their own refusal; revive has its own, in reviveCmd.
func (a *app) outsideAppGate(verb string) {
	var addrs []string
	args := a.args
	switch verb {
	case "wait", "_wait-one":
		for i := 0; i < len(args); i++ {
			switch {
			case args[i] == "--timeout-ms":
				i++
			case strings.HasPrefix(args[i], "-"):
			default:
				addrs = append(addrs, args[i])
			}
		}
	case "outbox-flush", "outbox":
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--to" {
				addrs = append(addrs, args[i+1])
			}
		}
	}
	for _, addr := range addrs {
		if why := mux.OutsideAppRefusal(a.getenv, addr); why != "" {
			a.Die(why)
		}
	}
}
