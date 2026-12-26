package isolated

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
)

// oneByte keeps the line reader from taking more than its line: what follows belongs to a "!" command's stdin.
type oneByte struct{ r io.Reader }

func (o oneByte) Read(p []byte) (int, error) { return o.r.Read(p[:min(1, len(p))]) }

// StandIn is the claude of an isolated instance: a real one cannot sign in under the instance's CLAUDE_CONFIG_DIR ("Not logged
// in") and must never run under the person's. It writes <config>/sessions/<pid>.json like claude, logs its argv and
// environment, reports its state by OSC 7501 and answers every line. A line that begins with "!" runs in its own environment:
// that is how a QA has the "agent" ask and report as the executor, or dispatch as the brainer.
func StandIn(args []string) int {
	if slices.Contains(args, "--version") || slices.Contains(args, "-v") {
		fmt.Println("0.0.0 (herdr-isolated stand-in)")
		return 0
	}
	dir := cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), os.Getenv("HOME")+"/.claude")
	os.MkdirAll(dir+"/sessions", 0o755)
	session := fmt.Sprintf("%s/sessions/%d.json", dir, os.Getpid())
	id := make([]byte, 16)
	cwd, _ := os.Getwd() // the system's: <dir>/q hands no PWD on
	rand.Read(id)
	b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionId": fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), "cwd": cwd})
	os.WriteFile(session, append(b, '\n'), 0o644)
	if log, err := os.OpenFile(dir+"/stand-in.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		ccd, set := os.LookupEnv("CLAUDE_CONFIG_DIR")
		if !set {
			ccd = "unset"
		}
		fmt.Fprintf(log, "%s pid=%d cwd=%s HOME=%s CLAUDE_CONFIG_DIR=%s argv=%s\n", time.Now().Format("15:04:05"), os.Getpid(), cwd, os.Getenv("HOME"), ccd, strings.Join(args, " "))
		log.Close()
	}
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	go func() { <-ended; os.Remove(session); os.Exit(130) }()
	defer os.Remove(session)
	osc := func(state string) { fmt.Printf("\x1b]7501;state=%s\a", state) }
	osc("idle")
	// a launch prompt (hw hands an executor its brief this way) is a turn of its own
	if slices.ContainsFunc(args, func(a string) bool { return !strings.HasPrefix(a, "-") && strings.Contains(a, " ") }) {
		osc("working")
		fmt.Println("stand-in: launch task received")
		time.Sleep(2 * time.Second)
		osc("idle")
	}
	in := bufio.NewReader(oneByte{os.Stdin})
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return 0
		}
		line = strings.TrimSuffix(line, "\n")
		osc("working")
		if cmd, ok := strings.CutPrefix(line, "!"); ok {
			fmt.Println("stand-in runs: " + cmd)
			c := exec.Command("sh", "-c", cmd)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stdout
			c.Run()
			fmt.Printf("stand-in: exit %d\n", c.ProcessState.ExitCode())
		} else {
			fmt.Println("stand-in: " + line)
			time.Sleep(time.Second)
		}
		osc("idle")
	}
}
