// Package gate puts the git hooks in place: a two-line stub per hook that runs one binary kept in the git directory,
// built from main and never from the worktree that pushes.
package gate

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"hwcore/internal/verdict"
)

// Stamp is the trees on main the binary was built from, set by the build.
var Stamp string

// Hooks are the ones answered by the binary.
var Hooks = []string{"pre-commit", "pre-push", "commit-msg"}

func onMain(repo verdict.Repo, path string) bool {
	_, err := repo.Git("cat-file", "-e", "main:"+path)
	return err == nil
}

// Stub is what git runs. Use -s because sh reads an empty executable as a script that succeeds.
func Stub(hook string) string {
	script := "#!/bin/sh\n"
	if hook == "pre-commit" {
		script += "[ \"${HW_GATE:-}\" != bash ] || exec \"$(git rev-parse --show-toplevel)/setup/hooks/pre-commit.old\" \"$@\"\n"
	}
	return script + "g=\"$(git rev-parse --git-common-dir)/hw-gate/foreman-dev\"\n" +
		"[ -s \"$g\" ] && exec \"$g\" hook " + hook + " \"$@\"\n" +
		"echo \"" + hook + ": the gate binary $g is absent or empty; run foreman-dev hooks install\" >&2\nexit 1\n"
}

func binary(common string) string { return filepath.Join(common, "hw-gate", "foreman-dev") }

// Sources is what the binary is made of, as main has it now.
func Sources(repo verdict.Repo) (string, error) {
	ids, err := repo.Git("rev-parse", "main:core/internal", "main:core/cmd", "main:core/go.mod")
	return strings.ReplaceAll(ids, "\n", "."), err
}

// Build extracts core/ from main, builds it and renames the binary into place.
func Build(repo verdict.Repo) error {
	common, err := repo.CommonDir()
	if err != nil {
		return err
	}
	stamp, err := Sources(repo)
	if err != nil {
		return err
	}
	src, err := os.MkdirTemp("", "hw-gate-src.*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(src)
	// asked in the git directory: from a subfolder of a worktree git looks for "core" under it
	archive, err := verdict.Repo{Dir: common}.Git("archive", "--format=tar", "main", "core")
	if err != nil {
		return err
	}
	if err := untar(src, []byte(archive)); err != nil {
		return err
	}
	to := binary(common)
	tmp := fmt.Sprintf("%s.tmp.%d", to, os.Getpid())
	defer os.Remove(tmp)
	c := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-X hwcore/internal/gate.Stamp="+stamp, "-o", tmp, "./cmd/foreman-dev")
	c.Dir = filepath.Join(src, "core")
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("cannot build the gate from main: %w\n%s", err, out)
	}
	return os.Rename(tmp, to)
}

func untar(to string, archive []byte) error {
	r := tar.NewReader(bytes.NewReader(archive))
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !filepath.IsLocal(h.Name) {
			continue
		}
		path := filepath.Join(to, h.Name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		body, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return err
		}
	}
}

// Freshen rebuilds a stale installed binary and becomes it, once. Any other binary is left alone.
func Freshen(repo verdict.Repo) error {
	common, err := repo.CommonDir()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	a, errA := os.Stat(self)
	b, errB := os.Stat(binary(common))
	if Stamp == "" && (errA != nil || errB != nil || !os.SameFile(a, b)) {
		return nil
	}
	now, err := Sources(repo)
	if err != nil {
		return fmt.Errorf("cannot tell whether the gate is fresh: %w", err)
	}
	if now == Stamp {
		return nil
	}
	if os.Getenv("HW_GATE_REBUILT") == now {
		return errors.New("the gate is still stale after its rebuild")
	}
	if err := Build(repo); err != nil {
		return err
	}
	return syscall.Exec(binary(common), os.Args, append(os.Environ(), "HW_GATE_REBUILT="+now))
}

func hooksPath(repo verdict.Repo) string {
	p, _ := repo.Git("config", "--get", "core.hooksPath") // unset is exit 1
	return p
}

// budgets is the merge driver of setup/suite-data/test-budgets.json (.gitattributes).
const budgets = "python3 setup/merge-test-budgets %O %A %B"

// Install builds the binary and writes the stubs, replacing whatever link or file stands there.
func Install(repo verdict.Repo, hooks []string) error {
	if p := hooksPath(repo); p != "" {
		return fmt.Errorf("core.hooksPath is set to %q, so git would run nothing installed here", p)
	}
	common, err := repo.CommonDir()
	if err != nil {
		return err
	}
	for _, dir := range []string{filepath.Join(common, "hooks"), filepath.Dir(binary(common))} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := Build(repo); err != nil {
		return err
	}
	for _, h := range hooks {
		to := filepath.Join(common, "hooks", h)
		tmp := fmt.Sprintf("%s.tmp.%d", to, os.Getpid())
		if err := os.WriteFile(tmp, []byte(Stub(h)), 0o755); err != nil {
			return err
		}
		if err := errors.Join(os.Chmod(tmp, 0o755), os.Rename(tmp, to)); err != nil {
			return err
		}
	}
	if !onMain(repo, "setup/merge-test-budgets") {
		return nil
	}
	_, err = repo.Git("config", "merge.test-budgets.driver", budgets)
	return err
}

// Check is the other witness: git runs nothing for a hook that is absent, empty, not executable or moved by
// core.hooksPath, and says nothing. It returns what is wrong.
func Check(repo verdict.Repo, hooks []string) []string {
	common, err := repo.CommonDir()
	if err != nil {
		return []string{err.Error()}
	}
	var wrong []string
	if p := hooksPath(repo); p != "" {
		wrong = append(wrong, fmt.Sprintf("core.hooksPath is set to %q: git ignores %s/hooks", p, common))
	}
	for _, h := range hooks {
		path := filepath.Join(common, "hooks", h)
		info, err := os.Lstat(path)
		body, readErr := os.ReadFile(path)
		switch {
		case err != nil || readErr != nil:
			wrong = append(wrong, h+" is absent or unreadable")
		case !info.Mode().IsRegular() || string(body) != Stub(h):
			wrong = append(wrong, h+" is not the stub")
		case info.Mode()&0o111 == 0:
			wrong = append(wrong, h+" is not executable")
		}
	}
	if info, err := os.Stat(binary(common)); err != nil || info.Size() == 0 || info.Mode()&0o111 == 0 {
		wrong = append(wrong, "the gate binary "+binary(common)+" is absent, empty or not executable")
	}
	if got, _ := repo.Git("config", "--get", "merge.test-budgets.driver"); got != budgets && onMain(repo, "setup/merge-test-budgets") {
		wrong = append(wrong, "the merge driver test-budgets is not configured: git would merge test-budgets.json as text")
	}
	return wrong
}
