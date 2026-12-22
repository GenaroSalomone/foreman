// Installed Pi, private tmux PTYs, loopback model and no live pane/account. The same exchange in every arm.
// node setup/pi/test-quiet-transcript.mjs [executor|brainer]
// Optional PI_TRANSCRIPT_BASE_DIR contains the pre-change setup/pi files for actual before/after captures.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { cpSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { startStubProvider } from "./stub-provider.mjs";

const here = fileURLToPath(new URL(".", import.meta.url));
const question = "¿Qué salió?";
const reply = "Todo listo. ✓";
const bashLines = Array.from({ length: 22 }, (_, i) => `BASH-OUTPUT-${i + 1}-✓`);
const goodLines = Array.from({ length: 12 }, (_, i) => `NOTE-OUTPUT-${i + 1}`);
const badLines = ["BAD-PAGE", ...Array.from({ length: 15 }, (_, i) => `ERROR-DETAIL-${i + 1}`)];
const steps = [
  { tool: "bash", args: { command: `printf 'BASH-OUTPUT-%s-✓\\n' {1..${bashLines.length}}` } },
  { tool: "note", args: { path: "page-a" } },
  { tool: "note", args: { path: "page-b" } },
  { text: reply },
];
const stub = await startStubProvider({ respond: ({ messages }) => steps[messages.filter((m) => m.role === "tool").length] });
const root = join(stub.agentDir, "fixture"), lane = join(root, "setup"), home = join(root, "home");
const fixture = join(root, "note.ts");
const save = (name, rows) => {
  if (process.env.HW_ARTIFACTS) writeFileSync(join(process.env.HW_ARTIFACTS, `quiet-transcript-${name}.txt`), rows.join("\n") + "\n");
};

