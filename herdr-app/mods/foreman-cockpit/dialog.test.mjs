// The terminal sheet (dialog.js) without the app: a fake `hc` that models one terminal, and an `openOverlay` that records its spec.
// A click beside the dialog (or Escape) is what the app answers with the overlay's `close`: the guard block's `closeDialog`. Run by 1272.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";
import { closeDialog, DIALOG_HINT, dialogLayout, runSheet, savedText } from "./dialog.js";

// One terminal, `t9`. `hc` answers like the real one (measured 2026-12-10: `hc kill` ends it with exit_code null, signal 1, reason
// killed; `hc rm` removes only a finished one; `hc wait` returns when it ended).
function world(screen = "") {
  const calls = [];
  let end;
  const ended = new Promise((r) => { end = r; });
  const t = { done: null, removed: false, submitted: false, pausedExit: null };
  const finish = (exit_code, signal = null) => { if (t.done === null) { t.done = { exit_code, signal }; end(); } };
  const hc = async (args) => {
    calls.push(args);
    const [cmd] = args;
    if (cmd === "run") return { code: 0, stdout: JSON.stringify({ address: "t9" }), stderr: "" };
    if (cmd === "wait") { await ended; return { code: 0, stdout: JSON.stringify({ ended: true, reason: "exit", ...t.done }), stderr: "" }; }
    if (cmd === "kill") { if (t.done !== null) return { code: 1, stdout: "", stderr: "already finished" }; finish(null, 1); return { code: 0, stdout: "", stderr: "" }; }
    if (cmd === "keys") {
      assert.deepEqual(args, ["keys", "t9", "esc"]);
      if (t.done === null && t.pausedExit !== null) finish(t.pausedExit);
      else if (t.done === null && !t.submitted) { screen += "\ncancelled, nothing stored"; finish(1); }
      return { code: 0, stdout: "", stderr: "" };
    }
    if (cmd === "read") return { code: 0, stdout: screen, stderr: "" };
    if (cmd === "rm") { if (t.done === null) return { code: 1, stdout: "", stderr: "still running" }; t.removed = true; return { code: 0, stdout: "", stderr: "" }; }
    throw new Error(`unexpected hc ${cmd}`);
  };
  const overlays = [];
  const openOverlay = (spec) => { overlays.push(spec); return "o1"; };
  return { hc, calls, t, finish, openOverlay, overlays };
}
const guardOf = (spec) => spec.layout.children.find((c) => c.content.mod === "foreman-cockpit").content.props;
const dismiss = (w) => {
  const { dialog, save } = guardOf(w.overlays[0]);
  return closeDialog(w.hc, dialog, save);
};
const ran = (w, cmd) => w.calls.filter((c) => c[0] === cmd);
const sheet = (w, extra = {}) => runSheet({ hc: w.hc, openOverlay: w.openOverlay, argv: ["/b/hw", "secret", "save", "demo/api-key"], label: "Give", height: 0.4, pause: async () => {}, ...extra });
const tick = () => new Promise((r) => setTimeout(r, 5));

// ---- an outside click before Enter delivers Escape to the prompt, even if the vault printed a note first
{
  const w = world("hw secret: the vault is locked: one unlock try is running\nValue for api-key (hidden; empty declines), then Enter: ");
  const p = sheet(w, { saved: savedText });
  await tick();
  const spec = w.overlays[0];
  assert.equal(spec.kind, "dialog");
  assert.notEqual(spec.modal, true, "a modal dialog ignores the click beside it");
  assert.deepEqual(spec.layout, dialogLayout("t9", true));
  assert.deepEqual(guardOf(spec), { dialog: "t9", save: true });
  await dismiss(w);
  const out = await p;
  assert.equal(out.state, "cancelled");
  assert.equal(out.text, "Give: cancelled, nothing stored");
  assert.deepEqual(ran(w, "keys")[0], ["keys", "t9", "esc"]);
  assert.deepEqual(ran(w, "kill"), []);
  assert.deepEqual(ran(w, "rm"), [["rm", "t9"]]);
  assert.ok(w.t.removed, "the terminal was not removed");
  assert.doesNotMatch(out.text, /exit|signal|failed|did not/i, "a cancel is not worded as a failure");
}

