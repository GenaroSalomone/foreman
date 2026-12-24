package invokers

import (
	"os"
	"path/filepath"
	"strings"

	"hwcore/internal/lifecycle"
	"hwcore/internal/mux"
)

// route is invoker_route: the brainer's pane is a herdr pane or an hc terminal.
func (c *Ctx) route() string {
	if mux.IsHCAddress(c.get, c.get("HW_INVOKER_PANE")) {
		return "hc"
	}
	return "herdr"
}

func (c *Ctx) channelSend() string { return c.BinDir + "/channel-send" }

// deliver is invoker_deliver: channel-send, its streams ours. reportState is the
// state dir done-invoker names for the held-for-reply fact. A send the receiver took whose turn then failed (exit 4 off herdr)
// is delivered, and comes back as 0.
func (c *Ctx) deliver(message, reportState string) int {
	return c.deliverOutcome(message, reportState, "", "", "")
}

// deliverOutcome is deliver for a task report: offer is where channel-send records that the send began (core/channel_send_pi.go).
func (c *Ctx) deliverOutcome(message, reportState, status, digest, offer string) int {
	route := c.route()
	o := runOpts{stdin: c.Stdin, stdout: c.Stdout, stderr: c.Stderr}
	args := []string{"--report"}
	if status != "" {
		o.env = append(c.environ(), "HW_ASSIGNMENT_REPORT_STATUS="+status, "HW_ASSIGNMENT_REPORT_DIGEST="+digest, "HW_DELIVERY_OFFER="+offer)
	}
	if reportState != "" {
		args = append(args, "--report-state", reportState)
	}
	rc := c.run(o, c.channelSend(), append(args, route, c.get("HW_INVOKER_PANE"), "-", message)...)
	if delivered, _ := mux.DeliveredRC(route, rc); delivered && rc != 0 {
		c.errf("%s: the brainer RECEIVED this (it is in its session) but the turn it started did not complete — see the message above. Counting it as delivered, because it was.\n", c.Prog)
		return 0
	}
	return rc
}

// bashQ is bash's printf %q.
func bashQ(s string) string {
	if s == "" {
		return "''"
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\n' || ch == '\t' || ch < 0x20 || ch == 0x7f || (ch >= 0x80 && ch <= 0x9f):
			return bashAnsiQ(s)
		case strings.IndexByte("\\'\"` !$&()*;<>?[]^{|}", ch) >= 0, (ch == '#' || ch == '~') && i == 0:
			sb.WriteByte('\\')
		}
		sb.WriteByte(ch)
	}
	return sb.String()
}

func bashAnsiQ(s string) string {
	var sb strings.Builder
	sb.WriteString("$'")
	for i := 0; i < len(s); i++ {
		switch ch := s[i]; {
		case ch == '\n':
			sb.WriteString(`\n`)
		case ch == '\t':
			sb.WriteString(`\t`)
		case ch == '\\' || ch == '\'':
			sb.WriteByte('\\')
			sb.WriteByte(ch)
		case ch < 0x20 || ch == 0x7f || (ch >= 0x80 && ch <= 0x9f):
			sb.WriteString("\\" + octal3(int(ch)))
		default:
			sb.WriteByte(ch)
		}
	}
	sb.WriteString("'")
	return sb.String()
}

func octal3(n int) string {
	return string([]byte{byte('0' + n>>6&7), byte('0' + n>>3&7), byte('0' + n&7)})
}

// replyCommand is invoker_reply_command: the command line the brainer runs to
// answer, and (with a hold file) the pending-reply fact it will honour.
func (c *Ctx) replyCommand(logicalID, intent, holdFile string) (string, error) {
	switch intent {
	case "answer", "ruling":
	default:
		return "", die("internal: unknown reply intent %s", intent)
	}
	route, target, endpoint := "herdr", c.get("HERDR_PANE_ID"), "-"
	if mux.Backend(c.get) == mux.HC {
		route, target = "hc", c.selfAddress()
	}
	if holdFile != "" {
		if !strings.HasPrefix(holdFile, "/") {
			return "", die("internal: pending reply file must be absolute")
		}
		if route == "hc" {
			unlock, err := lifecycle.LockReply(filepath.Dir(holdFile))
			if err != nil {
				return "", die("could not lock pending reply fact at %s: %v", holdFile, err)
			}
			defer unlock()
		}
		body := "version=1\nstate=undelivered\nintent=" + intent + "\n" +
			"route=" + route + "\ntarget=" + target + "\nlogical_id=" + logicalID + "\n" +
			"pane=" + c.selfAddress() + "\nrun=" + c.or("HW_RUN", "norun") + "\n"
		if err := os.WriteFile(holdFile, []byte(body), 0o600); err != nil {
			return "", die("could not record pending reply fact at %s", holdFile)
		}
	}
	cs := bashQ(c.channelSend())
	if intent == "ruling" {
		if holdFile != "" {
			return cs + " --ruling --reply-hold " + bashQ(holdFile) + " " + bashQ(route) + " " + bashQ(target) + " " + bashQ(endpoint) + ` "<your ruling>"`, nil
		}
		return cs + " --ruling " + bashQ(route) + " " + bashQ(target) + " " + bashQ(endpoint) + ` "<your ruling>"`, nil
	}
	if holdFile != "" {
		return cs + " --report --reply-hold " + bashQ(holdFile) + " " + bashQ(route) + " " + bashQ(target) + " " + bashQ(endpoint) + ` "<your answer>"`, nil
	}
	return cs + " --report " + bashQ(route) + " " + bashQ(target) + " " + bashQ(endpoint) + ` "<your answer>"`, nil
}

