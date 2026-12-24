// A Pi row and a Claude row of the same shared fixture (working, one running and one finished subagent,
// 40 % context) draw the same parts in the same order in looks C, D and G. Run by setup/tests/1272.
import assert from "node:assert/strict";
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const here = new URL(".", import.meta.url).pathname;
const fixture = JSON.parse(readFileSync(new URL("./parity.fixture.json", import.meta.url), "utf8"));
const dir = mkdtempSync(join(tmpdir(), "cockpit-parity-"));
try {
  for (const f of ["main.js", "state.js", "tokens.js", "actions.js", "label.js", "switcher.js", "usage.js", "restore.js", "thrown.js", "dialog.js"]) copyFileSync(join(here, f), join(dir, f));
  const stubs = {
    "gpui-kit": `class El { constructor() { this.kids = []; this.on = {}; this.cid = this.tip = null; }
      child(x) { if (x !== null && x !== undefined) this.kids.push(x); return this; }
      children(xs) { for (const x of xs) this.child(x); return this; }
      when(c, f) { return c ? f(this) : this; }
      id(x) { this.cid = x; return this; }
      on_click(f) { this.on.click = f; return this; }
      on_hover(f) { this.on.hover = f; return this; }
      tooltip(x) { this.tip = x; return this; }
      text_color(c) { this.color = c; return this; }
      loop() { this.looped = true; return this; }
      spin() { this.spinner = true; return this; }
      flex() { return this; }
      hover() { return this; }
    }
    const mk = (path) => { const e = new Proxy(new El(), { get(o, k) { if (k in o) return o[k]; return function () { return this; }; }, set(o, k, v) { o[k] = v; return true; } }); if (path) e.path = path; return e; };
    export class View {}
    export const div = () => mk(null), svg = (path) => mk(path);`,
    "gpui-base": `import { div } from "gpui-kit";
    export const h_flex = div, v_flex = div, Scrollbar = class {}, InputState = class {}, Input = class {};`,
    herdr: `export const exec = async () => ({}), focused = () => null, hc = async () => ({}), home = () => "/h", layout = () => null, openOverlay = () => {},
      props = () => ({}), readTextFile = async () => "", run = () => {}, setShared = () => {}, shared = () => null, terminals = () => [], theme = () => ({});`,
  };
  for (const [name, src] of Object.entries(stubs)) {
    mkdirSync(join(dir, "node_modules", name), { recursive: true });
    writeFileSync(join(dir, "node_modules", name, "package.json"), JSON.stringify({ name, type: "module", main: "index.js" }));
    writeFileSync(join(dir, "node_modules", name, "index.js"), src);
  }
  const load = (f) => import(pathToFileURL(join(dir, f)).href);
  const { default: Cockpit } = await load("main.js");
  const { metaText, parseState, statusText } = await load("state.js");
  const { LOOKS, mark } = await load("tokens.js");

  const NOW = fixture.generated_at;
  const state = parseState(JSON.stringify(fixture));
  assert.ok(state, "the shared fixture is a valid state document");
  const piRow = state.rows.find((r) => r.vendor === "pi");
  const claudeRow = state.rows.find((r) => r.vendor === "claude");
  const t = new Proxy({}, { get: (_t, name) => `#${String(name)}` });

  assert.equal(statusText(piRow, NOW), "20m · subagent 12m", "Pi's running subagent age replaces its 19s wake");
  assert.equal(statusText(claudeRow, NOW), "20m · subagent 12m", "the same rule for Claude");
  assert.equal(metaText(piRow), "GPT-6.2 Sol · medium · 160k · 2 commits", "no vendor prefix on Pi's meta line");
  assert.equal(metaText(claudeRow), "Sonnet 5.6 · medium · 160k · 2 commits", "no vendor prefix on Claude's meta line");

  const nodes = (e, out = []) => {
    if (typeof e === "string") { out.push(e); return out; }
    if (!e || typeof e !== "object") return out;
    out.push(e);
    for (const k of e.kids ?? []) nodes(k, out);
    return out;
  };
  const draw = (row, look) => {
    const c = Object.assign(Object.create(Cockpit.prototype), { open: new Set(), folded: new Set(), held: [], acts: {}, invOf: new Map(),
      inputs: new Map(), verbs: null, bin: null, hovered: null, filter: "all" });
    c.scopeReady = () => false;
    return c.card(row, NOW, t, false, 1800000, LOOKS[look]);
  };
  const parts = (root, row) => {
    const labels = new Map([
      [row.task, "name"],
      [statusText(row, NOW), "times"],
      [metaText(row), "meta"],
      [row.subagents.find((x) => x.state === "running").description, "subagent"],
      ["1 done ▸", "done"],
    ]);
    const seq = [];
    for (const n of nodes(root)) {
      if (typeof n === "string") { const p = labels.get(n); if (p) seq.push(p); }
      else if (typeof n.cid === "string" && n.cid.startsWith("ctx-")) seq.push("bar");
    }
    return seq;
  };

  const orders = [];
  for (const look of ["c", "d", "g"]) {
    const pi = parts(draw(piRow, look), piRow);
    const claude = parts(draw(claudeRow, look), claudeRow);
    assert.deepEqual(pi, claude, `look ${look}: Pi and Claude draw the same parts in the same order`);
    assert.deepEqual([...pi].sort(), ["bar", "done", "meta", "name", "subagent", "times"], `look ${look}: the shared parts are all drawn`);
    assert.ok(pi.indexOf("name") < pi.indexOf("times") && pi.indexOf("times") < pi.indexOf("meta") &&
      pi.indexOf("meta") < pi.indexOf("bar") && pi.indexOf("bar") < pi.indexOf("subagent"), `look ${look}: parts in order`);
    orders.push(pi.join(","));
    // Working is one spinner at full color in every look, with no opacity pulse; the other kinds stay glyphs.
    const markNode = mark(LOOKS[look], "working", t, 12);
    const spinner = [markNode, ...nodes(markNode)].find((n) => n?.path === "mods/workspace-chrome/spinner.svg");
    assert.ok(spinner, `look ${look}: working draws the spinner`);
    assert.equal(spinner.color, "#working", `look ${look}: the spinner is at the working color`);
    assert.equal(Object.hasOwn(spinner, "looped"), false, `look ${look}: no opacity pulse`);
    assert.equal(Object.hasOwn(markNode, "looped"), false, `look ${look}: no opacity pulse on the mark`);
    assert.deepEqual(nodes(mark(LOOKS[look], "idle", t, 12)).filter((n) => typeof n === "string"), [LOOKS[look].marks.idle]);
  }
  assert.equal(new Set(orders).size, 1, "C, D and G draw the same part order");
  console.log("ok - Pi and Claude draw the same parts in the same order in C, D and G; working is one full-color spinner");
} finally {
  rmSync(dir, { recursive: true, force: true });
}
