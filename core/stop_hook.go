package main

// `hw-core stop-hook stop`: bin/hw-stop-hook.sh in Go. The Stop hook every wired Claude Code session runs at
// each turn end, with its stdin the Stop payload. bin/hw-stop-hook.sh execs this; since 0.7.0 there is no bash body.
// The exit status is this one's.
//
// What it does, in the order of the bash it ported:
//
//	guards 1-3   the action is `stop`, the session is a herdr or herdr-core pane, the payload is not a subagent's (`"agent_id"`)
//	             -- anything else is inert, exit 0
//	brainer      renew the brainer's engram session lease; then, when neither HW_TASK nor HW_RUN is set (whatever the engram label),
//	             refuse a handback in the final paragraph (the Python heredoc of the bash, ported below)
//	guards 4-6   an hw EXECUTOR (HW_TASK, HW_RUN, HW_WORKDIR), whose current task has not reported, and whose session is
//	             the one hw registered for the run
//	turn end     `hw executor-turn-end --hook-json`, IN PROCESS (t3_turnend.go) instead of a second `hw` process: that
//	             process is the most of what the bash hook costs. Always in process: `hw` has no bash body for the verb (go-060 S3/S4),
//	             so a pin of it to bash would only have spawned the Go again, and an unset switch used to read as that pin.
//
// IT MUST NEVER BREAK A SESSION: the exit status is 0 whatever happens, a panic included, and stderr is never written.
// What differs from the bash, on purpose: no python3, jq or `hw` has to be on PATH for the Go to run (the bash goes
// silent without them), and Python's `json` accepts `NaN` where Go's refuses it (a transcript line with a NaN inside an
// object is read by the bash and skipped here).

import (
	"bytes"
	"encoding/json"
	"hwcore/internal/runstate"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hwcore/internal/jsonval"

	"hwcore/internal/lanes"
	"hwcore/internal/proc"
)

func runStopHook(args []string, stdout io.Writer, getenv func(string) string, stdin io.Reader) (rc int) {
	defer func() {
		if r := recover(); r != nil {
			rc = 0
		}
	}()
	h := &stopHook{out: stdout, getenv: getenv}
	h.run(args, stdin)
	return 0
}

type stopHook struct {
	out    io.Writer
	getenv func(string) string
	input  string
}

func (h *stopHook) run(args []string, stdin io.Reader) {
	apiError := len(args) > 0 && args[0] == "stop-failure"               // StopFailure: the turn died on an API error (a spent quota) and Stop never fires
	postTool := len(args) > 0 && args[0] == "post-tool"                  // PostToolUse: between two tool calls of one turn, the one clean boundary inside it
	if len(args) == 0 || (args[0] != "stop" && !apiError && !postTool) { // guard 1: the action this file was wired for  # MUTATION-ANCHOR: 855-G01
		return
	}
	g := h.getenv
	// guard 2: inside a pane at all. An hc terminal carries HC_TERMINAL_ID and
	// no HERDR_*, and the app's terminals inherit the launcher's env (P12), so
	// HERDR_ENV alone is not proof. mux decides which backend publishes.
	if g("HC_TERMINAL_ID") == "" && (g("HERDR_ENV") != "1" || g("HERDR_SOCKET_PATH") == "" || g("HERDR_PANE_ID") == "") { // # MUTATION-ANCHOR: 855-G02
		return
	}
	// guard 3: the completed turn, read once (`head -c 262144`; a command substitution drops NULs and trailing newlines)
	data, _ := io.ReadAll(io.LimitReader(stdin, 262144))
	h.input = bashSub(string(data))
	if strings.Contains(h.input, `"agent_id"`) { // # MUTATION-ANCHOR: 855-G03
		h.clockHold(postTool, clockEveryMin*time.Minute)
		return
	}

	if postTool && g("HW_RUN") == "" { // a brainer has no queue to drain between tool calls; it has a brief it just wrote
		h.briefLintOnWrite()
		return
	}
	if g("HW_RUN") == "" && g("BRAIN_ENGRAM_SESSION") != "" && g("ENGRAM_PROJECT") != "" { // # MUTATION-ANCHOR: 855-E01
		h.renewBrainerLease()
	}

	// a brainer is a session with neither HW_TASK nor HW_RUN, whatever its engram label (a lane's brainer carries its lane's,
	// not `brain`): the same predicate as bin/ledger's SessionStart hook. The lane check inside brainerHandback keeps a
	// plain interactive session out of it.
	if g("HW_TASK") == "" && g("HW_RUN") == "" { // # MUTATION-ANCHOR: 855-B01
		h.brainerHandback(!apiError)
		return
	}

	// guard 4: an hw executor
	if g("HW_TASK") == "" || g("HW_RUN") == "" || g("HW_WORKDIR") == "" {
		h.clockHold(postTool, clockEveryMin*time.Minute)
		return
	}
	// guard 5: has this run's CURRENT task already reported (task 1 is the run dir, task N the t<N>/ of `hw next`)
	stateDir := g("HW_WORKDIR") + "/.hw/" + g("HW_RUN")
	seq := ""
	if b, err := os.ReadFile(stateDir + "/task"); err == nil {
		seq = t3Digits(string(b))
	}
	done := stateDir + "/done"
	switch seq {
	case "", "0", "1":
	default:
		done = stateDir + "/t" + seq + "/done" // # MUTATION-ANCHOR: 855-X01
	}
	if isFile(done) { // # MUTATION-ANCHOR: 855-X02
		h.clockHold(postTool, clockDoneHold)
		return
	}
	// guard 6: is THIS session the executor hw registered for the run. Only a registered session narrows it.
	registered := lastLine(receiptValues(stateDir, "session_id"))
	payload := jqRawOr(h.input, "", "session_id")
	if registered != "" && !strings.HasPrefix(registered, "none") && payload != "" && !sameSessionID(payload, registered) { // # MUTATION-ANCHOR: 855-X03
		h.clockHold(postTool, clockEveryMin*time.Minute)
		return
	}
	if postTool {
		h.postTool(stateDir)
		return
	}
	if apiError {
		h.turnEnd("--api-error")
		return
	}
	h.turnEnd("--hook-json")
}

