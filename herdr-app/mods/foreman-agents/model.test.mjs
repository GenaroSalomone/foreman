// rc1-app-live-qa F4: an executor's row in the Agents list shows its model, from the cockpit's own field. Run: node model.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { register } from "node:module";
import { test } from "node:test";
import { modelLabel } from "./label.js";
import { ClaudeSessions } from "./model.js";
for (const [id, pretty] of [
  ["claude-sonnet-5-5", "Sonnet 5.5"], ["claude-opus-5-5", "Opus 5.5"],
  ["anthropic/claude-sonnet-5-5", "Sonnet 5.5"], ["anthropic/claude-opus-5-5", "Opus 5.5"],
  ["gpt-6.2-sol", "GPT-6.2 Sol"], ["openai/gpt-6.2-sol", "GPT-6.2 Sol"],
  ["gpt-6.3-astra", "GPT-6.3 Astra"], ["openai-codex/gpt-6.3-astra", "GPT-6.3 Astra"],
  ["claude-opus-5-6", "Opus 5.6"], ["claude-sonnet-5-6[1m]", "Sonnet 5.6"], ["anthropic/claude-haiku-5-5", "Haiku 5.5"],
  ["claude-fable-6-10[1m]", "Fable 6.10"], ["claude-sonnet-4-20250514", "sonnet-4-20250514"],
  ["openai/gpt-5.6-sol", "gpt-5.6-sol"], ["vendor/constructor", "constructor"],
  ["openai/bad label", null], ["openai/id\n", null], ["openai/", null], [null, null],
]) assert.equal(modelLabel(id), pretty, String(id));

// Run both real mods with a recording host. The app's pane ids and core addresses deliberately differ.
function el() {
  const node = { kids: [] };
  const self = new Proxy(node, { get: (_n, k) => ({
    node, id: (id) => ((node.id = id), self), tooltip: (text) => ((node.tooltip = text), self),
    text_color: (color) => ((node.color = color), self), on_click: (fn) => ((node.click = fn), self),
    child: (x) => (node.kids.push(x), self), children: (xs) => (node.kids.push(...xs), self),
    when: (on, yes, no) => ((on ? yes : no)?.(self), self),
  })[k] ?? (k === "then" ? undefined : () => self) });
  return self;
}
const nodes = (x) => x?.node ? [x.node, ...x.node.kids.flatMap(nodes)] : [];
const store = new Map([["foreman.cockpit.filter", "all"],
  ["foreman.spaces.orgs", { s1: "personal", s2: "work" }],
  ["foreman.spaces.lanes", { demo: "personal", business: "work" }]]);
const files = new Map();
const records = new Map(), watchers = new Map(), livePids = new Map();
const watch = (dir) => new Promise((resolve) => {
  if (!watchers.has(dir)) watchers.set(dir, new Set());
  watchers.get(dir).add(resolve);
});
const setSession = (file, sessionId) => {
  records.set(file, JSON.stringify({ sessionId }));
  const dir = file.slice(0, file.lastIndexOf("/"));
  const pending = watchers.get(dir);
  watchers.delete(dir);
  for (const resolve of pending ?? []) resolve([file]);
};
const flush = () => new Promise(setImmediate);
const sidA = "a1111111-b222-c333-d444-e55555555555", sidB = "b2222222-c333-d444-e555-f66666666666";

async function verifiedFixture() {
  const dir = "/fixture/.claude-work/sessions", file = `${dir}/4242.json`;
  const terminal = { address: "t10", state: "live",
    labels: { label: "brain", hw_claude_brainer_session: JSON.stringify([sidA, file]) } };
  const terminals = new Map([[terminal.address, terminal]]);
  const f = { terminal, file, dir, pid: 4242, sid: sidA, pending: null, reads: 0, notices: 0 };
  const tracker = new ClaudeSessions({
    watchFolder: () => new Promise((resolve, reject) => { f.event = resolve; f.reject = reject; }),
    readTextFile: async () => {
      const sessionId = f.sid;
      f.reads++;
      if (f.pending) await f.pending;
      return JSON.stringify({ sessionId });
    },
    hc: async () => ({ code: 0, stdout: JSON.stringify({ ...terminal, pid: f.pid }) }),
  });
  const cx = { notify: () => { f.notices++; }, spawn: (fn) => fn(cx) };
  f.sync = () => tracker.sync(terminals, cx);
  f.refresh = () => tracker.refresh?.(cx);
  f.verified = () => tracker.verified(terminal.address);
  f.sync();
  await flush();
  assert.equal(f.verified(), terminal.labels.hw_claude_brainer_session);
  return f;
}

