package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"hwcore/internal/jsonval"
)

// DispatcherGuards is the installed Python dispatcher followed by the guards it runs.
// Status and the maintainer installer use the same list.
var DispatcherGuards = [...]string{
	"guard-dispatcher.py", "deny-blind-process-kill.py", "deny-sd-shell-var.py",
	"deny-bitwarden-secrets.py", "deny-executor-sleep-poll.py", "deny-pr-attribution.py",
	"deny-headless-chrome-keychain.py", "deny-prose-rules.py",
}

// Found is what planning an edit saw in the file.
type Found int

const (
	Ours      Found = iota // already as it should be
	Rewritten              // only `bash <hook>` becomes `<hook>`
	Merged                 // gains what it lacked, or our entry changes
	Foreign                // another's: never touched
)

// Edit is one file's planned change: nothing is written until Apply, so every refusal of a run comes first.
type Edit struct {
	Path  string
	Found Found
	data  []byte // only for Rewritten and Merged
}

// Apply writes the change, if there is one.
func (e *Edit) Apply() error {
	if e.data == nil {
		return nil
	}
	_, err := Write(e.Path, e.data)
	return err
}

// hookCommands are this brain's three, by event. A hook is ours only if it runs exactly one of them (or its `bash` form),
// whatever group or matcher holds it.
func hookCommands(brain string) [3][2]string {
	hook := "'" + brain + "/bin/hw-stop-hook.sh'"
	return [3][2]string{{"Stop", hook + " stop"}, {"StopFailure", hook + " stop-failure"}, {"PostToolUse", hook + " post-tool"}}
}

// MergeHooks plans the hooks of one Claude account: `bash <hook>` becomes `<hook>` where it stands, and with add the
// missing events are appended. Another brain's Stop hook, JSON that does not parse and hooks of another shape are refused.
func MergeHooks(settings, brain string, add bool) (*Edit, error) {
	e := &Edit{Path: settings}
	stop := hookCommands(brain)[0][1]
	doc, err := readJSON(settings)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		doc = &jsonval.Jval{Kind: jsonval.VObj}
	case errors.As(err, new(notJSON)):
		return nil, fmt.Errorf("%s is not valid JSON (%v) — fix or move it; nothing was written", settings, err)
	case err != nil:
		return nil, err
	case doc.Kind != jsonval.VObj:
		return nil, fmt.Errorf("%s is valid JSON but not an object — fix or move it", settings)
	}
	hooks := member(doc, "hooks")
	if hooks == nil {
		hooks = &jsonval.Jval{Kind: jsonval.VObj}
	}
	manual := func(event, cmd string) error {
		return fmt.Errorf("%s: `hooks.%s` is not a list — merge by hand: add a %s hook running %s", settings, event, event, cmd)
	}
	if hooks.Kind != jsonval.VObj {
		return nil, manual("Stop", stop)
	}
	var shape []error
	for _, ev := range hookCommands(brain) {
		if !wellFormed(member(hooks, ev[0])) {
			shape = append(shape, manual(ev[0], ev[1]))
		}
	}
	if len(shape) > 0 {
		return nil, errors.Join(shape...)
	}
	for _, c := range commands(member(hooks, "Stop")) {
		if add && strings.Contains(c, "hw-stop-hook.sh") && c != stop && c != "bash "+stop { // MUTATION-ANCHOR: 187-M01
			return nil, fmt.Errorf("%s already runs another brain's Stop hook (%s) — one user, one brain; remove it or install into that brain", settings, c)
		}
	}
	for _, ev := range hookCommands(brain) {
		event, cmd := ev[0], ev[1]
		groups := member(hooks, event)
		seen, rewritten := dropBashForm(groups, cmd)
		if rewritten && e.Found == Ours {
			e.Found = Rewritten
		}
		if add && !seen {
			if groups == nil {
				groups = &jsonval.Jval{Kind: jsonval.VArr}
				set(hooks, event, groups)
				set(doc, "hooks", hooks)
			}
			h := &jsonval.Jval{Kind: jsonval.VArr, Arr: []*jsonval.Jval{jobject("type", "command", "command", cmd)}}
			groups.Arr = append(groups.Arr, jobject("hooks", h))
			e.Found = Merged
		}
	}
	if e.Found != Ours {
		e.data = pretty(doc)
	}
	return e, nil
}

// dropBashForm turns `bash <cmd>` into cmd where it stands; where cmd is there too, the old one goes, and a group it
// leaves empty with it. seen says whether cmd is there afterwards.
func dropBashForm(groups *jsonval.Jval, cmd string) (seen, changed bool) {
	seen = slices.Contains(commands(groups), cmd)
	if groups == nil {
		return seen, false
	}
	groups.Arr = slices.DeleteFunc(groups.Arr, func(g *jsonval.Jval) bool {
		list := member(g, "hooks")
		if list == nil {
			return false
		}
		n := len(list.Arr)
		list.Arr = slices.DeleteFunc(list.Arr, func(h *jsonval.Jval) bool {
			if command(h) != "bash "+cmd {
				return false
			}
			changed = true
			if seen {
				return true
			}
			set(h, "command", jsonval.Jstr(cmd))
			seen = true
			return false
		})
		return len(list.Arr) == 0 && n > 0
	})
	return seen, changed
}

