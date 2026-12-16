// Real Pi in a PTY, with the repository's loopback-only scripted provider.
// Requires pi and python3 (stdlib PTY; no model credentials or user config).
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { stripVTControlCharacters } from "node:util";
import { startStubProvider } from "./stub-provider.mjs";

const summary = "Ran 1 shell command";
const commands = [
  "sleep 1; printf '%s_FIRST\\n' OUT{1..8}",
  "printf '%s_SECOND\\n' VALUE",
  "printf '%s_NOT_OK\\n' FAILURE; exit 17",
];
const prompt = "USER_REQUEST";
const final = "ASSISTANT_DONE";
const renderer = fileURLToPath(new URL("./shell-summary.ts", import.meta.url));
const footer = fileURLToPath(new URL("./readable-footer.ts", import.meta.url));
const stub = await startStubProvider({ respond: ({ messages }) => {
  const command = commands[messages.filter((m) => m.role === "tool").length];
  return command ? { tool: "bash", args: { command } } : { text: final };
} });

// Each observation uses fresh terminal bytes. Waiting for rendered markers (not
// fixed sleeps) lets us capture the running frame and press the real keybinding.
const ptyProbe = String.raw`
import errno, fcntl, glob, json, os, pty, re, select, signal, struct, sys, termios, time

mode, width, session_dir, *args = sys.argv[1:]
prompt = "USER_REQUEST"
final = "ASSISTANT_DONE"
summary = "Ran 1 shell command"
ansi = re.compile(rb"\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07]*?(?:\x07|\x1b\\)")
frames = {}

def run(session=None):
    pid, fd = pty.fork()
    if pid == 0:
        fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 65, int(width), 0, 0))
        argv = args + (["--session", session] if session else [prompt])
        os.execvp(argv[0], argv)

    def receive(timeout):
        if not select.select([fd], [], [], timeout)[0]:
            return None
        try:
            return os.read(fd, 65536)
        except OSError as exc:
            if exc.errno == errno.EIO:
                return b""
            raise

    data = b""
    def capture(name, marker):
        nonlocal data
        deadline = time.monotonic() + 12
        frame_end = b"\x1b[?2026l"
        captured = b""
        while time.monotonic() < deadline:
            while frame_end in data:
                frame, data = data.split(frame_end, 1)
                captured += frame + frame_end
                if marker.encode() in ansi.sub(b"", frame):
                    frames[name] = captured.decode(errors="replace")
                    return
            chunk = receive(max(0, deadline - time.monotonic()))
            if not chunk:
                break
            data += chunk
        frames[name] = (captured + data).decode(errors="replace")
        raise RuntimeError(f"{name}: waiting for {marker!r}")

    try:
        if session:
            capture("history", final)
            os.write(fd, b"\x0f")
            capture("historyExpanded", "OUT1_FIRST")
        elif mode == "before":
            capture("before", final)
        else:
            capture("collapsed", final)
            if summary not in frames["collapsed"]:
                raise RuntimeError(f"live collapsed shell row: missing {summary!r}")
            os.write(fd, b"\x0f")
            capture("expanded", "OUT1_FIRST")
            os.write(fd, b"\x0f")
            capture("recollapsed", summary)
    finally:
        try:
            os.kill(pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
        os.close(fd)
        os.waitpid(pid, 0)

try:
    run()
    session, = glob.glob(os.path.join(session_dir, "**", "*.jsonl"), recursive=True)
    if mode == "after":
        run(session)
    print(json.dumps({"frames": frames, "session": session}))
except Exception as exc:
    print(json.dumps({"frames": frames, "error": str(exc)}))
`;

async function probe(mode, width, extensions = []) {
  const cwd = join(stub.agentDir, `${mode}-${width}`);
  await mkdir(cwd);
  const child = spawn("python3", ["-c", ptyProbe, mode, String(width), cwd, process.env.PI_BIN || "pi",
    "--offline", "-ne", "-na", "-ns", "-np", "-nc", "--no-themes", "--model", "stub/stub", "--thinking", "off",
    "--tui-mode", "fullscreen", "--session-dir", cwd, ...extensions,
  ], { cwd, env: { PATH: process.env.PATH, TERM: "xterm-256color", HOME: cwd, PI_CODING_AGENT_DIR: stub.agentDir } });
  const result = await new Promise((resolve, reject) => {
    let out = "", err = "";
    child.stdout.on("data", (chunk) => { out += chunk; });
    child.stderr.on("data", (chunk) => { err += chunk; });
    child.on("error", reject);
    child.on("close", (code) => {
      if (code !== 0) return reject(new Error(err));
      try { resolve(JSON.parse(out)); } catch (error) { reject(error); }
    });
  });
  if (process.env.HW_ARTIFACTS) {
    await writeFile(join(process.env.HW_ARTIFACTS, `shell-summary-${mode}-${width}.json`), JSON.stringify(result.frames, null, 2));
  }
  assert.ifError(result.error ? new Error(result.error) : null);
  const saved = (await readFile(result.session, "utf8")).trim().split("\n").map(JSON.parse);
  const frames = Object.fromEntries(Object.entries(result.frames).map(([key, raw]) => [key, stripVTControlCharacters(raw)]));
  return {
    frames,
    stored: saved.map((entry) => entry.message).filter((msg) => msg?.role === "toolResult")
      .map(({ content, isError }) => ({ content, isError })),
    model: stub.requests.at(-1).messages.filter((m) => m.role === "tool").map((m) => m.content),
  };
}

try {
  const before = await probe("before", 80);
  assert.match(before.frames.before, /OUT\{1\.\.8\}/);
  assert.match(before.frames.before, /OUT8_FIRST/);
  assert.ok(!before.frames.before.includes(summary));
  console.log("before: collapsed Pi shows OUT{1..8} and OUT8_FIRST");

  for (const width of [80, 24]) {
    const { frames, stored, model } = await probe("after", width, ["-e", renderer, "-e", footer]);
    for (const name of ["collapsed", "history", "recollapsed"]) {
      assert.ok(frames[name].includes(summary), `${name} at ${width} columns`);
      assert.doesNotMatch(frames[name], /OUT\{1|OUT\d_FIRST|VALUE/);
    }
    assert.match(frames.collapsed, /Running shell command/);
    for (const frame of [frames.collapsed, frames.history]) {
      assert.match(frame, /FAILURE_NOT_OK/);
      assert.match(frame.replace(/[\s]+/g, " "), /Command exited with code 17/);
      assert.match(frame, /ASSISTANT_DONE/);
    }
    assert.match(frames.history, /USER_REQUEST/);
    for (const frame of [frames.expanded, frames.historyExpanded]) {
      for (let i = 1; i <= 8; i++) assert.ok(frame.includes(`OUT${i}_FIRST`));
      assert.match(frame, /VALUE_SECOND/);
    }
    if (width === 80) {
      assert.equal(frames.history.split(summary).length - 1, 2, "two successes, no summary for failure");
      assert.match(frames.expanded, /OUT\{1\.\.8\}/);
      assert.match(frames.historyExpanded, /OUT\{1\.\.8\}/);
    }
    assert.equal(stored.length, 3);
    assert.deepEqual(stored, before.stored);
    assert.deepEqual(model, before.model);
    console.log(`after (${width} columns): summary only on success; failure, pending, Ctrl+O, session replay and unchanged model/store verified`);
  }
} finally {
  await stub.close();
  await rm(stub.agentDir, { recursive: true, force: true });
}
