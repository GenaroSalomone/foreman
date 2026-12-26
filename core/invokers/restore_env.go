package invokers

// `hw-core restore-env BRAIN [claude ARGS…]`, what shell/hw-restore-env.zsh asks: the identity a pane lost when herdr
// restored it, as typeset lines for the shell to eval, and the `claude` wrapper for a bare `--resume`. The shell file runs
// in every terminal, so every refusal here is silent.

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

var (
	restoreKey = regexp.MustCompile(`^(HW|ENGRAM)_[A-Za-z0-9_]*$`)
	// never a name hw EXECS or reads code from: the env file sits in the executor-writable workdir. Mirrored in
	// core/t4_revive_args.go; setup/tests/1292 holds both.
	execSeam  = regexp.MustCompile(`^(HW_CORE.*|HW_IMPL.*|HW_BIN_DIR|HW_SECRET_DIR|HW_.*_CORE|HW_.*_BIN|HW_.*_BIN_DIR|HW_.*_BIN_DIRS|HW_.*_ROOT|HW_.*_ROOTS|ENGRAM_BIN|ENGRAM_.*_BIN)$`)
	sessionID = regexp.MustCompile(`^[[:xdigit:]]{8}(-[[:xdigit:]]{4}){3}-[[:xdigit:]]{12}$`)
)

// RestoreEnv writes what the shell evals. args[0] is the brain the shell file lives in.
func RestoreEnv(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		return 2
	}
	c := NewCtx("restore-env", args[0]+"/bin")
	c.Stderr = nil // silent: a broken table must not speak in every new terminal
	if len(args) > 1 && args[1] == "claude" {
		return c.resumeClaude(args[0], args[2:], errw) // claude keeps the caller's environment
	}
	c.Env["HW_BRAIN_ROOT"] = args[0]
	delete(c.Env, "WORK") // a stray WORK in the terminal cannot move the root
	io.WriteString(out, c.restoredEnv())
	return 0
}

// restoredEnv is the nearest usable env file above the working directory, inside the roots hw puts executors in.
func (c *Ctx) restoredEnv() string {
	c.loadRoots()
	if strings.TrimSpace(c.envRoots) == "" {
		c.envRoots = filepath.Dir(c.get("HW_BRAIN_ROOT")) + "/work"
	}
	dir := c.Cwd
	for i := 0; i < maxHops && c.underARoot(dir); i++ {
		for _, p := range candidates(dir) {
			if b, err := os.ReadFile(p); err == nil {
				return c.typesets(string(b)) // the nearest file wins outright: no parent is layered on it
			}
		}
		if dir == c.get("HOME") || dir == "/" {
			break
		}
		dir = filepath.Dir(dir)
	}
	return ""
}

// typesets parses without evaluating: one KEY='value' per line, an inner quote as '\” (core/t5l_env.go writes it). A
// variable the pane already has wins.
func (c *Ctx) typesets(file string) string {
	var out strings.Builder
	for _, line := range strings.Split(file, "\n") {
		key, val, ok := strings.Cut(line, "=")
		if !ok || !restoreKey.MatchString(key) || execSeam.MatchString(key) || c.has(key) ||
			len(val) < 2 || val[0] != '\'' || val[len(val)-1] != '\'' {
			continue
		}
		val = strings.ReplaceAll(val[1:len(val)-1], `'\''`, "'")
		out.WriteString("typeset -gx -- " + key + "='" + strings.ReplaceAll(val, "'", `'\''`) + "'\n")
		c.Env[key] = val
	}
	return out.String()
}

// resumeClaude runs claude, reattaching the brainer's settings to the one shape herdr replays: a bare `--resume <id>` in a
// lane's directory. A launch with its own flags already has one source of hooks.
func (c *Ctx) resumeClaude(brain string, args []string, errw io.Writer) int {
	claude, found := c.lookPath("claude")
	if !found {
		io.WriteString(errw, "brain: claude is not on PATH\n")
		return 127
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	cwd, home := real(c.Cwd), c.get("HOME")
	lane := filepath.Base(cwd)
	_, err := os.Stat(cwd + "/CLAUDE.md")
	if len(args) == 2 && args[0] == "--resume" && sessionID.MatchString(args[1]) && c.get("HW_TASK") == "" && c.get("HW_RUN") == "" &&
		cwd == real(brain)+"/"+lane && err == nil {
		settings := c.or("XDG_CACHE_HOME", home+"/.cache") + "/hw/brainer-settings-" + lane + ".json"
		if f, err := os.Open(settings); err == nil {
			f.Close()
			// a fresh shell also lost the account: the one holding this lane's transcript, an explicit one first
			project := regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(cwd, "-")
			others, _ := filepath.Glob(home + "/.claude-*")
			for _, account := range slices.Concat([]string{c.get("CLAUDE_CONFIG_DIR"), home + "/.claude"}, others) {
				if account == "" {
					continue
				}
				if _, err := os.Stat(account + "/projects/" + project + "/" + args[1] + ".jsonl"); err == nil {
					if account != c.or("CLAUDE_CONFIG_DIR", home+"/.claude") {
						c.Env["CLAUDE_CONFIG_DIR"] = account
						if account == home+"/.claude" {
							delete(c.Env, "CLAUDE_CONFIG_DIR") // the default account runs with it unset, as brain does
						}
					}
					break
				}
			}
			args = append(args, "--settings", settings)
		} else {
			io.WriteString(errw, "brain: no cached Claude settings for "+lane+"; this resume will not load the brainer's ledger hooks\n")
		}
	}
	err = syscall.Exec(claude, append([]string{"claude"}, args...), c.environ())
	io.WriteString(errw, "brain: "+err.Error()+"\n")
	return 126
}
