package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/proc"
)

const (
	GuardMutateJob    = "mutate-deny-repo-writes"
	GuardMutateSource = "core/internal/devtools/guardmutate.go"
	guardPython       = "setup/guards/deny_repo_writes.py"
	guardBatch        = "setup/guards/hook-batch.py"
	laneShim          = ".claude/hooks/deny-repo-writes.py"
)

type guardDriver string

const (
	decision   guardDriver = "decision"
	filesystem guardDriver = "filesystem"
)

type guardMutant struct {
	name, path, old, new string
	driver               guardDriver
}

// Late decision vectors go first so their runs overlap the rest. A shim arm
// derives its lane names from the guard, not from a second lane roster.
var guardMutants = []guardMutant{
	{"python-malformed-tool-input", guardPython, "    if not isinstance(tool_input, dict):", "    if False:", decision},
	{"batch-answers-allow", guardBatch, "    return {\"status\": status, \"stdout\": out.getvalue(), \"stderr\": err.getvalue()}", "    return {\"status\": 0, \"stdout\": \"\", \"stderr\": \"\"}", decision},
	{"shim-lane-name", laneShim, "", "", decision},
	{"copy-write-detection", guardPython, "rm|mv|cp|rsync|tee", "rm|mv|rsync|tee", filesystem},
	{"copy-destination-selection", guardPython, "    dest = operands[-1]", "    dest = operands[0]", filesystem},
	{"mv-both-ways", guardPython, "rm|mv|cp|rsync|tee", "rm|cp|rsync|tee", filesystem},
	{"install-destination", guardPython, "install|patch|sponge", "patch|sponge", decision},
	{"rsync-destination", guardPython, "rm|mv|cp|rsync|tee", "rm|mv|cp|tee", decision},
	{"python-cwd-boundary", guardPython, "if cand == root or cand.startswith(root + \"/\"):", "if False:", decision},
	{"fired-reason", guardPython, "the command names a protected root (%s)", "the command path", decision},
	{"shell-c-code", guardPython, "(?:bash|sh|zsh|dash|ksh|ash)", "(?:sh|zsh|dash|ksh|ash)", decision},
	{"python-resolution-gate", guardPython, "        resolved_token = _resolves_protected(cfg, no_heredoc)\n    resolved_path = _real(resolved_token) if resolved_token else None\n    # And of every word as the shell will see it: relative to the directory\n    # its own command runs in, variables and braces expanded, globs matched\n    # against the roots (see `_shell_segments`).\n    if not (names_protected or resolved_token):", "        resolved_token = None\n    resolved_path = None\n    if False:", decision},
	{"python-realpath", guardPython, "        real = _real(path)", "        real = path", decision},
	{"python-redirect-target", guardPython, "        if not _lands_outside_protected(cfg, t, cwd):\n            resolved = t if _is_abs(t) else _norm(_join(cwd or \".\", t))\n            if _is_abs(resolved):\n                resolved = _real(resolved)\n            return t, resolved\n    # AND AGAIN FROM WHERE EACH COMMAND REALLY RUNS, with its variables\n    # expanded (see `_shell_segments`). Only adds targets: every one above was\n    # already asked against the payload's cwd.\n    for seg in segs:", "        if False:\n            return t, t\n    for seg in ():", decision},
	{"python-escaped-quote", guardPython, "        if c == \"\\\\\" and i + 1 < n:", "        if False:", decision},
	{"python-unbalanced-quote", guardPython, "    return masked if balanced else text", "    return masked", decision},
	{"teardown-stays-lane-scoped", guardPython, "    cfg[\"roots\"] = tuple(roots)", "    cfg[\"roots\"] = tuple(roots); cfg[\"worktree_roots\"] = cfg[\"worktree_roots\"] or cfg[\"roots\"]", decision},
	{"python-heredoc-gate", guardPython, "if _names(root, no_heredoc) or _names(root, unescaped)\n                       or _names(root, no_heredoc_c) or _names(root, unescaped_c)), None)", "if _names(root, probe) or _names(root, re.sub(r\"\\\\(.)\", r\"\\1\", probe))), None)", decision},
	{"python-content-only-honesty", guardPython, "        and ((named_root is not None and named_root not in masked", "        and False and ((named_root is not None and named_root not in masked", decision},
	{"python-heredoc-body-is-live", guardPython, "    r\"(?:bash|sh|zsh|dash|ksh|ash|xargs|patch|ed|ex|\"", "    r\"(?:bash|sh|zsh|dash|ksh|ash|\"", decision},
	{"python-redirect-states-destination", guardPython, "                    \"redirect's destination resolves to %s (written as \"", "                    \"redirect target is protected: %s (spelled as \"", decision},
	{"python-content-only-preservation-pointer", guardPython, "                    \"as this trigger. If you are instead trying to PRESERVE \"", "                    \"as this trigger. If you are instead trying to sleep \"", decision},
	{"python-same-tree-identity", guardPython, "    return any(_same_tree(cfg, cand) for cand in cands)", "    return False", decision},
	{"python-segment-gate", guardPython, "        seg_hit = _segments_resolve_protected(cfg, segs)", "        seg_hit = None", decision},
	{"python-segment-redirect", guardPython, "            landed = _word_lands(cfg, value, seg[\"cwd\"], bare=True)", "            landed = None", decision},
	{"python-segment-cd", guardPython, "        cds_into_protected = any(", "        cds_into_protected = False and any(", decision},
	{"python-local-assignment", guardPython, "                self.local[name] = rhs", "                pass", decision},
	{"python-brace", guardPython, "    for v in _brace(value):", "    for v in [value]:", decision},
	{"python-glob", guardPython, " or (_GLOB_CHARS.search(v) and _glob_lands(cfg, _norm(p))):", ":", decision},
	{"python-find-writes", guardPython, "        for m in FIND_WRITES.finditer(masked)", "        for m in FIND_WRITES.finditer(\"\")", decision},
	{"python-keyword-skip", guardPython, "                              or words[k][0] in skip):", "                              or False):", decision},
	{"python-dash-c-nesting", guardPython, "        if name in _SHELLS:", "        if False:", decision},
	{"python-eval-nesting", guardPython, "        elif name == \"eval\":", "        elif False:", decision},
	{"python-line-continuation", guardPython, "    copies = _join_continuations(no_heredoc)", "    copies = [no_heredoc]", decision},
	{"python-comment-ends-continuation", guardPython, "        elif quote is None and c == \"#\" and (not out or out[-1][-1] in _WORD_START):", "        elif False:", decision},
	{"python-blind-join-too", guardPython, "    return [aware] if blind == aware else [aware, blind]", "    return [aware]", decision},
	{"python-mask-each-copy", guardPython, "    masked = _COPY_BOUNDARY.join(_mask_copy(c) for c in copies)", "    masked = _mask_copy(_COPY_BOUNDARY.join(copies))", decision},
	{"python-eval-body-unmasked", guardPython, "or (has_eval and _EVAL_ARGS.search(text[:quote_start]))", "or False", decision},
	{"python-bare-word", guardPython, "                    landed = v and _word_lands(cfg, v, d, bare=True)", "                    landed = v and _word_lands(cfg, v, d)", decision},
	{"python-nested-redirect-gate", guardPython, "    if REDIRECT.search(masked) or any(seg[\"redirects\"] for seg in segs):", "    if REDIRECT.search(masked):", decision},
	{"python-env-cd-moves-cwd", guardPython, "        ck = _head_index(words)", "        ck = _head_index(words, _SKIP_WORDS)", decision},
	{"python-start-cwd-ask", guardPython, "        if seg.get(\"start\") and seg[\"start\"] != seg[\"cwd\"]:", "        if False:", decision},
	{"python-wrapper-runners", guardPython, "nohup|sudo|time|timeout|nice", "nohup", decision},
	{"python-wrapper-keywords", guardPython, "\\{|!|if|then|else|elif|do|while|until", "\\{|!", decision},
	{"python-shell-option-cluster", guardPython, "_C_FLAG = r\"(?:-[A-Za-z]*c|<<<)\"", "_C_FLAG = r\"(?:-c|<<<)\"", decision},
	{"python-shell-here-string", guardPython, "_C_FLAG = r\"(?:-[A-Za-z]*c|<<<)\"", "_C_FLAG = r\"(?:-[A-Za-z]*c)\"", decision},
	{"python-shell-piped", guardPython, "or (has_pipe and _PIPED_TO_SHELL.match(text, i + 1))", "or False", decision},
	{"python-git-unnamed-verbs", guardPython, "symbolic-ref|pull|fetch|clone|init|filter-branch|update-index|repack|", "symbolic-ref|", decision},
	{"python-git-compound-verbs", guardPython, "r\"update|expire\"", "r\"zzupdate|zzexpire\"", decision},
	{"python-git-worktree-verbs", guardPython, "(?:add|remove|prune|move|lock|unlock|repair)(?![\\w-])\")", "(?:add|remove|prune)(?![\\w-])\")", decision},
	{"python-git-branch-force", guardPython, "\"-[dDmMfcC](?![\\w-])\")", "\"-[dDmM](?![\\w-])\")", decision},
	{"python-git-branch-flag-position", guardPython, "return any(_GIT_BRANCH_MUTATOR.match(t) for t in toks[i + 1:])", "return bool(_GIT_BRANCH_MUTATOR.match(nxt))", decision},
	{"python-inplace-flag-cluster", guardPython, "[nEerszuplawy0-9]*i|-in-place\\b", "i", decision},
	{"python-inplace-long-form", guardPython, "[nEerszuplawy0-9]*i|-in-place\\b", "[nEerszuplawy0-9]*i", decision},
	{"python-inplace-sort-output", guardPython, "|sort\\b[^|;&]*\\s-(?:[A-Za-z]*o\\b|-output\\b))", ")", decision},
	{"python-inplace-yq", guardPython, "(?:sed|perl|gawk|awk|yq)", "(?:sed|perl|gawk|awk)", decision},
	{"python-awk-quoted-redirect", guardPython, "inplace = INPLACE.search(masked) or _awk_redirect(segs)", "inplace = INPLACE.search(masked)", decision},
	{"python-awk-line-level-words", guardPython, "words = [value for seg in segs for value, _ in seg[\"words\"]]", "words = [value for value, _ in segs[-1][\"words\"]]", decision},
	{"python-awk-line-level-print", guardPython, "map(_AWK_PRINT_REDIRECT.search, words)", "map(_AWK_PRINT_REDIRECT.search, words[:1])", decision},
	{"python-awk-nesting-kept", guardPython, "self.segs.append({\"words\": [(text, text)], \"redirects\": [],", "self.segs.append({\"words\": [], \"redirects\": [],", decision},
	{"python-teardown-branch-names", guardPython, "(?P<br>[\\w@%+=:,./~-]+(?:\\s+[\\w@%+=:,./~-]+)*)", "(?P<br>[^;|&]+?)", decision},
	{"python-teardown-worktree-path", guardPython, "(?P<wt>[\\w@%+=:,./~\"'-]+)", "(?P<wt>[^\\s;|&]+)", decision},
	{"python-teardown-c-path", guardPython, "(?P<c>[\\w@%+=:,./~\"'-]+)", "(?P<c>[^\\s;|&]+)", decision},
}

