import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
assert.ok(!main.includes('chatgpt · Ver uso ↗'), "ChatGPT must show usage, not just a link");
assert.ok(main.includes('l.account === "chatgpt"'), "ChatGPT usage row retains its link");

const test = fileURLToPath(new URL("./codex-usage.test.py", import.meta.url));
const result = spawnSync("python3", [test], { stdio: "inherit" });
if (result.status !== 0) process.exit(result.status || 1);
