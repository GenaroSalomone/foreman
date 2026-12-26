// Package setup is the installer's work on a brain and on the person's files.
// It never prints: each step returns what it did and the caller says it.
package setup

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"hwcore/internal/jsonval"
)

// BackupSuffix names the copy of what a file held before the last write that changed it.
const BackupSuffix = ".bak-brain-install"

// Write puts data at path. Content that is already there is left alone: no write, no backup,
// no new modification time. A link is followed and stays a link, the file keeps its mode, a
// previous content goes to path+BackupSuffix, and the new one arrives by rename from a
// temporary file beside the real one. Missing directories are made.
func Write(path string, data []byte) (changed bool, err error) { return write(path, data, true) }

func write(path string, data []byte, backup bool) (changed bool, err error) {
	target := jsonval.PyRealpath(path) // follows the link even when it dangles
	old, err := os.ReadFile(target)
	var mode fs.FileMode // 0: a new file takes the umask's
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return false, err
	case bytes.Equal(old, data):
		return false, nil
	default:
		st, err := os.Stat(target)
		if err != nil {
			return false, err
		}
		mode = st.Mode() & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
		if backup {
			if err := replace(path+BackupSuffix, old, mode); err != nil {
				return false, err
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		return false, err
	}
	if err := replace(target, data, mode); err != nil {
		return false, err
	}
	return true, nil
}

func replace(path string, data []byte, mode fs.FileMode) (err error) {
	// OpenFile and not CreateTemp: a new file must get the umask's mode, not 0600.
	tmp := path + ".tmp-" + strconv.Itoa(os.Getpid())
	os.Remove(tmp) // left by a run that was killed
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	_, err = f.Write(data)
	if err == nil && mode != 0 {
		err = f.Chmod(mode)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