const held = (f) => {
  let release;
  f.pending = new Promise((resolve) => { release = resolve; });
  return release;
};

await test("one event for the PID record hides the prior model while re-reading is blocked", async () => {
  const f = await verifiedFixture();
  const release = held(f);
  f.sid = sidB;
  f.event([f.file]);
  await flush();
  try {
    assert.equal(f.reads, 2, "the replacement read is in flight");
    assert.equal(f.verified(), null, "one event revokes the badge without waiting for another read or event");
  } finally { release(); }
  await flush();
  assert.equal(f.verified(), null);
});

await test("an unrelated PID file event does not re-read or flicker the verified badge", async () => {
  const f = await verifiedFixture();
  const { reads, notices } = f;
  f.event([`${f.dir}/9000.json`]);
  await flush();
  assert.equal(f.verified(), f.terminal.labels.hw_claude_brainer_session);
  assert.equal(f.notices, notices);
  assert.equal(f.reads, reads, "unrelated paths do not invalidate this terminal's record");
  f.event([f.dir]); // A root batch signals overflow; the changed file is unknown.
  await flush();
  assert.equal(f.reads, reads + 1);
});

await test("the next refresh recovers a failed watch without a changed binding", async () => {
  const f = await verifiedFixture();
  f.reject(new Error("transient watch failure"));
  await flush();
  assert.equal(f.verified(), null, "a failed watch cannot leave a cached badge");
  f.sync();
  f.refresh();
  await flush();
  assert.equal(f.verified(), f.terminal.labels.hw_claude_brainer_session);
  f.sid = sidB;
  f.event([f.file]);
  await flush();
  assert.equal(f.verified(), null, "the recovered watch is actually armed");
});

await test("PID changes invalidate with no folder event, with or without a snapshot PID", async () => {
  const f = await verifiedFixture();
  f.terminal.pid = 4243;
  f.pid = 4243;
  f.sync();
  assert.equal(f.verified(), null, "a different snapshot PID revokes immediately");

  const fallback = await verifiedFixture();
  fallback.pid = 4243;
  fallback.refresh();
  await flush();
  assert.equal(fallback.verified(), null, "existing refresh checks hc even without a folder event or snapshot PID");
});

await test("a PID replaced while the record read is held gets no badge, with no snapshot PID or event", async () => {
  const f = await verifiedFixture();
  const release = held(f);
  f.event([f.file]);
  await flush();
  assert.equal(f.verified(), null);
  f.pid = 4243; // the snapshot omits PID and no file changes
  f.sync();
  release();
  await flush();
  assert.equal(f.verified(), null, "the identity is asked after the read, not before it");
});

await test("a valid read publishes although every refresh starts before it completes", async () => {
  const f = await verifiedFixture();
  let older = held(f);
  f.event([f.file]);
  await flush();
  assert.equal(f.verified(), null, "a real invalidation still revokes at once");
  const { reads } = f;
  for (let tick = 1; tick <= 3; tick++) {
    const newer = held(f);
    f.refresh();
    await flush();
    older();
    await flush();
    assert.equal(f.verified(), f.terminal.labels.hw_claude_brainer_session, `tick ${tick} did not supersede the read`);
    older = newer;
  }
  assert.equal(f.reads, reads + 1, "a refresh joins the check in flight and starts one when none is");
  f.sid = sidB;
  f.event([f.file]);
  await flush();
  assert.equal(f.verified(), null, "an event revokes while a refresh check is in flight");
  assert.equal(f.reads, reads + 2, "and starts its own read instead of joining the stale one");
  older();
  await flush();
  assert.equal(f.verified(), null, "the refresh read of A that raced the switch cannot restore it");
});

