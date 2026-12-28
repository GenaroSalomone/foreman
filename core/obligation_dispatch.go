package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/mux"
	"hwcore/invokers"

	"hwcore/internal/jsonval"

	"hwcore/internal/proc"
)

func obligationEnabled(brain, lane string) bool {
	return assignmentID.MatchString(lane) && invokers.ReadBookMode(filepath.Join(brain, lane, obligationFile)) == invokers.FullControl
}

type workLaunchOptions struct {
	Base, RoundOf, Checkout string
	ReviewOf                string
	Reviewer                bool
	Selection               string // ID:version:claim from the wake that requested this launch
	Next                    *workPlan
}

type workTicket struct {
	brain, lane, attempt string
	generation           uint64
}

func (t *workTicket) save(kind, evidence string) error { return t.saveAt(kind, evidence, "") }

func (t *workTicket) saveAt(kind, evidence, pane string) error {
	if t == nil {
		return nil
	}
	receipt := workDelivery{kind, evidence}
	if kind != "uncertain" {
		// Flush the observed outcome before competing for the lane lock. A
		// timed-out merge must leave a receipt for the next reader to apply.
		snapshot, err := readWorkBook(t.brain, t.lane)
		if err != nil {
			return err
		}
		a := snapshot.Attempts[t.attempt]
		if a == nil || a.Generation != t.generation || a.Identity.Pane != "" && pane != "" && a.Identity.Pane != pane {
			return errors.New("delivery receipt does not match the reservation")
		}
		if a.Delivery != nil {
			if a.Delivery.Kind == kind && (pane == "" || pane == a.Identity.Pane) {
				return nil
			}
			return errors.New("attempt already has a different delivery result")
		}
		if pane == "" {
			pane = a.Identity.Pane
		}
		stored, err := a.publishWorkProof(t.proofPath(a.Identity.Seq), receipt, pane)
		if err != nil {
			return err
		}
		pane, receipt = stored.Pane, stored.Receipt
	}
	return obligationTxn(t.brain, t.lane, func(b *obligationBook) (bool, error) {
		return b.mergeWorkProof(workProof{Attempt: t.attempt, Generation: t.generation, Receipt: receipt, Pane: pane})
	})
}

func readWorkBook(brain, lane string) (*obligationBook, error) {
	raw, err := os.ReadFile(filepath.Join(brain, lane, obligationFile))
	if err != nil {
		return nil, err
	}
	return decodeObligationBook(raw)
}

func (t *workTicket) proofPath(seq string) string {
	return filepath.Join(t.brain, t.lane, ".work-receipts", filepath.Base(filepath.Dir(t.attempt))+"-t"+seq+".json")
}

type workProof struct {
	Attempt    string
	Generation uint64
	Receipt    workDelivery
	Pane       string `json:",omitempty"`
}

func (a *workAttempt) receiptPath() string {
	return filepath.Join(a.Identity.Dir, "work-delivery-t"+a.Identity.Seq+".json")
}

func (a *workAttempt) readReceipt(path string) (*workProof, error) {
	if !filepath.IsAbs(a.Identity.Dir) || !assignmentPositiveSeq(a.Identity.Seq) {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var proof workProof
	if json.Unmarshal(raw, &proof) != nil || proof.Attempt != a.Identity.id() || proof.Generation != a.Generation ||
		(proof.Receipt.Kind != "admitted" && proof.Receipt.Kind != "not-sent") {
		return nil, errors.New("invalid durable work receipt for " + a.Identity.id())
	}
	return &proof, nil
}

func (a *workAttempt) publishWorkProof(path string, receipt workDelivery, pane string) (workProof, error) {
	proof := workProof{Attempt: a.Identity.id(), Generation: a.Generation, Receipt: receipt, Pane: pane}
	err := publishWorkJSON(path, proof)
	if os.IsExist(err) {
		prior, readErr := a.readReceipt(path)
		if readErr == nil && prior != nil && prior.Receipt.Kind == receipt.Kind && prior.Pane == pane {
			return *prior, nil
		}
		return proof, errors.New("the attempt already has a different durable receipt")
	}
	return proof, err
}

func publishWorkJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".work-proof-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Link(f.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (b *obligationBook) mergeWorkProof(proof workProof) (bool, error) {
	a := b.Attempts[proof.Attempt]
	if a == nil || a.Generation != proof.Generation || a.Identity.Pane != "" && proof.Pane != "" && a.Identity.Pane != proof.Pane {
		return false, errors.New("delivery receipt does not match the reservation")
	}
	if a.Delivery != nil && a.Delivery.Kind == proof.Receipt.Kind {
		return false, nil
	}
	changed, err := b.delivery(proof.Attempt, proof.Generation, proof.Receipt)
	if err == nil && a.Identity.Pane == "" && proof.Pane != "" {
		a.Identity.Pane, changed = proof.Pane, true
	}
	return changed, err
}

