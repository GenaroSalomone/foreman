package main

// stall-watch in Go (bin/stall-watch): the timer for an executor that ended its turn legally and went quiet. `hw executor-turn-end`
// (t3_stall.go) starts one, detached, at each such turn end. It sleeps HW_STALL_POLL seconds at a time and ends silently when the
// wait is over (a new turn, the task reported, the pane gone); still the same turn after HW_STALL_MIN minutes it writes the
// `stalled` marker, one line in the alerts log and, with HW_INVOKER_PANE set, a `channel-send --report` to that pane. ONE alert
// per stall: the marker names the turn it alerted for. The reasons it exists are the bash header's, kept in bin/stall-watch.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const swPiJobsEnv = "HW_STALL_PI_JOBS" // adapter PID followed by the job IDs named at this turn end

const swChildWaitEnv = "HW_STALL_CHILD_WAIT" // "1" when the turn ended on a background child

var swSlotRe = regexp.MustCompile(`^heavy\.lock(\.[0-9]+)?$`)

var swLiveRe = regexp.MustCompile(`"state": *"live"`)

// swDigits is `tr -dc '0-9'`: every digit of the file, in order, and nothing else; "" when it cannot be read.
func swDigits(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var d []byte
	for _, c := range b {
		if c >= '0' && c <= '9' {
			d = append(d, c)
		}
	}
	return string(d)
}