await test("a superseded check cannot overwrite the current one, whichever completes last", async () => {
  for (const [first, second, expected] of [[sidA, sidB, false], [sidB, sidA, true]]) {
    const f = await verifiedFixture();
    const want = expected ? f.terminal.labels.hw_claude_brainer_session : null;
    f.sid = first;
    const stale = held(f);
    f.event([f.file]);
    await flush();
    f.sid = second;
    const current = held(f);
    f.event([f.file]);
    await flush();
    f.sid = sidA;
    current();
    await flush();
    assert.equal(f.verified(), want);
    stale();
    await flush();
    assert.equal(f.verified(), want, "the stale completion arrives last and changes nothing");
  }
});

let delayRecord;
let folderFails = false;
globalThis.modelFS = { readdir: async (dir) => {
  if (dir !== "/fixture") return [];
  if (folderFails) throw new Error("temporary directory read error");
  return [...files.keys()];
} };
const agents = ["t8", "t5", "t9"].map((address) => ({ address, pane: `adopt:p:${address}`, app: address === "t5" ? "claude-code" : "pi",
  space: "s1", space_name: "demo", tab: address, status: "idle" }));
const terminals = agents.map((a) => ({ address: a.address, state: "live", labels: {} }));
const brain = terminals[2];
brain.name = "brain-demo";
brain.labels.hw_brainer_model = "openai/gpt-6.3-astra";
let width = 268;
let viewProps = {};
let delayRead = null;
let delayProjects = null;
let projects;
let spaces = [];
const noop = () => {};
const calls = [];
globalThis.modelHost = {
  View: class {}, div: el, h_flex: el, v_flex: el, svg: el, image: el, Scrollbar: { vertical: el },
  Input: { new: el }, InputState: { new: () => ({ on: noop, focus: noop, release: noop, value: () => "a correction" }) },
  agents: () => agents, terminals: () => terminals, panes: () => [], spaces: () => spaces, machines: () => [], focused: () => null,
  run: noop, openOverlay: noop, closeOverlay: noop, setAgentOrder: noop, watchFolder: watch, props: () => viewProps, window: () => ({}),
  exec: async (cmd, argv) => { if (argv[0] === "ruling") calls.push([cmd, ...argv]); return { code: 1 }; },
  hc: async ([, address]) => ({ code: 0, stdout: JSON.stringify({ ...terminals.find((t) => t.address === address), pid: livePids.get(address) }) }),
  home: () => "/",
  readTextFile: async (path) => {
    if (records.has(path)) {
      const text = records.get(path);
      if (delayRecord) await delayRecord;
      return text;
    }
    if (path === "/brain/cockpit/verbs.txt") return readFileSync(new URL("../../../cockpit/verbs.txt", import.meta.url), "utf8");
    const name = path.split("/").at(-1);
    const text = name === "projects.json" ? projects : files.get(name);
    if (name === "demo.json" && delayRead !== null) await delayRead();
    if (name === "projects.json" && delayProjects !== null) await delayProjects;
    if (text === null) throw new Error("temporary file read error");
    return text;
  },
  theme: () => new Proxy({}, { get: (_o, key) => key }), layout: () => ({ id: "sidebar", size: { px: width } }),
  shared: (k) => store.get(k), setShared: (k, v) => store.set(k, v),
};
Object.defineProperty(globalThis, "localStorage", { value: { getItem: () => null, setItem: noop, removeItem: noop } });
const stub = "data:text/javascript," + encodeURIComponent(Object.keys(modelHost).map((k) => `export const ${k} = globalThis.modelHost.${k};`).join(""));
const fsStub = "data:text/javascript,export const readdir = globalThis.modelFS.readdir";
register("data:text/javascript," + encodeURIComponent(`export function resolve(s, c, next) {
  if (s === "fs/promises") return { url: ${JSON.stringify(fsStub)}, shortCircuit: true };
  return ["gpui-kit", "gpui-base", "herdr"].includes(s) ? { url: ${JSON.stringify(stub)}, shortCircuit: true } : next(s, c);
}`));
const { default: Agents } = await import("./main.js");
const { default: Cockpit } = await import("../foreman-cockpit/main.js");
const { parseState } = await import("../foreman-cockpit/state.js");
const state = parseState(readFileSync(new URL("../../../cockpit/fixtures/vendor-mix.json", import.meta.url), "utf8"));
state.lane = "demo";
state.rows = state.rows.slice(0, 2);
const [pi, claude] = state.rows;
Object.assign(pi, { pane: "t8", model: "openai/gpt-6.2-sol", attention: "blocked",
  report: { status: "blocked", state: "delivered", at: 99000, summary: "waiting for a local ruling" }, actions: { ruling: true } });
