package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// slWorld is a brain with the status line names linked to the built hw-core, and a HOME of its own.
type slWorld struct {
	t           *testing.T
	root, brain string
	env         []string
}

func newSLWorld(t *testing.T) *slWorld {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &slWorld{t: t, root: root, brain: root + "/brain"}
	core := wrapCore(t)
	w.write("brain/core/dist/native/.keep", "")
	w.must(os.Symlink(core, w.brain+"/core/dist/native/hw-core"))
	w.write("brain/bin/.keep", "")
	for _, n := range []string{"statusline-usage-tee", "statusline-seg", "opencode-usage-tee"} {
		w.must(os.Symlink("../core/dist/native/hw-core", w.brain+"/bin/"+n))
	}
	w.env = []string{"HOME=" + root + "/hm", "PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + root + "/.claude-personal"}
	return w
}

func (w *slWorld) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *slWorld) write(rel, body string) string {
	w.t.Helper()
	p := filepath.Join(w.root, rel)
	w.must(os.MkdirAll(filepath.Dir(p), 0o755))
	w.must(os.WriteFile(p, []byte(body), 0o644))
	return p
}

func (w *slWorld) read(rel string) string {
	b, _ := os.ReadFile(filepath.Join(w.root, rel))
	return string(b)
}

func (w *slWorld) run(env []string, stdin, name string, args ...string) (string, string, int) {
	w.t.Helper()
	var out, errb bytes.Buffer
	c := exec.Command(w.brain+"/bin/"+name, args...)
	c.Env = append(append([]string{}, w.env...), env...)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(stdin), &out, &errb
	c.Run()
	return out.String(), errb.String(), c.ProcessState.ExitCode()
}

func (w *slWorld) want(label, got, want string) {
	w.t.Helper()
	if got != want {
		w.t.Errorf("%s: got %q, want %q", label, got, want)
	}
}

const slIn = `{"model":{"id":"m-1"},"workspace":{"current_dir":"/w"},"transcript_path":"/secret/t.jsonl","session_id":"s-123","rate_limits":{"five_hour":{"used_percentage":96.5}}}`

// The wrapped command's line is unchanged, and the cockpit's file holds five keys and nothing else of stdin.
func TestStatuslineTee(t *testing.T) {
	w := newSLWorld(t)
	out, _, rc := w.run(nil, slIn+"\n\n", "statusline-usage-tee", "--", "sh", "-c", "cat; exit 7")
	w.want("the command's stdin (trailing newlines cut, as $(cat) did)", out, slIn)
	if rc != 7 {
		t.Errorf("rc %d, want the command's 7", rc)
	}
	rec := w.read("hm/.cache/hw/claude-usage/personal.json")
	if !strings.HasPrefix(rec, `{"account":"personal","written_at":`) ||
		!strings.HasSuffix(rec, `,"rate_limits":{"five_hour":{"used_percentage":96.5}},"model":"m-1","cwd":"/w"}`+"\n") {
		t.Errorf("record = %q", rec)
	}
	w.run([]string{"CLAUDE_CONFIG_DIR=" + w.root + "/.claude"}, slIn, "statusline-usage-tee", "cat")
	if w.read("hm/.cache/hw/claude-usage/default.json") == "" {
		t.Error("~/.claude is not the account 'default'")
	}
	w.run([]string{"CLAUDE_CONFIG_DIR=" + w.root + "/.claude-other"}, `{"model":{"id":"x"}}`, "statusline-usage-tee", "cat")
	w.run([]string{"CLAUDE_CONFIG_DIR=" + w.root + "/.claude-a.b"}, slIn, "statusline-usage-tee", "cat")
	if got, _ := os.ReadDir(w.root + "/hm/.cache/hw/claude-usage"); len(got) != 2 {
		t.Errorf("no rate_limits and a bad account write nothing: %v", got)
	}
	// a tee that cannot write, and a stdin that is not JSON, leave the line and its status alone
	file := w.write("notadir", "")
	out, errs, rc := w.run([]string{"HW_USAGE_DIR=" + file + "/x"}, slIn, "statusline-usage-tee", "cat")
	w.want("unwritable", out+errs+fmt.Sprint(rc), slIn+"0")
	out, errs, rc = w.run(nil, "{broken", "statusline-usage-tee", "cat")
	w.want("broken input", out+errs+fmt.Sprint(rc), "{broken0")
	_, _, rc = w.run(nil, "", "statusline-usage-tee", "--", "no-such-command")
	if rc != 127 {
		t.Errorf("a missing command: rc %d", rc)
	}
	w.write("hm/.bun/bin/onlybun", "#!/bin/sh\necho from-bun\n")
	w.must(os.Chmod(w.root+"/hm/.bun/bin/onlybun", 0o755))
	out, _, _ = w.run(nil, "", "statusline-usage-tee", "onlybun")
	w.want("~/.bun/bin", out, "from-bun\n")
	_, errs, rc = w.run(nil, "", "statusline-usage-tee", "--")
	w.want("usage", errs+fmt.Sprint(rc), "usage: statusline-usage-tee -- <command...>\n64")

	// an identified brainer's terminal gets the model label (the rules of it: TestJSONUsageTeeLabelsOnlyCurrentClaudeBrainer)
	const sid = "a1111111-b222-c333-d444-e55555555555"
	w.write("stubs/hc", `#!/bin/sh
case "$1" in
  get) printf '{"address":"t9","pid":4242,"state":"live","cwd":"/w","labels":{"label":"brain"}}\n' ;;
  label) echo "$3" >> "$0.labels" ;;
esac
`)
	w.must(os.Chmod(w.root+"/stubs/hc", 0o755))
	exec.Command(w.root+"/stubs/hc", "warm-up").Run() // a fresh script's first exec can outlast the 1 s IPC timeout on macOS
	w.write(".claude-personal/sessions/4242.json", `{"sessionId":"`+sid+`","cwd":"/w"}`)
	w.run([]string{"PATH=" + w.root + "/stubs:" + os.Getenv("PATH"), "HC_TERMINAL_ID=t9"},
		`{"session_id":"`+sid+`","model":{"id":"claude-opus-5-5"}}`, "statusline-usage-tee", "cat")
	w.want("model label", w.read("stubs/hc.labels"), "hw_claude_brainer_model=claude-opus-5-5\n")
}

