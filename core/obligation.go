package main

// The work book holds obligations, not a projection of a pane's state. An
// attempt is append-only identity plus evidence. In particular, neither a
// run ID nor a report proves the brief was delivered.
import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"hwcore/internal/runstate"
	"hwcore/invokers"
)

const (
	obligationFile = "obligations.json"
	workListFormat = 2 // a list without opting into the legacy work-control Stop driver
)

var obligationNow = time.Now // test replay substitutes only the work clock

const (
	workPending  = "pending"
	workResolved = "resolved"
	workDefine   = "define-criterion"
	workDecide   = "decide"
	workDispatch = "dispatch"
	workEvaluate = "evaluate"
	workVerify   = "verify-attempt" // a ready action, not a new row or a result
)

var errWorkNotMigrated = errors.New("obligation book has not been migrated")

type obligationBook struct {
	Format           int
	Revision         uint64
	Goals            map[string]*workGoal
	Steps            map[string]*workStep
	Attempts         map[string]*workAttempt
	Migration        *workMigration             `json:",omitempty"` // legacy assignment/control cutover, not finding-list creation
	LegacyOwed       string                     `json:",omitempty"` // exact rollback material; no active second queue
	OwedVersions     map[string]uint64          `json:",omitempty"`
	OwedBefore       string                     `json:",omitempty"`
	Indexed          map[string]json.RawMessage `json:",omitempty"`
	LastClaim        string                     `json:",omitempty"`
	AuthorityEpisode string                     `json:",omitempty"`
	AuthorityShown   bool                       `json:",omitempty"`
}

type workResolution struct {
	Result, Evidence string
	At               *time.Time `json:",omitempty"` // when a step was resolved: a report written later is not the one it settled
}

type workGoal struct {
	State, Evidence string
	Criterion       *workCriterion  `json:",omitempty"`
	Resolution      *workResolution `json:",omitempty"`
	Decisions       uint64          `json:",omitempty"`
}

type workCriterion struct {
	Text           string
	ExpectedReport string `json:",omitempty"` // read old books, but never predict free-text report digests
}

func (c *workCriterion) hasDoneReport(a *workAttempt) bool {
	return c != nil && a != nil && a.Report != nil && a.Report.Status == "done"
}

type workRequirement struct {
	Category, Action, Scope string
}

func (r workRequirement) valid() bool {
	switch r.Category {
	case "expense", "third-party", "irreversible":
		return assignmentID.MatchString(r.Scope) && strings.TrimSpace(r.Action) != ""
	default:
		return false
	}
}

func (r *workRequirement) covered(orders turnOrders) bool {
	if r == nil {
		return true
	}
	if !r.valid() {
		return false
	}
	// An order covers this exact category, scope AND action. Numbering, title
	// similarity, and the presence of a new unrelated order give no authority.
	token := "authorize:" + r.Category + ":" + r.Scope + ":" + assignmentDigest(r.Action)
	for _, order := range orders {
		for _, field := range strings.Fields(order.text) {
			if strings.Trim(field, turnTokenPunctuation) == token {
				return true
			}
		}
	}
	return false
}

type workClaim struct {
	Owner, Token string
	Version      uint64
	Until        time.Time
}

type workMigration struct {
	BookSHA256, OrdersSHA256 string
	Rows                     map[string]string
}

type workDependency struct {
	Build  invokers.ReservationBuild
	Review *invokers.AssignmentReviewVerdict `json:",omitempty"`
	Order  string                            `json:",omitempty"`
	Proof  string                            `json:",omitempty"`
}

type workRetry struct {
	Version   uint64
	Attempts  int
	NotBefore time.Time
}

type workStep struct {
	Goal, Kind, State, Evidence string
	Version                     uint64
	Task                        string           `json:",omitempty"`
	Attempt                     string           `json:",omitempty"`
	Requirement                 *workRequirement `json:",omitempty"`
	Resolution                  *workResolution  `json:",omitempty"`
	Claim                       *workClaim       `json:",omitempty"`
	Decision                    string           `json:",omitempty"` // exact input digest for decision replays
	Dependency                  *workDependency  `json:",omitempty"`
	Retry                       *workRetry       `json:",omitempty"`
	WaitUntil                   *time.Time       `json:",omitempty"`
	WaitEvent                   string           `json:",omitempty"`
	Finding                     *workFinding     `json:",omitempty"`
}

