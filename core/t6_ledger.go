package main

// hw ledger — the port of cmd_ledger and its Python reader (lib/hw/ledger.sh), plus _picker_rows.
//
// The rest of lib/hw/ledger.sh is ALREADY in Go and is reused, not copied: _ledger_dispatch and
// _ledger_commit_brief (t5l_receipt.go: ledgerDispatch / ledgerCommitBrief), _ledger_next (t4_next_run.go:
// nextLedger), _briefless_gate / _nearest / _archive_hint (t5_brief.go). What `hw ledger` needs and Go lacked
// is the reader: for each brief, never-dispatched, in-progress or done, from the ledger plus the run's done
// marker, with the done marker written back the first time it is seen.
//
// The reader is Python in the bash, so what it does with a JSON line, a number, a path or a missing key is
// what this does (json.loads, json.dumps with compact separators, os.path.*, glob, str.splitlines).

import (
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hwcore/internal/jsonval"
)

// ledgerNow is time.time(); the tests move it.
var ledgerNow = time.Now

func (a *app) cmdLedger() int {
	lane, task, state := "", "", ""
	args := a.args
	for len(args) > 0 {
		switch args[0] {
		case "--task", "--state":
			if len(args) < 2 { // _need_val
				a.Die(args[0] + " needs a value")
			}
			switch args[0] {
			case "--task":
				task = args[1]
			default:
				state = args[1]
			}
			args = args[2:]
		case "--json": // the one output; the flag stays for the callers that pass it
			args = args[1:]
		default:
			if strings.HasPrefix(args[0], "-") {
				a.Die("unknown option: " + args[0] + " (usage: hw _ledger [<lane>] [--task <t>] [--state <s>] [--json])")
			}
			if lane != "" {
				a.Die("hw _ledger takes one lane (got: " + lane + ", " + args[0] + ")")
			}
			lane = a.c.T.CanonProject(args[0])
			args = args[1:]
		}
	}
	switch state {
	case "", "never-dispatched", "in-progress", "done":
	default:
		a.Die("--state must be never-dispatched, in-progress or done (got: " + state + ")")
	}
	lanes := a.c.T.Names
	if lane != "" {
		lanes = []string{lane}
	}
	ldir := a.nextEnvOr("HW_LEDGER_DIR", nextOr(a.c.Work, a.c.Home+"/work")+"/.hw-ledger")
	for _, r := range ledgerCollect(jsonval.PyRealpath(a.c.Brain), ldir, lanes, task, state) {
		a.Printf("%s\n", r.json())
	}
	return 0
}

// ── the ledger's lines, as json.loads reads them ─────────────────────────────

// ledgerRecs is load(): the dispatch lines and the done events of one lane, in file order. ok is false where
// the file cannot be opened (Python returns path None, so nothing is written back).
func ledgerRecs(path string) (rows []*jsonval.Jval, seen map[string]*jsonval.Jval, ok bool) {
	seen = map[string]*jsonval.Jval{}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, seen, false
	}
	text := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n") // universal newlines
	for _, ln := range strings.Split(text, "\n") {
		r, good := ledgerLoads(ln)
		if !good || r.Kind != jsonval.VObj { // a line that is not an object crashes the Python; it is skipped here
			continue
		}
		if ev := ledgerGet(r, "event"); ev.Kind == jsonval.VStr && ev.S == "done" {
			da := ledgerGet(r, "done_at")
			if !ledgerTruthy(da) {
				da = ledgerGet(r, "ts")
			}
			seen[ledgerRunSeqKey(r)] = da
		} else if ledgerHas(r, "task") {
			rows = append(rows, r)
		}
	}
	return rows, seen, true
}

func ledgerHas(o *jsonval.Jval, k string) bool {
	for _, m := range o.Obj {
		if m.K == k {
			return true
		}
	}
	return false
}

// ledgerGet is r.get(k): None where the key is missing.
func ledgerGet(o *jsonval.Jval, k string) *jsonval.Jval {
	for _, m := range o.Obj {
		if m.K == k {
			return m.V
		}
	}
	return jsonval.Jnull
}

