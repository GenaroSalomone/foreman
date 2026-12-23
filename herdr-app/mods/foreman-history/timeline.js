// A run's timeline, from the vendor's own session file — claude's jsonl, or pi's. The file is read
// where it lives (jq condenses it to one short record per event; nothing is copied into the repo)
// and `condense` folds those records into steps. Plain functions, so timeline.test.mjs runs them.

// jq programs: a session line → {ts, k: prompt|text|tool|result, name?, text, err?}. A subagent's lines
// (claude's isSidechain) are not the executor's own steps.
export const CLAUDE_FILTER = `select(.isSidechain != true) |
  if .type == "assistant" then .timestamp as $t | (.message.content // [])[]? |
    if .type == "text" then {ts: $t, k: "text", text: (.text | .[0:400])}
    elif .type == "tool_use" then {ts: $t, k: "tool", name: .name,
      text: ((.input.command // .input.file_path // .input.pattern // .input.description // .input.prompt // "") | tostring | .[0:300])}
    else empty end
  elif .type == "user" then .timestamp as $t | (.message.content // "") as $c |
    if ($c | type) == "string" then {ts: $t, k: "prompt", text: $c[0:6000]}
    else $c[]? |
      if .type == "tool_result" then {ts: $t, k: "result", err: (.is_error // false),
        text: ((.content | if type == "array" then map(.text // "") | join(" ") else (. // "") | tostring end) | .[0:300])}
      elif .type == "text" then {ts: $t, k: "prompt", text: (.text | .[0:6000])}
      else empty end end
  else empty end`;

export const PI_FILTER = `select(.type == "message") | .message as $m | ($m.timestamp // .timestamp) as $t |
  if $m.role == "user" then ($m.content // [])[]? | select(.type == "text") | {ts: $t, k: "prompt", text: (.text | .[0:6000])}
  elif $m.role == "assistant" then ($m.content // [])[]? |
    if .type == "text" then {ts: $t, k: "text", text: (.text | .[0:400])}
    elif .type == "toolCall" then {ts: $t, k: "tool", name: .name,
      text: ((.arguments.command // .arguments.path // .arguments.file_path // .arguments.pattern // "") | tostring | .[0:300])}
    else empty end
  elif $m.role == "toolResult" then {ts: $t, k: "result", err: ($m.isError // false),
    text: (($m.content // []) | map(.text // "") | join(" ") | .[0:300])}
  else empty end`;

// Finds the session file and condenses it: $1 vendor, $2 the task's folder, $3 the session id (claude)
// or file (pi), $4 the jq program. A pi run reaped to the archive keeps `.artifacts/transcript.jsonl`.
export const SESSION_SCRIPT = `f=
if [ "$1" = pi ] && [ -f "$2/.artifacts/transcript.jsonl" ]; then f="$2/.artifacts/transcript.jsonl"
else case "$3" in
  /*) [ -f "$3" ] && f="$3" ;;
  ?*) f=$(find "$HOME/.claude" "$HOME/.claude-personal" -maxdepth 3 -name "$3.jsonl" 2>/dev/null | head -1) ;;
esac; fi
[ -n "$f" ] || { echo "no session file for $3" >&2; exit 3; }
jq -c "$4" "$f"`;

// What a run left beside its receipt: the ask log, each ruling and its text, and the task's artifacts.
export const DETAIL_SCRIPT = `echo '@ask'; cat "$1/ask-log" 2>/dev/null
for f in "$1"/ruling-delivered "$1"/ruling-delivered.*; do [ -f "$f" ] && { echo '@ruling'; cat "$f"; }; done
for f in "$1"/ruling-text.*; do [ -f "$f" ] && { echo '@text'; head -c 600 "$f"; echo; }; done
echo '@files'; ls -1 "$2/.artifacts" 2>/dev/null`;

const at = (ts) => { const t = Date.parse(ts); return Number.isFinite(t) ? t : null; };
const first = (s) => String(s ?? "").split("\n").map((l) => l.trim()).find((l) => l) ?? "";
const cut = (s, n) => { const x = String(s).replace(/\s+/g, " ").trim(); return x.length > n ? x.slice(0, n - 1) + "…" : x; };