Object.assign(claude, { pane: "t5" });
for (const [i, r] of state.rows.entries()) terminals[i].labels = { hw_task: r.task, hw_project: r.project, hw_run: r.run };
let now = 100000;
Date.now = () => now;
state.generated_at = now;
const cockpit = new Cockpit();
const view = new Agents();
const cx = { notify: noop, spawn: noop, stop_propagation: noop, timer: { every: noop } };
let agentRefresh;
const agentCx = { ...cx, spawn: (fn) => fn(agentCx), timer: { every: (_ms, fn) => { agentRefresh = fn; } } };
cockpit.init(null, cx);
cockpit.cockpitDir = "/fixture";
viewProps = { verbs: "/brain/cockpit/verbs.txt" };
const sync = async () => { await cockpit.read(); cockpit.publish(); };
const beat = async () => { files.set("demo.json", JSON.stringify(state)); await sync(); };
await beat();
view.init(null, agentCx);
const row = (a) => nodes(view.render(agentCx)).find((n) => n.id === `ag-${a}`);
const labels = (n) => n.kids.flatMap((x) => typeof x === "string" ? [x] : labels(x.node));
assert.ok(labels(row("t8")).includes("GPT-6.2 Sol"), "Pi executor addresses join, independent of the Cockpit filter");
assert.ok(labels(row("t5")).includes("Sonnet 5.5"), "Claude receipt is preserved");
assert.ok(labels(row("t9")).includes("GPT-6.3 Astra"), "brainer uses Pi's measured model label");
assert.equal(nodes(view.render(cx)).find((n) => n.kids.includes("GPT-6.2 Sol")).tooltip, pi.model);
await test("Work startup shows the verified Claude model in the shared Agents row", async () => {
  const workBrain = { ...agents[2], address: "t10", space: "s2", app: "claude-code" };
  const workExec = { ...agents[0], address: "t6", space: "s2", space_name: "business", app: "claude-code", title: "work task" };
  const record = "/fixture/.claude-work/sessions/4242.json";
  setSession(record, sidA);
  livePids.set("t10", 4242);
  const claudeTerminal = { address: "t10", name: "brain-business", state: "live",
    labels: { label: "brain", hw_claude_brainer_model: "anthropic/claude-opus-5-5", hw_claude_brainer_session: JSON.stringify([sidA, record]) } };
  agents.push(workBrain, workExec);
  terminals.push(claudeTerminal, { address: "t6", state: "live",
    labels: { hw_task: "work", hw_project: "business", hw_run: claude.run } });
  files.set("work.json", JSON.stringify({ ...state, lane: "business", invoker_pane: "t10",
    rows: [{ ...claude, pane: "t6", project: "business", task: "work", model: "claude-sonnet-5-5" }] }));
  try {
    await sync();
    assert.equal(row("t10"), undefined);
    store.set("foreman.spaces.tab", "work");
    assert.equal(row("t9"), undefined);
    const workView = new Agents();
    let workRedraws = 0;
    const workCx = { ...agentCx, timer: cx.timer, notify: () => { workRedraws++; }, spawn: (fn) => fn(workCx) };
    const workRow = () => nodes(workView.render(workCx)).find((n) => n.id === "ag-t10");
    workView.init(null, workCx);
    assert.ok(!labels(workRow()).includes("Opus 5.5"), "Work startup does not assume the model before verification");
    await flush();
    assert.ok(workRedraws > 0, "verification notifies the mounted Work view on startup");
    assert.ok(labels(workRow()).includes("Opus 5.5"), "the actual Work row renders its verified Claude badge at startup");
    row("t10");
    await flush();
    assert.ok(labels(row("t10")).includes("Opus 5.5"));
    assert.ok(labels(row("t6")).includes("Sonnet 5.5"));
    assert.ok(labels(row("t6")).includes("· work task"), "the model does not replace the task name");
    width = 76;
    assert.equal(row("t10").tooltip, "anthropic/claude-opus-5-5");
    assert.ok(!labels(row("t10")).includes("Opus 5.5"));
    let release;
    delayRecord = new Promise((resolve) => { release = resolve; });
    setSession(record, sidA);
    await flush(); // a read of A is now in flight
    delayRecord = null;
    setSession(record, sidB);
    await flush();
    assert.equal(row("t10").tooltip, undefined, "the authoritative switch alone hides Opus, without another callback");
    release();
    await flush();
    assert.equal(row("t10").tooltip, undefined, "the read of A that raced the switch cannot restore Opus");
    claudeTerminal.labels.hw_claude_brainer_model = "invalid id";
    assert.equal(row("t10").tooltip, undefined);
    claudeTerminal.labels.hw_claude_brainer_model = "claude-sonnet-5-5";
    claudeTerminal.labels.hw_claude_brainer_session = JSON.stringify([sidB, record]);
    row("t10");
    await flush();
    assert.equal(row("t10").tooltip, "claude-sonnet-5-5", "a fresh verified measurement replaces the old one");
    livePids.set("t10", 4243);
    agentRefresh(agentCx);
    await flush();
    assert.equal(row("t10").tooltip, undefined, "the real sidebar refresh hides a different live PID without a folder event");
    claudeTerminal.state = "finished";
    assert.equal(row("t10").tooltip, undefined);
    terminals[terminals.length - 2] = { ...claudeTerminal, state: "live", labels: {} };
    assert.equal(row("t10").tooltip, undefined, "a new terminal at the same address cannot inherit the badge");
  } finally {
    agents.splice(-2);
    terminals.splice(-2);
    width = 268;
    store.set("foreman.spaces.tab", "personal");
    files.delete("work.json");
    await beat();
  }
});
pi.model = "openai/gpt-6.1-terra";
brain.labels.hw_brainer_model = "opencode-go/deepseek-v4-pro";
await beat();
width = 160;
assert.ok(labels(row("t8")).includes("gpt-6.1-terra"));
assert.ok(labels(row("t9")).includes("deepseek-v4-pro"));
width = 76;
assert.equal(row("t9").tooltip, "opencode-go/deepseek-v4-pro", "a rail row exposes its model without adding text");
assert.ok(!labels(row("t9")).includes("deepseek-v4-pro"));
const panel = () => cockpit.render();
const find = (id) => nodes(panel()).find((n) => n.id === id);
const workRow = { ...claude, pane: "t6", project: "business", id: "business:work", task: "work" };
await test("a late Personal read cannot repaint Work, and the round trip agrees with staying in Personal", async () => {
  files.set("work.json", JSON.stringify({ ...state, lane: null, invoker_pane: "t10", rows: [workRow] }));
  await sync();
  const rule = find(`act-${pi.id}-ruling`);
  const held = row("t8").tooltip;
  // Start a refresh while Personal is active; the same fresh on-disk beat must serve the control and the round trip.
  let entered, release;
  const started = new Promise((resolve) => { entered = resolve; });
  const pending = new Promise((resolve) => { release = resolve; });
  delayRead = () => { entered(); return pending; };
  const reading = sync();
  await started;
  store.set("foreman.spaces.tab", "work");
  try {
    assert.ok(rule && !find(`row-${pi.id}`) && find(`row-${workRow.id}`), "Work shows only Work even before the read finishes");
    assert.equal(row("t8"), undefined, "the Personal model is not painted in Work");
    rule.click(null, cx);
    assert.equal(cockpit.acts[pi.id], undefined, "a button from the previous tab cannot start an action");
    release();
    await reading;
    assert.ok(find(`row-${workRow.id}`) && !find(`row-${pi.id}`), "the late read still draws only the current tab");
    store.set("foreman.spaces.lanes", { demo: "personal" });
    assert.ok(!find(`row-${workRow.id}`), "a partial map cannot guess Work's missing lane");
    store.delete("foreman.spaces.lanes");
    store.set("foreman.spaces.tab", "personal");
    assert.ok(!find(`row-${workRow.id}`), "a missing map cannot disclose Work to Personal");
    store.set("foreman.spaces.lanes", { demo: "personal", business: "work" });
    assert.ok(find(`act-${pi.id}-ruling`) && !find(`row-${workRow.id}`), "Personal recovers fresh actions from the unchanged beat");
    assert.equal(row("t8").tooltip, held);
    files.set("demo.json", JSON.stringify({ ...state, rows: [...state.rows, workRow] }));
    await sync();
    assert.ok(find(`row-${pi.id}`) && !find(`row-${workRow.id}`), "a Personal writer cannot disclose its cross-org dispatch");
  } finally {
    release();
    await reading;
    delayRead = null;
    store.set("foreman.spaces.tab", "personal");
    store.set("foreman.spaces.lanes", { demo: "personal", business: "work" });
    await beat();
  }
});
await test("Rule checks the current terminal before rendering, opening and sending", async () => {
  const ruleId = `act-${pi.id}-ruling`;
  const sendId = `act-${pi.id}-send`;
  const pending = [];
  const click = { ...cx, spawn: (f) => pending.push(f(click)) };
  const rule = find(ruleId);
  const labels = terminals[0].labels;
  try {
    rule.click(null, click);
    const send = find(sendId);
    assert.ok(send);
    for (const change of [{ hw_run: "replacement" }, { hw_project: "business" }, { hw_task: "another-task" }]) {
      terminals[0].labels = { ...labels, ...change };
      send.click(null, click);
      await Promise.all(pending);
      assert.deepEqual(calls, [], "a captured Send cannot reach exec on a different terminal identity");
      assert.ok(!find(ruleId) && !find(sendId), "changed live labels hide Rule and its draft");
    }
    cockpit.cancel(pi, cx);
    rule.click(null, click);
    assert.equal(cockpit.acts[pi.id], undefined, "a captured Rule cannot open a draft for a different run");
    terminals[0].labels = labels;
    find(ruleId).click(null, click);
    find(sendId).click(null, click);
    await Promise.all(pending);
    assert.deepEqual(calls, [["/brain/bin/hw", "ruling", pi.pane, "--expect-task", `${pi.run}/${pi.task_n}`, "a correction"]]);
  } finally {
    terminals[0].labels = labels;
    cockpit.cancel(pi, cx);
  }
});

