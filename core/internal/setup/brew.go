// --with-recommended: what is missing, required and recommended, through Homebrew, one package at a time, each
// command printed before it runs. What Homebrew does not carry is NAMED and never run here.
package setup

import (
	"fmt"
	"io"
	"os"
	"strings"
)

type pkg struct{ kind, name, brew, why, how string } // brew "" is not through Homebrew

func packages(v Vars, linux bool) (list []pkg) {
	claudeBrew, claudeHow := "--cask claude-code@latest", ""
	if linux {
		claudeBrew, claudeHow = "", "https://claude.com/claude-code (the cask is macOS only)"
	}
	for _, t := range required {
		how := ""
		if t.brew == "" {
			how = installHint(t.name, t.url, linux)
			if linux {
				how = "your distribution's package (" + how + ")"
			}
		}
		list = append(list, pkg{"required", t.name, t.brew, t.why, how})
	}
	// the agent is a choice: ONE of the three is enough, and Claude Code is installed only when none is there
	const agent = "one supported agent: Claude Code, pi or Antigravity"
	found := false
	for _, a := range agentCLIs {
		if v.which(a) != "" {
			list, found = append(list, pkg{"required", a, "", agent, ""}), true
		}
	}
	if !found {
		list = append(list, pkg{"required", "claude", claudeBrew, agent, claudeHow})
	}
	return append(list,
		pkg{"recommended", "engram", "gentleman-programming/tap/engram", "memory across sessions; without it nothing is saved between them", ""},
		pkg{"recommended", "fzf", "fzf", "hw's interactive pickers", ""})
}

// Recommended installs what is missing (plan: prints the commands and runs none) and answers whether nothing is
// left missing. `brew install` keeps the terminal's stdin: a cask may prompt.
func Recommended(v Vars, system string, plan bool, w io.Writer) bool {
	mode := "each command is printed, then run"
	if plan {
		mode = "--check: the commands are printed, none is run"
	}
	fmt.Fprintf(w, "dependencies (%s)\n", mode)
	brew := v.which("brew") != ""
	var installed, failed, yours []string
	todo := false
	for _, p := range packages(v, system == "Linux") {
		if v.which(p.name) != "" {
			fmt.Fprintf(w, "  ok    %s\n", p.name)
			continue
		}
		if p.brew == "" {
			fmt.Fprintf(w, "  YOURS %s (%s) — %s: %s\n", p.name, p.kind, p.why, p.how)
			yours = append(yours, p.name)
			continue
		}
		todo = true
		if !brew {
			fmt.Fprintf(w, "  MISSING %s (%s) — %s: brew install %s\n", p.name, p.kind, p.why, p.brew)
			failed = append(failed, p.name)
			continue
		}
		fmt.Fprintf(w, "  + brew install %s   # %s, %s\n", p.brew, p.name, p.kind)
		if plan {
			continue
		}
		c := v.command("brew", append([]string{"install"}, strings.Fields(p.brew)...)...)
		if v.Get("HOMEBREW_NO_AUTO_UPDATE") == "" {
			c.Env = append(c.Env, "HOMEBREW_NO_AUTO_UPDATE=1")
		}
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, w, w
		switch {
		case c.Run() != nil:
			fmt.Fprintf(w, "  FAILED brew install %s — the output above says why; the next one is still tried\n", p.brew)
			failed = append(failed, p.name)
		case v.which(p.name) != "":
			installed = append(installed, p.name)
		default:
			fmt.Fprintf(w, "  WARN  brew installed %s, but %s is not on PATH (or is still too old) — put %s/bin first on PATH\n",
				p.name, p.name, strings.TrimSpace(v.out("brew", "--prefix")))
			failed = append(failed, p.name)
		}
	}
	if !brew && todo {
		fmt.Fprint(w, "\nHomebrew is not on PATH, so nothing was installed. Install it from https://brew.sh, or install the packages above with your system's package manager (install.sh --check names them)\n")
	}
	for _, sum := range []struct {
		title string
		names []string
	}{{"installed", installed}, {"still missing", failed}, {"yours to install (not through Homebrew here)", yours}} {
		if len(sum.names) > 0 {
			fmt.Fprintf(w, "\n%s: %s\n", sum.title, strings.Join(sum.names, " "))
		}
	}
	if plan {
		return !todo && len(yours) == 0
	}
	return len(failed) == 0 && len(yours) == 0
}
