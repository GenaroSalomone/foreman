package invokers

// Proof from a pi executor's own session file. Two facts measured from real sessions under
// ~/.pi/agent/sessions/:
//
//   - the receipt's `session_id` for a pi pane is the session FILE's path, so that path is what is read;
//   - a skill runs as a READ of its SKILL.md: pi has no Skill tool and no `/skill:` message.
//
// A `subagent` call (or the older `Agent`) names the agent it launches. Nothing counts until the call's own
// `toolResult` arrives without `isError`: an unknown agent fails exactly that way, and the call alone would read as
// a run that never happened.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// piSessionsRoot is where pi keeps its sessions: <agent dir>/sessions. The agent dir is $PI_CODING_AGENT_DIR when
// set, else <HOME>/.pi/agent, and it expands a leading `~` and resolves a relative value against the cwd — the same
// resolution hw uses to launch pi.
func (c *Ctx) piSessionsRoot() string {
	home := c.get("HOME")
	d := c.get("PI_CODING_AGENT_DIR")
	switch {
	case d == "":
		if home == "" {
			return ""
		}
		d = filepath.Join(home, ".pi", "agent")
	case d == "~" && home != "":
		d = home
	case strings.HasPrefix(d, "~/") && home != "":
		d = filepath.Join(home, d[2:])
	}
	root := filepath.Join(d, "sessions")
	if !filepath.IsAbs(root) && c.Cwd != "" {
		root = filepath.Join(c.Cwd, root)
	}
	return root
}

// piTranscriptFiles is the pi session file the receipt names, and its own subagents' sessions. The receipt records
// a path: it is accepted only as an absolute `.jsonl` regular file under pi's sessions root. Read-only.
func (c *Ctx) piTranscriptFiles(sid string) []string {
	if !filepath.IsAbs(sid) || !strings.HasSuffix(sid, ".jsonl") || !isRegular(sid) {
		return nil
	}
	root := c.piSessionsRoot()
	if root == "" {
		return nil
	}
	if rel, err := filepath.Rel(root, sid); err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	if wd := c.get("HW_WORKDIR"); wd != "" {
		if cwd := piSessionCwd(sid); cwd == "" || !sameDir(cwd, wd) {
			return nil
		}
	}
	files := []string{sid}
	dir := strings.TrimSuffix(sid, ".jsonl")
	var kids []string
	children, _ := os.ReadDir(dir)
	for _, child := range children {
		if !child.IsDir() {
			continue
		}
		runs, err := os.ReadDir(filepath.Join(dir, child.Name()))
		if err != nil {
			continue
		}
		for _, run := range runs {
			if !run.IsDir() || !strings.HasPrefix(run.Name(), "run-") {
				continue
			}
			p := filepath.Join(dir, child.Name(), run.Name(), "session.jsonl")
			if isRegular(p) {
				kids = append(kids, p)
			}
		}
	}
	sort.Strings(kids)
	return append(files, kids...)
}

// piSessionCwd is the launch cwd, recorded by Pi in the session's first line, not the invoker's cwd.
func piSessionCwd(sid string) string {
	fh, err := os.Open(sid)
	if err != nil {
		return ""
	}
	defer fh.Close()
	var head struct {
		Type string `json:"type"`
		Cwd  string `json:"cwd"`
	}
	line, _ := bufio.NewReaderSize(fh, 1<<16).ReadBytes('\n')
	if json.Unmarshal(line, &head) != nil || head.Type != "session" || !filepath.IsAbs(head.Cwd) {
		return ""
	}
	return head.Cwd
}

func sameDir(a, b string) bool {
	canon := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return canon(a) == canon(b)
}

// piSkillName is the skill a read path runs, only under the layouts measured: `<plugins>/<plugin>/skills/<name>/SKILL.md`
// proves `<plugin>:<name>` and `<name>`, and `.claude/skills/<name>/SKILL.md` (a project or user skill) proves the bare
// name. Any other file named SKILL.md runs no skill, and a mention in text is prose.
func piSkillName(path string) (full, bare string) {
	var parts []string
	for _, p := range strings.Split(path, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) < 4 || parts[len(parts)-1] != "SKILL.md" || parts[len(parts)-3] != "skills" {
		return "", ""
	}
	bare = parts[len(parts)-2]
	if parts[len(parts)-4] == ".claude" {
		return "", bare
	}
	if len(parts) >= 5 && parts[len(parts)-5] == "plugins" {
		return parts[len(parts)-4] + ":" + bare, bare
	}
	return "", ""
}

// piChild is one child of a pi-subagents call; it ran when it carries both an agent and a task.
type piChild struct {
	Agent string `json:"agent"`
	Task  string `json:"task"`
}

// piExtractor reads a pi jsonl line. A toolCall proves nothing until the toolResult with its own id arrives: an
// `isError` result, or none at all, means nothing ran. Only an ASSISTANT call counts — a toolCall quoted in a user
// message or in a result is text about a call, not one.
type piCall struct {
	names []string
	args  string
	async bool
	tool  string
	chain []int // 0.91: number of parallel children per step (zero for a single child)
}