func ledgerSeq(o *jsonval.Jval) *jsonval.Jval { // r.get("seq", 1)
	if ledgerHas(o, "seq") {
		return ledgerGet(o, "seq")
	}
	return &jsonval.Jval{Kind: jsonval.VNum, S: "1"}
}

func ledgerRunSeqKey(o *jsonval.Jval) string {
	return ledgerKey(ledgerGet(o, "run")) + "|" + ledgerKey(ledgerSeq(o))
}

// ledgerKey makes a value usable as a dict key: equal Python values give equal keys (1 == 1.0 == True).
func ledgerKey(v *jsonval.Jval) string {
	switch v.Kind {
	case jsonval.VNull:
		return "z"
	case jsonval.VBool:
		if v.B {
			return "n1"
		}
		return "n0"
	case jsonval.VNum:
		if f, err := strconv.ParseFloat(v.S, 64); err == nil || math.IsInf(f, 0) {
			return "n" + strconv.FormatFloat(f, 'g', -1, 64)
		}
		return "n" + v.S // NaN, Infinity
	case jsonval.VStr:
		return "s" + v.S
	}
	return "j" + ledgerDump(v)
}

// ledgerTruthy is Python's truthiness of a JSON value.
func ledgerTruthy(v *jsonval.Jval) bool {
	switch v.Kind {
	case jsonval.VNull:
		return false
	case jsonval.VBool:
		return v.B
	case jsonval.VNum:
		f, err := strconv.ParseFloat(v.S, 64)
		return err != nil || f != 0
	case jsonval.VStr:
		return v.S != ""
	case jsonval.VArr:
		return len(v.Arr) > 0
	}
	return len(v.Obj) > 0
}

// ledgerPyStr is str(v) for what a "%s" prints.
func ledgerPyStr(v *jsonval.Jval) string {
	switch v.Kind {
	case jsonval.VNull:
		return "None"
	case jsonval.VBool:
		if v.B {
			return "True"
		}
		return "False"
	case jsonval.VNum:
		if !strings.ContainsAny(v.S, ".eE") {
			if strings.Trim(v.S, "-0") == "" {
				return "0"
			}
			return v.S
		}
		f, _ := strconv.ParseFloat(v.S, 64)
		return jsonval.PyFloatRepr(f)
	case jsonval.VStr:
		return v.S
	}
	var sb strings.Builder
	spPyJSON(&sb, v)
	return sb.String()
}

// ledgerDump is json.dumps(v, separators=(",", ":")): ensure_ascii, compact.
func ledgerDump(v *jsonval.Jval) string {
	var sb strings.Builder
	ledgerDumpTo(&sb, v)
	return sb.String()
}

func ledgerDumpTo(sb *strings.Builder, v *jsonval.Jval) {
	switch v.Kind {
	case jsonval.VArr:
		sb.WriteByte('[')
		for i, e := range v.Arr {
			if i > 0 {
				sb.WriteByte(',')
			}
			ledgerDumpTo(sb, e)
		}
		sb.WriteByte(']')
	case jsonval.VObj:
		sb.WriteByte('{')
		for i, m := range v.Obj {
			if i > 0 {
				sb.WriteByte(',')
			}
			spPyString(sb, m.K)
			sb.WriteByte(':')
			ledgerDumpTo(sb, m.V)
		}
		sb.WriteByte('}')
	case jsonval.VNum:
		switch v.S {
		case "NaN":
			sb.WriteString("NaN")
		case "Infinity", "-Infinity":
			sb.WriteString(v.S)
		default:
			sb.WriteString(spPyNumber(v.S))
		}
	default:
		spPyJSON(sb, v)
	}
}

// ledgerLoads is json.loads(s): false where Python raises ValueError. Like Python it takes NaN, Infinity and
// -Infinity, refuses control characters inside a string and anything after the value, and the last of two
// equal keys wins at the first one's place.
func ledgerLoads(s string) (*jsonval.Jval, bool) {
	p := &ledgerParser{s: s}
	p.ws()
	v, ok := p.value()
	if !ok {
		return nil, false
	}
	p.ws()
	if p.i != len(p.s) {
		return nil, false
	}
	return v, true
}

type ledgerParser struct {
	s string
	i int
}

func (p *ledgerParser) ws() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == '\n' || p.s[p.i] == '\r') {
		p.i++
	}
}

