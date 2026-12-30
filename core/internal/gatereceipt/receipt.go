// Package gatereceipt records what an executor's own gate actually ran.
package gatereceipt

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hwcore/internal/verdict"
)

type checkout struct {
	head, tree string
	clean      bool
}

func state(repo verdict.Repo) (checkout, bool) {
	ids, err := repo.Git("rev-parse", "HEAD^{commit}", "HEAD^{tree}")
	head, tree, ok := strings.Cut(ids, "\n")
	if err != nil || !ok {
		return checkout{}, false
	}
	dirty, err := repo.Git("status", "--porcelain", "--untracked-files=normal")
	return checkout{head, tree, dirty == ""}, err == nil
}

// FreshPaths verifies the paths file byte for byte against the current merge-base diff.
func FreshPaths(repo verdict.Repo, file string) bool {
	base, err := repo.Git("merge-base", "HEAD", "main")
	if err != nil {
		return false
	}
	// Use the same Git configuration as the command that writes the paths file.
	cmd := exec.Command("git", "diff", "--name-only", base)
	cmd.Dir, cmd.Env = repo.Dir, append(os.Environ(), repo.Env...)
	diff, err := cmd.Output()
	b, readErr := os.ReadFile(file)
	return err == nil && readErr == nil && string(b) == string(diff)
}

// Begin captures the start of a gate. The returned function appends one row, including on failure.
func Begin(repo verdict.Repo, getenv func(string) string, line, paths string) func(int) {
	work, run := getenv("HW_WORKDIR"), getenv("HW_RUN")
	if getenv("HW_TASK") == "" || work == "" || run == "" || getenv("TEST_HW_NESTED") != "" {
		return func(int) {}
	}
	dir := filepath.Join(work, ".hw", run)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return func(int) {}
	}
	start := time.Now().Unix()
	before, ok := state(repo)
	if !ok {
		return func(int) {}
	}
	fresh := paths == "" || FreshPaths(repo, paths)
	var once sync.Once
	return func(code int) {
		once.Do(func() {
			after, ok := state(repo)
			clean := before.clean && fresh && ok && before == after
			now := time.Now().UTC()
			seconds := now.Unix() - start
			detail := ""
			if !clean {
				detail = " (checkout not clean or paths file not the fresh diff: no evidence for a head)"
			}
			f, err := os.OpenFile(filepath.Join(dir, "receipt.jsonl"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
			if err != nil {
				return
			}
			defer f.Close()
			_ = json.NewEncoder(f).Encode(map[string]any{
				"key": "gate_run", "cmd": line, "head": before.head, "tree": before.tree, "exit": code, "seconds": seconds, "clean": clean,
				"at": now.Format(time.RFC3339), "source": "gate receipt: the executor's own gate run, recorded by the run itself",
				"value": fmt.Sprintf("%s exited %d on head %.12s%s in %d s", line, code, before.head, detail, seconds),
			})
		})
	}
}
