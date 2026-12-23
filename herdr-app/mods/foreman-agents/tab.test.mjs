// The Agents list follows the Spaces list's Personal / Work tab. Both mods' real main.js run here over a stand-in host (the app's modules
// are stubs, the shared state is one object), so what is asserted is what each one draws and publishes. Run: node tab.test.mjs
import assert from "node:assert/strict";
import { register } from "node:module";
import { inTab } from "./group.js";

// Filter by the chosen tab. A missing map fails closed when Spaces declares a tab, but not in a standalone Agents view.
const some = [{ space: "p" }, { space: "c" }, { space: "stray" }];
const by = (orgs, tab) => inTab(some, orgs, tab, (a) => a.space).map((a) => a.space);
assert.deepEqual(by({ p: "personal", c: "acme" }, "personal"), ["p"]);
assert.deepEqual(by({ p: "personal", c: "acme" }, "acme"), ["c"]);
assert.deepEqual(by({ p: "personal", c: "acme" }, undefined), ["p"]);
assert.deepEqual(by(undefined, "personal"), [], "Personal does not guess while the map is missing");
assert.deepEqual(by(undefined, undefined), ["p", "c", "stray"], "standalone Agents remains unfiltered");
assert.deepEqual(by({}, "personal"), [], "a present map hides what it does not name");

// The host. An element records its id and children; every other builder call returns it.
function el() {
  const node = { id: null, kids: [] };
  const self = new Proxy(node, {
    get(_t, key) {
      if (key === "node") return node;
      if (key === "then") return undefined;
      if (key === "id") return (id) => ((node.id = id), self);
      if (key === "child") return (c) => (node.kids.push(c), self);
      if (key === "children") return (cs) => (node.kids.push(...cs), self);
      if (["on_click", "on_hover", "on_mouse_down"].includes(key)) return (...a) => ((node[key] = a.at(-1)), self);
      if (key === "when") return (on, yes, no) => ((on ? yes : no)?.(self), self);
      return () => self;
    },
  });
  return self;
}
const ids = (e) => (e?.node ? [e.node.id, ...e.node.kids.flatMap(ids)].filter(Boolean) : []);

const store = {}; // shared state
const host = { ran: [], spaces: [], agents: [], terminals: [], order: [], width: 268 };
globalThis.host = {
  View: class {}, div: el, svg: el, image: el, v_flex: el, h_flex: el,
  spaces: () => host.spaces,
  agents: () => host.agents,
  terminals: () => host.terminals,
  panes: () => [],
  machines: () => [],
  focused: () => null,
  setAgentOrder: (list) => { host.order = list; },
  run: (...a) => { host.ran.push(a); }, openOverlay: () => {}, closeOverlay: () => {}, watchFolder: () => {},
  exec: async () => ({ code: 1, stderr: "fatal: not a git repository", stdout: "" }),
  hc: async () => ({ code: 1, stdout: "" }),
  home: () => "/h",
  props: () => ({ projects: "~/projects.json" }),
  readTextFile: async () => JSON.stringify({ lanes: { a: { org: "personal", space: "mine" }, b: { org: "acme", space: "theirs" } } }),
  theme: () => new Proxy({}, { get: () => "the QA finding" }),
  shared: (key) => store[key],
  setShared: (key, value) => { store[key] = value; },
  window: () => ({ active: false, platform: "macos" }),
  layout: () => ({ id: "sidebar", size: { px: host.width } }),
};
const local = new Map();
Object.defineProperty(globalThis, "localStorage", { configurable: true, value: { getItem: (k) => local.get(k) ?? null, setItem: (k, v) => local.set(k, String(v)), removeItem: (k) => local.delete(k) } });

// The app's modules (as link.test.mjs stubs them): all three resolve to one that exports the host above.
const stub = "data:text/javascript," + encodeURIComponent(Object.keys(globalThis.host).map((k) => `export const ${k} = globalThis.host.${k};`).join(""));
register("data:text/javascript," + encodeURIComponent(`export async function resolve(spec, context, next) { return ["gpui-kit", "gpui-base", "herdr"].includes(spec) ? { url: ${JSON.stringify(stub)}, shortCircuit: true } : next(spec, context); }`));

const space = (id, name, active = false) => ({ id, name, active, machine: null, folder: "", status: null, tabs: [{ id: `t-${id}`, name: "1", named: false }] });
const agent = (address, spaceId, extra = {}) => ({ address, space: spaceId, space_name: spaceId, tab: `t-${spaceId}`, pane: address, status: "idle", seq: 1, ...extra });
host.spaces = [space("s1", "mine", true), space("s2", "theirs"), space("s3", "stray")];

