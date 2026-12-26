package main

// The secure channel's way to the person: `<cmd> | hw secret leave <name> "<what>"` stores a value in the same hw-chan store
// `give` uses, and `hw secret look <project>/<task> <name>` shows it once on the terminal's ALTERNATE screen, so no copy lands in
// the scrollback. `c` copies it with pbcopy; a detached child holding only the value's SHA-256 clears the clipboard hsClipClearSecs
// later, and only if it still holds the value. UNESTABLISHED: whether Universal Clipboard or a clipboard manager keeps a copy.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/chanidx"

	"hwcore/internal/proc"
)

var hsClipClearSecs = 30 // a var only for the tests

const (
	hsLeaveUsage = "usage: <command that prints the value> | hw secret leave <name> \"<what>\"   (a pipe on stdin; never argv)"
	hsLookUsage  = "usage: hw secret look <project>/<task> <name>   (a person, in a terminal)"
	hsSmcup      = "\x1b[?1049h\x1b[2J\x1b[H" // enter the alternate screen, cleared
	hsRmcup      = "\x1b[?1049l"              // leave it: the terminal restores the screen it saved
)

func (w *hsWorld) cmdLeave(args []string) int {
	if len(args) != 2 || !hsChanName.MatchString(args[0]) {
		w.die(hsLeaveUsage)
	}
	name, what := args[0], args[1]
	proj, task := w.getenv("HW_PROJECT"), w.getenv("HW_TASK")
	if !hsChanName.MatchString(proj) || !hsChanName.MatchString(task) {
		w.die("hw secret leave is a task's own: HW_PROJECT and HW_TASK name which one")
	}
	value := w.pipedValue("hw secret leave " + name) // # MUTATION-ANCHOR: 1510-L01
	if value == "" {                                 // # MUTATION-ANCHOR: 1510-L02
		w.die("stdin was empty: nothing was left (did the command before the pipe fail?)")
	}
	py := w.chanHelper()
	if py == "" {
		w.die("the channel's store is the macOS Keychain, reached through python3: there is none here, or HW_BW_KEYCHAIN names a keychain file that does not exist")
	}
	if e, ok := chanidx.Find(w.chanLoad(proj, task), name); ok && e.Dir != chanidx.DirToPerson { // # MUTATION-ANCHOR: 1510-L03
		w.die(name + " is already a value of the person for this task's agent: leave it under another name")
	}
	acct := w.chanAccount(proj, task, name)
	if !w.chanStore(py, acct, value) {
		w.die("the Keychain refused the write, so nothing was left")
	}
	e := hsChanEntry{Name: name, Dir: chanidx.DirToPerson, Why: what, State: chanidx.StateLeft, At: w.now().Format(time.RFC3339)}
	if err := chanidx.Put(w.secretDir(), proj, task, e); err != nil {
		w.chanDelete(py, acct)
		w.die("could not write the index, so nothing was left: " + err.Error())
	}
	fmt.Fprintf(w.out, "left for the person: %s\n", name)
	return 0
}

