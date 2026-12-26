package verdict

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Need is how much a verdict has to prove.
type Need int

const (
	Fast Need = iota // <tree>.fast or better
	Full             // gate=full, a TRACKED only headline, the Go implementation
	Cold             // Full, run without the cache, one hop at most off a real full run
)

var (
	hex40   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	red     = regexp.MustCompile(`(?im)^(result|status)=.*(fail|\bred\b)`)
	redLine = regexp.MustCompile(`(?i)fail|\bred\b`)
	tracked = regexp.MustCompile(`^[0-9]+ tests passed  \(TRACKED only`)
	jobRow  = regexp.MustCompile(`(?m)^[^\t\n]*\t[^\t\n]*\t(ok|red)(\t[^\t\n]*)?$`)
)

// Verdict is the `key=value` lines of one verdict file.
type Verdict struct{ body string }

// New is a verdict of the pairs key, value, in that order; an empty value leaves the line out.
func New(pairs ...string) Verdict {
	var b strings.Builder
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			fmt.Fprintf(&b, "%s=%s\n", pairs[i], strings.ReplaceAll(pairs[i+1], "\n", " "))
		}
	}
	return Verdict{b.String()}
}

// Get is the value of the first line of key.
func (v Verdict) Get(key string) string {
	for _, l := range strings.Split(v.body, "\n") {
		if val, ok := strings.CutPrefix(l, key+"="); ok {
			return val
		}
	}
	return ""
}

// Quarantined says a headline, or a refusal that quotes one, is a train's QUARANTINED record: a job was red.
func Quarantined(s string) bool { return strings.Contains(s, "QUARANTINED") }

// Answer is what Covers found. How is "" when nothing covers, and Why says what the exact tree's file lacked.
type Answer struct {
	Tree  string // the verified tree
	By    Verdict
	How   string // exact | docs | notes
	Paths []string
	Why   string
}

func (a Answer) OK() bool { return a.How != "" }

// Store is the verdicts of a repository, under its common git directory.
type Store struct {
	Common string
	Paths  Paths // the git questions of a cover are asked in Paths.Repo
	Clean  bool  // the reader calls the answer green, so a QUARANTINED one (a job was red) is none; a push takes it
}

func (s Store) Dir() string { return filepath.Join(s.Common, "hw-push-verified") }

// read is one verdict file; ok is false only when there is none.
func (s Store) read(name string) (Verdict, bool, error) {
	b, err := os.ReadFile(filepath.Join(s.Dir(), name))
	if errors.Is(err, fs.ErrNotExist) {
		return Verdict{}, false, nil
	}
	if err != nil {
		return Verdict{}, false, fmt.Errorf("unreadable verdict: %w", err)
	}
	return Verdict{string(b)}, true, nil
}

// lacks is why v does not prove need of tree, "" when it does.
func (s Store) lacks(v Verdict, tree string, need Need) (string, error) {
	switch {
	case v.Get("tree") != tree:
		return "it does not name this tree", nil
	case cmp.Or(v.Get("impl"), "go") != "go":
		return "it measured impl=" + v.Get("impl"), nil
	case red.MatchString(v.body):
		return "it is red", nil
	case s.Clean && Quarantined(v.Get("headline")):
		return "it is not green: " + v.Get("headline"), nil
	}
	if need == Fast {
		if v.Get("gate") != "fast" {
			return "it is not gate=fast", nil
		}
		if redLine.MatchString(v.Get("headline")) { // a full one is held to its count: a quarantine's names what was red
			return "it is red", nil
		}
		return "", nil
	}
	if v.Get("gate") != "full" {
		return "it is not gate=full", nil
	}
	if !tracked.MatchString(v.Get("headline")) {
		return "its headline is no TRACKED only count", nil
	}
	if need == Cold {
		return s.notCold(v, tree)
	}
	return "", nil
}

// coldReason is shared by the candidate and the real full run it trusts.
func coldReason(v Verdict, tree string) string {
	if v.Get("cold") == "0" {
		return "was recorded with the verdict cache on"
	}
	if n := v.Get("replayed"); n != "" && n != "0" {
		age, err := strconv.Atoi(v.Get("replayed_age_seconds"))
		if v.Get("replayed_from_tree") != tree {
			return "replayed jobs from another tree"
		}
		if err != nil || age < 0 || age >= int((24*time.Hour).Seconds()) {
			return "replayed jobs from a run 24 hours old or of invalid age"
		}
	}
	return ""
}

func (s Store) notCold(v Verdict, tree string) (string, error) {
	if why := coldReason(v, tree); why != "" {
		return "it " + why, nil
	}
	if v.Get("incremental") != "1" {
		return "", nil
	}
	base := v.Get("base_tree")
	if v.Get("chain_depth") != "1" || !hex40.MatchString(base) {
		return "it is incremental and not one hop off a named base", nil
	}
	name := base + ".subjects"
	if v.Get("platform") == "linux" {
		name = base + ".linux.subjects"
	}
	record, ok, err := s.read(name)
	if err != nil {
		return "", err
	}
	// setup/verdict-incremental usable_base: the head of the record, then one row per job
	h, rows, _ := strings.Cut(record.body, "\n\n")
	head := Verdict{h}
	if !ok || head.Get("kind") != "full" || head.Get("tree") != base || cmp.Or(head.Get("impl"), "go") != "go" ||
		head.Get("platform") != v.Get("platform") || head.Get("runner_red") != "0" || !jobRow.MatchString(rows) {
		return "its base is not a recorded real full run", nil
	}
	of, ok, err := s.read(base)
	if err != nil || !ok {
		return "", err
	}
	if why := coldReason(of, base); why != "" {
		return "its base " + why, nil
	}
	return "", nil
}

