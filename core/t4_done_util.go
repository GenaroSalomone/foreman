package main

// The shell-shaped helpers `hw done` leans on (train T4): running a tool the way
// bash runs it, the clock bash reads (`date`, which the contract world fixes),
// the lane fields the T0 table loader does not keep, and the few jq programs
// lib/hw/done.sh pipes herdr's answers and the receipt through.

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	lanetab "hwcore/internal/lanes"
	"hwcore/internal/proc"
)

// doneTool runs a program with stderr discarded: its stdout and status.
func doneTool(dir string, env []string, name string, args ...string) (string, int) {
	r := proc.ExtRun(proc.ExtCall{Dir: dir, Env: env, Name: name, Args: args, Signal: true})
	return r.Out, r.RC
}

// doneLimited is doneTool ended at a limit, with status toolTimedOut.
func doneLimited(limit time.Duration, name string, args ...string) (string, int) {
	r := proc.ExtRun(proc.ExtCall{Name: name, Args: args, Signal: true, Timeout: limit})
	return r.Out, r.RC
}

// doneHasRef says whether the checkout holds the ref. why is set when git could not answer: show-ref says no with status 1 only,
// and a directory with no repository holds no ref.
func doneHasRef(dir, ref string) (has bool, why string) {
	_, rc := doneLimited(hcReadTimeout, "git", "-C", dir, "show-ref", "--verify", "--quiet", ref)
	if _, err := os.Lstat(dir + "/.git"); rc > 1 && (rc == proc.ToolTimedOut || !os.IsNotExist(err)) {
		return false, "git show-ref " + ref + " " + proc.WhyUnread(rc)
	}
	return rc == 0, ""
}

func doneCmd(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }

func doneLookPath(name string) (string, error) { return exec.LookPath(name) }

// doneCapture is `_capture <cmd>`: stdout and stderr in one stream (`$(… 2>&1)`), and the status.
func doneCapture(name string, args ...string) (string, int) {
	return doneCaptureLimited(0, name, args...)
}

func doneCaptureLimited(limit time.Duration, name string, args ...string) (string, int) {
	r := proc.ExtRun(proc.ExtCall{Name: name, Args: args, Merge: true, Signal: true, Timeout: limit})
	return bashSub(r.Out), r.RC
}

// doneGit is `git -C <dir> <args> 2>/dev/null`: stdout and status.
func doneGit(dir string, args ...string) (string, int) {
	return doneTool("", nil, "git", append([]string{"-C", dir}, args...)...)
}

// doneDate is `date <args>`: the clock bash asks (the contract world's `date` is fixed).
func doneDate(args ...string) (string, bool) {
	out, rc := doneTool("", nil, "date", args...)
	return bashSub(out), rc == 0
}

// doneNow is `$(date +%s)`.
func doneNow() int64 {
	if s, ok := doneDate("+%s"); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return n
		}
	}
	return time.Now().Unix()
}

// doneHeadTr is `printf '%s' "$x" | head -3 | tr '\n' ' '`: three lines, a newline kept after each but the last
// one printf left unterminated, each newline a blank.
func doneHeadTr(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		return strings.Join(lines[:n], " ") + " "
	}
	return strings.Join(lines, " ")
}

// doneAllDigits is `case $x in ""|*[!0-9]*) no ;; esac`.
func doneAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// doneAtoi is a digit string as `[ -gt ]` and `$(( ))` read it in decimal; anything else is 0.
func doneAtoi(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// doneDigits is `tr -dc '0-9'`.
func doneDigits(s string) string { return digitsOnly(s) }

// doneTrimSpace is sed's s/^[[:space:]]*//; s/[[:space:]]*$//.
func doneTrimSpace(s string) string { return strings.Trim(s, " \t\n\v\f\r") }

// doneBasename is `basename`: trailing slashes do not count.
func doneBasename(p string) string {
	q := strings.TrimRight(p, "/")
	if q == "" {
		if p == "" {
			return ""
		}
		return "/"
	}
	if i := strings.LastIndexByte(q, '/'); i >= 0 {
		return q[i+1:]
	}
	return q
}

// doneDirname is `dirname`.
func doneDirname(p string) string {
	q := strings.TrimRight(p, "/")
	if q == "" {
		if strings.HasPrefix(p, "/") {
			return "/"
		}
		return "."
	}
	i := strings.LastIndexByte(q, '/')
	if i < 0 {
		return "."
	}
	d := strings.TrimRight(q[:i], "/")
	if d == "" {
		return "/"
	}
	return d
}

// doneFirstKey is `sed -n "s/^key=//p" file | head -1`.
func doneFirstKey(path, key string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, key+"=") {
			return l[len(key)+1:]
		}
	}
	return ""
}

