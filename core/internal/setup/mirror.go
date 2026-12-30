package setup

import (
	"bytes"
	"errors"
	"fmt"
	"hwcore/internal/jsonval"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Mechanism refreshes what the installer owns in the brain: the mirrored directories, the Herdr
// app's layouts, hw-core, and the guards.
func Mechanism(o *Brain, log *Log) error {
	log.head("mechanism → " + o.Brain)
	if err := os.MkdirAll(o.Brain+"/setup/guards", 0o777); err != nil {
		return err
	}
	mirror := func(rel string, keep ...string) error {
		if err := os.MkdirAll(filepath.Dir(o.Brain+"/"+rel), 0o777); err != nil {
			return err
		}
		n, err := mirrorDir(o.Source+"/"+rel, o.Brain+"/"+rel, keep...)
		if err != nil {
			return fmt.Errorf("could not mirror %s into %s: %w", o.Source+"/"+rel, o.Brain+"/"+rel, err)
		}
		if name := filepath.Base(rel); n == 0 {
			log.ok(name + "/ up to date")
		} else {
			log.chg(fmt.Sprintf("%s/ — %d file(s) written", name, n))
		}
		return nil
	}
	// The binary and native are in place before bin/ is mirrored: its links point at them.
	if err := installCore(o, log); err != nil {
		return err
	}
	// bin/hw comes from the staged core, not from the release archive's compatibility marker.
	if err := mirror("bin", "hw"); err != nil {
		return err
	}
	rels := []string{"lib", "layouts"}
	mods, _ := filepath.Glob(o.Source + "/herdr-app/mods/foreman-*")
	for _, dir := range append([]string{o.Source + "/_agents", o.Source + "/cockpit"}, mods...) {
		if jsonval.PyIsDir(dir) {
			rels = append(rels, strings.TrimPrefix(dir, o.Source+"/"))
		}
	}
	for _, rel := range rels {
		if err := mirror(rel); err != nil {
			return err
		}
	}
	if err := dropInvokers(o); err != nil {
		return err
	}
	if err := herdrApp(o, log); err != nil {
		return err
	}

	// The reviewer's brief templates (`hw review` fills them from <brain>/docs), then the guards.
	// The brainer launchers look beside bin/ for these adapters; Pi also imports hw-executor.ts.
	files := []string{"setup/guards/agy_hook.py", "setup/pi/hw-brainer.ts", "setup/pi/hw-executor.ts"}
	for _, f := range []string{"docs/REVIEW-BRIEF.md", "docs/REVIEW-DELTA-BRIEF.md"} {
		if jsonval.PyIsFile(o.Source + "/" + f) {
			files = append(files, f)
		}
	}
	for _, g := range []string{"deny_repo_writes.py", "deny_repo_writes_ask.py", "deny_executor_repo_writes.py", "specialist_roster.py",
		"lane_housekeeping.py", "deny_brain_writes.py", "deny_brain_writes_shell.py", "deny_brain_writes_main.py"} {
		files = append(files, "setup/guards/"+g)
	}
	for _, f := range files {
		changed, err := copyFile(o.Source+"/"+f, o.Brain+"/"+f)
		if err != nil {
			return err
		}
		log.wrote(changed, f, "")
	}
	if err := mirror("setup/guards/brain-guard"); err != nil {
		return err
	}
	// The brain guard's list of programs is the operator's to extend: written once.
	const list = "setup/suite-data/brain-guard-programs.txt"
	if _, err := os.Lstat(o.Brain + "/" + list); err == nil {
		log.ok(list + " (yours, kept)")
		return nil
	}
	if _, err := copyFile(o.Source+"/"+list, o.Brain+"/"+list); err != nil {
		return err
	}
	log.chg(list)
	return nil
}

// copyFile puts src at dst with src's mode, by rename: a file in use is never written into. Content
// that is already there is left alone.
func copyFile(src, dst string) (changed bool, err error) {
	st, err := os.Stat(src)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	if have, err := os.Lstat(dst); err == nil && have.Mode() == st.Mode() && have.Mode().IsRegular() {
		if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, data) {
			return false, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return false, err
	}
	return true, replace(dst, data, st.Mode()&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky))
}

// mirrorDir makes dst the same tree as src (content, mode and links), deleting what src does not
// have, and counts the entries it wrote or deleted. Kept names are managed separately.
func mirrorDir(src, dst string, kept ...string) (n int, err error) {
	st, err := os.Lstat(src)
	if err != nil {
		return 0, err
	}
	have, err := os.Lstat(dst)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	// a file that becomes a link is renamed over by relink below: bin/ commands are never absent
	if have != nil && have.Mode().Type() != st.Mode().Type() && !(st.Mode()&fs.ModeSymlink != 0 && have.Mode().IsRegular()) {
		if err := os.RemoveAll(dst); err != nil {
			return 0, err
		}
		have = nil
	}
	mode := st.Mode() & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
	switch {
	case st.Mode()&fs.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if old, e := os.Readlink(dst); err != nil || (e == nil && old == link) {
			return 0, err
		}
		return 1, relink(link, dst)
	case !st.IsDir():
		changed, err := copyFile(src, dst)
		if changed {
			return 1, err
		}
		if err == nil {
			err = os.Chmod(dst, mode)
		}
		return 0, err
	}
	if have == nil {
		n = 1
		if err := os.Mkdir(dst, 0o777); err != nil {
			return 0, err
		}
	}
	if err := os.Chmod(dst, mode|0o700); err != nil {
		return n, err
	}
	from, err := os.ReadDir(src)
	if err != nil {
		return n, err
	}
	there, err := os.ReadDir(dst)
	if err != nil {
		return n, err
	}
	keep := map[string]bool{}
	for _, name := range kept {
		keep[name] = true
	}
	for _, e := range from {
		keep[e.Name()] = true
	}
	for _, e := range there {
		if !keep[e.Name()] {
			// each entry that goes counts, as rsync lists them
			filepath.WalkDir(dst+"/"+e.Name(), func(string, fs.DirEntry, error) error { n++; return nil })
			if err := os.RemoveAll(dst + "/" + e.Name()); err != nil {
				return n, err
			}
		}
	}
	for _, e := range from {
		if slices.Contains(kept, e.Name()) {
			continue
		}
		m, err := mirrorDir(src+"/"+e.Name(), dst+"/"+e.Name())
		if n += m; err != nil {
			return n, err
		}
	}
	return n, nil
}
