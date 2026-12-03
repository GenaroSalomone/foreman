// Package chanidx is the secure channel's per-task index, ~/.cache/hw/chan/<project>/<task>.json (dir 0700, file 0600): what
// was asked for or given, never a value. `hw secret give|read` (package main) and `ask-invoker --secret` (package invokers)
// both write it, so the entry's shape lives in one place.
package chanidx

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// The values of Entry.Dir and Entry.State.
const (
	DirToAgent    = "to-agent"
	StateAsked    = "asked"
	StateGiven    = "given"
	StateDeclined = "declined"
	// DirToPerson: an agent left a value for the person (`hw secret leave`); it is StateLeft until the person looks, then StateSeen.
	DirToPerson = "to-person"
	StateLeft   = "left"
	StateSeen   = "seen"
)

// Stored is true when the Keychain holds a value for the entry, the ones the close must delete.
func (e Entry) Stored() bool {
	return e.State == StateGiven || e.State == StateLeft || e.State == StateSeen
}

// Unhold makes the entry stop naming its hold: the four fields that make up the hold live and die together.
func (e *Entry) Unhold() { e.PendingReply, e.LogicalID, e.Route, e.Pane = "", "", "", "" }

// Dir is the secret dir (HW_SECRET_DIR, else ~/.cache/hw) read through getenv: the one default every writer of the index shares.
func Dir(getenv func(string) string) string {
	if d := getenv("HW_SECRET_DIR"); d != "" {
		return d
	}
	return getenv("HOME") + "/.cache/hw"
}

// Find is the entry of that name; the last one wins, as Put leaves at most one.
func Find(es []Entry, name string) (Entry, bool) {
	for i := len(es) - 1; i >= 0; i-- {
		if es[i].Name == name {
			return es[i], true
		}
	}
	return Entry{}, false
}

// Entry is one line of the index.
//
// State is StateAsked (an executor asked, nothing given yet), StateGiven or StateDeclined. Dir is DirToAgent: the person gives,
// the agent receives. Read is true only when the agent asked with `--read`: `hw secret read` prints the value for such an entry
// and refuses every other. PendingReply, Route and Pane exist while State is "asked": the executor's hold file and the two
// words `channel-send --reply-hold` takes to wake it; they are paths and addresses, never a value.
type Entry struct {
	Name         string `json:"name"`
	Dir          string `json:"dir"`
	Why          string `json:"why"`
	Read         bool   `json:"read"`
	State        string `json:"state"`
	At           string `json:"at"`
	PendingReply string `json:"pending_reply,omitempty"`
	LogicalID    string `json:"logical_id,omitempty"`
	Route        string `json:"route,omitempty"`
	Pane         string `json:"pane,omitempty"`
}

// Path is the index of one task under the secret dir (HW_SECRET_DIR, else ~/.cache/hw).
func Path(secretDir, proj, task string) string {
	return secretDir + "/chan/" + proj + "/" + task + ".json"
}

// Load is the task's entries; a missing or unreadable index is none.
func Load(secretDir, proj, task string) []Entry {
	var es []Entry
	if b, err := os.ReadFile(Path(secretDir, proj, task)); err == nil {
		json.Unmarshal(b, &es)
	}
	return es
}

// Save replaces the task's index.
func Save(secretDir, proj, task string, es []Entry) error {
	p := Path(secretDir, proj, task)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(es)
	return os.WriteFile(p, b, 0o600)
}

// Release stops every entry naming the hold file from naming it: the hold slot (pending-reply-<seq>, numbered per ask kind and
// not spent by an undetermined delivery) is being written again, so the old entries' wake would answer the new asker. The entries
// stay, asked and unanswerable: a give of them stores the value and wakes nobody. One hold has at most one entry. This is the
// primary rule; the logical id `hw secret give` passes to channel-send is the backstop for the instant between the hold being
// written and Release running. Neither is redundant.
func Release(secretDir, proj, task, hold string) error {
	es := Load(secretDir, proj, task)
	changed := false
	for i := range es {
		if es[i].PendingReply == hold {
			es[i].Unhold()
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return Save(secretDir, proj, task, es)
}

// Put makes e the one entry of its name, after the others.
func Put(secretDir, proj, task string, e Entry) error {
	kept := []Entry{}
	for _, o := range Load(secretDir, proj, task) {
		if o.Name != e.Name {
			kept = append(kept, o)
		}
	}
	return Save(secretDir, proj, task, append(kept, e))
}