// doneReadTrim is `$(cat file)`.
func doneReadTrim(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return bashSub(string(b)), true
}

// ── the lane fields T0's loader does not keep ───────────────────────────────

type doneLaneExtra struct {
	operator string
	f        map[string]map[string]string // lane -> field -> the value lane_config_load emits
}

// doneLoadExtras reads, from the table already loaded and checked, the fields `hw done` asks lane_get for that
// lanes.go does not keep: repoless, suite_lock, brain_guard, and the operator.
func doneLoadExtras(file string) *doneLaneExtra {
	x := &doneLaneExtra{operator: "the operator", f: map[string]map[string]string{}}
	data, err := os.ReadFile(file)
	if err != nil {
		return x
	}
	vals, _ := jsonval.ParseStream(data)
	if len(vals) == 0 || vals[0].Kind != jsonval.VObj {
		return x
	}
	root := vals[0]
	if op := lanetab.Field(root, "operator"); op != nil {
		x.operator = op.Tostring()
	}
	lanes := lanetab.Field(root, "lanes")
	if lanes == nil || lanes.Kind != jsonval.VObj {
		return x
	}
	for _, m := range lanes.Obj {
		v := m.V
		f := map[string]string{}
		if r := lanetab.Field(v, "repoless"); r != nil && r.Kind == jsonval.VBool && r.B {
			f["repoless"] = "1"
		}
		f["suite_lock"] = lanetab.OrDefault(lanetab.Field(v, "suite_lock"), "")
		f["brain_guard"] = "1"
		if g := lanetab.Field(v, "brain_guard"); g != nil && g.Kind == jsonval.VBool && !g.B {
			f["brain_guard"] = "0"
		}
		x.f[m.K] = f
	}
	return x
}

func (x *doneLaneExtra) get(lane, key string) string {
	if f, ok := x.f[lane]; ok {
		return f[key]
	}
	return ""
}

// ── jq, as lib/hw/done.sh pipes text through it ─────────────────────────────

// doneJqPath walks .a.b.c of one value as jq does: ok false is an error (indexing what is not an object).
func doneJqPath(v *jsonval.Jval, path ...string) (*jsonval.Jval, bool) {
	cur := v
	for _, p := range path {
		var ok bool
		if cur, ok = cur.Get(p); !ok {
			return nil, false
		}
	}
	return cur, true
}

// doneJqE is `printf '%s' "$text" | jq -e '<path>' >/dev/null`: the status of the last output, as a success.
func doneJqE(text string, path ...string) bool {
	vals, perr := jsonval.ParseStream([]byte(text))
	st := 4
	for _, v := range vals {
		cur, ok := doneJqPath(v, path...)
		if !ok {
			st = 5
			continue
		}
		if cur.Truthy() {
			st = 0
		} else {
			st = 1
		}
	}
	if perr != nil {
		return false
	}
	return st == 0
}

// doneJqRawEmpty is `jq -r '<path> // empty'` as `$( )` keeps it.
func doneJqRawEmpty(text string, path ...string) string { return jqRawOr(text, "", path...) }

// doneJqRawOr is `jq -r '<path> // "<def>"'`: per input value, the default where the path is null or false.
func doneJqRawOr(text, def string, path ...string) string {
	vals, _ := jsonval.ParseStream([]byte(text))
	var outs []string
	for _, v := range vals {
		cur, ok := doneJqPath(v, path...)
		if !ok {
			continue
		}
		if !cur.Truthy() {
			outs = append(outs, def)
			continue
		}
		outs = append(outs, cur.Raw())
	}
	return bashSub(strings.Join(outs, "\n"))
}

