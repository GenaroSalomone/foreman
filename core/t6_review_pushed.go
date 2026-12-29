package main

import "strings"

// reviewRemoteHeads indexes only actual tracking refs; short revision names can resolve local branches or tags.
func reviewRemoteHeads(checkout, prefix string) map[string]string {
	if prefix == "" {
		return nil
	}
	namespace := "refs/remotes/" + prefix
	out, _ := gitRun(checkout, nil, "for-each-ref", "--format=%(refname) %(objectname)", namespace)
	heads := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if ref, head, ok := strings.Cut(line, " "); ok {
			if name, ok := strings.CutPrefix(ref, namespace); ok {
				heads[name] = head
			}
		}
	}
	return heads
}

// pushedRun is a run whose work is not on its task branch: a task re-tasked by `hw next` pushed task/x2 from task/x's worktree
// (2026-12-13). branch is what the worktree is on ("" detached), head its HEAD, remote the branch on
// the lane's remote at head, without the prefix ("" none: not pushed, or a local-only lane).
type pushedRun struct{ branch, head, remote string }

// pushedElsewhere reads it off the run's worktree. nil: the work is where the task branch says (pushed to its own name, not pushed
// from it, nothing beyond the lane's base, or no worktree to read). Review dispatch passes its tracking-ref snapshot;
// close has no snapshot and needs only the exact base ref and, if it gets that far, refs at the worktree head.
func (a *app) pushedElsewhere(lane, wt, taskBranch string, remotes map[string]string) *pushedRun {
	if !fileExists(wt + "/.git") {
		return nil
	}
	base, prefix := a.c.T.BaseOrMain(lane), a.c.T.Get(lane, "base_ref_prefix")
	git := func(args ...string) (string, bool) {
		out, ok := gitRun(wt, nil, args...)
		return strings.TrimSpace(string(out)), ok
	}
	head, ok := git("rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if !ok {
		return nil
	}
	baseRef := base
	if remotes != nil {
		baseRef = remotes[base]
	} else if prefix != "" {
		baseRef = "refs/remotes/" + prefix + base
	}
	if _, merged := git("merge-base", "--is-ancestor", head, baseRef); merged {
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
	if remotes == nil && prefix != "" {
		namespace := "refs/remotes/" + prefix
		refs, _ := git("for-each-ref", "--points-at", head, "--format=%(refname)", namespace)
		remotes = make(map[string]string)
		for _, ref := range strings.Fields(refs) {
			if name, ok := strings.CutPrefix(ref, namespace); ok {
				remotes[name] = head
			}
		}
	}
	if head == tip && remotes[taskBranch] == head {
		return nil // the original branch already holds the head locally as well as remotely
	}
	for name, tip := range remotes {
		if tip != head || name == "HEAD" || name == base {
			continue
		}
		if name == p.branch || p.remote == "" || (p.remote != p.branch && name < p.remote) {
			p.remote = name
		}
	}
	if p.remote == "" && (p.branch == taskBranch || head == tip) {
		return nil
	}
	return &p
}
