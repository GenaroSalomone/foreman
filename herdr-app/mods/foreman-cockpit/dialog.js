// The terminal sheet of Give / Look, without the app: `hc` and `openOverlay` are handed in, so plain node runs it
// (dialog.test.mjs). The overlay's layout carries a small guard block (the cockpit mod in `props.dialog` mode) whose `close` the app calls when the
// overlay goes. A vault Give gets Escape, not a kill: the terminal's prompt owns cancellation and a submitted answer keeps
// running. `runSheet` reads and removes a vault terminal only after it ends.
import { failureText } from "./actions.js";
import { lastOf, scrub } from "./state.js";

export const DIALOG_HINT = "Click outside to close"; // the verb prints its own keys (Esc, Enter); this is the one way out they do not name
const GUARD_PX = 24;

// The overlay's layout: the terminal, and under it the guard block (it draws DIALOG_HINT and handles close).
export const dialogLayout = (id, save = false) => ({
  type: "column",
  children: [
    { type: "block", content: { terminal: id } },
    { type: "block", size: { px: GUARD_PX }, content: { mod: "foreman-cockpit", props: { dialog: id, save } } },
  ],
});

// The guard and the panel share the module, but the app can cut off work in the guard's close hook after 250 ms.
// Wake the sheet owner and let it deliver Escape: ordered with Enter in the tty, it cannot interrupt a submitted save.
const dismissSave = new Map();
export const closeDialog = (hc, id, save = false) => save ? dismissSave.get(id)?.() : hc(["kill", id]).catch(() => null);

async function cancelSave(hc, id, onFailure) {
  const escape = () => hc(["keys", id, "esc"]).then((r) => r.code === 0, () => false);
  if (!dismissSave.has(id) || await escape()) return;
  if (!dismissSave.has(id) || await escape()) return;
  if (dismissSave.has(id)) onFailure();
}

// Give to a vault request reports only the named outcome.
export function savedText(screen) {
  const lines = String(screen ?? "").split("\n").map((l) => l.trim()).join("\n");
  const m = lines.match(/^(stored|replaced) (\S+)$/m);
  if (m === null) return scrub(lines.match(/^\S+ was declined$/m)?.[0] ?? "");
  return m[1] === "stored" ? `Saved ${scrub(m[2])} to the vault.` : `Replaced ${scrub(m[2])} in the vault.`;
}

const cancelled = (label) => ({ state: "cancelled", text: `${label}: cancelled, nothing changed.` });

// Starts the verb's argv in ONE terminal, shows it in a dialog a click beside closes, waits for it to end and says how it ended:
//   { state: "done", text }        exit 0 (`text` is `saved(screen)` when `saved` is given, else "");
//   { state: "cancelled", text }   Give/Look was ended from outside, or the verb said «cancelled, …»;
//   { state: "failed", text }      anything else, in words and never the verb id or a bare exit code.
// A vault wait keeps observing after dismissal, but repeated failures leave the outcome unknown.
export async function runSheet({ hc, openOverlay, argv, label, height, saved = null, pause, onCancelFailure }) {
  let id = null;
  let why = "";
  try {
    const started = await hc(["run", "--bg", "--json", "--no-notify", "--", ...argv]);
    id = started.code === 0 ? JSON.parse(started.stdout).address : null;
    why = lastOf(started.stderr || started.stdout, 300);
  } catch (e) {
    why = lastOf(e?.message ?? e, 300);
  }
  if (typeof id !== "string") return { state: "failed", text: `${label} could not open its terminal: ${why || "hc gave no reason"}.` };
  let shown = false;
  let w;
  try {
    let dismissed = false;
    if (saved !== null) {
      const closed = new Promise((resolve) => dismissSave.set(id, () => { dismissed = true; resolve(); }));
      void closed.then(() => cancelSave(hc, id, () => onCancelFailure?.({ state: "failed",
        text: `${label}: could not send Escape. The save is still running.` })));
    }
    openOverlay({ kind: "dialog", modal: false, width: 0.5, height, layout: dialogLayout(id, saved !== null) });
    shown = true;
    // Wait below the app's 30 s cap. A healthy timeout still observes the terminal; a failed wait does not.
    let failures = 0;
    for (;;) {
      try {
        const r = await hc(["wait", id, "--json", "--timeout", "20"]);
        if (saved !== null && r.code !== 0 && /\bterminal (?:not found|does not exist)\b/i.test(`${r.stderr}\n${r.stdout}`)) break;
        const status = JSON.parse(r.stdout);
        if (r.code === 0 && status?.ended === true) { w = status; break; }
        if (r.code === 0 && status?.reason === "timeout") { failures = 0; continue; }
        if (saved === null) return { state: "done", text: "" };
      } catch (e) {
        if (saved === null) throw e;
      }
      if (dismissed && ++failures === 3) break;
      await pause(); // transport errors can return immediately; don't spin
    }
    if (w === undefined) return { state: "failed", text: `${label}: the result is unknown. Check whether the value arrived before giving it again.` };
    dismissSave.delete(id);
    const outside = w.exit_code === null && w.signal != null; // ended from outside: a click beside, Escape
    // Give and Look end the moment they have an outcome (no pause), so a kill came before it; Look's screen holds its value: never read
    if (saved === null && (outside || w.exit_code === 0)) return outside ? cancelled(label) : { state: "done", text: "" };
    // A successful write is not successful delivery: only exit 0 makes the stored line a successful outcome.
    const screen = await hc(["read", id, "--lines", "40"]).then((r) => r.stdout, () => "");
    // Between prompts the tty may echo Escape as ^[ just before the outcome on the same line.
    const outcome = saved === null ? screen : screen.replace(/^(?:\^\[)+/gm, "");
    if (w.exit_code === 0) return { state: "done", text: saved(outcome) };
    const said = failureText(label, outcome);
    return /^[^:]*: cancelled, /.test(said) ? { state: "cancelled", text: said } : { state: "failed", text: said };
  } catch (e) {
    return { state: "failed", text: `${label}: ${lastOf(e?.message ?? e, 300)}` };
  } finally {
    dismissSave.delete(id);
    if (!shown || saved === null) await closeDialog(hc, id); // an unopened sheet cannot have a submitted answer
    if (!shown || saved === null || w !== undefined) await hc(["rm", id]).catch(() => null);
  }
}
