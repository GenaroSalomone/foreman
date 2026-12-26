package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// LinkNames are the programs a person calls by name.
var LinkNames = []string{"hw", "brain", "done-invoker", "ask-invoker", "channel-send", "decisions"}

// Link is one of them in the person's bin directory.
type Link struct {
	Path, Target string
	Have         bool // already there and ours
}

// PlanLinks says what binDir needs. A file or link there that is not this brain's is never touched: it refuses the run
// (err), except when the brain is the checkout being installed from (ownCheckout), where it is a warning and the other
// links are made. A binDir that cannot be made at all is an err in both.
func PlanLinks(brain, binDir string, ownCheckout bool) (links []Link, warnings []error, err error) {
	d := binDir
	for d != "/" && d != "." {
		if _, err := os.Stat(d); err == nil {
			break
		}
		d = filepath.Dir(d)
	}
	if st, err := os.Stat(d); err != nil || !st.IsDir() {
		return nil, nil, fmt.Errorf("%s is not a directory, so %s cannot be created — choose another --bin-dir. Nothing was written", d, binDir)
	}
	for _, name := range LinkNames {
		l := Link{Path: binDir + "/" + name, Target: brain + "/bin/" + name}
		st, err := os.Lstat(l.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			warnings = append(warnings, err)
			continue
		case st.Mode()&fs.ModeSymlink != 0:
			to, _ := os.Readlink(l.Path)
			if to != l.Target {
				warnings = append(warnings, fmt.Errorf("%s already links to %s, not %s — another brain owns that name; remove it or choose --bin-dir. Nothing was written", l.Path, to, l.Target))
				continue
			}
			l.Have = true
		default:
			warnings = append(warnings, fmt.Errorf("%s exists and is not a link this installer made — remove it or choose --bin-dir. Nothing was written", l.Path))
			continue
		}
		links = append(links, l)
	}
	if len(warnings) > 0 && !ownCheckout {
		return nil, nil, errors.Join(warnings...)
	}
	return links, warnings, nil
}

// Make creates the link unless it is there.
func (l Link) Make() error {
	if l.Have {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o777); err != nil {
		return err
	}
	return os.Symlink(l.Target, l.Path)
}
