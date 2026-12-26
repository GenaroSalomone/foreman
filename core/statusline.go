package main

// The status line tools of bin/: statusline-usage-tee, statusline-seg and opencode-usage-tee. The first two
// run on every turn of every open session: a missing or broken input prints what it can and never an error on the line.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hwcore/internal/jsonval"
	lanetab "hwcore/internal/lanes"
	"hwcore/internal/proc"
)

var (
	accountName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	digits      = regexp.MustCompile(`^[0-9]+$`)
	insertions  = regexp.MustCompile(`([0-9]+) insertion`)
	deletions   = regexp.MustCompile(`([0-9]+) deletion`)
	// tailHeld runs between the copy of a tail and its rename: a test stops the process there.
	tailHeld = func() {}
)

func firstDoc(data []byte) (*jsonval.Jval, error) {
	vals, err := jsonval.ParseStream(data)
	if err != nil || len(vals) == 0 {
		return jsonval.Jnull, err
	}
	return vals[0], nil
}

// usageDir is where the cockpit reads each account's usage.
func usageDir() string {
	return orDefaultStr(os.Getenv("HW_USAGE_DIR"), os.Getenv("HOME")+"/.cache/hw/claude-usage")
}

// usageTee keeps the account's rate limits, then runs the real status line command on the same stdin.
func usageTee(args []string) int {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: statusline-usage-tee -- <command...>")
		return 64
	}
	in, _ := io.ReadAll(os.Stdin)
	in = bytes.TrimRight(bytes.ReplaceAll(in, []byte{0}, nil), "\n")
	cfg := orDefaultStr(os.Getenv("CLAUDE_CONFIG_DIR"), os.Getenv("HOME")+"/.claude")
	base := cfg[strings.LastIndexByte(cfg, '/')+1:]
	account := strings.TrimPrefix(base, ".claude-")
	if base == ".claude" {
		account = "default"
	}
	if doc, err := firstDoc(in); err == nil {
		labelClaudeBrainerModel(doc, os.Getenv)
		var out bytes.Buffer
		jsonUsageTee(doc, account, &out, time.Now())
		record, transcript, _ := strings.Cut(strings.TrimRight(out.String(), "\n"), "\n")
		if record != "" && accountName.MatchString(account) {
			writeFileAtomic(usageDir()+"/"+account+".json", []byte(record+"\n"))
		}
		if tail := statuslineTail(transcript); tail != "" {
			for i := range doc.Obj { // a transcript_path was read from it, so it is an object
				if doc.Obj[i].K == "transcript_path" {
					doc.Obj[i].V = jsonval.Jstr(tail)
				}
			}
			in = []byte(doc.ToJSON())
		}
	}
	// a session started outside a login shell may lack bun's own bin dir on PATH
	if _, err := exec.LookPath(args[0]); err != nil {
		os.Setenv("PATH", os.Getenv("PATH")+":"+os.Getenv("HOME")+"/.bun/bin")
	}
	c := exec.Command(args[0], args[1:]...)
	c.Stdin, c.Stdout, c.Stderr = bytes.NewReader(in), os.Stdout, os.Stderr
	err := c.Run()
	if c.ProcessState != nil {
		return proc.DoneExit(err)
	}
	fmt.Fprintf(os.Stderr, "statusline-usage-tee: %v\n", err)
	if errors.Is(err, os.ErrPermission) {
		return 126
	}
	return 127
}

