package main

// The dispatch flags and brief keys 2.0 removed, each with what replaces it.

var removedDispatchFlags = map[string]string{
	"--tab":               "use --placement project-tab",
	"--space":             "use --placement legacy-space",
	"--here":              "use --placement here --worktree none",
	"--no-handle-check":   "create the handle or Bitwarden item before dispatching",
	"--allow-stale-hooks": "merge the lane's base branch into the worktree's branch",
	"--subagent-model":    "set subagent_model in projects.json",
	"--no-brief":          "write a one-line brief (--brief <file>)",
	"--requested-by":      "add requested_by: to the brief's frontmatter",
	"--model-why":         "add decision: to the brief's frontmatter",
}

// ignoredBriefKeys change nothing that runs: a brief that still has one dispatches as without it, with one line.
var ignoredBriefKeys = map[string]string{
	"delivery":       "nothing replaces it, delete the line",
	"sandbox":        "nothing replaces it (the option was removed), delete the line",
	"sdd":            "nothing replaces it, delete the line",
	"deployed_check": "use requires: browser",
	"epic":           "use after: [<task>, …]",
}

// refusedBriefKeys would change what runs if ignored, so the dispatch is refused.
var refusedBriefKeys = map[string]string{
	"placement": "pass --placement",
	"database":  "pass --no-db for the main database",
	"invoker":   "a person overrides it with --report-to",
	"worktree":  "pass --worktree new|none",
	"plugins":   "name the review plugins in review: [<plugin>, …]",
	"skills":    "name the skill in the brief's body",
}

// retiredKeyMessage is the one line for a retired key, and whether it refuses.
func retiredKeyMessage(key string) (msg string, refuse bool) {
	if r, ok := refusedBriefKeys[key]; ok {
		return "the brief declares " + key + ":, which was retired in 2.0: " + r + ". NOTHING was built.", true
	}
	return "brief key " + key + ": was retired in 2.0 and is ignored: " + ignoredBriefKeys[key], false
}

func retiredKey(key string) bool { return ignoredBriefKeys[key] != "" || refusedBriefKeys[key] != "" }
