package main

// Train T5, area B: the vendor, the model, the account and the guards of `hw <lane> <task> --dry-run`.
// bin/hw: _apply_model_default, _check_model_floor, _model_pin_for, _model_suggested, _model_suggestion_note,
// _model_why_short; and the model-tier and project-default helpers.

import (
	"os"
	"strings"

	"hwcore/internal/jsonval"
	lanetab "hwcore/internal/lanes"
)

// vdState is what area B keeps for itself (anything another area reads is a field of dsp).
type vdState struct {
	vdTable      *jsonval.Jval // projects.json as jq reads it, loaded on first use
	vdTableTried bool
}

// vdLaneObj is the lane's object in the lane table file, nil when it cannot be read.
func (d *dsp) vdLaneObj(proj string) *jsonval.Jval {
	if !d.vdTableTried {
		d.vdTableTried = true
		if data, err := os.ReadFile(d.c.T.File); err == nil {
			if vals, perr := jsonval.ParseStream(data); perr == nil && len(vals) > 0 {
				d.vdTable = vals[0]
			}
		}
	}
	lanes := lanetab.Field(d.vdTable, "lanes")
	if lanes == nil || lanes.Kind != jsonval.VObj {
		return nil
	}
	for _, m := range lanes.Obj {
		if m.K == proj {
			return m.V
		}
	}
	return nil
}

// vdLane is lane_get for the fields the Go lane table does not load (lane_config_load's emit lines).
func (d *dsp) vdLane(proj, name string) string {
	if !d.c.T.Known(proj) {
		return ""
	}
	switch name {
	case "vendor", "model", "account", "engram":
		return d.c.T.Get(proj, name)
	}
	v := d.vdLaneObj(proj)
	switch name {
	case "model_floor":
		return lanetab.OrDefault(lanetab.Field(lanetab.Field(v, "model_floor"), "tier"), "") // # MUTATION-ANCHOR: 844-B01
	case "model_floor_accepts":
		return lanetab.JoinStrs(lanetab.Field(lanetab.Field(v, "model_floor"), "accepts"), " ") // # MUTATION-ANCHOR: 844-B02
	case "model_pins":
		pins := lanetab.Field(v, "model_pins")
		if pins == nil || pins.Kind != jsonval.VObj {
			return ""
		}
		parts := make([]string, len(pins.Obj))
		for i, m := range pins.Obj {
			parts[i] = m.K + "=" + m.V.Tostring() // # MUTATION-ANCHOR: 844-B03
		}
		return strings.Join(parts, " ")
	case "brain_guard":
		if bg := lanetab.Field(v, "brain_guard"); bg != nil && bg.Kind == jsonval.VBool && !bg.B { // # MUTATION-ANCHOR: 844-B04
			return "0"
		}
		return "1"
	case "artifacts":
		return lanetab.OrDefault(lanetab.Field(v, "artifacts"), "deny") // # MUTATION-ANCHOR: 844-B06
	}
	return ""
}

// vdIFSFields is `for x in $var`: split on space, tab and newline.
func vdIFSFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
}

// modelIsBuildOnly is model_is_build_only.
func modelIsBuildOnly(model string) bool {
	return model == "openai/gpt-5.6-sol" || strings.HasPrefix(model, "openai/gpt-5.6-sol-")
}

// modelTier is model_tier: the claude ladder on the last path segment, "" for what it cannot rank.
func modelTier(model string) string {
	seg := model[strings.LastIndex(model, "/")+1:]
	switch {
	case strings.Contains(seg, "haiku"): // # MUTATION-ANCHOR: 844-B07
		return "1"
	case strings.Contains(seg, "sonnet"): // # MUTATION-ANCHOR: 844-B08
		return "2"
	case strings.Contains(seg, "opus"), strings.Contains(seg, "fable"): // # MUTATION-ANCHOR: 844-B09
		return "3" // fable is the top tier beside opus: a consultant's note must read its decision, not stay mute
	}
	return ""
}

