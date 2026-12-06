package main

// `hw worktrees` (cmd_worktrees, bin/hw:9740, and _wt_occupants, bin/hw:8961):
// the audit of where each repo lane's worktrees live. It reads herdr to learn
// who is working in a stray worktree, and moves a free one only under --migrate.

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// occupants is _wt_occupants: the three-valued answer. observed is false when
// herdr could not say, and why names what failed; empty-and-observed means nobody.
type occupancy struct {
	list     string
	observed bool
	why      string
}

type occupantsReader struct {
	h   herdrClient
	win bool // compare paths the way bash does under msys/cygwin: one spelling, through realpath
}

func trimTR(s string, n int) string { // tr '\n' ' ' | cut -c1-N
	s = strings.ReplaceAll(s, "\n", " ")
	if utf8.RuneCountInString(s) > n {
		r := []rune(s)
		s = string(r[:n])
	}
	return s
}

// windowsPaths says whether paths are compared by the rules bash applies under msys/cygwin
// (_wt_occupants, bin/hw): on a Windows build, or where HW_CORE_PATH_RULES=windows asks for them
// (the contract cases run on every system, and Windows spells a path in more ways than one).
func windowsPaths(getenv func(string) string) bool {
	switch getenv("HW_CORE_PATH_RULES") {
	case "windows":
		return true
	case "posix":
		return false
	}
	return runtime.GOOS == "windows"
}

// onePath is the spelling _wt_occupants puts both sides in under msys/cygwin, where herdr reports a
// backslash drive path and git a mixed one: a string compare of the two reads a worktree with a live
// agent in it as free, which is the dangerous answer (three executors died of it on 2026-08-21).
// Separators become '/', the path is cleaned, symlinks are resolved when the path exists (the
// realpath of bash), and case is dropped because the file system does not tell them apart. Anywhere
// else paths are compared as they are written, which is what bash does.
func onePath(p string, win bool) string {
	if !win || p == "" {
		return p
	}
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	// realpath resolves what exists and keeps the rest as written: a cwd under a directory that is
	// itself reached through a link ("/var" is "/private/var") must still land in the same place
	rest := ""
	for head := p; ; {
		if r, err := filepath.EvalSymlinks(filepath.FromSlash(head)); err == nil {
			p = path.Clean(strings.ReplaceAll(r, "\\", "/") + rest)
			break
		}
		parent := path.Dir(head)
		if parent == head || parent == "." || (len(parent) == 2 && parent[1] == ':') { // "C:" alone is the drive's current directory, not its root
			break
		}
		rest = "/" + path.Base(head) + rest
		head = parent
	}
	return strings.ToLower(p)
}

// agentList is `herdr agent list`, read: its reply, or why it could not be.
func (o *occupantsReader) agentList() (jmap, string) {
	r := extRun(extCall{Name: "herdr", Args: []string{"agent", "list"}, KeepErr: true})
	if r.RC != 0 {
		return nil, "herdr agent list exited " + itoa(r.RC) + ": " + trimTR(r.Err, 200)
	}
	raw := bashSub(r.Out)
	v, ok := pyLoads(raw)
	m, isMap := v.(jmap)
	if !ok || !isMap || !eqStr(pyDict(m["result"])["type"], "agent_list") {
		return nil, "herdr agent list exited 0 but its reply is not an agent_list: " + trimTR(raw, 200)
	}
	return m, ""
}

// occupantsIn lists the agents of a reply whose cwd is dir or under it.
func (o *occupantsReader) occupantsIn(reply jmap, dir string) string {
	d := onePath(dir, o.win)
	var lines []string
	for _, a := range pyDicts(pyDict(reply["result"])["agents"]) {
		cwd := ""
		if c, ok := a["cwd"].(string); ok {
			cwd = onePath(c, o.win)
		}
		if cwd == d || strings.HasPrefix(cwd, d+"/") {
			lines = append(lines, jqText(a["pane_id"])+" ("+jqOr(a["agent"], "?")+", "+jqOr(a["agent_status"], "?")+")")
		}
	}
	return strings.Join(lines, "\n")
}

