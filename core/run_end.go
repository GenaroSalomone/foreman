package main

// One line per run that ends, in <ledger dir>/run-ends.ndjson, written by the code that ends it: hw done, the lease
// expiry, a replacement, the sweep, the reap and the revive. setup/evals/run-ends.py reads only this file.
//
// Only a run dispatched from runEndsSince on is written: a run from before is not counted and not guessed. A run's last
// line is the one that counts. The task's `ended` marker keeps a repeated close to one line; a revive takes it back with
// a `revived` line. Nothing here can fail or change a close.

import (
	"encoding/json"
	"fmt"
	"hwcore/internal/runstate"
	"os"
	"path/filepath"
	"strings"
)

// runEndsSince is compared with a run directory's name (YYYYMMDD-HHMMSS-pid).
const (
	runEndsFile  = "run-ends.ndjson"
	runEndsSince = "20261224"
)

type runEndLine struct {
	TS          string `json:"ts"`
	Lane        string `json:"lane"`
	Task        string `json:"task"`
	Run         string `json:"run"`
	Seq         string `json:"seq"`
	Vendor      string `json:"vendor"`
	How         string `json:"how"` // closed | blocked | forced | replaced | reaped | revived
	Report      bool   `json:"report"`
	Uncommitted bool   `json:"uncommitted"`
	Archive     string `json:"archive"`
}

// runsReaped records every run a removal of wt is about to take with it.
func (a *app) runsReaped(wt, archive string) {
	runs, _ := filepath.Glob(escapeGlob(wt) + "/.hw/2*")
	for _, run := range runs {
		if !a.closedUnrecorded(run) {
			a.runEnded(run, "reaped", archive)
		}
	}
}

// closedUnrecorded is a run some close already ended without writing it (before this file existed): a later sweep or
// reap does not guess it.
func (a *app) closedUnrecorded(rundir string) bool {
	dir := runstate.Current(rundir)
	return !isFile(dir+"/ended") && (isFile(dir+"/closed-ok") || isFile(dir+"/closed-by-hand"))
}

// runRevived takes back a written end: a revived run has not ended.
func (a *app) runRevived(rundir string) {
	marker := runstate.Current(rundir) + "/ended"
	if isFile(marker) {
		a.runEnded(rundir, "revived", "")
		_ = os.Remove(marker)
	}
}

func (a *app) runEnded(rundir, how, archive string) {
	rundir = strings.TrimSuffix(rundir, "/")
	if rundir == "" || a.getenv("HW_CORE_READONLY") == "1" || filepath.Base(rundir) < runEndsSince {
		return
	}
	wt := filepath.Dir(filepath.Dir(rundir))
	lane, task := a.nextEnvVal(rundir, "HW_PROJECT"), a.nextEnvVal(rundir, "HW_TASK")
	if lane == "" || task == "" {
		lane, task = filepath.Base(filepath.Dir(wt)), filepath.Base(wt)
	}
	dir := runstate.Current(rundir)
	done, doneErr := os.Stat(dir + "/done")
	if how != "forced" && how != "revived" {
		for _, mark := range []string{"/blocked-waiting", "/blocked-closed"} {
			// a report newer than the block means the block was answered
			if st, err := os.Stat(dir + mark); err == nil && (doneErr != nil || !st.ModTime().Before(done.ModTime())) {
				how = "blocked"
			}
		}
	}
	uncommitted := false
	if _, err := os.Lstat(wt + "/.git"); err == nil && how != "revived" {
		e := newWtEngine(a, false)
		uncommitted = e.refusesToLose(wt)
	}
	was, wasErr := os.ReadFile(dir + "/ended")
	if how == "reaped" && wasErr == nil { // a reap of an ended run updates its facts, not how it ended
		first, _, _ := strings.Cut(string(was), " ")
		how = strings.TrimPrefix(first, "how=")
	}
	state := fmt.Sprintf("how=%s report=%t lost=%t archived=%t\n", how, doneErr == nil, uncommitted && archive == "", archive != "")
	if wasErr == nil && string(was) == state {
		return
	}
	vendor := lastLine(receiptValues(rundir, "session_vendor"))
	if vendor == "" {
		vendor = "unknown"
	}
	b, err := json.Marshal(runEndLine{t3IsoNow(), lane, task, filepath.Base(rundir),
		mkTaskSeq(rundir), vendor, how, doneErr == nil, uncommitted, archive})
	if err != nil {
		return
	}
	ledger := a.nextLedgerDir()
	_ = os.MkdirAll(ledger, 0o777)
	f, err := os.OpenFile(ledger+"/"+runEndsFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return
	}
	_, err = f.Write(append(b, '\n'))
	if f.Close() == nil && err == nil {
		_ = os.WriteFile(dir+"/ended", []byte(state), 0o666)
	}
}

// endedHow is the word run-ends.ndjson keeps for this close.
func (d *doneRun) endedHow() string {
	switch {
	case d.force:
		return "forced"
	case d.blocked:
		return "blocked"
	}
	return "closed"
}
