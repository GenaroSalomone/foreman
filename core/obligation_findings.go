package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"hwcore/invokers"
)

type workFinding struct {
	Owner, Target, Criterion string
}

type findingIndex struct {
	Hash string
	At   time.Time
}

func (b *obligationBook) findingIndex(envelope string) (prior findingIndex) {
	if b != nil {
		_ = json.Unmarshal(b.Indexed[envelope], &prior) // older books recorded only presence
	}
	return
}

func recordFindingsAt(brain, lane, dir string, source findingRefusal) error {
	envelope, report := source.Envelope, strings.TrimRight(source.Report, "\n")
	index, problem, present := invokers.FindingsIndex(report)
	if !assignmentLanePath(brain, lane) || envelope == "" || strings.ContainsAny(envelope, " /\r\n") {
		// An unscoped close has nothing to index unless it carries a run or explicit findings.
		if !RunIDPattern.MatchString(strings.SplitN(envelope, ":", 2)[0]) && !present {
			return nil
		}
		return errors.New("finding needs a lane and report envelope")
	}
	if problem != "" {
		index = []string{"Read the report (no valid Findings index)"}
	}
	hash, prefix := assignmentDigest(report), "finding/"+envelope+"/"
	changed := false
	err := obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		prior := b.findingIndex(envelope)
		if source.At.Before(prior.At) {
			return false, nil
		}
		if source.Error != "" {
			// A live retry may have settled this snapshot while ready waited for the book lock.
			pending := false
			if err := findingRefusals(dir, lane, b, func(r findingRefusal) {
				pending = pending || r.Envelope == envelope && r.At.Equal(source.At) && r.Report == source.Report
			}); err != nil || !pending {
				return false, err
			}
		}
		if hash == prior.Hash || len(index) == 0 && b.Indexed[envelope] == nil {
			return false, settleFindingRefusal(dir, lane, source)
		}
		version := uint64(1)
		if b.Indexed[envelope] != nil {
			version = b.Revision + 1 // invalidate claims on the replaced generation
			for id := range b.Steps {
				if strings.HasPrefix(id, prefix) {
					delete(b.Steps, id)
				}
			}
		}
		if b.Indexed == nil {
			b.Indexed = make(map[string]json.RawMessage)
		}
		b.Indexed[envelope], _ = json.Marshal(findingIndex{hash, source.At})
		for i, text := range index {
			b.Steps[fmt.Sprint(prefix, i+1)] = &workStep{Kind: workDecide, State: workPending, Version: version, Task: source.Task, Evidence: text, Finding: &workFinding{}}
		}
		changed = true
		return true, nil
	})
	if err == nil && changed {
		return settleFindingRefusal(dir, lane, source)
	}
	return err
}

func decideFinding(s *workStep, version uint64, in workDecision, now time.Time, orders turnOrders) (bool, error) {
	if s.Version != version || !s.claimedBy(in.Token, now) || strings.TrimSpace(in.Evidence) == "" || in.Successor != nil || in.FinishGoal {
		return false, errors.New("finding decision needs the current version and evidence")
	}
	if in.Order != "" && !slices.ContainsFunc(orders, func(order turnOrder) bool { return order.digest == in.Order || order.text == in.Order }) {
		return false, errors.New("declared order is not in the current ledger")
	}
	if in.Reopen && s.State == workResolved && in.Plan == nil && in.WaitUntil == nil {
		s.Evidence += "\nPrior " + s.Resolution.Result + ": " + s.Resolution.Evidence + "\nReopened: " + in.Evidence
		s.State, s.Resolution = workPending, nil
		s.Version++
		return true, nil
	}
	if s.State != workPending || in.Reopen {
		return false, errors.New("finding is not pending")
	}
	switch {
	case in.Plan != nil:
		if strings.TrimSpace(in.Plan.Owner) == "" || strings.TrimSpace(in.Plan.Target) == "" || strings.TrimSpace(in.Plan.Criterion) == "" || in.WaitUntil != nil {
			return false, errors.New("assignment needs owner, target version and acceptance criterion")
		}
		s.Finding, s.WaitUntil = in.Plan, nil
	case in.WaitUntil != nil:
		if !in.WaitUntil.After(now) || in.WaitUntil.After(now.Add(24*time.Hour)) {
			return false, errors.New("wait needs an alarm within the next 24 hours")
		}
		s.WaitUntil = in.WaitUntil
	default:
		if s.Finding.Owner == "" || s.Finding.Target == "" || s.Finding.Criterion == "" {
			return false, errors.New("assign an owner, target version and criterion before accepting closing proof")
		}
		s.resolve("done", in.Evidence)
		return true, nil
	}
	s.Evidence += "\nDecision: " + in.Evidence
	s.Version++
	s.Claim = nil
	return true, nil
}

