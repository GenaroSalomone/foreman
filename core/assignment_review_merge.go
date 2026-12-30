package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/proc"
	"hwcore/invokers"
)

const reviewMergeInterval = 10 * time.Minute

var reviewGitHubOrigin = regexp.MustCompile(`^(?:https://github\.com/|ssh://git@github\.com(?:-[A-Za-z0-9_-]+)?/|git@github\.com(?:-[A-Za-z0-9_-]+)?:)([A-Za-z0-9_-]+/[A-Za-z0-9_.-]+)$`)

func assignmentReviewRepo(checkout, prefix string) string {
	if prefix != "origin/" {
		return "" // origin does not serve the configured base
	}
	out, ok := assignmentEvidenceGit(checkout, nil, "remote", "get-url", "--all", "origin")
	if match := reviewGitHubOrigin.FindStringSubmatch(strings.TrimSpace(string(out))); ok && match != nil {
		repo := strings.TrimSuffix(match[1], ".git")
		if _, name, _ := strings.Cut(repo, "/"); name != "" && name != "." && name != ".." {
			return repo
		}
	}
	return ""
}

func assignmentReviewPR(checkout, gh, repo, base, head string, timeout time.Duration) string {
	// Query PRs associated with this commit, not the branch name or a window
	// of recent repository PRs. Association alone does not prove a merge.
	args := []string{"api", "--hostname", "github.com", "repos/" + repo + "/commits/" + head + "/pulls", "--paginate", "--jq",
		`.[] | [.state, .head.sha, .base.ref, .base.repo.full_name, .number, .merge_commit_sha, .merged_at] | @tsv`}
	res := proc.ExtRun(proc.ExtCall{Dir: checkout, Name: gh, Args: args, Timeout: timeout})
	if res.RC != 0 {
		return ""
	}
	for _, line := range strings.Split(res.Out, "\n") {
		p := strings.Split(line, "\t")
		if len(p) != 7 || p[0] != "closed" || p[1] != head || p[2] != base || !strings.EqualFold(p[3], repo) {
			continue
		}
		number, err := strconv.Atoi(p[4])
		at, whenErr := time.Parse(time.RFC3339Nano, p[6])
		if err == nil && number > 0 && len(p[5]) == 40 && shaBase.MatchString(p[5]) && whenErr == nil && !at.IsZero() {
			return fmt.Sprintf("PR #%d merged: head %s, merge commit %s, mergedAt %s, base %s in %s", number, head, p[5], p[6], base, repo)
		}
	}
	return ""
}

// Failure also consumes the existing lane-wide query interval. No PR data is
// stored here and concurrent cockpit processes cannot spend the same interval.
func reviewMergeMayQuery(brain, lane string, now time.Time) bool {
	claimed := false
	err := assignmentFileTxn(brain, lane, ".review-merge-beat", true, func(raw []byte) ([]byte, error) {
		last, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(raw)))
		if claimed = !now.Before(last.Add(reviewMergeInterval)); !claimed {
			return nil, nil
		}
		return []byte(now.Format(time.RFC3339Nano)), nil
	})
	return err == nil && claimed
}

// Only the asynchronous status beat looks up merge evidence. Snapshot and
// change the legacy book under its own lock, but never hold it across GitHub.
func (a *app) reconcileReviewMerges(lane string, now time.Time) error {
	brain := a.c.Brain
	if a.getenv("HW_CORE_READONLY") == "1" || !assignmentLanePath(brain, lane) || obligationEnabled(brain, lane) {
		return nil
	}
	verdicts := assignmentReviewVerdicts(brain, lane, a.getenv)
	pending := map[string]invokers.AssignmentReviewVerdict{}
	if err := assignmentTxn(brain, lane, len(verdicts) != 0, func(b assignmentBook) (bool, error) {
		dirty := assignmentReconcileReviews(b, verdicts)
		group := b[assignmentApprovedReviews]
		if group != nil {
			for key, i := range group.Items {
				if i != nil && i.State == "pending" && i.Review != nil && i.Review.Verdict == "approve" {
					pending[key] = *i.Review
					if mark := group.Escalated[key]; mark.matches(i) && len(mark.Head) > len(i.Review.Head) {
						i.Review.Head, dirty = mark.Head, true
						pending[key] = *i.Review
					}
				}
			}
		}
		return dirty, nil
	}); err != nil || len(pending) == 0 {
		return err
	}
	checkout, base := a.c.Checkout(lane), a.c.T.BaseOrMain(lane)
	prefix := a.c.T.Get(lane, "base_ref_prefix")
	ref := "refs/heads/" + base
	if prefix != "" {
		ref = "refs/remotes/" + prefix + base
	}
	out, _ := assignmentEvidenceGit(checkout, nil, "rev-parse", "--verify", ref+"^{commit}")
	baseHead := strings.TrimSpace(string(out))
	type mergeProof struct{ head, evidence string }
	proofs := map[string]mergeProof{}
	queries := map[string][]string{}
	for key, review := range pending {
		head := assignmentCommitName(checkout, review.Head)
		if assignmentBaseIncludes(checkout, head, baseHead) {
			proofs[key] = mergeProof{head, "approved head " + head + " is an ancestor of " + ref + " at " + baseHead}
		} else if head != "" {
			queries[head] = append(queries[head], key)
		}
	}
	var repo string
	if len(queries) != 0 {
		repo = assignmentReviewRepo(checkout, prefix)
	}
	if repo != "" && reviewMergeMayQuery(brain, lane, now) {
		gh := orDefaultStr(a.getenv("HW_GH"), "gh")
		deadline := time.Now().Add(40 * time.Second) // leave time to save proofs within the cockpit's 60s beat
		for head, keys := range queries {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			if proof := assignmentReviewPR(checkout, gh, repo, base, head, min(remaining, 10*time.Second)); proof != "" {
				for _, key := range keys {
					proofs[key] = mergeProof{head, proof}
				}
			}
		}
	}
	if len(proofs) == 0 {
		return nil
	}
	return assignmentTxn(brain, lane, false, func(b assignmentBook) (bool, error) {
		group := b[assignmentApprovedReviews]
		if group == nil {
			return false, nil
		}
		dirty := false
		for key, proof := range proofs {
			i := group.Items[key]
			if i == nil || i.State != "pending" || i.Review == nil || *i.Review != pending[key] {
				continue
			}
			i.Review.Head = proof.head
			if i.Results == nil {
				i.Results = map[string]string{}
			}
			i.Results[assignmentDigest(proof.evidence)] = proof.evidence
			i.Reservation = nil
			delete(group.Escalated, key)
			group.move(i, "done")
			dirty = true
		}
		return dirty, nil
	})
}
