// The Agents drag: the order it keeps (order.js) and its wiring in main.js. Run: node herdr-app/mods/foreman-agents/order.test.mjs (setup/tests/1272 runs it).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { IDLE, enter, press, release } from "./reorder.js";
import { brainerFirst } from "./group.js";
import { applyOrder, arrange, barOf, drawnSubs, dropKind, lanes, look, moveTo, orderFrom, orderText, placeGroups, settle, tailsOf } from "./order.js";

const item = (name, f) => { f(); console.log(`ok - ${name}`); };
const ag = (...names) => names.map((address) => ({ address }));
const names = (ms) => ms.map((m) => m.address);
const read = (rel) => readFileSync(new URL(rel, import.meta.url), "utf8");

item("with no order kept the group is drawn as it came (the old behaviour); a kept order draws it", () => {
  assert.deepEqual(names(applyOrder(ag("a", "b", "c"), [])), ["a", "b", "c"]);
  assert.deepEqual(names(applyOrder(ag("a", "b", "c"), ["c", "a", "b"])), ["c", "a", "b"]);
});

item("a new agent goes after the ordered ones, in the order it came; a gone one is ignored", () => {
  assert.deepEqual(names(applyOrder(ag("n1", "a", "n2", "b"), ["b", "a"])), ["b", "a", "n1", "n2"]);
  assert.deepEqual(names(applyOrder(ag("a", "b"), ["gone", "b", "also-gone", "a"])), ["b", "a"]);
});

item("the order is stored as JSON and read back tolerant of anything else", () => {
  assert.deepEqual(orderFrom(orderText(["x", "y"])), ["x", "y"]);
  for (const bad of [null, undefined, "", "{", '{"a":1}', "3"]) assert.deepEqual(orderFrom(bad), [], String(bad));
  assert.deepEqual(orderFrom('["x",4,"y","x"]'), ["x", "y"], "only strings, no repeats");
});

item("moveTo takes the dragged id to the 1-based slot of the target, like space.move", () => {
  assert.deepEqual(moveTo(["a", "b", "c", "d"], "a", 3), ["b", "c", "a", "d"]);
  assert.deepEqual(moveTo(["a", "b", "c", "d"], "d", 2), ["a", "d", "b", "c"]);
  assert.deepEqual(moveTo(["a", "b"], "a", 9), ["b", "a"], "an index past the end is the end");
  assert.deepEqual(moveTo(["a", "b", "c"], "c", 0), ["c", "a", "b"], "and before the start is the start");
});

// Pinned, and three spaces as main.js builds them (the brainer first in a space group). The Spaces list's order is s1, s2, s3 (s3 holds only its brainer,
// as most of Ana's do), on this computer; s9 is a space on another machine.
const brainers = new Set(["s1-brain", "s2-brain", "s3-brain", "s9-brain", "p3-brain"]);
const isBrainer = (m) => brainers.has(m.address);
const spaces = [{ id: "s1" }, { id: "s2" }, { id: "s3" }, { id: "s9", machine: "vps" }];
const groups = [
  { id: "pinned", space: null, brainerFirst: false, members: ag("p1", "p2", "p3-brain") },
  { id: "sp-s1", space: "s1", brainerFirst: true, members: ag("s1-brain", "x1", "x2", "x3") },
  { id: "sp-s2", space: "s2", brainerFirst: true, members: ag("s2-brain", "y1", "y2") },
  { id: "sp-s3", space: "s3", brainerFirst: true, members: ag("s3-brain") },
  { id: "sp-s9", space: "s9", brainerFirst: true, members: ag("s9-brain", "z1") },
];
const view = { groups, spaces, isBrainer };
const rows = lanes(groups);
// A whole drag from the press to what it ends in, as main.js runs it: the reducer's action, then settle.
const drop = (from, to) => settle(view, release(press(IDLE, from), to, rows).action);