// A process may die after saving the admission receipt but before committing
// the book. Recover by attempt identity, never by replaying the send.
func (b *obligationBook) reconcileProofs(brain, lane string) bool {
	changed := false
	for key, a := range b.Attempts {
		if a.Delivery != nil || a.Dispatch == "" && a.Evaluation != "attempt/"+a.Identity.Run+"-t"+a.Identity.Seq {
			continue // migrated historical evaluations have no v1 work receipt
		}
		t := workTicket{brain: brain, lane: lane, attempt: key}
		proof, err := a.readReceipt(t.proofPath(a.Identity.Seq))
		if proof == nil && err == nil {
			proof, err = a.readReceipt(a.receiptPath()) // receipts from pre-upgrade senders
		}
		if proof != nil && err == nil {
			var applied bool
			applied, err = b.mergeWorkProof(*proof)
			changed = changed || applied
		}
		// Pre-upgrade books could retain an authenticated report without
		// turning it into admission. Reconcile those on the same query path.
		if a.Delivery == nil && a.Dispatch != "" && a.Report.valid() {
			applied, reportErr := b.mergeWorkProof(a.reportAdmission(a.Identity.Pane))
			changed = changed || applied
			if reportErr != nil {
				err = reportErr
			}
		}
		if err != nil && a.ReceiptError != err.Error() {
			a.ReceiptError = err.Error()
			changed = true // flag only this attempt; unrelated work can proceed
		}
	}
	changed = b.dropClosedByHand() || changed
	return b.reconcileReportedReviews(brain, lane) || changed
}

func (a *workAttempt) closedByHandMark() string {
	return filepath.Join(workReportState(a.Identity), "closed-by-hand")
}

// Known limit: a run closed by force and then revived owes no evaluation until it reports.
func (a *workAttempt) droppedByClose(s *workStep) bool {
	return s.Resolution != nil && s.Resolution.Result == "dropped" && s.Resolution.Evidence == a.closedByHandMark()
}

// A run its brainer closed by hand before it reported owes no evaluation:
// `hw done` marks that task, and closed-ok says its pane did close.
func (b *obligationBook) dropClosedByHand() bool {
	changed := false
	for key, a := range b.Attempts {
		s := b.Steps[a.Evaluation]
		if s == nil || s.Kind != workEvaluate || s.State != workPending || s.Attempt != key || !filepath.IsAbs(a.Identity.Dir) ||
			a.Delivery == nil || a.Delivery.Kind != "admitted" || a.Report != nil || a.PendingReport != nil || len(a.InheritedReports) > 0 {
			continue
		}
		mark := a.closedByHandMark()
		body, ok := readText(mark)
		if !ok || !strings.Contains(body, "reported=no\n") || !isFile(filepath.Join(filepath.Dir(mark), "closed-ok")) {
			continue
		}
		s.resolve("dropped", mark)
		b.ensureDecision(s.Goal)
		changed = true
	}
	return changed
}

func workReviewRound(lane, task, of string) bool {
	r, ok := invokers.ParseAssignmentReview(lane, of, "approve", time.Time{})
	return ok && task != reviewAtTaskName(r.Task, r.Head[:reviewShortLen])
}

func (a *workAttempt) workReviewRef() string {
	if a.ReviewOf != "" {
		return a.ReviewOf
	}
	return receiptValue(a.Identity.Dir, "review_of_t"+a.Identity.Seq)
}

func (a *workAttempt) reviewAlreadyReported() string {
	return "Review already has an authenticated " + a.Report.Status + " report from " + a.Identity.id() + "; use the existing result, do not dispatch another review."
}