// PlanAccounts plans the person's other Claude accounts (~/.claude*): each loses `bash`, and none gains a hook, except
// that in the checkout being installed from (ownCheckout) one that already runs this brain's Stop hook gets the events
// it lacks. An account with neither is not read further.
func PlanAccounts(brain, home, mainSettings string, ownCheckout bool) (edits []*Edit, refused []error) {
	accounts, _ := filepath.Glob(home + "/.claude*/settings.json")
	main := jsonval.PyRealpath(mainSettings)
	for _, p := range accounts {
		if jsonval.PyRealpath(p) == main {
			continue
		}
		add := ownCheckout && RunsStopHook(p, brain)
		if !add && !HasOldForm(p, brain) {
			continue
		}
		e, err := MergeHooks(p, brain, add)
		if err != nil {
			refused = append(refused, fmt.Errorf("%s is not a settings file this installer can merge a hook into (%w) — fix it or move it aside, then rerun", p, err))
			continue
		}
		edits = append(edits, e)
	}
	return edits, refused
}

// RunsStopHook says whether the file runs this brain's Stop hook, in either form.
func RunsStopHook(settings, brain string) bool {
	doc, err := readJSON(settings)
	if err != nil {
		return false
	}
	stop := hookCommands(brain)[0][1]
	cmds := commands(member(member(doc, "hooks"), "Stop"))
	return slices.Contains(cmds, stop) || slices.Contains(cmds, "bash "+stop)
}

// commandsOf is the hook commands alone.
func commandsOf(brain string) (out []string) {
	for _, ev := range hookCommands(brain) {
		out = append(out, ev[1])
	}
	return out
}

// HasOldForm says a file still runs one of this brain's hooks through bash. It reads the file as text, so a broken or
// unreadable one says no.
func HasOldForm(path, brain string) bool {
	b, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(b) {
		return false
	}
	return slices.ContainsFunc(commandsOf(brain), func(cmd string) bool {
		c := "bash " + cmd // as a JSON string: written raw, or with non-ASCII escaped
		return strings.Contains(string(b), jsonval.Jstr(c).ToJSON()) || strings.Contains(string(b), jsonval.PyJSONDump(c))
	})
}

// notJSON marks a file that was read and does not parse.
type notJSON struct{ error }

// readJSON keeps key order and number text. It is strict first: jsonval alone reads things another reader would refuse,
// and writing them back would damage the file. So a lone surrogate ("\ud800") is refused, which the old merge took.
func readJSON(path string) (*jsonval.Jval, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseJSON(b)
}

func parseJSON(b []byte) (*jsonval.Jval, error) {
	if !utf8.Valid(b) {
		return nil, notJSON{errors.New("it is not UTF-8")}
	}
	var strict json.RawMessage
	if err := json.Unmarshal(b, &strict); err != nil {
		return nil, notJSON{err}
	}
	vals, err := jsonval.ParseStream(b)
	if err != nil {
		return nil, notJSON{err}
	}
	return vals[0], nil
}

func pretty(v *jsonval.Jval) []byte {
	var sb strings.Builder
	jsonval.WritePretty(v, &sb, 0)
	return []byte(sb.String() + "\n")
}

// member is v's value under key, nil when v is not an object or has no such key.
func member(v *jsonval.Jval, key string) *jsonval.Jval {
	if v != nil && v.Kind == jsonval.VObj {
		for _, m := range v.Obj {
			if m.K == key {
				return m.V
			}
		}
	}
	return nil
}

// set replaces key where it stands, or appends it.
func set(v *jsonval.Jval, key string, val *jsonval.Jval) {
	for i := range v.Obj {
		if v.Obj[i].K == key {
			v.Obj[i].V = val
			return
		}
	}
	v.Obj = append(v.Obj, jsonval.Member{K: key, V: val})
}

// wellFormed is an absent event, or a list of objects whose `hooks`, when there, is a list of objects.
func wellFormed(groups *jsonval.Jval) bool {
	return objects(groups) && (groups == nil || !slices.ContainsFunc(groups.Arr, func(g *jsonval.Jval) bool { return !objects(member(g, "hooks")) }))
}

// objects is nothing, or a list of objects.
func objects(v *jsonval.Jval) bool {
	return v == nil || v.Kind == jsonval.VArr && !slices.ContainsFunc(v.Arr, func(e *jsonval.Jval) bool { return e.Kind != jsonval.VObj })
}

func command(h *jsonval.Jval) string {
	if c := member(h, "command"); c != nil && c.Kind == jsonval.VStr {
		return c.S
	}
	return ""
}

func commands(groups *jsonval.Jval) (out []string) {
	if groups == nil {
		return nil
	}
	for _, g := range groups.Arr {
		if list := member(g, "hooks"); list != nil {
			for _, h := range list.Arr {
				out = append(out, command(h))
			}
		}
	}
	return out
}
