// The Cockpit's buttons: which verb a queue row offers, the argv that verb runs, and what its outcome says.
// Pure (actions.test.mjs): `exec` is handed in, nothing here imports the app.
//
// The verb table is cockpit/verbs.txt (contract v1) read at run time (`parseVerbs`): there is no second copy of
// it in this file. A verb the file does not list is not callable. The app's exec runs no shell and has no stdin,
// so the text a person types is ONE argv word that replaces the template's last, lone `-` (the contract's header
// comment says so); a word that would be read as a flag is refused, never rewritten.
import { leftOf, onlyLeft, scrub, waitsOnPerson } from "./state.js";
import { thrown } from "./thrown.js";

// A command that finishes within this is a verb; `hw done` verifies and merges nothing, but channel-send may wait
// ~95 s for a lock and ~90 s for the idle gate (core/channel_send_help.txt): never cut it sooner than the app allows.
export const VERB_TIMEOUT_MS = 600000;

// Four columns; a fifth, `tty=yes`, marks a verb that runs in a terminal sheet and never through `exec` (the value a person
// types stays in the pty). The Claude cockpit mod's table (hooks/verbs.ts) is not read from this file, so it has no parser to
// widen and no tty verb; test 802 compares only the four-column verbs.
// verbs.txt's text → { verb: { argv: ["hw","done","<project>","<task>"], confirm: bool, text: bool, tty: bool } }, or null
// when the file is not the contract (no verbs, a malformed line): the buttons are then off, never guessed.
export function parseVerbs(text) {
  if (typeof text !== "string") return null;
  const table = {};
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (line === "" || line.startsWith("#")) continue;
    const cols = line.split(" | ").map((c) => c.trim());
    const [verb, template, confirm, stdin, tty] = cols;
    if (cols.length < 4 || cols.length > 5 || (tty !== undefined && tty !== "tty=yes")) return null;
    if (!/^[a-z][a-z-]*$/.test(verb) || template === "" || !/^(hw|channel-send)\s/.test(template) || !/^confirm=(yes|no)$/.test(confirm) || !/^stdin=(no|text)$/.test(stdin)) return null;
    const argv = template.split(/\s+/);
    const text_ = stdin === "stdin=text";
    if (text_ && argv[argv.length - 1] !== "-") return null; // the lone `-` is where the text goes
    // An older file can still serve other verbs, but its address-only Rule is unsafe.
    if (verb === "ruling" && argv[argv.indexOf("--expect-task") + 1] !== "<expected_task>") continue;
    table[verb] = { argv, confirm: confirm === "confirm=yes", text: text_, tty: tty !== undefined };
  }
  return Object.keys(table).length === 0 ? null : table;
}

// The table and, when there is none, WHY: a file the app could not read (`text` null) is not a file that read as no table.
// The second says the running mod is older than the file's format when it is the mod that is stale, so it names the reload.
export function verbsStatus(path, text) {
  if (typeof text !== "string") return { table: null, problem: `buttons off: the app could not read ${path} (missing, or outside the folders a mod may read)` };
  const table = parseVerbs(text);
  return table === null
    ? { table, problem: `buttons off: ${path} was read but is not a verb table this mod accepts (a malformed line, or a mod loaded before the file's format changed: reload the app)` }
    : { table, problem: null };
}

// What a row offers: [{ id, label, verb, params, text, confirm }], only verbs the table lists. A reply needs the hold
// file hw wrote for that ask (`ask.pending_reply`, null when none is valid); `ruling` only where hw says it would queue.
export function offers(row, table) {
  if (table === null || table === undefined) return [];
  const out = [];
  const add = (label, verb, params) => {
    const spec = table[verb];
    if (spec) out.push({ id: verb, label, verb, params, text: spec.text, confirm: spec.confirm, tty: spec.tty });
  };
  const ask = row.ask ?? null;
  const hold = ask !== null && typeof ask.pending_reply === "string" && ask.pending_reply !== "" ? ask.pending_reply : null;
  const route = ask?.route === "hc" ? "hc" : "herdr"; // the word channel-send takes first; a writer older than the field says herdr
  if (row.attention === "ask" && ask?.kind === "ask" && hold !== null) add("Reply", "reply", { pane: row.pane, pending_reply: hold, route });
  if (row.attention === "challenge" && ask?.kind === "challenge" && hold !== null) add("Rule", "challenge-reply", { pane: row.pane, pending_reply: hold, route });
  if (row.attention !== "ask" && row.attention !== "challenge" && row.actions?.ruling === true &&
      typeof row.run === "string" && row.run && Number.isSafeInteger(row.task_n) && row.task_n > 0) {
    add("Rule", "ruling", { pane: row.pane, expected_task: `${row.run}/${row.task_n}` });
  }
  if (row.attention === "report" && row.actions?.done === true) add("Done", "done", { project: row.project, task: row.task });
  // A value is given or looked at in a terminal, by name: the name is all the row carries.
  if (row.attention === "ask" && ask?.kind === "secret" && ask.secret) add("Give", "secret-give", { project: row.project, task: row.task, name: ask.secret.name, why: ask.secret.why ?? "", multiline: ask.secret.read === true });
  for (const e of leftOf(row)) add("Look", "secret-look", { project: row.project, task: row.task, name: e.name }); // `c` in its terminal copies
  // A value the person gives unasked, named in the terminal: any row the executor still answers for.
  if (row.attention === "working" || row.attention === "report") add("Give a value", "secret-give-any", { project: row.project, task: row.task });
  return out;
}

