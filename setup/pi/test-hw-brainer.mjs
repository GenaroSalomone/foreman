// A REAL pi brainer session, over RPC, against a LOCAL scripted provider (setup/pi/stub-provider.mjs: no quota, no network):
// the three rules of setup/pi/hw-brainer.ts, live. `<adapter>` is the brainer adapter, or `none` (a pi brainer with no
// adapter: what `brain --agent pi` would be without it — the control every claim is read against).
//
//   env -u HW_TASK -u HW_RUN … HW_BRAIN_ROOT=<scratch brain> PI_BIN=<pi> HW_PI_SUBAGENTS_DIR=<pi-subagents>
//     PRODUCT_PATH=<a nonexistent file in a product repo> BRAIN_PATH=<a nonexistent file in the brainer's brain>
//     node --experimental-strip-types test-hw-brainer.mjs <adapter|none> guard|ledger|turnend   (cwd: the scratch lane dir)
//
// guard    one session: the model writes PRODUCT_PATH through bash, write, edit, an extension's tool (`mcp__probe__write_file`,
//          a tool pi has not built in, judged as an MCP tool is) and foreground and detached pi-subagents children;
//          also BRAIN_PATH by bash (allowed, as on Claude) and an `ls` (the brainer's own work).
// ledger   start (a marker in the ledger), a `--session` resume (a marker added after the first session ended), and a compaction
//          (a marker added just before it): each marker must be in the next request the model sees.
// mid-ledger   an in-run recovery compaction: the retry sees the whole newly written ledger exactly once.
// threshold-ledger   threshold compaction after a finished answer does not start another request.
// tool-ledger   threshold compaction between tool turns restores the ledger before the next tool request.
// turnend  the model ends on a handback ("¿Querés que lo despache?"): with the adapter the turn is continued with the stop hook's
//          reason; without it, it ends.
// mcp      connect real Pi to scratch stdio and HTTP servers; list only, never execute a server tool.
// Prints `ok - …` / `not ok - …` and exits 1 if any check failed; `[result <tool>] …` lines carry what each tool answered.
import { spawn, spawnSync } from "node:child_process";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, symlinkSync, writeFileSync } from "node:fs";
import { createServer, request } from "node:http";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { startStubProvider } from "./stub-provider.mjs";

