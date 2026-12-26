// The runs hw already recorded, as the History panel lists them. Every run leaves a
// `.hw/<run>/receipt.jsonl` beside its worktree (`work/<lane>/<task>`, then `archive/<lane>/<task>`
// once reaped); nothing here writes, and no transcript is read in this file. Plain functions and
// the shell scripts the mod runs through `exec`, so runs.test.mjs checks them under node.

// One call for every receipt under the roots (listArgs): per run, its first and last line's time, the
// report's time and the few keys the list needs. A line that is not json is skipped, never fatal.
export const LIST_SCRIPT = `for r in "$@"; do
  case "$r" in
    lane:*) for f in "\${r#lane:}"/*/.hw/*/receipt.jsonl; do [ -f "$f" ] && printf '%s\\0' "$f"; done ;;
    *) for f in "$r"/*/*/.hw/*/receipt.jsonl; do [ -f "$f" ] && printf '%s\\0' "$f"; done ;;
  esac
done | xargs -0 jq -R -n -c '
  [inputs | {f: input_filename, j: (fromjson? // null)} | select(.j != null and (.j.key | type) == "string")
    | {f, key: .j.key, value: .j.value, at: .j.at}]
  | group_by(.f)[]
  | {f: .[0].f, start: (map(.at) | min), end: (map(.at) | max),
     reportAt: ([.[] | select(.key == "report_status") | .at] | first),
     kv: (map({(.key): .value}) | add
          | {branch, review_base, model_running, session_id, session_vendor, worktree, report_status, report_summary})}'`;

/** The arguments LIST_SCRIPT takes: work/ and archive/ hold `<lane>/<task>/.hw/<run>`, a lane's own root holds `<task>/.hw/<run>`.
 *  Globs at those depths, as hw's sweep does, never a walk: a worktree is a whole checkout. */
export const listArgs = (roots) => [roots.work, roots.archive, ...(roots.lanes ?? []).map((l) => `lane:${l.path}`)];

// The value of each named variable, "NAME<TAB>value" per line: hw honours a lane's `checkout_var` over its `checkout`
// (core/internal/lanes/lanes.go `checkout`), and the app's own environment is not the shell's.
export const ENV_SCRIPT = `for v in "$@"; do printf '%s\\t%s\\n' "$v" "$(printenv "$v")"; done`;

/** The folders besides work/ and archive/ where hw keeps a lane's worktrees, and so its `.hw` runs, resolved as hw does
 *  (core/internal/lanes/lanes.go `lanePath`, core/sweep.go `hwRunDirs`): the lane's `worktree_root` from projects.json with {checkout}
 *  (its `checkout_var` from `env` first, else `checkout`), {work}, {lane} and {brain} filled and `~` as the home. A root under
 *  work/ is the work scan's already. `prefix`: what the lane's `worktree` template puts before {task} in the folder's name
 *  (website: `task-`). No `sweep` filter: that flag is about closing panes, not about what happened. */
export function laneRoots(table, { home, work, brain, env = {} }) {
  const out = [];
  const fill = (s, vars) => Object.entries(vars).reduce((x, [k, v]) => x.split(`{${k}}`).join(v), s).replace(/^~(?=\/|$)/, home);
  for (const [lane, l] of Object.entries(table?.lanes ?? {})) {
    if (typeof l?.worktree_root !== "string" || !l.worktree_root) continue;
    const checkout = (l.checkout_var && env[l.checkout_var]) || (typeof l.checkout === "string" ? fill(l.checkout, { brain }) : "");
    const path = fill(l.worktree_root, { checkout, work, lane, brain }).replace(/\/+$/, "");
    if (!path.startsWith("/") || path.includes("{") || path === work || path.startsWith(work + "/")) continue;
    const tail = String(l.worktree ?? "").split("/").pop();
    const at = tail.indexOf("{task}");
    out.push({ lane, path, prefix: at > 0 ? tail.slice(0, at) : "" });
  }
  return out;
}

// Commits per run, one call: 5 arguments each — id, repo, base, refA, refB. The first ref that
// resolves counts base..ref; an empty count is "unknown", never 0.
export const COMMITS_SCRIPT = `while [ "$#" -ge 5 ]; do
  n=; if [ -n "$3" ]; then n=$(git -C "$2" rev-list --count "$3..$4" 2>/dev/null) || n=$(git -C "$2" rev-list --count "$3..$5" 2>/dev/null) || n=; fi
  printf '%s\\t%s\\n' "$1" "$n"; shift 5
done`;

const LANE_PATH = /^([^/]+)\/\.hw\/([^/]+)\/receipt\.jsonl$/;
const PATH = /\/([^/]+)\/([^/]+)\/\.hw\/([^/]+)\/receipt\.jsonl$/;
const ms = (iso) => { const t = Date.parse(iso); return Number.isFinite(t) ? t : null; };

/** "done", "blocked", or "closed unreported": a run that never reported is read off its receipt, not guessed. */
export const outcomeOf = (status) => (status === "done" || status === "blocked" ? status : "closed unreported");
/** The mark kind `tokens.js` draws for an outcome. */
export const kindOfOutcome = (outcome) => (outcome === "done" ? "waits" : outcome === "blocked" ? "blocked" : "idle");

