package machine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usage = `usage: setup/heavy [--tag T] [--when-idle] [--quiet MAX_LOAD1] -- <cmd…>
                                          run <cmd> in a heavy slot (FIFO), keep its exit code; --when-idle starts it only after
                                          the console has been idle HW_HEAVY_IDLE_MIN (15) minutes;
                                          --quiet starts it only once load1 is under MAX_LOAD1 (a timing run)
       setup/heavy --short [--max S] [--tag T] -- <cmd…>
                                          run <cmd> in the short lane beside the slot holder: one short job at a
                                          time, killed at S seconds (default and cap 120) with exit 124
       setup/heavy --status               print holders and queue once
       setup/heavy --wait-idle [--tag T]  block until no slot holds a job tagged T (no --tag: any job), then exit 0
`

var (
	tagUnsafe = regexp.MustCompile(`[^A-Za-z0-9._-]`)
	subject   = regexp.MustCompile(`(^|/)setup/tests/[0-9][^/]*-[^/]*\.sh$`)
)

// options is the command line as written: the flags, then the command.
type options struct {
	short, idleFlag, waitIdle, status bool
	tag, only, idle, max, quiet       string // only is the tag --tag gave
	argv                              []string
}

// parse reads the flags up to "--"; false is a line the usage text answers.
func parse(args []string, getenv func(string) string) (o options, ok bool) {
	o.tag = cmp.Or(getenv("HW_TASK"), filepath.Base(cmp.Or(getenv("PWD"), ".")))
	o.idle = map[string]string{"1": "start", "stop": "stop"}[getenv("HW_HEAVY_WHEN_IDLE")]
	for len(args) > 0 && args[0] != "--" {
		flag, val, has := strings.Cut(args[0], "=")
		if flag == "--quiet" || flag == "--max" || flag == "--tag" {
			if !has && len(args) > 1 {
				val, args = args[1], args[1:]
			} else if !has {
				return o, false
			}
			if flag == "--quiet" && val == "" {
				return o, false
			}
		} else if has {
			return o, false
		}
		switch flag {
		case "--status":
			return options{status: true}, true
		case "--short":
			o.short = true
		case "--when-idle":
			o.idle, o.idleFlag = cmp.Or(o.idle, "start"), true
		case "--quiet":
			o.quiet = val
		case "--max":
			o.max = val
		case "--wait-idle":
			o.waitIdle = true
		case "--tag":
			o.tag, o.only = val, tagUnsafe.ReplaceAllString(val, "_")
		default:
			return o, false
		}
		args = args[1:]
	}
	o.argv = args[min(1, len(args)):]
	o.tag = tagUnsafe.ReplaceAllString(o.tag, "_")
	return o, true
}