// of asks herdr who is in dir. It asks EVERY time, as bash does for each stray just before
// moving it: an agent that arrived since the previous stray was read must hold this one.
func (o *occupantsReader) of(dir string) occupancy {
	reply, why := o.agentList()
	list := ""
	var inDir []string   // the core's terminals standing in dir, by address: the line they print as is rendered once, at the end
	var cwdless []string // core terminals that name no cwd: whether they work in dir is unknown
	switch {
	case reply != nil:
		list = o.occupantsIn(reply, dir)
	case herdrNoServer(why):
		// herdr says there is no server, so it holds no pane: whoever works in dir lives in the app's core. `hc ls` names every
		// live terminal and its cwd, so a dir with no hc run recorded (a worktree an earlier herdr run left) is judged by it
		// too. A core that cannot answer keeps the refusal for EVERY dir, recorded or not: a label-filtered `hc ls` that answers
		// empty says nobody of this dir's run lives, not that no other terminal works in it.
		cwdAddrs, unplaced, answered := hcCwdOccupants(dir, o.win)
		if !answered {
			return occupancy{why: why}
		}
		inDir = cwdAddrs
		cwdless = unplaced
	default:
		return occupancy{why: why}
	}
	owned, hcObserved, hcWhy := hcOwnedIn(dir) // only a dir with an hc run recorded makes an hc call
	if !hcObserved {
		return occupancy{why: hcWhy}
	}
	named := map[string]bool{}
	lines := []string{}
	if list != "" {
		lines = append(lines, list)
	}
	for _, addr := range append(inDir, owned...) {
		if !named[addr] {
			named[addr] = true
			lines = append(lines, hcLiveLine(addr))
		}
	}
	list = strings.Join(lines, "\n")
	// a terminal with no cwd is unknown, never absent: only an hc run of dir that owns it by its labels (its address) has already named it
	var unknown []string
	for _, addr := range cwdless {
		if !named[addr] {
			unknown = append(unknown, addr)
		}
	}
	if len(unknown) > 0 {
		return occupancy{why: "the app's core lists " + strings.Join(unknown, ", ") + " with no cwd, so whether it works in " + dir + " is unknown"}
	}
	return occupancy{list: list, observed: true}
}

// jqText is "\(x)": a string as itself, anything else as JSON.
func jqText(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	}
	return pyJSONCompact(v)
}

func jqOr(v any, def string) string { // (v // def) in an interpolation
	if v == nil {
		return def
	}
	if b, ok := v.(bool); ok && !b {
		return def
	}
	return jqText(v)
}

func pyJSONCompact(v any) string {
	if n, ok := v.(interface{ String() string }); ok {
		return n.String()
	}
	return pyStr(v)
}

func gitOut(dir string, args ...string) (string, bool) {
	r := extRun(extCall{Name: "git", Args: append([]string{"-C", dir}, args...)})
	return r.Out, r.RC == 0
}

