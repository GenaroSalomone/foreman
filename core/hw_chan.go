package main

// The secure channel's local store: `hw secret give` (a person types a value for ONE task), `hw secret run` reading it
// before Bitwarden, and `hw done` / reap deleting it.
//
// The value lives in the login Keychain, service hw-chan, account <project>/<task>/<name>. It never travels in any process's
// argv: a small python3 helper (hsChanHelper, Security.framework through ctypes, since hw-core is CGO_ENABLED=0) receives it
// on STDIN to write and prints it on STDOUT to read. `security add-generic-password -w <value>` puts it in argv, and
// `security -i` shows the command it is executing in its process title (measured 2026-12-01, 18 ms of `ps` per write);
// `-w` as the last argument prompts instead, but no keychain path can follow it, so no throwaway keychain could test it.
// The helper reads and deletes too: an item it created trusts the helper, so `security find-generic-password -w` on it
// waits for an access prompt. No agent reads the Keychain: the global hook that refuses that is not involved.
//
// The index (~/.cache/hw/chan/<project>/<task>.json, 0600 in a 0700 dir) names what was given and never holds a value; it
// is the one list the deletion reads.

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hwcore/internal/chanidx"
)

const hsChanService = "hw-chan"

var hsChanName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// hsChanPython is the one interpreter that touches the channel's items: the Keychain pins each item's decrypt ACL to the
// interpreter that wrote it, so a python3 from another PATH (a venv, brew) could not read or rewrite them.
var hsChanPython = "/usr/bin/python3" // a var only for the tests, which put a logging shim or another interpreter in its place

// hsChanHelper is `python3 -I -c <it> write|read|delete <service> <account> [keychain file]`: the value is its stdin (write)
// or its stdout (read), never an argument. It exits 0 on success (delete: also when the item is already absent) and 1 on
// anything else, and prints nothing. The Keychain's own UI is off, so an item it may not read fails at once instead of
// raising a dialog that blocks an unattended run; delete finds the item without decrypting it, which any interpreter may.
const hsChanHelper = `
import ctypes, sys
try:
    S = ctypes.CDLL("/System/Library/Frameworks/Security.framework/Security")
    P, U, C = ctypes.c_void_p, ctypes.c_uint32, ctypes.c_char_p
    for n, a in (("SecKeychainOpen", [C, ctypes.POINTER(P)]),
                 ("SecKeychainAddGenericPassword", [P, U, C, U, C, U, C, ctypes.POINTER(P)]),
                 ("SecKeychainFindGenericPassword", [P, U, C, U, C, ctypes.POINTER(U), ctypes.POINTER(P), ctypes.POINTER(P)]),
                 ("SecKeychainItemModifyAttributesAndData", [P, P, U, C]),
                 ("SecKeychainItemDelete", [P]), ("SecKeychainItemFreeContent", [P, P]),
                 ("SecKeychainSetUserInteractionAllowed", [ctypes.c_ubyte])):
        f = getattr(S, n); f.argtypes = a; f.restype = ctypes.c_int32
    S.SecKeychainSetUserInteractionAllowed(0)
    op, svc, acct = sys.argv[1], sys.argv[2].encode(), sys.argv[3].encode()
    kc = P()
    if len(sys.argv) > 4 and S.SecKeychainOpen(sys.argv[4].encode(), ctypes.byref(kc)) != 0:
        sys.exit(1)
    def find():
        n, d, it = U(), P(), P()
        return S.SecKeychainFindGenericPassword(kc, len(svc), svc, len(acct), acct, ctypes.byref(n), ctypes.byref(d), ctypes.byref(it)), n, d, it
    if op == "write":
        v = sys.stdin.buffer.read()
        r = S.SecKeychainAddGenericPassword(kc, len(svc), svc, len(acct), acct, len(v), v, None)
        if r == -25299:
            r, n, d, it = find()
            if r == 0:
                S.SecKeychainItemFreeContent(None, d)
                r = S.SecKeychainItemModifyAttributesAndData(it, None, len(v), v)
        sys.exit(0 if r == 0 else 1)
    if op == "delete":
        it = P()
        r = S.SecKeychainFindGenericPassword(kc, len(svc), svc, len(acct), acct, None, None, ctypes.byref(it))
        sys.exit(0 if r == -25300 or (r == 0 and S.SecKeychainItemDelete(it) == 0) else 1)
    r, n, d, it = find()
    if r != 0:
        sys.exit(1)
    out = ctypes.string_at(d, n.value)
    S.SecKeychainItemFreeContent(None, d)
    sys.stdout.buffer.write(out)
    sys.exit(0)
except Exception:
    sys.exit(1)
`

// hsChanEntry is one line of the index: what was asked for or given, never the value (core/internal/chanidx).
type hsChanEntry = chanidx.Entry

