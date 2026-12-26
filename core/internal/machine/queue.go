package machine

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/runstate"
)

// ShortLane is the slot number of the short lane; 0 is "wait".
const ShortLane = -1

// Queue is setup/heavy's on-disk queue: its directory and the caller's settings.
type Queue struct {
	H        *Host
	Dir      string // HW_HEAVY_DIR, else ~/.cache/hw
	Slots    int    // how many slots this caller may use (HW_HEAVY_SLOTS, 3)
	SetupMax int    // HW_HEAVY_SETUP_MAX; 0 is unset: every slot while no product job is present, else Slots-1
	MinFree  int    // percent free slot 2 needs
	MinFree3 int    // percent free slot 3 and above need
	Starve   time.Duration
	Run      string // the caller's hw run, `<workdir>/.hw/<run>`, or ""
	Self     int    // the caller's pid: its owner and ticket name it
}

// Holder is one slot (1..N) or the short lane (ShortLane), taken or free.
type Holder struct {
	Slot   int
	Taken  bool // the lock directory exists
	Tag    string
	PID    int
	Start  int64  // epoch; 0 when the owner file has none
	Since  string // the owner's third field as written
	Class  string // "setup" or "product"
	Run    string
	Cold   bool
	Full   bool // a full suite
	Alive  bool
	Aged   bool  // ownerless for over a minute
	Done   bool  // its run has reported: nobody reads the result
	Paused int64 // epoch; 0 when not
	Frozen int64
	Still  int64
	Owner  string // the owner's pid field as written; "" while no owner is written
}

// Ticket is a waiter: `heavy.queue/<epoch ns>.<pid>`.
type Ticket struct {
	Name  string // "" until Enter
	Tag   string
	Run   string
	Slots int    // the slots its run may use
	Class string // "setup" or "product"
	PID   int
	Short bool  // the short lane's queue
	Cold  bool  // the cold gate itself; not written to the ticket
	Full  bool  // a full suite: one runs at a time, and a waiting one keeps its place without holding up the rest
	Dead  bool  // its waiter is gone; only Peek lists such a ticket
	at    int64 // when the ticket was written
}

// State is the queue as one read found it; every decision is pure on it.
type State struct {
	Q      Queue
	Now    time.Time
	Full   string   // Host.Full(): no slot is handed out while it says why
	Slots  []Holder // every slot that exists, in number order: 1..Q.Slots and each lock on disk
	Short  Holder
	Queue  []Ticket // live, oldest first
	Shorts []Ticket
}

var (
	lockName = regexp.MustCompile(`^heavy\.lock\.([0-9]+)$`)
	starveRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
)

// envInt is a whole number from the environment, def when unset or malformed.
func envInt(getenv func(string) string, key string, def int) int {
	if v := getenv(key); digits(v) {
		n, _ := strconv.Atoi(v)
		return n
	}
	return def
}

// OpenQueue is the queue of the caller's environment.
func OpenQueue(h *Host) *Queue {
	q := &Queue{H: h, Dir: h.Getenv("HW_HEAVY_DIR"), Self: os.Getpid(),
		Slots:    envInt(h.Getenv, "HW_HEAVY_SLOTS", 3),
		MinFree:  envInt(h.Getenv, "HW_HEAVY_MIN_FREE", 20),
		MinFree3: envInt(h.Getenv, "HW_HEAVY_MIN_FREE_3", 30)}
	if q.Dir == "" {
		q.Dir = h.Getenv("HOME") + "/.cache/hw"
	}
	if q.Slots == 0 {
		q.Slots = 3
	}
	if h.Getenv("HW_HEAVY_SETUP_MAX") != "" {
		q.SetupMax = max(envInt(h.Getenv, "HW_HEAVY_SETUP_MAX", q.Slots-1), 1)
	}
	mins := 60.0
	if v := h.Getenv("HW_HEAVY_SETUP_STARVE_MIN"); starveRe.MatchString(v) {
		mins, _ = strconv.ParseFloat(v, 64)
	}
	q.Starve = time.Duration(math.Floor(mins*60)) * time.Second
	if w, r := h.Getenv("HW_WORKDIR"), h.Getenv("HW_RUN"); w != "" && r != "" {
		q.Run = w + "/.hw/" + r
	}
	return q
}

