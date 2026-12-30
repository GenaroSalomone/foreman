package main

// THE DELIVERY SETTLER. Exit 5 (admitted, not confirmed) is not the end of a delivery: the receiver may write the payload
// into its transcript later (measured 2026-12-13: a brainer mid-/compact took it 16 s after the send, as a user record,
// 3 s before the proof window closed). So every exit 5 starts a detached copy of this command that watches that transcript
// until the payload is in it or HW_SETTLE_BOUND_S passes, and then tells the sender ONCE: one line in its own terminal,
// which it never has to ask for. An outbox entry the send left `uncertain` is settled by the same verdict.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"hwcore/internal/lanes"
	"hwcore/internal/mux"
	"hwcore/invokers"

	"hwcore/internal/proc"
)

const (
	csSettleEnv  = "HW_SETTLE"      // the detached copy's job (JSON): how it knows it is the settler
	csSettleMeta = "HW_SETTLE_META" // the outbox entry of this send, for a caller whose environment does not locate it
	// csSettleMark opens the notice typed into the sender's terminal. A message containing it starts no settler of its own.
	csSettleMark   = "[delivery-settler]"
	csSettleBoundS = 1800
)

// reSettleNotice: the whole message is one notice as settle writes it, alone or in the `<hc from=…>` wrapper. Only that answers
// no reply hold and is no turn somebody else started after a report (core/t3_holdwitness.go). A message that
// quotes the mark, or holds more than the notice, is somebody speaking. setup/pi/hw-executor.ts keeps the same expression.
var reSettleNotice = regexp.MustCompile(`^\s*(?:<hc from="[^"]*">)?` + regexp.QuoteMeta(csSettleMark) + ` (?:your message|envelope \S+) to \S+: ` +
	`(?:(?:landed|seen in the receiver's session) at \d\d:\d\d|NOT (?:landed|confirmed) after \d+ (?:s|min): [^.\n]*)\.(?:</hc>)?\s*$`)

// csSettleNote is what every exit-5 message says in place of a guess.
const csSettleNote = "a delivery settler is watching the receiver's transcript and tells the sender's terminal once: landed at HH:MM, or not landed after 30 min. Do NOT resend"

// outboxRedelivered opens the line `hw outbox flush` writes above the report it redelivers (t3_outbox.go).
const outboxRedelivered = "[redelivered from the outbox: "

// csDoneReport: the message is a done report itself, sent or redelivered, not one that quotes either head. A blocked report
// shares its envelope.
func csDoneReport(message string) bool {
	if rest, ok := strings.CutPrefix(message, outboxRedelivered); ok {
		_, message, _ = strings.Cut(rest, "\n")
	}
	return strings.HasPrefix(message, invokers.DoneReportHead)
}

// A done report that landed is not announced: its sender has nothing left to do, and the pane is about to close.
func (c *chanSend) settleNote() string { return csSettleNoteFor(c.message) }

func csSettleNoteFor(message string) string {
	if csDoneReport(message) {
		return "a delivery settler is watching the receiver's transcript and tells the sender's terminal only if the report has not landed after 30 min. Do NOT resend"
	}
	return csSettleNote
}

type csSettlePi struct{ ID, Session, Text string }

func (p *csSettlePi) landed() bool {
	return (piOffer{id: p.ID, session: p.Session}).received(func(text string) bool { return text == p.Text })
}

type csSettleJob struct {
	Target, Sid, Mark, Message, Sender, SenderVendor, Meta, Out string
	Parent                                                      int
	Typed                                                       int64          `json:",omitempty"` // unix ms of a send typed on the hc route
	Pi                                                          *csSettlePi    `json:",omitempty"`
	Hold                                                        *csSettleHold  `json:",omitempty"`
	Ruling                                                      bool           `json:",omitempty"`
	TurnNotice                                                  *turnNoticeRef `json:",omitempty"`
	NoticeOfferID, NoticeSession                                string         `json:",omitempty"`
}

// csSpawn starts a detached command. Inside a test binary the default refuses: os.Executable() there is the go test binary, and
// re-exec'ing it detached leaves orphans that outlive the run.
var csSpawn = func(cmd *exec.Cmd) error {
	if testing.Testing() {
		return errors.New("no detached copy inside a test binary")
	}
	return csStartDetached(cmd)
}

