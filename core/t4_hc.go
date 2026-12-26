package main

// hw done / hw reap / occupancy for an executor that runs on herdr-core (herdr-app-done-reap, step 4).
//
// An hc run says so on disk: dispatch writes <rundir>/hc ("<lane> <task> <address>"), the way a TUI run
// writes <rundir>/tab. Every hc call here is behind that record, so a TUI run makes none. The terminals a run
// owns are found by their labels (hw_project + hw_task), never by the recorded address or the name alone: a
// terminal with other labels is somebody else's and is not touched.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// hcRunRecord is the run's hc record: its project, task and dispatch address, ok=false for a TUI run.
func hcRunRecord(rundir string) (proj, task, addr string, ok bool) {
	if rundir == "" {
		return "", "", "", false
	}
	b, err := os.ReadFile(strings.TrimSuffix(rundir, "/") + "/hc")
	f := strings.Fields(string(b))
	if err != nil || len(f) != 3 {
		return "", "", "", false
	}
	return f[0], f[1], f[2], true
}

// hcOwned lists the live terminals carrying this project+task. ok=false is "hc could not answer", which is
// not "none": reading it so reports a running executor as gone.
func hcOwned(proj, task string) (addrs []string, ok bool) {
	raw, rc := hcOut(10*time.Second, "ls", "--json", "--label", "hw_project="+proj, "--label", "hw_task="+task)
	v, parsed := proc.BjParse(proc.BrTrimNL(raw))
	list, isList := proc.BjGet(v, "terminals").([]any)
	if !rc || !parsed || !isList {
		return nil, false
	}
	for _, e := range list {
		if m, isMap := e.(jsonval.Jmap); isMap && hcStr(m, "address") != "" {
			addrs = append(addrs, hcStr(m, "address"))
		}
	}
	return addrs, true
}

// hcLabelled is one live terminal of the app's core and the labels it carries.
type hcLabelled struct {
	Addr   string
	Labels map[string]string
}

// hcLiveLabelled is every live terminal with its labels, for a verb that switched the read memo on (`hw status`, reap's plan):
// `hc ls` then `hc get` of each terminal (side by side), made ONCE per call and held by the memo like any read, so a write drops it.
// `hc ls --label k=v…` carries every label it is given, so asking it for each of 285 tasks is the same answer as matching these
// in Go. answered is false when the memo is off, or when any of the reads failed: the caller then asks `hc ls --label` itself.
func hcLiveLabelled() (live []hcLabelled, answered bool) {
	r, shared := proc.MemoRun("hc", []string{"ls", "--json"}, func() string { return "hc:live-labelled" }, func() proc.ExtResult {
		raw, ok := hcOut(hcReadTimeout, "ls", "--json")
		list, listed := hcLsTerminals(raw)
		if !ok || !listed {
			return proc.ExtResult{RC: 1}
		}
		got := make([]*hcLabelled, len(list))
		proc.ForEachWide(proc.WarmWidth, len(list), func(i int) {
			m, isMap := list[i].(jsonval.Jmap)
			if !isMap || hcStr(m, "address") == "" {
				return
			}
			one, ok := hcOut(hcReadTimeout, "get", hcStr(m, "address"), "--json")
			g, isGet := bjParseMap(one, ok)
			if !isGet {
				return
			}
			t := &hcLabelled{Addr: hcStr(m, "address"), Labels: map[string]string{}}
			labels, _ := g["labels"].(jsonval.Jmap)
			for k, v := range labels {
				t.Labels[k] = jsonval.PyStr(v)
			}
			got[i] = t
		})
		var out []hcLabelled
		for i, t := range got {
			if t == nil {
				if m, isMap := list[i].(jsonval.Jmap); isMap && hcStr(m, "address") == "" {
					continue // a listing entry with no address names nothing
				}
				return proc.ExtResult{RC: 1} // a terminal that was listed and could not be read: not answered, never "no labels"
			}
			out = append(out, *t)
		}
		b, _ := json.Marshal(out)
		return proc.ExtResult{Out: string(b)}
	})
	if !shared || r.RC != 0 {
		return nil, false
	}
	if json.Unmarshal([]byte(r.Out), &live) != nil {
		return nil, false
	}
	return live, true
}

// hcOwnedFrom is hcOwned over a listing already read: the terminals carrying this project+task.
func hcOwnedFrom(live []hcLabelled, proj, task string) (addrs []string) {
	for _, t := range live {
		if t.Labels["hw_project"] == proj && t.Labels["hw_task"] == task {
			addrs = append(addrs, t.Addr)
		}
	}
	return addrs
}