func (d *dsp) modelIsBuildOnly(model string) bool { return modelIsBuildOnly(model) }
func (d *dsp) modelTier(model string) string      { return modelTier(model) }

// projectModelFloor is project_model_floor.
func (d *dsp) projectModelFloor(proj string) string { return d.vdLane(proj, "model_floor") }

// projectArtifacts is project_artifacts.
func (d *dsp) projectArtifacts(proj string) string {
	return orDefaultStr(d.vdLane(proj, "artifacts"), "deny")
}

// modelPinFor is _model_pin_for for this dispatch's lane: the id the lane pins for an alias, or "".
func (d *dsp) modelPinFor(model string) string {
	switch model {
	case "fable", "opus", "sonnet", "haiku": // # MUTATION-ANCHOR: 844-B10
	default:
		return ""
	}
	for _, pair := range vdIFSFields(d.vdLane(d.proj, "model_pins")) {
		if k, v, _ := strings.Cut(pair, "="); k == model { // # MUTATION-ANCHOR: 844-B11
			return v
		}
	}
	return ""
}

// modelSuggested is _model_suggested.
func (d *dsp) modelSuggested() string {
	floor := d.projectModelFloor(d.proj)
	if d.modelWhy != "" || floor == "opus" { // # MUTATION-ANCHOR: 844-B12
		return "opus"
	}
	return "sonnet"
}

// vdUTF8 is whether `cut -c` counts characters: the locale the dispatch runs in (LC_ALL, else LC_CTYPE, else LANG) names UTF-8.
func (d *dsp) vdUTF8() bool {
	loc := d.env("LC_ALL")
	if loc == "" {
		loc = d.env("LC_CTYPE")
	}
	if loc == "" {
		loc = d.env("LANG")
	}
	loc = strings.ToLower(loc)
	return strings.Contains(loc, "utf-8") || strings.Contains(loc, "utf8")
}

// modelWhyShort is _model_why_short: tr '\n' ' ' | cut -c1-72 (bytes outside a UTF-8 locale).
func (d *dsp) modelWhyShort() string {
	s := strings.ReplaceAll(d.modelWhy, "\n", " ")
	if d.vdUTF8() {
		if r := []rune(s); len(r) > 72 { // # MUTATION-ANCHOR: 844-B13
			s = string(r[:72])
		}
	} else if len(s) > 72 {
		s = s[:72]
	}
	return s
}

// modelSuggestionNote is _model_suggestion_note: the manifest's annotation of the model field.
func (d *dsp) modelSuggestionNote() string {
	suggested := d.modelSuggested()
	if d.model == "" {
		return ""
	}
	if strings.HasPrefix(d.modelSrc, "default;") { // # MUTATION-ANCHOR: 844-B14
		return ""
	}
	chosen := d.modelTier(d.model)
	if chosen == "" {
		return ""
	}
	suggestedTier := d.modelTier(suggested)
	if chosen <= suggestedTier { // both are one digit // # MUTATION-ANCHOR: 844-B15
		if d.modelWhy == "" { // # MUTATION-ANCHOR: 844-B16
			return ""
		}
		return " / " + suggested + " suggested — open decision (" + d.modelWhySrc + "): " + d.modelWhyShort()
	}
	kindPart := ""
	switch d.taskKindSrc {
	case "declared":
		kindPart = "kind: " + d.taskKind + ", "
	case "inferred":
		kindPart = "kind: " + d.taskKind + " (inferred from the task name), "
	}
	return " / " + suggested + " suggested — " + kindPart + "no open decision declared"
}

