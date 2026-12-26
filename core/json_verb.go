package main

// `hw-core json <op>`: what the shell side of foreman asked jq for, so jq is not a dependency (deps-to-three B3). It reads
// on internal/jsonval/jsonjq.go. There is no expression language here: each op answers one question.
// The helpers below the dispatch also serve statusline.go.
//
//	work-root BRAIN              the lane table's resolved work directory.

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	lanetab "hwcore/internal/lanes"
	"hwcore/internal/proc"
)

func runJSON(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) != 2 || args[0] != "work-root" {
		fmt.Fprintln(stderr, "usage: hw-core json work-root BRAIN")
		return 64
	}
	file := getenv("HW_PROJECTS_JSON")
	if file == "" {
		file = filepath.Join(args[1], "projects.json")
	}
	tab, errs := lanetab.LoadTable(file, getenv("HOME"))
	if tab == nil {
		for _, msg := range errs {
			fmt.Fprintln(stderr, msg)
		}
		return 1
	}
	fmt.Fprintln(stdout, tab.Work)
	return 0
}

// walk is `.a.b.c` on v: a missing member, or a null on the way, is null; indexing anything but an object is jq's error (nil).
func walk(v *jsonval.Jval, path string) *jsonval.Jval {
	for _, k := range strings.Split(strings.TrimPrefix(path, "."), ".") {
		if k == "" {
			continue
		}
		var ok bool
		if v, ok = v.Get(k); !ok {
			return nil
		}
	}
	return v
}

// jsonUsageTee is statusline-usage-tee's `select(.rate_limits != null) | {account, written_at, rate_limits, model, cwd}`, then the
// transcript_path, one line each.
func jsonUsageTee(doc *jsonval.Jval, acct string, out io.Writer, now time.Time) int {
	rec := ""
	if rl := walk(doc, ".rate_limits"); rl != nil && rl.Kind != jsonval.VNull {
		first := func(paths ...string) *jsonval.Jval {
			for _, p := range paths {
				if v := walk(doc, p); v != nil && v.Truthy() {
					return v
				}
			}
			return jsonval.Jnull
		}
		rec = (&jsonval.Jval{Kind: jsonval.VObj, Obj: []jsonval.Member{
			{K: "account", V: jsonval.Jstr(acct)},
			{K: "written_at", V: &jsonval.Jval{Kind: jsonval.VNum, S: strconv.FormatInt(now.Unix(), 10)}},
			{K: "rate_limits", V: rl},
			{K: "model", V: first(".model.id", ".model.display_name")},
			{K: "cwd", V: first(".workspace.current_dir", ".cwd")},
		}}).ToJSON()
	}
	tp := ""
	if v := walk(doc, ".transcript_path"); v != nil && v.Kind != jsonval.VNull {
		tp = v.Raw()
	}
	fmt.Fprintf(out, "%s\n%s\n", rec, tp)
	return 0
}

var statuslineTerminalID = regexp.MustCompile(`^t[0-9a-z]+$`)
var statuslineModelID = regexp.MustCompile(`^[\w.@:\[\]-]+(/[\w.@:\[\]-]+)*$`)

