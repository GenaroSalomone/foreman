package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

func owedSection(text string) (before, owed, after string, err error) {
	offset, start, end := 0, -1, len(text)
	for _, line := range strings.SplitAfter(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			if start >= 0 && end == len(text) {
				end = offset
			}
			if strings.TrimSpace(line[3:]) == "Owed" {
				if start >= 0 {
					return "", "", "", errors.New("cannot migrate a ledger with multiple Owed sections")
				}
				start = offset
			}
		}
		offset += len(line)
	}
	if start >= 0 {
		return text[:start], text[start:end], text[end:], nil
	}
	return text, "", "", nil
}

func owedEntries(owed string) []string {
	_, body, _ := strings.Cut(owed, "\n")
	var entries []string
	for _, line := range strings.SplitAfter(body, "\n") {
		if line == "" {
			continue
		}
		if len(entries) == 0 || strings.HasPrefix(line, "- ") || strings.TrimSpace(line) != "" && line[0] != ' ' && line[0] != '\t' {
			entries = append(entries, line)
		} else {
			entries[len(entries)-1] += line
		}
	}
	return entries
}

func owedID(section string, index int) string {
	return fmt.Sprintf("legacy-owed/%s/%d", assignmentDigest(section), index+1)
}

// Take both writer locks, and persist the destination first in each direction.
func migrateOwed(brain, lane string, reverse bool) (bool, error) {
	dir := filepath.Join(brain, lane)
	lock, err := os.OpenFile(filepath.Join(dir, ".ledger.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return false, err
	}
	path := filepath.Join(dir, "ledger.md")
	changed := false
	err = assignmentFileTxn(brain, lane, obligationFile, true, func(current []byte) ([]byte, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(raw) {
			return nil, errors.New("cannot migrate a ledger that is not UTF-8")
		}
		before, owed, after, err := owedSection(string(raw))
		if err != nil {
			return nil, err
		}
		b, err := decodeObligationBook(current)
		if current == nil {
			b, err = newObligationBook(), nil
			b.Format = workListFormat
		}
		if err != nil {
			return nil, err
		}
		if reverse {
			if current == nil {
				return nil, nil
			}
			if err := b.restoreOwed(path, before, owed, after); err != nil {
				return nil, err
			}
			changed = true
			if b.Format == workListFormat {
				return nil, os.Remove(filepath.Join(dir, obligationFile))
			}
			return json.Marshal(b)
		}
		if owed == "" {
			if b.Format == workListFormat && b.LegacyOwed == "" && isFile(filepath.Join(dir, "assignments.json")) {
				return nil, errAssignmentCutoverRetired
			}
			return nil, nil
		}
		if b.LegacyOwed != "" && b.LegacyOwed != owed {
			return nil, errors.New("Owed changed after its snapshot; reconcile before retrying")
		}
		if b.LegacyOwed == "" {
			b.LegacyOwed = owed
			b.OwedBefore, _, _ = strings.Cut(after, "\n")
			b.OwedVersions = map[string]uint64{"": 0} // distinguish an empty snapshot from an old book without one
			for id, step := range b.Steps {
				b.OwedVersions[id] = step.Version
			}
			for i, entry := range owedEntries(owed) {
				if strings.TrimSpace(entry) != "" {
					b.Steps[owedID(owed, i)] = &workStep{Kind: workDecide, State: workPending, Version: 1, Evidence: entry, Finding: &workFinding{}}
				}
			}
			b.Revision++
			encoded, err := json.Marshal(b)
			if err != nil {
				return nil, err
			}
			if err := writeAssignmentFile(filepath.Join(dir, obligationFile), encoded); err != nil {
				return nil, err
			}
		}
		changed = true
		return nil, (&fsx{}).writeAtomic(path, []byte(before+after), 0600)
	})
	return changed, err
}

func (b *obligationBook) restoreOwed(path, before, owed, after string) error {
	var unresolved []string
	heading, _, newline := strings.Cut(b.LegacyOwed, "\n")
	if newline {
		heading += "\n"
	}
	restored := heading
	for i, entry := range owedEntries(b.LegacyOwed) {
		id := owedID(b.LegacyOwed, i)
		if s := b.Steps[id]; s == nil || s.Version == 1 && s.Claim == nil {
			restored += entry
			delete(b.Steps, id)
		}
	}
	for id, s := range b.Steps {
		reportRow := s.Finding != nil || b.Format == workListFormat
		if s.State != workResolved && (reportRow || b.OwedVersions != nil && b.OwedVersions[id] != s.Version) {
			unresolved = append(unresolved, id)
		}
		if reportRow {
			delete(b.Steps, id)
		}
	}
	if len(unresolved) != 0 {
		slices.Sort(unresolved)
		return fmt.Errorf("cannot roll back with unresolved rows: %s", strings.Join(unresolved, ", "))
	}
	if owed != "" && owed != restored && owed != b.LegacyOwed {
		return errors.New("cannot roll back over an edited Owed section")
	}
	if owed == "" && b.OwedBefore != "" {
		ledger, boundary := "\n"+before+"\n", "\n"+b.OwedBefore+"\n"
		i := strings.Index(ledger, boundary)
		if i < 0 || strings.LastIndex(ledger, boundary) != i {
			return errors.New("cannot find the original Owed boundary")
		}
		before, after = before[:i], before[i:]
	}
	b.LegacyOwed, b.OwedBefore, b.OwedVersions, b.Indexed = "", "", nil, nil
	if restored == owed {
		return nil
	}
	return (&fsx{}).writeAtomic(path, []byte(before+restored+after), 0600)
}
