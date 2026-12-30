package machine

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Readings is what the machine says of itself; "" or -1 (0 for a count) is "cannot say".
type Readings struct {
	Load1                       string // as printed, maybe with a decimal comma
	Free                        int    // percent of memory free
	Swap, SwapUsedGB, SwapTotGB string // Swap is the percent used
	Pressure                    string // macOS memory-pressure level: 1 normal, 2 warn, 4 critical
	CPUs                        int
}

func number(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	return v, err == nil
}

func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

func file(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// meminfo is a /proc/meminfo row in kB.
func meminfo(text, key string) float64 {
	for _, l := range strings.Split(text, "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == key+":" {
			v, _ := strconv.ParseFloat(f[1], 64)
			return v
		}
	}
	return 0
}

// memory is the swap (kB) and the percent of memory free of a /proc/meminfo text; a free of -1 is "cannot say".
func memory(text string) (total, used float64, free int) {
	total, free = meminfo(text, "SwapTotal"), -1
	if t := meminfo(text, "MemTotal"); t > 0 {
		free = int(meminfo(text, "MemAvailable") * 100 / t)
	}
	return total, total - meminfo(text, "SwapFree"), free
}

// word is the field after (or at) the first field that is key.
func word(text, key string, after int) string {
	f := strings.Fields(text)
	if i := slices.Index(f, key); i >= 0 && i+after < len(f) {
		return f[i+after]
	}
	return ""
}

// loadavg is the three load averages as printed.
func loadavg() []string {
	if f := strings.Fields(file("/proc/loadavg")); len(f) > 0 { // Linux, with no process to spawn
		return f
	}
	return strings.Fields(strings.Trim(output("sysctl", "-n", "vm.loadavg"), "{} \n")) // `{ 3.49 3.12 2.80 }`
}

// LocalLoad1 reads just the one-minute average, without the memory and CPU inventory probes.
func LocalLoad1() (float64, bool) {
	if load := loadavg(); len(load) > 0 {
		return number(load[0])
	}
	return 0, false
}

// Stretch is how many seconds of wall count as one against a subject's ceiling: load1 per cpu, from 1 up to
// HW_TEST_TIMEOUT_LOAD_MAX (4). The budgets were measured on an idle machine. HW_TEST_CAP_LOAD pins the load.
func (h *Host) Stretch() float64 {
	load, ok := number(h.Getenv("HW_TEST_CAP_LOAD"))
	if !ok {
		if f := loadavg(); len(f) > 0 {
			load, _ = number(f[0])
		}
	}
	most, ok := number(h.Getenv("HW_TEST_TIMEOUT_LOAD_MAX"))
	if !ok || !(most >= 0) { // unreadable, negative or NaN
		most = 4
	}
	return max(1, min(most, load/float64(runtime.NumCPU()))) // never under 1: a ceiling is not made shorter
}

func swapReading(pin, mi string) (pct, usedGB, totalGB string) {
	if pin != "" {
		if digits(pin) {
			return pin, "-", "-"
		}
		return "", "", ""
	}
	var total, used float64 // kB
	if mi != "" {
		miTotal, miUsed, _ := memory(mi)
		total, used = miTotal, miUsed
	} else {
		usage := output("sysctl", "-n", "vm.swapusage") // `total = 4096.00M  used = 1024.00M  free = …`
		mb := func(key string) float64 { v, _ := number(strings.TrimRight(word(usage, key, 2), "M")); return v }
		total, used = mb("total")*1024, mb("used")*1024
	}
	if total > 0 {
		return strconv.Itoa(int(used * 100 / total)), fmt.Sprintf("%.1f", used/1048576), fmt.Sprintf("%.1f", total/1048576)
	}
	return "", "", ""
}

func pressureLevel(pin string) string {
	if pin != "" {
		return pin
	}
	return strings.TrimSpace(output("sysctl", "-n", "kern.memorystatus_vm_pressure_level"))
}

func cpuCount() int {
	n, _ := strconv.Atoi(strings.TrimSpace(output("sysctl", "-n", "hw.ncpu")))
	return n
}

// read takes every reading; HW_SWAP_PCT and HW_VM_PRESSURE pin theirs.
func read(getenv func(string) string) Readings {
	r := Readings{Free: -1}
	mi := file("/proc/meminfo")
	if load := loadavg(); len(load) > 0 {
		r.Load1 = load[0]
	}
	r.Swap, r.SwapUsedGB, r.SwapTotGB = swapReading(getenv("HW_SWAP_PCT"), mi)
	r.Pressure = pressureLevel(getenv("HW_VM_PRESSURE"))
	_, _, free := memory(mi)
	if free >= 0 {
		r.Free = free
	} else if v, ok := number(strings.TrimSuffix(word(output("memory_pressure"), "percentage:", 1), "%")); ok {
		r.Free = int(v)
	}
	r.CPUs = cpuCount()
	return r
}