await test("a capped beat retains an identity-matched badge but never extends its expiry", async () => {
  const capped = { ...state, rows: [claude], totals: { ...state.totals, omitted: 1 } };
  const at = now;
  const run = terminals[0].labels.hw_run;
  try {
    files.set("demo.json", JSON.stringify(capped));
    await sync();
    assert.equal(row("t8").tooltip, "openai/gpt-6.1-terra");
    terminals[0].labels.hw_run = "replacement";
    assert.equal(row("t8").tooltip, undefined, "an omitted row cannot lend its badge to another run");
    terminals[0].labels.hw_run = run;
    now += 61000;
    files.set("demo.json", JSON.stringify({ ...capped, generated_at: now }));
    await sync();
    assert.equal(row("t8").tooltip, undefined, "omission does not refresh the last measurement");
    now = at;
    await beat();
    files.set("demo.json", JSON.stringify({ ...capped, rows: [{ ...pi, attention: "gone" }, claude] }));
    await sync();
    assert.equal(row("t8").tooltip, undefined, "an explicit gone row clears the badge even in a capped beat");
  } finally {
    terminals[0].labels.hw_run = run;
    now = at;
    await beat();
  }
});

await test("a capped writer does not disclose omitted rows across tabs", async () => {
  try {
    for (const tab of ["personal", "work"]) {
      const rows = tab === "personal" ? state.rows : [workRow];
      store.set("foreman.spaces.tab", tab);
      files.set("demo.json", JSON.stringify({ ...state, lane: rows[0].project, rows,
        totals: { ...state.totals, omitted: 1, executors: rows.length, working: 99 } }));
      await sync();
      const shown = labels(panel().node);
      assert.ok(find(`row-${rows[0].id}`));
      assert.ok(!shown.some((s) => s.includes("not listed") || s.includes("99 working")), "only visible rows contribute to the header");
    }
  } finally {
    store.set("foreman.spaces.tab", "personal");
    await beat();
  }
});

