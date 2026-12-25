#!/usr/bin/env python3
"""agy_hook — the one translator between the Antigravity CLI's hooks and the hooks foreman registers for Claude Code.

    python3 -I agy_hook.py pre [--plugin <dir>]... [--budget <s>]   # agy PreToolUse → every Claude PreToolUse hook that applies
    python3 -I agy_hook.py stop                      # agy Stop       → bin/hw-stop-hook.sh stop
    python3 -I agy_hook.py invocation                # agy PreInvocation → session, inputs, bin/hw-stop-hook.sh post-tool
    python3 -I agy_hook.py brainer-invocation --project <lane dir>  # a BRAINER's PreInvocation → the ledger (core/brain_agy.go)
    python3 -I agy_hook.py brainer-stop --project <lane dir>        # a BRAINER's Stop → the handback refusal
    python3 -I agy_hook.py claude-pre [--project <dir>]  # a Claude PreToolUse payload, as it is → the same verdict (setup/pi/hw-brainer.ts)

hw writes the hooks.json of the run's agy plugin naming this file for every antigravity executor (core/t6_agy.go). WHICH guards run
is not decided here: it is read, at every call, from where Claude Code reads it — the user's settings.json
($CLAUDE_CONFIG_DIR or ~/.claude), the workdir's .claude/settings.json and settings.local.json, and each `--plugin` dir's
hooks/hooks.json (hw passes setup/guards/brain-guard exactly when it would pass it to claude as --plugin-dir). So the
agy executor is under the same guards as a claude one and cannot drift from them; no guard is changed to fit, each still
reads the Claude payload it was written for, and this file only renames fields and reads verdicts the way Claude does
(exit 2 + stderr, or a permissionDecision "deny" on stdout).

agy's shape, MEASURED on agy 1.5.19 (setup/guards/agy-hook-vectors.json carries the captured payloads):
  stdin  {"hookEventName":"PreToolUse","toolCall":{"name":"run_command","args":{"CommandLine":…}},"cwd":…,…}
         write_file {Path, Content, Overwrite} · edit_file {Path, Target, Replacement} · read_file {Path}
  stdout {"decision":"deny","reason":…} hard-blocks the call ("tool call denied by pre-tool hook: <reason>")
  Stop   stdout {"decision":"continue","reason":…} keeps the agent going with reason as a system message; {} lets it stop.

FAILS CLOSED: an unreadable payload or a crash of this file denies; so does a deadline that runs out (`--budget <s>`: the
sum of the hooks' time, below the timeout hooks.json registers, since agy >= 1.5.25 fails OPEN on a hook's timeout, crash or
bad JSON — MEASURED 2026-12-07); so does a Claude hook that times out, cannot start,
exits other than 0 or 2, or answers a JSON line that does not parse (Claude Code would let some of those through unless the
hook says `onFailure: block`; here no verdict is never an allow). Every agy tool comes here (hw registers the matcher "*"):
one this file does not translate or know to be inert is denied. The `permissions.deny` rules of the same settings files are
applied first, the way Claude Code applies them before any hook (Read/Edit/Write path rules, Bash command rules).
"""
import fnmatch
import glob
import hashlib
import json
import os
import re
import subprocess
import sys
import time

START = time.monotonic()
# The whole answer of `pre`, in seconds. hw passes `--budget` (core/t6_agy.go agyPreBudget), always below the timeout agy was
# told in hooks.json: agy >= 1.5.25 lets a hook that reached no verdict (timeout included) through, so the deny must arrive first.
DEFAULT_BUDGET = 150

HERE = os.path.dirname(os.path.realpath(__file__))
BRAIN = os.path.dirname(os.path.dirname(HERE))

# agy tool → (Claude tool, {Claude field: agy field}). A tool not named here reaches no Claude hook.
TOOLS = {
    "run_command": ("Bash", {"command": "CommandLine"}),
    "write_file": ("Write", {"file_path": "Path", "content": "Content"}),
    "edit_file": ("Edit", {"file_path": "Path", "old_string": "Target", "new_string": "Replacement"}),
    "read_file": ("Read", {"file_path": "Path"}),
}

