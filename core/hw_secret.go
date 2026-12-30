package main

// hw-secret in Go: `hw-core hw-secret <verb> …` is bin/hw-secret, the one path from Bitwarden to an executor, and it
// never prints a value. 0.7.0 removed the bash body: this is the only implementation. setup/tests/1009 and 1012 drive
// the real bin/hw-secret through its shim, and 1077 compares it with the transcripts the bash recorded.
//
// SAME WORDS, STREAMS, EXIT STATUS AND FILES the bash answered — one place differs on purpose, and one is not
// reproducible:
//   - the bash needs jq (`jq is required`); this reads bw's JSON itself, so a machine with no jq works;
//   - `exec: <cmd>: not found` carries the bash's `<script path>: line N:` prefix there and does not here.
//
// The value of an item is held in one Go string, put in the CHILD's environment and exec'd over this process: it is
// never written to stdout, stderr or disk, and bw's stderr is dropped. `put` builds the item JSON here and sends it to
// bw's stdin base64-encoded; argv carries ids and names, never a value.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/chanidx"
	"hwcore/internal/mux"
	"hwcore/invokers"

	"hwcore/internal/jsonval"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

const (
	hsAgentsFolder  = "agents"
	hsMasterService = "hw-bw-master"
)

// hsExit unwinds to runHwSecret: `die` in the bash is `exit 1` from wherever it is called.
type hsExit struct{ rc int }

// hsWorld is everything the program touches outside itself, so a test can drive it in process.
type hsWorld struct {
	out, err io.Writer
	in       io.Reader
	env      []string // the process environment; exported variables are set here, BW_SESSION too
	now      func() time.Time
	// execChild replaces the process (it returns only when it could not): the exit status to die with, and why.
	execChild func(argv, env []string) (rc int, why string)
	tty       bool // stdin is a terminal: the password prompts switch the echo off
	// typeIn is `hw secret give`'s seam: the value a person typed (ok false: no terminal). nil reads /dev/tty with the echo off.
	typeIn func(prompt string, multiline bool) (value string, ok bool)
	// lookIO is `hw secret look`'s seam: the terminal the value is shown on (ok false: none). nil opens /dev/tty.
	lookIO func() (io.ReadWriter, bool)

	// What the last cmdAuto concluded, for the callers that decide what a failure means (vaultAlert, ensure, --setup).
	// autoKind: "" nothing failed; "person" a real rejection, no Keychain item or bw not logged in (only a person fixes it);
	// "machine" bw/node, the network, a migration or a timeout (the master password was never judged).
	// autoDegraded: a machine failure that left a live session in place, so cmdAuto answered 0.
	autoKind     string
	autoDegraded bool

	lock     *os.File      // the bw lock while this process holds it (hold)
	lockWait time.Duration // how long to wait for it; 0: a minute over the longest deadline
	deadline time.Duration // hsBwDeadline when 0
	loud     io.Writer     // the real stderr, for what must be said even inside quietly
}

func (w *hsWorld) getenv(k string) string {
	for i := len(w.env) - 1; i >= 0; i-- {
		if strings.HasPrefix(w.env[i], k+"=") {
			return w.env[i][len(k)+1:]
		}
	}
	return ""
}

func envWithout(env []string, drop func(name string) bool) []string {
	var r []string
	for _, kv := range env {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		if !drop(name) {
			r = append(r, kv)
		}
	}
	return r
}

func envSet(env []string, k, v string) []string {
	return append(envWithout(env, func(n string) bool { return n == k }), k+"="+v)
}

func (w *hsWorld) die(msg string) {
	fmt.Fprintf(w.err, "hw secret: %s\n", msg)
	panic(hsExit{1})
}

func (w *hsWorld) note(msg string) { fmt.Fprintf(w.err, "hw secret: %s\n", msg) }

// quietly runs f with stderr thrown away: `f 2>/dev/null` of the bash.
func (w *hsWorld) quietly(f func()) {
	keep := w.err
	w.err = io.Discard
	defer func() { w.err = keep }()
	f()
}

func (w *hsWorld) secretDir() string   { return chanidx.Dir(w.getenv) }
func (w *hsWorld) sessionFile() string { return w.secretDir() + "/bw-session" }
func (w *hsWorld) statusFile() string  { return w.secretDir() + "/bw-unlock-status" }

// bwPath is BW of the bash: HW_BW_BIN, else bw on PATH, else ~/.npm-global/bin/bw.
func (w *hsWorld) bwPath() string {
	if b := w.getenv("HW_BW_BIN"); b != "" {
		return b
	}
	if p := hsLookPath("bw", w.env); p != "" {
		return p
	}
	if p := w.getenv("HOME") + "/.npm-global/bin/bw"; hsIsExec(p) {
		return p
	}
	return ""
}

func (w *hsWorld) needBw() string {
	bw := w.bwPath()
	if bw == "" || !hsIsExec(bw) {
		w.die("the bw CLI is not installed (npm i -g @bitwarden/cli)")
	}
	return bw
}

// bw runs the vault CLI with its stderr dropped and returns stdout and the exit status (-1: it did not start).
func (w *hsWorld) bw(bw string, env []string, args ...string) (string, int) {
	o, _, rc := w.bwMust(bw, env, nil, args...)
	return o, rc
}

// hold takes the one machine-wide bw lock (~/.cache/hw/bw.lock) unless this process already has it, and returns what
// lets it go: `defer w.hold()()`.
// bw rewrites data.json in place and reads it at start outside its own lockfile: a read that meets a half-written file
// makes bw write {} over it, and the login is gone. Every bw process is started under this lock and inherits its
// descriptor, so killing hw with -9 frees it only when that bw has ended. A waiter that runs out of time dies: nothing
// runs unlocked. The session check and the unlock are one held step, so callers who find the vault locked unlock it once.
func (w *hsWorld) hold() (release func()) {
	if w.lock != nil {
		return func() {}
	}
	wait := w.lockWait
	if wait == 0 {
		wait = max(hsBwDeadline, w.unlockLimit()) + time.Minute
	}
	l, err := hsLock(w.getenv("HOME")+"/.cache/hw", wait)
	if err != nil {
		w.die(err.Error())
	}
	w.lock = l
	return func() {
		hsUnlock(l)
		w.lock = nil
	}
}

// bwRun is the one place a bw process runs: under the lock, never able to prompt (BW_NOINTERACTION), in a process group of
// its own, with a deadline. Past the deadline, or on a signal to hw, the whole group is killed. timedOut says it was the
// deadline; rc -1: bw did not start or was killed.
func (w *hsWorld) bwRun(bw string, env []string, stdin io.Reader, limit time.Duration, args ...string) (so, se string, rc int, timedOut bool) {
	defer w.hold()() // before the deadline: it starts once the lock is ours
	// bw is out of hw's group, so a Ctrl-C or a TERM reaches it only through this. A HUP or INT hw was started ignoring (nohup, a
	// background job) is left alone: watching it would turn it back on. Go cannot tell that of a TERM. None left: no watch
	// (Notify of none is of all).
	sig, stop := context.Background(), context.CancelFunc(func() {})
	if heed := slices.DeleteFunc([]os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}, signal.Ignored); len(heed) > 0 {
		sig, stop = signal.NotifyContext(sig, heed...)
	}
	defer stop()
	ctx, cancel := context.WithTimeout(sig, limit)
	defer cancel()
	c := exec.CommandContext(ctx, bw, args...)
	c.Env = envSet(env, "BW_NOINTERACTION", "true")
	c.Stdin = stdin
	c.ExtraFiles = []*os.File{w.lock}
	hsOwnGroup(c)
	c.WaitDelay = 5 * time.Second // a node that left a child holding the pipes must not hold us
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	err := c.Run()
	if sig.Err() != nil {
		w.sayDie("interrupted while " + hsBwName(args) + " ran: it was killed")
	}
	if err == nil || errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		return o.String(), e.String(), 0, false
	}
	timedOut = ctx.Err() == context.DeadlineExceeded
	if ee, ok := err.(*exec.ExitError); ok && !timedOut {
		return o.String(), e.String(), ee.ExitCode(), false
	}
	return o.String(), e.String(), -1, timedOut
}

// hsBwName is the command for a message: the verb and its object, never a flag's value.
func hsBwName(args []string) string {
	n := "bw " + args[0]
	if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		n += " " + args[1]
	}
	return n
}

// sayDie is die that is heard even inside quietly.
func (w *hsWorld) sayDie(msg string) {
	if w.loud != nil {
		w.err = w.loud
	}
	w.die(msg)
}

// hsBwDeadline is every bw's deadline but the unlock's, whose own is hsUnlockTimeout: seconds of work, with room for a
// loaded machine. The lock wait is 60 s over the longer of the two, so a waiter outlasts any one hung bw.
const hsBwDeadline = 120 * time.Second

func (w *hsWorld) unlockLimit() time.Duration {
	return time.Duration(hsUnlockTimeout(w.getenv("HW_BW_UNLOCK_TIMEOUT"))) * time.Second
}

// bwMust is bwRun for every call but --auto's unlock: a bw that hangs ends the run, which frees the lock.
func (w *hsWorld) bwMust(bw string, env []string, stdin io.Reader, args ...string) (string, string, int) {
	limit := cmp.Or(w.deadline, hsBwDeadline)
	if args[0] == "unlock" {
		limit = w.unlockLimit()
	}
	o, e, rc, timedOut := w.bwRun(bw, env, stdin, limit, args...)
	if timedOut {
		w.sayDie(fmt.Sprintf("%s did not answer within %d s and was killed", hsBwName(args), int(limit/time.Second)))
	}
	return o, e, rc
}

