package main

// docker_reap.go — a task's Docker containers die with the task.
//
// 2026-11-28: nine containers of one lane (five running 7-12 days, ~750 MB RAM, ~6 GB of volumes) outlived the worktrees whose
// executors started them: `hw done` / `hw reap --apply` removed the tree and nothing knew its compose project.
//
// WHAT TIES A CONTAINER TO A TASK, strongest first:
//   · the `hw.run` label bin/docker (the shim in front of the real docker on every PATH that has brain/bin) puts on every
//     `docker run` / `docker create` made with HW_RUN in the environment: the run id, whoever the launcher was;
//   · a compose project whose `com.docker.compose.project.working_dir` lies under the worktree (its `.artifacts/` included),
//     under one of its runs' TMPDIRs, or under the Claude session scratchpad of the worktree
//     (<tmp>/claude-<uid>/<cwd with every non-alphanumeric as "-">/<session>/scratchpad). Compose labels no run, so the
//     directory is its only anchor.
// A container with neither is nobody's here and is never touched.
//
// WHAT IT REMOVES: the containers (`rm -f -v`: their anonymous volumes with them), and the named volumes and user-defined networks
// they use ONLY IF THE TASK CREATED THEM: a resource carrying the compose project label of one of the removed containers (compose
// labels what it creates, and not an `external: true` one), or the `hw.run` label of one of the task's runs (bin/docker puts it on
// `docker volume|network create`). What a container merely uses — a human's external volume or network — is left alone, and the
// dry run says so. What the containers use is read from the containers (`docker inspect`), never selected by a compose project
// NAME: compose names a project after its directory, so a human's `app` project downed without -v shares the name of a task's
// `.artifacts/app`, and its kept volume must stay. A volume or network something else still uses fails to go and stays.
// AN ORPHAN (nothing closed its task) is removed only on the proof of a closed run's `hw.run` label. One known only by a gone
// working_dir is stopped, never removed: that ownership is inferred. Docker Desktop itself is never stopped: it is shared by every lane.
// WHAT IT NEVER REMOVES: a container hw cannot tie to a task. A missing compose working_dir is not a tie (an unmounted disk, a
// deleted directory and a remote docker context all show one): only a dir under a root hw owns (the work root, a lane's worktree
// root, the per-run TMPDIR root, the Claude scratchpad of one of those) or the `hw.run` label of a closed run makes an orphan.
// Docker absent, or its daemon down: one line, and the close goes on.

import (
	"hwcore/internal/runstate"
	"os"
	"regexp"
	"strings"
	"time"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

const (
	dockerProjectLabel = "com.docker.compose.project"
	dockerWorkdirLabel = "com.docker.compose.project.working_dir"
	dockerRunLabel     = "hw.run"
	dockerRmTimeout    = 90 * time.Second
	// dockerListTimeout: `hw status` waits for it, so a daemon that hangs must not hold the screen. HW_DOCKER_LIST_TIMEOUT (a Go
	// duration, 0 = none) overrides it only so that a test's stub docker, which never hangs, is not cut by it on a loaded machine.
	dockerListTimeout = 5 * time.Second
	dockerNamesShown  = 6
)

// dockerCtr is one container, as `docker ps -a` lists it.
type dockerCtr struct{ id, name, project, workDir, run, state string }

// dockerCall runs the docker CLI; rc 127 is "could not run it".
func dockerCall(timeout time.Duration, args ...string) (string, int) {
	r := proc.ExtRun(proc.ExtCall{Name: "docker", Args: args, Timeout: timeout})
	return r.Out, r.RC
}

// dockerList is every container, running or not. ok is false (and why says it) when docker is not installed or its daemon does not answer.
func dockerList() (list []dockerCtr, ok bool, why string) {
	if _, err := lookPath("docker"); err != nil {
		return nil, false, "docker is not installed"
	}
	bound := dockerListTimeout
	if d, err := time.ParseDuration(os.Getenv("HW_DOCKER_LIST_TIMEOUT")); err == nil {
		bound = d
	}
	out, rc := dockerCall(bound, "ps", "-a", "--format",
		`{{.ID}}\t{{.Names}}\t{{.Label "`+dockerProjectLabel+`"}}\t{{.Label "`+dockerWorkdirLabel+`"}}\t{{.Label "`+dockerRunLabel+`"}}\t{{.State}}`)
	if rc != 0 {
		return nil, false, "the docker daemon does not answer"
	}
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Split(l, "\t"); len(f) == 6 {
			list = append(list, dockerCtr{f[0], f[1], f[2], f[3], f[4], f[5]})
		}
	}
	return list, true, ""
}