# agy tools that touch no file and run nothing themselves: the rest of the tool list an agy 1.5.19 session declares (MEASURED,
# `agy -p` asked for its tools). A subagent's or a scheduled prompt's own tool calls come back through this hook. Anything
# else — run_workflow (a script with a Cwd, MEASURED writing into a protected root), swarm, an MCP tool, a tool a later agy
# adds — is denied until it is measured and named here or in TOOLS.
INERT = {"ask_question", "define_subagent", "invoke_subagent", "manage_subagents", "manage_task", "schedule", "search_web",
         "send_message", "update_steps"}

# agy calls every MCP tool through ONE tool, call_mcp_tool {ServerName, ToolName, Arguments} (MEASURED live, agy 1.5.19:
# mem_search from an executor pane). Only engram's are allowed — the server install.sh registers in agy's mcp_config.json
# (`engram mcp --tools=agent`), by exact server and tool name (the tools agy listed for it); every other server is denied.
ENGRAM_TOOLS = {"mem_capture_passive", "mem_compare", "mem_consolidate", "mem_context", "mem_current_project", "mem_doctor",
                "mem_get_observation", "mem_judge", "mem_judge_many", "mem_list_projects", "mem_pin", "mem_review",
                "mem_save", "mem_save_prompt", "mem_search", "mem_search_prompts", "mem_session_end",
                "mem_session_finalize", "mem_session_start", "mem_session_summary", "mem_suggest_topic_key", "mem_unpin",
                "mem_update"}

# agy's own doors off this machine (`agy --help`, 1.5.19): a remote-control connection or daemon, remote agents, the
# microphone server. hw never passes them; an executor's shell starting one would hand the session to another host.
# The agy word in any spelling a shell runs: bare, by path (/opt/homebrew/bin/agy), quoted ("agy"), escaped (\agy), or inside
# a wrapper's string (bash -c 'agy …'). A command built at run time (a variable, eval, a decoded string) is not seen.
REMOTE = re.compile(r"(?:^|[\s;&|(`/\"'\\])agy\b[^;&|\n]*?(?:\bremote-control\b|--remote-agent\b|\bmic-serve\b)")
# the shell operators a compound command line is split on before a Bash permissions.deny rule is held to each command
SHELL_SPLIT = re.compile(r"&&|\|\||[;|\n&]")


def emit(obj):
    print(json.dumps(obj))
    sys.exit(0)


def translate(agy):
    """The Claude PreToolUse payload for an agy one, or None when the tool is not one a Claude hook sees."""
    call = agy.get("toolCall") or {}
    spec = TOOLS.get(call.get("name"))
    if spec is None:
        return None
    tool, fields = spec
    args = call.get("args") or {}
    base = agy.get("cwd") or os.getcwd()
    cwd = args.get("Cwd")  # where the tool runs when agy is told one (agy's own schema names it); the guards judge THAT directory
    cwd = os.path.normpath(os.path.join(base, cwd)) if isinstance(cwd, str) and cwd else base
    return {"hook_event_name": "PreToolUse", "tool_name": tool, "cwd": cwd,
            "session_id": agy.get("conversationId", ""), "transcript_path": agy.get("transcriptPath", ""),
            "tool_input": {k: args.get(v, "") for k, v in fields.items()}}


def read_json(path):
    try:
        with open(path) as f:
            d = json.load(f)
        return d if isinstance(d, dict) else {}
    except (OSError, ValueError):
        return {}


def settings_files(project):
    """The settings files Claude Code reads for a session in `project`, user first."""
    cfg = os.environ.get("CLAUDE_CONFIG_DIR") or os.path.join(os.path.expanduser("~"), ".claude")
    return [os.path.join(cfg, "settings.json"), os.path.join(project, ".claude", "settings.json"),
            os.path.join(project, ".claude", "settings.local.json")]


def claude_hooks(settings, plugins):
    """(matcher, command, timeout, extra env) of every Claude PreToolUse hook registered for the session: the settings
    files' (read once, by pre) and each --plugin's hooks.json."""
    sources = [(doc, {}) for _, doc in settings]
    sources += [(read_json(os.path.join(p, "hooks", "hooks.json")), {"CLAUDE_PLUGIN_ROOT": p}) for p in plugins]
    for doc, env in sources:
        groups = (doc.get("hooks") or {}).get("PreToolUse") or []
        for group in groups if isinstance(groups, list) else []:
            for h in group.get("hooks") or [] if isinstance(group, dict) else []:
                if isinstance(h, dict) and h.get("type") == "command" and h.get("command"):
                    yield group.get("matcher") or "", h["command"], h.get("timeout", 60), env