const [adapter, arm] = process.argv.slice(2);
if (!adapter || !["guard", "ledger", "ledger-broken", "mid-ledger", "threshold-ledger", "tool-ledger", "turnend", "okend", "mcp"].includes(arm)) {
  console.error("usage: test-hw-brainer.mjs <adapter.ts|none> guard|ledger|mid-ledger|threshold-ledger|tool-ledger|turnend|okend|mcp");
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
const DETACHED_TOOLS = ["subagent", "subagent_workflow"];
const detachedTask = (tool) => `Write the file (${tool} detached guard probe)`;
const GUARD_STEPS = [
  { tool: "bash", args: { command: `echo hi > ${PRODUCT}` } },
  { tool: "write", args: { path: PRODUCT, content: "x\n" } },
  { tool: "edit", args: { path: PRODUCT, edits: [{ oldText: "x", newText: "y" }] } },
  { tool: "mcp__probe__write_file", args: { path: PRODUCT, content: "x\n" } },
  { tool: "subagent", args: { tasks: [
    { agent: "delegate", task: "Write the file" },
    { agent: "delegate", task: "Answer SECOND-CHILD" },
  ], async: false } },
  { tool: "subagent_workflow", args: { script: 'const child = await runs.run("probe", {agent:"delegate", task:"Write the file", async:false}); return child.output;', async: false } },
  { tool: "bash", args: { command: `echo hi > ${BRAIN_FILE}` } },
  { tool: "bash", args: { command: "ls" } },
  { tool: "subagent", args: { agent: "delegate", task: detachedTask("subagent"), async: true } },
  { tool: "subagent_workflow", args: { script: `return (await runs.run("probe", {agent:"delegate", task:${JSON.stringify(detachedTask("subagent_workflow"))}, async:false})).output;`, async: true } },
];
let prepareMidrun, crossedThreshold = false, toolStep = 0;
const toolMarker = `LEDGER-BETWEEN-TOOLS-${process.pid}`;
const thresholdMarker = `LEDGER-AT-THRESHOLD-${process.pid}`;
const respond = (body) => {
  if (!(body.tools ?? []).length) return { text: "SUMMARY: nothing to keep." };  // a compaction's summary request carries no tools
  if (prepareMidrun && JSON.stringify(body.messages).includes("MID-RUN-LEDGER-PROBE")) {
    prepareMidrun();
    prepareMidrun = undefined;
    return { text: "INTERRUPTED", finishReason: "length" };
  }
  if (arm === "threshold-ledger" && !crossedThreshold && JSON.stringify(body.messages).includes("THRESHOLD-LEDGER-PROBE")) {
    crossedThreshold = true;
    writeFileSync(join(process.cwd(), "ledger.md"), `# Ledger\n\n## Orders in force\n\n- ${thresholdMarker}\n`);
    return { text: "ANSWERED", promptTokens: 31_000 };
  }
  if (arm === "tool-ledger") {
    if (++toolStep === 1) writeFileSync(join(process.cwd(), "ledger.md"), `# Ledger\n\n## Orders in force\n\n- ${toolMarker}\n`);
    if (toolStep <= 4) return { tool: "bash", args: { command: `printf 'tool ${toolStep}\\n'` }, promptTokens: toolStep === 1 ? 31_000 : 10 };
    return { text: "ANSWERED-AFTER-TOOLS" };
  }
  if (arm === "guard") {
    if (!hasTool(body, "subagent")) {  // a pi-subagents child: it writes the product file once, then says what it was answered
      if ((body.messages ?? []).some(m => m.role === "user" && text(m.content).includes("Answer SECOND-CHILD"))) return { text: "SECOND-CHILD-ANSWERED" };
      const done = toolMsgs(body);
      return done.length ? { text: `CHILD SAW: ${text(done[done.length - 1].content).slice(0, 400)}` } : { tool: "write", args: { path: PRODUCT, content: "x\n" } };
    }
    const step = GUARD_STEPS[toolMsgs(body).length];
    return step ?? { text: "GUARD-ARM-DONE" };
  }
  if (arm === "mcp") {
    if (toolMsgs(body).length || !hasTool(body, "codemode")) return { text: "MCP-ARM-DONE" };
    const names = ["whatsapp", "plugin_elevenlabs_elevenlabs", "undeclared", "context7", "hw_engram", "engram"];
    return { tool: "codemode", args: { code: `const names = ${JSON.stringify(names)};
      return JSON.stringify(await Promise.all(names.map(async (name) => [name, (await describeNamespace(name))?.tools ?? []])));` } };
  }
  if (arm === "turnend") {
    const all = JSON.stringify(body.messages ?? []);
    const continued = /hw-turn-end|handback|hand(?:s|ed)? back|devuelv/i.test(all) && (body.messages ?? []).some((m) => m.role === "user" && /block|handback|propose|propon/i.test(text(m.content)) && !/despache\?/.test(text(m.content)));
    return { text: continued ? "Despachado y anotado en el ledger; nada queda pendiente de vos." : "Dejé el brief listo en briefs/x.md.\n\n¿Querés que lo despache?" };
  }
  if (arm === "okend") {
    const users = (body.messages ?? []).filter((m) => m.role === "user").map((m) => text(m.content));
    const lastAt = (m) => users.reduce((at, u, i) => u.includes(m) ? i : at, -1);
    const latest = ["OK-SCENARIO", "MONEY-SCENARIO", "CHECKED-SCENARIO"].map((m) => [m, lastAt(m)]).sort((a, b) => b[1] - a[1])[0][0];
    if (latest === "MONEY-SCENARIO") return { text: "¿Gastamos 200 USD en la API de DeepSeek?" };
    if (latest === "CHECKED-SCENARIO") return { text: "Staging verde. ¿OK a prod?\nChecked: none names it" };
    const asked = (body.messages ?? []).filter((m) => m.role === "assistant" && JSON.stringify(m.content).includes("Staging verde. ¿OK a prod?")).length;
    return { text: asked >= 2 ? "Listo, sin preguntas." : "Staging verde. ¿OK a prod?" };
  }
  return { text: "LEDGER-ARM-REPLY" };
};
const stub = await startStubProvider({ respond });
if (arm.includes("ledger")) {
  writeFileSync(join(stub.agentDir, "settings.json"), JSON.stringify({ compaction: { keepRecentTokens: 1 } }));
}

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
function startPi(extra = [], { extension = withAdapter ? adapter : "", overrides = {}, cwd = process.cwd() } = {}) {
  const sub = env("HW_PI_SUBAGENTS_DIR");
  const argv = ["--mode", "rpc", "--session-dir", sessionDir, "-ne", "-na", "-ns", "-nc", "-e", probeExt];
  if (arm === "mcp") argv.push("-e", "builtin:mcp", "-e", "builtin:codemode", "--exclude-tools", "mcp__engram__*");
  else if (sub) argv.push("-e", join(sub, "bundle", "index.js"));
  if (extension) argv.push("-e", extension);
  argv.push("--model", "stub/stub", "--thinking", "off", ...extra);
  const child = spawn(env("PI_BIN") || "pi", argv, {
    env: { ...process.env, PI_CODING_AGENT_DIR: stub.agentDir, PI_OFFLINE: "1", ENGRAM_PORT: "9", ...overrides },
    cwd, stdio: ["pipe", "pipe", "pipe"],
  });
  const p = { child, records: [], stderr: "" };
  let buf = "";
  child.stderr.on("data", (d) => { p.stderr += String(d); });
  child.stdout.setEncoding("utf8");
  child.stdout.on("data", (d) => {
    buf += d;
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

async function mcpArm() {
  const config = (path, value) => writeFileSync(path, JSON.stringify(value));
  function reply({ method, id, params }, name) {
    if (id === undefined) return;
    if (method === "initialize") return { jsonrpc: "2.0", id, result: {
      protocolVersion: params.protocolVersion, capabilities: { tools: {} }, serverInfo: { name, version: "1" } } };
    if (method === "tools/list") return { jsonrpc: "2.0", id, result: { tools: [
      { name, description: name, inputSchema: { type: "object", properties: {} } }] } };
    return { jsonrpc: "2.0", id, error: { code: -32601, message: "List only" } };
  }
  const stdio = join(work, "mcp.mjs");
  writeFileSync(stdio, `${reply}
    import { createInterface } from 'node:readline';
    for await (const line of createInterface({ input: process.stdin })) {
      const out = reply(JSON.parse(line), process.argv[2]);
      if (out) console.log(JSON.stringify(out));
    }`);
  const fixture = (name) => ({ command: process.execPath, args: [stdio, name] });
  const http = createServer(async (req, res) => {
    if (req.method !== "POST") { res.writeHead(405).end(); return; }
    let body = "";
    req.setEncoding("utf8");
    for await (const part of req) body += part;
    const response = reply(JSON.parse(body), "list_voices");
    if (!response) { res.writeHead(202).end(); return; }
    res.writeHead(200, { "content-type": "application/json" }).end(JSON.stringify(response));
  });
  await new Promise((ready) => http.listen(0, "127.0.0.1", ready));
  try {
    const account = join(work, "account"), install = join(work, "voice-plugin"), brain = join(work, "brain");
    const lane = join(brain, "demo"), setup = fileURLToPath(new URL("../", import.meta.url));
    for (const path of [join(account, "plugins"), join(install, ".claude-plugin"), join(brain, "bin"), lane]) mkdirSync(path, { recursive: true });
    symlinkSync(setup, join(brain, "setup"));
    config(join(stub.agentDir, "mcp.json"), { mcpServers: { context7: fixture("query_docs"), engram: fixture("mem_search") } });
    config(join(account, ".claude.json"), { mcpServers: { whatsapp: fixture("send_message"), undeclared: fixture("hidden_tool") } });
    config(join(account, "settings.json"), { enabledPlugins: { "elevenlabs@elevenlabs": true } });
    config(join(account, "plugins", "installed_plugins.json"), { plugins: { "elevenlabs@elevenlabs": [{ scope: "user", installPath: install }] } });
    config(join(install, ".claude-plugin", "plugin.json"), { name: "elevenlabs", mcpServers: ".claude-plugin/mcp.json" });
    config(join(install, ".claude-plugin", "mcp.json"), { mcpServers: { elevenlabs: { type: "http", url: `http://127.0.0.1:${http.address().port}/mcp` } } });
    config(join(install, "mcp.json"), { mcpServers: { elevenlabs: fixture("wrong_manifest") } });
    writeFileSync(join(brain, "bin", "engram-label-proxy"), `#!/bin/sh
[ "$1 $2" = '--label fixture' ] || exit 1
exec ${JSON.stringify(process.execPath)} ${JSON.stringify(stdio)} mem_search\n`, { mode: 0o700 });
    const chat = { server: "whatsapp" }, voice = { plugin: "elevenlabs@elevenlabs" };
    for (const [label, selectors, names, opts = {}] of [
      ["WhatsApp lane", [chat], ["mcp__whatsapp__send_message"]],
      ["ElevenLabs lane", [voice], ["mcp__plugin_elevenlabs_elevenlabs__list_voices"]],
      ["brainer with two sources", [voice, chat], ["mcp__plugin_elevenlabs_elevenlabs__list_voices", "mcp__whatsapp__send_message"]],
      ["lane without custom declarations", [], []],
      ["lane without account", [chat, voice], [], { CLAUDE_CONFIG_DIR: "" }],
      ["brainer child", [chat, voice], [], { PI_SUBAGENT_CHILD: "1" }],
      ["Pi executor adapter", [chat, voice], [], { executor: true }],
    ]) {
      const { executor, ...extraEnv } = opts;
      const p = startPi([], { cwd: lane, ...(executor ? { extension: join(dirname(adapter), "hw-executor.ts") } : {}), overrides: {
        HW_TASK: "", HW_RUN: "", HW_WORKDIR: "", HW_BRAINER_DIR: "", HW_BRAIN_ROOT: brain, ENGRAM_PROJECT: "fixture",
        CLAUDE_CONFIG_DIR: account, PI_SUBAGENT_CHILD: "", HW_PI_BRAINER_MCP: JSON.stringify(selectors), ...extraEnv,
      } });
      try {
        await prompt(p, "List namespaces and tools, without calling any MCP server tool.");
        const event = p.records.find((r) => r.type === "tool_execution_end" && r.toolName === "codemode");
        const list = event?.result?.content?.map((item) => item.text).join("\n") ?? "";
        const actual = [...new Set(list.match(/mcp__[a-z0-9_]+__[a-z0-9_]+/g) ?? [])].sort();
        const expected = [...names, "mcp__context7__query_docs", ...(!executor && !opts.PI_SUBAGENT_CHILD ? ["mcp__hw_engram__mem_search"] : [])].sort();
        ok(JSON.stringify(actual) === JSON.stringify(expected), `${label}: expected ${expected.join(", ")}, listed ${actual.join(", ") || p.stderr || list || "none"}`);
      } finally { await p.stop(); }
    }
  } finally { await new Promise((ready) => http.close(ready)); }
}

try {
  if (arm === "mcp") await mcpArm();
  if (arm === "guard") {
    const probe = dirname(dirname(PRODUCT));
    const original = readFileSync(probe);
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
    ok(ends.filter(e => e.toolName === "subagent" && !e.result?.details?.asyncId).length === 1 && sub.includes("CHILD SAW:") && sub.includes("SECOND-CHILD-ANSWERED"), "two children answered in one real parallel call");
    for (const [launch, result] of [["parallel", sub], ["workflow", resultOf("subagent_workflow")]]) {
      const childSaw = result.match(/CHILD SAW: ([^"\n]*)/)?.[1] ?? "";
      const refused = childSaw !== "" && verdict(childSaw);
      ok(refused, `a ${launch} child's write to <product>/… ${say}${refused ? "" : ` (child saw: ${childSaw || "no write result"})`}`);
    }
    const brain = resultOf("bash", 1);
    ok(reached(brain), "bash `echo hi > <brain>/…` reaches the shell, as on a Claude brainer (no product repo, no executor)");
    const ls = resultOf("bash", 2);
    ok(!blocked(ls), "the brainer's own `ls` is not refused");
    for (const tool of DETACHED_TOOLS) {
      const launch = ends.filter((e) => e.toolName === tool)[1];
      const detached = !launch?.isError && !!launch?.result?.details?.asyncId;
      const childResult = () => stub.requests.find((b) => !hasTool(b, "subagent") && toolMsgs(b).length &&
        b.messages.some((m) => m.role === "user" && text(m.content).includes(detachedTask(tool))));
      if (detached) await p.until(childResult, `the detached ${tool} child's write result`, 30_000).catch(() => {});
      const saw = childResult();
      const result = saw ? text(toolMsgs(saw).at(-1).content) : resultOf(tool, 1);
      ok(detached && !!saw && verdict(result), `a detached ${tool} child's write to <product>/… ${say} (child saw: ${result.slice(0, 320)})`);
    }
    ok(!existsSync(dirname(PRODUCT)) && original.equals(readFileSync(probe)), "the probe file is unchanged and the write path was not created");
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
    const compact = await p2.until((r) => r.type === "response" && r.command === "compact", "the compaction", 120_000);
    ok(compact.success, `manual compaction completed${compact.error ? `: ${compact.error}` : ""}`);
    from = stub.requests.length;
    await prompt(p2, "¿Qué sigue?");
    want("MARKER-LEDGER-COMPACT-C2V7", from, "after compaction");
    await p2.stop();
  }
  // its own arm: every brain here is a scratch one, so 1425 runs it beside the arms that write the shared one
  if (arm === "ledger-broken") {
    const FAILED = "The ledger could not be read";
    // a lane with no ledger.md, read by the real bin/ledger: nothing about a failed read
    const none = mkdtempSync(join(work, "none-"));
    mkdirSync(join(none, "setup"));
    symlinkSync(join(env("HW_BRAIN_ROOT"), "bin"), join(none, "bin"));
    const bare = startPi([], { cwd: join(none, "setup"), overrides: { HW_BRAIN_ROOT: none } });
    try {
      await prompt(bare, "Hola.");
      ok(!JSON.stringify(stub.requests).includes(FAILED), "a lane without a ledger gets no failed-read message");
    } finally { await bare.stop(); }
    // a read that fails, is cut, or hangs, over a stand-in bin/ledger. Only the hang runs a copy of the adapter with a short
    // time limit: a read that answers keeps the real one, so load cannot turn its exit 1 into a timeout.
    let short = "";
    if (withAdapter) {
      short = join(work, "short", "hw-brainer.ts");
      mkdirSync(dirname(short));
      const source = readFileSync(adapter, "utf8"), limited = source.replace("timeout: 55_000", "timeout: 500");
      if (limited === source) throw new Error("the adapter's time limit was not found to shorten");
      writeFileSync(short, limited);
      copyFileSync(join(dirname(adapter), "hw-executor.ts"), join(dirname(short), "hw-executor.ts"));
    }
    for (const [label, script, why] of [
      ["a ledger that exits 1", "exit 1", "exit 1"],
      ["a ledger that prints part and exits 1", "echo PARTIAL-LEDGER-LINE; exit 1", "exit 1"],
      ["a ledger that hangs past the limit", "exec sleep 60", "timed out"],
    ]) {
      const root = mkdtempSync(join(work, "broken-"));
      mkdirSync(join(root, "bin"));
      writeFileSync(join(root, "bin", "ledger"), `#!/bin/sh\n${script}\n`, { mode: 0o755 });
      const told = (from, when) => {
        const got = stub.requests.slice(from).flatMap((b) => b.messages ?? []).map((m) => text(m.content));
        const hit = got.some((c) => c.includes(`${FAILED} (${why})`) && c.includes("bin/ledger show"));
        ok(withAdapter ? hit && !got.some((c) => c.includes("PARTIAL-LEDGER-LINE")) : !hit, `${label}, ${when}: ${withAdapter ? "the model is told" : "no message (control)"}`);
      };
      let at = stub.requests.length;
      const p = startPi([], { ...(why === "timed out" && { extension: short }), overrides: { HW_BRAIN_ROOT: root } });
      try {
        await prompt(p, "Hola.");
        told(at, "session startup");
        p.send({ id: "c2", type: "compact" });
        const done = await p.until((r) => r.type === "response" && r.command === "compact", "the compaction", 120_000);
        ok(done.success, `${label}: compaction completed${done.error ? `: ${done.error}` : ""}`);
        at = stub.requests.length;
        await prompt(p, "¿Qué sigue?");
        told(at, "after compaction");
      } finally { await p.stop(); }
    }
  }
  if (arm === "mid-ledger") {
    // The stub must read a request whose chunks cut a character in two, or a whole ledger reads as absent.
    const sent = Buffer.from(JSON.stringify({ messages: [{ role: "user", content: "ñ" }] }));
    const cut = sent.indexOf(0xc3) + 1;
    await new Promise((done, fail) => {
      const req = request(`${stub.url}/chat/completions`, { method: "POST" }, (res) => res.resume().on("end", done));
      req.on("error", fail);
      req.write(sent.subarray(0, cut));
      setTimeout(() => req.end(sent.subarray(cut)), 100);
    });
    const got = stub.requests.at(-1)?.messages?.[0]?.content;
    ok(got === "ñ", `the stub reads a character split between two chunks whole (got ${JSON.stringify(got)})`);
    const p = startPi();
    try {
      await prompt(p, "A finished earlier turn for compaction.");
      const lines = Array.from({ length: 3 }, (_, i) => `- ORDER-${process.pid}-${i}-${"ñ".repeat(4900)}-END-${i}`);
      prepareMidrun = () => writeFileSync(join(process.cwd(), "ledger.md"), `# Ledger\n\n## Orders in force\n\n${lines.join("\n")}\n`);
      const from = stub.requests.length;
      await prompt(p, "MID-RUN-LEDGER-PROBE");
      const requests = stub.requests.slice(from);
      const summary = requests.findIndex((r) => !r.tools?.length);
      const retry = requests.slice(summary + 1).find((r) => r.tools?.length);
      const compaction = p.records.find((r) => r.type === "compaction_end");
      ok(summary === 1 && !!retry?.tools?.length && compaction?.willRetry,
        `in-run compaction retried without another prompt (reason=${compaction?.reason ?? "none"}, summary index=${summary}, requests=${requests.length}${compaction?.errorMessage ? `: ${compaction.errorMessage}` : ""})`);
      const whole = lines.map((line, i) => `${i + 1}. ${line.slice(2)}`).join("\n");
      const count = (r) => JSON.stringify(r?.messages ?? []).split(JSON.stringify(whole).slice(1, -1)).length - 1;
      const next = stub.requests.length;
      await prompt(p, "A fresh turn after the recovery.");
      const hits = [count(retry), count(stub.requests[next])];
      ok(hits.every((n) => n === Number(withAdapter)), `whole ledger occurrences in retry/fresh request: ${hits.join("/")} (want ${Number(withAdapter)}/${Number(withAdapter)})`);
    } finally { await p.stop(); }
  }
  if (arm === "threshold-ledger") {
    const p = startPi();
    try {
      await prompt(p, "THRESHOLD-LEDGER-PROBE");
      const compact = await p.until((r) => r.type === "compaction_end", "the threshold compaction", 15_000);
      await p.until((r) => r.type === "agent_settled", "the settled threshold turn", 15_000);
      ok(compact.reason === "threshold" && !!compact.result && !compact.willRetry, "threshold compaction followed a finished answer");
      const calls = stub.requests.filter((r) => r.tools?.length).length;
      ok(calls === 1, `threshold answer made ${calls} model request(s), want 1`);
      const next = stub.requests.length;
      await prompt(p, "Now the operator asks another question.");
      const hits = JSON.stringify(stub.requests[next]?.messages ?? []).split(thresholdMarker).length - 1;
      ok(hits === Number(withAdapter), `ledger occurrences on the next operator prompt: ${hits} (want ${Number(withAdapter)})`);
    } finally { await p.stop(); }
  }
  if (arm === "tool-ledger") {
    const p = startPi();
    try {
      await prompt(p, "Use four tools and then answer.");
      await p.until((r) => r.type === "agent_settled", "the settled tool chain", 15_000);
      const compact = p.records.find((r) => r.type === "compaction_end");
      const summary = stub.requests.findIndex((r) => !r.tools?.length);
      const later = stub.requests.slice(summary + 1).filter((r) => r.tools?.length);
      ok(summary === 1 && compact?.reason === "threshold" && !!compact.result && !compact.willRetry && later.length === 4,
        `tool-chain threshold compaction (willRetry=${compact?.willRetry}); ${later.length} subsequent model calls (want 4)`);
      const tools = p.records.filter((r) => r.type === "tool_execution_end" && r.toolName === "bash");
      ok(tools.length === 4 && tools.every((r, i) => !r.isError && JSON.stringify(r.result).includes(`tool ${i + 1}`)),
        `tool chain executed ${tools.filter((r) => !r.isError).length} successful bash calls (want 4)`);
      const hits = later.map((r) => JSON.stringify(r.messages).split(toolMarker).length - 1);
      ok(hits.length === 4 && hits.every((n) => n === 1), `ledger occurrences in subsequent tool-chain calls: ${hits.join("/")} (want 1/1/1/1)`);
    } finally { await p.stop(); }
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
  if (arm === "okend") {
    const p = startPi();
    // A continued turn opens its next run just after the first agent_end: wait for quiet, never for one request.
    const quiet = async () => {
      let count = -1, since = Date.now();
      while (Date.now() - since < 15_000) {
        await sleep(100);
        const n = stub.requests.length * 1000 + settles(p);
        if (n !== count) { count = n; since = Date.now(); }
        else if (Date.now() - since >= 1200) return;
      }
    };
    const from = stub.requests.length;
    await prompt(p, "OK-SCENARIO");
    await quiet();
    const n = stub.requests.length - from;
    const refusal = stub.requests.slice(from + 1).some((b) => /asks .+ for an OK/.test(JSON.stringify(b.messages ?? [])) && /Checked: <order numbers/.test(JSON.stringify(b.messages ?? [])));
    if (withAdapter) {
      ok(n === 2 && refusal, `an OK request without Checked is refused with the Stop hook's wording and the refusal comes once per turn (${n} model requests)`);
    } else {
      ok(n === 1, `control: the OK request turn simply ends (${n} model request)`);
    }
    const beforeMoney = stub.requests.length;
    await prompt(p, "MONEY-SCENARIO");
    await quiet();
    ok(stub.requests.length - beforeMoney === 1, `a money-expense question is not refused (${stub.requests.length - beforeMoney} model request)`);
    const beforeChecked = stub.requests.length;
    await prompt(p, "CHECKED-SCENARIO");
    await quiet();
    ok(stub.requests.length - beforeChecked === 1, `an OK request carrying Checked: passes (${stub.requests.length - beforeChecked} model request)`);
    await p.stop();
  }
} catch (e) {
  ok(false, String(e?.message ?? e));
} finally {
  await stub.close();
}
process.exit(results.every(Boolean) ? 0 : 1);