func (b *obligationBook) reportedWorkReview(lane, of string) *workAttempt {
	want, ok := invokers.ParseAssignmentReview(lane, of, "approve", time.Time{})
	if !ok {
		return nil
	}
	var latest *workAttempt
	for _, a := range b.Attempts {
		if !a.Report.valid() {
			continue
		}
		ref := a.workReviewRef()
		r, ok := invokers.ParseAssignmentReview(lane, ref, "approve", time.Time{})
		if ok && a.Identity.Task != reviewAtTaskName(r.Task, r.Head[:reviewShortLen]) && r.Task == want.Task && assignmentSameReviewHead(r.Head, want.Head) &&
			(latest == nil || a.Identity.id() > latest.Identity.id()) {
			latest = a
		}
	}
	return latest
}

func reportedWorkReview(brain, lane, of string) *workAttempt {
	b, err := readWorkBook(brain, lane)
	if err != nil {
		return nil
	}
	return b.reportedWorkReview(lane, of)
}

// Keep the exact review reference even if the reviewer's worktree is reaped.
// A report-backed terminal review cannot justify a new dispatch of that head.
func (b *obligationBook) reconcileReportedReviews(brain, lane string) bool {
	byTask := map[string]string{}
	changed := false
	for _, a := range b.Attempts {
		if !a.Report.valid() {
			continue
		}
		of := a.workReviewRef()
		r, ok := invokers.ParseAssignmentReview(lane, of, "approve", time.Time{})
		if !ok || a.Identity.Task == reviewAtTaskName(r.Task, r.Head[:reviewShortLen]) {
			continue
		}
		if a.ReviewOf == "" {
			a.ReviewOf, changed = of, true
		}
		slug := reviewTaskName(r.Task, r.Head[:reviewShortLen])
		if prior := byTask[slug]; prior == "" || of > prior {
			byTask[slug] = of
		}
	}
	if len(byTask) == 0 {
		return changed
	}
	goals := map[string]bool{}
	for _, s := range b.Steps {
		if s.State != workPending || s.Kind != workDispatch || s.Attempt != "" || !assignmentID.MatchString(s.Task) {
			continue
		}
		of := byTask[s.Task]
		brief := filepath.Join(brain, lane, "briefs", s.Task+".md")
		if isFile(brief) {
			// An explicit new head (including the same short slug) wins.
			if nextFmValue("kind", brief) != "review" {
				continue
			}
			of = nextFmValue("review_of", brief)
		}
		if workReviewRound(lane, s.Task, of) {
			if a := b.reportedWorkReview(lane, of); a != nil {
				s.resolve("dropped", a.reviewAlreadyReported())
				goals[s.Goal], changed = true, true
			}
		}
	}
	for goal := range goals {
		b.ensureDecision(goal)
	}
	return changed
}

