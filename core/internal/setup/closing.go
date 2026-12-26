// The closing of --check: what to do about the list, every fix in the order it must be done and ONE next step.
package setup

import (
	"fmt"
	"path/filepath"
	"slices"

	"hwcore/internal/lanes"
)

// lanesWithCheckout is each lane of projects.json that has a checkout, as [lane, checkout] in file order.
func lanesWithCheckout(projects string) (out [][2]string) {
	doc, _ := readDoc(projects)
	for _, m := range jmembers(lanes.Field(doc, "lanes")) {
		if c := jstr(m.V, "checkout"); c != "" {
			out = append(out, [2]string{m.K, c})
		}
	}
	return out
}

// steps prints every fix in the order it must be done, and ONE next step.
func (r *Report) steps() {
	o, w := r.o, r.w
	n, first := 0, ""
	step := func(text, cmd string) {
		n++
		fmt.Fprintf(w, "  %d. %s\n", n, text)
		if first == "" {
			first = cmd
		}
	}
	fixes := func(order int) (out []string) {
		for _, c := range r.Checks {
			if c.Order == order && c.Fix != "" {
				out = append(out, c.Fix)
			}
		}
		return out
	}
	fmt.Fprint(w, "\nfixes, in the order they must be done (each needs the ones above it)\n")
	tools := fixes(FixTool)
	if len(tools) > 0 && !o.WithRec && o.Env.which("brew") != "" {
		fmt.Fprintf(w, "  (Homebrew can install the missing packages in one step: %s --with-recommended)\n", o.InstallCmd)
	}
	stepEach := func(order int, label string) {
		for _, f := range fixes(order) {
			step(label+f, f)
		}
	}
	stepEach(FixTool, "install: ")
	stepEach(FixFirstRun, "Claude Code's first run, yours — finish the welcome and login, accept the warning, /exit: ")
	stepEach(FixIntegration, "")
	const wire = "engram, wired into Claude Code (recommended): engram setup claude-code   — it asks \"Add to allowlist? (y/N)\": answer y (it lists only engram's own mem_* tools, so saving to memory never stops to ask)"
	stepEach(FixEngram, "engram, memory across sessions (recommended): ")
	if len(fixes(FixEngram))+len(fixes(FixWire)) > 0 {
		step(wire, "engram setup claude-code")
	}
	haveLane, addLane := "", o.InstallCmd+" --brain "+o.BrainDir+" --lane <name> --repo <path>"
	if o.Lane != "" {
		replay := o.InstallCmd + " " + shlexJoin(slices.DeleteFunc(slices.Clone(o.Args), func(a string) bool { return a == "--check" }))
		step("install, lane "+o.Lane+": "+replay, replay)
	} else {
		// a brain that already has a lane (`init` made `demo`) is not told to make one
		if l := lanesWithCheckout(filepath.Join(o.Brain, "projects.json")); len(l) > 0 {
			haveLane = l[0][0]
		}
		if haveLane == "" {
			step("a lane for one of your repositories: "+addLane, addLane)
		}
	}
	// after the lane's install: the links it makes live in that directory
	stepEach(FixPath, "PATH: add it to your shell profile (~/.zshrc or ~/.bashrc), open a new terminal, then restart herdr so its panes inherit it: ")
	if haveLane != "" {
		step("open the brainer of lane "+haveLane+": brain "+haveLane+"   (another repository later: "+addLane+")", "brain "+haveLane)
	}
	// optional, so after the lane
	if !o.WithJD && (o.JDState == "off" || o.JDState == "partial") {
		cmd := o.InstallCmd + " --brain " + o.BrainDir + " --with-judgment-day"
		step("Judgment Day (optional): "+cmd, cmd)
	}
	fmt.Fprintf(w, "\nNext step: %s\n", first)
}

// Stopped closes a --check that found something MISSING (exit 1).
func (r *Report) Stopped() {
	r.steps()
	fmt.Fprint(r.w, "\n--check: nothing written. A real run would stop at the MISSING lines above.\n")
}

// Would is what a run with nothing missing would do, said after the refusals are checked.
type Would struct {
	Lane, Repo, Base string
	JDInto           string // the Claude config, with --with-judgment-day
	Plugins          bool
	OldForm          []string
}

// Passed closes a --check that found nothing missing.
func (r *Report) Passed(x Would) {
	w := r.w
	fmt.Fprintf(w, "\n--check: nothing written. A run would install into %s", r.o.Brain)
	if x.Lane != "" {
		fmt.Fprintf(w, ", lane %s over %s (base %s)", x.Lane, x.Repo, x.Base)
	}
	if x.JDInto != "" {
		fmt.Fprintf(w, ", and Judgment Day into %s", x.JDInto)
	}
	if x.Plugins {
		fmt.Fprintf(w, ", and the review plugins into %s/plugins", r.o.Brain)
	}
	fmt.Fprintln(w)
	for _, l := range x.OldForm {
		fmt.Fprintln(w, l)
	}
	r.steps()
}