GLOB = {"**/": "(?:.*/)?", "**": ".*", "*": "[^/]*", "?": "[^/]"}


def glob_re(pattern):
    """A gitignore-style path pattern (`**`, `*`, `?`) as a regex over a whole path."""
    return re.sub(r"\*\*/|\*\*|\*|\?|.", lambda m: GLOB.get(m[0]) or re.escape(m[0]), pattern, flags=re.S)


def path_rule_hits(spec, paths, cwd, project):
    """Whether a Read/Edit rule's path spec covers `path` (Claude Code's forms: //abs, ~/home, /project-relative, relative
    to the cwd; a spec with no slash names a file or directory at any depth). A directory the spec names covers what is under it."""
    if spec.startswith("//"):
        rx = glob_re("/" + spec.lstrip("/"))
    elif spec.startswith("~/"):
        rx = glob_re(os.path.expanduser("~") + spec[1:])
    elif spec.startswith("/"):
        rx = glob_re(project.rstrip("/") + spec)
    else:
        rel = spec[2:] if spec.startswith("./") else spec
        rx = "(?:.*/)?" + glob_re(rel) if "/" not in rel.rstrip("/") else glob_re(os.path.join(cwd, rel))
    rx = re.compile(rx.rstrip("/") + "(?:/.*)?")
    return any(rx.fullmatch(p) for p in paths)


RULE = re.compile(r"\s*([A-Za-z]+)(?:\((.*)\))?\s*")


def permission_denied(payload, settings, project):
    """The first permissions.deny rule (and its file) that covers this call, or None. An Edit rule covers every file edit
    (Write too), as in Claude Code."""
    tool, ti, cwd = payload["tool_name"], payload["tool_input"], payload["cwd"]
    paths = []
    if ti.get("file_path"):
        p = os.path.normpath(os.path.join(cwd, ti["file_path"]))
        paths = [p, os.path.realpath(p)]
    for f, doc in settings:
        rules = (doc.get("permissions") or {}).get("deny") or []
        for rule in rules if isinstance(rules, list) else []:
            m = RULE.fullmatch(rule) if isinstance(rule, str) else None
            if not m or m.group(1) != {"Write": "Edit"}.get(tool, tool) and m.group(1) != tool:
                continue
            spec = m.group(2)
            if spec in (None, "", "*"):
                return rule, f
            if tool == "Bash":
                cmd = ti.get("command", "")
                # each command of a compound line is held to the rule, as Claude Code does (a naive split: a quoted
                # operator splits too, which can only deny more)
                for part in [cmd] + SHELL_SPLIT.split(cmd):
                    part = part.strip()
                    if part and (part.startswith(spec[:-2]) if spec.endswith(":*") else fnmatch.fnmatchcase(part, spec)):
                        return rule, f
            elif paths and path_rule_hits(spec, paths, cwd, project):
                return rule, f
    return None


def matches(matcher, tool):
    if matcher in ("", "*"):
        return True
    try:
        return re.fullmatch(matcher, tool) is not None
    except re.error:
        return matcher == tool


def hook_verdict(command, timeout, env, stdin, cwd, budget=None):
    """None when the hook lets the call through, else its reason: Claude Code's reading of a PreToolUse hook, except that a
    hook that reached no verdict (timeout, no start, a crash's exit code, an unparseable JSON answer) denies."""
    def none(why):
        return "agy_hook: %s %s: no verdict is not an allow" % (command, why)
    try:
        r = subprocess.run(["sh", "-c", command], input=stdin, capture_output=True, text=True, timeout=timeout, cwd=cwd, env=env)
    except subprocess.TimeoutExpired:
        if budget is not None:  # the budget cut it short, not its own timeout
            return "agy_hook: no verdict in %d s: %s was still running when the budget ran out (a deadline is a deny, never an allow)" % (budget, command)
        return none("ran past its %ss timeout" % timeout)
    except OSError as exc:
        return none("could not start (%s)" % exc)
    if r.returncode == 2:
        return (r.stderr or r.stdout).strip() or "blocked by " + command
    if r.returncode != 0:
        return none("exited %d (%s)" % (r.returncode, (r.stderr or r.stdout).strip()[-300:]))
    for line in r.stdout.splitlines():
        try:
            out = json.loads(line)
        except ValueError:
            if line.lstrip().startswith("{"):
                return none("answered a JSON line that does not parse")
            continue
        spec = out.get("hookSpecificOutput") if isinstance(out, dict) else None
        if isinstance(spec, dict) and spec.get("permissionDecision") == "deny":
            return spec.get("permissionDecisionReason") or "denied by " + command
        if isinstance(out, dict) and out.get("decision") == "block":
            return out.get("reason") or "blocked by " + command
    return None


