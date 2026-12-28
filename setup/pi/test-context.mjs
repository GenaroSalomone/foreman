// Offline Pi SDK integration: real loader and provider-facing transcript, no model or child session.
// PI_TEST_CLI is the resolved installed CLI. Set PI_CONTEXT_ADAPTERS to compare an archived OLD setup/pi.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { registerHooks } from "node:module";

const role = process.argv[2];
const child = process.argv.includes("--isolated");
const reviveChain = process.argv.includes("--revive-rule-chain");
const ruleChain = reviveChain || process.argv.includes("--fresh-rule-chain");
assert(!ruleChain || (role === "executor" && !child));
assert(["brainer", "executor"].includes(role));
const root = realpathSync(mkdtempSync(join(tmpdir(), "pi-context-")));
const put = (path, data) => { mkdirSync(dirname(path), { recursive: true }); writeFileSync(path, data); };
const skill = (dir, name) => put(join(dir, name, "SKILL.md"), `---\nname: ${name}\ndescription: Visible ${name}\n---\nBODY-NOT-IN-PROMPT\n`);
const brain = join(root, "brain");
const brainerLane = process.env.PI_TEST_BRAINER_LANE || "setup";
const lane = join(brain, role === "brainer" ? brainerLane : "alpha");
const account = join(root, ".claude-personal");
const index = join(account, "projects", brain.replace(/[^A-Za-z0-9]/g, "-"), "memory/MEMORY.md");
const globalMarker = "RULE-GLOBAL-USER";
const agentDir = join(root, "agent");
const main = join(root, "main");
const worktree = join(main, ".worktrees", "one");
const work = process.argv.includes("--work");
const wrongAccount = process.argv.includes("--wrong-account");
const foreignCwd = process.argv.includes("--foreign-cwd");
const nestedCwd = process.argv.includes("--nested-cwd");
const symlinkCwd = process.argv.includes("--symlink-cwd");
const selected = symlinkCwd ? join(brain, "alias") : lane;
const atLaneRoot = !foreignCwd && !nestedCwd;
const scopeProbe = !atLaneRoot || symlinkCwd;
const missingPolicy = process.argv.includes("--missing-policy");
const brainerResume = process.argv.includes("--brainer-resume");
const specialistCase = process.env.PI_TEST_SPECIALIST || "root";
const warnings = [];
const explorerLaunch = process.env.PI_TEST_EXPLORER_LAUNCH;
const childTask = "OFFLINE-CHILD-TASK";
const parentMarkers = ["RULE-LANE-BRAINER", "OFFLINE-PARENT-LEDGER", "OFFLINE-PARENT-HISTORY"];
const cwd = role !== "brainer" ? worktree : foreignCwd ? join(root, "checkout", brainerLane) : nestedCwd ? join(lane, "inside") : selected;
const adapterDir = process.env.PI_CONTEXT_ADAPTERS || dirname(fileURLToPath(import.meta.url));
const dist = pathToFileURL(realpathSync(process.env.PI_TEST_CLI));
const sdk = new URL(dist.pathname.endsWith("/bundle/cli.js") ? "../index.js" : "./index.js", dist);
const { createAgentSession, createMcpExtension, DefaultResourceLoader, ModelRuntime, SessionManager, SettingsManager } = await import(sdk.href);
const { emitSessionShutdownEvent } = await import(new URL("core/extensions/runner.js", sdk).href);
// Pi's CLI dependency, resolved from the SDK installation rather than the fixture's cwd.
const { createAssistantMessageEventStream, getCurrentSystemPrompt } = await import(new URL("../node_modules/@earendil-works/pi-ai/dist/index.js", sdk).href);
const counts = (text, terms) => terms.map(term => text.split(term).length - 1);
const brainerSkills = Array.from({ length: 6 }, (_, i) => `shared-skill-${i + 1}`);