type workIdentity struct {
	Run, Seq, Dir, Pane, Owner, Task string
}

func (i workIdentity) id() string { return i.Run + "/" + i.Seq }

type workPlan struct{ Task, Order string }

type workAttempt struct {
	Identity             workIdentity
	Dispatch, Evaluation string
	Generation           uint64
	Deadline             time.Time
	Liveness             string                `json:",omitempty"`
	ReviewOf             string                `json:",omitempty"`
	ReceiptError         string                `json:",omitempty"`
	Delivery             *workDelivery         `json:",omitempty"`
	Uncertain            string                `json:",omitempty"`
	Report               *workReport           `json:",omitempty"`
	ReportEnvelope       string                `json:",omitempty"`
	PriorReports         map[string]workReport `json:",omitempty"`
	PendingReport        *pendingWorkReport    `json:",omitempty"`
	InheritedReports     map[string]string     `json:",omitempty"`
	Verification         string                `json:",omitempty"` // concrete evidence retained by reconciliation
	Next                 *workPlan             `json:",omitempty"`
	ArchivedGoal         *string               `json:",omitempty"` // set once its steps were archived
}

type workDelivery struct {
	Kind, Evidence string // admitted or not-sent; a missing terminal delivery is not a refusal
}

type workReport struct {
	Status, Digest string
}

func (r *workReport) valid() bool {
	return r != nil && (r.Status == "done" || r.Status == "blocked") && assignmentHash.MatchString(r.Digest)
}

type pendingWorkReport struct {
	Pane, Envelope string
	Report         workReport
}

type readyWork struct {
	ID, Goal, Action, Task, Attempt string
	Version                         uint64
	DoneReport                      bool         `json:",omitempty"`
	Finding                         *workFinding `json:",omitempty"`
	Evidence                        string       `json:",omitempty"`
}

func newObligationBook() *obligationBook {
	return &obligationBook{Format: 1, Goals: map[string]*workGoal{}, Steps: map[string]*workStep{}, Attempts: map[string]*workAttempt{}}
}

func decodeObligationBook(raw []byte) (*obligationBook, error) {
	if raw == nil {
		return nil, errWorkNotMigrated
	}
	b := new(obligationBook)
	if json.Unmarshal(raw, b) != nil || b.Format != 1 && b.Format != workListFormat || b.Goals == nil || b.Steps == nil || b.Attempts == nil {
		return nil, errors.New("invalid obligation book")
	}
	for _, step := range b.Steps {
		if step == nil {
			return nil, errors.New("invalid obligation book: null step")
		}
	}
	return b, nil
}

func obligationTxn(brain, lane string, f func(*obligationBook) (bool, error)) error {
	return assignmentFileTxn(brain, lane, obligationFile, true, func(raw []byte) ([]byte, error) {
		b, err := decodeObligationBook(raw)
		if raw == nil {
			b, err = newObligationBook(), nil
			b.Format = workListFormat
		}
		if err != nil {
			return nil, err
		}
		pending := b.pendingSteps()
		changed, err := f(b)
		if err != nil || !changed {
			return nil, err
		}
		if slices.ContainsFunc(pending, func(s *workStep) bool { return s.State == workResolved }) {
			if err := b.prune(brain, lane, obligationNow()); err != nil {
				return nil, err
			}
		}
		b.Revision++
		return json.Marshal(b)
	})
}

func (b *obligationBook) addGoal(id, evidence string) (bool, error) {
	if !assignmentID.MatchString(id) || strings.TrimSpace(evidence) == "" {
		return false, errors.New("goal needs a stable ID and evidence")
	}
	if g := b.Goals[id]; g != nil {
		if g.Evidence != evidence {
			return false, errors.New("goal ID is already bound")
		}
		return false, nil
	}
	b.Goals[id] = &workGoal{State: workPending, Evidence: evidence}
	b.ensureDecision(id)
	return true, nil
}