item("lanes lists every header of a space and every row, in display order (Pinned has no header)", () => {
  assert.deepEqual(rows.map((r) => r.id), ["p1", "p2", "p3-brain", "sp-s1", "s1-brain", "x1", "x2", "x3", "sp-s2", "s2-brain", "y1", "y2", "sp-s3", "s3-brain", "sp-s9", "s9-brain", "z1"]);
});

item("a space header dropped on another group's header or row moves the whole space: the Spaces list's own space.move", () => {
  // s1 (slot 1) dropped on s2 (slot 2): after it, as the Spaces list does when s1 is dropped on s2.
  assert.deepEqual(drop("sp-s1", "sp-s2"), { move: { id: "s1", index: 2 } });
  assert.deepEqual(drop("sp-s1", "y1"), { move: { id: "s1", index: 2 } }, "a row of the target group is the target group");
  assert.deepEqual(drop("sp-s1", "s2-brain"), { move: { id: "s1", index: 2 } }, "its brainer too");
  assert.deepEqual(drop("sp-s2", "sp-s1"), { move: { id: "s2", index: 1 } }, "and up");
  assert.deepEqual(drop("sp-s2", "x3"), { move: { id: "s2", index: 1 } }, "up, onto a row");
  assert.deepEqual(drop("sp-s1", "sp-s3"), { move: { id: "s1", index: 3 } }, "a group that holds only its brainer is a target too");
  assert.deepEqual(drop("sp-s3", "sp-s1"), { move: { id: "s3", index: 1 } });
  // It is what the Spaces list sends for the same two spaces.
  const sp = spaces.map((s) => ({ id: s.id }));
  assert.deepEqual(release(press(IDLE, "s1"), "s3", sp).action.args, { id: "s1", index: 3 });
});

item("a row never leaves its group: dropped on another group (header or row) it does nothing, the brainer included", () => {
  assert.equal(drop("x1", "y1"), null);
  assert.equal(drop("x1", "sp-s2"), null);
  assert.equal(drop("y2", "x3"), null);
  assert.equal(drop("x1", "s3-brain"), null);
  assert.equal(drop("s1-brain", "y1"), null);
  assert.equal(drop("s3-brain", "sp-s1"), null);
  assert.equal(drop("x2", "sp-s1"), null, "nor on the header of its own group");
});

item("a header press that does not leave the header is a click: the fold is the header's own on_click, no move", () => {
  assert.equal(drop("sp-s1", "sp-s1"), null);
  assert.deepEqual(release(press(IDLE, "sp-s1"), "sp-s1", rows).action, { run: "space.select", args: { id: "sp-s1" } });
  assert.equal(dropKind(view, "sp-s1", "sp-s1"), "self");
  assert.equal(drop("sp-s1", "x2"), null, "dropped on a row of its own group: nothing");
  assert.equal(drop("sp-s1", "s1-brain"), null);
});

item("inside a group a row reorders; the brainer stays first and is neither moved nor displaced there", () => {
  assert.deepEqual(drop("x3", "x1"), { order: ["p1", "p2", "p3-brain", "s1-brain", "x3", "x1", "x2", "s2-brain", "y1", "y2", "s3-brain", "s9-brain", "z1"] });
  assert.equal(drop("s1-brain", "x2"), null, "the brainer does not go below its executors");
  assert.equal(drop("x2", "s1-brain"), null, "nor does an executor go above it");
  assert.equal(drop("s3-brain", "s3-brain"), null, "a click is not a move (its own on_click)");
  assert.equal(settle(view, { run: "space.select", args: { id: "x1" } }), null);
  assert.equal(settle(view, null), null);
});

