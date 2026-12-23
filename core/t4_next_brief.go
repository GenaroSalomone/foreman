package main

// The brief `hw next` delivers, read the way bin/hw reads a launch's: its frontmatter (_brief_declares, the
// Python reader, and the awk readers _brief_fm_value, _brief_kind_for_close, _brief_boundary), the
// authorization it cites (_check_authorizes, _brief_authorization, _next_authorization), and the review it
// chose (_brief_review_mode, _review_gate, _review_receipt). Dispatch helpers (T5), copied.

import (
	"os"
	"regexp"
	"strings"
)

// nextBriefDeclares is the dispatch's brBriefDeclares, one line each: one parser reads a brief's frontmatter.
func nextBriefDeclares(path string) []string {
	if decls := brBriefDeclares(path); decls != "" {
		return strings.Split(decls, "\n")
	}
	return nil
}

// nextDecl is `printf '%s\n' "$BRIEF_DECLS" | awk -F '\t' '$1 == "<key>" { print $2; exit }'`.
func nextDecl(decls []string, key string) string {
	for _, l := range decls {
		f := strings.Split(l, "\t")
		if f[0] == key {
			if len(f) > 1 {
				return f[1]
			}
			return ""
		}
	}
	return ""
}

// unresolvedHandles refuses authorizes: handles the Keychain does not hold; dispatch and `hw next` say the same words.
func unresolvedHandles(missing, user string) string {
	return "the authorization names Keychain handles that do not resolve:" + missing + ". NOTHING was built. The third field is a Keychain handle: a Bitwarden item belongs in secrets: [item], not here. Store each handle with security add-generic-password -s <handle> -a " + user + " -w '<value>' (check: hw <lane> <task> --dry-run)."
}

// nextAuthTrim is _auth_trim: leading and trailing [:space:] off.
func nextAuthTrim(v string) string { return strings.Trim(v, " \t\n\v\f\r") }

// nextAuthorization is _next_authorization: what a brief's `authorizes:` puts in the prompt (who asked, and the
// "<destination> :: <operation> :: <handle>" records), after the same validation the launch runs; false when it
// refused (the refusal is on stderr already). The block's text is the renderer's.
func (a *app) nextAuthorization(brief string) (requested string, entries []string, ok bool) {
	decls := nextBriefDeclares(brief)
	var vals []string
	for _, l := range decls {
		if key, val := brReadKV(l); key == "authorizes" {
			vals = append(vals, val)
		}
	}
	if len(vals) == 0 {
		return "", nil, true
	}
	refuse := func(msg string) (string, []string, bool) {
		a.nextDieSub(msg)
		return "", nil, false
	}
	entries, refusal := authorizeEntries(vals)
	if refusal != "" {
		return refuse(refusal)
	}
	requested = nextDecl(decls, "requested_by")
	if requested == "" { // # MUTATION-ANCHOR: 862-G16
		return refuse("the brief carries authorizes: but cites no request (requested_by:). An authorization nobody asked for is not delivered. NOTHING was built. Add `requested_by: <who, when, and the request in their words>`.")
	}
	if a.keychainAvailable() {
		if missing := missingHandles(entries); missing != "" {
			user := a.getenv("USER")
			if user == "" {
				user = whoami()
			}
			return refuse(unresolvedHandles(missing, user))
		}
	} else {
		a.warn("the authorization's handles were NOT checked: no keychain backend here")
	}
	return requested, entries, true
}

// nextSecrets is _check_secrets' reading of the brief: the Bitwarden items `secrets:` names, "a, b" — what the launch
// renders in its grants block, so a re-task brief carrying them gets the same one. The vault is not asked here, and an
// item the launch would refuse is warned about and left out.
func (a *app) nextSecrets(brief string) string {
	var items []string
	for _, l := range nextBriefDeclares(brief) {
		key, val, _ := strings.Cut(l, "\t")
		if key != "secrets" {
			continue
		}
		got, bad := parseSecretsValue(val)
		for _, b := range bad {
			a.warn("the re-task brief's secrets: names \"" + b + "\", which is not a Bitwarden item name; it is left out of the grants block")
		}
		items = append(items, got...)
	}
	return strings.Join(items, ", ")
}