// Save to vault: a durable value stored in Bitwarden, on no row and no task. The cockpit's header offers it; the item and the value
// are typed in the terminal. null when the table has no such terminal verb.
export const vaultOffer = (table) => {
  const spec = table?.["vault-put"];
  return spec?.tty ? { id: "vault-put", label: "Save to vault", verb: "vault-put", params: {}, text: spec.text, confirm: spec.confirm, tty: true } : null;
};

// What a row's card offers under it when the row is not in the queue (the queue entry carries its buttons): its terminal verbs.
export const cardOffers = (row, table) => (waitsOnPerson(row) ? [] : offers(row, table).filter((o) => o.tty));

// What a queue entry offers: never Done (it lives on the lane list's `reported` row, behind its confirm), and a row that is
// in the queue only for a value left for the person (it is still working) offers Look, not the Rule a working executor also
// gets: the queue lists what waits on the person.
export const queueOffers = (row, table) => offers(row, table).filter((o) => o.verb !== "done" && !(o.verb === "ruling" && onlyLeft(row)));

// The argv a verb runs: the template with every `<name>` (a word, or inside one: `<project>/<task>`) replaced by exactly
// one element of `params`, a `[--flag]` word kept only when `params.flag` is true, and for a verb that takes text, the
// text as the ONE last element in place of the lone `-`. Throws on a missing parameter.
export function argvOf(spec, params, text) {
  const argv = spec.argv.flatMap((w) => {
    const opt = /^\[--([a-z]+)\]$/.exec(w);
    if (opt !== null) return params[opt[1]] === true ? [`--${opt[1]}`] : [];
    return [w.replace(/<([a-z_]+)>/g, (_m, name) => {
      const v = params[name];
      if (typeof v !== "string" || v === "") throw new Error(`the row has no ${name}`);
      if (v.startsWith("-")) throw new Error(`the row's ${name} begins with “-” and would be read as an option`); // a state file is read, not created here
      return v;
    })];
  });
  if (spec.text) argv[argv.length - 1] = text;
  return argv;
}

// The argv a tty verb starts in a terminal: verbs.txt's own argv, `hw` at the brain's bin/ like `dispatch`'s. Never run
// through exec: the host (main.js) starts it with `hc run`. { argv } or { refused } with the reason.
export function ttyArgv(table, verb, params, bin = null) {
  const spec = table?.[verb];
  if (!spec?.tty) return { refused: "Not run: that action is not a terminal verb of cockpit/verbs.txt." };
  try {
    const argv = argvOf(spec, params, null);
    return { argv: bin ? [`${bin}/${argv[0]}`, ...argv.slice(1)] : argv };
  } catch (e) {
    return { refused: `Not run: ${e.message}.` };
  }
}

// The lines a Give / Look / Save terminal draws around what `hw secret` says: never part of an outcome.
const SHEET_CHROME = /^(Esc to cancel|Enter to close:)/;

// Why a terminal verb ended non-zero, in the words `hw secret` printed for it (and the action it names, e.g. unlocking the
// vault): the ended terminal's screen from its last `hw secret: …` (or `cancelled, …`) line to the end, minus the prompt lines.
// Only those lines are taken: the prompts above them are never read, and a message never carries the value. Nothing
// recognisable: that, and what to try, in the button's words, never the verb's internal id or an exit code.
export function failureText(label, screen) {
  const lines = String(screen ?? "").split("\n").map((l) => l.trim());
  let from = -1;
  lines.forEach((l, i) => { if (/^(hw secret: |cancelled, )/.test(l)) from = i; });
  const why = from < 0 ? "" : lines.slice(from).filter((l) => l !== "" && !SHEET_CHROME.test(l)).join(" ").replace(/^hw secret: /, "");
  return why !== "" ? `${label}: ${scrub(why)}` : `${label} stopped without saying why. Try again; if it repeats, run “hw secret status” in a shell.`;
}

// What Done asks: the close, and any value left for the person that nobody has looked at (it goes with the task).
export function closeQuestion(row) {
  const left = leftOf(row).filter((e) => e.seen !== true);
  return `Close ${row.project}/${row.task}?${left.length === 0 ? "" : ` ${left.length} left for you, unseen: ${left.map((e) => scrub(e.name)).join(", ")}`}`;
}

