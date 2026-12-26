package proc

// The herdr client of hw-core (train T1). Two transports, each for what it is
// good at, and both read-only:
//
//   - the CLI (`herdr workspace list`, `pane list`, `agent list`, `agent read`):
//     the reads bash makes today, run the way bash runs them, so a dead server
//     says the same words. They are processes, so they are issued in parallel.
//   - the socket (newline-delimited JSON over a unix socket):
//     `events.subscribe` on pane.exited, which only the socket exposes. This
//     replaces `bin/herdr-rpc subscribe --drain`
//     for hw, a Python process whose start-up was part of every `hw status`;
//     herdr-rpc stays for the Python consumers.
//
// Nothing here writes to herdr. A subscription is closed when the drain ends.

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"hwcore/internal/jsonval"
)

type HerdrClient struct {
	Getenv func(string) string
	Limit  time.Duration // of each call (0: none)
	Env    []string      // the child's environment when the caller has exported variables of its own (nil: the process's)
}

// Capture is `_capture herdr <args>` (bin/hw:1501): stdout and stderr in one
// stream, and the status. Trailing newlines are the caller's to strip, as `$()`
// does.
func (h HerdrClient) Capture(args ...string) (string, int) {
	env := h.Env
	if env == nil {
		env = ChildEnv()
	}
	r := ExtRun(ExtCall{Name: "herdr", Args: args, Env: env, Merge: true, Timeout: h.Limit})
	return r.Out, r.RC
}

// Stdout is `herdr <args> 2>/dev/null`: what it printed, and whether it
// succeeded. A caller that reads `... || x='{}'` discards the text on failure.
func (h HerdrClient) Stdout(args ...string) (string, bool) {
	r := h.Read(args...)
	return r.Out, r.RC == 0
}

func (h HerdrClient) Read(args ...string) ExtResult {
	env := h.Env
	if env == nil {
		env = ChildEnv()
	}
	return ExtRun(ExtCall{Name: "herdr", Args: args, Env: env, KeepErr: true, Timeout: h.Limit})
}

func ExitStatus(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		if c := ee.ExitCode(); c >= 0 {
			return c
		}
		return 128 + 9
	}
	return 127
}

// ReadPane is `herdr agent read <pane> --source visible`, bounded: its text, or
// false when it failed, timed out or could not run.
func (h HerdrClient) ReadPane(pane string, timeout time.Duration) (string, bool) {
	// 0 is no bound, as herdrOut and hcOut read it (a test's stub herdr never hangs: setup/tests/690). The timeout kills herdr, not
	// what herdr started, so the delay ends the wait on a pipe a child still holds.
	_, cmd, cancel := BoundedCmd(timeout, 100*time.Millisecond, "herdr", "agent", "read", pane, "--source", "visible")
	defer cancel()
	var buf bytes.Buffer
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return buf.String(), true
}

// ── the socket: the pane.exited backlog ──────────────────────────────────────

// DrainExited connects to HERDR_SOCKET_PATH, subscribes to pane.exited and
// reads the replayed backlog until the connection has been quiet for idle, or
// total has passed — herdr-rpc's `subscribe pane.exited --drain` (bin/herdr-rpc
// cmd_subscribe), with the same two bounds and the same answer to every
// failure: whatever arrived before it is kept, and nothing is an error.
func (h HerdrClient) DrainExited(idle, total time.Duration) []jsonval.Jmap {
	path := h.Getenv("HERDR_SOCKET_PATH")
	if path == "" {
		return nil
	}
	conn, err := DialHerdr(path, total+5*time.Second)
	if err != nil {
		return nil
	}
	defer conn.Close()
	chunks := make(chan []byte, 16)
	go func() {
		defer close(chunks)
		buf := make([]byte, 64<<10)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				chunks <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	req, _ := json.Marshal(map[string]any{"id": "1", "method": "events.subscribe",
		"params": map[string]any{"subscriptions": []any{map[string]any{"type": "pane.exited"}}}})
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return nil
	}
	var pending []byte
	// next returns the next whole line, or false at the deadline / hang-up.
	next := func(wait time.Duration) (string, bool, bool) {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		for {
			if i := bytes.IndexByte(pending, '\n'); i >= 0 {
				line := string(pending[:i])
				pending = pending[i+1:]
				return line, true, false
			}
			select {
			case c, ok := <-chunks:
				if !ok {
					return "", false, true
				}
				pending = append(pending, c...)
			case <-timer.C:
				return "", false, false
			}
		}
	}
	// the acknowledgement: the line carrying our id; anything before it is not for us
	ackWait := 5*time.Second + 2*time.Second
	if total < 5*time.Second {
		ackWait = total + 2*time.Second
	}
	deadline := time.Now().Add(ackWait)
	for {
		line, ok, hangup := next(time.Until(deadline))
		if hangup || !ok {
			return nil
		}
		var obj jsonval.Jmap
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &obj) != nil {
			continue
		}
		if id, _ := obj["id"].(string); id == "1" {
			if _, bad := obj["error"]; bad {
				return nil
			}
			break
		}
	}
	var out []jsonval.Jmap
	overall := time.Now().Add(total)
	for {
		left := time.Until(overall)
		if left <= 0 {
			break
		}
		wait := idle
		if left < wait {
			wait = left
		}
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		line, ok, hangup := next(wait)
		if hangup {
			break
		}
		if !ok { // quiet for idle: the backlog is drained
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj jsonval.Jmap
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if _, isResp := obj["id"]; isResp {
			continue
		}
		out = append(out, obj) // # MUTATION-ANCHOR: 826-G01
	}
	return out
}

// ExitedPanes is what status does with that backlog: pane id -> workspace id,
// in the order a pane first appeared, a later event for the same pane updating
// its workspace (a Python dict assigned in a loop).
func ExitedPanes(events []jsonval.Jmap) (order []string, ws map[string]any) {
	ws = map[string]any{}
	for _, ev := range events {
		data := jsonval.PyDict(ev["data"])
		pid := data["pane_id"]
		if !jsonval.PyTruthy(pid) {
			continue
		}
		key := jsonval.PyStr(pid)
		if _, seen := ws[key]; !seen {
			order = append(order, key)
		}
		ws[key] = data["workspace_id"]
	}
	return order, ws
}

// RunBounded runs a command with a deadline and returns what it printed on
// stdout: false when it could not run or did not finish in time. Its exit
// status is not looked at, as subprocess.run without check=True.
func RunBounded(timeout time.Duration, name string, args ...string) (string, bool) {
	ctx, cmd, cancel := BoundedCmd(timeout, 0, name, args...)
	defer cancel()
	var buf bytes.Buffer
	cmd.Stdout = &buf
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", false
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return "", false
		}
	}
	return buf.String(), true
}

// HerdrNoServer says whether text (a herdr reply or its stderr) is herdr's "no server is running" answer: the one failure
// that lets the app's core stand in for it (brain, status and occupancy each ask it).
func HerdrNoServer(text string) bool { return strings.Contains(text, `"server_not_running"`) }
