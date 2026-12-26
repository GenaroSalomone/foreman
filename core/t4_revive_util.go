package main

// The small readers hw revive needs and no earlier verb did: what `jq -r` / `jq -e` say about a herdr reply or
// a receipt, the way bash splits a word list, and the quoting of printf %q. Every top-level name starts with
// `revive` so that this package, merged with the other writers of train T4, has one owner per name.

import (
	"os"
	"strings"

	"hwcore/internal/jsonval"
)

// reviveJqPath is `.a.b.c` on one value: null indexes to null, an object to its member (null when absent),
// and anything else is a jq error (ok == false).
func reviveJqPath(v *jsonval.Jval, path ...string) (*jsonval.Jval, bool) {
	cur := v
	for _, p := range path {
		n, ok := cur.Get(p)
		if !ok {
			return nil, false
		}
		cur = n
	}
	return cur, true
}

// revivePretty is jq's default (`-r` of an array or an object): two-space indentation.
func revivePretty(v *jsonval.Jval, depth int, sb *strings.Builder) {
	pad := strings.Repeat("  ", depth+1)
	switch v.Kind {
	case jsonval.VArr:
		if len(v.Arr) == 0 {
			sb.WriteString("[]")
			return
		}
		sb.WriteString("[\n")
		for i, e := range v.Arr {
			sb.WriteString(pad)
			revivePretty(e, depth+1, sb)
			if i < len(v.Arr)-1 {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		sb.WriteString(strings.Repeat("  ", depth) + "]")
	case jsonval.VObj:
		if len(v.Obj) == 0 {
			sb.WriteString("{}")
			return
		}
		sb.WriteString("{\n")
		for i, m := range v.Obj {
			sb.WriteString(pad)
			jsonval.WriteJSONString(sb, m.K)
			sb.WriteString(": ")
			revivePretty(m.V, depth+1, sb)
			if i < len(v.Obj)-1 {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		sb.WriteString(strings.Repeat("  ", depth) + "}")
	default:
		v.Write(sb)
	}
}

// reviveRaw is one output of `jq -r`.
func reviveRaw(v *jsonval.Jval) string {
	if v.Kind == jsonval.VStr {
		return v.S
	}
	var sb strings.Builder
	revivePretty(v, 0, &sb)
	return sb.String()
}

// reviveReceiptLast is
//
//	jq -r 'select(.key==K) | .value' FILE 2>/dev/null | tail -1
//
// and the status the pipeline has under pipefail: jq's own, which in 1.7 is the status of the LAST input it
// processed (5 when that input could not be indexed) and 5 again for a syntax error. A non-zero status ends bash
// (`set -e` on the assignment), silently, with that status: the caller does the same.
func reviveReceiptLast(path, key string) (string, int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", 2
	}
	vals, perr := jsonval.ParseStream(data)
	var outs []string
	rc := 0
	for _, v := range vals {
		k, ok := v.Get("key")
		if !ok {
			rc = 5 // # MUTATION-ANCHOR: 863-G17
			continue
		}
		rc = 0
		if k.Kind == jsonval.VStr && k.S == key {
			val, _ := v.Get("value")
			outs = append(outs, reviveRaw(val))
		}
	}
	if perr != nil {
		rc = 5 // # MUTATION-ANCHOR: 863-G18
	}
	return reviveLastLine(outs), rc
}

// reviveLastLine is `tail -1` of the newline-terminated outputs, then `$(...)`'s strip of the newlines.
func reviveLastLine(outs []string) string {
	if len(outs) == 0 {
		return ""
	}
	text := strings.Join(outs, "\n")
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[i+1:]
	}
	return bashSub(text)
}

// reviveFirstTruthy is `jq -r 'A // B // … // empty'`: for each document the first path that yields something
// other than null and false, as jq 1.7 prints it. A path that cannot be indexed is an error that `//` does NOT
// swallow (measured on jq 1.7.1): that document prints nothing.
func reviveFirstTruthy(text string, paths ...[]string) string {
	vals, _ := jsonval.ParseStream([]byte(text))
	var outs []string
docs:
	for _, v := range vals {
		for _, p := range paths {
			cur, ok := reviveJqPath(v, p...)
			if !ok {
				continue docs
			}
			if cur.Truthy() {
				outs = append(outs, reviveRaw(cur))
				continue docs
			}
		}
	}
	return bashSub(strings.Join(outs, "\n"))
}

// reviveJqTrue is `jq -e '<expr>'` as a condition, for an expression that yields a boolean: the last document
// answers, an error or a syntax error is a failure.
func reviveJqTrue(text string, expr func(*jsonval.Jval) (bool, bool)) bool {
	vals, perr := jsonval.ParseStream([]byte(text))
	if perr != nil || len(vals) == 0 {
		return false
	}
	res, ok := expr(vals[len(vals)-1])
	return ok && res
}

// reviveStrEq is `.p == "s"`: a member that is that string.
func reviveStrEq(v *jsonval.Jval, s string) bool {
	return v != nil && v.Kind == jsonval.VStr && v.S == s
}

// reviveHead is `head -N` of a text without its final newline, as `$(printf '%s' "$x" | head -N)` leaves it.
func reviveHead(text string, n int) string {
	lines := strings.SplitAfter(text, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return bashSub(strings.Join(lines, ""))
}

// reviveSplitWords is what an unquoted `$var` does to its value: split on blanks, tabs and newlines.
func reviveSplitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
}

// reviveHasWord is `case " $s " in *" $w "*)`.
func reviveHasWord(s, w string) bool { return strings.Contains(" "+s+" ", " "+w+" ") }

// reviveQuote is bash's `printf %q`.
func reviveQuote(s string) string {
	if s == "" {
		return "''"
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("_/.,:+=@%-", c) >= 0, c >= 0x80:
		case c == '~' && i > 0:
		default:
			sb.WriteByte('\\')
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

// reviveBinDir is HW_BIN_DIR: the shim hands it down as HW_CORE_BIN_DIR.
func (a *app) reviveBinDir() string {
	if d := a.getenv("HW_CORE_BIN_DIR"); d != "" {
		return d
	}
	return a.c.Brain + "/bin"
}

// reviveBrainRoot is bin/hw's _brain_root: the checkout the toolchain runs from (the shim hands it down).
func (a *app) reviveBrainRoot() string {
	if d := a.getenv("HW_CORE_ROOT"); d != "" {
		return d
	}
	return a.c.Brain
}
