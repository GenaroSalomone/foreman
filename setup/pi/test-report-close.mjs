// A report from a pi EXECUTOR to a pi BRAINER, end to end and offline: two real pi sessions (the installed SDK, a scripted model),
// each with its real adapter, the real done-invoker, channel-send, hw ruling, hw outbox flush and hw done. Only `hc` is a stub: it names the
// two terminals' pids, types what it is sent into the right session and records a kill. Driven by setup/tests/1511.
//
//   node test-report-close.mjs <scenario>            the executor's process, which starts the brainer's
//   env: PI_TEST_CLI, RC_ADAPTERS (a setup/pi), RC_ROOT (bin/ + work/), and what the subject exports
import assert from "node:assert/strict";
import { execFile, spawn, spawnSync } from "node:child_process";
import { once } from "node:events";
import { appendFileSync, chmodSync, existsSync, mkdirSync, readFileSync, readdirSync, realpathSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createConnection, createServer } from "node:net";
import { randomBytes } from "node:crypto";
import { fileURLToPath, pathToFileURL } from "node:url";

const [scenario, role = "executor"] = process.argv.slice(2), driver = process.ppid;
const root = process.env.RC_ROOT, at = (name) => join(root, name);
const read = (f) => { try { return readFileSync(f, "utf8"); } catch { return ""; } };
const pause = (ms) => new Promise((r) => setTimeout(r, ms));
const until = async (what, fn, ms = 90_000) => {
  for (const end = Date.now() + ms; Date.now() < end; await pause(50)) { const v = await fn(); if (v) return v; }
  assert.fail(`timed out: ${what}`);
};

const cli = pathToFileURL(realpathSync(process.env.PI_TEST_CLI));
const sdk = new URL(cli.pathname.endsWith("/bundle/cli.js") ? "../index.js" : "./index.js", cli);
const { createAgentSession, DefaultResourceLoader, ModelRuntime, SessionManager, SettingsManager } = await import(sdk.href);
const { createAssistantMessageEventStream } = await import(new URL("../node_modules/@earendil-works/pi-ai/dist/index.js", sdk));
globalThis.fetch = async () => assert.fail("offline fixture must never access the network");
// Nothing this case launched outlives it, a cut one too. Background shells and stall-watch run detached, so they are found by the
// case's own directory, in their command line or environment. The driver's ancestors name it as well and are left alone.
const sweep = () => {
  const rows = spawnSync("ps", ["-axEwwo", "pid=,ppid=,command="], { encoding: "utf8", maxBuffer: 1 << 26 }).stdout.split("\n")
    .map((l) => /^\s*(\d+)\s+(\d+)\s(.*)$/.exec(l)).filter(Boolean);
  const parent = new Map(rows.map(([, pid, ppid]) => [+pid, +ppid])), keep = new Set();
  for (let pid = process.pid; pid > 1; pid = parent.get(pid)) keep.add(pid);
  for (const [, pid, , command] of rows) {
    if (command.includes(`${root}/`) && !keep.has(+pid)) try { process.kill(+pid, "SIGKILL"); } catch { /* already gone */ }
  }
};
if (root && role === "executor") {
  process.on("exit", sweep);
  for (const signal of ["SIGTERM", "SIGINT", "SIGHUP"]) process.once(signal, () => process.exit(143));
}
const agentDir = at(`agent-${role}`);
process.env.PI_CODING_AGENT_DIR = agentDir;

const stall = (name) => { rmSync(at(name)); writeFileSync(at("stalled"), ""); for (const end = Date.now() + 60_000; Date.now() < end && !read(at("done.rc"));); };
// one scripted pi; `next` answers a model request with {text} | {bash} | {hold: file} (no answer until that file exists)
async function openPi({ adapter, cwd, file, next, term }) {
  const runtime = await ModelRuntime.create({ authPath: at("fake-auth.json"), modelsPath: null, refreshOnCreate: false });
  let n = 0;
  runtime.registerProvider("openai", { api: "openai-completions", baseUrl: "http://offline.invalid", apiKey: "fixture-only",
    models: [{ id: "offline", name: "Offline", input: ["text"], contextWindow: 65536, maxTokens: 2048, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 } }],
    streamSimple(model) {
      const step = next() ?? { text: "ok" };
      if (step.started) writeFileSync(step.started, "");
      const command = step.background ?? step.bash;
      const message = { role: "assistant", timestamp: Date.now(), api: model.api, provider: model.provider, model: model.id,
        content: command ? [{ type: "toolCall", id: `call-${++n}`, name: step.background ? "bash_background" : "bash", arguments: { command } }] : [{ type: "text", text: step.text ?? "ok" }],
        usage: { input: 1, output: 1, cacheRead: 0, cacheWrite: 0, totalTokens: 2, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
        stopReason: command ? "toolUse" : "stop" };
      const stream = createAssistantMessageEventStream();
      (step.hold ? until("the held turn", () => existsSync(step.hold), 60_000) : Promise.resolve()).then(() => stream.push({ type: "done", reason: message.stopReason, message }));
      return stream;
    } });
  const { default: ext } = await import(pathToFileURL(join(process.env.RC_ADAPTERS, adapter)).href);
  const state = (s) => writeFileSync(at(`${term}.state`), s);
  let lateReport;
  const slow = (pi) => new Proxy(pi, { get: (o, k) => {
    if (k === "on" && term === "t2" && scenario === "executorReceiptDuringSettle") return (event, handler) => {
      if (event !== "agent_settled") return o.on(event, handler);
      return o.on(event, async (...args) => {
        if (existsSync(at("pause-settle"))) {
          rmSync(at("pause-settle"));
          writeFileSync(at("settle-started"), "");
          await until("release settlement", () => existsSync(at("settle-release")));
        }
        return handler(...args);
      });
    };
    if (k === "sendMessage" && term === "t2") return (message, opts) => {
      if (message.customType === "hw-bg-exit" && existsSync(at("drop-bg-wake"))) return;
      if (message.customType === "hw-delivery") {
        if (scenario === "executorReceiptDuringSettle") writeFileSync(at("offer-reached-sdk"), "");
        if (existsSync(at("drop-report"))) return;
        if (existsSync(at("delay-report"))) { lateReport = () => o.sendMessage(message, opts); return; }
      }
      return o.sendMessage(message, opts);
    };
    if (k === "appendEntry") return (...a) => { // an adapter that has the report and cannot answer yet
      if (existsSync(at("stall-receipt"))) stall("stall-receipt");
      return o.appendEntry(...a);
    };
    return o[k];
  } });
  const loader = new DefaultResourceLoader({ cwd, agentDir, noExtensions: true, noSkills: true, extensionFactories: [(pi) => ext(slow(pi)), (pi) => { // what herdr's own extension reports
    let settled = 1;
    pi.on("agent_start", () => state("working"));
    pi.on("agent_settled", (_e, ctx) => {
      if (term === "t1") writeFileSync(at("t1.turn"), String(++settled));
      if (ctx.isIdle()) state("idle");
    });
  }] });
  await loader.reload();
  const { session } = await createAgentSession({ cwd, agentDir, modelRuntime: runtime, model: runtime.getModel("openai", "offline"), resourceLoader: loader,
    sessionManager: file ? SessionManager.open(file) : SessionManager.create(cwd, at(`sessions-${role}`)),
    settingsManager: SettingsManager.inMemory({ compaction: { enabled: false }, retry: { enabled: false } }) });
  state("idle");
  let draft = "";
  await session.bindExtensions({ mode: "tui", uiContext: { notify() {}, setStatus() {}, getEditorText: () => draft, getToolsExpanded: () => false, setToolsExpanded() {} } });
  // the terminal: what `hc send` types arrives as a person's prompt, steered into a running turn
  let seen = 0;
  setInterval(() => {
    if (lateReport && !existsSync(at("delay-report"))) { const release = lateReport; lateReport = undefined; release(); }
    const lines = read(at(`${term}.typed`)).split("\n").filter(Boolean);
    for (; seen < lines.length; seen++) {
      if (existsSync(at(term === "t1" ? "hold-typed" : "hold-executor-typed"))) break;
      void session.prompt(JSON.parse(lines[seen]), { streamingBehavior: "steer" });
    }
  }, 50).unref();
  return { session, draft: (t) => { draft = t; } };
}