// Resolve the old human-friendly slug at the boundary; the reservation,
// receipt and report never use it to choose an obligation again. A pending
// but unavailable matching dispatch must not be bypassed as an unlinked send.
func prepareWorkDispatch(brain, lane, slug string, identity workIdentity, hasBrief bool, opts workLaunchOptions, now time.Time, g func(string) string) (*workTicket, error) {
	if !obligationEnabled(brain, lane) || g("HW_CORE_READONLY") == "1" {
		return nil, nil
	}
	if !assignmentLane(brain, lane, g) || filepath.Base(identity.Dir) != identity.Run || !isDir(identity.Dir) {
		return nil, errors.New("invalid lane or run directory for work reservation")
	}
	t := &workTicket{brain: brain, lane: lane, attempt: identity.id()}
	evidence := readWorkEvidence(brain, lane)
	// git runs before the lock is taken: which approved heads this launch's base carries.
	included := map[string]bool{}
	if opts.Checkout != "" {
		// The pending approvals, plus those this transaction is about to raise.
		heads, raised := map[string]bool{}, map[string]bool{}
		if b, err := readWorkBook(brain, lane); err == nil {
			for _, s := range b.Steps {
				if p := s.Dependency; p != nil && p.Review != nil {
					raised[p.Review.Task+"@"+p.Review.Head] = true
					if s.State == workPending {
						heads[p.Review.Head] = true
					}
				}
			}
		}
		for _, r := range evidence.Reviews {
			if !raised[r.Task+"@"+r.Head] {
				heads[r.Head] = true
			}
		}
		for head := range heads {
			included[head] = assignmentBaseIncludes(opts.Checkout, head, opts.Base)
		}
	}
	err := obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		orders, err := obligationOrders(brain, lane, now)
		if err != nil {
			return false, err
		}
		b.reconcileProofs(brain, lane)
		b.applyEvidence(evidence)
		b.observeDispatchEvents(evidence.Installed)
		if workReviewRound(lane, slug, opts.ReviewOf) {
			if a := b.reportedWorkReview(lane, opts.ReviewOf); a != nil {
				return false, errors.New(a.reviewAlreadyReported())
			}
		}
		id, token := "", ""
		matches := func(s *workStep) bool {
			if s == nil || s.Kind != workDispatch || s.State != workPending {
				return false
			}
			p := s.Dependency
			if p == nil || p.Review == nil {
				return s.Task == slug
			}
			if opts.Reviewer || opts.ReviewOf != "" {
				// A review judges the build, it does not act on its approval.
				// A build's explicit reservation still names it by slug.
				return p.Build.Task != "" && s.Task == slug
			}
			r := p.Review
			return opts.Base == r.Task || opts.RoundOf == r.Task || opts.Next != nil && opts.Next.Task == r.Task || assignmentSameReviewHead(opts.Base, r.Head) || included[r.Head]
		}
		if opts.Selection != "" {
			parts := strings.Split(opts.Selection, ":")
			if !hasBrief || len(parts) != 3 {
				return false, errors.New("--work-claim needs the exact STEP:VERSION:CLAIM and its brief")
			}
			id, token = parts[0], parts[2]
			version, parseErr := strconv.ParseUint(parts[1], 10, 64)
			s := b.Steps[id]
			if parseErr != nil || token == "" || !matches(s) || s.Version != version || !s.claimedBy(token, now) || s.Claim.Owner != identity.Owner {
				return false, errors.New("brief does not match that exact work claim")
			}
			t.generation = version
		} else if hasBrief {
			for key, s := range b.Steps {
				if !matches(s) {
					continue
				}
				if id != "" {
					return false, errors.New("brief matches multiple pending dispatch obligations; use the exact --work-claim from wake")
				}
				id, t.generation = key, s.Version
				if s.liveClaim(now) && s.Claim.Owner == identity.Owner {
					token = s.Claim.Token
				}
			}
		}
		if hasBrief && id == "" {
			for _, s := range b.Steps {
				if s.Kind == workEvaluate && s.State == workPending && s.Task == slug && s.Attempt != "" {
					return false, errors.New("this brief still has an attempt to evaluate; do not launch it unlinked")
				}
			}
		}
		if s := b.Steps[id]; s != nil && s.Goal != "" && opts.Next != nil {
			if b.Steps[s.Goal+"/"+opts.Next.Task] != nil {
				return false, errors.New("next reservation already exists; cannot stage a second successor")
			}
		}
		reserved, err := b.reserve(id, t.generation, identity, token, now, now.Add(time.Hour), orders)
		if reserved {
			a := b.Attempts[t.attempt]
			a.ReviewOf = opts.ReviewOf
			if id != "" {
				a.Next = opts.Next
			}
		}
		if err == nil && !reserved {
			err = fmt.Errorf("attempt %s was already reserved; reconcile it without sending", t.attempt)
		}
		return reserved, err
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (l *lch) prepareWorkLaunch(pane string) (*workTicket, error) {
	if l.dispatchDry || l.env("HW_CORE_READONLY") == "1" || !obligationEnabled(l.c.Brain, l.proj) {
		return nil, nil
	}
	identity := workIdentity{l.hwRun, "1", filepath.Join(l.wt, ".hw", l.hwRun), pane, l.invokerPane(), l.task}
	opts := workLaunchOptions{Selection: l.workSelection}
	if l.brief != "" {
		opts.Base, opts.RoundOf, opts.Checkout = l.taskBase(), l.briefDecl("round_of"), l.c.Checkout(l.proj)
		opts.ReviewOf, opts.Reviewer = l.reviewerOf(), l.briefDecl("kind") == "review"
		if l.nextTask != "" {
			opts.Next = &workPlan{l.nextTask, l.nextOrder}
		}
	}
	return prepareWorkDispatch(l.c.Brain, l.proj, l.task, identity, l.brief != "", opts, obligationNow(), l.env)
}

// The launch task digest is written before hc run; an address or a spinner
// alone is never evidence. Match the terminal's exact launch labels and cwd.
func workHCTerminal(lane string, id workIdentity, pane string, limit time.Duration, g func(string) string) jsonval.Jmap {
	if g == nil || g("HC_TERMINAL_ID") == "" || !strings.HasPrefix(pane, "t") || id.Pane != "" && id.Pane != pane {
		return nil
	}
	if _, other := hcRunCore(id.Dir, hcCoreID(g)); other {
		return nil
	}
	raw, ok := hcOut(limit, "get", pane, "--json")
	m, valid := bjParseMap(raw, ok)
	labels, _ := m["labels"].(jsonval.Jmap)
	wd := filepath.Dir(filepath.Dir(id.Dir))
	if !valid || hcStr(m, "address") != pane || filepath.Clean(hcStr(m, "cwd")) != wd ||
		hcStr(labels, "hw_project") != lane || hcStr(labels, "hw_run") != id.Run || hcStr(labels, "hw_task") != id.Task || hcStr(labels, "hw_role") == "dev" {
		return nil
	}
	if owner := hcStr(labels, "hw_invoker"); owner != id.Owner {
		if owner != "" {
			return nil
		}
		// Pre-upgrade launches wrote the owner label only after hc run
		// returned. Recover only from that exact run's persisted launch env.
		if saved, exists, _ := rtRunEnv(id.Dir, "HW_INVOKER_PANE"); !exists || saved != id.Owner {
			return nil
		}
	}
	return m
}

func workHCAddress(lane string, id workIdentity) string {
	if id.Pane != "" {
		return id.Pane
	}
	if pane := receiptValue(id.Dir, "pane"); pane != "" {
		return pane
	}
	if fields := strings.Fields(mkReadSub(filepath.Join(id.Dir, "hc"))); len(fields) == 3 && fields[0] == lane && fields[1] == id.Task {
		return fields[2]
	}
	raw, ok := hcOut(400*time.Millisecond, "ls", "--json", "--label", "hw_project="+lane, "--label", "hw_task="+id.Task, "--label", "hw_run="+id.Run)
	m, valid := bjParseMap(raw, ok)
	list, _ := m["terminals"].([]any)
	if !valid || len(list) != 1 {
		return ""
	}
	return bjRaw(proc.BjGet(list[0], "address"))
}

// Probe outside the lane lock. Only a current, admitted initial launch gains
// a durable receipt, which the ordinary proof merge applies idempotently.
func recoverWorkHC(brain, lane string, now time.Time, g func(string) string) {
	if g == nil || g("HC_TERMINAL_ID") == "" {
		return
	}
	b, err := readWorkBook(brain, lane)
	if err != nil {
		return
	}
	for key, a := range b.Attempts {
		id := a.Identity
		needAdmission := a.Delivery == nil
		needLiveness := !now.Before(a.Deadline) && a.Report == nil && a.Verification == ""
		if (!needAdmission && !needLiveness) || a.Evaluation != "attempt/"+id.Run+"-t"+id.Seq || key != id.id() ||
			(id.Pane != "" && !strings.HasPrefix(id.Pane, "t")) || assignmentGeneration(id.Dir) != id.Seq {
			continue
		}
		if id.Seq != "1" {
			// Old receiver turns belong to earlier tasks on this pane. Only
			// the causal receipt for this generation's exact prompt can help.
			if needAdmission && id.Pane != "" {
				state := workReportState(id)
				digest := strings.TrimSpace(mkReadSub(filepath.Join(state, "next-prompt-sha256")))
				offer := readPiOffer(filepath.Join(state, "next-prompt.offer"))
				if assignmentHash.MatchString(digest) && !offer.typedPi && offer.received(func(text string) bool {
					if wrapped, ok := strings.CutPrefix(text, `<hc from="`); ok {
						_, body, ok := strings.Cut(wrapped, `">`)
						unwrapped, closed := strings.CutSuffix(body, "</hc>")
						return ok && closed && assignmentDigest(unwrapped) == digest
					}
					return assignmentDigest(text) == digest
				}) {
					t := workTicket{brain: brain, lane: lane, attempt: key, generation: a.Generation}
					_ = t.saveAt("admitted", "Pi receipt for task "+id.Seq+"; prompt_sha256="+digest, id.Pane)
				}
			}
			continue
		}
		digest := receiptValue(id.Dir, "brief_sha256")
		if needAdmission && !assignmentHash.MatchString(digest) {
			continue
		}
		pane := workHCAddress(lane, id)
		m := workHCTerminal(lane, id, pane, 400*time.Millisecond, g) // per attempt, inside Stop and the idle wake
		if m == nil {
			continue
		}
		turn := jsonval.PyStr(m["turn"])
		state := hcStr(m, "state")
		working := state == "live" && bjRaw(proc.BjGet(m, "status", "state")) == "working"
		if needAdmission {
			var source string
			if base := receiptValue(id.Dir, "pi_launch_input_base"); base != "" || hcRunsPi(m) {
				n, err := strconv.Atoi(orDefaultStr(base, "0"))
				if raw, readErr := os.ReadFile(filepath.Join(id.Dir, "pi-inputs.jsonl")); readErr == nil && err == nil && n >= 0 &&
					piMatchInputs(string(raw), n, digest, "") == "exact" {
					source = "Pi launch input receipt"
				}
			} else if (state == "live" || state == "finished") && assignmentPositiveSeq(turn) || working {
				source = "HC receiver turn"
			}
			if source != "" {
				t := workTicket{brain: brain, lane: lane, attempt: key, generation: a.Generation}
				_ = t.saveAt("admitted", source+" on "+pane+"; brief_sha256="+digest, pane)
			}
		}
		if needLiveness && working {
			_ = obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
				cur := b.Attempts[key]
				if cur == nil || cur.Generation != a.Generation || cur.Identity.Pane != pane || cur.Delivery == nil ||
					cur.Delivery.Kind != "admitted" || cur.Report != nil || cur.Verification != "" || now.Before(cur.Deadline) ||
					assignmentGeneration(cur.Identity.Dir) != id.Seq {
					return false, nil
				}
				cur.Deadline = now.Add(time.Hour)
				cur.Liveness = "hc observed " + pane + " working at " + now.UTC().Format(time.RFC3339)
				if s := b.Steps[cur.Evaluation]; s != nil && s.State == workPending && s.Attempt == key {
					s.Version++
					s.Claim = nil
				}
				return true, nil
			})
		}
	}
}

