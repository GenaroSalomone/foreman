// The terminal sheet of Give / Look / Save to vault, without the app: `hc` and `openOverlay` are handed in, so plain node runs it
// (dialog.test.mjs). A person may close the sheet by a click beside it or by Escape, so its terminal must not outlive it: the
// overlay's own layout carries a small guard block (the cockpit mod in `props.dialog` mode) whose `close` the app calls when the
// overlay goes, however it went; `closeDialog` ends the terminal there. `runSheet` then sees the terminal end, says «cancelled» (not a
// failure) and removes it, on every path. The value is typed in the pty: nothing here reads a screen but an ended one's, and only
// for the lines `hw secret` prints.
import { failureText } from "./actions.js";
import { lastOf, scrub } from "./state.js";

export const DIALOG_HINT = "Click outside to close"; // the verb prints its own keys (Esc, Enter); this is the one way out they do not name
const GUARD_PX = 24;

// The overlay's layout: the terminal, and under it the guard block (it draws DIALOG_HINT and ends the terminal on close).
export const dialogLayout = (id) => ({
  type: "column",
  children: [
    { type: "block", content: { terminal: id } },
    { type: "block", size: { px: GUARD_PX }, content: { mod: "foreman-cockpit", props: { dialog: id } } },
  ],
});

// What the app calls when the overlay goes (a click beside it, Escape, or the terminal's own end): end the program. A terminal that
// has already ended refuses; that is fine.
export const closeDialog = (hc, id) => hc(["kill", id]).catch(() => null);

// Save to vault's own success line, from what `hw secret save` printed last: `stored <item>` / `replaced <item>`. The item is typed shown.
export function savedText(screen) {
  const m = String(screen ?? "").split("\n").map((l) => l.trim()).join("\n").match(/^(stored|replaced) (\S+)$/m);
  if (m === null) return "";
  return m[1] === "stored" ? `Saved ${scrub(m[2])} to the vault.` : `Replaced ${scrub(m[2])} in the vault.`;
}

// Whether the command had finished: `hw secret save` prints its result and then waits on «Enter to close:», so a screen that ends on
// that pause is complete, and its outcome (`stored <item>`, a reason, `cancelled, …`) can be read. Any other screen — a prompt, a note
// before one, a note while the unlock try runs, even a reason — is a command still running: its lines are not an outcome.
export const endedOnOutcome = (screen) => {
  const last = String(screen ?? "").split("\n").map((l) => l.trim()).filter((l) => l !== "").pop();
  return last !== undefined && /^Enter to close:/.test(last);
};

const cancelled = (label) => ({ state: "cancelled", text: `${label}: cancelled, nothing changed.` });

// Starts the verb's argv in ONE terminal, shows it in a dialog a click beside closes, waits for it to end and says how it ended:
//   { state: "done", text }        exit 0 (`text` is `saved(screen)` when `saved` is given, else "");
//   { state: "cancelled", text }   the terminal was ended from outside (a click beside, Escape) before it said how it ended, or `hw`
//                                  said «cancelled, …»; a Save killed on its «Enter to close:» pause says its outcome instead;
//   { state: "failed", text }      anything else, in words and never the verb id or a bare exit code.
// The terminal is always ended and removed before this returns.
export async function runSheet({ hc, openOverlay, argv, label, height, saved = null }) {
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
  try {
    openOverlay({ kind: "dialog", modal: false, width: 0.5, height, layout: dialogLayout(id) });
    let w;
    // 20 s per wait: the app stops an `herdr.hc` call at 30 s (measured 2026-12-03: a Give typed after 30 s said «hc took longer
    // than 30 s and was stopped» though the value was stored), and a person may keep the dialog open longer than that
    do w = JSON.parse((await hc(["wait", id, "--json", "--timeout", "20"])).stdout); while (w.reason === "timeout"); // anything else ends the wait: no spin
    if (!w.ended) return { state: "done", text: "" };
    const outside = w.exit_code === null && w.signal != null; // ended from outside: a click beside, Escape
    // Give and Look end the moment they have an outcome (no pause), so a kill came before it; Look's screen holds its value: never read
    if (saved === null && (outside || w.exit_code === 0)) return outside ? cancelled(label) : { state: "done", text: "" };
    // the dialog closed with the terminal, but `hc read` still prints an ended terminal's screen: it has the outcome. Save waits on
    // «Enter to close:» after it printed one, so a click beside lands there: classify the screen first, «cancelled» when the command had not finished
    const screen = await hc(["read", id, "--lines", "40"]).then((r) => r.stdout, () => "");
    if (w.exit_code === 0) return { state: "done", text: saved(screen) };
    if (outside && !endedOnOutcome(screen)) return cancelled(label); // no pause on screen: it had not finished, whatever lines it printed
    const stored = outside ? saved(screen) : "";
    if (stored !== "") return { state: "done", text: stored };
    const said = failureText(label, screen);
    return /^[^:]*: cancelled, /.test(said) ? { state: "cancelled", text: said } : { state: "failed", text: said };
  } catch (e) {
    return { state: "failed", text: `${label}: ${lastOf(e?.message ?? e, 300)}` };
  } finally {
    await closeDialog(hc, id); // no orphan waiting on /dev/tty, whichever way it ended
    await hc(["rm", id]).catch(() => null);
  }
}
