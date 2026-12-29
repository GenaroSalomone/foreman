package gate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

func isShell(path, first string) bool {
	return strings.HasSuffix(path, ".sh") || strings.HasPrefix(first, "#!") && slices.ContainsFunc(shellHeader, func(s string) bool {
		return strings.Contains(first, s)
	})
}

var pipeToGrepQ = regexp.MustCompile(`^[^#]*(^|[^\p{L}\p{Nd}_])(echo|printf)[[:space:]][^|]*\|[[:space:]]*grep[[:space:]]+(-[A-Za-z-]+[[:space:]]+)*-[A-Za-z]*q`)

func dotRelative(file string) bool {
	return strings.HasPrefix(file, "./") || strings.HasPrefix(file, "../")
}

// previousShell treats a missing file, directory, or submodule as empty.
// A blob that exists but cannot be read still fails the check.
func previousShell(c Change, name string) (string, error) {
	entry, err := c.Repo.GitRaw("--literal-pathspecs", "ls-tree", "--full-tree", "-z", c.Parent, "--", name)
	if err != nil || entry == "" {
		return "", err
	}
	meta, _, _ := strings.Cut(entry, "\t")
	fields := strings.Fields(meta)
	if len(fields) != 3 {
		return "", fmt.Errorf("cannot read the tree entry for %q", name)
	}
	if fields[1] != "blob" {
		return "", nil
	}
	return c.Repo.GitRaw("cat-file", "blob", fields[2])
}

// LintShell runs the supplementary checks bash -n cannot make. Reads come only
// from the supplied tree (or the index for ":"); missing new blobs are errors.
func LintShell(c Change, files []string) error {
	if len(files) == 0 {
		return errors.New("usage: foreman-dev shell-lint <base> <new|:> <path>...")
	}
	var prefix string
	if slices.ContainsFunc(files, dotRelative) {
		var err error
		prefix, err = c.Repo.Git("rev-parse", "--show-prefix")
		if err != nil {
			return err
		}
	}
	var dir, checker string
	var findings strings.Builder
	rev := strings.TrimSuffix(c.Tree, ":")
	if c.Tree == ":" {
		rev = ":0" // Pin the stage even when the literal name starts with "0:".
	}
	for _, file := range files {
		name := file // bare names are already relative to the repository root
		if dotRelative(file) {
			name = path.Clean(prefix + file)
			if name == ".." || strings.HasPrefix(name, "../") {
				return fmt.Errorf("shell-lint: cannot read %s: outside the repository", file)
			}
			// Cleaning a directory spelling must not turn it into a blob name.
			if strings.HasSuffix(file, "/") || strings.HasSuffix(file, "/.") || strings.HasSuffix(file, "/..") {
				name += "/"
			}
		}
		body, err := c.Repo.GitRaw("cat-file", "blob", rev+":"+name)
		if err != nil {
			return fmt.Errorf("shell-lint: cannot read %s: %w", file, err)
		}
		first, _, _ := strings.Cut(body, "\n")
		if body == "" || !isShell(file, first) {
			continue
		}
		if dir == "" {
			dir, err = os.MkdirTemp("", "shell-lint.")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			checker, err = exec.LookPath("shellcheck")
			if errors.Is(err, exec.ErrNotFound) {
				fmt.Fprintln(c.Out, "shell-lint: shellcheck is not installed here, so the quoting check did not run")
			} else if err != nil {
				return fmt.Errorf("shell-lint: cannot run shellcheck: %w", err)
			}
		}
		after := filepath.Join(dir, "new")
		if err := os.WriteFile(after, []byte(body), 0o600); err != nil {
			return err
		}
		if checker != "" {
			cmd := exec.Command(checker, "-s", "bash", "-i", "SC2026,SC1078,SC1079", "--", after)
			cmd.Dir = c.Repo.Dir
			out, err := cmd.CombinedOutput()
			var status *exec.ExitError
			if errors.As(err, &status) {
				lines := strings.Split(strings.ReplaceAll(strings.TrimRight(string(out), "\n"), after, file), "\n")
				fmt.Fprintf(&findings, "shell-lint: %s has an unbalanced quote that `bash -n` accepts (shellcheck SC2026/SC1078/SC1079):\n%s\n",
					file, strings.Join(lines[:min(12, len(lines))], "\n"))
			} else if err != nil {
				return fmt.Errorf("shell-lint: cannot run shellcheck: %w", err)
			}
		}
		old, err := previousShell(c, name)
		if err != nil {
			return err
		}
		before := filepath.Join(dir, "old")
		if err := os.WriteFile(before, []byte(old), 0o600); err != nil {
			return err
		}
		cmd := exec.Command("diff", before, after)
		cmd.Dir = c.Repo.Dir
		out, err := cmd.Output()
		var status *exec.ExitError
		if err != nil && !(errors.As(err, &status) && status.ExitCode() == 1) {
			return fmt.Errorf("shell-lint: cannot run diff: %w", err)
		}
		var added []string
		for _, line := range strings.Split(string(out), "\n") {
			if line, ok := strings.CutPrefix(line, "> "); ok && pipeToGrepQ.MatchString(line) {
				added = append(added, line)
				if len(added) == 5 {
					break
				}
			}
		}
		if len(added) != 0 {
			fmt.Fprintf(&findings, "shell-lint: %s adds a pipe from printf or echo into grep -q (under pipefail, grep leaving at its first match kills the writer with SIGPIPE and a line that is there reads as missing). Write `grep -q PAT <<<\"$x\"`:\n%s\n", file, indent(strings.Join(added, "\n")))
		}
	}
	if findings.Len() != 0 {
		return refusal("shell-lint", "%s", strings.TrimSuffix(findings.String(), "\n"))
	}
	return nil
}
