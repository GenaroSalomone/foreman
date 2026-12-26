package main

// `hw help [<topic>]` (cmd_help, bin/hw:12398). The static text is the bash
// heredocs, taken verbatim into help/*.txt; the parts bash computes from the
// lane table are computed here.

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed help/*.txt
var helpFS embed.FS

func helpText(name string) string {
	b, err := helpFS.ReadFile("help/" + name + ".txt")
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (a *app) cmdHelp() {
	topic := ""
	if len(a.args) > 0 {
		topic = a.args[0]
	}
	switch topic {
	case "":
		a.usageShort()
	case "dispatch":
		a.usageLaunch()
		a.usagePlacement()
		a.usageProjects()
		a.usageEnvironment()
	case "flags":
		a.usageFlags()
	case "commands", "next": // `hw next --help` already prints this page: the topic spells the same words
		a.usageCommands()
	case "exit-codes":
		a.usageExits()
	case "recovery":
		a.usageRecovery()
	case "advanced":
		a.usageAdvanced()
	case "lanes":
		a.usageLanes()
	case "internal":
		a.usageInternal()
	case "epic":
		a.text("epic-1")
	case "all":
		a.usageLaunch()
		a.usagePlacement()
		a.usageFlags()
		a.usageCommands()
		a.usageRecovery()
		a.usageExits()
		a.usageProjects()
		a.usageEnvironment()
		a.usageAdvanced()
		a.usageLanes()
		a.usageInternal()
		a.text("epic-1")
	default:
		a.Die("no help topic '" + topic + "' — hw help lists them: dispatch, flags, commands, exit-codes, recovery, advanced, lanes, internal, epic, all") // # MUTATION-ANCHOR: 816-G13
	}
}

func (a *app) text(name string) { a.Printf("%s", helpText(name)) }

func (a *app) usageShort()       { a.text("short-1") }
func (a *app) usageCommands()    { a.text("commands-1") }
func (a *app) usageRecovery()    { a.text("recovery-1") }
func (a *app) usageExits()       { a.text("exits-1") }
func (a *app) usageEnvironment() { a.text("environment-1") }
func (a *app) usageLanes()       { a.text("lanes-1") }
func (a *app) usageInternal()    { a.text("internal-1") }

func (a *app) usageLaunch() {
	a.text("launch-1")
	t := a.c.T
	for _, l := range t.Names {
		a.Printf("    hw %s <task> --brief brain/%s/briefs/<task>.md\n", l, l)
		v, m := t.Get(l, "vendor"), t.Get(l, "model")
		if v == "" {
			v = "claude"
		}
		if note := launchVendorNote(v, m); note != "" {
			a.Printf("        %s\n", note)
		}
		if a.c.Checkout(l) != "" {
			b := t.Get(l, "branch")
			if b != "task/{task}" {
				a.Printf("        branch: %s\n", strings.ReplaceAll(b, "{task}", "<task>"))
			}
		}
	}
	a.text("launch-2")
}

func (a *app) usagePlacement() {
	a.text("placement-1")
	bases := ""
	for _, l := range a.c.T.Names {
		if a.c.Checkout(l) != "" {
			if bases != "" {
				bases += ", "
			}
			bases += l + " " + a.c.T.Get(l, "base")
		}
	}
	for _, ln := range foldS("lane bases: "+bases, 72) {
		a.Printf("        %s\n", strings.TrimRight(ln, " "))
	}
	a.text("placement-2")
}

func (a *app) usageFlags() {
	a.text("flags-1")
	db, dev := "", ""
	for _, l := range a.c.T.Names {
		if a.c.T.Get(l, "db_provisioned") != "" {
			if db != "" {
				db += ", "
			}
			db += l
		}
		if devServerMode(a.c, l) == "opt-in" {
			dev += fmt.Sprintf("\n                         %-19s %s", l, a.c.T.Get(l, "devserver_line"))
		}
	}
	if db == "" {
		db = "none" // # MUTATION-ANCHOR: 816-G28
	}
	if dev == "" {
		dev = " none" // # MUTATION-ANCHOR: 816-G27
	}
	a.Printf("    --no-db            do not provision a database. Lanes that provision one:\n")
	a.Printf("                       %s.\n", db)
	a.Printf("    --dev-server       also start the dev server of a lane where it is opt-in,\n")
	a.Printf("                       and allocate its HW_PORT_* ports:%s\n", dev)
	a.text("flags-2")
}

func (a *app) usageProjects() {
	a.text("projects-1")
	names, none := "", ""
	for _, l := range a.c.T.Names {
		al := a.c.T.Get(l, "hint_aliases")
		if names != "" {
			names += "    "
		}
		names += l
		if al != "" {
			names += " | " + strings.ReplaceAll(al, "|", " | ")
		}
		if a.c.Checkout(l) == "" {
			if none != "" {
				none += ", "
			}
			none += l
		}
	}
	for _, ln := range foldS(names, 76) {
		a.Printf("    %s\n", strings.TrimLeft(strings.TrimRight(ln, " "), " "))
	}
	if none != "" {
		a.Printf("    no repository, so no worktree, no branch, no ports, no DB: %s\n\n", none)
	} else {
		a.Printf("\n")
	}
}

func (a *app) usageAdvanced() {
	a.text("advanced-1")
	lines := ""
	for _, l := range a.c.T.Names {
		acc := a.c.T.Get(l, "account")
		if acc == "" {
			acc = "default"
		}
		if acc != "default" {
			if lines != "" {
				lines += ", "
			}
			lines += l + " " + acc
		}
	}
	if lines != "" {
		a.Printf("    lanes whose own default account is not `default`: %s\n", lines)
	}
	a.text("advanced-2")
}

// foldS is `fold -s -w <width>` over one line of text, the way macOS's fold
// does it: a line that would pass the width breaks after its last blank, or
// at the width when it has none.
func foldS(text string, width int) []string {
	var out []string
	var buf []rune
	for _, r := range text {
		if len(buf)+1 > width { // # MUTATION-ANCHOR: 816-G24
			cut := -1
			for i := len(buf) - 1; i >= 0; i-- {
				if buf[i] == ' ' || buf[i] == '\t' {
					cut = i
					break
				}
			}
			if cut >= 0 {
				out = append(out, string(buf[:cut+1]))
				buf = append([]rune(nil), buf[cut+1:]...)
			} else {
				out = append(out, string(buf))
				buf = buf[:0]
			}
		}
		buf = append(buf, r)
	}
	out = append(out, string(buf))
	return out
}

// launchVendorNote is the lane row's vendor line under `hw help launch`, "" when the lane is plain claude. A vendor
// the dispatch refuses (a retired one, what the released install.sh --vendor wrote, or any other) is not "no flag
// needed": hw refuses it, in the refusal's words.
func launchVendorNote(v, m string) string {
	if !supportedVendor(v) {
		return "vendor: " + v + " — " + unsupportedVendorWords
	}
	if v == "claude" && m == "" {
		return ""
	}
	if m != "" {
		m = " + " + m
	}
	return "vendor: " + v + m + " — no flag needed."
}