// nextDieSub is a `die` inside `$( … )`: its line on stderr, and only the subshell ends.
func (a *app) nextDieSub(msg string) {
	a.err.Write([]byte("  " + a.cErr + "✗" + a.c0 + " " + msg + "\n"))
}

// ── the awk readers of one frontmatter key ──────────────────────────────────

// nextFmLines are the lines awk's `NR==1 { if ($0 != "---") exit; next } $0 == "---" { exit }` reads.
func nextFmLines(path string) []string {
	if path == "" || !isFile(path) {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return nextFmLinesOf(data)
}

func nextFmLinesOf(data []byte) []string {
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return nil
	}
	var out []string
	for _, l := range lines[1:] {
		if l == "---" {
			break
		}
		out = append(out, l)
	}
	return out
}

var nextReAwkLead = regexp.MustCompile(`^[^:]*:[ \t\n\v\f\r]*`)

// nextFmValue is _brief_fm_value / _brief_boundary / _brief_deployed_check: the first line whose key
// matches, value trimmed and unquoted once.
func nextFmValue(key, path string) string {
	return nextFmValueOf(key, nextFmLines(path))
}

func nextFmValueOf(key string, lines []string) string {
	re := regexp.MustCompile(`^[ \t\n\v\f\r]*` + regexp.QuoteMeta(key) + `[ \t\n\v\f\r]*:`)
	for _, l := range lines {
		if !re.MatchString(strings.ToLower(l)) {
			continue
		}
		v := nextReAwkLead.ReplaceAllString(l, "")
		v = strings.TrimRight(v, " \t\n\v\f\r")
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		return v
	}
	return ""
}

var nextReKindKey = regexp.MustCompile(`^[ \t\n\v\f\r]*kind[ \t\n\v\f\r]*:`)
var nextReComment = regexp.MustCompile(`[ \t\n\v\f\r]*#.*$`)

// nextKindForClose is _brief_kind_for_close for `hw next` (TASK_KIND is never set on this route).
func nextKindForClose(path string) string {
	for _, l := range nextFmLines(path) {
		if !nextReKindKey.MatchString(strings.ToLower(l)) {
			continue
		}
		v := nextReAwkLead.ReplaceAllString(l, "")
		v = nextReComment.ReplaceAllString(v, "")
		v = strings.Map(func(r rune) rune {
			switch r {
			case '"', '\'', ' ', '\t', '\n', '\v', '\f', '\r':
				return -1
			}
			return r
		}, v)
		return strings.ToLower(v)
	}
	return ""
}

func nextIsBuild(path string) bool {
	k := nextKindForClose(path)
	return k == "" || k == "build"
}

// nextDesignGate is _design_gate_applies; nextChecksGate is _checks_gate_applies.
func nextDesignGate(path string) bool {
	return nextFmValue("boundary", path) != "" && nextIsBuild(path)
}
func nextChecksGate(path string) bool { return nextIsBuild(path) }

// ── the review the brief chose ──────────────────────────────────────────────

// nextReviewMode is `$(_brief_review_mode 2>/dev/null)` over the new brief: "" when it is not a mode hw knows.
func nextReviewMode(brief string) string {
	m, ok := reviewModeOf(reviewRawOf(briefReview(brief)))
	if !ok {
		return ""
	}
	return m
}

// nextJudgmentDayRequired is the launch's `reviewDeclared() && reviewMode() == "judgment-day"` for a re-task: a
// brief that DECLARES judgment-day or a list naming it is held to the required close, never the optional one.
func nextJudgmentDayRequired(brief string) bool {
	return briefReview(brief) != "" && nextReviewMode(brief) == "judgment-day"
}

// nextPluginsDeclared is _plugins_declared over the NEW brief (hw next reads it fresh, never a memo of another).
func nextPluginsDeclared(brief string) []string {
	return reviewPluginsOfList(reviewRawOf(briefReview(brief)))
}

