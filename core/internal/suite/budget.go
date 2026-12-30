package suite

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Budgets is setup/suite-data/test-budgets.json.
type Budgets struct {
	Threshold float64 `json:"fast_gate_threshold_seconds"`
	Touched   float64 `json:"touched_budget_seconds"`
	Files     map[string]struct {
		Exit    int     `json:"exit"`
		Seconds float64 `json:"seconds"`
	} `json:"files"`
}

// LoadBudgets reads the table; a tree with no readable table has an empty one and the error.
func LoadBudgets(path string) (Budgets, error) {
	b := Budgets{Touched: 90}
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	return b, err
}

func seconds(s float64) time.Duration { return time.Duration(math.Round(s*1000)) * time.Millisecond }

// Own is the last measured time of a subject, 0 when it has none.
func (b Budgets) Own(name string) time.Duration { return seconds(b.Files[name].Seconds) }

// Fast says whether the fast gate judges a subject by time: measured at or under the threshold, or not measured.
func (b Budgets) Fast(name string) bool { return b.Own(name) <= seconds(b.Threshold) }

// Factor multiplies every fast-gate budget: HW_TEST_BUDGET_FACTOR, else 3 on a CI host, else 1.
func Factor(getenv func(string) string) int {
	f := getenv("HW_TEST_BUDGET_FACTOR")
	if n, err := strconv.Atoi(f); err == nil && n > 0 && f[0] >= '1' && f[0] <= '9' {
		return n
	}
	if getenv("CI") == "true" || getenv("GITHUB_ACTIONS") == "true" {
		return 3
	}
	return 1
}

// FastBudget is what the fast gate allows a subject: max(threshold + 1 s, twice its own time) x factor.
func (b Budgets) FastBudget(name string, factor int) time.Duration {
	return max(seconds(b.Threshold)+time.Second, 2*b.Own(name)) * time.Duration(factor)
}

// budgetLoad holds the one-minute load and the immediate CPU probe, both in hundredths.
// A nonpositive CPU count or probe indicates no reading.
type budgetLoad struct {
	load, cpus, probe int
}

// hundredths reads the leading decimal of an injected load digit by digit (2.01 is 201, never a float's 200); junk is 0.
func hundredths(s string) int {
	s = strings.ReplaceAll(s, ",", ".")
	if i := strings.IndexFunc(s, func(c rune) bool { return c != '.' && (c < '0' || c > '9') }); i >= 0 {
		s = s[:i]
	}
	whole, part, _ := strings.Cut(s, ".")
	n, _ := strconv.Atoi(whole + (part + "00")[:2])
	return n
}

func readBudgetLoad(getenv func(string) string, load1 func() (float64, bool)) budgetLoad {
	var r budgetLoad
	if load, cpus := getenv("HW_TEST_LOAD1"), getenv("HW_TEST_NCPU"); load != "" && cpus != "" {
		if n, _ := strconv.Atoi(cpus); n > 0 {
			r.load, r.cpus = hundredths(load), n
		}
	} else if v, ok := load1(); ok {
		r.load, r.cpus = int(v*100), runtime.NumCPU()
	}
	if probe := getenv("HW_TEST_PROBE"); probe != "" {
		r.probe, _ = strconv.Atoi(probe)
	} else if getenv("HW_TEST_LOAD1") == "" {
		// A simulated machine never takes a real reading. This is the original Python
		// CPU probe, used only when asked (never for an in-budget or full-run job).
		out, _ := exec.Command("python3", "-c", `import time
w0, c0 = time.perf_counter(), time.process_time()
x = 0
while time.process_time() - c0 < 0.2:
    x += 1
w, c = time.perf_counter() - w0, time.process_time() - c0
print(int(w / c * 100) if c > 0 else "")`).Output()
		r.probe, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	}
	return r
}

func (r budgetLoad) description() string {
	cpus := "?"
	if r.cpus > 0 {
		cpus = strconv.Itoa(r.cpus)
	}
	return fmt.Sprintf("load1=%d.%02d on %s cpus", r.load/100, r.load%100, cpus)
}

// LoadScale is the test harness's polling multiplier, not the fast-gate or hang-cap limit.
func LoadScale(getenv func(string) string, load1 func() (float64, bool), cap int) int {
	r := readBudgetLoad(getenv, load1)
	s := 1
	if r.cpus > 0 {
		s = (r.load + 100*r.cpus - 1) / (100 * r.cpus)
	}
	if (r.probe+99)/100 > s {
		s = (r.probe + 70) / 100
	}
	return min(max(s, 1), cap)
}

type budgetVerdict struct {
	code         int
	mode, reason string
}

// decideBudget compares integer milliseconds, as the original fast gate did.
// A machine that cannot say how busy it is does not relax the wall budget.
func decideBudget(wall, cpu, limit time.Duration, reading budgetLoad) budgetVerdict {
	w, c, cap := wall.Milliseconds(), cpu.Milliseconds(), limit.Milliseconds()
	switch {
	case w <= cap:
		return budgetVerdict{0, "wall", "within-budget"}
	case reading.cpus <= 0 && reading.probe <= 0:
		return budgetVerdict{1, "wall", "load-unknown"}
	case c <= 0:
		return budgetVerdict{1, "wall", "cpu-unmeasurable"}
	}
	why := ""
	if reading.cpus > 0 && reading.load*2 > 100*reading.cpus {
		why = "saturated"
	} else if reading.probe >= 130 {
		why = "contended-now"
	}
	if why != "" {
		if c <= 2*cap {
			return budgetVerdict{0, "cpu", why}
		}
		return budgetVerdict{1, "cpu", why}
	}
	if c <= cap && w <= cap+cap/4 {
		return budgetVerdict{0, "grace", "waiting"}
	}
	return budgetVerdict{1, "wall", "unsaturated"}
}