func (p *ledgerParser) lit(w string) bool {
	if strings.HasPrefix(p.s[p.i:], w) {
		p.i += len(w)
		return true
	}
	return false
}

func (p *ledgerParser) value() (*jsonval.Jval, bool) {
	if p.i >= len(p.s) {
		return nil, false
	}
	switch c := p.s[p.i]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"':
		str, ok := p.str()
		return jsonval.Jstr(str), ok
	case c == 'n':
		return jsonval.Jnull, p.lit("null")
	case c == 't':
		return &jsonval.Jval{Kind: jsonval.VBool, B: true}, p.lit("true")
	case c == 'f':
		return &jsonval.Jval{Kind: jsonval.VBool}, p.lit("false")
	case c == 'N':
		return &jsonval.Jval{Kind: jsonval.VNum, S: "NaN"}, p.lit("NaN")
	case c == 'I':
		return &jsonval.Jval{Kind: jsonval.VNum, S: "Infinity"}, p.lit("Infinity")
	case c == '-' && strings.HasPrefix(p.s[p.i:], "-Infinity"):
		p.i += len("-Infinity")
		return &jsonval.Jval{Kind: jsonval.VNum, S: "-Infinity"}, true
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	}
	return nil, false
}

func (p *ledgerParser) digits() int {
	n := 0
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
		n++
	}
	return n
}

// number is `(-?(?:0|[1-9]\d*))(\.\d+)?([eE][-+]?\d+)?`.
func (p *ledgerParser) number() (*jsonval.Jval, bool) {
	start := p.i
	if p.s[p.i] == '-' {
		p.i++
	}
	if p.i >= len(p.s) {
		return nil, false
	}
	switch {
	case p.s[p.i] == '0':
		p.i++
	case p.s[p.i] >= '1' && p.s[p.i] <= '9':
		p.digits()
	default:
		return nil, false
	}
	if p.i+1 < len(p.s) && p.s[p.i] == '.' && p.s[p.i+1] >= '0' && p.s[p.i+1] <= '9' {
		p.i++
		p.digits()
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		save := p.i
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if p.digits() == 0 {
			p.i = save
		}
	}
	return &jsonval.Jval{Kind: jsonval.VNum, S: p.s[start:p.i]}, true
}

func (p *ledgerParser) str() (string, bool) {
	p.i++ // the opening quote
	var sb strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == '"':
			p.i++
			return sb.String(), true
		case c < 0x20:
			return "", false
		case c != '\\':
			sb.WriteByte(c)
			p.i++
			continue
		}
		p.i++
		if p.i >= len(p.s) {
			return "", false
		}
		e := p.s[p.i]
		p.i++
		switch e {
		case '"', '\\', '/':
			sb.WriteByte(e)
		case 'b':
			sb.WriteByte('\b')
		case 'f':
			sb.WriteByte('\f')
		case 'n':
			sb.WriteByte('\n')
		case 'r':
			sb.WriteByte('\r')
		case 't':
			sb.WriteByte('\t')
		case 'u':
			r, ok := ledgerHex4(p.s, p.i)
			if !ok {
				return "", false
			}
			p.i += 4
			if r >= 0xd800 && r < 0xdc00 && strings.HasPrefix(p.s[p.i:], `\u`) {
				if lo, ok := ledgerHex4(p.s, p.i+2); ok && lo >= 0xdc00 && lo < 0xe000 {
					r = 0x10000 + (r-0xd800)<<10 + (lo - 0xdc00)
					p.i += 6
				}
			}
			if r >= 0xd800 && r < 0xe000 { // a lone surrogate has no UTF-8 form
				r = utf8.RuneError
			}
			sb.WriteRune(rune(r))
		default:
			return "", false
		}
	}
	return "", false
}

func ledgerHex4(s string, i int) (int, bool) {
	if i+4 > len(s) {
		return 0, false
	}
	n := 0
	for _, c := range []byte(s[i : i+4]) {
		switch {
		case c >= '0' && c <= '9':
			n = n<<4 | int(c-'0')
		case c >= 'a' && c <= 'f':
			n = n<<4 | int(c-'a'+10)
		case c >= 'A' && c <= 'F':
			n = n<<4 | int(c-'A'+10)
		default:
			return 0, false
		}
	}
	return n, true
}