// Why this text cannot be sent as it is, or null. `hw ruling` reads any word beginning with `-` as an option
// ("unknown option"), channel-send only a lone `-` (its message slot is positional: it means "read stdin", and the
// app has none). Measured against core/t3_ruling.go and core/channel_send.go; the message names what to change.
export function textRefusal(spec, text) {
  if (typeof text !== "string" || text.trim() === "") return "Nothing to send: the text is empty.";
  if (spec.argv[0] === "hw" && text.startsWith("-")) return "Not sent: hw reads a text that begins with “-” as an option. Start it with a word.";
  if (text === "-") return "Not sent: a lone “-” means “read stdin” to channel-send. Write a word.";
  return null;
}

// Where `hw` and `channel-send` are: the `bin/` beside the `cockpit/` folder of verbs.txt (`<brain>/cockpit/verbs.txt` →
// `<brain>/bin`), or null when the path is not that shape. The app's exec resolves a bare name on the PATH of the LOGIN
// shell it starts, and the brain's `bin/` is put on it by `.zshrc` (interactive only): measured 2026-11-12 `zsh -l -c 'command -v hw'`
// prints nothing, so every verb died with «cannot run hw: No such file or directory». The path is the brain's own, never the PATH.
export const binDirOf = (verbsPath) => (typeof verbsPath === "string" && /\/cockpit\/verbs\.txt$/.test(verbsPath) ? verbsPath.replace(/\/cockpit\/verbs\.txt$/, "/bin") : null);

const tail = (r) => String(r.stderr || r.stdout || "").trim();

// Runs one verb. Returns { state, text } and calls exec only when every guard passed:
//   refused  nothing ran (unconfirmed, no text, a flag-like text, a row without what the argv needs);
//   sent     exit 0 — the card is NOT cleared: only the next state read says the change happened (`settled`);
//   unknown  the call was cut off in flight (handoff.js's `thrown`), or channel-send's exit 5: it may have landed;
//   failed   any other exit, shown verbatim; the row stays.
export async function dispatch(table, verb, params, { text = null, confirmed = false, bin = null } = {}, exec) {
  const spec = table?.[verb];
  if (!spec) return { state: "refused", text: `Not sent: “${verb}” is not a verb of cockpit/verbs.txt.` };
  if (spec.tty) return { state: "refused", text: `Not run: “${verb}” runs in a terminal, never through exec.` };
  if (spec.confirm && confirmed !== true) return { state: "refused", text: "Not run: it needs a confirmation." };
  if (spec.text) {
    const why = textRefusal(spec, text);
    if (why !== null) return { state: "refused", text: why };
  }
  let argv;
  try {
    argv = argvOf(spec, params, text);
  } catch (e) {
    return { state: "refused", text: `Not run: ${e.message}.` };
  }
  let r;
  try {
    r = await exec(bin ? `${bin}/${argv[0]}` : argv[0], argv.slice(1), { timeout: VERB_TIMEOUT_MS }); // argv[0] stays the bare name in every message
  } catch (e) {
    return thrown(e);
  }
  if (r.code === 0) return { state: "sent", text: "Sent. Waiting for the next state read.", out: String(r.stdout ?? "") };
  const says = tail(r);
  const shown = says === "" ? `exit ${r.code}` : says;
  if (r.code === 5 && argv[0] === "channel-send") return { state: "unknown", text: `Unknown (exit 5): ${shown}` };
  return { state: "failed", text: `${argv[0]} ${argv[1] ?? ""} exited ${r.code}: ${shown}` };
}

// Has the next state read shown the change? `before` is what the row held when the verb ran; a row that is gone, or
// that now waits on something else, settles it. The same ask (same attention and seq) is still unanswered.
export const snapshot = (row) => ({ attention: row.attention, seq: row.ask?.seq ?? null, report: row.report?.at ?? null, queued: row.rulings_pending?.count ?? 0 });
export function settled(before, row) {
  if (row === undefined || row === null) return true;
  const now = snapshot(row);
  return now.attention !== before.attention || now.seq !== before.seq || now.report !== before.report || now.queued !== before.queued;
}

// Whether a row's button state is finished with: its row is gone from a live file; it waits (`sent`) and the state now shows the
// change; or it holds a field or question for a verb the row no longer offers (it moved from blocked to ask, a hold went stale),
// which would draw nothing and no button. The row is checked first: a gone row offers nothing to ask.
export function forgettable(act, row, table) {
  if (row === undefined || row === null) return true;
  if (act.mode === "sent") return settled(act.before, row);
  return (act.mode === "compose" || act.mode === "confirm") && !offers(row, table).some((o) => o.id === act.verb);
}
