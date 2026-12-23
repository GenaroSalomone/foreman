// The Spaces drag (reorder.js) and its wiring in main.js. Run: node herdr-app/mods/foreman-spaces/reorder.test.mjs (setup/tests/1272 runs it).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { IDLE, enter, leave, press, release, sameMachine } from "./reorder.js";

const item = (name, f) => { f(); console.log(`ok - ${name}`); };
const list = [{ id: "a" }, { id: "b" }, { id: "c" }, { id: "r1", machine: "srv" }, { id: "r2", machine: "srv" }];

// The shipped mod's drop rule (the app's spaces/main.js 0.1.15, on_mouse_up): it moves only when a mouse-MOVE had put `over` on the
// row released on. Kept here as the reference the new rule must beat.
const shippedDrop = (s, id) => (s.pressed !== null && s.over === id && s.pressed !== id ? { run: "space.move", args: { id: s.pressed, index: list.findIndex((x) => x.id === id) + 1 } } : null);

item("a drag with every mouse-move reported moves the space to the row it is released on", () => {
  let s = press(IDLE, "a");
  s = enter(s, "b", true);
  s = enter(s, "c", true);
  assert.deepEqual(release(s, "c", list), { state: IDLE, action: { run: "space.move", args: { id: "a", index: 3 } } });
});

item("a drag whose mouse-moves are never delivered still drops where it is released (the shipped rule does not)", () => {
  const s = press(IDLE, "a"); // pressed on a, nothing reported over b, released on b
  assert.equal(shippedDrop(s, "b"), null, "the shipped rule: no move without a reported mouse-move");
  assert.deepEqual(release(s, "b", list).action, { run: "space.move", args: { id: "a", index: 2 } });
});

item("a release on the list between rows drops on the last row the pointer was over", () => {
  let s = press(IDLE, "c");
  s = enter(s, "a", true);
  assert.deepEqual(release(s, null, list).action, { run: "space.move", args: { id: "c", index: 1 } });
  assert.equal(release(press(IDLE, "c"), null, list).action, null, "no target was ever over: nothing happens");
});

item("a click (press and release on one row) selects it; a release with no press does nothing", () => {
  assert.deepEqual(release(press(IDLE, "b"), "b", list), { state: IDLE, action: { run: "space.select", args: { id: "b" } } });
  assert.deepEqual(release(IDLE, "b", list), { state: IDLE, action: null });
  assert.equal(release(press(IDLE, "b"), null, list).action, null, "the list's own mouse-up never selects");
});

item("a space goes only to a row of its own machine", () => {
  assert.equal(sameMachine(list, "a", "r1"), false);
  assert.equal(sameMachine(list, "r1", "r2"), true);
  assert.equal(sameMachine(list, "a", "zz"), false);
  const s = enter(press(IDLE, "a"), "r1", sameMachine(list, "a", "r1"));
  assert.equal(s.over, null, "a row of another machine is no target");
  assert.equal(release(press(IDLE, "a"), "r1", list).action, null, "and a release on it moves nothing");
});

item("enter reports a change only when there is one, and does nothing with no press", () => {
  const s = press(IDLE, "a");
  assert.equal(enter(s, "a", true), s, "the same row again: the same state, so no repaint");
  assert.equal(enter(IDLE, "b", true), IDLE);
  assert.notEqual(enter(s, "b", true), s);
});

item("leaving the list cancels the drag, so no row stays dimmed", () => {
  assert.equal(leave(enter(press(IDLE, "a"), "b", true)), IDLE);
  assert.equal(leave(IDLE), IDLE);
});

item("main.js draws from reorder.js and keeps no drop rule of its own", () => {
  const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
  assert.match(main, /from "\.\/reorder\.js"/);
  assert.doesNotMatch(main, /run\("space\.move", \{ id: from/, "the drop is the reducer's action, not an inline call (the grouping pass's own moves stay)");
  assert.match(main, /on_mouse_down\("left", \(\) => this\.drag\(press\(/);
  assert.match(main, /\.on_hover\(\(hovered, cx\) => \{ if \(hovered\) this\.drag\(enter\(/, "a row reports the pointer under it by hover too");
  assert.match(main, /\.on_mouse_up\("left", \(_e, cx\) => this\.finish\(w\.id, cx\)\)/);
  assert.match(main, /\.on_mouse_up\("left", \(_e, cx\) => this\.finish\(null, cx\)\)/, "the list ends a drag released between rows");
  assert.match(main, /if \(!hovered\) this\.drag\(leave\(/, "leaving the list cancels it");
});

item("the three looks place foreman-spaces in the spaces block", () => {
  for (const name of ["foreman", "foreman-d", "foreman-g"]) {
    const layout = JSON.parse(readFileSync(new URL(`../../layouts/${name}.json`, import.meta.url), "utf8"));
    const find = (n, id) => (n.id === id ? n : (n.children ?? []).map((c) => find(c, id)).find(Boolean));
    assert.equal(find(layout, "spaces").content.mod, "foreman-spaces", name);
  }
});