// followBrainer re-points an hc invoker whose terminal is gone at the lane's CURRENT brainer: `brain <lane>` reopened
// it as a new terminal (t6 -> t9), and the address baked into the executor's environment still names the old one.
// Gone is what `hc get` says of the recorded pane (not live, or unknown): a live invoker is never re-pointed, whatever
// its labels (the resolver accepts an explicit HW_INVOKER_PANE without label=brain). The replacement is the live
// label=brain terminal whose cwd is brain/<project>; none (it is closed) leaves the address alone, so the report is
// queued for the reopen instead. It returns whether the old address is gone and no brainer replaced it.
func (c *Ctx) followBrainer() (gone bool) {
	pane := c.get("HW_INVOKER_PANE")
	if !mux.IsHCAddress(c.get, pane) || c.get("HW_PROJECT") == "" { // no project, no brainer directory to match
		return false
	}
	brainers, gone := LaneBrainers(func(args ...string) (string, bool) {
		out, rc := c.out("hc", args...)
		return out, rc == 0
	}, filepath.Join(filepath.Dir(c.BinDir), c.get("HW_PROJECT")), pane)
	if len(brainers) == 0 {
		return gone
	}
	c.Env["HW_INVOKER_PANE"] = brainers[0]
	c.repointRunEnv(pane, brainers[0])
	return false
}

// LaneBrainers is the one proof a relaunch re-points an owner on (followBrainer, and the work ledger through it). gone:
// `hc get old` does not say live AND `hc ls --json` (live terminals only) answers, since hc that cannot answer is no
// evidence that a terminal is gone. brainers are the live label=brain terminals whose cwd is laneDir.
func LaneBrainers(hc func(args ...string) (string, bool), laneDir, old string) (brainers []string, gone bool) {
	field := func(args []string, key string) (any, bool) {
		out, ok := hc(args...)
		if !ok {
			return nil, false
		}
		doc, ok := decodeDoc(out)
		v, _ := jqPath(doc, key)
		return v, ok
	}
	if old != "" {
		if state, _ := field([]string{"get", old, "--json"}, "state"); state == "live" {
			return nil, false
		}
	}
	v, ok := field([]string{"ls", "--json", "--label", "label=brain"}, "terminals")
	list, isList := v.([]any)
	if !ok || !isList {
		return nil, false
	}
	want, _ := filepath.EvalSymlinks(laneDir)
	for _, e := range list {
		m, _ := e.(map[string]any)
		addr, _ := m["address"].(string)
		cwd, _ := m["cwd"].(string)
		if got, _ := filepath.EvalSymlinks(cwd); got != "" && got == want {
			brainers = append(brainers, addr)
		}
	}
	return brainers, true
}

// repointRunEnv rewrites the run's env file row for the closed brainer: channel-send's --report-state proof compares the
// file's HW_INVOKER_PANE with the resolved receiver and refused the re-pointed report ("t2, expected t7"). Best effort:
// without the file the proof refuses on its own, as before.
func (c *Ctx) repointRunEnv(old, addr string) {
	path := c.runDir() + "/env"
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	row := "HW_INVOKER_PANE='" + old + "'"
	if !strings.Contains(string(b), row+"\n") {
		return
	}
	tmp := path + ".repoint"
	if os.WriteFile(tmp, []byte(strings.Replace(string(b), row+"\n", "HW_INVOKER_PANE='"+addr+"'\n", 1)), 0o600) != nil {
		return
	}
	if os.Rename(tmp, path) != nil {
		os.Remove(tmp)
	}
}