func GuardMutate(root string, out io.Writer) (status int) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	interrupted := make(chan os.Signal, 1)
	go func() {
		sig := <-signals
		cancel()
		interrupted <- sig
	}()
	defer func() {
		signal.Stop(signals)
		close(signals)
		if sig := <-interrupted; sig != nil {
			status = 128 + int(sig.(syscall.Signal))
		}
	}()

	fail := func(err error) int {
		fmt.Fprintln(out, "not ok - "+GuardMutateJob+":", err)
		return 1
	}
	art := os.Getenv("HW_ARTIFACTS")
	if art != "" {
		if err := os.MkdirAll(art, 0o700); err != nil {
			return fail(err)
		}
	}
	base, err := os.MkdirTemp(art, "deny-repo-writes-mutants.")
	if err != nil {
		return fail(err)
	}
	if art == "" {
		defer os.RemoveAll(base)
	}
	files, lanes, err := guardInputs(ctx, root)
	if err != nil {
		return fail(err)
	}
	// The exported brain has only one non-root lane. Swap that shim with
	// brain in the export, or with the next non-root lane in the live tree.
	if len(lanes) == 0 {
		return fail(fmt.Errorf("shim-lane-name: the lane table has no lane besides brain"))
	}
	other := "brain"
	if len(lanes) > 1 {
		other = lanes[1]
	}
	probe := filepath.Join(base, "case-probe")
	if err := os.Mkdir(probe, 0o700); err != nil {
		return fail(err)
	}
	_, err = os.Stat(filepath.Join(base, "CASE-PROBE"))
	if err != nil && !os.IsNotExist(err) {
		return fail(err)
	}
	mutants := make([]guardMutant, 0, len(guardMutants))
	for _, m := range guardMutants {
		if m.path == laneShim {
			m.path = filepath.Join(lanes[0], laneShim)
			m.old, m.new = fmt.Sprintf("LANE = %q", lanes[0]), fmt.Sprintf("LANE = %q", other)
		}
		if m.name == "python-same-tree-identity" && os.IsNotExist(err) {
			fmt.Fprintln(out, "skip - mutant python-same-tree-identity: this filesystem is case-sensitive, so no case-variant spelling names the protected tree")
			continue
		}
		mutants = append(mutants, m)
	}
	run := guardMutationRun{root: root, base: base, files: files, exec: func(script string, env []string) proc.ExtResult {
		cmd := exec.CommandContext(ctx, "node", script)
		cmd.Env = env
		cmd.WaitDelay = 2 * time.Second // a descendant must not keep the output pipe open after cancellation
		body, err := cmd.CombinedOutput()
		return proc.ExtResult{Out: string(body), RC: proc.DoneExit(err)}
	}}
	return run.report(ctx, mutants, 4, out)
}