await test("transient losses retain verified models and readable status, never a stale action", async () => {
  const staleRule = find(`act-${pi.id}-ruling`);
  assert.ok(staleRule, "fresh blocked row offers Rule");
  now += 16000;
  assert.equal(row("t8").tooltip, "openai/gpt-6.1-terra", "aging does not invalidate the model of a still-matching pane/run");
  cockpit.publish();
  assert.equal(row("t8").tooltip, "openai/gpt-6.1-terra", "publishing a stale beat keeps the model of a still-matching pane/run");
  assert.ok(labels(panel().node).some((s) => s.includes("16s") && s.includes("stale")), "show the actual age of the stale writer");
  assert.equal(nodes(panel()).find((n) => n.kids.includes("blocked 17s"))?.color, "muted", "stale blocked status stays readable");
  assert.ok(!find(`act-${pi.id}-ruling`), "stale blocked row offers no action");
  staleRule.click(null, cx);
  assert.equal(cockpit.acts[pi.id], undefined, "a click captured while fresh cannot act after aging out");
  delete brain.labels.hw_brainer_model;
  assert.equal(row("t9").tooltip, undefined, "an unmeasured brainer has no badge");
  brain.labels.hw_brainer_model = "openai/old";
  agents[2].app = "claude-code";
  assert.equal(row("t9").tooltip, undefined, "a non-Pi program cannot inherit a Pi model");

  state.generated_at = now;
  pi.model = null;
  await beat();
  assert.equal(row("t8").tooltip, "openai/gpt-6.1-terra", "a partial beat keeps the last verified model");
  assert.ok(find(`act-${pi.id}-ruling`), "recovery reenables the live action");
  for (const bad of [null, "not json"]) {
    files.set("demo.json", bad);
    await sync();
    assert.equal(row("t8").tooltip, "openai/gpt-6.1-terra", "a listed but unreadable snapshot keeps its identity-matched model");
    assert.ok(find(`row-${pi.id}`), "the last known status stays visible");
    assert.ok(!find(`act-${pi.id}-ruling`), "a read failure is not permission to act on the old snapshot");
    await beat();
  }
  folderFails = true;
  await sync();
  assert.equal(row("t8").tooltip, "openai/gpt-6.1-terra", "a directory read error is not an empty directory");
  assert.ok(!find(`act-${pi.id}-ruling`));
  folderFails = false;
  await beat();
  files.set("demo.json", JSON.stringify({ ...state, herdr: { ok: false, error: "fixture outage" }, rows: [] }));
  await sync();
  assert.equal(row("t8").tooltip, "openai/gpt-6.1-terra", "an explicitly failed inventory does not prove a live terminal disappeared");
  assert.ok(!find(`act-${pi.id}-ruling`) && labels(panel().node).some((s) => s.includes("Herdr unreachable")));
  await beat();

  find(`act-${pi.id}-ruling`).click(null, cx);
  assert.ok(find(`act-${pi.id}-send`), "a fresh Rule button opens its draft");
  terminals[0].labels.hw_run = "replacement";
  assert.equal(row("t8").tooltip, undefined, "pane reuse invalidates a cached model before the writer catches up");
  pi.run = "replacement";
  await beat();
  assert.equal(row("t8").tooltip, undefined, "a partial first beat cannot inherit the old run's model");
  assert.ok(!find(`act-${pi.id}-send`) && find(`act-${pi.id}-ruling`), "the replacement run cannot inherit the old action draft");
  pi.model = "openai/gpt-6.2-sol";
  await beat();
  assert.equal(row("t8").tooltip, "openai/gpt-6.2-sol", "the replacement run can publish its own model");
  state.rows.shift();
  await beat();
  assert.equal(row("t8").tooltip, undefined, "an authoritatively removed row clears its badge");
  state.rows.unshift(pi);
  await beat();
  now += 61000;
  cockpit.publish();
  assert.ok(!find(`row-${pi.id}`), "a dead snapshot no longer shows rows");
  assert.equal(row("t8").tooltip, undefined, "a dead snapshot clears its badge");
  state.generated_at = now;
  await beat();
  assert.equal(row("t8").tooltip, "openai/gpt-6.2-sol", "a fresh snapshot recovers the badge");
  files.delete("demo.json");
  await sync();
  assert.ok(!find(`row-${pi.id}`));
  assert.equal(row("t8").tooltip, undefined, "a successful listing that no longer names the file removes its badge");
});