func workReportPaneOwns(brain, lane string, id workIdentity, g func(string) string) bool {
	b, err := readWorkBook(brain, lane)
	if err != nil {
		return false
	}
	a := b.attempt(brain, lane, id.id())
	if a == nil || a.Identity.Dir != id.Dir || a.Identity.Owner != id.Owner || a.Identity.Task != id.Task || a.Identity.Seq != id.Seq {
		return false
	}
	m := workHCTerminal(lane, a.Identity, id.Pane, hcReadTimeout, g)
	return m != nil && hcStr(m, "state") == "live"
}

func (a *workAttempt) reportAdmission(pane string) workProof {
	return workProof{Attempt: a.Identity.id(), Generation: a.Generation, Pane: pane,
		Receipt: workDelivery{"admitted", "authenticated report from the reserved attempt: " + a.Report.Digest}}
}

// followWorkOwner re-points an attempt recorded under a relaunched brainer's old address at owner, the address its
// executor now reports to (followBrainer's proof: the old terminal is gone, owner is a live brainer of this lane). The
// executor terminal's hw_invoker label moves with it, first, so a failed relabel leaves both for the next try. An owner
// that was itself relaunched since (an outbox entry's) is still what the attempt records, and the label goes to the one
// live brainer. Anything unproved changes nothing, and the exact owner checks refuse as before.
func followWorkOwner(brain, lane, dir, seq, pane, owner string, g func(string) string) {
	b, err := readWorkBook(brain, lane)
	if err != nil {
		return
	}
	key := filepath.Base(dir) + "/" + seq
	a := b.attempt(brain, lane, key)
	if a == nil || a.Identity.Dir != dir || a.Identity.Owner == owner || a.Identity.Pane != "" && a.Identity.Pane != pane ||
		!mux.IsHCAddress(g, a.Identity.Owner) {
		return
	}
	if _, other := hcRunCore(dir, hcCoreID(g)); other {
		return
	}
	old := a.Identity.Owner
	hc := func(args ...string) (string, bool) { return hcOut(hcReadTimeout, args...) }
	brainers, _ := invokers.LaneBrainers(hc, filepath.Join(brain, lane), old)
	live := owner
	if !slices.Contains(brainers, owner) {
		if len(brainers) != 1 {
			return
		}
		if _, gone := invokers.LaneBrainers(hc, filepath.Join(brain, lane), owner); !gone {
			return
		}
		live = brainers[0]
	}
	raw, ok := hcOut(hcReadTimeout, "get", pane, "--json")
	m, valid := bjParseMap(raw, ok)
	if !valid || bjRaw(proc.BjGet(m, "labels", "hw_run")) != a.Identity.Run {
		return
	}
	if bjRaw(proc.BjGet(m, "labels", "hw_invoker")) == old {
		if _, ok := hcOut(hcReadTimeout, "label", pane, "hw_invoker="+live); !ok {
			return
		}
	}
	_ = obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		cur := b.attempt(brain, lane, key)
		if cur == nil || cur.Identity.Owner != old {
			return false, nil
		}
		cur.Identity.Owner = owner
		return true, nil
	})
}