// statuslineTail is the copy of a long transcript's last HW_STATUSLINE_TAIL_MB (default 8, 0 is off) the status line
// reads instead of the whole file (473 MB cost 2.8 GB RSS per refresh), or "" for the transcript itself. A tail is kept
// while it is newer than the transcript or the transcript grew under 256 KB since the cut.
func statuslineTail(path string) string {
	mb := int64(8)
	if v := os.Getenv("HW_STATUSLINE_TAIL_MB"); digits.MatchString(v) {
		mb, _ = strconv.ParseInt(v, 10, 64)
	}
	st, err := os.Stat(path)
	if mb <= 0 || err != nil || !st.Mode().IsRegular() || st.Size() <= mb<<20 {
		return ""
	}
	dir := orDefaultStr(os.Getenv("HW_STATUSLINE_TAIL_DIR"), os.Getenv("HOME")+"/.cache/hw/statusline-tail")
	key := fmt.Sprintf("%x", sha1.Sum([]byte(path)))[:16]
	tail, sizeFile := dir+"/"+key+".jsonl", dir+"/"+key+".size"
	if have, err := os.Stat(tail); err == nil && have.Mode().IsRegular() {
		b, _ := os.ReadFile(sizeFile)
		last, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		if have.ModTime().After(st.ModTime()) || err == nil && st.Size() >= last && st.Size()-last < 256<<10 {
			return tail
		}
	}
	// the status line kills the previous invocation on every refresh: the half-made copy goes with it
	tmp := fmt.Sprintf("%s/.%s.%d", dir, key, os.Getpid())
	stop, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		select {
		case <-stop:
			os.Remove(tmp)
			os.Exit(1)
		case <-done:
		}
	}()
	defer func() {
		signal.Stop(stop)
		close(done)
		os.Remove(tmp)
	}()
	if os.MkdirAll(dir, 0o777) != nil || cutTail(path, tmp, mb<<20) != nil {
		return ""
	}
	tailHeld()
	if os.Rename(tmp, tail) != nil {
		return ""
	}
	os.WriteFile(sizeFile, []byte(strconv.FormatInt(st.Size(), 10)), 0o666)
	// a tail nobody refreshed for 2 days belongs to a session that ended
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if i, err := e.Info(); err == nil && i.Mode().IsRegular() && time.Since(i.ModTime()) > 48*time.Hour {
			os.Remove(dir + "/" + e.Name())
		}
	}
	return tail
}

// cutTail writes the last n bytes of src to dst from the first line boundary on.
func cutTail(src, dst string, n int64) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(-n, io.SeekEnd); err != nil {
		return err
	}
	r := bufio.NewReader(f)
	if _, err := r.ReadString('\n'); err != nil && err != io.EOF {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return errors.Join(err, out.Close())
}