func (b *obligationBook) ensureDecision(id string) {
	g := b.Goals[id]
	if g == nil || g.State != workPending {
		return
	}
	kind, evidence := workDecide, "pending goal has no pending child"
	if g.Criterion == nil {
		kind, evidence = workDefine, "pending goal has no verifiable end criterion"
	}
	for _, s := range b.Steps {
		if s.Goal == id && s.State == workPending && (kind == workDecide || s.Kind == workDefine) {
			return
		}
	}
	for {
		g.Decisions++
		key := fmt.Sprintf("%s/%s-%d", id, kind, g.Decisions)
		if b.Steps[key] == nil {
			b.Steps[key] = &workStep{Goal: id, Kind: kind, State: workPending, Version: 1, Evidence: evidence}
			return
		}
	}
}

func (b *obligationBook) defineCriterion(id string, version uint64, criterion workCriterion, token string, now time.Time) (bool, error) {
	s := b.Steps[id]
	if s == nil || s.Kind != workDefine || strings.TrimSpace(criterion.Text) == "" {
		return false, errors.New("criterion needs a definition step and verifiable acceptance text")
	}
	g := b.Goals[s.Goal]
	if g != nil && s.State == workResolved && s.Version == version+1 && g.Criterion != nil && *g.Criterion == criterion {
		return false, nil
	}
	if g == nil || s.State != workPending || s.Version != version || g.Criterion != nil || !s.claimedBy(token, now) {
		return false, errors.New("criterion definition is not ready at that exact ID and generation")
	}
	g.Criterion = &criterion
	s.resolve("done", criterion.Text)
	b.ensureDecision(s.Goal)
	return true, nil
}

func (s *workStep) resolve(result, evidence string) {
	s.State = workResolved
	now := obligationNow()
	s.Resolution = &workResolution{Result: result, Evidence: evidence, At: &now}
	s.Version++
	s.Claim = nil
}

func (b *obligationBook) action(s *workStep, orders turnOrders, now time.Time) string {
	if s == nil || s.State != workPending || s.WaitEvent != "" || s.WaitUntil != nil && now.Before(*s.WaitUntil) || !s.Requirement.covered(orders) {
		return ""
	}
	if s.Attempt == "" {
		if s.Dependency != nil && s.Dependency.Proof == "" {
			return ""
		}
		if g := b.Goals[s.Goal]; s.Kind == workDispatch && g != nil && g.Criterion == nil {
			return ""
		}
		return s.Kind
	}
	a := b.Attempts[s.Attempt]
	if a == nil {
		return "" // fail closed on an invalid reference
	}
	if s.Kind == workEvaluate && (a.Report != nil || len(a.InheritedReports) > 0 || a.Verification != "") {
		return workEvaluate
	}
	if !now.Before(a.Deadline) {
		return workVerify
	}
	return ""
}

// An approved build outside a goal may lead to another build or to none: the
// brainer may integrate it itself. A launch still consumes the step; a decision
// closes it when no launch is due.
func (s *workStep) approvedWithoutGoal() bool {
	return s.Kind == workDispatch && s.Goal == "" && s.Attempt == "" && s.Dependency != nil && s.Dependency.Review != nil
}

func (s *workStep) liveClaim(now time.Time) bool {
	return s.Claim != nil && s.Claim.Version == s.Version && now.Before(s.Claim.Until)
}

