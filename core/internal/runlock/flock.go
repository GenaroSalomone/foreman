package runlock

import (
	"errors"
	"os"
	"syscall"
)

// Flock holds a stable sidecar until the file is closed (including on process death).
// Never unlink the sidecar: a waiter may already have opened its inode.
func Flock(path string) (*os.File, error) {
	return flock(os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600))
}

// FlockDir locks an existing directory when the whole directory is the shared
// resource. Its callers must not replace that directory.
func FlockDir(path string) (*os.File, error) {
	return flock(os.Open(path))
}

func flock(f *os.File, err error) (*os.File, error) {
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
	return f, nil
}
