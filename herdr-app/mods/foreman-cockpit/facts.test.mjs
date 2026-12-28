// A look changes how the cockpit looks, never what it tells (cockpit-looks-same-facts). One row with a summary, a warning, subagents,
// a gate, a context and commits goes through card() in looks C, D and G: each must show the same facts, the warning even when a summary
// exists and go to the owner's terminal from a subagent's line; then the vault request, accounts and filters. They run for real over main.js
// copied beside stand-ins for the app's modules (gpui-kit, gpui-base, herdr) that record what is drawn. Run by setup/tests/1272.
import assert from "node:assert/strict";
import test from "node:test";
import { setImmediate as turn } from "node:timers/promises";
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const here = new URL(".", import.meta.url).pathname;
const dir = mkdtempSync(join(tmpdir(), "cockpit-facts-"));
try {
  for (const f of ["main.js", "state.js", "tokens.js", "actions.js", "label.js", "switcher.js", "usage.js", "restore.js", "thrown.js", "dialog.js"]) copyFileSync(join(here, f), join(dir, f));
  // The app's modules: every element is a recorder (chained calls return it), so what a card draws can be read back.
  const stubs = {
    "gpui-kit": `class El { constructor() { this.kids = []; this.on = {}; this.cid = this.tip = this.width = null; }
      child(x) { if (x !== null && x !== undefined) this.kids.push(x); return this; }
      children(xs) { for (const x of xs) this.child(x); return this; }
      when(c, f) { return c ? f(this) : this; }
      id(x) { this.cid = x; return this; }
      on_click(f) { this.on.click = f; return this; }
      tooltip(x) { this.tip = x; return this; }
      on_hover(f) { this.on.hover = f; return this; }
      w(x) { this.width = x; return this; }
      hover() { return this; } }
    export class View {}
    export const div = () => new Proxy(new El(), { get: (o, k) => (k in o ? o[k] : function () { return this; }) }), svg = (path) => Object.assign(div(), { path }); // any style call chains`,
    "gpui-base": `import { div } from "gpui-kit";
    export const h_flex = div, v_flex = div, Scrollbar = class {}, InputState = class {}, Input = class {};`,
    herdr: `export const exec = async () => ({}), focused = () => null, hc = (...a) => globalThis.sheetHost.hc(...a), home = () => "/h", layout = () => null,
      openOverlay = (spec) => globalThis.sheetHost.overlays.push(spec), props = () => globalThis.sheetHost?.props ?? {},
      readTextFile = async () => "", run = (...a) => globalThis.ran?.push(a), setShared = () => {}, shared = () => null, terminals = () => [], theme = () => ({});`,
  };
  for (const [name, src] of Object.entries(stubs)) {
    mkdirSync(join(dir, "node_modules", name), { recursive: true });
    writeFileSync(join(dir, "node_modules", name, "package.json"), JSON.stringify({ name, type: "module", main: "index.js" }));
    writeFileSync(join(dir, "node_modules", name, "index.js"), src);
  }
  const load = (f) => import(pathToFileURL(join(dir, f)).href);
  const { default: Cockpit } = await load("main.js");
  const { LOOKS } = await load("tokens.js");
  const { attentionParts, attentionQueue, metaDetail, metaText, parseState, statusText, summaryText } = await load("state.js");
  const { parseVerbs, ttyArgv } = await load("actions.js");
  const verbs = parseVerbs(readFileSync(new URL("../../../cockpit/verbs.txt", import.meta.url), "utf8"));

  const NOW = 1789999998000;
  const doc = JSON.parse(readFileSync(new URL("../../../cockpit/fixtures/subagents.json", import.meta.url), "utf8"));
  const base = doc.rows.find((r) => r.id === "demo:task-04"); // a reported row
  const [run, done, stale] = doc.rows.find((r) => r.id === "demo:task-01").subagents;
  doc.rows = [{ ...base, vendor: "claude", model: "claude-sonnet-5-6", effort: "medium", ctx: { pct: 85, tokens: 850400, source: "turn-end" },
    subagents: [run, done, done, done, stale].map((x, i) => ({ ...x, id: `a${i}` })), // an older writer's ids: no click uses one
    gate: { what: "suite fast", since: NOW - 120000 }, children_running: "2 shell",
    commits: { count: 3, last_at: NOW - 600000 }, report: { ...base.report, state: "undelivered", at: NOW - (3 * 60 + 12) * 60000 } }];
  const row = parseState(JSON.stringify(doc)).rows[0];

  const t = new Proxy({}, { get: (_t, name) => `#${String(name)}` });
  const texts = (e) => (typeof e === "string" ? [e] : e.kids.flatMap(texts));
  const nodes = (e) => (typeof e === "string" ? [] : [e, ...e.kids.flatMap(nodes)]);
  const cx = { stop_propagation() { this.stopped = true; }, notify() {} };
  const panel = (r, extra = {}) => {
    const c = Object.assign(Object.create(Cockpit.prototype), { open: new Set(), folded: new Set(), held: [], acts: {}, invOf: new Map(), inputs: new Map(),
      verbs, bin: "/b", filter: "all", ...extra });
    const sheets = [];
    c.sheet = (row_, o) => sheets.push(o);
    c.canAct = () => true;
    return { c, sheets, draw: (look, dim = false) => c.card(r, NOW, t, dim, 1800000, LOOKS[look]) };
  };
  const by = (e, id) => nodes(e).find((n) => n.cid === id);
  const hostRuns = (f) => { globalThis.ran = []; f(); return globalThis.ran; };

  assert.equal(metaText(row), "Sonnet 5.6 · medium · 850k · 3 commits", "item 1: the second line");
  const piMeta = { ...row, vendor: "pi", model: "openai/gpt-6.2-sol", commits: { count: 1, last_at: null } };
  assert.match(metaText(piMeta), /^GPT-6\.2 Sol .* 1 commit$/, "no vendor prefix on the line for another vendor");
  assert.equal(metaDetail(piMeta, NOW), "pi · openai/gpt-6.2-sol · context 85%", "the vendor is in the tooltip");
  assert.ok(metaDetail(row, NOW).startsWith("claude · claude-sonnet-5-6 · "), "Claude's vendor is in the tooltip too");
  const working = { ...row, attention: "working", report: null, dispatched_at: NOW - 20 * 60000, turn_started_at: NOW - 4 * 60000 };
  assert.equal(statusText(working, NOW), "20m · subagent 1m", "a running subagent's age replaces the fresh turn wake");
  assert.equal(statusText({ ...working, subagents: [] }, NOW), "20m · turn 4m", "without a running subagent the turn stands");
  assert.equal(statusText(row, NOW), "reported 3h12m", "any other state keeps its word");
  const facts = {
    "the name": row.task,
    "the second line": metaText(row),
    "the context percent, once it warns": "85%",
    "the gate and the children": "gate suite fast 2m · children: 2 shell",
    "the report's summary": summaryText(row),
    "the warning (a summary does not hide it)": `⚠ ${attentionParts(row, NOW, 1800000).join(" · ")}`,
    "the fold of the finished": "3 done ▸",
    "the status word": statusText(row, NOW),
    "the running subagent": run.description,
    "the stale one, with its state": "stale 59m",
  };
  for (const look of ["c", "d", "g"]) {
    const { c, sheets, draw } = panel(row, { held: [{ address: row.pane }] });
    const text = texts(draw(look)).join("\n");
    for (const [name, want] of Object.entries(facts)) assert.ok(text.includes(want), `look ${look} does not draw ${name}: «${want}» in\n${text}`);
    assert.ok(!text.includes(done.description), "a finished subagent stays folded");
    assert.ok(!text.includes(run.type) && nodes(draw(look)).find((n) => n.cid?.startsWith(`sub-${row.id}-`)).tip.includes(run.type), "item 2: the type is in the tooltip, the description on the line");
    const line = nodes(draw(look)).find((n) => n.tip?.startsWith("claude · claude-sonnet-5-6"));
    assert.equal(line.tip, "claude · claude-sonnet-5-6 · context 85% · last commit 10m ago", "what the second line rounds off is in its tooltip");
    by(draw(look), `subs-${row.id}`).on.click({}, cx);
    assert.ok(c.open.has(row.id) && cx.stopped, "the fold's click opens it and does not focus the executor");
    const open = draw(look);
    assert.ok(texts(open).join("\n").includes(done.description), "unfolded, the finished ones are lines");
    // item 3: a subagent's line, running, done or stale, has no click of its own: the press reaches the task's row, which focuses the
    // owner's terminal and runs nothing else. No key, text or dialog reaches it, so a draft, an open dialog or a finished subagent
    // changes nothing; a terminal the app does not hold is not clickable.
    const lines = nodes(open).filter((n) => n.cid?.startsWith(`sub-${row.id}-`));
    assert.equal(lines.length, 5);
    assert.deepEqual(lines.filter((n) => n.on.click), [], "a subagent's line opens nothing of its own");
    const ran = hostRuns(() => by(open, `row-${row.id}`).on.click({}, cx));
    assert.deepEqual([ran, sheets], [[["pane.focus", { terminal: row.pane }]], []]);

  }
  assert.ok(!texts(panel({ ...row, gate: null, children_running: null, report: null, attention: "idle", subagents: [], rulings_pending: { count: 0, oldest_at: null } }).draw("g")).join("\n").match(/gate|children|done|⚠/), "a fact with nothing to say has no line");
  console.log("ok - looks C, D and G draw the same facts; a subagent's line goes to its owner's terminal");

  for (const look of ["c", "d", "g"]) {
    assert.ok(by(panel({ ...row, actions: { ...row.actions, done: true } }).draw(look), `act-${row.id}-done`), "Done stays");
  }

  const group = { cls: "fresh", rows: [], state: { lane: "setup", invoker_pane: "t8",
    vault_requests: [{ name: "deploy.token", why: "Deploy to staging", at: NOW - 1000 }] } };
  const [request] = attentionQueue([group]);
  for (const look of ["c", "d", "g"]) {
    const { c, sheets } = panel(row);
    delete c.canAct;
    c.groups = () => [group];
    const entry = c.entry(request, NOW, t, LOOKS[look]);
    const button = by(entry, `act-${request.id}-vault-put-deploy.token`);
    assert.deepEqual(texts(button), ["Give"], look);
    assert.match(texts(entry).join("\n"), /Deploy to staging[\s\S]*deploy.token · setup · 1s/);
    button.on.click({}, cx);
    assert.equal(sheets.length, 1);
    assert.deepEqual(ttyArgv(verbs, sheets[0].verb, sheets[0].params, "/b").argv, ["/b/hw", "secret", "save", "setup/deploy.token"]);
    c.groups = () => [];
    button.on.click({}, cx);
    assert.equal(sheets.length, 1, "a stale click may not open the sheet");
  }
  console.log("ok - named Give in C, D and G opens the vault sheet only while the request is current");

  const liveSheet = (keyFailures, submitted = false) => {
    const calls = [], overlays = [], tasks = [], ends = new Map();
    const ok = (json) => ({ code: 0, stdout: typeof json === "string" ? json : JSON.stringify(json) });
    const host = { overlays, async hc(args) {
      calls.push(args);
      const [cmd, id] = args;
      if (cmd === "run") return ok({ address: `t${ends.size + 1}` });
      if (cmd === "wait") return new Promise((resolve) => ends.set(id, resolve));
      if (cmd === "keys") {
        const bad = keyFailures.shift();
        if (bad === "reject") throw new Error("fake key transport lost");
        if (bad === "exit") return { code: 1, stdout: "" };
        if (!submitted) finish(id, 1);
      }
      if (cmd === "kill") ends.get(id)?.(ok({ ended: true, exit_code: null, signal: 1 }));
      return ok(cmd === "read" ? (submitted ? "stored deploy.token" : "cancelled, nothing stored") : "");
    } };
    const replyWait = (id, reply) => ends.get(id)(reply);
    const finish = (id, exit_code) => replyWait(id, ok({ ended: true, exit_code, signal: null }));
    globalThis.sheetHost = host;
    const { c } = panel(row);
    delete c.sheet;
    delete c.canAct;
    c.groups = () => [group];
    const draw = () => c.entry(request, NOW, t, LOOKS.g);
    const taskCx = { ...cx, timer: { after: (_ms, f) => queueMicrotask(f) }, spawn: (f) => tasks.push(f(taskCx)) };
    const give = () => by(draw(), `act-${request.id}-vault-put-deploy.token`).on.click({}, taskCx);
    const close = async () => {
      host.props = overlays.at(-1).layout.children.find((e) => e.content.mod === "foreman-cockpit").content.props;
      const guard = new Cockpit();
      guard.init(host.props, {});
      await guard.close();
      await turn();
    };
    return { calls, draw, give, close, finish, replyWait, tasks, overlays };
  };

  await test("R2: retry Escape once, then show failure and unlock Give", async () => {
    const once = liveSheet(["reject"]);
    once.give();
    await turn();
    await once.close();
    assert.equal(once.calls.filter(([cmd]) => cmd === "keys").length, 2, "failed Escape was not retried once");
    await once.tasks[0];
    assert.match(texts(once.draw()).join("\n"), /Give: cancelled, nothing stored/);

    const twice = liveSheet(["exit", "reject"]);
    twice.give();
    await turn();
    await twice.close();
    assert.equal(twice.calls.filter(([cmd]) => cmd === "keys").length, 2);
    assert.match(texts(twice.draw()).join("\n"), /could not send Escape.*Use Give again/i);
    assert.deepEqual(twice.calls.filter(([cmd]) => ["kill", "read", "rm"].includes(cmd)), []);
    twice.give();
    await turn();
    assert.equal(twice.overlays.length, 2, "the invisible prompt still blocks Give");
    twice.finish("t1", 1);
    await twice.tasks[0];
    twice.give();
    await turn();
    assert.equal(twice.overlays.length, 2, "the old waiter unlocked the new sheet");
    twice.finish("t2", 1);
    await twice.tasks[1];
    assert.deepEqual(twice.calls.filter(([cmd]) => cmd === "rm"), [["rm", "t1"], ["rm", "t2"]]);
    assert.deepEqual(twice.calls.filter(([cmd]) => cmd === "kill"), []);
  });

  await test("R3: the real guard preserves a submitted Give", async () => {
    const s = liveSheet([], true);
    s.give();
    await turn();
    await s.close();
    assert.deepEqual(s.calls.filter(([cmd]) => cmd === "kill"), [], "closing the real guard killed a submitted Give");
    assert.deepEqual(s.calls.filter(([cmd]) => cmd === "keys"), [["keys", "t1", "esc"]]);
    s.finish("t1", 0);
    await s.tasks[0];
    assert.match(texts(s.draw()).join("\n"), /Saved deploy.token to the vault/);
  });

  const lostWait = { code: 1, stdout: "", stderr: "fake wait transport lost" };
  for (const [scenario, before, last] of [
    ["persistent wait failure", [lostWait, lostWait], lostWait],
    ["a healthy timeout resets the count", [lostWait, lostWait, { code: 0, stdout: '{"ended":false,"reason":"timeout"}' }, lostWait, lostWait], lostWait],
    ["a missing terminal stops on the first reply", [], { code: 1, stdout: "", stderr: "terminal not found" }],
  ]) {
    await test(`R7: ${scenario}`, async () => {
      const s = liveSheet([], true);
      s.give();
      await turn();
      await s.close();
      assert.deepEqual(s.calls.filter(([cmd]) => cmd === "keys"), [["keys", "t1", "esc"]]);
      for (const reply of before) {
        s.replyWait("t1", reply);
        await turn();
        s.give();
        await turn();
        assert.equal(s.overlays.length, 1, "released the slot before enough consecutive failures");
      }
      s.replyWait("t1", last);
      await turn();
      const feedback = texts(s.draw()).join("\n");
      s.give();
      await turn();
      assert.deepEqual({ unknown: /result is unknown.*check whether the value arrived before giving it again/i.test(feedback), overlays: s.overlays.length },
        { unknown: true, overlays: 2 }, "the row must report uncertainty and the next Give must open");
      assert.doesNotMatch(feedback, /saved|replaced/i);
      assert.deepEqual(s.calls.filter(([cmd, id]) => id === "t1" && ["kill", "read", "rm"].includes(cmd)), []);
      s.finish("t2", 0);
      await Promise.all(s.tasks);
    });
  }

  // item 5: the accounts' strip.
  const { parseUsage, sortAccounts } = await load("usage.js");
  const sample = (account, five, seven, thirty, at = NOW / 1000) => parseUsage(JSON.stringify({ account, written_at: at,
    rate_limits: { ...(five === null ? {} : { five_hour: { used_percentage: five } }), seven_day: { used_percentage: seven },
      ...(thirty === undefined ? {} : { thirty_day: { used_percentage: thirty } }) } }));
  const usage = sortAccounts([sample("personal", 96, 41), sample("opencode", 10, 20, 30), sample("default", 14, 70)]);
  const strip = (us) => Object.assign(Object.create(Cockpit.prototype), { usage: us }).usageStrip(NOW, t);
  const cells = (e) => nodes(e).filter((n) => n.cid?.startsWith("usage-"));
  assert.deepEqual(cells(strip(usage)).map(texts), [["default", "70%", "5h 14 ·", "7d 70"], ["opencode", "30%", "5h 10 ·", "7d 20 ·", "30d 30"], ["chatgpt", "—", "7d —"]]);
  assert.deepEqual(nodes(cells(strip(usage))[0]).map((n) => n.width).filter((w) => String(w).endsWith("%")), ["70%"], "the bar is the highest window");
  const opened = [];
  const clickable = cells(strip(usage)).filter((n) => n.on.click);
  assert.deepEqual(clickable.map((n) => n.cid), ["usage-chatgpt"]);
  clickable[0].on.click({}, { open_url: (url) => opened.push(url) });
  assert.deepEqual(opened, ["https://chatgpt.com/settings/usage"]);
  assert.deepEqual(texts(strip([sample("chatgpt", null, 66)])), ["chatgpt", "66%", "7d"], "a lone window is only named");
  assert.ok(texts(strip([sample("default", 14, 70, undefined, NOW / 1000 - 2400)])).includes("40m ago"), "a stale reading says its age");
  const four = strip([...usage, sample("extra", 1, 2)]);
  assert.deepEqual(four.kids.map((line) => cells(line).length), [3, 1], "more than three accounts wrap");
  assert.deepEqual(four.kids.map((line) => line.kids.length), [3, 3], "and keep the column width");
  console.log("ok - the accounts are one strip; only ChatGPT opens its page, on click");

  // item 6: the filters count the executor rows.
  const { c } = panel(row);
  const bar = () => c.filters([working, working, row], t, LOOKS.g);
  assert.deepEqual(["all", "needs", "working", "done"].map((f) => texts(by(bar(), `filter-${f}`)).join(" ")), ["all 3", "needs you 1", "working 2", "done 1"]);
  assert.deepEqual(texts(by(c.filters([working], t, LOOKS.g), "filter-done")), ["done"], "zero is not written");
  assert.equal(c.filters([], t, LOOKS.g), null);
  console.log("ok - filters with counts");

  // The one copy of the model names (a mod cannot import outside its folder).
  assert.equal(readFileSync(join(here, "label.js"), "utf8"), readFileSync(join(here, "../foreman-agents/label.js"), "utf8"), "label.js drifted from foreman-agents'");
} finally {
  rmSync(dir, { recursive: true, force: true });
}
