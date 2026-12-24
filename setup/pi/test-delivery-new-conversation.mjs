// A report a pi brainer accepted in mid-turn (the sender forgets it), then /new before pi put it in front of the model: the new
// conversation gets it. usage: node --experimental-strip-types test-delivery-new-conversation.mjs <path to hw-brainer.ts>
import { mkdtempSync, writeFileSync, appendFileSync, rmSync } from "node:fs";
import { createConnection } from "node:net";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

process.env.HC_TERMINAL_ID = "t1";
const dir = mkdtempSync("/tmp/hwd-"); // a unix socket path must stay short
const { registerDeliveries } = await import(pathToFileURL(process.argv[2]).href);
const handlers = new Map(), shown = [];
const session = (name) => {
  const file = join(dir, name), entries = [];
  writeFileSync(file, "");
  return { name, entries, getSessionFile: () => file, getEntries: () => entries };
};
let live = session("S1.jsonl");
registerDeliveries({
  on: (n, fn) => handlers.set(n, fn),
  appendEntry: (customType, data) => { const e = { type: "custom", customType, data }; live.entries.push(e); appendFileSync(live.getSessionFile(), JSON.stringify(e) + "\n"); },
  sendMessage: (m) => { shown.push(live.name); }, // mid-turn: queued as steering, not read yet
}, () => true, dir, 1000);
const fire = async (name) => { handlers.get(name)(null, { sessionManager: live }); await new Promise((r) => setTimeout(r, 100)); };
const offer = () => new Promise((ok, bad) => {
  const s = createConnection(join(dir, `${process.pid}.sock`));
  let t = "", sent = false;
  s.on("error", bad);
  s.on("data", (d) => {
    t += d;
    const l = t.split("\n");
    if (l.length === 2 && !sent) { sent = true; s.write(JSON.stringify({ id: "11111111-2222-3333-4444-555555555555", text: "REPORT of task X" }) + "\n"); }
    if (l.length > 2) { s.destroy(); ok(JSON.parse(l[1])); }
  });
});
await fire("session_start");
const answered = await offer();
await fire("session_shutdown"); // /new: pi drops its queue with the conversation
live = session("S2.jsonl");
await fire("session_start");
const carried = shown.includes("S2.jsonl");
await fire("session_shutdown");
rmSync(dir, { recursive: true });
const ok = answered.accepted === true && carried;
console.log(ok ? "ok - a report accepted and never shown reaches the next conversation" : `not ok - a report accepted and never shown reaches the next conversation: ${JSON.stringify(shown)}`);
process.exit(ok ? 0 : 1);
