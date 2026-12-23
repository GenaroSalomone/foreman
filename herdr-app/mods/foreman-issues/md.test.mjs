// Run: node herdr-app/mods/foreman-issues/md.test.mjs (setup/tests/1261 runs it).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { chip, parseBlocks } from "./md.js";

const b = parseBlocks("# Title\n\nsome **bold**\nmore\n\n- a\n- b\n\n1. x\n2. y\n\n> quoted\n> twice\n\n```js\nconst a = 1;\n\nlet b;\n```\n\n---\n\n## Two ##\n");
assert.deepEqual(b.map((x) => x.t), ["h", "p", "list", "list", "quote", "code", "hr", "h"]);
assert.deepEqual(b[0], { t: "h", level: 1, text: "Title" });
assert.equal(b[1].text, "some **bold**\nmore");
assert.deepEqual([b[2].ordered, b[2].items, b[3].ordered], [false, ["a", "b"], true]);
assert.equal(b[4].text, "quoted\ntwice");
assert.deepEqual([b[5].lang, b[5].text], ["js", "const a = 1;\n\nlet b;"], "a blank line inside a fence stays code");
assert.equal(b[7].text, "Two");
assert.deepEqual(parseBlocks("```\nunclosed\n# not a heading"), [{ t: "code", lang: "", text: "unclosed\n# not a heading" }]);
assert.deepEqual(parseBlocks(null), []);
assert.deepEqual(parseBlocks("---\nkind: review\nasked: investigate\n---\n\n# Brief\n").slice(0, 2),
  [{ t: "code", lang: "yaml", text: "kind: review\nasked: investigate" }, { t: "h", level: 1, text: "Brief" }], "front matter is a yaml block, one key per line");
assert.deepEqual(parseBlocks("text\n\n---\nmore\n---\n").map((x) => x.t), ["p", "hr", "p", "hr"], "a rule further down is not front matter");
assert.deepEqual(chip("d73a4a"), { fg: "#d73a4a", bg: "#d73a4a22", line: "#d73a4a66" });
assert.equal(chip("nope"), null);
// Pipe tables: an executor's checks.md has no outer pipes and no separator row.
{
  const checks = readFileSync(new URL("./checks.fixture.md", import.meta.url), "utf8");
  const t = parseBlocks(checks);
  assert.deepEqual(t.map((x) => x.t), ["table"], "checks.md is one table block");
  assert.deepEqual(t[0].head, ["requirement", "verdict", "evidence", "correction"]);
  assert.equal(t[0].rows.length, 13);
  assert.ok(t[0].rows.every((r) => r.length === 4));
  const g = parseBlocks("intro\n\n| a | b |\n|---|:-:|\n| 1 | 2 |\n| 3 | 4 |\n\nafter");
  assert.deepEqual(g.map((x) => x.t), ["p", "table", "p"]);
  assert.deepEqual([g[1].head, g[1].rows], [["a", "b"], [["1", "2"], ["3", "4"]]], "the separator row is dropped");
  assert.deepEqual(parseBlocks("use a | b here").map((x) => x.t), ["p"], "one pipe in prose is a paragraph");
  assert.deepEqual(parseBlocks("x | y\nplain line").map((x) => x.t), ["p"], "one row is not a table");
  assert.deepEqual(parseBlocks("a | b\nc | d | e").map((x) => x.t), ["p"], "rows of different widths are not a table");
}
console.log("issues markdown: blocks and label chips hold");
