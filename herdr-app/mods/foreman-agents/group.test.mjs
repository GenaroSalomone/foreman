// Grouped by space: the brainer first, executors after in their own order; a group's fold survives a restart. Run: node group.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { roleOf } from "./role.js";
import { brainerFirst, foldedFrom, foldedText } from "./group.js";

const t = (name, labels = {}) => ({ name, labels });
const ex = (n) => t(n, { hw_task: n, hw_run: "r", hw_project: "p" });
const terms = { a: ex("a"), b: ex("b"), c: t("brain-shop"), d: ex("d") };
const isBrainer = (m) => roleOf(terms[m]) === "brainer";
assert.deepEqual(brainerFirst(["a", "b", "c", "d"], isBrainer), ["c", "a", "b", "d"], "the brainer first, executors keep their order");
assert.deepEqual(brainerFirst(["a", "b"], isBrainer), ["a", "b"], "no brainer: unchanged");
assert.deepEqual(brainerFirst([], isBrainer), []);

assert.equal(foldedText(new Set(["sp-2", "sp-1"])), '["sp-1","sp-2"]');
assert.deepEqual([...foldedFrom('["sp-1"]')], ["sp-1"]);
for (const bad of [null, undefined, "", "{", '{"a":1}', "3"]) assert.equal(foldedFrom(bad).size, 0, String(bad));
assert.deepEqual([...foldedFrom('["sp-1",4]')], ["sp-1"]);

// The panel uses them: the grouped view orders through order.js's arrange (order.test.mjs), the fold is read at init and written on toggle.
const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
assert.match(main, /foldedFrom\(localStorage\.getItem\("folded"\)\)/, "folds are not read back");
assert.match(main, /localStorage\.setItem\("folded"/, "folds are not kept");
assert.match(main, /if \(!byPriority\) \{\s*groups = arrange\(/, "priority sort must stay as it was: the space order and the brainer-first are the grouped view's only");
console.log("group.test.mjs: brainer first, fold kept");
