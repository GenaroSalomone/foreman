// Package ghattach is bin/gh-attach: screenshots go to a PR or issue as GitHub user-attachments, in one command. GitHub
// has no API for them, so the pinned gh-image (setup/install/gh-image.pin) replays the web upload with the operator's
// user_session cookie, which opens the WHOLE account. docs/gh-attach.md has the audit. What holds the line:
//
//   - the cookie comes only from `hw secret run github-user-session --as GH_SESSION_TOKEN`: in an environment, never in
//     an argv or a file. The outer run never reads it;
//   - the tool is the pinned build, hashed on EVERY run; the private copy that was hashed is the one that runs;
//   - the tool gets an environment of its own (empty HOME, no browser cookie store; a `gh` that answers only the repo id
//     lookup, so `gh auth token` is unreachable) and is never started without a token, whose fallback is that store;
//   - what the tool prints is scrubbed of the token;
//   - INT, TERM or HUP ends every child's tree and removes the private directory before it exits 128+n;
//   - no GH_ATTACH_* variable chooses what runs: hw and the pin are this checkout's, gh is beside it or a system path.
//     Not so: the caller's PATH reaches hw, and --install takes go and tar from it; HW_CORE picks the binary behind
//     bin/hw; and a hw-core older than core/ is rebuilt first, with the caller's go and whole environment.
package ghattach

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/machine"
	"hwcore/internal/proc"
)

const (
	item     = "github-user-session"
	tokenVar = "GH_SESSION_TOKEN"
	usage    = `usage: gh-attach <owner/repo> <pr-or-issue-number> <image>... [--comment "<text>"]
       gh-attach --check
       gh-attach --install [--from <dir>]

Uploads each image as a GitHub user-attachment and prints its markdown. --comment posts them as one comment.
The session cookie is the Bitwarden item github-user-session (folder agents), resolved by ` + "`hw secret run`" + `.
--install builds the pinned commit of gh-image (setup/install/gh-image.pin) from source, verifies its sha256 and
installs it; --from builds from a local git checkout whose HEAD is that commit instead of fetching it.
`
)

// Variables so a test can move them; nothing in the environment does.
var (
	toolLimit   = 900 * time.Second
	ghFallbacks = []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh", "/usr/bin/gh", "/snap/bin/gh"}
)

var (
	repoRE   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	numberRE = regexp.MustCompile(`^[0-9]+$`)
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type app struct {
	self           string // bin/gh-attach: the name this was called by, in the checkout it belongs to
	stdout, stderr io.Writer
	sig            chan os.Signal
}

// exit unwinds to Run with a status, after the deferred clean-ups.
type exit int

// Run is the command; self is the absolute path of bin/gh-attach.
func Run(self string, args []string, stdout, stderr io.Writer) (rc int) {
	a := &app{self, stdout, stderr, make(chan os.Signal, 8)}
	// One ignored on entry (nohup, a script's `&`) stays so. Never empty: Go cannot tell that of TERM.
	signal.Notify(a.sig, slices.DeleteFunc([]os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}, signal.Ignored)...)
	defer signal.Stop(a.sig)
	defer func() {
		if r := recover(); r != nil {
			rc = int(r.(exit)) // anything else is a fault and stays one
		}
	}()
	switch first := append(args, "")[0]; first {
	case "--inner":
		return a.inner(args[1:])
	case "--install":
		return a.install(args[1:])
	case "--check":
		if len(args) != 1 {
			a.die("--check takes no arguments")
		}
		tool, _, _ := a.checkTool()
		a.checkItem()
		a.findGH()
		fmt.Fprintf(stdout, "gh-attach: ok — %s is the pinned build and %s is present\n", tool, item)
		return 0
	}
	return a.attach(args)
}

func (a *app) die(format string, v ...any) {
	fmt.Fprintf(a.stderr, "gh-attach: "+format+"\n", v...)
	panic(exit(1))
}

