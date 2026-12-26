package machine

// The owner record of a lock directory (owner.pid, .start, .task, .cmd, .at, .token), shared with the Bash that reads and
// writes it: the files stay byte for byte.

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Owner is that record.
type Owner struct{ PID, Start, Task, Cmd, At, Token string }

// FirstLine is a file's first line, "" when it cannot be read.
func FirstLine(path string) string {
	l, _, _ := strings.Cut(file(path), "\n")
	return l
}

// ProcStart is `ps -o lstart= -p <pid> | tr -s ' '`, trailing space kept: it is compared raw and never parsed.
func ProcStart(pid string) string {
	return squeeze(output("ps", "-o", "lstart=", "-p", pid))
}

func squeeze(out string) string {
	out = strings.TrimRight(out, "\n")
	for strings.Contains(out, "  ") {
		out = strings.ReplaceAll(out, "  ", " ")
	}
	return out
}

func ReadOwner(dir string) Owner {
	l := func(n string) string { return FirstLine(dir + "/owner." + n) }
	return Owner{PID: l("pid"), Start: l("start"), Task: l("task"), Cmd: l("cmd"), At: l("at"), Token: l("token")}
}

// Write records o in dir, in the order the Bash gate wrote; a start ps could not give is an empty file, and the token has no
// newline.
func (o Owner) Write(dir string) {
	put := func(n, v string) { os.WriteFile(dir+"/owner."+n, []byte(v), 0o666) }
	put("pid", o.PID+"\n")
	put("start", startLine(o.Start))
	put("task", o.Task+"\n")
	put("cmd", o.Cmd+"\n")
	put("at", o.At+"\n")
	put("token", o.Token)
}

// startLine is a start as written in a slot or ticket: nothing, not even a newline, when ps gave none.
func startLine(start string) string {
	if start == "" {
		return ""
	}
	return start + "\n"
}

// who is _sg_who: pid, task and what the slot runs.
func who(dir string) string {
	or := func(n string) string {
		if _, err := os.Stat(dir + "/owner." + n); err != nil {
			return "?"
		}
		return FirstLine(dir + "/owner." + n)
	}
	s := "pid " + or("pid")
	if t := FirstLine(dir + "/owner.task"); t != "" {
		s += ", task " + t
	}
	return s + ": " + or("cmd")
}

// alive says the pid and start recorded in path still name a live process, not a zombie; a record not written yet is a claim in
// progress for a minute. A pid missing from t is no proof of death (it may be younger than the sample): the start is read now.
func (g *Gate) alive(t Table, pid, start, path string) bool {
	if pid == "" || start == "" {
		st, err := os.Stat(path)
		return err == nil && g.Now().Unix()-st.ModTime().Unix() < 60
	}
	n, err := strconv.Atoi(pid)
	return err == nil && !t[n].Zombie && g.Start(pid) == start
}

// HolderAlive judges a lane's suite lock: the pid lives and nothing proves it was reused. Unlike a slot, a holder with no
// recorded start counts by its pid, and only a lock with no pid ages out.
func (g *Gate) HolderAlive(lock string) bool {
	pid := strings.TrimSpace(file(lock + "/owner.pid"))
	if !digits(pid) {
		st, err := os.Stat(lock)
		return err != nil || g.Now().Sub(st.ModTime()) <= time.Minute
	}
	n, _ := strconv.Atoi(pid)
	if !g.Procs().Alive(n, time.Time{}) {
		return false
	}
	start := strings.TrimRight(file(lock+"/owner.start"), "\n")
	if start == "" {
		return true
	}
	current := g.Start(pid)
	return current == "" || current == start
}