// LaneClass is a job's lane: the caller's declaration, else the lane hw exports, else the setup lane's own tree, else the tag.
func LaneClass(getenv func(string) string, tag string) string {
	switch c := getenv("HW_HEAVY_CLASS"); c {
	case "setup", "product":
		return c
	}
	if p := getenv("HW_PROJECT"); p != "" {
		if p == "setup" {
			return "setup"
		}
		return "product"
	}
	if root := getenv("HW_BRAIN_ROOT"); root != "" {
		physical := func(p string) string {
			if r, err := filepath.EvalSymlinks(p); err == nil {
				return r
			}
			return p
		}
		wd, _ := os.Getwd()
		wd, root = physical(wd), physical(root)
		if wd == root || wd == root+"/setup" || strings.HasPrefix(wd, root+"/setup/") {
			return "setup"
		}
	}
	if tag == "setup" || strings.HasPrefix(tag, "setup-") || strings.HasPrefix(tag, "setup_") || strings.HasPrefix(tag, "setup.") {
		return "setup"
	}
	return "product"
}

// IsCold says argv is the cold gate, which runs alone: HW_TEST_NO_CACHE=1 and a word that IS verify-for-push.
func IsCold(getenv func(string) string, argv []string) bool {
	return getenv("HW_TEST_NO_CACHE") == "1" &&
		slices.ContainsFunc(argv, func(a string) bool { return a[strings.LastIndex(a, "/")+1:] == "verify-for-push" })
}

// FullTurn makes a full run wait its turn on the heavy ticket, here and in the Go runner, and take no suite-gate slot.
var FullTurn = true

// FullGate says a runner started under getenv with no named subject is a full suite: not the fast gate, not a nested
// run, not one narrowed by HW_TEST_ONLY (the train's reruns). The one answer the heavy ticket and the runner share.
func FullGate(getenv func(string) string) bool {
	return getenv("HW_TEST_GATE") != "fast" && getenv("TEST_HW_NESTED") == "" && getenv("HW_TEST_ONLY") == ""
}

// IsFull says argv is a full suite: a word that is verify-for-push, or test-hw with no subject and not the fast gate.
func IsFull(getenv func(string) string, argv []string) bool {
	said := map[string]string{} // said in the command itself: `env HW_TEST_GATE=fast bash setup/test-hw`
	env := func(k string) string {
		if v, ok := said[k]; ok {
			return v
		}
		return getenv(k)
	}
	for i, a := range argv {
		if k, v, ok := strings.Cut(a, "="); ok {
			said[k] = v
			continue
		}
		switch a[strings.LastIndex(a, "/")+1:] {
		case "verify-for-push":
			return true
		case "foreman-dev":
			return FullGate(env) && i+1 < len(argv) && argv[i+1] == "run" && !slices.Contains(argv[i+2:], "--base")
		case "test-hw":
			return FullGate(env) &&
				!slices.ContainsFunc(argv[i+1:], func(w string) bool { return !strings.HasPrefix(w, "-") })
		}
	}
	return false
}

func (q *Queue) lock(slot int) string {
	switch slot {
	case ShortLane:
		return q.Dir + "/heavy.short.lock"
	case 1:
		return q.Dir + "/heavy.lock"
	}
	return q.Dir + "/heavy.lock." + strconv.Itoa(slot)
}

func (q *Queue) queueDir(short bool) string {
	if short {
		return q.Dir + "/heavy.short.queue"
	}
	return q.Dir + "/heavy.queue"
}