// hsSafeText makes s inert on a terminal: a control or C1 character other than newline and tab is shown as \xNN, so a value
// cannot carry an escape sequence that leaves the alternate screen (and lands the rest in the scrollback) or moves the cursor.
func hsSafeText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r <= 0x9f) { // # MUTATION-ANCHOR: 1510-L04
			fmt.Fprintf(&b, "\\x%02x", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (w *hsWorld) lookTerminal() (io.ReadWriter, bool) {
	if w.lookIO != nil {
		return w.lookIO()
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil || !proc.IsTerminal(tty) {
		return nil, false
	}
	return tty, true
}

// rawKeys switches a real terminal to one key at a time with no echo and no signal keys (Ctrl-C is a key, so nothing kills
// the screen with the value still on it); the returned func puts it back.
func rawKeys(rw io.ReadWriter) func() {
	f, ok := rw.(*os.File)
	if !ok {
		return func() {}
	}
	stty := func(args ...string) []byte {
		c := exec.Command("stty", args...)
		c.Stdin = f
		o, _ := c.Output()
		return o
	}
	saved := strings.TrimSpace(string(stty("-g")))
	stty("-echo", "-icanon", "-isig")
	return func() {
		if saved != "" {
			stty(saved)
		}
	}
}

func (w *hsWorld) cmdLook(args []string) int {
	if len(args) != 2 {
		w.die(hsLookUsage)
	}
	parts := strings.Split(args[0], "/")
	name := args[1]
	if len(parts) != 2 || !hsChanName.MatchString(parts[0]) || !hsChanName.MatchString(parts[1]) || !hsChanName.MatchString(name) {
		w.die(hsLookUsage)
	}
	proj, task := parts[0], parts[1]
	e, ok := chanidx.Find(w.chanLoad(proj, task), name)
	if !ok || e.Dir != chanidx.DirToPerson { // # MUTATION-ANCHOR: 1510-L05
		w.die("nothing was left for you under " + name + " in " + args[0])
	}
	py := w.chanHelper()
	if py == "" {
		w.die("the channel's store is the macOS Keychain, reached through python3: there is none here")
	}
	value, ok := w.chanRead(py, w.chanAccount(proj, task, name))
	if !ok {
		w.die("the channel has no value for " + name)
	}
	rw, ok := w.lookTerminal()
	if !ok {
		w.die("no terminal: a value is looked at by a person on a terminal, never piped")
	}
	key := w.showOnce(rw, name, e.Why, value)
	if key == 0 { // # MUTATION-ANCHOR: 1510-L06
		w.die("the terminal went away before a key: " + name + " stays unseen")
	}
	copied := false
	if key == 'c' { // # MUTATION-ANCHOR: 1510-L07
		copied = w.copyAndClear(value)
	}
	e.State = chanidx.StateSeen // # MUTATION-ANCHOR: 1510-L08
	if err := chanidx.Put(w.secretDir(), proj, task, e); err != nil {
		w.note("seen, but the index could not be written: " + err.Error())
	}
	fmt.Fprintf(w.out, "seen %s\n", name)
	if copied {
		fmt.Fprintf(w.out, "copied; the clipboard is cleared in %d s if it still holds it\n", hsClipClearSecs)
	}
	return 0
}

// showOnce is the only place the value is written: between smcup and rmcup on the terminal, then one key; 0 when none came.
func (w *hsWorld) showOnce(rw io.ReadWriter, name, what, value string) byte {
	defer rawKeys(rw)()
	fmt.Fprint(rw, hsSmcup)       // # MUTATION-ANCHOR: 1510-L09
	defer fmt.Fprint(rw, hsRmcup) // # MUTATION-ANCHOR: 1510-L10
	text := hsSafeText(value)
	fmt.Fprintf(rw, "%s\n%s\n\n%s\n\n[c] copy (cleared after %d s)   any other key: done\n", hsSafeText(name), hsSafeText(what), text, hsClipClearSecs)
	k := make([]byte, 1)
	if n, _ := rw.Read(k); n == 1 {
		return k[0]
	}
	return 0
}

// copyAndClear puts the value on the clipboard (on pbcopy's stdin) and starts the detached child that empties it later.
func (w *hsWorld) copyAndClear(value string) bool {
	pb := hsLookPath("pbcopy", w.env)
	if pb == "" {
		w.note("no pbcopy: nothing was copied")
		return false
	}
	c := exec.Command(pb)
	c.Env = w.env
	c.Stdin = strings.NewReader(value)
	if c.Run() != nil {
		w.note("pbcopy failed: nothing was copied")
		return false
	}
	pp := hsLookPath("pbpaste", w.env)
	r, wr, err := os.Pipe() // the child owns the read end: the hash is in it before the child runs, whenever hw exits
	exe, xerr := selfExe()
	if pp == "" || err != nil || xerr != nil {
		w.note("the clipboard will NOT clear by itself: clear it yourself")
		return true
	}
	defer r.Close()
	sum := sha256.Sum256([]byte(value))
	wr.WriteString(hex.EncodeToString(sum[:]) + "\n")
	wr.Close()
	clr := exec.Command(exe, "--hw-clip-clear", fmt.Sprint(hsClipClearSecs), pb, pp)
	clr.Env = w.env
	clr.Stdin = r
	if csSpawn(clr) != nil {
		w.note("the clipboard will NOT clear by itself: clear it yourself")
	}
	return true
}

// clipClear is `--hw-clip-clear <seconds> <pbcopy> <pbpaste>`: it reads the SHA-256 of the copied value from its stdin (never
// argv), waits, and empties the clipboard only if it still holds that value.
func clipClear(args []string, stdin io.Reader) int {
	if len(args) != 3 {
		return 64
	}
	want, err := bufio.NewReader(stdin).ReadString('\n')
	secs, serr := strconv.Atoi(args[0])
	if err != nil || serr != nil {
		return 1
	}
	time.Sleep(time.Duration(secs) * time.Second)
	now, _ := exec.Command(args[2]).Output()
	if sum := sha256.Sum256(now); hex.EncodeToString(sum[:]) == strings.TrimSpace(want) { // # MUTATION-ANCHOR: 1510-L11
		exec.Command(args[1]).Run() // no stdin: empty
	}
	return 0
}