if (scenario === "brainerDirectorySwept") {
  const { registerDeliveries } = await import(pathToFileURL(join(process.env.RC_ADAPTERS, "hw-brainer.ts")).href);
  const handlers = new Map();
  const dir = at("delivery"), sock = join(dir, `${process.pid}.sock`);
  const sessionManager = { getSessionFile: () => at("session.jsonl"), getEntries: () => [] };
  registerDeliveries({ on: (name, fn) => handlers.set(name, fn) }, () => true, dir, 25);
  const hello = () => new Promise(resolve => {
    const socket = createConnection(sock);
    socket.once("error", () => resolve(false));
    socket.once("data", d => { socket.destroy(); resolve(JSON.parse(d).session === at("session.jsonl")); });
  });
  try {
    handlers.get("session_start")(null, { sessionManager });
    await until("initial brainer socket replies", hello, 5000);
    rmSync(sock);
    await until("brainer replaces one swept socket", hello, 5000);
    rmSync(dir, { recursive: true });
    await until("brainer recreates swept delivery directory and replies", hello, 5000);
    assert.equal(statSync(dir).mode & 0o777, 0o700);
    rmSync(dir, { recursive: true });
    mkdirSync(dir, { mode: 0o755 });
    chmodSync(dir, 0o755);
    await pause(150);
    assert(!existsSync(sock), "refresh bound inside a non-private directory");
    rmSync(dir, { recursive: true });
    await until("brainer recovers after the non-private directory is removed", hello, 5000);
    assert.equal(statSync(dir).mode & 0o777, 0o700);
    console.log(`ok - ${scenario}`);
  } finally { handlers.get("session_shutdown")(null, { sessionManager }); }
  process.exit(0);
}

if (role === "brainer") {
  setInterval(() => { if (process.ppid === 1) process.exit(1); }, 1000).unref(); // the case was cut: do not outlive it (46 MB each)
  writeFileSync(at("t1.pid"), String(process.pid));
  const { session } = await openPi({ adapter: "hw-brainer.ts", cwd: at("brain/setup"), file: process.env.RC_SESSION, term: "t1",
    next: () => existsSync(at("brainer-busy")) ? { hold: at("brainer-go") } : { text: "ok" } });
  writeFileSync(at("t1.session"), session.sessionManager.getSessionFile());
  if (!process.env.RC_SESSION) void session.prompt("a person opens the conversation");
  setInterval(() => {
    if (process.ppid !== driver) process.exit(); // the driver died without killing it: nobody else would
    // an adapter that cannot answer: its event loop is taken
    if (existsSync(at("brainer-stall"))) stall("brainer-stall");
  }, 20);
  await new Promise(() => {});
}

const { HW_TASK: task, HW_RUN: run, HW_WORKDIR: wd } = process.env;
if (scenario === "ownedPID" && role === "executor") {
  // Observe the real offline Pi PID from outside it: an in-process assertion
  // can only see hc's kill marker, not survive the signal it claims to send.
  const child = spawn(process.execPath, [...process.execArgv, fileURLToPath(import.meta.url), scenario, "observed"],
    { stdio: ["ignore", "inherit", "inherit"] });
  try {
    const [code, signal] = await once(child, "exit");
    assert.equal(signal, "SIGTERM", `executor ${child.pid} exited ${code} without the guarded kill`);
    assert.equal(read(at("t2.pid")), String(child.pid));
    assert.throws(() => process.kill(child.pid, 0), { code: "ESRCH" });
    const rd = join(wd, ".hw", run);
    await until("the closer records its disposition", () => existsSync(join(rd, "closed-ok")));
    assert.equal(read(join(rd, "transcript.log")).split("\n").filter(l => l.includes("  REPORT  envelope=")).length, 1);
    console.log(`observed guarded close: Pi pid=${child.pid} signal=${signal} present=false audits=1`);
    console.log(`ok - ${scenario}`);
  } finally {
    const pid = Number(read(at("t1.pid")));
    if (pid > 1) try { process.kill(pid, "SIGTERM"); } catch (e) { if (e.code !== "ESRCH") throw e; }
  }
  process.exit(0);
}

// ── the executor ────────────────────────────────────────────────────────────
const rd = join(wd, ".hw", run), bin = at("bin"), killed = () => existsSync(at("t2.killed"));
const owned = scenario.startsWith("owned");
const ownedDir = join(rd, "outbox-owned");
const owner = owned ? { version: 1, run: rd, core: realpathSync(process.env.HW_CORE), invoker: realpathSync(process.env.HW_INVOKERS),
  socket: at("r.sock"), terminal: "t2", initial: randomBytes(16).toString("hex") } : undefined;
if (owned) {
  for (const f of ["done", "outbox", "outbox-owned", "lifecycle-owner.json"]) assert(!existsSync(join(rd, f)), "fixture must provision a fresh run");
  assert(!existsSync(at("t2.pid")), "fixture must not reuse a running Pi");
  writeFileSync(join(rd, "lifecycle-owner.json"), JSON.stringify(owner), { mode: 0o600, flag: "wx" });
}
writeFileSync(at("t2.pid"), String(process.pid));
let brainer;
const startBrainer = (session = "", addressable = true) => {
  rmSync(at("t1.session"), { force: true });
  const env = { ...process.env, HC_TERMINAL_ID: "t1", RC_SESSION: session, HW_BRAINER_DIR: at("brain/setup") };
  for (const k of ["HW_TASK", "HW_RUN", "HW_WORKDIR", "HW_INVOKER_PANE", "HW_PI_REPORT_TURN"]) delete env[k];
  if (!addressable || scenario === "noAdapter" || scenario === "identityLookupFails") delete env.HC_TERMINAL_ID; // a pi nobody can address opens no socket, as one from before this
  brainer = spawn(process.execPath, [...process.execArgv, fileURLToPath(import.meta.url), scenario, "brainer"], { env, stdio: ["ignore", "inherit", "inherit"] });
  return until("the brainer", () => existsSync(at("t1.session")) && read(at("t1.state")) === "idle" && read(read(at("t1.session"))).includes("a person opens"));
};
const entries = () => read(read(at("t1.session"))).split("\n").filter(Boolean).map((l) => JSON.parse(l));
// how many times the brainer was SHOWN the report: a message of either kind
const copies = () => entries().filter((e) => (e.type === "message" && e.message.role === "user" || e.type === "custom_message") && JSON.stringify(e).includes(`Envelope: ${run}:`)).length;
const startBrainerCli = (args, started = () => {}, overrides = {}) => new Promise((done) => {
  const env = { ...process.env, HC_TERMINAL_ID: "t1", ...overrides };
  for (const k of ["HW_TASK", "HW_RUN", "HW_WORKDIR", "HW_PI_REPORT_TURN"]) delete env[k];
  const child = execFile(join(bin, "hw"), args, { env, timeout: 60_000 }, (e, out, err) => done({ rc: e ? e.code ?? e.signal : 0, out: out + err }));
  started(child);
});
const brainerCli = (...args) => startBrainerCli(args);
const script = [];
const tell = async (text, ...steps) => { script.push(...steps); await pi.session.prompt(text); await pi.session.agent.waitForIdle?.(); await until("the executor idle", () => pi.session.isIdle); };
const report = (flags = "") => ({ bash: `${join(bin, "done-invoker")} ${flags} 'what was built' > ${at("done.out")} 2>&1; echo $? > ${at("done.rc")}` });
const rc = () => read(at("done.rc")).trim();
const closedByItself = () => until("its own done-invoker's close", () => existsSync(join(rd, "close-rc"))).then(() => read(join(rd, "close-rc")).trim());
const explain = () => `\n--- done-invoker rc=${rc()}\n${read(at("done.out"))}\n--- close.log\n${read(join(rd, "close.log"))}\n--- flush\n${read(join(rd, "outbox-flush.log"))}`;
const pending = (ext = "msg") => join(rd, "outbox", `${run}_done.${ext}`);
const flush = () => brainerCli("outbox", "flush", "setup", "--to", "t1");
const retired = (what, success) => until(what, async () => {
  if (existsSync(pending())) await flush();
  return !existsSync(pending()) && success();
});
const replaceCommand = (name, script) => {
  const path = join(bin, name), moved = `${path}.real`;
  renameSync(path, moved);
  writeFileSync(path, `#!/bin/sh\n${script(moved)}\n`, { mode: 0o755 });
  return () => renameSync(moved, path);
};
// SIGKILL is not instant: a wrapper that returns straight after `kill` can let its parent reap it and carry on before the
// signal takes effect. It returns only once the parent is gone, so the parent never sees the command finish.
const killParent = 'kill -9 "$PPID"; while kill -0 "$PPID" 2>/dev/null; do sleep .05; done';
const loseSender = async () => {
  const restore = replaceCommand("channel-send", (real) => `"${real}" "$@"; ${killParent}`);
  try { await tell("the brief", report(), { text: "reported" }, { text: "x" }, { text: "x" }); }
  finally { restore(); }
  assert(!existsSync(join(rd, "done")), "the fixture must lose the marker" + explain());
  await until("one real receiver receipt", () => copies() === 1);
};

