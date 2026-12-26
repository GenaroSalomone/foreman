package suite

import (
	"encoding/json"
	"math"
	"os"
	"strconv"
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
