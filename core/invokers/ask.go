package invokers

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"hwcore/internal/chanidx"
	"hwcore/internal/mux"
	"hwcore/internal/runlock"
)

const (
	askMax        = 3
	challengeMax  = 2
	secretMax     = 3
	askMaxChars   = 600
	secretWhyMax  = 200
	askTTLMs      = "3600000"
	askChunks     = 8
	messageTrimWS = " \t\n"
)

// Ask is bin/ask-invoker.
func Ask(c *Ctx, args []string) int {
	c.Prog = "ask-invoker"
	return c.finish(c.exitCode(c.ask(args)))
}

func (c *Ctx) waitMs() int {
	v := c.get("HW_INVOKER_WAIT_MS")
	if v == "" || !isDigits(v) {
		return 90000
	}
	return atoi10(v)
}

// trimRead is what `read -r -d ”` leaves of a heredoc: the whole text without
// its leading and trailing blanks and newlines.
func trimRead(s string) string { return strings.Trim(s, messageTrimWS) }

// askUsage is what `ask-invoker --help` prints, and what a call with no argument at all prints.
const askUsage = "Usage: ask-invoker \"<one question>\" | ask-invoker --challenge \"<what the brief forbids> :: <what you observed>\" | ask-invoker --secret <name> [--read] \"<why>\" (budget: HW_INVOKER_WAIT_MS in the environment)"

// secretName is the item grammar of a value an executor asks for.
var secretName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// askHelp is what `ask-invoker --help` prints: the usage line, the budgets and every exit code. The budgets are askMax,
// challengeMax and askMaxChars above, the wait is waitMs, and the codes are the Die codes of ask below.
const askHelp = askUsage + `

An executor asks its brainer ONE question, or challenges what its brief forbids, and then ENDS ITS TURN: the reply
arrives as its next prompt.

  "<question>"    a question of at most 600 characters, no code fences. A lone '-' reads it from stdin.
  --challenge "<what the brief forbids> :: <what you observed>"
                  contest a prohibition with evidence: both halves, separated by ' :: '.
  --secret <name> [--read] "<why>"
                  ask for a VALUE you do not have, by name ([a-z0-9][a-z0-9._-]*), why in at most 200 characters; then end
                  your turn. A person gives it with hw secret give; you are woken with "<name> is ready: hw secret run <name>
                  --as … -- <cmd>" (or "<name> was declined"), never with the value. Use it by name with hw secret run.
                  --read only when you must reason over the value: hw secret read <name> then prints it, and it enters
                  your transcript. In a brainer's lane directory, --secret queues a durable Bitwarden request
                  for the cockpit's Give button instead (without --read). End your turn there too.
  --help, -h      this text

BUDGETS
  3 asks per task. A challenge has its own budget of 2 per task and spends no ask; so does a --secret, with its own
  budget of 3. A call that is refused spends neither.
  HW_INVOKER_WAIT_MS  how long (milliseconds, default 90000) to wait for a working brainer to finish its turn
                  before sending. Still working after that: the question is NOT sent and nothing is spent. Raise
                  it together with the Bash timeout of the call.

EXIT CODES, because callers branch on them:
  0   delivered (a message that reached the brainer's session counts, even if its turn then failed)
  1   NOT delivered: refused, or the brainer could not be reached. No ask was spent; the message says what clears it.
  5   delivery PENDING: admitted, not confirmed yet. Do NOT re-ask; end your turn.
  64  no argument at all: the usage is printed
  130 killed by SIGINT, 143 by SIGTERM
`