func (r Readings) swapAtLeast(cap int) bool {
	pct, _ := strconv.Atoi(r.Swap)
	return r.Swap != "" && pct >= cap
}

// fullRead takes only the inputs Full can use. Free memory is a separate reading.
func fullRead(getenv func(string) string, cap int) (r Readings) {
	pin, mi := getenv("HW_SWAP_PCT"), ""
	if pin == "" {
		mi = file("/proc/meminfo")
	}
	r.Swap, r.SwapUsedGB, r.SwapTotGB = swapReading(pin, mi)
	if !r.swapAtLeast(cap) {
		return r
	}
	p := getenv("HW_VM_PRESSURE")
	r.Pressure = pressureLevel(p)
	if r.Pressure == "2" {
		load := getenv("HW_MEMGUARD_LOAD1")
		if load == "" && p == "" {
			if avg := loadavg(); len(avg) > 0 {
				r.Load1, load = avg[0], avg[0]
			}
		}
		if load != "" && getenv("HW_MEMGUARD_WARN_LOAD") == "" {
			r.CPUs = cpuCount()
		}
	}
	return r
}

// Load1 is the 1-minute load average; HW_LOAD1 pins it, and a value that is no number pins "cannot say".
func (h *Host) Load1() (float64, bool) {
	if pin := h.Getenv("HW_LOAD1"); pin != "" {
		v, err := strconv.ParseFloat(pin, 64)
		return v, err == nil
	}
	return number(h.Read().Load1)
}

// top is the three biggest by memory; HW_MEMGUARD_TOP names a file of such lines in place of top(1).
func top(getenv func(string) string) string {
	if f := getenv("HW_MEMGUARD_TOP"); f != "" {
		return file(f)
	}
	_, after, _ := strings.Cut("\n"+output("top", "-l1", "-o", "mem", "-n", "3", "-stats", "command,mem"), "\nCOMMAND")
	_, rows, _ := strings.Cut(after, "\n")
	return rows
}

var memSize = regexp.MustCompile(`^[0-9.]+[MG]$`)

const (
	swapCap            = "80"
	kernelZoneWarn     = 2_000_000 // 1 KiB blocks in use, across both zones
	kernelZoneStop     = 4_000_000
	kernelZoneOverride = "HW_HEAVY_ALLOW_KERNEL_ZONE"
)

// kernelZoneBlocks is zero when zprint cannot give a reliable reading.
func kernelZoneBlocks() int64 {
	if runtime.GOOS != "darwin" {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// Bound reading the pipe as well as the process, even if something else still holds its stdout.
	stdout, writer, err := os.Pipe()
	if err != nil {
		return 0
	}
	defer stdout.Close()
	defer writer.Close()
	deadline, _ := ctx.Deadline()
	if stdout.SetReadDeadline(deadline) != nil {
		return 0
	}
	cmd := exec.CommandContext(ctx, "zprint")
	cmd.Stdout = writer
	if cmd.Start() != nil {
		return 0
	}
	writer.Close()
	out, err := io.ReadAll(stdout)
	if cmd.Wait() != nil || err != nil || ctx.Err() != nil {
		return 0
	}
	return parseKernelZoneBlocks(string(out))
}

func parseKernelZoneBlocks(out string) int64 {
	var total int64
	var seen uint8
	columns := 0
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		var bit uint8
		switch f[0] {
		case "zone":
			if strings.Join(f, " ") != "zone name size size size #elts #elts inuse size count" {
				return 0
			}
			columns = len(f) - 1 // "zone name" is a single column
		case "data.kalloc.1024":
			bit = 1
		case "data_shared.kalloc.1024":
			bit = 2
		}
		if bit == 0 {
			continue
		}
		if len(f) != columns || seen&bit != 0 || f[1] != "1024" || !digits(f[6]) {
			return 0
		}
		n, err := strconv.ParseInt(f[6], 10, 64)
		if err != nil || n > math.MaxInt64-total {
			return 0
		}
		seen |= bit
		total += n
	}
	if seen != 3 {
		return 0
	}
	return total
}

func kernelZoneWarning(blocks int64) string {
	return fmt.Sprintf("macOS kernel zone leak holds %d blocks (%.2f GiB)", blocks, float64(blocks)/(1<<20))
}