// nextReviewGate is `( BRIEF=<brief>; _review_gate )`: a bad value, or `plugins` with nothing to name, refuses the
// re-task before anything is sent.
func (a *app) nextReviewGate(brief string) {
	mode := reviewGateOf(reviewRawOf(briefReview(brief)), a.die)
	if reviewBareNone(nextIsBuild(brief), briefReview(brief) != "", mode, nextFmValue("review-skip", brief)) {
		a.warn(reviewBareNoneWarning)
	}
}

// roundIgnored is the brief whose `review: none` nextRoundGate set aside because of its RUN, which the brief cannot say.
var roundIgnored string

// briefReview is the brief's `review:` value. A bare or reasoned `none` on a fix round reads as absent: the review is owed.
func briefReview(brief string) string {
	v := nextFmValue("review", brief)
	if reviewRawOf(v) == "none" && (brief == roundIgnored || briefRoundOf(brief) != "") {
		return ""
	}
	return v
}

// nextRoundGate ignores `review: none` on a fix round, with a warning: a brief that declares round_of answers a review, and
// a run whose receipt holds review_run is the build `hw review` already judged, so its next task owes the re-check too.
func (a *app) nextRoundGate(brief, rundir string) {
	if brief == "" || reviewRawOf(nextFmValue("review", brief)) != "none" {
		return
	}
	parent := briefRoundOf(brief)
	switch {
	case parent != "":
		a.warn(roundNoneWarning("round_of: " + parent))
	case len(receiptValues(rundir, "review_run")) > 0:
		roundIgnored = brief
		a.warn(roundNoneWarning("a run that already has a review (review_run in " + rundir + "/receipt.jsonl)"))
	}
}

// nextSetupIntake requires a re-task build brief to say what it kills, like a fresh dispatch.
// A task text with no brief is a follow-up of the same build.
func (a *app) nextSetupIntake(brief, rundir string, dry bool) {
	if brief == "" { // before any read of the run's env: a re-task with no brief must not read (and complain about) an env file twice
		return
	}
	proj, _ := a.nextRunEnv(rundir, "HW_PROJECT", true)
	if proj != a.c.t.selfLane() || !briefIsBuild(brief) {
		return
	}
	refuse := func(msg string) {
		if dry { // nothing is sent: say what a real re-task would hear
			a.warn("WOULD BE REFUSED (a real re-task is): " + msg)
			return
		}
		a.die(msg + " NOTHING was sent.")
	}
	if briefRoundOf(brief) == "" {
		if msg := killsRefusal(nextDecl(nextBriefDeclares(brief), "kills")); msg != "" {
			refuse(msg)
		}
	}
}

// roundNoneWarning is the one sentence both doors of the round-of rule say.
func roundNoneWarning(what string) string {
	return "the brief declares `review: none`, but it is a fix round (" + what + "): ignored. A fix round answers a review and owes the next one; `hw review` re-checks only what the fix changed."
}

// nextRetiredKeys treats a retired brief key as the launch does (one line, or a refusal), and warns on the body's retired words.
func (a *app) nextRetiredKeys(brief string) {
	for _, l := range nextBriefDeclares(brief) {
		if k, v := brReadKV(l); k == "__retired__" {
			msg, refuse := retiredKeyMessage(v)
			if refuse {
				a.die(msg)
			}
			a.warn(msg)
		}
	}
	for _, w := range retiredBodyWarnings(brief) {
		a.warn(w)
	}
}

// nextIndependentReview is independentReview for a re-task: a build owes the independent review unless `review: none` + `review-skip:`.
func nextIndependentReview(brief string) bool {
	return reviewOwedBy(nextIsBuild(brief), briefReview(brief) != "", nextReviewMode(brief), nextFmValue("review-skip", brief))
}

// nextReviewReceipt is `BRIEF=<brief> _review_receipt <run dir> <key>`: only when the brief declares review:.
func (a *app) nextReviewReceipt(rundir, key, brief string) {
	if briefReview(brief) == "" {
		return
	}
	mode, ok := reviewModeOf(reviewRawOf(briefReview(brief)))
	if !ok {
		return
	}
	a.receiptInto(rundir, key, mode, reviewReceiptSource(brief, mode, nextPluginsDeclared(brief)))
}