// renewBrainerLease is the block of the bash that keeps a brainer's engram session selectable: POST /sessions carries a
// 30-minute lease, renewed here at every brainer turn end, only on a serve proven to be this machine's store.
func (h *stopHook) renewBrainerLease() {
	t := &t3{app: &app{getenv: h.getenv}, fs: newFsx(h.getenv)}
	cwd, _ := os.Getwd()
	t.engramLeasePost(h.getenv("BRAIN_ENGRAM_SESSION"), h.getenv("ENGRAM_PROJECT"), cwd)
}

// postTool hands a queued ruling to the model between two tool calls, as PostToolUse additionalContext, so a working
// executor reads it now and not at a turn end that a long turn may never reach. Same claim as the turn end and
// done-invoker: each ruling is taken by one rename, so exactly one route delivers it. The same text carries the clock line.
//
// PI (HW_EXECUTOR_VENDOR=pi) delivers THEN claims: pi's adapter appends this text to the tool result and
// kills the hook after its budget, so a claim made here could be recorded as delivered with the text never read. The first
// call only READS the rulings and names them (`hwSent`); once the text is in the result the adapter calls again with
// `hw_delivered` (those names) and the claim is made, only of what it was sent.
func (h *stopHook) postTool(stateDir string) {
	t := &t3{app: &app{getenv: h.getenv}, fs: newFsx(h.getenv)}
	pi := h.getenv("HW_EXECUTOR_VENDOR") == "pi"
	if pi {
		var in struct {
			Delivered []string `json:"hw_delivered"`
		}
		if json.Unmarshal([]byte(h.input), &in) == nil && in.Delivered != nil {
			sent := map[string]bool{}
			for _, name := range in.Delivered {
				sent[stateDir+"/"+filepath.Base(name)] = true
			}
			t.queueClaimOnly(stateDir, "post-tool", sent)
			return
		}
	}
	t.retireAnsweredHolds(runstate.Current(stateDir), h.input) // a prompt that answered a hold started this turn: the first tool call is the first boundary
	t.withdrawHeld(stateDir)
	msg, sentNames := "", []string(nil)
	if pending := t3QueuePending(stateDir); len(pending) > 0 { // every tool call of every executor pays this and the hold check: a stat and a readdir each when there is nothing
		// a message queued with `channel-send --queue` waits for the turn end: only the rulings are claimed here
		ruling, ok := "", false
		if pi {
			var files map[string]bool
			if ruling, files = queueBody(stateDir, t3RulingsOnly(pending)); ruling != "" {
				ok = true
				for f := range files {
					sentNames = append(sentNames, filepath.Base(f))
				}
			}
		} else {
			ruling, ok = t.queueClaimOnly(stateDir, "post-tool", t3RulingsOnly(pending))
		}
		if ok {
			msg = "RULING FROM YOUR BRAINER, queued with `hw ruling` while you were working and delivered now, between two tool calls, because it changes the premise of your work. Read it before your next step, and if it contradicts what you have already done, say so rather than quietly redoing it.\n\n" + ruling
		}
	}
	if line := h.clockLine(stateDir); line != "" { // the executor's clock (stop_hook_clock.go), throttled
		if msg != "" {
			msg += "\n\n"
		}
		msg += line
	}
	if msg == "" {
		return
	}
	sent := ""
	if len(sentNames) > 0 {
		b, _ := json.Marshal(sentNames)
		sent = ",\"hwSent\":" + string(b)
	}
	io.WriteString(h.out, "{\"hookSpecificOutput\":{\"hookEventName\":\"PostToolUse\",\"additionalContext\":"+t3PyJSONStr(msg)+sent+"}}\n")
}