// firstLines is the first n lines of a file, "" for each it does not have.
func firstLines(path string, n int) []string {
	out := make([]string, n)
	copy(out, strings.Split(file(path), "\n"))
	return out
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// reported is bin/hw's _run_reported: the run's current task has its done marker, not reopened and not blocked, written at
// or after since (a job started later belongs to an executor that works again).
func reported(run string, since int64) bool {
	if run == "" {
		return false
	}
	dir := runstate.Current(run)
	st, err := os.Stat(dir + "/done")
	return err == nil && st.Mode().IsRegular() && !exists(dir+"/reopened") && !exists(dir+"/blocked-waiting") &&
		st.ModTime().Unix() >= since
}

// done says a live job's result has no reader left; never the caller itself, nor a job of the caller's own run.
func (q *Queue) done(pid int, run string, since int64) bool {
	return pid != q.Self && run != q.Run && reported(run, since)
}

// reap ends the tree of a job whose run reported, and says so in heavy.log.
func (q *Queue) reap(pid int, tag, run string) {
	q.H.EndTree(pid, time.Duration(envInt(q.H.Getenv, "HW_HEAVY_KILL_GRACE", 10))*time.Second)
	at := q.H.Now().Format(isoLocal)
	appendLine(q.Dir+"/heavy.log", fmt.Sprintf("%s %s 0 143 load1=-/- reclaimed:%s run %s had reported (pid %d)", at, at, tag, run, pid))
}

// classOf is the lane a lock or ticket names: anything but "setup" is product.
func classOf(s string) string {
	if s == "setup" {
		return s
	}
	return "product"
}

// holder is a lock as its files say; judge asks who of it is alive.
func (q *Queue) holder(slot int) Holder {
	dir := q.lock(slot)
	h := Holder{Slot: slot, Class: classOf(firstLines(dir+"/class", 1)[0]), Cold: exists(dir + "/cold"), Full: exists(dir + "/full")}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return h
	}
	h.Taken = true
	h.Run = firstLines(dir+"/run", 1)[0]
	if f := strings.Fields(firstLines(dir+"/owner", 1)[0]); len(f) > 0 {
		h.Tag = f[0]
		if len(f) > 1 {
			h.Owner, h.Since = f[1], strings.Join(f[2:], " ")
		}
	}
	mark := func(name string) int64 {
		return atoi64(firstLines(dir+"/"+name, 1)[0])
	}
	h.Paused, h.Frozen, h.Still = mark("paused"), mark("frozen"), mark("still")
	h.Start = atoi64(h.Since)
	if h.Owner == "" {
		h.Aged = q.H.Now().Unix()-st.ModTime().Unix() > 60
	} else if digits(h.Owner) {
		h.PID, _ = strconv.Atoi(h.Owner)
	}
	return h
}

// judge asks a table read after the lock was: a holder that took it since is never missing from it.
func (q *Queue) judge(h Holder, t Table) Holder {
	var since time.Time
	if digits(h.Since) {
		since = time.Unix(h.Start, 0)
	}
	h.Alive = h.PID != 0 && t.Alive(h.PID, since)
	h.Done = h.Alive && q.done(h.PID, h.Run, h.Start)
	return h
}

// tickets is one queue as its files say, oldest first.
func (q *Queue) tickets(short bool) []Ticket {
	dir := q.queueDir(short)
	entries, _ := os.ReadDir(dir) // sorted by name: by arrival
	var out []Ticket
	for _, e := range entries {
		st, err := e.Info()
		if err != nil || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		l := firstLines(dir+"/"+e.Name(), 5)
		tk := Ticket{Name: e.Name(), Tag: l[0], Run: l[1], Slots: q.Slots, Class: classOf(l[3]), Full: l[4] == "full", Short: short, at: st.ModTime().Unix()}
		if digits(l[2]) {
			tk.Slots, _ = strconv.Atoi(l[2])
		}
		_, pid, _ := strings.Cut(e.Name(), ".")
		if digits(pid) {
			tk.PID, _ = strconv.Atoi(pid)
		}
		out = append(out, tk)
	}
	return out
}

