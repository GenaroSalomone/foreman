// Package chanidx is the secure channel's per-task index, ~/.cache/hw/chan/<project>/<task>.json (dir 0700, file 0600): what
// was asked for or given, never a value. `hw secret give|read` (package main) and `ask-invoker --secret` (package invokers)
// both write it, so the entry's shape lives in one place.
package chanidx

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// BrainerTask is a lane-level slot in the same index, not a valid executor task name.
const BrainerTask = ".brainer"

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
	RequestID    string `json:"request_id,omitempty"` // identity of a lane ask, even if its name, reason and time match
	Notice       string `json:"notice,omitempty"`     // lane answer: pending, or uncertain (do not resend without proof)
}

// Path is the index of one task under the secret dir (HW_SECRET_DIR, else ~/.cache/hw).
func Path(secretDir, proj, task string) string {
	return secretDir + "/chan/" + proj + "/" + task + ".json"
}

// Load is the task's entries; a missing or unreadable index is none.
func Load(secretDir, proj, task string) []Entry {
	es, _ := Read(secretDir, proj, task)
	return es
}

// Read is Load for a caller that must tell no index (nil error) from one it could not read.
func Read(secretDir, proj, task string) ([]Entry, error) {
	var es []Entry
	b, err := os.ReadFile(Path(secretDir, proj, task))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &es)
	}
	return es, err
}

// Edit is Update for a change that only touches entries already there: a task with no index has none, and gets no lock file.
func Edit(secretDir, proj, task string, change func([]Entry) ([]Entry, bool)) error {
	if _, err := os.Stat(Path(secretDir, proj, task)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return Update(secretDir, proj, task, change)
}

// Update keeps the load, change, and publish under one lock. The sidecar is never
// unlinked, including when closing a task: a waiter may already hold its inode.
func Update(secretDir, proj, task string, change func([]Entry) ([]Entry, bool)) error {
	p := Path(secretDir, proj, task)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(p+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	for {
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); !errors.Is(err, syscall.EINTR) {
			if err != nil {
				return err
			}
			break
		}
	}
	es, changed := change(Load(secretDir, proj, task))
	if !changed {
		return nil
	}
	if len(es) == 0 {
		if err := os.Remove(p); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return save(p, es)
}

func save(p string, es []Entry) error {
	b, _ := json.Marshal(es)
	f, err := os.CreateTemp(filepath.Dir(p), ".index-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), p)
}

// Release stops every entry naming the hold file from naming it: the hold slot (pending-reply-<seq>, numbered per ask kind and
// not spent by an undetermined delivery) is being written again, so the old entries' wake would answer the new asker. The entries
// stay, asked and unanswerable: a give of them stores the value and wakes nobody. One hold has at most one entry. This is the
// primary rule; the logical id `hw secret give` passes to channel-send is the backstop for the instant between the hold being
// written and Release running. Neither is redundant.
func Release(secretDir, proj, task, hold string) error {
	return Edit(secretDir, proj, task, func(es []Entry) ([]Entry, bool) {
		changed := false
		for i := range es {
			if es[i].PendingReply == hold {
				es[i].Unhold()
				changed = true
			}
		}
		return es, changed
	})
}

// Put makes e the one entry of its name, after the others.
func Put(secretDir, proj, task string, e Entry) error {
	return Update(secretDir, proj, task, func(es []Entry) ([]Entry, bool) {
		kept := es[:0]
		for _, o := range es {
			if o.Name != e.Name {
				kept = append(kept, o)
			}
		}
		return append(kept, e), true
	})
}