func (a *app) cmdWorktrees() int {
	migrate, quiet, filter := false, false, ""
	for _, arg := range a.args {
		switch {
		case arg == "--migrate":
			migrate = true
		case arg == "--quiet":
			quiet = true
		case strings.HasPrefix(arg, "-"):
			a.die("unknown option: " + arg + " — usage: hw worktrees [<lane>] [--migrate]")
		default:
			filter = a.c.t.canonProject(arg)
		}
	}
	if a.getenv("HW_CORE_READONLY") != "" { // read-only: a verb that moves nothing, never moves anything
		migrate = false
	}
	strays, moved := 0, 0
	occ := &occupantsReader{h: herdrClient{getenv: a.getenv}, win: windowsPaths(a.getenv)}
	if !migrate { // --migrate moves worktrees between reads: it reads one at a time, as it always did
		a.warmWorktreeReads(filter)
	}
	for _, proj := range a.c.t.survey {
		main := a.c.checkout(proj)
		if main == "" { // _repo_lanes: a lane with a checkout
			continue
		}
		if filter != "" && filter != proj {
			continue
		}
		wtDir := a.c.lanePath(proj, "worktree", "__probe__")
		if wtDir == "" {
			continue
		}
		root := filepath.Dir(wtDir)
		if !isDir(main) {
			a.warn(proj + ": no checkout at " + main)
			continue
		}
		if !quiet {
			a.printf("\n  %s%s%s  canonical: %s\n", a.cB, proj, a.c0, root)
		}
		listing, _ := gitOut(main, "worktree", "list", "--porcelain")
		for _, line := range strings.Split(listing, "\n") {
			if !strings.HasPrefix(line, "worktree ") {
				continue
			}
			path := line[len("worktree "):]
			if path == main {
				continue
			}
			if strings.HasPrefix(path, root+"/") { // # MUTATION-ANCHOR: 826-G12
				if !quiet {
					a.info(filepath.Base(path) + " — in place")
				}
				continue
			}
			if strings.HasPrefix(path, main+"/.git/") { // # MUTATION-ANCHOR: 826-G26
				if !quiet {
					a.info(filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path) + " — internal (.git), left alone")
				}
				continue
			}
			strays++
			o := occ.of(path)
			dirty := ""
			if st, ok := gitOutErr(path, "status", "--short"); ok {
				n := 0
				for _, l := range strings.Split(strings.TrimRight(st, "\n"), "\n") {
					if l != "" {
						n++
					}
				}
				dirty = itoa(n)
			} else {
				dirty = "unreadable (" + trimTR(st, 80) + ")" // # MUTATION-ANCHOR: 826-G25
			}
			leaf := filepath.Base(path)
			branch, _ := gitOut(path, "rev-parse", "--abbrev-ref", "HEAD")
			branch = bashSub(branch)
			if leaf == filepath.Base(main) && branch != "" && branch != "HEAD" {
				leaf = branch[strings.LastIndexByte(branch, '/')+1:]
			}
			target := root + "/" + leaf
			if quiet {
				a.printf("\n  %sworktrees%s\n", a.cB, a.c0)
			}
			a.warn("OUTSIDE " + proj + "'s canonical root: " + path)
			plural := "ies"
			if dirty == "1" {
				plural = "y"
			}
			branchShown := func() string {
				b, ok := gitOut(path, "rev-parse", "--abbrev-ref", "HEAD")
				if !ok {
					b += "?\n"
				}
				return bashSub(b)
			}
			if strings.HasPrefix(dirty, "unreadable") {
				a.printf("      %sbranch %s · uncommitted entries %s%s\n", a.cDim, branchShown(), dirty, a.c0)
			} else {
				a.printf("      %sbranch %s · %s uncommitted entr%s%s\n", a.cDim, branchShown(), dirty, plural, a.c0)
			}
			if !o.observed { // # MUTATION-ANCHOR: 826-G13
				a.printf("      %sUNDETERMINED — could not read who is working in it: %s%s\n", a.cWarn, o.why, a.c0)
				a.printf("      %sNOT moving it. This is not a verdict that somebody is in it;%s\n", a.cDim, a.c0)
				a.printf("      %sit is the absence of one. Fix what could not be read, then re-run.%s\n", a.cDim, a.c0)
				continue
			}
			if o.list != "" { // # MUTATION-ANCHOR: 826-G14
				a.printf("      %sheld by %s — NOT moving it%s\n", a.cDim, strings.ReplaceAll(o.list, "\n", " "), a.c0)
				a.printf("      %smove it once that pane is free:%s\n", a.cDim, a.c0)
				a.printf("      %sgit -C %s worktree move %s %s%s\n", a.cDim, main, path, target, a.c0)
				continue
			}
			if _, err := os.Stat(target); err == nil { // # MUTATION-ANCHOR: 826-G24
				a.printf("      %s%s already exists — resolve by hand%s\n", a.cDim, target, a.c0)
				continue
			}
			if migrate { // # MUTATION-ANCHOR: 826-G15
				// `git -C main worktree move path target 2>/dev/null`, through the seam the in-process tests hook
				if mv := extRun(extCall{Name: "git", Args: []string{"-C", main, "worktree", "move", path, target}}); mv.RC == 0 {
					a.ok("moved into " + target)
					moved++
				} else {
					a.warn("git worktree move failed — left where it is")
				}
			} else {
				a.printf("      %swould move to %s (add --migrate)%s\n", a.cDim, target, a.c0)
			}
		}
	}
	if quiet && strays == 0 {
		return 0
	}
	a.printf("\n")
	switch {
	case strays == 0:
		a.ok("every worktree is under its repo's canonical root")
	case migrate:
		a.ok("moved " + itoa(moved) + " of " + itoa(strays))
	default:
		a.info(itoa(strays) + " outside the canonical root. Add --migrate to move the free ones.")
	}
	return 0
}

// warmWorktreeReads asks, side by side, the git reads cmdWorktrees makes one after another — each lane's worktree list, then the
// status and branch of every worktree outside its canonical root (a stray costs a `git status` of a whole tree) — so the loop
// below finds them in the memo. The loop stays the authority: a path warmed here that it skips is only a read nobody uses.
func (a *app) warmWorktreeReads(filter string) {
	type lane struct{ main, root string }
	var lanes []lane
	for _, proj := range a.c.t.survey {
		main := a.c.checkout(proj)
		wtDir := a.c.lanePath(proj, "worktree", "__probe__")
		if main == "" || (filter != "" && filter != proj) || wtDir == "" || !isDir(main) {
			continue
		}
		lanes = append(lanes, lane{main, filepath.Dir(wtDir)})
	}
	listings := make([]string, len(lanes))
	var reads []func()
	for i, l := range lanes {
		reads = append(reads, func() { listings[i], _ = gitOut(l.main, "worktree", "list", "--porcelain") })
	}
	warmReads(warmWidth, reads)
	reads = nil
	for i, l := range lanes {
		for _, line := range strings.Split(listings[i], "\n") {
			p, ok := strings.CutPrefix(line, "worktree ")
			if !ok || p == l.main || strings.HasPrefix(p, l.root+"/") || strings.HasPrefix(p, l.main+"/.git/") {
				continue
			}
			reads = append(reads,
				func() { gitOutErr(p, "status", "--short") },
				func() { gitOut(p, "rev-parse", "--abbrev-ref", "HEAD") })
		}
	}
	warmReads(warmWidth, reads)
}

// gitOutErr is `git -C dir <args> 2>file`: stdout on success, the diagnostic on failure.
func gitOutErr(dir string, args ...string) (string, bool) {
	r := extRun(extCall{Name: "git", Args: append([]string{"-C", dir}, args...), KeepErr: true})
	if r.RC != 0 {
		return r.Err, false
	}
	return r.Out, true
}