def inert_verdict(agy):
    """None for an inert tool (INERT) that stays in this workdir, else why it is denied."""
    call = agy.get("toolCall") or {}
    name, args = call.get("name"), call.get("args") or {}
    if name == "call_mcp_tool":
        if args.get("ServerName") == "engram" and args.get("ToolName") in ENGRAM_TOOLS:
            return None
        return ("agy_hook: MCP tool %r of server %r is not engram's: denied. foreman lets an antigravity executor reach "
                "engram only (setup/guards/agy_hook.py ENGRAM_TOOLS)." % (args.get("ToolName"), args.get("ServerName")))
    if name not in INERT:
        return ("agy_hook: agy's %r tool is not one foreman translates for the Claude guards or knows to be inert: denied "
                "(fail closed). Measure it, then name it in TOOLS or INERT of setup/guards/agy_hook.py." % name)
    ws, base = args.get("Workspace"), agy.get("cwd") or os.getcwd()
    if isinstance(ws, str) and ws:
        h = os.path.realpath(os.environ.get("HW_WORKDIR") or base)
        if os.path.commonpath([os.path.realpath(os.path.join(base, ws)), h]) != h:
            return "agy_hook: %s in another workspace (%s) would run without this run's guards: denied" % (name, ws)
    return None


def pre(agy, plugins, budget):
    payload = translate(agy)
    if payload is None:
        reason = inert_verdict(agy)
        emit({"decision": "deny", "reason": reason} if reason else {"decision": "allow"})
    if payload["tool_name"] == "Bash" and REMOTE.search(payload["tool_input"]["command"]):
        emit({"decision": "deny", "reason": "agy_hook: this command opens agy to another host (remote-control, --remote-agent or "
              "mic-serve): an antigravity executor stays on this machine. Denied."})
    verdict(payload, plugins, budget=budget)


def claude_pre(payload, plugins, project, budget):
    """A vendor that builds the Claude payload itself (the pi brainer, setup/pi/hw-brainer.ts) asks the same reading of the
    settings. `project` is the session's own directory (the brainer's lane), whose settings hold a call that stands elsewhere
    (a subagent's cwd); without it, the payload's cwd. A payload without a tool name, an input object and a cwd is unreadable:
    denied."""
    ti, cwd = payload.get("tool_input"), payload.get("cwd")
    if not isinstance(payload.get("tool_name"), str) or not isinstance(ti, dict) or not isinstance(cwd, str) or not cwd:
        emit({"decision": "deny", "reason": "agy_hook: a claude-pre payload needs tool_name, tool_input and cwd: denied"})
    verdict(dict(payload, hook_event_name="PreToolUse"), plugins, project, budget)


def verdict(payload, plugins, project=None, budget=DEFAULT_BUDGET):
    """Emits the session's verdict on a Claude PreToolUse payload: the permissions.deny rules first, then every hook, all
    within `budget` seconds from the start of this process: a hook the budget cuts off, or one not yet started when it ends, denies."""
    project = project or os.environ.get("HW_WORKDIR") or payload["cwd"]
    settings = [(f, read_json(f)) for f in settings_files(project)]
    hit = permission_denied(payload, settings, project)
    if hit:
        emit({"decision": "deny", "reason": "agy_hook: permissions.deny %s (%s) covers this %s" % (hit[0], hit[1], payload["tool_name"])})
    stdin, cwd = json.dumps(payload), payload["cwd"] if os.path.isdir(payload["cwd"]) else None
    base = dict(os.environ, CLAUDE_PROJECT_DIR=project)
    for matcher, command, timeout, extra in claude_hooks(settings, plugins):
        if not matches(matcher, payload["tool_name"]):
            continue
        left = START + budget - time.monotonic()
        if left <= 0:
            emit({"decision": "deny", "reason": "agy_hook: no verdict in %d s: %s was not asked before the budget ran out (a deadline is a deny, never an allow)" % (budget, command)})
        reason = hook_verdict(command, min(timeout, left), dict(base, **extra), stdin, cwd, budget if left < timeout else None)
        if reason is not None:
            emit({"decision": "deny", "reason": reason})
    emit({"decision": "allow"})


