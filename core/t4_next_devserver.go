package main

// hw next restarts the run's dev server when the re-task leaves its worktree on another head.
//
// A re-task (a reviewer moved onto a new head, most often: `hw review` fast-forwards the worktree and then runs `hw next`)
// leaves the dev server hw started for the run serving what it compiled before: QA against it judges the old code. The dev
// server is an `hc run` terminal of the task (hcDevStart) that carries `hw_head`, the head it was started on. A terminal
// whose hw_head is not the worktree's HEAD is killed and started again from its own argv, cwd and labels — the port is in
// that argv, so it keeps it — and the brief goes out only once the run's ports answer.

import (
	"net"
	"strings"
	"time"

	"hwcore/internal/jsonval"
)

var (
	nextDevReadyWait = 120 * time.Second // a cold boot takes tens of seconds
	nextDevFreeWait  = 15 * time.Second  // the old server letting go of its port
	nextDevPoll      = 250 * time.Millisecond
)

// nextPortAnswers is whether something accepts a connection on the port, whichever loopback address it bound.
func nextPortAnswers(port string) bool {
	c, err := net.DialTimeout("tcp", "localhost:"+port, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// nextWaitUntil polls cond until it holds or max passes.
func nextWaitUntil(max time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(max)
	for !cond() {
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(nextDevPoll)
	}
	return true
}

// nextWaitPorts waits until every port answers (want) or none does (!want).
func nextWaitPorts(ports []string, want bool, max time.Duration) bool {
	return nextWaitUntil(max, func() bool {
		for _, p := range ports {
			if nextPortAnswers(p) != want {
				return false
			}
		}
		return true
	})
}

// nextDevGet is `hc get <addr> --json` as a map.
func nextDevGet(addr string) (jsonval.Jmap, bool) {
	one, got := hcOut(hcReadTimeout, "get", addr, "--json")
	return bjParseMap(one, got)
}

// nextDevTerminals is the live dev-server terminals of the run's task, as `hc get` reads them.
func nextDevTerminals(proj, task string) []jsonval.Jmap {
	raw, ok := hcOut(hcReadTimeout, "ls", "--json", "--label", "hw_project="+proj, "--label", "hw_task="+task)
	list, listed := hcLsTerminals(raw)
	if !ok || !listed {
		return nil
	}
	var devs []jsonval.Jmap
	for _, e := range list {
		m, isMap := e.(jsonval.Jmap)
		if !isMap || hcStr(m, "address") == "" {
			continue
		}
		g, isGet := nextDevGet(hcStr(m, "address"))
		if labels, _ := g["labels"].(jsonval.Jmap); isGet && hcStr(g, "state") == "live" && hcStr(labels, "hw_role") != "" {
			devs = append(devs, g)
		}
	}
	return devs
}

// nextRestartDevServers runs before the brief is sent. It says one line when the run has a dev server: restarted, or why not.
func (a *app) nextRestartDevServers(s *nextState) {
	proj, task := a.nextEnvVal(s.rundir, "HW_PROJECT"), a.nextEnvVal(s.rundir, "HW_TASK")
	if proj == "" || task == "" || s.wtdir == "" {
		return
	}
	devs := nextDevTerminals(proj, task)
	if len(devs) == 0 {
		return
	}
	out, err := nextGitOut(s.wtdir, "rev-parse", "HEAD")
	head := strings.TrimSpace(out)
	if err != nil || head == "" {
		a.Warn("dev server not checked: cannot read the HEAD of " + s.wtdir)
		return
	}
	var stale []jsonval.Jmap
	for _, g := range devs {
		if labels, _ := g["labels"].(jsonval.Jmap); hcStr(labels, "hw_head") != head {
			stale = append(stale, g)
		}
	}
	if len(stale) == 0 {
		a.Info("dev server not restarted: still on " + headBytes(head, 7) + ", the head this worktree is at")
		return
	}
	var ports []string
	for _, k := range []string{"HW_PORT_WEB", "HW_PORT_API"} {
		if p := a.nextEnvVal(s.rundir, k); p != "" {
			ports = append(ports, p)
		}
	}
	was := "no recorded head"
	for _, g := range stale {
		labels, _ := g["labels"].(jsonval.Jmap)
		addr := hcStr(g, "address")
		if h := hcStr(labels, "hw_head"); h != "" {
			was = headBytes(h, 7)
		}
		if _, ok := hcOut(hcReadTimeout, "kill", addr); !ok {
			a.Die("dev server " + addr + " is on " + was + " and the worktree is at " + headBytes(head, 7) + ", but `hc kill " + addr + "` failed. NOTHING was sent.")
		}
		if !nextWaitUntil(nextDevFreeWait, func() bool {
			g, isGet := nextDevGet(addr)
			return isGet && hcStr(g, "state") != "live"
		}) {
			a.Die("dev server " + addr + " is still live after `hc kill`. NOTHING was sent.")
		}
	}
	if !nextWaitPorts(ports, false, nextDevFreeWait) {
		a.Die("the old dev server still holds " + strings.Join(ports, ", ") + " after it was killed: a new one cannot take that port. NOTHING was sent.")
	}
	var started []string
	for _, g := range stale {
		args := []string{"run", "--bg", "--json", "--no-parent", "--no-notify"}
		if n := hcStr(g, "name"); n != "" {
			args = append(args, "--name", n)
		}
		args = append(args, "--cwd", hcStr(g, "cwd"))
		labels, _ := g["labels"].(jsonval.Jmap)
		for k, v := range labels {
			if (strings.HasPrefix(k, "hw_") && k != "hw_head") || k == "herdr.space" {
				args = append(args, "--label", k+"="+jsonval.PyStr(v))
			}
		}
		args = append(args, "--label", "hw_head="+head, "--")
		argv, _ := g["argv"].([]any)
		for _, w := range argv {
			args = append(args, jsonval.PyStr(w))
		}
		out, ok := hcOut(30*time.Second, args...)
		m, isMap := bjParseMap(out, ok)
		if !isMap || hcStr(m, "address") == "" {
			a.Die("the old dev server of " + proj + ":" + task + " was killed but `hc run` did not start the new one: " + head3(out) + ". Its dev server is DOWN; `hw done " + proj + " " + task + "` ends what is left. NOTHING was sent.")
		}
		started = append(started, hcStr(m, "address"))
	}
	if !nextWaitPorts(ports, true, nextDevReadyWait) {
		a.Die("the dev server " + strings.Join(started, " ") + " was restarted on " + headBytes(head, 7) + " but " + strings.Join(ports, ", ") + " did not answer within " + nextDevReadyWait.String() + " (read it: hc read " + started[0] + "). NOTHING was sent; the next hw next restarts it again.")
	}
	a.Ok("dev server restarted on " + headBytes(head, 7) + " (was " + was + "), port " + strings.Join(ports, ", ") + " answers")
}
