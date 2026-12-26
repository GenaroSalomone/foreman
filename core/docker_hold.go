package main

// docker_hold.go — a task that reported stops what it started, and one that is re-tasked starts it again.
//
// 2026-12-07: portal-login-fix1 reported and its pane closed, the worktree stayed, and its Postgres (cpfix1-db) kept the Docker VM
// at 2.9 GB for an hour with nobody using it. docker_reap.go removes a task's containers only with its worktree.
//
// STOP, NEVER REMOVE: the worktree is kept because a fix round may follow, and the round needs its database. So the report (done-invoker,
// via the `docker-hold` verb) and the close of the pane (`hw done`) STOP the containers the task owns (dockerOwned: the same ties
// docker_reap.go uses, nothing else) and record which ones in <wt>/.hw/docker-held. `hw next` and the resume of a blocked task
// (`hw ruling`) START exactly those again before the brief or ruling is sent. Removal stays with the worktree (dockerReapTask).
// Only what hw stopped is started: a container that had already exited (a seed job) or that a human stopped is not re-run.

import (
	"hwcore/internal/runstate"
	"os"
	"strings"
	"time"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

const (
	dockerHeldFile    = "/.hw/docker-held"
	dockerHoldTimeout = 90 * time.Second
)

// dockerIDs are the ids of the containers, in order.
func dockerIDs(cs []dockerCtr) (ids []string) {
	for _, c := range cs {
		ids = append(ids, c.id)
	}
	return ids
}

// dockerHoldTask stops the running containers the task of the work dir wt owns and records them. Never fails the report or the close.
func (a *app) dockerHoldTask(wt string) {
	if a.dockerDown || !isDir(wt+"/.hw") {
		return
	}
	owned, ok, why := a.dockerOwned(wt)
	if !ok {
		a.dockerDown = true
		a.Info(why + " — no Docker containers were looked for")
		return
	}
	up := dockerWhere(owned, func(c dockerCtr) bool { return c.state == "running" })
	if len(up) == 0 {
		return
	}
	ids := dockerIDs(up)
	// recorded first: a stop that half worked leaves running ones, and starting a running one is a no-op
	if f, err := os.OpenFile(wt+dockerHeldFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666); err == nil {
		f.WriteString(strings.Join(ids, "\n") + "\n")
		f.Close()
	}
	if out, rc := dockerCall(dockerHoldTimeout, append([]string{"stop"}, ids...)...); rc != 0 {
		a.Warn("docker could not stop every container of this task (" + t4FirstLine(out) + ") — docker stop " + strings.Join(ids, " "))
		return
	}
	a.Info("stopped " + proc.Itoa(len(up)) + " Docker container(s) of this task, kept for its next task (`hw next` starts them again): " + dockerNames(up))
}

// dockerResumeTask starts again the containers dockerHoldTask stopped for the task of the work dir wt, before the brief or ruling lands.
func (a *app) dockerResumeTask(wt string) {
	b, err := os.ReadFile(wt + dockerHeldFile)
	if err != nil {
		return
	}
	held := strings.Fields(string(b))
	os.Remove(wt + dockerHeldFile)
	if len(held) == 0 {
		return
	}
	list, ok, why := dockerList()
	if !ok {
		a.Warn(why + " — the Docker containers stopped for this task were not started: docker start " + strings.Join(held, " "))
		return
	}
	down := dockerWhere(list, func(c dockerCtr) bool { return lanes.Has(held, c.id) && c.state != "running" })
	if len(down) == 0 {
		return
	}
	if out, rc := dockerCall(dockerHoldTimeout, append([]string{"start"}, dockerIDs(down)...)...); rc != 0 {
		a.Warn("docker could not start every container of this task (" + t4FirstLine(out) + ") — docker start " + strings.Join(dockerIDs(down), " "))
		return
	}
	a.Info("started " + proc.Itoa(len(down)) + " Docker container(s) of this task again: " + dockerNames(down))
}

// dockerRunDir is the run directory of a run id: a task dir under the work root or under a lane's worktree root, or "".
func (a *app) dockerRunDir(run string) string {
	pats := []string{a.c.Work + "/*/*/.hw/" + run}
	for _, r := range a.nextLaneRoots() {
		pats = append(pats, r+"/*/.hw/"+run)
	}
	for _, p := range pats {
		if m := reapApplyGlob(p); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

// dockerKeptUp are the running containers whose run has reported, or whose pane is closed: the ones `hw done` and done-invoker should
// have stopped. why is the first one's reason.
func (a *app) dockerKeptUp(list []dockerCtr) (kept []dockerCtr, why string) {
	for _, c := range list {
		if c.state != "running" || c.run == "" {
			continue
		}
		rd := a.dockerRunDir(c.run)
		if rd == "" {
			continue // its run is gone: dockerOrphans says so
		}
		w := ""
		switch {
		case isFile(runstate.Current(rd) + "/closed-ok"):
			w = "its pane is closed"
		case isFile(doneMarker(rd)):
			w = "its run " + c.run + " reported"
		}
		if w != "" {
			kept = append(kept, c)
			if why == "" {
				why = c.name + ": " + w
			}
		}
	}
	return kept, why
}
