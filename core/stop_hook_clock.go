package main

// The executor's clock: one line of PostToolUse additionalContext with the real elapsed time and the limits the model
// cannot see (Anthropic's harness post: a model given the real clock and its limits paces itself by them).
//
//	elapsed 42 min since dispatch · lease 118 min left · 5h bar 93%
//
// Each part only when hw knows it: elapsed always (the run id is a local timestamp; after `hw next`, the mtime of the
// run's `task` counter); the lease when the run has a live chaining lease; the bar when the account's usage file
// (bin/statusline-usage-tee writes it) is at most 10 min old. THROTTLE: once every clockEveryMin minutes -- a test cycle
// here is ~10 min, so a line per cycle is the pace the model can act on, and one per tool call is noise. NEAR A LIMIT (a
// lease under 15 min, the bar at 90% or more) the line goes out on every tool call. `clock-due` in the run directory
// holds the epoch second before which bin/hw-stop-hook.sh does not even start hw-core (0 = near a limit: always).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	clockEveryMin     = 10
	clockNearLeaseMin = 15
	clockNearBar      = 90
	clockBarMaxAge    = 10 * time.Minute
	clockDoneHold     = 6 * time.Hour // a reported run has no clock to hand over; `hw next` removes the file for the next task
)

var clockNow = time.Now

// clockLine is the line to hand over now, or "" when the throttle holds it back (or the dispatch time is unknown).
func (h *stopHook) clockLine(stateDir string) string {
	now := clockNow()
	prev, _ := readText(stateDir + "/clock-due")
	if due, _ := strconv.ParseInt(strings.TrimSpace(prev), 10, 64); due > now.Unix() {
		return ""
	}
	setDue := func(epoch int64) { // not rewritten when unchanged: near a limit this runs at every tool call
		if v := strconv.FormatInt(epoch, 10) + "\n"; v != prev {
			os.WriteFile(stateDir+"/clock-due", []byte(v), 0o644)
		}
	}
	start, ok := clockStart(stateDir, h.getenv("HW_RUN"))
	if !ok { // no dispatch time to measure from: ask again at the next throttle, not at every tool call
		setDue(now.Add(clockEveryMin * time.Minute).Unix())
		return ""
	}
	parts := []string{"elapsed " + strconv.Itoa(int(now.Sub(start).Minutes())) + " min since dispatch"}
	near, next := false, now.Add(clockEveryMin*time.Minute)
	if until, ok := liveLeaseUntil(stateDir, now); ok {
		left := until.Sub(now)
		parts = append(parts, "lease "+strconv.Itoa(int(left.Minutes()))+" min left")
		if left < clockNearLeaseMin*time.Minute {
			near = true
		} else if edge := leaseNearEdge(until); edge.Before(next) {
			next = edge // the throttle must not sleep through the moment the lease turns near
		}
	}
	if h.barIsOurs(stateDir) {
		if pct, ok := clockBar(h.getenv, now); ok {
			parts = append(parts, "5h bar "+strconv.Itoa(pct)+"%")
			near = near || pct >= clockNearBar
		}
	}
	if near {
		next = time.Unix(0, 0)
	}
	setDue(next.Unix())
	return "[hw clock] " + strings.Join(parts, " · ")
}

// liveLeaseUntil is the end of the run's live chaining lease, when it has one still running.
func liveLeaseUntil(stateDir string, now time.Time) (time.Time, bool) {
	if leaseField(stateDir, "state") != "live" {
		return time.Time{}, false
	}
	until, err := strconv.ParseInt(leaseField(stateDir, "until"), 10, 64)
	if err != nil || until <= now.Unix() {
		return time.Time{}, false
	}
	return time.Unix(until, 0), true
}

// leaseNearEdge is the moment a lease ending at until turns near its limit.
func leaseNearEdge(until time.Time) time.Time { return until.Add(-clockNearLeaseMin * time.Minute) }

