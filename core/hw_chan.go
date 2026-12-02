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
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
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

// hsChanEntry is one line of the index: what was asked for or given, never the value.
type hsChanEntry struct {
	Name  string `json:"name"`
	Why   string `json:"why"`
	State string `json:"state"` // "given" | "declined"
	At    string `json:"at"`
}

func (w *hsWorld) chanIndex(proj, task string) string {
	return w.secretDir() + "/chan/" + proj + "/" + task + ".json"
}

func (w *hsWorld) chanLoad(proj, task string) []hsChanEntry {
	var es []hsChanEntry
	if b, err := os.ReadFile(w.chanIndex(proj, task)); err == nil {
		json.Unmarshal(b, &es)
	}
	return es
}

func (w *hsWorld) chanSave(proj, task string, es []hsChanEntry) error {
	p := w.chanIndex(proj, task)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(es)
	return os.WriteFile(p, b, 0o600)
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
			if e.State != "given" || !hsChanName.MatchString(e.Name) {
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

// reapChannel is what `hw done` and reap run for a task they close: the process environment is the world, and a task
// with nothing in the channel prints nothing. A delete that failed says FAILED and leaves its index, never "deleted".
func (a *app) reapChannel(proj, task string) {
	if !hsChanName.MatchString(proj) || !hsChanName.MatchString(task) {
		return
	}
	deleted, failed := (&hsWorld{env: os.Environ(), err: io.Discard, out: io.Discard}).chanDrop(proj, task)
	if len(deleted) > 0 {
		a.info(fmt.Sprintf("channel: deleted %d (%s)", len(deleted), strings.Join(deleted, ", ")))
	}
	if len(failed) > 0 {
		a.warn(fmt.Sprintf("channel: FAILED to delete %d (%s): the Keychain item stays, and so does its index", len(failed), strings.Join(failed, ", ")))
	}
}

const hsGiveUsage = "usage: hw secret give <project>/<task> <name> [--why \"<text>\"] [--multiline]   (a person, typed with no echo in a terminal)"

// readTTY reads one line, or up to EOF when multiline, from the controlling terminal with the echo off.
func readTTY(f *os.File, multiline bool) string {
	off := exec.Command("stty", "-echo")
	off.Stdin = f
	if off.Run() == nil {
		defer func() {
			on := exec.Command("stty", "echo")
			on.Stdin = f
			on.Run()
		}()
	}
	var b []byte
	one := make([]byte, 1)
	for {
		n, err := f.Read(one)
		if n == 1 {
			if one[0] == '\n' && !multiline {
				break
			}
			b = append(b, one[0])
		}
		if err != nil {
			break
		}
	}
	return strings.TrimSuffix(string(b), "\n")
}

// typed asks for the value: the seam, else /dev/tty with the echo off; ok is false where there is no terminal.
func (w *hsWorld) typed(prompt string, multi bool) (string, bool) {
	if w.typeIn != nil {
		return w.typeIn(prompt, multi)
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil || !isTerminal(tty) {
		return "", false
	}
	defer tty.Close()
	fmt.Fprint(tty, prompt)
	v := readTTY(tty, multi)
	fmt.Fprintln(tty)
	return v, true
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
	if target == "" || name == "" {
		w.die(hsGiveUsage)
	}
	parts := strings.Split(target, "/")
	if len(parts) != 2 || !hsChanName.MatchString(parts[0]) || !hsChanName.MatchString(parts[1]) {
		w.die("not <project>/<task>: " + target)
	}
	proj, task := parts[0], parts[1]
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
	value, ok := w.typed(fmt.Sprintf("value of %s for %s (hidden; empty declines), then %s: ", name, target, end), multi)
	if !ok {
		w.die("no terminal: a value is typed by a person at a terminal, never piped")
	}
	acct := w.chanAccount(proj, task, name)
	entry := hsChanEntry{Name: name, Why: why, State: "given", At: w.now().Format(time.RFC3339)}
	if value == "" {
		entry.State = "declined"
		w.chanDelete(py, acct) // a declined name must not keep resolving to an older value
	} else if !w.chanStore(py, acct, value) {
		w.die("the Keychain refused the write, so nothing was stored")
	}
	es := w.chanLoad(proj, task)
	kept := es[:0]
	for _, e := range es {
		if e.Name != name {
			kept = append(kept, e)
		}
	}
	if err := w.chanSave(proj, task, append(kept, entry)); err != nil {
		w.chanDelete(py, acct)
		w.die("could not write the index, so nothing was stored: " + err.Error())
	}
	fmt.Fprintf(w.out, "%s %s\n", entry.State, name)
	return 0
}
