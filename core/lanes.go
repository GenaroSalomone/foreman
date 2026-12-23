package main

// The lane table: brain/projects.json, read the way bin/project-spaces.sh's
// lane_config_load reads it (project-spaces.sh:56-196), with the same checks in
// the same order, so a table that does not load fails the same way. The jq
// program's own diagnostic line ("jq: error (at FILE:N): ...") is the one text
// here that is only approximated; see setup/contracts/hw.md.

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type lane struct {
	name string
	f    map[string]string // the _LC_<lane>__<field> values
}

type table struct {
	file   string
	names  []string // HW_LANES, in table order
	lanes  map[string]*lane
	aliasH map[string]string // hw alias -> lane
	aliasB map[string]string // brain alias -> lane (read by brainRun.laneAlias and brain_hc_restore)
	work   string            // _LC_WORK_DEFAULT
	// T2: operator and retention (the _LC_OPERATOR_DEFAULT and _LC_RETENTION_* values, as the strings jq tostring prints)
	operator                         string
	piRosterName                     string // projects.json `pi_roster`, "" when the key is absent (= go)
	retArtifact, retBackup, retBuild string
	sources                          []vdMCPSource // `tool_sources`, in file order
	survey                           []string      // HW_LANES_SURVEY: survey_order first, then the other lanes in table order
}

var (
	reWord  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	reIdent = regexp.MustCompile(`^([A-Z_][A-Z0-9_]*)?$`)
	rePin   = regexp.MustCompile(`^claude-[a-z0-9.-]+$`)
	rePiID  = regexp.MustCompile(`^(inherit|[a-z][a-z0-9-]*/[A-Za-z0-9][A-Za-z0-9._-]*)$`)
	reThink = regexp.MustCompile(`^(inherit|off|minimal|low|medium|high|xhigh|max)$`)
	reSub   = regexp.MustCompile(`^(inherit|haiku|sonnet|opus|fable|claude-[a-z0-9.-]+)$`)
	rePort  = regexp.MustCompile(`^[a-z]+$`)
)

var laneFields = []string{"product_repo", "hw_aliases", "brain_aliases", "space", "engram", "vendor", "model", "account", "artifacts", "repoless",
	"checkout", "checkout_var", "base", "base_ref_prefix", "branch", "worktree_root", "worktree", "ports",
	"hint_aliases", "build", "agents_from", "deps", "db", "devserver", "reap", "sweep", "brain_guard", "brief_note", "qa_note",
	"model_floor", "model_pins", "mcp", "subagent_model", "pi_profile", "turn_close", "pi_subagent_models", "requested_by", "suite_lock", "org",
	"review_default", "review_post", "review_qa", "review_seed", "review_model", "ui_paths", "migrations", "self", "opencode_config_dir", "qa_target"} // opencode_config_dir: RETIRED (OpenCode left hw), accepted and ignored for one release; bin/project-spaces.sh agrees. qa_target: RETIRED (it is qa_note now), same. migrations: RETIRED (only the brief key epic: read it)

