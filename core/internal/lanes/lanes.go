package lanes

// The lane table: brain/projects.json, validated in the same order as the
// former Bash loader so a table that does not load fails the same way. The jq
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

	"hwcore/internal/jsonval"
)

type Lane struct {
	Name string
	F    map[string]string // the _LC_<lane>__<field> values
}

type Table struct {
	File   string
	Names  []string // HW_LANES, in table order
	Lanes  map[string]*Lane
	AliasH map[string]string // hw alias -> lane
	AliasB map[string]string // brain alias -> lane (read by brainRun.laneAlias and brain_hc_restore)
	Work   string            // _LC_WORK_DEFAULT
	// T2: operator and retention (the _LC_OPERATOR_DEFAULT and _LC_RETENTION_* values, as the strings jq tostring prints)
	Operator                         string
	PiRosterName                     string // projects.json `pi_roster`, "" when the key is absent (= go)
	RetArtifact, RetBackup, RetBuild string
	Sources                          []VdMCPSource // `tool_sources`, in file order
	Survey                           []string      // HW_LANES_SURVEY: survey_order first, then the other lanes in table order
}

var (
	ReWord  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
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

func Has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sortedKeys(o *jsonval.Jval) []string {
	ks := make([]string, 0, len(o.Obj))
	for _, m := range o.Obj {
		ks = append(ks, m.K)
	}
	sort.Strings(ks)
	return ks
}

// OrDefault is jq's `a // b` for a value that may be absent.
func OrDefault(v *jsonval.Jval, def string) string {
	if v == nil || !v.Truthy() {
		return def
	}
	return v.Tostring()
}

// ExpandHome is `sub("^~(?=/|$)"; $home)`.
func ExpandHome(s, home string) string {
	if s == "~" || strings.HasPrefix(s, "~/") {
		return home + s[1:]
	}
	return s
}

func Field(o *jsonval.Jval, k string) *jsonval.Jval {
	if o == nil || o.Kind != jsonval.VObj {
		return nil
	}
	v, _ := o.Get(k)
	if v.Kind == jsonval.VNull {
		return nil
	}
	return v
}

func JoinStrs(v *jsonval.Jval, sep string) string {
	if v == nil || v.Kind != jsonval.VArr {
		return ""
	}
	parts := make([]string, len(v.Arr))
	for i, e := range v.Arr {
		parts[i] = e.Tostring()
	}
	return strings.Join(parts, sep)
}

func strList(v *jsonval.Jval) []string {
	if v == nil || v.Kind != jsonval.VArr {
		return nil
	}
	out := make([]string, len(v.Arr))
	for i, e := range v.Arr {
		out[i] = e.Tostring()
	}
	return out
}

// LoadTable returns the table, or the error text for stderr: the lines
// lane_config_load prints before bin/hw's own `die`.
func LoadTable(file, home string) (*Table, []string) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, []string{fmt.Sprintf("lane table: cannot read %s", file)}
	}
	bad := func(msg string) (*Table, []string) {
		return nil, []string{fmt.Sprintf("jq: error (at %s:%d): %s", file, strings.Count(string(data), "\n"), msg),
			fmt.Sprintf("lane table: %s is not a valid lane table (nothing was loaded)", file)}
	}
	vals, perr := jsonval.ParseStream(data)
	if perr != nil {
		return nil, []string{"jq: error: " + perr.Error() + " (while parsing '" + file + "')",
			fmt.Sprintf("lane table: %s is not a valid lane table (nothing was loaded)", file)}
	}
	if len(vals) == 0 {
		return nil, []string{fmt.Sprintf("lane table: %s is not a valid lane table (nothing was loaded)", file)}
	}
	root := vals[0]
	if root.Kind != jsonval.VObj {
		return bad("Cannot index " + KindName(root) + ` with "lanes"`)
	}
	lanesV := Field(root, "lanes")
	if lanesV == nil {
		return bad("no `lanes` object")
	}
	if lanesV.Kind != jsonval.VObj {
		return bad("Cannot iterate over " + KindName(lanesV))
	}
	var names []string
	for _, m := range lanesV.Obj {
		names = append(names, m.K)
	}
	if len(names) == 0 {
		return bad("`lanes` is empty")
	}
	var notWord []string
	for _, n := range names {
		if !ReWord.MatchString(n) {
			notWord = append(notWord, n)
		}
	}
	if len(notWord) > 0 {
		arr := &jsonval.Jval{Kind: jsonval.VArr}
		for _, n := range notWord {
			arr.Arr = append(arr.Arr, jsonval.Jstr(n))
		}
		return bad("a lane name is not a lowercase word: " + arr.ToJSON())
	}
	// unknown sub-fields, then unknown fields
	var badsub []string
	for _, m := range lanesV.Obj {
		if m.V.Kind != jsonval.VObj {
			continue
		}
		for _, f := range m.V.Obj {
			allowed, isSub := laneSub[f.K]
			if !isSub || f.V.Kind == jsonval.VNull {
				continue
			}
			if f.V.Kind == jsonval.VObj {
				for _, k := range sortedKeys(f.V) {
					if !Has(allowed, k) {
						badsub = append(badsub, m.K+"."+f.K+"."+k)
					}
				}
			} else {
				badsub = append(badsub, m.K+"."+f.K+" (not an object)")
			}
		}
	}
	if len(badsub) > 0 {
		return bad("unknown lane field(s): " + strings.Join(badsub, ", "))
	}
	var unknown []string
	for _, m := range lanesV.Obj {
		if m.V.Kind != jsonval.VObj {
			continue
		}
		for _, k := range sortedKeys(m.V) {
			if !Has(laneFields, k) {
				unknown = append(unknown, m.K+"."+k)
			}
		}
	}
	if len(unknown) > 0 {
		return bad("unknown lane field(s): " + strings.Join(unknown, ", "))
	}
	collect := func(key string, okf func(*jsonval.Jval) bool) []string {
		var out []string
		for _, m := range lanesV.Obj {
			if v := Field(m.V, key); v != nil && !okf(v) {
				out = append(out, m.K+"."+key)
			}
		}
		return out
	}
	inList := func(list ...string) func(*jsonval.Jval) bool {
		return func(v *jsonval.Jval) bool { return v.Kind == jsonval.VStr && Has(list, v.S) }
	}
	if badpi := collect("pi_profile", inList(PiPersonalProfile)); len(badpi) > 0 {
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
	badrd := collect("review_default", func(v *jsonval.Jval) bool {
		if v.Kind != jsonval.VArr {
			return false
		}
		for _, e := range v.Arr {
			if e.Kind != jsonval.VStr || !Has(ReviewDefaultItems, e.S) {
				return false
			}
		}
		return true
	})
	if len(badrd) > 0 {
		return bad("review_default is a list of " + strings.Join(ReviewDefaultItems, ", ") + " (judgment-day is a risk call made per brief, never a lane default): " + strings.Join(badrd, ", "))
	}
	badrm := collect("review_model", func(v *jsonval.Jval) bool {
		return v.Kind == jsonval.VStr && Has([]string{"haiku", "sonnet", "opus"}, v.S)
	})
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
	badui := collect("ui_paths", func(v *jsonval.Jval) bool {
		if v.Kind != jsonval.VArr {
			return false
		}
		for _, e := range v.Arr {
			if e.Kind != jsonval.VStr || e.S == "" || strings.Contains(e.S, ",") {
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
	badfloor := collect("model_floor", func(v *jsonval.Jval) bool {
		tier := Field(v, "tier")
		if tier == nil || tier.Kind != jsonval.VStr || !Has([]string{"haiku", "sonnet", "opus"}, tier.S) {
			return false
		}
		acc := Field(v, "accepts")
		if acc == nil {
			return true
		}
		if acc.Kind != jsonval.VArr {
			return false
		}
		for _, e := range acc.Arr {
			if e.Kind != jsonval.VStr {
				return false
			}
		}
		return true
	})
	badpins := collect("model_pins", func(v *jsonval.Jval) bool {
		if v.Kind != jsonval.VObj {
			return false
		}
		for _, m := range v.Obj {
			if !Has([]string{"haiku", "sonnet", "opus", "fable"}, m.K) || m.V.Kind != jsonval.VStr || !rePin.MatchString(m.V.S) {
				return false
			}
		}
		return true
	})
	sources, srcErr := ToolSources(root)
	if srcErr != "" {
		return bad(srcErr)
	}
	badmcp := collect("mcp", func(v *jsonval.Jval) bool {
		if v.Kind != jsonval.VObj {
			return false
		}
		for _, m := range v.Obj {
			if !slices.ContainsFunc(sources, func(t VdMCPSource) bool { return t.Name == m.K }) || m.V.Kind != jsonval.VStr || !Has([]string{"read", "send", "brainer"}, m.V.S) {
				return false
			}
		}
		return true
	})
	badsubm := collect("subagent_model", func(v *jsonval.Jval) bool { return v.Kind == jsonval.VStr && reSub.MatchString(v.S) })
	badpi := collect("pi_subagent_models", func(v *jsonval.Jval) bool {
		if v.Kind != jsonval.VObj {
			return false
		}
		for _, m := range v.Obj {
			if !ReWord.MatchString(m.K) || m.K == "default" || m.V.Kind != jsonval.VObj {
				return false
			}
			model := Field(m.V, "model")
			if model == nil || model.Kind != jsonval.VStr || !rePiID.MatchString(model.S) {
				return false
			}
			if model.S == "inherit" && Field(m.V, "thinking") != nil { // no model, no level to attach it to
				return false
			}
			for _, f := range m.V.Obj {
				if !Has([]string{"model", "thinking"}, f.K) {
					return false
				}
			}
			if th := Field(m.V, "thinking"); th != nil && (th.Kind != jsonval.VStr || !reThink.MatchString(th.S)) {
				return false
			}
		}
		return true
	})
	for _, m := range lanesV.Obj {
		if v := Field(m.V, "pi_profile"); v == nil || v.S != PiPersonalProfile {
			continue
		}
		if rows := Field(m.V, "pi_subagent_models"); rows != nil {
			for _, row := range rows.Obj {
				if v := Field(row.V, "model"); v == nil || !Has(PiPersonalModels, v.S) || v.S == PiPersonalAstra {
					return bad("pi_profile personal requires a profile model in " + m.K + ".pi_subagent_models." + row.K)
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
		if !Has([]string{"comment", "root", "work", "orgs", "operator", "metrics_direct", "survey_order", "retention", "pi_roster", "tool_sources", "lanes"}, k) {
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
	if r := Field(root, "retention"); r != nil {
		if r.Kind != jsonval.VObj {
			return bad(retErr)
		}
		for _, m := range r.Obj {
			if !Has([]string{"artifact_retention_days", "backup_retention_days", "build_output_days"}, m.K) {
				return bad(retErr)
			}
		}
		for _, k := range []string{"artifact_retention_days", "backup_retention_days", "build_output_days"} {
			v := Field(r, k)
			if v == nil {
				continue
			}
			if v.Kind != jsonval.VNum || !wholeNonNegative(v.S) {
				return bad(retErr)
			}
		}
	}
	if so := Field(root, "survey_order"); so != nil {
		if so.Kind != jsonval.VArr {
			return bad("Cannot iterate over " + KindName(so))
		}
		for _, e := range so.Arr {
			if !Has(names, e.Tostring()) {
				return bad("survey_order names a lane that `lanes` does not have")
			}
		}
	}
	type al struct{ kind, alias, lane string }
	var aliases []al
	for _, m := range lanesV.Obj {
		for _, kind := range []string{"hw", "brain"} {
			if v := Field(m.V, kind+"_aliases"); v != nil {
				if v.Kind != jsonval.VArr {
					return bad("Cannot iterate over " + KindName(v))
				}
				for _, e := range v.Arr {
					if e.Kind != jsonval.VStr || !ReWord.MatchString(e.S) {
						return bad("an alias is not a lowercase word")
					}
					aliases = append(aliases, al{kind, e.S, m.K})
				}
			}
		}
	}
	for _, a := range aliases {
		if Has(names, a.alias) {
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
	if w := Field(root, "work"); w != nil && w.Truthy() {
		workS = w.Tostring()
	} else if r := Field(root, "root"); r != nil {
		workS = r.Tostring() + "/work" // `root` is the one place the agents root is written (docs/layout.md)
	} else {
		return bad("no top-level `work`")
	}
	var survey []string
	if so := Field(root, "survey_order"); so != nil {
		for _, e := range so.Arr {
			survey = append(survey, e.Tostring())
		}
	}
	for _, n := range names {
		if !Has(survey, n) {
			survey = append(survey, n)
		}
	}
	t := &Table{File: file, Names: names, Survey: survey, Sources: sources, Lanes: map[string]*Lane{}, AliasH: map[string]string{}, AliasB: map[string]string{}, Work: ExpandHome(workS, home)}
	for _, a := range aliases {
		if a.kind == "hw" {
			t.AliasH[a.alias] = a.lane
		} else {
			t.AliasB[a.alias] = a.lane
		}
	}
	t.Operator = OrDefault(Field(root, "operator"), "the operator")
	if v := Field(root, "pi_roster"); v != nil {
		if v.Kind != jsonval.VStr || !Has([]string{"go", "free"}, v.S) {
			return bad("pi_roster is go (the paid opencode-go roster) or free (the free models)")
		}
		t.PiRosterName = v.S
	}
	t.RetArtifact, t.RetBackup, t.RetBuild = "14", "60", "7"
	if r := Field(root, "retention"); r != nil {
		t.RetArtifact = OrDefault(Field(r, "artifact_retention_days"), "14")
		t.RetBackup = OrDefault(Field(r, "backup_retention_days"), "60")
		t.RetBuild = OrDefault(Field(r, "build_output_days"), "7")
	}
	for _, m := range lanesV.Obj {
		v := m.V
		if cv := OrDefault(Field(v, "checkout_var"), ""); !reIdent.MatchString(cv) {
			return bad("checkout_var of " + m.K + " is not an identifier")
		}
		if Field(v, "space") == nil {
			return bad("lane " + m.K + " has no space label")
		}
		if p := Field(v, "ports"); p != nil && p.Kind == jsonval.VObj {
			for _, pm := range p.Obj {
				if !rePort.MatchString(pm.K) || pm.V.Kind != jsonval.VNum {
					return bad("a port of " + m.K + " is not name: number")
				}
			}
		}
		l := &Lane{Name: m.K, F: map[string]string{}}
		if p := Field(v, "ports"); p != nil && p.Kind == jsonval.VObj { // lane_get <lane> port_<name>
			for _, pm := range p.Obj {
				l.F["port_"+pm.K] = OrDefault(pm.V, "")
			}
		}
		str := func(k, def string) string { return OrDefault(Field(v, k), def) }
		sub := func(o, k string) *jsonval.Jval { return Field(Field(v, o), k) }
		l.F["vendor"] = str("vendor", "claude")
		l.F["model"] = str("model", "")
		l.F["account"] = str("account", "default")
		l.F["checkout"] = ExpandHome(str("checkout", ""), home)
		l.F["checkout_var"] = str("checkout_var", "")
		l.F["engram"] = str("engram", "brain")
		l.F["org"] = str("org", "")
		l.F["pi_profile"] = str("pi_profile", "")
		l.F["turn_close"] = str("turn_close", "")
		l.F["review_default"] = JoinStrs(Field(v, "review_default"), ",")
		l.F["review_post"] = str("review_post", "none")
		l.F["review_qa"] = str("review_qa", "")
		l.F["review_model"] = str("review_model", "")
		l.F["review_seed"] = str("review_seed", "")
		l.F["ui_paths"] = JoinStrs(Field(v, "ui_paths"), ",")
		if m := Field(v, "mcp"); m != nil { // the sources the lane names, what brainerHiddenPlugins keeps
			l.F["mcp"] = strings.Join(sortedKeys(m), ",")
		}
		if p := Field(v, "product_repo"); p != nil && p.Kind == jsonval.VBool && p.B {
			l.F["product_repo"] = "1"
		}
		if p := Field(v, "self"); p != nil && p.Kind == jsonval.VBool && p.B {
			l.F["self"] = "1"
		}
		l.F["worktree_root"] = ExpandHome(str("worktree_root", ""), home)
		l.F["base"] = str("base", "")
		l.F["branch"] = str("branch", "task/{task}")
		l.F["worktree"] = ExpandHome(str("worktree", ""), home)
		l.F["hint_aliases"] = JoinStrs(Field(v, "hint_aliases"), "|")
		if p := sub("db", "provisioned"); p != nil && p.Kind == jsonval.VBool && p.B {
			l.F["db_provisioned"] = "1"
		}
		l.F["space"] = str("space", "")
		l.F["repoless"] = ""
		if p := Field(v, "repoless"); p != nil && p.Kind == jsonval.VBool && p.B {
			l.F["repoless"] = "1"
		}
		l.F["base_ref_prefix"] = str("base_ref_prefix", "origin/")
		l.F["sweep"] = "1"
		if p := Field(v, "sweep"); p != nil && p.Kind == jsonval.VBool && !p.B {
			l.F["sweep"] = "0"
		}
		l.F["reap_copies"] = JoinStrs(sub("reap", "copies"), "\n")
		l.F["reap_copies_from"] = OrDefault(sub("reap", "copies_from"), "")
		l.F["reap_max_worktrees"] = OrDefault(sub("reap", "max_worktrees"), "") // what `hw status` measures a lane against (_hygiene_quiet)
		l.F["reap_max_disk_pct"] = OrDefault(sub("reap", "max_disk_pct"), "")
		l.F["reap_max_build_gb"] = OrDefault(sub("reap", "max_build_gb"), "")
		l.F["devserver"] = OrDefault(sub("devserver", "start"), "")
		l.F["devserver_line"] = OrDefault(sub("devserver", "line"), "")
		t.Lanes[m.K] = l
	}
	return t, nil
}

// ToolSources reads the top-level `tool_sources` (name -> {plugin, server, outward}), or returns the jq error text. Absent, no
// source exists and a lane naming one is refused. File order is kept: it is the order of the settings JSON's lists.
func ToolSources(root *jsonval.Jval) ([]VdMCPSource, string) {
	v := Field(root, "tool_sources")
	if v == nil {
		return nil, ""
	}
	const shape = "tool_sources maps a source name (a lowercase word) to {plugin, server, outward}: two strings and a list of tool names"
	if v.Kind != jsonval.VObj {
		return nil, shape
	}
	var out []VdMCPSource
	for _, m := range v.Obj {
		if !validToolSource(m.K, m.V) {
			return nil, shape + ": " + m.K
		}
		out = append(out, VdMCPSource{m.K, OrDefault(Field(m.V, "plugin"), ""), OrDefault(Field(m.V, "server"), ""), strList(Field(m.V, "outward"))})
	}
	return out, ""
}

// validToolSource is one `tool_sources` entry: a lowercase name, and only plugin and server (strings) and outward (strings).
func validToolSource(name string, v *jsonval.Jval) bool {
	if !ReWord.MatchString(name) || v.Kind != jsonval.VObj {
		return false
	}
	for _, f := range v.Obj {
		switch f.K {
		case "plugin", "server":
			if f.V.Kind != jsonval.VStr {
				return false
			}
		case "outward":
			if f.V.Kind != jsonval.VArr || slices.ContainsFunc(f.V.Arr, func(e *jsonval.Jval) bool { return e.Kind != jsonval.VStr }) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// orgProblems checks `root`, `orgs` and each lane's `org`, in the original loader's order, and returns the jq error
// text or "". Absent `orgs`, no lane may name an org (a test table declares neither); present, a lane's org is one of
// its keys, and a product_repo lane's checkout must sit under its org's directory: that is the guard that keeps a
// lane of one organisation from landing inside another's folder (docs/layout.md). That EVERY lane of the real table
// names its org is held by TestRealProjectsJSONNamesEveryLanesOrg, not here: fixtures add org-less lanes to it.
func orgProblems(root, lanesV *jsonval.Jval, home string) string {
	if r := Field(root, "root"); r != nil && (r.Kind != jsonval.VStr || r.S == "") {
		return "root is the agents root, a path string"
	}
	orgs := Field(root, "orgs")
	if orgs != nil {
		ok := orgs.Kind == jsonval.VObj && len(orgs.Obj) > 0
		for _, m := range orgs.Obj {
			if !ReWord.MatchString(m.K) || m.V.Kind != jsonval.VStr || m.V.S == "" {
				ok = false
			}
		}
		if !ok {
			return "orgs maps an organisation (a lowercase word) to the directory its product checkouts live under"
		}
	}
	var badorg []string
	for _, m := range lanesV.Obj {
		o := Field(m.V, "org")
		switch {
		case orgs == nil:
			if o != nil {
				badorg = append(badorg, m.K+".org (no top-level orgs)")
			}
		case o == nil: // a lane may leave it out here; the real table names every lane's org (TestRealProjectsJSONNamesEveryLanesOrg)
		case o.Kind == jsonval.VStr && Field(orgs, o.S) != nil:
		default:
			badorg = append(badorg, m.K+".org")
		}
	}
	if len(badorg) > 0 {
		return "org is one of the keys of the top-level orgs: " + strings.Join(badorg, ", ")
	}
	if orgs == nil {
		return ""
	}
	var badhome []string
	for _, m := range lanesV.Obj {
		if p := Field(m.V, "product_repo"); p == nil || p.Kind != jsonval.VBool || !p.B || Field(m.V, "org") == nil {
			continue
		}
		org := Field(m.V, "org").S
		h := ExpandHome(Field(orgs, org).S, home)
		c := ExpandHome(OrDefault(Field(m.V, "checkout"), ""), home)
		if !strings.HasPrefix(c, h+"/") {
			badhome = append(badhome, m.K+" ("+org+": "+c+" is not under "+h+")")
		}
	}
	if len(badhome) > 0 {
		return "a product checkout lives outside the directory of its org: " + strings.Join(badhome, ", ")
	}
	return ""
}

func Readable(p string) bool {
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

func KindName(v *jsonval.Jval) string {
	switch v.Kind {
	case jsonval.VNull:
		return "null"
	case jsonval.VBool:
		return "boolean"
	case jsonval.VNum:
		return "number"
	case jsonval.VStr:
		return "string"
	case jsonval.VArr:
		return "array"
	}
	return "object"
}

// ── lane lookups ──────────────────────────────

func (t *Table) Known(name string) bool {
	if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return false
	}
	_, ok := t.Lanes[name]
	return ok
}

// Get is lane_get: the raw value, or "" for an unknown lane or field.
func (t *Table) Get(name, fieldName string) string {
	if !t.Known(name) {
		return ""
	}
	return t.Lanes[name].F[fieldName]
}

// SelfLane is the lane that develops foreman itself: the first one whose `self` is true, else "setup" (the name every
// install had before the field existed).
func (t *Table) SelfLane() string {
	if t != nil {
		for _, n := range t.Names {
			if t.Get(n, "self") == "1" {
				return n
			}
		}
	}
	return "setup"
}

// BaseOrMain is the lane's base branch: `base` when the table names one, else main.
func (t *Table) BaseOrMain(name string) string {
	if b := t.Get(name, "base"); b != "" {
		return b
	}
	return "main"
}

// CanonProject is _canon_project: an hw alias names its lane.
func (t *Table) CanonProject(a string) string {
	if a == "" || strings.Trim(a, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return a
	}
	if l, ok := t.AliasH[a]; ok && l != "" {
		return l // # MUTATION-ANCHOR: 816-G14
	}
	return a
}

func (t *Table) NamesBar() string { return strings.Join(t.Names, " | ") }

type Ctx struct {
	T      *Table
	Brain  string
	Work   string
	Home   string
	Getenv func(string) string
}

// Checkout is lane_checkout: the lane's checkout_var when it names one (so an
// override is honoured), else the table's, with {brain} resolved.
func (c *Ctx) Checkout(name string) string {
	if !c.T.Known(name) {
		return ""
	}
	if v := c.T.Get(name, "checkout_var"); v != "" {
		if e := c.Getenv(v); e != "" {
			return e
		}
		return c.expandBrain(c.T.Get(name, "checkout"))
	}
	return c.expandBrain(c.T.Get(name, "checkout"))
}

func (c *Ctx) expandBrain(s string) string { return strings.ReplaceAll(s, "{brain}", c.Brain) }

// LanePath is lane_path: a path template with every token resolved, in
// the original loader's order.
func (c *Ctx) LanePath(name, fieldName, task string) string {
	if !c.T.Known(name) {
		return ""
	}
	s := c.T.Get(name, fieldName)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "{checkout}", c.Checkout(name))
	s = strings.ReplaceAll(s, "{work}", c.Work)
	s = strings.ReplaceAll(s, "{lane}", name)
	s = strings.ReplaceAll(s, "{task}", task)
	return c.expandBrain(s)
}

// VdMCPSource is one entry of projects.json `tool_sources`: a plugin and/or an MCP server a lane can name, with the tools of it
// that reach a person (a message, a call). The one table both an executor's and a brainer's `--settings` read.
type VdMCPSource struct {
	Name, Plugin, Server string
	Outward              []string
}

// reviewerOnlyItem is the list item that names one piece of a plugin, not a plugin: pstack's comment-sicko agent. A reviewer
// runs it (reviewerPieces) and it loads pstack (reviewPluginsOfList); it is in no plugin's review skills (reviewSkillsOfPlugin),
// so a build's own close never runs it.
const ReviewerOnlyItem = "comment-sicko"

// reviewDefaultItems is what a lane's `review_default` may name: a plugin with a review skill, or comment-sicko. Judgment Day is
// a risk call the brainer makes per brief, so a lane cannot default to it.
var ReviewDefaultItems = []string{"thermo", "tests", "ponytail", "pstack", ReviewerOnlyItem}

// A lane opts in via pi_profile (PersonalPiExecutors says when that is its default), not via the global roster.
const (
	PiRosterDefault   = "go"
	PiPersonalProfile = "personal"
	PiPersonalLuna    = "openai/gpt-6-luna"
	PiPersonalTerra   = "openai/gpt-6.1-terra"
	PiPersonalSol     = "openai/gpt-6.2-sol"
	PiPersonalAstra   = "openai/gpt-6.3-astra" // design/audit executors only; never a lane row (lanes.go)
)

// The native subagent scope stays OpenAI-only; Flash is an executor opt-in.
var PiPersonalModels = []string{PiPersonalLuna, PiPersonalTerra, PiPersonalSol, PiPersonalAstra}