type piExtractor struct {
	pending   map[string]piCall
	async     map[string]piAsyncRound // workflow id -> unresolved round
	asyncRoot string
}

// piJudgeRuns is how many Judgment Day judges one call's names launch.
func piJudgeRuns(names []string) int {
	n := 0
	for _, x := range names {
		if isJudgeName(x) {
			n++
		}
	}
	return n
}

func (e *piExtractor) flush(p *TranscriptProof) {
	p.JudgeRounds = slices.DeleteFunc(p.JudgeRounds, func(r JudgeRound) bool { return r.Runs == 0 })
	clear(e.pending)
	clear(e.async)
}

func piProveCall(p *TranscriptProof, call piCall) {
	for _, n := range call.names {
		p.Names[n] = true
	}
	p.Groups = append(p.Groups, call.names)
}

func (e *piExtractor) line(raw []byte, p *TranscriptProof) {
	var line struct {
		Type    string `json:"type"`
		Message struct {
			Role       string          `json:"role"`
			ToolCallID string          `json:"toolCallId"`
			IsError    bool            `json:"isError"`
			Details    json.RawMessage `json:"details"`
			Content    []struct {
				Type      string          `json:"type"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Text      string          `json:"text"`
				Arguments json.RawMessage `json:"arguments"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &line) != nil {
		return
	}
	if line.Type == "custom_message" && len(e.async) != 0 {
		e.piAsyncNotice(raw, p)
	}
	if line.Type != "message" {
		return
	}
	switch line.Message.Role {
	case "toolResult":
		id := line.Message.ToolCallID
		call, ok := e.pending[id]
		delete(e.pending, id)
		if !ok || line.Message.IsError {
			return
		}
		if call.async {
			e.piAsyncLaunch(p, id, line.Message.Details, call)
			return
		}
		if len(call.chain) > 0 {
			piProveChain(p, call, line.Message.Details)
			return
		}
		if call.tool == "subagent_workflow" && !piReviewChildRan(line.Message.Details) {
			return
		}
		piProveCall(p, call)
		if runs := piJudgeRuns(call.names); runs > 0 {
			var text []string
			for _, b := range line.Message.Content {
				if b.Type == "text" {
					text = append(text, b.Text)
				}
			}
			p.JudgeRounds = append(p.JudgeRounds, JudgeRound{Runs: runs, Text: strings.Join(text, "\n"), Prompt: call.args})
		}
	case "assistant":
		for _, b := range line.Message.Content {
			if b.Type != "toolCall" || b.ID == "" {
				continue
			}
			call := piCall{args: string(b.Arguments), tool: b.Name}
			if b.Name == "subagent" {
				call.names, call.async, call.chain = piSubagentCall(b.Arguments)
			} else {
				call.names = piCallNames(b.Name, b.Arguments)
			}
			if len(call.names) > 0 || len(call.chain) > 0 {
				if e.pending == nil {
					e.pending = map[string]piCall{}
				}
				e.pending[b.ID] = call
			}
		}
	}
}

// piCallNames identifies candidates for tools other than subagent.
func piCallNames(name string, args json.RawMessage) []string {
	switch name {
	case "read":
		var a struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(args, &a) != nil {
			return nil
		}
		full, bare := piSkillName(a.Path)
		var names []string
		if bare != "" {
			names = append(names, bare)
		}
		if full != "" {
			names = append(names, full)
		}
		return names
	case "subagent_workflow":
		var a struct {
			Name     string  `json:"name"`
			Script   *string `json:"script"`
			File     *string `json:"file"`
			Validate bool    `json:"validate"`
			Async    bool    `json:"async"`
		}
		if json.Unmarshal(args, &a) == nil && strings.TrimSpace(a.Name) == "review" && a.Script == nil && a.File == nil && !a.Validate && !a.Async {
			return []string{"reviewer"} // candidate only; the result must contain the completed reviewer
		}
	case "Agent", "Task":
		var a struct {
			SubagentType string `json:"subagent_type"`
		}
		if json.Unmarshal(args, &a) == nil && a.SubagentType != "" {
			return []string{a.SubagentType}
		}
	case "agent":
		// pstack's own runner (plugins/pstack/pi/agent-tools.ts), how a pi executor launches pstack's review agent:
		// a FOREGROUND call waits for the child and answers with its result, while run_in_background only answers
		// "running" and proves the launch, not the run. The agent is Claude's `subagent_type`.
		var a struct {
			SubagentType    string `json:"subagent_type"`
			RunInBackground *bool  `json:"run_in_background"`
		}
		if json.Unmarshal(args, &a) == nil && a.SubagentType != "" && (a.RunInBackground == nil || !*a.RunInBackground) {
			return []string{a.SubagentType}
		}
	}
	return nil
}

type piWorkflowChild struct {
	Agent, WorkflowKey, Error, FinalOutput   string
	ExitCode                                 *int
	Detached, Interrupted, Stopped, TimedOut bool
}

// A workflow tool can return successfully even when a child failed or is still running.
func piCompletedChildren(details json.RawMessage, workflow string) []piWorkflowChild {
	var d struct {
		AsyncID  string `json:"asyncId"`
		Workflow struct {
			Resource struct{ Name string } `json:"resource"`
		} `json:"workflow"`
		Results []piWorkflowChild `json:"results"`
	}
	if json.Unmarshal(details, &d) != nil || d.AsyncID != "" || d.Workflow.Resource.Name != workflow {
		return nil
	}
	return slices.DeleteFunc(d.Results, func(r piWorkflowChild) bool {
		return r.Agent == "" || r.ExitCode == nil || *r.ExitCode != 0 ||
			r.Error != "" || r.Detached || r.Interrupted || r.Stopped || r.TimedOut
	})
}

func piReviewChildRan(details json.RawMessage) bool {
	return slices.ContainsFunc(piCompletedChildren(details, "review"), func(r piWorkflowChild) bool {
		return r.Agent == "reviewer" && r.WorkflowKey == "review"
	})
}

// The call supplies only the shape; 0.91's results supply the completed agent at each step-N[-M] key.
func piProveChain(p *TranscriptProof, call piCall, details json.RawMessage) {
	children := map[string]piWorkflowChild{}
	for _, r := range piCompletedChildren(details, "chain") {
		children[r.WorkflowKey] = r
	}
	for i, width := range call.chain {
		step := fmt.Sprintf("step-%d", i+1)
		var names, text []string
		for j := 0; j < max(1, width); j++ {
			key := step
			if width > 0 {
				key = fmt.Sprintf("%s-%d", step, j+1)
			}
			if r, ok := children[key]; ok {
				names = append(names, r.Agent)
				if isJudgeName(r.Agent) {
					text = append(text, r.FinalOutput)
				}
			}
		}
		if len(names) > 0 {
			call.names = names
			piProveCall(p, call)
		}
		if len(text) > 0 {
			p.JudgeRounds = append(p.JudgeRounds, JudgeRound{Runs: len(text), Text: strings.Join(text, "\n"), Prompt: call.args})
		}
	}
}

// A detached launch is only a candidate. A parallel JD pair needs its own completion evidence.
func piSubagentCall(args json.RawMessage) ([]string, bool, []int) {
	type step struct {
		piChild
		Parallel []piChild `json:"parallel"`
	}
	var a struct {
		Action   string          `json:"action"`
		Agent    string          `json:"agent"`
		Task     string          `json:"task"`
		Async    *bool           `json:"async"`
		Workflow json.RawMessage `json:"workflow"`
		Tasks    []piChild       `json:"tasks"`
		Chain    []step          `json:"chain"`
		Options  struct {
			Chain []step `json:"chain"`
		} `json:"options"`
		Args struct {
			Tasks []piChild `json:"tasks"`
		} `json:"args"`
	}
	if json.Unmarshal(args, &a) != nil || a.Action != "" {
		return nil, false, nil
	}
	if a.Async != nil && !*a.Async && len(a.Chain) == 0 && len(a.Options.Chain) > 0 {
		widths := make([]int, len(a.Options.Chain))
		for i, st := range a.Options.Chain {
			widths[i] = len(st.Parallel)
		}
		return nil, false, widths
	}
	var wf string
	_ = json.Unmarshal(a.Workflow, &wf)
	var names []string
	add := func(cs ...piChild) {
		for _, c := range cs {
			if c.Agent != "" && c.Task != "" {
				names = append(names, c.Agent)
			}
		}
	}
	if a.Async == nil || *a.Async {
		if a.Agent == "" && a.Task == "" && len(a.Chain) == 0 && len(a.Options.Chain) == 0 {
			switch {
			case len(a.Workflow) == 0 && len(a.Args.Tasks) == 0 && len(a.Tasks) == 2:
				add(a.Tasks...) // 0.91 launch; the plugin runs this as its parallel workflow.
			case wf == "parallel" && len(a.Tasks) == 0 && len(a.Args.Tasks) == 2:
				add(a.Args.Tasks...) // 0.90 transcript.
			}
			if piJudgeRuns(names) == 2 && names[0] != names[1] {
				return names, true, nil
			}
		}
		return nil, false, nil
	}
	add(piChild{a.Agent, a.Task})
	add(a.Tasks...)
	for _, st := range a.Chain {
		add(st.piChild)
		add(st.Parallel...)
	}
	// These named workflows are shipped resources; other names or script paths prove no children.
	switch wf {
	case "review":
		names = append(names, "reviewer")
	case "parallel":
		add(a.Args.Tasks...)
	}
	return names, false, nil
}