// ready is the only selection predicate: closure and a worker must not
// disagree about whether work is runnable. Claiming reuses it under the lock.
func (b *obligationBook) ready(orders turnOrders, now time.Time) []readyWork {
	var jobs []readyWork
	for id, s := range b.Steps {
		if action := b.action(s, orders, now); action != "" && !s.liveClaim(now) && (s.Retry == nil || s.Retry.Version != s.Version || !now.Before(s.Retry.NotBefore)) {
			g := b.Goals[s.Goal]
			row := readyWork{ID: id, Goal: s.Goal, Action: action, Task: s.Task, Attempt: s.Attempt, Version: s.Version, DoneReport: action == workEvaluate && g != nil && g.Criterion.hasDoneReport(b.Attempts[s.Attempt])}
			if s.Finding != nil {
				row.Finding, row.Evidence = s.Finding, s.Evidence
			}
			jobs = append(jobs, row)
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		a, z := jobs[i].ID, jobs[j].ID
		if (a > b.LastClaim) != (z > b.LastClaim) {
			return a > b.LastClaim // rotate once through the ordered fronts before returning
		}
		return a < z
	})
	return jobs
}

func (b *obligationBook) claim(id string, version uint64, owner, token string, now time.Time, ttl time.Duration, orders turnOrders) (bool, error) {
	if owner == "" || token == "" || ttl <= 0 || ttl > time.Hour {
		return false, errors.New("invalid work claim")
	}
	s := b.Steps[id]
	if s != nil && s.liveClaim(now) && s.Claim.Owner == owner && s.Claim.Token == token && s.Claim.Version == version {
		return false, nil
	}
	for _, next := range b.ready(orders, now) {
		if next.ID == id && next.Version == version {
			s.Claim = &workClaim{owner, token, version, now.Add(ttl)}
			b.LastClaim = id
			return true, nil
		}
	}
	return false, errors.New("work is not ready at that version")
}

func (b *obligationBook) release(id string, version uint64, token string) (bool, error) {
	s := b.Steps[id]
	if s == nil || s.Claim == nil || s.Version != version || s.Claim.Version != version || s.Claim.Token != token {
		return false, nil
	}
	s.Claim = nil
	return true, nil
}

func (s *workStep) claimedBy(token string, now time.Time) bool {
	if token != "" {
		return s.Claim != nil && s.Claim.Version == s.Version && s.Claim.Token == token
	}
	return !s.liveClaim(now)
}

// A named external event is not authorization and does not resolve the dispatch.
// Unlike an alarm, it cannot make the dispatch ready just by passing time.
func (b *obligationBook) waitDispatch(id string, version uint64, event, evidence, token string, now time.Time, orders turnOrders) (bool, error) {
	s := b.Steps[id]
	if s == nil || s.Version != version || b.action(s, orders, now) != workDispatch || s.Attempt != "" || !s.claimedBy(token, now) ||
		!workInstallExpectation(event) || strings.TrimSpace(evidence) == "" {
		return false, errors.New("wait needs an actionable, unsent dispatch and its exact version, expected event and evidence")
	}
	s.WaitEvent, s.Evidence, s.Claim, s.Retry = event, evidence, nil, nil
	s.Version++
	return true, nil
}

// For a linked send, the selector presents a stable step ID and its exact
// generation. A slug is descriptive, never an attempt identity. A caller may
// launch without a link; only a follow-up is opened in that case.
func (b *obligationBook) reserve(id string, generation uint64, identity workIdentity, token string, now, deadline time.Time, orders turnOrders) (bool, error) {
	if !RunIDPattern.MatchString(identity.Run) || !assignmentPositiveSeq(identity.Seq) || !filepath.IsAbs(identity.Dir) || identity.Owner == "" || identity.Task == "" {
		return false, errors.New("attempt needs run, generation and an authenticated address")
	}
	key := identity.id()
	if a := b.Attempts[key]; a != nil {
		if a.Identity == identity && a.Dispatch == id && a.Generation == generation {
			// Distinguish a retry from a newly granted send reservation.
			return false, nil
		}
		return false, errors.New("run and sequence already belong to an attempt")
	}
	if !deadline.After(now) || id == "" && generation != 0 {
		return false, errors.New("invalid attempt deadline or unlinked generation")
	}
	evaluate := "attempt/" + identity.Run + "-t" + identity.Seq
	if b.Steps[evaluate] != nil {
		return false, errors.New("attempt evaluation ID is already in use")
	}
	if id != "" {
		s, at := b.Steps[id], now
		if s != nil && s.WaitUntil != nil && at.Before(*s.WaitUntil) {
			at = *s.WaitUntil // launching the step ends the wait its brainer set
		}
		if s == nil || s.Version != generation || b.action(s, orders, at) != workDispatch || s.Attempt != "" || !s.claimedBy(token, now) {
			return false, errors.New("dispatch is not ready at that exact ID and generation")
		}
		s.Attempt, s.Claim, s.WaitUntil = key, nil, nil
		s.Version++
	} else {
		b.Steps[evaluate] = &workStep{Kind: workEvaluate, State: workPending, Version: 1, Attempt: key, Evidence: "unlinked launch; follow up this attempt only", Task: identity.Task}
	}
	b.Attempts[key] = &workAttempt{Identity: identity, Dispatch: id, Evaluation: evaluate, Deadline: deadline, Generation: generation}
	return true, nil
}