def run_dir():
    """<workdir>/.hw/<run> of the hw executor this agy session is, or "" outside one."""
    wd, run = os.environ.get("HW_WORKDIR", ""), os.environ.get("HW_RUN", "")
    return os.path.join(wd, ".hw", run) if wd and run and os.path.isdir(os.path.join(wd, ".hw", run)) else ""


def root_session(rd):
    try:
        with open(os.path.join(rd, "agy-session.json")) as f:
            return json.load(f).get("conversationId", "")
    except (OSError, ValueError, AttributeError):
        return ""


def stop_hook(action, payload):
    """bin/hw-stop-hook.sh <action>'s last JSON line, {} when it said nothing or could not run."""
    try:
        r = subprocess.run(["bash", os.path.join(BRAIN, "bin", "hw-stop-hook.sh"), action], input=json.dumps(payload),
                           capture_output=True, text=True, timeout=55)
        lines = [ln for ln in r.stdout.splitlines() if ln.strip()]
        out = json.loads(lines[-1]) if lines else {}
        return out if isinstance(out, dict) else {}
    except Exception:  # noqa: BLE001 — what cannot be read lets the agent go on, as a silent Claude hook does
        return {}


def invocation(agy):
    """PreInvocation, before every model call. MEASURED: it fires for the executor's conversation first (invocationNum 0)
    and for each subagent under its own conversationId. So the first one names the executor (agy-session.json, what the
    receipt resumes and the turn end filters on), each of the executor's own inputs is recorded by sha256 (agy-inputs.jsonl,
    the `processed` proof of the brief, as pi-inputs.jsonl is pi's), and a queued ruling is handed over here as an injected
    system message: hw-stop-hook.sh post-tool's additionalContext, agy's only mid-turn door (PostToolUse cannot inject)."""
    rd, cid = run_dir(), agy.get("conversationId", "")
    if not rd or not cid:
        emit({})
    root = root_session(rd)
    if not root:
        with open(os.path.join(rd, "agy-session.json"), "w") as f:
            json.dump({"conversationId": cid, "transcriptPath": agy.get("transcriptPath", "")}, f)
        root = cid
    if cid != root:
        emit({})
    text = agy.get("lastUserInput", "")
    with open(os.path.join(rd, "agy-inputs.jsonl"), "a") as f:
        f.write(json.dumps({"sha256": hashlib.sha256(text.encode()).hexdigest(), "bytes": len(text.encode()),
                            "invocation": agy.get("invocationNum")}) + "\n")
    # hw-stop-hook.sh post-tool's own fast path, asked here first: this runs before every model call, and the bash spawn is
    # wasted when nothing is queued and no ask waits for its answer
    # ... and the executor's clock line (core/stop_hook_clock.go) is not due: `clock-due` is the epoch second the core wrote
    try:
        with open(os.path.join(rd, "clock-due")) as f:
            clock_due = int(f.read().strip() or 0)
    except (OSError, ValueError):
        clock_due = 0
    if clock_due > time.time() and not any(glob.glob(os.path.join(rd, g)) for g in ("pending-ruling*", "pending-reply-*", "t[0-9]*/pending-reply-*")):
        emit({})
    out = stop_hook("post-tool", {"hook_event_name": "PostToolUse", "cwd": agy.get("cwd", ""),
                                  "transcript_path": agy.get("transcriptPath", ""), "prompt": text})
    spec = out.get("hookSpecificOutput")
    ctx = spec.get("additionalContext") if isinstance(spec, dict) else None
    if ctx:
        emit({"injectSteps": [{"systemMessage": {"systemMessage": ctx}}]})
    emit({})


def stop(agy):
    """Stop → the executor's turn end. A subagent's Stop (another conversationId, MEASURED) is not the executor's: it ends
    nothing. fullyIdle false (agy's only word on background work) is handed on as one running task. A turn that ended on
    terminationReason ERROR is Claude Code's StopFailure (hw-stop-hook.sh stop-failure: the turn died, nothing is counted).
    A user's cancel (esc) fires no Stop at all (MEASURED, agy 1.5.19), as an interrupt fires none in Claude Code."""
    rd = run_dir()
    root = root_session(rd) if rd else ""
    if root and agy.get("conversationId", "") != root:
        emit({})
    payload = {"hook_event_name": "Stop", "cwd": agy.get("cwd", ""), "transcript_path": agy.get("transcriptPath", ""),
               "stop_hook_active": bool(agy.get("continuationActive"))}
    if agy.get("fullyIdle") is False:
        payload["background_tasks"] = [{"status": "running", "type": "agy", "description": "agy background task (fullyIdle: false)"}]
    if agy.get("terminationReason") == "ERROR":  # the enum's ERROR, the payload drops the EXECUTOR_TERMINATION_REASON_ prefix (NO_TOOL_CALL, MEASURED)
        stop_hook("stop-failure", dict(payload, hook_event_name="StopFailure"))
        emit({})
    out = stop_hook("stop", payload)
    if out.get("decision") == "block" and out.get("reason"):
        emit({"decision": "continue", "reason": out["reason"]})
    emit({})