func workReportState(id workIdentity) string {
	if id.Seq == "1" {
		return id.Dir
	}
	return filepath.Join(id.Dir, "t"+id.Seq)
}

// Rulings are linear within one task generation, so every earlier generation of
// it is an ancestor of the current one, including past a middle report that was
// ruled on before its delivery was proved. Only the current one may succeed.
func workRulingSuccessor(id workIdentity, envelope, predecessor string) bool {
	state := workReportState(id)
	current := outboxGeneration(state)
	base, suffix, ok := strings.Cut(current, ":done:r")
	if !ok || envelope != current {
		return false
	}
	n, err := strconv.Atoi(suffix)
	if err != nil || n < 1 {
		return false
	}
	if predecessor == "" || predecessor == base+":done" {
		return true
	}
	before, ok := strings.CutPrefix(predecessor, base+":done:r")
	k, err := strconv.Atoi(before)
	return ok && err == nil && k >= 1 && k < n
}

func (b *obligationBook) acceptWorkReport(identity workIdentity, report workReport, envelope string) (bool, error) {
	changed, err := b.reportEnvelope(identity, report, envelope)
	if err != nil {
		return false, err
	}
	a := b.Attempts[identity.id()]
	if p := a.PendingReport; p != nil && p.Pane == identity.Pane && p.Envelope == envelope {
		a.PendingReport, changed = nil, true
	}
	if a.Delivery == nil && a.Dispatch != "" {
		applied, err := b.mergeWorkProof(a.reportAdmission(identity.Pane))
		return changed || applied, err
	}
	return changed, nil
}