func (p *ledgerParser) array() (*jsonval.Jval, bool) {
	p.i++
	v := &jsonval.Jval{Kind: jsonval.VArr}
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == ']' {
		p.i++
		return v, true
	}
	for {
		p.ws()
		e, ok := p.value()
		if !ok {
			return nil, false
		}
		v.Arr = append(v.Arr, e)
		p.ws()
		if p.i >= len(p.s) {
			return nil, false
		}
		c := p.s[p.i]
		p.i++
		if c == ']' {
			return v, true
		}
		if c != ',' {
			return nil, false
		}
	}
}

func (p *ledgerParser) object() (*jsonval.Jval, bool) {
	p.i++
	v := &jsonval.Jval{Kind: jsonval.VObj}
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == '}' {
		p.i++
		return v, true
	}
	for {
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != '"' {
			return nil, false
		}
		k, ok := p.str()
		if !ok {
			return nil, false
		}
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != ':' {
			return nil, false
		}
		p.i++
		p.ws()
		e, ok := p.value()
		if !ok {
			return nil, false
		}
		dup := false
		for i := range v.Obj {
			if v.Obj[i].K == k {
				v.Obj[i].V, dup = e, true
				break
			}
		}
		if !dup {
			v.Obj = append(v.Obj, jsonval.Member{K: k, V: e})
		}
		p.ws()
		if p.i >= len(p.s) {
			return nil, false
		}
		c := p.s[p.i]
		p.i++
		if c == '}' {
			return v, true
		}
		if c != ',' {
			return nil, false
		}
	}
}

// ── the rows ─────────────────────────────────────────────────────────────────

type ledgerRow struct {
	state, lane string
	task        *jsonval.Jval
	m           []jsonval.Member // the JSON object, in the order the Python builds it
	archived    bool
}

func (r *ledgerRow) json() string { return ledgerDump(&jsonval.Jval{Kind: jsonval.VObj, Obj: r.m}) }

func ledgerIso(sec int64) string { return time.Unix(sec, 0).UTC().Format("2006-01-02T15:04:05Z") }

// ledgerJudge is judge(): the state of the lane's last dispatch of a task, from the run directory's markers and
// from what the ledger recorded the first time it saw one. A done marker seen for the first time is queued for
// write-back.
func ledgerJudge(r *jsonval.Jval, seen map[string]*jsonval.Jval, lane string, pending *[]*jsonval.Jval) (state, evidence string, at *jsonval.Jval) {
	key := ledgerRunSeqKey(r)
	seq := ledgerSeq(r)
	rd := ""
	if v := ledgerGet(r, "rundir"); ledgerTruthy(v) {
		rd = ledgerPyStr(v)
	}
	d := rd
	sf := 1.0
	switch seq.Kind {
	case jsonval.VNum:
		sf, _ = strconv.ParseFloat(seq.S, 64)
	case jsonval.VBool:
		if !seq.B {
			sf = 0
		}
	}
	if sf > 1 {
		d = jsonval.JoinPath(rd, "t"+strconv.FormatInt(int64(sf), 10))
	}
	if rd != "" && jsonval.PyIsFile(jsonval.JoinPath(d, "reopened")) {
		return "in-progress", "reopened", jsonval.Jnull
	}
	if rd != "" && jsonval.PyIsFile(jsonval.JoinPath(d, "done")) {
		mt, _ := jsonval.PyMtime(jsonval.JoinPath(d, "done"))
		atS := ledgerIso(int64(math.Floor(mt)))
		if _, ok := seen[key]; !ok {
			*pending = append(*pending, &jsonval.Jval{Kind: jsonval.VObj, Obj: []jsonval.Member{
				{K: "v", V: &jsonval.Jval{Kind: jsonval.VNum, S: "1"}}, {K: "event", V: jsonval.Jstr("done")}, {K: "lane", V: jsonval.Jstr(lane)},
				{K: "task", V: ledgerGet(r, "task")}, {K: "run", V: ledgerGet(r, "run")}, {K: "seq", V: seq},
				{K: "ts", V: jsonval.Jstr(ledgerIso(ledgerNow().Unix()))}, {K: "done_at", V: jsonval.Jstr(atS)},
			}})
			seen[key] = jsonval.Jstr(atS)
		}
		return "done", "done marker", jsonval.Jstr(atS)
	}
	if v, ok := seen[key]; ok {
		return "done", "reported (recorded earlier)", v
	}
	if rd != "" && !jsonval.PyIsDir(rd) {
		return "done", "workdir removed", jsonval.Jnull
	}
	return "in-progress", "no done marker", jsonval.Jnull
}

