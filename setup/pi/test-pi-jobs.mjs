// Offline: installed Pi in a private PTY, private HOME/agent dir, loopback model, real Bash guards.
import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { once } from "node:events";
import { closeSync, constants, cpSync, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { startStubProvider } from "./stub-provider.mjs";

const here = fileURLToPath(new URL(".", import.meta.url));
const root = realpathSync(mkdtempSync(join(tmpdir(), "test-pi-jobs-")));
const brain = join(root, "brain"), lane = join(brain, "setup"), protectedRepo = join(root, "protected");
const home = join(root, "home"), personal = join(home, ".claude-personal");
const brainer = join(here, "hw-brainer.ts"), executor = join(here, "hw-executor.ts");
const procs = [];
const tracked = ["owned", "other", "reload", "new", "quit"].map((name) => join(lane, `${name}.pid`));
const scripts = new Map();
const quote = (s) => "'" + s.replaceAll("'", "'\\''") + "'";
const file = (name, contents, mode) => writeFileSync(name, contents, { mode });
const ok = (text) => console.log("ok - " + text);
const lastUser = (request) => request.messages.findLast((m) => m.role === "user")?.content;
const content = (v) => typeof v === "string" ? v : (v ?? []).map((x) => x.text ?? "").join("\n");
const wakeCount = (id) => stub.requests.filter((r) => content(lastUser(r)).includes(`[hw background] ${id} `)).length;

// pty.fork gives Pi actual terminal width and keyboard input without touching a real pane. Relay is local only.
const pty = `
import errno, fcntl, os, pty, select, signal, struct, sys, termios
width = int(sys.argv[1])
pid, fd = pty.fork()
if pid == 0:
    fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack('HHHH', 24, width, 0, 0))
    os.execvp(sys.argv[2], sys.argv[2:])
def stop(*_):
    try: os.kill(pid, signal.SIGTERM)
    except ProcessLookupError: pass
signal.signal(signal.SIGTERM, stop)
inputs = [fd, 0]
while True:
    for r in select.select(inputs, [], [])[0]:
        try: data = os.read(r, 65536)
        except OSError as err:
            if r != fd or err.errno != errno.EIO: raise
            data = b''
        if not data:
            if r == fd: sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
            inputs.remove(0)
            stop()
        else:
            os.write(1 if r == fd else fd, data)
`;
const strip = (s) => s.replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-?]*[ -/]*[@-~]|\x1b[@-_]/g, "");

function launch(width, adapter, config = personal, extra = {}) {
  const trace = join(root, `trace-${procs.length}`);
  file(trace, "");
  const child = spawn("python3", ["-u", "-c", pty, String(width), process.env.PI_BIN || "pi",
    "--offline", "--no-session", "-ne", "-na", "-ns", "-nc", "-e", adapter, "-e", join(root, "observe.ts"),
    "--model", "stub/stub", "--thinking", "off"], {
    cwd: lane, stdio: ["pipe", "pipe", "pipe"], env: {
      PATH: process.env.PATH, HOME: home, TMPDIR: root, TERM: "xterm-256color", SHELL: "/bin/bash",
      PI_CODING_AGENT_DIR: stub.agentDir, CLAUDE_CONFIG_DIR: config, HW_BRAIN_ROOT: brain, PI_JOBS_TRACE: trace,
      HW_PI_BRAINER_JOBS: "1", ...extra,
    },
  });
  const proc = { child, trace, text: "", stderr: "", send: (s) => child.stdin.write(s) };
  procs.push(proc);
  child.stdout.on("data", (data) => { proc.text += data; });
  child.stderr.on("data", (data) => { proc.stderr += data; });
  child.stdin.on("error", () => {});
  return proc;
}