// turnEnd is `hw executor-turn-end --hook-json` with HW_TURN_END_PAYLOAD the hook's input: its stdout (the block JSON)
// is the hook's; its stderr is not.
func (h *stopHook) turnEnd(flag string) {
	inner := h.getenv
	getenv := func(k string) string {
		if k == "HW_TURN_END_PAYLOAD" {
			return h.input
		}
		return inner(k)
	}
	t := proc.NewTerm(h.out, io.Discard, false)
	brain := brainRoot(getenv)
	home := getenv("HOME")
	file := getenv("HW_PROJECTS_JSON")
	if file == "" {
		file = filepath.Join(brain, "projects.json")
	}
	tab, _ := lanes.LoadTable(file, home) // a table that does not load: `hw` dies before the verb, and the hook is silent
	if tab == nil {
		return
	}
	work := getenv("WORK")
	if work == "" {
		work = tab.Work
	}
	a := &app{Term: t, args: []string{flag}, getenv: getenv, stdin: strings.NewReader("")}
	a.c = &lanes.Ctx{T: tab, Brain: brain, Work: work, Home: home, Getenv: getenv}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(proc.ExitNow); !ok {
					panic(r)
				}
			}
		}()
		a.cmdT3("executor-turn-end")
	}()
}

// ── the brainer's handback refusal: the Python heredoc of the bash ───────────────────────────────────────────────

// pySpaceClass is the characters Python's `\s` (and str.split, str.strip) take for white space.
const pySpaceClass = `\t-\r\x1c-\x20\x85\xa0\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

func pyFields(s string) []string { return strings.FieldsFunc(s, jsonval.PyIsSpace) }

func pyNorm(s string) string { return strings.Join(pyFields(jsonval.PyCasefold(s)), " ") }

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

var (
	reParagraph = regexp.MustCompile(`\n[` + pySpaceClass + `]*\n`)
	reBoundary  = regexp.MustCompile(`(?im)^human boundary:[` + pySpaceClass + `]+[^` + pySpaceClass + `]`)
	reChecked   = regexp.MustCompile(`(?im)^checked:[` + pySpaceClass + `]+[^` + pySpaceClass + `]`)
	reGuillemet = regexp.MustCompile(`«[^»\n]*»|“[^”\n]*”`)
	reProposal  = regexp.MustCompile(`(?im)^(?:not requested|no pedido):[` + pySpaceClass + `]+[^` + pySpaceClass + `]`)
	reAmbiguous = regexp.MustCompile(`(?im)^(?:ambiguous|ambiguo):[` + pySpaceClass + `]*[«"“]([^»"”\n]{3,})[»"”][` + pySpaceClass + `]*[-—–:,]*[` + pySpaceClass + `]*(.+)$`)
	reReadings  = regexp.MustCompile(`[` + pySpaceClass + `]+(?:/|\||o|or|vs\.?)[` + pySpaceClass + `]+`)
	reTwoWord   = regexp.MustCompile(`[\p{L}\p{N}_]{2}`)
	reFence     = regexp.MustCompile("(?s)```.*?```")
	reInline    = regexp.MustCompile("`[^`\n]*`")
	reQuoted    = regexp.MustCompile(`"[^"\n]*"`)
)