// sweep marks the dead tickets; with drop, a ticket whose run reported is ended and every dead one removed. The table is
// read again before a ticket goes and after a tree was ended.
func (q *Queue) sweep(list []Ticket, t Table, drop bool) []Ticket {
	var out []Ticket
	for _, tk := range list {
		tk.Dead = !t.Alive(tk.PID, time.Time{})
		if drop && !tk.Dead && q.done(tk.PID, tk.Run, tk.at) {
			q.reap(tk.PID, tk.Tag, tk.Run)
			t, tk.Dead = q.H.Procs(), true
		} else if drop && tk.Dead {
			t = q.H.Procs()
			tk.Dead = !t.Alive(tk.PID, time.Time{})
		}
		if drop && tk.Dead {
			os.Remove(q.queueDir(tk.Short) + "/" + tk.Name)
			continue
		}
		out = append(out, tk)
	}
	return out
}

// Load reads the queue once, dropping tickets whose waiter is dead or whose run reported.
func (q *Queue) Load() State {
	s := q.read(true)
	s.Full = q.H.Full()
	return s
}

// Peek reads the queue for an onlooker: nothing is dropped, ended or asked of the machine's memory.
func (q *Queue) Peek() State { return q.read(false) }

func (q *Queue) read(drop bool) State {
	main, short := q.tickets(false), q.tickets(true)
	s := State{Q: *q, Now: q.H.Now(), Short: q.holder(ShortLane)}
	var nums []int
	for k := 1; k <= q.Slots; k++ {
		nums = append(nums, k)
	}
	disk, _ := os.ReadDir(q.Dir)
	for _, e := range disk {
		if m := lockName.FindStringSubmatch(e.Name()); m != nil {
			k, _ := strconv.Atoi(m[1])
			nums = append(nums, k)
		}
	}
	slices.Sort(nums)
	for _, k := range slices.Compact(nums) {
		s.Slots = append(s.Slots, q.holder(k))
	}
	t := q.H.Procs() // only now: whatever was listed above had already started
	for i, h := range s.Slots {
		s.Slots[i] = q.judge(h, t)
	}
	s.Short = q.judge(s.Short, t)
	s.Queue = q.sweep(main, t, drop)
	s.Shorts = q.sweep(short, t, drop)
	return s
}

// live says the holder still counts: taken, and its owner runs or is not written yet.
func (h Holder) live() bool { return h.Taken && (h.Owner == "" || h.Alive) }

// stale says the next caller reclaims it.
func (h Holder) stale() bool {
	if h.Owner == "" {
		return h.Taken && h.Aged
	}
	return h.Taken && (!h.Alive || h.Done)
}

func (s State) slot(k int) Holder {
	if k == ShortLane {
		return s.Short
	}
	for _, h := range s.Slots {
		if h.Slot == k {
			return h
		}
	}
	return Holder{Slot: k}
}

// cold is the holder of a live cold gate.
func (s State) cold() (Holder, bool) {
	for _, h := range s.Slots {
		if h.Cold && h.live() {
			return h, true
		}
	}
	return Holder{}, false
}

func (s State) starved(t Ticket) bool {
	ns, _, _ := strings.Cut(t.Name, ".")
	return len(ns) > 9 && digits(ns) && s.Now.Unix()-atoi64(ns[:len(ns)-9]) >= int64(s.Q.Starve/time.Second)
}