// Claude's statusline supplies the selected model even when rate limits are absent. Never use the account-wide
// cache: it might be written by another terminal. Join this event to the live terminal's own PID/session record,
// using only the emitting account. A stale callback or a nested Claude in a different session cannot publish.
func labelClaudeBrainerModel(doc *jsonval.Jval, getenv func(string) string) {
	addr := getenv("HC_TERMINAL_ID")
	sid := walk(doc, ".session_id")
	if !statuslineTerminalID.MatchString(addr) || sid == nil || sid.Kind != jsonval.VStr || !reUUID.MatchString(sid.S) ||
		getenv("HW_TASK") != "" || getenv("HW_RUN") != "" {
		return
	}
	cfg := getenv("CLAUDE_CONFIG_DIR")
	if cfg == "" {
		if home := getenv("HOME"); home != "" {
			cfg = filepath.Join(home, ".claude")
		}
	}
	if !filepath.IsAbs(cfg) {
		return
	}
	const timeout = time.Second
	raw, ok := hcOut(timeout, "get", addr, "--json")
	v, parsed := proc.BjParse(raw)
	m, _ := v.(jsonval.Jmap)
	labels, _ := m["labels"].(jsonval.Jmap)
	pid := bjRaw(m["pid"])
	if !ok || !parsed || hcStr(m, "address") != addr || hcStr(m, "state") != "live" ||
		hcStr(labels, "label") != "brain" || hcStr(labels, "hw_task") != "" ||
		claudeSessionOf(pid, hcStr(m, "cwd"), cfg) != sid.S {
		return
	}
	id := ""
	if model := walk(doc, ".model.id"); model != nil && model.Kind == jsonval.VStr && len(model.S) <= 64 && statuslineModelID.MatchString(model.S) {
		id = model.S
	}
	// Publish the record to verify alongside the model, in one label update. A mismatched
	// callback is not evidence of a transition; the reader watches Claude's own record.
	binding := ""
	if id != "" {
		raw, _ := json.Marshal([2]string{sid.S, filepath.Join(cfg, "sessions", pid+".json")})
		binding = string(raw)
	}
	const modelKey, sessionKey = "hw_claude_brainer_model", "hw_claude_brainer_session"
	if hcStr(labels, modelKey) != id || hcStr(labels, sessionKey) != binding {
		hcOut(timeout, "label", addr, modelKey+"="+id, sessionKey+"="+binding)
	}
}

// jsonCtx is statusline-seg ctx's program: the context as a percentage, the tokens in it and the ceiling they are
// measured against: where the session compacts (compactCeiling) when that is configured, else the model's size.
func jsonCtx(doc *jsonval.Jval, out io.Writer, getenv func(string) string) int {
	w := orObj(walk(doc, ".context_window"))
	size := 0.0
	if s := walk(w, ".context_window_size"); s != nil && s.Truthy() {
		f, ok := jsonNum(s)
		if !ok {
			return 1
		}
		size = f
	}
	used, haveUsed := jsonNum(walk(w, ".used_percentage"))
	ceil, window := compactCeiling(doc, size, getenv)
	u := walk(w, ".current_usage")
	var tok float64
	haveTok := true
	switch {
	case u != nil && u.Kind == jsonval.VObj:
		for _, k := range []string{"input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"} {
			if f, ok := jsonNum(walk(u, "."+k)); ok {
				tok += f
			}
		}
	case u != nil && u.Kind == jsonval.VNum:
		tok, _ = jsonNum(u)
	case haveUsed && size > 0:
		tok = used * window / 100 // Claude Code's percentage is of the window
	default:
		haveTok = false
	}
	var pct float64
	switch {
	case ceil > 0 && haveTok:
		pct, size = tok/ceil*100, ceil
	case haveUsed:
		pct = used
	case haveTok && size > 0:
		pct = tok / size * 100
	default:
		return 1
	}
	if size <= 0 {
		return 1
	}
	f := func(x float64) string { return strconv.FormatFloat(math.Floor(x), 'f', -1, 64) }
	fmt.Fprintf(out, "%s\t%s\t%s\n", f(pct), f(tok), f(size))
	return 0
}

func jsonNum(v *jsonval.Jval) (float64, bool) {
	if v == nil || v.Kind != jsonval.VNum {
		return 0, false
	}
	f, err := strconv.ParseFloat(v.S, 64)
	return f, err == nil
}

func orObj(v *jsonval.Jval) *jsonval.Jval {
	if v == nil || !v.Truthy() {
		return &jsonval.Jval{Kind: jsonval.VObj}
	}
	return v
}

// shq is jq's @sh on a string.
func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
