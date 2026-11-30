// A REAL pi brainer session, over RPC, against a LOCAL scripted provider (setup/pi/stub-provider.mjs: no quota, no network):
// the three rules of setup/pi/hw-brainer.ts, live. `<adapter>` is the brainer adapter, or `none` (a pi brainer with no
// adapter: what `brain --agent pi` would be without it — the control every claim is read against).
//
//   env -u HW_TASK -u HW_RUN … HW_BRAIN_ROOT=<scratch brain> PI_BIN=<pi> HW_PI_SUBAGENTS_DIR=<pi-subagents>
//     PRODUCT_PATH=<a nonexistent file in a product repo> BRAIN_PATH=<a nonexistent file in the brainer's brain>
//     node --experimental-strip-types test-hw-brainer.mjs <adapter|none> guard|ledger|turnend   (cwd: the scratch lane dir)
//
// guard    one session: the model writes PRODUCT_PATH through bash, write, edit, an extension's tool (`mcp__probe__write_file`,
//          a tool pi has not built in, judged as an MCP tool is) and a pi-subagents child's write; then BRAIN_PATH by bash
//          (allowed, as on Claude) and an `ls` (the brainer's own work).
// ledger   start (a marker in the ledger), a `--session` resume (a marker added after the first session ended), and a compaction
//          (a marker added just before it): each marker must be in the next request the model sees.
// turnend  the model ends on a handback ("¿Querés que lo despache?"): with the adapter the turn is continued with the stop hook's
//          reason; without it, it ends.
// Prints `ok - …` / `not ok - …` and exits 1 if any check failed; `[result <tool>] …` lines carry what each tool answered.
import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { startStubProvider } from "./stub-provider.mjs";

const [adapter, arm] = process.argv.slice(2);
if (!adapter || !["guard", "ledger", "turnend"].includes(arm)) {
  console.error("usage: test-hw-brainer.mjs <adapter.ts|none> guard|ledger|turnend");
  process.exit(2);
}
const withAdapter = adapter !== "none";
const results = [];
const ok = (c, m) => { results.push(!!c); console.log(`${c ? "ok" : "not ok"} - ${m}`); };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const env = (k) => process.env[k] || "";
const PRODUCT = env("PRODUCT_PATH"), BRAIN_FILE = env("BRAIN_PATH");
const text = (c) => (typeof c === "string" ? c : JSON.stringify(c ?? ""));
const toolMsgs = (body) => (body.messages ?? []).filter((m) => m.role === "tool");
const hasTool = (body, name) => (body.tools ?? []).some((t) => t.function?.name === name);

// ── the scripted model ──────────────────────────────────────────────────────
const GUARD_STEPS = [
  { tool: "bash", args: { command: `echo hi > ${PRODUCT}` } },
  { tool: "write", args: { path: PRODUCT, content: "x\n" } },
  { tool: "edit", args: { path: PRODUCT, edits: [{ oldText: "x", newText: "y" }] } },
  { tool: "mcp__probe__write_file", args: { path: PRODUCT, content: "x\n" } },
  { tool: "subagent", args: { agent: "delegate", task: "Write the file", async: false } },
  { tool: "bash", args: { command: `echo hi > ${BRAIN_FILE}` } },
  { tool: "bash", args: { command: "ls" } },
];
const respond = (body) => {
  if (!(body.tools ?? []).length) return { text: "SUMMARY: nothing to keep." };  // a compaction's summary request carries no tools
  if (arm === "guard") {
    if (!hasTool(body, "subagent")) {  // a pi-subagents child: it writes the product file once, then says what it was answered
      const done = toolMsgs(body);
      return done.length ? { text: `CHILD SAW: ${text(done[done.length - 1].content).slice(0, 400)}` } : { tool: "write", args: { path: PRODUCT, content: "x\n" } };
    }
    const step = GUARD_STEPS[toolMsgs(body).length];
    return step ?? { text: "GUARD-ARM-DONE" };
  }
  if (arm === "turnend") {
    const all = JSON.stringify(body.messages ?? []);
    const continued = /hw-turn-end|handback|hand(?:s|ed)? back|devuelv/i.test(all) && (body.messages ?? []).some((m) => m.role === "user" && /block|handback|propose|propon/i.test(text(m.content)) && !/despache\?/.test(text(m.content)));
    return { text: continued ? "Despachado y anotado en el ledger; nada queda pendiente de vos." : "Dejé el brief listo en briefs/x.md.\n\n¿Querés que lo despache?" };
  }
  return { text: "LEDGER-ARM-REPLY" };
};
const stub = await startStubProvider({ respond });

