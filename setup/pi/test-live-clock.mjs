// One real pi session, over RPC, against a LOCAL scripted provider (setup/pi/stub-provider.mjs: no quota, no network): the
// "model" runs one bash call and the next request it receives carries that call's result. With the adapter, the result
// ends in hw's clock line (`[hw clock] elapsed … min since dispatch`, from the REAL bin/hw-stop-hook.sh post-tool and hw-core);
// without it the result is the bare output. Same harness as setup/pi/test-live-bash-timeout.mjs.
//
//   env -i HOME=… PATH=… HW_TASK=probe HW_RUN=<YYYYMMDD-HHMMSS-PID> HW_WORKDIR=<tmp> HW_PROJECT=setup HW_BRAIN_ROOT=<brain>
//     HW_CORE=<hw-core> HERDR_ENV=1 HERDR_SOCKET_PATH=<any> HERDR_PANE_ID=<any>
//     node --experimental-strip-types test-live-clock.mjs <adapter.ts>
//
// Prints `ok - …` / `not ok - …` lines and exits 1 if any check failed.
import { spawn } from "node:child_process";
import { startStubProvider } from "./stub-provider.mjs";

const adapter = process.argv[2];
if (!adapter) { console.error("usage: test-live-clock.mjs <adapter.ts>"); process.exit(2); }
const results = [];
const ok = (c, m) => { results.push(c); console.log(`${c ? "ok" : "not ok"} - ${m}`); };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const stub = await startStubProvider({ command: "echo PROBE-OUT", final: "FINISHED" });
const child = spawn(process.env.PI_BIN || "pi", [
  "--mode", "rpc", "--no-session", "-ne", "-na", "-ns", "-nc", "-e", adapter, "--model", "stub/stub", "--thinking", "off",
], { env: { ...process.env, PI_CODING_AGENT_DIR: stub.agentDir }, stdio: ["pipe", "pipe", "pipe"] });
let stderr = "";
child.stderr.on("data", (d) => { stderr += String(d); });
child.stdout.resume(); // the RPC records are not read: the model's next request is the evidence
child.stdin.write(JSON.stringify({ id: "p1", type: "prompt", message: "run the command" }) + "\n");
try {
  const deadline = Date.now() + 90_000;
  while (Date.now() < deadline && stub.requests.length < 2) await sleep(250);
  const tool = (stub.requests[1]?.messages ?? []).filter((m) => m.role === "tool").map((m) => JSON.stringify(m.content)).join("\n");
  console.log(`# the model's second request carries the tool result: ${tool}`);
  ok(/PROBE-OUT/.test(tool), "a real pi session ran the bash call and handed the model its result");
  ok(/\[hw clock\] elapsed \d+ min since dispatch/.test(tool), "the result the model reads next ends in hw's clock line");
} catch (e) {
  ok(false, String(e?.message ?? e));
  if (stderr) console.log(`[stderr tail]\n${stderr.split("\n").slice(-20).join("\n")}`);
} finally {
  try { child.stdin.end(); } catch { /* closed */ }
  try { child.kill("SIGTERM"); } catch { /* gone */ }
  await stub.close();
}
process.exit(results.every(Boolean) ? 0 : 1);