// nextReviewerReceipts is lch.reviewerReceipts for a re-task: the gate keys of a `kind: review` brief with `review_of:`, keyed by the
// task they belong to. Without them a reviewer re-tasked by `hw next` closed unbound: done-invoker runs ReviewerGate only on
// `review_of_t<n>`, so a verdict for a head its worktree was not at went through unchecked.
func (a *app) nextReviewerReceipts(rundir, seq, brief string) {
	if nextKindForClose(brief) != "review" {
		return
	}
	of := nextFmValue("review_of", brief)
	if of == "" {
		return
	}
	src := "brief review_of: and review: in " + brief + " at hw next"
	a.receiptInto(rundir, "review_of_t"+seq, of, src+" — the build and the SHA this run judges: its review.md must name this head")
	list, _ := reviewListOf(reviewRawOf(briefReview(brief)))
	if pieces := reviewerPieces(list); len(pieces) > 0 {
		a.receiptInto(rundir, "plugin_review_t"+seq, strings.Join(pieces, ","), src+" — done-invoker proves each piece from the transcript, or takes a review-skip: line")
	}
	if mode, _ := reviewListMode(list); mode == "judgment-day" {
		a.receiptInto(rundir, "review_jd_t"+seq, "1", src+" — this review runs Judgment Day: review.md owes a `jd:` line")
	}
}

// nextJdAgentsReceipt is jdAgentsReceipt for a re-task: the same row, the same condition (pi, a DECLARED
// Judgment Day, and both judges on disk), keyed by the task it belongs to.
func (a *app) nextJdAgentsReceipt(rundir, key, brief, vendor, workdir string) {
	// The same gates the re-task's closing has (`f.jd` in t4_next_msg.go): a resolved base ref and a build kind, or
	// there is no Judgment Day to hold the close to. Judgment Day, both judges, 2026-11-04.
	if (vendor != "pi" && vendor != "claude") || !nextJudgmentDayRequired(brief) || a.nextEnvVal(rundir, "HW_REVIEW_BASE_REF") == "" || !nextIsBuild(brief) || nextIndependentReview(brief) {
		return
	}
	home := a.getenv("HOME")
	cfg := orDefaultStr(a.nextEnvVal(rundir, "CLAUDE_CONFIG_DIR"), home+"/.claude")
	if j, _, _ := jdFacts(vendor, cfg, home, workdir, "", vendor == "pi" && a.explorerFor("").piSubagentsReady()); j != "agents" {
		return
	}
	a.receiptInto(rundir, key, "jd-judge-a,jd-judge-b",
		"brief review: in "+brief+" at hw next, and the judges are registered — done-invoker requires a call to each judge, not `reviewer`, within the Judgment Day budget and frozen ledger")
}

// nextPluginReviewReceipt is the plugin review skills the NEW brief's closing names, keyed by task like the review above.
func (a *app) nextPluginReviewReceipt(rundir, key, brief, vendor string) {
	if !nextIndependentReview(brief) { // the pieces moved to the reviewer; see pluginReviewReceipt
		return
	}
	if piece := closeSimplifyPiece(vendor); piece != "" {
		a.receiptInto(rundir, key, piece, "kind build owing the independent review, on claude, at hw next — done-invoker proves the Skill call `simplify` from the transcript, or takes a review-skip: line")
	}
}

func nextGitOut(dir string, args ...string) (string, error) {
	r := extRun(extCall{Name: "git", Args: append([]string{"-C", dir}, args...)})
	return r.Out, r.errOf()
}

func nextGit(dir string, args ...string) error {
	return extRun(extCall{Name: "git", Args: append([]string{"-C", dir}, args...)}).errOf()
}

func nextExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