const cx = { notify() {}, spawn: (f) => f(cx), timer: { every() {} } };
const { default: Spaces } = await import("../foreman-spaces/main.js");
const spacesView = new Spaces();
spacesView.init(null, cx);
spacesView.render();
assert.equal(store["foreman.spaces.orgs"], undefined, "not yet published before projects.json is read");
assert.equal(store["foreman.spaces.tab"], "personal", "declare the tab before its map arrives");
await new Promise((done) => setTimeout(done, 0));
spacesView.render();
assert.deepEqual(store["foreman.spaces.orgs"], { s1: "personal", s2: "work" }, "the map the Agents list reads");
assert.deepEqual(store["foreman.spaces.lanes"], { a: "personal", b: "work" }, "the map the Cockpit reads");
const published = store["foreman.spaces.orgs"];
spacesView.render();
assert.equal(store["foreman.spaces.orgs"], published, "an unchanged map is not rewritten");

// A personal agent, a pinned work one, a plain work one, one in no lane, and a work sub-agent of the personal one that has its own pane.
host.agents = [agent("me", "s1"), agent("pin", "s2", { pinned: true }), agent("job", "s2", { status: "blocked" }), agent("lost", "s3"), agent("kid", "s2")];
host.terminals = host.agents.map((a) => ({ address: a.address, state: "live", labels: {}, parent: a.address === "kid" ? "me" : undefined }));

const { default: Agents } = await import("./main.js");
const view = new Agents();
view.init(null, cx);
const rows = () => ids(view.render(cx)).filter((id) => /^(ag|sub)-(?!list$|sort$)/.test(id)).sort();
const work = ["ag-job", "ag-kid", "ag-pin"];

for (const [sort, width, name] of [["grouped", 268, "grouped"], ["priority", 268, "priority"], ["grouped", 44, "the rail"]]) {
  store["agents.sort"] = sort;
  host.width = width;
  delete store["foreman.spaces.tab"];
  assert.deepEqual(rows(), ["ag-me"], `${name}: Personal by default, its sub-agent of another org left out`);
  assert.deepEqual(host.order, ["me"], `${name}: the keyboard order is what is drawn`);
  store["foreman.spaces.tab"] = "work";
  assert.deepEqual(rows(), work, `${name}: the Work tab's agents, the pinned one too`);
  delete store["foreman.spaces.orgs"];
  assert.deepEqual(rows(), [], `${name}: Work with no map cannot show Personal`);
  store["foreman.spaces.orgs"] = published;
}

// A drop rewrites the stored order with the rows drawn: the other tab's agents keep their places in it.
store["agents.sort"] = "grouped";
host.width = 268;
store["foreman.spaces.tab"] = "personal";
host.agents = [agent("a", "s1"), agent("b", "s1"), agent("x", "s2"), agent("y", "s2")];
host.terminals = [];
const dragger = new Agents();
local.set("order", JSON.stringify(["y", "x"]));
dragger.init(null, cx);
dragger.render(cx);
dragger.gesture = { pressed: "b", over: "a" };
dragger.finish("a", cx);
assert.deepEqual(JSON.parse(local.get("order")), ["b", "a", "y", "x"]);

// ---- grouped by space: the brainer's row IS its space; its executors hang under it; what the header did still works
store["foreman.cockpit.models"] = { x1: { id: "claude-sonnet-5-6", project: "a", task: "long-task", run: "r", until: Infinity } };
host.spaces = [space("s1", "mine", true), space("s4", "plain")];
store["foreman.spaces.orgs"] = { s1: "personal", s4: "personal" };
const brain = agent("b1", "s1", { space_name: "mine", title: "brain", program: { name: "pi" }, app: "pi" });
host.agents = [agent("x1", "s1", { space_name: "mine", status: "working", title: "long-task" }), brain, agent("vps/z1", "s4", { space_name: "plain", program: { name: "htop" } })];
host.terminals = [{ address: "b1", name: "brain-a", state: "live", labels: { hw_brainer_model: "openai/gpt-6.2-sol" } },
  { address: "x1", state: "live", labels: { hw_task: "long-task", hw_project: "a", hw_run: "r" } }, { address: "vps/z1", state: "live", labels: {} },
  { address: "k1", state: "live", parent: "b1", name: "kid", labels: {}, status: "working" }];