func atoi64(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

// order is the main queue as served: starved setup, then product, then setup; FIFO in each.
func (s State) order() []Ticket {
	rank := func(t Ticket) int {
		switch {
		case t.Class != "setup":
			return 1
		case s.starved(t):
			return 0
		}
		return 2
	}
	out := slices.Clone(s.Queue)
	slices.SortStableFunc(out, func(a, b Ticket) int { return rank(a) - rank(b) })
	return out
}

// capped says setup already holds all it may: every slot while no product job holds or waits, else the reserve.
func (s State) capped() bool {
	held, product := 0, false
	for _, h := range s.Slots {
		switch {
		case !h.live():
		case h.Class == "setup":
			held++
		default:
			product = true
		}
	}
	_, full := s.fullRun() // a full run waiting behind another cannot use a slot, so it is no demand
	product = product || slices.ContainsFunc(s.Queue, func(t Ticket) bool { return t.Class != "setup" && !(t.Full && full) })
	limit := s.Q.SetupMax
	if limit == 0 {
		limit = max(s.Q.Slots-1, 1)
		if !product {
			limit = s.Q.Slots
		}
	}
	return held >= limit
}

// fullRun is the holder of a live full suite; a stale one blocks nobody, or nobody would reclaim it.
func (s State) fullRun() (Holder, bool) {
	for _, h := range s.Slots {
		if h.Full && h.live() && !h.stale() {
			return h, true
		}
	}
	return Holder{}, false
}

// head is the first ticket in serve order that may take a slot.
func (s State) head() (Ticket, bool) {
	capped := s.capped()
	_, full := s.fullRun()
	for _, t := range s.order() {
		if (t.Class != "setup" || !capped) && !(t.Full && full) {
			return t, true
		}
	}
	return Ticket{}, false
}

func (s State) minFree(k int) int {
	if k >= 3 {
		return s.Q.MinFree3
	}
	return s.Q.MinFree
}

// Next is one poll of me: the slot it may take now (ShortLane for the short lane) or 0 with why ("cold", "mem", "full" or
// "queue"), and the stale locks (ShortLane too) it reclaims first, taken or not.
func (s State) Next(me Ticket, r Readings) (slot int, stale []int, why string) {
	if _, ok := s.cold(); ok && !me.Cold {
		return 0, nil, "cold"
	}
	if me.Short {
		if len(s.Shorts) == 0 || s.Shorts[0].Name != me.Name {
			return 0, nil, "queue"
		}
		if s.Short.stale() {
			stale = []int{ShortLane}
		} else if s.Short.Taken {
			return 0, nil, "queue"
		}
		return ShortLane, stale, ""
	}
	if s.Full != "" {
		return 0, nil, "mem"
	}
	if _, ok := s.fullRun(); ok && me.Full {
		return 0, nil, "full"
	}
	head, ok := s.head()
	if !ok || me.Class == "setup" && s.capped() {
		return 0, nil, "queue"
	}
	// The head keeps priority for every slot it may use; a waiter behind a head that cannot use a slot takes it.
	k := 1
	if head.Name != me.Name {
		k = max(head.Slots+1, 2)
	}
	for ; k <= s.Q.Slots; k++ {
		h := s.slot(k)
		if h.stale() {
			stale = append(stale, k)
		}
		if k >= 2 && max(r.Free, 0) < s.minFree(k) {
			continue
		}
		if !h.Taken || h.stale() {
			return k, stale, ""
		}
	}
	return 0, stale, "queue"
}

// Has says me's ticket is still queued; a waiter whose ticket is gone can never be served.
func (s State) Has(me Ticket) bool {
	q := s.Queue
	if me.Short {
		q = s.Shorts
	}
	return slices.ContainsFunc(q, func(t Ticket) bool { return t.Name == me.Name })
}

// Blocker is the tag waits.log names for a wait of me: the cold gate's, "mem", or the first holder's.
func (s State) Blocker(me Ticket, why string) string {
	switch {
	case why == "cold":
		h, _ := s.cold()
		return cmp.Or(h.Tag, "cold")
	case why == "full":
		h, _ := s.fullRun()
		return cmp.Or(h.Tag, "full")
	case why == "mem":
		return "mem"
	case me.Short:
		return s.Short.Tag
	}
	for _, h := range s.Slots {
		if h.Tag != "" {
			return h.Tag
		}
	}
	return ""
}

// Enter writes me's ticket and returns it named.
func (q *Queue) Enter(me Ticket) (Ticket, error) {
	me.PID, me.Name = q.Self, fmt.Sprintf("%d.%d", q.H.Now().UnixNano(), q.Self)
	me.Run, me.Slots = q.Run, q.Slots
	dir := q.queueDir(me.Short)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return me, err
	}
	body := fmt.Appendf(nil, "%s\n%s\n%d\n%s\n", me.Tag, me.Run, me.Slots, me.Class)
	if me.Full {
		body = append(body, "full\n"...)
	}
	return me, os.WriteFile(dir+"/"+me.Name, body, 0o644)
}

