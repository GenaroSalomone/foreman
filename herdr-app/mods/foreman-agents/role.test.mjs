// The role rule of the Agents list: a brainer is a terminal named brain-<lane> with no hw_task,
// an executor carries hw_task, anything else keeps the app's own icon. Run: node role.test.mjs
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { ROLE_ICON, roleIcon, roleOf } from "./role.js";

const executor = { name: "emails-de-prospectos", labels: { hw_task: "emails-de-prospectos", hw_run: "20261111-113928-55935", hw_project: "shop" } };
const brainer = { name: "brain-shop", labels: { "herdr.space": "shop" } };

assert.equal(roleOf(executor), "executor");
assert.equal(roleOf(brainer), "brainer");
// A terminal named like a brainer that carries hw_task is an executor: the label wins over the name.
assert.equal(roleOf({ name: "brain-shop", labels: { hw_task: "x" } }), "executor");
// Anything else, including a missing field, is neither: never guessed from a title.
for (const t of [{ name: "zsh", labels: {} }, { name: "brain", labels: {} }, { name: "brain-", labels: {} }, { name: "my brain-notes" },
  { title: "brain-shop" }, { name: null, labels: null }, {}, null, undefined]) assert.equal(roleOf(t), "other", JSON.stringify(t));
assert.equal(roleOf({ name: "x", labels: { hw_task: "" } }), "other");
// A lane's dev server carries the task's labels plus an hw_role: not an executor.
assert.equal(roleOf({ name: "web", labels: { hw_task: "x", hw_run: "r", hw_project: "p", hw_role: "dev" } }), "other");

assert.equal(roleIcon(brainer), "mods/foreman-agents/brain.svg");
assert.equal(roleIcon(executor), "mods/foreman-agents/hard-hat.svg");
assert.equal(roleIcon({ name: "zsh" }), null);

// Each icon is a file of the mod's own folder, one color (currentColor, so the row's text color paints it), no fixed fill.
for (const path of Object.values(ROLE_ICON)) {
  const file = new URL(`../../${path}`, import.meta.url);
  assert.ok(existsSync(file), `${path} is missing`);
  const svg = readFileSync(file, "utf8");
  assert.match(svg, /currentColor/, `${path} does not follow the text color`);
  assert.doesNotMatch(svg, /#[0-9a-f]{3,8}\b|rgb\(/i, `${path} fixes a color`);
}
// The row draws it: main.js reads the role through role.js, from the terminal's own record (terminals(), keyed by address).
const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
assert.match(main, /from "\.\/role\.js"/, "main.js does not import ./role.js");
assert.match(main, /const terminal = byAddress\.get\(a\.address\);\s*const role = roleIcon\(terminal\);/, "a row's icon is not its terminal's role icon");

console.log("role.test.mjs: brainer, executor, other; two icons in currentColor");
