package main

// What `hw reap` and `hw done` share beside the verdict engine (t4_reap_wt.go): the AGENTS.md block `next dev` rewrites, a
// git call and the shell glob. The dry run of reap is the --apply run without its removals (t4_reap.go), not a second survey.

import (
	"hwcore/internal/runstate"
	"os"
	"regexp"
	"strings"

	"hwcore/internal/proc"
)

// A TRACKED AGENTS.md THAT `next dev` REWROTE (bin/hw _wt_agents_block_only): excused only while the diff of the file is
// ONE insertion that is exactly the block between these markers, blank lines around it aside.
const (
	agentsBlockBegin = "<!-- BEGIN:nextjs-agent-rules -->"
	agentsBlockEnd   = "<!-- END:nextjs-agent-rules -->"
	agentsModified   = " M AGENTS.md"
)

// agentsBlockOnly reads `git diff --unified=0 -- AGENTS.md`: a header, one hunk that removes nothing, and added lines
// that are the block and nothing else.
func agentsBlockOnly(diff string) bool {
	st, hunks := 0, 0 // 0 header, 1 before BEGIN, 2 inside, 3 after END
	hunkRE := regexp.MustCompile(`^@@ -[0-9]+,0 \+[0-9]+(,[0-9]+)? @@`)
	for _, l := range strings.Split(strings.TrimSuffix(diff, "\n"), "\n") {
		if st == 0 {
			switch {
			case hunkRE.MatchString(l):
				hunks++
				st = 1
			case strings.HasPrefix(l, "diff --git ") || strings.HasPrefix(l, "index ") || strings.HasPrefix(l, "--- ") || strings.HasPrefix(l, "+++ "):
			default:
				return false
			}
			continue
		}
		if !strings.HasPrefix(l, "+") {
			return false
		}
		switch st {
		case 1:
			if l == "+" {
				continue
			}
			if l != "+"+agentsBlockBegin {
				return false
			}
			st = 2
		case 2:
			if l == "+"+agentsBlockEnd {
				st = 3
			} else if l == "+"+agentsBlockBegin {
				return false
			}
		case 3:
			if l != "+" { // # MUTATION-ANCHOR: 865-G39
				return false
			}
		}
	}
	return st == 3 && hunks == 1
}

// statusWithoutAgentsBlock drops the ` M AGENTS.md` line of a `git status --porcelain` when that change is only the block;
// diffOf runs the `git diff` (only asked when the line is there).
func statusWithoutAgentsBlock(status string, diffOf func() string) (string, bool) {
	lines := strings.Split(status, "\n")
	has := false
	for _, l := range lines {
		has = has || l == agentsModified
	}
	if !has || !agentsBlockOnly(diffOf()) { // # MUTATION-ANCHOR: 865-G40
		return status, false
	}
	var keep []string
	for _, l := range lines {
		if l != agentsModified {
			keep = append(keep, l)
		}
	}
	return bashSub(strings.Join(keep, "\n")), true
}

// gitRC is `git -C dir <args> 2>/dev/null`: stdout, and the exit status.
func gitRC(dir string, args ...string) (string, int) {
	r := proc.ExtRun(proc.ExtCall{Name: "git", Args: append([]string{"-C", dir}, args...)})
	return r.Out, r.RC
}

// shellGlobMatch is `case $s in $pat)`: * matches anything including a slash, ? one character, [..] a class.
func shellGlobMatch(pat, s string) bool {
	var sb strings.Builder
	sb.WriteString("^")
	for i := 0; i < len(pat); i++ {
		switch c := pat[i]; c {
		case '*':
			sb.WriteString("(?s:.*)")
		case '?':
			sb.WriteString("(?s:.)")
		case '[':
			j := i + 1
			if j < len(pat) && (pat[j] == '!' || pat[j] == '^') {
				j++
			}
			if j < len(pat) && pat[j] == ']' {
				j++
			}
			for j < len(pat) && pat[j] != ']' {
				j++
			}
			if j >= len(pat) {
				sb.WriteString(regexp.QuoteMeta("["))
				continue
			}
			class := pat[i+1 : j]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			sb.WriteString("[" + class + "]")
			i = j
		case '\\':
			if i+1 < len(pat) {
				i++
				sb.WriteString(regexp.QuoteMeta(string(pat[i])))
			}
		default:
			sb.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	sb.WriteString("$")
	re, err := regexp.Compile(sb.String())
	return err == nil && re.MatchString(s)
}

// ignoredRels: the ignored paths of `git status --porcelain -z --ignored`. Without -z git quotes a name with a space or a non-ASCII
// byte, and the quoted name matches nothing on disk.
func ignoredRels(statusZ string) []string {
	var rels []string
	for _, e := range strings.Split(statusZ, "\x00") {
		if strings.HasPrefix(e, "!! ") {
			rels = append(rels, strings.TrimSuffix(e[3:], "/"))
		}
	}
	return rels
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// cwdsHold is `lsof -a -d cwd -Fn` read with awk: some process has its cwd at real or under it. ok is false when
// lsof could not answer (failed and printed nothing).
func cwdsHold(real string) (held, ok bool) {
	out, rc := reapApplyOut("lsof", "-Fn", "-a", "-d", "cwd")
	if rc != 0 && out == "" {
		return false, false
	}
	d := "n" + real
	for _, l := range strings.Split(out, "\n") {
		if l == d || strings.HasPrefix(l, d+"/") {
			return true, true
		}
	}
	return false, true
}

// runReported is _run_reported: the newest run of the dir carries its current task's done marker, was not reopened
// and is not a BLOCKED report still waiting for a ruling.
func runReported(dir string) bool {
	ids := RunIDs(dir + "/.hw")
	if len(ids) == 0 {
		return false
	}
	newest := dir + "/.hw/" + ids[0]
	return isFile(doneMarker(newest)) && !isFile(runstate.Current(newest)+"/reopened") && !isFile(runstate.Current(newest)+"/blocked-waiting")
}
