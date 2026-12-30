// The reader of cockpit/schema.json v1. Nothing here draws and nothing imports
// the app, so it runs under plain node against the contract's own table,
// cockpit/fixtures/index.json (state.test.mjs). A field it does not know is
// ignored; a field it reads that is missing or mistyped makes the file dead —
// except the ones an older writer may omit (subagents, rules.no_progress_after_ms).
import { modelLabel } from "./label.js";

// The contract's two ages (x-state-classes): older than the first the file is
// stale, older than the second it is dead and its rows are not drawn.
const STALE_AFTER = 15000;
const MAX_AGE = 60000;
// The contract's ceiling: a file over 1 MiB is dead. Counted in characters here
// because the file arrives decoded, so it is the same number for ASCII state.
const MAX_BYTES = 1048576;

const ATTENTION = new Set(["challenge", "ask", "blocked", "report", "working", "idle", "gone"]);
const SUB_STATE = new Set(["running", "done", "stale"]);
export const READ_SAYS = "will READ it: enters its transcript";
// The kinds of ask this reader draws. A row with another kind (a writer newer than the reader) is skipped, row by row:
// it must not make the whole file dead (an old reader met `secret` before it knew it).
const ASK_KINDS = new Set(["ask", "challenge", "secret"]);

const isMs = (x) => typeof x === "number" && Number.isFinite(x) && x >= 0;
const isStr = (x) => typeof x === "string";
const orNull = (f) => (x) => x === null || f(x);
const isObj = (x) => x !== null && typeof x === "object" && !Array.isArray(x);

// Why the folder cannot be read, in the person's words. The app lets a mod read only under its own home, after symlinks
// are resolved, and nothing in `mod.json` widens that (measured 2026-11-10: `capabilities.fs.read` there is ignored), so the
// host's "outside every granted read root" says where to put the folder, not what the app allows.
export const folderError = (e, home) =>
  /outside every granted/.test(String(e))
    ? `no state folder: the app reads files only under its own home (${home}), links resolved; put the work root's .cockpit there (${e})`
    : `no state folder: ${e}`;

// Text drawn by the panel goes through here: a control character or an escape
// sequence (a report summary or a brief's title can carry one) makes the engine
// refuse the whole tree.
export const scrub = (text) =>
  String(text)
    .replace(/\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b[@-_]/g, " ")
    .replace(/[\x00-\x1f\x7f-\x9f]/g, " ")
    .replace(/ {2,}/g, " ")
    .trim();

export const cut = (text, max) => {
  const t = scrub(text);
  return t.length <= max ? t : `${t.slice(0, max - 1)}…`;
};

// The END of a long text (a refusal's deciding line is usually its last), scrubbed.
export const lastOf = (text, max) => {
  const t = scrub(text);
  return t.length <= max ? t : `…${t.slice(-(max - 1))}`;
};

// The app's own terminal for an executor's pane id, or null. Executors live in the TUI
// `herdr server` (ids like `w1:p11`) which the app cannot reach (docs/internal-limitations.md L29);
// only an executor started in the app's core (`hc`, id = HC_TERMINAL_ID) matches.
export const terminalFor = (pane, terminals) => terminals.find((x) => x.address === pane)?.address ?? null;

// The lane a brainer's rows belong to: the state carries it per row (`project`),
// so a brainer that dispatched across lanes is named by all of them.
export const laneOf = (rows) => [...new Set(rows.map((r) => r.project))].sort().join(", ");

// The name of a brainer's section: the lane the writer was opened for (`lane`, which `bin/brain`
// hands it), else the lanes of its rows (a file from a writer older than the field), else its pane id.
export const brainerLane = (state) =>
  (isStr(state.lane) && state.lane.trim() !== "" ? state.lane.trim() : "") || laneOf(state.rows) || state.invoker_pane;

