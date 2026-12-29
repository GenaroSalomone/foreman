package main

// `hw status`: the table half (cmd_status and the Python it feeds, lib/hw/status.sh).
// bin/hw still prints the rest of `hw status` — the quiet checks after the table —
// and calls this in place of cmd_status. The task table keeps the layout of its Python predecessor
// (setup/tests/contract-hw/cases-status).

import (
	"bufio"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hwcore/internal/machine"
	"hwcore/internal/runstate"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

type taskRow struct {
	project, task, workdir string
}

type statusData struct {
	herdrOK     bool
	herdrUnread string            // why herdr's lists could not be read; "" when they were, and when no herdr server runs
	hcUnread    string            // the same of `hc ls`
	hcUnreadBy  map[string]string // task key -> why its own terminals could not be read
	workspaces  []jsonval.Jmap
	panes       []jsonval.Jmap
	agents      []jsonval.Jmap

	projects     map[string]bool
	wsLabelOrder []string
	wsByLabel    map[string]any
	deadByWs     map[string][]string
	sessionStart float64
	hasSession   bool
	tasks        map[string]*taskRow
	taskOrder    []string
	agentsByTask map[string][]jsonval.Jmap
	panesByTask  map[string][]jsonval.Jmap
	agentByPane  map[string]jsonval.Jmap
	taskByName   map[string]string
	engramByLane map[string]string
	hcLive       []string // every live hc terminal address, including a lane's brainer pane
}

type statusRun struct {
	*app
	rd      *statusReader
	d       *statusData
	project string
	all     bool
	colour  struct{ ok, warn, err, dim, b, z string }
	shapes  map[string]string // shapeOf of each work directory, walked once however many lines name it
}

// deliveryFact is what is on record for a task closed with no done marker: merged means delivered (the done guard's proof), else
// whether engram holds its findings.
func (s *statusRun) deliveryFact(project, task string) string {
	if s.branchActedOn(project, task) {
		return "its branch is merged into the lane's base: delivered, although no done marker was written"
	}
	return "no done marker, its branch is not merged into the lane's base, and " + engramTopicFact(s.getenv, project+"/"+task+"/findings")
}

// shape is shapeOf, once per directory for this status: a task's row and its orphan line name the same tree.
func (s *statusRun) shape(project, workdir string) string {
	if v, ok := s.shapes[workdir]; ok {
		return v
	}
	if s.shapes == nil {
		s.shapes = map[string]string{}
	}
	s.shapes[workdir] = s.shapeUnlessExpired(project, workdir)
	return s.shapes[workdir]
}

// shapeUnlessExpired is shapeOf, except that a loose work dir reap would retire by retention (its task reported, every artifact past
// its own window: reap's rule, not a copy of it) is not counted: reap retires it, and counting its files (a task's artifacts can be
// 40 000) was the larger part of a status's CPU.
func (s *statusRun) shapeUnlessExpired(project, workdir string) string {
	if workdir != "" && !reapApplyExists(filepath.Join(workdir, ".git")) {
		r := &reapApplyRun{wtEngine: wtEngine{a: s.app}}
		if r.reportedPastRetention(project, workdir) {
			return "past retention"
		}
	}
	return shapeOf(workdir)
}

// ── cmd_status: what is asked of herdr ──────────────────────────────────────

func (a *app) cmdStatusArgs() int {
	project, all := a.getenv("HW_STATUS_PROJECT"), a.getenv("HW_STATUS_ALL") == "1"
	args := a.args
	for len(args) > 0 {
		switch {
		case args[0] == "--all":
			all = true
		case strings.HasPrefix(args[0], "-"):
			a.Die("unknown option: " + args[0] + " (usage: hw status [<lane>] [--all])")
		default:
			project = a.c.T.CanonProject(args[0])
			if !a.c.T.Known(project) {
				a.Die("unknown lane: " + args[0] + " — try: " + a.laneNamesHint())
			}
		}
		args = args[1:]
	}
	return a.cmdStatus(project, all)
}

// laneNamesHint is lane_names_hint: "a|x | b | c".
func (a *app) laneNamesHint() string {
	var parts []string
	for _, l := range a.c.T.Names {
		s := l
		if h := a.c.T.Get(l, "hint_aliases"); h != "" {
			s += "|" + h
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " | ")
}

func (a *app) cmdStatus(project string, all bool) int {
	rc, _ := a.statusTable(project, all)
	return rc
}

// orphanLine is what `_orphans_quiet` reads of one entry of the orphans file: its key and why.
type orphanLine struct{ key, why string }

// statusTable prints the table half of `hw status` and hands back the orphan queue as the orphans file holds it, so a
// caller that composes the whole of `hw status` (status_full.go) need not write that file to read it back.
func (a *app) statusTable(project string, all bool) (int, []orphanLine) {
	h := proc.HerdrClient{Getenv: a.getenv, Limit: hcReadTimeout}
	d := &statusData{hcUnreadBy: map[string]string{}}
	// what does not depend on herdr's lists starts now and is joined where it is used: the process holding
	// the socket (its start time), the kernel zone and the two read-only audits printed after the table
	zoneCh := make(chan string, 1)
	go func() { zoneCh <- machine.KernelZoneWarning() }()
	startedCh := make(chan string, 1)
	go func() { startedCh <- a.herdrServerStarted() }()
	auditCh := a.startAudits()
	// the app's terminals and the machine's browsers read nothing of herdr's lists either: they too are asked beside them
	type hcReply struct {
		agents, panes []any
		live          []string
		why           string
	}
	hcCh := make(chan hcReply, 1)
	go func() {
		var r hcReply
		r.agents, r.panes, r.live, r.why = hcScan()
		hcCh <- r
	}()
	type browserRuns struct {
		byRun map[string][]brBrowser
		err   error
	}
	browsersCh := make(chan browserRuns, 1)
	go func() {
		var r browserRuns
		r.byRun, r.err = bcHost().allBrowserRuns()
		browsersCh <- r
	}()
	wsOut, rc := h.Capture("workspace", "list")
	wsOut = bashSub(wsOut)
	var panesJSON, agentsJSON = "{}", "{}"
	var exited []jsonval.Jmap
	d.herdrOK = rc == 0
	herdrFirst := ""
	if !d.herdrOK {
		herdrFirst = firstLine(wsOut)
		if rc == proc.ToolTimedOut {
			herdrFirst = "herdr workspace list timed out"
		}
		wsOut = "{}"
	} else {
		var wg sync.WaitGroup
		wg.Add(3)
		var unread [2]string
		list := func(i int, kind string, into *string) {
			defer wg.Done()
			r := h.Read(kind, "list")
			if r.RC == 0 {
				*into = bashSub(r.Out)
			}
			if _, why := proc.HerdrRows(r, kind+"s"); why != "" {
				unread[i] = "herdr " + kind + " list " + why
			}
		}
		go list(0, "pane", &panesJSON)
		go list(1, "agent", &agentsJSON)
		go func() { defer wg.Done(); exited = h.DrainExited(600*time.Millisecond, 8*time.Second) }()
		wg.Wait()
		if d.herdrUnread = strings.TrimSpace(unread[0] + " " + unread[1]); d.herdrUnread != "" {
			a.Warn("could not read " + d.herdrUnread + ": what runs in herdr is not known")
		}
	}
	hcr := <-hcCh
	hcAgents, hcPanes, hcAnswered := hcr.agents, hcr.panes, hcr.why == ""
	d.hcUnread = hcr.why
	d.hcLive = append(d.hcLive, hcr.live...)
	// A herdr with no server is not an unreachable herdr when the app's core answers: it holds no space and no pane, and the
	// terminals are in the core. A herdr that failed any other way keeps its warning, and so does a core that did not answer.
	herdrAbsent := !d.herdrOK && hcAnswered && proc.HerdrNoServer(herdrFirst)
	if !d.herdrOK && !herdrAbsent { // # MUTATION-ANCHOR: 826-G18
		a.Warn("herdr unreachable: " + herdrFirst)
	}
	if !d.herdrOK && !proc.HerdrNoServer(herdrFirst) {
		d.herdrUnread = "herdr workspace list " + proc.WhyUnread(rc)
	}
	if len(hcAgents) > 0 || herdrAbsent {
		d.herdrOK = true // the app's terminals are an answer: an app-only machine has no herdr to ask
		agentsJSON, panesJSON = withHCRuns(agentsJSON, "agents", hcAgents), withHCRuns(panesJSON, "panes", hcPanes)
	}
	started := <-startedCh
	rd := &statusReader{stderr: func(s string) { os.Stderr.WriteString(s) }, now: wallNow}
	s := &statusRun{app: a, rd: rd, d: d, project: project, all: all}
	s.colour.ok, s.colour.warn, s.colour.err, s.colour.dim, s.colour.b, s.colour.z = a.COK, a.CWarn, a.CErr, a.CDim, a.CB, a.C0
	s.load(wsOut, panesJSON, agentsJSON, exited, started)
	out := bufio.NewWriter(a.Term.Out)
	a.reportSpaces(out, d)
	limits, orphans, cleanup := s.reportTasks(out)
	s.reportCleanup(out, cleanup)
	s.reportOrphans(out, orphans)
	br := <-browsersCh
	s.reportBrowsers(out, br.byRun, br.err)
	if p := a.getenv("HW_STATUS_ORPHANS_JSON"); p != "" && a.getenv("HW_CORE_READONLY") == "" {
		s.writeOrphansJSON(p, orphans)
	}
	s.reportCaveats(out, limits)
	if line := <-zoneCh; line != "" {
		out.WriteString(line + "\n")
	}
	out.Flush()
	for _, o := range auditCh() {
		a.Term.Out.Write(o)
	}
	a.Term.Out.Write(a.guardDriftOutput())
	a.findingStatus(project)
	return 0, s.orphanLines(orphans)
}

// orphanLines is the (key, why) of each orphan, in the order writeOrphansJSON writes them.
// livePanes is the set of pane addresses that answer now: herdr's panes (hers and the hc executors hw status adds) and
// every live hc terminal, brainer or not.
func (s *statusRun) livePanes() map[string]bool {
	live := map[string]bool{}
	for _, p := range s.d.panes {
		if jsonval.PyTruthy(p["pane_id"]) {
			live[jsonval.PyStr(p["pane_id"])] = true
		}
	}
	for _, id := range s.d.hcLive {
		live[id] = true
	}
	return live
}

func (s *statusRun) orphanLines(orphans []*orphanRec) []orphanLine {
	if !s.d.herdrOK { // no herdr: every pane reads as gone, so none of these is evidence (the table's caveat says so)
		return nil
	}
	live := s.livePanes()
	var out []orphanLine
	for _, o := range orphans {
		out = append(out, orphanLine{o.key, s.orphanWhy(o, live)})
	}
	return out
}

// herdrServerStarted is _herdr_server_started: ps's lstart of the process holding the socket.
func (a *app) herdrServerStarted() string {
	sock := a.getenv("HERDR_SOCKET_PATH")
	if sock == "" {
		return ""
	}
	pid := ""
	if _, err := exec.LookPath("lsof"); err == nil {
		o, _ := proc.RunBounded(30*time.Second, "lsof", "-t", sock)
		pid = firstLine(o)
	} else {
		o, _ := proc.RunBounded(30*time.Second, "fuser", sock)
		if f := strings.Fields(firstLine(o)); len(f) > 0 {
			pid = f[0]
		}
	}
	if pid == "" {
		return ""
	}
	o, _ := proc.RunBounded(30*time.Second, "ps", "-o", "lstart=", "-p", pid)
	return firstLine(o)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// startAudits starts the two read-only audits cmd_status ends with — the engram label proxy's and the
// always-loaded memory indexes' (one line each, never a failure) — and returns what joins them: their
// output, in the order bash prints it. Each is a Python process, so they run beside the herdr reads
// instead of after the table, and a status that finds their answer cached (status_audits.go) spawns none of them.
func (a *app) startAudits() func() [][]byte {
	bin := a.getenv("HW_CORE_BIN_DIR")
	root := a.getenv("HW_CORE_ROOT")
	if bin == "" {
		return func() [][]byte { return nil }
	}
	if root == "" {
		root = a.c.Brain
	}
	scripts := [][]string{{filepath.Join(root, "bin", "engram-label-proxy"), "--audit"}, {filepath.Join(bin, "memory-audit")}}
	outs := make([][]byte, len(scripts))
	entries := make([]auditEntry, len(scripts))
	var wg sync.WaitGroup
	for i, sc := range scripts {
		wg.Add(1)
		go func(i int, sc []string) {
			defer wg.Done()
			entries[i] = a.auditEntryOf(sc)
			if out, fresh, ok := entries[i].read(); ok {
				outs[i], entries[i].stale = out, !fresh
				return
			}
			outs[i], _ = exec.Command("python3", sc...).CombinedOutput()
			entries[i].keep(outs[i])
		}(i, sc)
	}
	return func() [][]byte {
		wg.Wait()
		for i, sc := range scripts {
			entries[i].renewIfStale(sc) // printed from the entry; renewed beside this status, once the table no longer competes for the cpu
		}
		return outs
	}
}

// ── the inputs, joined (_status_inputs_source, _status_liveness_source) ─────

func (s *statusRun) load(wsJSON, panesJSON, agentsJSON string, exited []jsonval.Jmap, serverStarted string) {
	d := s.d
	blob := func(text string) jsonval.Jmap {
		v, ok := jsonval.PyLoads(text)
		if !ok {
			return jsonval.Jmap{}
		}
		return jsonval.PyDict(v)
	}
	d.workspaces = jsonval.PyDicts(jsonval.PyDict(blob(wsJSON)["result"])["workspaces"])
	d.panes = jsonval.PyDicts(jsonval.PyDict(blob(panesJSON)["result"])["panes"])
	d.agents = jsonval.PyDicts(jsonval.PyDict(blob(agentsJSON)["result"])["agents"])

	order, exitedWs := proc.ExitedPanes(exited)
	live := map[string]bool{}
	for _, p := range d.panes {
		live[jsonval.PyStr(p["pane_id"])] = true
	}
	d.deadByWs = map[string][]string{}
	for _, pid := range order {
		ws := exitedWs[pid]
		if live[pid] || !jsonval.PyTruthy(ws) {
			continue
		}
		k := jsonval.PyStr(ws)
		d.deadByWs[k] = append(d.deadByWs[k], pid) // # MUTATION-ANCHOR: 826-G02
	}
	d.wsByLabel = map[string]any{}
	for _, w := range d.workspaces {
		if lab := w["label"]; jsonval.PyTruthy(lab) {
			l := jsonval.PyStr(lab)
			if _, seen := d.wsByLabel[l]; !seen {
				d.wsLabelOrder = append(d.wsLabelOrder, l)
			}
			d.wsByLabel[l] = w["workspace_id"]
		}
	}
	d.projects = map[string]bool{}
	for _, p := range s.c.T.Names {
		d.projects[p] = true
	}
	if raw := jsonval.PyStrip(serverStarted); raw != "" {
		if t, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(strings.Fields(raw), " "), time.Local); err == nil {
			d.sessionStart, d.hasSession = float64(t.Unix()), true
		}
	}

	d.tasks = map[string]*taskRow{}
	row := func(project, task string) *taskRow {
		k := project + ":" + task
		if r, ok := d.tasks[k]; ok {
			return r
		}
		r := &taskRow{project: project, task: task}
		d.tasks[k] = r
		d.taskOrder = append(d.taskOrder, k)
		return r
	}
	work := s.c.Work
	for _, dir := range pyGlobStar2(work) {
		if jsonval.PyIsDir(dir) {
			row(filepath.Base(filepath.Dir(dir)), filepath.Base(dir)).workdir = dir
		}
	}
	claimed := map[string]bool{} // lanes sharing a checkout share its .worktrees: a dir belongs to one lane
	for _, spec := range strings.Split(s.worktreeRoots(), "\n") {
		if !strings.Contains(spec, ":") {
			continue
		}
		i := strings.LastIndexByte(spec, ':')
		root, project := spec[:i], spec[i+1:]
		for _, dir := range pyGlobStarRoot(root) {
			if !jsonval.PyIsDir(dir) {
				continue
			}
			if owner := s.worktreeOwner(dir); owner != "" && owner != project && d.projects[owner] {
				continue
			}
			if claimed[dir] {
				continue
			}
			claimed[dir] = true
			row(project, filepath.Base(dir)).workdir = dir
		}
	}

	d.agentsByTask = map[string][]jsonval.Jmap{}
	for _, a := range d.agents {
		tok := jsonval.PyDict(a["tokens"])
		key := ""
		hp, _ := tok["hw_project"].(string)
		if _, isProject := d.projects[hp]; isProject && jsonval.PyTruthy(tok["hw_task"]) {
			key = hp + ":" + jsonval.PyStr(tok["hw_task"])
			row(hp, jsonval.PyStr(tok["hw_task"]))
		} else {
			for _, label := range d.wsLabelOrder {
				if pyEq(d.wsByLabel[label], a["workspace_id"]) && s.hwLabel(label) {
					key = label
					parts := strings.SplitN(label, ":", 2)
					row(parts[0], parts[1])
					break
				}
			}
		}
		if key != "" {
			d.agentsByTask[key] = append(d.agentsByTask[key], a)
		}
	}

	// liveness: a pane in a task's work directory IS that task
	type idx struct {
		root, key string
	}
	var workIndex []idx
	for _, k := range d.taskOrder {
		if t := d.tasks[k]; t.workdir != "" {
			workIndex = append(workIndex, idx{canon(t.workdir), k})
		}
	}
	sort.SliceStable(workIndex, func(i, j int) bool {
		return utf8.RuneCountInString(workIndex[i].root) > utf8.RuneCountInString(workIndex[j].root)
	})
	d.taskByName = map[string]string{}
	for _, k := range d.taskOrder {
		d.taskByName[d.tasks[k].task] = k
	}
	d.agentByPane = map[string]jsonval.Jmap{}
	for _, a := range d.agents {
		if jsonval.PyTruthy(a["pane_id"]) {
			d.agentByPane[jsonval.PyStr(a["pane_id"])] = a
		}
	}
	d.panesByTask = map[string][]jsonval.Jmap{}
	for _, p := range d.panes {
		if !jsonval.PyTruthy(p["pane_id"]) {
			continue
		}
		key := ""
		for _, cand := range []any{p["cwd"], p["foreground_cwd"]} {
			if !jsonval.PyTruthy(cand) {
				continue
			}
			c := canon(jsonval.PyStr(cand))
			for _, w := range workIndex {
				if c == w.root || strings.HasPrefix(c, w.root+"/") {
					key = w.key
					break
				}
			}
			if key != "" {
				break
			}
		}
		if key == "" {
			if label := p["label"]; jsonval.PyTruthy(label) {
				if k, ok := d.taskByName[jsonval.PyStr(label)]; ok {
					key = k
				}
			}
		}
		if key != "" {
			d.panesByTask[key] = append(d.panesByTask[key], p)
		}
	}
	if d.hcUnread == "" { // it would ask the same hc once per task
		d.addHCPanes()
	}
	d.engramByLane = map[string]string{}
	for _, l := range s.c.T.Names {
		lab := s.c.T.Get(l, "engram")
		if lab == "" {
			lab = "brain"
		}
		d.engramByLane[l] = lab
	}
}

func pyEq(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return jsonval.PyStr(a) == jsonval.PyStr(b)
}

func (s *statusRun) hwLabel(label string) bool {
	if strings.Count(label, ":") != 1 {
		return false
	}
	return s.d.projects[strings.SplitN(label, ":", 2)[0]]
}

// worktreeOwner is the lane the newest run of a worktree recorded as HW_PROJECT, "" when none did.
func (s *statusRun) worktreeOwner(dir string) string {
	runs := jsonval.PyGlobStar(filepath.Join(dir, ".hw"))
	sort.Sort(sort.Reverse(sort.StringSlice(runs)))
	for _, r := range runs {
		if p := s.rd.envField(r, "HW_PROJECT"); p != "" {
			return p
		}
	}
	return ""
}

// worktreeRoots is _status_worktree_roots: "<worktree root>:<lane>" per product-repo lane.
func (s *statusRun) worktreeRoots() string {
	var out []string
	for _, p := range s.c.T.Names {
		if s.c.T.Get(p, "product_repo") != "1" {
			continue
		}
		out = append(out, s.c.LanePath(p, "worktree_root", "")+":"+p)
	}
	return strings.Join(out, "\n")
}

// pyGlobStar2 is sorted(glob.glob(os.path.join(work, "*", "*"))).
func pyGlobStar2(work string) []string {
	var out []string
	for _, a := range jsonval.PyGlobStar(work) {
		out = append(out, jsonval.PyGlobStar(a)...)
	}
	sort.Strings(out)
	return out
}

// pyGlobStarRoot is sorted(glob.glob(os.path.join(root, "*"))): an empty root
// is the current directory, as os.path.join("", "*") is.
func pyGlobStarRoot(root string) []string {
	if root != "" {
		return jsonval.PyGlobStar(root)
	}
	ents, err := os.ReadDir(".")
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// ── the context line of each live executor (pane_ctx_*) ─────────────────────

var (
	reCtxRow    = regexp.MustCompile(`Ctx: *[0-9]+(\.[0-9]+)?[kKmM]? *\|`)
	reCtxNum    = regexp.MustCompile(`Ctx: *([0-9.]+)([kKmM]?)`)
	reCtxUsed2  = regexp.MustCompile(`Ctx Used: *([0-9.]+)`)
	reCtxBar    = regexp.MustCompile(`[▓░]+ *([0-9]+(?:\.[0-9]+)?)([kKmM]?) */ *([0-9]+(?:\.[0-9]+)?)([kKmM]?)`)
	reAgentView = regexp.MustCompile(`(?m)^[ \t]*❯[ \t]+Message @[^ \t]`)
)

// statuslineAgentView is true while Claude Code shows a subagent transcript in the pane: its prompt reads
// `❯ Message @<name>…` (parent view has an empty prompt and `/tasks to see subagents`), so its footer is the child's.
func statuslineAgentView(text string) bool {
	return reAgentView.MatchString(strings.ReplaceAll(text, "\u00a0", " "))
}

// ctxScaled turns a statusline figure and its k/m suffix into tokens.
func ctxScaled(num, unit string) (int, bool) {
	f, ok := jsonval.PyFloat(num)
	if !ok {
		return 0, false
	}
	mult := 1.0
	switch strings.ToLower(unit) {
	case "k":
		mult = 1000
	case "m":
		mult = 1000000
	}
	return int(f * mult), true
}

// ctxBarReading reads the current statusline bar (`▓▓▓▓▓▓░░░░ 220k/400k`): tokens and the
// percent of the window they are of, or false when the line is not that format.
func ctxBarReading(line string) (int, string, bool) {
	b := reCtxBar.FindStringSubmatch(line)
	if b == nil {
		return 0, "", false
	}
	tok, ok := ctxScaled(b[1], b[2])
	if !ok {
		return 0, "", false
	}
	pct := ""
	if win, ok := ctxScaled(b[3], b[4]); ok && win > 0 {
		v := float64(tok) * 100 / float64(win)
		if v > 100 {
			v = 100
		}
		pct = strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', 2, 64), "0"), ".")
	}
	return tok, pct, true
}

type ctxReading struct {
	tokens int
	pct    string
}

// paneCtxParse is pane_ctx_parse.
func paneCtxParse(text string) *ctxReading {
	if statuslineAgentView(text) {
		return nil
	}
	var rows []string
	for _, l := range jsonval.PySplitlines(strings.ReplaceAll(text, " ", " ")) {
		if reCtxRow.MatchString(l) || reCtxBar.MatchString(l) { // # MUTATION-ANCHOR: 826-G03
			rows = append(rows, l)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	last := rows[len(rows)-1]
	m := reCtxNum.FindStringSubmatch(last)
	if m == nil {
		if tok, pct, ok := ctxBarReading(last); ok {
			return &ctxReading{tokens: tok, pct: pct}
		}
		return nil
	}
	mult := 1.0
	switch strings.ToLower(m[2]) {
	case "k":
		mult = 1000
	case "m":
		mult = 1000000
	}
	f, ok := jsonval.PyFloat(m[1])
	if !ok {
		return nil
	}
	r := &ctxReading{tokens: int(f * mult)}
	if u := reCtxUsed2.FindStringSubmatch(last); u != nil {
		r.pct = u[1]
	}
	return r
}

// paneCtxMany is pane_ctx_many: every pane read at once, so the whole status costs one timeout.
func (s *statusRun) paneCtxMany(panes []string) map[string]*ctxReading {
	set := map[string]bool{}
	for _, p := range panes {
		if p != "" {
			set[p] = true
		}
	}
	if len(set) == 0 {
		return map[string]*ctxReading{}
	}
	var list []string
	for p := range set {
		list = append(list, p)
	}
	sort.Strings(list)
	timeout := 2.0
	if v := s.getenv("HW_STATUS_CTX_TIMEOUT"); v != "" {
		if f, ok := jsonval.PyFloat(v); ok {
			timeout = f
		}
	}
	h := proc.HerdrClient{Getenv: s.getenv}
	res := make([]*ctxReading, len(list))
	proc.ForEachWide(proc.WarmWidth, len(list), func(i int) {
		p := list[i]
		if hcTerminal(p) { // an app terminal is in no `herdr agent read`: its screen is `hc read`, as hw receipt reads it (snapshot.go)
			if out, ok := hcOut(time.Duration(timeout*float64(time.Second)), "read", p, "--lines", "40"); ok { // MUTATION-ANCHOR: st-hc-ctx
				res[i] = paneCtxParse(out)
			}
			return
		}
		if out, ok := h.ReadPane(p, time.Duration(timeout*float64(time.Second))); ok { // # MUTATION-ANCHOR: 826-G04
			res[i] = paneCtxParse(out)
		}
	})
	m := map[string]*ctxReading{}
	for i, p := range list {
		m[p] = res[i]
	}
	return m
}

// ── the table (status_report_spaces, status_report_tasks) ────────────────────

func (a *app) reportSpaces(out *bufio.Writer, d *statusData) {
	pl := func(s string) { out.WriteString(s + "\n") }
	pl("\n" + a.CB + "spaces" + a.C0)
	if len(d.workspaces) == 0 {
		if d.herdrOK {
			pl("  " + a.CDim + "·" + a.C0 + " none")
		} else {
			pl("  " + a.CDim + "·" + a.C0 + " unknown — herdr unreachable")
		}
	}
	for _, w := range d.workspaces {
		label := "-"
		if jsonval.PyTruthy(w["label"]) {
			label = jsonval.PyStr(w["label"])
		}
		drift := ""
		if strings.Contains(label, ":") {
			drift = "  " + a.CWarn + "DRIFT" + a.C0 + " — legacy per-task workspace; expected a tab in the lane's bare-label space"
		}
		pl("  " + jsonval.PyStr(w["workspace_id"]) + "  " + label + drift)
	}
}

type orphanRec struct {
	key, workdir, run string
	turns             int
	at                float64
	hasAt             bool
	invoker           string
	noReport, hasEnv  bool
	execPane          string
	livePanes         []string
}

type cleanupRec struct {
	key, kind, id string
	panes         []string
}

func (s *statusRun) strOr(v any, def string) string {
	if jsonval.PyTruthy(v) {
		return jsonval.PyStr(v)
	}
	return def
}

func keyCell(key string) string {
	if utf8.RuneCountInString(key) < 38 {
		return jsonval.PyLjust(key, 38)
	}
	return key + "  "
}

// placementGone is _placement_gone.
func placementGone(here bool, ownTab, ownWs, ownHC string) string {
	switch {
	case ownHC != "": // an app run builds no tab or workspace: its record is <rundir>/hc, the terminal dispatch started
		return "app terminal " + ownHC + " closed"
	case ownTab != "":
		return "tab " + ownTab + " closed"
	case ownWs != "":
		return "workspace " + ownWs + " closed"
	case here:
		return "pane gone (--placement here)"
	}
	return "its placement record is gone, so what closed is not recorded"
}

// paneReadCmd is the command that prints a pane's screen: herdr's for a pane, hc's for an app terminal.
func paneReadCmd(pane string) string {
	if hcTerminal(pane) {
		return "hc read " + pane
	}
	return "herdr pane read " + pane
}

// hcTerminalsOf keeps the app terminals of a list of panes.
func hcTerminalsOf(panes []string) []string {
	var out []string
	for _, p := range panes {
		if hcTerminal(p) {
			out = append(out, p)
		}
	}
	return out
}

// orphanOf is orphan_of: finished, never reported, nothing running.
func orphanOf(newest *runRec, hasAgent bool) *orphanRec {
	if newest == nil || hasAgent || newest.report != runstate.None || newest.turns < 1 {
		return nil
	}
	return &orphanRec{run: newest.name, turns: newest.turns, at: newest.turnsAt, hasAt: newest.hasTurnsAt,
		invoker: newest.invoker, noReport: newest.noReport, hasEnv: newest.hasEnv, execPane: newest.execPane}
}

// unreportedRow is unreported_row.
func unreportedRow(newest *runRec) (string, []string, bool) {
	if newest == nil {
		return "", nil, false
	}
	cl, prior, n := newest.closed, newest.priorReported, newest.task
	var notes []string
	if prior != 0 && n > 1 { // # MUTATION-ANCHOR: 826-G06
		verb := "ended"
		if cl != nil {
			verb = "closed"
		}
		notes = append(notes, "task "+proc.Itoa(prior)+" reported, task "+proc.Itoa(n)+" "+verb+" before reporting")
	}
	if cl == nil {
		if len(notes) == 0 {
			return "", nil, false
		}
		return "finished, unreported", notes, true
	}
	when := "an unrecorded time"
	if cl.hasAt {
		when = jsonval.PyStrftimeDHM(cl.at)
	}
	if cl.legacy {
		notes = append(notes, "closed by hand: an `hw done` verification (receipt) at "+when+", and no report — read from the receipt, this run predates the closed-by-hand mark")
	} else {
		by := cl.by
		if by == "none" {
			by = "no flag"
		}
		after := "no report existed"
		if cl.reported {
			after = "after a report existed"
		}
		notes = append(notes, "closed by hand with `hw done` ("+by+") at "+when+", "+after)
	}
	notes = append(notes, "not a death: the task was closed on purpose without done-invoker — its work and engram findings may still be there")
	return "closed-unreported", notes, true // # MUTATION-ANCHOR: 826-G07
}

// orphanWhy is the package's orphanWhy, which knows only the panes that answered: a brainer's pane that could not be read is not gone.
func (s *statusRun) orphanWhy(o *orphanRec, live map[string]bool) string {
	unread := s.d.herdrUnread
	if hcTerminal(o.invoker) {
		unread = s.d.hcUnread
	}
	if unread != "" && o.hasEnv && !o.noReport && o.invoker != "" && !live[o.invoker] {
		return "whether its brainer's pane " + o.invoker + " is still open could not be read (" + unread + ")"
	}
	return orphanWhy(o, live)
}

// orphanWhy is orphan_why.
func orphanWhy(o *orphanRec, live map[string]bool) string {
	switch {
	case !o.hasEnv:
		return "no run env file, so hw cannot say whether it had a return channel at all"
	case o.noReport:
		return "this dispatch deliberately used --no-report (fire-and-forget), so no brainer report was requested"
	case o.invoker == "":
		return "no HW_INVOKER_PANE in its run env — done-invoker refuses at the gate (`no HW_INVOKER_PANE` in bin/done-invoker) and publishes nothing, so this was never the executor's to fix"
	case !live[o.invoker]:
		return "its brainer's pane " + o.invoker + " is gone, so done-invoker had nowhere to deliver"
	}
	return "its brainer " + o.invoker + " is still live, so nothing stopped it — done-invoker was simply never called"
}

// paneUnread is why a run with no live agent in the lists cannot be called gone: the backend that holds its pane could not be read.
// "" when it could, and for a run whose end is on disk (closed by hand) or that has no record.
func (d *statusData) paneUnread(key string, newest *runRec) string {
	switch {
	case newest == nil || newest.closed != nil:
		return ""
	case d.hcUnreadBy[key] != "":
		return d.hcUnreadBy[key]
	case newest.ownHC != "":
		return d.hcUnread
	}
	return d.herdrUnread
}

// cleanupBacklogOf is cleanup_backlog_of.
func cleanupBacklogOf(newest *runRec, hasAgent bool, live []jsonval.Jmap, ownTab, ownWs string) *cleanupRec {
	if newest == nil || !newest.done || hasAgent || len(live) == 0 {
		return nil
	}
	if l := newest.lease; l != nil && l.live {
		return nil
	}
	var panes []string
	for _, p := range live {
		if jsonval.PyTruthy(p["pane_id"]) {
			panes = append(panes, jsonval.PyStr(p["pane_id"]))
		}
	}
	switch {
	case ownTab != "":
		return &cleanupRec{kind: "tab", id: ownTab, panes: panes}
	case ownWs != "":
		return &cleanupRec{kind: "workspace", id: ownWs, panes: panes}
	}
	return nil
}

func eqStr(v any, s string) bool { x, ok := v.(string); return ok && x == s }

func (s *statusRun) reportTasks(out *bufio.Writer) (map[string]bool, []*orphanRec, []*cleanupRec) {
	c := s.colour
	d := s.d
	pl := func(line string) { out.WriteString(line + "\n") }
	pl("\n" + c.b + "tasks" + c.z)
	if len(d.tasks) == 0 {
		pl("  " + c.dim + "·" + c.z + " no work directories, no worktrees, no task panes")
	}
	limits := map[string]bool{}
	suppressed, closedDone, closedUnread := 0, 0, 0
	var orphans []*orphanRec
	var cleanupBacklog []*cleanupRec
	inScope := func(k string) bool { return s.project == "" || strings.HasPrefix(k, s.project+":") }

	// the agents a row names: agents_by_task first, then the agent of a live pane in its directory
	agentsOf := func(k string) []jsonval.Jmap {
		mine := append([]jsonval.Jmap(nil), d.agentsByTask[k]...)
		seen := map[string]bool{}
		for _, a := range mine {
			seen[jsonval.PyStr(a["pane_id"])] = true
		}
		for _, p := range d.panesByTask[k] {
			if a, ok := d.agentByPane[jsonval.PyStr(p["pane_id"])]; ok && jsonval.PyTruthy(a) && !seen[jsonval.PyStr(a["pane_id"])] {
				mine = append(mine, a)
				seen[jsonval.PyStr(a["pane_id"])] = true
			}
		}
		return mine
	}
	var ctxPanes []string
	for _, k := range d.taskOrder {
		if !inScope(k) {
			continue
		}
		if ags := agentsOf(k); len(ags) > 0 && jsonval.PyTruthy(ags[0]["pane_id"]) {
			ctxPanes = append(ctxPanes, jsonval.PyStr(ags[0]["pane_id"]))
		}
	}
	ctxByPane := map[string]*ctxReading{}
	if d.herdrOK {
		ctxByPane = s.paneCtxMany(ctxPanes)
	} else if hcPanes := hcTerminalsOf(ctxPanes); len(hcPanes) > 0 { // no herdr server (an app-only session): the app terminals are still readable
		ctxByPane = s.paneCtxMany(hcPanes)
	}
	ctxFresh := 150000
	if v := s.getenv("HW_CTX_PREFER_FRESH_TOKENS"); v != "" {
		if n, ok := jsonval.PyInt(v); ok {
			ctxFresh = n
		}
	}
	keys := append([]string(nil), d.taskOrder...)
	sort.Strings(keys)
	for _, key := range keys {
		if !inScope(key) {
			continue
		}
		t := d.tasks[key]
		wsv, hasWs := d.wsByLabel[key]
		ws := ""
		wsTruthy := hasWs && jsonval.PyTruthy(wsv)
		if hasWs {
			ws = jsonval.PyStr(wsv)
		}
		mine := agentsOf(key)
		livePanes := d.panesByTask[key]
		runs := s.rd.runsOf(t.workdir)
		var newest *runRec
		if len(runs) > 0 {
			newest = runs[0]
		}
		hereRun, runMode, ownTab, ownWs, ownHC := false, "", "", "", ""
		if newest != nil {
			hereRun, runMode, ownTab, ownWs, ownHC = newest.here, newest.mode, newest.ownTab, newest.ownWs, newest.ownHC
		}
		var dead []string
		if wsTruthy {
			dead = d.deadByWs[ws]
		}

		var tok jsonval.Jmap
		if len(mine) > 0 {
			tok = jsonval.PyDict(mine[0]["tokens"])
		} else {
			tok = jsonval.Jmap{}
		}
		doneStatus := tok["done_status"]
		doneState := tok["done_state"]
		doneTok := newest != nil && newest.report != runstate.None // no agent, no token: the newest run's disk answers
		blockedNow := newest != nil && newest.waiting
		if len(mine) > 0 {
			doneTok = eqStr(doneStatus, "done") || jsonval.PyTruthy(tok["hw_done"]) || jsonval.PyTruthy(tok["done"])
			blockedNow = eqStr(doneStatus, "blocked") || newest.blockedTruthy()
		}
		doneNewest := newest != nil && newest.done
		turnEnded := eqStr(tok["turn_state"], "ended_unreported")
		turnAt := s.strOr(tok["turn_ended_at"], "?")
		turns := s.strOr(tok["turns"], "?")
		unread := ""
		if len(mine) == 0 {
			unread = d.paneUnread(key, newest)
		}
		gone := placementGone(hereRun, ownTab, ownWs, ownHC)
		if unread != "" {
			gone = "pane could not be read (" + unread + ")"
		}
		orph := orphanOf(newest, len(mine) > 0 || unread != "")
		if orph != nil {
			orph.key = key
			orph.workdir = t.workdir
			for _, p := range livePanes {
				orph.livePanes = append(orph.livePanes, pyStrOrEmpty(p["pane_id"]))
			}
			orphans = append(orphans, orph)
		}
		if cl := cleanupBacklogOf(newest, len(mine) > 0 || unread != "", livePanes, ownTab, ownWs); cl != nil {
			cl.key = key
			cleanupBacklog = append(cleanupBacklog, cl)
		}

		var notes []string
		var chain *leaseInfo
		if newest != nil {
			chain = newest.lease
		}
		var mark, state, tint string
		var a jsonval.Jmap
		if len(mine) > 0 {
			a = mine[0]
		}
		aPane := func() string { // (a or {}).get("pane_id") or "<pane>"
			if a != nil && jsonval.PyTruthy(a["pane_id"]) {
				return jsonval.PyStr(a["pane_id"])
			}
			return "<pane>"
		}
		keyArg := strings.Replace(key, ":", " ", 1)
		if len(mine) > 0 || len(livePanes) > 0 {
			mark, state, tint = "●", "process-live", c.ok
			var detail string
			if a != nil {
				agentStatus := s.strOr(a["agent_status"], "unknown")
				switch agentStatus {
				case "working", "retry":
					state = "working"
				case "idle", "done":
					state = "idle"
				case "blocked":
					mark, state, tint = "!", "waiting on a prompt", c.warn
				}
				detail = s.strOr(a["agent"], "agent") + " " + agentStatus + " in " + jsonval.PyStr(a["pane_id"])
			} else {
				var ids []string
				for _, p := range livePanes {
					ids = append(ids, jsonval.PyStr(p["pane_id"]))
				}
				detail = "pane " + strings.Join(ids, ", ") + " live, no agent detected in it"
				if unread != "" {
					detail = "pane " + strings.Join(ids, ", ") + " live; whether an agent is in it could not be read (" + unread + ")"
				}
			}
			if !wsTruthy {
				switch {
				case ownTab != "":
					detail += " (tab " + ownTab + " in the lane's space — a tab has no workspace of its own, by design)"
				case hereRun:
					detail += " (--placement here: no space of its own, by design)"
				case runMode == "tab":
					detail += " (a tab in the lane's space, not a workspace of its own)"
				default:
					detail += " (no workspace of its own, and no --placement here record either)"
				}
			}
			notes = append(notes, detail)
			if newest != nil && newest.modelRunning != "" {
				mv := newest.modelVerdict
				if strings.HasPrefix(mv, "DIVERGENCE") {
					notes = append(notes, "model "+newest.modelRunning+" — "+mv)
					limits["model"] = true
				} else {
					notes = append(notes, "model "+newest.modelRunning+" (measured)")
				}
			}
			if len(dead) > 0 {
				notes = append(notes, "another pane in "+ws+" exited: "+strings.Join(dead, ", "))
			}
			// the hold, not the ask_seq token: the token outlives an answered ask
			waiting, askNote := "", ""
			if newest != nil && a != nil {
				waiting, askNote = s.holdOf(newest, jsonval.PyStr(a["pane_id"]), s.strOr(tok["ask_seq"], ""))
			}
			if askNote != "" {
				notes = append(notes, askNote)
			}
			if a != nil {
				if cr, in := ctxByPane[jsonval.PyStr(a["pane_id"])]; in {
					if cr == nil {
						notes = append(notes, "context: not measured (unreadable, no statusline, or timed out) — not a fresh session")
					} else {
						n := "context " + proc.Itoa(cr.tokens) + " tokens used"
						if cr.pct != "" {
							n += " (" + cr.pct + "% of the window)"
						}
						if cr.tokens > ctxFresh { // # MUTATION-ANCHOR: 826-G08
							n += " → prefer a fresh executor over hw next or a ruling"
						}
						notes = append(notes, n)
					}
				}
			}
			rundir := ""
			if newest != nil {
				rundir = newest.dir
			}
			if nr, oldest := pendingRulingsOf(rundir); nr != 0 { // # MUTATION-ANCHOR: 826-G09
				age := 0
				if oldest != 0 {
					age = int(statusNow(s.getenv) - oldest)
					if age < 0 {
						age = 0
					}
				}
				var human string
				switch {
				case age < 120:
					human = proc.Itoa(age) + "s"
				case age < 7200:
					human = proc.Itoa(age/60) + " min"
				default:
					human = proc.Itoa(age/3600) + " h"
				}
				plural := "s"
				if nr == 1 {
					plural = ""
				}
				notes = append(notes, proc.Itoa(nr)+" ruling"+plural+" queued, not delivered — oldest "+human+" old; it lands at the executor's next turn end")
			}
			stranded := turnEnded && eqStr(doneState, "undelivered") && !doneNewest
			strandNote := func() {
				notes = append(notes, "turn "+turns+" ended "+turnAt+" and the delivery had already failed — nothing in that pane is going to retry it")
				notes = append(notes, "ENDED AND NEVER REPORTED: read its tokens (sum/sum2/…) and its engram observations, then `hw done` it. A larger budget answers a question nobody is asking — the work finished, the delivery did not")
				limits["turn"] = true
			}
			switch {
			case newest != nil && newest.reopened: // # MUTATION-ANCHOR: 826-G35
				mark, state, tint = "●", "reopened", c.ok
				notes = append(notes, "reopened by hw revive after reporting done — a new done-invoker is expected, without --retask")
			case newest != nil && newest.resumed:
				mark, state, tint = "●", "resumed", c.ok
				notes = append(notes, "resumed by hw ruling after a BLOCKED report — same task, same session; a new done-invoker is expected")
			case (doneTok || doneNewest) && !blockedNow: // # MUTATION-ANCHOR: 826-G22
				if eqStr(doneState, "undelivered") && !doneNewest {
					if stranded {
						mark, state, tint = "!", "done-STRANDED", c.warn
					} else {
						mark, state, tint = "!", "done-NOT-delivered", c.warn
					}
				} else if reportUnconfirmed(newest) {
					mark, state, tint = "!", "reported-UNCONFIRMED", c.warn
					notes = append(notes, unconfirmedNote)
				} else {
					mark, state, tint = "✓", "reported-done", c.ok
					if chain != nil && chain.live {
						state = "chaining-retained"
					} else if chain != nil && chain.expired {
						mark, state, tint = "!", "chaining-expired", c.warn
					}
				}
				switch {
				case chain != nil && chain.live:
					notes = append(notes, "reported done; chaining retention is LIVE until "+leaseVal(chain, "until_h", "?")+" — holder "+leaseVal(chain, "holder", "?")+": "+leaseVal(chain, "reason", "?"))
				case chain != nil && chain.expired:
					notes = append(notes, "reported done; chaining lease EXPIRED, cleanup="+leaseVal(chain, "cleanup", "pending"))
				default:
					notes = append(notes, "reported done, pane still open")
				}
				if stranded {
					strandNote()
				}
			case blockedNow:
				switch {
				case eqStr(doneState, "undelivered") && !doneNewest:
					if stranded {
						mark, state, tint = "!", "blocked-STRANDED", c.warn
					} else {
						mark, state, tint = "!", "blocked-NOT-delivered", c.warn
					}
				case newest.blockedTruthy():
					mark, state, tint = "!", "blocked-waiting", c.warn
				default:
					mark, state, tint = "!", "reported-blocked", c.warn
				}
				if state == "blocked-waiting" {
					hours := blockedWaitHours(s.getenv)
					until := float64(newest.blockedSince + hours*3600)
					notes = append(notes, "reported BLOCKED and is WAITING for a ruling since "+jsonval.PyStrftimeDHM(float64(newest.blockedSince))+" — pane and session kept")
					notes = append(notes, "answer it: `hw ruling "+aPane()+" \"<the unblock>\"` resumes the same task; `hw done "+keyArg+" --blocked` closes it; `hw reap --apply` closes it unanswered after "+jsonval.PyStrftimeDHM(until)+" (HW_BLOCKED_WAIT_HOURS="+proc.Itoa(hours)+")")
				} else {
					notes = append(notes, "reported BLOCKED and stopped, pane still open")
				}
				if stranded {
					strandNote()
				}
			case turnEnded: // # MUTATION-ANCHOR: 826-G20
				status := ""
				if a != nil {
					status = s.strOr(a["agent_status"], "")
				}
				switch status {
				case "", "idle", "done", "unknown":
					mark, state, tint = "!", "idle, silent", c.warn
					notes = append(notes, "turn "+turns+" ended "+turnAt+" and done-invoker was never called")
					notes = append(notes, "idle and silent — that is not failed and not done; read its engram findings or ask it in its pane")
					limits["turn"] = true
				default:
					notes = append(notes, "turn "+turns+" ended "+turnAt+" unreported, and it is "+status+" again since")
				}
			case orph != nil: // # MUTATION-ANCHOR: 826-G21
				mark, state, tint = "!", "finished, unreported", c.warn
				notes = append(notes, "its agent is gone and the pane is a bare shell — see `finished, never reported` below")
				limits["orphan"] = true
				if st, ns, ok := unreportedRow(newest); ok {
					state = st
					notes = append(notes, ns...)
				}
			}
			// a resumed or reopened run that is idle and waits reads its wait, as the cockpit does; its note stays
			wait := waiting
			if wait == "" && eqStr(tok["turn_state"], "ended_awaiting_child") && jsonval.PyTruthy(tok["children_running"]) {
				wait = "working"
			}
			if wait != "" && a != nil && (state == "resumed" || state == "reopened") {
				if st := s.strOr(a["agent_status"], ""); st == "idle" || st == "done" {
					state = "idle"
				}
			}
			if state == "idle" && newest != nil && newest.stalledSince != 0 { // MUTATION-ANCHOR: s6-st-working (a working pane is never STALLED: a long turn is work, t4d2)
				mark, state, tint = "!", "STALLED since "+time.Unix(int64(newest.stalledSince), 0).Format("15:04"), c.warn
				notes = append(notes, "its last turn ended legally (a background child, a reply to its ask, a human-boundary) and no new turn came in "+proc.Itoa(int(math.Floor((statusNow(s.getenv)-newest.stalledSince)/60)))+" min (the brainer was alerted once by bin/stall-watch; HW_STALL_MIN changes the threshold)")
				notes = append(notes, "look at: `"+paneReadCmd(aPane())+"` (what it waits on), `setup/heavy --status` (a long heavy run is legitimate); then `hw ruling "+aPane()+" \"<the unblock>\"` or `hw done "+keyArg+"`")
				limits["stalled"] = true
			}
			if state == "working" && newest != nil && t.workdir != "" { // # MUTATION-ANCHOR: 826-G19
				mins := s.rd.staleMinutes(s.getenv)
				if q := staleOf(newest, t.workdir, statusNow(s.getenv), mins); q != nil {
					mark, state, tint = "!", "STALE", c.warn
					notes = append(notes, "working by herdr's word, but no turn end, file change or new process for "+proc.Itoa(int(math.Floor(q.quiet/60)))+" min (last sign: "+q.what+" at "+jsonval.PyStrftimeDHM(q.at)+"); threshold "+jsonval.PyG(mins)+" min, HW_STALE_MINUTES changes it")
					notes = append(notes, lastToolCall(newest.dir, s.getenv("HOME"), s.getenv("CLAUDE_CONFIG_DIR"))+" — `"+paneReadCmd(aPane())+"` shows its screen, `hw log "+keyArg+"` what was said")
					limits["stale"] = true
				}
			}
			// after STALLED: a stall during a wait stays visible. The order of the two is the cockpit's: an ask before a child
			switch {
			case state != "idle" || wait == "":
			case wait == "working":
				state = wait
			default:
				mark, state, tint = "!", wait, c.warn
			}
		} else if unread != "" && !blockedNow && !doneTok {
			mark, state, tint = "?", "unknown", c.warn
			notes = append(notes, "its "+gone+": that is not the same as gone")
		} else if unread == "" && wsTruthy && len(dead) > 0 { // # MUTATION-ANCHOR: 826-G10
			mark, state, tint = "✗", "DIED", c.err
			notes = append(notes, "space "+ws+" is open with no agent, and "+strings.Join(dead, ", ")+" exited")
			notes = append(notes, "herdr reports no exit code, so this says died, not failed")
			limits["exit"] = true
		} else if unread == "" && wsTruthy { // # MUTATION-ANCHOR: 826-G23
			mark, state, tint = "!", "no agent", c.warn
			notes = append(notes, "space "+ws+" is open but nothing in it is an agent — never started, or released")
		} else if newest != nil && newest.reopened { // # MUTATION-ANCHOR: 826-G36
			mark, state, tint = "!", "reopened, gone", c.warn
			notes = append(notes, "hw revive reopened this run and its pane is gone with no new report — `hw done` it, or `hw revive` it again")
		} else if blockedNow {
			mark, state, tint = "!", "blocked", c.warn
			notes = append(notes, "the executor reported BLOCKED and stopped, and its "+gone)
		} else if doneTok {
			mark, state, tint = "✓", "done", c.ok
			notes = append(notes, "reported done, "+gone)
			if reportUnconfirmed(newest) {
				mark, state, tint = "!", "reported-UNCONFIRMED", c.warn
				notes = append(notes, unconfirmedNote)
			}
		} else if orph != nil {
			mark, state, tint = "!", "finished, unreported", c.warn
			notes = append(notes, "its "+gone+" and no turn since — see `finished, never reported` below")
			limits["orphan"] = true
			if st, ns, ok := unreportedRow(newest); ok {
				state = st
				notes = append(notes, ns...)
			}
		} else if newest != nil && newest.turns < 1 && d.hasSession && newest.hasStarted && newest.started >= d.sessionStart {
			var ur []string
			urState, ok := "", false
			if newest.closed != nil { // # MUTATION-ANCHOR: 826-G11
				urState, ur, ok = unreportedRow(newest)
			}
			if ok {
				mark, state, tint = "!", urState, c.warn
				notes = append(notes, "its "+gone+", and no turn end was ever recorded")
				notes = append(notes, ur...)
				limits["first-turn"] = true
			} else {
				mark, state, tint = "✗", "DIED-BEFORE-FIRST-TURN", c.err
				notes = append(notes, "its "+gone+", and no turn end was ever recorded — it died or was closed before finishing one (`hw done` closes a task without a report too, and leaves no mark of it)")
				notes = append(notes, "look at: `hw log "+keyArg+"`, its engram findings, .hw/"+newest.name+"/ in its work directory; if it was closed on purpose, `hw done` leaves this row in place for the rest of this herdr session; otherwise dispatch it again")
				limits["first-turn"] = true
			}
		} else {
			mark, state, tint = "?", "no information", c.dim
			switch {
			case !d.hasSession:
				notes = append(notes, "no space, no done marker, and hw could not read the herdr session's start time — the backlog's silence proves nothing")
				limits["session"] = true
			case newest == nil || !newest.hasStarted:
				notes = append(notes, "no space, no done marker, and no .hw run record — nothing places this task in time, so the backlog cannot answer for it")
				limits["session"] = true
			case newest.started < d.sessionStart:
				notes = append(notes, "last run started "+jsonval.PyStrftimeDHM(newest.started)+", before this herdr session began "+jsonval.PyStrftimeDHM(d.sessionStart))
				notes = append(notes, "the pane_exited backlog is per session, so it holds nothing about this task")
				limits["session"] = true
			case hereRun:
				notes = append(notes, "a --placement here run, so it never had a space of its own — and no live pane is in its work directory")
				notes = append(notes, "it ended without reporting: no done marker, and nothing left to ask")
			default:
				what := "space"
				if ownTab != "" {
					what = "tab " + ownTab
				} else if ownWs != "" {
					what = "workspace " + ownWs
				}
				notes = append(notes, "started in this herdr session, and its "+what+" is gone with no done marker — closed without reporting")
				if ownTab != "" {
					notes = append(notes, s.deliveryFact(t.project, t.task))
				}
			}
		}

		if state == "no information" && !s.all { // # MUTATION-ANCHOR: 826-G16
			suppressed++
			continue
		}
		// reported and closed: counted, unless something in it still asks for a person
		blockedClosed := newest != nil && jsonval.PyIsFile(filepath.Join(runstate.Dir(newest.dir, newest.task), "blocked-closed"))
		asks := newest.blockedTruthy() || blockedClosed || (newest != nil && !newest.done) || (chain != nil && chain.expired && !leaseCleaned(chain))
		if state == "done" && !asks && !s.all {
			closedDone++
			if unread != "" {
				closedUnread++
			}
			continue
		}
		counts := []string{s.shape(t.project, t.workdir)}
		if t.workdir != "" {
			word := "runs"
			if len(runs) == 1 {
				word = "run"
			}
			counts = append(counts, proc.Itoa(len(runs))+" "+word)
			if newest != nil && newest.task > 1 {
				counts = append(counts, "task "+proc.Itoa(newest.task))
			}
		}
		pl("  " + tint + mark + c.z + " " + keyCell(key) + tint + jsonval.PyLjust(state, 16) + c.z + "  " + c.dim + strings.Join(counts, " · ") + c.z)
		for _, n := range notes {
			pl("      " + c.dim + n + c.z)
		}
	}
	if suppressed > 0 {
		pl("  " + c.dim + "·" + c.z + " " + proc.Itoa(suppressed) + " older task(s) with no information, hidden — run " + c.dim + "hw status --all" + c.z + " for them")
	}
	if closedUnread > 0 {
		pl("  " + c.dim + "·" + c.z + " " + proc.Itoa(closedUnread) + " of the reported task(s) below may still have a pane open: it could not be read")
	}
	if closedDone > 0 {
		pl("  " + c.dim + "·" + c.z + " " + proc.Itoa(closedDone) + " reported and closed task(s), hidden — run " + c.dim + "hw status --all" + c.z + " for them")
	}
	return limits, orphans, cleanupBacklog
}

func pyStrOrEmpty(v any) string {
	if !jsonval.PyTruthy(v) {
		return ""
	}
	return jsonval.PyStr(v)
}

func leaseVal(l *leaseInfo, k, def string) string {
	if v, ok := l.vals[k]; ok {
		return v
	}
	return def
}

const unconfirmedNote = "its report was not confirmed delivered — it may be with the brainer; the outbox flush settles it"

func reportUnconfirmed(newest *runRec) bool {
	return newest != nil && (newest.report == runstate.Held || newest.report == runstate.Queued || newest.report == runstate.Uncertain)
}

var reHoldID = regexp.MustCompile(`^(.*?)(?::t[0-9]+)?:(ask|challenge|secret):([1-9][0-9]*):reply$`)

// holdOf is what the holds of the run's current task say: the state of an idle row ("" when no hold is valid for this pane, by the
// same validator and the same pick as the turn end) and the note naming the newest ask still owed, delivered or not.
func (s *statusRun) holdOf(newest *runRec, pane, askSeq string) (waiting, note string) {
	dir := runstate.Dir(newest.dir, newest.task)
	files, _ := filepath.Glob(brEscapeGlob(dir) + "/pending-reply-*")
	var latest time.Time
	for _, f := range files {
		body, _ := readText(f)
		facts := map[string]string{}
		for _, l := range strings.Split(body, "\n") {
			k, v, _ := strings.Cut(l, "=")
			facts[k] = v
		}
		m := reHoldID.FindStringSubmatch(facts["logical_id"])
		st, err := os.Stat(f)
		if m == nil || m[1] != newest.name || err != nil || st.ModTime().Before(latest) {
			continue
		}
		latest = st.ModTime()
		seq := m[3] + "/3"
		if strings.HasPrefix(askSeq, m[3]+"/") {
			seq = askSeq
		}
		state := "undelivered"
		if facts["state"] == "delivered" {
			state = "delivered"
		}
		note = m[2] + " " + seq + " " + state
	}
	if len(files) == 0 {
		return "", note
	}
	bin := filepath.Join((&t3{app: s.app}).binDir(), "holdfacts")
	vendor := s.rd.envField(newest.dir, "HW_EXECUTOR_VENDOR")
	hold := pendingReply(dir, func(f string) bool {
		return exec.Command(bin, "check", f, "--run", newest.name, "--pane", pane, "--vendor", vendor).Run() == nil
	})
	switch intent, _, _ := strings.Cut(hold, "\t"); intent {
	case "answer":
		waiting = "waiting-answer"
	case "ruling":
		waiting = "waiting-ruling"
	}
	return waiting, note
}

// leaseCleaned: the lease's cleanup proved the pane is gone, so an expired one asks nothing any more.
func leaseCleaned(l *leaseInfo) bool {
	v := leaseVal(l, "cleanup", "")
	return v == paneClosed || v == paneNotOwned
}

// ── the sections after the table ─────────────────────────────────────────────

func (s *statusRun) reportCleanup(out *bufio.Writer, backlog []*cleanupRec) {
	if len(backlog) == 0 {
		return
	}
	c := s.colour
	pl := func(l string) { out.WriteString(l + "\n") }
	pl("\n" + c.b + "reported done, not closed" + c.z + "  " + c.dim + "— cleanup backlog; every row has a durable done marker" + c.z)
	for _, b := range backlog {
		panes := "no listed pane"
		if len(b.panes) > 0 {
			panes = strings.Join(b.panes, ", ")
		}
		command := strings.Replace(b.key, ":", " ", 1)
		pl("  " + c.warn + "!" + c.z + " " + keyCell(b.key) + c.warn + b.kind + " " + b.id + " still exists" + c.z)
		pl("      " + c.dim + "pane(s): " + panes + "; close this one with `hw done " + command + "`" + c.z)
	}
	pl("  " + c.dim + "·" + c.z + " " + c.dim + "batch recovery: `hw sweep --apply` closes only owned tabs/workspaces whose current task has a done marker" + c.z)
	pl("  " + c.dim + "·" + c.z + " " + c.dim + "finished-unreported panes are excluded by that marker gate and are never touched" + c.z)
}

func (s *statusRun) reportOrphans(out *bufio.Writer, orphans []*orphanRec) {
	if len(orphans) == 0 {
		return
	}
	c := s.colour
	pl := func(l string) { out.WriteString(l + "\n") }
	live := s.livePanes()
	pl("\n" + c.b + "finished, never reported" + c.z + "  " + c.dim + "— the turn ended, the agent is gone, no brainer was told" + c.z)
	sorted := append([]*orphanRec(nil), orphans...)
	sort.SliceStable(sorted, func(i, j int) bool { return atKey(sorted[i]) > atKey(sorted[j]) })
	for _, o := range sorted {
		when := "at an unrecorded time"
		if o.hasAt && o.at != 0 {
			when = jsonval.PyStrftimeDHM(o.at)
		}
		word := "turns"
		if o.turns == 1 {
			word = "turn"
		}
		pl("  " + c.warn + "!" + c.z + " " + keyCell(o.key) + c.warn + jsonval.PyLjust(proc.Itoa(o.turns)+" "+word+", last ended "+when, 16) + c.z)
		pl("      " + c.dim + "why it never reported: " + s.orphanWhy(o, live) + c.z)
		var alive []string
		for _, p := range o.livePanes {
			if p != "" {
				alive = append(alive, p)
			}
		}
		switch {
		case len(alive) > 0:
			pl("      " + c.dim + "report: pane " + strings.Join(alive, ", ") + " is still open — the summary it could not send is in that pane" + c.z)
		case o.execPane != "":
			pl("      " + c.dim + "report: its pane " + o.execPane + " (from receipt.jsonl) is gone and no session id was recorded, so the pane copy is lost" + c.z)
		default:
			pl("      " + c.dim + "report: no pane, and no pane recorded in receipt.jsonl" + c.z)
		}
		lane := strings.SplitN(o.key, ":", 2)[0]
		engram, ok := s.d.engramByLane[lane]
		if !ok {
			engram = lane
		}
		pl("      " + c.dim + "also: " + s.shape(lane, o.workdir) + " in " + o.workdir + ", and whatever it saved to engram under `" + engram + "`" + c.z)
	}
	pl("  " + c.dim + "·" + c.z + " " + c.dim + "recover or drop each one, then `hw done <lane> <task>` takes it off the board" + c.z)
}

func atKey(o *orphanRec) float64 {
	if !o.hasAt {
		return 0
	}
	return o.at
}

// writeOrphansJSON is the machine-readable copy of that queue, for the brainer's
// SessionStart (setup/guards/lane_housekeeping.py).
func (s *statusRun) writeOrphansJSON(path string, orphans []*orphanRec) {
	if !s.d.herdrOK { // same reason as orphanLines
		orphans = nil
	}
	live := s.livePanes()
	var list []jsonval.JmapOrdered
	for _, o := range orphans {
		var at any
		if o.hasAt {
			at = o.at
		}
		list = append(list, jsonval.JmapOrdered{{K: "key", V: o.key}, {K: "at", V: at}, {K: "turns", V: o.turns}, {K: "why", V: s.orphanWhy(o, live)}})
	}
	body := jsonval.PyJSONDump(list)
	if list == nil {
		body = "[]"
	}
	os.WriteFile(path, []byte(body), 0o666)
}

func (s *statusRun) reportCaveats(out *bufio.Writer, limits map[string]bool) {
	c := s.colour
	pl := func(l string) { out.WriteString(l + "\n") }
	dim := func(l string) { pl("      " + c.dim + l + c.z) }
	if !s.d.herdrOK {
		pl("\n  " + c.warn + "!" + c.z + " herdr is unreachable, so every row above is disk evidence only:")
		dim("a done marker still means done; nothing else on this list means anything")
	} else if len(limits) > 0 {
		pl("\n  " + c.dim + "what this cannot tell you" + c.z)
		if limits["exit"] {
			dim("pane_exited carries a pane id and nothing else — no exit code, and a dead")
			dim("pane returns null from `pane get`. A DIED row means the process is gone.")
			dim("Whether it succeeded, failed or was killed is not recorded anywhere.")
		}
		if limits["session"] {
			dim("the event backlog starts when the herdr server does. For a task older")
			dim("than that, hw says `no information` rather than reporting it as fine.")
		}
		if limits["orphan"] {
			dim("`finished, unreported` is three disk facts agreeing: no done marker, at least")
			dim("one turn END watched by the harness, and no live agent. It cannot tell a task")
			dim("that finished from one killed after a turn — a Stop hook never could. What it")
			dim("does establish is that nothing is running and nobody was told.")
		}
		if limits["stale"] {
			dim("`STALE` is computed when you read it, from the last turn end, the run's")
			dim("state files, the newest file in its work directory and the newest process")
			dim("started there. herdr exposes no last-output time, so pane output is not a")
			dim("signal, and one long step (a test run that started earlier) is not seen.")
		}
		if limits["stalled"] {
			dim("`STALLED` is bin/stall-watch's marker: the last turn ended legally (a background")
			dim("child, a reply to its ask, a human-boundary) and no new turn came in HW_STALL_MIN")
			dim("minutes. It cannot tell a long legitimate wait from one that never ends, and it")
			dim("clears at the next turn END, not at the next turn's start.")
		}
		if limits["first-turn"] {
			dim("`DIED-BEFORE-FIRST-TURN` is: started in this herdr session, pane gone, no done")
			dim("marker, no turn end ever counted. A `hw done` with no report reads the same.")
		}
		if limits["model"] {
			dim("`model` is what the executor's own session record says answered, read at")
			dim("launch. A divergence is against what hw handed the vendor (the lane's pin")
			dim("when there is one). It is not re-read afterwards: `/model` inside the pane")
			dim("changes what runs and this row will not know.")
		}
		if limits["turn"] {
			dim("`idle, silent` comes from the agent's turn-end adapter, which fires at the end")
			dim("of a TURN. It cannot tell a finished task from a finished turn, so it says")
			dim("only that the turn ended and done-invoker was not called. The executor may")
			dim("be waiting on an ask-invoker reply, or thinking, or quietly finished.")
			dim("`done-STRANDED` / `blocked-STRANDED` is the OTHER shape and it is not")
			dim("ambiguous: the executor DID publish a report, the delivery did NOT land,")
			dim("and its turn is over — so nothing inside that pane is going to retry it.")
			dim("`hw wait` on such a pane exits 7 without starting a wait, for the same")
			dim("reason: no budget reaches idle from there.")
		}
	}
	pl("")
	pl("  " + c.dim + "restarting herdr? use `herdr update --handoff` — it keeps pane processes alive" + c.z)
	pl("  " + c.dim + "(environment, dev servers and --model intact). A cold restart resumes the" + c.z)
	pl("  " + c.dim + "agents only, from .hw/<run>/env; the dev servers come back as bare shells." + c.z)
	pl("")
}

// closeBrowsersOverCap is the browser size cap (HW_BROWSER_MAX_MB, default 4096): a run whose attributable browsers hold more resident
// memory than that is closed here, by the same code as `browser-close --run <run> --max-rss-mb`, and printed as BLOCKED; the run leaves
// byRun. There is no daemon: `hw status` is the one place that already reads every run's browsers, so it is the sample (MEASURED
// 2026-12-04: a Chrome for Testing held 19.84 GB until the Mac asked the operator to quit apps). Not under HW_CORE_READONLY.
func (s *statusRun) closeBrowsersOverCap(out *bufio.Writer, byRun map[string][]brBrowser) {
	if s.getenv("HW_CORE_READONLY") != "" {
		return
	}
	h := bcHost()
	maxMB := brMaxMB(s.getenv)
	var runs []string
	for run, bs := range byRun {
		if h.browserKB(bs) > maxMB*1024 {
			runs = append(runs, run)
		}
	}
	sort.Strings(runs)
	c := s.colour
	for i, run := range runs {
		rep, kb, _, err := h.closeOverCap(run, maxMB*1024, 3*time.Second)
		if err != nil || kb <= maxMB*1024 {
			continue
		}
		if i == 0 {
			out.WriteString("\n" + c.b + "browsers over the size cap" + c.z + "  " + c.dim + "— closed; the run is BLOCKED" + c.z + "\n")
		}
		out.WriteString("  " + c.err + "!" + c.z + " run " + run + ": " + c.warn + "BLOCKED" + c.z + " — its browsers held " + strconv.Itoa(kb/1024) + " MB, over the " + strconv.Itoa(maxMB) + " MB cap; ")
		if len(rep.survived) > 0 {
			out.WriteString("a browser outlived SIGTERM and SIGKILL: browser-close --run " + run + "\n")
			continue
		}
		delete(byRun, run)
		out.WriteString("closed (" + strconv.Itoa(len(rep.closed)) + " browser stack(s)); its executor must report blocked, not relaunch\n")
	}
}

// reportBrowsers names a browser that is still alive for a run that is already closed — the 1d22h case of 2026-11-05. A browser
// is attributed to a run by the marker in its environment (browser_reap.go); the run counts as closed when its done marker
// or closed-by-hand mark is on disk, or when no work directory on the board holds a run directory of that name any more, and in
// both cases only when no non-browser process of the run is alive. A run that is still open is never listed: its browsers are its own. Prints nothing when there is nothing to say.
func (s *statusRun) reportBrowsers(out *bufio.Writer, byRun map[string][]brBrowser, err error) {
	if err != nil || len(byRun) == 0 {
		return
	}
	s.closeBrowsersOverCap(out, byRun)
	if len(byRun) == 0 {
		return
	}
	closed := map[string]string{}
	known := map[string]bool{}
	for _, t := range s.d.tasks {
		for _, r := range s.rd.runsOf(t.workdir) {
			known[r.name] = true
			switch {
			case r.done:
				closed[r.name] = "it has a done marker"
			case r.closed != nil:
				closed[r.name] = "it was closed by hand"
			}
		}
	}
	var runs, names []string
	for run := range byRun { // an open run is never reported: only a closed or an unknown one needs the answer
		if _, ok := closed[run]; ok || !known[run] {
			names = append(names, run)
		}
	}
	if len(names) == 0 {
		return
	}
	alive := bcHost().runsAlive(names) // one read of the process table for every run
	for _, run := range names {
		if alive[run] { // a reported run whose executor still sits in its pane has live browsers of its own
			continue
		}
		if _, ok := closed[run]; !ok {
			closed[run] = "no work directory on the board holds its run directory any more"
		}
		runs = append(runs, run)
	}
	if len(runs) == 0 {
		return
	}
	sort.Strings(runs)
	c := s.colour
	pl := func(l string) { out.WriteString(l + "\n") }
	pl("\n" + c.b + "browsers alive for closed runs" + c.z + "  " + c.dim + "— a close should have taken them with it" + c.z)
	for _, run := range runs {
		for _, b := range byRun[run] {
			if !b.root {
				continue
			}
			pl("  " + c.warn + "!" + c.z + " run " + run + ": " + c.warn + brLine(b) + c.z)
		}
		pl("      " + c.dim + closed[run] + "; close them with `browser-close --run " + run + "`" + c.z)
	}
}