item("Pinned reorders inside itself and has no header to drag, and no space moves onto it", () => {
  assert.deepEqual(drop("p1", "p3-brain"), { order: ["p2", "p3-brain", "p1", "s1-brain", "x1", "x2", "x3", "s2-brain", "y1", "y2", "s3-brain", "s9-brain", "z1"] }, "a brainer in Pinned is an ordinary row");
  assert.equal(drop("p1", "x1"), null);
  assert.equal(drop("x1", "p1"), null);
  assert.equal(drop("sp-s1", "p1"), null, "a space header dropped on Pinned");
  assert.equal(drop("pinned", "sp-s1"), null, "Pinned has no header to press");
  assert.equal(dropKind(view, "sp-s1", "pinned"), null);
  assert.equal(dropKind(view, "pinned", "sp-s1"), null, "even asked directly (it is no lane): Pinned is not a space");
});

item("a space on another machine is no target, as in the Spaces list", () => {
  assert.equal(drop("sp-s1", "sp-s9"), null);
  assert.equal(drop("sp-s1", "z1"), null);
  assert.equal(drop("sp-s9", "sp-s1"), null);
  assert.equal(drop("x1", "z1"), null);
  assert.equal(release(press(IDLE, "s1"), "s9", spaces).action, null);
});

item("a group the Spaces list does not know, and a priority section, are not moved", () => {
  const odd = { groups: [{ id: "sp-q", space: "q", brainerFirst: true, members: ag("q1") }, groups[1], { id: "sec-4", space: null, brainerFirst: false, members: ag("w1") }], spaces, isBrainer };
  const dropOdd = (from, to) => settle(odd, release(press(IDLE, from), to, lanes(odd.groups)).action);
  assert.equal(dropOdd("sp-s1", "sp-q"), null);
  assert.equal(dropOdd("sp-q", "sp-s1"), null);
  assert.equal(dropOdd("sp-s1", "w1"), null);
  assert.equal(dropOdd("sec-4", "sp-s1"), null, "a section header is not a handle");
  assert.equal(dropOdd("x1", "q1"), null);
});

item("the groups are drawn in the Spaces list's order: Pinned first, a space the list does not know last", () => {
  const g = (id, space) => ({ id, space });
  const drawn = placeGroups([g("pinned", null), g("sp-s3", "s3"), g("sp-q", "q"), g("sp-s1", "s1"), g("sp-r", "r"), g("sp-s2", "s2")], ["s1", "s2", "s3"]);
  assert.deepEqual(drawn.map((x) => x.id), ["pinned", "sp-s1", "sp-s2", "sp-s3", "sp-q", "sp-r"]);
  assert.deepEqual(placeGroups([g("sp-b", "b"), g("sp-a", "a")], []).map((x) => x.id), ["sp-b", "sp-a"], "no spaces known: as it came");
});

item("the gesture is drawn: the dragged row dims, an insertion line marks the target", () => {
  const at = (pressed, over) => look(view, { pressed, over });
  assert.deepEqual([...at("x3", "x3").dim], [], "a press that has not left its row draws nothing");
  assert.equal(at("x3", "x3").line, null);
  // Inside a group: the row dims, the line is on the target row, below when going down and above when going up.
  assert.deepEqual([...at("x1", "x3").dim], ["x1"]);
  assert.deepEqual(at("x1", "x3").line, { id: "x3", edge: "bottom" });
  assert.deepEqual(at("x3", "x1").line, { id: "x1", edge: "top" });
  // A row on another group: it dims, no line anywhere (it does not go there).
  assert.deepEqual([...at("x1", null).dim], ["x1"]);
  assert.equal(at("x1", null).line, null);
  assert.equal(at("x1", "p1").line, null);
  assert.equal(look(view, { pressed: null, over: null }).line, null);
  assert.equal(look(null, { pressed: "x1", over: "y1" }).line, null, "no view (priority, the rail): nothing is drawn");
});

