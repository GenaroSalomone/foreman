package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// wait is one line of ~/.cache/hw/waits.log (HW_HEAVY_DIR/waits.log), the append-only record of every wait: setup/heavy writes one per job
// (`<iso> wait=<s> run=<s> why=<none|queue|cold|mem> tag=<tag>`), and the load gate writes `<iso> refuse <lane>:<task> cause=<load|swap|live>[,..] <why>`
// per refusal and `<iso> launch <lane>:<task>` per launch (a `hw review` dispatch goes through the same gate). setup/evals/waits.sh reads it.
// A failed write loses a line and never a dispatch.
func (d *dsp) waitsLog(line string) {
	dir := d.getenv("HW_HEAVY_DIR")
	if dir == "" {
		dir = d.getenv("HOME") + "/.cache/hw"
	}
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	f, err := os.OpenFile(dir+"/waits.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02T15:04:05"), line)
}

// loadGatePoll is how often --wait re-reads the gate; loadGateSleep is the wait itself (a var: unit tests do not sleep 30 s).
var (
	loadGatePoll  = 30 * time.Second
	loadGateSleep = time.Sleep
)

// defaultWaitMin is --wait with no =MIN.
const defaultWaitMin = 60

// memGuard is the machine's memory reading, bin/memguard's (the one setup/heavy reads too): its one line when the machine is FULL
// (swap over its cap with memory pressure), "" when it is clear, when memguard is missing or when it cannot say. A var: unit tests answer it.
var memGuard = func(binDir string) string {
	out, err := exec.Command(binDir + "/memguard").Output()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 { // exit 0 clear; anything but its exit 1 is not a reading
		return ""
	}
	return strings.TrimSpace(string(out))
}

const (
	retroBatchMaxLive = 10 // live executors at or over which nothing is launched (brain/CLAUDE.md, One heavy run at a time)
	retroBatchMaxLoad = 40.0
)

// retroLoad1 is the machine's 1-minute load average; ok false when it cannot be read (a machine that cannot say is not held).
// A var: the unit tests answer it. HW_LOAD1=<n> pins the reading (every test subject exports 0, setup/tests/_common.sh, so a loaded
// machine does not refuse the dispatches a subject rehearses); a value that is no number pins "cannot say".
var retroLoad1 = func() (float64, bool) {
	if pin := os.Getenv("HW_LOAD1"); pin != "" {
		v, err := strconv.ParseFloat(pin, 64)
		return v, err == nil
	}
	out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output() // `{ 3.49 3.12 2.80 }`
	f := strings.Fields(strings.Trim(string(out), "{} \n"))
	if err != nil || len(f) == 0 {
		b, err := os.ReadFile("/proc/loadavg")
		if err != nil {
			return 0, false
		}
		f = strings.Fields(string(b))
	}
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(f[0], ",", "."), 64)
	return v, err == nil
}

var retroLiveLine = regexp.MustCompile(`(?m)^- \S+ running in \S+ \(auto since \d{4}-\d{2}-\d{2}\)$`)

// retroLiveExecutors counts every lane's ledger line still `running` (not marked done, blocked or closed).
func (a *app) retroLiveExecutors() int {
	files, _ := filepath.Glob(a.c.brain + "/*/ledger.md")
	n := 0
	for _, f := range files {
		if body, ok := readText(f); ok {
			n += len(retroLiveLine.FindAllString(body, -1))
		}
	}
	return n
}

// loadGate is the preflight of a FRESH launch (brain/CLAUDE.md, One heavy run at a time): nothing is launched at >= retroBatchMaxLive
// live executors, load1 > retroBatchMaxLoad or a FULL machine (memGuard: swap 80%+ with memory pressure; 2026-12-04 13:15 swap was 56.7 of
// 58.4 GB at load1 264 and a dispatch checked the load only). MEASURED 2026-11-29: load1 peaked at 153 after five dispatches, a merge and the full
// gate inside ten minutes. It reads retroLiveExecutors and retroLoad1, so a machine that cannot report
// its load is not held. The re-task route (`hw next`, a reused pane) starts no session and is not gated; `hw review` dispatches
// through this route, so a refused review stays owed (review_owed=1) and `hw review` prints its retry line (`hw review --wait` needs none). A dry
// run does not refuse and does not wait: it prints the row the launch would die on or wait on. --wait re-reads the SAME gate every 30 s, one waiter at a time (loadWait). A clear machine prints nothing, so the manifest does not vary with the load.
func (d *dsp) loadGate() {
	// --ignore-load lifts the load rows (live executors, load1), never a FULL memguard: a launch on a machine out of memory only deepens the swap
	// that froze the running jobs (2026-12-08: 10 executors queued behind 3 frozen holders, swap 92%).
	if d.ignoreLoad != "" {
		if m := memGuard(d.binDir()); m != "" {
			why := "memguard: " + m
			if d.dispatchDry {
				d.loadLine = "REFUSED — a launch now would not start, and --ignore-load does not lift it: " + why
				return
			}
			d.waitsLog("refuse " + d.proj + ":" + d.task + " cause=swap " + why)
			d.die("not launching " + d.proj + ":" + d.task + " — the machine is out of memory, and --ignore-load lifts the load caps only, never memguard: " + why + ". Re-run once it clears. Nothing was built.")
		}
	}
	if d.waitMin > 0 && d.ignoreLoad == "" && !d.dispatchDry {
		d.loadWait()
	} else if why, causes := d.loadOver(); why != "" {
		switch {
		case d.ignoreLoad != "":
			d.loadLine = "OVERRIDDEN by --ignore-load: " + d.ignoreLoad + " (" + why + ")"
		case d.dispatchDry && d.waitMin > 0:
			d.loadLine = "WOULD WAIT (--wait=" + strconv.Itoa(d.waitMin) + ") — a launch now would not start: " + why
		case d.dispatchDry:
			d.loadLine = "REFUSED — a launch now would not start: " + why + ". Override: --ignore-load \"<why>\"; or --wait to hold for the cap"
		default:
			d.waitsLog("refuse " + d.proj + ":" + d.task + " cause=" + causes + " " + why)
			d.die(d.loadRefusal(why))
		}
	}
	if !d.dispatchDry { // die unwound a refusal; a dry run launches nothing
		d.waitsLog("launch " + d.proj + ":" + d.task)
	}
}