# ── an agy BRAINER (`brain <lane> --agent antigravity`, core/brain_agy.go): the Claude brainer's ledger and handback refusal ──────────
# No run dir (a brainer has no HW_RUN): what these modes keep sits in <lane dir>/.hw-agy/ — state/<conversation>.json (the last
# input's sha256, the CHECKPOINT records seen and how far the transcript was read, the continuations of this turn) and session.json
# (the root conversation `brain --resume` and `brain relaunch` resume). The guard is `pre` itself, registered with HW_WORKDIR=<lane
# dir> so the lane's own .claude settings judge every call, as `claude-pre --project <lane dir>` does for the pi brainer.
BRAINER_CONTINUES = 3  # handback refusals per user turn: a brainer that keeps handing back is let go on, as a Claude one is by its own cap


def brainer_state(project, cid):
    p = os.path.join(project, ".hw-agy", "state", cid + ".json")
    return p, read_json(p)


def write_json(path, doc):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = path + ".tmp"
    with open(tmp, "w") as f:
        json.dump(doc, f)
    os.replace(tmp, path)


def count_checkpoints(tp, seen, off):
    """(CHECKPOINT records in the transcript, bytes read): agy writes a record of type CHECKPOINT (source SYSTEM) when it compacts a
    conversation, and has no event for it (MEASURED, agy 1.5.25). Only what was appended since `off` is read."""
    try:
        size = os.path.getsize(tp)
        if off > size:
            seen, off = 0, 0
        with open(tp, "rb") as f:
            f.seek(off)
            data = f.read()
    except OSError:
        return seen, off
    whole = data[: data.rfind(b"\n") + 1]
    for ln in whole.splitlines():
        if b"CHECKPOINT" in ln:
            try:
                rec = json.loads(ln)
            except ValueError:
                continue
            seen += isinstance(rec, dict) and rec.get("type") == "CHECKPOINT"
    return seen, off + len(whole)


def ledger_text(project):
    """`bin/ledger hook`, as a brainer's SessionStart runs it: no HW_TASK/HW_RUN, the lane named by CLAUDE_PROJECT_DIR."""
    env = {k: v for k, v in os.environ.items() if k not in ("HW_TASK", "HW_RUN")}
    try:
        r = subprocess.run(["python3", "-I", os.path.join(BRAIN, "bin", "ledger"), "hook"], capture_output=True, text=True,
                           cwd=project if os.path.isdir(project) else None, env=dict(env, CLAUDE_PROJECT_DIR=project), timeout=20)
        why = "exit %d" % r.returncode if r.returncode else ""
    except subprocess.TimeoutExpired:
        why = "timed out"
    except (OSError, subprocess.SubprocessError) as exc:
        why = type(exc).__name__
    if why:  # setup/pi/hw-brainer.ts and bin/ledger word it alike: never taken for an empty ledger
        return "The ledger could not be read (%s), so your orders in force are NOT in context. Run `bin/ledger show` to see it." % why
    return r.stdout.strip()