func obligationReport(brain, lane string, identity workIdentity, report workReport, envelope string) error {
	return obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		if assignmentGeneration(identity.Dir) != identity.Seq || b.attempt(brain, lane, identity.id()) == nil {
			return false, nil // an executor launched before migration need not have a work attempt
		}
		return b.acceptWorkReport(identity, report, envelope)
	})
}

type pendingWorkReceipt struct {
	Identity   workIdentity
	Generation uint64
	Pending    pendingWorkReport
}

func stageUnconfirmedWorkReport(brain, lane string, id workIdentity, report workReport, envelope string) error {
	snapshot, err := readWorkBook(brain, lane)
	if err != nil {
		return err
	}
	a := snapshot.attempt(brain, lane, id.id())
	if a == nil || assignmentGeneration(id.Dir) != id.Seq || a.Report != nil && !workRulingSuccessor(id, envelope, a.ReportEnvelope) {
		return nil
	}
	if !a.matchesReport(id, report) {
		return errors.New("unconfirmed report does not match the exact attempt")
	}
	p := pendingWorkReport{id.Pane, envelope, report}
	t := workTicket{brain: brain, lane: lane, attempt: id.id()}
	path := t.proofPath(id.Seq) + ".report." + assignmentDigest(envelope)
	r := pendingWorkReceipt{id, a.Generation, p}
	if err := publishWorkJSON(path, r); os.IsExist(err) {
		var prior pendingWorkReceipt
		raw, readErr := os.ReadFile(path)
		if readErr != nil || json.Unmarshal(raw, &prior) != nil || prior != r {
			return errors.New("this attempt already has a different unconfirmed report")
		}
	} else if err != nil {
		return err
	}
	return obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		a := b.attempt(brain, lane, id.id())
		if !a.matchesReport(id, report) || a.Generation != r.Generation || a.Report != nil && !workRulingSuccessor(id, envelope, a.ReportEnvelope) {
			return false, nil
		}
		if a.PendingReport != nil {
			if *a.PendingReport == p {
				return false, nil
			}
			if !workRulingSuccessor(id, envelope, a.PendingReport.Envelope) {
				return false, errors.New("active pending report has a different envelope")
			}
		}
		a.PendingReport = &p
		return true, nil
	})
}