// sgr is the 24-bit foreground escape of a theme color.
func sgr(rgb int) string { return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", rgb>>16, rgb>>8&255, rgb&255) }

// statusSeg draws the two segments ccstatusline 2.2.27 cannot: `ctx`, the bar of the context window colored by use, and
// `diff`, the branch's own commits against its base. A segment that cannot be drawn is absent.
func statusSeg(args []string, bin string) int {
	in, _ := io.ReadAll(os.Stdin)
	kind := ""
	if len(args) > 0 {
		kind = args[0]
	}
	if kind != "ctx" && kind != "diff" {
		fmt.Fprintln(os.Stderr, "usage: statusline-seg ctx|diff")
		return 64
	}
	doc, err := firstDoc(in)
	if err != nil {
		return 0
	}
	if kind == "ctx" {
		segCtx(doc)
	} else {
		segDiff(doc, bin)
	}
	return 0
}

func segCtx(doc *jsonval.Jval) {
	var out bytes.Buffer
	var pct, tok, size int64
	jsonCtx(doc, &out, os.Getenv)
	if _, err := fmt.Sscan(out.String(), &pct, &tok, &size); err != nil {
		return
	}
	pct = min(pct, 100)
	color := 0x8a8f98 // muted; amber from 60%, red from 85%
	if pct >= 85 {
		color = 0xeb5757
	} else if pct >= 60 {
		color = 0xe08a3c
	}
	full := int(max((pct*10+50)/100, 0))
	human := func(n int64) string {
		switch {
		case n >= 1000000 && n%1000000 == 0:
			return fmt.Sprintf("%dM", n/1000000)
		case n >= 1000:
			return fmt.Sprintf("%dk", (n+500)/1000)
		}
		return strconv.FormatInt(n, 10)
	}
	fmt.Printf("%s%s%s %s/%s\x1b[0m", sgr(color), strings.Repeat("▓", full), strings.Repeat("░", 10-full), human(tok), human(size))
}

func segDiff(doc *jsonval.Jval, bin string) {
	dir := ""
	for _, p := range []string{".workspace.current_dir", ".cwd"} {
		if v := walk(doc, p); v != nil && v.Kind != jsonval.VNull {
			dir = strings.TrimRight(v.Raw(), "\n")
			break
		}
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return
	}
	git := func(args ...string) (string, bool) {
		s, ok := gitOut(dir, args...)
		return strings.TrimRight(s, "\n"), ok
	}
	head, _ := git("rev-parse", "--abbrev-ref", "HEAD", "--path-format=absolute", "--git-common-dir")
	branch, common, _ := strings.Cut(head, "\n")
	if common == "" {
		return
	}
	// the base this branch was cut from: the one `hw --base` recorded on the branch, else its lane's, else main
	base := ""
	if branch != "HEAD" {
		base, _ = git("config", "--get", "branch."+branch+".hw-base")
	}
	if base == "" {
		base = orDefaultStr(laneBase(bin, strings.TrimSuffix(common, "/.git")), "main")
	}
	stat, ok := git("diff", "--shortstat", base+"...HEAD")
	if !ok { // a base that does not resolve: no number beats a wrong one
		return
	}
	count := func(re *regexp.Regexp) string {
		if m := re.FindStringSubmatch(stat); m != nil {
			return m[1]
		}
		return "0"
	}
	if ins, del := count(insertions), count(deletions); ins != "0" || del != "0" {
		fmt.Printf("%s · %s+%s\x1b[0m %s-%s\x1b[0m", sgr(0x5d6168), sgr(0x4cb782), ins, sgr(0xeb5757), del)
	}
}

// laneBase is base_ref_prefix+base of the lane whose checkout is root, or "".
func laneBase(bin, root string) string {
	data, err := os.ReadFile(bin + "/../projects.json")
	if err != nil {
		return ""
	}
	doc, err := firstDoc(data)
	lanes := walk(doc, ".lanes")
	if err != nil || lanes == nil || lanes.Kind != jsonval.VObj {
		return ""
	}
	for _, m := range lanes.Obj {
		str := func(k string) string { return lanetab.OrDefault(lanetab.Field(m.V, k), "") }
		co := lanetab.ExpandHome(str("checkout"), os.Getenv("HOME"))
		if strings.ReplaceAll(co, "{brain}", filepath.Dir(bin)) != root {
			continue
		}
		if b := str("base"); b != "" {
			return str("base_ref_prefix") + b
		}
		break
	}
	return ""
}

// opencodeTee writes the OpenCode Go plan's usage in the shape the cockpit reads for the Claude accounts. No key, a
// refusal, a timeout or a body that is not the measured shape write nothing: a dead file dims, it never lies.
func opencodeTee() {
	data, err := os.ReadFile(orDefaultStr(os.Getenv("PI_CODING_AGENT_DIR"), os.Getenv("HOME")+"/.pi/agent") + "/auth.json")
	var auth struct {
		Go struct{ Key string } `json:"opencode-go"`
	}
	if err != nil || json.Unmarshal(data, &auth) != nil || auth.Go.Key == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	url := orDefaultStr(os.Getenv("HW_OPENCODE_USAGE_URL"), piUsageURL)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+auth.Go.Key)
	req.Header.Set("User-Agent", "hw-cockpit")
	// no redirect is followed: the key goes to this address only
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return
	}
	var body struct{ Usage map[string]any }
	raw, err := io.ReadAll(res.Body) // whole: a decoder would accept junk after the JSON
	if err != nil || json.Unmarshal(raw, &body) != nil {
		return
	}
	var limits []string
	for _, w := range [][2]string{{"five_hour", "rolling"}, {"seven_day", "weekly"}, {"thirty_day", "monthly"}} {
		win, _ := body.Usage[w[1]].(map[string]any)
		pct, ok := win["percent"].(float64)
		if !ok {
			continue
		}
		s := fmt.Sprintf(`"%s": {"used_percentage": %s`, w[0], strconv.FormatFloat(pct, 'f', -1, 64))
		at, _ := win["resetsAt"].(string)
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			s += fmt.Sprintf(`, "resets_at": %d`, t.Unix())
		}
		limits = append(limits, s+"}")
	}
	if len(limits) == 0 {
		return
	}
	writeFileAtomic(usageDir()+"/opencode.json", fmt.Appendf(nil, `{"account": "opencode", "written_at": %d, "rate_limits": {%s}}`+"\n",
		time.Now().Unix(), strings.Join(limits, ", ")))
}
