package main

// preflight --json (train T2): what hw's own rules say about a dispatch, without doing it. Port of cmd_preflight
// (bin/hw:586-636). It creates, writes and launches nothing — the verdict is a line of JSON on stdout.

import (
	"hwcore/internal/deps"
	"hwcore/internal/machine"
	"os/exec"
	"strings"

	"hwcore/internal/jsonval"
)

type preflightRule struct{ id, level, msg string }

func (a *app) cmdPreflight() int {
	usage := "usage: hw preflight --json -- <hw argv>"
	json := false
	args := a.args
	var av []string
loop:
	for len(args) > 0 {
		switch args[0] {
		case "--json":
			json = true
			args = args[1:]
		case "--":
			av = args[1:]
			break loop
		default:
			a.Die(usage)
		}
	}
	if !json {
		a.Die(usage)
	}
	var rules []preflightRule
	first := ""
	if len(av) > 0 {
		first = av[0]
	}
	lane := a.c.T.CanonProject(first)
	if a.c.T.Known(lane) && len(av) >= 2 && !strings.HasPrefix(av[1], "-") {
		account := a.c.T.Get(lane, "account")
		if account == "" {
			account = "default"
		}
		agent := a.c.T.Get(lane, "vendor")
		if agent == "" {
			agent = "claude"
		}
		src := "lane default for " + lane
		def := account
		for i := 2; i < len(av); i++ {
			switch av[i] {
			case "--account":
				if i+1 < len(av) {
					account, src = av[i+1], "chosen"
				}
				i++
			case "--agent":
				if i+1 < len(av) {
					agent = av[i+1]
				}
				i++
			case "--sdd": // removed flag: only its value is skipped
				i++
			}
		}
		if src == "chosen" && account != def {
			verdict, refusal := a.resolveAccount(account, agent)
			var level, why string
			if verdict == "refused" {
				level = "block"
				why = "--account " + account + " differs from the lane default (" + def + ") and hw would refuse it: " + refusal
			} else {
				level = "warn"
				why = "--account " + account + " differs from the lane default (" + def + ")"
			}
			rules = append(rules, preflightRule{"account-override", level, cutRunes(why, 240)}) // # MUTATION-ANCHOR: 871-G01
		}
		if machine.NewGate(a.getenv, a.c.Work).CutHolder() {
			rules = append(rules, preflightRule{"cut-running", "warn", "a suite cut is running; the dispatch will queue behind it"}) // # MUTATION-ANCHOR: 871-G02
		}
		// dep-floor: a tool this dispatch needs is older than lib/hw/deps.conf allows. Only the tools the dispatch
		// uses (`needs`), and only one that IS installed: a missing binary is reported where it is needed, as
		// before. An unreadable version is a warn, never a block.
		rows := deps.Rows(deps.ConfPath(a.getenv))
		for _, n := range rows {
			r, _ := deps.Find(rows, n.Name)
			switch {
			case r.Needs == "always", r.Needs == "vendor:"+agent:
			default:
				continue
			}
			state, ver := deps.Status(a.getenv, r)
			level := ""
			switch state {
			case "below":
				level = "block"
			case "unknown":
				level = "warn"
			default:
				continue
			}
			rules = append(rules, preflightRule{"dep-floor", level, cutRunes(deps.Message(deps.UpdateFor(a.getenv, r), state, ver), 240)})
		}
	}
	// nothing is written, created or launched above or below, but the version cache
	lvl := "ok"
	for _, r := range rules {
		if r.level == "block" {
			lvl = "block" // # MUTATION-ANCHOR: 871-G03
			break
		}
		if r.level == "warn" {
			lvl = "warn"
		}
	}
	var sb strings.Builder
	sb.WriteString(`{"schema":1,"level":`)
	jsonval.WriteJSONString(&sb, lvl)
	sb.WriteString(`,"rules":[`)
	for i, r := range rules {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`{"id":`)
		jsonval.WriteJSONString(&sb, r.id)
		sb.WriteString(`,"level":`)
		jsonval.WriteJSONString(&sb, r.level)
		sb.WriteString(`,"msg":`)
		jsonval.WriteJSONString(&sb, r.msg)
		sb.WriteString("}")
	}
	sb.WriteString("]}\n")
	a.Printf("%s", sb.String())
	return 0
}

// cutRunes is ${s:0:n}: n characters.
func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// resolveAccount is _resolve_account's verdict for an account chosen on the command line: "ok", "refused" (with
// the text of the refusal) or "n/a". The parity check is delegated to the account's verifier, as bash delegates it.
func (a *app) resolveAccount(account, agent string) (verdict, refusal string) {
	verifier, known := vdAccountVerifier(account)
	if !known {
		return "refused", "unknown account '" + account + "' (known: default, personal)"
	}
	if verifier == "" || agent != "claude" {
		return "n/a", ""
	}
	var out []byte
	var err error
	if _, lerr := exec.LookPath(verifier); lerr != nil {
		out, err = []byte(vdVerifierMissing(account, verifier)), lerr
	} else {
		out, err = vdVerifierRun(verifier, nil)
	}
	if err == nil {
		return "ok", ""
	}
	text := strings.TrimRight(string(out), "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return "refused", strings.Join(lines, " ")
}