// bwStderrT is bwMust with the caller's deadline: a timeout is handed back, not fatal (--auto keeps the session).
func (w *hsWorld) bwStderrT(bw string, env []string, limit time.Duration, args ...string) (string, string, int, bool) {
	return w.bwRun(bw, env, nil, limit, args...)
}

// hsUnlockTimeout: seconds an unlock may take (HW_BW_UNLOCK_TIMEOUT, 1 to 600; default 120). A KDF takes seconds, not minutes.
func hsUnlockTimeout(v string) int {
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 600 {
		return n
	}
	return 120
}

// noSession is `env -u BW_SESSION`.
func (w *hsWorld) noSession() []string {
	return envWithout(w.env, func(n string) bool { return n == "BW_SESSION" })
}

// ── the session ─────────────────────────────────────────────────────────────

func (w *hsWorld) expire(bw string) {
	os.Remove(w.sessionFile())
	w.bw(bw, w.noSession(), "lock")
}

// sessionLoad: true = a live session, now in the environment as BW_SESSION; false = locked (the file, if any, is gone).
func (w *hsWorld) sessionLoad(bw string) bool {
	b, err := os.ReadFile(w.sessionFile())
	if err != nil {
		return false
	}
	lines := strings.SplitN(string(b), "\n", 3)
	exp := strings.TrimPrefix(lines[0], "expires=")
	tok := ""
	if len(lines) > 1 {
		tok = lines[1]
	}
	if exp == "" || strings.Trim(exp, "0123456789") != "" {
		os.Remove(w.sessionFile())
		return false
	}
	if tok == "" {
		os.Remove(w.sessionFile())
		return false
	}
	if n, err := strconv.ParseInt(exp, 10, 64); err == nil && n <= w.now().Unix() { // # MUTATION-ANCHOR: 1009-G01
		w.expire(bw)
		return false
	}
	// The token must still open the vault: someone may have run `bw lock` since.
	out, rc := w.bw(bw, envSet(w.env, "BW_SESSION", tok), "status")
	if hsStatus(out) == "" && rc != 0 {
		// bw could not even answer (a broken node, a migration error): that says nothing about the token. The file stays, so the
		// session is there the moment bw runs again; for now it is "not usable".
		return false
	}
	if hsStatus(out) != "unlocked" { // # MUTATION-ANCHOR: 1009-G07
		os.Remove(w.sessionFile())
		return false
	}
	w.env = envSet(w.env, "BW_SESSION", tok)
	return true
}

// sessionExp: the live session file's expiry (epoch seconds), 0 when there is none.
func (w *hsWorld) sessionExp() int64 {
	b, err := os.ReadFile(w.sessionFile())
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimPrefix(strings.SplitN(string(b), "\n", 2)[0], "expires="), 10, 64)
	return n
}

// keptSessionLeft: seconds the session file still promises (0: no file, no token, or past its expiry). It never runs bw, so
// it holds when bw is the thing that is broken.
func (w *hsWorld) keptSessionLeft() int64 {
	b, err := os.ReadFile(w.sessionFile())
	if err != nil {
		return 0
	}
	lines := strings.SplitN(string(b), "\n", 3)
	if len(lines) < 2 || lines[1] == "" {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(lines[0], "expires="), 10, 64)
	if err != nil || n <= w.now().Unix() {
		return 0
	}
	return n - w.now().Unix()
}

func hsUntil(exp string) string {
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil {
		return "epoch " + exp
	}
	return time.Unix(n, 0).Format("2006-01-02 15:04")
}

// sessionWrite: the session file, 0600 in a 0700 dir, with its expiry.
func (w *hsWorld) sessionWrite(tok string, hours int64) error {
	dir := w.secretDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	os.Chmod(dir, 0o700)
	exp := w.now().Unix() + hours*3600
	tmp, err := os.CreateTemp(dir, ".bw-session.") // 0600
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(tmp, "expires=%d\n%s\n", exp, tok)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), w.sessionFile()) // # MUTATION-ANCHOR: 1009-G06
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	fmt.Fprintf(w.out, "unlocked until %s (%d h); the session is in %s (0600), nothing secret was printed\n", hsUntil(strconv.FormatInt(exp, 10)), hours, w.sessionFile())
	return nil
}

func (w *hsWorld) autoStatus(state, why string) {
	dir := w.secretDir()
	os.MkdirAll(dir, 0o700)
	os.Chmod(dir, 0o700)
	line := state + " " + w.now().Format("2006-01-02 15:04:05")
	if why != "" {
		line += " — " + why
	}
	os.WriteFile(w.statusFile(), []byte(line+"\n"), 0o600)
}

// autoLog appends one timestamped line to bw-unlock.log (0600). The LaunchAgent AND every `ensure`/`check` try write it,
// so the file is the whole history of --auto; callers pass only text that went through redact.
func (w *hsWorld) autoLog(msg string) {
	dir := w.secretDir()
	os.MkdirAll(dir, 0o700)
	os.Chmod(dir, 0o700)
	f, err := os.OpenFile(dir+"/bw-unlock.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", w.now().Format(time.RFC3339), msg)
}

var (
	hsBWAssign = regexp.MustCompile(`(?i)\bBW_[A-Z0-9_]*\s*[=:]\s*\S+`)
	hsSession  = regexp.MustCompile(`(?i)--session\s+\S+`)
	hsLongTok  = regexp.MustCompile(`[A-Za-z0-9+/=_-]{32,}`)
)

