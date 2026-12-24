package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// guardDriftLines reports missing installer-managed guards and installed copies that differ from the tree.
// Claude runs the installed copy; nothing here writes under ~/.claude*.
func guardDriftLines(root, home string) []string {
	treeDir := filepath.Join(root, "setup", "guards")
	hooksDir := filepath.Join(home, ".claude", "hooks")
	entries, err := os.ReadDir(treeDir)
	if err != nil {
		return nil
	}
	var out, missing, hints []string
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		n := e.Name()
		installed, err := os.ReadFile(filepath.Join(hooksDir, n))
		if os.IsNotExist(err) {
			if hint, managed := guardInstallHint(root, n); managed {
				missing = append(missing, n)
				if !slices.Contains(hints, hint) {
					hints = append(hints, hint)
				}
			}
		}
		if err != nil {
			continue
		}
		tree, err := os.ReadFile(filepath.Join(treeDir, n))
		if err != nil || bytes.Equal(installed, tree) {
			continue
		}
		hint, _ := guardInstallHint(root, n)
		out = append(out, "guards: ~/.claude/hooks/"+n+" differs from setup/guards/"+n+" — Claude executors run the INSTALLED copy, not the tree's; "+hint)
	}
	if len(missing) != 0 {
		out = append(out, "guards: missing from ~/.claude/hooks: "+strings.Join(missing, ", ")+" — "+strings.Join(hints, "; "))
	}
	return out
}

// guardInstallHint gives the installer and whether the tree declares one for this guard.
func guardInstallHint(root, n string) (string, bool) {
	dir := filepath.Join(root, "setup", "install")
	scripts, _ := filepath.Glob(filepath.Join(dir, "*.sh"))
	sort.Strings(scripts)
	for _, s := range scripts {
		if b, err := os.ReadFile(s); err == nil && bytes.Contains(b, []byte(n)) {
			return "run `bash setup/install/" + filepath.Base(s) + "` (the brainer's step; an executor never writes ~/.claude*)", true
		}
	}
	return "no installer under setup/install/ names it: copy it by hand (the brainer's step; an executor never writes ~/.claude*)", false
}

// guardDriftOutput is what `hw status` prints after the audits.
func (a *app) guardDriftOutput() []byte {
	root := a.getenv("HW_CORE_ROOT")
	if root == "" {
		root = a.c.brain
	}
	home := a.getenv("HOME")
	if root == "" || home == "" {
		return nil
	}
	lines := guardDriftLines(root, home)
	if len(lines) == 0 {
		return nil
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}