// vdBriefKind is _brief_kind_for_close: the kind the check recorded, else the brief's own `kind:` line.
func (d *dsp) vdBriefKind() string {
	if d.taskKind != "" {
		return d.taskKind
	}
	if !isFile(d.brief) {
		return ""
	}
	data, err := os.ReadFile(d.brief)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" { // the file's last newline ends a record, it does not start one
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		if i == 0 {
			if l != "---" { // # MUTATION-ANCHOR: 844-B17
				return ""
			}
			continue
		}
		if l == "---" {
			return ""
		}
		low := strings.ToLower(l) // # MUTATION-ANCHOR: 844-B18
		t := strings.TrimLeft(low, " \t\n\v\f\r")
		if !strings.HasPrefix(t, "kind") {
			continue
		}
		t = strings.TrimLeft(t[len("kind"):], " \t\n\v\f\r")
		if !strings.HasPrefix(t, ":") {
			continue
		}
		// sub(/^[^:]*:[[:space:]]*/, ""); sub(/[[:space:]]*#.*$/, ""); gsub(/["'[:space:]]/, "")
		v := low[strings.Index(low, ":")+1:]
		v = strings.TrimLeft(v, " \t\n\v\f\r")
		if h := strings.Index(v, "#"); h >= 0 {
			v = strings.TrimRight(v[:h], " \t\n\v\f\r")
		}
		return strings.Map(func(r rune) rune {
			switch r {
			case '"', '\'', ' ', '\t', '\n', '\v', '\f', '\r':
				return -1
			}
			return r
		}, v)
	}
	return ""
}

// applyModelDefault is _apply_model_default: for a claude executor with no model, the brief's own `model:` first, else
// sonnet, opus for kind design (the consultant, kind design + asked investigate, included). hw never picks fable: it runs
// only when --model fable is typed or the brief declares it.
func (d *dsp) applyModelDefault() {
	if d.model == "" && d.agent == "pi" && d.reusePane == "" { // t6_pi.go: pi's roster decides, by kind
		d.piApplyModelDefault()
		return
	}
	if !(d.model == "" && d.agent == "claude" && d.reusePane == "") {
		return
	}
	// the brief's declared model is the one launched (the floor still checks it, checkModelFloor); a level written inside
	// the id is left for the brief door to refuse, in its own words
	if m := briefFmValue("model", d.brief); m != "" && modelEffortSuffixRefusal(m, "") == "" {
		d.model, d.modelSrc = m, "brief"
		if d.briefIsConsultant() {
			d.consultantEffort()
		}
		return
	}
	if d.projectModelFloor(d.proj) != "" { // # MUTATION-ANCHOR: 844-B20
		return
	}
	if d.vdLane(d.proj, "model") != "" { // # MUTATION-ANCHOR: 844-B21
		return
	}
	kind := d.vdBriefKind()
	switch kind {
	case "design":
		if d.briefIsConsultant() { // the consultant: opus like any design, at effort low
			d.model, d.modelSrc = "opus", "default; consultant (kind design, asked investigate)"
			d.consultantEffort()
			return
		}
		d.model, d.modelSrc = "opus", "default; kind design" // # MUTATION-ANCHOR: 844-B22
	default:
		d.model, d.modelSrc = "sonnet", "default; kind "+orDefaultStr(kind, "none") // # MUTATION-ANCHOR: 844-B23
	}
}