// swInt is bash's `$(( x ))` for the settings: a number, or 0 for what is not one (an unset name evaluates to 0).
func swInt(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// swTaskDir is the current task's dir: the run dir, or t<N> from task 2 on.
func swTaskDir(state string) string {
	switch n := swDigits(state + "/task"); n {
	case "", "0", "1":
		return state
	default:
		return state + "/t" + n
	}
}

// swReported is `reported`: `done` in the current task's dir (the run dir, or t<N> from task 2 on) and no `reopened` beside it.
func swReported(state string) bool {
	dir := swTaskDir(state)
	_, errDone := os.Stat(dir + "/done")
	_, errReopened := os.Stat(dir + "/reopened")
	return errDone == nil && errReopened != nil // MUTATION-ANCHOR: s6-sw-reopened
}

var swWorkingRe = regexp.MustCompile(`"(agent_status|state)": *"(working|retry)"`)

// swPaneState is `pane_alive` plus the pane's live agent state: herdr's agent get for HERDR_PANE_ID; with only an hc terminal, hc's
// state is live. No hc to ask is not "gone". working is the same word `hw status` calls working (herdr agent_status working|retry; hc
// status.state working): a pane that is working is no stall.
func swPaneState(w *wenv) (alive, working bool) {
	pane, hcID := w.getenv("HERDR_PANE_ID"), w.getenv("HC_TERMINAL_ID")
	if pane == "" && hcID != "" {
		if _, err := exec.LookPath("hc"); err != nil {
			return true, false
		}
		out, err := exec.Command("hc", "get", hcID, "--json").Output()
		return err == nil && swLiveRe.Match(out), swWorkingRe.Match(out)
	}
	if pane == "" {
		return true, false
	}
	out, err := exec.Command("herdr", "agent", "get", pane).Output()
	return err == nil, err == nil && swWorkingRe.Match(out)
}

func swStamp(t time.Time) string { return t.Format("2006-01-02T15:04:05") }

// swRun is bin/stall-watch <run-state-dir> <turn-count> <what-it-waits-on>, or bin/stall-watch --children <run-state-dir> <turn-count>
// <claude-pid> (swChildWatch).
func swRun(w *wenv, args []string) int {
	if len(args) > 0 && args[0] == "--children" {
		return swChildWatch(w, args[1:])
	}
	state, turns, what := swArg(args, 0), swArg(args, 1), swArg(args, 2)
	if what == "" {
		what = "a legal wait"
	}
	if st, err := os.Stat(state); err != nil || !st.IsDir() || turns == "" {
		return 0
	}
	dir := w.getenv("HW_STALL_DIR")
	if dir == "" {
		dir = w.getenv("HOME") + "/.cache/hw"
	}
	alerts := dir + "/stall-alerts.log"
	poll := swPoll(w)
	var limit int64
	if v := w.getenv("HW_STALL_AFTER_SEC"); v != "" {
		limit = swInt(v)
	} else {
		mins := int64(20)
		if m := w.getenv("HW_STALL_MIN"); m != "" {
			mins = swInt(m)
		}
		limit = mins * 60
	}
	bin := w.ownDir()
	os.MkdirAll(dir, 0o755)
	start := time.Now()
	since := start // the limit counts from here: the turn end, or the last look that found its own heavy run working
	childWait := w.getenv(swChildWaitEnv) == "1"
	sample := func() swSample { // the background shells' trees; nothing to read when the turn did not end on one
		if !childWait {
			return swSample{}
		}
		return swSampleShells(w.getenv(swClaudeEnv))
	}
	base := sample() // as they were at `since`
	rearm := func(now time.Time) { since, base = now, sample() }
	for {
		time.Sleep(time.Duration(poll * float64(time.Second)))
		if swDigits(state+"/turns") != turns { // MUTATION-ANCHOR: s6-sw-turn (a new turn: the wait is over)
			return 0
		}
		if swReported(state) {
			return 0
		}
		now := time.Now()
		if now.Unix()-since.Unix() < limit {
			continue
		}
		alive, working := swPaneState(w)
		if !alive {
			return 0
		}
		quiet := ""
		if working { // MUTATION-ANCHOR: s6-sw-working (a long turn is no stall: look again in HW_STALL_MIN)
			// A background shell reads as working for as long as it lives, whether it does anything or not.
			cur := sample()
			if quiet = swQuietChild(w, state, base, cur, now, limit); quiet == "" {
				since, base = now, cur // the sample that was compared: nothing between two looks goes unseen
				continue
			}
		}
		if jobs := w.getenv(swPiJobsEnv); jobs != "" {
			if swLivePiJobs(state, jobs) {
				rearm(now)
				continue
			}
			// The job may have exited and woken Pi during the process-table read.
			if swDigits(state+"/turns") != turns || swReported(state) {
				return 0
			}
		}
		if swLiveHeavy(w, state, now, limit) {
			rearm(now)
			continue
		}
		// the marker is the claim (swClaim): exactly one of several watchers of one stall wins it. A marker of another turn is
		// stale, and so is one that cannot be read: it goes and the claim below is made again (one duplicate alert at worst,
		// never a stall left unsaid).
		marker := state + "/stalled"
		if b, err := os.ReadFile(marker); err == nil {
			f := strings.Split(strings.TrimRight(string(b), "\n"), " ")
			if len(f) < 2 || f[1] != turns { // MUTATION-ANCHOR: s6-sw-stale
				os.Remove(marker)
			}
		}
		if !swClaim(marker, strconv.FormatInt(start.Unix(), 10)+" "+turns+"\n") { // MUTATION-ANCHOR: s6-sw-claim
			return 0 // this stall was alerted
		}
		mins := (now.Unix() - start.Unix()) / 60
		pane := w.getenv("HERDR_PANE_ID")
		if pane == "" {
			pane = w.getenv("HC_TERMINAL_ID")
		}
		or := func(v, d string) string {
			if v == "" {
				return d
			}
			return v
		}
		what = swAlertWhat(state, turns, what)
		shows := "`hw status` shows it STALLED."
		if quiet != "" {
			shows = "Its quiet process is " + quiet + ": no CPU and no other sign of life; `hw status` still reads the pane as working."
		}
		msg := "stall: " + or(w.getenv("HW_PROJECT"), "?") + ":" + or(w.getenv("HW_TASK"), "?") + " (pane " + or(pane, "?") +
			") ended its turn at " + start.Format("15:04") + ", waiting on " + what + ", and has had no new turn for " +
			strconv.FormatInt(mins, 10) + " min (HW_STALL_MIN=" + strconv.FormatInt(limit/60, 10) +
			"). " + shows + " State now: " + swState(w, state) + ". Rule it, or `hw done` it."
		swAppend(alerts, swStamp(now)+" "+msg+"\n")
		invoker := w.getenv("HW_INVOKER_PANE")
		if invoker == "" {
			return 0
		}
		cs := w.getenv("HW_STALL_CHANNEL_SEND")
		if cs == "" {
			cs = filepath.Join(bin, "channel-send")
		}
		if err := exec.Command(cs, "--report", "herdr", invoker, "-", msg).Run(); err != nil { // MUTATION-ANCHOR: s6-sw-sendrc
			rc := 127
			if ee, ok := err.(*exec.ExitError); ok {
				rc = ee.ExitCode()
			}
			swAppend(alerts, swStamp(time.Now())+" stall-watch: the alert above did not reach pane "+invoker+" (channel-send exit "+strconv.Itoa(rc)+")\n")
		}
		return 0
	}
}

// A quiet Pi shell can be queued for a gate worker without a setup/heavy ticket.
// Its own PID record is only a hint: the process table must still show a child
// of the executor that ended this turn. Missing or stale records cannot hide a stall.
func swLivePiJobs(state, jobs string) bool {
	fields := strings.Fields(jobs)
	if len(fields) < 2 || !allDigits(fields[0]) {
		return false
	}
	owner, _ := strconv.Atoi(fields[0])
	if owner <= 1 {
		return false
	}
	procs := t3ProcTable()
	for _, id := range fields[1:] {
		if !strings.HasPrefix(id, "bg-") || !allDigits(strings.TrimPrefix(id, "bg-")) {
			continue
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(string(swRead(filepath.Join(state, "bg", fields[0]+"-"+id+".pid")))))
		if pid > 1 && procs[pid].ppid == owner {
			return true
		}
	}
	return false
}

// swLiveHeavy: does this executor hold a setup/heavy slot whose run is still working? A slot's `run` file names the hw run that took it
// (`<workdir>/.hw/<run>`, the dir stall-watch was started with), its `owner` file `tag pid start`, and the run's raw output is
// <heavy dir>/heavy-out/.raw.<pid> while the command runs, written as the command prints. Working = the holder is alive and that file
// grew within `limit` seconds: a holder that died, a command quiet for HW_STALL_MIN and a slot of another run (or none) are no
// live child, and the alert stands. Cheapest signal there is: three small files, no process table, no match on the pane's tree.
// A WAITER counts too: its ticket in heavy.queue/<ns>.<pid> (setup/heavy:242) names the run on its 2nd line, and a live pid is a
// job that will start when its turn comes — a run queued behind another's slot is waiting, not stalled (t2y7, 12-06, 15 false alerts).
func swHeavyDir(w *wenv) string {
	if dir := w.getenv("HW_HEAVY_DIR"); dir != "" {
		return dir
	}
	return w.getenv("HOME") + "/.cache/hw"
}

func swLiveHeavy(w *wenv, state string, now time.Time, limit int64) bool {
	dir := swHeavyDir(w)
	locks, _ := filepath.Glob(dir + "/heavy.lock*")
	for _, lock := range locks {
		if !swSlotRe.MatchString(filepath.Base(lock)) { // heavy.lock.stale.<pid> is not a slot
			continue
		}
		if filepath.Clean(strings.TrimSpace(string(swRead(lock+"/run")))) != filepath.Clean(state) {
			continue
		}
		owner := strings.Fields(string(swRead(lock + "/owner"))) // tag pid start-epoch
		if len(owner) < 2 {
			continue
		}
		if pid, err := strconv.Atoi(owner[1]); err == nil && swAlive(pid) {
			if st, err := os.Stat(dir + "/heavy-out/.raw." + owner[1]); err == nil && now.Sub(st.ModTime()) < time.Duration(limit)*time.Second {
				return true
			}
		}
	}
	tickets, _ := filepath.Glob(dir + "/heavy.queue/*")
	for _, t := range tickets { // `<epoch ns>.<pid>`: tag, run dir, slots, class
		lines := strings.Split(string(swRead(t)), "\n")
		if len(lines) < 2 || filepath.Clean(strings.TrimSpace(lines[1])) != filepath.Clean(state) {
			continue
		}
		n := filepath.Base(t)
		if pid, err := strconv.Atoi(n[strings.LastIndex(n, ".")+1:]); err == nil && swAlive(pid) {
			return true
		}
	}
	return false
}

// swSample is every process under the background shells of claude: its CPU seconds so far, and the table they were found in.
type swSample struct {
	tab   map[int]t3Proc
	roots []int
	cpu   map[int]float64 // nil when there is no such shell or ps cannot say
}

// swSampleShells reads them; the same `ps` time column as setup/heavy's cpu_used.
func swSampleShells(claude string) swSample {
	pid, _ := strconv.Atoi(claude)
	if pid <= 1 {
		return swSample{}
	}
	tab := t3ProcTable()
	kids, _ := t3ShellKidPids(tab, pid)
	if len(kids) == 0 {
		return swSample{}
	}
	out, err := exec.Command("ps", "-A", "-o", "pid=,time=").Output()
	if err != nil {
		return swSample{}
	}
	cpu := map[int]float64{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		p, err := strconv.Atoi(f[0])
		if err != nil || swDepth(tab, p, kids) < 0 {
			continue
		}
		var secs float64
		for _, part := range strings.FieldsFunc(f[1], func(r rune) bool { return r == ':' || r == '-' }) {
			n, _ := strconv.ParseFloat(part, 64)
			secs = secs*60 + n
		}
		cpu[p] = secs
	}
	return swSample{tab, kids, cpu}
}

// swDepth is how far below one of roots pid is (0 for a root), -1 when it is under none.
func swDepth(tab map[int]t3Proc, pid int, roots []int) int {
	for d := 0; d < 64 && pid > 1; d++ {
		for _, r := range roots {
			if pid == r {
				return d
			}
		}
		pid = tab[pid].ppid
	}
	return -1
}

// swQuietChild names the process a turn waits on when it does nothing: the background shells' trees did not move since base and
// the run gave no sign of life for the limit. "" when anything moved, or there was no shell to read.
func swQuietChild(w *wenv, state string, base, cur swSample, now time.Time, limit int64) string {
	if swMoved(base.cpu, cur.cpu) || swShowsLife(w, state, now, limit) {
		return ""
	}
	return swInnermost(cur)
}

// swMoved: did the trees do anything between two samples? CPU used, a process that started and one that ended all count: the
// CPU of a process that exited is no longer readable, so its absence is all that says it worked. A sample that could not be
// read is movement too.
func swMoved(base, cur map[int]float64) bool {
	if base == nil || cur == nil || len(base) != len(cur) { // MUTATION-ANCHOR: s6-sw-gone
		return true
	}
	for pid, secs := range cur {
		if was, ok := base[pid]; !ok || secs > was {
			return true
		}
	}
	return false
}

// swShowsLife: did the run give a sign of life within the limit: the claude transcript or a subagent's (what a turn of the
// model writes), or what `hw status` reads for STALE (staleOf)?
func swShowsLife(w *wenv, state string, now time.Time, limit int64) bool {
	// what the turn end itself writes and starts (hooks, the transcript's closing rows) lands just after `since`: not life
	grace := min(float64(limit)/10, 60)
	window := float64(limit) - grace
	at := float64(now.UnixNano()) / 1e9
	sid := lastLine(receiptValues(state, "session_id"))
	if path, ok := claudeTranscript(claudeAccountDirs(w.getenv("HOME"), w.getenv("CLAUDE_CONFIG_DIR")), sid); ok && reUUID.MatchString(sid) {
		subs, _ := filepath.Glob(brEscapeGlob(strings.TrimSuffix(path, ".jsonl")) + "/subagents/*.jsonl")
		for _, f := range append(subs, path) {
			if st, err := os.Stat(f); err == nil && at-mtimeOf(st) < window {
				return true
			}
		}
	}
	run := &runRec{dir: state}
	if st, err := os.Stat(state + "/turns"); err == nil {
		run.turnsAt, run.hasTurnsAt = mtimeOf(st), true
	}
	workdir := ""
	if hw := filepath.Dir(state); filepath.Base(hw) == ".hw" {
		workdir = filepath.Dir(hw)
	}
	return staleOf(run, workdir, at, window/60) == nil
}

// swInnermost is `pid N` and the program of the deepest process of the sampled trees (the newest of equals).
func swInnermost(cur swSample) string {
	best, depth := 0, -1
	for p := range cur.cpu {
		if d := swDepth(cur.tab, p, cur.roots); d > depth || d == depth && p > best {
			best, depth = p, d
		}
	}
	f := strings.Fields(cur.tab[best].cmd) // the program's name only: a command line may carry a value that must not be repeated
	if len(f) == 0 {
		return ""
	}
	return "pid " + strconv.Itoa(best) + " `" + filepath.Base(f[0]) + "`"
}

// swState is what the alert says instead of asking the reader to look: the background shells of the claude the hook ran under, the
// heavy slot or queue place of this run with the pids that hold the slots, and the asks still waiting for a reply.
func swState(w *wenv, state string) string {
	return swShells(w.getenv(swClaudeEnv)) + "; " + swHeavyState(w, state) + "; " + swAsks(state)
}

// swClaudeEnv is how the hook hands the watcher the claude it ran under: the watcher is detached, so it cannot find it itself.
const swClaudeEnv = "HW_STALL_CLAUDE_PID"

func swShells(claude string) string {
	pid, _ := strconv.Atoi(claude)
	if pid <= 1 {
		return "background shells not read (the hook found no claude above it)"
	}
	tab := t3ProcTable()
	if len(tab) == 0 {
		return "background shells not read (ps gave nothing)"
	}
	kids, ok := t3ShellKidPids(tab, pid)
	if !ok {
		return "claude pid " + claude + " is gone"
	}
	if len(kids) == 0 {
		return "claude pid " + claude + " alive with no background shell"
	}
	s := make([]string, len(kids))
	for i, k := range kids {
		s[i] = strconv.Itoa(k)
	}
	return "claude pid " + claude + " alive, background shell pid " + strings.Join(s, ", ") + " alive"
}

func swHeavyState(w *wenv, state string) string {
	dir := swHeavyDir(w)
	mine := func(run string) bool { return filepath.Clean(strings.TrimSpace(run)) == filepath.Clean(state) }
	var own string
	var holders []string
	locks, _ := filepath.Glob(dir + "/heavy.lock*")
	for _, lock := range locks {
		owner := strings.Fields(string(swRead(lock + "/owner"))) // tag pid start-epoch
		if !swSlotRe.MatchString(filepath.Base(lock)) || len(owner) < 2 {
			continue
		}
		pid, _ := strconv.Atoi(owner[1])
		h := owner[0] + " pid " + owner[1]
		if !swAlive(pid) {
			h += " DEAD"
		}
		for _, mark := range []string{"paused", "frozen"} {
			if len(swRead(lock+"/"+mark)) > 0 {
				h += " " + strings.ToUpper(mark)
			}
		}
		if mine(string(swRead(lock + "/run"))) {
			own = "this run holds a heavy slot (" + h
			if st, err := os.Stat(dir + "/heavy-out/.raw." + owner[1]); err == nil {
				own += ", last output " + st.ModTime().Format("15:04")
			}
			own += ")"
			continue
		}
		holders = append(holders, h)
	}
	if own != "" {
		return own
	}
	tickets, _ := filepath.Glob(dir + "/heavy.queue/*") // <epoch ns>.<pid>, sorted: oldest first
	sort.Strings(tickets)
	held := "no slot held"
	if len(holders) > 0 {
		held = "slots held by " + strings.Join(holders, ", ")
	}
	for i, t := range tickets {
		if lines := strings.Split(string(swRead(t)), "\n"); len(lines) < 2 || !mine(lines[1]) {
			continue
		}
		pid := filepath.Base(t)[strings.LastIndex(filepath.Base(t), ".")+1:]
		if n, _ := strconv.Atoi(pid); !swAlive(n) {
			pid += " DEAD"
		}
		return "queued for heavy " + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(tickets)) + " (pid " + pid + "), " + held
	}
	return "not in the heavy queue and holds no slot (" + held + ")"
}