func (b *obligationBook) delivery(id string, generation uint64, receipt workDelivery) (bool, error) {
	a := b.Attempts[id]
	if a == nil || a.Generation != generation || strings.TrimSpace(receipt.Evidence) == "" {
		return false, errors.New("delivery must name the exact reserved attempt and have evidence")
	}
	if receipt.Kind == "uncertain" {
		if a.Delivery != nil || a.Uncertain != "" {
			return false, nil
		}
		a.Uncertain = receipt.Evidence
		return true, nil
	}
	if receipt.Kind != "admitted" && receipt.Kind != "not-sent" {
		return false, errors.New("invalid delivery classification")
	}
	if a.Delivery != nil {
		if *a.Delivery == receipt {
			return false, nil
		}
		return false, errors.New("attempt already has a terminal delivery receipt")
	}
	if receipt.Kind == "not-sent" && a.Report != nil {
		return false, errors.New("non-send contradicts an authenticated report")
	}
	a.Delivery = &receipt
	if a.Dispatch == "" {
		if s := b.Steps[a.Evaluation]; s != nil && s.State == workPending && receipt.Kind == "not-sent" {
			s.resolve("dropped", receipt.Evidence)
		}
		return true, nil
	}
	s := b.Steps[a.Dispatch]
	if s == nil || s.State != workPending || s.Attempt != id {
		return true, nil // retain late evidence; do not revive a revoked obligation
	}
	if receipt.Kind == "not-sent" {
		s.Attempt, s.Claim = "", nil
		s.Version++
		return true, nil
	}
	s.resolve("done", receipt.Evidence)
	follow := &workStep{Goal: s.Goal, Kind: workEvaluate, State: workPending, Version: 1, Attempt: id, Evidence: "evaluate the admitted attempt", Task: s.Task}
	if a.Report != nil {
		follow.Version++ // identical generation whether the report or the receipt arrived first
	}
	b.Steps[a.Evaluation] = follow
	if a.Next != nil && s.Goal != "" {
		key := s.Goal + "/" + a.Next.Task
		if b.Steps[key] == nil {
			proof := invokers.ReservationBuild{Task: s.Task, Dir: a.Identity.Dir, Seq: a.Identity.Seq}
			b.Steps[key] = &workStep{Goal: s.Goal, Kind: workDispatch, State: workPending, Version: 1, Task: a.Next.Task,
				Evidence: "explicit next reservation awaiting confirmed build approval", Dependency: &workDependency{Build: proof, Order: a.Next.Order}}
		}
	}
	return true, nil
}

func (a *workAttempt) matchesReport(id workIdentity, report workReport) bool {
	return a != nil && a.Identity.Run == id.Run && a.Identity.Seq == id.Seq && a.Identity.Dir == id.Dir && a.Identity.Owner == id.Owner && a.Identity.Task == id.Task &&
		(a.Identity.Pane == "" || a.Identity.Pane == id.Pane) && id.Pane != "" && report.valid()
}