// childEnv is the caller's environment without the token and the shell's start-up hooks; path, if any, replaces PATH.
func (a *app) childEnv(path string) []string {
	out := slices.DeleteFunc(os.Environ(), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return k == tokenVar || k == "BASH_ENV" || k == "ENV" || k == "PS4" || strings.HasPrefix(k, "BASH_FUNC_") || (path != "" && k == "PATH")
	})
	if path != "" {
		out = append(out, "PATH="+path)
	}
	return out
}

// interrupted unwinds with 128+n when a signal is waiting, so the deferred clean-ups run.
func (a *app) interrupted() {
	select {
	case s := <-a.sig:
		panic(exit(128 + int(s.(syscall.Signal))))
	default:
	}
}

// wait runs one child to its end. A signal ends its whole tree (it may hold the cookie) before unwinding.
func (a *app) wait(c *exec.Cmd) error {
	a.interrupted()
	// Route terminal signals through the invoker. A child in our foreground group
	// can exit before signal.Notify delivers our copy of the same interrupt.
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		a.interrupted()
		return err
	case s := <-a.sig:
		os.Unsetenv("GH_SESSION_TOKEN") // EndTree runs the PATH's ps, which is owed no cookie
		machine.New(os.Getenv).EndTree(c.Process.Pid, 5*time.Second)
		<-done
		panic(exit(128 + int(s.(syscall.Signal))))
	}
}

// capture is a child's stdout and its status as bash's (128+n for a signal); errw nil drops its stderr.
func (a *app) capture(errw io.Writer, env []string, name string, args ...string) (string, int) {
	var out strings.Builder
	c := exec.Command(name, args...)
	c.Env, c.Stdout, c.Stderr = env, &out, errw
	rc := proc.DoneExit(a.wait(c))
	return out.String(), rc
}

func executable(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0
}

// pinGet is the value of the pin's first `key` line, or of its `key subkey` line: parsed as data, never sourced.
func pinGet(pin []byte, key ...string) string {
	for _, l := range strings.Split(string(pin), "\n") {
		if f := strings.Fields(l); len(f) > len(key) && slices.Equal(f[:len(key)], key) {
			return f[len(key)]
		}
	}
	return ""
}

func (a *app) pin() []byte {
	path := filepath.Dir(filepath.Dir(a.self)) + "/setup/install/gh-image.pin"
	b, err := os.ReadFile(path)
	if err != nil {
		a.die("no pin at %s", path)
	}
	return b
}

func platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// installed is where a version lives: a tree hw owns. HOME picks where to look; the pin picks which bytes pass.
func (a *app) installed(version string) string {
	return os.Getenv("HOME") + "/.local/share/hw/tools/gh-image/" + version + "/gh-image"
}

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// checkTool is the installed tool, whose bytes are the pin's for this platform, with the pin's version and sha256.
func (a *app) checkTool() (tool, version, want string) {
	pin := a.pin()
	version, want = pinGet(pin, "version"), pinGet(pin, "sha256", platform())
	if version == "" || want == "" {
		a.die("the pin has no version or no sha256 for %s", platform())
	}
	tool = a.installed(version)
	if !executable(tool) {
		a.die("gh-image %s is not installed at %s: run gh-attach --install", version, tool)
	}
	a.verify(tool, version, want)
	return tool, version, want
}

// verify reads file once and returns those bytes if they are the pin's, so what is judged is what the caller keeps.
func (a *app) verify(file, version, want string) []byte {
	b, err := os.ReadFile(file)
	if err != nil {
		a.die("could not read %s to verify it", file)
	}
	if got := sum(b); got != want {
		a.die("REFUSED: %s has sha256 %s, the pin (%s, %s) says %s. Not running it. Reinstall with gh-attach --install, and if the pin changed, re-audit first.", file, got, version, platform(), want)
	}
	return b
}

