package invokers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ReservationBuild identifies one build generation in assignments.json. The
// confirmed-report journal lives beside that book, not inside the build or
// review worktree. Separate, atomic events need no assignment lock.
type ReservationBuild struct{ Task, Dir, Seq string }

const (
	LegacyReservations = iota
	FullControl
	WorkListOnly
)

// BookMode distinguishes a missing book from a broken control book: the
// latter must not fall back to using stale legacy reservations.
func BookMode(raw []byte) int {
	if raw == nil {
		return LegacyReservations
	}
	var header map[string]any
	if json.Unmarshal(raw, &header) == nil && header["Format"] == float64(WorkListOnly) {
		return WorkListOnly
	}
	return FullControl
}

func ReadBookMode(path string) int {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return LegacyReservations
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return FullControl
	}
	return BookMode(raw)
}

type assignmentReport struct {
	Due    []ReservationBuild
	Review *AssignmentReviewVerdict `json:",omitempty"`
}

// AssignmentReviewVerdict is a confirmed result for the reviewed task, not
// the reviewer task. A negative result is recorded but has no authority to
// discharge an approval's obligation.
type AssignmentReviewVerdict struct {
	Task, Head, Verdict string
	At                  time.Time
}

var assignmentReviewHead = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

func ParseAssignmentReview(lane, of, verdict string, at time.Time) (AssignmentReviewVerdict, bool) {
	ref, sameLane := strings.CutPrefix(of, lane+":")
	task, head, bound := strings.Cut(ref, "@")
	head = strings.ToLower(head)
	return AssignmentReviewVerdict{task, head, verdict, at}, sameLane && bound &&
		assignmentReportID.MatchString(task) && assignmentReviewHead.MatchString(head) &&
		(verdict == "approve" || verdict == "changes-needed")
}

func (r AssignmentReviewVerdict) NewerThan(old AssignmentReviewVerdict) bool {
	if r.At.Equal(old.At) { // deterministic even on a coarse filesystem clock
		return r.Verdict+"@"+r.Head > old.Verdict+"@"+old.Head
	}
	return r.At.After(old.At)
}

var assignmentReportID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func assignmentReports(brain, lane string) string {
	return filepath.Join(brain, lane, ".assignment-reports")
}

func assignmentReportPath(brain, lane, envelope string) string {
	sum := sha256.Sum256([]byte(envelope))
	return filepath.Join(assignmentReports(brain, lane), hex.EncodeToString(sum[:])+".json")
}

// preserveReportFindings keeps the checked bytes alongside the durable report
// journal. A retry with different bytes must not change an already-sent link.
func preserveReportFindings(brain, lane, envelope string, body []byte) (string, error) {
	if !assignmentReportID.MatchString(lane) {
		return "", errors.New("invalid assignment report lane")
	}
	dir := assignmentReports(brain, lane)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	base := strings.TrimSuffix(assignmentReportPath(brain, lane, envelope), ".json")
	sum := sha256.Sum256(body)
	path := base + "." + hex.EncodeToString(sum[:]) + ".findings.md"
	f, err := os.CreateTemp(dir, ".report-")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(body)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return "", errors.Join(err, closeErr)
	}
	return path, os.Rename(f.Name(), path)
}

// HasAssignmentReport is also the outbox's proof that a local finalization
// retry must not send. An event can have no due reservations (already linked,
// revoked, or this report belongs to a different generation).
func HasAssignmentReport(brain, lane, envelope string) bool {
	var event assignmentReport
	b, err := os.ReadFile(assignmentReportPath(brain, lane, envelope))
	return err == nil && json.Unmarshal(b, &event) == nil
}

func AssignmentReportDue(brain, lane string) map[ReservationBuild]bool {
	due := map[ReservationBuild]bool{}
	visitAssignmentReports(brain, lane, func(event assignmentReport) {
		for _, build := range event.Due {
			due[build] = true
		}
	})
	return due
}

func AssignmentReviewReports(brain, lane string, visit func(AssignmentReviewVerdict)) {
	visitAssignmentReports(brain, lane, func(event assignmentReport) {
		if r := event.Review; r != nil && assignmentReportID.MatchString(r.Task) && assignmentReviewHead.MatchString(r.Head) &&
			(r.Verdict == "approve" || r.Verdict == "changes-needed") && !r.At.IsZero() {
			visit(*r)
		}
	})
}

func visitAssignmentReports(brain, lane string, visit func(assignmentReport)) {
	dir := assignmentReports(brain, lane)
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var event assignmentReport
		if b, err := os.ReadFile(filepath.Join(dir, entry.Name())); err == nil && json.Unmarshal(b, &event) == nil {
			visit(event)
		}
	}
}

// ConfirmAssignmentReport records confirmed delivery before writing a local
// done marker. The caller has already validated the review verdict or read
// review:none from the exact generation of the brief. Snapshot and Git reads happen here,
// while the worktrees still exist, never while holding the assignment lock.
func ConfirmAssignmentReport(brain, lane, run, seq, envelope, approval string) error {
	if !assignmentReportID.MatchString(lane) || envelope == "" {
		return errors.New("invalid assignment report identity")
	}
	base, err := filepath.EvalSymlinks(brain)
	if err != nil {
		return err
	}
	laneDir, err := filepath.EvalSymlinks(filepath.Join(brain, lane))
	if err != nil {
		return err
	}
	if laneDir != filepath.Join(base, lane) {
		return errors.New("assignment report lane escapes brain")
	}
	if HasAssignmentReport(brain, lane, envelope) {
		return nil
	}
	// The outbox's existing review_approval field carries a bare review_of for
	// approve (including queued pre-upgrade reports), or changes-needed:<review_of>.
	of, changes := strings.CutPrefix(approval, "changes-needed:")
	verdict := "approve"
	if changes {
		verdict = "changes-needed"
	}
	event := assignmentReport{}
	if r, ok := ParseAssignmentReview(lane, of, verdict, time.Now()); ok &&
		receiptValue(filepath.Join(run, "receipt.jsonl"), "review_of_t"+seq) == of {
		event.Review = &r
	}
	if !changes {
		event.Due, err = reservationReportTargets(laneDir, lane, run, seq, approval)
		if err != nil {
			return err
		}
	}
	dir := assignmentReports(brain, lane)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".report-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(event); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Publish once so a retry can never overwrite the evidence collected before
	// the original run disappeared.
	if err := os.Link(f.Name(), assignmentReportPath(brain, lane, envelope)); err != nil && !HasAssignmentReport(brain, lane, envelope) {
		return err
	}
	return nil
}