// Main is the command line of setup/heavy; dir is the directory that file is in.
func Main(dir string, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	h := New(getenv)
	h.Err = stderr
	q := OpenQueue(h)
	say := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "setup/heavy: "+format+"\n", a...)
		return code
	}
	bad := func() int { fmt.Fprint(stderr, usage); return 2 }
	if acc := getenv("HW_TEST_ACCOUNT_HOME"); acc != "" { // a test run never touches the machine's queue
		real := acc + "/.cache/hw"
		a, e1 := os.Stat(q.Dir)
		b, e2 := os.Stat(real)
		if q.Dir == real || e1 == nil && e2 == nil && os.SameFile(a, b) {
			return say(2, "refused (exit 2): HW_HEAVY_DIR is the machine's real queue %s, which a test run never touches: set HW_HEAVY_DIR=$(mktemp -d)", real)
		}
	}
	o, ok := parse(args, getenv)
	if !ok {
		return bad()
	}
	if o.status {
		os.MkdirAll(q.queueDir(false), 0o755)
		os.MkdirAll(q.queueDir(true), 0o755)
		fmt.Fprint(stdout, Status(q.Load(), h.Read(), ""))
		return 0
	}
	args, tag := o.argv, o.tag
	if o.waitIdle && len(args) == 0 {
		return q.waitIdle(o.only, stdout)
	}
	if o.waitIdle || len(args) == 0 {
		return bad()
	}
	if getenv("HW_HEAVY_RUNNING") == "1" { // a heavy run inside another runs at once
		say(0, "%s is inside a heavy job: running now under its slot (no lock, no queue)", tag)
		at := h.Now().Format(isoLocal)
		os.MkdirAll(q.Dir, 0o755)
		appendLine(q.Dir+"/heavy.log", fmt.Sprintf("%s %s 0 - load1=-/- nested:%s %s", at, at, tag, strings.Join(args, " ")))
		path, err := exec.LookPath(args[0])
		if err == nil {
			err = syscall.Exec(path, args, os.Environ())
		}
		// as `exec` in setup/heavy did: bash runs a script with no #! and names what it cannot find
		return say(126, "%v", syscall.Exec("/bin/bash", append([]string{"bash", "-c", `exec "$@"`, "setup/heavy"}, args...), os.Environ()))
	}
	if v := getenv("HW_HEAVY_SLOTS"); v != "" && (!digits(v) || v == "0") {
		return say(2, "HW_HEAVY_SLOTS must be a positive number, not '%s'", v)
	}
	class, cold := LaneClass(getenv, tag), IsCold(getenv, args)
	short, max, quiet := o.short, o.max, o.quiet
	// A lone test budgeted at half the short cap or less takes the short lane by itself.
	if !short && !o.idleFlag && quiet == "" && max == "" && len(args) == 2 && (args[0] == "bash" || args[0] == "sh") && subject.MatchString(args[1]) {
		var budgets struct {
			Files map[string]struct{ Seconds json.Number }
		}
		json.Unmarshal([]byte(file(dir+"/suite-data/test-budgets.json")), &budgets)
		name := filepath.Base(args[1])
		sec := budgets.Files[name].Seconds
		if v, err := sec.Float64(); err == nil && v*2 <= shortCap {
			short = true
			say(0, "%s is budgeted %ss (x2 <= %ds): taking the short lane", name, sec, shortCap)
		}
	}
	switch {
	case short && o.idleFlag:
		return say(2, "--when-idle does not apply to --short (a short job is seconds)")
	case !short && max != "":
		return say(2, "--max belongs to --short")
	}
	if quiet != "" {
		if strings.Trim(quiet, "0123456789.") != "" || quiet == "." || strings.Count(quiet, ".") > 1 {
			return say(2, "--quiet needs a load1 bound (a number), not '%s'", quiet)
		}
		if short {
			return say(2, "--quiet does not apply to --short (a short job is seconds)")
		}
	}
	limit := 0
	if short {
		max = cmp.Or(max, strconv.Itoa(shortCap))
		var err error
		if limit, err = strconv.Atoi(max); err != nil || !digits(max) || limit == 0 {
			return say(2, "--max must be a positive number of seconds, not '%s'", max)
		}
		if limit > shortCap {
			say(0, "--max %s is over the short lane's cap: using %d s (a longer job takes a slot)", max, shortCap)
			limit = shortCap
		}
		line := " " + strings.Join(args, " ") + " "
		if strings.Contains(line, " go test ") {
			if !strings.Contains(line, " -run ") && !strings.Contains(line, " -run=") && !strings.Contains(line, " -list") {
				return say(2, "refused (exit 2): --short runs `go test` with no -run, and a whole package can pass the %ds cap (exit 124). Drop --short (it takes a slot), or cut it with -run", limit)
			}
		} else if strings.Contains(line, " go build ") {
			return say(2, "refused (exit 2): --short runs `go build`, and a package build can pass the %ds cap (exit 124). Drop --short (it takes a slot); hw-core is setup/build-core", limit)
		}
	}
	if !short && getenv("HW_TASK") != "" && getenv("HW_HEAVY_SHORT_REQUEUED") == "" && q.Run != "" { // one heavy job per executor run; the old file re-execs a capped job
		if other := q.Peek().ofRun(q.Run); other != "" {
			return say(75, "refused (exit 75): this hw run already has a heavy job (%s). An executor holds or queues ONE at a time: wait for its notification, then start the next. For one test, not a package: setup/heavy --tag <t> -- sh -c 'cd core && go test -count=1 -timeout 400s -run <T> .'", other)
		}
	}
	if err := os.MkdirAll(q.queueDir(short), 0o755); err != nil {
		return say(1, "%v", err)
	}
	bin := dir + "/../bin" // where channel-send lives: an unbuilt checkout has the one on PATH
	if p, err := exec.LookPath("channel-send"); err == nil && !executable(bin+"/channel-send") {
		bin = filepath.Dir(p)
	}
	return q.Exec(Job{Tag: tag, Class: class, Argv: args, Short: short, Max: limit, Quiet: quiet, Idle: o.idle, Cold: cold, Full: FullTurn && IsFull(getenv, args),
		Stdin: os.Stdin, Stdout: stdout, Bin: bin})
}

func executable(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode()&0o111 != 0
}

// ofRun names the job run already holds or queues in a slot, "" when none.
func (s State) ofRun(run string) string {
	for _, h := range s.Slots {
		if h.Run == run && h.Alive {
			return fmt.Sprintf("slot %d: %s (pid %s)", h.Slot, h.Tag, h.Owner)
		}
	}
	for _, t := range s.Queue {
		if t.Run == run && !t.Dead {
			return fmt.Sprintf("queued: %s (pid %d)", t.Tag, t.PID)
		}
	}
	return ""
}

// waitIdle blocks while a live slot holder carries the tag (any holder for ""), and says what it did not wait on.
func (q *Queue) waitIdle(tag string, stdout io.Writer) int {
	for {
		busy, skipped := false, ""
		for _, h := range q.Peek().Slots {
			switch {
			case busy || !h.Taken:
			case h.Owner == "" && h.Aged: // a slot being taken names no owner for a moment; past a minute it is nobody's
				skipped += fmt.Sprintf(" slot %d names no owner after a minute;", h.Slot)
			case h.Owner == "":
				busy = tag == ""
			case !h.Alive:
				skipped += fmt.Sprintf(" slot %d: owner %s (pid %s) is dead;", h.Slot, h.Tag, h.Owner)
			case reported(h.Run, h.Start):
				skipped += fmt.Sprintf(" slot %d: owner %s (pid %s) has a hw run that already reported;", h.Slot, h.Tag, h.Owner)
			default:
				busy = tag == "" || h.Tag == tag
			}
		}
		if !busy {
			if skipped != "" {
				fmt.Fprintf(q.H.Err, "setup/heavy: not waiting on%s\n", strings.TrimSuffix(skipped, ";"))
			}
			if tag != "" {
				tag = " (no slot holds " + tag + ")"
			}
			fmt.Fprintln(stdout, "heavy: idle"+tag)
			return 0
		}
		q.H.Sleep(cmp.Or(q.H.seconds("HW_HEAVY_POLL", 5), time.Second))
	}
}
