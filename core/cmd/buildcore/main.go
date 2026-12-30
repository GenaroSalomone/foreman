// buildcore is bootstrapped by setup/build-core, independently of hw-core.
package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

var targets = []string{"darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64"}

const marker = ".build-core"

type build struct {
	launcher, src, out                       string
	targets                                  []string
	native, verify, pack, timings, customOut bool
}

type usageError string

func (err usageError) Error() string { return string(err) }

func main() {
	if len(os.Args) < 3 || os.Args[1] != "--bootstrap" {
		fmt.Fprintln(os.Stderr, "run setup/build-core to build hw-core")
		os.Exit(64)
	}
	b := build{launcher: os.Args[2], targets: targets}
	b.src = filepath.Join(filepath.Dir(filepath.Dir(b.launcher)), "core")
	b.out = filepath.Join(b.src, "dist")
	if err := b.run(os.Args[3:]); err != nil {
		var status *exec.ExitError
		if errors.As(err, &status) {
			if signal, ok := status.Sys().(syscall.WaitStatus); ok && signal.Signaled() {
				os.Exit(128 + int(signal.Signal()))
			}
			os.Exit(status.ExitCode()) // The failing tool has already printed its diagnostic.
		}
		fmt.Fprintln(os.Stderr, "build-core:", err)
		var usage usageError
		if errors.As(err, &usage) {
			os.Exit(64)
		}
		os.Exit(1)
	}
}

// run receives arguments setup/build-core has already checked.
func (b *build) run(argv []string) error {
	for i := 0; i < len(argv); i++ {
		switch arg := argv[i]; arg {
		case "--native":
			b.native = true
		case "--verify":
			b.verify = true
		case "--pack":
			b.pack = true
		case "--time":
			b.timings = true
		case "--out":
			i++
			b.out, b.customOut = argv[i], true
		}
	}
	// Frozen heavy bootstraps here with HW_HEAVY_RUNNING set. Its stale binary
	// also calls core-rebuild, which has its own lock and must not enter heavy.
	heavy := filepath.Join(filepath.Dir(b.launcher), "heavy")
	if !b.verify && os.Getenv("HW_HEAVY_RUNNING") == "" && !strings.Contains(b.out, "/hw-core-rebuild.") && executable(heavy) {
		return syscall.Exec(heavy, append([]string{heavy, "--short", "--tag", "build-core", "--", b.launcher}, argv...), os.Environ())
	}
	if b.native {
		target, err := goTarget("", "GOOS", "GOARCH")
		if err != nil {
			return err
		}
		b.targets = []string{target}
	}
	out, err := filepath.Abs(b.out)
	if err != nil {
		return err
	}
	lock, err := b.lockOutput(out)
	if err != nil {
		return err
	}
	defer lock.Close()
	stage, sums, err := b.prepare(out)
	defer os.RemoveAll(stage)
	if err != nil {
		return err
	}
	if b.verify {
		if err := b.verifyAtAnotherPath(sums); err != nil {
			return err
		}
	}
	if err := b.publish(stage, out); err != nil {
		return err
	}
	fmt.Printf("build-core: %d target(s) in %s\n%s", len(b.targets), b.out, sums)
	if b.verify {
		fmt.Println("build-core: reproducible — a second build from a copy at another path gave the same sha256 for every target")
	}
	return nil
}