// A duration the way a person reads it: `41m`, `3h12m`, `2d4h`; under a minute, seconds.
export function dur(ms) {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h${String(m % 60).padStart(2, "0")}m`;
  return `${Math.floor(h / 24)}d${h % 24}h`;
}

// Tokens the way the task's second line writes them: 900, 158k, 1.2M.
function tokensText(n) {
  return n >= 1000000 ? `${(n / 1000000).toFixed(1).replace(/\.0$/, "")}M` : n >= 1000 ? `${Math.round(n / 1000)}k` : `${n}`;
}

function okSub(x) {
  return isObj(x) && isStr(x.type) && isStr(x.description) && orNull(isStr)(x.model) &&
    SUB_STATE.has(x.state) && isMs(x.started_ms) && isMs(x.last_ms);
}

// One row: the fields this reader draws or reasons about, each present and right.
function okRow(r) {
  return isObj(r) &&
    isStr(r.id) && isStr(r.project) && isStr(r.task) && orNull(isStr)(r.title) &&
    isStr(r.vendor) && orNull(isStr)(r.model) && orNull(isStr)(r.effort) &&
    ["idle", "working", "unknown"].includes(r.agent_status) &&
    ATTENTION.has(r.attention) && orNull(isMs)(r.attention_since) && isMs(r.dispatched_at) &&
    orNull(isMs)(r.turn_started_at) && orNull(isMs)(r.last_progress_at) &&
    orNull((c) => isMs(c.count) && orNull(isMs)(c.last_at))(r.commits) &&
    orNull((g) => isStr(g.what) && orNull(isMs)(g.since))(r.gate) &&
    orNull(isStr)(r.children_running) &&
    isObj(r.ctx) && orNull(isMs)(r.ctx.pct) && orNull(isMs)(r.ctx.tokens) &&
    isObj(r.rulings_pending) && isMs(r.rulings_pending.count) && orNull(isMs)(r.rulings_pending.oldest_at) &&
    orNull((p) => ["done", "blocked"].includes(p.status) && ["delivered", "undelivered", "unconfirmed"].includes(p.state) &&
      isMs(p.at) && isStr(p.summary))(r.report) &&
    orNull((a) => isStr(a.kind) && isStr(a.seq) &&
      ["delivered", "undelivered"].includes(a.state) && orNull(isStr)(a.pending_reply) &&
      (a.secret === undefined || (isObj(a.secret) && isStr(a.secret.name) && typeof a.secret.read === "boolean" && (a.secret.why === undefined || isStr(a.secret.why)))))(r.ask) &&
    (r.left === undefined || (Array.isArray(r.left) && r.left.every((e) => isObj(e) && isStr(e.name) && isStr(e.what) && isStr(e.at) && (e.seen === undefined || typeof e.seen === "boolean")))) &&
    (r.subagents === undefined || (Array.isArray(r.subagents) && r.subagents.every(okSub))) &&
    (r.review_of === undefined || r.review_of === null || (isObj(r.review_of) && isStr(r.review_of.project) && isStr(r.review_of.task) && isStr(r.review_of.sha)));
}

// One state file's text → its document, or null when a reader treats it as dead.
// A missing file is the caller's null.
export function parseState(text) {
  if (typeof text !== "string" || text.length > MAX_BYTES) return null;
  let s;
  try {
    s = JSON.parse(text);
  } catch {
    return null;
  }
  if (!isObj(s) || s.schema !== 1) return null;
  if (!isMs(s.generated_at) || !isStr(s.invoker_pane)) return null;
  if (!(s.lane === undefined || orNull(isStr)(s.lane))) return null;
  if (!isObj(s.herdr) || typeof s.herdr.ok !== "boolean") return null;
  const t = s.totals;
  if (!isObj(t)) return null;
  for (const k of ["executors", "omitted", "working", "idle", "asks", "reports", "blocked", "challenges", "rulings_pending"]) {
    if (!isMs(t[k])) return null;
  }
  const r = s.rules;
  // A file from a writer older than the field is still fresh (fixtures/index.json,
  // fresh-older-writer.json): without the threshold nothing is marked stalled.
  if (!isObj(r) || !(r.no_progress_after_ms === undefined || isMs(r.no_progress_after_ms))) return null;
  if (!isObj(r.cut) || typeof r.cut.running !== "boolean" || !orNull(isStr)(r.cut.holder)) return null;
  if (s.vault_requests !== undefined && (!isStr(s.lane) || !Array.isArray(s.vault_requests) ||
    !s.vault_requests.every((x) => isObj(x) && isStr(x.name) && isStr(x.why) && isMs(x.at) &&
      (x.request_id === undefined || (isStr(x.request_id) && x.request_id !== "")) &&
      ((x.notice === undefined && x.state === undefined) ||
        (["pending", "uncertain"].includes(x.notice) && ["given", "declined"].includes(x.state)))))) return null;
  const e = s.escalations;
  if (e !== undefined && (!isObj(e) || !orNull(isStr)(e.error) || !Array.isArray(e.items) ||
    !e.items.every((x) => isObj(x) && isStr(x.id) && isStr(x.ref) && isMs(x.at)))) return null;
  if (!Array.isArray(s.rows)) return null;
  const rows = s.rows.filter((r) => !(isObj(r) && isObj(r.ask) && isStr(r.ask.kind) && !ASK_KINDS.has(r.ask.kind)));
  return rows.every(okRow) ? { ...s, rows } : null;
}

// The one threshold of the "no progress" mark, or Infinity when the file predates it.
export const noProgressAfterMs = (state) =>
  isMs(state?.rules?.no_progress_after_ms) ? state.rules.no_progress_after_ms : Infinity;

// The contract's own classification, first match wins. `rows` is what the panel
// draws: none for a dead file, a down herdr, or a missing one.
export function classify(state, now, unread = false) {
  if (state === null) return { cls: "dead", why: "no state file", rows: [] };
  const age = now - state.generated_at;
  if (age < 0) return { cls: "dead", age, why: "the writer's clock is ahead", rows: [] };
  if (age > MAX_AGE) return { cls: "dead", age, why: `last ${dur(age)} ago`, rows: [] };
  if (age > STALE_AFTER || unread) return { cls: "stale", age, rows: state.rows };
  if (!state.herdr.ok) return { cls: "herdr-down", age, why: cut(state.herdr.error ?? "no reason given", 80), rows: [] };
  return { cls: "fresh", age, rows: state.rows };
}

// The status at a row's top right: how long it has held its state. The mark beside it already says working (`20m · turn 4m`);
// any other state keeps its word.
export function statusText(r, now) {
  if (r.attention === "working") {
    // A parent woken by a child starts a new turn every wake; while a subagent runs, its own age is the work's age.
    const running = (r.subagents ?? []).filter((x) => x.state === "running" && Number.isFinite(x.started_ms));
    const child = running.length > 0 ? Math.min(...running.map((x) => x.started_ms)) : null;
    const clock = child !== null ? ` · subagent ${dur(now - child)}` : r.turn_started_at === null ? "" : ` · turn ${dur(now - r.turn_started_at)}`;
    return `${dur(now - r.dispatched_at)}${clock}`;
  }
  const label = r.attention === "report" ? "reported" : r.attention;
  const since = r.report !== null ? r.report.at : r.attention_since;
  return `${label}${since === null ? "" : ` ${dur(now - since)}`}`;
}

// The brief's title under the task's name, or null when it only repeats the name
// (a brief without a heading of its own is titled `Brief: <task>`).
export function titleOf(r) {
  const title = r.title?.trim();
  if (!title) return null;
  const bare = title.replace(/^brief:\s*/i, "");
  return bare === r.task ? null : title;
}

// The model as an id (`claude-sonnet-5-5`, `openai/gpt-5.6-sol`), or null: hw writes null when it read
// none, and a sentence where it has no reader ("n/a — hw has no model reader"); neither is a model to draw.
export const modelOf = (r) => (typeof r.model === "string" && /^[\w.@:/[\]-]{1,64}$/.test(r.model) ? r.model : null);

// Pane → verified model and executor identity. Only a complete inventory establishes that a missing row is gone.
// Prefer a fresh snapshot to a stale one, then the newest if two writers name the same pane.
export function modelsByPane(prev, groups) {
  const out = Object.create(null);
  const live = groups.filter((g) => g.cls === "fresh" || g.cls === "stale");
  live.sort((a, b) => Number(b.cls === "fresh") - Number(a.cls === "fresh") || a.age - b.age);
  for (const g of live) for (const r of g.rows) {
    if (!r.pane || Object.hasOwn(out, r.pane)) continue;
    if (r.attention === "gone") { out[r.pane] = null; continue; }
    if (!r.run) continue;
    const { project, task, run } = r;
    const { file } = g.state;
    const key = JSON.stringify([file, g.state.invoker_pane, project, task, run, r.task_n]);
    const id = modelOf(r) ?? (prev[r.pane]?.key === key ? prev[r.pane].id : null);
    out[r.pane] = id === null ? null : { key, id, project, task, run, file, until: g.state.generated_at + MAX_AGE };
  }
  // A capped or failed inventory cannot disprove its omitted rows. Keep the original expiry and live label check.
  const incomplete = new Set(groups.filter((g) => g.cls !== "dead" && (!g.state.herdr.ok || g.state.totals.omitted > 0)).map((g) => g.state.file));
  for (const [pane, model] of Object.entries(prev)) {
    if (model && incomplete.has(model.file) && !Object.hasOwn(out, pane)) out[pane] = model;
  }
  return out;
}

export const tabOrg = (tab) => tab ?? "personal";

// The writer's own lane identifies its tab. Older snapshots may infer it only from agreeing rows.
// Scope rows too: a writer may dispatch across lanes. Never guess when the map is not ready.
export function inTab(states, lanes, tab) {
  const want = tabOrg(tab);
  return states.flatMap((state) => {
    const lane = state.lane?.trim();
    const belongs = (r) => lanes?.[r.project] === want;
    if (lane ? lanes?.[lane] !== want : state.rows.length === 0 || !state.rows.every(belongs)) return [];
    const rows = state.rows.filter(belongs);
    if (rows.length === state.rows.length && state.totals.omitted === 0) return [state];
    const count = (what) => rows.filter((r) => r.attention === what).length;
    return [{ ...state, rows, totals: { executors: rows.length, omitted: 0, working: count("working"), idle: count("idle"),
      asks: count("ask"), reports: count("report"), blocked: count("blocked"), challenges: count("challenge"),
      rulings_pending: rows.reduce((n, r) => n + r.rulings_pending.count, 0) } }];
  });
}

export const plural = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;

// A task's second line: `Sonnet 5.6 · medium · 158k · 2 commits`. The model name already says who runs, so the
// vendor is not drawn here (in the tooltip everywhere); an unknown field is left out.
export function metaText(r) {
  return [modelLabel(modelOf(r)), r.effort, r.ctx.tokens === null ? "ctx n/a" : tokensText(r.ctx.tokens),
    !r.commits ? null : plural(r.commits.count, "commit")]
    .filter((x) => x !== null && x !== undefined && x !== "").join(" · ");
}

// What the second line rounds off, for its tooltip: the vendor, the model's id, the context percent and the age of the last commit.
export function metaDetail(r, now) {
  return [r.vendor, modelOf(r), r.ctx.pct === null ? null : `context ${Math.round(r.ctx.pct)}%`,
    r.commits?.last_at ? `last commit ${dur(now - r.commits.last_at)} ago` : null]
    .filter((x) => x !== null && x !== undefined && x !== "").join(" · ");
}

// What else runs for the task, on a line of its own when there is any: the suite, the children it waits on.
export function progressText(r, now) {
  const parts = [];
  if (r.gate !== null) parts.push(`gate ${cut(r.gate.what, 40)}${r.gate.since === null ? "" : ` ${dur(now - r.gate.since)}`}`);
  if (r.children_running !== null) parts.push(`children: ${r.children_running}`);
  return parts.length === 0 ? null : cut(parts.join(" · "), 200);
}

// What waits on the brainer, one reason each; empty when nothing does.
export function attentionParts(r, now, thresholdMs) {
  const parts = [];
  if (r.attention === "working" && r.last_progress_at !== null && now - r.last_progress_at > thresholdMs) {
    parts.push(`no progress ${dur(now - r.last_progress_at)}`);
  }
  if (r.rulings_pending.count > 0) {
    parts.push(`${r.rulings_pending.count} ruling queued${r.rulings_pending.oldest_at === null ? "" : ` ${dur(now - r.rulings_pending.oldest_at)}`}`);
  }
  if (r.ask !== null && r.ask !== undefined) {
    parts.push(`${r.ask.kind} ${r.ask.seq} ${r.ask.state === "delivered" ? "unanswered" : "undelivered"}`);
    if (r.ask.secret?.read === true) parts.push(READ_SAYS); // the agent will see the value: the person is told where they decide
  }
  const left = leftOf(r).length;
  if (left > 0) parts.push(`${left} left for you`);
  if (r.report !== null && r.report.status === "blocked") parts.push(`blocked: ${cut(r.report.summary, 200)}`);
  if (r.report !== null && r.report.state === "undelivered") parts.push("report undelivered");
  if (r.report !== null && r.report.state === "unconfirmed") parts.push("delivery unconfirmed");
  return parts;
}

// A subagent's line: what it does (its type when it has no description), then its model and, until it is done, its age or its silence.
export function subagentParts(x, now) {
  const when = x.state === "running" ? dur(now - x.started_ms) : x.state === "stale" ? `stale ${dur(now - x.last_ms)}` : null;
  return { title: cut(x.description, 120) || cut(x.type, 60), side: [modelLabel(modelOf(x)), when].filter((p) => p !== null).join(" · "),
    hint: [cut(x.type, 60), modelOf(x)].filter(Boolean).join(" · ") };
}

// ---- the attention queue, the context meter and the state filter ----

const WAITS = new Set(["challenge", "ask", "blocked", "report", "escalated"]);

// Assignment attention has no executor, run, or action target.
export const escalationRows = (state) => (state?.escalations?.items ?? []).map((e) => ({
  id: `escalated:${state.lane}:${e.id}`, project: state.lane, task: e.id,
  attention: "escalated", attention_since: e.at, escalation: e,
}));

// These rows exist only in the attention queue: no executor task or hold to act on.
const vaultRows = (state) => (state?.vault_requests ?? []).map((e) => ({
  id: `vault:${state.lane}:${e.name}`, project: state.lane, task: e.name, pane: state.invoker_pane,
  attention: "ask", attention_since: e.at, ask: { kind: "secret", secret: e }, vault: true,
}));

// What an agent left for the person: [{ name, what, at, seen }], [] when the writer sent none. A looked-at value (`seen`) stays
// offered until `hw done` (OLD: the writer dropped it, and its Look vanished from the row).
export const leftOf = (r) => (Array.isArray(r.left) ? r.left : []);
// A report the brainer already admitted (the done marker: report.state "delivered") is the brainer's to read, not the person's:
// it stays in the lane list as `reported` with its Done, but it is not in the queue.
const admitted = (r) => r.attention === "report" && r.report?.state === "delivered";
const waits = (r) => WAITS.has(r.attention) && !admitted(r);
export const waitsOnPerson = (r) => waits(r) || leftOf(r).length > 0;
// The word beside a queue entry's project: what it waits for. A row that only has something left for the person says `left`.
// A row that is in the queue only for that (the executor is still working or idle) is `onlyLeft`.
export const onlyLeft = (r) => !waits(r) && leftOf(r).length > 0;
const vaultNotice = (r) => r.vault ? r.ask?.secret?.notice : undefined;
export const vaultNoticeLabel = (r) => {
  const notice = vaultNotice(r);
  if (notice !== undefined) return `${r.ask.secret.state === "given" ? "Saved" : "Declined"}, notice ${notice}`;
};
export const waitWord = (r) => vaultNoticeLabel(r) ??
  (r.ask?.kind === "secret" ? "secret" : waits(r) ? (r.attention === "report" ? "reported" : r.attention) : "left");

// Since when a row has held its state; null when nothing says.
export const heldSince = (r) => (r.attention === "working" ? r.dispatched_at : r.report?.at ?? r.attention_since ?? r.dispatched_at);

// A queue row's level, by fact and not by age: `stop` — the executor ended its turn and waits on the person (blocked, a challenge,
// a secret asked, any other kind the queue keeps); `left` — something was left for the person and the executor keeps working.
export const queueTier = (r) => (onlyLeft(r) ? "left" : "stop");
const TIER_RANK = { stop: 0, left: 1 };

// What needs the person, across brainers: what stopped on them first, then what was left for them; oldest first inside a level
// (ties by task so the order never jumps). `rows`: [{ row, ... }] or plain rows; returns the same items sorted.
export function waitingQueue(items, rowOf = (x) => x) {
  return items.filter((x) => waitsOnPerson(rowOf(x)))
    .sort((a, b) => TIER_RANK[queueTier(rowOf(a))] - TIER_RANK[queueTier(rowOf(b))] ||
      (heldSince(rowOf(a)) ?? Infinity) - (heldSince(rowOf(b)) ?? Infinity) || rowOf(a).task.localeCompare(rowOf(b).task));
}

export function attentionQueue(groups) {
  const laneRows = new Map(groups.filter((g) => g.cls === "fresh" || g.cls === "herdr-down")
    .flatMap((g) => [...escalationRows(g.state), ...vaultRows(g.state)]).map((r) => [r.id, r]));
  return waitingQueue([...groups.filter((g) => g.cls === "fresh").flatMap((g) => g.rows), ...laneRows.values()]);
}

// The queue block's title: what waits, counted the way a person reads it, as [{ text, stop }] (`stop`: it stopped on the person;
// C colors those). A secret asked is not an ask to answer (it has no Reply: a person gives the value), and a value left for the
// person counts once per entry.
export function queueTitleParts(rows) {
  const n = (f) => rows.filter(f).length;
  const s = (k) => (k === 1 ? "" : "s");
  return [
    [n((r) => r.attention === "report" && waits(r)), (k) => `${k} report${s(k)} to read`],
    [n((r) => r.attention === "ask" && r.ask?.kind !== "secret"), (k) => `${k} ask${s(k)} to answer`],
    [n((r) => r.ask?.kind === "secret" && vaultNotice(r) === undefined), (k) => `${k} secret${s(k)} asked`],
    [n((r) => vaultNotice(r) === "pending"), (k) => `${k} notice${s(k)} pending`],
    [n((r) => vaultNotice(r) === "uncertain"), (k) => `${k} notice${s(k)} uncertain`],
    [n((r) => r.attention === "challenge"), (k) => `${k} challenge${s(k)} to rule`],
    [n((r) => r.attention === "blocked"), (k) => `${k} blocked`],
    [n((r) => r.attention === "escalated"), (k) => `${k} escalated`],
    [rows.reduce((k, r) => k + leftOf(r).length, 0), (k) => `${k} left for you`, false],
  ].filter(([k]) => k > 0).map(([k, say, stop = true]) => ({ text: say(k), stop }));
}
export const queueTitle = (rows) => queueTitleParts(rows).map((p) => p.text).join(" · ");

// The queue's rows as items, in their order: reviews of one build (`review_of`, from the run's receipt; never the task's name,
// which hw cuts and which can be another task's stem) go under one group, `{ build, reviews, rows }`, standing where its first
// member stands, with the build's own row first when it waits too. A build with one review and no row of its own is no group.
// Any other row is a loose `{ row }`. Every item carries its `tier` (a group: `stop` when any of its rows stopped).
export function queueGroups(rows) {
  const of = (r) => (isObj(r.review_of) ? `${r.review_of.project}/${r.review_of.task}` : null);
  const self = (r) => `${r.project}/${r.task}`;
  const reviews = new Map();
  for (const r of rows) if (of(r) !== null) (reviews.get(of(r)) ?? reviews.set(of(r), []).get(of(r))).push(r);
  const groups = new Map();
  for (const [k, rs] of reviews) {
    const build = rows.find((r) => !r.escalation && of(r) === null && self(r) === k);
    const kids = build === undefined ? rs : [build, ...rs];
    if (kids.length > 1) groups.set(k, { build: rs[0].review_of, reviews: rs.length, rows: kids, tier: kids.some((r) => queueTier(r) === "stop") ? "stop" : "left" });
  }
  const out = [];
  const placed = new Set();
  for (const r of rows) {
    const k = of(r) ?? self(r);
    if (r.escalation || !groups.has(k)) out.push({ row: r, tier: queueTier(r) });
    else if (!placed.has(k)) { placed.add(k); out.push(groups.get(k)); }
  }
  return out;
}
// A review's name under its build: `review <sha7>`, or `review-at <sha7>` for a review cut at a given head.
export const reviewLabel = (r) => `${/-review-at-/.test(r.task) ? "review-at" : "review"} ${r.review_of.sha.slice(0, 7)}`;

// The queue block's fold, kept by the app across restarts: { folded, seen, expanded } where `seen` is the ids the person has
// been shown and `expanded` that they unfolded the rows past the cut («+N más»). A row not in `seen` is news, and news reopens
// a folded block; folding resets `expanded`. A saved { folded, seen } (before `expanded`) loads as not expanded. Returns the
// next state and whether it differs from `saved` (the caller writes only then).
export function queueFold(saved, ids) {
  const was = saved !== null && typeof saved === "object" && Array.isArray(saved.seen) ? saved : { folded: false, seen: [] };
  const known = new Set(was.seen);
  const fresh = ids.some((id) => !known.has(id));
  const folded = was.folded === true && !fresh;
  const next = { folded, seen: [...ids].sort(), expanded: !folded && was.expanded === true };
  const same = next.folded === (was.folded === true) && next.expanded === (was.expanded === true) &&
    JSON.stringify(next.seen) === JSON.stringify([...was.seen].sort());
  return { state: next, changed: !same };
}

// A full 40-hex commit id as its first 7 (display only: the row's wrap broke a long id across lines).
export const shortShas = (text) => text.replace(/\b([0-9a-f]{7})[0-9a-f]{33}\b/g, "$1");

// A report's summary line, or null when there is nothing to say: empty, a blocked report (its own line says
// it) or just "Done", which the status already told.
export function summaryText(r) {
  const s = r.report?.summary?.trim() ?? "";
  if (r.report === null || r.report === undefined || r.report.status === "blocked" || s === "") return null;
  return /^done[.!\s]*$/i.test(s) ? null : r.report.summary;
}

// The meter's band for a context percent: null when unknown, then quiet < 60 <= mid < 80 <= warn < 90 <= alarm.
export const CTX_WARN = 80;
export const CTX_ALARM = 90;
export const CTX_QUIET = 60;
export function ctxLevel(pct) {
  if (typeof pct !== "number" || !Number.isFinite(pct)) return null;
  return pct >= CTX_ALARM ? "alarm" : pct >= CTX_WARN ? "warn" : pct >= CTX_QUIET ? "mid" : "quiet";
}

// The filter's choices and what each keeps. `done`: a report that finished (a blocked one needs you).
export const FILTERS = [{ id: "all", label: "all" }, { id: "needs", label: "needs you", none: "Nothing needs you." },
  { id: "working", label: "working", none: "Nothing working." }, { id: "done", label: "done", none: "Nothing done." }];
export const filterId = (x) => (FILTERS.some((f) => f.id === x) ? x : "all");
export function keeps(filter, r) {
  switch (filterId(filter)) {
    case "needs": return waits(r);
    case "working": return r.attention === "working";
    case "done": return r.attention === "report" && r.report?.status !== "blocked";
    default: return true;
  }
}