// A long transcript is handed over as a copy of its tail, copied again only when it grew 256 KB, and old tails rotate out.
func TestStatuslineTail(t *testing.T) {
	w := newSLWorld(t)
	line := func(n int) string { return fmt.Sprintf(`{"n":%d,"pad":"%0200d"}`+"\n", n, 0) }
	var body strings.Builder
	for i := range 10000 {
		body.WriteString(line(i))
	}
	tp := w.write("t.jsonl", body.String())
	in := `{"transcript_path":"` + tp + `"}`
	env := []string{"HW_STATUSLINE_TAIL_MB=1", "HW_STATUSLINE_TAIL_DIR=" + w.root + "/tail"}
	grow := func(n int) {
		for i := range n {
			body.WriteString(line(i))
		}
		w.write("t.jsonl", body.String())
	}
	old := w.write("tail/dead.jsonl", "x")
	young := w.write("tail/young.jsonl", "x")
	w.must(os.Chtimes(old, time.Now().Add(-72*time.Hour), time.Now().Add(-72*time.Hour)))
	out, _, _ := w.run(env, in, "statusline-usage-tee", "cat")
	cut := strings.TrimSuffix(strings.TrimPrefix(out, `{"transcript_path":"`), `"}`)
	if !strings.HasPrefix(cut, w.root+"/tail/") {
		t.Fatalf("the command did not get the tail: %q", out)
	}
	tail, _ := os.ReadFile(cut)
	if len(tail) > 1<<20 || !strings.HasPrefix(string(tail), `{"n":`) || !strings.HasSuffix(body.String(), string(tail)) {
		t.Errorf("the tail is not the last MB from a line boundary: %d bytes, %.20q", len(tail), tail)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("a tail untouched for 3 days stayed")
	}
	if _, err := os.Stat(young); err != nil {
		t.Error("a fresh tail was removed")
	}
	copyAfter := func(lines int) bool { // did a refresh after <lines> more lines rewrite the tail?
		w.must(os.WriteFile(cut, []byte("kept"), 0o644))
		past := time.Now().Add(-time.Hour)
		w.must(os.Chtimes(cut, past, past))
		grow(lines)
		w.run(env, in, "statusline-usage-tee", "cat")
		return w.read(strings.TrimPrefix(cut, w.root+"/")) != "kept"
	}
	if copyAfter(100) {
		t.Error("a growth under 256 KB was copied again")
	}
	if !copyAfter(2000) {
		t.Error("a growth past 256 KB was not copied again")
	}
	shrunk := body.String()[:body.Len()-100*len(line(0))]
	body.Reset()
	body.WriteString(shrunk)
	if !copyAfter(0) {
		t.Error("the tail was kept after the transcript shrank")
	}
	w.must(os.Remove(strings.TrimSuffix(cut, ".jsonl") + ".size"))
	w.must(os.WriteFile(cut, []byte("kept"), 0o644))
	w.must(os.Chtimes(cut, time.Now().Add(time.Hour), time.Now().Add(time.Hour)))
	w.run(env, in, "statusline-usage-tee", "cat")
	w.want("a tail newer than its transcript, with no .size", w.read(strings.TrimPrefix(cut, w.root+"/")), "kept")
	out, _, _ = w.run(append(env, "HW_STATUSLINE_TAIL_MB=0"), in, "statusline-usage-tee", "cat")
	w.want("0 turns it off", out, in)
}