// Covers is the one reader: the verdict of this exact tree, else, for what allow names, the newest one of a tree that differs
// only in that. An error is always a refusal.
func (s Store) Covers(tree string, need Need, allow Cover) (Answer, error) {
	if !hex40.MatchString(tree) {
		return Answer{}, fmt.Errorf("%q is no tree id", tree)
	}
	no := Answer{Why: "no verdict of this tree"}
	exact := []string{tree}
	if need == Fast {
		exact = []string{tree + ".fast", tree}
	}
	for _, name := range exact {
		v, ok, err := s.read(name)
		if err != nil {
			return Answer{}, err
		}
		if !ok {
			continue
		}
		level := need
		if need == Fast && name == tree {
			level = Full
		}
		why, err := s.lacks(v, tree, level)
		if err != nil {
			return Answer{}, err
		}
		if why == "" {
			return Answer{Tree: tree, By: v, How: "exact"}, nil
		}
		no.Why = name + ": " + why
	}
	if allow == 0 {
		return no, nil
	}
	return s.cover(tree, max(need, Full), allow, no)
}

type candidate struct {
	tree string
	v    Verdict
	at   time.Time
}

// usable are the verdicts proving need of a tree git still has, newest file first.
func (s Store) usable(need Need) ([]candidate, error) {
	entries, err := os.ReadDir(s.Dir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unreadable verdict directory: %w", err)
	}
	var found []candidate
	var ids strings.Builder
	for _, e := range entries {
		if !hex40.MatchString(e.Name()) {
			continue
		}
		v, ok, err := s.read(e.Name())
		if err != nil {
			return nil, err
		}
		why := "gone"
		if ok {
			if why, err = s.lacks(v, e.Name(), need); err != nil {
				return nil, err
			}
		}
		info, err := e.Info()
		if why != "" || err != nil {
			continue
		}
		found = append(found, candidate{e.Name(), v, info.ModTime()})
		ids.WriteString(e.Name() + "\n")
	}
	if len(found) == 0 {
		return nil, nil
	}
	have, err := s.Paths.Repo.Pipe(ids.String(), "cat-file", "--batch-check=%(objecttype)")
	if err != nil {
		return nil, err
	}
	kinds := strings.Split(have, "\n")
	if len(kinds) != len(found) {
		return nil, errors.New("git cat-file answered for another number of trees")
	}
	kept := found[:0]
	for i, c := range found {
		if kinds[i] == "tree" {
			kept = append(kept, c)
		}
	}
	slices.SortStableFunc(kept, func(a, b candidate) int { return b.at.Compare(a.at) })
	return kept, nil
}

// cover asks git for the differences of every candidate in one process.
func (s Store) cover(tree string, need Need, allow Cover, no Answer) (Answer, error) {
	found, err := s.usable(need)
	if err != nil {
		return Answer{}, err
	}
	var pairs strings.Builder
	for _, c := range found {
		if c.tree != tree {
			pairs.WriteString(c.tree + " " + tree + "\n")
		}
	}
	if pairs.Len() == 0 {
		return no, nil
	}
	raw, err := s.Paths.Repo.Pipe(pairs.String(), "diff-tree", "--stdin", "-r", "--no-renames", "--name-status")
	if err != nil {
		return Answer{}, err
	}
	diffs := map[string][]change{}
	from := ""
	for _, l := range strings.Split(raw, "\n") {
		if status, path, ok := strings.Cut(l, "\t"); ok {
			diffs[from] = append(diffs[from], change{status, path})
		} else {
			from, _, _ = strings.Cut(l, " ")
		}
	}
	for _, c := range found {
		if len(diffs[c.tree]) == 0 {
			continue
		}
		paths, ok, err := s.Paths.judge(c.tree, tree, diffs[c.tree], allow)
		if err != nil {
			return Answer{}, err
		}
		if !ok {
			continue
		}
		how := "docs"
		if slices.ContainsFunc(paths, notesPath.MatchString) {
			how = "notes"
		}
		return Answer{Tree: c.tree, By: c.v, How: how, Paths: paths}, nil
	}
	return no, nil
}

// Stage writes v beside its final name, which is <tree>, or <tree>.fast for gate=fast, with suffix; the caller renames it.
func (s Store) Stage(v Verdict, suffix string) (tmp, path string, err error) {
	name := v.Get("tree")
	if !hex40.MatchString(name) {
		return "", "", fmt.Errorf("%q is no tree id", name)
	}
	if v.Get("gate") == "fast" {
		name += ".fast"
	}
	path = filepath.Join(s.Dir(), name+suffix)
	tmp = fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if err := os.MkdirAll(s.Dir(), 0o755); err != nil {
		return "", "", err
	}
	return tmp, path, os.WriteFile(tmp, []byte(v.body), 0o644)
}

// Write is the one writer: a reader sees the whole file or none.
func (s Store) Write(v Verdict) error {
	tmp, path, err := s.Stage(v, "")
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil && tmp != "" {
		os.Remove(tmp)
	}
	return err
}
