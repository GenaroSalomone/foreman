package setup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"hwcore/internal/jsonval"
)

// JDRecord is, in the brain, what an earlier run copied: how a copy of ours is told from a file of the person's.
const JDRecord = ".judgment-day-installed.json"

type jdFile struct {
	src, dst, verdict string // add, same, update or refuse
}

// JD is the planned copy of the skill and its three agents into the Claude config.
type JD struct {
	record string
	files  []jdFile
}

func sum(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func readRecord(path string) map[string]string {
	rec := map[string]string{}
	if b, err := os.ReadFile(path); err != nil || json.Unmarshal(b, &rec) != nil {
		return map[string]string{}
	}
	return rec
}

// PlanJD compares the checkout's copy with the config's. It never writes.
func PlanJD(src, cfg, brain string) (*JD, error) {
	j := &JD{record: brain + "/" + JDRecord}
	skill := src + "/_skills/judgment-day"
	err := filepath.WalkDir(skill, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			j.files = append(j.files, jdFile{src: p, dst: cfg + "/skills/judgment-day" + strings.TrimPrefix(p, skill)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	agents, err := filepath.Glob(src + "/_agents/jd-*.md")
	if err != nil {
		return nil, err
	}
	for _, a := range agents {
		j.files = append(j.files, jdFile{src: a, dst: cfg + "/agents/" + filepath.Base(a)})
	}
	sort.Slice(j.files, func(a, b int) bool { return j.files[a].dst < j.files[b].dst })
	rec := readRecord(j.record)
	for i := range j.files {
		f := &j.files[i]
		st, err := os.Lstat(f.dst)
		switch {
		case err != nil:
			f.verdict = "add"
			if underLinkOrFile(cfg, f.dst) {
				f.verdict = "refuse"
			}
		case jsonval.PyIsFile(f.dst) && sum(f.src) == sum(f.dst):
			f.verdict = "same"
		case st.Mode().IsRegular() && !underLinkOrFile(cfg, f.dst) && rec[f.dst] == sum(f.dst):
			f.verdict = "update"
		default:
			f.verdict = "refuse"
		}
	}
	return j, nil
}

// underLinkOrFile says that a directory between cfg and p is a link, or is not a directory.
func underLinkOrFile(cfg, p string) bool {
	for d := filepath.Dir(p); len(d) > len(cfg) && strings.HasPrefix(d, cfg); d = filepath.Dir(d) {
		if st, err := os.Lstat(d); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// Absent says this checkout ships no Judgment Day.
func (j *JD) Absent() bool { return len(j.files) == 0 }

// Active says the config already holds this checkout's copy.
func (j *JD) Active() bool {
	return !j.Absent() && !slices.ContainsFunc(j.files, func(f jdFile) bool { return f.verdict != "same" })
}

// Fresh says nothing of it is in the config yet.
func (j *JD) Fresh() bool {
	return !slices.ContainsFunc(j.files, func(f jdFile) bool { return f.verdict != "add" })
}

// Refused are the files of the person's that stop the copy.
func (j *JD) Refused() (out []string) {
	for _, f := range j.files {
		if f.verdict == "refuse" {
			out = append(out, f.dst)
		}
	}
	return out
}

// Apply copies what is missing or ours and out of date, and records it. It copies nothing over a refusal.
func (j *JD) Apply() (written []string, err error) {
	if len(j.Refused()) > 0 {
		return nil, errors.New("could not install Judgment Day")
	}
	for _, f := range j.files {
		if f.verdict == "same" {
			continue
		}
		// not Write: a backup beside an agent would be a file in the person's config that nobody asked for
		if _, err := copyFile(f.src, f.dst); err != nil {
			return written, err
		}
		written = append(written, f.dst)
	}
	old := readRecord(j.record)
	rec := maps.Clone(old)
	for _, f := range j.files {
		if st, err := os.Lstat(f.dst); err == nil && st.Mode().IsRegular() && sum(f.src) == sum(f.dst) {
			rec[f.dst] = sum(f.dst)
		}
	}
	if maps.Equal(rec, old) {
		return written, nil
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return written, err
	}
	return written, replace(j.record, append(b, '\n'), 0)
}