try {
  mkdirSync(lane, { recursive: true });
  mkdirSync(home);
  const tmuxConfig = join(root, "tmux.conf");
  writeFileSync(tmuxConfig, "set-option -g remain-on-exit on\nset-option -g extended-keys on\nset-option -g extended-keys-format csi-u\n");
  mkdirSync(join(root, "bin"));
  cpSync(join(here, "../guards"), join(lane, "guards"), { recursive: true });
  const policy = { repo: join(root, "protected"), worktrees: join(root, "worktrees"), write_here: lane + "/", where: "fixture" };
  writeFileSync(join(root, "guards.json"), JSON.stringify({ brain_root: root, product_repos: [policy.repo],
    defaults: { git_tail: "Fixture is read-only.", redirect_tail: "Fixture is read-only." }, lanes: { setup: policy, brain: policy } }));
  writeFileSync(join(root, "bin", "ledger"), "#!/bin/sh\nprintf 'LEDGER-TOP\\nLEDGER-DETAIL\\n'\n", { mode: 0o700 });
  writeFileSync(join(root, "bin", "hw-stop-hook.sh"), "#!/bin/sh\nexit 0\n", { mode: 0o700 });
  writeFileSync(fixture, `export default function (pi) {
    pi.registerTool({ name: "note", label: "Note", description: "Read a fixture page",
      parameters: { type: "object", required: ["path"], properties: { path: { type: "string" } } },
      async execute(_id, { path }) {
        if (path === "page-b") throw new Error(${JSON.stringify(badLines.join("\n"))});
        return { content: [{ type: "text", text: ${JSON.stringify(goodLines.join("\n"))} }] };
      },
    });
  };`);
  writeFileSync(join(stub.agentDir, "settings.json"), JSON.stringify({ hideThinkingBlock: true, enableAnalytics: false }));

  async function capture(role, width, mode, source) {
    const name = `${role}-${width}-${mode}`;
    const brainer = role === "brainer";
    const adapter = join(source, `hw-${role}.ts`);
    const args = brainer ? [join(source, "shell-summary.ts"), join(source, "readable-footer.ts"), adapter] : [adapter];
    const env = { PATH: process.env.PATH, TERM: "xterm-256color", LANG: "en_US.UTF-8", SHELL: "/bin/bash", HOME: home,
      TMUX_TMPDIR: root, PI_CODING_AGENT_DIR: stub.agentDir, CLAUDE_CONFIG_DIR: join(home, ".claude-personal"),
      ENGRAM_PORT: "9", ENGRAM_DATA_DIR: join(root, "engram"), HW_BRAIN_ROOT: root,
      HW_BRAINER_DIR: lane, HW_PROJECT: "setup",
      ...(!brainer ? { HW_TASK: "fixture", HW_RUN: "20261221-120000-1", HW_WORKDIR: lane } : { HW_PI_PROFILE: "personal", HW_PI_BRAINER_JOBS: "1" }),
      ...(mode === "opt-out" || (!process.env.PI_TRANSCRIPT_BASE_DIR && mode === "before") ? { HW_PI_VERBOSE_TRANSCRIPT: "1" } : {}),
    };
    const tmux = (...argv) => {
      const result = spawnSync("tmux", ["-L", "ui", "-f", tmuxConfig, ...argv], { env, encoding: "utf8" });
      assert.equal(result.status, 0, `tmux ${argv.join(" ")}: ${result.error ?? result.stderr}`);
      return result.stdout;
    };
    tmux("new-session", "-d", "-x", String(width), "-y", "100", "-c", lane,
      process.env.PI_BIN || "pi", "--offline", "--no-session", "-ne", "-na", "-ns", "-np", "-nc", "--no-themes",
      "--model", "stub/stub", "--thinking", "off", "--tui-mode", "fullscreen", ...args.flatMap(p => ["-e", p]), "-e", fixture, question);
    const screen = () => tmux("capture-pane", "-p").trimEnd().split("\n").map(line => line.trimEnd());
    const until = async markers => {
      let rows;
      for (const deadline = Date.now() + 12000; Date.now() < deadline; await delay(40)) {
        rows = screen();
        if (markers.every(marker => rows.some(line => line.includes(marker)))) return rows;
      }
      throw new Error(`${name}: waiting for ${markers.join(", ")}\n${rows?.join("\n")}`);
    };
    try {
      const collapsed = await until([question, reply]);
      save(`${name}-collapsed`, collapsed);
      if (mode !== "after") return collapsed;
      const transcript = exchange(collapsed);
      const tools = transcript.filter(line => /^\s*⏺ (?:ok|err) /.test(line));
      assert.equal(tools.length, 3, `${role} ${width}: expected three compact tool rows, saw ${JSON.stringify(transcript)}`);
      assert.match(tools[0], /⏺ ok bash · printf/);
      assert.match(tools[1], /⏺ ok note · page-a/);
      assert.match(tools[2], /⏺ err note · BAD-PAGE/);
      assert(!transcript.some(line => /BASH-OUTPUT-\d|NOTE-OUTPUT|ERROR-DETAIL/.test(line)), "no body or extra error lines while collapsed");
      tmux("send-keys", "C-o");
      const expanded = await until([bashLines.at(-1), goodLines.at(-1), badLines.at(-1)]);
      save(`${name}-expanded`, expanded);
      for (const line of [...bashLines, ...goodLines, ...badLines]) assert(expanded.some(row => row.trim() === line), `full result missing ${line}`);
      tmux("send-keys", "C-o");
      assert.deepEqual(exchange(await until(["⏺ ok bash", "⏺ err note"])), transcript, "native toggle collapses again");
      return collapsed;
    } finally {
      tmux("kill-server");
    }
  }

  function exchange(rows) {
    const start = rows.findIndex(row => row.trim() === question);
    const end = rows.findIndex((row, i) => i > start && row.trim() === reply);
    assert(start >= 0 && end > start, "user and assistant prose are on-screen");
    return rows.slice(start, end + 1).map(row => row.replace(/Took [\d.]+s$/, "Took <duration>s"));
  }

  const report = [];
  for (const role of process.argv[2] ? [process.argv[2]] : ["executor", "brainer"]) {
    for (const width of [100, 26]) {
      const before = exchange(await capture(role, width, "before", process.env.PI_TRANSCRIPT_BASE_DIR || here));
      assert(before.some(line => line.includes("NOTE-OUTPUT-10")), "the verbose view shows the successful result");
      if (role === "executor") assert(before.some(line => line.includes(bashLines.at(-1))), "the baseline Bash result is visible");
      const after = exchange(await capture(role, width, "after", here));
      const verbose = exchange(await capture(role, width, "opt-out", here));
      assert.deepEqual(verbose, before, "the opt-out restores the pre-change transcript");
      assert(after.length < before.length, "the transcript should take fewer terminal rows");
      const count = rows => `${rows.length} (${rows.filter(line => line.trim()).length} nonblank)`;
      report.push(`${role} ${width} columns: ${count(before)} → ${count(after)} rows; opt-out ${count(verbose)}`);
    }
  }
  save("row-counts", report);
  console.log(report.join("\n"));
} finally {
  await stub.close();
  rmSync(stub.agentDir, { recursive: true, force: true });
}