func (c *Ctx) ask(args []string) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		c.printf(c.Stdout, "%s\n", askHelp)
		return nil
	}
	c.loadRoots()

	challenge, secret, secretRead := false, "", false
	if len(args) > 0 {
		switch {
		case args[0] == "--challenge":
			challenge = true
			args = args[1:]
		case args[0] == "--secret":
			if len(args) < 2 || !secretName.MatchString(args[1]) {
				c.exitSpoken = true
				return die("--secret takes the NAME of the value ([a-z0-9][a-z0-9._-]*) and then why you need it: ask-invoker --secret <name> [--read] \"<why>\"")
			}
			secret, args = args[1], args[2:]
			if len(args) > 0 && args[0] == "--read" {
				secretRead, args = true, args[1:]
			}
		case args[0] == "--":
			args = args[1:]
		case args[0] == "-":
		case strings.HasPrefix(args[0], "-"):
			c.exitSpoken = true // nothing was attempted: the piped-exit-code paragraph would bury the one line that says what to do
			return die("unknown option: %s — ask-invoker takes only the question or --challenge (ask-invoker --help)", args[0])
		}
	}

	var question string
	if len(args) > 0 && args[0] == "-" {
		if len(args) != 1 {
			return die("the question was given on argv AND as '-' for stdin — pass it ONE way, not both")
		}
		if c.StdinTTY {
			return die("'-' reads the question from stdin, but stdin is a terminal — pipe or redirect the text in")
		}
		var b []byte
		var err error
		if c.Stdin != nil {
			b, err = io.ReadAll(c.Stdin)
		}
		if err != nil {
			return die("could not read the question from stdin")
		}
		question = strings.TrimRight(string(b), "\n")
		if question == "" {
			return die("stdin for '-' produced no bytes — an empty question delivered would be worse than this refusal")
		}
	} else {
		if len(args) < 1 {
			return die("usage: ask-invoker \"<one question>\" | ask-invoker - (reads the question from stdin)")
		}
		question = strings.Join(args, " ")
	}

	if c.has("HW_INVOKER_PANE") && c.get("HW_INVOKER_PANE") == "" { // 68-M03
		return die("HW_INVOKER_PANE is set and EMPTY, so this call has been told there is no brainer to reach. REFUSING before the run lock, any counter and any delivery: nothing was sent, no ask was spent and no marker was written. That is deliberate — an explicitly empty address is how a test or a smoke run makes the live channel unreachable, and honouring it is why a probe can no longer reach a real brainer by accident (2026-09-02). To report for real, UNSET it (`unset HW_INVOKER_PANE`) so the run's .hw/<run>/env can supply the address, or export the pane id you mean.")
	}

	if err := c.refuseNestedHeadless(); err != nil {
		return err
	}
	if secret != "" && c.get("HW_RUN") == "" && c.get("HW_TASK") == "" && c.get("HW_INVOKER_PANE") == "" && c.selfAddress() != "" {
		if lane := c.SecretLane(); lane != "" {
			return c.askVault(lane, secret, question, secretRead)
		}
	}
	c.adoptEnvFile()
	c.followBrainer()
	if err := c.runLockAcquire(); err != nil {
		return err
	}

	pane := c.get("HW_INVOKER_PANE")
	if pane == "" {
		return die("no HW_INVOKER_PANE — this pane was not launched by hw, so there is no brainer to ask. Report the blocker to %s in this pane instead.", c.operator())
	}
	if c.selfAddress() == "" {
		return die("no HERDR_PANE_ID — not running inside a herdr pane, so the brainer would have nowhere to reply.")
	}
	if err := c.refuseForeignPaneRun(); err != nil { // 1241-M01: the pane is this run's
		return err
	}
	task := c.or("HW_TASK", "unknown")
	project := c.or("HW_PROJECT", "unknown")

	if challenge {
		if !strings.Contains(question, " :: ") {
			return die("a challenge needs both halves, separated by ' :: ': what the brief forbids, and what you OBSERVED that contradicts it. Example: ask-invoker --challenge \"the brief forbids substituting another host :: the prod host answers /health 200 and brief X documented that path\". Without the evidence the brainer has only your opinion, which is not enough to change a contract.")
		}
		if question[strings.Index(question, " :: ")+4:] == "" {
			return die("the evidence half of the challenge is empty")
		}
	}

	why := question
	if secret != "" {
		if n := utf8.RuneCountInString(why); n > secretWhyMax {
			return die("the reason is %d chars, limit is %d. Say in one sentence what the value is for.", n, secretWhyMax)
		}
		mode := "use it by name with hw secret run"
		if secretRead {
			mode = "to READ: it will enter the executor's transcript"
		}
		question = "SECRET REQUEST: " + secret + " (" + mode + ") — " + why
	}
	if n := utf8.RuneCountInString(question); n > askMaxChars {
		return die("question is %d chars, limit is %d: cut %d. Ask the question, do not paste the output. Summarise what you saw in one sentence.", n, askMaxChars, n-askMaxChars)
	}
	if strings.Contains(question, "```") {
		return die("no code fences. Describe what you found; the brainer does not need the raw output.")
	}

	stateDir := c.stateDir()
	if err := os.MkdirAll(stateDir, 0o777); err != nil {
		return &Die{Code: 1}
	}
	max := askMax
	var countFile string
	if challenge {
		countFile = stateDir + "/challenge-count" // 09-M01
		max = challengeMax                        // 09-M02
	} else if secret != "" {
		countFile = stateDir + "/secret-count"
		max = secretMax
	} else {
		countFile = stateDir + "/ask-count"
	}
	count := "0"
	if b, err := os.ReadFile(countFile); err == nil {
		count = strings.TrimRight(string(b), "\n")
	}
	if !isDigits(count) {
		count = "0"
	}
	if atoi10(count) >= max {
		if secret != "" {
			return die("already asked for a value %s times on this task (limit %d), and that budget is its own. Your legal exit is: done-invoker --blocked \"<the value you still need and what would unblock it>\".", count, max)
		}
		if challenge {
			return die("already challenged this brief %s times (limit %d). A brief that is wrong in more than %d places is not a brief to negotiate. Your legal exit is: done-invoker --blocked \"the brief needs another contract correction; include the unresolved prohibition and evidence\".", count, max, max) // 09-M03
		}
		return die("already asked the brainer %s times on this task (limit %d). Repeated round-trips mean the brief was wrong. Your legal exit is: done-invoker --blocked \"<the unresolved question and what would unblock it>\". The cap never requires a silent turn.", count, max) // 45-M01
	}
	seq := atoi10(count) + 1
	label := itoa(seq) + "/" + itoa(max)

	kind := "ask"
	if challenge {
		kind = "challenge"
	} else if secret != "" {
		kind = "secret"
	}
	publishAsk := func(state string) (int, error) {
		tokens, err := tokensJSON(append([]pair{
			{"hw_project", str(project)}, {"hw_task", str(task)}, {"hw_run", str(c.or("HW_RUN", "norun"))},
			{"hw_invoker", str(pane)}, {"ask_seq", str(label)}, {"ask_kind", str(kind)},
			{"ask_state", str(state)}, {"ask_at", str(c.stamp())},
		}, chunkTokens("ask", askChunks, question)...))
		if err != nil {
			return 0, err
		}
		var rc int
		if state == "delivered" {
			rc, err = c.publish(askTTLMs, tokens, "clear")
		} else {
			rc, err = c.publish(askTTLMs, tokens,
				`{"working":"asking brainer (`+label+`)","blocked":"asking brainer (`+label+`)","idle":"asked brainer (`+label+`)"}`)
		}
		c.cockpitKick()
		return rc, err
	}
	pubRC, err := publishAsk("undelivered")
	if err != nil {
		return err
	}
	if pubRC != 0 {
		if pubRC == 3 {
			return die("cannot reach herdr on $HERDR_SOCKET_PATH, so the question could not be recorded and the brainer cannot be prompted. Nothing was spent; report the blocker to %s in this pane.", c.operator())
		}
		c.errf("ask-invoker: warning: question metadata is unverified (herdr-rpc exit %d); continuing to the brainer without a verified record.\n", pubRC)
	}
	pubNote := publicationNote(pubRC)

	envelope := c.envelopePrefix() + ":" + kind + ":" + itoa(seq)
	logicalID := envelope + ":reply" // the hold's own id, and the one the index names for the wake
	pending := stateDir + "/pending-reply-" + itoa(seq)
	intent := "answer"
	if challenge {
		intent = "ruling" // 41-M04
	}
	replyCmd, err := c.replyCommand(logicalID, intent, pending) // writes the hold: the slot is now this ask's
	if err != nil {
		return err
	}
	secretDir := chanidx.Dir(c.get)
	if err := chanidx.Release(secretDir, project, task, pending); err != nil { // whoever named the slot's old hold must not wake this asker
		return die("could not release the channel index entries of the hold slot %s, so nothing was sent: %v", pending, err)
	}
	var msg string
	if challenge {
		msg = trimRead(sprintf(challengeMessage, project, task, c.selfAddress(), label, envelope, question, replyCmd))
	} else if secret != "" {
		msg = trimRead(sprintf(secretMessage, project, task, c.selfAddress(), label, envelope, question, project, task, secret, replyCmd))
	} else {
		msg = trimRead(sprintf(askMessage, project, task, c.selfAddress(), label, envelope, question, replyCmd, c.operator()))
	}

	t0 := c.Now().Unix()
	logAsk := func(outcome string) {
		elapsed := c.Now().Unix() - t0
		f, err := os.OpenFile(stateDir+"/ask-log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
		if err != nil {
			return
		}
		defer f.Close()
		io.WriteString(f, c.stamp()+"\t"+label+"\t"+outcome+"\t"+pane+"\twaited="+itoa(int(elapsed))+"s\tbudget="+itoa(c.waitMs()/1000)+"s\n")
	}

	route := c.route()
	// An active hold of a secret request always has its index entry: it is what `hw secret give` finds the hold by, and the
	// logical id it names so that it can release only this hold (pending-reply-<seq> is shared across ask kinds).
	indexSecret := func() error {
		if secret == "" {
			return nil
		}
		return chanidx.Put(secretDir, project, task, chanidx.Entry{
			Name: secret, Dir: chanidx.DirToAgent, Why: why, Read: secretRead, State: chanidx.StateAsked, At: c.stamp(),
			PendingReply: pending, LogicalID: logicalID, Route: route, Pane: c.selfAddress(),
		})
	}
	rc := c.deliver(msg, "")
	if rc == 5 { // deliver already counted a received-but-failed-turn send (exit 4) as 0
		logAsk("uncertain")
		if c.activatePendingReply(pending, logicalID) == nil {
			if err := indexSecret(); err != nil {
				pubNote += " The channel index could not be written (" + err.Error() + "), so hw secret give cannot find the hold."
			}
		}
		c.cockpitKick()
		os.WriteFile(stateDir+"/delivery-uncertain",
			[]byte("envelope="+envelope+"\nroute="+route+"\nat="+c.stamp()+"\nchannel_send_exit=5\n"), 0o666)
		return &Die{Code: 5, Msg: "delivery PENDING via " + route + " (channel-send exit 5): envelope " + envelope + " was admitted and is not confirmed yet. Do NOT re-ask; end your turn: the delivery settler says here when it landed in " + pane + " (HH:MM), or that it did not after 30 min, and a reply arrives as your next prompt. No ask was spent. " + pubNote}
	}
	if rc != 0 && route != "herdr" {
		logAsk(route + "-failed")
		return die("%s delivery proof failed (exit %d). %s No ask was spent.", route, rc, pubNote)
	}
	if rc == 3 {
		logAsk("unreachable")
		return die("could not wait on %s: either herdr is unreachable on $HERDR_SOCKET_PATH or that pane no longer exists — herdr answers both the same way. Either way the question was NOT delivered and no ask was spent. %s%s Report the blocker to %s in this pane.", pane, pubNote, c.paneSourceNote(), c.operator())
	}
	if rc == 4 {
		logAsk("rejected")
		return die("herdr rejected the wait on %s, so the question was not delivered and no ask was spent. %s Report the blocker to %s in this pane.", pane, pubNote, c.operator())
	}
	if rc == 2 && route == "herdr" {
		logAsk("timeout")
		return die("the brainer at %s was still working after %ds, so the question was NOT sent. Sending it mid-turn would not lose it — it would get answered somewhere inside the turn the brainer is already in, against context you never saw, which is the whole point of this gate. %s No ask was spent (%s of %d used). Either re-run the same command, or give it a longer budget with a matching Bash timeout: HW_INVOKER_WAIT_MS=540000 ask-invoker \"…\". If it keeps failing, stop and report the blocker to %s in this pane.", pane, c.waitMs()/1000, pubNote, count, max, c.operator())
	}
	if rc != 0 {
		logAsk("herdr-failed")
		return die("Herdr delivery failed (exit %d). %s No ask was spent.", rc, pubNote)
	}

	if err := c.activatePendingReply(pending, logicalID); err != nil {
		return die("the brainer received the request, but its pending-reply fact could not be activated at %s", pending)
	}
	if err := os.WriteFile(countFile, []byte(itoa(seq)), 0o666); err != nil {
		return &Die{Code: 1}
	}
	logAsk("delivered")
	if err := indexSecret(); err != nil { // after the count
		return die("the brainer received the request, but the channel index could not be written, so hw secret give cannot find the hold: %v", err)
	}
	c.transcriptAppend(stateDir, strings.ToUpper(kind), envelope, question)
	publishAsk("delivered")
	c.cockpitKick()
	if route == "herdr" {
		c.printf(c.Stdout, "asked the brainer (%s) via %s. The receiver ADMITTED envelope %s (admission only, not proof it was read); %s\n", label, route, envelope, askEndTurn)
	} else {
		c.printf(c.Stdout, "asked the brainer (%s) via %s. The receiver proved delivery of envelope %s; %s\n", label, route, envelope, askEndTurn)
	}
	return nil
}

