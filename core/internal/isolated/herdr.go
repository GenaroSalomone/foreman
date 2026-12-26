package isolated

// herdr-isolated: start and stop an ISOLATED Herdr app instance (its own window, its own herdr-core) under a directory you name.
//
// The instance has its OWN HOME (<dir>/h), CLAUDE_CONFIG_DIR (<dir>/claude) and a private engram (ENGRAM_PORT=9, never 7437), so
// nothing a probe does lands in the person's ~/.claude.json, ~/.claude* or engram. <dir>/bin holds a fixture gh and a stand-in
// claude (a real claude cannot sign in under another config dir). <dir>/q runs a command in the instance's environment. `stop`
// finds the instance by ITS OWN directory, never by name: killing the app by pid leaves the detached core alive, and a name would
// match the person's. EXIT: 0 done; 1 stop left a survivor, start failed or shot got the last frame; 2 usage or a refused <dir>.

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/jsonval"
	"hwcore/internal/proc"
)

const usageText = `herdr-isolated — start and stop an ISOLATED Herdr app instance (its own window, its own herdr-core) under a directory you name.

  herdr-isolated start <dir> [--brain] [--quiet]   build <dir>, start the app from a clean env, prove its sockets are under <dir>, write <dir>/env
  herdr-isolated stop  <dir>                       stop everything that instance started: app, feeders, core (the --hc-launchd parent) and holder
  herdr-isolated ls    <dir>                       list those processes (pid, comm, why) and stop nothing
  herdr-isolated shot  <dir> <out.png>             raise the instance's window, wait, take the screenshot, put the person's frontmost app back; refuse a frame equal to the last one

`

// what a probe finds first on its PATH: a gh with no auth and no network, and a claude that is not the real one (StandIn).
const fixtureGh = "#!/bin/sh\ncase \"$*\" in *\"auth status\"*) echo \"fixture gh\";; *) echo '[]';; esac\n"

// holderSuffix: the longest socket path an instance binds is <dir>/run/herdr-core/default.holder.<8 hex>.sock, 44 below <dir>,
// and a unix socket path holds 103 characters.
const holderSuffix = 44

type exit struct {
	code int
	msg  string
}

func die(format string, a ...any) {
	panic(exit{2, "herdr-isolated: " + fmt.Sprintf(format, a...) + "\n"})
}
func usage() { panic(exit{2, usageText}) }

type herdr struct{ repo, self, app, home string }

// Herdr is bin/herdr-isolated; repo is the tree an instance gets, self the binary its stand-in claude is a link to.
func Herdr(repo, self string, args []string) (rc int) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exit)
			if !ok {
				panic(r)
			}
			os.Stderr.WriteString(e.msg)
			rc = e.code
		}
	}()
	h := herdr{repo, self, cmp.Or(os.Getenv("HERDR_ISOLATED_APP"), "/Applications/Herdr.app/Contents/MacOS/Herdr"),
		cmp.Or(os.Getenv("HERDR_ISOLATED_REAL_HOME"), os.Getenv("HOME"))}
	switch verb := append(args, "")[0]; {
	case verb == "start" && len(args) >= 2:
		return h.start(args[1], args[2:])
	case verb == "stop" && len(args) == 2:
		return h.stop(args[1])
	case verb == "ls" && len(args) == 2:
		return h.ls(args[1])
	case verb == "shot" && len(args) == 3:
		return h.shot(args[1], args[2])
	}
	usage()
	return 2
}

func physical(d string) string {
	if r, err := filepath.EvalSymlinks(cmp.Or(d, ".")); err == nil && jsonval.PyIsDir(r) {
		r, _ = filepath.Abs(r)
		return r
	}
	return d
}

func executable(p string) bool { st, err := os.Stat(p); return err == nil && st.Mode()&0o111 != 0 }