// the concrete handback forms. Each starts and ends on a word character, and Python's `\b` there is Unicode-aware where
// RE2's is not, so the boundary is checked by hand (hasWord).
var handbackPatterns = func() []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, p := range []string{
		`decime si (?:querés|quieres) que`,
		`avisame si (?:querés|quieres) que`,
		`(?:querés|quieres) que`,
		`sigue(?:n)? siendo (?:tuyo|tuya|tuyos|tuyas|suyo|suya|suyos|suyas)`,
		`necesita(?:n)? (?:un |una )?dueñ[oa]`,
		`let me know if you want me to`,
		`tell me if you want me to`,
		`do you want me to`,
		`would you like me to`,
		`should i`,
		`remains? yours`,
		`needs? an? owner`,
	} {
		out = append(out, regexp.MustCompile(p))
	}
	return out
}()

// the forms of asking him for an OK: «¿OK a X?», «¿lanzo…?», «¿lo lanzo…?», «¿me das tu OK…?», «espera tu OK», «need your approval», «OK to deploy?». A wait or a need
// within a few words of the OK counts; «sin tu OK», «no hace falta tu OK» and «con tu OK» (a standing rule) are not requests.
const okNoun = `(?:ok|okay|visto bueno|aprobaci[oó]n|autorizaci[oó]n|permiso|luz verde|go-ahead|go ahead|approval|sign-off)`

var reOKRequest = regexp.MustCompile(strings.Join([]string{
	`¿(?:okay|ok)`,
	`¿(?:me |nos )?(?:das|dás|tengo|tenemos|cuento con|confirmas|confirmás)[^.?!:;\n]{0,15} tu ` + okNoun,
	`¿(?:(?:lo|la|los|las|se) )?(?:lanzo|apruebo|autorizo|despliego|mergeo|promuevo|procedo|avanzo|dispatcho|pusheo|deployo)`,
	`(?:espera|esperan|esperamos|espero|esperando|aguardo|aguardando|pendiente|falta|faltan|necesito|necesita|necesitan|necesitamos|necesitando|pido|requiere|requieren)[^.?!:;\n]{0,25} (?:tu|su) ` + okNoun,
	`(?:need|needs|needing|waiting (?:on|for)|awaiting|pending|require|requires) your ` + okNoun,
	`(?:ok|okay) to (?:launch|deploy|merge|ship|proceed|promote|push|dispatch|run)[^.!?\n]{0,40}\?`,
}, "|"))

// «no hace falta tu OK», «ya no espera tu OK», «does not need your OK»: the verb is negated, so the sentence asks nothing.
var reOKNegated = regexp.MustCompile(`(?:\b(?:no|ya no|todav[ií]a no|not|no longer)|n't) (?:hace |hacen )?(?:falta|faltan|espera|esperan|esperamos|espero|necesito|necesita|necesitan|necesitamos|pido|requiere|requieren|need|needs|require|requires)\b`)

// the reason is a constant but for the operator's name.
func okRequestReason(operator string) string {
	return "Your closing message asks " + operator + " for an OK. His orders in force (the ledger) may already cover it: " +
		"check them and answer the lane yourself, or ask one closed question ending " +
		"'Checked: <order numbers, or \"none names it\">'."
}

// withoutExamples drops fenced and inline code and "quoted" text: examples are not what the brainer hands back.
func withoutExamples(s string) string {
	return reQuoted.ReplaceAllString(reInline.ReplaceAllString(reFence.ReplaceAllString(s, " "), " "), " ")
}

// hasWord is re.search(r"\b<re>\b", s).
func hasWord(re *regexp.Regexp, s string) bool {
	for from := 0; from <= len(s); {
		loc := re.FindStringIndex(s[from:])
		if loc == nil {
			return false
		}
		start, end := from+loc[0], from+loc[1]
		before, _ := utf8.DecodeLastRuneInString(s[:start])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if (start == 0 || !isWordRune(before)) && (end == len(s) || !isWordRune(after)) {
			return true
		}
		from = start + 1
		for from < len(s) && !utf8.RuneStart(s[from]) {
			from++
		}
	}
	return false
}