async function until(check, why) {
  const end = Date.now() + 8000;
  do {
    const value = check();
    if (value) return value;
    await delay(25);
  } while (Date.now() < end);
  throw new Error(`Timed out: ${why}`);
}
const screen = (p, from, pattern) => until(() => pattern.test(strip(p.text.slice(from))), `screen ${pattern}`);
const ready = (p) => screen(p, 0, /\[Extensions\]/);
const key = (p, key) => { const from = p.text.length; p.send(key); return from; };
// Pi's key decoder must see a lone Escape, not Escape + the next input (an Alt chord).
const esc = async (p) => { key(p, "\x1b"); await delay(120); };
const prompt = (p, s) => key(p, `${s}\r`);
const events = (p) => readFileSync(p.trace, "utf8").trimEnd().split("\n").filter(Boolean).map(JSON.parse);
const settled = (p) => events(p).filter((x) => x.type === "agent_settled").length;
const ask = async (p, label, args, tool = "bash_background") => {
  if (args) scripts.set(label, { tool, args });
  const before = settled(p);
  const from = prompt(p, label);
  await until(() => settled(p) > before, `${label} settled`);
  return from;
};
const pidAt = async (path) => Number(await until(() => existsSync(path) && readFileSync(path, "utf8").trim(), path));
function alive(pid) {
  try { process.kill(pid, 0); return true; } catch (e) { if (e.code !== "ESRCH") throw e; return false; }
}
async function quit(p) {
  const closed = once(p.child, "exit");
  p.send("\x04");
  const [code] = await Promise.race([closed, delay(8000, [-1], { ref: false })]);
  assert.equal(code, 0, "Pi exited normally");
}

const stub = await startStubProvider({ respond(request) {
  const input = content(lastUser(request));
  if (request.messages.at(-1)?.role === "user" && scripts.has(input)) {
    return scripts.get(input);
  }
  return { text: "STUB-SETTLED" };
} });