// redact makes bw's stderr safe for the log: the given secrets and the value (4+ bytes) of every BW_* variable in the environment are
// replaced first (whatever their shape), then BW_*=… assignments, --session arguments and any long token-looking run;
// whitespace collapses to single spaces and the text stops at 300 runes.
func (w *hsWorld) redact(s string, secrets ...string) string {
	for _, e := range w.env {
		if k, v, ok := strings.Cut(e, "="); ok && strings.HasPrefix(k, "BW_") && len(v) >= 4 {
			secrets = append(secrets, v)
		}
	}
	for _, sec := range secrets {
		if sec != "" {
			s = strings.ReplaceAll(s, sec, "[redacted]")
		}
	}
	s = hsBWAssign.ReplaceAllString(s, "BW_…=[redacted]")
	s = hsSession.ReplaceAllString(s, "--session [redacted]")
	s = hsLongTok.ReplaceAllString(s, "[redacted]")
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

func (w *hsWorld) autoFail(why string, detail ...string) int {
	// only a person fixes what reaches here: a rejection, no Keychain item, bw not logged in
	w.autoKind = "person"
	w.autoStatus("failed", why) // # MUTATION-ANCHOR: 1012-G02
	w.note("secret-unlock --auto failed: " + why)
	log := "failed: " + why
	if len(detail) > 0 && detail[0] != "" {
		log += " (bw said: " + detail[0] + ")"
	}
	w.autoLog(log)
	return 1
}

// autoMachineFail: bw failed for a reason that is not the password (bw/node, the network, a migration, a timeout). A live
// session is kept untouched and the run is a logged retry (rc 0); with no live session there is nothing to keep, so it is a
// failure (rc 1) that still names the machine's cause, never the password.
func (w *hsWorld) autoMachineFail(reason, detail string) int {
	w.autoKind = "machine"
	log := reason
	if detail != "" {
		log += " (bw said: " + detail + ")"
	}
	if left := w.keptSessionLeft(); left > 0 {
		w.autoDegraded = true
		why := fmt.Sprintf("%s; the live session is kept (%d min left)", reason, left/60)
		w.autoStatus("degraded", why)
		w.note("secret-unlock --auto could not renew: " + why)
		w.autoLog(fmt.Sprintf("degraded: %s; session kept, %d min left, retry on the next run", log, left/60))
		return 0
	}
	w.autoStatus("broken", reason)
	w.note("secret-unlock --auto failed: " + reason)
	w.autoLog("broken: " + log)
	return 1
}

// statusReason is `sed 's/^[a-z]* [0-9: -]*// ' "$STATUS_FILE"`; ok is false when the file cannot be read.
var hsReasonRe = regexp.MustCompile(`^[a-z]* [0-9: -]*`)

func (w *hsWorld) statusReason() (string, bool) {
	b, err := os.ReadFile(w.statusFile())
	if err != nil {
		return "", false
	}
	ls := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	for i := range ls {
		ls[i] = hsReasonRe.ReplaceAllString(ls[i], "")
	}
	return trimNL(strings.Join(ls, "\n")), true
}

// ── the master password's roads ─────────────────────────────────────────────

func (w *hsWorld) needSecurity() string {
	p := hsLookPath("security", w.env)
	if p == "" {
		w.die("the master password lives in the macOS Keychain and there is no security(1) here: use plain secret-unlock")
	}
	return p
}

func (w *hsWorld) keychainArg() []string {
	if k := w.getenv("HW_BW_KEYCHAIN"); k != "" {
		return []string{k}
	}
	return nil
}

func hsEsc(s string) string {
	return regexp.MustCompile(`[\\"]`).ReplaceAllString(s, `\$0`) // # MUTATION-ANCHOR: 1012-G07
}

// masterStore: the password goes in on STDIN of `security -i`, as a quoted command: never in argv.
func (w *hsWorld) masterStore(sec, pw string) bool {
	user := w.getenv("USER")
	if user == "" {
		o, _ := exec.Command("id", "-un").Output()
		user = trimNL(string(o))
	}
	kc := ""
	if k := w.getenv("HW_BW_KEYCHAIN"); k != "" {
		kc = ` "` + hsEsc(k) + `"`
	}
	cmd := fmt.Sprintf("add-generic-password -U -s %s -a \"%s\" -w \"%s\"%s\n", hsMasterService, hsEsc(user), hsEsc(pw), kc)
	c := exec.Command(sec, "-i") // # MUTATION-ANCHOR: 1012-G05
	c.Env = w.env
	c.Stdin = strings.NewReader(cmd)
	added := c.Run() == nil
	meta := exec.Command(sec, append([]string{"find-generic-password", "-s", hsMasterService}, w.keychainArg()...)...) // metadata only
	meta.Env = w.env
	return meta.Run() == nil && added
}

func (w *hsWorld) masterRead(sec string) string {
	c := exec.Command(sec, append([]string{"find-generic-password", "-s", hsMasterService, "-w"}, w.keychainArg()...)...)
	c.Env = w.env
	o, err := c.Output()
	if err != nil {
		return ""
	}
	return trimNL(string(o))
}

func (w *hsWorld) masterForget(sec string) {
	c := exec.Command(sec, append([]string{"delete-generic-password", "-s", hsMasterService}, w.keychainArg()...)...)
	c.Env = w.env
	c.Run()
}

// cmdAuto: the Keychain item → bw unlock --passwordenv → the session file. It returns the status of the bash's.
func (w *hsWorld) cmdAuto(hours int64) int {
	w.autoKind, w.autoDegraded = "", false
	defer w.hold()()
	bw := w.needBw()
	sec := w.needSecurity()
	out, _ := w.bw(bw, w.noSession(), "status")
	if hsStatus(out) == "unauthenticated" {
		return w.autoFail("bw is not logged in (bw login, once)")
	}
	pw := w.masterRead(sec)
	if pw == "" {
		return w.autoFail("no " + hsMasterService + " item in the Keychain (secret-unlock --setup, once)")
	}
	secs := hsUnlockTimeout(w.getenv("HW_BW_UNLOCK_TIMEOUT"))
	tokOut, errOut, rc, timedOut := w.bwStderrT(bw, envSet(w.noSession(), "BW_HW_MASTER", pw), time.Duration(secs)*time.Second, "unlock", "--passwordenv", "BW_HW_MASTER", "--raw") // # MUTATION-ANCHOR: 1012-G01
	tok := trimNL(tokOut)
	if rc != 0 {
		tok = ""
	}
	if tok == "" {
		kind, reason := hsClassifyUnlock(rc, errOut+"\n"+tokOut, timedOut, secs)
		detail := w.redact(errOut, pw, tokOut)
		if kind == hsFailRejected {
			return w.autoFail(reason, detail)
		}
		return w.autoMachineFail(reason, detail)
	}
	pw = ""
	keep := w.out
	w.out = io.Discard
	err := w.sessionWrite(tok, hours)
	w.out = keep
	if err != nil {
		return w.autoMachineFail("could not write the session file: "+err.Error(), "") // the machine's fault, not the password's
	}
	w.autoStatus("ok", "")
	w.autoLog(fmt.Sprintf("ok: unlocked, new %d h session", hours))
	fmt.Fprintln(w.out, "unlocked (auto)")
	return 0
}

// autoFresh: --auto from the LaunchAgent runs every hour, and a live session with more than half its life left needs no
// `bw unlock`: it says so, and logs it. Anything shorter-lived is renewed, so a session never reaches a night's sleep near its end.
func (w *hsWorld) autoFresh(bw string, hours int64) bool {
	if !w.sessionLoad(bw) {
		return false
	}
	left := w.sessionExp() - w.now().Unix()
	if left <= hours*3600/2 { // the installer's hourly slot renews inside this margin
		return false
	}
	w.autoStatus("ok", "")
	msg := fmt.Sprintf("noop: already unlocked, %d min left (renews under %d min); no bw unlock", left/60, hours*60/2)
	w.autoLog(msg)
	fmt.Fprintln(w.out, msg)
	return true
}

// readLine is `IFS= read -r` (or `-rs`: the echo off when stdin is a terminal).
func (w *hsWorld) readLine(secret bool) string {
	if secret && w.tty {
		off := exec.Command("stty", "-echo")
		off.Stdin = os.Stdin
		if off.Run() == nil {
			defer func() {
				on := exec.Command("stty", "echo")
				on.Stdin = os.Stdin
				on.Run()
			}()
		}
	}
	var b []byte
	one := make([]byte, 1)
	for {
		n, err := w.in.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			b = append(b, one[0])
		}
		if err != nil {
			break
		}
	}
	return string(b)
}

// askMaster is the master password typed at hw's own prompt, not echoed.
func (w *hsWorld) askMaster() string {
	fmt.Fprint(w.err, "Bitwarden master password (not echoed): ")
	pw := w.readLine(true)
	fmt.Fprint(w.err, "\n")
	return pw
}

// cmdSetup: once, a person, a plain terminal.
func (w *hsWorld) cmdSetup() int {
	w.needBw()
	sec := w.needSecurity()
	pw := w.askMaster()
	fmt.Fprint(w.err, "Again: ")
	pw2 := w.readLine(true)
	fmt.Fprint(w.err, "\n")
	if pw == "" {
		w.die("an empty password was not stored")
	}
	if pw != pw2 { // # MUTATION-ANCHOR: 1012-G04
		w.die("the two entries differ: nothing was stored")
	}
	if !w.masterStore(sec, pw) {
		w.die("the Keychain refused the item")
	}
	pw, pw2 = "", ""
	keep := w.out
	w.out = io.Discard
	rc := w.cmdAuto(12)
	w.out = keep
	if w.autoKind == "machine" {
		// bw never judged this password (it could not run, or the server did not answer): the item stays, and nothing here says it was wrong.
		why, _ := w.statusReason()
		w.die("the password is stored in the Keychain but was NOT verified: " + why + ". Fix that, then run secret-unlock --auto")
	}
	if rc != 0 {
		w.masterForget(sec) // # MUTATION-ANCHOR: 1012-G03
		why, _ := w.statusReason()
		w.die("bw did not accept that password (or is not logged in): the Keychain item was removed. " + why)
	}
	fmt.Fprintf(w.out, "stored as the Keychain service %s and unlocked once; a scheduled `secret-unlock --auto` keeps it unlocked\n", hsMasterService)
	return 0
}

func (w *hsWorld) cmdUnlock(args []string) int {
	hours := "12"
	mode := "interactive"
	for len(args) > 0 {
		switch args[0] {
		case "--hours":
			if len(args) < 2 {
				w.die("--hours takes a number")
			}
			hours = args[1]
			args = args[2:]
		case "--lock":
			mode = "lock"
			args = args[1:]
		case "--auto":
			mode = "auto"
			args = args[1:]
		case "--setup":
			mode = "setup"
			args = args[1:]
		case "-h", "--help":
			fmt.Fprintf(w.out, "usage: secret-unlock [--hours N]   unlock Bitwarden (hw asks for the master password, not echoed); default 12 h\n       secret-unlock --lock       lock the vault and drop the session file\n       secret-unlock --setup      ONCE, a person: store the master password in the Keychain (service %s)\n       secret-unlock --auto       unlock from that item, no prompt (a job you schedule runs this hourly; a session with over half its life left is left alone)\n", hsMasterService)
			return 0
		default:
			w.die("unknown option: " + args[0] + " (secret-unlock --help)")
		}
	}
	bw := w.needBw()
	if mode == "lock" {
		defer w.hold()()
		w.bw(bw, w.noSession(), "lock")
		os.Remove(w.sessionFile())
		fmt.Fprint(w.out, "locked: vault locked, session file removed\n")
		return 0
	}
	h, err := strconv.ParseInt(hours, 10, 64)
	if err != nil || strings.Trim(hours, "0123456789") != "" || h < 1 || h > 168 {
		w.die("--hours takes a whole number of hours, 1 to 168 (got: " + hours + ")")
	}
	switch mode {
	case "auto":
		rc := 0
		release := w.hold()
		if !w.autoFresh(bw, h) {
			rc = w.cmdAuto(h)
		}
		release() // the alert below runs no bw and may wait on channel-send
		w.vaultAlert(rc)
		return rc
	case "setup":
		return w.cmdSetup()
	}
	out, _ := w.bw(bw, w.noSession(), "status")
	if hsStatus(out) == "unauthenticated" {
		w.die("bw is not logged in: run `bw login` once, then secret-unlock")
	}
	// The password is read here, not by bw: bw must not sit on the lock while a person types.
	pw := w.askMaster()
	if pw == "" { // bw would read it as unset and ask for itself
		w.die("an empty password: bw was not run and nothing was unlocked")
	}
	defer w.hold()()
	o, e, rc := w.bwMust(bw, envSet(w.noSession(), "BW_HW_MASTER", pw), nil, "unlock", "--passwordenv", "BW_HW_MASTER", "--raw")
	io.WriteString(w.err, e)
	if rc != 0 {
		w.die("bw unlock failed (wrong master password?)")
	}
	tok := trimNL(o)
	if tok == "" {
		w.die("bw unlock returned no session")
	}
	if err := w.sessionWrite(tok, h); err != nil {
		w.die("could not write the session file: " + err.Error())
	}
	return 0
}

// ── resolving an item inside the folders `agents/<lane>` and `agents` ───────