// ledgerGlobMD is sorted(glob.glob(dir + "/*.md")): no dotfiles, code point order.
func ledgerGlobMD(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, ".") || !strings.HasSuffix(n, ".md") {
			continue
		}
		out = append(out, jsonval.JoinPath(dir, n))
	}
	sort.Strings(out)
	return out
}

func ledgerDispatchedRow(lane string, task *jsonval.Jval, st, ev string, brief *jsonval.Jval, hist []*jsonval.Jval, at *jsonval.Jval) *ledgerRow {
	last := hist[len(hist)-1]
	return &ledgerRow{state: st, lane: lane, task: task, m: []jsonval.Member{
		{K: "lane", V: jsonval.Jstr(lane)}, {K: "task", V: task}, {K: "state", V: jsonval.Jstr(st)}, {K: "evidence", V: jsonval.Jstr(ev)}, {K: "brief", V: brief},
		{K: "dispatches", V: &jsonval.Jval{Kind: jsonval.VNum, S: strconv.Itoa(len(hist))}},
		{K: "run", V: ledgerGet(last, "run")}, {K: "ts", V: ledgerGet(last, "ts")}, {K: "done_at", V: at},
		{K: "model", V: ledgerGet(last, "model")}, {K: "vendor", V: ledgerGet(last, "vendor")},
		{K: "account", V: ledgerGet(last, "account")}, {K: "effort", V: ledgerGet(last, "effort")},
		{K: "brief_sha", V: ledgerGet(last, "brief_sha")}, {K: "brief_commit", V: ledgerGet(last, "brief_commit")},
		{K: "subagent_model", V: ledgerGet(last, "subagent_model")}, {K: "pane", V: ledgerGet(last, "pane")},
	}}
}