// the reason is a constant but for the operator's name.
func handbackReason(operator string) string {
	return "A mechanical handback signature appeared in your final paragraph. " +
		"Do not ask " + operator + " to choose or own reversible, scoped work: decide and act now. " +
		"If action crosses a genuine human boundary (money, a third party, an irreversible " +
		"or outward action, or conflicting priorities), do not act; end with " +
		"'Human boundary: <specific boundary and why only " + operator + " can decide>.' " +
		"If the work is something " + operator + " did not ask for, do not launch it either: " +
		"propose it and end with 'Not requested: <what you propose, and that it was not asked for>.' " +
		"If an order of " + operator + "'s reads two ways that lead to different actions, hold only " +
		"what depends on it, ask one closed question, and end with " +
		"'Ambiguous: «<" + operator + "'s exact words>» — <reading A> / <reading B>.'"
}

func (h *stopHook) brainerHandback(completed bool) {
	g := h.getenv
	brain := brainRoot(g)
	file := g("HW_PROJECTS_JSON")
	if file == "" {
		file = filepath.Join(brain, "projects.json")
	}
	tab, _ := lanes.LoadTable(file, g("HOME"))
	if tab == nil || len(tab.Names) == 0 { // a table that does not load disables this refusal
		return
	}
	operator := g("HW_OPERATOR")
	if operator == "" {
		operator = tab.Operator
	}
	if operator == "" {
		operator = "the operator"
	}

	if !utf8.ValidString(h.input) { // Python reads the event with a strict decoder
		return
	}
	var event map[string]any
	if json.Unmarshal([]byte(h.input), &event) != nil || event == nil {
		return
	}
	cwdV, has := event["cwd"]
	if !has {
		cwdV = ""
	}
	cwd, ok := cwdV.(string)
	if !ok { // re.fullmatch of a non-string raises: no output
		return
	}
	quoted := make([]string, len(tab.Names))
	for i, n := range tab.Names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	inLane := regexp.MustCompile(`^` + regexp.QuoteMeta(brain) + `/(?:` + strings.Join(quoted, "|") + `)(?:/.*)?$`)
	if !inLane.MatchString(cwd) { // # MUTATION-ANCHOR: 855-B02
		return
	}

	// The handback guard decides independently. Turn close can carry that refusal in its
	// single answer, including at the cap where no further continuation is allowed.
	var guardReason string
	var guardOK bool
	defer func() {
		if guardReason != "" {
			ok := ""
			if guardOK {
				ok = `,"ok_refusal":true`
			}
			h.out.Write([]byte(`{"decision":"block","reason":` + stopPyJSON(guardReason) + ok + "}\n"))
		}
	}()
	if lane := strings.SplitN(strings.TrimPrefix(cwd, brain+"/"), "/", 2)[0]; completed {
		defer func() {
			if obligationEnabled(brain, lane) {
				if obligationBrainer(brain, lane, cwd, g) {
					answer := obligationStop(brain, lane, obligationNow(), guardReason, g)
					answer.OKRefusal = guardOK
					guardReason = ""
					h.out.Write(append(answer.bytes(), '\n'))
				}
				return
			}
			if !assignmentBrainer(brain, lane, cwd, g) {
				return
			}
			now := time.Now()
			mode := assignmentLaneMode(brain, lane, g)
			if turn, ok := event["turn_close"].(map[string]any); ok && turnCloseLane(brain, lane, g) {
				if answer := settleTurn(brain, lane, now, mode, turn, guardReason, guardOK, operator, g); answer != nil {
					guardReason = ""
					h.out.Write(append(answer, '\n'))
				}
				return
			}
			if guardReason != "" {
				return
			}
			use := assignmentPeek
			if mode == "enforce" {
				use = assignmentClaim
			}
			review, err := assignmentCheck(brain, lane, now, use, func(i *assignmentItem) assignmentRunSignal { return assignmentRunState(i, g, now) })
			if err != nil {
				h.out.Write([]byte(`{"assignment_diagnostic":"assignment gate: state unavailable; existing stop policy still applies"}` + "\n"))
			} else if review.ask != "" {
				h.out.Write([]byte(`{"decision":"block","reason":` + stopPyJSON(review.ask) + "}\n"))
			} else if len(review.open) > 0 && mode == "observe" {
				h.out.Write([]byte(`{"assignment_diagnostic":` + stopPyJSON("assignment gate: observed, nobody was asked: "+strings.Join(review.open, ", ")) + "}\n"))
			}
		}()
	}

	message, ok := event["last_assistant_message"].(string)
	if !ok || jsonval.PyStrip(message) == "" {
		return
	}
	var paragraphs []string
	for _, part := range reParagraph.Split(message, -1) {
		if p := jsonval.PyStrip(part); p != "" {
			paragraphs = append(paragraphs, p)
		}
	}
	if len(paragraphs) == 0 {
		return
	}
	final := paragraphs[len(paragraphs)-1]

	// the three legal exits: a human boundary, a proposal of unrequested work, an order that reads two ways
	if reBoundary.MatchString(final) { // # MUTATION-ANCHOR: 855-B03
		return
	}
	if reProposal.MatchString(final) { // # MUTATION-ANCHOR: 855-B04
		return
	}
	okExit := reChecked.MatchString(final)                                                                                              // # MUTATION-ANCHOR: 855-B07
	if m := reAmbiguous.FindStringSubmatch(final); m != nil && namesTwoReadings(m[2]) && operatorSaid(m[1], event["transcript_path"]) { // # MUTATION-ANCHOR: 855-B05
		return
	}

	// examples and quoted material are not what the brainer hands back
	candidate := pyNorm(withoutExamples(final))
	hit := false
	for _, re := range handbackPatterns {
		if hasWord(re, candidate) { // # MUTATION-ANCHOR: 855-B06
			hit = true
			break
		}
	}
	reason := handbackReason(operator)
	// the OK refusal comes once per turn: the Stop that follows a refusal carries stop_hook_active, and passes
	active, _ := event["stop_hook_active"].(bool) // # MUTATION-ANCHOR: 855-B09
	if !hit && !okExit && !active {
		// the ask counts anywhere in the closing message, not only its last paragraph: a status line after it does not answer it
		okText := reOKNegated.ReplaceAllString(reGuillemet.ReplaceAllString(pyNorm(withoutExamples(message)), " "), " ") // his words quoted in a report are not a request
		if hasWord(reOKRequest, okText) {                                                                                // # MUTATION-ANCHOR: 855-B08
			reason, hit, guardOK = okRequestReason(operator), true, true
		}
	}
	if hit {
		guardReason = reason
	}
}

