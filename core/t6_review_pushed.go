package main

import "strings"

// pushedRun is a run whose work is not on its task branch: a task re-tasked by `hw next` pushed task/x2 from task/x's worktree
// (2026-12-13). branch is what the worktree is on ("" detached), head its HEAD, remote the branch on
// the lane's remote at head, without the prefix ("" none: not pushed, or a local-only lane).
type pushedRun struct{ branch, head, remote string }

// pushedElsewhere reads it off the run's worktree. nil: the work is where the task branch says (pushed to its own name, not pushed
// from it, nothing beyond the lane's base, or no worktree to read).
func (a *app) pushedElsewhere(lane, wt, taskBranch string) *pushedRun {
	if !fileExists(wt + "/.git") {
		return nil
	}
	base, prefix := a.c.t.baseOrMain(lane), a.c.t.get(lane, "base_ref_prefix")
	git := func(args ...string) (string, bool) {
		out, ok := gitRun(wt, nil, args...)
		return strings.TrimSpace(string(out)), ok
	}
	head, ok := git("rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if !ok {
		return nil
	}
	if _, merged := git("merge-base", "--is-ancestor", head, prefix+base); merged {
		return nil
	}
	tip, _ := git("rev-parse", "--verify", "--quiet", "refs/heads/"+taskBranch+"^{commit}") // "": no task branch here
	if tip != "" && head != tip {
		if _, behind := git("merge-base", "--is-ancestor", head, tip); behind {
			return nil
		}
	}
	p := pushedRun{head: head}
	p.branch, _ = git("symbolic-ref", "--quiet", "--short", "HEAD")
	if prefix != "" {
		refs, _ := git("for-each-ref", "--points-at", head, "--format=%(refname)", "refs/remotes/"+prefix)
		for _, ref := range strings.Fields(refs) {
			switch name := strings.TrimPrefix(ref, "refs/remotes/"+prefix); {
			case name == taskBranch:
				return nil
			case name == "HEAD" || name == base:
			case p.remote == "" || name == p.branch:
				p.remote = name
			}
		}
	}
	if p.remote == "" && (p.branch == taskBranch || head == tip) {
		return nil
	}
	return &p
}