func guardInputs(ctx context.Context, root string) (map[string]string, []string, error) {
	body, err := exec.CommandContext(ctx, "python3", "-I", "-B", "-c", `import json, sys
sys.path.insert(0, sys.argv[1])
from deny_repo_writes import LANES
print(json.dumps([lane for lane in LANES if lane != "brain"]))`, filepath.Join(root, "setup/guards")).Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return nil, nil, fmt.Errorf("cannot read guard lane table (exit %d): %s", proc.ExitStatus(err), strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, nil, fmt.Errorf("cannot read guard lane table: %w", err)
	}
	var lanes []string
	if err := json.Unmarshal(body, &lanes); err != nil {
		return nil, nil, fmt.Errorf("cannot decode guard lane table: %w", err)
	}
	paths := []string{guardPython, guardBatch, "setup/guards/deny_repo_writes_ask.py",
		"setup/guards/deny-repo-writes-vectors.json", "guards.json", "projects.json", laneShim}
	for _, lane := range lanes {
		if lane == "." || !filepath.IsLocal(lane) || filepath.Base(lane) != lane {
			return nil, nil, fmt.Errorf("invalid guard lane: %q", lane)
		}
		paths = append(paths, filepath.Join(lane, laneShim))
	}
	files := make(map[string]string, len(paths))
	for _, path := range paths {
		body, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return nil, nil, err
		}
		files[path] = string(body)
	}
	return files, lanes, nil
}