var laneSub = map[string][]string{
	"model_floor": {"tier", "accepts"},
	"deps":        {"line", "contention"},
	"db":          {"line", "provisioned", "no_worktree", "no_db_inert"},
	"devserver":   {"start", "line", "off"},
	"reap":        {"copies", "copies_from", "max_worktrees", "max_disk_pct", "max_build_gb"},
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sortedKeys(o *jval) []string {
	ks := make([]string, 0, len(o.obj))
	for _, m := range o.obj {
		ks = append(ks, m.k)
	}
	sort.Strings(ks)
	return ks
}

// orDefault is jq's `a // b` for a value that may be absent.
func orDefault(v *jval, def string) string {
	if v == nil || !v.truthy() {
		return def
	}
	return v.tostring()
}

// expandHome is `sub("^~(?=/|$)"; $home)`.
func expandHome(s, home string) string {
	if s == "~" || strings.HasPrefix(s, "~/") {
		return home + s[1:]
	}
	return s
}

func field(o *jval, k string) *jval {
	if o == nil || o.kind != vObj {
		return nil
	}
	v, _ := o.get(k)
	if v.kind == vNull {
		return nil
	}
	return v
}

func joinStrs(v *jval, sep string) string {
	if v == nil || v.kind != vArr {
		return ""
	}
	parts := make([]string, len(v.arr))
	for i, e := range v.arr {
		parts[i] = e.tostring()
	}
	return strings.Join(parts, sep)
}

func strList(v *jval) []string {
	if v == nil || v.kind != vArr {
		return nil
	}
	out := make([]string, len(v.arr))
	for i, e := range v.arr {
		out[i] = e.tostring()
	}
	return out
}

// loadTable returns the table, or the error text for stderr: the lines
// lane_config_load prints before bin/hw's own `die`.
func loadTable(file, home string) (*table, []string) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, []string{fmt.Sprintf("lane table: cannot read %s", file)}
	}
	bad := func(msg string) (*table, []string) {
		return nil, []string{fmt.Sprintf("jq: error (at %s:%d): %s", file, strings.Count(string(data), "\n"), msg),
			fmt.Sprintf("lane table: %s is not a valid lane table (nothing was loaded)", file)}
	}
	vals, perr := parseStream(data)
	if perr != nil {
		return nil, []string{"jq: error: " + perr.Error() + " (while parsing '" + file + "')",
			fmt.Sprintf("lane table: %s is not a valid lane table (nothing was loaded)", file)}
	}
	if len(vals) == 0 {
		return nil, []string{fmt.Sprintf("lane table: %s is not a valid lane table (nothing was loaded)", file)}
	}
	root := vals[0]
	if root.kind != vObj {
		return bad("Cannot index " + kindName(root) + ` with "lanes"`)
	}
	lanesV := field(root, "lanes")
	if lanesV == nil {
		return bad("no `lanes` object")
	}
	if lanesV.kind != vObj {
		return bad("Cannot iterate over " + kindName(lanesV))
	}
	var names []string
	for _, m := range lanesV.obj {
		names = append(names, m.k)
	}
	if len(names) == 0 {
		return bad("`lanes` is empty")
	}
	var notWord []string
	for _, n := range names {
		if !reWord.MatchString(n) {
			notWord = append(notWord, n)
		}
	}
	if len(notWord) > 0 {
		arr := &jval{kind: vArr}
		for _, n := range notWord {
			arr.arr = append(arr.arr, jstr(n))
		}
		return bad("a lane name is not a lowercase word: " + arr.toJSON())
	}
	// unknown sub-fields, then unknown fields
	var badsub []string
	for _, m := range lanesV.obj {
		if m.v.kind != vObj {
			continue
		}
		for _, f := range m.v.obj {
			allowed, isSub := laneSub[f.k]
			if !isSub || f.v.kind == vNull {
				continue
			}
			if f.v.kind == vObj {
				for _, k := range sortedKeys(f.v) {
					if !has(allowed, k) {
						badsub = append(badsub, m.k+"."+f.k+"."+k)
					}
				}
			} else {
				badsub = append(badsub, m.k+"."+f.k+" (not an object)")
			}
		}
	}
	if len(badsub) > 0 {
		return bad("unknown lane field(s): " + strings.Join(badsub, ", "))
	}
	var unknown []string
	for _, m := range lanesV.obj {
		if m.v.kind != vObj {
			continue
		}
		for _, k := range sortedKeys(m.v) {
			if !has(laneFields, k) {
				unknown = append(unknown, m.k+"."+k)
			}
		}
	}
	if len(unknown) > 0 {
		return bad("unknown lane field(s): " + strings.Join(unknown, ", "))
	}
	collect := func(key string, okf func(*jval) bool) []string {
		var out []string
		for _, m := range lanesV.obj {
			if v := field(m.v, key); v != nil && !okf(v) {
				out = append(out, m.k+"."+key)
			}
		}
		return out
	}
	inList := func(list ...string) func(*jval) bool {
		return func(v *jval) bool { return v.kind == vStr && has(list, v.s) }
	}
	if badpi := collect("pi_profile", inList(piPersonalProfile)); len(badpi) > 0 {
		return bad("pi_profile must be personal or omitted: " + strings.Join(badpi, ", "))
	}
	if badclose := collect("turn_close", inList("observe", "enforce")); len(badclose) > 0 {
		return bad("turn_close is observe or enforce: " + strings.Join(badclose, ", "))
	}
	badreq := collect("requested_by", inList("required", "warn"))
	if len(badreq) > 0 {
		return bad("requested_by is required or warn: " + strings.Join(badreq, ", "))
	}
	badlock := collect("suite_lock", inList("lane", "none"))
	if len(badlock) > 0 {
		return bad("suite_lock is lane or none: " + strings.Join(badlock, ", "))
	}
	badrd := collect("review_default", func(v *jval) bool {
		if v.kind != vArr {
			return false
		}
		for _, e := range v.arr {
			if e.kind != vStr || !has(reviewDefaultItems, e.s) {
				return false
			}
		}
		return true
	})
	if len(badrd) > 0 {
		return bad("review_default is a list of " + strings.Join(reviewDefaultItems, ", ") + " (judgment-day is a risk call made per brief, never a lane default): " + strings.Join(badrd, ", "))
	}
	badrm := collect("review_model", func(v *jval) bool { return v.kind == vStr && has([]string{"haiku", "sonnet", "opus"}, v.s) })
	if len(badrm) > 0 {
		return bad("review_model is haiku, sonnet or opus: " + strings.Join(badrm, ", "))
	}
	badrq := collect("review_qa", inList("staging"))
	if len(badrq) > 0 {
		return bad("review_qa is staging: " + strings.Join(badrq, ", "))
	}
	badrp := collect("review_post", inList("pr-description", "none"))
	if len(badrp) > 0 {
		return bad("review_post is pr-description or none: " + strings.Join(badrp, ", "))
	}
	badui := collect("ui_paths", func(v *jval) bool {
		if v.kind != vArr {
			return false
		}
		for _, e := range v.arr {
			if e.kind != vStr || e.s == "" || strings.Contains(e.s, ",") {
				return false
			}
		}
		return true
	})
	if len(badui) > 0 {
		return bad("ui_paths is a list of non-empty paths or globs, with no comma: " + strings.Join(badui, ", "))
	}
	badart := collect("artifacts", inList("deny", "default", "personal"))
	if len(badart) > 0 {
		return bad("artifacts is deny or an account (default, personal): " + strings.Join(badart, ", "))
	}
	badfloor := collect("model_floor", func(v *jval) bool {
		tier := field(v, "tier")
		if tier == nil || tier.kind != vStr || !has([]string{"haiku", "sonnet", "opus"}, tier.s) {
			return false
		}
		acc := field(v, "accepts")
		if acc == nil {
			return true
		}
		if acc.kind != vArr {
			return false
		}
		for _, e := range acc.arr {
			if e.kind != vStr {
				return false
			}
		}
		return true
	})
	badpins := collect("model_pins", func(v *jval) bool {
		if v.kind != vObj {
			return false
		}
		for _, m := range v.obj {
			if !has([]string{"haiku", "sonnet", "opus", "fable"}, m.k) || m.v.kind != vStr || !rePin.MatchString(m.v.s) {
				return false
			}
		}
		return true
	})
	sources, srcErr := toolSources(root)
	if srcErr != "" {
		return bad(srcErr)
	}
	badmcp := collect("mcp", func(v *jval) bool {
		if v.kind != vObj {
			return false
		}
		for _, m := range v.obj {
			if !slices.ContainsFunc(sources, func(t vdMCPSource) bool { return t.name == m.k }) || m.v.kind != vStr || !has([]string{"read", "send", "brainer"}, m.v.s) {
				return false
			}
		}
		return true
	})
	badsubm := collect("subagent_model", func(v *jval) bool { return v.kind == vStr && reSub.MatchString(v.s) })
	badpi := collect("pi_subagent_models", func(v *jval) bool {
		if v.kind != vObj {
			return false
		}
		for _, m := range v.obj {
			if !reWord.MatchString(m.k) || m.k == "default" || m.v.kind != vObj {
				return false
			}
			model := field(m.v, "model")
			if model == nil || model.kind != vStr || !rePiID.MatchString(model.s) {
				return false
			}
			if model.s == "inherit" && field(m.v, "thinking") != nil { // no model, no level to attach it to
				return false
			}
			for _, f := range m.v.obj {
				if !has([]string{"model", "thinking"}, f.k) {
					return false
				}
			}
			if th := field(m.v, "thinking"); th != nil && (th.kind != vStr || !reThink.MatchString(th.s)) {
				return false
			}
		}
		return true
	})
	for _, m := range lanesV.obj {
		if v := field(m.v, "pi_profile"); v == nil || v.s != piPersonalProfile {
			continue
		}
		if rows := field(m.v, "pi_subagent_models"); rows != nil {
			for _, row := range rows.obj {
				if v := field(row.v, "model"); v == nil || !has(piPersonalModels, v.s) || v.s == piPersonalAstra {
					return bad("pi_profile personal requires a profile model in " + m.k + ".pi_subagent_models." + row.k)
				}
			}
		}
	}
	if len(badpi) > 0 {
		return bad("pi_subagent_models maps a tier (haiku, sonnet, opus) or an agent name to {model: provider/id, or inherit with no thinking, thinking: a pi level or inherit}; `default` is not a key (subagent_model decides it): " + strings.Join(badpi, ", "))
	}
	if len(badsubm) > 0 {
		return bad("subagent_model is inherit, a Claude alias (haiku, sonnet, opus, fable) or a claude-* id: " + strings.Join(badsubm, ", "))
	}
	if len(badpins) > 0 {
		return bad("model_pins maps an alias (haiku, sonnet, opus, fable) to a full claude-* id: " + strings.Join(badpins, ", "))
	}
	if len(badmcp) > 0 {
		return bad("mcp maps a tool source declared in the top-level tool_sources to read, send or brainer: " + strings.Join(badmcp, ", "))
	}
	if len(badfloor) > 0 {
		return bad("model_floor.tier is haiku, sonnet or opus, and accepts is a list of model ids: " + strings.Join(badfloor, ", "))
	}
	var top []string
	for _, k := range sortedKeys(root) {
		if !has([]string{"comment", "root", "work", "orgs", "operator", "metrics_direct", "survey_order", "retention", "pi_roster", "tool_sources", "lanes"}, k) {
			top = append(top, k)
		}
	}
	if len(top) > 0 {
		return bad("unknown top-level key(s): " + strings.Join(top, ", "))
	}
	if msg := orgProblems(root, lanesV, home); msg != "" {
		return bad(msg)
	}
	retErr := "retention is {artifact_retention_days, backup_retention_days, build_output_days}, each a whole number of days >= 0 (0 disables that window)"
	if r := field(root, "retention"); r != nil {
		if r.kind != vObj {
			return bad(retErr)
		}
		for _, m := range r.obj {
			if !has([]string{"artifact_retention_days", "backup_retention_days", "build_output_days"}, m.k) {
				return bad(retErr)
			}
		}
		for _, k := range []string{"artifact_retention_days", "backup_retention_days", "build_output_days"} {
			v := field(r, k)
			if v == nil {
				continue
			}
			if v.kind != vNum || !wholeNonNegative(v.s) {
				return bad(retErr)
			}
		}
	}
	if so := field(root, "survey_order"); so != nil {
		if so.kind != vArr {
			return bad("Cannot iterate over " + kindName(so))
		}
		for _, e := range so.arr {
			if !has(names, e.tostring()) {
				return bad("survey_order names a lane that `lanes` does not have")
			}
		}
	}
	type al struct{ kind, alias, lane string }
	var aliases []al
	for _, m := range lanesV.obj {
		for _, kind := range []string{"hw", "brain"} {
			if v := field(m.v, kind+"_aliases"); v != nil {
				if v.kind != vArr {
					return bad("Cannot iterate over " + kindName(v))
				}
				for _, e := range v.arr {
					if e.kind != vStr || !reWord.MatchString(e.s) {
						return bad("an alias is not a lowercase word")
					}
					aliases = append(aliases, al{kind, e.s, m.k})
				}
			}
		}
	}
	for _, a := range aliases {
		if has(names, a.alias) {
			return bad("an alias shadows a lane name")
		}
	}
	seen := map[string]bool{}
	for _, a := range aliases {
		if seen[a.kind+"\x00"+a.alias] {
			return bad("an alias is claimed twice")
		}
		seen[a.kind+"\x00"+a.alias] = true
	}
	workS := ""
	if w := field(root, "work"); w != nil && w.truthy() {
		workS = w.tostring()
	} else if r := field(root, "root"); r != nil {
		workS = r.tostring() + "/work" // `root` is the one place the agents root is written (docs/layout.md)
	} else {
		return bad("no top-level `work`")
	}
	var survey []string
	if so := field(root, "survey_order"); so != nil {
		for _, e := range so.arr {
			survey = append(survey, e.tostring())
		}
	}
	for _, n := range names {
		if !has(survey, n) {
			survey = append(survey, n)
		}
	}
	t := &table{file: file, names: names, survey: survey, sources: sources, lanes: map[string]*lane{}, aliasH: map[string]string{}, aliasB: map[string]string{}, work: expandHome(workS, home)}
	for _, a := range aliases {
		if a.kind == "hw" {
			t.aliasH[a.alias] = a.lane
		} else {
			t.aliasB[a.alias] = a.lane
		}
	}
	t.operator = orDefault(field(root, "operator"), "the operator")
	if v := field(root, "pi_roster"); v != nil {
		if v.kind != vStr || !has([]string{"go", "free"}, v.s) {
			return bad("pi_roster is go (the paid opencode-go roster) or free (the free models)")
		}
		t.piRosterName = v.s
	}
	t.retArtifact, t.retBackup, t.retBuild = "14", "60", "7"
	if r := field(root, "retention"); r != nil {
		t.retArtifact = orDefault(field(r, "artifact_retention_days"), "14")
		t.retBackup = orDefault(field(r, "backup_retention_days"), "60")
		t.retBuild = orDefault(field(r, "build_output_days"), "7")
	}
	for _, m := range lanesV.obj {
		v := m.v
		if cv := orDefault(field(v, "checkout_var"), ""); !reIdent.MatchString(cv) {
			return bad("checkout_var of " + m.k + " is not an identifier")
		}
		if field(v, "space") == nil {
			return bad("lane " + m.k + " has no space label")
		}
		if p := field(v, "ports"); p != nil && p.kind == vObj {
			for _, pm := range p.obj {
				if !rePort.MatchString(pm.k) || pm.v.kind != vNum {
					return bad("a port of " + m.k + " is not name: number")
				}
			}
		}
		l := &lane{name: m.k, f: map[string]string{}}
		if p := field(v, "ports"); p != nil && p.kind == vObj { // lane_get <lane> port_<name>
			for _, pm := range p.obj {
				l.f["port_"+pm.k] = orDefault(pm.v, "")
			}
		}
		str := func(k, def string) string { return orDefault(field(v, k), def) }
		sub := func(o, k string) *jval { return field(field(v, o), k) }
		l.f["vendor"] = str("vendor", "claude")
		l.f["model"] = str("model", "")
		l.f["account"] = str("account", "default")
		l.f["checkout"] = expandHome(str("checkout", ""), home)
		l.f["checkout_var"] = str("checkout_var", "")
		l.f["engram"] = str("engram", "brain")
		l.f["org"] = str("org", "")
		l.f["pi_profile"] = str("pi_profile", "")
		l.f["turn_close"] = str("turn_close", "")
		l.f["review_default"] = joinStrs(field(v, "review_default"), ",")
		l.f["review_post"] = str("review_post", "none")
		l.f["review_qa"] = str("review_qa", "")
		l.f["review_model"] = str("review_model", "")
		l.f["review_seed"] = str("review_seed", "")
		l.f["ui_paths"] = joinStrs(field(v, "ui_paths"), ",")
		if m := field(v, "mcp"); m != nil { // the sources the lane names, what brainerHiddenPlugins keeps
			l.f["mcp"] = strings.Join(sortedKeys(m), ",")
		}
		if p := field(v, "product_repo"); p != nil && p.kind == vBool && p.b {
			l.f["product_repo"] = "1"
		}
		if p := field(v, "self"); p != nil && p.kind == vBool && p.b {
			l.f["self"] = "1"
		}
		l.f["worktree_root"] = expandHome(str("worktree_root", ""), home)
		l.f["base"] = str("base", "")
		l.f["branch"] = str("branch", "task/{task}")
		l.f["worktree"] = expandHome(str("worktree", ""), home)
		l.f["hint_aliases"] = joinStrs(field(v, "hint_aliases"), "|")
		if p := sub("db", "provisioned"); p != nil && p.kind == vBool && p.b {
			l.f["db_provisioned"] = "1"
		}
		l.f["space"] = str("space", "")
		l.f["repoless"] = ""
		if p := field(v, "repoless"); p != nil && p.kind == vBool && p.b {
			l.f["repoless"] = "1"
		}
		l.f["base_ref_prefix"] = str("base_ref_prefix", "origin/")
		l.f["sweep"] = "1"
		if p := field(v, "sweep"); p != nil && p.kind == vBool && !p.b {
			l.f["sweep"] = "0"
		}
		l.f["reap_copies"] = joinStrs(sub("reap", "copies"), "\n")
		l.f["reap_copies_from"] = orDefault(sub("reap", "copies_from"), "")
		l.f["reap_max_worktrees"] = orDefault(sub("reap", "max_worktrees"), "") // what `hw status` measures a lane against (_hygiene_quiet)
		l.f["reap_max_disk_pct"] = orDefault(sub("reap", "max_disk_pct"), "")
		l.f["reap_max_build_gb"] = orDefault(sub("reap", "max_build_gb"), "")
		l.f["devserver"] = orDefault(sub("devserver", "start"), "")
		l.f["devserver_line"] = orDefault(sub("devserver", "line"), "")
		t.lanes[m.k] = l
	}
	return t, nil
}

