package verdict

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const zero = "0000000000000000000000000000000000000000"

type ref struct{ local, sha, remoteRef, remoteSHA string }

// DecidePush decides a push from the ref list git hands pre-push. Whatever it cannot read refuses.
func DecidePush(repo Repo, remote string, refs io.Reader) (allowed bool, report string) {
	var out strings.Builder
	say := func(format string, a ...any) { fmt.Fprintf(&out, "pre-push: "+format+"\n", a...) }
	refuse := func(format string, a ...any) (bool, string) {
		say(format, a...)
		return false, out.String()
	}
	var pushed []ref
	lines := bufio.NewScanner(refs)
	for lines.Scan() {
		f := strings.Fields(lines.Text())
		if len(f) == 0 {
			continue
		}
		if len(f) != 4 || !hex40.MatchString(f[1]) || !hex40.MatchString(f[3]) {
			return refuse("refusing: cannot read the ref line %q", lines.Text())
		}
		if f[1] != zero { // a delete publishes nothing
			pushed = append(pushed, ref{f[0], f[1], f[2], f[3]})
		}
	}
	if err := lines.Err(); err != nil {
		return refuse("refusing: cannot read the ref list: %v", err)
	}

	var attributed strings.Builder
	for _, r := range pushed {
		raw, err := repo.Git("log", "--format=%x00%H%x00%s%x00%B", r.sha, "--not", "--remotes="+remote)
		if err != nil {
			return refuse("refusing: cannot list the commits %s would publish, so their messages were not checked: %v", r.local, err)
		}
		f := strings.Split(raw, "\x00")
		for i := 1; i+2 < len(f); i += 3 {
			if bad := Offending(f[i+2]); len(bad) > 0 {
				fmt.Fprintf(&attributed, "    %s  %s\n        %s\n", f[i], f[i+1], strings.Join(bad, "\n        "))
			}
		}
	}
	if attributed.Len() > 0 {
		return refuse("refusing: these new commits carry AI attribution as a TRAILER (column 1; an indented quotation passes).\n%sRebuild the messages, keeping the trees:\n%sIf you are certain: git push --no-verify", attributed.String(), Recipe)
	}

	common, err := repo.CommonDir()
	if err != nil {
		return refuse("refusing: %v", err)
	}
	s := Store{Common: common, Paths: LoadPaths(repo, "main")}
	var missing strings.Builder
	for _, r := range pushed {
		tree, err := repo.Git("rev-parse", "--verify", r.sha+"^{tree}")
		if err != nil {
			return refuse("refusing: %s has no tree git can read: %v", r.local, err)
		}
		base := r.remoteSHA
		if base == zero {
			if base, err = newestOutsideTasks(repo, remote); err != nil {
				return refuse("refusing: %v", err)
			}
		}
		if base != "" {
			// a base git cannot read (a forced push of unknown history) asks for a verdict
			if paths, ok, err := s.Paths.OnlyDocs(base, tree, Docs|Notes); err == nil && ok {
				say("%s changes only lane documentation or release notes (%d paths): no verdict needed.", r.local, len(paths))
				continue
			}
		}
		a, err := s.Covers(tree, Fast, Docs|Notes)
		switch {
		case err != nil:
			return refuse("refusing %s: %v", r.local, err)
		case a.How == "exact":
			say("%s has a verdict of its exact tree (gate=%s).", r.local, a.By.Get("gate"))
		case a.OK():
			say("%s differs only in %s from tree %s (commit %s), which has a full verdict: %s", r.local, a.How, a.Tree, a.By.Get("commit"), strings.Join(a.Paths, ", "))
		default:
			fmt.Fprintf(&missing, "    %s  %s  (tree %s; %s)\n%s", r.local, r.sha, tree, a.Why, s.ahead(remote, r))
		}
	}
	if missing.Len() > 0 {
		return refuse("no verdict for what you are about to push to '%s'.\n%sRun it, then push again:  HW_TEST_GATE=fast bash setup/test-hw\nIf you are certain: git push --no-verify", remote, missing.String())
	}
	if len(pushed) == 0 {
		say("nothing new is pushed to '%s': nothing to check.", remote)
	}
	return true, out.String()
}

// newestOutsideTasks is the newest commit the remote has on a branch that is not task/*, which may stand on a fast verdict
// alone; "" when it has none.
func newestOutsideTasks(repo Repo, remote string) (string, error) {
	raw, err := repo.Git("for-each-ref", "--format=%(committerdate:unix) %(objectname) %(refname)", "refs/remotes/"+remote+"/")
	if err != nil {
		return "", err
	}
	newest, at := "", int64(-1)
	for _, l := range strings.Split(raw, "\n") {
		f := strings.Fields(l)
		if len(f) != 3 || strings.HasPrefix(f[2], "refs/remotes/"+remote+"/task/") {
			continue
		}
		if t, err := strconv.ParseInt(f[0], 10, 64); err == nil && t > at {
			newest, at = f[1], t
		}
	}
	return newest, nil
}

// ahead names the verified commits that contain what was refused, so nobody pays a run that exists. It only diagnoses.
func (s Store) ahead(remote string, r ref) string {
	found, err := s.usable(Full)
	if err != nil {
		return ""
	}
	var out strings.Builder
	for _, c := range found {
		commit := c.v.Get("commit")
		if !hex40.MatchString(commit) || commit == r.sha {
			continue
		}
		if _, err := s.Paths.Repo.Git("merge-base", "--is-ancestor", r.sha, commit); err != nil {
			continue
		}
		on, _ := s.Paths.Repo.Git("for-each-ref", "--count=3", "--contains", commit, "--format=%(refname:short)", "refs/heads")
		if on == "" {
			on = "no local branch"
		}
		fmt.Fprintf(&out, "    %s is BEHIND a verified commit %s (on %s): push that one:  git push %s %s:%s\n",
			r.local, commit, strings.ReplaceAll(on, "\n", ","), remote, commit, r.remoteRef)
	}
	return out.String()
}