type findingRefusal struct {
	Envelope, Task, Report, Error string
	At                            time.Time
}

// Reuse dispatch telemetry for write failures. It survives closing a pane
// and is not used to queue or redeliver the report.
func indexFindings(brain, lane, task, envelope, report string) error {
	reportIndex := findingRefusal{Envelope: envelope, Task: task, Report: report, At: time.Now()}
	dir := findingTelemetry(brain, os.Getenv)
	err := recordFindingsAt(brain, lane, dir, reportIndex)
	if err == nil || !assignmentID.MatchString(lane) {
		return err
	}
	reportIndex.Error = err.Error()
	return errors.Join(err, appendFindingEvent(dir, lane, reportIndex))
}

// A settlement uses the existing telemetry, not a book generation. Record
// acceptance even if the earlier writer has not yet appended its refusal.
func settleFindingRefusal(dir, lane string, accepted findingRefusal) error {
	if dir == "" {
		return nil
	}
	return appendFindingEvent(dir, lane, findingRefusal{Envelope: accepted.Envelope, At: accepted.At})
}

func appendFindingEvent(dir, lane string, event findingRefusal) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, lane+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	frame, err := findingFrame(event)
	if err != nil {
		return err
	}
	_, err = f.WriteString(frame)
	return errors.Join(err, f.Sync())
}

func findingFrame(event findingRefusal) (string, error) {
	data, err := json.Marshal(struct {
		Refused findingRefusal `json:"finding_refused"`
	}{event})
	// A previous append may have stopped before its trailing line feed.
	return "\n" + string(data) + "\n", err
}

// The detached process appends this only when its final notice fails.
func deferFinding(brain, lane, task, envelope, report string) (string, string) {
	path, pathErr := filepath.Abs(filepath.Join(findingTelemetry(brain, os.Getenv), lane+".jsonl"))
	frame, frameErr := findingFrame(findingRefusal{Envelope: envelope, Task: task, Report: report, Error: "final notice undelivered", At: time.Now()})
	if !assignmentID.MatchString(lane) || pathErr != nil || frameErr != nil {
		return "", ""
	}
	return path, frame
}

func findingTelemetry(brain string, g func(string) string) string {
	if dir := g("HW_LEDGER_DIR"); dir != "" {
		return dir
	}
	work := orDefaultStr(g("WORK"), assignmentTable(brain, g).Work)
	return filepath.Join(orDefaultStr(work, filepath.Join(g("HOME"), "work")), ".hw-ledger")
}

func findingRefusals(dir, lane string, b *obligationBook, visit func(findingRefusal)) error {
	data, err := os.ReadFile(filepath.Join(dir, lane+".jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	latest := map[string]findingRefusal{}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, `{"finding_refused":`) {
			continue
		}
		var row struct {
			Refused findingRefusal `json:"finding_refused"`
		}
		if json.Unmarshal([]byte(line), &row) == nil {
			r := row.Refused
			prior := latest[r.Envelope]
			if r.At.After(prior.At) || r.At.Equal(prior.At) && r.Error == "" {
				latest[r.Envelope] = r
			}
		}
	}
	for _, r := range latest {
		prior := b.findingIndex(r.Envelope)
		if r.Error != "" && prior.Hash != assignmentDigest(strings.TrimRight(r.Report, "\n")) && (prior.At.IsZero() || r.At.After(prior.At)) {
			visit(r)
		}
	}
	return nil
}

func (a *app) findingStatus(project string) {
	for _, lane := range a.c.T.Names {
		if project != "" && lane != project {
			continue
		}
		b, err := readWorkBook(a.c.Brain, lane)
		findingRefusals(a.nextLedgerDir(), lane, b, func(r findingRefusal) {
			a.Warn(lane + ": finding write refused for " + r.Envelope + " — " + r.Error + "; `ledger work ready` retries locally")
		})
		if err != nil {
			if !os.IsNotExist(err) {
				a.Warn(lane + ": work list unavailable: " + err.Error())
			}
			continue
		}
		var ids []string
		for id, s := range b.Steps {
			if s.Finding != nil && s.State == workPending && s.Finding.Owner == "" {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			a.Info(lane + ": finding without decision " + id + " — " + b.Steps[id].Task + " — " + strings.SplitN(b.Steps[id].Evidence, "\n", 2)[0])
		}
	}
}