// ---- A submitted vault answer keeps running even when its overlay is dismissed.
for (const stage of ["Saving to the vault…", "stored api-key"]) {
  const w = world(stage);
  const p = sheet(w, { saved: savedText });
  await tick();
  w.t.submitted = true;
  await dismiss(w);
  assert.equal(w.t.done, null, `closing during ${stage} killed the answer`);
  assert.equal(ran(w, "read").length, 0, "the close inspected a live terminal");
  w.finish(0);
  await p;
  assert.ok(w.t.removed);
}

await test("R1: a lost wait keeps ownership of a submitted save", async () => {
  for (const bad of [new Error("wait transport lost"), { code: 1, stdout: "{}" }, { code: 0, stdout: '{"ended":false,"reason":"unknown"}' }]) {
    const w = world("stored api-key");
    const hc = w.hc;
    let waits = 0;
    w.hc = async (args) => {
      if (args[0] !== "wait" || ++waits !== 1) return hc(args);
      if (bad instanceof Error) throw bad;
      return bad;
    };
    w.t.submitted = true;
    const p = sheet(w, { saved: savedText });
    await tick();
    await dismiss(w);
    assert.equal(waits, 2, "lost wait was not followed by a new terminal wait");
    assert.deepEqual(ran(w, "read"), [], "the live screen was read");
    assert.deepEqual(ran(w, "rm"), [], "the owner tried to remove a live terminal");
    assert.deepEqual(ran(w, "kill"), [], "a submitted save was killed");
    w.finish(0);
    assert.deepEqual(await p, { state: "done", text: "Saved api-key to the vault." });
    assert.deepEqual(ran(w, "rm"), [["rm", "t9"]]);
    assert.ok(w.t.removed);
  }
});

// ---- B1: Save printed its outcome and waits on «Enter to close:»; the click beside lands there. The row says THAT outcome
{
  const stored = "Value for api-key (hidden; empty declines), then Enter: shop-ana\nField of shop-ana (shown; empty = its password): \nValue for shop-ana (hidden), then Enter: \nstored shop-ana\nEnter to close: ";
  const w = world(stored);
  const p = sheet(w, { saved: savedText });
  await tick();
  w.t.pausedExit = 0;
  await dismiss(w);
  assert.deepEqual(await p, { state: "done", text: "Saved shop-ana to the vault." });
  assert.ok(w.t.removed);
  const refused = world("hw secret: bw refused the write, so nothing was changed (is the vault still unlocked? hw secret status)\nEnter to close: ");
  const q = sheet(refused, { saved: savedText });
  await tick();
  refused.t.pausedExit = 1;
  await dismiss(refused);
  assert.deepEqual(await q, { state: "failed", text: "Give: bw refused the write, so nothing was changed (is the vault still unlocked? hw secret status)" });
  const notDelivered = world("stored api-key\n^[hw secret: Key saved. No need to type it again. channel-send not found. Use Retry notice once the problem is resolved.\nEnter to close: ");
  const delivery = sheet(notDelivered, { saved: savedText });
  await tick();
  notDelivered.t.pausedExit = 1;
  await dismiss(notDelivered);
  assert.deepEqual(await delivery, { state: "failed", text: "Give: Key saved. No need to type it again. channel-send not found. Use Retry notice once the problem is resolved." });
  // Give and Look end the moment they have an outcome: a kill came before it, and Look's screen (its value) is never read
  const look = world("tr0ub4dor&3-the-value");
  const s = sheet(look, { label: "Look" });
  await tick();
  await closeDialog(look.hc, "t9");
  assert.deepEqual(await s, { state: "cancelled", text: "Look: cancelled, nothing changed." });
  assert.equal(ran(look, "read").length, 0, "Look's screen was read");
}

// ---- the sheet's one hint is true for every verb (Esc is a key the verb names itself; Look has nothing to cancel)
assert.equal(DIALOG_HINT, "Click outside to close");

// ---- the overlay cannot open: the terminal just started is not left running on a tty nobody sees
{
  const w = world();
  const out = await runSheet({ hc: w.hc, openOverlay: () => { throw new Error("no window"); }, argv: ["x"], label: "Give", height: 0.2, saved: savedText });
  assert.deepEqual([out.state, out.text], ["failed", "Give: no window"]);
  assert.deepEqual(ran(w, "kill"), [["kill", "t9"]]);
  assert.ok(w.t.removed);
}

