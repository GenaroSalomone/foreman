package main

// A resolved step leaves the book 14 days after its resolution, in the write
// that resolves another, so the book does not grow for ever. It is appended to
// the lane's archive first. Pruning decides nothing: what ready(),
// applyEvidence, the review dedup or the cockpit still read stays.
import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	obligationArchive = "obligations.archive.jsonl"
	workKeptResolved  = 14 * 24 * time.Hour
)

// Resolutions carry no time only if they were written before this.
var workResolutionUndatedBefore = time.Date(2026, 12, 23, 3, 0, 0, 0, time.UTC)

type workArchiveLine struct {
	ID      string
	Step    *workStep    `json:",omitempty"`
	Attempt *workAttempt `json:",omitempty"`
}

func (b *obligationBook) pendingSteps() []*workStep {
	var pending []*workStep
	for _, s := range b.Steps {
		if s.State == workPending {
			pending = append(pending, s)
		}
	}
	return pending
}

func (b *obligationBook) prune(brain, lane string, now time.Time) error {
	held := map[string]bool{} // attempts that pending work still names
	builds := map[string]bool{}
	for _, s := range b.pendingSteps() {
		if s.Attempt != "" {
			held[s.Attempt] = true
		}
		if p := s.Dependency; p != nil && p.Build.Dir != "" {
			held[filepath.Base(p.Build.Dir)+"/"+p.Build.Seq] = true
			builds[p.Build.Task] = true
		}
		if a := b.Attempts[s.Attempt]; a != nil && a.Next != nil && a.Delivery == nil {
			builds[b.reservationTask(a)] = true // reserved before admission creates the dependency
		}
	}
	escalated := map[string]bool{} // cockpit-state closes a legacy mark by finding its resolved step
	var legacy assignmentBook
	if raw, err := os.ReadFile(filepath.Join(brain, lane, "assignments.json")); err == nil && json.Unmarshal(raw, &legacy) == nil {
		for id, a := range legacy {
			for key := range a.Escalated {
				escalated[id+"/"+key] = true
			}
		}
	}
	var lines []workArchiveLine
	gone := map[string]bool{}
	leaving := map[string]bool{}
	archivedGoals := map[string]string{} // evaluations leaving, even if their attempts stay
	for id, s := range b.Steps {
		if s.State != workResolved || s.Resolution == nil || s.Dependency != nil || s.Finding != nil || held[s.Attempt] || escalated[id] {
			continue // a dependency is what keeps applyEvidence from raising the same review again
		}
		at := workResolutionUndatedBefore
		if s.Resolution.At != nil {
			at = *s.Resolution.At
		}
		if now.Sub(at) <= workKeptResolved {
			continue
		}
		lines, leaving[id] = append(lines, workArchiveLine{ID: id, Step: s}), true
		if s.Attempt != "" {
			gone[s.Attempt] = true
			if a := b.Attempts[s.Attempt]; a != nil && id == a.Evaluation {
				archivedGoals[s.Attempt] = s.Goal
			}
		}
	}
	if len(lines) == 0 {
		return nil
	}
	for id, s := range b.Steps {
		if !leaving[id] {
			delete(gone, s.Attempt)
		}
	}
	if len(gone) != 0 && len(builds) != 0 {
		b.keepReservationRounds(builds, gone)
	}
	var drop []string
	for key := range gone {
		a := b.Attempts[key]
		if a == nil || a.PendingReport != nil {
			continue
		}
		if a.Report.valid() && a.workReviewRef() != "" {
			continue // the record that this head was reviewed stays
		}
		archived := *a
		if goal, ok := archivedGoals[key]; ok {
			archived.ArchivedGoal = &goal
		}
		lines = append(lines, workArchiveLine{ID: key, Attempt: &archived})
		drop = append(drop, key)
	}
	var out bytes.Buffer
	for _, l := range lines {
		if err := json.NewEncoder(&out).Encode(l); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(filepath.Join(brain, lane, obligationArchive), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(out.Bytes())
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err // nothing leaves the book before it is in the archive
	}
	for id := range leaving {
		delete(b.Steps, id)
	}
	for _, key := range drop {
		delete(b.Attempts, key)
	}
	for key, goal := range archivedGoals {
		if a := b.Attempts[key]; a != nil {
			a.ArchivedGoal = &goal
		}
	}
	return nil
}

func (b *obligationBook) reservationTask(a *workAttempt) string {
	if s := b.Steps[a.Dispatch]; s != nil && s.Task != "" {
		return s.Task // same task used by the approval projection
	}
	return a.Identity.Task
}

// Approval follows round_of receipts back to the pending build. Walk that
// graph in reverse so every round that can reach a reservation stays visible.
func (b *obligationBook) keepReservationRounds(builds, gone map[string]bool) {
	children := map[string][]string{}
	for _, a := range b.Attempts {
		if a.Identity.Dir != "" && a.Identity.Seq != "" {
			task := b.reservationTask(a)
			if parent := receiptValue(a.Identity.Dir, "round_of_t"+a.Identity.Seq); parent != "" && parent != task {
				children[parent] = append(children[parent], task)
			}
		}
	}
	var pending []string
	for task := range builds {
		pending = append(pending, task)
	}
	for i := 0; i < len(pending); i++ {
		for _, task := range children[pending[i]] {
			if !builds[task] {
				builds[task] = true
				pending = append(pending, task)
			}
		}
	}
	for key := range gone {
		if a := b.Attempts[key]; a != nil && builds[b.reservationTask(a)] {
			delete(gone, key)
		}
	}
}

// archivedWork finds the last archive line of a step or an attempt.
func archivedWork(brain, lane, id string) (found workArchiveLine) {
	raw, err := os.ReadFile(filepath.Join(brain, lane, obligationArchive))
	if err != nil {
		return found
	}
	quoted, _ := json.Marshal(id)
	for _, line := range strings.Split(string(raw), "\n") {
		var l workArchiveLine
		if strings.HasPrefix(line, `{"ID":`+string(quoted)+`,`) && json.Unmarshal([]byte(line), &l) == nil {
			found = l
		}
	}
	return found
}

// attempt returns the attempt, bringing an archived one back first, so a late
// report about it is matched and reopens its evaluation instead of finding nothing.
func (b *obligationBook) attempt(brain, lane, key string) *workAttempt {
	if b.Attempts[key] == nil {
		if a := archivedWork(brain, lane, key).Attempt; a != nil {
			b.Attempts[key] = a
		}
	}
	return b.Attempts[key]
}
