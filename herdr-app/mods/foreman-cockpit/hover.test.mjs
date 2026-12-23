// The app's tooltip is a plain label as wide as its text, so a report on hover drew an unstyled bar across the whole window
// (look C, 2026-11-09): a row shows its report and what waits wrapped under it, and a tooltip is only one of these short texts.
// Run by setup/tests/1272.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

const here = new URL("./", import.meta.url).pathname;
const SHORT = ["hint", "metaDetail(r, now)", "o.label"]; // an agent's type and model; a model's id, percent and age; a button's name
for (const f of readdirSync(here).filter((f) => f.endsWith(".js"))) {
  for (const [, text] of readFileSync(here + f, "utf8").matchAll(/\.tooltip\((.*?)\)(?=$|[\s.\]])/gm)) assert.ok(SHORT.includes(text), `${f} sets a tooltip that is not a known short text: ${text}`);
}
console.log("ok - only short tooltips in the cockpit");