// checkItem asks whether the item is in Bitwarden, folder agents: a presence check, no value is read.
func (a *app) checkItem() {
	var both bytes.Buffer
	c := exec.Command(filepath.Dir(a.self)+"/hw", "secret", "check", item)
	c.Env, c.Stdout, c.Stderr = a.childEnv(""), &both, &both
	switch rc, out := proc.DoneExit(a.wait(c)), both.String(); {
	case rc == 0:
	case rc == 1 && strings.Contains(out, "hw-core is not built"):
		a.die("hw cannot run, so the item was not checked (this is not a missing cookie): build hw-core first with setup/build-core --native (needs Go 1.22+), then retry")
	case rc == 1 && strings.Contains(out, "ABSENT"):
		a.die("the Bitwarden item %s is missing (folder agents). A person stores it: type this command first, THEN copy the cookie (the cookie must be the last thing copied), then run it: pbpaste | hw secret put %s", item, item)
	case rc == 1:
		a.die("hw secret check %s failed (exit 1) without saying whether the item exists: run it by hand to see why", item)
	case rc == 2:
		a.die("the Bitwarden vault is locked: a person runs secret-unlock in a terminal, then retry")
	default:
		a.die("hw secret check %s failed (exit %d): run it by hand to see why", item, rc)
	}
}

func (a *app) findGH() string {
	beside := filepath.Dir(a.self) + "/gh"
	for _, c := range append([]string{beside}, ghFallbacks...) {
		if executable(c) {
			return c
		}
	}
	a.die("gh is not at %s, /opt/homebrew/bin, /usr/local/bin, /usr/bin or /snap/bin: install the GitHub CLI (or put it beside this script)", beside)
	return ""
}

func (a *app) attach(args []string) int {
	var pos []string
	comment, haveComment, onlyPos := "", false, false
	for i := 0; i < len(args); i++ {
		switch v := args[i]; {
		case !onlyPos && (v == "-h" || v == "--help"):
			io.WriteString(a.stdout, usage)
			return 0
		case !onlyPos && v == "--":
			onlyPos = true
		case !onlyPos && v == "--comment":
			if i+1 >= len(args) {
				a.die("--comment needs a text")
			}
			i++
			comment, haveComment = args[i], true
		case !onlyPos && strings.HasPrefix(v, "--comment="):
			comment, haveComment = v[len("--comment="):], true
		case !onlyPos && strings.HasPrefix(v, "--"):
			a.die("unknown flag: %s (usage: gh-attach <owner/repo> <number> <image>... [--comment \"<text>\"])", v)
		case len(pos) < 2 && v == "": // an empty repo or number is as if not given
		default:
			pos = append(pos, v)
		}
	}
	if len(pos) < 3 {
		io.WriteString(a.stderr, usage)
		return 2
	}
	repo, number, images := pos[0], pos[1], pos[2:]
	if !repoRE.MatchString(repo) {
		a.die("not an owner/repo: %s", repo)
	}
	if !numberRE.MatchString(number) {
		a.die("not a PR or issue number: %s", number)
	}
	for i, f := range images {
		if st, err := os.Stat(f); err != nil || !st.Mode().IsRegular() || syscall.Access(f, 4) != nil { // 4: readable
			a.die("not a readable file: %s", f)
		}
		images[i], _ = filepath.Abs(f)
	}

	tool, version, want := a.checkTool()
	a.checkItem()
	gh := a.findGH()
	// gh runs with the caller's own login and none of their PATH.
	ghEnv := a.childEnv("/usr/bin:/bin")
	look, rc := a.capture(nil, ghEnv, gh, "api", "repos/"+repo, "--jq", ".id")
	if rc != 0 {
		a.die("could not look up the repo id of %s with gh (is gh authenticated, and the repo visible to it?)", repo)
	}
	id := proc.BrTrimNL(look)
	if !numberRE.MatchString(id) {
		a.die("unexpected repo id from gh for %s: %s", repo, id)
	}

	work, err := os.MkdirTemp("", "tmp.*") // 0700
	if err != nil {
		a.die("%v", err)
	}
	defer os.RemoveAll(work)
	// The one gh the tool can reach: it answers the repo id lookup and refuses everything else, `gh auth token` included.
	shim := fmt.Sprintf(`#!/bin/sh
if [ "$#" -eq 4 ] && [ "$1" = api ] && [ "$2" = "repos/%s" ] && [ "$3" = --jq ] && [ "$4" = .id ]; then
  printf '%%s\n' %s; exit 0
fi
echo "gh-attach: gh is not available to gh-image (only the repo id lookup is answered)" >&2
exit 1
`, repo, id)
	// The bytes judged are the bytes run: what the installed file holds NOW is hashed and written to this private dir,
	// so a swap during the vault work cannot reach the process that holds the cookie.
	staged := a.verify(tool, version, want)
	if err := errors.Join(os.Mkdir(work+"/bin", 0o700), os.Mkdir(work+"/home", 0o700),
		os.WriteFile(work+"/bin/gh", []byte(shim), 0o700), os.WriteFile(work+"/gh-image", staged, 0o700)); err != nil {
		a.die("could not stage %s: %v", tool, err)
	}

	inner := append([]string{"secret", "run", item, "--as", tokenVar, "--", a.self, "--inner", work + "/gh-image", repo, work + "/bin", work + "/home"}, images...)
	out, rc := a.capture(a.stderr, a.childEnv(""), filepath.Dir(a.self)+"/hw", inner...) // its stderr is live
	md := proc.BrTrimNL(out)
	if md != "" {
		fmt.Fprintln(a.stdout, md)
	}
	if rc != 0 {
		fmt.Fprintf(a.stderr, "gh-attach: the upload failed (exit %d); no comment was posted\n", rc)
		return rc
	}
	if haveComment {
		body := md
		if comment != "" {
			body = comment + "\n\n" + md
		}
		post := exec.Command(gh, "api", "repos/"+repo+"/issues/"+number+"/comments", "-F", "body=@-")
		post.Env, post.Stdin, post.Stderr = ghEnv, strings.NewReader(body), a.stderr
		if a.wait(post) != nil {
			a.die("the images are uploaded (markdown above) but posting the comment on %s#%s failed", repo, number)
		}
		fmt.Fprintf(a.stderr, "gh-attach: commented on %s#%s\n", repo, number)
	}
	return 0
}