// ledgerCollect is the body of the Python: every lane's rows (briefs, archived briefs, then dispatches that
// point at no brief), the done markers written back, and --state applied last.
func ledgerCollect(brain, ldir string, lanes []string, onlyTask, onlyState string) []*ledgerRow {
	var out []*ledgerRow
	for _, lane := range lanes {
		path := jsonval.JoinPath(ldir, lane+".jsonl")
		recs, seen, ok := ledgerRecs(path)
		var pending []*jsonval.Jval
		byTask := map[string][]*jsonval.Jval{}
		var order []string
		for _, r := range recs {
			k := ledgerKey(ledgerGet(r, "task"))
			if _, dup := byTask[k]; !dup {
				order = append(order, k)
			}
			byTask[k] = append(byTask[k], r)
		}
		listed := map[string]bool{}
		bdir := jsonval.JoinPath(brain, lane, "briefs")
		files := ledgerGlobMD(bdir)
		var afiles []string
		if ents, err := os.ReadDir(jsonval.JoinPath(bdir, "archive")); err == nil {
			for _, e := range ents {
				if !strings.HasPrefix(e.Name(), ".") {
					afiles = append(afiles, ledgerGlobMD(jsonval.JoinPath(bdir, "archive", e.Name()))...)
				}
			}
		}
		sort.Strings(afiles)
		isArch := map[string]bool{}
		for _, f := range afiles {
			isArch[f] = true
		}
		flat := map[string]bool{}
		for _, f := range files {
			flat[strings.TrimSuffix(nextBasename(f), ".md")] = true
		}
		for _, f := range append(append([]string{}, files...), afiles...) {
			name := strings.TrimSuffix(nextBasename(f), ".md")
			archived := isArch[f]
			if strings.HasPrefix(name, "_") || (archived && (flat[name] || listed[name])) {
				continue
			}
			if onlyTask != "" && name != onlyTask {
				continue
			}
			hist := byTask[ledgerKey(jsonval.Jstr(name))]
			listed[name] = true
			if len(hist) == 0 {
				row := &ledgerRow{state: "never-dispatched", lane: lane, task: jsonval.Jstr(name), archived: archived, m: []jsonval.Member{
					{K: "lane", V: jsonval.Jstr(lane)}, {K: "task", V: jsonval.Jstr(name)}, {K: "state", V: jsonval.Jstr("never-dispatched")}, {K: "brief", V: jsonval.Jstr(f)},
				}}
				if archived {
					row.m = append(row.m, jsonval.Member{K: "archived", V: &jsonval.Jval{Kind: jsonval.VBool, B: true}})
				}
				out = append(out, row)
				continue
			}
			st, ev, at := ledgerJudge(hist[len(hist)-1], seen, lane, &pending)
			row := ledgerDispatchedRow(lane, jsonval.Jstr(name), st, ev, jsonval.Jstr(f), hist, at)
			if archived {
				row.archived = true
				row.m = append(row.m, jsonval.Member{K: "archived", V: &jsonval.Jval{Kind: jsonval.VBool, B: true}})
			}
			out = append(out, row)
		}
		// dispatches that point at no brief in this lane's briefs/ (--no-brief, --brief elsewhere)
		for _, k := range order {
			hist := byTask[k]
			task := ledgerGet(hist[0], "task")
			if task.Kind == jsonval.VStr && listed[task.S] {
				continue
			}
			if onlyTask != "" && !(task.Kind == jsonval.VStr && task.S == onlyTask) {
				continue
			}
			last := hist[len(hist)-1]
			st, ev, at := ledgerJudge(last, seen, lane, &pending)
			out = append(out, ledgerDispatchedRow(lane, task, st, ev, ledgerGet(last, "brief"), hist, at))
		}
		if len(pending) > 0 && ok {
			if fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o666); err == nil {
				for _, p := range pending {
					if _, err := fh.WriteString("\n" + ledgerDump(p) + "\n"); err != nil {
						break
					}
				}
				fh.Close()
			}
		}
	}
	if onlyState != "" {
		var kept []*ledgerRow
		for _, r := range out {
			if r.state == onlyState {
				kept = append(kept, r)
			}
		}
		out = kept
	}
	return out
}

// ── the picker's rows (_picker_rows) ─────────────────────────────────────────

// ledgerPickerRows is _picker_rows: lane TAB task TAB title for every brief of the lanes, from the `# title`,
// else the first prose line after the frontmatter. `_`-prefixed files are not tasks.
func ledgerPickerRows(brain string, lanes []string) string {
	var sb strings.Builder
	for _, lane := range lanes {
		for _, f := range ledgerGlobMD(jsonval.JoinPath(brain, lane, "briefs")) {
			name := strings.TrimSuffix(nextBasename(f), ".md")
			if strings.HasPrefix(name, "_") {
				continue
			}
			sb.WriteString(lane + "\t" + name + "\t" + strings.ReplaceAll(ledgerPickerTitle(f), "\t", " ") + "\n")
		}
	}
	return sb.String()
}

func ledgerClip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func ledgerPickerTitle(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "(unreadable)"
	}
	lines := jsonval.PySplitlines(string([]rune(string(b)))) // errors="replace", universal newlines, splitlines
	i := 0
	for i < len(lines) && jsonval.PyStrip(lines[i]) == "" {
		i++
	}
	if i < len(lines) && jsonval.PyStrip(lines[i]) == "---" { // bash anchor 811-M03 (registered on the bash source)
		j := i + 1
		for j < len(lines) && jsonval.PyStrip(lines[j]) != "---" {
			j++
		}
		if j < len(lines) {
			i = j + 1
		} else {
			i = len(lines)
		}
	}
	prose, fence := "", false
	for _, ln := range lines[i:] {
		s := jsonval.PyStrip(ln)
		if strings.HasPrefix(s, "```") {
			fence = !fence
			continue
		}
		if fence || s == "" {
			continue
		}
		if strings.HasPrefix(s, "#") {
			if t := jsonval.PyStrip(strings.TrimLeft(s, "#")); t != "" {
				return ledgerClip(t, 60)
			}
			continue
		}
		if prose == "" && s != "---" {
			prose = s
		}
	}
	if prose == "" {
		prose = "(empty)"
	}
	return ledgerClip(prose, 60)
}
