package main

// What `hw done` does with the task's worktree once the verdict (the wtEngine of t4_reap_wt.go, the one `hw reap` uses) is in:
// the removal it shares with `hw reap --apply` (_reap_worktree, _reap_db, _reap_delete_branch; lib/hw/reap.sh).
// Every git, psql and pg_dump call is the bash's, in order.

import (
	"os"
	"regexp"
	"strconv"
	"strings"

	"hwcore/internal/proc"
)

// ── the removal ─────────────────────────────────────────────────────────────

// archiveRoot is _archive_root.
func (d *doneRun) archiveRoot() string {
	if r := d.getenv("HW_ARCHIVE_ROOT"); r != "" {
		return r
	}
	return doneDirname(d.c.Work) + "/archive"
}

// archiveDest is _reap_archive_dest: a path that does not exist yet.
func (d *doneRun) archiveDest(proj, wt string) string {
	dest := d.archiveRoot() + "/" + proj + "/" + doneBasename(wt)
	if _, err := os.Lstat(dest); err == nil || doneExists(dest) {
		stamp, _ := doneDate("+%Y%m%d-%H%M%S")
		dest += "." + stamp
	}
	return dest
}

// doneArchiveEntries is _reap_archive_entries: the same verified copy `hw reap --apply` makes (archiveVerified).
func doneArchiveEntries(wt, dest string, entries []string, warn func(string)) bool {
	return archiveVerified(wt, dest, entries, warn, func(src, dst string) bool {
		_, rc := doneTool("", nil, "diff", "-q", src, dst)
		return rc == 0 // # MUTATION-ANCHOR: 861-G36
	})
}

// doneRmWorkdir is _reap_rm_workdir: made writable, removed, and its absence checked.
func doneRmWorkdir(dir string) bool {
	doneTool("", nil, "chmod", "-R", "u+w", dir)
	if os.RemoveAll(dir) != nil {
		return false
	}
	_, err := os.Lstat(dir)
	return err != nil
}

// reapWorktree is _reap_worktree: acts on the verdict just computed, and only on safe or archivable.
func (d *doneRun) reapWorktree(proj, main, wt, branch, base string) bool {
	a := d.app
	d.archiveDir = ""
	dest := ""
	if d.verdict != "safe" && d.verdict != "archivable" {
		return false
	}
	if d.verdict == "archivable" {
		entries := d.archive
		dest = d.archiveDest(proj, wt)
		if !doneArchiveEntries(wt, dest, entries, a.Warn) {
			doneRmWorkdir(dest)
			a.Warn("kept " + doneBasename(wt) + " — the copy into " + dest + " could not be verified, so nothing was removed")
			return false
		}
		d.archiveDir = dest
		a.Ok("archived " + strings.Join(entries, " ") + "→ " + dest)
		for _, rel := range entries {
			if rel != "" {
				doneRmWorkdir(wt + "/" + rel)
			}
		}
		d.disposition(main, wt, branch, base)
		if d.verdict != "safe" { // # MUTATION-ANCHOR: 861-G37
			a.Warn("kept " + doneBasename(wt) + " — with its outputs archived it reads " + d.verdict + ": " + d.why)
			return false
		}
	}
	if d.agentsBlock {
		doneGit(wt, "checkout", "--", "AGENTS.md")
	}
	transcriptDir := dest // beside the archived outputs, or where they would go
	if transcriptDir == "" {
		transcriptDir = d.archiveRoot() + "/" + proj + "/" + doneBasename(wt)
	}
	a.runsReaped(wt, d.archiveDir)
	a.dockerReapTask(wt, true) // the task's Docker containers and their volumes die with its worktree
	if d.deadLock {            // # MUTATION-ANCHOR: 861-G08
		if _, rc := doneTool("", nil, "git", "-C", main, "worktree", "unlock", wt); rc == 0 {
			a.Info("unlocked " + doneBasename(wt) + " — its executor is closed")
		}
	}
	if !removeWithRunTmps(d.app.getenv, wt, transcriptDir, a.Warn, a.Info, func() bool {
		_, rc := doneTool("", nil, "git", "-C", main, "worktree", "remove", wt)
		return rc == 0
	}) {
		a.Warn("could not remove " + wt + " — run it by hand and read what git says")
		return false
	}
	a.Ok("removed " + doneBasename(wt))
	if d.deleteBranch(main, branch, base) {
		a.Info("deleted " + branch)
	} else {
		a.Warn("kept " + branch + " — git refused a safe delete, so something is not merged after all")
	}
	d.reapDB(proj, main, wt, dest)
	return true
}

var (
	donePgMajor1 = regexp.MustCompile(`^.* ([0-9][0-9]*)[. ].*$`)
	donePgMajor2 = regexp.MustCompile(`^.* ([0-9][0-9]*)$`)
)