await test("a failed org read keeps both scoped views but cannot authorize actions", async (t) => {
  const { default: Spaces } = await import("../foreman-spaces/main.js");
  const view = new Spaces();
  const map = JSON.stringify({ lanes: { demo: { org: "personal", space: "mine" }, business: { org: "acme", space: "theirs" } } });
  projects = null;
  viewProps.projects = "/projects.json";
  spaces = [["s1", "mine"], ["s2", "theirs"]].map(([id, name]) => ({ id, name, tabs: [] }));
  agents.push({ ...agents[0], address: "t6", pane: "t6", space: "s2", tab: "t6" });
  for (const key of ["foreman.spaces.lanes", "foreman.spaces.orgs"]) store.delete(key);
  view.init(null, cx);
  const reload = async (text) => {
    projects = text;
    let read;
    view.refreshOrgs({ ...cx, spawn: (f) => { read = f(cx); } });
    await read;
    view.render();
  };
  await beat();
  files.set("work.json", JSON.stringify({ ...state, lane: "business", invoker_pane: "t10", rows: [workRow] }));
  await sync();
  await reload(null);
  assert.ok(!row("t8") && !find(`row-${pi.id}`), "startup with no map fails closed");
  await reload(map);
  const rule = find(`act-${pi.id}-ruling`);
  assert.ok(rule);
  for (const invalid of [null, "{bad json", '{"lanes":[]}', '{"lanes":{"demo":null}}']) {
    await reload(invalid);
    assert.ok(row("t8") && find(`row-${pi.id}`) && !row("t6") && !find(`row-${workRow.id}`), "Personal keeps only its last scoped rows");
    assert.ok(!find(`act-${pi.id}-ruling`));
    rule.click(null, cx);
    assert.equal(cockpit.acts[pi.id], undefined, "a captured Rule cannot act during a scope read error");
    store.set("foreman.spaces.tab", "work");
    assert.ok(row("t6") && find(`row-${workRow.id}`) && !row("t8") && !find(`row-${pi.id}`), "Work keeps only its last scoped rows");
    store.set("foreman.spaces.tab", "personal");
  }
  const moved = JSON.stringify({ lanes: { demo: { org: "acme", space: "mine" }, business: { org: "acme", space: "theirs" } } });
  const holdRead = (text) => {
    let release;
    delayProjects = new Promise((resolve) => { release = resolve; });
    const finished = reload(text);
    delayProjects = null;
    return async () => { release(); await finished; };
  };
  const ruleId = `act-${pi.id}-ruling`;
  await t.test("a late success cannot republish obsolete maps or reauthorize Rule", async () => {
    const finish = holdRead(map);
    await reload(moved);
    await reload(null);
    await finish();
    assert.deepEqual([Boolean(row("t8")), Boolean(find(`row-${pi.id}`)), Boolean(find(ruleId))],
      [false, false, false], "the moved executor must not return to Personal");
    store.set("foreman.spaces.tab", "work");
    assert.ok(row("t8") && find(`row-${pi.id}`) && !find(ruleId), "Work retains its rows while the latest read is failed");
    await reload(moved);
    assert.ok(find(ruleId), "a later valid Work read restores Rule");
  });
  await t.test("a late failure cannot disarm a newer successful read", async () => {
    const finish = holdRead(null);
    store.set("foreman.spaces.tab", "personal");
    await reload(map);
    await finish();
    assert.ok(row("t8") && find(`row-${pi.id}`) && find(ruleId), "the successful Personal read remains authoritative");
  });
  await reload('{"lanes":{}}');
  assert.ok(!row("t8") && !find(`row-${pi.id}`), "an authoritative empty map removes both views' rows");
});
