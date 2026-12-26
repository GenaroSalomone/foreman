package main

// outbox list (train T2): the reports that never reached a brainer, read from the run directories' outbox
// folders. Port of cmd_outbox's `list` half (bin/hw:11773-11900). `outbox flush` writes (it redelivers through
// channel-send and removes what it delivered), so it stays bash: the shim sends only the list here.

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// reOutboxPath is find's `-path '*/.hw/*/outbox/*'`, where `*` also matches a slash.
var reOutboxPath = regexp.MustCompile(`/\.hw/.*/outbox/.*`)

func (a *app) cmdOutbox() int {
	proj, args := "", a.args
	if len(args) > 0 && (args[0] == "list" || args[0] == "flush") {
		args = args[1:]
	}
	for len(args) > 0 {
		switch {
		case args[0] == "--to":
			if len(args) < 2 {
				a.Die("--to needs a value")
			}
			args = args[2:]
			continue
		case strings.HasPrefix(args[0], "-"):
			a.Die("unknown option: " + args[0] + " (usage: hw outbox [list|flush] [<lane>] [--to <brainer-pane>])")
		default:
			proj = a.c.T.CanonProject(args[0])
			if !a.c.T.Known(proj) {
				a.Die("unknown lane: " + args[0] + " — try: " + a.laneNamesHint())
			}
		}
		args = args[1:]
	}
	n := 0
	for _, m := range a.outboxMetas(proj) {
		key := strings.TrimSuffix(m, ".meta")
		if !isFile(key + ".msg") {
			continue
		}
		st, p, task := outboxField(m, "state"), outboxField(m, "project"), outboxField(m, "task")
		if st == "uncertain" { // # MUTATION-ANCHOR: 871-G50
			a.Printf("  %s:%s  %s  not landed yet — NOT redelivered: the delivery settler is watching the brainer's transcript (channel-send exit 5); `brain %s` settles it too\n",
				p, task, outboxField(m, "status"), p)
			continue
		}
		a.Printf("  %s:%s  %s  pending  envelope %s  (%s)\n", p, task, outboxField(m, "status"), outboxField(m, "envelope"), key+".msg")
		n++
	}
	if n == 0 {
		a.Info("no pending reports in any outbox" + map[bool]string{true: " for " + proj, false: ""}[proj != ""])
	}
	return 0
}

// outboxField is _outbox_field: the first `key=value` line's value, "" for none.
func outboxField(file, key string) string {
	body, ok := readText(file)
	if !ok {
		return ""
	}
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, key+"=") {
			return l[len(key)+1:]
		}
	}
	return ""
}

// outboxRoots is _outbox_roots: the directories a run's `.hw` can sit under, one per line.
func (a *app) outboxRoots(proj string) []string {
	var roots []string
	if proj != "" {
		if isDir(a.c.Work + "/" + proj) {
			roots = append(roots, a.c.Work+"/"+proj)
		}
	} else {
		roots = append(roots, a.c.Work)
	}
	for _, line := range strings.Split((&statusRun{app: a}).worktreeRoots(), "\n") {
		if line == "" {
			continue
		}
		i := strings.LastIndex(line, ":")
		root, lane := line[:i], line[i+1:]
		if proj != "" && lane != proj {
			continue
		}
		if isDir(root) {
			roots = append(roots, root)
		}
	}
	return roots
}

// outboxReadHook is called as each directory of the walk is read (nil outside a test).
var outboxReadHook func(dir string)

// outboxScan is the walk of outboxMetas below dir (rootDepth: the slashes of the walk's root), the way filepath.WalkDir took it but with
// the subdirectories of the first `par` levels read side by side: nothing is ordered by the walk (the caller sorts), so the answer is
// the same set. Every task's directory and its `.hw` runs are read, and there are hundreds of them.
func outboxScan(rootDepth int, dir string, par int) []string {
	// A directory at the third level can lead to an outbox only through its `.hw`: nothing else below it is entered, so it is not read at all —
	// one lstat of `.hw` instead of listing every top-level directory of every worktree (a repo's src/, docs/, … by the thousand).
	if strings.Count(strings.TrimRight(dir, "/"), "/")-rootDepth == 2 && !strings.Contains(dir+"/", "/.hw/") {
		if st, err := os.Lstat(dir + "/.hw"); err == nil && st.IsDir() {
			return outboxScan(rootDepth, dir+"/.hw", par-1)
		}
		return nil
	}
	if outboxReadHook != nil {
		outboxReadHook(dir)
	}
	ents, _ := os.ReadDir(dir) // a directory that fails half way still yields what it read, as WalkDir went on with it
	var found, subs []string
	for _, e := range ents {
		path, name := filepath.Join(dir, e.Name()), e.Name()
		depth := strings.Count(strings.TrimRight(path, "/"), "/") - rootDepth
		if e.IsDir() {
			if depth > 0 && (name == "node_modules" || name == ".git") {
				continue
			}
			if depth >= 3 && name != ".hw" && !strings.Contains(path, "/.hw/") { // # MUTATION-ANCHOR: 826-G29
				continue
			}
			if depth >= 8 {
				continue
			}
			subs = append(subs, path)
			continue
		}
		if e.Type().IsRegular() && strings.HasSuffix(name, ".meta") && reOutboxPath.MatchString(path) {
			found = append(found, path)
		}
	}
	if par <= 0 || len(subs) < 2 {
		for _, d := range subs {
			found = append(found, outboxScan(rootDepth, d, par-1)...)
		}
		return found
	}
	each := make([][]string, len(subs))
	proc.ForEachWide(proc.WarmWidth, len(subs), func(i int) { each[i] = outboxScan(rootDepth, subs[i], par-1) })
	for _, f := range each {
		found = append(found, f...)
	}
	return found
}

// outboxMetas is _outbox_metas: every `*.meta` under `.hw/<run>/outbox/`, oldest first. The walk is `find
// <root> -maxdepth 8 ( -name node_modules -o -name .git ) -prune -o ( -type d -path '<root>/*/*/*' ! -name .hw
// ! -path '*/.hw/*' -prune ) -o -type f -name '*.meta' -path '*/.hw/*/outbox/*' -print`: below the third level
// only a `.hw` leads to an outbox, so nothing else is entered.
func (a *app) outboxMetas(proj string) []string {
	set := map[string]bool{}
	for _, root := range a.outboxRoots(proj) {
		for _, m := range outboxScan(strings.Count(strings.TrimRight(root, "/"), "/"), root, proc.WarmDepth) {
			set[m] = true
		}
	}
	// sort -u, then `<mtime> <path>` lines through `sort -n` and `cut`: ties are broken by the line, as the shell does
	paths := make([]string, 0, len(set))
	for m := range set {
		paths = append(paths, m)
	}
	paths = jsonval.SortLocale(paths, true)
	lines := make([]string, len(paths))
	for i, m := range paths {
		var mt int64
		if st, err := os.Stat(m); err == nil {
			mt = st.ModTime().Unix()
		}
		lines[i] = strconv.FormatInt(mt, 10) + " " + m
	}
	var out []string
	for _, l := range jsonval.SortLinesNumeric(lines) {
		if i := strings.IndexByte(l, ' '); i >= 0 {
			out = append(out, l[i+1:])
		}
	}
	return out
}