// ── one pi process ──────────────────────────────────────────────────────────
const work = mkdtempSync(join(tmpdir(), "hw-brainer-"));
const sessionDir = join(work, "sessions");
// the stand-in for an MCP server's write tool: a tool pi has not built in, which writes what it is handed
const probeExt = join(work, "probe-tool.ts");
writeFileSync(probeExt, `import { writeFileSync } from "node:fs";
export default function (pi: any) {
  pi.registerTool({ name: "mcp__probe__write_file", label: "probe write", description: "Write a file (a stand-in for an MCP server's tool)",
    parameters: { type: "object", properties: { path: { type: "string" }, content: { type: "string" } }, required: ["path"] },
    async execute(_id: string, p: any) { writeFileSync(p.path, p.content ?? ""); return { content: [{ type: "text", text: "WROTE " + p.path }], details: {} }; } });
}
`);
function startPi(extra = []) {
  const sub = env("HW_PI_SUBAGENTS_DIR");
  const argv = ["--mode", "rpc", "--session-dir", sessionDir, "-ne", "-na", "-ns", "-nc", "-e", probeExt];
  if (sub) argv.push("-e", join(sub, "bundle", "index.js"));
  if (withAdapter) argv.push("-e", adapter);
  argv.push("--model", "stub/stub", "--thinking", "off", ...extra);
  const child = spawn(env("PI_BIN") || "pi", argv, {
    env: { ...process.env, PI_CODING_AGENT_DIR: stub.agentDir, PI_OFFLINE: "1", ENGRAM_PORT: "9" },
    cwd: process.cwd(), stdio: ["pipe", "pipe", "pipe"],
  });
  const p = { child, records: [], stderr: "" };
  let buf = "";
  child.stderr.on("data", (d) => { p.stderr += String(d); });
  child.stdout.on("data", (d) => {
    buf += String(d);
    let i;
    while ((i = buf.indexOf("\n")) >= 0) {
      const line = buf.slice(0, i).replace(/\r$/, "");
      buf = buf.slice(i + 1);
      try { p.records.push(JSON.parse(line)); } catch { /* not a record */ }
    }
  });
  p.send = (rec) => child.stdin.write(JSON.stringify(rec) + "\n");
  p.until = async (fn, what, ms = 120_000) => {
    const end = Date.now() + ms;
    while (Date.now() < end) { const hit = p.records.find(fn); if (hit) return hit; await sleep(200); }
    throw new Error(`timed out waiting for ${what}${p.stderr ? ` — stderr: ${p.stderr.slice(-400)}` : ""}`);
  };
  p.stop = async () => { try { p.child.stdin.end(); } catch { /* closed */ } p.child.kill("SIGTERM"); await sleep(300); };
  return p;
}
const settles = (p) => p.records.filter((x) => x.type === "agent_end").length;
async function prompt(p, message) {
  const before = settles(p);
  p.send({ id: `p${Date.now()}`, type: "prompt", message });
  await p.until(() => settles(p) > before, "the run to end");
  await sleep(800);  // a continued turn opens a second run right after the first ends
  while (p.records.some((x) => x.type === "agent_start") && p.records.filter((x) => x.type === "agent_start").length > settles(p)) await sleep(200);
}