/** The model as a person reads it: no provider, no `claude-` prefix, none when hw read none. */
export function modelName(m) {
  if (typeof m !== "string" || !m.trim() || /^n\/a|^null$/i.test(m.trim())) return null;
  return m.trim().split("/").pop().replace(/^claude-/, "");
}

/** jq's lines (LIST_SCRIPT) as runs, newest first. `roots`: {work, archive, lanes: laneRoots(…)}, absolute paths. */
export function parseRuns(stdout, roots) {
  const runs = [];
  for (const raw of String(stdout).split("\n")) {
    let r;
    try { r = JSON.parse(raw); } catch { continue; }
    const f = String(r?.f ?? "");
    const start = ms(r?.start);
    // A lane's own root first: its folder is `<root>/<prefix><task>`, and its lane is the table's key, not a path part.
    const own = (roots?.lanes ?? []).find((l) => f.startsWith(l.path + "/"));
    const m = own ? f.slice(own.path.length + 1).match(LANE_PATH) : f.match(PATH);
    if (!m || start === null) continue;
    const lane = own ? own.lane : m[1];
    const task = own ? (m[1].startsWith(own.prefix) ? m[1].slice(own.prefix.length) : m[1]) : m[2];
    const run = own ? m[2] : m[3];
    const kv = r.kv ?? {};
    const dir = r.f.replace(/\/\.hw\/[^/]+\/receipt\.jsonl$/, "");
    const end = ms(r.reportAt) ?? ms(r.end) ?? start;
    runs.push({
      id: `${lane}/${task}/${run}`, lane, task, run,
      source: roots?.archive && r.f.startsWith(roots.archive + "/") ? "archive" : "work",
      dir, runDir: r.f.replace(/\/receipt\.jsonl$/, ""),
      start, end, outcome: outcomeOf(kv.report_status), reported: typeof kv.report_status === "string",
      summary: typeof kv.report_summary === "string" ? kv.report_summary : "",
      model: modelName(kv.model_running), vendor: typeof kv.session_vendor === "string" ? kv.session_vendor : null,
      sessionId: typeof kv.session_id === "string" ? kv.session_id : null,
      worktree: typeof kv.worktree === "string" ? kv.worktree : null,
      branch: typeof kv.branch === "string" ? kv.branch : `task/${task}`,
      base: typeof kv.review_base === "string" && /^[0-9a-f]{7,40}$/.test(kv.review_base) ? kv.review_base : null,
      commits: null,
    });
  }
  return runs.sort((a, b) => b.start - a.start);
}

/** A run still open in a pane is not history: no report, and a pane's folder is its worktree. */
export const finished = (run, liveFolders) => run.reported || !run.worktree || !liveFolders.has(run.worktree);

/** The arguments COMMITS_SCRIPT takes for these runs. A live worktree counts its own HEAD; an archived
 *  run counts the tag or ref the archive left in the main repo (`repo`). */
export function commitArgs(runs, repo) {
  const out = [];
  for (const r of runs) {
    if (r.source === "work") out.push(r.id, r.dir, r.base ?? "", "HEAD", `refs/heads/${r.branch}`);
    else out.push(r.id, repo, r.base ?? "", `refs/tags/archive/${r.branch}`, `refs/archive/${r.lane}/${r.task}`);
  }
  return out;
}

/** COMMITS_SCRIPT's lines as {id: count|null}. */
export function parseCommits(stdout) {
  const out = {};
  for (const line of String(stdout).split("\n")) {
    const [id, n] = line.split("\t");
    if (id) out[id] = /^\d+$/.test(n ?? "") ? Number(n) : null;
  }
  return out;
}

/** Newest first, as lanes: each lane's newest run orders the lanes. */
export function byLane(runs) {
  const lanes = new Map();
  for (const r of runs) {
    if (!lanes.has(r.lane)) lanes.set(r.lane, []);
    lanes.get(r.lane).push(r);
  }
  return [...lanes].map(([lane, rows]) => ({ lane, rows })).sort((a, b) => b.rows[0].start - a.rows[0].start);
}

/** How long a run took: 42s, 7m, 2h 05m. "—" when it has no span (a run closed in its first second). */
export function duration(run) {
  const s = Math.round((run.end - run.start) / 1000);
  if (!(s > 0)) return "—";
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.round(s / 60)}m`;
  return `${Math.floor(s / 3600)}h ${String(Math.round((s % 3600) / 60) % 60).padStart(2, "0")}m`;
}

// How long ago, one format from minutes to years, as the Issues panel says it (5d, 2mo, 1y).
export function ago(at, now = Date.now()) {
  const s = Math.max(0, (now - at) / 1000);
  if (s < 60) return "now";
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  const d = s / 86400;
  if (d < 30) return `${Math.floor(d)}d`;
  const mo = Math.floor(d / 30);
  return mo < 12 ? `${mo}mo` : `${Math.max(1, Math.floor(d / 365))}y`;
}

/** The second line of a row: outcome, duration, model, commits — each only when known. */
export const metaLine = (run) =>
  [run.outcome, duration(run), run.model, run.commits === null ? null : `${run.commits} ${run.commits === 1 ? "commit" : "commits"}`]
    .filter((x) => x && x !== "—").join(" · ");