// validate refuses a <dir> that is not absolute and short, is the person's, or holds anything of theirs.
func (h herdr) validate(dir string) {
	switch {
	case !strings.HasPrefix(dir, "/"):
		die("<dir> must be an absolute path: %s", dir)
	case strings.ContainsAny(dir, " \t\n\v\f\r") || strings.Contains(dir, ".."):
		die("<dir> must have no spaces and no '..': %s", dir)
	case strings.ContainsAny(dir, "'\"$`\\"):
		die("<dir> must have no quote, $, backtick or backslash (q is generated from it): %s", dir)
	}
	d := strings.TrimSuffix(dir, "/")
	p := physical(d) // the core may bind the physical path (/tmp is /private/tmp), so the longer of the two is judged
	if n := max(len([]rune(d)), len([]rune(p))); n+holderSuffix > 103 {
		die("<dir> is %d characters (as its physical path says); the instance's longest socket path, <dir> plus %d, would pass the 103 a unix socket path holds. Keep <dir> at %d or fewer: %s", n, holderSuffix, 103-holderSuffix, dir)
	}
	if slices.Contains([]string{"", "/", "/tmp", "/private/tmp", h.home}, d) {
		die("<dir> is too broad: %s", dir)
	}
	if strings.Count(d, "/") < 2 {
		die("<dir> must be at least two levels deep: %s", dir)
	}
	for _, rel := range proc.HerdrOwnDirs {
		own := h.home + "/" + rel
		if proc.Under(own, []string{d, p}) {
			die("<dir> would contain the person's own %s: %s", own, dir)
		}
		if proc.Under(d, []string{own}) {
			die("<dir> is inside the person's own %s: %s", own, dir)
		}
	}
}

// an instance has the shape start gives it: app/ and run/. A broad dir that merely holds some socket is refused.
func (h herdr) shaped(dir string) string {
	h.validate(dir)
	d := strings.TrimSuffix(dir, "/")
	if !jsonval.PyIsDir(d+"/app") || !jsonval.PyIsDir(d+"/run") {
		die("%s is not an isolated instance (no app/ and run/ inside); refusing to signal what holds a socket under it", dir)
	}
	return d
}

func out(name string, args ...string) string {
	b, _ := exec.Command(name, args...).Output()
	return string(b)
}

type member struct {
	pid       int
	comm, why string
}

// ps is the process table: pid → the rest of its row.
func ps(format string) map[int]string {
	rows := map[int]string{}
	for _, l := range strings.Split(out("ps", "-axo", "pid=,"+format), "\n") {
		first, rest, _ := strings.Cut(strings.TrimLeft(l, " "), " ")
		if pid, err := strconv.Atoi(first); err == nil {
			rows[pid] = strings.TrimLeft(rest, " ")
		}
	}
	return rows
}

// scan lists every process that belongs to the instance under dir (or its physical path), never this one or an ancestor.
func scan(dir string) (list []member) {
	dirs := proc.Resolved(strings.TrimSuffix(dir, "/"))
	sockets, cwds := out("lsof", "-nP", "-U", "-F", "pn"), out("lsof", "-nP", "-d", "cwd", "-F", "pn")
	cmds := ps("command=")
	// the process table is read LAST: a process born while the sources were read (a respawn) has to be in it, or it is dropped
	comms, parents := ps("comm="), ps("ppid=")
	found, chain := map[int]bool{}, map[int]bool{}
	for pid := os.Getpid(); pid > 1; pid, _ = strconv.Atoi(strings.TrimSpace(parents[pid])) {
		chain[pid] = true
	}
	add := func(pid int, why, name string) {
		comm := comms[pid]
		base := comm[strings.LastIndex(comm, "/")+1:]
		switch {
		case comm == "", found[pid], chain[pid],
			// a cwd alone only counts for the instance's own binaries; a socket under <dir> is the instance's by definition
			why == "cwd" && !slices.Contains([]string{"herdr-core", "Herdr", "herdr-app", "herdr"}, base),
			// a command line only counts when it is not this tool or a shell that merely mentions <dir>
			why == "argv" && (strings.Contains(name, "herdr-isolated") || slices.Contains([]string{"bash", "zsh", "sh", "tail", "less", "cat", "rg", "grep", "vim", "nvim"}, base)):
			return
		}
		found[pid] = true
		list = append(list, member{pid, base, why + " " + name})
	}
	for _, q := range []struct{ why, out string }{{"socket", sockets}, {"cwd", cwds}} {
		pids, _, names := proc.ParseLsof(q.out)
		for _, pid := range pids {
			for _, n := range names[pid] {
				if proc.Under(n, dirs) {
					add(pid, q.why, n)
				}
			}
		}
	}
	// a command line that names <dir>/…: the cockpit writers of a --brain instance hold no socket and run under an interpreter
	for pid, cmd := range cmds {
		if slices.ContainsFunc(dirs, func(d string) bool { return strings.Contains(cmd, d+"/") }) {
			add(pid, "argv", cmd)
		}
	}
	slices.SortFunc(list, func(a, b member) int { return a.pid - b.pid })
	return list
}