if (!["backgroundWake", "stallLivePi", "executorReceipt", "executorReceiptLate", "executorReceiptLateReplaced", "executorReceiptMiss", "executorReceiptFresh"].includes(scenario))
  await startBrainer("", scenario !== "ownedNoAdapter");
const pi = await openPi({ adapter: "hw-executor.ts", cwd: wd, term: "t2", next: () => script.shift() });
const busy = async () => { // the brainer is inside a long turn
  writeFileSync(at("brainer-busy"), "");
  appendFileSync(at("t1.typed"), JSON.stringify("think for a long time") + "\n");
  await until("the brainer working", () => read(at("t1.state")) === "working");
};

// `start` opens the turn that reports; somebody's prompt is queued while the report is about to run
const behind = async (start) => {
  const go = at("report-go");
  spawnSync("mkfifo", [go]);
  rmSync(at("done.rc"), { force: true });
  script.push({ bash: `cat ${go}; ${report().bash}` }, { text: "reported" });
  const turn = start();
  await until("the tool runs", () => pi.session.messages.at(-1)?.content?.[0]?.arguments?.command?.includes(go));
  await pause(300);
  await pi.session.prompt("also do the other half", { streamingBehavior: "steer" });
  writeFileSync(go, "");
  await turn;
  assert.equal(await closedByItself(), "1", explain());
  assert(!killed(), explain());
};