func (w *hsWorld) chanIndex(proj, task string) string { return chanidx.Path(w.secretDir(), proj, task) }

func (w *hsWorld) chanLoad(proj, task string) []hsChanEntry {
	return chanidx.Load(w.secretDir(), proj, task)
}

func (w *hsWorld) chanSave(proj, task string, es []hsChanEntry) error {
	return chanidx.Save(w.secretDir(), proj, task, es)
}

// chanHelper is the interpreter that runs hsChanHelper (hsChanPython, never the one on PATH), "" where there is none (the
// channel is then empty) and where HW_BW_KEYCHAIN names a keychain FILE that does not exist: macOS answers that with a "Keychain Not Found - Reset To
// Defaults" dialog on the person's screen, so the Keychain is never reached with such a path.
func (w *hsWorld) chanHelper() string {
	if k := w.getenv("HW_BW_KEYCHAIN"); k != "" {
		if _, err := os.Stat(k); err != nil {
			return ""
		}
	}
	if _, err := os.Stat(hsChanPython); err != nil {
		return ""
	}
	return hsChanPython
}

func (w *hsWorld) chanAccount(proj, task, name string) string {
	return proj + "/" + task + "/" + name
}

// chanCall runs the helper for one item; stdin is the value to write, and it returns what the helper printed (the value, on read).
func (w *hsWorld) chanCall(py, op, acct string, stdin io.Reader) ([]byte, bool) {
	c := exec.Command(py, append([]string{"-I", "-c", hsChanHelper, op, hsChanService, acct}, w.keychainArg()...)...)
	c.Env = w.env
	c.Stdin = stdin // stderr is dropped
	o, err := c.Output()
	return o, err == nil
}

func (w *hsWorld) chanStore(py, acct, value string) bool {
	_, ok := w.chanCall(py, "write", acct, strings.NewReader(value))
	return ok
}

func (w *hsWorld) chanRead(py, acct string) (string, bool) {
	o, ok := w.chanCall(py, "read", acct, nil)
	return string(o), ok && len(o) > 0
}

func (w *hsWorld) chanDelete(py, acct string) bool {
	_, ok := w.chanCall(py, "delete", acct, nil)
	return ok
}

// chanGet is what `hw secret run` asks first: the value given for THIS task (HW_PROJECT/HW_TASK) under that name.
func (w *hsWorld) chanGet(spec string) (string, bool) {
	proj, task := w.getenv("HW_PROJECT"), w.getenv("HW_TASK")
	if proj == "" || task == "" || !hsChanName.MatchString(spec) {
		return "", false
	}
	py := w.chanHelper()
	if py == "" {
		return "", false
	}
	return w.chanRead(py, w.chanAccount(proj, task, spec))
}

// chanDrop deletes every Keychain item the task's index names and then the index; it returns the names it deleted and the
// names whose delete FAILED. A failed name stays in the index, so the item is never orphaned and the next close tries again.
func (w *hsWorld) chanDrop(proj, task string) (deleted, failed []string) {
	var kept []hsChanEntry
	if py := w.chanHelper(); py != "" {
		for _, e := range w.chanLoad(proj, task) {
			if !e.Stored() || !hsChanName.MatchString(e.Name) { // # MUTATION-ANCHOR: 1510-L12
				continue
			}
			if w.chanDelete(py, w.chanAccount(proj, task, e.Name)) {
				deleted = append(deleted, e.Name)
			} else {
				failed = append(failed, e.Name)
				kept = append(kept, e)
			}
		}
	}
	if len(kept) > 0 {
		w.chanSave(proj, task, kept)
		return
	}
	os.Remove(w.chanIndex(proj, task))
	os.Remove(filepath.Dir(w.chanIndex(proj, task))) // the project dir, once its last task is gone
	return
}

// chanUnseen is the names an agent left for the person that nobody has looked at.
func (w *hsWorld) chanUnseen(proj, task string) (names []string) {
	for _, e := range w.chanLoad(proj, task) {
		if e.State == chanidx.StateLeft { // # MUTATION-ANCHOR: 1510-L13
			names = append(names, e.Name)
		}
	}
	return
}

// reapChannel is what `hw done` and reap run for a task they close: the process environment is the world, and a task
// with nothing in the channel prints nothing. A delete that failed says FAILED and leaves its index, never "deleted".
func (a *app) reapChannel(proj, task string) {
	if !hsChanName.MatchString(proj) || !hsChanName.MatchString(task) {
		return
	}
	w := &hsWorld{env: os.Environ(), err: io.Discard, out: io.Discard}
	if unseen := w.chanUnseen(proj, task); len(unseen) > 0 {
		a.info("unseen for you: " + strings.Join(unseen, ", "))
	}
	deleted, failed := w.chanDrop(proj, task)
	if len(deleted) > 0 {
		a.info(fmt.Sprintf("channel: deleted %d (%s)", len(deleted), strings.Join(deleted, ", ")))
	}
	if len(failed) > 0 {
		a.warn(fmt.Sprintf("channel: FAILED to delete %d (%s): the Keychain item stays, and so does its index", len(failed), strings.Join(failed, ", ")))
	}
}

