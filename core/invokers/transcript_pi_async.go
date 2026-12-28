package invokers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (c *Ctx) piAsyncRoot(sessionFile string) string {
	root := strings.TrimSpace(c.get("PI_SUBAGENTS_TEMP_ROOT"))
	if root == "" {
		root = filepath.Join(c.tmpdir(), "pi-subagents-uid-"+strconv.Itoa(os.Getuid()))
	}
	if !filepath.IsAbs(root) {
		cwd := piSessionCwd(sessionFile)
		if cwd == "" {
			return ""
		}
		root = filepath.Join(cwd, root)
	}
	return filepath.Join(root, "async-subagent-runs")
}

type piAsyncRound struct {
	call piCall
	slot int
}

func (r piAsyncRound) prove(p *TranscriptProof, outputs map[string]string) bool {
	a, b := outputs[r.call.names[0]], outputs[r.call.names[1]]
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	piProveCall(p, r.call)
	p.JudgeRounds[r.slot] = JudgeRound{Runs: 2, Text: a + "\n" + b, Prompt: r.call.args}
	return true
}

func (e *piExtractor) piAsyncLaunch(p *TranscriptProof, id string, raw json.RawMessage, call piCall) {
	var ack struct {
		Mode, AsyncID, RunID, ToolCallID string
	}
	if json.Unmarshal(raw, &ack) != nil || ack.Mode != "workflow" || ack.ToolCallID != id ||
		ack.RunID != ack.AsyncID || !filepath.IsLocal(ack.RunID) || filepath.Base(ack.RunID) != ack.RunID || ack.RunID == "." {
		return
	}
	// Reserve the launch's position in the ledger even if a later notice supplies its results.
	r := piAsyncRound{call, len(p.JudgeRounds)}
	p.JudgeRounds = append(p.JudgeRounds, JudgeRound{})
	if e.asyncRoot != "" && r.prove(p, piWorkflowOutputs(e.asyncRoot, ack.RunID, id)) {
		return
	}
	if e.async == nil {
		e.async = map[string]piAsyncRound{}
	}
	e.async[ack.RunID] = r
}

// The native status record holds full outputs; the receipt alone only lists the children. Derive the path from
// the executor's temp root, not the launch's asyncDir or a path mentioned in a notice.
func piWorkflowOutputs(root, runID, callID string) map[string]string {
	dir := filepath.Join(root, runID)
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || !sameDir(filepath.Dir(resolved), root) || filepath.Base(resolved) != runID {
		return nil
	}
	path := filepath.Join(resolved, "status.json")
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return nil
	}
	var status struct {
		Mode, State, RunID, ToolCallID string
		Workflow                       struct {
			Value struct {
				OK       bool
				Children []struct {
					Agent, Output string
					OK            bool
				}
			}
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &status) != nil || status.RunID != runID || status.ToolCallID != callID ||
		status.Mode != "workflow" || status.State != "complete" || !status.Workflow.Value.OK || len(status.Workflow.Value.Children) != 2 {
		return nil
	}
	outputs := map[string]string{}
	for _, child := range status.Workflow.Value.Children {
		if child.OK {
			outputs[child.Agent] = child.Output
		}
	}
	return outputs
}

// The native notification carries child metadata and bounded previews. A truncated or absent preview is not a result;
// in that case only the full workflow record can prove the pair and feed the frozen-ledger check.
func (e *piExtractor) piAsyncNotice(raw []byte, p *TranscriptProof) {
	var notice struct {
		CustomType, Content string
		Details             struct {
			Runs []struct {
				RunID, WorkflowRunID, Agent, Status string
				ChildOutputs                        []struct{ WorkflowKey, RunID, Agent, Status string }
			}
		}
	}
	if json.Unmarshal(raw, &notice) != nil || notice.CustomType != "subagent-notify" {
		return
	}
	_, previews, _ := strings.Cut(notice.Content, "\nChild outputs:\n")
	blocks := strings.Split("\n"+previews, "\n- key=")[1:]
	for _, run := range notice.Details.Runs {
		r, ok := e.async[run.RunID]
		if !ok || run.WorkflowRunID != run.RunID || run.Agent != "workflow" || run.Status != "completed" || len(run.ChildOutputs) != 2 {
			continue
		}
		outputs := map[string]string{}
		for _, child := range run.ChildOutputs {
			if child.Status != "completed" || child.WorkflowKey == "" || child.RunID == "" {
				continue
			}
			for _, block := range blocks {
				header, body, _ := strings.Cut(block, "\n")
				if header != child.WorkflowKey+" run="+child.RunID+" status=completed" {
					continue
				}
				var lines []string
				for _, line := range strings.Split(body, "\n") {
					if text, ok := strings.CutPrefix(line, "    | "); ok {
						lines = append(lines, text)
					}
				}
				output := strings.Join(lines, "\n")
				if !strings.Contains(output, "...[preview truncated]") {
					outputs[child.Agent] = output
				}
				break
			}
		}
		if r.prove(p, outputs) {
			delete(e.async, run.RunID)
		}
	}
}