// swAsks names the pending-reply files of the current task: an ask or challenge the brainer has not answered.
func swAsks(state string) string {
	found, _ := filepath.Glob(brEscapeGlob(swTaskDir(state)) + "/pending-reply-*")
	var s []string
	for _, f := range found {
		if st, err := os.Stat(f); err == nil && !st.IsDir() && hrHoldRe.MatchString(filepath.Base(f)) {
			s = append(s, filepath.Base(f)+" since "+st.ModTime().Format("15:04"))
		}
	}
	if len(s) == 0 {
		return "no ask pending"
	}
	return "ask pending: " + strings.Join(s, ", ")
}

func swAlive(pid int) bool { return pid > 1 && syscall.Kill(pid, 0) != syscall.ESRCH }

func swRead(path string) []byte { b, _ := os.ReadFile(path); return b }

// swClaim creates marker holding content, or reports that one exists. The content is written BEFORE the marker appears (a temp file
// linked into place: link(2) fails on an existing name): an O_EXCL create then write left the marker empty for a moment, and a second
// watcher reading it in that gap took it for an unreadable one, removed it and claimed again: two alerts for one stall (1141 S1, 2/60 under load).
func swClaim(marker, content string) bool {
	f, err := os.CreateTemp(filepath.Dir(marker), filepath.Base(marker)+".*") // unique per call: two claims never share an inode
	if err != nil {
		return false
	}
	defer os.Remove(f.Name()) // on every path, so no write or link failure leaves litter
	_, werr := f.WriteString(content)
	cerr := f.Chmod(0o644)
	if err := f.Close(); werr != nil || cerr != nil || err != nil {
		return false
	}
	return os.Link(f.Name(), marker) == nil
}

