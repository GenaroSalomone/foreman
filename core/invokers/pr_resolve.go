package invokers

import (
	"encoding/json"
	"strconv"
	"strings"
)

// GHFunc runs `gh <args>` and returns its stdout and exit status.
type GHFunc func(args ...string) (string, int)

// ResolvePR names the pull request a build's work lives in, as a `gh pr view <ref>` argument: the PR whose head is sha (open first,
// then merged or closed), else the PR of the brief's `base:` when that is a `task/` branch (a fix round pushes to the PR branch it
// fixes, not to a branch of its own), else branch. It is the one lookup of the review: the reviewer's brief, the PR body edit, the
// done gate and the draft gate all read the PR through it, so none of them asks for a branch that has no PR.
func ResolvePR(gh GHFunc, sha, base, branch string) string {
	if sha != "" {
		for _, state := range []string{"open", "all"} {
			out, rc := gh("pr", "list", "--search", sha, "--state", state, "--json", "number,headRefOid", "--limit", "30")
			if rc != 0 {
				continue
			}
			var prs []struct {
				Number     int    `json:"number"`
				HeadRefOid string `json:"headRefOid"`
			}
			if json.Unmarshal([]byte(out), &prs) != nil {
				continue
			}
			for _, p := range prs {
				if p.Number > 0 && strings.EqualFold(p.HeadRefOid, sha) {
					return strconv.Itoa(p.Number)
				}
			}
		}
	}
	if strings.HasPrefix(base, "task/") {
		return base
	}
	return branch
}
