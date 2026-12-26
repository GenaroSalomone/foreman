package ghattach

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var gitBin = "/usr/bin/git" // a variable so a test can stand for the fetch

// install builds the pinned gh-image from the audited SOURCE: the committed tree of the pin's commit (fetched by full
// sha; a checkout whose HEAD is another is refused), the modules its go.sum lists, an environment of its own (no
// GOFLAGS, no go env file, no cgo, no VCS stamp, -trimpath). The binary is hashed BEFORE it is placed. Network: one https
// git fetch and the Go module proxy (verified by go.sum and sum.golang.org); nothing is uploaded, no gh-image code runs.
func (a *app) install(args []string) int {
	die := func(format string, v ...any) { a.die("--install: "+format, v...) }
	if os.Getenv("HW_TASK") != "" || os.Getenv("HW_RUN") != "" {
		die("refused inside a task run (HW_TASK or HW_RUN is set): a person or the brainer installs the tool")
	}
	from := ""
	for ; len(args) > 0; args = args[2:] {
		switch {
		case args[0] == "-h" || args[0] == "--help":
			io.WriteString(a.stdout, usage)
			return 0
		case args[0] != "--from":
			die("unknown argument: %s", args[0])
		case len(args) < 2:
			die("--from needs a directory")
		}
		from = args[1]
	}
	pin := a.pin()
	version, commit, source, wantGo := pinGet(pin, "version"), pinGet(pin, "commit"), pinGet(pin, "source"), pinGet(pin, "go")
	want := pinGet(pin, "sha256", platform())
	switch {
	case version == "":
		die("the pin names no version")
	case !commitRE.MatchString(commit):
		die("the pin names no 40-hex commit")
	case wantGo == "":
		die("the pin names no Go toolchain")
	case want == "":
		die("the pin has no sha256 for %s: build it on that platform, audit nothing new, and record its hash", platform())
	}
	git := gitBin
	if _, err := os.Stat(git); err != nil {
		if git, err = exec.LookPath("git"); err != nil {
			die("git is needed")
		}
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		die("go is needed to build gh-image from source")
	}
	got, _ := a.capture(nil, nil, goBin, "env", "GOVERSION")
	if v := strings.TrimSpace(got); v != wantGo {
		if v == "" {
			v = "no go"
		}
		die("the pin builds with %s and this machine has '%s': install that toolchain (the build's hash depends on it)", wantGo, v)
	}

	work, err := os.MkdirTemp("", "tmp.*")
	if err != nil {
		die("%v", err)
	}
	defer func() { // the module cache is read-only
		filepath.WalkDir(work, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				os.Chmod(p, 0o700)
			}
			return nil
		})
		os.RemoveAll(work)
	}()
	src, home := work+"/src", work+"/home"
	for _, d := range []string{src, home, work + "/fetch"} {
		if err := os.Mkdir(d, 0o755); err != nil {
			die("%v", err)
		}
	}
	// git and go each run in an environment of their own: nothing the caller exported chooses the source or the build.
	gitEnv := []string{"HOME=" + home, "PATH=/usr/bin:/bin", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_TERMINAL_PROMPT=0"}
	gitRun := func(errw io.Writer, dir string, args ...string) (string, int) {
		return a.capture(errw, gitEnv, git, append([]string{"-C", dir}, args...)...)
	}
	// shown is a step whose complaints the person reads, as they come; false when it failed.
	shown := func(env []string, name string, args ...string) bool {
		c := exec.Command(name, args...)
		c.Env, c.Stdout, c.Stderr = env, a.stderr, a.stderr
		return a.wait(c) == nil
	}
	gitShown := func(dir string, args ...string) bool {
		return shown(gitEnv, git, append([]string{"-C", dir}, args...)...)
	}
	repo := from
	if from != "" {
		if st, err := os.Stat(from); err != nil || !st.IsDir() {
			die("not a directory: %s", from)
		}
		head, rc := gitRun(nil, from, "rev-parse", "HEAD")
		if rc != 0 {
			die("not a git checkout: %s", from)
		}
		if h := strings.TrimSpace(head); h != commit {
			die("REFUSED: %s is at commit %s, the pin says %s. Nothing was built or installed.", from, h, commit)
		}
	} else {
		if source != "https://github.com/drogers0/gh-image" {
			die("refusing a source that is not https://github.com/drogers0/gh-image: '%s'", source)
		}
		repo = work + "/fetch"
		gitShown(repo, "init", "-q")
		if !gitShown(repo, "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "fetch", "-q", "--depth", "1", source+".git", commit) {
			die("could not fetch %s from %s", commit, source)
		}
		fetched, _ := gitRun(a.stderr, repo, "rev-parse", "FETCH_HEAD^{commit}")
		if got = strings.TrimSpace(fetched); got != commit {
			die("REFUSED: the fetch answered %s, the pin says %s. Nothing was built or installed.", got, commit)
		}
	}
	// the committed tree of the pinned commit, and nothing else
	if !gitShown(repo, "archive", "--format=tar", "-o", work+"/src.tar", commit) || !shown(a.childEnv(""), "tar", "-x", "-f", work+"/src.tar", "-C", src) {
		die("could not export %s", commit)
	}
	for _, f := range []string{"go.mod", "go.sum"} {
		if st, err := os.Stat(src + "/" + f); err != nil || !st.Mode().IsRegular() {
			die("the commit has no go.mod and go.sum: modules could not be checked")
		}
	}
	build := exec.Command(goBin, "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w -X main.version="+strings.TrimPrefix(version, "v"), "-o", work+"/gh-image", ".")
	build.Dir, build.Stdout, build.Stderr = src, a.stderr, a.stderr
	build.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin:" + filepath.Dir(goBin), "GOENV=off", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly",
		"CGO_ENABLED=0", "GOPROXY=https://proxy.golang.org", "GOSUMDB=sum.golang.org",
		"GOMODCACHE=" + work + "/gomod", "GOCACHE=" + work + "/gocache", "GOPATH=" + work + "/gopath", "GOTMPDIR=" + work}
	if a.wait(build) != nil {
		die("the build failed (go.sum or the toolchain refused). Nothing was installed.")
	}
	bin, err := os.ReadFile(work + "/gh-image")
	if err != nil {
		die("%v", err)
	}
	if got := sum(bin); got != want {
		die("REFUSED: sha256 mismatch for the build of %s on %s (%s, %s): pin %s, got %s. Nothing was installed.", commit, platform(), version, wantGo, want, got)
	}
	dest := a.installed(version)
	// Written beside and renamed over: a failed write leaves the old tool, and no link is followed.
	tmp := dest + ".new"
	defer os.Remove(tmp)
	err = errors.Join(os.MkdirAll(filepath.Dir(dest), 0o755), os.WriteFile(tmp, bin, 0o755))
	if err == nil {
		err = errors.Join(os.Chmod(tmp, 0o755), os.Rename(tmp, dest))
	}
	if err != nil {
		die("%v", err)
	}
	fmt.Fprintf(a.stdout, "installed gh-image %s (%s), built from commit %s with %s, sha256 %s -> %s\n", version, platform(), commit, wantGo, want, dest)
	return 0
}