// Killed between the copy and the rename, the tee leaves no temporary file.
func TestStatuslineTailKilled(t *testing.T) {
	if src := os.Getenv("HW_TAIL_CHILD"); src != "" {
		tailHeld = func() { os.WriteFile(src+".held", nil, 0o644); time.Sleep(time.Minute) }
		statuslineTail(src)
		return
	}
	dir := t.TempDir()
	src := dir + "/t.jsonl"
	os.WriteFile(src, bytes.Repeat([]byte("{}\n"), 500000), 0o644)
	c := exec.Command(os.Args[0], "-test.run=^TestStatuslineTailKilled$")
	c.Env = append(os.Environ(), "HW_TAIL_CHILD="+src, "HW_STATUSLINE_TAIL_MB=1", "HW_STATUSLINE_TAIL_DIR="+dir+"/tail")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(src + ".held"); err == nil {
			break
		}
		if time.Now().After(end) {
			c.Process.Kill()
			t.Fatal("the copy never started")
		}
	}
	c.Process.Signal(syscall.SIGTERM)
	c.Wait()
	if left, _ := os.ReadDir(dir + "/tail"); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestStatuslineSegCtx(t *testing.T) {
	w := newSLWorld(t)
	in := func(p int) string {
		return fmt.Sprintf(`{"context_window":{"context_window_size":1000000,"used_percentage":%d,"current_usage":{"input_tokens":1,"cache_read_input_tokens":%d}}}`, p, p*10000-1)
	}
	for p, color := range map[int]string{17: "138;143;152", 59: "138;143;152", 60: "224;138;60", 84: "224;138;60", 85: "235;87;87"} {
		if out, _, _ := w.run(nil, in(p), "statusline-seg", "ctx"); !strings.HasPrefix(out, "\x1b[38;2;"+color+"m") {
			t.Errorf("%d%%: %q", p, out)
		}
	}
	out, _, _ := w.run(nil, in(17), "statusline-seg", "ctx")
	w.want("17%", out, "\x1b[38;2;138;143;152m▓▓░░░░░░░░ 170k/1M\x1b[0m")
	w.write(".claude-personal/settings.json", `{"autoCompactWindow":400000}`)
	out, _, _ = w.run(nil, in(28), "statusline-seg", "ctx")
	w.want("a configured window", out, "\x1b[38;2;224;138;60m▓▓▓▓▓▓▓░░░ 280k/400k\x1b[0m")
	for _, bad := range []string{"", "{broken", `{}`} {
		out, errs, rc := w.run(nil, bad, "statusline-seg", "ctx")
		w.want("absent segment "+bad, out+errs+fmt.Sprint(rc), "0")
	}
	over := `{"context_window":{"context_window_size":200000,"used_percentage":140}}`
	w.write(".claude-personal/settings.json", `{}`)
	out, errs, rc := w.run(nil, over, "statusline-seg", "ctx")
	w.want("the bar stops at 100%", out+errs+fmt.Sprint(rc), "\x1b[38;2;235;87;87m▓▓▓▓▓▓▓▓▓▓ 280k/200k\x1b[0m0")
	_, errs, rc = w.run(nil, "", "statusline-seg", "nope")
	w.want("usage", errs+fmt.Sprint(rc), "usage: statusline-seg ctx|diff\n64")
}

// The diff segment counts the branch's own commits against the recorded base, else the lane's, else main.
func TestStatuslineSegDiff(t *testing.T) {
	w := newSLWorld(t)
	repo := w.root + "/hm/lane"
	w.must(os.MkdirAll(repo, 0o755))
	git := func(args ...string) {
		t.Helper()
		gitT(t, repo, args...)
	}
	add := func(file, body, msg string) {
		w.write("hm/lane/"+file, body)
		git("add", file)
		git("commit", "-qm", msg)
	}
	seg := func() string {
		out, _, _ := w.run(nil, `{"workspace":{"current_dir":"`+repo+`"}}`, "statusline-seg", "diff")
		return out
	}
	counts := func(ins string) string {
		return "\x1b[38;2;93;97;104m · \x1b[38;2;76;183;130m+" + ins + "\x1b[0m \x1b[38;2;235;87;87m-0\x1b[0m"
	}
	git("init", "-q", "-b", "main")
	add("f", "a\n", "old-main")
	w.write("hm/lane/f", "a\ndirty\n")
	w.want("main shows nothing", seg(), "")
	git("checkout", "-qf", "-b", "dev")
	add("big", strings.Repeat("x\n", 50), "develop")
	git("update-ref", "refs/remotes/origin/develop", "HEAD")
	git("checkout", "-qb", "task/y")
	add("f", "a\none\n", "mine")
	w.write("hm/lane/f", "a\none\nuncommitted\n")
	w.want("against main, commits only", seg(), counts("51"))
	w.write("brain/projects.json", `{"lanes":{"demo":{"checkout":"~/lane","base":"develop","base_ref_prefix":"origin/"}}}`)
	w.want("against the lane's base", seg(), counts("1"))
	git("config", "branch.task/y.hw-base", "main")
	w.want("the recorded base wins", seg(), counts("51"))
	git("config", "--unset", "branch.task/y.hw-base")
	out, _, _ := w.run(nil, `{"cwd":"`+repo+`"}`, "statusline-seg", "diff")
	w.want("cwd alone", out, counts("1"))
	add("big", "x\n", "cut")
	w.want("deleted lines", seg(), strings.Replace(counts("1"), "-0", "-49", 1))
	git("update-ref", "-d", "refs/remotes/origin/develop")
	w.want("a base that does not resolve", seg(), "")
}