// inner runs UNDER `hw secret run`, the token only in its environment: <tool> <repo> <shimdir> <home> <image>...
func (a *app) inner(args []string) int {
	if len(args) < 5 {
		a.die("internal: --inner <tool> <repo> <shimdir> <home> <image>...")
	}
	tool, repo, shim, home := args[0], args[1], args[2], args[3]
	tok := os.Getenv(tokenVar)
	if strings.TrimSpace(tok) == "" {
		a.die("no session token in the environment: refusing to start the tool, whose fallback would be the browser's cookie store")
	}
	var out, errOut bytes.Buffer
	ctx, c, cancel := proc.BoundedCmd(toolLimit, 10*time.Second, tool, append([]string{"--repo", repo}, args[4:]...)...)
	defer cancel()
	c.Env = []string{tokenVar + "=" + tok, "HOME=" + home, "PATH=" + shim + ":/usr/bin:/bin", "GH_PATH=" + shim + "/gh", "LC_ALL=C"}
	c.Stdout, c.Stderr = &out, &errOut
	err := a.wait(c)
	// longest first: a padded token holds the trimmed one
	scrub := strings.NewReplacer(tok, "[redacted]", strings.TrimSpace(tok), "[redacted]",
		strings.ReplaceAll(url.QueryEscape(strings.TrimSpace(tok)), "+", "%20"), "[redacted]").Replace
	io.WriteString(a.stdout, scrub(out.String()))
	io.WriteString(a.stderr, scrub(errOut.String()))
	switch {
	case ctx.Err() != nil:
		return proc.ToolTimedOut
	case c.ProcessState == nil:
		a.die("could not start %s: %s", tool, scrub(err.Error()))
	}
	if ws, ok := c.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 256 - int(ws.Signal())
	}
	return c.ProcessState.ExitCode()
}