func executable(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

func command(dir, prog string, args ...string) *exec.Cmd {
	c := exec.Command(prog, args...)
	c.Dir, c.Stdout, c.Stderr = dir, os.Stdout, os.Stderr
	return c
}

func goTarget(dir, osKey, archKey string) (string, error) {
	c := command(dir, "go", "env", osKey, archKey)
	c.Stdout = nil
	c.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off")
	out, err := c.Output()
	if err != nil {
		return "", err
	}
	parts := strings.Fields(string(out))
	if len(parts) != 2 {
		return "", fmt.Errorf("go env returned an invalid target: %q", out)
	}
	return strings.Join(parts, "-"), nil
}

func (b build) refuseOutput() error {
	return usageError("--out " + b.out + " exists and build-core did not make it; refusing to write there (name a new or empty directory)")
}

func (b build) lockOutput(out string) (_ *os.File, err error) {
	if st, err := os.Stat(out); err == nil && !st.IsDir() && b.customOut {
		return nil, b.refuseOutput()
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	// Lock the directory itself: no stale lock after a kill and no extra output path.
	dir, err := os.Open(out)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			dir.Close()
		}
	}()
	for {
		err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	if b.customOut {
		switch st, err := os.Lstat(filepath.Join(out, marker)); {
		case os.IsNotExist(err):
			if _, err := dir.Readdirnames(1); err != io.EOF {
				if err != nil {
					return nil, err
				}
				return nil, b.refuseOutput()
			}
		case err != nil:
			return nil, err
		case !st.Mode().IsRegular():
			return nil, b.refuseOutput()
		}
	}
	return dir, nil
}

// prepare writes everything a build delivers (binaries, archives, sums) to a private directory inside out, so nothing that can fail
// there touches the previous build. Its caller holds the output lock, or owns out, and removes the stage it returns.
func (b build) prepare(out string) (stage, sums string, err error) {
	mark, err := os.OpenFile(filepath.Join(out, marker), os.O_CREATE|os.O_EXCL, 0o644)
	if err == nil {
		err = mark.Close()
	} else if os.IsExist(err) {
		err = nil
	}
	if err != nil {
		return "", "", err
	}
	if stage, err = os.MkdirTemp(out, ".build-core-"); err != nil {
		return "", "", err
	}
	var archives strings.Builder
	for _, target := range b.targets {
		dir := filepath.Join(stage, target)
		if err := os.Mkdir(dir, 0o755); err != nil {
			return stage, "", err
		}
		binary := filepath.Join(dir, "hw-core")
		if err := b.compile(target, binary); err != nil {
			return stage, "", err
		}
		sum, err := checksum(binary)
		if err != nil {
			return stage, "", err
		}
		sums += sum + "  " + target + "/hw-core\n"
		if !b.pack {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sum+"  hw-core\n"), 0o644); err != nil {
			return stage, "", err
		}
		archive := "hw-core-" + target + ".tar.gz"
		if err := command(dir, "tar", "-czf", filepath.Join(stage, archive), "hw-core", "SHA256SUMS").Run(); err != nil {
			return stage, "", err
		}
		if sum, err = checksum(filepath.Join(stage, archive)); err != nil {
			return stage, "", err
		}
		fmt.Fprintf(&archives, "%s  %s\n", sum, archive)
	}
	if b.pack {
		if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS.tgz"), []byte(archives.String()), 0o644); err != nil {
			return stage, "", err
		}
	}
	return stage, sums, os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums), 0o644)
}

func (b build) compile(target, dest string) error {
	osName, arch, _ := strings.Cut(target, "-")
	start := time.Now()
	c := command(b.src, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w -buildid=", "-o", dest, ".")
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GOFLAGS=") {
			c.Env = append(c.Env, e)
		}
	}
	c.Env = append(c.Env, "CGO_ENABLED=0", "GOOS="+osName, "GOARCH="+arch, "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off")
	if err := c.Run(); err != nil || !b.timings {
		return err
	}
	st, err := os.Stat(dest)
	if err != nil {
		return err
	}
	fmt.Printf("build-core: %-14s %3ds  %d bytes\n", osName+"/"+arch, time.Now().Unix()-start.Unix(), st.Size())
	return nil
}

