// Run: node herdr-app/mods/foreman-issues/views.test.mjs (setup/tests/1272 runs every mod's tests).
import assert from "node:assert/strict";
import * as V from "./views.js";

const failed = [];
const item = (name, fn) => { try { fn(); } catch (e) { failed.push(`${name}: ${e.message.split("\n")[0]}`); } };

item("1 a first run offers 'Ready to dispatch' (open, no executor) and 'In flight'", () => {
  const s = V.parseStore(null);
  assert.deepEqual(s.views.map((v) => v.name), ["Ready to dispatch", "In flight"]);
  assert.deepEqual([s.views[0].filter.state, s.views[0].filter.work], ["open", "none"]);
  assert.equal(s.bad, false);
});
item("2 a view keeps its filter apart from its display, and reopens as saved", () => {
  const filter = { group: "personal", scope: "author", state: "any", repo: "o/r", work: "active", text: "chip" };
  const display = { grouping: "none", order: "number" };
  const { store, error } = V.save(V.parseStore(null), "  My   queue ", filter, display);
  assert.equal(error, null);
  const back = V.parseStore(V.serialize(store));
  const v = back.views.find((x) => x.name === "My queue");
  assert.deepEqual(v.filter, filter);
  assert.deepEqual(v.display, display);
  assert.equal(V.activeView(back, filter, display), "My queue");
  assert.equal(V.activeView(back, filter, { ...display, order: "updated" }), null, "a different display is not that view");
});
item("3 saving a name twice replaces it in place; an empty name or a full store is refused", () => {
  let s = V.parseStore(null);
  s = V.save(s, "Ready to dispatch", { ...V.FILTER, state: "closed" }, V.DISPLAY).store;
  assert.equal(s.views.length, 2);
  assert.equal(s.views[0].filter.state, "closed", "replaced where it stood");
  assert.match(V.save(s, "   ", V.FILTER, V.DISPLAY).error, /Name/);
  let full = { views: [], handed: {}, bad: false };
  for (let i = 0; i < V.MAX_VIEWS; i++) full = V.save(full, `v${i}`, V.FILTER, V.DISPLAY).store;
  assert.match(V.save(full, "one more", V.FILTER, V.DISPLAY).error, /At most/);
});
item("4 unknown or hostile values fall back to defaults, never into the screen", () => {
  const v = V.parseStore(JSON.stringify({ version: 1, views: [{ name: "x\u001b[31m", filter: { state: "weird", work: 3, repo: 5, text: 7 }, display: { order: "zzz" } }] })).views[0];
  assert.equal(v.name, "x [31m");
  assert.deepEqual(v.filter, V.FILTER);
  assert.deepEqual(v.display, V.DISPLAY);
});
item("5 a file that is not ours is 'bad' and shows the seed; saving then replaces it", () => {
  for (const text of ["not json", JSON.stringify({ version: 9, views: [] }), "[]"]) {
    const s = V.parseStore(text);
    assert.equal(s.bad, true, text);
    assert.equal(s.views.length, 2);
  }
  assert.equal(V.save(V.parseStore("junk"), "n", V.FILTER, V.DISPLAY).store.bad, false);
});
item("6 remove drops one view; the handed marks survive the round trip", () => {
  let s = V.markHanded(V.parseStore(null), "o/r#4", 1700000000000);
  s = V.remove(s, "In flight");
  const back = V.parseStore(V.serialize(s));
  assert.deepEqual(back.views.map((v) => v.name), ["Ready to dispatch"]);
  assert.deepEqual(back.handed, { "o/r#4": 1700000000000 });
});
item("7 display order: by number descending, or gh's update order untouched", () => {
  const rows = [{ number: 3 }, { number: 9 }, { number: 5 }];
  assert.deepEqual(V.ordered(rows, "number").map((r) => r.number), [9, 5, 3]);
  assert.deepEqual(V.ordered(rows, "updated").map((r) => r.number), [3, 9, 5]);
});
item("8 a handed mark that is not a real time is dropped (it would break the preview's render)", () => {
  const s = V.parseStore(JSON.stringify({ version: 1, views: [], handed: { a: 1e300, b: -5, c: 1700000000000, d: "x" } }));
  assert.deepEqual(s.handed, { c: 1700000000000 });
});

if (failed.length) { console.error(failed.join("\n")); process.exit(1); }
console.log("views: 8 items green");