type guardMutationRun struct {
	root, base string
	files      map[string]string
	exec       func(script string, env []string) proc.ExtResult
}

// Nothing in files is writable by a driver. Each worker materializes its own
// tree in a newly allocated directory; only the mutated bytes go there.
func (r guardMutationRun) one(m guardMutant) (string, error) {
	body := r.files[m.path]
	if count := strings.Count(body, m.old); count != 1 {
		return "", fmt.Errorf("expected exactly one replacement for %q, got %d", m.old, count)
	}
	dir := filepath.Join(r.base, m.name)
	brain := filepath.Join(dir, "brain")
	for path, contents := range r.files {
		if path == m.path {
			contents = strings.Replace(body, m.old, m.new, 1)
		}
		dest := filepath.Join(brain, path)
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(dest, []byte(contents), 0o600); err != nil {
			return "", err
		}
	}
	env := append(os.Environ(), "DENY_GUARD_ROOT="+brain)
	suffix := "-filesystem"
	if m.driver != filesystem {
		// The driver may be killed before its own cleanup, even with caller-owned artifacts.
		scratch, err := os.MkdirTemp(dir, "scratch.")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(scratch)
		suffix, env = "", append(env, "TMPDIR="+scratch, "DENY_GUARD_FAIL_FAST=1")
	} else {
		env = append(env, "TMPDIR="+dir)
	}
	judged := r.exec(filepath.Join(r.root, "setup/guards/test-deny-repo-writes"+suffix+".mjs"), env)
	if err := os.WriteFile(filepath.Join(dir, string(m.driver)+".txt"), []byte(judged.Out), 0o600); err != nil {
		return "", err
	}
	if judged.RC == 0 {
		return "", fmt.Errorf("survived")
	}
	lines := strings.Split(strings.TrimSuffix(judged.Out, "\n"), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "not ok - ") {
			return fmt.Sprintf("killed by %s test (%s)", m.driver, line), nil
		}
	}
	return "", fmt.Errorf("VACUOUS: the %s driver exited %d but printed no failing assertion, so the mutated line may never have run — tail: %s",
		m.driver, judged.RC, strings.Join(lines[max(0, len(lines)-3):], " "))
}

func (r guardMutationRun) report(ctx context.Context, mutants []guardMutant, jobs int, out io.Writer) int {
	type result struct {
		evidence string
		err      error
	}
	results := make([]result, len(mutants))
	proc.ForEachWide(min(jobs, len(mutants)), len(mutants), func(i int) {
		if ctx.Err() == nil {
			results[i].evidence, results[i].err = r.one(mutants[i])
		}
	})
	if ctx.Err() != nil {
		return 1 // GuardMutate returns the actual signal status after cleanup.
	}
	for i, res := range results {
		if res.err != nil {
			fmt.Fprintf(out, "not ok - mutant %s %v\n", mutants[i].name, res.err)
			return 1
		}
		fmt.Fprintf(out, "ok - mutant %s %s\n", mutants[i].name, res.evidence)
	}
	return 0
}
