// Package runstate is the one reader of what a run directory says about its current task. It only reads: no write, no `hc` call.
package runstate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Report is how far a task's report got.
type Report int

const (
	None      Report = iota // no report is on record, or `hw revive` or a ruling took the last one back
	Held                    // written to the outbox, and nothing says it was offered to the brainer or queued
	Queued                  // the brainer could not take it: the outbox delivers it later
	Sent                    // the brainer has it, and the run's own books are not settled yet
	Uncertain               // sent, and its delivery was not confirmed
	Landed                  // delivered
	Decided                 // delivered, and its pane was closed on it
)

// Reported: the task's done marker stands and no later `hw revive` reopened it. A report still on its way (Held, Queued, Sent) has none.
func (r Report) Reported() bool { return r >= Uncertain }

// Task is the number of the run's current task: the digits of <run>/task, 1 when there are none.
func Task(run string) int {
	b, _ := os.ReadFile(run + "/task")
	n, err := strconv.Atoi(strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, string(b)))
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// Dir is where task n keeps its markers: the run directory for the first, t<n>/ after it.
func Dir(run string, n int) string {
	if n <= 1 {
		return run
	}
	return run + "/t" + strconv.Itoa(n)
}

// RunDir is the run a task directory belongs to: the inverse of Dir.
func RunDir(dir string) string {
	if b := filepath.Base(dir); len(b) > 1 && b[0] == 't' && strings.Trim(b[1:], "0123456789") == "" {
		return filepath.Dir(dir)
	}
	return dir
}

// Current is the directory of the run's current task.
func Current(run string) string { return Dir(run, Task(run)) }

// Pane is the terminal the run lives in: the last one `hw revive` opened (revived), else the last one dispatch recorded.
func Pane(run string) (pane string, revived bool) {
	b, _ := os.ReadFile(run + "/receipt.jsonl")
	for _, l := range strings.Split(string(b), "\n") {
		var r struct{ Key, Value any }
		json.Unmarshal([]byte(l), &r)
		if v, _ := r.Value.(string); v != "" && (r.Key == "revived_pane" || r.Key == "pane" && !revived) {
			pane, revived = v, r.Key == "revived_pane"
		}
	}
	return pane, revived
}

// ReportOf is the report state of the task whose markers are in dir, and whether it waits for a ruling: it reported --blocked, however
// far that report got, and nothing answered it.
func ReportOf(dir string) (r Report, waiting bool) {
	r, record := read(dir)
	return r, r.Reported() && is(dir+"/blocked-waiting") || field(record, "status") == "blocked"
}

// read is the report state and the file that carries the report, which need not exist when there is none.
func read(dir string) (Report, string) {
	done, queued := dir+"/done", dir+"/queued"
	if is(done) && !follows(dir, "reopened") {
		switch {
		case field(done, "state") == "uncertain":
			return Uncertain, done
		case follows(dir, "closed-ok"):
			return Decided, done
		}
		return Landed, done
	}
	state, record := None, queued
	switch {
	case field(queued, "state") == "confirmed":
		state = Sent
	case is(queued):
		state = Queued
	}
	metas, _ := filepath.Glob(dir + "/outbox/*.meta")
	for _, m := range metas {
		if Stale(dir, field(m, "envelope")) {
			continue
		}
		switch field(m, "state") {
		case "confirmed", "landed", "close-pending":
			return Sent, m
		}
		state, record = max(state, Held), m
	}
	return state, record
}

// Closed: the task's report stands and its pane was closed after it.
func Closed(dir string) bool {
	return is(dir+"/done") && follows(dir, "closed-ok") && !follows(dir, "reopened")
}

// follows: the mark stands, and no later done marker replaced it (a revived run that reported again wrote a newer one).
func follows(dir, mark string) bool {
	m, err := os.Stat(dir + "/" + mark)
	done, err2 := os.Stat(dir + "/done")
	return err == nil && (err2 != nil || !m.ModTime().Before(done.ModTime()))
}

// Resumes are the rows of blocked-resumed: row n is what ended report generation n, a ruling or a revive.
func Resumes(dir string) []string {
	b, _ := os.ReadFile(dir + "/blocked-resumed")
	rows := strings.Split(string(b), "\n")
	return rows[:len(rows)-1]
}

// RevivedRow is the end of a row `hw revive` wrote; a ruling's ends in the time its block began.
const RevivedRow = " revived"

// Revived: row n is one `hw revive` wrote.
func Revived(rows []string, n int) bool {
	return n >= 0 && n < len(rows) && strings.HasSuffix(rows[n], RevivedRow)
}

// RevivedPast: a revive ended this envelope's generation. Unlike a ruling, that does not show that the brainer read the report.
func RevivedPast(dir, envelope string) bool {
	_, r, _ := strings.Cut(envelope, ":done:r")
	n, _ := strconv.Atoi(r)
	return Revived(Resumes(dir), n)
}

// Generation is the envelope of the report the task in dir owes now: each ruling or revive that reopened it starts another.
func Generation(dir string) string {
	run := RunDir(dir)
	id := filepath.Base(run) + ":"
	if dir != run {
		id += filepath.Base(dir) + ":"
	}
	id += "done"
	if n := len(Resumes(dir)); n > 0 {
		id += ":r" + strconv.Itoa(n)
	}
	return id
}

// Stale: a later report of the same task replaced this envelope; only a report replaces a report. One that does not name the run is held only to the task's markers.
func Stale(dir, envelope string) bool {
	if strings.HasPrefix(envelope, filepath.Base(RunDir(dir))+":") && envelope != Generation(dir) {
		return true
	}
	for _, name := range []string{"done", "blocked-waiting", "queued", "delivery-uncertain"} { // ask-invoker writes the last one too, with its ask's envelope
		if e := field(dir+"/"+name, "envelope"); e != "" && e != envelope && (name != "delivery-uncertain" || strings.Contains(e, ":done")) {
			return true
		}
	}
	return false
}

func is(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// field is the value of the first `key=` line of a file.
func field(path, key string) string {
	b, _ := os.ReadFile(path)
	_, v, _ := strings.Cut("\n"+string(b), "\n"+key+"=")
	v, _, _ = strings.Cut(v, "\n")
	return v
}

// LastField is the value of the last `key=` line of a file, "" without one: a lease is appended to.
func LastField(path, key string) string {
	b, _ := os.ReadFile(path)
	val := ""
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, key+"="); ok {
			val = v
		}
	}
	return val
}
