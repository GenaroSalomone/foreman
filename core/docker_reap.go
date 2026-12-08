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
// WHAT IT NEVER REMOVES: a container hw cannot tie to a task. A missing compose working_dir is not a tie (an unmounted disk, a
// deleted directory and a remote docker context all show one): only a dir under a root hw owns (the work root, a lane's worktree
// root, the per-run TMPDIR root, the Claude scratchpad of one of those) or the `hw.run` label of a closed run makes an orphan.
// Docker absent, or its daemon down: one line, and the close goes on.

import (
	"regexp"
	"strings"
	"time"
)

const (
	dockerProjectLabel = "com.docker.compose.project"
	dockerWorkdirLabel = "com.docker.compose.project.working_dir"
	dockerRunLabel     = "hw.run"
	dockerRmTimeout    = 90 * time.Second
	dockerNamesShown   = 6
)

// dockerListTimeout: `hw status` waits for it, so a daemon that hangs must not hold the screen. A var only so that a test's stub
// docker, which never hangs, is not cut by it on a loaded machine (putDocker).
var dockerListTimeout = 5 * time.Second

// dockerCtr is one container, as `docker ps -a` lists it.
type dockerCtr struct{ id, name, project, workDir, run, state string }

// dockerCall runs the docker CLI; rc 127 is "could not run it".
func dockerCall(timeout time.Duration, args ...string) (string, int) {
	r := extRun(extCall{Name: "docker", Args: args, Timeout: timeout})
	return r.Out, r.RC
}

// dockerList is every container, running or not. ok is false (and why says it) when docker is not installed or its daemon does not answer.
func dockerList() (list []dockerCtr, ok bool, why string) {
	if _, err := lookPath("docker"); err != nil {
		return nil, false, "docker is not installed"
	}
	out, rc := dockerCall(dockerListTimeout, "ps", "-a", "--format",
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
		more, n = " (+"+itoa(len(n)-dockerNamesShown)+" more)", n[:dockerNamesShown]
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
		a.info(why + " — no Docker containers were looked for")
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
		if (f[1] != "" && has(projects, f[1])) || (f[2] != "" && has(runs, f[2])) {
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
		a.warn("docker could not read what the containers of this task use (" + t4FirstLine(out) + "), so none was removed — docker rm -f -v " + strings.Join(ids, " "))
		return p, false
	}
	var volumes, networks []string // each once: a network is listed for every container attached to it
	for _, f := range strings.Fields(out) {
		switch {
		case strings.HasPrefix(f, "v:") && !dockerAnonymous.MatchString(f[2:]) && !has(volumes, f[2:]):
			volumes = append(volumes, f[2:])
		case strings.HasPrefix(f, "n:") && f != "n:bridge" && f != "n:host" && f != "n:none" && !has(networks, f[2:]):
			networks = append(networks, f[2:])
		}
	}
	vmine, vkept, vok := dockerCreated("volume", volumes, projects, runs)
	nmine, nkept, nok := dockerCreated("network", networks, projects, runs)
	if !vok || !nok {
		a.warn("docker could not read the labels of what the containers of this task use, so none was removed — docker rm -f -v " + strings.Join(ids, " "))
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
			a.warn("docker could not remove every container of this task (" + t4FirstLine(out) + ") — docker rm -f -v " + strings.Join(ids, " "))
			return
		}
		verb, nv, nn = "removed", dockerRmEach("volume", p.volumes), dockerRmEach("network", p.networks)
	}
	a.info(verb + " " + itoa(len(cs)) + " Docker container(s), " + itoa(nv) + " volume(s), " + itoa(nn) + " network(s): " + dockerNames(cs))
	if len(p.kept) > 0 {
		a.info("kept: not created by this task: " + strings.Join(p.kept, ", "))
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
	if a.c.work != "" {
		roots = append(roots, a.c.work)
	}
	return roots
}

// orphanWhy is why nothing will ever collect c, or "": the label of a run that closed (its per-run TMPDIR, made at dispatch and
// removed with the task, is gone), or a compose working_dir that is gone from under a root hw owns. A container with neither tie is
// not hw's, whatever else is true of it.
func (a *app) orphanWhy(c dockerCtr, roots []string, scratch *regexp.Regexp) string {
	if c.run != "" && !isDir(runTmpDir(a.getenv, c.run)) {
		return "its run " + c.run + " is closed"
	}
	if c.workDir == "" || isDir(c.workDir) {
		return ""
	}
	for _, r := range roots {
		if underDir(r, c.workDir) {
			return "its compose working_dir " + c.workDir + " is gone"
		}
	}
	if scratch.MatchString(c.workDir) {
		return "its compose working_dir " + c.workDir + " (a scratchpad of hw's) is gone"
	}
	return ""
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
		a.printf("\n")
		a.warn(itoa(len(orphans)) + " Docker container(s) outlived their task: " + dockerNames(orphans) + " (e.g. " + orphans[0].name + ": " + why + ")")
		a.info("`hw reap --apply` removes them, with the volumes and networks the task created")
	}
	if kept, why := a.dockerKeptUp(list); len(kept) > 0 {
		a.printf("\n")
		a.warn(itoa(len(kept)) + " Docker container(s) still RUNNING for a task that is done with them: " + dockerNames(kept) + " (e.g. " + why + ")")
		a.info("`docker stop " + strings.Join(dockerIDs(kept), " ") + "` stops them; `hw next` starts them again")
	}
	return 0
}

// dockerReapOrphans is the pass `hw reap` makes once, over every lane: the plan names them, --apply removes them.
func (a *app) dockerReapOrphans(apply bool) {
	list, ok, _ := dockerList()
	if !ok {
		return
	}
	orphans, _ := a.dockerOrphans(list)
	if len(orphans) == 0 {
		return
	}
	a.printf("\n  %sdocker%s\n", a.cB, a.c0)
	a.dockerRemove(orphans, nil, apply)
}
