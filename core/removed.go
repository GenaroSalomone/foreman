package main

import "hwcore/internal/proc"

// The verbs hw 1.x had and 2.0 removed: calling one fails and names what replaced it.
var removedVerbs = map[string]string{
	"wait-one":               "hw wait <pane>",
	"wait-monitor":           "hw wait <pane> [pane ...]",
	"cockpit-state":          "bin/cockpit-state (in the brain)",
	"preview":                "hw done (--keep-pane --why \"<who>\" at dispatch keeps the executor); a lease written by 1.x ends at its until, or when you delete <run dir>/lease",
	"worktrees":              "git worktree list and hw reap (hw status still warns about strays)",
	"ledger":                 "hw status <lane>",
	"briefs":                 "mkdir -p <lane>/briefs/archive/<yyyy-mm> && mv <lane>/briefs/<task>.md <lane>/briefs/archive/<yyyy-mm>/ (mv it back to restore)",
	"retro-done":             "nothing: ask your brainer for a retro",
	"handle":                 "hw <lane> <task> --dry-run (it names a handle that does not resolve)",
	"chaining-lease-start":   "hw chaining-lease start",
	"chaining-lease-expire":  "hw chaining-lease expire",
	"chaining-lease-verdict": "hw chaining-lease verdict",
}

// refuseRemoved dies for a removed verb.
func refuseRemoved(t *proc.Term, verb string) {
	if use, ok := removedVerbs[verb]; ok {
		t.Die("hw " + verb + " was removed in 2.0 — use: " + use)
	}
}
