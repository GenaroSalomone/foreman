// The terminal sheet (dialog.js) without the app: a fake `hc` that models one terminal, and an `openOverlay` that records its spec.
// A click beside the dialog (or Escape) is what the app answers with the overlay's `close`: the guard block's `closeDialog`. Run by 1272.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { closeDialog, DIALOG_HINT, dialogLayout, endedOnOutcome, runSheet, savedText } from "./dialog.js";

// One terminal, `t9`. `hc` answers like the real one (measured 2026-12-10: `hc kill` ends it with exit_code null, signal 1, reason
// killed; `hc rm` removes only a finished one; `hc wait` returns when it ended).
function world(screen = "") {
  const calls = [];
  let end;
  const ended = new Promise((r) => { end = r; });
  const t = { done: null, removed: false };
  const finish = (exit_code, signal = null) => { if (t.done === null) { t.done = { exit_code, signal }; end(); } };
  const hc = async (args) => {
    calls.push(args);
    const [cmd] = args;
    if (cmd === "run") return { code: 0, stdout: JSON.stringify({ address: "t9" }), stderr: "" };
    if (cmd === "wait") { await ended; return { code: 0, stdout: JSON.stringify({ ended: true, reason: "exit", ...t.done }), stderr: "" }; }
    if (cmd === "kill") { if (t.done !== null) return { code: 1, stdout: "", stderr: "already finished" }; finish(null, 1); return { code: 0, stdout: "", stderr: "" }; }
    if (cmd === "read") return { code: 0, stdout: screen, stderr: "" };
    if (cmd === "rm") { if (t.done === null) return { code: 1, stdout: "", stderr: "still running" }; t.removed = true; return { code: 0, stdout: "", stderr: "" }; }
    throw new Error(`unexpected hc ${cmd}`);
  };
  const overlays = [];
  const openOverlay = (spec) => { overlays.push(spec); return "o1"; };
  return { hc, calls, t, finish, openOverlay, overlays };
}
const guardOf = (spec) => spec.layout.children.find((c) => c.content.mod === "foreman-cockpit").content.props.dialog;
const ran = (w, cmd) => w.calls.filter((c) => c[0] === cmd);
const sheet = (w, extra = {}) => runSheet({ hc: w.hc, openOverlay: w.openOverlay, argv: ["/b/hw", "secret", "save", "demo/api-key"], label: "Give", height: 0.4, ...extra });
const tick = () => new Promise((r) => setTimeout(r, 5));

// ---- a click beside the dialog, or Escape on a prompt that does not catch it, ends the terminal and removes it
{
  const w = world();
  const p = sheet(w, { saved: savedText });
  await tick();
  const spec = w.overlays[0];
  assert.equal(spec.kind, "dialog");
  assert.notEqual(spec.modal, true, "a modal dialog ignores the click beside it");
  assert.deepEqual(spec.layout, dialogLayout("t9"));
  assert.equal(guardOf(spec), "t9", "the overlay carries a guard block for the terminal it hosts");
  await closeDialog(w.hc, guardOf(spec)); // what the app does when the overlay goes: the guard's close
  const out = await p;
  assert.equal(out.state, "cancelled");
  assert.equal(out.text, "Give: cancelled, nothing changed.");
  assert.deepEqual(ran(w, "kill")[0], ["kill", "t9"], "the terminal's program was ended");
  assert.deepEqual(ran(w, "rm"), [["rm", "t9"]]);
  assert.ok(w.t.removed, "the terminal was not removed");
  assert.equal(ran(w, "read").length, 1, "a Save killed from outside reads its screen: it may already hold the outcome");
  assert.doesNotMatch(out.text, /exit|signal|failed|did not/i, "a cancel is not worded as a failure");
}