// pgMajor is _pg_major: the major a tool's --version names.
func donePgMajor(tool string) string {
	out, _ := doneTool("", nil, tool, "--version")
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if m := donePgMajor1.FindStringSubmatch(l); m != nil {
			return m[1]
		}
		if m := donePgMajor2.FindStringSubmatch(l); m != nil {
			return m[1]
		}
	}
	return ""
}

// pgTool is _pg_tool: the tool of the server's major, else PATH's own.
func (d *doneRun) pgTool(tool, want string) string {
	if want != "" {
		dirs := d.getenv("HW_PG_BIN_DIRS")
		if dirs == "" {
			dirs = "/opt/homebrew/opt/postgresql@" + want + "/bin:/usr/local/opt/postgresql@" + want + "/bin:/usr/lib/postgresql/" + want + "/bin"
		}
		if c, err := doneLookPath(tool); err == nil && donePgMajor(c) == want {
			return c
		}
		for _, dd := range strings.Split(dirs, ":") {
			if dd == "" {
				continue
			}
			p := dd + "/" + tool
			if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 && donePgMajor(p) == want {
				return p
			}
		}
	}
	return tool
}

// reapDB is _reap_db: on a lane with `db.provisioned`, the worktree's database dumped, checked, then dropped.
func (d *doneRun) reapDB(proj, main, wt, dest string) {
	a := d.app
	if a.c.T.Get(proj, "db_provisioned") == "" {
		return
	}
	tr := strings.NewReplacer("-", "_", "/", "_")
	db, mainDB := tr.Replace(doneBasename(wt)), tr.Replace(doneBasename(main))
	if db == mainDB {
		a.Warn("kept database " + db + " — it is the main checkout's name")
		return
	}
	u := doneWhoami()
	out, rc := doneTool("", nil, "psql", "-U", u, "-d", "postgres", "-Atc", "select 1 from pg_database where datname = '"+db+"'")
	if rc != 0 || !strings.Contains(out, "1") {
		return
	}
	if dest == "" {
		dest = d.archiveDest(proj, wt)
	}
	if os.MkdirAll(dest, 0o777) != nil {
		a.Warn("kept database " + db + " — could not create " + dest)
		return
	}
	vout, _ := doneTool("", nil, "psql", "-U", u, "-d", "postgres", "-Atc", "show server_version_num")
	pgv := ""
	for _, l := range strings.Split(vout, "\n") {
		if doneAllDigits(l) {
			n, _ := strconv.ParseInt(l, 10, 64)
			pgv += strconv.FormatInt(n/10000, 10) + "\n"
		}
	}
	pgv = bashSub(pgv)
	pgd, pgr := d.pgTool("pg_dump", pgv), d.pgTool("pg_restore", pgv)
	dump := dest + "/" + db + ".dump"
	c := doneCmd(pgd, "-U", u, "-Fc", "-f", dump, db)
	var errb strings.Builder
	c.Stderr = &errb
	derrRC := proc.DoneExit(c.Run())
	derr := bashSub(errb.String())
	verified := false
	if derrRC == 0 {
		if st, err := os.Stat(dump); err == nil && st.Size() > 0 {
			if _, rc := doneTool("", nil, pgr, "-l", dump); rc == 0 {
				verified = true
			}
		}
	}
	if verified {
		d.archiveDir = dest
		if why, ok := doneDropDB(u, db); ok {
			a.Ok("database " + db + " dumped to " + dump + " and dropped")
		} else {
			a.Warn("database " + db + " dumped to " + dump + " but NOT dropped — " + why)
		}
		return
	}
	os.Remove(dump)
	tail := ""
	if derr != "" {
		ls := strings.Split(derr, "\n")
		tail = ": " + ls[len(ls)-1]
	}
	a.Warn("kept database " + db + " — its pg_dump into " + dest + " could not be verified, so it was not dropped" + tail)
}

// doneDropDB is _reap_drop_db: DROP DATABASE once; why it did not go, naming who holds it open.
func doneDropDB(u, db string) (string, bool) {
	errOut, rc := doneCapture("psql", "-U", u, "-d", "postgres", "-q", "-c", "DROP DATABASE \""+db+"\"")
	if rc == 0 {
		return "", true
	}
	if strings.Contains(errOut, "does not exist") {
		return "", true
	}
	who, _ := doneTool("", nil, "psql", "-U", u, "-d", "postgres", "-Atc", "select coalesce(nullif(usename,''),'?') || '/' || coalesce(nullif(application_name,''),'-') || ' x' || count(*) from pg_stat_activity where datname = '"+db+"' group by usename, application_name")
	who = strings.ReplaceAll(who, "\n", " ")
	if who != "" {
		return "open connections: " + who + "— close them and reap again", false
	}
	return t4FirstLine(errOut), false
}