// Leave removes me's ticket.
func (q *Queue) Leave(me Ticket) {
	if me.Name != "" {
		os.Remove(q.queueDir(me.Short) + "/" + me.Name)
	}
}

// pick is the setup callers' short mutex: the reserve is counted and a slot taken as one step. One older than 30 s is a dead one's.
func (q *Queue) pick() (drop func(), ok bool) {
	dir := q.Dir + "/heavy.pick"
	if os.Mkdir(dir, 0o755) == nil {
		return func() { os.Remove(dir) }, true
	}
	if st, err := os.Stat(dir); err == nil && q.H.Now().Unix()-st.ModTime().Unix() > 30 {
		os.RemoveAll(dir)
	}
	return nil, false
}

// Take takes the slot Next gave: false when another caller got there first. The ticket is removed on success.
func (q *Queue) Take(me Ticket, slot int) bool {
	drop := func() {}
	if (me.Class == "setup" || me.Full) && slot != ShortLane {
		d, ok := q.pick()
		if !ok {
			return false
		}
		drop = d
		s := q.read(true) // no memory reading under the mutex
		if _, full := s.fullRun(); me.Class == "setup" && s.capped() || me.Full && full {
			drop()
			return false
		}
	}
	dir := q.lock(slot)
	if os.Mkdir(dir, 0o755) != nil {
		drop()
		return false
	}
	if slot != ShortLane {
		os.WriteFile(dir+"/class", []byte(me.Class+"\n"), 0o644)
		if me.Cold {
			os.WriteFile(dir+"/cold", nil, 0o644)
		}
		if me.Full {
			os.WriteFile(dir+"/full", nil, 0o644)
		}
	}
	drop()
	os.WriteFile(dir+"/owner", fmt.Appendf(nil, "%s %d %d\n", me.Tag, q.Self, q.H.Now().Unix()), 0o644)
	os.WriteFile(dir+"/run", []byte(q.Run+"\n"), 0o644)
	q.Leave(me)
	return true
}

// Release frees slot, only when its owner is q.Self.
func (q *Queue) Release(slot int) { q.remove(slot, strconv.Itoa(q.Self)) }

// remove frees slot while its lock still names owner ("" for none).
func (q *Queue) remove(slot int, owner string) {
	if q.holder(slot).Owner == owner {
		os.RemoveAll(q.lock(slot))
	}
}

// Reclaim frees a slot whose holder is dead, ownerless for a minute, or whose run reported (its tree is ended first).
func (q *Queue) Reclaim(slot int) {
	h := q.judge(q.holder(slot), q.H.Procs()) // read again: only what is stale now goes
	if !h.stale() {
		return
	}
	name := "slot " + strconv.Itoa(slot)
	if slot == ShortLane {
		name = "the short lane"
	}
	switch {
	case h.Owner == "":
		fmt.Fprintf(q.H.Err, "setup/heavy: %s has been taken for over a minute and names no owner — reclaiming it\n", name)
	case h.Done:
		q.reap(h.PID, h.Tag, h.Run)
		fmt.Fprintf(q.H.Err, "setup/heavy: %s is held by %s (pid %s), whose hw run has already reported — reclaimed it\n", name, h.Tag, h.Owner)
	default:
		fmt.Fprintf(q.H.Err, "setup/heavy: %s is held by %s (pid %s), which is dead — reclaiming it\n", name, h.Tag, h.Owner)
	}
	q.remove(slot, h.Owner) // the reaped holder may have freed it, and another taken it
}