func (b *obligationBook) reportEnvelope(identity workIdentity, report workReport, envelope string) (bool, error) {
	a := b.Attempts[identity.id()]
	if !a.matchesReport(identity, report) {
		return false, errors.New("report does not match its exact authenticated attempt")
	}
	if previous, exists := a.PriorReports[envelope]; exists {
		if previous == report {
			return false, nil
		}
		return false, errors.New("previous report envelope has a different outcome")
	}
	if a.Report != nil {
		if a.ReportEnvelope == envelope || envelope == "" {
			if *a.Report == report {
				return false, nil
			}
			return false, errors.New("attempt already has a different authenticated report")
		}
		if a.ReportEnvelope == "" && *a.Report == report {
			a.ReportEnvelope = envelope // attach an existing receipt without another evaluation
			return true, nil
		}
		if a.Report.Status != "blocked" && !runstate.RevivedPast(workReportState(identity), a.ReportEnvelope) || !workRulingSuccessor(identity, envelope, a.ReportEnvelope) {
			return false, errors.New("new report envelope has no authorized ruling predecessor")
		}
		if a.PriorReports == nil {
			a.PriorReports = map[string]workReport{}
		}
		a.PriorReports[a.ReportEnvelope] = *a.Report
	}
	a.Report, a.ReportEnvelope = &report, envelope
	if a.ArchivedGoal != nil && b.Steps[a.Evaluation] == nil {
		b.Steps[a.Evaluation] = &workStep{Goal: *a.ArchivedGoal, Kind: workEvaluate, State: workPending, Version: 1, Attempt: identity.id(),
			Task: a.Identity.Task, Evidence: "a late report reopened an archived attempt"}
		return true, nil
	}
	// A revived run can report after its forced close dropped the evaluation.
	if s := b.Steps[a.Evaluation]; s != nil && (s.State == workPending || a.droppedByClose(s)) {
		s.State, s.Resolution = workPending, nil
		s.Version++
		s.Claim, s.WaitUntil = nil, nil
	}
	return true, nil
}

// A diagnostic can discharge an expired unverifiable dispatch to evaluation
// without asserting delivery or making that dispatch eligible to send again.
func (b *obligationBook) verifyEvaluation(id string, version uint64, evidence, token string, now time.Time, orders turnOrders) (bool, error) {
	s := b.Steps[id]
	if s == nil || s.Kind != workEvaluate && s.Kind != workDispatch || strings.TrimSpace(evidence) == "" {
		return false, errors.New("verification needs concrete evidence about the reserved attempt")
	}
	a := b.Attempts[s.Attempt]
	if a != nil && a.Verification == evidence && s.Version == version+1 {
		return false, nil
	}
	if a == nil || a.Verification != "" || s.Version != version || b.action(s, orders, now) != workVerify || !s.claimedBy(token, now) {
		return false, errors.New("evaluation is not ready for verification at that version")
	}
	if s.Kind == workDispatch {
		if now.Before(a.Deadline) || b.Steps[a.Evaluation] != nil {
			return false, errors.New("dispatch remains reserved until proof or deadline; do not send again")
		}
		s.resolve("dropped", "admission was not established: "+evidence)
		b.Steps[a.Evaluation] = &workStep{Goal: s.Goal, Kind: workEvaluate, State: workPending, Version: 1, Attempt: s.Attempt, Evidence: "evaluate the unresolved admission", Task: s.Task}
	} else {
		s.Version++
		s.Claim = nil
	}
	a.Verification = evidence
	return true, nil
}

type workSuccessor struct {
	ID, Task    string
	Requirement *workRequirement
}

type workDecision struct {
	Evidence, Token string
	Successor       *workSuccessor
	FinishGoal      bool
	WaitUntil       *time.Time   `json:",omitempty"`
	Plan            *workFinding `json:",omitempty"`
	Reopen          bool         `json:",omitempty"`
	Order           string       `json:",omitempty"`
}

