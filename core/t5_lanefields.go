package main

// The lane fields the dispatch reads and the T0/T1 loader (lanes.go) did not need: lane_config_load emits them all
// (bin/project-spaces.sh), and `table.get` answers "" for one the loader left out — which is not what bash answers
// (`subagent_model` is `inherit` unless the lane says otherwise). Added here, in
// T5's own file, so the loader stays as T0/T1 hold it: only what is MISSING from a lane is filled, from the same
// projects.json, with lane_config_load's defaults.

import (
	"hwcore/internal/jsonval"
	lanetab "hwcore/internal/lanes"
	"os"
)

func t5FillLaneFields(t *lanetab.Table, home string) {
	data, err := os.ReadFile(t.File)
	if err != nil {
		return
	}
	vals, err := jsonval.ParseStream(data)
	if err != nil || len(vals) == 0 {
		return
	}
	lanes := lanetab.Field(vals[0], "lanes")
	if lanes == nil || lanes.Kind != jsonval.VObj {
		return
	}
	for _, m := range lanes.Obj {
		l := t.Lanes[m.K]
		v := m.V
		if l == nil || v.Kind != jsonval.VObj {
			continue
		}
		set := func(k, val string) {
			if _, ok := l.F[k]; !ok {
				l.F[k] = val
			}
		}
		str := func(k, def string) string { return lanetab.OrDefault(lanetab.Field(v, k), def) }
		flag := func(o *jsonval.Jval, k string) string { // `if $v.k == true then "1" else "" end`
			if p := lanetab.Field(o, k); p != nil && p.Kind == jsonval.VBool && p.B {
				return "1"
			}
			return ""
		}
		sub := func(o, k string) *jsonval.Jval { return lanetab.Field(lanetab.Field(v, o), k) }
		set("engram", str("engram", "brain"))
		set("vendor", str("vendor", "claude"))
		set("model", str("model", ""))
		set("model_floor", lanetab.OrDefault(sub("model_floor", "tier"), ""))
		set("model_floor_accepts", lanetab.JoinStrs(sub("model_floor", "accepts"), " "))
		pins := ""
		if mp := lanetab.Field(v, "model_pins"); mp != nil && mp.Kind == jsonval.VObj {
			for i, e := range mp.Obj {
				if i > 0 {
					pins += " "
				}
				pins += e.K + "=" + e.V.Tostring()
			}
		}
		set("model_pins", pins)
		pim := ""
		if pm := lanetab.Field(v, "pi_subagent_models"); pm != nil && pm.Kind == jsonval.VObj {
			for i, e := range pm.Obj {
				if i > 0 {
					pim += " "
				}
				pim += e.K + "=" + lanetab.OrDefault(lanetab.Field(e.V, "model"), "inherit") + "|" + lanetab.OrDefault(lanetab.Field(e.V, "thinking"), "inherit")
			}
		}
		set("pi_subagent_models", pim)
		set("requested_by", str("requested_by", ""))
		set("suite_lock", str("suite_lock", ""))
		set("account", str("account", "default"))
		set("subagent_model", str("subagent_model", "inherit"))
		set("artifacts", str("artifacts", "deny"))
		set("repoless", flag(v, "repoless"))
		set("product_repo", flag(v, "product_repo"))
		set("checkout", lanetab.ExpandHome(str("checkout", ""), home))
		set("checkout_var", str("checkout_var", ""))
		set("base", str("base", ""))
		set("branch", str("branch", "task/{task}"))
		set("worktree_root", lanetab.ExpandHome(str("worktree_root", ""), home))
		set("worktree", lanetab.ExpandHome(str("worktree", ""), home))
		set("hint_aliases", lanetab.JoinStrs(lanetab.Field(v, "hint_aliases"), "|"))
		set("build", str("build", ""))
		if p := lanetab.Field(v, "sweep"); p != nil && p.Kind == jsonval.VBool && !p.B {
			set("sweep", "0")
		} else {
			set("sweep", "1")
		}
		if p := lanetab.Field(v, "brain_guard"); p != nil && p.Kind == jsonval.VBool && !p.B {
			set("brain_guard", "0")
		} else {
			set("brain_guard", "1")
		}
		set("agents_from", str("agents_from", ""))
		set("brief_note", str("brief_note", ""))
		set("qa_note", str("qa_note", ""))
		set("deps_line", lanetab.OrDefault(sub("deps", "line"), ""))
		set("deps_contention", flag(lanetab.Field(v, "deps"), "contention"))
		set("db_line", lanetab.OrDefault(sub("db", "line"), ""))
		set("db_provisioned", flag(lanetab.Field(v, "db"), "provisioned"))
		set("db_no_worktree", lanetab.OrDefault(sub("db", "no_worktree"), ""))
		set("db_no_db_inert", flag(lanetab.Field(v, "db"), "no_db_inert"))
		set("devserver", lanetab.OrDefault(sub("devserver", "start"), ""))
		set("devserver_line", lanetab.OrDefault(sub("devserver", "line"), ""))
		set("devserver_off", lanetab.OrDefault(sub("devserver", "off"), ""))
	}
}