item("the header drag is drawn between groups: the whole group dims, the line is on the edge of the target group, never between two rows", () => {
  const at = (pressed, over) => look(view, { pressed, over });
  assert.deepEqual([...at("sp-s1", "sp-s1").dim], [], "a press that has not left its header draws nothing");
  assert.equal(at("sp-s1", "sp-s1").line, null);
  const all = ["sp-s1", "s1-brain", "x1", "x2", "x3"];
  assert.deepEqual([...at("sp-s1", "sp-s2").dim].sort(), [...all].sort(), "the header and every row of the group");
  assert.deepEqual(at("sp-s1", "sp-s2").line, { id: "y2", edge: "bottom" }, "going down: after the target group's last row");
  assert.deepEqual(at("sp-s1", "y1").line, { id: "y2", edge: "bottom" }, "over a row of the target group it is the same line");
  assert.deepEqual(at("sp-s2", "sp-s1").line, { id: "sp-s1", edge: "top" }, "going up: above the target group's header");
  assert.deepEqual(at("sp-s2", "x2").line, { id: "sp-s1", edge: "top" });
  assert.deepEqual(at("sp-s1", "sp-s3").line, { id: "s3-brain", edge: "bottom" });
  // A folded target has no rows drawn: the line goes under its header.
  const folded = { ...view, folded: new Set(["sp-s2"]) };
  assert.deepEqual(look(folded, { pressed: "sp-s1", over: "sp-s2" }).line, { id: "sp-s2", edge: "bottom" });
  assert.deepEqual(look(folded, { pressed: "sp-s3", over: "sp-s2" }).line, { id: "sp-s2", edge: "top" }, "going up it is the header's top either way");
  // No target (its own rows, Pinned, another machine, nowhere): it dims, no line.
  for (const over of ["x1", "p1", "sp-s9", null]) {
    assert.equal(at("sp-s1", over).line, null, String(over));
    assert.deepEqual([...at("sp-s1", over).dim].sort(), [...all].sort(), String(over));
  }
});

item("enter lets the pointer over a target dropKind accepts and no other", () => {
  const over = (from, to) => enter(press(IDLE, from), to, dropKind(view, from, to) !== null).over;
  assert.equal(over("x1", "x2"), "x2");
  assert.equal(over("x1", "x1"), "x1");
  assert.equal(over("x1", "y1"), null, "a row has no line on another group");
  assert.equal(over("x1", "sp-s2"), null);
  assert.equal(over("x1", "s1-brain"), null, "no line on the brainer of its own group");
  assert.equal(over("x1", "p1"), null);
  assert.equal(over("sp-s1", "sp-s2"), "sp-s2");
  assert.equal(over("sp-s1", "y1"), "y1");
  assert.equal(over("sp-s1", "sp-s1"), "sp-s1");
  assert.equal(over("sp-s1", "x1"), null, "no line inside its own group");
  assert.equal(over("sp-s1", "p1"), null);
});

item("a drag inside a group, from press to what is kept, reorders it and survives a restart", () => {
  const { order } = drop("x3", "x1");
  const kept = orderText(order);
  // A restart: the same agents, plus a new one, read the stored text back.
  const members = ag("s1-brain", "x1", "x2", "x3", "x4");
  assert.deepEqual(names(brainerFirst(applyOrder(members, orderFrom(kept)), isBrainer)), ["s1-brain", "x3", "x1", "x2", "x4"]);
});