// ---- the terminal ended by itself first: the guard's late kill is refused and harmless; the terminal is still removed
{
  const w = world("hw secret: the vault is still locked (master password not unlocked today). A person, once: secret-unlock --setup\nEnter to close:");
  const p = sheet(w);
  await tick();
  w.finish(1);
  const out = await p;
  await closeDialog(w.hc, "t9"); // the overlay closes with the terminal: the guard runs again on an ended terminal
  assert.equal(out.state, "failed");
  assert.equal(out.text, "Give: the vault is still locked (master password not unlocked today). A person, once: secret-unlock --setup");
  assert.ok(w.t.removed);
}

// ---- Escape at a prompt: `hw` says «cancelled, nothing stored», exit 1: cancelled, never a failure
{
  const w = world("Value for api-key (hidden; empty declines), then Enter: \ncancelled, nothing stored");
  const p = sheet(w, { label: "Give" });
  await tick();
  w.finish(1);
  const out = await p;
  assert.deepEqual([out.state, out.text], ["cancelled", "Give: cancelled, nothing stored"]);
  assert.ok(w.t.removed);
}

// ---- no exit-code-only text, whatever the verb printed (or did not)
{
  for (const [code, screen] of [[2, ""], [1, "something nobody recognises"], [137, undefined]]) {
    const w = world(screen);
    const p = sheet(w, { label: "Look" });
    await tick();
    w.finish(code);
    const out = await p;
    assert.equal(out.state, "failed");
    assert.doesNotMatch(out.text, /exit|\b\d{1,3}\b|vault-put|secret-look/, `the text shows a code or a verb id: ${out.text}`);
    assert.match(out.text, /^Look stopped without saying why\. Try again/, "it says what to try");
    assert.ok(w.t.removed);
  }
  const noRun = { hc: async () => ({ code: 3, stdout: "", stderr: "no core running" }), openOverlay: () => assert.fail("opened"), argv: ["x"], label: "Give", height: 0.2 };
  const garbled = await runSheet({ ...noRun, hc: async () => ({ code: 0, stdout: "not json", stderr: "" }) });
  assert.equal(garbled.state, "failed", "a reply that is not JSON is a failure on the row, not an unhandled throw");
  const out = await runSheet(noRun);
  assert.deepEqual([out.state, out.text], ["failed", "Give could not open its terminal: no core running."]);
}

// ---- Give says what it saved
{
  assert.equal(savedText("Value for shop (hidden), then Enter:\nstored shop-ana\nEnter to close:"), "Saved shop-ana to the vault.");
  assert.equal(savedText("replaced svc.token"), "Replaced svc.token in the vault.");
  assert.equal(savedText("hw secret: nothing stored"), "");
  assert.equal(savedText(undefined), "");
  const w = world("Value for api-key (hidden; empty declines), then Enter: \nSaving to the vault…\n^[stored shop-ana");
  const p = sheet(w, { saved: savedText });
  await tick();
  w.finish(0);
  assert.deepEqual(await p, { state: "done", text: "Saved shop-ana to the vault." });
  assert.ok(w.t.removed);
}

// ---- a value is never read: a verb with no success line (Look prints its value on screen) reads nothing on exit 0, and nothing a
// person typed goes on any hc argv but the verb's own
{
  const w = world("tr0ub4dor&3-the-value");
  const p = sheet(w, { label: "Look", argv: ["/b/hw", "secret", "look", "p/t", "db-pass"] });
  await tick();
  w.finish(0);
  assert.deepEqual(await p, { state: "done", text: "" });
  assert.equal(ran(w, "read").length, 0, "Look's screen was read on success");
  assert.doesNotMatch(JSON.stringify(w.calls), /tr0ub4dor/);
  assert.deepEqual(ran(w, "run")[0], ["run", "--bg", "--json", "--no-notify", "--", "/b/hw", "secret", "look", "p/t", "db-pass"]);
}

// ---- no overlay of any foreman mod is modal, and every sheet is a dialog
{
  const here = new URL(".", import.meta.url);
  for (const mod of readdirSync(new URL("../", here)).filter((m) => m.startsWith("foreman-"))) {
    for (const f of readdirSync(new URL(`../${mod}/`, here)).filter((f) => f.endsWith(".js"))) {
      const src = readFileSync(new URL(`../${mod}/${f}`, here), "utf8");
      assert.doesNotMatch(src, /openOverlay\([^\n]*modal: true/, `${mod}/${f}: an overlay a click beside cannot close`);
    }
  }
  const dialogSrc = readFileSync(new URL("dialog.js", here), "utf8");
  assert.match(dialogSrc, /openOverlay\(\{ kind: "dialog", modal: false, /);
}
console.log("ok - closing a vault sheet cancels before Enter and preserves a submitted save and notice");
