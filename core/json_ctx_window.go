package main

// Where the session compacts, for statusline-seg's denominator. Claude Code's status-line JSON
// carries only the model's context size, so the window is resolved the way Claude Code documents it (model-config.md
// "Set the auto-compact window"): CLAUDE_CODE_AUTO_COMPACT_WINDOW, else the model's modelSettings entry, else
// autoCompactWindow, both from the user settings.json of the session's config dir. Not visible from here: the
// --autocompact flag, and project, local and managed settings.

import (
	"cmp"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"hwcore/internal/jsonval"
)

// compactCeiling is the token count the bar fills towards (window, then the PCT override, never above size) and the
// window itself, which used_percentage is relative to. ceil is 0 when nothing is configured, compaction is off or
// the settings cannot be read: the segment then shows the model's size.
func compactCeiling(doc *jsonval.Jval, size float64, getenv func(string) string) (ceil, window float64) {
	for _, off := range []string{"DISABLE_AUTO_COMPACT", "DISABLE_COMPACT"} {
		switch strings.ToLower(getenv(off)) {
		case "1", "true", "yes", "on":
			return 0, size
		}
	}
	dir := orDefaultStr(getenv("CLAUDE_CONFIG_DIR"), filepath.Join(getenv("HOME"), ".claude"))
	settings := jsonval.Jnull
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return 0, size
	default:
		vals, perr := jsonval.ParseStream(data)
		if perr != nil || len(vals) == 0 || vals[0].Kind != jsonval.VObj {
			return 0, size
		}
		settings = vals[0]
	}
	if v := walk(settings, ".autoCompactEnabled"); v != nil && v.Kind == jsonval.VBool && !v.B {
		return 0, size
	}
	window = cmp.Or(envWindow(getenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW")), modelWindow(settings, walk(doc, ".model.id")),
		settingWindow(walk(settings, ".autoCompactWindow")))
	if window <= 0 {
		return 0, size
	}
	window = math.Min(window, size)
	ceil = window
	if p, err := strconv.ParseFloat(getenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"), 64); err == nil && p >= 1 && p < 100 {
		ceil = window * p / 100
	}
	return ceil, window
}

// modelWindow is the running model's modelSettings window, 0 when it has none and -1 when it says "auto" (Claude
// Code tunes it: nothing configured, and the global key does not apply); `x[1m]` is the model x.
func modelWindow(settings, id *jsonval.Jval) (window float64) {
	models := walk(settings, ".modelSettings")
	if models == nil || id == nil || id.Kind != jsonval.VStr {
		return 0
	}
	for _, m := range models.Obj {
		if strings.TrimSuffix(m.K, "[1m]") == strings.TrimSuffix(id.S, "[1m]") {
			window = cmp.Or(settingWindow(walk(m.V, ".autoCompactWindow")), window)
		}
	}
	return window
}

// settingWindow is a settings window: 0 when unset, -1 for "auto" (chosen, but no number).
func settingWindow(v *jsonval.Jval) float64 {
	if v != nil && v.Kind == jsonval.VStr && v.S == "auto" {
		return -1
	}
	if n, ok := jsonNum(v); ok && n > 0 {
		return n
	}
	return 0
}

// envWindow reads the variable's forms (200000, 200k, 1M); below 100000 Claude Code uses 100000, and 0 means ignored.
func envWindow(s string) float64 {
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "k"), strings.HasSuffix(s, "K"):
		s, mult = s[:len(s)-1], 1e3
	case strings.HasSuffix(s, "m"), strings.HasSuffix(s, "M"):
		s, mult = s[:len(s)-1], 1e6
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || !(n > 0) {
		return 0
	}
	return math.Max(n*mult, 100000)
}