// hsFolder is one Bitwarden folder an item resolves in.
type hsFolder struct{ name, id string }

func (w *hsWorld) lookupLane() string {
	if lane := w.getenv("HW_PROJECT"); lane != "" {
		return lane
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	c := invokers.Ctx{Cwd: cwd, BinDir: w.getenv("HW_CORE_BIN_DIR"), Env: map[string]string{
		"HW_BRAIN_ROOT": w.getenv("HW_BRAIN_ROOT"), "HW_PROJECTS_JSON": w.getenv("HW_PROJECTS_JSON"),
	}}
	return c.SecretLane()
}

// folders: where an item resolves, in order. `agents/<lane>` when that folder exists, then
// `agents`; each matched by its exact name, so no other lane's folder is ever in the list. The search for `agents` returns the
// subfolders too: the exact name is what keeps `agents` from being a subfolder's id, and a subfolder from being `agents`.
func (w *hsWorld) folders(bw, lane string) []hsFolder {
	out, _ := w.bw(bw, w.env, "list", "folders", "--search", hsAgentsFolder)
	return hsFoldersOf(out, lane)
}

// hsFoldersOf is folders for the lane, from the folder listing `bw` printed.
func hsFoldersOf(out, lane string) []hsFolder {
	names := []string{hsAgentsFolder}
	if lane != "" {
		names = []string{hsAgentsFolder + "/" + lane, hsAgentsFolder}
	}
	var fs []hsFolder
	for _, n := range names {
		if id := hsFirstID(out, n); id != "" {
			fs = append(fs, hsFolder{n, id})
		}
	}
	return fs
}

// hsNames is where an ABSENT item was looked for: the folders that exist, `agents` when none does.
func hsNames(fs []hsFolder) string {
	if len(fs) == 0 {
		return hsAgentsFolder
	}
	var n []string
	for _, f := range fs {
		n = append(n, f.name)
	}
	return strings.Join(n, " and ")
}

// itemID: the id of the item NAME in the folders; 0 found, 1 absent, 3 ambiguous (two items in one folder, or the name in two
// folders), in then naming the folder that holds it (or the one holding two, or both folders holding one). The folders searched
// come back too, for the ABSENT line.
func (w *hsWorld) itemID(bw, name, lane string) (id string, rc int, in []string, fs []hsFolder) {
	return w.itemIn(bw, name, w.folders(bw, lane))
}

// itemIn is itemID over the folders fs.
func (w *hsWorld) itemIn(bw, name string, fs []hsFolder) (id string, rc int, in []string, _ []hsFolder) {
	var found, where []string
	for _, f := range fs {
		listing, _ := w.bw(bw, w.env, "list", "items", "--folderid", f.id, "--search", name) // # MUTATION-ANCHOR: 1009-G02
		ids := hsIDs(listing, name)
		if ids == "" {
			continue
		}
		if strings.Contains(ids, "\n") { // # MUTATION-ANCHOR: 1009-G08
			return "", 3, []string{f.name}, fs
		}
		found, where = append(found, ids), append(where, f.name)
	}
	switch len(found) {
	case 0:
		return "", 1, nil, fs
	case 1:
		return found[0], 0, where, fs
	}
	return "", 3, where, fs
}

// hsAmbiguous says why a name is ambiguous: one folder holds two items, or both folders hold one. check is terse.
func hsAmbiguous(in []string, name string, terse bool) string {
	switch {
	case len(in) == 2:
		return "the name " + name + " is in both " + in[0] + " and " + in[1]
	case terse:
		return "two items in " + in[0] + " carry that name"
	}
	return "two items in the folder " + in[0] + " carry the name " + name
}

type hsRes struct {
	id, field, name string
	in              []string   // the folder holding the item; rc 3: the one holding two, or both holding one
	fs              []hsFolder // the folders searched
}

// resolve: the whole spec is tried as an item name first; failing that, the text after its LAST dot is the field.
func (w *hsWorld) resolve(bw, spec, lane string) (hsRes, int) {
	r := hsRes{field: "password", name: spec}
	var rc int
	r.id, rc, r.in, r.fs = w.itemID(bw, spec, lane)
	if rc == 1 && strings.Contains(spec, ".") {
		i := strings.LastIndex(spec, ".")
		r.name, r.field = spec[:i], spec[i+1:]
		if r.name == "" || r.field == "" {
			return r, 1
		}
		r.id, rc, r.in, r.fs = w.itemID(bw, r.name, lane)
	}
	return r, rc
}

// fieldValue is the only place a value is read, into the string the caller puts in a child's environment.
func (w *hsWorld) fieldValue(bw, id, field string) string {
	if field == "totp" {
		out, rc := w.bw(bw, w.env, "get", "totp", id)
		if rc != 0 {
			return ""
		}
		return trimNL(out)
	}
	out, rc := w.bw(bw, w.env, "get", "item", id)
	if rc != 0 {
		return ""
	}
	v, ok := hsFieldRaw(out, field)
	if !ok {
		return ""
	}
	return trimNL(v)
}

func hsValidSpec(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.Contains(s, "\n")
}

// ── hw secret check <item>… ─────────────────────────────────────────────────

func (w *hsWorld) cmdCheck(args []string) int {
	if len(args) < 1 {
		w.die("usage: hw secret check <item>[.<field>]…")
	}
	bw := w.needBw()
	if !w.sessionOrAuto(bw) {
		w.note("the vault is LOCKED, so nothing can be checked: run secret-unlock in a terminal")
		return 2
	}
	rc, lane := 0, w.lookupLane()
	for _, spec := range args {
		if !hsValidSpec(spec) {
			w.die("not an item name: " + spec)
		}
		res, r := w.resolve(bw, spec, lane)
		switch r {
		case 0:
			// presence of the item AND of the field
			present := false
			if res.field == "totp" {
				_, c := w.bw(bw, w.env, "get", "totp", res.id)
				present = c == 0
			} else if out, c := w.bw(bw, w.env, "get", "item", res.id); c == 0 {
				present = hsFieldPresent(out, res.field)
			}
			if present {
				fmt.Fprintf(w.out, "  ok  %s — present in %s\n", spec, res.in[0])
			} else {
				fmt.Fprintf(w.out, "  !!  %s — the item is there but its field \"%s\" is absent or empty\n", spec, res.field)
				rc = 1
			}
		case 3:
			fmt.Fprintf(w.out, "  !!  %s — AMBIGUOUS: %s\n", spec, hsAmbiguous(res.in, res.name, true))
			rc = 1
		default:
			fmt.Fprintf(w.out, "  !!  %s — ABSENT from the Bitwarden folder %s\n", spec, hsNames(res.fs))
			rc = 1
		}
	}
	if rc == 0 {
		fmt.Fprint(w.out, "  only presence was checked — no value was read, printed or logged.\n")
	}
	return rc
}

// ── hw secret status | ensure ───────────────────────────────────────────────

func (w *hsWorld) cmdStatus() int {
	bw := w.needBw()
	defer w.hold()()
	// No vault is opened: a bw that cannot print its own version cannot unlock anything, and that is the machine's, not the password's.
	if vo, ve, vrc := w.bwMust(bw, w.noSession(), nil, "--version"); vrc != 0 || trimNL(vo) == "" {
		fmt.Fprintf(w.out, "%s\n", hsToolReason(w.redact(ve+" "+vo)))
		if left := w.keptSessionLeft(); left > 0 {
			fmt.Fprintf(w.out, "the session is kept (%d min left) and works again once bw runs\n", left/60)
		}
		return 1
	}
	if !w.sessionLoad(bw) {
		fmt.Fprint(w.out, "locked\n")
		return 1
	}
	b, _ := os.ReadFile(w.sessionFile())
	exp := strings.TrimPrefix(strings.SplitN(string(b), "\n", 2)[0], "expires=")
	fmt.Fprintf(w.out, "unlocked until %s\n", hsUntil(exp))
	return 0
}

// sessionOrAuto: a live session, or ONE `secret-unlock --auto` try (the Keychain's master password, no prompt). `ensure`,
// `check`, `run` and `put` share it, so no verb refuses a locked vault the Keychain could have opened.
func (w *hsWorld) sessionOrAuto(bw string) bool {
	defer w.hold()()
	if w.sessionLoad(bw) {
		return true
	}
	w.note("the vault is locked: one secret-unlock --auto try (the master password comes from the Keychain)")
	keep := w.out
	w.out = io.Discard
	w.quietly(func() { w.cmdAuto(12) }) // # MUTATION-ANCHOR: 1012-G06
	w.out = keep
	return w.sessionLoad(bw)
}

// cmdEnsure: unlocked, or ONE `secret-unlock --auto` try before refusing.
func (w *hsWorld) cmdEnsure() int {
	bw := w.needBw()
	if w.sessionOrAuto(bw) {
		return 0
	}
	w.note(w.stillLocked())
	return 1
}

// stillLocked: why a vault the one auto try did not open stays shut (the machine's fault vs the password's), shared by
// `ensure`, `run` and `put`.
func (w *hsWorld) stillLocked() string {
	why, ok := w.statusReason()
	if !ok {
		why = "no reason recorded"
	}
	if w.autoKind == "machine" {
		return "the vault is not usable right now (" + why + "). Not the master password: retyping it will not help; the machine's fix is in the reason"
	}
	return "the vault is still locked (" + why + "). A person, once: secret-unlock --setup"
}

// ── hw secret run ───────────────────────────────────────────────────────────

const hsRunUsage = "usage: hw secret run <item>[.<field>] --as VAR [--item <item> --as VAR …] -- <cmd…>"

func hsVarName(v string) bool {
	if v == "" {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		letter := c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func hsRefusedVar(v string) bool {
	switch v {
	case "PATH", "HOME", "IFS", "ENV", "BASH_ENV", "SHELLOPTS", "BASHOPTS", "PS4":
		return true
	}
	return strings.HasPrefix(v, "BW_") || strings.HasPrefix(v, "LD_") || strings.HasPrefix(v, "DYLD_")
}

func (w *hsWorld) cmdRun(args []string) int {
	pending := ""
	var specs, vars, values []string
	for len(args) > 0 {
		a := args[0]
		if a == "--" {
			args = args[1:]
			break
		}
		switch {
		case a == "--item":
			if len(args) < 2 {
				w.die(hsRunUsage)
			}
			if pending != "" {
				w.die("the item \"" + pending + "\" has no --as")
			}
			pending = args[1]
			args = args[2:]
		case a == "--as":
			if len(args) < 2 {
				w.die(hsRunUsage)
			}
			if pending == "" {
				w.die("--as " + args[1] + " has no item before it")
			}
			specs, vars, pending = append(specs, pending), append(vars, args[1]), ""
			args = args[2:]
		case strings.HasPrefix(a, "-"):
			w.die("unknown option: " + a)
		default:
			if pending != "" || len(specs) != 0 {
				w.die("unexpected argument \"" + a + "\": a second item is --item <item> --as VAR")
			}
			pending = a
			args = args[1:]
		}
	}
	if pending != "" {
		w.die("the item \"" + pending + "\" has no --as")
	}
	if len(specs) < 1 || len(args) < 1 {
		w.die(hsRunUsage)
	}
	for i, spec := range specs {
		v := vars[i]
		if !hsValidSpec(spec) {
			w.die("not an item name: " + spec)
		}
		if !hsVarName(v) {
			w.die("--as " + v + " is not an environment variable name")
		}
		if hsRefusedVar(v) { // # MUTATION-ANCHOR: 1009-G05
			w.die("--as " + v + " is refused: a secret may not replace that variable")
		}
		for _, p := range vars[:i] {
			if p == v {
				w.die("--as " + v + " is used twice")
			}
		}
	}
	// An item the task was GIVEN resolves in the channel (the Keychain) first, and needs no vault.
	given := make([]string, len(specs))
	inChannel := w.getenv("HW_PROJECT") != "" && w.getenv("HW_TASK") != ""
	var bw string
	for i, spec := range specs {
		if v, ok := w.chanGet(spec); ok {
			given[i] = v
		} else if bw == "" {
			bw = w.needBw()
			if !w.sessionOrAuto(bw) { // # MUTATION-ANCHOR: 1009-G09
				w.die(w.stillLocked() + "; report this blocked")
			}
		}
	}
	lane := w.lookupLane()
	for i, spec := range specs {
		if given[i] != "" {
			values = append(values, given[i])
			continue
		}
		res, rc := w.resolve(bw, spec, lane)
		switch rc {
		case 0:
		case 3:
			w.die("AMBIGUOUS: " + hsAmbiguous(res.in, res.name, false))
		default:
			if inChannel {
				w.die("absent: " + spec + " (not in the channel, not in Bitwarden)")
			}
			w.die(spec + " is not in the Bitwarden folder " + hsNames(res.fs))
		}
		v := w.fieldValue(bw, res.id, res.field)
		if v == "" { // # MUTATION-ANCHOR: 1009-G10
			w.die(res.name + "." + res.field + " is absent or empty")
		}
		values = append(values, v) // # MUTATION-ANCHOR: 1009-G04
	}
	// The child gets the values and NOT the vault: every BW_* goes first.
	env := envWithout(w.env, func(n string) bool { return strings.HasPrefix(n, "BW_") }) // # MUTATION-ANCHOR: 1009-G03
	for i, v := range vars {
		env = envSet(env, v, values[i])
	}
	rc, why := w.execChild(args, env)
	if why != "" { // it returns only when it could not exec
		fmt.Fprintf(w.err, "hw secret: exec: %s: %s\n", args[0], why)
	}
	return rc
}

// ── hw secret put, the way in ───────────────────────────────────────────────

const hsPutUsage = "usage: <command that prints the value> | hw secret put <item>[.<field>] [--replace]   (a pipe on stdin, or a hidden prompt in a terminal; never argv)"

// hsStdinPipe is `[ -p /dev/stdin ]`: a FIFO or a socket, never a regular file and never /dev/null's char device.
func (w *hsWorld) hsStdinPipe() bool {
	f, ok := w.in.(*os.File)
	if !ok {
		return true
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeNamedPipe != 0 || fi.Mode()&os.ModeSocket != 0
}

// bwStdin is `printf '%s' "$enc" | bw …`, with stderr dropped, as the bash's writes are.
func (w *hsWorld) bwStdin(bw, input string, env []string, args ...string) int {
	_, _, rc := w.bwMust(bw, env, strings.NewReader(input), args...)
	return rc
}

func hsItemJSON(s string) map[string]any {
	var o map[string]any
	if json.Unmarshal([]byte(s), &o) != nil {
		return nil
	}
	return o
}

func hsLoginOf(o map[string]any) (map[string]any, bool) {
	l, ok := o["login"]
	if !ok || l == nil {
		return nil, false
	}
	m, ok := l.(map[string]any)
	return m, ok
}

func hsHasField(o map[string]any, field string) bool {
	fs, _ := o["fields"].([]any)
	for _, f := range fs {
		if m, ok := f.(map[string]any); ok {
			if n, _ := m["name"].(string); n == field {
				return true
			}
		}
	}
	return false
}

// pipedValue is the value a pipe on stdin carries, one trailing newline stripped; the caller refuses an empty one. Anything but
// a pipe (a file, /dev/null, a terminal) is refused: put and leave take a value only from <command> | <cmd>.
func (w *hsWorld) pipedValue(cmd string) string {
	if !w.hsStdinPipe() { // # MUTATION-ANCHOR: 1009-G11
		w.die("stdin is not a pipe: the value comes from <command> | " + cmd)
	}
	b, _ := io.ReadAll(w.in)
	return strings.TrimSuffix(string(b), "\n") // # MUTATION-ANCHOR: 1009-G12
}

func (w *hsWorld) cmdPut(args []string) int {
	started := w.now()
	spec, replace := "", false
	for _, a := range args {
		switch {
		case a == "--replace":
			replace = true
		case strings.HasPrefix(a, "-"):
			w.die("unknown option (put takes only --replace; a value is never an argument: pipe it on stdin)")
		case spec != "":
			w.die("a second argument: a value never travels in argv, pipe it on stdin (put takes the item and --replace)")
		default:
			spec = a
		}
	}
	if spec == "" {
		w.die(hsPutUsage)
	}
	if !hsValidSpec(spec) {
		w.die("not an item name: " + spec)
	}
	// Pin the request before reading stdin or touching the vault. A new ask
	// can reuse the spec while the person or vault is still working.
	lane := w.lookupLane()
	var entry chanidx.Entry
	var found bool
	var indexErr error
	if lanes.ReWord.MatchString(lane) {
		var es []chanidx.Entry
		es, indexErr = chanidx.Read(w.secretDir(), lane, chanidx.BrainerTask)
		entry, found = chanidx.Find(es, spec)
	}
	asked, _ := time.Parse(time.RFC3339Nano, entry.At)
	pending := found && entry.Dir == chanidx.DirToAgent && entry.State == chanidx.StateAsked &&
		entry.Notice == "" && !asked.After(started)

	var value string
	if f, ok := w.in.(*os.File); ok && proc.IsTerminal(f) {
		// a person in their own terminal: a hidden prompt, so no command carrying the key has to be copied
		fmt.Fprint(w.err, "paste the value for "+spec+" (hidden), then Enter: ")
		value = w.readLine(true)
		fmt.Fprintln(w.err)
	} else {
		value = w.pipedValue("hw secret put " + spec)
	}
	if value == "" { // # MUTATION-ANCHOR: 1009-G13
		w.die("stdin was empty: nothing was stored (did the command before the pipe fail?)")
	}
	bw := w.needBw()
	if !w.sessionOrAuto(bw) {
		w.die(w.stillLocked() + "; report this blocked")
	}
	dest := w.getenv("HW_PROJECT")
	if pending {
		dest = lane // the value goes where the lane that asked looks first
	}
	rc := w.putValue(bw, dest, spec, value, replace, nil)
	if rc == 0 && pending {
		if _, indexErr = chanidx.Read(w.secretDir(), lane, chanidx.BrainerTask); indexErr == nil {
			indexErr = chanidx.Edit(w.secretDir(), lane, chanidx.BrainerTask, func(es []chanidx.Entry) ([]chanidx.Entry, bool) {
				for i := range es {
					if es[i] == entry {
						es[i].State = chanidx.StateGiven // the caller already knows; no notice to send
						return es, true
					}
				}
				return es, false
			})
		}
	}
	if rc == 0 && indexErr != nil {
		fmt.Fprintln(w.err, "hw secret: value stored, but could not close the vault request:", indexErr)
	}
	return rc
}

// putValue is the store half of put, shared with `hw secret save`: the value is already in hand and travels only to bw's stdin.
// An existing value is overwritten with replace, or when confirm (save's y/N) says yes; otherwise nothing is changed.
func (w *hsWorld) putValue(bw, lane, spec, value string, replace bool, confirm func() bool) int {
	rc := w.putValueLocked(bw, lane, spec, value, replace, confirm != nil)
	if rc == 2 && confirm != nil && confirm() {
		// Reread under the lock: somebody may have edited another field while we prompted.
		return w.putValueLocked(bw, lane, spec, value, true, true)
	}
	return rc
}

func (w *hsWorld) putValueLocked(bw, lane, spec, value string, replace, saving bool) int {
	// the copied command replaced the key on the clipboard: a command-shaped value is that mistake, never a secret
	if strings.Contains(value, "pbpaste") || strings.Contains(value, "hw secret") || strings.Contains(value, " | ") { // # MUTATION-ANCHOR: 1009-G17
		w.die("that looks like a command, not a secret: copy the secret itself. Nothing was stored")
	}
	defer w.hold()() // bw edit replaces the whole item, not just this field
	// a new item goes to `agents/<lane>`, which put creates when it is missing; with no lane, to `agents`
	fs := w.folders(bw, lane)
	if len(fs) == 0 {
		w.die("there is no Bitwarden folder " + hsAgentsFolder + ": a person creates it once in the vault")
	}
	id, name, field := "", spec, "password"
	res, rc := w.resolve(bw, spec, lane)
	switch rc {
	case 0:
		id, name, field = res.id, res.name, res.field
	case 3:
		w.die("AMBIGUOUS: " + hsAmbiguous(res.in, res.name, false))
	default:
		// no such item: a dotted spec names <item>.<field>, a plain one the password
		if i := strings.LastIndex(spec, "."); i >= 0 {
			name, field = spec[:i], spec[i+1:]
			if name == "" || field == "" {
				w.die("not an item name: " + spec)
			}
		}
		id, rc, res.in, _ = w.itemID(bw, name, lane)
		if rc == 3 {
			w.die("AMBIGUOUS: " + hsAmbiguous(res.in, name, false))
		}
	}
	switch field {
	case "username", "notes", "uri", "totp":
		w.die(field + " is a built-in field, not a secret: put stores the password or a custom hidden field")
	}
	verb, have := "stored", false
	obj := map[string]any(nil)
	if id != "" {
		if saving && slices.Contains(res.in, hsAgentsFolder) {
			w.die(name + " already resolves from the shared agents folder: move it to this lane before giving a lane value")
		}
		if out, c := w.bw(bw, w.env, "get", "item", id); c == 0 {
			obj = hsItemJSON(out)
		}
		// the edit sends the whole item back: without it, a write would wipe the rest
		if obj == nil { // # MUTATION-ANCHOR: 1009-G15
			w.die("bw could not read " + name + ", so nothing was changed (is the vault still unlocked? hw secret status)")
		}
		if field == "password" {
			login, ok := hsLoginOf(obj)
			if !ok {
				w.die(name + " is not a login item: put cannot give it a password")
			}
			if p, _ := login["password"].(string); p != "" {
				have = true
			}
		} else {
			have = hsHasField(obj, field)
		}
		if have {
			if !replace { // # MUTATION-ANCHOR: 1009-G14
				if saving {
					return 2 // the caller prompts after releasing the lock
				}
				w.die(spec + " already exists: nothing was changed (--replace overwrites it)")
			}
			verb = "replaced"
		}
	}
	var out map[string]any
	if id == "" {
		folder := fs[0].id
		if lane != "" && fs[0].name == hsAgentsFolder {
			folder = w.createLaneFolder(bw, lane, "so nothing was stored")
		}
		out = map[string]any{
			"organizationId": nil, "collectionIds": nil, "folderId": folder, "type": 1,
			"name": name, "notes": nil, "favorite": false, "reprompt": 0,
			"login":  map[string]any{"uris": []any{}, "username": nil, "password": nil, "totp": nil},
			"fields": []any{},
		}
	} else {
		out = obj
		if out == nil {
			out = map[string]any{}
		}
	}
	if field == "password" {
		login, _ := hsLoginOf(out)
		if login == nil {
			login = map[string]any{}
			out["login"] = login
		}
		login["password"] = value
	} else {
		var fields []any
		if fs, ok := out["fields"].([]any); ok {
			for _, f := range fs {
				if m, ok := f.(map[string]any); ok {
					if n, _ := m["name"].(string); n == field {
						continue
					}
				}
				fields = append(fields, f)
			}
		}
		out["fields"] = append(fields, map[string]any{"name": field, "value": value, "type": 1})
	}
	js, err := json.Marshal(out)
	if err != nil {
		w.die("bw refused the write, so nothing was changed (is the vault still unlocked? hw secret status)")
	}
	enc := base64.StdEncoding.EncodeToString(js)
	rc = -1
	if id != "" {
		rc = w.bwStdin(bw, enc, w.env, "edit", "item", id)
	} else {
		rc = w.bwStdin(bw, enc, w.env, "create", "item")
	}
	if rc != 0 { // # MUTATION-ANCHOR: 1009-G16
		w.die("bw refused the write, so nothing was changed (is the vault still unlocked? hw secret status)")
	}
	fmt.Fprintf(w.out, "%s %s\n", verb, spec)
	return 0
}

const hsSaveUsage = "usage: hw secret save <lane>/<item>[.<field>] [--notice=<request_id>]   (a person's verb: Give on a brainer's cockpit request)"

func (w *hsWorld) cmdSave(args []string) int {
	noticeOnly := len(args) == 2 && strings.HasPrefix(args[1], "--notice=") && args[1] != "--notice="
	if len(args) != 1 && !noticeOnly {
		w.die(hsSaveUsage)
	}
	lane, spec, _ := strings.Cut(args[0], "/")
	if !lanes.ReWord.MatchString(lane) || !hsChanName.MatchString(spec) {
		w.die(hsSaveUsage)
	}
	entry, ok := chanidx.Find(w.chanLoad(lane, chanidx.BrainerTask), spec)
	if noticeOnly && ok && entry.RequestID == "" {
		w.die("the vault request has no ID; refresh the cockpit")
	}
	if noticeOnly && ok && "--notice="+entry.RequestID != args[1] {
		w.die("the vault request was replaced; refresh the cockpit")
	}
	if noticeOnly && (!ok || entry.Dir != chanidx.DirToAgent || entry.Notice != "pending" ||
		(entry.State != chanidx.StateGiven && entry.State != chanidx.StateDeclined)) {
		w.die("no pending notice for " + args[0] + "; refresh the cockpit")
	}
	if !ok || entry.Dir != chanidx.DirToAgent || (entry.State != chanidx.StateAsked && entry.Notice == "") {
		w.die("no pending vault request for " + args[0])
	}
	paused := true // Escape closes immediately without answering; an outcome stays readable until Enter.
	w.env = envSet(w.env, "HW_PROJECT", lane)
	defer func() {
		if paused {
			w.pause()
		}
	}()
	typed := func(prompt string, echo bool) string {
		v, ok, esc := w.ask(prompt, false, echo)
		if !ok {
			w.die("no terminal: a value is typed by a person at a terminal, never piped")
		}
		if esc {
			paused = false
			panic(hsExit{w.cancelled()})
		}
		return v
	}
	previous := entry
	record := func(notice string) bool {
		entry.Notice = notice
		updated := false
		if err := chanidx.Update(w.secretDir(), lane, chanidx.BrainerTask, func(es []chanidx.Entry) ([]chanidx.Entry, bool) {
			for i := range es {
				if es[i] == previous {
					es[i], updated = entry, true
					return es, true
				}
			}
			return es, false // a new ask replaced the answer while Give was open
		}); err != nil {
			w.die("could not record the vault answer: " + err.Error())
		}
		previous = entry
		return updated
	}
	if entry.State == chanidx.StateAsked {
		bw := w.needBw()
		if !w.sessionOrAuto(bw) {
			w.die(w.stillLocked())
		}
		value := typed("Value for "+spec+" (hidden; empty declines), then Enter: ", false)
		if value != "" {
			fmt.Fprintln(w.out, "Saving to the vault…")
		}
		entry.State = chanidx.StateDeclined
		if value != "" && w.putValue(bw, w.getenv("HW_PROJECT"), spec, value, false, func() bool {
			return strings.EqualFold(strings.TrimSpace(typed(spec+" already exists. Replace it? [y/N] ", true)), "y")
		}) == 0 {
			entry.State = chanidx.StateGiven
		}
		// Keep the request's timestamp: the cockpit uses it to attach the sheet's outcome to this row.
		if !record("pending") {
			w.die("a new vault request replaced this one; use Give again")
		}
	}
	answer := "Key saved. No need to type it again."
	msg := spec + " is ready: HW_PROJECT=" + lane + " hw secret run " + spec + " --as … -- <cmd>"
	if entry.State == chanidx.StateDeclined {
		answer = "Decline recorded."
		msg = spec + " was declined"
		if !noticeOnly {
			fmt.Fprintln(w.out, msg)
		}
	}
	const check = "Delivery is uncertain. Check the brainer; do not resend."
	if entry.Notice == "uncertain" {
		w.die(answer + " " + check)
	}
	pane, failure := w.vaultPane(lane, entry.Route)
	if failure == "" && noticeOnly {
		// The lookup can block, so it neither holds the index nor comes after the claim: a request that changed meanwhile is refused here,
		// and a retry killed while it sends stays uncertain.
		if !record("uncertain") {
			paused = false
			w.die("the vault request was replaced or its notice changed; refresh the cockpit")
		}
		if entry.State == chanidx.StateDeclined {
			fmt.Fprintln(w.out, msg)
			if entry.At != "" { // the send can wait: a brainer that has asked again meanwhile must see which request this answers
				msg += " (the one asked at " + entry.At + ")"
			}
		}
	}
	uncertain := false
	if failure == "" {
		failure, uncertain = w.sendVault(entry.Route, pane, msg)
	}
	if uncertain {
		record("uncertain")
		w.die(answer + " " + failure + " " + check)
	}
	if failure != "" {
		record("pending")
		w.die(answer + " " + failure + " Use Retry notice once the problem is resolved.")
	}
	record("")
	paused = false // a successful Give closes after the paste (and y, if replacing).
	return 0
}

// vaultPane is the lane's one live brainer on route, or why there is none.
func (w *hsWorld) vaultPane(lane, route string) (pane, failure string) {
	switch route {
	case mux.HC:
		root := w.getenv("HW_BRAIN_ROOT")
		if root == "" {
			return "", "Cannot locate the brainer: HW_BRAIN_ROOT is unset."
		}
		hits, listed := invokers.LaneBrainers(func(args ...string) (string, bool) {
			return hcOut(5*time.Second, args...)
		}, filepath.Join(root, lane), "")
		if !listed {
			return "", "Could not list live hc brainers."
		}
		if len(hits) != 1 {
			return "", fmt.Sprintf("Expected one live hc brainer for %s; found %d.", lane, len(hits))
		}
		pane = hits[0]
	case mux.Herdr:
		pane = w.brainerPane(lane)
	default:
		return "", "The request has no supported notice route."
	}
	if pane == "" {
		return "", "Could not identify a single live brainer for " + lane + "."
	}
	return pane, ""
}

func (w *hsWorld) sendVault(route, pane, msg string) (failure string, uncertain bool) {
	found, err := w.sendReport([]string{route, pane, "-", "-"}, msg, io.Discard)
	if !found {
		return "channel-send not found.", false
	}
	if err == nil {
		return "", false
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		delivered, uncertain := mux.DeliveredRC(route, exit.ExitCode())
		if delivered {
			return "", false
		}
		return fmt.Sprintf("channel-send failed (exit %d).", exit.ExitCode()), uncertain || exit.ExitCode() < 0
	}
	return "Could not start channel-send.", false
}

// pause holds the sheet open until Enter (or Esc), where there is a terminal; elsewhere it does nothing.
func (w *hsWorld) pause() { w.ask("Enter to close: ", false, true) }

// createLaneFolder makes the folder `agents/<lane>` the caller found missing (`bw create folder`, the name base64-encoded on bw's
// stdin) and returns its id. Only a lane name is ever made into a folder name; why finishes the refusal when bw will not.
func (w *hsWorld) createLaneFolder(bw, lane, why string) string {
	if !lanes.ReWord.MatchString(lane) {
		w.die("not a lane name: " + lane)
	}
	name := hsAgentsFolder + "/" + lane
	js, _ := json.Marshal(map[string]any{"name": name})
	if w.bwStdin(bw, base64.StdEncoding.EncodeToString(js), w.env, "create", "folder") != 0 {
		w.die("bw could not create the Bitwarden folder " + name + ", " + why + " (is the vault still unlocked? hw secret status)")
	}
	out, _ := w.bw(bw, w.env, "list", "folders", "--search", name)
	id := hsFirstID(out, name)
	if id == "" {
		w.die("the Bitwarden folder " + name + " is not there after bw created it, " + why)
	}
	return id
}

// hsSubfolders are the folders of the listing named `agents/<something>`.
func hsSubfolders(out string) []hsFolder {
	var l []struct{ ID, Name string }
	json.Unmarshal([]byte(out), &l)
	var fs []hsFolder
	for _, f := range l {
		if strings.HasPrefix(f.Name, hsAgentsFolder+"/") && f.ID != "" {
			fs = append(fs, hsFolder{f.Name, f.ID})
		}
	}
	return fs
}

// ── hw secret move <item> <lane> ────────────────────────────────────────────

const hsMoveUsage = "usage: hw secret move <item> <lane>   (re-files an item of `agents` into `agents/<lane>`, the same item; the lane is one of projects.json)"

// cmdMove re-files an item of `agents` into `agents/<lane>`: the same item (same id) with its folderId changed, which is how
// Bitwarden moves an item. The item travels bw get → here → bw edit, in memory: its JSON is never printed or written to a file.
// One line on stdout: moved, already there, absent or AMBIGUOUS.
func (w *hsWorld) cmdMove(args []string) int {
	if len(args) != 2 {
		w.die(hsMoveUsage)
	}
	spec, lane := args[0], args[1]
	if !hsValidSpec(spec) {
		w.die("not an item name: " + spec)
	}
	t, errs := lanes.LoadTable(brainRoot(w.getenv)+"/projects.json", w.getenv("HOME"))
	if t == nil {
		w.die("the lane table did not load, so no lane is known: " + strings.Join(errs, "; "))
	}
	if !t.Known(lane) {
		w.die(lane + " is not a lane in projects.json: nothing was moved")
	}
	bw := w.needBw()
	if !w.sessionOrAuto(bw) {
		w.die(w.stillLocked() + "; report this blocked")
	}
	defer w.hold()()
	listing, _ := w.bw(bw, w.env, "list", "folders", "--search", hsAgentsFolder)
	fs := hsFoldersOf(listing, lane)
	if len(fs) == 0 || fs[len(fs)-1].name != hsAgentsFolder {
		w.die("there is no Bitwarden folder " + hsAgentsFolder + ": a person creates it once in the vault")
	}
	target := hsAgentsFolder + "/" + lane
	id, rc, in, _ := w.itemIn(bw, spec, fs)
	switch rc {
	case 3:
		fmt.Fprintf(w.out, "AMBIGUOUS: %s\n", hsAmbiguous(in, spec, false))
		return 1
	case 1:
		for _, f := range hsSubfolders(listing) { // an item of another lane's folder is that lane's: never moved from here
			if f.name == target {
				continue
			}
			items, _ := w.bw(bw, w.env, "list", "items", "--folderid", f.id, "--search", spec)
			if hsIDs(items, spec) != "" {
				w.die(spec + " is in " + f.name + ", another lane's folder: move takes an item only out of " + hsAgentsFolder)
			}
		}
		fmt.Fprintf(w.out, "absent: %s is not in the Bitwarden folder %s\n", spec, hsNames(fs))
		return 1
	}
	if in[0] == target {
		fmt.Fprintf(w.out, "already there: %s is in %s\n", spec, target)
		return 0
	}
	folder := fs[0].id // `agents/<lane>` when it exists, else it is made now
	if fs[0].name != target {
		folder = w.createLaneFolder(bw, lane, "so nothing was moved")
	}
	var obj map[string]any
	if out, c := w.bw(bw, w.env, "get", "item", id); c == 0 {
		obj = hsItemJSON(out)
	}
	if obj == nil { // the edit sends the whole item back: without it, the move would wipe the rest
		w.die("bw could not read " + spec + ", so nothing was moved (is the vault still unlocked? hw secret status)")
	}
	obj["folderId"] = folder
	js, err := json.Marshal(obj)
	if err != nil || w.bwStdin(bw, base64.StdEncoding.EncodeToString(js), w.env, "edit", "item", id) != 0 {
		w.die("bw refused the write, so nothing was moved (is the vault still unlocked? hw secret status)")
	}
	fmt.Fprintf(w.out, "moved %s to %s\n", spec, target)
	return 0
}

// ── hw secret trash <item> ──────────────────────────────────────────────────

const hsTrashUsage = "usage: hw secret trash <item>   (sends an item of `agents` or `agents/<lane>` to the Bitwarden trash: restorable for 30 days)"

// cmdTrash sends one item to the Bitwarden trash with `bw delete item <id>` (never --permanent). The item is found by exact
// name in the selected lane and shared folders; with no lane, in all agents folders. It never prints a value.
func (w *hsWorld) cmdTrash(args []string) int {
	if len(args) != 1 {
		w.die(hsTrashUsage)
	}
	spec := args[0]
	if !hsValidSpec(spec) {
		w.die("not an item name: " + spec)
	}
	bw := w.needBw()
	if !w.sessionOrAuto(bw) {
		w.die(w.stillLocked() + "; report this blocked")
	}
	defer w.hold()()
	lane := w.lookupLane()
	listing, _ := w.bw(bw, w.env, "list", "folders", "--search", hsAgentsFolder)
	fs := hsFoldersOf(listing, lane)
	if len(fs) == 0 {
		w.die("there is no Bitwarden folder " + hsAgentsFolder + ": a person creates it once in the vault")
	}
	if lane == "" {
		fs = append(fs, hsSubfolders(listing)...)
	}
	id, rc, in, _ := w.itemIn(bw, spec, fs)
	switch rc {
	case 3:
		fmt.Fprintf(w.out, "AMBIGUOUS: %s\n", hsAmbiguous(in, spec, false))
		return 1
	case 1:
		fmt.Fprintf(w.out, "absent: %s is not in the Bitwarden folder %s\n", spec, hsNames(fs))
		return 1
	}
	if _, c := w.bw(bw, w.env, "delete", "item", id); c != 0 {
		w.die("bw refused the delete, so nothing was trashed (is the vault still unlocked? hw secret status)")
	}
	fmt.Fprintf(w.out, "trashed %s\n", spec)
	return 0
}

// ── the program ─────────────────────────────────────────────────────────────

func runHwSecret(args []string, w *hsWorld) (rc int) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(hsExit)
			if !ok {
				panic(r)
			}
			rc = e.rc
		}
	}()
	w.loud = w.err
	verb := ""
	if len(args) > 0 {
		verb = args[0]
		args = args[1:]
	}
	switch verb {
	case "put":
		return w.cmdPut(args)
	case "move":
		return w.cmdMove(args)
	case "trash":
		return w.cmdTrash(args)
	case "save":
		return w.cmdSave(args)
	case "run":
		return w.cmdRun(args)
	case "give":
		return w.cmdGive(args)
	case "leave":
		return w.cmdLeave(args)
	case "look":
		return w.cmdLook(args)
	case "read":
		return w.cmdRead(args)
	case "check":
		return w.cmdCheck(args)
	case "status":
		return w.cmdStatus()
	case "ensure":
		return w.cmdEnsure()
	case "unlock":
		return w.cmdUnlock(args)
	case "", "-h", "--help", "help":
		fmt.Fprint(w.out, "usage: hw secret run <item>[.<field>] --as VAR [--item … --as …] -- <cmd…>\n       <cmd that prints a value> | hw secret put <item>[.<field>] [--replace]\n       hw secret check <item>[.<field>]…\n       hw secret trash <item>\n       hw secret status | ensure\n       secret-unlock [--hours N | --lock]   (a person, in a terminal, once a day)\n\nIn a lane, check, run and trash look in agents/<lane> then agents; HW_PROJECT wins, otherwise the brainer's directory selects the lane.\n")
		return 0
	}
	w.die("unknown verb: " + verb + " (run, put, trash, check, status, ensure)")
	return 1
}

// hwSecretMain is the hw-core entry: the real process, with the bash's `umask 077` (a file the child creates is 0600).
func hwSecretMain(args []string, stdout, stderr *os.File) int {
	hsUmask077()
	return runHwSecret(args, &hsWorld{
		out: stdout, err: stderr, in: os.Stdin, env: os.Environ(), now: time.Now,
		execChild: hsExecProcess, tty: proc.IsTerminal(os.Stdin),
	})
}

// ── the alert: a person must learn the vault is going to lock ───────────────

const hsAlertWindow = 2 * 3600 // a session ending within this is reported even when the last --auto succeeded
const hsToolAlertWindow = 3600 // a tool failure (bw, node, the network) pages only once the session it could not renew has less than this left

func (w *hsWorld) alertFile(name string) string { return w.secretDir() + "/" + name }

func (w *hsWorld) alertLog(msg string) {
	os.MkdirAll(w.secretDir(), 0o700)
	if f, err := os.OpenFile(w.alertFile("vault-alerts.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "%s %s\n", w.now().Format(time.RFC3339), msg)
		f.Close()
	}
}

// vaultAlert runs after the LaunchAgent's --auto (never after ensure/check, which a dispatch drives). A failed last
// outcome, or a session ending within two hours, is ONE alert per episode: the state file names the kind being alerted,
// `hw status` prints it, and it is removed (and a log line says so) the first run that finds the vault healthy again.
func (w *hsWorld) vaultAlert(rc int) {
	left := w.sessionExp() - w.now().Unix()
	kind, detail := "", ""
	machine := w.autoKind == "machine"
	why, _ := w.statusReason()
	switch {
	case rc != 0 && !machine:
		kind, detail = "failed", "--auto failed: "+why
	case rc != 0: // a tool failure with no live session left to keep: nothing is usable until the machine is fixed
		kind, detail = "tool", "--auto failed and there is no live session: "+why
	case machine && left > 0 && left <= hsToolAlertWindow: // a tool failure, but the session carries on until it is nearly over
		kind, detail = "expiring", fmt.Sprintf("session ends in %d min and the renewal keeps failing: %s", left/60, why)
	case machine: // the live session still has over an hour: a retry on the next run, not a page
	case left > 0 && left <= hsAlertWindow:
		kind, detail = "expiring", fmt.Sprintf("session ends in %d min", left/60)
	}
	state, sent := w.alertFile("vault-alert-state"), w.alertFile("vault-alert-sent")
	prev, _ := os.ReadFile(state)
	if kind == "" && machine {
		return // a retry under a live session is not a healthy one: an open alert stays open, and nothing says "recovered"
	}
	if kind == "" {
		if len(prev) > 0 {
			os.Remove(state)
			os.Remove(sent)
			w.alertLog("recovered: the vault is unlocked with a healthy session")
		}
		return
	}
	if got, _ := os.ReadFile(sent); string(got) == kind {
		return // this episode was already reported
	}
	if strings.HasPrefix(string(prev), kind+" ") {
		w.alertLog("retrying the report of the open " + kind + " alert") // the last send never landed
	} else {
		line := kind + " " + w.now().Format("2006-01-02 15:04:05") + " — " + detail
		os.MkdirAll(w.secretDir(), 0o700)
		os.WriteFile(state, []byte(line+"\n"), 0o600)
		os.Remove(sent)
		w.alertLog("ALERT " + detail)
	}
	lane := w.getenv("HW_VAULT_ALERT_TO")
	if lane == "" { // the lane that works on foreman; "setup" when no table or no lane says so
		t, _ := lanes.LoadTable(w.getenv("HW_BRAIN_ROOT")+"/projects.json", w.getenv("HOME"))
		lane = t.SelfLane()
	}
	pane := w.brainerPane(lane)
	if pane == "" {
		w.alertLog("send skipped: no single herdr pane labelled brain in the " + lane + " lane directory")
		return
	}
	msg := "vault: " + detail + ". Log: " + w.alertFile("vault-alerts.log") + ". A person, once, in a terminal: secret-unlock (or secret-unlock --setup)."
	if machine { // the reason names the machine's fix; the master password was never judged wrong
		msg = "vault: " + detail + ". Log: " + w.alertFile("vault-alerts.log") + ". This is the machine's fix, not a person's: the master password was never judged wrong, so nobody retypes it."
	}
	found, err := w.sendReport([]string{"herdr", pane, "-", "-"}, msg, nil)
	if !found {
		w.alertLog("send skipped: no channel-send")
		return
	}
	if err != nil {
		w.alertLog("send to " + pane + " failed: " + err.Error()) // the log and the status line stay the record
		return
	}
	os.WriteFile(sent, []byte(kind), 0o600)
	w.alertLog("reported to " + pane)
}

// sendReport is the one call hw secret makes to channel-send, `channel-send --report <args…>` with stdin as the message source:
// a notice to a party that is waiting for it (the vault alert to the brainer, the wake of an executor holding a secret ask). It is
// never a re-task, so it must not meet the idle gate (setup/tests/35). found is false when there is no channel-send to run; err is
// the run's own (an *exec.ExitError carries channel-send's exit code). Its output goes to out, nil to /dev/null.
func (w *hsWorld) sendReport(args []string, stdin string, out io.Writer) (found bool, err error) {
	cs := w.getenv("HW_CHANNEL_SEND")
	if cs == "" {
		bin := w.getenv("HW_CORE_BIN_DIR") // the cockpit starts hw by absolute path, without this directory on PATH
		if bin == "" && w.getenv("HW_CORE_ROOT") != "" {
			bin = filepath.Join(w.getenv("HW_CORE_ROOT"), "bin")
		}
		if filepath.IsAbs(bin) {
			cs = hsLookPath(filepath.Join(bin, "channel-send"), w.env)
		}
		if cs == "" {
			cs = hsLookPath("channel-send", w.env)
		}
	}
	if cs == "" {
		return false, nil
	}
	_, c, cancel := proc.BoundedCmd(150*time.Second, 0, cs, append([]string{"--report"}, args...)...) // channel-send's own wait for a busy pane is 90 s
	defer cancel()
	c.Env = w.alertEnv()
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	c.Stdout, c.Stderr = out, out
	return true, c.Run()
}

// alertEnv is what herdr and channel-send get: no vault session (they never need it), and the herdr socket a LaunchAgent
// does not inherit (bin/herdr-rpc exits 3 without HERDR_SOCKET_PATH).
func (w *hsWorld) alertEnv() []string {
	env := w.noSession()
	if w.getenv("HERDR_SOCKET_PATH") == "" {
		env = envSet(env, "HERDR_SOCKET_PATH", w.getenv("HOME")+"/.config/herdr/herdr.sock")
	}
	return env
}

// brainerPane: the one herdr pane labelled brain whose cwd is the lane's brain directory, "" when none or many. Pane ids
// change with every relaunch, so it is resolved at send time with brainerVerdict, the predicate bin/brain launches by.
func (w *hsWorld) brainerPane(lane string) string {
	root := w.getenv("HW_BRAIN_ROOT")
	if root == "" { // the agent's plist sets it; a bare run has no brain to look in
		return ""
	}
	hp := hsLookPath("herdr", w.env)
	if hp == "" {
		return ""
	}
	c := exec.Command(hp, "pane", "list")
	c.Env = w.alertEnv()
	out, err := c.Output()
	if err != nil {
		return ""
	}
	v, ok := proc.BjParse(string(out))
	if !ok {
		return ""
	}
	list, _ := proc.BjGet(v, "result", "panes").([]any)
	var hits []string
	for _, e := range list {
		if p, isMap := e.(jsonval.Jmap); isMap {
			if id, isStr := p["pane_id"].(string); isStr && brainerVerdict(string(out), id, root+"/"+lane) == "ok" {
				hits = append(hits, id)
			}
		}
	}
	if len(hits) != 1 {
		return ""
	}
	return hits[0]
}