// publish puts a finished stage in place. Everything that can be known to fail is done or refused before the first rename, the
// removal of what this build does not make included.
func (b build) publish(stage, out string) error {
	var made []string
	for _, target := range b.targets {
		if err := os.MkdirAll(filepath.Join(out, target), 0o755); err != nil {
			return err
		}
		made = append(made, target+"/hw-core")
		if b.pack {
			made = append(made, target+"/SHA256SUMS", "hw-core-"+target+".tar.gz")
		}
	}
	if made = append(made, "SHA256SUMS"); b.pack {
		made = append(made, "SHA256SUMS.tgz")
	}
	stale := []string{"SHA256SUMS.invokers", "SHA256SUMS.tgz"}
	entries, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "hw-core-") && strings.HasSuffix(e.Name(), ".tar.gz") {
			stale = append(stale, e.Name())
		}
	}
	for _, target := range b.targets {
		stale = append(stale, target+"/invokers", target+"/SHA256SUMS")
	}
	stale = slices.DeleteFunc(stale, func(name string) bool { return slices.Contains(made, name) })
	for _, name := range slices.Concat(made, stale) {
		if st, err := os.Lstat(filepath.Join(out, name)); err == nil && st.IsDir() {
			return fmt.Errorf("%s is a directory; nothing was replaced", filepath.Join(out, name))
		}
	}
	moves := [][2]string{}
	for _, name := range made {
		moves = append(moves, [2]string{filepath.Join(stage, name), filepath.Join(out, name)})
	}
	if b.out == filepath.Join(b.src, "dist") && out == b.out {
		native, err := b.prepareNative(out, stage)
		for _, m := range native {
			defer os.Remove(m[0]) // the copy waits in bin/, outside the stage
		}
		if err != nil {
			return err
		}
		moves = append(moves, native...)
	}
	for _, name := range stale {
		if err := os.Remove(filepath.Join(out, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, m := range moves {
		if err := os.Rename(m[0], m[1]); err != nil {
			return err
		}
	}
	return nil
}

func checksum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// prepareNative makes this machine's link and bin/hw beside their places, and says which renames finish them.
func (b build) prepareNative(out, stage string) (moves [][2]string, err error) {
	host, err := goTarget(b.src, "GOHOSTOS", "GOHOSTARCH")
	if err != nil {
		return nil, err
	}
	binary := filepath.Join(stage, host, "hw-core")
	if !executable(binary) {
		return nil, nil // a build for other machines
	}
	link := filepath.Join(out, "native")
	if st, err := os.Lstat(link); err == nil && st.IsDir() {
		return nil, fmt.Errorf("%s is a directory; nothing was replaced", link)
	}
	if to, _ := os.Readlink(link); to != host {
		next := filepath.Join(stage, "native")
		if err := os.Symlink(host, next); err != nil {
			return nil, err
		}
		moves = append(moves, [2]string{next, link})
	}
	bin := filepath.Join(filepath.Dir(b.src), "bin")
	if st, err := os.Stat(bin); err != nil || !st.IsDir() {
		return moves, nil
	}
	hw := filepath.Join(bin, "hw")
	if st, err := os.Lstat(hw); err == nil && st.IsDir() {
		return nil, fmt.Errorf("%s is a directory; nothing was replaced", hw)
	}
	f, err := os.CreateTemp(bin, ".hw.*")
	if err != nil {
		return nil, err
	}
	f.Close()
	moves = append(moves, [2]string{f.Name(), hw})
	st, err := os.Stat(binary)
	if err != nil {
		return moves, err
	}
	return moves, copyFile(binary, f.Name(), st.Mode().Perm())
}

func (b build) verifyAtAnotherPath(sums string) error {
	other, err := os.MkdirTemp("", "hw-core-verify.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(other)
	src := filepath.Join(other, "core")
	if err := copySources(b.src, src); err != nil {
		return err
	}
	b.src, b.out = src, filepath.Join(other, "out")
	if err := os.Mkdir(b.out, 0o755); err != nil {
		return err
	}
	_, got, err := b.prepare(b.out)
	if err != nil {
		return err
	}
	if got != sums {
		return fmt.Errorf("NOT reproducible:\nfirst build:\n%ssecond build:\n%s", sums, got)
	}
	return nil
}

func copySources(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == filepath.Join(src, "dist") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, dest)
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		return copyFile(path, dest, st.Mode().Perm())
	})
}

func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}
