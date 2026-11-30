package main

import (
	"fmt"
	"strings"
)

// loadGate is the preflight of a FRESH launch (brain/CLAUDE.md, One heavy run at a time): nothing is launched at >= retroBatchMaxLive
// live executors or load1 > retroBatchMaxLoad. MEASURED 2026-11-29: load1 peaked at 153 after five dispatches, a merge and the full
// gate inside ten minutes. It reads what the retro batch reads (retroLiveExecutors, retroLoad1), so a machine that cannot report
// its load is not held. The re-task route (`hw next`, a reused pane) starts no session and is not gated; `hw review` dispatches
// through this route, so a refused review stays owed (review_owed=1) and `hw review` prints its retry line. A dry run does not
// refuse: it prints the row the launch would die on. A clear machine prints nothing, so the manifest does not vary with the load.
func (d *dsp) loadGate() {
	var over []string
	if live := d.retroLiveExecutors(); live >= retroBatchMaxLive {
		over = append(over, fmt.Sprintf("%d live executors (cap %d)", live, retroBatchMaxLive))
	}
	if l, ok := retroLoad1(); ok && l > retroBatchMaxLoad {
		over = append(over, fmt.Sprintf("load1 %.1f (cap %.0f)", l, retroBatchMaxLoad))
	}
	if len(over) == 0 {
		return
	}
	why := strings.Join(over, ", ")
	switch {
	case d.ignoreLoad != "":
		d.loadLine = "OVERRIDDEN by --ignore-load: " + d.ignoreLoad + " (" + why + ")"
	case d.dispatchDry:
		d.loadLine = "REFUSED — a launch now would not start: " + why + ". Override: --ignore-load \"<why>\""
	default:
		d.die("not launching " + d.proj + ":" + d.task + " — the machine is over its cap: " + why + ". Wait for an executor to close or the load to fall, or override with --ignore-load \"<why>\". Nothing was built.")
	}
}