// Work attempts carry the future reservation from before the send, so an
// early confirmed report can attest the exact build even before admission is
// committed. An already-created dependent step carries that same identity.
func workReservationTargets(laneDir string, pending, builds map[ReservationBuild]bool) error {
	var b struct {
		Format int
		Steps  map[string]struct {
			State, Task string
			Dependency  *struct{ Build ReservationBuild }
		}
		Attempts map[string]struct {
			Identity struct{ Task, Dir, Seq string }
			Dispatch string
			Next     *struct{ Task string }
			Delivery *struct{ Kind string }
		}
	}
	raw, err := os.ReadFile(filepath.Join(laneDir, "obligations.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if BookMode(raw) != FullControl {
		return nil
	}
	if err := json.Unmarshal(raw, &b); err != nil || b.Format != FullControl || b.Steps == nil || b.Attempts == nil {
		return errors.New("invalid obligation book for report proof")
	}
	clear(pending) // the migrated book owns current reservations
	for _, s := range b.Steps {
		if s.State == "pending" && s.Dependency != nil && s.Dependency.Build.Dir != "" {
			pending[s.Dependency.Build] = true
		}
	}
	for _, a := range b.Attempts {
		id := ReservationBuild(a.Identity)
		if step, ok := b.Steps[a.Dispatch]; ok && step.Task != "" {
			id.Task = step.Task
		}
		if !assignmentReportID.MatchString(id.Task) || id.Dir == "" || id.Seq == "" {
			continue
		}
		builds[id] = true
		if a.Next != nil && (a.Delivery == nil || a.Delivery.Kind != "not-sent") {
			pending[id] = true
		}
	}
	return nil
}

func reservationReportTargets(laneDir, lane, run, seq, approval string) ([]ReservationBuild, error) {
	// Read just the fields needed by the report producer. The assignment writer
	// always replaces the complete book atomically.
	var book map[string]struct {
		Closed bool
		Items  map[string]struct {
			State, Reference, Dir, Seq string
			Reservation                *struct{ Build, BuildDir, BuildSeq string }
		}
	}
	body, err := os.ReadFile(filepath.Join(laneDir, "assignments.json"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(body, &book); err != nil {
			return nil, err
		}
	}
	pending, builds := map[ReservationBuild]bool{}, map[ReservationBuild]bool{}
	gen := func(s string) string {
		if s == "" {
			return "1"
		}
		return s
	}
	for _, goal := range book {
		for _, item := range goal.Items {
			if r := item.Reservation; !goal.Closed && r != nil && item.State == "pending" {
				pending[ReservationBuild{r.Build, r.BuildDir, gen(r.BuildSeq)}] = true
			}
			if item.Dir != "" && assignmentReportID.MatchString(item.Reference) {
				builds[ReservationBuild{item.Reference, item.Dir, gen(item.Seq)}] = true
			}
		}
	}
	if err := workReservationTargets(laneDir, pending, builds); err != nil {
		return nil, err
	}
	var due []ReservationBuild
	if approval == "" { // confirmed no-review completion of the build itself
		for build := range pending {
			if build.Dir == run && build.Seq == seq {
				due = append(due, build)
			}
		}
		return due, nil
	}
	target, sameLane := strings.CutPrefix(approval, lane+":")
	task, sha, bound := strings.Cut(target, "@")
	if !sameLane || !bound || !assignmentReportID.MatchString(task) || len(sha) < 7 || len(pending) == 0 ||
		receiptValue(filepath.Join(run, "receipt.jsonl"), "review_of_t"+seq) != approval {
		return nil, nil
	}
	for build := range pending {
		builds[build] = true
	}
	parents := map[string]string{}
	matched := false
	for build := range builds {
		receipt := filepath.Join(build.Dir, "receipt.jsonl")
		if parent := receiptValue(receipt, "round_of_t"+build.Seq); assignmentReportID.MatchString(parent) && parent != build.Task {
			if old, ok := parents[build.Task]; ok && old != parent {
				parents[build.Task] = ""
			} else {
				parents[build.Task] = parent
			}
		}
		if build.Task == task {
			wd := filepath.Dir(filepath.Dir(build.Dir))
			head, err := exec.Command("git", "-C", wd, "rev-parse", "HEAD").Output()
			if err == nil && strings.HasPrefix(strings.TrimSpace(string(head)), sha) {
				matched = true
				// Duplicate run records cannot make an outstanding reservation
				// disappear. Surface all reservation-owning matches as due.
				if pending[build] {
					due = append(due, build)
				}
			}
		}
	}
	if !matched {
		return nil, nil
	}
	seen := map[string]bool{task: true}
	for parent := parents[task]; parent != "" && !seen[parent]; parent = parents[parent] {
		seen[parent] = true
		var origin ReservationBuild
		count := 0
		for build := range pending {
			if build.Task == parent {
				origin, count = build, count+1
			}
		}
		if count == 1 {
			due = append(due, origin)
		}
	}
	return due, nil
}