func (b *obligationBook) decide(id string, version uint64, in workDecision, now time.Time, orders turnOrders) (bool, error) {
	if strings.TrimSpace(in.Evidence) == "" || in.Successor != nil && in.FinishGoal || in.WaitUntil != nil && (in.Successor != nil || in.FinishGoal) {
		return false, errors.New("decision needs evidence and one outcome: successor, finish or wait")
	}
	s := b.Steps[id]
	if s == nil {
		return false, errors.New("unknown step")
	}
	if s.Finding != nil {
		return decideFinding(s, version, in, now, orders)
	}
	if in.Plan != nil || in.Reopen || in.Order != "" {
		return false, errors.New("finding fields require a finding")
	}
	raw, _ := json.Marshal(struct {
		Version uint64
		In      workDecision
	}{version, in})
	digest := assignmentDigest(string(raw))
	if (s.State == workResolved || s.WaitUntil != nil && s.Version == version+1) && s.Decision == digest {
		return false, nil
	}
	action := b.action(s, orders, now)
	if action == workDispatch && s.approvedWithoutGoal() {
		action = workDecide
	}
	if s.Version != version || action != workDecide && action != workEvaluate || !s.claimedBy(in.Token, now) {
		return false, errors.New("decision is not ready at that exact ID and generation")
	}
	if until := in.WaitUntil; until != nil {
		if !until.After(now) || until.After(now.Add(24*time.Hour)) {
			return false, errors.New("wait needs an alarm within the next 24 hours")
		}
		s.WaitUntil, s.Evidence, s.Decision = until, in.Evidence, digest
		s.Version++
		s.Claim = nil
		return true, nil
	}
	var otherPending bool
	if s.Goal != "" {
		for _, other := range b.Steps {
			if other != s && other.Goal == s.Goal && other.State == workPending {
				otherPending = true
				break
			}
		}
	}
	if action == workDecide && s.Goal != "" && !otherPending && in.Successor == nil && !in.FinishGoal {
		return false, errors.New("decide needs a successor or a wait alarm")
	}
	g := b.Goals[s.Goal]
	if in.FinishGoal {
		if g == nil || g.State != workPending || action != workEvaluate || !g.Criterion.hasDoneReport(b.Attempts[s.Attempt]) {
			return false, errors.New("evaluate the criterion against an authenticated done report before finishing the goal")
		}
		if otherPending {
			return false, errors.New("other pending steps still cover this goal")
		}
	}
	if next := in.Successor; next != nil {
		if s.Goal == "" || !assignmentID.MatchString(next.ID) || !assignmentID.MatchString(next.Task) || next.Requirement != nil && !next.Requirement.valid() {
			return false, errors.New("invalid explicit successor")
		}
		key := s.Goal + "/" + next.ID
		if b.Steps[key] != nil {
			return false, errors.New("successor already exists")
		}
		b.Steps[key] = &workStep{Goal: s.Goal, Kind: workDispatch, State: workPending, Version: 1, Evidence: in.Evidence, Task: next.Task, Requirement: next.Requirement}
	}
	s.resolve("done", in.Evidence)
	s.Decision = digest
	if in.FinishGoal {
		g.State, g.Resolution = workResolved, &workResolution{Result: "done", Evidence: in.Evidence + "; criterion: " + g.Criterion.Text + "; report " + s.Attempt + ":" + b.Attempts[s.Attempt].Report.Digest}
	} else {
		b.ensureDecision(s.Goal)
	}
	return true, nil
}

func (b *obligationBook) revoke(id string, version uint64, citation, reason string, orders turnOrders) (bool, error) {
	s := b.Steps[id]
	who, why, _ := strings.Cut(reason, ":")
	if s == nil || strings.TrimSpace(who) == "" || strings.TrimSpace(why) == "" || len(strings.Fields(citation)) != 1 {
		return false, errors.New("revoke needs a step and an attributed reason")
	}
	if s.State == workResolved && s.Version == version+1 && s.Resolution != nil && s.Resolution.Result == "dropped" && strings.HasSuffix(s.Resolution.Evidence, " "+citation+" "+reason) {
		return false, nil
	}
	digest := orders.cite("revoke:"+id, citation)
	if s.State != workPending || s.Version != version || digest == "" {
		return false, errors.New("revoke needs the current step version and a live order for exactly that step")
	}
	s.resolve("dropped", digest+" "+citation+" "+reason)
	b.ensureDecision(s.Goal)
	return true, nil
}