func rows(list []member) (s string) {
	for _, m := range list {
		s += fmt.Sprintf("%d\t%s\t%s\n", m.pid, m.comm, m.why)
	}
	return s
}

func signalAll(list []member, sig syscall.Signal) {
	for _, m := range list {
		syscall.Kill(m.pid, sig)
	}
}

func (h herdr) ls(dir string) int {
	h.shaped(dir)
	if list := scan(dir); len(list) > 0 {
		fmt.Print(rows(list))
	} else {
		fmt.Println("no process of " + dir)
	}
	return 0
}

// end TERMs all of the instance and re-scans (a pid is re-verified by the scan, never by the old list): a writer that outlived
// the first wave, or respawned a core before its own TERM landed, is TERMed again on every round. Then it KILLs what is left.
func end(d string) (all, left []member) {
	all = scan(d)
	signalAll(all, syscall.SIGTERM)
	// gone is gone on two rounds in a row: what respawns what was just TERMed needs a moment to do it
	for n, quiet := 0, 0; len(all) > 0 && quiet < 2 && n < 20; n++ {
		time.Sleep(250 * time.Millisecond)
		left = scan(d)
		signalAll(left, syscall.SIGTERM)
		if quiet++; len(left) > 0 {
			quiet = 0
		}
	}
	if len(left) > 0 {
		signalAll(scan(d), syscall.SIGKILL)
		time.Sleep(500 * time.Millisecond)
		left = scan(d)
	}
	if len(left) == 0 {
		record(d, false)
		record(physical(d), false)
	}
	return all, left
}

func (h herdr) stop(dir string) int {
	d := h.shaped(dir)
	switch all, left := end(d); {
	case len(left) > 0:
		fmt.Fprint(os.Stderr, "herdr-isolated: still alive after SIGKILL:\n"+rows(left))
		return 1
	case len(all) == 0:
		fmt.Printf("herdr-isolated: nothing of %s is running\n", d)
	default:
		fmt.Printf("herdr-isolated: stopped %d process(es) of %s\n", len(all), d)
	}
	return 0
}

// record adds dir to, or drops it from, the list of instances done-invoker reads to warn about one that outlives the report.
func record(dir string, add bool) {
	art := os.Getenv("HW_ARTIFACTS")
	file := proc.HerdrRegistry(art)
	b, _ := os.ReadFile(file)
	lines := strings.SplitAfter(string(b), "\n")
	switch has := slices.Contains(lines, dir+"\n"); {
	case art == "":
	case add && !has: // appended, never rewritten: two starts of one run must both be listed
		os.MkdirAll(filepath.Dir(file), 0o755)
		if f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.WriteString(dir + "\n")
			f.Close()
		}
	case !add && has:
		os.WriteFile(file, []byte(strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == dir+"\n" }), "")), 0o644)
	}
}

func write(path, body string, mode os.FileMode) {
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		die("cannot write %s: %v", path, err)
	}
	os.Chmod(path, mode)
}

func mkdirs(paths ...string) {
	for _, p := range paths {
		if err := os.MkdirAll(p, 0o755); err != nil {
			die("cannot create %s", p)
		}
	}
}

// run is a command whose own stderr says what went wrong.
func run(args ...string) bool {
	c := exec.Command(args[0], args[1:]...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run() == nil
}

func links(root string) (found []string) {
	filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err == nil && e.Type()&os.ModeSymlink != 0 {
			found = append(found, p)
		}
		return nil
	})
	return found
}