// closeHC ends the run's hc terminals: kill, then remove. It answers like closeObject: a terminal `hc ls`
// no longer lists is closed, one it still lists after kill is a failure.
func (d *doneRun) closeHC(proj, task string, pi *piCloseCheck) bool {
	addrs, ok := hcOwned(proj, task)
	if !ok {
		d.closeResult = "failed"
		d.Warn("CLOSE FAILED: `hc ls` could not answer, so whether " + proj + ":" + task + " is still running on herdr-core is UNKNOWN")
		return false
	}
	d.closeResult = "absent"
	// With no destination to kill, the second listing below confirms absence.
	if pi != nil && len(addrs) > 0 {
		agents, known := addrs, true
		if len(addrs) > 1 || (len(addrs) == 1 && pi.pane == "") {
			// Resolve sidecars before the final check. They are not Pi editors.
			agents, known = hcNotDev(addrs, func(addr string) (string, bool) {
				return hcOut(hcReadTimeout, "get", addr, "--json")
			})
		}
		if !known || (pi.pane == "" && len(agents) != 0) ||
			(pi.pane != "" && (len(agents) != 1 || agents[0] != pi.pane)) {
			d.refuseClose("nothing was closed: the Pi close destination changed or could not be established")
		}
		for i, addr := range addrs {
			if addr == pi.pane {
				addrs[0], addrs[i] = addrs[i], addrs[0]
				break
			}
		}
	}
	for i, a := range addrs {
		if i == 0 && pi != nil && pi.recheck != nil {
			// No listing or bookkeeping here. hc has no atomic editor-check/kill operation.
			pi.recheck()
		}
		if _, ok := hcOut(10*time.Second, "kill", a); !ok && pi != nil {
			d.closeResult = "failed"
			d.Warn("CLOSE FAILED: `hc kill " + a + "` did not confirm that the terminal was killed")
			return false
		}
		hcOut(10*time.Second, "rm", a)
		d.closeResult = "closed"
		d.Ok("terminal " + a + " closed (" + proj + ":" + task + ")")
	}
	if left, ok := hcOwned(proj, task); !ok || len(left) > 0 {
		d.closeResult = "failed"
		d.Warn("CLOSE FAILED: " + proj + ":" + task + " still has a live terminal on herdr-core")
		return false
	}
	if len(addrs) == 0 {
		d.Info("terminal for " + proj + ":" + task + " is already gone")
	}
	return true
}

// hcLiveLine is one live core terminal as occupantsIn prints it: the only place that format is written.
func hcLiveLine(addr string) string { return addr + " (hc, live)" }

// hcOwnedIn is the live terminals of the hc runs recorded under dir. observed=false when an hc run is
// recorded and `hc ls` could not say.
func hcOwnedIn(dir string) (addrs []string, observed bool, why string) {
	recs, _ := filepath.Glob(dir + "/.hw/*/hc")
	var live []hcLabelled
	asked, answered := false, false // the listing is read at the first hc run recorded here, never for a dir with none
	seen := map[string]bool{}
	for _, r := range recs {
		proj, task, _, ok := hcRunRecord(filepath.Dir(r))
		if !ok || seen[proj+"/"+task] {
			continue
		}
		seen[proj+"/"+task] = true
		if !asked {
			live, answered = hcLiveLabelled() // under a verb of pure reading: one listing for every task, matched here (else hcOwned asks)
			asked = true
		}
		var got []string
		ok = true
		if answered {
			got = hcOwnedFrom(live, proj, task)
		} else {
			got, ok = hcOwned(proj, task)
		}
		if !ok {
			return nil, false, "hc ls could not answer for " + proj + ":" + task
		}
		addrs = append(addrs, got...)
	}
	return addrs, true, ""
}

// hcCwdOccupants is the addresses of the live terminals of the app's core whose cwd is dir or under it (the caller renders them
// with hcLiveLine). answered is false when `hc ls` could not say. unplaced are the listed terminals that name no cwd: where
// they stand is unknown, so they are neither in dir nor outside it.
func hcCwdOccupants(dir string, win bool) (addrs, unplaced []string, answered bool) {
	raw, ok := hcOut(hcReadTimeout, "ls", "--json")
	if !ok {
		return nil, nil, false
	}
	terms, ok := hcLsTerminals(raw)
	if !ok {
		return nil, nil, false
	}
	d := onePath(dir, win)
	for _, e := range terms {
		m, isMap := e.(jsonval.Jmap)
		if !isMap || hcStr(m, "address") == "" {
			continue
		}
		if hcStr(m, "cwd") == "" {
			unplaced = append(unplaced, hcStr(m, "address"))
			continue
		}
		if underDir(d, onePath(hcStr(m, "cwd"), win)) {
			addrs = append(addrs, hcStr(m, "address"))
		}
	}
	return addrs, unplaced, true
}

// addHCPanes makes an hc run's live terminals the live panes of its task, as herdr's pane list does for a TUI run.
// An `hc ls` that cannot answer adds nothing: status then shows what herdr says, as before.
// One `hc ls --label` per task, 285 of them in a busy world: asked side by side (their answers are independent), applied in task order.
func (d *statusData) addHCPanes() {
	owned := make([][]string, len(d.taskOrder))
	why := make([]string, len(d.taskOrder))
	proc.ForEachWide(proc.WarmWidth, len(d.taskOrder), func(i int) {
		owned[i], _, why[i] = hcOwnedIn(d.tasks[d.taskOrder[i]].workdir)
	})
	for i, key := range d.taskOrder {
		if why[i] != "" {
			d.hcUnreadBy[key] = why[i]
			continue
		}
		t := d.tasks[key]
		for _, addr := range owned[i] {
			d.panesByTask[key] = append(d.panesByTask[key], jsonval.Jmap{"pane_id": addr, "label": t.task, "cwd": t.workdir})
		}
	}
}
