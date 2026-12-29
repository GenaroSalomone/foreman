package main

// A task re-tasked by `hw next` pushes another branch from the same worktree (2026-12-13): task/x is
// reviewed and pushed, task 2 pushes task/x2. OLD: every reader asked for task/x, so the fix was never reviewed.

import (
	"os"
	"strings"
	"testing"
)

// retasked is a product-lane build whose worktree moved to `branch` with one more commit after task/x was pushed; it returns that head.
func retasked(t *testing.T, branch string) (f *rvFix, head string) {
	t.Helper()
	f = newRvFix(t, map[string]string{"base_ref_prefix": "origin/"})
	f.build(t, "x", map[string]string{"src/a.go": rvLines(5, "l")}, rvGateBrief)
	wt := f.work + "/alpha/x"
	os.RemoveAll(wt)
	envGit(t, f.repo, "worktree", "add", "-q", wt, "task/x")
	vdWrite(t, wt+"/.hw/run1/receipt.jsonl", "", 0o644)
	envGit(t, f.repo, "update-ref", "refs/remotes/origin/main", "main")
	envGit(t, f.repo, "update-ref", "refs/remotes/origin/task/x", "task/x")
	if branch != "task/x" {
		envGit(t, wt, "checkout", "-q", "-b", branch)
	}
	rvCommit(t, wt, map[string]string{"src/b.go": rvLines(9, "b"), ".gitignore": ".hw\n"}, "task 2")
	return f, strings.TrimSpace(gitT(t, wt, "rev-parse", "HEAD"))
}

func TestReviewFollowsThePushedBranch(t *testing.T) {
	for _, c := range []struct{ name, local, remote string }{
		{"a new branch, pushed under its name", "task/x2", "task/x2"},
		{"the task branch, pushed under another name", "task/x", "task/x2"},
		{"a new branch, pushed under another name", "task/x2", "fix/other"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, head := retasked(t, c.local)
			envGit(t, f.repo, "update-ref", "refs/remotes/origin/"+c.remote, head)
			envGit(t, f.repo, "tag", "origin/"+c.remote, "main") // the short name resolves to the wrong commit
			if rc := f.review(t, "x", "--auto", "--dry-run"); rc != 0 || !strings.Contains(f.h.out.String(), "review-auto: dispatch") {
				t.Fatalf("rc %d: %s%s", rc, f.h.out.String(), f.h.err.String())
			}
			if said := strings.Contains(f.h.out.String(), "review-auto: pushed "); !said {
				t.Errorf("done-invoker is not told the run pushed elsewhere:\n%s", f.h.out.String())
			}
			if rc := f.review(t, "x"); rc != 0 {
				t.Fatalf("rc %d: %s", rc, f.h.err.String())
			}
			if r := rvReceipt(f, "x"); !strings.Contains(r, `"review_head","value":"`+head) || !strings.Contains(r, `"review_tier"`) {
				t.Errorf("the run's receipt lacks review_head=%s / review_tier:\n%s", head, r)
			}
			if args, _ := os.ReadFile(f.h.dir + "/hw.args"); !strings.Contains(string(args), "--base\n"+head+"\n") {
				t.Errorf("dispatch did not pin the commit from refs/remotes/origin/%s (%s):\n%s", c.remote, head, args)
			}
		})
	}
}

func TestReviewNamesEveryRefWhenNoBranchHoldsTheWork(t *testing.T) {
	for local, want := range map[string][]string{
		"task/x2": {"origin/task/x2", "origin/task/x", "every origin/* ref"},
		"task/x":  {"origin/task/x", "every origin/* ref"},
	} {
		f, _ := retasked(t, local)
		if rc := f.review(t, "x", "--dry-run"); rc == 0 {
			t.Fatalf("%s: an unpushed head was accepted: %s", local, f.h.out.String())
		}
		for _, w := range want {
			if !strings.Contains(f.h.err.String(), w) {
				t.Errorf("%s: the refusal does not name %q: %s", local, w, f.h.err.String())
			}
		}
	}
}

func TestReviewNamesTheLocalCommandWhenOriginBranchIsMissing(t *testing.T) {
	for _, branch := range []string{"task/x", "task/x2"} {
		t.Run(branch, func(t *testing.T) {
			f, head := retasked(t, branch)
			envGit(t, f.repo, "update-ref", "-d", "refs/remotes/origin/"+branch)
			want := "hw review alpha x --at " + head
			rc := f.review(t, "x", "--auto", "--dry-run")
			t.Logf("hw review rc=%d: %s%s", rc, f.h.out.String(), f.h.err.String())
			if rc != 1 || !strings.Contains(f.h.err.String(), "origin/"+branch+" is missing") || !strings.Contains(f.h.err.String(), "`"+want+"`") {
				t.Errorf("missing origin branch must refuse with the exact local command %q", want)
			}
			if !strings.Contains(f.h.out.String(), "review-auto: local-only "+want+"\n") {
				t.Error("the auto dispatch was not given the local command")
			}
			if rc := f.review(t, "x", "--at", head, "--dry-run"); rc != 0 || !strings.Contains(f.h.out.String(), "cut from "+head) {
				t.Errorf("the suggested command did not plan a review at the local SHA (rc %d): %s%s", rc, f.h.out.String(), f.h.err.String())
			}
		})
	}
}