const hsGiveUsage = "usage: hw secret give <project>/<task> [<name>] [--why \"<text>\"] [--multiline]   (a person, typed with no echo in a terminal; no name: it is asked there first)"

// readTTY reads one line, or up to Ctrl-D when multiline, from the controlling terminal. The line discipline is switched to
// non-canonical so an Escape byte is seen at once (cancelled is true) instead of being echoed as ^[ until Enter; the echo is
// done here (a name shows, a value does not) and the tty mode is restored on every exit.
func readTTY(f *os.File, multiline, echo bool) (text string, cancelled bool) {
	save := exec.Command("stty", "-g")
	save.Stdin = f
	if saved, err := save.Output(); err == nil {
		defer func() {
			back := exec.Command("stty", strings.TrimSpace(string(saved)))
			back.Stdin = f
			back.Run()
		}()
		raw := exec.Command("stty", "-echo", "-icanon", "min", "1", "time", "0")
		raw.Stdin = f
		raw.Run()
	}
	var b []byte
	one := make([]byte, 1)
	for {
		n, err := f.Read(one)
		if n == 1 {
			switch c := one[0]; {
			case c == 0x1b:
				return "", true
			case c == '\n' && !multiline:
				return string(b), false
			case c == 0x04 && multiline:
				return strings.TrimSuffix(string(b), "\n"), false
			case c == 0x7f || c == 0x08:
				if len(b) > 0 && b[len(b)-1] != '\n' {
					b = b[:len(b)-1]
					if echo {
						f.WriteString("\b \b")
					}
				}
			default:
				b = append(b, c)
				if echo {
					f.Write(one)
				}
			}
		}
		if err != nil {
			break
		}
	}
	return strings.TrimSuffix(string(b), "\n"), false
}

