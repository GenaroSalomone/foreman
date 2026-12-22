// Package lifecycle owns the versioned state of a run whose writers were
// provisioned together. Normal dispatch does not provision this contract.
package lifecycle

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const OwnerFile = "lifecycle-owner.json"
const IncarnationFile = "lifecycle-incarnation"
const RulingFile = "lifecycle-ruling.json"

// Owner is an immutable provisioner's assertion. It is not an operator
// option or a migration: a fresh run must have all of these writers pinned.
type Owner struct {
	Version  int    `json:"version"`
	Run      string `json:"run"`
	Core     string `json:"core"`
	Invoker  string `json:"invoker"`
	Socket   string `json:"socket"`
	Terminal string `json:"terminal"`
	Initial  string `json:"initial"`
}

type Ruling struct {
	ID          string `json:"id"`
	Incarnation string `json:"incarnation"`
	Before      string `json:"before"`
	After       string `json:"after"`
	Message     string `json:"message"`
	Phase       string `json:"phase"`
}

func ID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validID(s string) bool { b, err := hex.DecodeString(s); return err == nil && len(b) == 16 }

// Open distinguishes a legacy run from a malformed or foreign ownership
// claim. Neither an unknown version nor an unpinned invocation is legacy.
func Open(run string, invoker bool) (*Owner, error) {
	p := filepath.Join(run, OwnerFile)
	st, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !offlineProvisioning {
		return nil, fmt.Errorf("owned lifecycle is not enabled in this build")
	}
	if !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("invalid lifecycle owner file")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var o Owner
	if json.Unmarshal(b, &o) != nil || o.Version != 1 || !filepath.IsAbs(o.Run) || !filepath.IsAbs(o.Core) || !filepath.IsAbs(o.Invoker) || !filepath.IsAbs(o.Socket) || o.Terminal == "" || !validID(o.Initial) {
		return nil, fmt.Errorf("unknown lifecycle ownership")
	}
	actualRun, actualErr := filepath.EvalSymlinks(run)
	ownedRun, ownerErr := filepath.EvalSymlinks(o.Run)
	if actualErr != nil || ownerErr != nil || actualRun != ownedRun {
		return nil, fmt.Errorf("lifecycle owner belongs to a different run")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	want := o.Core
	if invoker {
		want = o.Invoker
	}
	actual, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, err
	}
	expected, err := filepath.EvalSymlinks(want)
	if err != nil || actual != expected {
		return nil, fmt.Errorf("lifecycle writer is not pinned to %s", want)
	}
	return &o, nil
}

func (o *Owner) Incarnation() (string, error) {
	b, err := os.ReadFile(filepath.Join(o.Run, IncarnationFile))
	if os.IsNotExist(err) {
		return o.Initial, nil
	}
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(b))
	if !validID(id) {
		return "", fmt.Errorf("invalid lifecycle incarnation")
	}
	return id, nil
}

// Lock serializes short commits with revive and final close. Never pass it
// across transport or wait for a child that needs it.
func (o *Owner) Lock() (func(), error) { return lockFile(os.Open(o.Run)) }

// LockReply serializes HC hold and turn labels across a run's tasks. Do not
// lock the task directory itself: a blocked ruling uses that lock across delivery.
func LockReply(taskDir string) (func(), error) {
	if base := filepath.Base(taskDir); len(base) > 1 && base[0] == 't' && strings.Trim(base[1:], "0123456789") == "" {
		taskDir = filepath.Dir(taskDir)
	}
	return lockFile(os.OpenFile(filepath.Join(taskDir, ".reply-hold.lock"), os.O_CREATE|os.O_RDWR, 0o600))
}

func lockFile(f *os.File, err error) (func(), error) {
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func Atomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".lifecycle-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func ReadRuling(state string) (Ruling, error) {
	var r Ruling
	b, err := os.ReadFile(filepath.Join(state, RulingFile))
	if os.IsNotExist(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	if !validID(r.ID) || !validID(r.Incarnation) || r.Before == "" || r.After == "" || r.Message == "" || (r.Phase != "prepared" && r.Phase != "admitted") {
		return r, fmt.Errorf("invalid lifecycle ruling")
	}
	return r, nil
}

func WriteRuling(state string, r Ruling) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return Atomic(filepath.Join(state, RulingFile), b)
}

// Legacy generation remains readable; only receiver admission can replace it.
func Envelope(state, run string) string {
	e := filepath.Base(run)
	if state != run {
		e += ":" + filepath.Base(state)
	}
	e += ":done"
	h, _ := os.ReadFile(filepath.Join(state, "blocked-resumed"))
	if n := bytes.Count(h, []byte("\n")); n > 0 {
		e += fmt.Sprintf(":r%d", n)
	}
	return e
}

func Generation(state, run, inc string) (string, error) {
	r, err := ReadRuling(state)
	if err != nil {
		return "", err
	}
	if r.Phase == "admitted" && r.Incarnation == inc {
		return r.After, nil
	}
	if r.Phase == "prepared" && r.Incarnation == inc {
		return r.Before, nil
	}
	return Envelope(state, run) + ":i" + inc, nil
}