// Relay only the Unix transport. The Pi extension still commits through the
// candidate core, and Pi itself decides when to make the ruling runnable.
const relayRuling = async () => {
  await until("the installed Pi exposes the owned ruling capability", () => existsSync(owner.socket));
  const real = at("r-real.sock");
  renameSync(owner.socket, real);
  const peers = [];
  let letOffer, letAck, gotOffer, gotAck;
  const offer = new Promise(r => { letOffer = r; });
  const ack = new Promise(r => { letAck = r; });
  const offered = new Promise(r => { gotOffer = r; });
  const admitted = new Promise(r => { gotAck = r; });
  const srv = createServer(front => {
    const back = createConnection(real);
    peers.push(front, back);
    for (const s of [front, back]) s.on("error", () => {});
    front.once("data", b => { gotOffer(); void offer.then(() => { if (!back.destroyed) back.write(b); }); });
    let hello = false, data = "";
    back.on("data", chunk => {
      data += chunk;
      const end = data.indexOf("\n");
      if (end < 0) return;
      if (!hello) { front.write(data.slice(0, end + 1)); data = data.slice(end + 1); hello = true; }
      if (data.includes("\n")) { gotAck(); void ack.then(() => { if (!front.destroyed) front.end(data); }); }
    });
  });
  await new Promise((resolve, reject) => srv.once("error", reject).listen(owner.socket, resolve));
  return { offered, admitted, letOffer, letAck, close: () => { for (const s of peers) s.destroy(); srv.close(); } };
};
const ownedPhase = () => JSON.parse(read(join(rd, "lifecycle-ruling.json")) || "{}");
const ownedMetas = () => existsSync(ownedDir) ? readdirSync(ownedDir).filter(n => n.endsWith(".meta")).map(n => join(ownedDir, n)) : [];
const ownedBlocked = async () => {
  await tell("the brief", report("--blocked"), { text: "waiting" });
  assert.equal(rc(), "0", explain());
  await until("real owned blocked settlement", async () => {
    if (!existsSync(join(rd, "blocked-waiting"))) await flush();
    return existsSync(join(rd, "blocked-waiting")) && copies() === 1;
  });
};
const scenarios = {
  async ownedOrders() {
    await ownedBlocked();
    const relay = await relayRuling();
    const realSend = replaceCommand("channel-send", real => `if [ -f '${at("owned-dialog")}' ]; then exit 7; fi; exec "${real}" "$@"`);
    try {
      const predecessor = read(join(rd, "blocked-waiting"));
      let returned = false;
      const ruling = brainerCli("ruling", "t2", "go on").then(result => { returned = true; return result; });
      await relay.offered;
      assert.equal(ownedPhase().phase, "prepared");
      assert.equal(read(join(rd, "blocked-waiting")), predecessor, "preparation must not open the old report gate");
      await tell("the old turn tries to report again before admission", report("--blocked"), { text: "waiting" });
      assert.notEqual(rc(), "0", "pre-admission report escaped the old gate");
      assert.equal(read(join(rd, "blocked-waiting")), predecessor);
      assert.equal(copies(), 1);
      writeFileSync(at("owned-dialog"), "");
      rmSync(at("done.rc"));
      script.push(report(), { text: "reported" });
      relay.letOffer();
      await relay.admitted;
      assert.equal(ownedPhase().phase, "admitted", "Pi did not commit before replying on the real socket");
      await until("successor publishes while the real sender cannot return", () => rc() === "0" && ownedMetas().length === 1);
      const accepted = ownedPhase();
      assert.equal(accepted.phase, "admitted");
      assert(read(join(rd, "queued")).includes(`envelope=${accepted.after}\n`));
      assert(!returned, "sender must still be in flight when the successor publishes");
      relay.letAck();
      assert.equal((await ruling).rc, 0);
      assert(read(join(rd, "queued")).includes(`envelope=${accepted.after}\n`));
      rmSync(at("owned-dialog"));
      await until("exactly one successor lands, and the real guarded closer kills", async () => { await flush(); return copies() === 2 && killed(); });
    } finally { relay.close(); realSend(); }
  },
  async ownedPrepared() {
    await ownedBlocked();
    const first = read(join(rd, "blocked-waiting")).match(/^envelope=(.*)$/m)[1];
    const key = join(ownedDir, "interrupted");
    const evidence = { msg: "old body", offer: "old receiver evidence", meta: `state=offering\nenvelope=${first}\nproject=setup\ntask=${task}\nrun=${run}\nstatus=blocked\nincarnation=${owner.initial}\n` };
    for (const [ext, value] of Object.entries(evidence)) writeFileSync(`${key}.${ext}`, value);
    const relay = await relayRuling();
    try {
      let child;
      const ruling = startBrainerCli(["ruling", "t2", "go on"], p => { child = p; });
      await relay.offered;
      assert.equal(ownedPhase().phase, "prepared");
      child.kill("SIGKILL");
      await ruling;
      const result = await flush();
      assert.equal(result.rc, 1, result.out);
      for (const [ext, value] of Object.entries(evidence)) assert.equal(read(`${key}.${ext}`), value, "unadmitted preparation discarded evidence");
      assert(!read(at("t2.typed")).includes("go on"), "owned ruling guessed a legacy route");
      assert.equal(copies(), 1);
    } finally { relay.close(); }
  },
  async ownedPublicationFails() {
    const queued = join(rd, "queued");
    mkdirSync(queued); // rename of the queue marker must fail
    await tell("report while queue marker cannot commit", report("--blocked"), { text: "refused" });
    assert.equal(rc(), "1", explain());
    assert.match(read(at("done.out")), /owned report was not published/);
    const refused = await flush();
    assert.equal(copies(), 0, "flush delivered a report whose publication was refused: " + refused.out);
    assert.equal(ownedMetas().length, 0, "refused publication left a visible report");
    assert(!existsSync(join(rd, "done")));
    rmSync(queued, { recursive: true });
    await ownedBlocked(); // the same generation must be retryable, and reaches the brainer once
    assert.equal(copies(), 1);
  },
  async ownedNoAdapter() {
    const blocked = report("--blocked");
    blocked.bash = `HW_BLOCKED_WAIT_HOURS=0 ${blocked.bash}`; // the test drives the only flush
    await tell("report while the adapter is missing", blocked, { text: "reported" });
    assert.equal(rc(), "0", explain());
    await flush();
    assert.equal(read(at("t1.typed")), "", "owned report typed without a receipt adapter");
    assert.equal(ownedMetas().length, 1);
    assert.match(read(ownedMetas()[0]), /^state=pending$/m);
    assert(!existsSync(join(rd, "done")));
    brainer.kill("SIGTERM");
    await once(brainer, "exit");
    await startBrainer();
    await until("pending report is admitted once when an adapter appears", async () => {
      await flush();
      return existsSync(join(rd, "blocked-waiting")) && copies() === 1 && ownedMetas().length === 0;
    });
  },
  async ownedUtf8() {
    const summary = at("summary");
    const fromFile = flags => ({ bash: `${join(bin, "done-invoker")} --blocked ${flags} - < ${summary} > ${at("done.out")} 2>&1; echo $? > ${at("done.rc")}` });
    writeFileSync(summary, Buffer.from([0x63, 0x61, 0x66, 0xe9]));
    const inbox = read(read(at("t1.session")));
    await tell("report invalid bytes", fromFile(""), { text: "refused" });
    assert.equal(rc(), "1", explain());
    assert.match(read(at("done.out")), /summary is not valid UTF-8/);
    assert(!existsSync(ownedDir) && !existsSync(join(rd, "queued")) && !existsSync(join(rd, "done")));
    // Only the refused report: an unrelated notice (the handback ceiling) may land here meanwhile.
    assert.doesNotMatch(read(read(at("t1.session"))).slice(inbox.length), /Envelope: |caf\uFFFD/, "the refused report reached the receiver");
    await tell("rehearse invalid bytes", fromFile("--check"), { text: "refused" });
    assert.equal(rc(), "1", explain());
    assert.match(read(at("done.out")), /summary is not valid UTF-8/);

    writeFileSync(summary, "café");
    await tell("report valid UTF-8", fromFile(""), { text: "reported" });
    assert.equal(rc(), "0", explain());
    await until("the exact UTF-8 payload settles once", async () => {
      if (!existsSync(join(rd, "blocked-waiting"))) await flush();
      return existsSync(join(rd, "blocked-waiting")) && copies() === 1 && ownedMetas().length === 0;
    });
    assert(entries().some(e => e.type === "custom" && e.customType === "hw-delivery" && e.data.text.includes("\ncafé\n")));
    assert.match(read(join(rd, "transcript.log")), /café/);
  },
  async ownedPID() {
    await tell("the task", report(), { text: "reported" });
    assert.equal(rc(), "0", explain());
    await until("the guarded close signals this Pi", () => false);
  },
  async ownedCloseCrash() {
    const restore = replaceCommand("hw", real => `if [ "$1" = done ] && [ -f '${at("stop-closer")}' ]; then
      echo $$ > '${at("owned-closer.pid")}'
      while [ -f '${at("stop-closer")}' ]; do sleep .1; done
    fi
    exec '${real}' "$@"`);
    try {
      writeFileSync(at("stop-closer"), "");
      await tell("the task", report(), { text: "reported" });
      assert.equal(rc(), "0", explain());
      await until("the detached closer owns close-pending", () =>
        read(at("owned-closer.pid")) && ownedMetas().some(p => read(p).includes("state=close-pending\n")));
      const pid = Number(read(at("owned-closer.pid")));
      const before = read(join(rd, "transcript.log"));
      await flush();
      assert.equal(Number(read(at("owned-closer.pid"))), pid, "a second closer started while the claim was held");
      process.kill(pid, "SIGKILL");
      rmSync(at("stop-closer"));
      await until("retry runs the real pinned guard and retires close-only", async () => { await flush(); return killed() && ownedMetas().length === 0; });
      assert.equal(copies(), 1);
      const count = s => s.split("\n").filter(l => l.includes("  REPORT  envelope=")).length;
      assert.equal(count(before), 1);
      assert.equal(count(read(join(rd, "transcript.log"))), 1);
    } finally { rmSync(at("stop-closer"), { force: true }); restore(); }
  },
  async ownedRefusal() {
    const restore = replaceCommand("channel-send", real => `if [ -f '${at("owned-dialog")}' ]; then exit 7; fi; exec "${real}" "$@"`);
    try {
      writeFileSync(at("owned-dialog"), "");
      await tell("the task", report(), { text: "reported" });
      pi.draft("do not close me");
      rmSync(at("owned-dialog"));
      await until("the real draft guard refuses", async () => {
        await flush();
        return read(join(rd, "close.log")).includes("unsent draft");
      });
      pi.draft("");
      await until("terminal refusal retires without reopening close", async () => { await flush(); return ownedMetas().length === 0; });
      assert(!killed() && copies() === 1, explain());
    } finally { restore(); }
  },
  async ownedMixed() {
    await ownedBlocked();
    const before = read(join(rd, "blocked-waiting"));
    writeFileSync(at("t2.app"), "unknown");
    const refused = await brainerCli("ruling", "t2", "go on");
    assert.equal(refused.rc, 1, refused.out);
    assert(!existsSync(join(rd, "lifecycle-ruling.json")) && !read(at("t2.typed")).includes("go on"));
    assert.equal(read(join(rd, "blocked-waiting")), before);
    const legacy = join(rd, "outbox");
    mkdirSync(legacy, { recursive: true });
    writeFileSync(join(legacy, "legacy.msg"), "old evidence");
    writeFileSync(join(legacy, "legacy.meta"), `state=pending\nproject=setup\ntask=${task}\nrun=${run}\nstatus=done\nenvelope=${run}:done\n`);
    const mixed = await flush();
    assert.equal(mixed.rc, 1, mixed.out);
    assert.equal(read(join(legacy, "legacy.msg")), "old evidence");
    assert.equal(copies(), 1);
  },
  // The brainer is mid-turn, the report is the executor's last act. OLD: exit 5, the report's own turn counted as somebody's, pane kept.
  async busy() {
    await busy();
    await tell("the brief", report(), { text: "reported" });
    assert.equal(rc(), "0", explain());
    assert.equal(await closedByItself(), "0", explain());
    assert(killed(), "the pane was not closed" + explain());
    writeFileSync(at("brainer-go"), "");
    await until("the brainer reads the actual report (one copy)", () => copies() === 1);
  },
  // The name of the executor's close socket was swept while its process kept listening (measured on a live run): the report's own turn end binds it again.
  async socketSwept() {
    const socks = () => readdirSync(process.env.TMPDIR).filter((f) => f.startsWith("pi-close-"));
    assert.equal(socks().length, 1);
    rmSync(join(process.env.TMPDIR, socks()[0]));
    await tell("the brief", report(), { text: "reported" });
    assert.equal(await closedByItself(), "0", explain());
    assert(killed(), explain());
  },
  // The sender is not a pi: a claude executor reporting to the same busy pi brainer. The receipt is the receiver's, whoever sends.
  async claudeSender() {
    writeFileSync(join(rd, "receipt.jsonl"), '{"key":"pane","value":"t2"}\n{"key":"session_vendor","value":"claude"}\n');
    writeFileSync(at("t2.app"), "claude-code");
    await busy();
    const env = { ...process.env, HW_EXECUTOR_VENDOR: "claude" };
    delete env.HW_PI_REPORT_TURN;
    await new Promise((done) => execFile("bash", ["-c", report().bash], { env, cwd: wd }, done));
    assert.equal(rc(), "0", explain());
    assert.equal(await closedByItself(), "0", explain());
    assert(killed(), explain());
  },
  // blocked, a note by hand, the ruling, then done. OLD: the note's marker outlived the ruling and vetoed the close for good.
  async ruling() {
    await tell("the brief", report("--blocked"), { text: "waiting" });
    assert.equal(rc(), "0", explain());
    assert(existsSync(join(rd, "blocked-waiting")) && !killed());
    await tell("a note typed by hand", { text: "noted" });
    // The ruling's send returns only after the close it opened the way to has given its verdict.
    const restore = replaceCommand("channel-send", (real) => `
if [ "$1" = --wait ]; then
  "${real}" "$@"; rc=$?
  while [ ! -f "${at("ruling-may-return")}" ]; do sleep .05; done
  exit "$rc"
fi
exec "${real}" "$@"`);
    try {
      script.push(report(), { text: "reported" });
      const ruling = brainerCli("ruling", "t2", "go on: use the second option");
      assert.equal(await closedByItself(), "0", explain());
      writeFileSync(at("ruling-may-return"), "");
      const ruled = await ruling;
      assert.equal(ruled.rc, 0, ruled.out);
    } finally {
      writeFileSync(at("ruling-may-return"), "");
      restore();
    }
    assert(killed(), explain());
    await until("both reports shown", () => copies() === 2);
  },
  // A turn that the turn-end guard continued, or that a background job woke, is the same request: its report closes too.
  async continued() {
    await tell("the brief", { text: "I stop without a report" }, report(), { text: "reported" });
    assert.equal(await closedByItself(), "0", explain());
    assert(killed(), explain());
  },
  // The brainer's process is busy and does not even greet: nothing is typed behind its back, the report is queued and lands once.
  async silent() {
    writeFileSync(at("brainer-stall"), "");
    await until("the stall", () => existsSync(at("stalled")));
    await tell("the brief", report(), { text: "reported" });
    assert(rc() === "0" && read(at("done.out")).includes("QUEUED") && read(at("t1.typed")) === "", explain());
    await until("the delivery and its close", killed);
    await pause(500);
    assert.equal(copies(), 1);
  },
  // The adapter took the report and cannot answer in time: exit 5. It answers the second offer of the same id; nothing is shown twice, the pane closes.
  async late() {
    writeFileSync(at("stall-receipt"), "");
    await tell("the brief", report(), { text: "reported" });
    assert.equal(rc(), "5", explain());
    assert(!killed());
    await until("the late receipt and its close", killed);
    await pause(500);
    assert.equal(copies(), 1, "the report was shown again");
    assert(!existsSync(join(rd, "delivery-uncertain")));
  },
  // done-invoker dies after the offer and before its marker: the next flush finds the receipt and neither resends nor loses the turn.
  async senderDies() {
    await loseSender();
    const { out } = await flush();
    await until(`the close: ${out}`, killed);
    assert.equal(copies(), 1, out);
  },
  async settlementWriteFails() {
    await loseSender();
    mkdirSync(join(rd, "done")); // deterministic local write failure, even as root
    const bad = await flush();
    assert(bad.rc === 1 && existsSync(pending()) && !killed(), "failed done write lost its replay record or reported success: " + bad.out);
    rmSync(join(rd, "done"), { recursive: true });
    await retired("the repaired settlement and guarded close", killed);
    assert.equal(copies(), 1);
  },
  async flusherDies() {
    await loseSender();
    const restore = replaceCommand("hw", (real) => `
if [ "$1" = done ]; then ${killParent}; exit 1; fi
exec "${real}" "$@"`);
    try {
      const interrupted = await flush();
      assert.notEqual(interrupted.rc, 0, "the fixture did not interrupt the flusher");
    } finally { restore(); }
    assert(!killed() && existsSync(pending()), "interrupted flush discarded its close intent before the guarded close ran");
    rmSync(pending("offer")); // recovery must now use its committed local receipt, not reconstruct it from the receiver
    await retired("the interrupted flusher's guarded close", killed);
    assert.equal(copies(), 1);
  },
  async closeChildDies() {
    await loseSender();
    const acknowledgment = at("kill-close");
    writeFileSync(acknowledgment, "");
    const restore = replaceCommand("hw", (real) => `
if [ "$1" = done ] && [ -f "${acknowledgment}" ]; then
  echo started > "${at("close-started")}"
  while [ ! -f "${at("close-may-die")}" ]; do sleep .05; done
  kill -9 "$$"
fi
exec "${real}" "$@"`);
    try {
      const first = await flush(); // returns while the detached child is alive
      await until("the detached close child to start", () => read(at("close-started"))); // its first exec can outlast the flush's 300 ms
      assert(!killed() && existsSync(pending()), "outbox discarded intent when the close was only started: " + first.out);
      const another = await flush();
      assert(!/background/.test(another.out) && !killed() && existsSync(pending()), "a second flush launched another close while the child was alive: " + another.out);
      writeFileSync(at("close-may-die"), "");
      rmSync(acknowledgment);
      await retired("a fresh flush closes after the first child died", killed);
      assert(!existsSync(pending()) && copies() === 1, explain());
    } finally {
      writeFileSync(at("close-may-die"), "");
      restore();
    }
  },
  async closeChildDiesEarly() {
    await loseSender();
    const restore = replaceCommand("hw", (real) => `
if [ "$1" = done ]; then kill -9 "$$"; fi
exec "${real}" "$@"`);
    try {
      const first = await flush();
      assert(first.rc === 1 && existsSync(pending()) && !killed(), "dead close child lost intent or reported success: " + first.out);
    } finally { restore(); }
    await retired("the retry closes after the early child failure", killed);
    assert.equal(copies(), 1);
  },
  async protectedCloseIsFinal() {
    await loseSender();
    pi.draft("hands off until I submit this");
    const gate = at("run-guard");
    const restore = replaceCommand("hw", (real) => `
if [ "$1" = done ]; then
  while [ ! -f "${gate}" ]; do sleep .05; done
fi
exec "${real}" "$@"`);
    try {
      const first = await flush();
      assert(existsSync(pending()) && !killed(), "close intent retired before the draft guard could speak: " + first.out);
      writeFileSync(gate, "");
      await until("the detached guard records its refusal", () => read(pending("close")).trim() === "refused" && read(join(rd, "close.log")).includes("unsent draft"));
      assert(!killed(), explain());
      pi.draft("");
      await retired("durable draft refusal retires the intent", () => !killed());
      assert(!killed() && copies() === 1, "a recorded guard refusal was retried after the draft cleared");
    } finally {
      writeFileSync(gate, "");
      restore();
    }
  },
  async reportWhileUncertainRulingInFlight() {
    await scenarios.reportWhileRulingInFlight(true);
  },
  async reportWhileRulingInFlight(uncertain = false) {
    // The ruling's real transport types into the real executor. Hold its return
    // after admission, while the executor reports and the brainer answers exit 7.
    const restore = replaceCommand("channel-send", (real) => `
if [ "$1" = --wait ]; then
  "${real}" "$@"; rc=$?
  while [ ! -f "${at("ruling-may-return")}" ]; do sleep .05; done
  exit "$rc"
fi
if [ -f "${at("brainer-dialog")}" ]; then exit 7; fi
exec "${real}" "$@"`);
    try {
      const blocked = report("--blocked");
      if (uncertain) {
        blocked.bash = `HW_BLOCKED_WAIT_HOURS=0 ${blocked.bash}`;
        writeFileSync(at("stall-receipt"), "");
      }
      await tell("the brief", blocked, { text: "waiting" });
      assert.equal(rc(), uncertain ? "5" : "0", explain());
      if (uncertain) {
        await until("the predecessor receipt is present but not settled", () => copies() === 1 && existsSync(join(rd, "delivery-uncertain")));
      }
      rmSync(at("done.rc"));
      writeFileSync(at("brainer-dialog"), "");
      script.push(report(), { text: "reported" });
      const ruling = brainerCli("ruling", "t2", "go on");
      await until("the new report queues before the ruling returns", () => read(at("done.out")).includes("QUEUED") && pi.session.isIdle);
      assert.equal(rc(), "0", explain());
      writeFileSync(at("ruling-may-return"), "");
      const ruled = await ruling;
      assert.equal(ruled.rc, 0, ruled.out);
      assert(read(join(rd, "queued")).includes(`envelope=${run}:done:r1`), "acknowledging the ruling discarded the new report's queue marker");
      assert(!existsSync(join(rd, "delivery-uncertain")), "the predecessor's uncertainty still fences the successor");
      rmSync(at("brainer-dialog"));
      await until("the queued successor closes", async () => { await flush(); return killed(); });
      await until("one blocked and one successor copy", () => copies() === 2);
    } finally {
      writeFileSync(at("ruling-may-return"), "");
      restore();
    }
  },
  async rulingBeatsFlush() {
    // Suspend only the automatic flush, not the report's native offer or its ruler.
    const restore = replaceCommand("hw", (real) => `
if [ "$1" = outbox ]; then exit 0; fi
exec "${real}" "$@"`);
    try {
      writeFileSync(at("stall-receipt"), "");
      await tell("the brief", report("--blocked"), { text: "waiting" });
      assert.equal(rc(), "5", explain());
      await until("the exact blocked receipt", () => copies() === 1);
      const ruled = await brainerCli("ruling", "t2", "go on");
      assert.equal(ruled.rc, 0, ruled.out);
      await until("the ruling enters Pi", () => pi.session.messages.some((m) => JSON.stringify(m).includes("RULING FROM YOUR BRAINER")) && pi.session.isIdle);
    } finally { restore(); }
    const settled = await flush();
    assert(!existsSync(join(rd, "done")) && !existsSync(join(rd, "blocked-waiting")) && !existsSync(pending()), "late flush resurrected the consumed blocked report: " + settled.out);
    await tell("finish the reopened task", report(), { text: "reported" });
    assert.equal(rc(), "0", explain());
    assert.equal(await closedByItself(), "0", explain());
    assert(killed());
    await until("one blocked and one final report", () => copies() === 2);
  },
  async staleGeneration() {
    await loseSender();
    writeFileSync(join(rd, "task"), "2\n");
    mkdirSync(join(rd, "t2"));
    const result = await flush();
    assert(!killed() && !existsSync(join(rd, "done")) && !existsSync(join(rd, "t2", "done")) && !existsSync(pending()), "old envelope changed the new task's lifecycle: " + result.out);
  },
  // The brainer dies with the report accepted and not yet read: reopened, it reads it once.
  async brainerDies() {
    await busy();
    await tell("the brief", report(), { text: "reported" });
    assert.equal(rc(), "0", explain());
    assert.equal(copies(), 0, "the fixture needs the report unread");
    brainer.kill("SIGKILL");
    rmSync(at("brainer-busy"));
    const file = read(at("t1.session"));
    writeFileSync(at("t1.typed"), "");
    await startBrainer(file);
    await until("the reopened brainer reads it", () => copies() === 1);
    await pause(1000);
    assert.equal(copies(), 1);
  },
  // Somebody speaks to the executor after its report (the subject holds the close's own grace open for it): never closed.
  async laterInput() {
    await tell("the brief", report(), { text: "reported" });
    await tell("wait, one more thing", { text: "yes?" });
    assert.equal(await closedByItself(), "1", explain());
    assert(!killed() && read(join(rd, "close.log")).includes("AFTER its report"), explain());
  },
  async recoveredLaterInput() {
    await loseSender();
    await tell("wait, one more thing", { text: "yes?" });
    const result = await flush();
    assert.equal(result.rc, 0, result.out);
    await retired("later input vetoes the recovered close", () => !killed() && read(join(rd, "close.log")).includes("AFTER its report"));
  },
  async recoveredDraft() {
    await loseSender();
    pi.draft("unsent human input");
    const result = await flush();
    assert.equal(result.rc, 0, result.out);
    await retired("the editor draft vetoes the recovered close", () => !killed() && read(join(rd, "close.log")).includes("unsent draft"));
  },
  // A person's prompt waits in the queue while the report runs: the report does not answer it.
  async queuedInput() {
    await behind(() => pi.session.prompt("the brief"));
  },
  // The same two, from a run that a ruling resumed: the ruling's own input is answered, the one after it is not.
  async rulingLater() {
    await tell("the brief", report("--blocked"), { text: "waiting" });
    script.push(report(), { text: "reported" });
    const ruled = await brainerCli("ruling", "t2", "go on");
    assert.equal(ruled.rc, 0, ruled.out);
    await until("the second report", () => existsSync(join(rd, "done")) && pi.session.isIdle);
    await tell(read(at("t2.typed")).trim() && JSON.parse(read(at("t2.typed")).trim()), { text: "again?" }); // the ruling's own text, pasted: still a new input
    assert.equal(await closedByItself(), "1", explain());
    assert(!killed() && read(join(rd, "close.log")).includes("AFTER its report"), explain());
  },
  async rulingQueued() {
    await tell("the brief", report("--blocked"), { text: "waiting" });
    await behind(() => brainerCli("ruling", "t2", "go on"));
  },
  // A brainer whose adapter keeps no receipt (an older one): typed, unconfirmed, held. Neither the same text pasted in its session nor the
  // transcript of a claude running in its terminal settles it.
  async identityLookupFails() {
    await busy();
    writeFileSync(at("hold-typed"), "");
    writeFileSync(at("fail-second-get"), "");
    const sending = new Promise((done) => execFile(join(bin, "channel-send"), ["--report", "hc", "t1", "-", `Envelope: ${run}:done. identity control`],
      { env: { ...process.env, HW_DELIVERY_OFFER: at("typed.offer") } }, (e, out, err) => done({ rc: e?.code ?? 0, out: out + err })));
    await until("the failed identity probe and typed admission", () => existsSync(at("failed-second-get")) && read(at("t1.typed")).includes("identity control"));
    writeFileSync(at("brainer-go"), "");
    await until("the unrelated turn settles without the typed report", () => read(at("t1.state")) === "idle");
    assert.equal(copies(), 0);
    const result = await sending;
    assert.equal(result.rc, 5, "failed HC identity lookup credited unrelated turn movement: " + result.out);
    assert(read(at("typed.offer")).includes("typed_pi=true"), "unclassified typed report was not held against replay");
  },
  async backgroundWake() { await backgroundWait(false, false); },
  async stallLivePi() { await backgroundWait(true, true); },
  async executorReceipt() {
    await readyForReport();
    const answered = replyHold();
    const hit = await sendReport("confirmed report to executor", { hold: answered });
    await until("the report reaches the executor's model context", () => reportShown("confirmed report to executor"));
    assert.equal(hit.rc, 0, hit.out);
    assert.match(hit.out, /delivery PROVEN/);
    assert(!existsSync(answered), "confirmed reply left the hold unanswered");
    assert(!read(at("t2.typed")), "report was typed instead of using the receipt route");
  },
  async executorReceiptLate() { await lateReply(); },
  async executorReceiptLateReplaced() { await lateReply("new-id"); },
  async executorReceiptLateReused() { await lateReply("same-id"); },
  async executorReceiptMiss() {
    await readyForReport();
    writeFileSync(at("drop-report"), "");
    writeFileSync(at("hold-executor-typed"), "");
    const unanswered = replyHold();
    const log = settleLog(await sendReport("report that never enters the executor session", { hold: unanswered }));
    await until("settler reports actual non-delivery", () => read(log).includes("NOT landed"));
    assert(!reportShown("report that never enters the executor session"));
    assert(existsSync(unanswered), "unconfirmed reply consumed the hold");
  },
  async executorReceiptDropThenClose() {
    await readyForReport();
    writeFileSync(at("drop-report"), "");
    const before = read(join(rd, "pi-last-input"));
    assert(before && process.env.HW_PI_REPORT_TURN?.trim() === before.trim(), "fixture has no prior close proof");
    const log = settleLog(await sendReport("dropped offer before real input"));
    await until("settler says the offer was not delivered", () => read(log).includes("NOT landed"));
    const after = read(join(rd, "pi-last-input")), proof = process.env.HW_PI_REPORT_TURN;
    assert(!reportShown("dropped offer before real input"));
    await tell("real input after the dropped offer", report(), { text: "reported" });
    assert.equal(await closedByItself(), "0", "a dropped offer prevented the next real input from closing" + explain());
    assert.equal(after, before, "a dropped offer replaced the previous input identity");
    assert.equal(proof, before.trim(), "a dropped offer invalidated the previous close proof");
  },
  async executorReceiptHoldAtBoundary() {
    await readyForReport();
    const labels = () => Object.fromEntries(read(at("t2.labels")).trim().split("\n").filter(Boolean).map(x => JSON.parse(x)));
    const before = labels().hw_turns;
    const answered = replyHold();
    writeFileSync(at("delay-report"), "");
    const log = settleLog(await sendReport("late answer before next settler scan", { hold: answered, settle: "25" }));
    // Hold the settler while the turn ends: the hold must be published before anybody consumes the answer.
    const settlers = spawnSync("/usr/sbin/lsof", ["-t", log], { encoding: "utf8" }).stdout.split("\n").filter(Boolean).map(Number);
    assert.equal(settlers.length, 1, `expected one settler holding ${log}`);
    process.kill(settlers[0], "SIGSTOP");
    try {
      rmSync(at("delay-report"));
      await until("Pi publishes its post-reply turn end", () => labels().hw_turns !== before && labels().hw_turn_state);
      assert(reportShown("late answer before next settler scan"));
      assert(existsSync(answered) && labels().hw_turn_state === "ended_holding",
        `fixture did not publish the hold before settlement (hold present: ${existsSync(answered)}, turn state: ${labels().hw_turn_state})`);
    } finally { process.kill(settlers[0], "SIGCONT"); }
    await until("settler confirms and consumes the late answer", () => read(log).includes("landed at") && !existsSync(answered));
    assert.equal(labels().hw_ask_state, "answered");
    assert.notEqual(labels().hw_turn_state, "ended_holding", `confirmed answer still leaves the Pi turn holding (ask state ${labels().hw_ask_state})`);
  },
  async executorReceiptDuringSettle() {
    await readyForReport();
    const before = read(join(rd, "pi-last-input"));
    writeFileSync(at("pause-settle"), "");
    const prior = tell("unrelated work ending now");
    await until("Pi enters agent_settled", () => existsSync(at("settle-started")));
    const previous = read(join(rd, "pi-last-input"));
    assert(previous && previous !== before);
    script.push({ text: "the report was handled" });
    const sending = sendReport("report queued during Pi settlement", { proof: "10000" });
    try { await until("socket offer reached real Pi sendMessage", () => existsSync(at("offer-reached-sdk"))); }
    finally { writeFileSync(at("settle-release"), ""); }
    await prior;
    const hit = await sending;
    assert.equal(hit.rc, 0, hit.out);
    assert(reportShown("report queued during Pi settlement"));
    assert.notEqual(read(join(rd, "pi-last-input")), previous, "durably accepted report did not get a fresh input identity");
  },
  async executorReceiptFresh() {
    const sessionFile = pi.session.sessionManager.getSessionFile();
    assert(!existsSync(sessionFile), "fixture is not a fresh Pi session");
    const started = at("fresh-started"), go = at("fresh-go");
    script.push({ started, hold: go, text: "answer to first input" });
    writeFileSync(join(rd, "human-boundary"), "first wake handled\n");
    const sending = sendReport("the executor's first report", { proof: "10000" });
    try {
      await until("the first model request starts with the report", () => existsSync(started));
      assert(reportShown("the executor's first report"));
      assert(!existsSync(sessionFile), "Pi flushed before the first assistant response");
      await pause(400); // give the already queued ACK a chance to truncate the old proof window
    } finally { writeFileSync(go, ""); }
    const confirmed = await sending;
    assert.equal(confirmed.rc, 0, "sender left the proof window before Pi persisted its first reply: " + confirmed.out);
    assert.match(confirmed.out, /delivery PROVEN/);
    assert(read(sessionFile).includes("the executor's first report"));
  },
  async noAdapter() {
    await busy();
    writeFileSync(at("hold-typed"), "");
    const turn = tell("the brief", report(), { text: "reported" });
    await until("HC admitted the keystrokes", () => read(at("t1.typed")).includes(`Envelope: ${run}:done`));
    writeFileSync(at("brainer-go"), "");
    await until("the unrelated busy turn ended before the report entered", () => read(at("t1.state")) === "idle");
    assert.equal(copies(), 0);
    await turn;
    assert.equal(rc(), "5", "unrelated Pi turn movement was counted as receipt" + explain());
    rmSync(at("hold-typed"));
    const msg = read(pending());
    assert(msg.includes(`Envelope: ${run}:done`));
    appendFileSync(at("t1.typed"), JSON.stringify(`<hc from="t2">${msg}</hc>`) + "\n");
    const sid = "11111111-2222-4333-8444-555555555555", home = process.env.HOME;
    mkdirSync(join(home, ".claude/sessions"), { recursive: true });
    mkdirSync(join(home, ".claude/projects/p"), { recursive: true });
    writeFileSync(join(home, ".claude/sessions/4242.json"), JSON.stringify({ pid: 4242, sessionId: sid, cwd: at("brain/setup") }));
    writeFileSync(join(home, `.claude/projects/p/${sid}.jsonl`), JSON.stringify({ type: "user", message: { content: msg } }) + "\n");
    writeFileSync(at("t1.fg"), "4242");
    writeFileSync(at("brainer-go"), "");
    await until("the paste", () => copies() >= 2);
    const typed = read(at("t1.typed"));
    const flush = await brainerCli("outbox", "flush", "setup", "--to", "t1");
    assert(existsSync(join(rd, "outbox", `${run}_done.msg`)) && /NOT redelivered/.test(flush.out), flush.out);
    assert.equal(read(at("t1.typed")), typed, "the report was typed again");
    const close = await brainerCli("done", "setup", task);
    assert(close.rc === 1 && !killed() && /UNCONFIRMED/.test(close.out), close.out);
  },
};
async function readyForReport() {
  writeFileSync(join(rd, "human-boundary"), "initial wait\n");
  await tell("executor is ready");
  writeFileSync(join(rd, "human-boundary"), "answer received\n");
}
function replyHold() {
  const path = join(rd, "pending-reply-1");
  writeFileSync(path, `version=1\nstate=delivered\nintent=answer\nroute=hc\ntarget=t2\nlogical_id=${run}:ask:1:reply\npane=t2\nrun=${run}\n`);
  return path;
}
function sendReport(text, { hold, settle = "3", proof = "1000", poll = "100" } = {}) {
  return new Promise((done) => execFile(join(bin, "channel-send"),
    ["--report", ...(hold ? ["--reply-hold", hold] : []), "hc", "t2", "-", text],
    { env: { ...process.env, HC_TERMINAL_ID: "t1", HW_SETTLE_BOUND_S: settle, HW_SETTLE_POLL_MS: poll, HW_HC_PROOF_MS: proof } },
    (e, out, err) => done({ rc: e?.code ?? 0, out: out + err })));
}
async function lateReply(replaced) {
  await readyForReport();
  const answered = replyHold();
  const gate = at("late-response-go");
  script.push({ hold: gate, text: "reply received" });
  writeFileSync(at("delay-report"), "");
  const log = settleLog(await sendReport("late answer to executor", { hold: answered, settle: "15" }));
  assert(existsSync(answered) && !reportShown("late answer to executor"));
  const replacement = replaced === "new-id" ? read(answered).replace(":ask:1:reply", ":ask:2:reply") : read(answered);
  if (replaced) {
    writeFileSync(`${answered}.tmp`, replacement);
    renameSync(`${answered}.tmp`, answered); // activation replaces the slot, even if the facts are the same
  }
  const labels = () => Object.fromEntries(read(at("t2.labels")).trim().split("\n").filter(Boolean).map(JSON.parse));
  const before = labels().hw_turns;
  rmSync(at("delay-report"));
  try {
    await until("settler confirms the exact late answer", () => read(log).includes("landed at"));
    assert(reportShown("late answer to executor"));
    assert.equal(labels().hw_turns, before, "fixture did not settle before the receiver's boundary");
    if (replaced) assert.equal(read(answered), replacement, "late reply consumed a newer hold");
    else {
      assert(!existsSync(answered), "confirmed late answer left its reply hold pending");
      assert.match(read(join(rd, "transcript.log")), /ANSWER[^\n]*:ask:1:reply\n +\| late answer to executor/);
    }
  } finally { writeFileSync(gate, ""); }
  await until("receiver publishes after the settler", () => labels().hw_turns !== before);
  if (replaced) assert.equal(labels().hw_turn_state, "ended_holding");
  else assert.notEqual(labels().hw_turn_state, "ended_holding");
}
function reportShown(text) {
  return pi.session.messages.some(m => (m.role === "custom" || m.role === "user") && JSON.stringify(m.content).includes(text));
}
function settleLog(result) {
  assert.equal(result.rc, 5, result.out);
  const log = /Its log: (\S+)/.exec(result.out)?.[1];
  assert(log, result.out);
  return log;
}
async function backgroundWait(checkStall, dropWake) {
  const gate = at("job-gate"), ready = at("job-ready");
  assert.equal(spawnSync("mkfifo", [gate]).status, 0);
  if (dropWake) writeFileSync(at("drop-bg-wake"), "");
  process.env.HW_STALL_AFTER_SEC = checkStall ? "1" : "60";
  process.env.HW_STALL_POLL = "0.1";
  process.env.HW_STALL_DIR = at("stall");
  await tell("start the job and wait", { background: `printf '%s\\n' "$$" > '${ready}'; read -r release < '${gate}'; exit 23` }, { text: "waiting for the job" });
  const pid = await until("the child blocks on the worker gate", () => Number(read(ready)));
  const labels = () => Object.fromEntries(read(at("t2.labels")).split("\n").filter(Boolean).map(JSON.parse));
  const stalled = () => existsSync(join(rd, "stalled"));
  let premature, turns;
  try {
    await until(`hw publishes awaiting_child (labels: ${read(at("t2.labels"))})`, () => labels().hw_turn_state === "ended_awaiting_child");
    turns = read(join(rd, "turns"));
    if (checkStall) {
      // Mirror the SDK's already-observed idle state in the HC fixture; a
      // probe racing the settled callback must not keep seeing stale working.
      assert(pi.session.isIdle);
      writeFileSync(at("t2.state"), "idle");
      await until("a stall or two real idle probes while the worker is unavailable", () =>
        stalled() || read(at("stall-probes")).split("\n").filter(s => s === "idle").length >= 2, 40_000);
    }
    process.kill(pid, 0);
    premature = stalled();
    assert.equal(read(join(rd, "turns")), turns, "unrelated turn invalidated stall test");
    if (!dropWake) writeFileSync(join(rd, "human-boundary"), "job finished\n");
  } finally { writeFileSync(gate, "go\n"); }
  await until("the shell exits", () => read(join(rd, "bg/bg-1.json")).includes('"exit":23'));
  if (checkStall) {
    assert(!premature, "stall-watch alerted while the real Pi shell was still blocked on its worker gate");
    await until("stall-watch alerts after exit without a wake", stalled);
    assert.equal(read(join(rd, "turns")), turns);
  } else {
    const wake = await until("Pi receives its own wake", () => pi.session.messages.find(m => m.customType === "hw-bg-exit"));
    assert.equal(wake.details.exit, 23);
    assert.equal(wake.details.log, join(rd, "bg/bg-1.log"));
    await until("the wake opens and settles another turn", () => pi.session.isIdle && read(join(rd, "turns")) !== turns);
  }
}
let failed = 0;
try { await scenarios[scenario](); console.log(`ok - ${scenario}`); }
catch (e) {
  failed = 1;
  const saw = !e.generatedMessage && ["strictEqual", "deepStrictEqual"].includes(e.operator) ? `saw ${JSON.stringify(e.actual)}, expected ${JSON.stringify(e.expected)} ` : "";
  console.log(`not ok - ${scenario}: ${saw}${e.message}`);
  if (e.message.startsWith("timed out")) console.log(explain());
  console.log("run dir: " + readdirSync(rd).join(" "));
  if (owned) console.log(read(join(rd, "receipt.jsonl")).split("\n").filter(l => l.includes("pi_ruling_capability")).join("\n"));
  console.log("executor: " + JSON.stringify(pi.session.messages.slice(-3)).slice(0, 1500));
}
brainer?.kill("SIGKILL");
for (const socket of [`${read(at("t1.pid"))}.sock`, `${process.pid}-report.sock`]) rmSync(`/tmp/hw-pi-${process.getuid()}/${socket}`, { force: true });
process.exit(failed);