// KernelZoneWarning is the operator's read-only status line, empty below the warning or if unknown.
func KernelZoneWarning() string {
	if blocks := kernelZoneBlocks(); blocks >= kernelZoneWarn {
		return kernelZoneWarning(blocks)
	}
	return ""
}

// Full is the memory guard's one line when the machine is out of memory and "" when it is clear or cannot say: swap at
// or over HW_SWAP_MAX_PCT (80) AND pressure warn or worse; a warn holds only a machine whose load1 reaches HW_MEMGUARD_WARN_LOAD
// (the core count); with no pressure level swap alone decides.
func (h *Host) Full() string {
	limit := h.Getenv("HW_SWAP_MAX_PCT")
	if !digits(limit) {
		limit = swapCap
	}
	cap, _ := strconv.Atoi(limit)
	var r Readings
	if h.fullRead != nil {
		r = h.fullRead(cap)
	} else {
		r = h.Read()
	}
	if !r.swapAtLeast(cap) {
		return ""
	}
	why := ""
	switch level := r.Pressure; {
	case !digits(level):
	case level == "1":
		return ""
	case level == "2":
		load, wl := h.Getenv("HW_MEMGUARD_LOAD1"), h.Getenv("HW_MEMGUARD_WARN_LOAD")
		if load == "" && h.Getenv("HW_VM_PRESSURE") == "" {
			load = r.Load1
		}
		if wl == "" && r.CPUs > 0 {
			wl = strconv.Itoa(r.CPUs)
		}
		l, _ := number(load)
		w, _ := number(wl)
		if load != "" && wl != "" && l < w {
			return ""
		}
		why = ", memory pressure warn"
		if load != "" {
			why += " at load1 " + load
		}
	default:
		why = ", memory pressure critical"
	}
	of := ""
	if r.SwapUsedGB != "-" {
		of = ", " + r.SwapUsedGB + " of " + r.SwapTotGB + " GB"
	}
	var who []string // names the holder, gates nothing: fseventsd gives its memory back only on a restart
	for _, l := range strings.Split(h.Top(), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || len(who) == 3 || !memSize.MatchString(f[len(f)-1]) {
			continue
		}
		name := strings.Join(f[:len(f)-1], " ")
		note := map[string]string{"fseventsd": " (file-event log: file churn)", "mds_stores": " (Spotlight index: file churn)"}[name]
		who = append(who, name+" "+f[len(f)-1]+note)
	}
	line := fmt.Sprintf("swap %s%% used%s (cap %s%%)%s", r.Swap, of, limit, why)
	if len(who) > 0 {
		line += "; biggest: " + strings.Join(who, ", ")
	}
	return line
}

// procLimit is the number fork(2) enforces, the smaller of kern.maxprocperuid and `ulimit -u`; HW_HEAVY_PROC_LIMIT forces it.
// setup/proc-limit.sh is its Bash twin, for go-test-core.sh.
func procLimit(getenv func(string) string) int {
	if v := getenv("HW_HEAVY_PROC_LIMIT"); v != "" {
		n, _ := strconv.Atoi(v)
		return n
	}
	limit := 0
	for _, v := range []string{output("sysctl", "-n", "kern.maxprocperuid"), output("sh", "-c", "ulimit -u")} {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && (limit == 0 || n < limit) {
			limit = n
		}
	}
	return limit
}

// idle reads the console's idle seconds from ioreg's HIDIdleTime (ns); a host without ioreg cannot say.
func idle(out string) int {
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); strings.Contains(l, `"HIDIdleTime"`) && digits(f[len(f)-1]) {
			ns, _ := strconv.ParseInt(f[len(f)-1], 10, 64)
			return int(ns / 1e9)
		}
	}
	return -1
}

// Headroom refuses a job this user's process table leaves no room to fork (16/11, ~3443 orphaned `cat` of a limit of 4000):
// one line, "" when it fits or the machine cannot say. The room is a quarter of the limit, 100 to 1000;
// HW_HEAVY_PROC_HEADROOM sets it flat and 0 turns the check off.
func (h *Host) Headroom() string {
	limit := h.Limit()
	if limit <= 0 {
		return ""
	}
	head := envInt(h.Getenv, "HW_HEAVY_PROC_HEADROOM", min(max(limit/4, 100), 1000))
	n := len(strings.Fields(h.Mine()))
	if head == 0 || n == 0 || limit-n >= head {
		return ""
	}
	return fmt.Sprintf("this user runs %d processes of a limit of %d, under the %d free a heavy job needs (HW_HEAVY_PROC_HEADROOM=0 runs anyway)", n, limit, head)
}