local.delete("order");
const lane = new Agents();
lane.init(null, cx);
const nodesOf = (e) => (e?.node ? [e.node, ...e.node.kids.flatMap(nodesOf)] : []);
const textOf = (n) => n.kids.flatMap((k) => (typeof k === "string" ? [k] : k?.node ? textOf(k.node) : []));
const node = (id) => nodesOf(lane.render(cx)).find((n) => n.id === id);
const drawn = () => ids(lane.render(cx)).filter((id) => /^(ag-(?!list$|sort$)|sub-|sp-)/.test(id));
const click = { stop_propagation() { this.stopped = true; }, notify() {} };
assert.deepEqual(drawn(), ["ag-b1", "sub-k1", "ag-x1", "sp-s4", "ag-vps/z1"], "a space with a brainer has no header; one without keeps it");
assert.deepEqual(textOf(node("ag-b1")), ["mine", "GPT-6.2 Sol · <1m"], "the brainer carries its space's name; model and age are its second line");
assert.deepEqual(textOf(node("ag-x1")), ["long-task", "Sonnet 5.6 · <1m"]);
assert.deepEqual(textOf(node("ag-vps/z1")), ["htop", "<1m · vps"], "the machine is said");
assert.ok(node("agent-fold-b1") && !node("agent-fold-x1") , "the brainer keeps its icon, an executor under it hangs without one");
node("ag-b1").on_click();
assert.deepEqual(host.ran.at(-1), ["pane.focus", { pane: "b1" }], "a click focuses the brainer");
node("ag-b1").on_mouse_down();
assert.equal(lane.gesture.pressed, "sp-s1", "the brainer's row drags its space");
lane.gesture = { pressed: null, over: null };
node("ag-x1").on_mouse_down();
assert.equal(lane.gesture.pressed, "x1", "an executor's row drags itself");
lane.gesture = { pressed: null, over: null };
assert.equal(node("group-fold-sp-s1"), undefined);
node("ag-b1").on_hover(true, cx);
assert.ok(node("pin-b1"), "the pin shows with the pointer");
node("group-fold-sp-s1").on_click(null, click);
assert.ok(click.stopped, "folding does not focus the brainer");
assert.deepEqual(drawn(), ["sp-s1", "sp-s4", "ag-vps/z1"], "folded, the space is one row");
assert.deepEqual(textOf(node("sp-s1")), ["mine", "2"], "with its count");
assert.deepEqual(JSON.parse(local.get("folded")), ["sp-s1"], "kept across restarts");
node("sp-s1").on_mouse_down();
assert.equal(lane.gesture.pressed, "sp-s1", "a folded space drags too");
lane.gesture = { pressed: null, over: null };
node("sp-s1").on_click(null, cx);
assert.equal(drawn()[0], "ag-b1", "and unfolds on a click");
brain.pinned = true;
assert.deepEqual(drawn().filter((id) => !id.startsWith("sub-")), ["ag-b1", "sp-s1", "ag-x1", "sp-s4", "ag-vps/z1"], "a pinned brainer leaves its space a header");
brain.pinned = false;
// A click on a sub-agent's row goes to a terminal and opens nothing: its own when it has a pane, else its owner's (one that has
// finished under a live row included; a sub-agent of a sub-agent too).
host.terminals.push({ address: "k2", state: "live", parent: "k1", name: "grandkid", labels: {}, status: "idle" });
for (const id of ["sub-k1", "sub-k2"]) {
  host.ran.length = 0;
  node(id).on_click();
  assert.deepEqual(host.ran, [["pane.focus", { terminal: "b1" }]], `${id} goes to its owner's terminal`);
}
host.agents.push(agent("k1", "s1", { space_name: "mine", title: "kid" }));
host.ran.length = 0;
node("sub-k2").on_click();
assert.deepEqual(host.ran, [["pane.focus", { terminal: "k1" }]], "the nearest owner with a pane");
node("sub-k1").on_click();
assert.deepEqual(host.ran.at(-1), ["pane.focus", { terminal: "k1" }], "a sub-agent with its own pane is its own");
host.agents.pop();
host.terminals.pop();
store["agents.sort"] = "priority";
assert.ok(textOf(node("ag-b1")).includes("· brain"), "the priority view keeps its one-line rows");
host.width = 44;
assert.deepEqual(drawn(), ["ag-x1", "ag-b1", "ag-vps/z1"].sort((p, q) => drawn().indexOf(p) - drawn().indexOf(q)), "the rail lists agents alone");

console.log("tab.test.mjs: the Agents list follows the Personal / Work tab");
