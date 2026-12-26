package main

// THE EXECUTORS THAT RUN IN THE HERDR APP, AS THE READ-SIDE TOOLS SEE THEM (herdr-app-read-tools, step 5).
//
// `hw status` reads herdr's `agent list` and `pane list`. An executor launched as an `hc run` terminal is in
// neither, so it is invisible there. hcRunEntries reads `hc ls` + `hc get` (hc 0.1.19 wants --label as K=V and `hc ls`
// carries no labels, so the hw_task filter is applied on the `get`) and answers in herdr's
// own shapes — the labels are the tokens, hw_turn_state is also turn_state — so the status program stays one
// program. With no hc, or none running, it adds nothing and the TUI path is untouched.
// The per-terminal `hc get`s run warmWidth at a time (measured: ~7.5 ms each, serially 70% of `hw status` at 34 terminals).

import (
	"encoding/json"
	"strings"
	"time"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

// hcReadTimeout bounds each read: a stuck core must not hang `hw status` (the cockpit writer waits 5 s too).
var hcReadTimeout = 5 * time.Second // a var so a test on a loaded machine can raise it (hcSelfWorld)

// hcRunEntries is the live hc executors as herdr agent entries and pane entries; answered is false when
// `hc ls` could not answer (absent or down), which is "unknown", never "none".
func hcRunEntries() (agents, panes []any, answered bool) {
	agents, panes, _, why := hcScan()
	return agents, panes, why == ""
}

// hcScan also returns every live hc terminal address, executors or not: a lane's brainer pane has no hw_task, yet an
// orphan whose invoker is that address is not an orphan because its brainer is gone. why is "" when `hc ls` answered.
func hcScan() (agents, panes []any, live []string, why string) {
	r := hcRun(hcReadTimeout, "ls", "--json")
	list, listed := hcLsTerminals(r.Out)
	if r.RC != 0 || !listed {
		return nil, nil, nil, "hc ls " + proc.WhyUnread(r.RC)
	}
	gets := make([]jsonval.Jmap, len(list)) // one slot per terminal: the gets run side by side and the entries keep `hc ls`'s order
	addrs := make([]string, len(list))
	proc.ForEachWide(proc.WarmWidth, len(list), func(i int) {
		if m, isMap := list[i].(jsonval.Jmap); isMap && hcStr(m, "address") != "" {
			addrs[i] = hcStr(m, "address")
			one, got := hcOut(hcReadTimeout, "get", addrs[i], "--json")
			gets[i], _ = bjParseMap(one, got)
		}
	})
	for i, g := range gets {
		if g == nil || hcStr(g, "state") != "live" {
			continue // a finished terminal is not a running executor
		}
		id := hcStr(g, "address")
		if id == "" {
			id = addrs[i]
		}
		if id != "" {
			live = append(live, id)
		}
		if labels, _ := g["labels"].(jsonval.Jmap); hcStr(labels, "hw_task") == "" || hcStr(labels, "hw_role") != "" {
			continue // not an executor hw launched (a lane's dev server carries the task's labels and an hw_role)
		}
		tokens := jsonval.Jmap{}
		if labels, isLabels := g["labels"].(jsonval.Jmap); isLabels {
			for k, val := range labels {
				tokens[k] = val
			}
			for k, val := range labels {
				if _, has := tokens[strings.TrimPrefix(k, "hw_")]; strings.HasPrefix(k, "hw_") && !has {
					tokens[strings.TrimPrefix(k, "hw_")] = val
				}
			}
		}
		status := "unknown"
		switch bjRaw(proc.BjGet(g, "status", "state")) {
		case "working":
			status = "working"
		case "idle", "done":
			status = "idle"
		case "blocked":
			status = "blocked"
		}
		agents = append(agents, jsonval.Jmap{"pane_id": id, "agent": "hc", "agent_status": status, "tokens": tokens, "cwd": hcStr(g, "cwd")})
		panes = append(panes, jsonval.Jmap{"pane_id": id, "cwd": hcStr(g, "cwd"), "agent": "hc"})
	}
	return agents, panes, live, ""
}

func bjParseMap(s string, ok bool) (jsonval.Jmap, bool) {
	if !ok {
		return nil, false
	}
	v, parsed := proc.BjParse(proc.BrTrimNL(s))
	m, isMap := v.(jsonval.Jmap)
	return m, parsed && isMap
}

// withHCRuns appends the hc entries to a herdr reply of the shape {"result":{<key>:[…]}}. A reply it cannot
// read is returned as it came.
func withHCRuns(reply, key string, extra []any) string {
	if len(extra) == 0 {
		return reply
	}
	var doc map[string]any
	if json.Unmarshal([]byte(reply), &doc) != nil {
		doc = map[string]any{}
	}
	res, _ := doc["result"].(map[string]any)
	if res == nil {
		res = map[string]any{}
	}
	cur, _ := res[key].([]any)
	res[key] = append(cur, extra...)
	doc["result"] = res
	out, err := json.Marshal(doc)
	if err != nil {
		return reply
	}
	return string(out)
}