const main = read("./main.js");
item("main.js wires the reducer, keeps the order, runs the space move, and draws no drag in the priority view", () => {
  assert.match(main, /from "\.\/reorder\.js"/);
  assert.match(main, /from "\.\/order\.js"/);
  assert.match(main, /orderFrom\(localStorage\.getItem\("order"\)\)/, "the order is not read back");
  assert.match(main, /localStorage\.setItem\("order", orderText\(this\.order\)\)/, "the order is not kept");
  assert.match(main, /arrange\(groups, [^\n]*this\.order/, "the groups are not drawn by it");
  assert.match(main, /brainerFirst: false/, "Pinned must not be brainer-first");
  assert.match(main, /space: byPriority \? null : \(spaceOfTab\.get\(a\.tab\) \?\? a\.space\)/, "a space group does not know its space");
  assert.match(main, /this\.view = byPriority \|\| collapsed \? null : \{ groups, spaces: spaceList, isBrainer, folded: this\.folded, tails \}/, "priority and the rail must have no view (no drag)");
  assert.match(main, /if \(!this\.view\) return;/, "the list's mouse-up reaches finish in the priority view");
  assert.match(main, /if \(done\.move\) run\("space\.move", done\.move\)/, "a group move is the Spaces list's own action");
  // One wiring for what can be dragged: press starts, moving over reports the target, release ends.
  assert.match(main, /dragOn\(el, id\) \{\s*return el\s*\.on_mouse_down\("left", \(\) => this\.drag\(press\(this\.gesture, id\)\)\)\s*\.on_mouse_move\(\(_e, cx\) => this\.overHere\(id, cx\)\)\s*\.on_mouse_up\("left", \(_e, cx\) => this\.finish\(id, cx\)\)/, "a press, a move or a release is not wired");
  assert.match(main, /\.when\(this\.view !== null, \(el\) => this\.dragOn\(el, a\.address\)\)/, "a pinned row is not a handle");
  assert.match(main, /const handle = lead \? g\.id : a\.address;\s*return hoverOn\(this\.dragOn\(el, handle\), a, handle\);/, "a row is not a handle, or a brainer's does not drag its space");
  assert.match(main, /\.on_mouse_up\("left", \(_e, cx\) => this\.finish\(null, cx\)\)/, "the list ends a drag released between rows");
  assert.match(main, /if \(!hovered\) this\.drag\(leave\(/, "leaving the list cancels it");
  assert.match(main, /if \(this\.view !== null\) this\.overHere\(id, cx\)/, "a row reports the pointer under it by hover too");
  assert.match(main, /const g = this\.gesture;\s*this\.drag\(enter\(g, id, dropKind\(this\.view, g\.pressed, id\) !== null\), cx\);/, "a handler reads the gesture when the event comes: a press does not repaint, a render-time copy is stale");
  // The header of a space is the handle of the whole space; Pinned and the sections have none.
  assert.match(main, /const draggable = this\.view !== null && g\.space != null;/, "only a space header drags");
  assert.match(main, /\.when\(draggable, \(el\) => this\.dragOn\(el, g\.id\)/, "a header is not a handle");
  assert.match(main, /if \(on\) this\.overHere\(g\.id, cx\)/, "a header does not report the pointer under it by hover");
  assert.match(main, /\.when\(dim\.has\(g\.id\)/, "the dragged header does not dim");
  assert.match(main, /\.when\(line\?\.id === g\.id/, "the header does not draw the line");
  assert.match(main, /isBrainer, folded: this\.folded, tails \}/, "the view does not say which groups are folded");
  assert.match(main, /this\.toggleGroup\(g\.id\)/, "a header click no longer folds");
  assert.match(main, /this\.subRow\(t, s, shown, byPriority, bar\(s\), /, "a sub-row is not given its bar (M2)");
  assert.match(main, /barOf\(feel\.line, a, s\)/, "the bar is not decided by barOf");
  assert.match(main, /tailsOf\(rest, subsOf, this\.folded\)/, "the tails are not tailsOf's (M3)");
  assert.match(main, /look\(this\.view, this\.gesture\)/, "the gesture is not drawn");
  assert.match(main, /const done = settle\(this\.view, action\);\s*if \(!done\) return;/, "a click stays the row's focus, only a move is kept");
});

item("reorder.js is a byte copy of foreman-spaces' (a mod cannot import outside its folder)", () => {
  assert.equal(read("./reorder.js"), read("../foreman-spaces/reorder.js"));
});

item("the three looks place foreman-agents in the agents block", () => {
  for (const name of ["foreman", "foreman-d", "foreman-g"]) {
    const layout = JSON.parse(read(`../../layouts/${name}.json`));
    const find = (n, id) => (n.id === id ? n : (n.children ?? []).map((c) => find(c, id)).find(Boolean));
    assert.equal(find(layout, "agents").content.mod, "foreman-agents", name);
  }
});

item("the line below a group goes under its last row's unfolded sub-rows, not above them (F4)", () => {
  const v = { ...view, tails: new Map([["x3", "sub-k2"]]) };
  assert.deepEqual(look(v, { pressed: "sp-s1", over: "sp-s2" }).line, { id: "y2", edge: "bottom" }, "s2's last row has no sub-rows");
  assert.deepEqual(look(v, { pressed: "sp-s2", over: "sp-s1" }).line, { id: "sp-s1", edge: "top" }, "going up it is the header");
  assert.deepEqual(look(v, { pressed: "sp-s1", over: "sp-s1" }).line, null);
  assert.deepEqual(look({ ...v, tails: new Map([["y2", "sub-k9"]]) }, { pressed: "sp-s1", over: "sp-s2" }).line, { id: "sub-k9", edge: "bottom" });
  const folded = { ...v, tails: new Map([["y2", "sub-k9"]]), folded: new Set(["sp-s2"]) };
  assert.deepEqual(look(folded, { pressed: "sp-s1", over: "sp-s2" }).line, { id: "sp-s2", edge: "bottom" }, "a folded group wins over a tail");
});

item("a row dragged down onto a row with sub-rows puts the line under them; up, or with none, on the row (R6)", () => {
  const v = { ...view, tails: new Map([["x2", "sub-k1"]]) };
  assert.deepEqual(look(v, { pressed: "x1", over: "x2" }).line, { id: "sub-k1", edge: "bottom" });
  assert.deepEqual(look(v, { pressed: "x3", over: "x2" }).line, { id: "x2", edge: "top" });
  assert.deepEqual(look(v, { pressed: "x1", over: "x3" }).line, { id: "x3", edge: "bottom" });
});

const sub = (address) => ({ t: { address } });
item("drawnSubs/tailsOf: a folded row draws no sub-rows and names no tail; nested subs name the last one (R1, R3)", () => {
  const subsOf = new Map([["a", [sub("k1"), sub("k2")]], ["b", [sub("k3")]], ["c", []]]);
  const rows = ag("a", "b", "c", "d");
  assert.deepEqual([...tailsOf(rows, subsOf, new Set())], [["a", "sub-k2"], ["b", "sub-k3"]], "no sub-rows: no tail");
  assert.deepEqual([...tailsOf(rows, subsOf, new Set(["a"]))], [["b", "sub-k3"]], "folded: none");
  assert.deepEqual(drawnSubs(subsOf.get("a"), true), []);
  assert.deepEqual(drawnSubs(subsOf.get("a"), false), subsOf.get("a"));
});

item("barOf: the sub-row the line names draws it; a pinned row's never does, its twin under the parent does (R2, R3)", () => {
  const line = { id: "sub-k2", edge: "bottom" };
  assert.equal(barOf(line, { address: "p" }, sub("k2")), line);
  assert.equal(barOf(line, { address: "p" }, sub("k1")), null);
  assert.equal(barOf(null, { address: "p" }, sub("k2")), null);
  assert.equal(barOf(line, { address: "c", pinned: true }, sub("k2")), null, "the pinned copy of the same sub-row");
});

item("arrange: Spaces list order, the kept order inside a group, the brainer first where the group says so (was a regex over main.js)", () => {
  const g = [
    { id: "sp-s2", space: "s2", brainerFirst: true, members: ag("y1", "s2-brain", "y2") },
    { id: "pinned", space: null, brainerFirst: false, members: ag("p2", "p3-brain", "p1") },
    { id: "sp-s1", space: "s1", brainerFirst: true, members: ag("x1", "s1-brain", "x2") },
  ];
  const out = arrange(g, ["s1", "s2"], ["x2", "x1", "p1"], isBrainer);
  assert.deepEqual(out.map((x) => x.id), ["pinned", "sp-s1", "sp-s2"]);
  assert.deepEqual(out.map((x) => names(x.members)), [["p1", "p2", "p3-brain"], ["s1-brain", "x2", "x1"], ["s2-brain", "y1", "y2"]]);
});