// loadGateRelease lets the next --wait waiter read the gate: the dispatch calls it once its pane is started, and on every exit (deferred).
func (d *dsp) loadGateRelease() {
	if d.loadRelease != nil {
		d.loadRelease()
	}
}

// loadWait is --wait: the gate is read only while holding the machine-wide hw-loadgate lock, and the lock is kept from a clear reading
// until release (the pane started), so waiters pass the cap one at a time and each reads the load the previous one made. Without it every
// waiter saw the cap clear in the same 30 s window and launched together, over the cap they had waited on. A flock dies
// with its process, so a killed hw frees it; the lock is held only across a read while the gate is over, never while sleeping.
// waits.log gets one refuse line, the first time a reading is over the cap (not one per poll).
func (d *dsp) loadWait() {
	path := sharedLockDir(d.getenv) + "/hw-loadgate.lock"
	waited, why, announced, logged := time.Duration(0), "", false, false
	defer d.loadWaitMarker("") // a launch, a timeout and a die (it unwinds) all take the marker with them
	for {
		rel, held, err := dispatchTryLock(path)
		if err != nil { // a courtesy to the other waiters, never a new way to refuse one
			d.warn("UNESTABLISHED  load-gate lock " + path + ": " + err.Error() + " — waiting without it")
			rel, held = func() {}, true
		}
		causes := ""
		if held {
			if why, causes = d.loadOver(); why == "" {
				if announced {
					d.info("the cap is clear: launching " + d.proj + ":" + d.task)
				}
				var once sync.Once // release removes the lock file: a second call must not remove the next holder's
				d.loadRelease = func() { once.Do(rel) }
				return
			}
			rel()
		} else if !announced { // behind another waiter: say what the cap reads, though not under the lock
			if why, causes = d.loadOver(); why == "" {
				why = "another --wait dispatch is passing the cap (they launch one at a time)"
			}
		}
		if causes != "" && !logged {
			d.waitsLog("refuse " + d.proj + ":" + d.task + " cause=" + causes + " " + why)
			logged = true
		}
		if !announced {
			d.info("waiting for the cap: " + why)
			announced = true
		}
		d.loadWaitMarker(why)
		if waited >= time.Duration(d.waitMin)*time.Minute {
			d.die(d.loadRefusal(why) + " (waited " + strconv.Itoa(d.waitMin) + " min)")
		}
		loadGateSleep(loadGatePoll)
		waited += loadGatePoll
	}
}

// loadWaitDir holds one marker per --wait dispatch that is holding for the cap (`hw status` lists them: a reviewer waiting is not a
// reviewer absent). The file is named for its pid and says `<lane>:<task>\t<since>\t<why>`; a pid that is gone is a dead waiter's.
func loadWaitDir(getenv func(string) string) string {
	return sharedLockDir(getenv) + "/hw-loadgate-waiting"
}

// loadWaitMarker (re)writes this waiter's marker with the cap's latest reading; "" removes it. A failed write loses a status row, never a dispatch.
func (d *dsp) loadWaitMarker(why string) {
	dir := loadWaitDir(d.getenv)
	f := dir + "/" + strconv.Itoa(os.Getpid())
	if why == "" {
		os.Remove(f)
		return
	}
	if d.loadWaitSince == "" {
		d.loadWaitSince = time.Now().Format("15:04:05")
	}
	if os.MkdirAll(dir, 0o755) == nil {
		os.WriteFile(f, []byte(d.proj+":"+d.task+"\t"+d.loadWaitSince+"\t"+why+"\n"), 0o644)
	}
}

// loadOver is the gate's reading: the rows over their cap, joined, "" when the machine is clear, and their causes (live, load, swap) for waits.log.
func (d *dsp) loadOver() (why, causes string) {
	var over, cs []string
	if live := d.retroLiveExecutors(); live >= retroBatchMaxLive {
		over = append(over, fmt.Sprintf("%d live executors (cap %d)", live, retroBatchMaxLive))
		cs = append(cs, "live")
	}
	// an independent review does not wait for the load1 cap (a review is what a build's merge waits on, and load1 peaks with the
	// builds it follows); the live-executor cap and a FULL memguard still hold it
	if l, ok := retroLoad1(); ok && l > retroBatchMaxLoad && d.briefKindForClose() != "review" {
		over = append(over, fmt.Sprintf("load1 %.1f (cap %.0f)", l, retroBatchMaxLoad))
		cs = append(cs, "load")
	}
	if m := memGuard(d.binDir()); m != "" {
		over = append(over, m)
		cs = append(cs, "swap")
	}
	return strings.Join(over, ", "), strings.Join(cs, ",")
}

func (d *dsp) loadRefusal(why string) string {
	return "not launching " + d.proj + ":" + d.task + " — the machine is over its cap: " + why + ". Re-run with --wait[=MIN] to hold for the cap (looks every 30 s, default 60 min), or override with --ignore-load \"<why>\". Nothing was built."
}