// brainCopy is --brain: a copy of this tree whose lane table resolves under the instance's HOME, with its own hw-core.
func (h herdr) brainCopy(I string) bool {
	mkdirs(I + "/brain")
	if !run("rsync", "-a", "--exclude", ".git", "--exclude", "node_modules", "--exclude", "core/dist", "--exclude", ".artifacts", "--exclude", ".worktrees", h.repo+"/", I+"/brain/") {
		return false
	}
	log, err := os.Create(I + "/brain-build.log")
	if err != nil {
		return false
	}
	defer log.Close()
	words := strings.Fields(cmp.Or(os.Getenv("HERDR_ISOLATED_BUILD_CORE"), "setup/build-core --native"))
	c := exec.Command(words[0], words[1:]...)
	c.Dir, c.Stdout, c.Stderr = I+"/brain", log, log
	if c.Run() != nil {
		fmt.Fprintf(os.Stderr, "herdr-isolated: building hw-core in %s/brain failed; see %[1]s/brain-build.log\n", I)
		return false
	}
	// The layouts name a verbs.txt under the brain root's cockpit/ (the Cockpit buttons) and the History mod reads projects.json
	// from that root: under the instance's HOME, which the app reads only inside, links resolved. The root is read from the layout.
	layout, _ := os.ReadFile(I + "/brain/herdr-app/layouts/foreman.json")
	m := regexp.MustCompile(`"verbs": *"~/(.*)/cockpit/verbs\.txt"`).FindSubmatch(layout)
	if m == nil {
		fmt.Fprintln(os.Stderr, "herdr-isolated: no props.verbs in the layout; cannot place the cockpit's verb table")
		return false
	}
	root := I + "/h/" + string(m[1])
	mkdirs(root + "/cockpit")
	return run("cp", I+"/brain/cockpit/verbs.txt", root+"/cockpit/") && run("cp", I+"/brain/projects.json", root+"/projects.json")
}

// env is ONE list, used for the app and for <dir>/q. HOME and CLAUDE_CONFIG_DIR are the instance's own. The person's
// ~/.local/bin is not on PATH: the core puts $HOME/.local/bin first on a terminal's PATH and their claude is there.
func env(I string, brain bool) []string {
	u, err := user.Current()
	if err != nil {
		u = &user.User{}
	}
	name := cmp.Or(os.Getenv("USER"), u.Username)
	path := I + "/bin"
	if brain {
		path += ":" + I + "/brain/bin"
	}
	vars := []string{"HOME=" + I + "/h", "USER=" + name, "LOGNAME=" + name, "TERM=xterm-256color", "LANG=en_US.UTF-8",
		"PATH=" + path + ":" + I + "/h/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
		"ZDOTDIR=" + I + "/zdot", "HERDR_APP_HOME=" + I + "/app", "XDG_STATE_HOME=" + I + "/state", "XDG_CONFIG_HOME=" + I + "/config",
		"XDG_RUNTIME_DIR=" + I + "/run", "HERDR_TELEMETRY=0", "CLAUDE_CONFIG_DIR=" + I + "/claude", "ENGRAM_PORT=9",
		"ENGRAM_DATA_DIR=" + I + "/engram", "TMPDIR=" + I + "/tmp", "GIT_CONFIG_GLOBAL=" + I + "/h/.gitconfig"}
	if brain {
		vars = append(vars, "HW_BRAIN_ROOT="+I+"/brain")
	}
	return vars
}

