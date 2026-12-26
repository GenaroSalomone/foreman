// Package claudecfg is the one owner of what hw, brain and the installer know about an account of Claude Code: the
// machine's permissions policy, where the account's files are, and which first-run steps are still ahead.
package claudecfg

import (
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"hwcore/internal/jsonval"
)

// PermissionsFile is the machine file: one word, ask or skip.
func PermissionsFile(getenv func(string) string) string {
	cfg := getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = getenv("HOME") + "/.config"
	}
	return cfg + "/hw/permissions"
}

// Permissions is hw_permissions_resolve: the value and where it came from. Highest first: the flag, HW_PERMISSIONS,
// the machine file, the default skip. A winner that is neither ask nor skip is an error, never silently skip: the
// value returned with it is skip.
func Permissions(flag string, getenv func(string) string) (value, src string, err error) {
	f := PermissionsFile(getenv)
	st, serr := os.Stat(f)
	switch {
	case flag != "":
		value, src = flag, "chosen (--permissions)"
	case getenv("HW_PERMISSIONS") != "":
		value, src = getenv("HW_PERMISSIONS"), "HW_PERMISSIONS"
	case serr == nil && st.Mode().IsRegular():
		data, _ := os.ReadFile(f) // unreadable reads as empty, which is refused below
		value, src = strings.Map(func(r rune) rune {
			if strings.ContainsRune(" \t\n\v\f\r", r) {
				return -1
			}
			return r
		}, string(data)), "machine config "+f
	default:
		value, src = "skip", "default (recommended)"
	}
	if value != "ask" && value != "skip" {
		return "skip", src, errors.New("permissions must be ask or skip (got: '" + value + "', from " + src + ")")
	}
	return value, src, nil
}

// AccountJSON is the account's global config file: CLAUDE_CONFIG_DIR moves it inside that directory.
func AccountJSON(cfgDir, home string) string {
	if cfgDir != "" {
		return cfgDir + "/.claude.json"
	}
	return home + "/.claude.json"
}

// Settings is the account's user settings file.
func Settings(cfgDir, home string) string {
	if cfgDir != "" {
		return cfgDir + "/settings.json"
	}
	return home + "/.claude/settings.json"
}

// LoadDict is a JSON object from a file, empty for anything else.
func LoadDict(path string) jsonval.Jmap {
	data, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(data) {
		return jsonval.Jmap{}
	}
	v, ok := jsonval.PyLoads(string(data))
	if !ok {
		return jsonval.Jmap{}
	}
	return jsonval.PyDict(v)
}

// FirstRunPending is the once-per-account steps still ahead: `onboarding` (the welcome, login included) and
// `bypass` (the Bypass Permissions warning, accepted in the account file or in its settings).
func FirstRunPending(cfgDir, home string) []string {
	g, s := LoadDict(AccountJSON(cfgDir, home)), LoadDict(Settings(cfgDir, home))
	var out []string
	if g["hasCompletedOnboarding"] != true {
		out = append(out, "onboarding")
	}
	if g["bypassPermissionsModeAccepted"] != true && s["skipDangerousModePermissionPrompt"] != true {
		out = append(out, "bypass")
	}
	return out
}

// FirstRunCommand is the one command that clears both steps, for a person to run.
func FirstRunCommand(cfgDir string) string {
	if cfgDir != "" {
		return "CLAUDE_CONFIG_DIR=" + cfgDir + " claude --dangerously-skip-permissions"
	}
	return "claude --dangerously-skip-permissions"
}