func TestReviewOriginRefDecision(t *testing.T) {
	const own, other = "task/x2", "task/x"
	for _, c := range []struct {
		name                       string
		fixRound                   bool
		ownState, otherState, fake string
		want, staleRef             string
	}{
		{"own at head", false, "head", "stale", "", "dispatch", ""},
		{"own stale", false, "stale", "stale", "", "retry", own},
		{"stale own, parent at head", true, "stale", "head", "", "dispatch", ""},
		{"missing own, original at head", false, "missing", "head", "", "dispatch", ""},
		{"fix round, stale parent", true, "missing", "stale", "", "retry", other},
		{"fix round, both missing", true, "missing", "missing", "", "local-only", ""},
		{"re-task, stale original", false, "missing", "stale", "", "local-only", ""},
		{"re-task, both missing", false, "missing", "missing", "", "local-only", ""},
		{"tag only", false, "missing", "missing", "tag", "local-only", ""},
		{"branch only", false, "missing", "missing", "branch", "local-only", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, head := retasked(t, own)
			stale := strings.TrimSpace(gitT(t, f.repo, "rev-parse", other))
			task := "x"
			if c.fixRound {
				task = "x2"
				vdWrite(t, f.brain+"/alpha/briefs/x2.md", "---\nkind: build\nbase: task/x\nround_of: x\n---\n", 0o644)
				vdWrite(t, f.work+"/alpha/x2/.hw/run1/receipt.jsonl", `{"key":"review_base","value":"`+stale+`"}`+"\n", 0o644)
			}
			setRef := func(branch, state string) {
				ref := "refs/remotes/origin/" + branch
				switch state {
				case "head":
					envGit(t, f.repo, "update-ref", ref, head)
				case "stale":
					envGit(t, f.repo, "update-ref", ref, stale)
				default:
					envGit(t, f.repo, "update-ref", "-d", ref)
				}
			}
			setRef(own, c.ownState)
			setRef(other, c.otherState)
			if c.fake != "" {
				envGit(t, f.repo, c.fake, "origin/"+own, head)
			}

			rc := f.review(t, task, "--auto", "--dry-run")
			out, err := f.h.out.String(), f.h.err.String()
			dispatch := strings.Contains(out, "review-auto: dispatch")
			localOnly := strings.Contains(out, "review-auto: local-only ")
			t.Logf("hw review rc=%d: %s%s", rc, out, err)
			switch c.want {
			case "dispatch":
				if rc != 0 || !dispatch || localOnly {
					t.Error("expected automatic dispatch")
				}
			case "retry":
				if rc != 1 || dispatch || localOnly || !strings.Contains(err, "origin/"+c.staleRef+" is "+stale+" but the local head") {
					t.Error("expected a retryable refusal naming the stale push target")
				}
			case "local-only":
				want := "hw review alpha " + task + " --at " + head
				if rc != 1 || dispatch || !strings.Contains(err, "origin/"+own+" is missing") || !strings.Contains(err, "`"+want+"`") ||
					!strings.Contains(out, "review-auto: local-only "+want+"\n") {
					t.Errorf("expected permanent refusal and %q", want)
				}
			}
		})
	}
}

// The merge gate reads the head that was reviewed, so it needs no override. OLD: it read task/x and denied the approval of task/x2.
func TestMergeGateFollowsThePushedBranch(t *testing.T) {
	f, head := retasked(t, "task/x2")
	envGit(t, f.repo, "update-ref", "refs/remotes/origin/task/x2", head)
	g := &gateFix{rvFix: f, task: "x", rtask: "x-review-" + head[:7], head: head}
	g.review(t, "verdict: approve  head: "+head)
	fakeGH(t, g, `{"number":1,"isDraft":false,"headRefOid":"`+head+`"}`, "")
	herdr := t.TempDir()
	noHerdrObjects(herdr)
	t.Setenv("PATH", herdr+"/bin:"+os.Getenv("PATH"))
	f.a.args = []string{"alpha", "x"}
	f.h.run(func() { f.a.cmdDone() })
	if out := f.h.out.String(); !strings.Contains(out, "git merge --no-ff task/x2") || strings.Contains(out, "NOT MERGEABLE") {
		t.Errorf("hw done did not offer the reviewed branch:\n%s\n%s", out, f.h.err.String())
	}
}