// This is downstream of an outbox's exact receiver proof. Never re-offer
// or infer a result from the marker alone. Match its original envelope.
func confirmPendingWorkReport(brain, lane, state, status, envelope string, outbox ...string) error {
	if envelope == "" || !obligationEnabled(brain, lane) {
		return nil
	}
	dir, seq := t3StateRunSeq(state)
	return obligationTxn(brain, lane, func(b *obligationBook) (bool, error) {
		a := b.attempt(brain, lane, filepath.Base(dir)+"/"+seq)
		if a == nil || a.Identity.Dir != dir || assignmentGeneration(dir) != seq {
			return false, nil
		}
		id := a.Identity
		if len(outbox) == 1 {
			// Prefer the exact proved payload published by the invoker over a
			// sidecar from an earlier offer. Never retire a different payload
			// on the strength of the same envelope and status alone.
			meta := outbox[0]
			if digest := t3OutboxField(meta, "work_digest"); digest != "" {
				id.Pane, id.Owner, id.Task = t3OutboxField(meta, "work_pane"), t3OutboxField(meta, "work_owner"), t3OutboxField(meta, "task")
				msg, err := os.ReadFile(strings.TrimSuffix(meta, ".meta") + ".msg")
				if err != nil || t3OutboxField(meta, "envelope") != envelope || t3OutboxField(meta, "run") != id.Run ||
					t3OutboxField(meta, "project") != lane || t3OutboxField(meta, "status") != status || assignmentDigest(string(msg)) != digest {
					return false, errors.New("proven outbox payload does not match its published work outcome")
				}
				return b.acceptWorkReport(id, workReport{status, digest}, envelope)
			}
		}
		if a.ReportEnvelope == envelope && a.Report != nil && a.Report.Status == status {
			return false, nil
		}
		p := a.PendingReport
		if p == nil || p.Envelope != envelope {
			// The worker may beat the channel sender to the book lock; old
			// sidecars remain usable but can never match another envelope.
			t := workTicket{brain: brain, lane: lane, attempt: a.Identity.id()}
			base := t.proofPath(seq) + ".report"
			for _, path := range []string{base + "." + assignmentDigest(envelope), base} {
				var r pendingWorkReceipt
				raw, err := os.ReadFile(path)
				if err == nil && json.Unmarshal(raw, &r) == nil && r.Pending.Envelope == envelope &&
					r.Generation == a.Generation && a.matchesReport(r.Identity, r.Pending.Report) && r.Pending.Pane == r.Identity.Pane {
					p = &r.Pending
					break
				}
			}
		}
		if p == nil || p.Envelope != envelope || p.Report.Status != status {
			if len(outbox) != 0 {
				return false, errors.New("proven report has no authenticated work outcome; keep it for local projection")
			}
			return false, nil
		}
		id.Pane = p.Pane
		return b.acceptWorkReport(id, p.Report, envelope)
	})
}