// stopPyJSON is json.dumps(s) for a str: ensure_ascii, so every non-ASCII character is \uXXXX.
func stopPyJSON(s string) string { return t3PyJSONStr(s) }

func namesTwoReadings(rest string) bool {
	rest = jsonval.PyStrip(rest)
	loc := reReadings.FindStringIndex(rest)
	if loc == nil {
		return false
	}
	return reTwoWord.MatchString(rest[:loc[0]]) && reTwoWord.MatchString(rest[loc[1]:])
}

// operatorSaid is operator_said: the quote is in one of the operator's recent messages, or the transcript is unreadable.
func operatorSaid(words string, transcript any) bool {
	path := ""
	switch p := transcript.(type) {
	case nil:
	case string:
		path = p
	default: // a non-string path is neither a file nor a failure the bash survives: unreadable
		return true
	}
	said, ok := operatorTexts(path)
	if !ok {
		return true
	}
	w := pyNorm(words)
	for _, text := range said {
		if strings.Contains(pyNorm(text), w) {
			return true
		}
	}
	return false
}

func stopTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// operatorTexts is operator_texts: the operator's last ten messages of the tail (4 MiB) of the transcript, and false
// when it cannot be read (the bash's None).
func operatorTexts(path string) (texts []string, ok bool) {
	const keep, tail = 10, 4 << 20
	f, err := os.Open(path)
	if err != nil || path == "" {
		return nil, false
	}
	defer f.Close()
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, false
	}
	off := end - tail
	if off < 0 {
		off = 0
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, false
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, false
	}
	var sb strings.Builder
	for i := 0; i < len(raw); { // bytes.decode("utf-8", "replace"): one U+FFFD per bad byte
		r, sz := utf8.DecodeRune(raw[i:])
		if r == utf8.RuneError && sz == 1 {
			sb.WriteRune(0xfffd)
		} else {
			sb.Write(raw[i : i+sz])
		}
		i += sz
	}
	for _, line := range pySplitLines(sb.String()) {
		var entry any
		if json.Unmarshal([]byte(line), &entry) != nil {
			continue
		}
		e, isDict := entry.(map[string]any)
		if !isDict || stopTruthy(e["isMeta"]) {
			continue
		}
		// Claude's transcript says {"type":"user"}; a pi brainer's session file says {"type":"message"} with role "user"
		// (setup/pi/hw-brainer.ts hands it as transcript_path), so the operator's words are read from either
		if m, _ := e["message"].(map[string]any); e["type"] != "user" && (e["type"] != "message" || m["role"] != "user") {
			continue
		}
		var content any
		msg := e["message"]
		if !stopTruthy(msg) {
			content = nil
		} else if m, isMap := msg.(map[string]any); isMap {
			content = m["content"]
		} else {
			return nil, false // .get of a non-dict raises: the whole read is None
		}
		if parts, isList := content.([]any); isList {
			var joined []string
			for _, part := range parts {
				pm, isMap := part.(map[string]any)
				if !isMap {
					continue
				}
				tv, has := pm["text"]
				if !has {
					continue
				}
				s, isStr := tv.(string)
				if !isStr {
					return nil, false // " ".join of a non-str raises
				}
				joined = append(joined, s)
			}
			content = strings.Join(joined, " ")
		}
		if s, isStr := content.(string); isStr && jsonval.PyStrip(s) != "" && !strings.HasPrefix(s, "Stop hook feedback") {
			texts = append(texts, s)
			if len(texts) > keep {
				texts = texts[len(texts)-keep:]
			}
		}
	}
	return texts, len(texts) > 0
}

