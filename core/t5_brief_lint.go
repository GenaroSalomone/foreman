package main

// brief-lint: the dispatch's gates that read nothing but the brief, run when the brief is WRITTEN.
//
// MEASURED 2026-12-11 (setup/evals/dispatch-friction.sh, 14 d): of 200 dispatch-path refusals about 75 were properties of the
// brief file alone — `simplest:` missing or a placeholder 31, the top tier with no decision named ~27, `review: none` on a fix
// round 5, a `## Verificación` with no runnable command 5, `review: plugins` naming no review plugin 3, `secrets:` items that do not
// resolve 3 — and each cost an attempt, a refusal and a retry. A brainer that sees the line the moment the brief is saved fixes it
// before the dispatch.
//
// ONE LIST, NOT A COPY. briefGates is the list the dispatch itself runs (t5.go: runBriefGates, in the order the refusals have always
// come), and `hw-core brief-lint` runs the same list with each refusal caught instead of ending the process. A gate added to
// dispatch by adding it here is seen by the hook; one added anywhere else is not, and is by construction not brief-only.
//
// WHAT RUNS. A gate whose inputs are the brief, the lane table and the lane's own defaults. A gate that needs a flag or the state
// of the machine does not (they stay the dispatch's alone): `after:` (the ledger and git), `requires:` / `requires-agents:` / `skills:` /
// `plugins:` (what is installed, which vendor), `epic:` (migrations), `release:` (an env diff computed against prod), the brief-vs-flags
// disagreement (a flag typed at dispatch is the answer to it), and the refusals a flag answers (`requested_by:` missing with --requested-by;
// the model floor with --below-floor-why). A lint with no flags cannot know those, and a ✗ that a flag clears is noise.

import (
	"bytes"
	"io"
	"os"
	"strings"
)

// briefGate is one refusal of the dispatch that is decided by the brief.
type briefGate struct {
	name     string
	early    bool // runs where the dispatch has always run it before the vendor and the permissions are resolved
	manifest bool // the dispatch runs it inside the manifest, after the manifest is printed (the contract: the manifest first, then the refusals); only the lint runs it from here
	run      func()
}

// briefGates is the dispatch's brief-only gates, in the order it runs them.
func (d *dsp) briefGates() []briefGate {
	return []briefGate{
		{"measured-evidence", true, false, d.checkBriefMeasuredEvidence},
		{"next", true, false, d.checkBriefNext},
		{"contract", false, false, d.checkBriefContract},
		{"requested", false, false, d.checkRequested},
		{"authorizes", false, false, d.checkAuthorizes},
		{"release", false, false, d.checkRelease},
		{"secrets", false, false, d.checkSecrets},
		{"assets", false, false, d.checkBriefAssets},
		{"verification", false, true, d.checkBriefVerification},
	}
}

// lintSkipsGate is the gates the lint does not run: their input is not the brief alone (see the header).
var lintSkipsGate = map[string]bool{"release": true}

// lintSkipsKey is the frontmatter keys checkBriefContract does not act on in the lint, for the same reason.
var lintSkipsKey = map[string]bool{"requires": true, "requires-agents": true, "skills": true, "plugins": true, "after": true, "epic": true}

// runBriefGates runs the gates of one position (early or late), each ending the dispatch on its refusal. In the lint every gate runs
// and its refusal is collected.
func (d *dsp) runBriefGates(early bool) {
	for _, g := range d.briefGates() {
		if g.early != early {
			continue
		}
		if d.lint == nil {
			if !g.manifest {
				g.run()
			}
		} else if !lintSkipsGate[g.name] {
			d.lint.try(g)
		}
	}
}

// checkBriefVerification is the refusal of a `## Verification` that holds no command hw can run. The dispatch makes it from the manifest, with the
// commands it already read; the lint, which has no manifest, makes it here: the same refuseUnrunnableVerification.
func (d *dsp) checkBriefVerification() { d.refuseUnrunnableVerification(d.briefVerifyCmds(d.brief)) }

// briefLint collects what the gates refuse. A gate refuses the way the dispatch does, through term.die: it prints its ✗ line
// to the term's err, which the lint points at raw, and unwinds with exitNow. So a refusal is what a gate left in raw.
type briefLint struct {
	raw   bytes.Buffer
	found []string
}

// try runs one gate and keeps its refusal: the lines it printed but its warnings, without the ✗ glyph.
func (l *briefLint) try(g briefGate) {
	l.raw.Reset()
	defer func() {
		switch r := recover(); r.(type) {
		case nil:
		case exitNow:
			var lines []string
			for _, line := range strings.Split(l.raw.String(), "\n") {
				if line = strings.TrimSpace(strings.TrimPrefix(line, "  ✗ ")); line != "" && !strings.HasPrefix(line, "! ") {
					lines = append(lines, line)
				}
			}
			if len(lines) > 0 { // none: a gate that ended on a tool failure (awk), nothing to say about the brief
				l.found = append(l.found, strings.Join(lines, "\n"))
			}
		default:
			panic(r)
		}
	}()
	g.run()
}

const briefLintUsage = "usage: hw-core brief-lint <lane> <task> [--brief <path>]   (prints the ✗ lines a dispatch of that brief would print for the gates that read only the brief; nothing when it is clean; exit 1 when it is not)"

// cmdBriefLint is `hw-core brief-lint`: the dispatch's brief-only gates over a brief, with the dispatch's own functions.
func (a *app) cmdBriefLint() int {
	if len(a.args) != 2 && !(len(a.args) == 4 && a.args[2] == "--brief") {
		a.errf("%s\n", briefLintUsage)
		return 64
	}
	if !a.c.t.known(a.c.t.canonProject(a.args[0])) {
		a.errf("brief-lint: unknown lane: %s — try: %s\n", a.args[0], a.c.t.namesBar())
		return 64
	}
	t5FillLaneFields(a.c.t, a.c.home)
	quiet := *a
	quiet.term = newTerm(io.Discard, io.Discard, false)
	d := &dsp{app: &quiet, lint: &briefLint{}}
	d.err = &d.lint.raw
	d.readonly = true
	d.dispatchDefaults(a.args)
	d.dispatchDry = true
	if len(a.args) == 4 {
		d.brief = a.args[3]
	} else {
		d.brief = d.inferBrief()
	}
	if !isFile(d.brief) {
		a.errf("brief-lint: no brief for %s %s (looked for %s)\n", d.proj, d.task, orDefaultStr(d.brief, d.c.brain+"/"+d.proj+"/briefs/"+d.task+".md"))
		return 66
	}
	data, err := os.ReadFile(d.brief)
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return 0 // an empty brief is the dispatch's refusal ("brief is empty"), and a half-written file is not a finding
	}
	d.briefText = strings.TrimRight(string(data), "\n")
	// what the dispatch resolves between reading the brief and running its gates, with no flag typed
	d.applyModelDefault()
	d.lint.try(briefGate{name: "model-floor", run: d.checkModelFloor}) // a refusal here is the floor's, which --below-floor-why answers: not reported
	d.lint.found = nil
	d.effortFromBrief()
	d.baseFromBrief()
	d.runBriefGates(true)
	d.runBriefGates(false)
	if len(d.lint.found) == 0 {
		return 0
	}
	a.printf("brief-lint %s/%s — a dispatch of this brief would be refused, and nothing was built:\n", d.proj, d.task)
	for _, m := range d.lint.found {
		a.printf("  ✗ %s\n", m)
	}
	a.printf("  (hw-core brief-lint reads only the brief: flags typed at dispatch — --requested-by, --top-tier-why, --model-why — can answer some of these)\n")
	return 1
}
