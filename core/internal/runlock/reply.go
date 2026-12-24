package runlock

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// LockReply serializes HC hold and turn labels across a run's tasks. It does not lock the task directory
// itself: a blocked ruling holds that lock across delivery.
func LockReply(taskDir string) (func(), error) {
	if base := filepath.Base(taskDir); len(base) > 1 && base[0] == 't' && strings.Trim(base[1:], "0123456789") == "" {
		taskDir = filepath.Dir(taskDir)
	}
	f, err := os.OpenFile(filepath.Join(taskDir, ".reply-hold.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}