// csStartDetached is the start itself: a test that needs the real child puts it in csSpawn.
func csStartDetached(cmd *exec.Cmd) error {
	t3Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// csSettleSpawn is what a test injects; nil is the real detached start. Inside a test binary nil starts nothing and says nothing.
var csSettleSpawn func(cmd *exec.Cmd) error

func isSettleVar(n string) bool { return n == csSettleEnv || n == csSettleMeta }

// startSettler is run on every way out with exit 5.
func (c *chanSend) startSettler() {
	c.mu.Lock()
	accepted := c.sent == csAccepted
	c.mu.Unlock()
	// The Herdr shortcut has no transcript witness to watch.
	if accepted { // # MUTATION-ANCHOR: cs-accepted-no-settler
		return
	}
	if testing.Testing() && csSettleSpawn == nil {
		return
	}
	if c.message == "" || strings.Contains(c.message, csSettleMark) {
		return
	}
	job := csSettleJob{Target: c.tgt, Sid: c.settleSid, Mark: c.settleMark, Message: c.message,
		Meta: c.getenv(csSettleMeta), Parent: os.Getppid(), Pi: c.settlePi, TurnNotice: c.turnNotice,
		NoticeOfferID: c.settleNoticeOffer.id, NoticeSession: c.settleNoticeOffer.session,
		Out: fmt.Sprintf("%s/hw-settle-%d-%d.out", sharedLockDir(c.getenv), time.Now().Unix(), os.Getpid())}
	if !c.settleTyped.IsZero() {
		job.Typed = c.settleTyped.UnixMilli()
	}
	if c.holdProven {
		job.Hold, job.Ruling = c.settleHold, c.isRuling
	}
	job.SenderVendor, job.Sender = "herdr", c.getenv("HERDR_PANE_ID")
	if mux.Backend(c.getenv) == mux.HC {
		job.SenderVendor, job.Sender = "hc", c.getenv("HC_TERMINAL_ID")
	}
	exe, err := selfExe()
	if err != nil {
		return
	}
	raw, err := json.Marshal(job)
	if err != nil {
		return
	}
	f, err := os.OpenFile(job.Out, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	cmd := exec.Command(exe, "channel-send")
	cmd.Stdout, cmd.Stderr = f, f
	env := childEnv()
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(env, csSettleEnv+"="+string(raw), "HW_CORE_BIN_DIR="+c.binDir)
	spawn := csSettleSpawn
	if spawn == nil {
		spawn = csSpawn
	}
	if err := spawn(cmd); err != nil {
		os.Remove(job.Out)
		c.printf("channel-send: the delivery settler could not be started (%v): nothing will report this delivery later.\n", err)
		return
	}
	c.printf("channel-send: %s. Its log: %s\n", c.settleNote(), job.Out)
}

var reEnvelope = regexp.MustCompile(`Envelope: (\S+?)\.(?:\s|$)`)

// settle is the detached copy's whole run.
func (c *chanSend) settle(raw string) {
	var job csSettleJob
	if json.Unmarshal([]byte(raw), &job) != nil {
		c.die("unreadable " + csSettleEnv)
	}
	bound := int64(csSettleBoundS)
	if n, ok := csMS(c.env("HW_SETTLE_BOUND_S", "")); ok {
		bound = n
	}
	poll, fixed := csMS(c.env("HW_SETTLE_POLL_MS", ""))
	if !fixed {
		poll = 2000
	}
	c.message = job.Message // the witness (hcLanded) looks for it
	c.holdProven = job.Hold != nil
	what, envelope := "your message", ""
	if m := reEnvelope.FindStringSubmatch(job.Message); m != nil {
		envelope = m[1]
		what = "envelope " + envelope
	}
	claude := job.Sid != "" && job.Mark != ""
	offer := piOffer{id: job.NoticeOfferID, session: job.NoticeSession}
	watchable := job.Pi != nil || claude || offer.id != "" && offer.session != ""
	landed := false
	session, seen := "", time.Time{}
	for deadline := time.Now().Add(time.Duration(bound) * time.Second); ; {
		if _, err := os.Stat(job.Out); err != nil { // the log is gone (a test's tree, a cleaned tmp): nobody is left to tell
			return
		}
		// Read before the look: a verdict rests on one that STARTED after the bound, never on a slow one that only ended after it.
		last := !time.Now().Before(deadline)
		if job.Pi != nil && job.Pi.landed() || offer.landed() {
			landed = true
			break
		}
		if claude {
			if _, ok := c.hcLanded(job.Sid, job.Mark, 1); ok {
				landed = true
				break
			}
		}
		if !watchable && job.Typed > 0 { // a Pi launched a moment ago has no session at send time: ask again each turn
			if session == "" {
				session = csPiSession(job.Target)
			}
			if at, ok := piTypedSeen(session, job.Message, job.Typed); ok {
				seen = at
				break
			}
		}
		if last {
			break
		}
		c.sleep(float64(poll) / 1000)
		if !fixed {
			poll = min(poll*2, 15000)
		}
	}
	if job.Hold != nil && (landed || !seen.IsZero()) {
		c.retireDeliveredReply(*job.Hold, job.Target, job.Ruling)
	}
	verdict := fmt.Sprintf("landed at %s", time.Now().Format("15:04"))
	if !landed && watchable {
		verdict = fmt.Sprintf("NOT landed after %s: it is not in the receiver's transcript", csBoundText(bound))
	} else if !landed && session != "" {
		verdict = fmt.Sprintf("NOT confirmed after %s: it has not been seen in the receiver's session", csBoundText(bound))
	} else if !landed {
		verdict = fmt.Sprintf("NOT confirmed after %s: the receiver has no transcript that can be read", csBoundText(bound))
	}
	if !seen.IsZero() {
		verdict = "seen in the receiver's session at " + seen.Local().Format("15:04")
	}
	line := fmt.Sprintf("%s %s to %s: %s.", csSettleMark, what, job.Target, verdict)
	c.printf("%s\n", line)
	if job.TurnNotice != nil {
		if landed {
			if _, err := job.TurnNotice.pending(true); err != nil {
				c.printf("channel-send: could not persist turn notice receipt: %v\n", err)
			}
		}
		return // Pi observes the receipt on its existing idle tick, not through another prompt
	}
	c.settleTell(job, line, landed)
	if job.Pi == nil {
		c.settleOutbox(job, envelope, landed)
	}
}

// csPiSession is the session file the adapter of hc terminal target names now, "" while it has none.
func csPiSession(target string) string {
	// Reading the hello does not submit an offer. Pi executors may expose only the report socket.
	conn, _, offer, _ := piAdapter(hcDoc(target), true)
	if conn != nil {
		conn.Close()
	}
	return offer.session
}

func piTypedSeen(session, message string, sentMS int64) (time.Time, bool) {
	f, err := os.Open(session)
	if err != nil {
		return time.Time{}, false
	}
	defer f.Close()
	for r := bufio.NewReader(f); ; {
		line, err := r.ReadBytes('\n')
		var e struct {
			Type      string
			Timestamp time.Time
			Message   struct {
				Role    string
				Content []struct{ Type, Text string }
			}
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "message" && e.Message.Role == "user" && e.Timestamp.UnixMilli() >= sentMS {
			text := ""
			for _, block := range e.Message.Content {
				if block.Type == "text" {
					text += block.Text
				}
			}
			if _, wrapped, ok := strings.Cut(text, `">`); text == message || ok && strings.HasPrefix(text, `<hc from="`) && wrapped == message+"</hc>" {
				return e.Timestamp, true
			}
		}
		if err != nil {
			return time.Time{}, false
		}
	}
}

func csBoundText(s int64) string {
	if s >= 60 {
		return strconv.FormatInt(s/60, 10) + " min"
	}
	return strconv.FormatInt(s, 10) + " s"
}

// settleTell types the verdict into the sender's terminal. Only a terminal running an agent: a person's shell would
// execute the line. A sender on a dialog is retried; any other outcome of the send is final (never told twice).
func (c *chanSend) settleTell(job csSettleJob, line string, landed bool) {
	if job.Sender == "" || job.Sender == job.Target || landed && csDoneReport(job.Message) {
		return
	}
	c.vendor = job.SenderVendor // the settler owns this value: it sends nothing else
	for i := 0; i < 20; i++ {
		info, ok := c.agentGet(job.Sender)
		switch jqRawOr(info, "", "result", "agent", "agent_status") {
		case "idle", "working", "done", "error", "blocked":
		default:
			c.printf("channel-send: %s runs no agent this can read (answered=%v): the verdict stays in this log.\n", job.Sender, ok)
			return
		}
		cmd := exec.Command(c.binDir+"/channel-send", "--report", job.SenderVendor, job.Sender, "-", line)
		cmd.Stdout, cmd.Stderr = c.err, c.err
		// the offer file belongs to the report: the notice about it never takes it
		cmd.Env = envWithout(os.Environ(), func(n string) bool { return isSettleVar(n) || n == deliveryOfferEnv })
		if rc := proc.ExitStatus(cmd.Run()); rc != 7 && rc != 1 {
			return
		}
		c.sleep(30)
	}
}

// settleOutbox records the receipt and finalizes only its envelope. Without proof, leave the report pending.
func (c *chanSend) settleOutbox(job csSettleJob, envelope string, landed bool) {
	if !landed {
		return
	}
	meta := job.Meta
	if meta == "" && envelope != "" {
		if wd, run := c.getenv("HW_WORKDIR"), c.getenv("HW_RUN"); wd != "" && run != "" {
			key := string(bytes.Map(func(r rune) rune {
				if r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
					return r
				}
				return '_'
			}, []byte(envelope)))
			for _, pat := range []string{"/outbox/", "/t*/outbox/"} {
				if found, _ := filepath.Glob(wd + "/.hw/" + run + pat + key + ".meta"); len(found) > 0 {
					meta = found[0]
				}
			}
		}
	}
	if meta == "" {
		return
	}
	// the caller marks its entry uncertain AFTER channel-send returns: wait for that, or for the caller to be gone
	b, err := os.ReadFile(meta)
	for i := 0; i < 300 && err == nil && !strings.Contains(string(b), "state=uncertain") && job.Parent > 1 && proc.T3PidAlive(job.Parent); i++ {
		c.sleep(0.1)
		b, err = os.ReadFile(meta)
	}
	project := c.markSettlerLanded(meta, envelope)
	if project == "" {
		return
	}
	// The producer can still be writing its done/waiting markers after it
	// publishes the uncertain entry. Flush would leave a live producer alone.
	pid, _ := strconv.Atoi(t3OutboxField(meta, "pid"))
	for pid > 1 && proc.T3PidAlive(pid) {
		if t3OutboxField(meta, "envelope") != envelope {
			return
		}
		c.sleep(0.1)
	}
	brain := filepath.Dir(filepath.Clean(c.binDir))
	file := c.getenv("HW_PROJECTS_JSON")
	if file == "" {
		file = filepath.Join(brain, "projects.json")
	}
	tab, errs := lanes.LoadTable(file, c.getenv("HOME"))
	if tab == nil {
		c.printf("channel-send: could not load the lane table: %v; receipt kept\n", errs)
		return
	}
	a := &app{Term: proc.NewTerm(c.out, c.err, false), getenv: c.getenv}
	a.c = &lanes.Ctx{T: tab, Brain: brain, Work: nextOr(c.getenv("WORK"), tab.Work), Home: c.getenv("HOME"), Getenv: c.getenv}
	t := &t3{app: a, fs: newFsx(c.getenv)}
	defer t.fs.flush()
	by := time.Now().Add(time.Duration(t3AtoiOr(c.getenv("HW_FLUSH_CLOSE_WAIT_MS"), 5000)) * time.Millisecond)
	t.outboxProcessOne(meta, project, job.Target, by, envelope, nil)
}

// The transcript settler only writes legacy Claude evidence. Claim the message
// before locking the task, as flush does, so the previous flush has finished
// before projecting the receipt. Re-read under the task lock: an exit-5 watcher can
// outlive a report generation.
func (c *chanSend) markSettlerLanded(meta, envelope string) string {
	if envelope == "" || filepath.Base(filepath.Dir(meta)) != "outbox" {
		return ""
	}
	unclaim := c.waitForSettlerLock(strings.TrimSuffix(meta, ".meta")+".msg", meta)
	if unclaim == nil {
		return ""
	}
	defer unclaim()
	state := filepath.Dir(filepath.Dir(meta))
	unlock := c.waitForSettlerLock(state, meta)
	if unlock == nil {
		return ""
	}
	defer unlock()
	if t3OutboxField(meta, "envelope") != envelope ||
		t3OutboxField(meta, "state") != "uncertain" || !outboxCurrent(state, envelope) {
		return ""
	}
	offer := readPiOffer(strings.TrimSuffix(meta, ".meta") + ".offer")
	if offer.typedPi || offer.session != "" {
		return ""
	}
	b, err := os.ReadFile(meta)
	if err != nil {
		return ""
	}
	if t3OutboxField(meta, "landed") == "" {
		if err := writeFileAtomic(meta, append(b, []byte("landed="+time.Now().Format("15:04")+"\n")...)); err != nil {
			c.printf("channel-send: could not update %s\n", meta)
			return ""
		}
	}
	return t3OutboxField(meta, "project")
}

// A detached watcher already has proof. Keep it through contention, but don't
// wait on a vanished lock or a report the holder has already retired.
func (c *chanSend) waitForSettlerLock(path, meta string) func() {
	for isFile(meta) {
		release, held, err := tryLockExisting(path)
		if err != nil || held {
			return release
		}
		if _, err := os.Stat(path); err != nil {
			break
		}
		c.sleep(0.1)
	}
	return nil
}
