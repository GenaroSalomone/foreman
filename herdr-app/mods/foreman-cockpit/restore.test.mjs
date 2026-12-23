// The app's start runs `brain restore --on-start` (restore.js; reboot-restore-brainers gap 1). Run by setup/tests/1272.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { restoreOnStart } from "./restore.js";

const item = async (name, f) => { await f(); console.log(`ok - ${name}`); };
const quiet = () => {};
const rec = (result) => {
  const calls = [];
  const exec = async (cmd, args, opts) => { calls.push({ cmd, args, opts }); if (result instanceof Error) throw result; return result; };
  return { calls, exec };
};

await item("it runs <brain>/bin/brain restore --on-start, the brain found beside props.verbs, ~ expanded", async () => {
  const { calls, exec } = rec({ code: 0, stdout: "brain restore --on-start: runs detached as pid 7\n", stderr: "" });
  const r = await restoreOnStart("~/agents/brain/cockpit/verbs.txt", "/Users/x", exec, quiet);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].cmd, "/Users/x/agents/brain/bin/brain");
  assert.deepEqual(calls[0].args, ["restore", "--on-start"]);
  assert.equal(r.state, "started");
  assert.match(r.text, /runs detached/);
});

await item("no verbs file named: nothing runs (there is no bin/ to find)", async () => {
  for (const v of [undefined, null, "", "/elsewhere/verbs.txt"]) {
    const { calls, exec } = rec({ code: 0, stdout: "", stderr: "" });
    const r = await restoreOnStart(v, "/Users/x", exec, quiet);
    assert.equal(r.state, "skipped", String(v));
    assert.equal(calls.length, 0, String(v));
  }
});

await item("a refusal or an exec that cannot start is failed, with what it said", async () => {
  let r = await restoreOnStart("/b/cockpit/verbs.txt", "/h", rec({ code: 1, stdout: "", stderr: "named no holder" }).exec, quiet);
  assert.deepEqual(r, { state: "failed", text: "named no holder" });
  r = await restoreOnStart("/b/cockpit/verbs.txt", "/h", rec(new Error("cannot run")).exec, quiet);
  assert.deepEqual(r, { state: "failed", text: "cannot run" });
});

await item("a real exec under /usr/bin:/bin reaches the brain by path", async () => {
  const dir = mkdtempSync(join(tmpdir(), "cockpit-restore-"));
  try {
    mkdirSync(join(dir, "cockpit")); mkdirSync(join(dir, "bin"));
    writeFileSync(join(dir, "cockpit", "verbs.txt"), "");
    writeFileSync(join(dir, "bin", "brain"), `#!/bin/sh\necho "$@" > '${dir}/called'\necho started\n`);
    chmodSync(join(dir, "bin", "brain"), 0o755);
    const exec = (cmd, args) => new Promise((ok) => execFile(cmd, args, { env: { PATH: "/usr/bin:/bin" } }, (e, stdout, stderr) => ok({ code: e ? e.code ?? 1 : 0, stdout, stderr })));
    const r = await restoreOnStart(join(dir, "cockpit", "verbs.txt"), "/h", exec, quiet);
    assert.equal(r.state, "started");
    assert.ok(existsSync(join(dir, "called")));
    assert.equal(readFileSync(join(dir, "called"), "utf8").trim(), "restore --on-start");
  } finally { rmSync(dir, { recursive: true, force: true }); }
});

await item("the outcome is logged, a failure with what it said (S1: main.js used to drop it)", async () => {
  const lines = [];
  await restoreOnStart("/b/cockpit/verbs.txt", "/h", rec({ code: 1, stdout: "", stderr: "named no holder" }).exec, (l) => lines.push(l));
  assert.deepEqual(lines, ["foreman-cockpit: brain restore --on-start failed: named no holder"]);
  lines.length = 0;
  await restoreOnStart(undefined, "/h", rec({ code: 0 }).exec, (l) => lines.push(l));
  assert.match(lines[0], /^foreman-cockpit: brain restore --on-start skipped: no props.verbs/);
});

await item("the cockpit body's init runs it; the switch block and a dialog's guard do not", () => {
  const src = readFileSync(new URL("./main.js", import.meta.url), "utf8");
  const init = src.slice(src.indexOf("  init(_props, cx) {"), src.indexOf("\n  }\n", src.indexOf("  init(_props, cx) {")));
  const sw = init.indexOf("if (switchOf(p) || this.dialog !== null) return;");
  const call = init.indexOf("restoreOnStart(p?.verbs, home(), exec, console.log)");
  assert.ok(sw > 0 && call > sw, "restoreOnStart is called in init, after the switch block and the dialog guard return");
});