try {
  Object.assign(process.env, { HOME: root, HW_BRAIN_ROOT: brain, HW_BRAINER_DIR: selected, HW_PROJECT: role === "brainer" ? brainerLane : "alpha",
    HW_PI_PROFILE: work ? "" : "personal", HW_PI_PRODUCT_CONTEXT: "1", CLAUDE_CONFIG_DIR: wrongAccount ? join(root, ".claude") : account,
    HW_PI_BRAINER_CONTEXT: brainerLane === "unlisted" ? "0" : "1",
    PI_CODING_AGENT_DIR: agentDir, HW_WORKDIR: worktree, HW_PI_ASKED_MODEL: "openai/gpt-6-luna",
    PI_OFFLINE: "1" });
  if (role === "executor") Object.assign(process.env, { HW_RUN: "20261215-000000-1", HW_TASK: "fixture" });
  else { delete process.env.HW_RUN; delete process.env.HW_TASK; }
  for (const key of ["ENGRAM_PROJECT", "HW_PI_REAL_AGENT_DIR", "HW_PI_SUBAGENTS_DIR", "HW_PI_BRAINER_MCP", "HW_PI_BRAINER_JOBS", "PI_SUBAGENT_CHILD", "PI_SUBAGENT_EXTRA_AGENT_DIRS", "HC_TERMINAL_ID"]) delete process.env[key];
  if (child) process.env.PI_SUBAGENT_CHILD = "1";
  globalThis.fetch = async () => assert.fail("network access is forbidden");
  const engram = process.env.PI_TEST_ENGRAM;
  const subagents = process.env.PI_TEST_SUBAGENTS;
  if (engram) {
    Object.assign(process.env, { ENGRAM_BIN: engram, ENGRAM_PROJECT: "alpha", ENGRAM_DATA_DIR: join(root, "engram"), ENGRAM_PORT: "9" });
    mkdirSync(join(brain, "bin"), { recursive: true });
    symlinkSync(fileURLToPath(new URL("../../bin/engram-label-proxy", import.meta.url)), join(brain, "bin/engram-label-proxy"));
  }
  if (subagents) {
    Object.assign(process.env, { HW_PI_SUBAGENTS_DIR: subagents, HW_PI_CLAUDE_AGENT_DIRS: join(account, "agents"),
      HW_PI_SUBAGENT_MODELS: "opus=openai/gpt-6.2-sol|medium,brain-explorer=openai/gpt-6-luna|low" });
    if (role === "brainer") process.env.HW_PI_PLUGIN_AGENT_DIRS = `fixture=${join(root, "plugin-agents")}`;
    const explorer = (name, body) => `---\nname: ${name}\ndescription: Synthetic brain explorer\ntools: Bash, Read, Glob, Grep, Task, WebFetch, mcp__engram__mem_search\nmodel: opus\n---\n${body}\n`;
    const brainAgents = join(brain, ".claude/agents");
    const source = join(brainAgents, "brain-explorer.md");
    const escape = join(root, "private-agents");
    const privateFile = join(escape, "brain-explorer.md");
    put(privateFile, explorer("brain-explorer", "PRIVATE-SPECIALIST-BODY"));
    put(join(root, "plugin-agents/brain-explorer.md"), explorer("brain-explorer", "PLUGIN-SPECIALIST-BODY"));
    if (role === "brainer") put(join(account, "agents/brain-explorer.md"), explorer("brain-explorer", "ACCOUNT-SPECIALIST-BODY"));
    if (specialistCase === "escaped-dir") {
      mkdirSync(dirname(brainAgents), { recursive: true });
      symlinkSync(escape, brainAgents);
    } else {
      put(join(brainAgents, "unapproved.md"), explorer("unapproved", "UNAPPROVED-SPECIALIST-BODY"));
      if (specialistCase === "escaped-file") symlinkSync(privateFile, source);
      else if (specialistCase !== "missing") put(source, explorer(specialistCase === "wrong-name" ? "impostor" : "brain-explorer", "ROOT-EXPLORER-BODY"));
    }
    if (specialistCase === "local") put(join(lane, ".claude/agents/brain-explorer.md"), explorer("brain-explorer", "LOCAL-EXPLORER-BODY"));
    if (specialistCase !== "no-lane-agents" && brainerLane !== "unlisted") {
      put(join(lane, ".claude/agents/product-judge.md"), "---\nname: product-judge\ndescription: Read-only product judge\ntools: Bash, Read, Glob, Grep\nmodel: opus\n---\nNOT A ROOT RULE\n");
      put(join(lane, ".claude/agents/writer.md"), "---\nname: writer\ndescription: Not a read-only specialist\ntools: Write\n---\nNOT A ROOT RULE\n");
      put(join(lane, ".claude/agents/unselected-model.md"), "---\nname: unselected-model\ndescription: Names an unselected model\ntools: Read\nmodel: fixture/external\n---\nNOT A ROOT RULE\n");
    }
    for (const n of ["jd-judge-a", "jd-judge-b", "jd-fix-agent"])
      put(join(account, "agents", `${n}.md`), `---\nname: ${n}\ndescription: Synthetic specialist\ntools: Read, Grep, mcp__engram__mem_search, Task\n---\nNOT A ROOT RULE\n`);
  }
  if (symlinkCwd) { mkdirSync(lane, { recursive: true }); symlinkSync(lane, selected); }
  const { default: adapter } = await import(pathToFileURL(join(adapterDir, `hw-${role}.ts`)).href);
  put(join(agentDir, "AGENTS.md"), "RULE-NATIVE-USER");
  skill(join(agentDir, "skills"), "native-skill");
  put(join(root, "CLAUDE.md"), "RULE-UNRELATED-ANCESTOR");
  put(join(brain, "CLAUDE.md"), "RULE-BRAINER-ONLY");
  put(join(lane, "CLAUDE.md"), "RULE-LANE-BRAINER\n");
  if (foreignCwd) put(join(cwd, "CLAUDE.md"), "RULE-FOREIGN-NATIVE");
  if (nestedCwd) mkdirSync(cwd, { recursive: true });
  if (scopeProbe) put(join(lane, "ledger.md"), "## Orders in force\n\n- ORDER-PANE-LANE\n");
  put(join(brain, "CLAUDE.shared.md"), "RULE-SHARED");
  const setOrg = org => put(join(brain, "projects.json"), JSON.stringify({ orgs: { work: ".", personal: "." },
    lanes: { [brainerLane]: { org } } }));
  setOrg(brainerLane === "unlisted" ? "unknown" : work ? "work" : "personal");
  put(join(brain, "memory/personal/start.md"), "PREF-PERSONAL-SCOPE");
  put(join(brain, "memory/work/start.md"), "PREF-WORK-SCOPE");
  if (role === "brainer" && !explorerLaunch) {
    mkdirSync(join(brain, "bin"), { recursive: true });
    symlinkSync(join(adapterDir, "../../bin/ledger"), join(brain, "bin/ledger"));
  }
  if (role === "executor") put(join(account, "CLAUDE.md"), "RULE-ACCOUNT");
  if (!missingPolicy) put(join(root, ".claude/CLAUDE.md"), globalMarker);
  if (role === "brainer") put(join(account, "CLAUDE.md"), "RULE-SELECTED-ACCOUNT");
  put(index, "PREF-BRAIN-INDEX\n- [detail](detail.md)");
  put(join(dirname(index), "detail.md"), "PREF-UNEXPANDED-DETAIL");
  put(join(account, "projects", lane.replace(/[^A-Za-z0-9]/g, "-"), "memory/MEMORY.md"), "PREF-WRONG-LANE");
  put(join(root, ".claude/projects", brain.replace(/[^A-Za-z0-9]/g, "-"), "memory/MEMORY.md"), "PREF-WRONG-ACCOUNT");
  put(join(lane, ".claude/CLAUDE.md"), "RULE-LANE-EXECUTOR");
  put(join(main, "AGENTS.md"), "RULE-MAIN-ONLY");
  put(join(worktree, "AGENTS.md"), "RULE-OVERRIDDEN");
  put(join(worktree, "AGENTS.override.md"), "RULE-OVERRIDE");
  put(join(worktree, "CLAUDE.md"), "RULE-CHECKOUT\n@../not-a-context.md");
  if (ruleChain) {
    const laneRule = join(lane, ".claude/CLAUDE.md");
    rmSync(laneRule);
    symlinkSync(join(brain, "CLAUDE.shared.md"), laneRule);
    mkdirSync(join(worktree, ".claude"), { recursive: true });
    symlinkSync(laneRule, join(worktree, ".claude/CLAUDE.md"));
  } else put(join(worktree, ".claude/CLAUDE.md"), "RULE-CHECKOUT-HIDDEN");
  put(join(dirname(worktree), "not-a-context.md"), "RULE-ARBITRARY-IMPORT");
  skill(join(main, ".claude/skills"), "main-only");
  for (const name of ["worktree-only", "agent-browser", "speckit-excluded"]) skill(join(worktree, ".claude/skills"), name);
  skill(join(root, "escape"), "outside-skill");
  symlinkSync(join(root, "escape/outside-skill"), join(worktree, ".claude/skills/outside-skill"));
  mkdirSync(join(lane, ".claude/skills"), { recursive: true });
  for (const name of brainerSkills) {
    skill(join(brain, "_skills"), name);
    symlinkSync(`../../../_skills/${name}`, join(lane, ".claude/skills", name));
  }
  symlinkSync(join(root, "escape/outside-skill"), join(lane, ".claude/skills/outside-skill"));
  const requests = [], requestContents = [], childRequests = [], scopeObservations = [];
  let attempted = false;
  if (explorerLaunch) {
    assert(subagents && role === "brainer" && brainerLane === "setup");
    const ledger = join(brain, "bin/ledger");
    put(ledger, "#!/bin/sh\nprintf '%s\\n' OFFLINE-PARENT-LEDGER\n");
    chmodSync(ledger, 0o700);
    put(join(brain, "setup/guards/agy_hook.py"), `print('{"decision":"allow"}')\n`);
  }
  const modelRuntime = await ModelRuntime.create({ authPath: join(root, "fake-auth.json"), modelsPath: null, refreshOnCreate: false });
  modelRuntime.registerProvider("openai", { api: "openai-completions", baseUrl: "https://offline.invalid", apiKey: "fixture-only",
    models: [{ id: "gpt-6-luna", name: "fixture", input: ["text"], contextWindow: 65536, maxTokens: 2048,
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 } }],
    streamSimple(model, context) {
      if (!explorerLaunch) {
        requests.push(getCurrentSystemPrompt(context.messages));
        requestContents.push(JSON.stringify(context.messages.filter(m => m.role !== "system")));
        throw new Error("offline stop");
      }
      const stream = createAssistantMessageEventStream();
      const child = context.messages.some(m => m.role === "user" && JSON.stringify(m.content).includes(childTask));
      const projection = JSON.stringify(context.messages);
      if (child) childRequests.push(projection); else requests.push(projection);
      const task = { agent: " brain-explorer ", task: childTask };
      const explicit = explorerLaunch === "fresh" ? "fresh" : explorerLaunch === "implicit" ? undefined : "fork";
      const script = explorerLaunch.startsWith("opaque");
      const call = explorerLaunch === "parallel" ? { workflow: "parallel", args: { tasks: [task] } } :
        explorerLaunch === "tasks" ? { tasks: [task] } : explorerLaunch === "chain" ? { chain: [{ parallel: [task] }] } :
        script ? { workflow: true } : task;
      const options = script ? {
        script: `return await runs.run("probe", ${JSON.stringify({ ...task, async: false, context: explorerLaunch === "opaque-fresh" ? "fresh" : "fork" })});`,
      } : explicit ? { context: explicit } : undefined;
      const launch = !child && !attempted && projection.includes(parentMarkers[2]);
      if (launch) attempted = true;
      const message = { role: "assistant", timestamp: Date.now(), api: model.api, provider: model.provider, model: model.id,
        content: launch ? [{ type: "toolCall", id: "offline-launch", name: "subagent", arguments: { ...call, async: false,
          ...(options ? { options } : {}) } }] : [{ type: "text", text: "Offline fixture answer" }],
        usage: { input: 1, output: 1, cacheRead: 0, cacheWrite: 0, totalTokens: 2, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
        stopReason: launch ? "toolUse" : "stop" };
      stream.push({ type: "done", reason: message.stopReason, message });
      return stream;
    },
  });
  const legacy = Boolean(process.env.PI_CONTEXT_ADAPTERS);
  // The CLI resolves these packages for installed extensions; plain Node needs the same anchor.
  if (subagents) registerHooks({ resolve(specifier, context, next) {
    return next(specifier, specifier.startsWith("@earendil-works/") ? { ...context, parentURL: sdk.href } : context);
  } });
  if (explorerLaunch) {
    const { getConfigPath } = await import(pathToFileURL(join(subagents, "src/extension/config.js")).href);
    const config = getConfigPath();
    assert(config.startsWith(`${root}/`), "refusing to write outside the offline fixture");
    put(config, JSON.stringify({ defaultSubagentContext: "fork", asyncByDefault: false,
      ...(["tasks", "chain"].includes(explorerLaunch) ? { disabledFeatures: ["workflow-scripts"] } : {}) }));
  }
  const { default: loadSubagents } = subagents ? await import(pathToFileURL(join(subagents, "index.js")).href) : {};
  let subagentAPI;
  const loader = new DefaultResourceLoader({ cwd, agentDir, noExtensions: true, noSkills: role === "executor",
    ...(legacy && role === "executor" ? {
      additionalSkillPaths: [join(main, ".claude/skills")], appendSystemPrompt: [join(lane, ".claude/CLAUDE.md")],
    } : {}),
    extensionFactories: [...(engram ? [createMcpExtension()] : []),
      ...(loadSubagents ? [pi => {
        subagentAPI = pi;
        if (specialistCase === "refused") pi.events.on("pi-subagents:runtime-agent-register:v1", req => {
          if (req.name === "brain-explorer") req.result = { ok: false, error: new Error(`${root} PRIVATE-SPECIALIST-BODY`) };
        });
        return loadSubagents(pi);
      }] : []), adapter,
      ...(brainerResume ? [pi => pi.on("session_before_compact", ({ preparation }) => {
        const input = JSON.stringify([preparation.messagesToSummarize, preparation.turnPrefixMessages]);
        const leaked = input.includes("PREF-PERSONAL-SCOPE");
        scopeObservations.push(["compactor input", [Number(leaked), 0], [0, 0]]);
        const summary = leaked ? "Synthetic summary retained PREF-PERSONAL-SCOPE" : "Synthetic offline compaction";
        return { compaction: { summary, firstKeptEntryId: preparation.firstKeptEntryId, tokensBefore: preparation.tokensBefore } };
      })] : [])],
  });
  await loader.reload();
  let sessionManager = SessionManager.inMemory(cwd);
  if (reviveChain || brainerResume || explorerLaunch) {
    // Like a fresh hw revive process, open a previously persisted session in the selected worktree.
    const saved = SessionManager.create(cwd, join(root, "sessions"));
    saved.appendModelChange("openai", "gpt-6-luna");
    if (brainerResume) {
      saved.appendCustomMessageEntry("hw-ledger", "[ledger, session startup]\nPREF-PERSONAL-SCOPE", true);
      setOrg("work");
    }
    for (let i = 0; i < (brainerResume ? 3 : 1); i++) {
      saved.appendMessage({ role: "user", content: explorerLaunch ? parentMarkers[2] : "Saved fixture input", timestamp: Date.now() });
      saved.appendMessage({ role: "assistant", content: [{ type: "text", text: "Saved fixture answer" }],
        api: "openai-completions", provider: "openai", model: "gpt-6-luna", timestamp: Date.now(), stopReason: "stop",
        usage: { input: 1, output: 1, cacheRead: 0, cacheWrite: 0, totalTokens: 2, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } } });
    }
    sessionManager = SessionManager.open(saved.getSessionFile());
  }
  const create = async () => (await createAgentSession({ cwd, agentDir, modelRuntime, model: modelRuntime.getModel("openai", "gpt-6-luna"),
    resourceLoader: loader, sessionManager, excludeTools: ["mcp__engram__*"],
    ...(brainerResume ? { settingsManager: SettingsManager.inMemory({ compaction: { enabled: false, keepRecentTokens: 4 } }) } : {}) })).session;
  let session = await create();
  const bind = () => session.bindExtensions({ mode: "tui", uiContext: { notify: (message, level) => warnings.push({ message, level }),
    getToolsExpanded: () => false, setToolsExpanded: () => {} } });
  const shutdown = async () => {
    await emitSessionShutdownEvent(session.extensionRunner, { type: "session_shutdown", reason: "quit" });
    session.dispose();
  };
  const reopen = async () => {
    const file = sessionManager.getSessionFile();
    await shutdown();
    sessionManager = SessionManager.open(file);
    await loader.reload();
    session = await create();
    await bind();
  };
  verify: try {
    if (specialistCase === "no-guard") process.env.HW_PI_SUBAGENTS_DIR = join(root, "missing-package");
    await bind();
    const policyWarnings = () => warnings.filter(w => w.message.includes("Global policy NOT loaded"));
    if (missingPolicy) {
      const eligible = role === "brainer" && !child && atLaneRoot;
      assert.equal(policyWarnings().length, eligible ? 1 : 0, "missing policy diagnostic at session start");
      await session.prompt("Offline missing policy fixture");
      assert.equal(requests.length, 1);
      assert.doesNotMatch(requests[0], /RULE-GLOBAL-USER|PREF-BRAIN-INDEX/);
      assert.equal(policyWarnings().length, eligible ? 1 : 0, "the diagnostic is said once");
      for (const { message, level } of policyWarnings()) assert(level === "warning" && !message.includes(root));
      console.log(`brainer ${brainerLane} policy file absent, eligible=${eligible}: diagnostics=${policyWarnings().length}`);
      break verify;
    }
    if (engram && !child) {
      const deadline = Date.now() + 3000;
      while (!session.getActiveToolNames().some(t => t.startsWith("mcp__hw_engram__")) && Date.now() < deadline)
        await new Promise(r => setTimeout(r, 20));
      const tools = session.getActiveToolNames();
      const memory = tools.filter(t => t.startsWith("mcp__hw_engram__"));
      for (const n of ["mem_search", "mem_context", "mem_get_observation", "mem_save"]) assert(memory.includes(`mcp__hw_engram__${n}`), memory.join(","));
      assert(!tools.some(t => t.startsWith("mcp__engram__")));
      assert(!memory.some(t => /__(mem_delete|mem_merge_projects)$/.test(t)));
      console.log(`${role} registered memory tools=${JSON.stringify(memory.sort())}`);
    }
    if (subagents) {
      if (!child) assert(session.getActiveToolNames().includes("subagent"));
      const { resolveRequiredChildExtensions } = await import(pathToFileURL(join(subagents, "src/shared/required-child-extensions.js")).href);
      const guard = resolveRequiredChildExtensions(session.sessionManager.getSessionId()).find(e => e.id === `hw-${role}`);
      if (!child && specialistCase !== "no-guard") {
        assert.equal(guard?.requireForAllRunners, true, "the registered subagent tool has no mandatory child guard");
      } else assert.equal(guard, undefined);
      const { discoverAgents } = await import(pathToFileURL(join(subagents, "src/agents/agents.js")).href);
      const { mergeRuntimeAgents } = await import(pathToFileURL(join(subagents, "src/agents/runtime-agent-registry.js")).href);
      const list = mergeRuntimeAgents(subagentAPI, discoverAgents(cwd, "both", "openai", { projectTrusted: false }));
      const explorer = list.agents.find(a => a.name === "brain-explorer" && a.source === "runtime");
      const expected = role === "brainer" && brainerLane === "setup" && !work && !wrongAccount && !child && atLaneRoot;
      const available = expected && ["root", "local", "no-lane-agents"].includes(specialistCase);
      console.log(`${role}/${brainerLane}/${specialistCase}: brain-explorer registered=${Boolean(explorer)}`);
      assert.equal(Boolean(explorer), available, "approved brain-explorer registration");
      const diagnostic = warnings.filter(w => w.message.includes("brain-explorer"));
      assert.equal(diagnostic.length, expected && !available ? 1 : 0, "specialist diagnostic count");
      for (const { message, level } of diagnostic) {
        assert.equal(level, "warning");
        assert(!message.includes(root) && !message.includes("PRIVATE-SPECIALIST-BODY"));
      }
      if (explorer) {
        assert.match(explorer.systemPrompt, specialistCase === "local" ? /^LOCAL-EXPLORER-BODY\s*$/ : /^ROOT-EXPLORER-BODY\s*$/);
        assert.deepEqual(explorer.tools, ["bash", "read", "find", "grep"]);
        assert.equal(explorer.model, "openai/gpt-6-luna");
        assert.equal(explorer.thinking, "low");
        for (const key of ["inheritGlobalContext", "inheritProjectContext", "inheritSkills"]) assert.equal(explorer[key], false, key);
        assert.equal(explorer.extensions, undefined);
      }
      assert(!list.agents.some(a => ["unapproved", "impostor", "fixture:brain-explorer"].includes(a.name)));
      if (role === "brainer") {
        const judge = list.agents.find(a => a.name === "product-judge");
        assert.equal(Boolean(judge), (!legacy || !!explorerLaunch) && !child && !work && atLaneRoot && brainerLane !== "unlisted" && !["no-guard", "no-lane-agents"].includes(specialistCase), "approved lane specialist registration");
        if (judge) {
          assert.deepEqual(judge.tools, ["bash", "read", "find", "grep"]);
          assert.equal(judge.model, "openai/gpt-6.2-sol");
        }
        assert(!list.agents.some(a => ["writer", "unselected-model", "jd-judge-a"].includes(a.name)));
        console.log(`brainer real catalogue: product-judge=${Boolean(judge)}; no write specialist, unselected model or executor catalogue; guard mandatory`);
      } else if (!child) {
        for (const n of ["jd-judge-a", "jd-judge-b", "jd-fix-agent"]) {
          const hit = list.agents.find(a => a.name === n);
          assert(hit, `specialist not in real catalogue: ${n}`);
          assert.deepEqual(hit.tools, ["read", "grep"]);
        }
        console.log("executor real catalogue: three JD names, read/grep only, required child guard registered; no child invoked");
      }
    }
    await session.prompt("Offline context fixture");
    if (explorerLaunch) {
      assert(requests.some(p => parentMarkers.every(m => p.includes(m))), "parent did not receive all fixture markers");
      const result = session.messages.find(m => m.role === "toolResult" && m.toolCallId === "offline-launch");
      assert(result, "the subagent tool did not run");
      if (explorerLaunch === "opaque") {
        assert.equal(childRequests.length, 0, "script-selected fork reached the offline provider projection");
        assert(result.isError && result.nestedCalls?.calls.some(call => call.name === "subagent_launch"), `the script did not reach child launch: ${JSON.stringify(result)}`);
        console.log("opaque: script-selected fork refused before child projection");
        break verify;
      }
      assert(childRequests.length > 0, `no offline child projection; tool result: ${JSON.stringify(result)}`);
      assert(!result.isError && JSON.stringify(result.content).includes("Offline fixture answer"), "fresh explorer did not complete");
      for (const childProjection of childRequests) {
        const present = parentMarkers.filter(m => childProjection.includes(m));
        console.log(`${explorerLaunch}: child reached offline SDK projection; inherited markers=${present.join(",") || "none"}`);
        assert.deepEqual(present, [], "brain-explorer received parent rules, ledger or history");
        assert(childProjection.includes("ROOT-EXPLORER-BODY"), "the fresh explorer lost its own instructions");
      }
      break verify;
    }
    const native = loader.getAgentsFiles().agentsFiles.map(f => f.content);
    const catalogue = loader.getSkills().skills.map(s => s.name).sort();
    assert(native.includes("RULE-NATIVE-USER"));
    const receipt = join(worktree, ".hw", process.env.HW_RUN || "brainer", "receipt.jsonl");
    assert(requests.length > 0, `Pi did not reach the offline provider: ${existsSync(receipt) ? readFileSync(receipt, "utf8") : "no receipt"}`);
    const prompt = requests[0];
    if (subagents) assert.doesNotMatch(prompt, /(?:EXPLORER|SPECIALIST)-BODY/);
    const hasGlobalPolicy = role === "brainer" && !child && atLaneRoot;
    const scopeMarkers = ["PREF-PERSONAL-SCOPE", "PREF-WORK-SCOPE"];
    const scope = !hasGlobalPolicy || brainerLane === "unlisted" ? [0, 0] : work || brainerResume ? [0, 1] : [1, 0];
    const whole = i => requests[i] + requestContents[i];
    const initialScope = counts(whole(0), scopeMarkers);
    if (scopeProbe && role === "brainer" && !child) {
      const claude = execFileSync(join(brain, "bin/ledger"), ["hook", "1"], {
        cwd, env: { ...process.env, CLAUDE_PROJECT_DIR: selected }, encoding: "utf8",
      });
      const markers = ["ORDER-PANE-LANE", ...scopeMarkers];
      const piScope = counts(whole(0), markers), claudeScope = counts(claude, markers);
      console.log(`${process.argv[3]} order/personal/work: Pi ${piScope.join("/")}, Claude ${claudeScope.join("/")}, expected ${[1, ...scope].join("/")}`);
      assert.deepEqual(piScope, [1, ...scope], "Pi preserves pane orders but scopes preferences to the real lane root");
      assert.deepEqual(claudeScope, [1, ...scope], "Claude agrees with Pi about the orders and preference scope");
    } else if (brainerResume) scopeObservations.push(["reopened after scope change", initialScope, scope]);
    else assert.deepEqual(initialScope, scope, "the entire request contains only the current verified lane scope");
    assert.deepEqual(counts(prompt, [globalMarker, "RULE-SELECTED-ACCOUNT", "PREF-BRAIN-INDEX",
      "PREF-UNEXPANDED-DETAIL", "PREF-WRONG-LANE", "PREF-WRONG-ACCOUNT"]), [hasGlobalPolicy ? 1 : 0, 0, 0, 0, 0, 0],
    "only global policy reaches root brainers, independently of account; legacy preference indexes are never sent");
    assert.equal(policyWarnings().length, 0, "a present policy is not diagnosed");
    if (hasGlobalPolicy) {
      assert(prompt.indexOf(globalMarker) < prompt.indexOf("RULE-LANE-BRAINER"));
      const probe = async (label, markers, expected) => {
        requests.length = requestContents.length = 0;
        await session.prompt(label);
        assert(requests.length > 0);
        for (const received of requests) assert.deepEqual(counts(received, markers), expected, label);
      };
      await probe("second turn", [globalMarker, "PREF-BRAIN-INDEX"], [1, 0]);
      if (brainerResume) {
        const starter = join(brain, "memory/work/start.md");
        const verifyScope = async (label, expected) => {
          await probe(label, [globalMarker, "PREF-BRAIN-INDEX"], [1, 0]);
          for (let i = 0; i < requests.length; i++) scopeObservations.push([label, counts(whole(i), scopeMarkers), expected]);
        };
        rmSync(starter);
        await reopen();
        await verifyScope("reopened after starter removal", [0, 0]);
        put(starter, scopeMarkers[1]);
        await session.compact();
        await reopen();
        await verifyScope("reopened after compaction", [0, 1]);
        setOrg("unknown");
        await verifyScope("unknown org", [0, 0]);
        for (const [label, seen, expected] of scopeObservations) console.log(`${label}: ${seen.join("/")} (want ${expected.join("/")})`);
        for (const [label, seen, expected] of scopeObservations) assert.deepEqual(seen, expected, label);
        assert.deepEqual(counts(readFileSync(sessionManager.getSessionFile(), "utf8"), [...scopeMarkers, globalMarker, "PREF-BRAIN-INDEX"]), [1, 0, 0, 0]);
        console.log("resumed disk session: old scope excluded; current once after org change and compaction, none after removal or unknown org");
      } else if (brainerLane === "setup" && !work && !wrongAccount) {
        const policy = join(root, ".claude/CLAUDE.md");
        put(policy, "RULE-LANE-BRAINER");
        await probe("native duplicate", ["RULE-LANE-BRAINER", globalMarker], [1, 0]);
        rmSync(policy);
        const said = policyWarnings().length;
        await probe("absent global policy", [globalMarker], [0]);
        assert.equal(policyWarnings().length, said + 1, "a policy lost mid-session is diagnosed");
        const escaped = join(root, "escape.txt");
        put(escaped, "ESCAPED-CONTEXT");
        symlinkSync(escaped, policy);
        await probe("escaping global policy", ["ESCAPED-CONTEXT"], [0]);
        rmSync(policy);
        put(policy, "OVERSIZED-POLICY".padEnd(32769, "x"));
        await probe("oversized global policy", ["OVERSIZED-POLICY"], [0]);
      }
      console.log("root brainer: global policy once, no Claude preference index");
    }
    if (work || wrongAccount || scopeProbe || brainerLane === "unlisted") {
      assert.equal(counts(prompt, [foreignCwd ? "RULE-FOREIGN-NATIVE" : "RULE-LANE-BRAINER"])[0], 1);
    } else if (child) {
      assert.deepEqual(counts(prompt, ["RULE-ACCOUNT", "RULE-SHARED", "RULE-LANE-EXECUTOR", "RULE-CHECKOUT-HIDDEN", "Visible worktree-only", ...brainerSkills.map(s => `Visible ${s}`)]), Array(11).fill(0));
      assert(!session.getActiveToolNames().some(t => t.startsWith("mcp__hw_engram__")));
      console.log(`${role} isolated adapter instance: no parent context or Engram injection`);
    } else if (ruleChain) {
      const markers = ["RULE-SHARED", "RULE-LANE-EXECUTOR", "RULE-CHECKOUT-HIDDEN", "RULE-LANE-BRAINER"];
      assert.deepEqual(counts(prompt, markers), [1, 0, 0, 0]);
      console.log(`executor ${reviveChain ? "revive" : "fresh"}: checkout → lane → shared, shared marker exactly once in final prompt`);
      const laneRule = join(lane, ".claude/CLAUDE.md");
      rmSync(laneRule);
      symlinkSync(join(lane, "CLAUDE.md"), laneRule);
      requests.length = 0;
      await session.prompt("Escaped lane rule chain fixture");
      assert.equal(requests.length, 0, "invalid lane target authorized the checkout alias");
      assert.match(readFileSync(receipt, "utf8"), /REFUSED — missing required context: lane \.claude\/CLAUDE\.md, checkout \.claude\/CLAUDE\.md/);
      console.log("executor escaped lane chain: zero provider requests");
    } else {
      const expected = role === "brainer" ? ["RULE-NATIVE-USER", "RULE-BRAINER-ONLY", "RULE-LANE-BRAINER", "Visible native-skill", ...brainerSkills.map(s => `Visible ${s}`)] :
        ["RULE-NATIVE-USER", "RULE-OVERRIDE", "RULE-ACCOUNT", "RULE-SHARED", "RULE-LANE-EXECUTOR", "RULE-CHECKOUT\n", "RULE-CHECKOUT-HIDDEN", "Visible worktree-only"];
      const excluded = ["Visible outside-skill", "BODY-NOT-IN-PROMPT", "RULE-ARBITRARY-IMPORT", ...(role === "brainer" ? ["RULE-LANE-EXECUTOR", "Visible worktree-only"] :
        ["RULE-UNRELATED-ANCESTOR", "RULE-BRAINER-ONLY", "RULE-MAIN-ONLY", "RULE-OVERRIDDEN", "Visible main-only", "Visible agent-browser", "Visible speckit-excluded", "Visible native-skill"])];
      console.log(`${role} native=${JSON.stringify(native)} skills=${JSON.stringify(catalogue)}`);
      console.log(`${role} final=${JSON.stringify(Object.fromEntries([...expected, ...excluded].map(s => [s.trim(), counts(prompt, [s])[0]])))}`);
      assert.deepEqual(counts(prompt, expected), expected.map(() => 1), `${role}: required markers not present exactly once`);
      assert.deepEqual(counts(prompt, excluded), excluded.map(() => 0), `${role}: excluded markers leaked`);
      assert.deepEqual(catalogue, role === "brainer" ? ["native-skill", ...brainerSkills] : ["worktree-only"]);
      if (role === "executor") {
        rmSync(join(worktree, ".claude/CLAUDE.md"));
        symlinkSync(join(lane, ".claude/CLAUDE.md"), join(worktree, ".claude/CLAUDE.md"));
        requests.length = 0;
        await session.prompt("Trusted rule alias fixture");
        assert.deepEqual(counts(requests[0], ["RULE-LANE-EXECUTOR", "RULE-CHECKOUT-HIDDEN"]), [1, 0]);
        console.log("executor trusted lane-rule alias: one copy in final prompt");
        rmSync(join(brain, "CLAUDE.shared.md"));
        requests.length = 0;
        await session.prompt("Missing required rule fixture");
        assert.equal(requests.length, 0, "lost safety rule did not stop the provider request");
        console.log("executor missing shared rule: zero provider requests");
        put(join(brain, "CLAUDE.shared.md"), "RULE-SHARED");
        rmSync(join(worktree, ".claude/CLAUDE.md"));
        symlinkSync(join(lane, "CLAUDE.md"), join(worktree, ".claude/CLAUDE.md"));
        await session.prompt("Escaped project rule fixture");
        assert.equal(requests.length, 0, "escaped rule did not stop the provider request");
        assert.match(readFileSync(receipt, "utf8"), /REFUSED — missing required context: checkout \.claude\/CLAUDE\.md/);
        console.log("executor escaped checkout rule: zero provider requests, names-only receipt");
      }
    }
  } finally { await shutdown(); }
} finally { rmSync(root, { recursive: true, force: true }); }