/** The brief out of the first prompt: from its own `# Brief:` heading, else the whole prompt. */
export function briefOf(prompt) {
  const s = String(prompt ?? "");
  const i = s.search(/^# Brief:/m);
  return (i >= 0 ? s.slice(i) : s).trim();
}

// What a Bash/exec call is, for the notes that matter: a commit, a test, a question, the report.
const KIND = [
  ["report", /done-invoker/], ["ask", /ask-invoker/],
  ["commit", /git commit|commit-tree/], ["test", /test-hw|go-test|heavy|node [^ ]*\.test\.mjs|npm test|pytest/],
];
const kindOfCall = (name, text) => (/^(bash|exec|shell)$/i.test(name ?? "") ? KIND.find(([, re]) => re.test(text))?.[0] ?? null : null);

/** The records of a session (JSON lines from the filters) as {brief, steps}. A step is one stretch of
 *  work: the assistant's words (if any) and the tools it ran after them, counted, with the key outputs
 *  (a commit, a test, a question, the report, an error) as notes. */
export function condense(lines) {
  const recs = [];
  for (const l of Array.isArray(lines) ? lines : String(lines).split("\n")) {
    try { const r = typeof l === "string" ? JSON.parse(l) : l; if (r && r.k) recs.push(r); } catch {}
  }
  let brief = null;
  const steps = [];
  let step = null, call = null;
  const open = (r, text) => { step = { at: at(r.ts), text, tools: new Map(), notes: [] }; steps.push(step); return step; };
  for (const r of recs) {
    if (r.k === "prompt") {
      if (brief === null) { brief = briefOf(r.text); continue; }
      // A later prompt is the brainer or a ruling speaking: its first line is the step.
      open(r, ""); step.notes.push({ kind: /ruling|correcci[oó]n|NEXT TASK/i.test(r.text) ? "ruling" : "prompt", text: cut(first(r.text), 200) });
      call = null;
    } else if (r.k === "text") {
      open(r, cut(r.text, 320)); call = null;
    } else if (r.k === "tool") {
      if (!step) open(r, "");
      step.tools.set(r.name, (step.tools.get(r.name) ?? 0) + 1);
      call = { kind: kindOfCall(r.name, r.text ?? ""), text: r.text ?? "", step };
      if (call.kind === "commit" || call.kind === "ask" || call.kind === "report") step.notes.push({ kind: call.kind, text: cut(r.text, 220) });
    } else if (r.k === "result" && call) {
      if (r.err) call.step.notes.push({ kind: "error", text: cut(first(r.text), 160) });
      else if (call.kind === "test" || call.kind === "commit") call.step.notes.push({ kind: call.kind, text: cut(first(r.text), 160), result: true });
      call = null;
    }
  }
  return { brief, steps: steps.map((s) => ({ ...s, tools: [...s.tools].sort((a, b) => b[1] - a[1]), notes: s.notes.slice(0, 5) })) };
}

/** The ask-log's lines ("time \t n/3 \t delivered …") and the DETAIL_SCRIPT's sections as {asks, rulings, files}. */
export function parseDetail(stdout) {
  const out = { asks: [], rulings: [], files: [] };
  let section = null, block = null;
  const texts = [];
  for (const raw of String(stdout).split("\n")) {
    if (/^@(ask|ruling|text|files)$/.test(raw)) {
      section = raw.slice(1);
      if (section === "ruling") out.rulings.push(block = { at: null, via: null });
      if (section === "text") texts.push("");
      continue;
    }
    if (section === "ask") {
      const [ts, n, state] = raw.split("\t");
      if (ts && at(ts) !== null) out.asks.push({ at: at(ts), n, state });
    } else if (section === "ruling") {
      const m = raw.match(/^(at|via)=(.*)$/);
      if (m) block[m[1]] = m[1] === "at" ? at(m[2]) : m[2];
    } else if (section === "text") texts[texts.length - 1] += raw + "\n";
    else if (section === "files" && raw.trim()) out.files.push(raw.trim());
  }
  texts.forEach((t, i) => { if (out.rulings[i]) out.rulings[i].text = cut(t, 300); });
  return out;
}