// nextCheckBriefModel is the `model:` check of a re-task brief, the twin of nextCheckBriefEffort and the brief door of the same
// ONE check the dispatch runs (modelEffortSuffixRefusal, brDispatchActual): a level written inside the id is refused in the
// words of --effort, and a model the pane was not launched with is refused too, because --model is fixed at the pane's launch
// and hw next cannot change it. A check, never a source. Nothing is sent and the counter does not move.
func (a *app) nextCheckBriefModel(brief, pane, running string) {
	declared := nextDecl(nextBriefDeclares(brief), "model")
	if declared == "" {
		return
	}
	if msg := modelEffortSuffixRefusal(declared, "the brief's model:"); msg != "" {
		a.die(msg + ". NOTHING was sent and the counter did NOT move.")
	}
	if running == "" {
		running = "<unmeasured>"
	}
	if declared != running {
		a.die("the re-task brief declares model=" + declared + " but " + pane + " runs model=" + running + ", fixed at ITS launch: hw next cannot change it. NOTHING was sent and the counter did NOT move. Dispatch a fresh executor with --model " + declared + ", or change the brief if the brief is what is wrong.")
	}
}

// nextCheckBriefEffort is the `effort:` check of a re-task brief, the brief door of the same ONE check the dispatch runs
// (effortRefusal, brBriefDeclares): a level the vendor cannot take is refused in --effort's words. A level the pane was not
// launched with only warns: --effort is fixed at the pane's launch, so the session keeps its own.
func (a *app) nextCheckBriefEffort(brief, vendor, pane, running string) {
	declared := nextDecl(nextBriefDeclares(brief), "effort")
	if declared == "" {
		return
	}
	if msg := effortRefusal(vendor, declared); msg != "" {
		a.die(msg + ". NOTHING was sent and the counter did NOT move.")
	}
	if running == "" {
		running = "<unmeasured>"
	}
	if declared != running {
		a.warn("the re-task brief declares effort=" + declared + " but " + pane + " runs effort=" + running + ", fixed at ITS launch: the session keeps it. Dispatch a fresh executor with --effort " + declared + " if the level matters.")
	}
}

// nextPluginsLoaded is the plugins a pane was launched with: the receipt row `plugins` written at dispatch (absent when the
// brief asked for none, "NOT APPLIED — …" when the vendor loads none). `hw next` and `hw review`'s re-task route both read it.
func nextPluginsLoaded(rundir string) []string {
	if v, rc := reviveReceiptLast(rundir+"/receipt.jsonl", "plugins"); rc == 0 && !strings.HasPrefix(v, "NOT APPLIED") {
		return pluginsOfValue(v)
	}
	return nil
}

// nextCheckBriefPlugins is the `plugins:` check of a re-task brief, the twin of nextCheckBriefEffort: a plugin is loaded when
// a session starts (claude --plugin-dir, pi -e), so hw next cannot add one to a live pane, and a re-task that declares a review
// plugin the pane did not launch with would be told "not installed" by its own executor and close on a review-skip (MEASURED
// 2026-11-10, a lane pane (w7H:p1VT), task 4). The pane's own launch is the receipt row `plugins` written at dispatch
// (absent when the brief asked for none, "NOT APPLIED — …" when the vendor loads none); only claude and pi load plugins, so
// any other vendor is not held to it. A check, never a source. Nothing is sent and the counter does not move.
func (a *app) nextCheckBriefPlugins(brief, vendor, pane, rundir string) {
	if vendor != "claude" && vendor != "pi" { // a run recorded with another vendor predates the removal: not held to it, and no new dispatch can write one
		return
	}
	loaded := nextPluginsLoaded(rundir)
	var missing []string
	for _, n := range nextPluginsDeclared(brief) {
		if !has(loaded, n) { // # MUTATION-ANCHOR: 1150-G17
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return
	}
	have := "none"
	if len(loaded) > 0 {
		have = strings.Join(loaded, ", ")
	}
	a.die("the re-task brief declares plugins " + strings.Join(missing, ", ") + " (review:), but " + pane + " was launched with " + have + ", and a plugin is loaded when a session starts (" + map[string]string{"claude": "--plugin-dir", "pi": "-e"}[vendor] + "): hw next cannot add one to a live pane. NOTHING was sent and the counter did NOT move. Dispatch a fresh executor, which loads them: hw <lane> <task> --fresh. Or change the brief if the brief is what is wrong — an executor that is not given a declared review plugin must not close on a review-skip.")
}