try {
  file(join(root, "observe.ts"), `import { appendFileSync } from 'node:fs';
export default (pi) => {
  for (const type of ['agent_settled', 'session_start', 'tool_execution_end']) {
    pi.on(type, (event) => {
      const jobs = type === 'session_start' ? pi.getCommands().filter(c => c.name === 'jobs').length : undefined;
      appendFileSync(process.env.PI_JOBS_TRACE, JSON.stringify({...event, jobs}) + '\\n');
    });
  }
};`);
  mkdirSync(join(lane, ".claude", "hooks"), { recursive: true });
  for (const dir of [personal, protectedRepo, join(brain, "bin")]) mkdirSync(dir, { recursive: true });
  cpSync(join(here, "../guards"), join(lane, "guards"), { recursive: true });
  cpSync(join(here, "../.claude/hooks/deny-repo-writes.py"), join(lane, ".claude/hooks/deny-repo-writes.py"));
  const policy = { repo: protectedRepo, worktrees: join(root, "worktrees"), write_here: lane + "/", where: "fixture repo" };
  file(join(brain, "guards.json"), JSON.stringify({ brain_root: brain, product_repos: [protectedRepo],
    defaults: { git_tail: "Fixture is read-only.", redirect_tail: "Fixture is read-only." }, lanes: { setup: policy, brain: policy } }));
  file(join(lane, ".claude/settings.json"), JSON.stringify({ hooks: { PreToolUse: [{ matcher: "Bash", hooks: [
    { type: "command", command: '"$CLAUDE_PROJECT_DIR/.claude/hooks/deny-repo-writes.py"' },
  ] }] } }));
  file(join(personal, "settings.json"), JSON.stringify({ permissions: { deny: ["Bash(touch veto-marker)"] } }));
  for (const script of ["ledger", "hw-stop-hook.sh"]) file(join(brain, "bin", script), "#!/bin/sh\nexit 0\n", 0o700);
  for (const fifo of ["ok.fifo", "fail.fifo", "exec.fifo"]) execFileSync("mkfifo", [join(lane, fifo)]);
  const p = launch(54, brainer);
  await ready(p);
  await ask(p, "CAPS");
  assert(stub.requests[0]?.tools?.some((t) => t.function.name === "bash_background"), "personal Pi advertises bash_background");
  assert.equal(events(p).find((x) => x.type === "session_start")?.jobs, 1, "personal Pi registers /jobs once");
  ok("personal Pi advertises guarded bash_background and /jobs");

  const unprivileged = [];
  for (const [name, optIn] of [["work", "0"], ["missing opt-in", undefined]]) {
    // The Go launch test separately proves work overwrites stale opt-in=1 with 0.
    const filtered = launch(54, brainer, personal, { HW_PI_BRAINER_JOBS: optIn });
    unprivileged.push(filtered);
    await ready(filtered);
    assert.equal(events(filtered).find((x) => x.type === "session_start")?.jobs, 0, `${name} with inherited personal config must not register /jobs`);
    const before = stub.requests.length;
    await ask(filtered, `NO-JOBS-${name}`, { command: "touch work-job-marker" });
    assert(!stub.requests[before].tools?.some((t) => t.function.name === "bash_background"), `${name} must not advertise the tool`);
    const result = events(filtered).findLast((x) => x.type === "tool_execution_end");
    assert(result?.isError && /not found|unknown tool/i.test(content(result.result.content)), `${name}: attempted tool is unavailable`);
    assert(!existsSync(join(lane, "work-job-marker")));
    assert(stub.requests.slice(before).every((r) => !content(lastUser(r)).includes("[hw background]")), `${name}: no completion wake`);
    await ask(filtered, `BASH-GUARD-${name}`, { command: "touch veto-marker" }, "bash");
    const veto = events(filtered).findLast((x) => x.type === "tool_execution_end");
    assert(veto?.isError && /permissions.deny/.test(content(veto.result.content)), `${name}: regular Bash guard unchanged`);
    assert(!existsSync(join(lane, "veto-marker")));
  }
  ok("work and absent opt-in with inherited personal config have no job command, tool, side effect or wake; Bash veto unchanged");

  async function denied(label, command, reason, sentinel) {
    await ask(p, label, { command });
    const result = events(p).findLast((event) => event.type === "tool_execution_end");
    const text = content(result.result.content);
    assert(result.isError && reason.test(text) && !/could not load/.test(text), `${label} was vetoed: ${text}`);
    assert(!existsSync(sentinel), `${label} must not create ${sentinel}`);
  }
  await denied("VETO", "touch veto-marker", /permissions.deny/, join(lane, "veto-marker"));
  await denied("CWD", `cd ${quote(protectedRepo)} && touch cwd-marker`, /[Bb]locked|read.only/, join(protectedRepo, "cwd-marker"));
  // Wrapping work in heavy must not bypass the Bash guard. Even an attempted invocation leaves a marker.
  const heavy = join(lane, "heavy");
  file(heavy, '#!/bin/sh\ntouch heavy-invoked\nshift\nexec "$@"\n', 0o700);
  await denied("HEAVY", `${quote(heavy)} -- printf output > ${quote(join(protectedRepo, "heavy-marker"))}`,
    /[Bb]locked|read.only/, join(lane, "heavy-invoked"));
  assert(!existsSync(join(protectedRepo, "heavy-marker")));
  ok("Bash veto, protected cwd and protected redirect around heavy deny before any shell side effect");

  async function completes(proc, label, fifo, output, exit) {
    await ask(proc, label, { command: `read x < ${fifo}; printf '%s\\n' ${quote(output)}; exit ${exit}`, label });
    const id = events(proc).findLast((x) => x.type === "tool_execution_end")?.result?.details?.id;
    assert(id, `started ${label} before the command could exit`);
    assert.equal(wakeCount(id), 0, "Pi settled before completion");
    const before = settled(proc);
    const fd = await until(() => {
      try { return openSync(join(lane, fifo), constants.O_WRONLY | constants.O_NONBLOCK); }
      catch (e) { if (e.code !== "ENXIO") throw e; return false; }
    }, `shell reading ${fifo}`);
    try { writeFileSync(fd, "done\n"); } finally { closeSync(fd); }
    await until(() => settled(proc) > before, `${label} completion woke idle Pi`);
    assert.equal(wakeCount(id), 1, `${label} completion started one Pi run`);
    const body = stub.requests.map((r) => content(lastUser(r))).find((s) => s.includes(`[hw background] ${id} `));
    assert(body.includes(output));
    assert(body.includes(`exited with code ${exit}`));
    const log = /full output: ([^\n]+\.log)/.exec(body)?.[1];
    assert.equal(readFileSync(log, "utf8").trim(), output);
    return id;
  }
  const success = await completes(p, "SUCCESS", "ok.fifo", "DONE-OK", 0);
  const failed = await completes(p, "FAILURE", "fail.fifo", "DONE-FAIL", 7);
  ok("success and exit 7 each wake idle Pi once; completion tails match on-disk logs");

  async function startLong(proc, name, label = name) {
    await ask(proc, `LONG-${name}`, { command: `sleep 90 & echo $! > ${name}.pid; wait`, label });
    return pidAt(join(lane, `${name}.pid`));
  }
  const footerAt = p.text.length;
  const owned = await startLong(p, "owned", "界🙂 narrow display");
  await screen(p, footerAt, /jobs: 1 running, 2 finished/);
  const beforeClose = stub.requests.length;
  for (const filtered of unprivileged) await quit(filtered);
  assert(alive(owned), "work shutdown cannot stop a personal job");
  assert.equal(stub.requests.length, beforeClose, "work shutdown cannot wake Pi");
  ok("work shutdown neither stops the personal child nor wakes Pi");
  const other = launch(26, brainer);
  await ready(other);
  await screen(other, prompt(other, "/jobs"), /No jobs in this session/);
  await esc(other);
  const foreign = await startLong(other, "other");
  assert(alive(owned) && alive(foreign));
  await screen(other, prompt(other, "/jobs"), /running/);
  await screen(other, key(other, "\r"), /command:/);
  await esc(other); await esc(other);
  ok("second real Pi sees only its own jobs; details render at 26 columns");

  const shown = prompt(p, "/jobs");
  await screen(p, shown, new RegExp(`${failed} failed \\(exit 7\\).*`));
  const list = strip(p.text.slice(shown));
  assert.match(list, new RegExp(`> bg-\\d+ running \\d+s.*${failed} failed.*${success} success`, "s"));
  await screen(p, key(p, "\r"), /command:/);
  await esc(p);
  await screen(p, key(p, "s"), /Stop bg-\d+\? y\/n/);
  await screen(p, key(p, "n"), /running/);
  assert(alive(owned), "cancel did not stop the selected job");
  await screen(p, key(p, "s"), /Stop bg-\d+\? y\/n/);
  await screen(p, key(p, "y"), /stopped/);
  await until(() => !alive(owned), "confirmed stop kills the owned child");
  assert(alive(foreign), "confirmed stop cannot kill the other session's child");
  await esc(p);
  ok("running-first, elapsed, success/failure and details; stop is confirmed, local and kills the job child");

  const toReload = await startLong(p, "reload");
  const reloadAt = prompt(p, "/reload");
  await until(() => !alive(toReload), "reload kills its running child");
  await screen(p, reloadAt, /[Rr]eloaded/);
  await screen(p, prompt(p, "/jobs"), /No jobs in this session/);
  await esc(p);
  const toReplace = await startLong(p, "new");
  prompt(p, "/new");
  await until(() => events(p).some((event) => event.type === "session_start" && event.reason === "new"), "new session started");
  await until(() => !alive(toReplace), "session replacement kills its running child");
  await screen(p, prompt(p, "/jobs"), /No jobs in this session/);
  await esc(p);
  const toQuit = await startLong(p, "quit");
  await quit(p);
  await until(() => !alive(toQuit), "quit kills its running child");
  assert(alive(foreign));
  await quit(other);
  await until(() => !alive(foreign), "other quit cleans up its own child");
  assert.equal(wakeCount(success), 1); assert.equal(wakeCount(failed), 1);
  const notices = stub.requests.map((r) => content(lastUser(r))).filter((text) => text.includes("[hw background]"));
  assert.equal(notices.length, 2, `stop and teardown never wake: ${notices.map((text) => text.split("\n")[0]).join("; ")}`);
  ok("reload and new session clear jobs; quit kills its own child; no stop or teardown wakes");

  for (const [name, config, extra] of [["default", "", { HW_PI_BRAINER_JOBS: "0" }], ["child", personal, { PI_SUBAGENT_CHILD: "1" }]]) {
    const filtered = launch(54, brainer, config, extra);
    await ready(filtered);
    const before = stub.requests.length;
    await ask(filtered, `CAPS-${name}`);
    assert(!stub.requests[before].tools?.some((t) => t.function.name === "bash_background"), `${name} must not advertise the tool`);
    await quit(filtered);
  }
  ok("default/Teams and pi-subagent children do not receive the tool");

  // The executor adapter still uses the same background shell, with the same single-wake wire message.
  // Separate process, so bg ids start again at one; remove earlier observations before counting this wake.
  stub.requests.length = 0;
  const e = launch(54, executor);
  await ready(e);
  await completes(e, "EXECUTOR", "exec.fifo", "DONE-EXEC", 0);
  await quit(e);
  ok("executor adapter still starts a new turn on one completion notice in real Pi");
} catch (err) {
  for (const [i, p] of procs.entries()) console.error(`PTY ${i}: ${strip(p.text).slice(-3500)}\n${p.stderr}`);
  throw err;
} finally {
  for (const p of procs) if (p.child.exitCode === null) {
    const closed = once(p.child, "exit");
    p.child.stdin.end();
    await Promise.race([closed, delay(1000, undefined, { ref: false })]);
    if (p.child.exitCode === null) p.child.kill("SIGTERM");
  }
  for (const path of tracked) {
    if (!existsSync(path)) continue;
    const pid = Number(readFileSync(path, "utf8"));
    if (pid > 1 && alive(pid)) { try { process.kill(pid, "SIGKILL"); } catch (e) { if (e.code !== "ESRCH") throw e; } }
  }
  await stub.close();
  rmSync(stub.agentDir, { recursive: true, force: true });
  rmSync(root, { recursive: true, force: true });
}
