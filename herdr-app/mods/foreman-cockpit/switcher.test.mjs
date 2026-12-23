// Run: node herdr-app/mods/foreman-cockpit/switcher.test.mjs (setup/tests/1261 runs it).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { activeChild, switchBarPx, switchOf } from "./switcher.js";

const here = new URL(".", import.meta.url).pathname;
// Every look's layout (foreman = C, foreman-d, foreman-g): a switch block and a stack, naming the same stack and children.
const find = (n, id) => (n.id === id ? n : (n.children ?? []).map((c) => find(c, id)).find(Boolean));
for (const name of ["foreman", "foreman-d", "foreman-g"]) {
  const layout = JSON.parse(readFileSync(`${here}../../layouts/${name}.json`, "utf8"));
  const sw = switchOf(find(layout, "right-tabs").content.props);
  assert.ok(sw, `${name}: right-tabs carries a switch`);
  const stack = find(layout, sw.stack);
  assert.equal(stack?.type, "stack", "the switch names a stack");
  assert.deepEqual(sw.items.map((i) => i.label), ["Cockpit", "Issues", "Ports", "History"]);
  assert.deepEqual(sw.items.map((i) => i.child), stack.children.map((c) => c.id), "every label reaches a child, in order");
  assert.equal(activeChild(layout, sw.stack), "cockpit-body", "the cockpit shows first");
  assert.deepEqual(stack.children.map((c) => c.content.mod), ["foreman-cockpit", "foreman-issues", "foreman-ports", "foreman-history"]);
  // The bar is two rows (labels; live count + look switcher): a block of one row clips the count and C D G.
  assert.equal(find(layout, "right-tabs").size.px, switchBarPx(name), `${name}: right-tabs is two rows tall`);
  // Changes stays off: no node of the right column shows it.
  assert.ok(!JSON.stringify(find(layout, "cockpit")).includes("changes"), `${name}: Changes is not in the right column`);
}

// activeChild follows the live tree, not the file.
assert.equal(activeChild({ id: "r", children: [{ id: "s", type: "stack", active: "b", children: [] }] }, "s"), "b");
assert.equal(activeChild({ id: "r" }, "s"), null);
assert.equal(activeChild(null, "s"), null);
assert.equal(switchOf({}), null);
assert.equal(switchOf({ switch: { stack: "s", items: [{ child: 1 }] } }), null);
console.log("switcher: layout, labels and active child hold");

// The look switcher: C, D, G in order, each naming a layout file that exists; the shown one is marked.
{
  const { LOOK_LAYOUTS, shownLook } = await import("./switcher.js");
  const { existsSync } = await import("node:fs");
  const dir = new URL("../../layouts/", import.meta.url).pathname;
  if (LOOK_LAYOUTS.map((l) => l.label).join("") !== "CDG") throw new Error("look switcher labels are not C, D, G");
  for (const l of LOOK_LAYOUTS) if (!existsSync(`${dir}${l.name}.json`)) throw new Error(`look ${l.label}: no layouts/${l.name}.json`);
  if (shownLook("foreman-d") !== "foreman-d" || shownLook("main") !== null) throw new Error("shownLook marks the wrong look");
}