// dockerWhere is the containers pred holds for.
func dockerWhere(list []dockerCtr, pred func(dockerCtr) bool) (in []dockerCtr) {
	for _, c := range list {
		if pred(c) {
			in = append(in, c)
		}
	}
	return in
}

// dockerOwned is what the task of the work dir wt owns: a run recorded under <wt>/.hw, a compose working_dir under wt, under a
// run's TMPDIR or under wt's Claude scratchpad.
func (a *app) dockerOwned(wt string) (owned []dockerCtr, ok bool, why string) {
	list, ok, why := dockerList()
	if !ok {
		return nil, false, why
	}
	runs := RunIDs(wt + "/.hw")
	dirs := append([]string{wt}, runTmpDirs(a.getenv, wt)...)
	scratch := dockerScratch([]string{wt}, false)
	return dockerWhere(list, func(c dockerCtr) bool {
		for _, r := range runs {
			if c.run == r {
				return true
			}
		}
		for _, d := range dirs {
			if c.workDir != "" && underDir(d, c.workDir) {
				return true
			}
		}
		return scratch.MatchString(c.workDir)
	}), true, ""
}

// dockerScratch matches a path inside the Claude session scratchpad of the dir: <tmp>/claude-<uid>/<dir with every non-alphanumeric
// as "-">/… With below, also the scratchpad of any dir under it (a root's tasks): the encoding is lossy, so that reads a sibling that
// extends the name as below it, which is only acceptable where the dirs are roots hw owns.
func dockerScratch(dirs []string, below bool) *regexp.Regexp {
	end := `/`
	if below {
		end = `(/|-)`
	}
	var enc []string
	for _, d := range dirs {
		enc = append(enc, regexp.QuoteMeta(reProjectDirChar.ReplaceAllString(d, "-")))
	}
	return regexp.MustCompile(`^(/private)?/tmp/claude-[0-9]+/(` + strings.Join(enc, "|") + `)` + end)
}

// dockerNames is "a, b, c (+N more)" — what a line says of a set of containers.
func dockerNames(cs []dockerCtr) string {
	var n []string
	for _, c := range cs {
		n = append(n, c.name)
	}
	more := ""
	if len(n) > dockerNamesShown {
		more, n = " (+"+proc.Itoa(len(n)-dockerNamesShown)+" more)", n[:dockerNamesShown]
	}
	return strings.Join(n, ", ") + more
}

// dockerReapTask removes the containers (and volumes) a task owns, just before its work dir is removed: with apply false it only
// says what it would. Never fails the close: a docker that is not there is one line, said once per run and not looked for again.
func (a *app) dockerReapTask(wt string, apply bool) {
	if a.dockerDown {
		return
	}
	owned, ok, why := a.dockerOwned(wt)
	if !ok {
		a.dockerDown = true
		a.Info(why + " — no Docker containers were looked for")
		return
	}
	if len(owned) > 0 {
		a.dockerRemove(owned, RunIDs(wt+"/.hw"), apply)
	}
}

// dockerPlan is what removing containers takes with it: the volumes and networks the task created, and what it merely used.
type dockerPlan struct{ volumes, networks, kept []string }

// dockerAnonymous is the name of a volume Docker made for a container (a 64-hex id): `rm -f -v` takes it with the container.
var dockerAnonymous = regexp.MustCompile(`^[0-9a-f]{64}$`)

// dockerCreated sorts the volumes or networks (kind) the containers use into what the task created and what it did not. A resource
// is the task's when it carries the compose project label of one of the containers, or the hw.run label of one of the runs. ok is
// false when docker did not answer for every name: a resource that cannot be read is one that would be lost with the containers.
func dockerCreated(kind string, names, projects, runs []string) (mine, kept []string, ok bool) {
	if len(names) == 0 {
		return nil, nil, true
	}
	out, _ := dockerCall(dockerRmTimeout, append([]string{kind, "inspect", "-f",
		`{{.Name}}|{{index .Labels "` + dockerProjectLabel + `"}}|{{index .Labels "` + dockerRunLabel + `"}}`}, names...)...)
	seen := 0
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "|")
		if len(f) != 3 {
			continue
		}
		seen++
		if (f[1] != "" && lanes.Has(projects, f[1])) || (f[2] != "" && lanes.Has(runs, f[2])) {
			mine = append(mine, f[0])
		} else {
			kept = append(kept, kind+" "+f[0])
		}
	}
	return mine, kept, seen == len(names)
}