func (h herdr) start(dir string, flags []string) int {
	h.validate(dir)
	brain, quiet := false, false
	for _, a := range flags {
		switch a {
		case "--brain":
			brain = true
		case "--quiet":
			quiet = true
		default:
			usage()
		}
	}
	if !executable(h.app) {
		die("the Herdr app is not at %s", h.app)
	}
	// The instance lives at its PHYSICAL path: the app's appHome and every pane cwd are what the kernel says, compared as strings.
	I := strings.TrimSuffix(dir, "/")
	mkdirs(I)
	I = physical(I)
	if len(scan(I)) > 0 {
		die("an instance already runs under %s (herdr-isolated ls %s); stop it first", I, I)
	}
	for _, d := range []string{"app", "state", "config", "run", "bin", "zdot", "h", "claude", "engram", "tmp"} {
		mkdirs(I + "/" + d)
	}
	// The app's built-in mods (read from the person's tree, never written), then this tree's mods/layouts/themes over them. The
	// person's foreman-* entries are links into the brain main checkout: copying one would run, or write into, another tree.
	for _, l := range links(I + "/app") { // a leftover of an older start; a link is removed, never followed
		os.Remove(l)
	}
	mkdirs(I + "/app/mods")
	mods, _ := os.ReadDir(h.home + "/.config/herdr-app/mods")
	for _, m := range mods {
		p := h.home + "/.config/herdr-app/mods/" + m.Name()
		if !strings.HasPrefix(m.Name(), ".") && m.Type()&os.ModeSymlink == 0 && !run("cp", "-R", p, I+"/app/mods/") {
			die("could not copy the built-in mod %s into %s/app/mods", p, I)
		}
	}
	if !run("cp", "-R", h.repo+"/herdr-app/mods", h.repo+"/herdr-app/layouts", h.repo+"/herdr-app/themes", I+"/app/") {
		die("could not copy this tree's herdr-app mods/layouts/themes into %s/app", I)
	}
	if l := links(I + "/app"); len(l) > 0 {
		fmt.Fprintln(os.Stderr, strings.Join(l, "\n"))
		die("the instance's app dir holds symlinks (above): it would run, or write into, a tree that is not this one")
	}
	write(I+"/app/shared.json", `{"frame.welcomed":"skipped"}`+"\n", 0o644) // overlay.close does not dismiss the welcome
	write(I+"/h/.gitconfig", "[user]\n\tname = probe\n\temail = probe@example.invalid\n", 0o644)
	// the app needs herdr-core and the probes drive hc/herdr-app: those four, linked, and nothing else of the person's
	mkdirs(I + "/h/.local/bin")
	for _, b := range []string{"herdr-core", "hc", "herdr-app", "herdr"} {
		if _, err := os.Stat(h.home + "/.local/bin/" + b); err == nil {
			os.Remove(I + "/h/.local/bin/" + b)
			os.Symlink(h.home+"/.local/bin/"+b, I+"/h/.local/bin/"+b)
		}
	}
	write(I+"/bin/gh", fixtureGh, 0o755)
	os.Remove(I + "/bin/claude")
	if err := os.Symlink(h.self, I+"/bin/claude"); err != nil {
		die("cannot link the stand-in claude: %v", err)
	}
	if brain && !h.brainCopy(I) {
		die("could not build the instance's brain copy")
	}
	vars := env(I, brain)
	// <dir>/q <command…>: never the caller's HW_*/HERDR_* (an executor's pane address), never the person's HOME
	write(I+"/q", "#!/bin/sh\n# run a command in the isolated instance's clean environment (herdr-isolated start)\nexec env -i '"+strings.Join(vars, "' '")+"' \"$@\"\n", 0o755)
	// exec takes PATH from the login shell, not from this env: prepend <dir>/bin there
	for _, rc := range []string{".zshrc", ".zlogin"} {
		write(I+"/zdot/"+rc, "export PATH="+I+"/bin:$PATH\n", 0o644)
	}
	// <dir>/env drives this instance (source it; a bare herdr-app/hc reaches the person's own app)
	write(I+"/env", fmt.Sprintf("export HERDR_APP_HOME=%s/app XDG_STATE_HOME=%[1]s/state XDG_CONFIG_HOME=%[1]s/config XDG_RUNTIME_DIR=%[1]s/run HERDR_TELEMETRY=0\n", I), 0o644)
	record(I, true)
	log, err := os.Create(I + "/app.log")
	if err != nil {
		die("cannot write %s/app.log: %v", I, err)
	}
	defer log.Close()
	// a clean env: the app hands EVERY terminal it opens the environment it was started with; from an executor's shell that is its HW_*
	app := exec.Command("nohup", h.app)
	app.Env, app.Stdout, app.Stderr = vars, log, log
	app.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // a Ctrl-C at the caller's terminal is not the app's
	if err := app.Start(); err != nil {
		die("cannot start %s: %v", h.app, err)
	}
	gone := make(chan struct{})
	go func() { app.Wait(); close(gone) }()
	pid := app.Process.Pid
	// prove: the app's own socket is under I, and it is not the person's
	failed := fmt.Sprintf("the app (pid %d) has no socket under %s after 30 s; stopping the instance", pid, I)
	up := false
poll:
	for i := 0; !up && i < 60; i++ {
		time.Sleep(500 * time.Millisecond)
		up = strings.Contains(out("lsof", "-nP", "-a", "-U", "-p", strconv.Itoa(pid)), I+"/app/herdr-app.sock")
		select {
		case <-gone:
			if !up {
				failed = "the app exited at start; see " + I + "/app.log"
				break poll
			}
		default:
		}
	}
	if !up {
		fmt.Fprintln(os.Stderr, "herdr-isolated: "+failed)
		end(I)
		return 1
	}
	write(I+"/app.pid", strconv.Itoa(pid)+"\n", 0o644)
	if !quiet {
		fmt.Printf("herdr-isolated: app pid %d, socket %s/app/herdr-app.sock\n  drive it:  %[2]s/q herdr-app do …   (or . %[2]s/env; herdr-app do …)\n  screenshot: herdr-isolated shot %[2]s <out.png>\n  stop it:   herdr-isolated stop %[2]s\n", pid, I)
	}
	return 0
}