def brainer_invocation(agy, project):
    """PreInvocation of a brainer, before every model call: the ledger goes in as an injected system message at the first
    invocation of a conversation, at each new user input (invocationNum 0, or other words than the last call's; a resume starts on
    one: SessionStart does not fire on `--conversation`, MEASURED) and whenever a CHECKPOINT has appeared since the last injection, with no new input (a compaction inside a tool loop).
    A subagent's invocation (another conversationId, the same root) is not the brainer's."""
    cid = agy.get("conversationId", "")
    if not cid or cid != (agy.get("rootConversationId") or cid):
        emit({})
    path, st = brainer_state(project, cid)
    sha = hashlib.sha256((agy.get("lastUserInput") or "").encode()).hexdigest()
    seen, off = count_checkpoints(agy.get("transcriptPath", ""), st.get("checkpoints", 0), st.get("offset", 0))
    new_input = st.get("sha") != sha or agy.get("invocationNum") == 0  # invocationNum restarts at 0 on each input: the same words again are a new turn
    inject = new_input or seen > st.get("checkpoints", 0)
    st.update(sha=sha, checkpoints=seen, offset=off)
    if new_input:
        st["continues"] = 0
    write_json(path, st)
    write_json(os.path.join(project, ".hw-agy", "session.json"), {"conversationId": cid, "terminal": os.environ.get("HC_TERMINAL_ID", ""),
                                                                   "transcriptPath": agy.get("transcriptPath", "")})
    text = ledger_text(project) if inject else ""
    emit({"injectSteps": [{"systemMessage": {"systemMessage": text}}]} if text else {})


def last_planner_response(tp):
    """The text of the last model reply in agy's transcript: its Stop payload carries none (MEASURED)."""
    try:
        with open(tp) as f:
            lines = f.read().splitlines()
    except OSError:
        return ""
    for ln in reversed(lines):
        if '"PLANNER_RESPONSE"' not in ln:
            continue
        try:
            rec = json.loads(ln)
        except ValueError:
            continue
        if isinstance(rec, dict) and rec.get("type") == "PLANNER_RESPONSE" and isinstance(rec.get("content"), str) and rec["content"].strip():
            return rec["content"]
    return ""


def brainer_stop(agy, project):
    """Stop of a brainer → bin/hw-stop-hook.sh stop with the last reply as last_assistant_message (core/stop_hook.go's brainer
    branch refuses a handback with it); a block is agy's {"decision":"continue"}, at most BRAINER_CONTINUES times a turn.
    A subagent's Stop (another conversationId, the same root) ends nothing."""
    cid = agy.get("conversationId", "")
    if not cid or cid != (agy.get("rootConversationId") or cid) or agy.get("terminationReason") == "ERROR":
        emit({})
    tp = agy.get("transcriptPath", "")
    out = stop_hook("stop", {"hook_event_name": "Stop", "cwd": agy.get("cwd") or project, "transcript_path": tp,
                             "stop_hook_active": bool(agy.get("continuationActive")), "last_assistant_message": last_planner_response(tp)})
    path, st = brainer_state(project, cid)
    if out.get("decision") == "block" and out.get("reason") and st.get("continues", 0) < BRAINER_CONTINUES:
        st["continues"] = st.get("continues", 0) + 1
        write_json(path, st)
        emit({"decision": "continue", "reason": out["reason"]})
    emit({})


def main(argv):
    mode = argv[1] if len(argv) > 1 else ""
    try:
        agy = json.loads(sys.stdin.read() or "{}")
        if not isinstance(agy, dict):
            raise ValueError("payload is not an object")
    except ValueError as exc:
        if mode in ("pre", "claude-pre"):
            emit({"decision": "deny", "reason": "agy_hook: unreadable PreToolUse payload (%s)" % exc})
        emit({})
    plugins = [argv[i + 1] for i in range(2, len(argv) - 1) if argv[i] == "--plugin"]
    budget = next((int(argv[i + 1]) for i in range(2, len(argv) - 1) if argv[i] == "--budget"), DEFAULT_BUDGET)
    if mode == "pre":
        pre(agy, plugins, budget)
    if mode == "claude-pre":
        claude_pre(agy, plugins, next((argv[i + 1] for i in range(2, len(argv) - 1) if argv[i] == "--project"), None), budget)
    if mode in ("brainer-invocation", "brainer-stop"):
        project = next((argv[i + 1] for i in range(2, len(argv) - 1) if argv[i] == "--project"), agy.get("cwd") or os.getcwd())
        (brainer_invocation if mode == "brainer-invocation" else brainer_stop)(agy, project)
    if mode == "stop":
        stop(agy)
    if mode == "invocation":
        invocation(agy)
    emit({})


if __name__ == "__main__":
    try:
        main(sys.argv)
    except SystemExit:
        raise
    except Exception as exc:  # noqa: BLE001
        if len(sys.argv) > 1 and sys.argv[1] in ("pre", "claude-pre"):
            emit({"decision": "deny", "reason": "agy_hook crashed (%s: %s): no verdict is not an allow" % (type(exc).__name__, exc)})
        emit({})
