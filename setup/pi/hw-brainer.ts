// hw's BRAINER adapter for pi — loaded by `brain <lane> --agent pi` with `-e <brain>/setup/pi/hw-brainer.ts`.
//
// What a Claude brainer is given by its settings, on pi. Nothing is decided here: each piece asks the code a Claude brainer
// runs, with the payload that code reads.
//
//   1. THE GUARD. Every tool call is held to the Claude settings of the brainer's lane directory — `permissions.deny` and
//      every PreToolUse hook of the user's settings.json ($CLAUDE_CONFIG_DIR or ~/.claude) and <lane>/.claude/settings.json
//      and settings.local.json — through `setup/guards/agy_hook.py claude-pre`, which reads them at every call: a hook or a
//      rule added there reaches the pi brainer with no edit here. pi's bash/write/edit/read are Claude's Bash/Write/Edit/Read;
//      any other tool (an MCP server's, pi-subagents') is judged by what it is handed (hw-executor.ts's `scanInput`: its
//      commands as Bash, its paths as Write). The secret read guard of hw-executor.ts runs first. FAILS CLOSED: a reader that
//      cannot run or answers anything but allow/deny refuses.
//      THE GUARD TRAVELS WITH THE SUBAGENTS: the root session registers this file as a REQUIRED CHILD EXTENSION of
//      pi-subagents for every runner, as hw-executor.ts does, and the subagent tool is refused while that registration has not
//      happened. A child is judged against the brainer's lane (HW_BRAINER_DIR, pinned from the root's cwd), wherever it stands.
//   2. THE LEDGER. `bin/ledger hook` (the brainer's SessionStart hook, matcher startup|resume|clear|compact) runs at
//      session_start, whatever the reason — pi 1.7.0 reports a `--session` resume as "startup" (pi-brainer-probe) — and at
//      session_compact; its text is injected at the next before_agent_start, the pi form of a SessionStart hook's context.
//   3. THE TURN END. agent_before_settle sends Claude's Stop payload to `bin/hw-stop-hook.sh stop`: with no HW_TASK/HW_RUN it
//      is core/stop_hook.go's brainer branch, the handback refusal. Its `{"decision":"block"}` becomes one more model request
//      (`continue: true`) carrying the reason, as hw-executor.ts turns hw's block into one.
//   4. ENGRAM THROUGH THE LABEL PROXY: hw-executor.ts's `hw_engram` server (bin/engram-label-proxy, ENGRAM_PROJECT); the raw
//      `engram` server is refused, as the Claude brainer gets only the proxy.
//
// A child (PI_SUBAGENT_CHILD=1, or a second session of this process) gets the guard only: its turn end, ledger and MCP
// server are not the brainer's.
import { spawnSync } from "node:child_process";
import { existsSync, realpathSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { absolutePath, classifyTool, engramProxyServer, scanInput, secretVerdict } from "./hw-executor.ts";

const HERE = dirname(realpathSync(fileURLToPath(import.meta.url)));
const SELF = join(HERE, "hw-brainer.ts");
const BRAIN = process.env.HW_BRAIN_ROOT || resolve(HERE, "..", "..");
const SETTINGS_READER = join(BRAIN, "setup", "guards", "agy_hook.py");
const PYTHON = process.platform === "win32" ? "python3" : "/usr/bin/python3";
// The lane whose settings hold every call of this brainer: the root's cwd, handed to its children through the environment.
const LANE_DIR = process.env.HW_BRAINER_DIR || process.cwd();
process.env.HW_BRAINER_DIR = LANE_DIR;
const CHILD_GUARD = Symbol.for("hw.pi.brainer-required-child");

// ── 1. the guard ────────────────────────────────────────────────────────────
// The Claude payloads one pi call stands for: a string is a refusal (the arguments could not be read).
export function claudePayloads(toolName: string, input: any, cwd: string): Array<{ tool_name: string; tool_input: Record<string, unknown> }> | string {
  if (input === null || typeof input !== "object" || Array.isArray(input)) return `Blocked: the brainer's guard could not read the ${toolName} arguments. Refused rather than guessed.`;
  const path = typeof input.path === "string" && input.path ? input.path : typeof input.file_path === "string" && input.file_path ? input.file_path : "";
  if (toolName === "write" || toolName === "edit") {
    if (!path) return `Blocked: the brainer's guard could not read which file ${toolName} writes. Refused rather than guessed.`;
    return [{ tool_name: toolName === "write" ? "Write" : "Edit", tool_input: { file_path: absolutePath(path, cwd), ...(toolName === "write" ? { content: String(input.content ?? "") } : {}) } }];
  }
  const kind = classifyTool(toolName);
  if (kind === "bash") return [{ tool_name: "Bash", tool_input: { command: String(input.command ?? "") } }];
  if (kind === "read") return path ? [{ tool_name: "Read", tool_input: { file_path: absolutePath(path, cwd) } }] : [];
  const s = scanInput(input);
  if (s.unreadable) return `Blocked: the brainer's guard could not read the ${toolName} arguments (nested too deep). Refused rather than guessed.`;
  return [
    ...s.commands.map((command) => ({ tool_name: "Bash", tool_input: { command } })),
    ...s.paths.map((p) => ({ tool_name: "Write", tool_input: { file_path: absolutePath(p, cwd) } })),
  ];
}

// The Claude settings' verdict on one payload, or null when they let it through. Anything but an allow or a deny is no verdict.
function settingsVerdict(payload: Record<string, unknown>): string | null {
  const r = spawnSync(PYTHON, ["-I", SETTINGS_READER, "claude-pre", "--project", LANE_DIR], { input: JSON.stringify(payload), encoding: "utf8", timeout: 120_000 });
  if (r.error) return `Blocked: the brainer's guard could not run (${r.error.message}), so this call was not judged.`;
  const line = String(r.stdout || "").trim().split("\n").filter(Boolean).pop() || "";
  try {
    const j = JSON.parse(line);
    if (j?.decision === "allow") return null;  // # MUTATION-ANCHOR: 1425-M01
    if (j?.decision === "deny") return String(j.reason || "Blocked by the brainer's settings");
  } catch { /* below */ }
  return `Blocked: the brainer's guard reached no verdict (exit ${r.status}: ${(r.stderr || line).trim().slice(-200)}), so this call was not judged.`;
}

export function judge(toolName: string, input: any, cwd: string): string | null {
  if (/^mcp__engram__/.test(toolName)) {
    return `Blocked: ${toolName} is the raw engram server, which skips the brainer's label proxy. Use the same tool under mcp__hw_engram__.`;
  }
  if (/^subagents?$/.test(toolName) && !(globalThis as any)[CHILD_GUARD]) {
    return "Blocked: the subagent tool is refused because the brainer's guard is NOT registered as a required child extension of pi-subagents, so a child would run unguarded.";
  }
  const secret = secretVerdict(toolName, input, cwd);
  if (secret) return secret;
  const payloads = claudePayloads(toolName, input, cwd);
  if (typeof payloads === "string") return payloads;
  for (const p of payloads) {
    const r = settingsVerdict({ hook_event_name: "PreToolUse", ...p, cwd });  // # MUTATION-ANCHOR: 1425-M02
    if (r) return r;
  }
  return null;
}

// ── 2/3. the ledger and the turn end: what bin/ answers ──────────────────────
function run(file: string, args: string[], input: string): string {
  const r = spawnSync(file, args, { input, encoding: "utf8", timeout: 55_000, env: { ...process.env, CLAUDE_PROJECT_DIR: LANE_DIR } });
  return String(r.stdout || "");
}
const ledgerText = (): string => run(join(BRAIN, "bin", "ledger"), ["hook"], "").trim();

function textOf(m: any): string {
  if (typeof m?.content === "string") return m.content;
  return Array.isArray(m?.content) ? m.content.filter((c: any) => c?.type === "text").map((c: any) => c.text).join("\n") : "";
}

export default function (pi: any) {
  pi.on("tool_call", (event: any, ctx: any) => {
    let reason: string | null;
    try { reason = judge(String(event?.toolName ?? ""), event?.input, ctx?.cwd || process.cwd()); }
    catch (e: any) { reason = `Blocked: the brainer's guard crashed (${String(e?.message ?? e).slice(0, 200)}): no verdict is not an allow.`; }
    return reason ? { block: true, reason } : undefined;
  });

  const G = globalThis as any;
  const ROOT = Symbol.for("hw.pi.brainer-root");
  if (process.env.PI_SUBAGENT_CHILD === "1") return;
  let isRoot = false;
  const ensureRoot = (ctx: any): boolean => {
    let s: string | null = null;
    try { s = ctx?.sessionManager?.getSessionFile?.() || ctx?.sessionManager?.getSessionId?.() || null; } catch { /* no session */ }
    if (!s) return isRoot;
    if (G[ROOT] === undefined || isRoot) { G[ROOT] = s; isRoot = true; } else isRoot = G[ROOT] === s;
    return isRoot;
  };

  const server = engramProxyServer();
  const MCP = Symbol.for("hw.pi.brainer-mcp");
  if (server && typeof pi.registerMcpServer === "function" && !G[MCP]) {
    try { pi.registerMcpServer("hw_engram", server); G[MCP] = true; } catch { /* reported by pi */ }
  }

  let pendingLedger = "";
  let lastAssistant = "";
  const ledgerFor = (why: string) => {
    const text = ledgerText();
    if (text) pendingLedger = `[ledger, ${why}]\n${text}`;  // # MUTATION-ANCHOR: 1425-M03
  };

  pi.on("session_start", async (event: any, ctx: any) => {
    if (!ensureRoot(ctx)) return;
    ledgerFor(`session ${event?.reason ?? "start"}`);
    try {
      const sub = process.env.HW_PI_SUBAGENTS_DIR || join(process.env.PI_CODING_AGENT_DIR || join(homedir(), ".pi", "agent"), "npm", "node_modules", "pi-subagents");
      const entry = join(sub, "src", "api", "required-child-extensions.js");
      const sessionId = ctx.sessionManager.getSessionId();
      if (existsSync(entry) && sessionId && !G[CHILD_GUARD]) {
        const mod = await import(pathToFileURL(entry).href);
        G[CHILD_GUARD] = mod.registerRequiredChildExtensions({ sessionId, extensions: [{ id: "hw-brainer", path: SELF }], requireForAllRunners: true });
      }
    } catch { /* not registered: judge() refuses the subagent tool */ }
  });
  pi.on("session_compact", (_event: any, ctx: any) => { if (ensureRoot(ctx)) ledgerFor("after compaction"); });
  pi.on("session_shutdown", () => {
    if (!isRoot) return;
    try { G[CHILD_GUARD]?.dispose?.(); } catch { /* idempotent */ }
    G[CHILD_GUARD] = undefined;
    G[MCP] = undefined;
  });
  pi.on("before_agent_start", (_event: any, ctx: any) => {
    if (!ensureRoot(ctx) || !pendingLedger) return;
    const content = pendingLedger;
    pendingLedger = "";
    return { message: { customType: "hw-ledger", content, display: true } };
  });

  pi.on("message_end", (event: any) => {
    const m = event?.message;
    if (m?.role === "assistant") { const t = textOf(m).trim(); if (t) lastAssistant = t; }
  });
  pi.on("agent_before_settle", (event: any, ctx: any) => {
    if (!ensureRoot(ctx) || (event?.outcome && event.outcome !== "completed")) return;
    let transcript = "";
    try { transcript = ctx?.sessionManager?.getSessionFile?.() || ""; } catch { /* none */ }
    const payload = { hook_event_name: "Stop", cwd: ctx?.cwd || process.cwd(), last_assistant_message: lastAssistant, transcript_path: transcript };
    const line = run(join(BRAIN, "bin", "hw-stop-hook.sh"), ["stop"], JSON.stringify(payload)).trim().split("\n").filter(Boolean).pop() || "";
    let reason = "";
    try { const j = JSON.parse(line); if (j?.decision === "block" && typeof j.reason === "string") reason = j.reason; } catch { /* no decision: the turn ends */ }
    if (!reason) return;  // # MUTATION-ANCHOR: 1425-M04
    return { entries: [{ type: "custom_message", customType: "hw-turn-end", content: reason, display: true }], continue: true };
  });
}