// dockerPlanFor reads what the containers use BEFORE they go (v:<named volume>, n:<network>) and sorts it. ok is false when docker
// could not say: the volumes would be lost with the containers, so the caller removes nothing.
func (a *app) dockerPlanFor(cs []dockerCtr, runs []string) (p dockerPlan, ok bool) {
	var ids, projects []string
	for _, c := range cs {
		ids = append(ids, c.id)
		projects = append(projects, c.project)
		runs = append(runs, c.run)
	}
	out, rc := dockerCall(dockerRmTimeout, append([]string{"inspect", "-f",
		`{{range .Mounts}}{{if eq .Type "volume"}}v:{{.Name}} {{end}}{{end}}{{range $k, $_ := .NetworkSettings.Networks}}n:{{$k}} {{end}}`}, ids...)...)
	if rc != 0 {
		a.Warn("docker could not read what the containers of this task use (" + t4FirstLine(out) + "), so none was removed — docker rm -f -v " + strings.Join(ids, " "))
		return p, false
	}
	var volumes, networks []string // each once: a network is listed for every container attached to it
	for _, f := range strings.Fields(out) {
		switch {
		case strings.HasPrefix(f, "v:") && !dockerAnonymous.MatchString(f[2:]) && !lanes.Has(volumes, f[2:]):
			volumes = append(volumes, f[2:])
		case strings.HasPrefix(f, "n:") && f != "n:bridge" && f != "n:host" && f != "n:none" && !lanes.Has(networks, f[2:]):
			networks = append(networks, f[2:])
		}
	}
	vmine, vkept, vok := dockerCreated("volume", volumes, projects, runs)
	nmine, nkept, nok := dockerCreated("network", networks, projects, runs)
	if !vok || !nok {
		a.Warn("docker could not read the labels of what the containers of this task use, so none was removed — docker rm -f -v " + strings.Join(ids, " "))
		return p, false
	}
	return dockerPlan{vmine, nmine, append(vkept, nkept...)}, true
}

// dockerRemove removes containers and what the task created with them (apply false: says what it would). A failure is a warning
// that names the command by hand; it stops nothing.
func (a *app) dockerRemove(cs []dockerCtr, runs []string, apply bool) {
	p, ok := a.dockerPlanFor(cs, runs)
	if !ok {
		return
	}
	ids := dockerIDs(cs)
	verb, nv, nn := "would remove", len(p.volumes), len(p.networks)
	if apply {
		if out, rc := dockerCall(dockerRmTimeout, append([]string{"rm", "-f", "-v"}, ids...)...); rc != 0 {
			a.Warn("docker could not remove every container of this task (" + t4FirstLine(out) + ") — docker rm -f -v " + strings.Join(ids, " "))
			return
		}
		verb, nv, nn = "removed", dockerRmEach("volume", p.volumes), dockerRmEach("network", p.networks)
	}
	a.Info(verb + " " + proc.Itoa(len(cs)) + " Docker container(s), " + proc.Itoa(nv) + " volume(s), " + proc.Itoa(nn) + " network(s): " + dockerNames(cs))
	if len(p.kept) > 0 {
		a.Info("kept: not created by this task: " + strings.Join(p.kept, ", "))
	}
}

// dockerRmEach removes volumes or networks one by one (one still in use stays, and is not counted) and says how many went.
func dockerRmEach(kind string, names []string) (n int) {
	for _, name := range names {
		if _, rc := dockerCall(dockerRmTimeout, kind, "rm", name); rc == 0 {
			n++
		}
	}
	return n
}

// ── orphans: what is left when nothing closed the task ────────────────────────

// dockerRoots are the directories hw owns, whose containers it may judge: the work root, every lane's worktree root, the per-run TMPDIR root.
func (a *app) dockerRoots() []string {
	roots := append([]string{runTmpRoot(a.getenv)}, a.nextLaneRoots()...)
	if a.c.Work != "" {
		roots = append(roots, a.c.Work)
	}
	return roots
}

// dockerHwDir: the compose working_dir lies under a root hw owns, or under the Claude scratchpad of one.
func dockerHwDir(dir string, roots []string, scratch *regexp.Regexp) bool {
	for _, r := range roots {
		if dir != "" && underDir(r, dir) {
			return true
		}
	}
	return scratch.MatchString(dir)
}

// dockerRunClosed: c carries the hw.run label of a run that closed: its per-run TMPDIR, made at dispatch and removed with the task,
// is gone AND its run dir is gone, or its close succeeded (closed-ok) and no revive reopened it: the system's tmp cleaner takes the
// TMPDIR of open tasks too, and closed-by-hand is written before the close. The proof that c is foreman's, and the only one that lets a reap remove it.
func (a *app) dockerRunClosed(c dockerCtr) bool {
	if c.run == "" || isDir(runTmpDir(a.getenv, c.run)) {
		return false
	}
	rd := a.dockerRunDir(c.run)
	return rd == "" || isFile(runstate.Current(rd)+"/closed-ok") && !isFile(runstate.Current(rd)+"/reopened")
}