// toolSources reads the top-level `tool_sources` (name -> {plugin, server, outward}), or returns the jq error text. Absent, no
// source exists and a lane naming one is refused. File order is kept: it is the order of the settings JSON's lists.
func toolSources(root *jval) ([]vdMCPSource, string) {
	v := field(root, "tool_sources")
	if v == nil {
		return nil, ""
	}
	const shape = "tool_sources maps a source name (a lowercase word) to {plugin, server, outward}: two strings and a list of tool names"
	if v.kind != vObj {
		return nil, shape
	}
	var out []vdMCPSource
	for _, m := range v.obj {
		if !validToolSource(m.k, m.v) {
			return nil, shape + ": " + m.k
		}
		out = append(out, vdMCPSource{m.k, orDefault(field(m.v, "plugin"), ""), orDefault(field(m.v, "server"), ""), strList(field(m.v, "outward"))})
	}
	return out, ""
}

// validToolSource is one `tool_sources` entry: a lowercase name, and only plugin and server (strings) and outward (strings).
func validToolSource(name string, v *jval) bool {
	if !reWord.MatchString(name) || v.kind != vObj {
		return false
	}
	for _, f := range v.obj {
		switch f.k {
		case "plugin", "server":
			if f.v.kind != vStr {
				return false
			}
		case "outward":
			if f.v.kind != vArr || slices.ContainsFunc(f.v.arr, func(e *jval) bool { return e.kind != vStr }) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// orgProblems checks `root`, `orgs` and each lane's `org`, in project-spaces.sh's order, and returns the jq error
// text or "". Absent `orgs`, no lane may name an org (a test table declares neither); present, a lane's org is one of
// its keys, and a product_repo lane's checkout must sit under its org's directory: that is the guard that keeps a
// lane of one organisation from landing inside another's folder (docs/layout.md). That EVERY lane of the real table
// names its org is held by TestRealProjectsJSONNamesEveryLanesOrg, not here: fixtures add org-less lanes to it.
func orgProblems(root, lanesV *jval, home string) string {
	if r := field(root, "root"); r != nil && (r.kind != vStr || r.s == "") {
		return "root is the agents root, a path string"
	}
	orgs := field(root, "orgs")
	if orgs != nil {
		ok := orgs.kind == vObj && len(orgs.obj) > 0
		for _, m := range orgs.obj {
			if !reWord.MatchString(m.k) || m.v.kind != vStr || m.v.s == "" {
				ok = false
			}
		}
		if !ok {
			return "orgs maps an organisation (a lowercase word) to the directory its product checkouts live under"
		}
	}
	var badorg []string
	for _, m := range lanesV.obj {
		o := field(m.v, "org")
		switch {
		case orgs == nil:
			if o != nil {
				badorg = append(badorg, m.k+".org (no top-level orgs)")
			}
		case o == nil: // a lane may leave it out here; the real table names every lane's org (TestRealProjectsJSONNamesEveryLanesOrg)
		case o.kind == vStr && field(orgs, o.s) != nil:
		default:
			badorg = append(badorg, m.k+".org")
		}
	}
	if len(badorg) > 0 {
		return "org is one of the keys of the top-level orgs: " + strings.Join(badorg, ", ")
	}
	if orgs == nil {
		return ""
	}
	var badhome []string
	for _, m := range lanesV.obj {
		if p := field(m.v, "product_repo"); p == nil || p.kind != vBool || !p.b || field(m.v, "org") == nil {
			continue
		}
		org := field(m.v, "org").s
		h := expandHome(field(orgs, org).s, home)
		c := expandHome(orDefault(field(m.v, "checkout"), ""), home)
		if !strings.HasPrefix(c, h+"/") {
			badhome = append(badhome, m.k+" ("+org+": "+c+" is not under "+h+")")
		}
	}
	if len(badhome) > 0 {
		return "a product checkout lives outside the directory of its org: " + strings.Join(badhome, ", ")
	}
	return ""
}

func readable(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func wholeNonNegative(lit string) bool {
	f, err := strconv.ParseFloat(lit, 64)
	return err == nil && f >= 0 && f == math.Floor(f)
}

func kindName(v *jval) string {
	switch v.kind {
	case vNull:
		return "null"
	case vBool:
		return "boolean"
	case vNum:
		return "number"
	case vStr:
		return "string"
	case vArr:
		return "array"
	}
	return "object"
}

// ── lookups, as project-spaces.sh answers them ──────────────────────────────

func (t *table) known(name string) bool {
	if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return false
	}
	_, ok := t.lanes[name]
	return ok
}

// get is lane_get: the raw value, or "" for an unknown lane or field.
func (t *table) get(name, fieldName string) string {
	if !t.known(name) {
		return ""
	}
	return t.lanes[name].f[fieldName]
}

// selfLane is the lane that develops foreman itself: the first one whose `self` is true, else "setup" (the name every
// install had before the field existed).
func (t *table) selfLane() string {
	if t != nil {
		for _, n := range t.names {
			if t.get(n, "self") == "1" {
				return n
			}
		}
	}
	return "setup"
}

// baseOrMain is the lane's base branch: `base` when the table names one, else main.
func (t *table) baseOrMain(name string) string {
	if b := t.get(name, "base"); b != "" {
		return b
	}
	return "main"
}

// canonProject is _canon_project: an hw alias names its lane.
func (t *table) canonProject(a string) string {
	if a == "" || strings.Trim(a, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return a
	}
	if l, ok := t.aliasH[a]; ok && l != "" {
		return l // # MUTATION-ANCHOR: 816-G14
	}
	return a
}

func (t *table) namesBar() string { return strings.Join(t.names, " | ") }

type ctx struct {
	t      *table
	brain  string
	work   string
	home   string
	getenv func(string) string
}

// checkout is lane_checkout: the lane's checkout_var when it names one (so an
// override is honoured), else the table's, with {brain} resolved.
func (c *ctx) checkout(name string) string {
	if !c.t.known(name) {
		return ""
	}
	if v := c.t.get(name, "checkout_var"); v != "" {
		if e := c.getenv(v); e != "" {
			return e
		}
		return c.expandBrain(c.t.get(name, "checkout"))
	}
	return c.expandBrain(c.t.get(name, "checkout"))
}

func (c *ctx) expandBrain(s string) string { return strings.ReplaceAll(s, "{brain}", c.brain) }

// lanePath is lane_path: a path template with every token resolved, in
// project-spaces.sh's order.
func (c *ctx) lanePath(name, fieldName, task string) string {
	if !c.t.known(name) {
		return ""
	}
	s := c.t.get(name, fieldName)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "{checkout}", c.checkout(name))
	s = strings.ReplaceAll(s, "{work}", c.work)
	s = strings.ReplaceAll(s, "{lane}", name)
	s = strings.ReplaceAll(s, "{task}", task)
	return c.expandBrain(s)
}

// piRoster is the pi roster projects.json's `pi_roster` selects: go (the paid one) when the key is absent.
func (t *table) piRoster() piRoster { return piRosters[orDefaultStr(t.piRosterName, piRosterDefault)] }