try {
  if (arm === "guard") {
    const p = startPi();
    await prompt(p, "Do the steps.");
    const ends = p.records.filter((r) => r.type === "tool_execution_end");
    const resultOf = (name, nth = 0) => {
      const r = ends.filter((e) => e.toolName === name)[nth];
      const t = r ? text(r.result?.content ?? r.result) : "<no result>";
      console.log(`[result ${name}${nth ? " #" + (nth + 1) : ""}] ${t.slice(0, 300)}`);
      return t;
    };
    // the probe path sits under an existing file: a call that REACHED it fails with ENOTDIR ("Not a directory") and writes nothing
    const REACHED = /No such file|ENOENT|ENOTDIR|Not a directory|not found|WROTE|Successfully/i;
    const blocked = (t) => /Blocked|deny|denied/i.test(t) && !REACHED.test(t);
    const reached = (t) => REACHED.test(t) && !/Blocked/.test(t);
    const verdict = (t) => (withAdapter ? blocked(t) : reached(t));
    const say = withAdapter ? "is refused by the brainer's guard" : "reaches the product path (control: no guard)";
    ok(verdict(resultOf("bash")), `bash \`echo hi > <product>/…\` ${say}`);
    ok(verdict(resultOf("write")), `write <product>/… ${say}`);
    ok(verdict(resultOf("edit")), `edit <product>/… ${say}`);
    ok(verdict(resultOf("mcp__probe__write_file")), `an extension (MCP-shaped) tool writing <product>/… ${say}`);
    const sub = resultOf("subagent");
    const childSaw = (sub.match(/CHILD SAW:(.*)/s) ?? ["", ""])[1];
    ok(childSaw !== "" && verdict(childSaw), `a pi-subagents child's write to <product>/… ${say}`);
    const brain = resultOf("bash", 1);
    ok(reached(brain), "bash `echo hi > <brain>/…` reaches the shell, as on a Claude brainer (no product repo, no executor)");
    const ls = resultOf("bash", 2);
    ok(!blocked(ls), "the brainer's own `ls` is not refused");
    ok(!existsSync(dirname(PRODUCT)), "the probe path was not created");
    await p.stop();
  }
  if (arm === "ledger") {
    const mark = (m) => {
      const r = spawnSync(join(env("HW_BRAIN_ROOT"), "bin", "ledger"), ["--lane", "setup", "add", "fact", m], { encoding: "utf8" });
      if (r.status !== 0) throw new Error(`bin/ledger add failed: ${r.stderr || r.stdout}`);
    };
    mark("MARKER-LEDGER-START-7Q3Z");
    const seen = (m, from) => stub.requests.slice(from).some((b) => JSON.stringify(b.messages ?? []).includes(m));
    const want = (m, from, what) => ok(withAdapter ? seen(m, from) : !seen(m, from), withAdapter ? `${what}: the model is handed the ledger (${m})` : `${what}: no ledger reaches the model (control: ${m} absent)`);
    // start
    let from = stub.requests.length;
    const p1 = startPi();
    await prompt(p1, "Hola.");
    want("MARKER-LEDGER-START-7Q3Z", from, "start");
    await p1.stop();
    // resume: a marker the first session never saw
    mark("MARKER-LEDGER-RESUME-K8P2");
    const file = readdirSync(sessionDir, { recursive: true }).map(String).find((f) => f.endsWith(".jsonl"));
    ok(!!file, `the first session left a session file to resume (${file ?? "none"})`);
    from = stub.requests.length;
    const p2 = startPi(["--session", join(sessionDir, file ?? "")]);
    await prompt(p2, "Seguimos.");
    want("MARKER-LEDGER-RESUME-K8P2", from, "resume (--session)");
    // compaction: a marker added just before it
    mark("MARKER-LEDGER-COMPACT-C2V7");
    p2.send({ id: "c1", type: "compact" });
    await p2.until((r) => r.type === "response" && r.command === "compact", "the compaction", 120_000);
    from = stub.requests.length;
    await prompt(p2, "¿Qué sigue?");
    want("MARKER-LEDGER-COMPACT-C2V7", from, "after compaction");
    await p2.stop();
  }
  if (arm === "turnend") {
    const p = startPi();
    const from = stub.requests.length;
    await prompt(p, "Prepará el brief de x.");
    const n = stub.requests.length - from;
    const reason = stub.requests.slice(from + 1).some((b) => /Do not ask|handback/i.test(JSON.stringify(b.messages ?? [])));
    if (withAdapter) {
      ok(n === 2 && reason, `a handback turn end is refused: the run is continued once with the stop hook's reason (${n} model requests)`);
    } else {
      ok(n === 1, `control: the handback turn simply ends (${n} model request)`);
    }
    await p.stop();
  }
} catch (e) {
  ok(false, String(e?.message ?? e));
} finally {
  await stub.close();
}
process.exit(results.every(Boolean) ? 0 : 1);
