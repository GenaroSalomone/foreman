package main

// The facts a watcher prints instead of a possibility: each reads what the message used to tell the reader to go and check, and where
// it cannot be read it says what failed.

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"hwcore/internal/engramhealth"
)

// claudeTranscript is the transcript of a session id in the first of the account dirs that holds it.
func claudeTranscript(dirs []string, sid string) (string, bool) {
	for _, d := range dirs {
		if d == "" {
			continue
		}
		// the leaf is a literal, so it is a stat (case-insensitive on APFS, as bash's `[ -f ]` is), not a listing
		projs, _ := filepath.Glob(brEscapeGlob(d) + "/projects/*")
		sort.Strings(projs)
		for _, p := range projs {
			if f := p + "/" + sid + ".jsonl"; brFileExists(f) {
				return f, true
			}
		}
	}
	return "", false
}

// transcriptTail is how much of a transcript's end is read for its last tool call.
const transcriptTail = 2 << 20

// lastToolCall says what the run's last claude tool call is and whether it has returned, or why that could not be read.
func lastToolCall(rundir, home, cfg string) string {
	sid := lastLine(receiptValues(rundir, "session_id"))
	if !reUUID.MatchString(sid) {
		return "last tool call not read: the run receipt holds no claude session id"
	}
	path, ok := claudeTranscript(claudeAccountDirs(home, cfg), sid)
	if !ok {
		return "last tool call not read: no transcript for session " + sid
	}
	f, err := os.Open(path)
	if err != nil {
		return "last tool call not read: " + err.Error()
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > transcriptTail {
		f.Seek(-transcriptTail, io.SeekEnd) // the first line is then partial, and does not parse
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return "last tool call not read: " + err.Error()
	}
	var name, id, what, started, ended string
	for _, line := range strings.Split(string(b), "\n") {
		var row struct {
			Timestamp string
			Message   struct{ Content json.RawMessage }
		}
		var blocks []struct {
			Type, Name, ID string
			ToolUseID      string `json:"tool_use_id"`
			Input          struct {
				Description string
				FilePath    string `json:"file_path"`
			}
		}
		if json.Unmarshal([]byte(line), &row) != nil || json.Unmarshal(row.Message.Content, &blocks) != nil {
			continue
		}
		for _, bl := range blocks {
			switch {
			case bl.Type == "tool_use":
				name, id, started, ended = bl.Name, bl.ID, row.Timestamp, ""
				what = bl.Input.Description // never the command: it may carry a value that must not be repeated
				if what == "" && bl.Input.FilePath != "" {
					what = filepath.Base(bl.Input.FilePath)
				}
			case bl.Type == "tool_result" && bl.ToolUseID == id:
				ended = row.Timestamp
			}
		}
	}
	if name == "" {
		return "no tool call in the last " + strconv.Itoa(transcriptTail>>20) + " MiB of its transcript"
	}
	out := "last tool call: " + name
	if what != "" {
		if len(what) > 80 {
			what = what[:80] + "…"
		}
		out += " \"" + what + "\""
	}
	out += " called at " + clockOf(started)
	if ended == "" {
		return out + ", NOT returned (still in it)"
	}
	return out + ", returned at " + clockOf(ended) + " (no tool call since)"
}

// clockOf is a transcript's RFC 3339 stamp as local HH:MM; the stamp itself when it is not one.
func clockOf(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return stamp
	}
	return t.Local().Format("15:04")
}

// engramTopicFact says whether engram holds an observation with exactly this topic_key, across every project label.
func engramTopicFact(getenv func(string) string, topic string) string {
	base := getenv("HW_ENGRAM_URL")
	if base == "" {
		base = "http://127.0.0.1:" + orStr(getenv("ENGRAM_PORT"), "7437")
	}
	r := engramhealth.Get(base+"/search?q="+url.QueryEscape(topic)+"&limit=100&all_projects=true", 2*time.Second)
	var rows []struct {
		ID       int    `json:"id"`
		TopicKey string `json:"topic_key"`
	}
	if !r.OK || json.Unmarshal([]byte(r.Body), &rows) != nil {
		return "engram did not answer a search for " + topic
	}
	for _, row := range rows {
		if row.TopicKey == topic {
			return "engram holds " + topic + " (#" + strconv.Itoa(row.ID) + ")"
		}
	}
	return "engram holds no " + topic
}