// briefLintOnWrite is the PostToolUse of a brainer that just wrote or edited <brain>/<lane>/briefs/<task>.md: it prints, as
// additionalContext in the same turn, the ✗ lines the dispatch of that brief would print for the gates that read only the brief
// (`hw-core brief-lint`, t5_brief_lint.go). A clean brief, any other file and any other tool print nothing.
func (h *stopHook) briefLintOnWrite() {
	if !strings.Contains(h.input, "/briefs/") { // every tool call of every brainer pays this: one scan of a small payload
		return
	}
	var in struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			FilePath string `json:"file_path"`
		} `json:"tool_input"`
	}
	if json.Unmarshal([]byte(h.input), &in) != nil || (in.ToolName != "Write" && in.ToolName != "Edit" && in.ToolName != "MultiEdit") {
		return
	}
	lane, task, ok := briefPathParts(brainRoot(h.getenv), in.ToolInput.FilePath)
	if !ok {
		return
	}
	var out, errb bytes.Buffer
	runWith([]string{"brief-lint", lane, task, "--brief", in.ToolInput.FilePath}, &out, &errb, false, h.getenv, strings.NewReader(""))
	msg := strings.TrimSpace(out.String())
	if msg == "" {
		return
	}
	io.WriteString(h.out, "{\"hookSpecificOutput\":{\"hookEventName\":\"PostToolUse\",\"additionalContext\":"+t3PyJSONStr(msg)+"}}\n")
}

// briefPathParts is lane and task of <brain>/<lane>/briefs/<task>.md, and only of that: not a brief inside a worktree, not an
// archived one (briefs/archive/…), not an asset.
func briefPathParts(brain, file string) (lane, task string, ok bool) {
	if !filepath.IsAbs(file) || !strings.HasSuffix(file, ".md") {
		return "", "", false
	}
	dir := filepath.Dir(file)
	if filepath.Base(dir) != "briefs" {
		return "", "", false
	}
	laneDir, ok := lrcPhys(filepath.Dir(dir)) // a path typed through a symlink (/tmp, a moved root) is the same brief
	root, ok2 := lrcPhys(brain)
	if !ok || !ok2 || filepath.Dir(laneDir) != root {
		return "", "", false
	}
	return filepath.Base(laneDir), strings.TrimSuffix(filepath.Base(file), ".md"), true
}