func swAppend(path, line string) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	f.WriteString(line)
	f.Close()
}

// swClaimStands is whether the turn (the count) and the task (`hw next`'s counter) a claim was made for are still current: a turn that ended
// since is the truth, and a re-task since is not this claim's turn.
func swClaimStands(state, turns, task string) bool {
	return swDigits(state+"/turns") == turns && swDigits(state+"/task") == task
}

// swChildGone lowers the claim that a turn awaits a child whose shells are gone: the pane's turn_state is the unreported end of a turn
// and children_running is empty, which is what `channel-send --ruling`, `hw ruling` and the cockpit read as a pane to deliver to. A claim
// that no longer stands is left alone (the process table read that found the shell gone can outlive `hw next`, which lands the counter after it delivers).
func swChildGone(w *wenv, state, turns, task string) {
	if !swClaimStands(state, turns, task) {
		return
	}
	n, err := strconv.ParseInt(turns, 10, 64)
	if err != nil {
		return
	}
	getenv := func(k string) string {
		if k == "HW_CORE_BIN_DIR" {
			if v := w.getenv(k); v != "" {
				return v
			}
			return w.ownDir()
		}
		return w.getenv(k)
	}
	t := &t3{app: &app{getenv: getenv}, fs: newFsx(getenv)}
	end := "ended_unreported"
	if swReported(state) { // a pane that reported while its shell ran is not an unreported end: the state a turn after the report publishes
		end = "ended_after_report"
	}
	if t.publish(end, n, "children_running", "") { // the mark is written only once the claim is really lowered
		os.WriteFile(state+"/child-gone", []byte(turns+"\n"), 0o644)
	}
}