func TestOpencodeUsageTee(t *testing.T) {
	w := newSLWorld(t)
	status, body, auths := 200, `{"usage":{"rolling":{"percent":12.5,"resetsAt":"2026-12-14T10:00:00.5Z"},"weekly":{"percent":3},"monthly":{"percent":"x"}}}`, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Get("Authorization")+" "+r.UserAgent())
		if r.URL.Path == "/moved" {
			t.Error("a redirect was followed")
		}
		if status == 302 {
			rw.Header().Set("Location", "/moved")
		}
		rw.WriteHeader(status)
		fmt.Fprint(rw, body)
	}))
	defer srv.Close()
	env := []string{"HW_OPENCODE_USAGE_URL=" + srv.URL, "HW_USAGE_DIR=" + w.root + "/usage"}
	run := func() {
		out, errs, rc := w.run(env, "", "opencode-usage-tee")
		w.want("silent", out+errs+fmt.Sprint(rc), "0")
	}
	run() // no auth.json
	w.write("hm/.pi/agent/auth.json", `{"opencode-go":{"key":"k1"}}`)
	for _, c := range []struct {
		status int
		body   string
	}{{500, body}, {200, body + "junk"}, {302, ""}, {200, "<html>"}, {200, `{"usage":{}}`}} {
		keep := body
		status, body = c.status, c.body
		run()
		status, body = 200, keep
	}
	if w.read("usage/opencode.json") != "" {
		t.Fatal("a refusal or a wrong shape wrote a file")
	}
	run()
	got := w.read("usage/opencode.json")
	if !strings.HasPrefix(got, `{"account": "opencode", "written_at": `) || !strings.HasSuffix(got,
		`, "rate_limits": {"five_hour": {"used_percentage": 12.5, "resets_at": 1797242400}, "seven_day": {"used_percentage": 3}}}`+"\n") {
		t.Errorf("file = %q", got)
	}
	w.want("the key goes in the header", auths[len(auths)-1], "Bearer k1 hw-cockpit")
}

// The look (lib/statusline/ccstatusline.json) draws context and git counts with statusline-seg, not with stock widgets.
func TestStatuslineLookWidgets(t *testing.T) {
	if _, err := os.Lstat(wrapRepo() + "/bin/statusline-seg"); os.IsNotExist(err) {
		t.Skip("the export carries neither the look nor its segments")
	}
	data, err := os.ReadFile(wrapRepo() + "/lib/statusline/ccstatusline.json")
	if err != nil {
		t.Fatal(err)
	}
	var look struct {
		Lines [][]struct {
			Type, CommandPath string
			PreserveColors    bool
		}
	}
	if err := json.Unmarshal(data, &look); err != nil {
		t.Fatal(err)
	}
	w := newSLWorld(t)
	var commands []string
	for _, line := range look.Lines {
		for _, widget := range line {
			switch widget.Type {
			case "context-percentage", "context-length", "git-insertions", "git-deletions":
				t.Errorf("a stock widget: %s", widget.Type)
			}
			if !strings.Contains(widget.CommandPath, "statusline-") {
				continue
			}
			commands = append(commands, widget.CommandPath)
			if widget.Type != "custom-command" || !widget.PreserveColors {
				t.Errorf("%s: not a custom-command with preserveColors", widget.CommandPath)
			}
			c := exec.Command("sh", "-c", widget.CommandPath)
			c.Env = append(append([]string{}, w.env...), "HW_ROOT="+w.brain)
			if out, err := c.CombinedOutput(); err != nil {
				t.Errorf("%s: %v %s", widget.CommandPath, err, out)
			}
		}
	}
	w.want("the look's segments", strings.Join(commands, "\n"), `"$HW_ROOT/bin/statusline-seg" ctx`+"\n"+`"$HW_ROOT/bin/statusline-seg" diff`)
}