// orphanWhy is why nothing will ever collect c, or "": the label of a closed run, or a compose working_dir that is gone from under
// a root hw owns while c is up (a stopped one is never removed, so a reap would name it forever). A container with neither tie is not hw's, whatever else is true of it.
func (a *app) orphanWhy(c dockerCtr, roots []string, scratch *regexp.Regexp) string {
	if a.dockerRunClosed(c) {
		return "its run " + c.run + " is closed"
	}
	if c.workDir != "" && dockerUp(c) && !isDir(c.workDir) && dockerHwDir(c.workDir, roots, scratch) {
		return "its compose working_dir " + c.workDir + " is gone"
	}
	return ""
}

// dockerUp: the container still holds the VM's memory (running, paused, restarting).
func dockerUp(c dockerCtr) bool {
	return c.state != "exited" && c.state != "created" && c.state != "dead"
}

// dockerOrphans is the containers of list hw can tie to a task that is gone, and why the first is.
func (a *app) dockerOrphans(list []dockerCtr) (orphans []dockerCtr, firstWhy string) {
	roots := a.dockerRoots()
	scratch := dockerScratch(roots, true)
	orphans = dockerWhere(list, func(c dockerCtr) bool {
		why := a.orphanWhy(c, roots, scratch)
		if why != "" && firstWhy == "" {
			firstWhy = why
		}
		return why != ""
	})
	return orphans, firstWhy
}

// dockerOrphansQuiet is `hw status`'s Docker lines: orphans, and containers still running for a run that reported or whose pane is closed (docker_hold.go). Silent with none. It removes and stops nothing.
func (a *app) dockerOrphansQuiet() int {
	list, ok, _ := dockerList() // one `docker ps` for both lines
	if !ok {
		return 0
	}
	orphans, why := a.dockerOrphans(list)
	if len(orphans) > 0 {
		a.Printf("\n")
		a.Warn(proc.Itoa(len(orphans)) + " Docker container(s) outlived their task: " + dockerNames(orphans) + " (e.g. " + orphans[0].name + ": " + why + ")")
		a.Info("`hw reap --apply` removes those of a closed run, with the volumes and networks the task created, and only stops those known by a gone directory")
	}
	if kept, why := a.dockerKeptUp(list); len(kept) > 0 {
		a.Printf("\n")
		a.Warn(proc.Itoa(len(kept)) + " Docker container(s) still RUNNING for a task that is done with them: " + dockerNames(kept) + " (e.g. " + why + ")")
		a.Info("`docker stop " + strings.Join(dockerIDs(kept), " ") + "` stops them; `hw next` starts them again")
	}
	return 0
}

// dockerReapOrphans is the pass `hw reap` makes once, over every lane: the plan says it, --apply does it. What it does is what the
// proof allows: a closed run's label removes; a gone working_dir only infers the owner, so it stops (`docker start` undoes it).
func (a *app) dockerReapOrphans(apply bool) {
	list, ok, _ := dockerList()
	if !ok {
		return
	}
	roots := a.dockerRoots()
	scratch := dockerScratch(roots, true)
	orphans, _ := a.dockerOrphans(list)
	closed := dockerWhere(orphans, a.dockerRunClosed)
	gone := dockerWhere(orphans, func(c dockerCtr) bool { return !a.dockerRunClosed(c) })
	theirs := dockerWhere(list, func(c dockerCtr) bool { return dockerUp(c) && c.run == "" && !dockerHwDir(c.workDir, roots, scratch) })
	if len(closed)+len(gone)+len(theirs) > 0 {
		a.Printf("\n  %sdocker%s\n", a.CB, a.C0)
	}
	if len(closed) > 0 {
		a.dockerRemove(closed, nil, apply)
	}
	if len(gone) > 0 {
		verb, ids := "would stop", dockerIDs(gone)
		if apply {
			verb = "stopped"
			if out, rc := dockerCall(dockerHoldTimeout, append([]string{"stop"}, ids...)...); rc != 0 {
				verb = "could not stop every one of"
				a.Warn("docker: " + t4FirstLine(out) + " — docker stop " + strings.Join(ids, " "))
			}
		}
		a.Info(verb + " " + proc.Itoa(len(gone)) + " Docker container(s) whose compose working_dir is gone, never removed: " + dockerNames(gone))
	}
	if len(theirs) > 0 {
		a.Info("not foreman's: left running: " + dockerNames(theirs))
	}
}
