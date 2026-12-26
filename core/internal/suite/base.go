package suite

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"hwcore/internal/machine"
)

// printTail is the end of a red side of --base: its last 12 lines.
func printTail(w io.Writer, who, out string) {
	l := strings.Split(strings.TrimRight(out, "\n"), "\n")
	for _, s := range l[max(len(l)-12, 0):] {
		fmt.Fprintf(w, "    %s| %s\n", who, s)
	}
}

// baseTree is a clone of the checkout at root with commit sha checked out in dir. A clone, not an archive: what runs in it
// runs git.
func baseTree(root, sha, dir string) error {
	if err := command(root, "git", "clone", "-q", "--shared", "--no-checkout", root, dir).Run(); err != nil {
		return err
	}
	return command(dir, "git", "-c", "advice.detachedHead=false", "checkout", "-q", sha).Run()
}

// Base runs each Bash subject on ref's tree and on the checkout at root, both under a clean environment, and says
// red, green or none (no such subject on ref) for each: is a red the branch's or the base's. The exit is this tree's.
func Base(root, ref string, subjects []string, errs io.Writer, stop <-chan os.Signal) int {
	return BaseEach(root, ref, subjects, errs, stop, nil)
}

// BaseEach is Base. With each, only ref's side runs: each subject's name, its word there and, when red, that run's whole
// output go to each, for a caller that has already run this tree's.
func BaseEach(root, ref string, subjects []string, errs io.Writer, stop <-chan os.Signal, each func(name, base, log string)) int {
	root = physical(root)
	say := func(code int, format string, a ...any) int {
		fmt.Fprintf(errs, "not ok - test-hw: "+format+"\n", a...)
		return code
	}
	if len(subjects) == 0 {
		return say(2, "--base %s names no subject: --base <ref> <subject>... (setup/tests/<n>-*.sh)", ref)
	}
	out, err := command(root, "git", "rev-parse", "--verify", "-q", ref+"^{commit}").Output()
	sha := strings.TrimSpace(string(out))
	if err != nil {
		return say(2, "--base: %s is no commit of %s", ref, root)
	}
	tmp, err := os.MkdirTemp("", "hw-test-base.")
	if err != nil {
		return say(1, "%v", err)
	}
	defer removeTree(tmp)
	tree := tmp + "/wt"
	if err := baseTree(root, sha, tree); err != nil {
		return say(1, "--base: could not clone %s at %s", root, sha)
	}
	// a subject that drives hw needs hw-core built at the base
	if executable(tree + "/setup/build-core") {
		if command(tree, "nice", "-n", "10", "bash", "setup/build-core", "--native").Run() != nil {
			fmt.Fprintf(errs, "test-hw: --base: build-core failed at %s: a subject that needs hw-core will be red there for that reason\n", ref)
		}
	}
	env := []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "USER=" + os.Getenv("USER")}
	host, code := machine.New(os.Getenv), 0
	for i, s := range subjects {
		rel := "setup/tests/" + filepath.Base(s)
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			return say(2, "--base: %s is no subject of this tree (setup/tests/<n>-*.sh)", s)
		}
		var word, log [2]string
		var secs [2]int64
		for side, dir := range []string{tree, root} {
			if side == 1 && each != nil {
				break
			}
			if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
				word[side] = "none"
				continue
			}
			c := Child{Argv: []string{"nice", "-n", "10", "bash", rel}, Env: env, Dir: dir, Merge: true, Tmp: os.TempDir()}
			ran, sig := unless(c, host, fmt.Sprintf("%s/%d.%d", tmp, i, side), stop)
			if sig != nil {
				n, _ := sig.(syscall.Signal)
				return 128 + int(n)
			}
			word[side], secs[side] = "green", ran.End.Unix()-ran.Start.Unix()
			if ran.Code != 0 {
				out, _ := os.ReadFile(ran.Out)
				word[side], log[side] = "red", string(out)
			}
		}
		if each != nil {
			each(filepath.Base(s), word[0], log[0])
			continue
		}
		fmt.Fprintf(errs, "test-hw: --base %s\n  %s (%.9s): %s (%ds)\n  this tree: %s (%ds)\n", rel, ref, sha, word[0], secs[0], word[1], secs[1])
		for side, who := range []string{"base", "this"} {
			if word[side] == "red" {
				printTail(errs, who, log[side])
			}
		}
		if word[1] == "red" {
			code = 1
		}
	}
	return code
}