// checkModelFloor is _check_model_floor.
func (d *dsp) checkModelFloor() {
	floor := d.projectModelFloor(d.proj)
	if floor == "" {
		return
	}
	accepts := d.vdLane(d.proj, "model_floor_accepts")
	floorTier := d.modelTier(floor)
	if d.model == "" {
		if d.agent == "claude" && d.reusePane == "" {
			d.model, d.modelSrc = floor, "floor of "+d.proj
			d.modelFloorLine = floor + " — met (pinned: no model was named, and claude's inherited default is unmeasured)"
		} else {
			d.modelFloorLine = floor + " — UNESTABLISHED: " + d.agent + "'s inherited default is not a model hw can rank"
			d.Warn("model floor: " + d.proj + " requires at least " + floor + ", and this " + d.agent + " dispatch names no model, so what it runs was not checked")
		}
		return
	}
	tier := d.modelTier(d.model)
	if tier != "" { // # MUTATION-ANCHOR: 844-B26
		if tier >= floorTier { // # MUTATION-ANCHOR: 844-B27
			d.modelFloorLine = floor + " — met"
			return
		}
		if d.belowFloorWhy == "" { // # MUTATION-ANCHOR: 844-B28
			d.Die(d.model + " is below " + d.proj + "'s model floor (" + floor + "), declared in projects.json. NOTHING was built. The floor is the lane's own decision (setup/decisions.md). Launch with --model " + floor + ", or, if this dispatch really must run lower, say why with --below-floor-why \"<reason>\" — it is written to the manifest and the receipt.")
		}
		if strings.Contains(d.belowFloorWhy, "\n") {
			d.Die("--below-floor-why must be one line so the manifest and the receipt stay parseable")
		}
		d.modelFloorLine = floor + " — BELOW, by --below-floor-why: " + d.belowFloorWhy
		d.Warn("model floor: " + d.model + " is below " + d.proj + "'s floor (" + floor + "); launching on the stated reason: " + d.belowFloorWhy) // # MUTATION-ANCHOR: 844-B29
		return
	}
	for _, m := range vdIFSFields(accepts) {
		if m == d.model { // # MUTATION-ANCHOR: 844-B30
			d.modelFloorLine = floor + " — met (" + d.model + " is accepted by " + d.proj + "'s own decisions)"
			return
		}
	}
	d.modelFloorLine = floor + " — UNESTABLISHED: " + d.model + " is not on the Claude ladder and " + d.proj + "'s floor does not list it"
	d.Warn("model floor: " + d.proj + " requires at least " + floor + ", and whether " + d.model + " meets it is UNESTABLISHED — it is not a Claude tier and projects.json does not accept it") // # MUTATION-ANCHOR: 844-B31
}

// effortFromBrief takes the brief's `effort:` as the level when --effort was not given (brief eff-dispatch-quick-fixes, 2026-11-29): a
// brief that declares a level and a dispatch that asks for none used to be refused, a contradiction the brainer cleared by
// retyping the brief's own word. A --effort that differs still reaches checkBriefContract's refusal, and a level the vendor
// cannot take is left for that same door. A reused pane keeps the level of ITS launch, so nothing is taken there.
func (d *dsp) effortFromBrief() {
	if d.effort != "" || d.reusePane != "" {
		return
	}
	if lvl := briefFmValue("effort", d.brief); lvl != "" && effortRefusal(d.agent, lvl) == "" {
		d.effort, d.effortSrc = lvl, "brief"
	}
}

// baseFromBrief takes the brief's `base:` as the base when --base was not typed (brief dispatch-flags-from-brief, 2026-12-03): a
// brief that declares a base and a dispatch that passes none resolved the lane's own and was refused, a contradiction the
// brainer cleared by retyping the brief's own word (10 of 14 days' refusals, the last 12-03). A --base that differs still
// reaches checkBriefContract's refusal (2026-08-24). A repo-less lane keeps its own refusal there: it has no base to take.
func (d *dsp) baseFromBrief() {
	if d.baseOverride != "" || d.laneBase() == "" {
		return
	}
	if b := d.briefDecl("base"); b != "" { // the reader the comparison below uses, so what is taken is what is compared
		d.baseOverride, d.baseSrc = b, "brief"
	}
}

// consultantEffort is the consultant's reasoning level: low unless --effort or the brief's `effort:` raises it. A level the
// vendor cannot take is left for the brief door to refuse (checkBriefContract), in the same words.
func (d *dsp) consultantEffort() {
	if d.effort != "" {
		return
	}
	d.effort, d.effortSrc = "low", "consultant"
	if lvl := briefFmValue("effort", d.brief); lvl != "" && effortRefusal(d.agent, lvl) == "" {
		d.effort, d.effortSrc = lvl, "consultant, raised by the brief's effort:"
	}
}