// ask asks the person on the terminal: the seam, else /dev/tty, the echo off for a value and on for a NAME (give with no name:
// the cockpit's Give a value); ok is false where there is no terminal, cancelled where the person pressed Escape.
func (w *hsWorld) ask(prompt string, multi, echo bool) (v string, ok, cancelled bool) {
	if w.typeIn != nil {
		v, ok = w.typeIn(prompt, multi)
		return v, ok, false
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil || !isTerminal(tty) {
		return "", false, false
	}
	defer tty.Close()
	fmt.Fprint(tty, "\x1b[2mEsc to cancel · Enter to confirm\x1b[0m\r\n", prompt)
	v, cancelled = readTTY(tty, multi, echo)
	fmt.Fprintln(tty)
	return v, true, cancelled
}

// cancelled is the end of a give the person walked away from (Escape, or no name): quiet, non-zero, nothing stored.
func (w *hsWorld) cancelled() int {
	fmt.Fprintln(w.err, "cancelled, nothing stored")
	return 1
}

func (w *hsWorld) cmdGive(args []string) int {
	var target, name, why string
	multi := false
	for len(args) > 0 {
		a := args[0]
		args = args[1:]
		switch {
		case a == "--why":
			if len(args) < 1 {
				w.die(hsGiveUsage)
			}
			why, args = args[0], args[1:]
		case a == "--multiline":
			multi = true
		case strings.HasPrefix(a, "-"):
			w.die("unknown option: " + a)
		case target == "":
			target = a
		case name == "":
			name = a
		default:
			w.die(hsGiveUsage)
		}
	}
	if target == "" {
		w.die(hsGiveUsage)
	}
	parts := strings.Split(target, "/")
	if len(parts) != 2 || !hsChanName.MatchString(parts[0]) || !hsChanName.MatchString(parts[1]) {
		w.die("not <project>/<task>: " + target)
	}
	proj, task := parts[0], parts[1]
	if name == "" { // nothing asked for it: the person names the value, then types it
		typedName, ok, esc := w.ask("name of the value for "+target+" (a-z 0-9 . _ -, shown): ", false, true)
		if !ok {
			w.die("no terminal: a value is typed by a person at a terminal, never piped")
		}
		if name = strings.TrimSpace(typedName); esc || name == "" {
			return w.cancelled()
		}
	}
	if !hsChanName.MatchString(name) {
		w.die("not a name: " + name)
	}
	py := w.chanHelper()
	if py == "" {
		w.die("the channel's store is the macOS Keychain, reached through python3: there is none here, or HW_BW_KEYCHAIN names a keychain file that does not exist")
	}
	end := "Enter"
	if multi {
		end = "Ctrl-D"
	}
	value, ok, esc := w.ask(fmt.Sprintf("value of %s for %s (hidden; empty declines), then %s: ", name, target, end), multi, false)
	if !ok {
		w.die("no terminal: a value is typed by a person at a terminal, never piped")
	}
	if esc {
		return w.cancelled()
	}
	acct := w.chanAccount(proj, task, name)
	// what the task asked for under this name, if it did: its read flag, its reason and the hold to wake all carry over
	entry, _ := chanidx.Find(w.chanLoad(proj, task), name)
	entry.Name, entry.Dir, entry.State, entry.At = name, chanidx.DirToAgent, chanidx.StateGiven, w.now().Format(time.RFC3339)
	if why != "" {
		entry.Why = why
	}
	if value == "" {
		entry.State = chanidx.StateDeclined
		w.chanDelete(py, acct) // a declined name must not keep resolving to an older value
	} else if !w.chanStore(py, acct, value) {
		w.die("the Keychain refused the write, so nothing was stored")
	}
	if err := chanidx.Put(w.secretDir(), proj, task, entry); err != nil {
		w.chanDelete(py, acct)
		w.die("could not write the index, so nothing was stored: " + err.Error())
	}
	fmt.Fprintf(w.out, "%s %s\n", entry.State, name)
	if entry.PendingReply == "" {
		return 0
	}
	return w.wake(proj, task, entry)
}

// wake tells the executor that asked for entry.Name, through the hold it left: the same call the cockpit's Reply makes
// (`channel-send --report --reply-hold <hold> <route> <pane> - <text>`). The text is fixed and holds the name only: the
// person's input never reaches it. channel-send's exit code is ours; 5 (delivery unknown) is reported and never retried, and
// the hold stays on any other failure so a second `give` of the name delivers again.
func (w *hsWorld) wake(proj, task string, entry hsChanEntry) int {
	msg := entry.Name + " is ready: hw secret run " + entry.Name + " --as … -- <cmd>"
	if entry.State == chanidx.StateDeclined {
		msg = entry.Name + " was declined"
	}
	spent := func() { // the hold is used up or gone: the index stops naming it
		entry.Unhold()
		chanidx.Put(w.secretDir(), proj, task, entry)
	}
	if entry.LogicalID == "" { // the hold is shared across ask kinds: without its own id the wake could release another ask's
		w.note("stored, but the executor was NOT told: the index does not name the logical id of its hold")
		return 1
	}
	if _, err := os.Stat(entry.PendingReply); err != nil || entry.Pane == "" || (entry.Route != "herdr" && entry.Route != "hc") {
		w.note("stored, but the executor was not told: its hold is gone (it was answered another way, or the task moved on)")
		spent()
		return 0
	}
	found, err := w.sendReport([]string{"--reply-hold", entry.PendingReply, "--id", entry.LogicalID, entry.Route, entry.Pane, "-", msg}, "", w.err)
	if !found {
		w.note("stored, but the executor was not told: no channel-send on PATH")
		return 1
	}
	rc := 0
	if err != nil {
		rc = 1
		if x, ok := err.(*exec.ExitError); ok {
			rc = x.ExitCode()
		}
	}
	switch rc {
	case 0, 4:
		spent()
		fmt.Fprintln(w.out, "executor told")
	case 5:
		w.note("delivery UNKNOWN (channel-send exit 5): the executor may already have it; not retried")
		spent()
	default: // the hold stays in the index, so a second give delivers again
		w.note(fmt.Sprintf("stored, but the executor was NOT told (channel-send exit %d): give %s again to retry", rc, entry.Name))
	}
	return rc
}

const hsReadUsage = "usage: hw secret read <name>   (a value this task asked for with --read)"

// cmdRead prints the value of an item THIS task asked for with `ask-invoker --secret <name> --read`, and refuses every other.
// Reading is declared by the asker, never a default: an item given without that, or asked without it, is used by name only.
func (w *hsWorld) cmdRead(args []string) int {
	if len(args) != 1 || !hsChanName.MatchString(args[0]) {
		w.die(hsReadUsage)
	}
	name, proj, task := args[0], w.getenv("HW_PROJECT"), w.getenv("HW_TASK")
	if proj == "" || task == "" {
		w.die("hw secret read is a task's own: HW_PROJECT and HW_TASK name which one")
	}
	e, found := chanidx.Find(w.chanLoad(proj, task), name)
	switch {
	case !found:
		w.die("absent: " + name + " (not given to this task)")
	case e.State == chanidx.StateDeclined:
		w.die(name + " was declined")
	case !e.Read:
		w.die(name + " was asked without --read: use it by name with hw secret run")
	case e.State != chanidx.StateGiven:
		w.die(name + " is not given yet")
	}
	v, ok := w.chanGet(name)
	if !ok {
		w.die("absent: " + name + " (the channel has no value for it)")
	}
	fmt.Fprintln(w.out, v)
	return 0
}
