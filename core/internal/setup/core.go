package setup

import (
	"errors"
	"hwcore/internal/jsonval"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// host names this machine's hw-core directory.
var host = runtime.GOOS + "-" + runtime.GOARCH

// herdrApp runs scripts/herdr-app.py, which puts the layouts into the Herdr app when there is one.
func herdrApp(o *Brain, log *Log) error {
	script := o.Source + "/scripts/herdr-app.py"
	if !jsonval.PyIsFile(script) {
		return nil
	}
	c := exec.Command("python3", script, o.Source, o.Brain)
	c.Stderr = os.Stderr
	out, err := c.Output()
	if s := strings.TrimSuffix(string(out), "\n"); s != "" {
		log.add(s)
	}
	if err != nil {
		return errors.New("could not set up the Herdr app's layouts")
	}
	return nil
}

// installCore puts the staged hw-core into <brain>/core/dist. Every file arrives by rename: macOS
// keeps a binary's code signature per file, and one rewritten in place is killed at its next run.
func installCore(o *Brain, log *Log) error {
	if o.Staged == "" {
		return nil
	}
	dirs, err := os.ReadDir(o.Staged)
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(o.Staged + "/" + d.Name())
		if err != nil {
			return err
		}
		for _, f := range files {
			if f.Name() == "SHA256SUMS" {
				continue
			}
			rel := "core/dist/" + d.Name() + "/" + f.Name()
			changed, err := copyFile(o.Staged+"/"+d.Name()+"/"+f.Name(), o.Brain+"/"+rel)
			if err != nil {
				return err
			}
			log.wrote(changed, rel, "")
		}
	}
	changed, err := copyFile(o.Staged+"/"+host+"/hw-core", o.Brain+"/bin/hw")
	if err != nil {
		return err
	}
	log.wrote(changed, "bin/hw", "")
	link := filepath.Join(o.Brain, "core/dist/native")
	if have, _ := os.Readlink(link); have == host {
		return nil
	}
	log.chg("core/dist/native → " + host)
	return relink(host, link)
}

// dropInvokers takes away the second binary of an earlier install where the staged build has none. It runs after bin/
// is mirrored: that install's Bash launchers run it until then.
func dropInvokers(o *Brain) error {
	if o.Staged == "" {
		return nil
	}
	dirs, err := os.ReadDir(o.Staged)
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || jsonval.PyIsFile(o.Staged+"/"+d.Name()+"/invokers") {
			continue
		}
		err := os.Remove(o.Brain + "/core/dist/" + d.Name() + "/invokers")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// relink points link at to by rename, so every hw of a live brain finds it at any moment.
func relink(to, link string) error {
	tmp := link + ".tmp-" + strconv.Itoa(os.Getpid())
	if err := os.Symlink(to, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, link)
}
