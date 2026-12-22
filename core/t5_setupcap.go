package main

import "regexp"

// briefIsBuild is a brief that builds: no kind, or build, and not asked to investigate (pure Go: no awk per brief).
func briefIsBuild(path string) bool {
	return nextIsBuild(path) && nextFmValue("asked", path) != "investigate"
}

var killsRe = regexp.MustCompile(`^(product|feature|red):\s*\S`)

// killsRefusal is "" when `kills:` names one of the three things a setup build may be for.
func killsRefusal(kills string) string {
	if killsRe.MatchString(kills) && !simplestPlaceholder.MatchString(simplestBacktick.ReplaceAllString(kills, "")) {
		return ""
	}
	return "a setup build says what it kills, and this brief's `kills:` field does not (kills: " + orDefaultStr(kills, "absent") + "). Add to the frontmatter one of: `kills: product: <lane and its request>`, `kills: feature: <who asked for it, when, their words>`, `kills: red: <the red, and the landing it blocks>`. Work that kills none of these is not built."
}

// setupRefuse is a refusal of the self lane's intake. A dry run builds nothing, so it says what the real dispatch would
// say instead of dying: the suite dry-runs setup dispatches on a machine whose own executors are alive.
func (d *dsp) setupRefuse(msg string) {
	if d.dispatchDry {
		d.warn("WOULD BE REFUSED (a real dispatch is): " + msg)
		return
	}
	d.die(msg + " NOTHING was built.")
}