// SecretLane recognises a brainer by its lane directory, not the vendor or Engram label.
func (c *Ctx) SecretLane() string {
	cwd, err := filepath.EvalSymlinks(c.Cwd)
	root, rootErr := filepath.EvalSymlinks(c.brainRoot())
	if err != nil || rootErr != nil {
		return ""
	}
	rel, err := filepath.Rel(root, cwd)
	if err != nil {
		return ""
	}
	lane, _, _ := strings.Cut(rel, string(filepath.Separator))
	lanes, _ := c.laneTableDoc()["lanes"].(map[string]any)
	if _, ok := lanes[lane]; !ok || !laneNameRe.MatchString(lane) {
		return ""
	}
	return lane
}

func (c *Ctx) askVault(lane, name, why string, read bool) error {
	if read {
		return die("a brainer uses a vault value by name with hw secret run; --read is only for an executor's task channel")
	}
	if n := utf8.RuneCountInString(why); n > secretWhyMax || strings.TrimSpace(why) == "" || strings.Contains(why, "```") {
		return die("say why in one sentence, at most %d characters, no code fences", secretWhyMax)
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return die("could not identify the vault request: %v", err)
	}
	if err := chanidx.Put(chanidx.Dir(c.get), lane, chanidx.BrainerTask, chanidx.Entry{
		Name: name, Dir: chanidx.DirToAgent, Why: why, State: chanidx.StateAsked, At: c.Now().UTC().Format(time.RFC3339Nano),
		Route: mux.Backend(c.get), RequestID: hex.EncodeToString(id[:]),
	}); err != nil {
		return die("could not record the vault request: %v", err)
	}
	c.printf(c.Stdout, "Requested %s for %s. END YOUR TURN: the cockpit offers Give and the answer arrives as your next prompt.\n", name, lane)
	return nil
}