// doneReceiptLast is `jq -r 'select(.key=="<key>") | .value' <receipt> | tail -1`: the newest value's last line.
// rc is jq's status: 2 for a file it cannot read or a stream that stops parsing, 5 when a value could not be
// indexed, 0 otherwise (the pipeline status under pipefail, for the one caller that does not `|| true` it).
func doneReceiptLast(receipt, key string) (string, int) {
	data, err := os.ReadFile(receipt)
	if err != nil {
		return "", 2
	}
	vals, perr := jsonval.ParseStream(data)
	rc := 0
	var outs []string
	for _, v := range vals {
		k, ok := v.Get("key")
		if !ok {
			rc = 5
			continue
		}
		if k.Kind == jsonval.VStr && k.S == key {
			val, ok := v.Get("value")
			if !ok {
				rc = 5
				continue
			}
			outs = append(outs, val.Raw())
		}
	}
	if perr != nil {
		rc = 2
	}
	return bashSub(lastLine(outs)), rc
}

// doneJqSelectFirst is
//
//	jq -r --arg l "$label" '.result.<array>[] | select(.label == $l) | .<field>' | head -1
func doneJqSelectFirst(text, array, label, fieldName string) string {
	vals, _ := jsonval.ParseStream([]byte(text))
	var outs []string
	for _, v := range vals {
		arr, ok := doneJqPath(v, "result", array)
		if !ok || (arr.Kind != jsonval.VArr && arr.Kind != jsonval.VObj) {
			continue // jq: cannot iterate — this value ends in an error
		}
		elems := arr.Arr
		if arr.Kind == jsonval.VObj {
			elems = nil
			for _, m := range arr.Obj {
				elems = append(elems, m.V)
			}
		}
		for _, e := range elems {
			l, ok := e.Get("label")
			if !ok {
				break
			}
			if l.Kind == jsonval.VStr && l.S == label {
				f, ok := e.Get(fieldName)
				if !ok {
					break
				}
				outs = append(outs, f.Raw())
			}
		}
	}
	if len(outs) == 0 {
		return ""
	}
	first := strings.Join(outs, "\n")
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	return first
}

// doneListHas is the probe of _herdr_object_exists: 2 when the list is not an answer, 1 when it lacks the id.
func doneListHas(text, array, fieldName, id string) int {
	vals, perr := jsonval.ParseStream([]byte(text))
	// jq -e '.result[$a] | type == "array"'
	isArr := 4
	for _, v := range vals {
		cur, ok := doneJqPath(v, "result", array)
		if !ok {
			isArr = 5
			continue
		}
		if cur.Kind == jsonval.VArr {
			isArr = 0
		} else {
			isArr = 1
		}
	}
	if perr != nil || isArr != 0 {
		return 2
	}
	// jq -e 'any(.result[$a][]; .[$f] == $id)'
	st := 4
	for _, v := range vals {
		cur, ok := doneJqPath(v, "result", array)
		if !ok || cur.Kind != jsonval.VArr {
			st = 5
			continue
		}
		found, bad := false, false
		for _, e := range cur.Arr {
			x, ok := e.Get(fieldName)
			if !ok {
				bad = true
				break
			}
			if x.Kind == jsonval.VStr && x.S == id {
				found = true
				break
			}
		}
		switch {
		case found:
			st = 0
		case bad:
			st = 5
		default:
			st = 1
		}
	}
	if st == 0 {
		return 0
	}
	return 1
}

// doneLinesOf is `while IFS= read -r line` over a file: every newline-terminated line (a last line without
// one is not read).
func doneLinesOf(data string) []string {
	var out []string
	for {
		i := strings.IndexByte(data, '\n')
		if i < 0 {
			return out
		}
		out = append(out, data[:i])
		data = data[i+1:]
	}
}

var doneReNonSpace = regexp.MustCompile(`\S`)