// clockHold is the post-tool hook deciding no clock line is wanted for this call (the task reported, not this run's
// executor, a subagent): it writes `clock-due` that far ahead, so bin/hw-stop-hook.sh stops starting hw-core on every tool
// call. Only for a post-tool of a run whose directory exists. It never moves a due already in the future, never replaces a
// near-limit 0 (except the done hold), and is capped at the lease's near-limit edge so the lease/bar line still shows.
func (h *stopHook) clockHold(postTool bool, d time.Duration) {
	run, work := h.getenv("HW_RUN"), h.getenv("HW_WORKDIR")
	if !postTool || run == "" || work == "" {
		return
	}
	dir := work + "/.hw/" + run
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return
	}
	prev, _ := readText(dir + "/clock-due")
	now := clockNow()
	if due, _ := strconv.ParseInt(strings.TrimSpace(prev), 10, 64); due > now.Unix() {
		return // a due already ahead (the executor's own throttle, a lease edge) is not this call's to move
	}
	if strings.TrimSpace(prev) == "0" && d < clockDoneHold { // near a limit: another session's call must not silence the executor's warnings
		return
	}
	if h.barIsOurs(dir) && d < clockDoneHold {
		if pct, ok := clockBar(h.getenv, now); ok && pct >= clockNearBar {
			return // the bar warning is due at every call: a hold would hide it
		}
	}
	until := now.Add(d)
	if lease, ok := liveLeaseUntil(dir, now); ok && d < clockDoneHold {
		if edge := leaseNearEdge(lease); edge.Before(until) {
			until = edge
		}
	}
	if until.Unix() <= now.Unix() {
		return
	}
	os.WriteFile(dir+"/clock-due", []byte(strconv.FormatInt(until.Unix(), 10)+"\n"), 0o644)
}

// barIsOurs: the usage file is a Claude account's. A pi executor spends its own provider's quota, so it shows that bar only
// when pi runs on Claude (the adapter's pi-runtime.json names the provider); on any other, or while it does not say, the
// Claude bar would be another account's number, and at 90% it would also start hw-core on every tool call.
func (h *stopHook) barIsOurs(stateDir string) bool {
	if h.getenv("HW_EXECUTOR_VENDOR") != "pi" {
		return true
	}
	b, _ := os.ReadFile(stateDir + "/pi-runtime.json")
	return jqRawOr(string(b), "", "provider") == "anthropic"
}

// clockStart is when the current task was dispatched: the run id (YYYYMMDD-HHMMSS-PID, local time) for task 1, the
// mtime of the `task` counter `hw next` rewrites for task N.
func clockStart(stateDir, run string) (time.Time, bool) {
	if n := bashTaskSeq(stateDir); n != "" && n != "0" && n != "1" {
		if fi, err := os.Stat(stateDir + "/task"); err == nil {
			return fi.ModTime(), true
		}
	}
	if len(run) < 15 {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("20060102-150405", run[:15], time.Local)
	return t, err == nil
}

// clockBar is the account's 5-hour window, from the usage file bin/statusline-usage-tee keeps: the account is the
// CLAUDE_CONFIG_DIR name (~/.claude-personal -> personal, unset or ~/.claude -> default), as the tee resolves it. The one
// reader of that file in hw: anything else that needs the bar calls this.
func clockBar(getenv func(string) string, now time.Time) (int, bool) {
	cfg := getenv("CLAUDE_CONFIG_DIR")
	if cfg == "" {
		cfg = getenv("HOME") + "/.claude"
	}
	base := filepath.Base(cfg)
	acct := strings.TrimPrefix(base, ".claude-")
	if base == ".claude" {
		acct = "default"
	}
	dir := getenv("HW_USAGE_DIR")
	if dir == "" {
		dir = getenv("HOME") + "/.cache/hw/claude-usage"
	}
	var rec struct {
		WrittenAt  int64 `json:"written_at"`
		RateLimits struct {
			FiveHour struct {
				Used *float64 `json:"used_percentage"`
			} `json:"five_hour"`
		} `json:"rate_limits"`
	}
	b, err := os.ReadFile(dir + "/" + acct + ".json")
	if err != nil || json.Unmarshal(b, &rec) != nil || rec.RateLimits.FiveHour.Used == nil {
		return 0, false
	}
	if now.Sub(time.Unix(rec.WrittenAt, 0)) > clockBarMaxAge {
		return 0, false
	}
	return int(*rec.RateLimits.FiveHour.Used), true
}
