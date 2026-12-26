package machine

import (
	"fmt"
	"strings"
	"time"
)

// shortCap is the short lane's cap in seconds.
const shortCap = 120

func hhmm(epoch int64) string { return time.Unix(epoch, 0).Format("15:04") }

func elapsed(secs int64) string {
	switch {
	case secs < 0:
		return "?"
	case secs >= 3600:
		return fmt.Sprintf("%dh%02dm", secs/3600, secs%3600/60)
	}
	return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
}

func (s State) holderText(h Holder) string {
	switch {
	case !h.Taken:
		return "free"
	case h.Owner == "":
		return "taken, owner not written yet"
	case !h.Alive:
		return fmt.Sprintf("DEAD holder (%s pid %s)", h.Tag, h.Owner)
	}
	since := "since " + h.Since
	if digits(h.Since) {
		since = elapsed(s.Now.Unix() - h.Start)
	}
	out := fmt.Sprintf("%s pid %s %s", h.Tag, h.Owner, since)
	if h.Paused != 0 {
		out += "  PAUSED (user active) since " + hhmm(h.Paused)
	}
	if h.Frozen != 0 {
		out += "  FROZEN since " + hhmm(h.Frozen)
	}
	if h.Still != 0 {
		out += "  STILL since " + hhmm(h.Still) + " (no output, almost no CPU)"
	}
	return out
}

func (s State) coldText(h Holder) string {
	if digits(h.Since) {
		return fmt.Sprintf("%s pid %s started %s", h.Tag, h.Owner, hhmm(h.Start))
	}
	tag, pid := h.Tag, h.Owner
	if tag == "" {
		tag = "cold gate"
	}
	if pid == "" {
		pid = "?"
	}
	return tag + " pid " + pid
}

// Status is the text of `setup/heavy --status`; me is the caller's ticket name, "" for none.
func Status(s State, r Readings, me string) string {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, "heavy: "+format+"\n", a...) }
	you := func(t Ticket) string {
		if t.Name == me {
			return "  <- you"
		}
		return ""
	}
	if s.Full != "" {
		line("WAITING, machine out of memory: %s; no slot is handed out until it clears", s.Full)
	}
	for _, h := range s.Slots {
		text := fmt.Sprintf("slot %d: %s", h.Slot, s.holderText(h))
		if h.Taken {
			text += "  [" + h.Class + "]"
		}
		if h.Slot >= 2 {
			text += fmt.Sprintf("  (needs >= %d%% memory free; now %d%%)", s.minFree(h.Slot), max(r.Free, 0))
		}
		line("%s", text)
	}
	if h, ok := s.cold(); ok {
		line("COLD GATE %s: every other job waits until it ends", s.coldText(h))
	}
	order, pos := s.order(), 0
	if len(order) == 0 {
		line("queue: empty")
	}
	for i, t := range order {
		starved := ""
		if t.Class == "setup" && s.starved(t) {
			starved = ", starved"
		}
		if t.Name == me {
			pos = i + 1
		}
		if t.Full {
			starved += ", full suite"
		}
		line("queue %d: %s pid %d  [%s%s]%s", i+1, t.Tag, t.PID, t.Class, starved, you(t))
	}
	if pos != 0 {
		line("you are %d of %d", pos, len(order))
	}
	line("short lane: %s  (<= %ds each, one at a time, beside slot 1)", s.holderText(s.Short), shortCap)
	for i, t := range s.Shorts {
		line("short queue %d: %s pid %d%s", i+1, t.Tag, t.PID, you(t))
	}
	return b.String()
}