// swAlertWhat is what the stall alert of this turn says it waits on: <what> as the hook named it, unless the child watch lowered the claim for this
// turn (swChildGone), when that child is gone and naming its shell would send the reader after a process that no longer exists.
func swAlertWhat(state, turns, what string) string {
	if b, err := os.ReadFile(state + "/child-gone"); err == nil && strings.TrimSpace(string(b)) == turns {
		return "nothing: the background child it waited on is gone"
	}
	return what
}

// swArg is argument i, or "" past the end.
func swArg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// swPoll is the seconds between two looks (HW_STALL_POLL, 30).
func swPoll(w *wenv) float64 {
	if v := w.getenv("HW_STALL_POLL"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
			return f
		}
	}
	return 30
}

// swChildWatch is `stall-watch --children <run-state-dir> <turn-count> <claude-pid>`: THE CHILD THE TURN WAITS ON MAY DIE UNSEEN. A
// shell that ends without a notification starts no turn, so nothing publishes again and the pane read awaiting_child for as long as it
// lived (t1c1, 2026-11-18: 20+ min, through an interrupt; `channel-send --ruling` refused it and `hw ruling` queued with no turn end
// coming). The hook names the claude process; when it had background shells at this turn end and has none now, the claim is lowered
// (swChildGone). One that had none to see (a claude that names its shells otherwise) is never lowered. It ends with the wait (a new
// turn, a re-task) or with claude; the REPORT does not end it: a pane that reported while its shell ran kept the claim for good when it
// did (t327, 2026-12-07: `hw next` refused three times as busy with no child alive), and every reader of the tokens (`hw next`,
// `channel-send --wait`, `hw done`) read it. It is no alert, so it outlives the stall watcher's and HW_STALL_MIN does not reach it.
func swChildWatch(w *wenv, args []string) int {
	state, turns := swArg(args, 0), swArg(args, 1)
	pid, _ := strconv.Atoi(swArg(args, 2))
	if st, err := os.Stat(state); err != nil || !st.IsDir() || turns == "" || pid <= 1 || t3ShellKids(t3ProcTable(), pid) <= 0 {
		return 0
	}
	poll, task := swPoll(w), swDigits(state+"/task")
	for {
		time.Sleep(time.Duration(poll * float64(time.Second)))
		if !swClaimStands(state, turns, task) {
			return 0
		}
		switch t3ShellKids(t3ProcTable(), pid) {
		case -1: // claude itself is gone: nobody is left to rule, and the stall watcher's alert is its own
			return 0
		case 0: // MUTATION-ANCHOR: s6-sw-childgone
			swChildGone(w, state, turns, task)
			return 0
		}
	}
}