// askEndTurn is what a delivered ask tells the executor: the sleep-poll guard refuses a wait (QA6 N3).
const askEndTurn = "END YOUR TURN now: a delivered ask is a legal turn end, and the reply arrives in this pane as your next prompt. Do not sleep or poll for it (the sleep-poll guard refuses that), and do not report --blocked for it."

// activatePendingReply is the python of ask-invoker: the one `state=undelivered`
// row becomes `state=delivered`, through a temporary file and a rename.
func (c *Ctx) activatePendingReply(path, logicalID string) error {
	if mux.Backend(c.get) == mux.HC {
		unlock, err := runlock.LockReply(filepath.Dir(path))
		if err != nil {
			return err
		}
		defer unlock()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	rows := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	idx, n := -1, 0
	current := false
	for i, r := range rows {
		if r == "logical_id="+logicalID {
			current = true
		}
		if r == "state=undelivered" {
			n++
			idx = i
		}
	}
	if n != 1 || !current {
		return os.ErrInvalid
	}
	rows[idx] = "state=delivered"
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(rows, "\n")+"\n"), 0o666); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

const challengeMessage = `[CONTRACT CHALLENGE — %s:%s, pane %s, challenge %s]
Envelope: %s. Process this envelope even if your inbox coalesced it
with other messages; each envelope needs its own reply.

This is NOT a question about the work. The executor believes the BRIEF is wrong
and has brought evidence:

%s

Rule on it, in one of exactly two ways, and reply straight to the executor:

  %s

  · "the prohibition stands, because <why the evidence does not overturn it>"
  · "the prohibition is lifted for this task: <what is now permitted>"

Do not answer with a discussion. Until you rule, the executor is holding, which
is the correct thing for it to do and an expensive place for it to sit. If the
brief is wrong, fix the brief too — the next task inherits it.
`

const askMessage = `[executor blocked — %s:%s, pane %s, ask %s]
Envelope: %s. Process this envelope even if your inbox coalesced it
with other messages; each envelope needs its own reply.

%s

Answer it or say it is not yours to answer. Reply straight to the executor:

  %s

Do not open its work in your window. If the answer needs a credential, send the
resolver command, never the value. If it needs %s, say so — they are watching
both panes.
`

const secretMessage = `[executor waiting for a value — %s:%s, pane %s, ask %s]
Envelope: %s. Process this envelope even if your inbox coalesced it
with other messages; each envelope needs its own reply.

%s

Only a person can give it: hw secret give %s/%s %s (typed with no echo, in a terminal).
The executor is told it arrived, never the value. Do not relay a value. If it
should not be given, decline for the executor with the reply command:

  %s
`