// ---- B1: Save printed its outcome and waits on «Enter to close:»; the click beside lands there. The row says THAT outcome
{
  const stored = "Value for api-key (hidden; empty declines), then Enter: shop-ana\nField of shop-ana (shown; empty = its password): \nValue for shop-ana (hidden), then Enter: \nstored shop-ana\nEnter to close: ";
  const w = world(stored);
  const p = sheet(w, { saved: savedText });
  await tick();
  await closeDialog(w.hc, "t9");
  assert.deepEqual(await p, { state: "done", text: "Saved shop-ana to the vault." }, "a Save that stored is not «cancelled, nothing changed»");
  assert.ok(w.t.removed);
  const refused = world("hw secret: bw refused the write, so nothing was changed (is the vault still unlocked? hw secret status)\nEnter to close: ");
  const q = sheet(refused, { saved: savedText });
  await tick();
  await closeDialog(refused.hc, "t9");
  assert.deepEqual(await q, { state: "failed", text: "Give: bw refused the write, so nothing was changed (is the vault still unlocked? hw secret status)" });
  const typing = world("Value for api-key (hidden; empty declines), then Enter: shop-gen"); // still at a prompt: nothing finished
  const r = sheet(typing, { saved: savedText });
  await tick();
  await closeDialog(typing.hc, "t9");
  assert.deepEqual(await r, { state: "cancelled", text: "Give: cancelled, nothing changed." });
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
  const out = await runSheet({ hc: w.hc, openOverlay: () => { throw new Error("no window"); }, argv: ["x"], label: "Give", height: 0.2 });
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
  const w = world("Value for api-key (hidden; empty declines), then Enter: shop-ana\nstored shop-ana\nEnter to close: ");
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

// ---- the mod wires it: the guard's close ends the terminal, no overlay of any foreman mod is modal, and every sheet is a dialog
{
  const here = new URL(".", import.meta.url);
  const main = readFileSync(new URL("main.js", here), "utf8");
  assert.match(main, /async close\(\) \{\s*if \(this\.dialog !== null\) await closeDialog\(hc, this\.dialog\);\s*\}/, "the guard block's close does not end the terminal");
  assert.match(main, /if \(this\.dialog !== null\) return this\.guard\(theme\(\)\);/);
  for (const mod of readdirSync(new URL("../", here)).filter((m) => m.startsWith("foreman-"))) {
    for (const f of readdirSync(new URL(`../${mod}/`, here)).filter((f) => f.endsWith(".js"))) {
      const src = readFileSync(new URL(`../${mod}/${f}`, here), "utf8");
      assert.doesNotMatch(src, /openOverlay\([^\n]*modal: true/, `${mod}/${f}: an overlay a click beside cannot close`);
    }
  }
  const dialogSrc = readFileSync(new URL("dialog.js", here), "utf8");
  assert.match(dialogSrc, /openOverlay\(\{ kind: "dialog", modal: false, /);
}
// ---- N1: a note printed before a prompt (the locked-vault note) is not an outcome: closed at the prompt, Save is «cancelled»
{
  const note = "hw secret: the vault is locked: one unlock try (the master password comes from the Keychain)\n";
  const screens = {
    stored: ["Value for api-key (hidden; empty declines), then Enter: shop-ana\nValue for shop-ana (hidden), then Enter: \nstored shop-ana\nEnter to close: ", true],
    reason: ["hw secret: bw refused the write, so nothing was changed\nEnter to close: ", true],
    notePrompt: [`${note}Value for api-key (hidden; empty declines), then Enter: `, false],
    prompt: ["Value for api-key (hidden; empty declines), then Enter: shop-gen", false],
    empty: ["", false],
  };
  for (const [name, [screen, want]] of Object.entries(screens)) assert.equal(endedOnOutcome(screen), want, name);
  const w = world(screens.notePrompt[0]);
  const p = sheet(w, { saved: savedText });
  await tick();
  await closeDialog(w.hc, "t9");
  assert.deepEqual(await p, { state: "cancelled", text: "Give: cancelled, nothing changed." }, "a note before a prompt is not a failure");
  assert.ok(w.t.removed);
}

// ---- U1, as a class: a sheet closed from outside reports an outcome only when the command FINISHED (its screen ends on the «Enter to close:»
// pause `hw secret save` prints after its result); whatever lines come before it (notes, reasons, even `stored`), without it: «cancelled»
{
  const unlock = "hw secret: the vault is locked: one unlock try is running (the master password comes from the Keychain)\n";
  const closedOutside = async (screen, extra = { saved: savedText }) => {
    const w = world(screen);
    const p = sheet(w, extra);
    await tick();
    await closeDialog(w.hc, "t9");
    const out = await p;
    assert.ok(w.t.removed);
    return out;
  };
  const cancelledOut = { state: "cancelled", text: "Give: cancelled, nothing changed." };
  assert.deepEqual(await closedOutside(unlock), cancelledOut, "a note while the unlock try runs (no prompt yet) is not an outcome");
  assert.deepEqual(await closedOutside("hw secret: bw refused the write, so nothing was changed\n"), cancelledOut, "a reason with no pause: the command had not finished");
  assert.deepEqual(await closedOutside("Value for api-key (hidden; empty declines), then Enter: shop\nstored shop\n"), cancelledOut, "no pause yet");
  assert.deepEqual(
    await closedOutside("hw secret: bw refused the write, so nothing was changed\nEnter to close: "),
    { state: "failed", text: "Give: bw refused the write, so nothing was changed" },
    "a reason, then the pause: the command finished",
  );
  assert.equal(endedOnOutcome(unlock), false);
  assert.equal(endedOnOutcome("stored shop\n"), false);
  assert.equal(endedOnOutcome("hw secret: nothing stored\nEnter to close: "), true);
  assert.deepEqual(await closedOutside(unlock, { label: "Give" }), { state: "cancelled", text: "Give: cancelled, nothing changed." }, "Give follows the same rule");
}

console.log("ok - the sheet: a click beside or Escape ends and removes its terminal, says cancelled, never a bare exit code");
