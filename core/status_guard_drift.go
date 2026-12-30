package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"hwcore/internal/gate"
	"hwcore/internal/setup"
	"hwcore/internal/verdict"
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
	policy := filepath.Join(root, verdict.AttributionPatternFile)
	if st, err := os.Lstat(policy); err == nil {
		entries = append(entries, fs.FileInfoToDirEntry(st))
	}
	var out, missing, hints []string
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		n := e.Name()
		installed, err := os.ReadFile(filepath.Join(hooksDir, n))
		if os.IsNotExist(err) {
			if hint, managed := guardInstallHint(n); managed {
				missing = append(missing, n)
				if !slices.Contains(hints, hint) {
					hints = append(hints, hint)
				}
			}
		}
		if err != nil {
			continue
		}
		rel := filepath.Join("setup", "guards", n)
		if n == filepath.Base(verdict.AttributionPatternFile) {
			rel = verdict.AttributionPatternFile
		}
		tree, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil || bytes.Equal(installed, tree) {
			continue
		}
		hint, _ := guardInstallHint(n)
		out = append(out, "guards: ~/.claude/hooks/"+n+" differs from "+rel+" — Claude executors run the INSTALLED copy, not the tree's; "+hint)
	}
	if len(missing) != 0 {
		out = append(out, "guards: missing from ~/.claude/hooks: "+strings.Join(missing, ", ")+" — "+strings.Join(hints, "; "))
	}
	return out
}

// guardInstallHint gives the installer and whether the tree declares one for this guard.
func guardInstallHint(n string) (string, bool) {
	if slices.Contains(setup.DispatcherGuards[:], n) || n == filepath.Base(verdict.AttributionPatternFile) {
		return "run `core/dist/dev/foreman-dev install-guard-dispatcher` from the main checkout (build: `go -C core build -o dist/dev/foreman-dev ./cmd/foreman-dev`) (the brainer's step; an executor never writes ~/.claude*)", true
	}
	return "no maintainer installer manages it: copy it by hand (the brainer's step; an executor never writes ~/.claude*)", false
}

// hookLines are what `hooks check` finds in a brain that has the gate; git itself says nothing about a hook it does not run.
func hookLines(root string) []string {
	if _, err := os.Stat(filepath.Join(root, "setup/install/install-hooks.sh")); err != nil {
		return nil
	}
	var out []string
	for _, w := range gate.Check(verdict.Repo{Dir: root}, gate.Hooks) {
		out = append(out, "hooks: "+w+" — run `bash setup/install/install-hooks.sh`")
	}
	return out
}

// statusHookLines is hookLines for a maintainer's checkout only: an export leaves setup/export/ out, and outside a checkout git has no hooks.
func statusHookLines(root string) []string {
	for _, p := range []string{".git", "setup/export/manifest"} {
		if _, err := os.Stat(filepath.Join(root, p)); err != nil {
			return nil
		}
	}
	return hookLines(root)
}

// guardDriftOutput is what `hw status` prints after the audits.
func (a *app) guardDriftOutput() []byte {
	root := a.getenv("HW_CORE_ROOT")
	if root == "" {
		root = a.c.Brain
	}
	home := a.getenv("HOME")
	if root == "" || home == "" {
		return nil
	}
	lines := guardDriftLines(root, home)
	for _, w := range statusHookLines(root) {
		lines = append(lines, a.Term.CErr+w+a.Term.C0)
	}
	if len(lines) == 0 {
		return nil
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}