// shot: `herdr-app shot` saves the LAST frame the window drew, and a window that is not frontmost may not redraw. Raise THIS
// instance's window by its pid (never by name), give it time to draw, shoot, and refuse a PNG equal to the last shot.
func (h herdr) shot(dir, png string) int {
	I := h.shaped(dir)
	if !filepath.IsAbs(png) {
		wd, _ := os.Getwd()
		png = wd + "/" + png
	}
	b, _ := os.ReadFile(I + "/app.pid")
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || !slices.ContainsFunc(scan(I), func(m member) bool { return m.pid == pid }) {
		die("no running app of %s (its pid file is gone or the app exited): herdr-isolated start %s", I, I)
	}
	if !executable(I + "/q") {
		die("%s has no q: it was started by an older herdr-isolated; stop and start it again", I)
	}
	b, _ = os.ReadFile(I + "/shot.sha")
	last, sha := strings.TrimSpace(string(b)), ""
	front := func(id string) bool {
		return exec.Command("osascript", "-e", `tell application "System Events" to set frontmost of (first process whose unix id is `+id+`) to true`).Run() == nil
	}
	// the person's frontmost app BEFORE the raise: their keystrokes land in the isolated terminal for as long as it stays in front
	prev := strings.TrimSpace(out("osascript", "-e", `tell application "System Events" to get unix id of first process whose frontmost is true`))
	restore := func() { // not for the instance's own pid, and not when the frontmost app could not be read
		if prev != "" && prev != strconv.Itoa(pid) && !front(prev) {
			fmt.Fprintf(os.Stderr, "herdr-isolated: could not put pid %s (the app that was in front) back in front\n", prev)
		}
	}
	wait, _ := strconv.ParseFloat(cmp.Or(os.Getenv("HERDR_ISOLATED_SHOT_WAIT"), "4"), 64)
	for range 3 {
		if !front(strconv.Itoa(pid)) {
			fmt.Fprintf(os.Stderr, "herdr-isolated: could not raise the window of pid %d (System Events refused osascript); the frame may be stale\n", pid)
		}
		time.Sleep(time.Duration(wait * float64(time.Second)))
		var said strings.Builder
		c := exec.Command(I+"/q", "herdr-app", "shot", png)
		c.Stderr = &said
		if c.Run() != nil {
			restore()
			os.Stderr.WriteString(said.String())
			die("herdr-app shot failed for %s", I)
		}
		sha = ""
		if frame, err := os.ReadFile(png); err == nil {
			sha = fmt.Sprintf("%x", sha256.Sum256(frame))
		}
		if sha != last {
			break
		}
	}
	restore()
	if sha == last {
		fmt.Fprintf(os.Stderr, "herdr-isolated: %s is byte-identical to the last shot of %s after 3 raises: the window did not redraw, or nothing changed\n", png, I)
		return 1
	}
	write(I+"/shot.sha", sha+"\n", 0o644)
	fmt.Println(png)
	return 0
}
