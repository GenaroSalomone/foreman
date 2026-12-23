// Give and Look in the Cockpit (secure-channel-cockpit): a secret asked and a value left for the person. Run by setup/tests/1272.
// Four rules, each held by checks and by mutants of the mod that must turn them red:
//   1. Give and Look run only verbs.txt's argv, in a terminal and never through `exec` (the value stays in the pty);
//   2. a secret ask shows Give, never Reply, and a `read` ask says what the agent will see;
//   3. the Done confirm names the unseen `left` entries;
//   4. (cockpit-credenciales-ui) a value left offers Look, seen or not (its `c` copies), and a working or reported row offers
//      Give a value (named in the terminal), on its key icon when not queued.
// Plus the reader: a row whose ask kind it does not know is skipped, never the whole file dead.
// The mutants run the same checks over a copy of the mod's sources with one line changed; the checks on the real sources must pass.
import assert from "node:assert/strict";
import { copyFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const here = new URL(".", import.meta.url).pathname;
const verbsText = readFileSync(new URL("../../../cockpit/verbs.txt", import.meta.url), "utf8");
const fixture = JSON.parse(readFileSync(new URL("../../../cockpit/fixtures/fresh-secret-ask.json", import.meta.url), "utf8"));
const FILES = ["actions.js", "state.js", "label.js", "thrown.js", "dialog.js", "main.js"];

const secretAsk = (read, why) => ({ id: "p:t", project: "p", task: "t", pane: "w1:p2", attention: "ask", report: null, actions: { done: false, ruling: false },
  ask: { kind: "secret", seq: "1/3", state: "delivered", pending_reply: "/s/pending-reply-1", secret: { name: "api-key", read, ...(why === undefined ? {} : { why }) } }, left: [] });
const working = (left) => ({ id: "p:u", project: "p", task: "u", pane: "w1:p3", attention: "working", report: null, ask: null, actions: { done: false, ruling: false }, left, dispatched_at: 1, attention_since: null });
const left1 = [{ name: "db-pass", what: "the new staging password", at: "2026-12-02T10:00:00Z" }];

// Every check of the three rules over the modules in `dir`; the names of those that fail.
async function failures(dir, tag) {
  const load = (f) => import(`${pathToFileURL(join(dir, f)).href}?${tag}`);
  const { parseVerbs, offers, dispatch, ttyArgv, closeQuestion, queueOffers, cardOffers, vaultOffer, failureText } = await load("actions.js");
  const { parseState, queueTitle, waitingQueue, attentionParts } = await load("state.js");
  const main = readFileSync(join(dir, "main.js"), "utf8");
  const dialogSrc = readFileSync(join(dir, "dialog.js"), "utf8");
  const table = parseVerbs(verbsText);
  const failed = [];
  const check = async (name, f) => { try { await f(); } catch (e) { failed.push(`${name}: ${String(e.message).split("\n")[0]}`); } };

  await check("rule 1: verbs.txt marks the terminal verbs tty and no other", () => {
    assert.deepEqual(Object.keys(table).filter((v) => table[v].tty), ["secret-give", "secret-look", "secret-give-any", "vault-put"]);
    assert.equal(parseVerbs("x | hw a | confirm=no | stdin=no | tty=maybe"), null, "a fifth column that is not tty=yes is not the contract");
  });
  await check("rule 1: dispatch never runs a tty verb through exec", async () => {
    const calls = [];
    for (const verb of ["secret-give", "secret-look", "secret-give-any", "vault-put"]) {
      const r = await dispatch(table, verb, { project: "p", task: "t", name: "api-key", pane: "t1", run: "r" }, { bin: "/b" }, async (...a) => { calls.push(a); return { code: 0, stdout: "", stderr: "" }; });
      assert.equal(r.state, "refused", verb);
    }
    assert.deepEqual(calls, [], "exec was reached");
  });
  await check("rule 1: the terminal's argv is verbs.txt's, and nothing else", () => {
    assert.deepEqual(ttyArgv(table, "secret-give", { project: "p", task: "t", name: "api-key", multiline: false }, "/b").argv, ["/b/hw", "secret", "give", "p/t", "api-key"]);
    assert.deepEqual(ttyArgv(table, "secret-give", { project: "p", task: "t", name: "api-key", multiline: true }, "/b").argv, ["/b/hw", "secret", "give", "p/t", "api-key", "--multiline"]);
    assert.deepEqual(ttyArgv(table, "secret-look", { project: "p", task: "t", name: "db-pass", multiline: true }, "/b").argv, ["/b/hw", "secret", "look", "p/t", "db-pass"], "look has no flag to add");
    const spy = ttyArgv(table, "secret-give", { project: "p", task: "t", name: "api-key", value: "hunter2" }, "/b").argv;
    assert.ok(!spy.includes("hunter2"), "a value must have no way onto the argv");
    assert.match(ttyArgv(table, "receipt", { project: "p", task: "t" }, "/b").refused, /not a terminal verb/, "only a tty verb starts in a terminal");
    assert.match(ttyArgv(table, "secret-give", { project: "-p", task: "t", name: "n" }, "/b").refused, /option/, "a name read as an option is refused");
  });
  await check("rule 1: the sheet is a dialog around ONE terminal started with `hc run`, and exec is not in it", () => {
    const sheet = /\n  sheet\(r, o, inv, cx\) \{[\s\S]*?\n  \}\n/.exec(main)?.[0] ?? "";
    assert.ok(sheet !== "", "main.js has no sheet()");
    assert.match(sheet, /runSheet\(\{ hc, openOverlay: open, argv, label: o\.label, height, /);
    assert.match(sheet, /height = \{ "secret-look": 0\.5, "vault-put": 0\.4 \}\[o\.verb\] \?\? 0\.2/, "Give is a few rows (a name and a value), Look keeps room for the value, Save to vault asks four things");
    assert.doesNotMatch(sheet, /\bexec\b/, "the sheet reaches exec");
    assert.match(dialogSrc, /hc\(\["run", "--bg", "--json", "--no-notify", "--", \.\.\.argv\]\)/);
    assert.match(dialogSrc, /openOverlay\(\{ kind: "dialog", modal: false, /, "a modal dialog ignores a click beside it: the person is stuck in it");
    assert.match(dialogSrc, /content: \{ terminal: id \}/);
    assert.doesNotMatch(dialogSrc, /\bexec\b/, "the sheet reaches exec");
  });
  await check("rule 2: a secret ask offers Give and never Reply", () => {
    for (const read of [false, true]) assert.deepEqual(offers(secretAsk(read), table).map((o) => `${o.label}:${o.verb}`), ["Give:secret-give"]);
    assert.deepEqual(offers({ ...secretAsk(false), ask: { ...secretAsk(false).ask, secret: undefined } }, table), [], "no name: nothing to give");
  });
  await check("rule 2: only a read ask carries --multiline and says so", () => {
    assert.equal(offers(secretAsk(true), table)[0].params.multiline, true);
    assert.equal(offers(secretAsk(false), table)[0].params.multiline, false);
    const tag = main.indexOf("this.line(READ_SAYS");
    assert.ok(tag > 0, "the READ warning is not drawn in the queue");
    assert.match(main.slice(tag - 120, tag), /o\.params\.multiline === true/, "the warning is not tied to a read ask");
    const card = (r) => attentionParts(r, 0, Infinity, ).join(" · ");
    const row = (read) => ({ ...secretAsk(read), rulings_pending: { count: 0 }, report: null });
    assert.match(card(row(true)), /will READ it: enters its transcript/, "the card does not say it");
    assert.doesNotMatch(card(row(false)), /READ/, "a plain secret ask says it will be read");
  });
  await check("rule 2: the reason the agent gave is drawn under the name; a request without one still parses and offers Give", () => {
    assert.equal(offers(secretAsk(false, "token de servidor, solo envío"), table)[0].params.why, "token de servidor, solo envío");
    assert.equal(offers(secretAsk(false), table)[0].params.why, "", "no reason: an empty line, not 'undefined'");
    assert.match(main, /o\.verb === "secret-give" \? o\.params\.why :/, "the queue does not draw the reason of a Give");
    const doc = structuredClone(fixture);
    assert.ok(doc.rows.some((r) => typeof r.ask?.secret?.why === "string"), "the fixture carries a reason");
    assert.ok(parseState(JSON.stringify(doc)) !== null);
    const row = doc.rows.find((r) => r.ask?.secret);
    delete row.ask.secret.why;
    assert.ok(parseState(JSON.stringify(doc)) !== null, "a row without why must still validate");
    row.ask.secret.why = 7;
    assert.equal(parseState(JSON.stringify(doc)), null, "a mistyped why is the reader's dead file, like any field it reads");
  });
  await check("rule 2: a value left offers Look, one button per entry", () => {
    const two = [...left1, { name: "other", what: "", at: "" }];
    assert.deepEqual(offers({ ...working(two), attention: "idle" }, table).map((o) => `${o.label}:${o.params.name}`), ["Look:db-pass", "Look:other"]);
    assert.deepEqual(offers({ ...working([]), attention: "idle" }, table), []);
    const ruled = { ...working(left1), run: "run-1", task_n: 1, actions: { done: false, ruling: true } }; // hw says a ruling would queue: the table still offers it
    assert.deepEqual(offers(ruled, table).map((o) => o.verb), ["ruling", "secret-look", "secret-give-any"]);
    assert.deepEqual(queueOffers(ruled, table).map((o) => o.verb), ["secret-look", "secret-give-any"], "the queue entry of a value left offers no Rule");
    assert.deepEqual(queueOffers({ ...ruled, attention: "blocked" }, table).map((o) => o.verb), ["ruling", "secret-look"], "a blocked row keeps its Rule");
    assert.match(main, /const offered = .*queueOffers\(r, this\.verbs\)/, "the queue does not draw queueOffers");
    assert.match(main, /const \[give\] = cardOffers\(r, this\.verbs\)/, "a card does not draw cardOffers");
  });

  await check("rule 3: the Done confirm names the unseen left entries", () => {
    assert.equal(closeQuestion({ project: "p", task: "t" }), "Close p/t?");
    assert.equal(closeQuestion({ project: "p", task: "t", left: [...left1, { name: "b", what: "", at: "", seen: true }] }), "Close p/t? 1 left for you, unseen: db-pass", "a seen value is not unseen");
    assert.equal(closeQuestion({ project: "p", task: "t", left: left1 }), "Close p/t? 1 left for you, unseen: db-pass");
    assert.equal(closeQuestion({ project: "p", task: "t", left: [...left1, { name: "b", what: "", at: "" }] }), "Close p/t? 2 left for you, unseen: db-pass, b");
    assert.match(main, /child\(closeQuestion\(r\)\)/, "the confirm line is not closeQuestion's");
  });
  await check("rule 3: the queue counts a secret asked and a value left apart from the asks", () => {
    assert.equal(queueTitle([secretAsk(false)]), "1 secret asked");
    assert.equal(queueTitle([working(left1)]), "1 left for you");
    assert.equal(queueTitle([secretAsk(false), working(left1), { attention: "ask", ask: { kind: "ask" } }]), "1 ask to answer · 1 secret asked · 1 left for you");
    assert.deepEqual(waitingQueue([working(left1), working([]), secretAsk(true)]).map((r) => r.task).sort(), ["t", "u"], "a working row with a value left waits on the person");
  });

  await check("rule 4: a seen value stays offered, Look, and in the queue", () => {
    const seen = working([{ ...left1[0], seen: true }]);
    assert.deepEqual(offers(seen, table).filter((o) => o.params.name).map((o) => `${o.label}:${o.params.name}`), ["Look:db-pass"]);
    assert.deepEqual(waitingQueue([seen]).map((r) => r.task), ["u"], "a seen value left the queue, and its buttons with it");
    const doc = structuredClone(fixture);
    doc.rows[0].left = [{ ...left1[0], seen: true }];
    assert.ok(parseState(JSON.stringify(doc)) !== null, "a left entry with seen does not validate");
    doc.rows[0].left = [{ ...left1[0], seen: "yes" }];
    assert.equal(parseState(JSON.stringify(doc)), null, "a mistyped seen is the reader's dead file");
  });
  await check("rule 4: the sheet waits in slices under the app's 30 s cap on herdr.hc", () => {
    const waits = [...dialogSrc.matchAll(/"--timeout", "(\d+)"/g)].map((m) => Number(m[1]));
    assert.ok(waits.length === 1 && waits[0] < 30, `an hc wait over the app's 30 s cap on herdr.hc reports a dialog left open as failed: ${waits}`);
  });
  await check("rule 4: Give a value on a working or reported row, named in the terminal, on the row's key icon when not queued", () => {
    const give = (r) => offers(r, table).filter((o) => o.verb === "secret-give-any").map((o) => o.params);
    assert.deepEqual(give(working([])), [{ project: "p", task: "u" }]);
    assert.deepEqual(give({ ...working([]), attention: "report", actions: { done: true, ruling: false } }), [{ project: "p", task: "u" }]);
    for (const attention of ["idle", "blocked", "challenge"]) assert.deepEqual(give({ ...working([]), attention }), [], attention);
    assert.deepEqual(give(secretAsk(false)), [], "a secret asked has its own Give");
    assert.deepEqual(ttyArgv(table, "secret-give-any", { project: "p", task: "u" }, "/b").argv, ["/b/hw", "secret", "give", "p/u"], "no name: hw asks it");
    assert.deepEqual(cardOffers(working([]), table).map((o) => o.verb), ["secret-give-any"], "a working row out of the queue");
    assert.deepEqual(cardOffers(working(left1), table), [], "a queued row's buttons are in the queue, not twice");
    assert.deepEqual(cardOffers({ ...working([]), actions: { done: false, ruling: true } }, table).map((o) => o.verb), ["secret-give-any"], "the card adds no Rule");
    assert.match(main, /key: idle && give !== undefined \? \(\) => this\.keyIcon\(r, give, t, inv\) : null/, "the card's offer is not its key icon");
    assert.doesNotMatch(main, /\.bg\(t\.done\)/, "C paints a block in the signal color again: a card's Give would sit black on black");
  });

  await check("rule 5: Save to vault is the header's, on no row and no task, in a terminal with no parameter and no value on argv", () => {
    assert.equal(vaultOffer(null), null, "no table, no button");
    assert.equal(vaultOffer(parseVerbs("done | hw done <project> <task> | confirm=yes | stdin=no")), null, "a table without the verb offers nothing");
    assert.equal(vaultOffer(parseVerbs("vault-put | hw secret save | confirm=no | stdin=no")), null, "a vault-put that is not a terminal verb would run through exec: no button");
    const o = vaultOffer(table);
    assert.deepEqual([o.label, o.verb, o.params, o.tty], ["Save to vault", "vault-put", {}, true]);
    assert.deepEqual(ttyArgv(table, "vault-put", o.params, "/b").argv, ["/b/hw", "secret", "save"], "the item and the value are asked in the terminal, never on argv");
    for (const r of [working([]), working(left1), secretAsk(false), { ...working([]), attention: "report", actions: { done: true, ruling: true } }]) {
      assert.ok(!offers(r, table).some((x) => x.verb === "vault-put"), "a row offers Save to vault: it is on no row");
    }
    assert.match(main, /const o = vaultOffer\(this\.verbs\);/, "the filter row does not draw the Save to vault button");
    assert.match(main, /this\.verbButton\(VAULT, o, t, look, null, false, face\)/, "the button does not open the terminal sheet");
  });

  await check("rule 6: a failed sheet says the reason `hw secret` printed, in the button's words, never the verb id and never a value", () => {
    const core = readFileSync(new URL("../../../core/hw_secret.go", import.meta.url), "utf8");
    // the messages below are the ones the verb prints: if hw_secret.go stops printing them, this test says the stubs drifted
    for (const said of ["already exists: nothing was changed", "the vault is still locked (", "A person, once: secret-unlock --setup", "no terminal: a value is typed by a person at a terminal, never piped", "hw secret: %s\\n", "Enter to close: "]) assert.ok(core.includes(said), `core/hw_secret.go no longer prints «${said}»`);
    const locked = "hw secret: the vault is still locked (master password not unlocked today). A person, once: secret-unlock --setup";
    const wrapped = locked.replace(". A person", ".\nA person"); // the terminal wraps a long line: the reason runs to the end of the screen
    const screens = {
      locked: ["Item name (shown): ", locked, "Esc to cancel · Enter to confirm", "Enter to close: "],
      wrapped: ["", wrapped, "", "Enter to close: "],
      exists: ["Item name (shown): api-key", "Field of api-key (shown; empty = its password): ", "Value for api-key (hidden), then Enter: ", "hw secret: api-key already exists: nothing was changed", "Enter to close: "],
      cancelled: ["Item name (shown): ", "cancelled, nothing stored", "Enter to close: "],
    };
    const say = (k, label = "Save to vault") => failureText(label, screens[k].join("\n"));
    assert.equal(say("locked"), "Save to vault: the vault is still locked (master password not unlocked today). A person, once: secret-unlock --setup", "a locked vault says why and how to unlock it");
    assert.equal(say("wrapped"), say("locked"), "a reason wrapped over two screen lines is read whole");
    assert.equal(say("exists"), "Save to vault: api-key already exists: nothing was changed", "an item that exists says so");
    assert.equal(say("cancelled", "Give"), "Give: cancelled, nothing stored");
    for (const k of Object.keys(screens)) assert.doesNotMatch(say(k), /vault-put|exited|Enter to close|Esc to cancel/, `${k}: the verb id, the exit code or the prompt is shown`);
    // nothing printed by hw: the bare fact in the button's words, never the verb id
    const unsaid = "Look stopped without saying why. Try again; if it repeats, run “hw secret status” in a shell.";
    assert.equal(failureText("Look", ""), unsaid, "no exit code, no verb id: what to try");
    assert.equal(failureText("Look", undefined), unsaid);
    // a value on the screen is never read: the typed answers sit above the reason, and a Look's value has no `hw secret:` prefix
    const typed = ["Item name (shown): api-key", "Value for api-key (hidden), then Enter: ", "tr0ub4dor&3-the-value", "hw secret: no terminal: a value is typed by a person at a terminal, never piped"];
    assert.doesNotMatch(failureText("Save to vault", typed.join("\n")), /tr0ub4dor/, "a value above the reason is read");
    assert.doesNotMatch(failureText("Look", ["tr0ub4dor&3-the-value", "something else broke"].join("\n")), /tr0ub4dor/, "a screen without a reason is shown as is");
    assert.match(dialogSrc, /hc\(\["read", id, /, "the sheet does not read the ended terminal");
    assert.match(dialogSrc, /failureText\(label, screen\)/, "the failure is not said by failureText in the button's words");
    assert.doesNotMatch(dialogSrc, /\$\{o\.verb\}|exit_code\}/, "the sheet shows the verb's internal id or an exit code");
    assert.doesNotMatch(main, /a password or token for the vault, no task/, "the header hint is the long one that truncated");
  });

  await check("reader: a row whose ask kind it does not know is skipped, the file is not dead", () => {
    const doc = structuredClone(fixture);
    const n = doc.rows.length;
    doc.rows[0].ask = { ...doc.rows.find((r) => r.ask)?.ask, kind: "from-the-future" };
    doc.rows[0].attention = "ask";
    const s = parseState(JSON.stringify(doc));
    assert.ok(s !== null, "an unknown ask kind made the file dead");
    assert.equal(s.rows.length, n - 1);
    assert.ok(s.rows.some((r) => r.ask?.kind === "secret"), "the secret row it knows is still drawn");
    const broken = structuredClone(fixture);
    broken.rows[1].ctx = null;
    assert.equal(parseState(JSON.stringify(broken)), null, "another mistyped field still makes the file dead");
  });
  return failed;
}

// ---- the real sources, then each mutant: one line changed in a copy, and a check must go red ----
const MUTANTS = [
  ["actions.js", "  if (spec.tty) return { state: \"refused\"", "  if (false) return { state: \"refused\"", "dispatch lets a tty verb reach exec"],
  ["actions.js", "params[opt[1]] === true ?", "params[opt[1]] !== undefined ?", "--multiline added to every give"],
  ["actions.js", "  if (!spec?.tty) return { refused:", "  if (!spec) return { refused:", "any verb may start in a terminal"],
  ["actions.js", "row.attention === \"ask\" && ask?.kind === \"ask\" && hold !== null", "row.attention === \"ask\" && ask?.kind !== \"challenge\" && hold !== null", "a secret ask offers Reply"],
  ["actions.js", "multiline: ask.secret.read === true", "multiline: false", "a read ask is not marked"],
  ["actions.js", "!(o.verb === \"ruling\" && onlyLeft(row))", "true", "a value left also offers Rule"],
  ["actions.js", "why: ask.secret.why ?? \"\", ", "", "the reason of a secret ask is not carried to the row"],
  ["main.js", "o.verb === \"secret-give\" ? o.params.why :", "o.verb === \"secret-give\" ? \"\" :", "the reason is not drawn under the name"],
  ["actions.js", "for (const e of leftOf(row)) add(", "for (const e of []) add(", "a value left has no Look"],
  ["actions.js", "leftOf(row).filter((e) => e.seen !== true)", "leftOf(row)", "the Done confirm calls a seen value unseen"],
  ["actions.js", "if (row.attention === \"working\" || row.attention === \"report\") add(", "if (true) add(", "Give a value on every row"],
  ["actions.js", "(waitsOnPerson(row) ? [] :", "(false ? [] :", "a queued row's terminal verbs drawn twice"],
  ["dialog.js", "const said = failureText(label, screen);", "const said = `${label} exited ${w.exit_code}`;", "the sheet shows the bare exit code"],
  ["actions.js", "lines.slice(from).filter(", "lines.slice(from, from + 1).filter(", "a wrapped reason is cut at its first line"],
  ["actions.js", "/^(hw secret: |cancelled, )/.test(l)", "/./.test(l)", "the whole screen, typed answers included, is read as the reason"],
  ["dialog.js", "\"--timeout\", \"20\"", "\"--timeout\", \"120\"", "the sheet's wait outlives the app's 30 s hc cap"],
  ["main.js", "key: idle && give !== undefined ?", "key: false ?", "a working row out of the queue has no Give"],
  ["state.js", "(e.seen === undefined || typeof e.seen === \"boolean\")", "true", "a mistyped seen is read"],
  ["actions.js", "${left.length === 0 ? \"\" : ` ${left.length} left for you", "${true ? \"\" : ` ${left.length} left for you", "the Done confirm forgets what was left"],
  ["dialog.js", "hc([\"run\", \"--bg\", \"--json\", \"--no-notify\", \"--\", ...argv])", "exec(\"hc\", [\"run\", \"--bg\", \"--json\", \"--no-notify\", \"--\", ...argv])", "the sheet runs through exec"],
  ["dialog.js", "modal: false", "modal: true", "the dialog ignores a click beside it"],
  ["main.js", "this.line(READ_SAYS, t.done", "this.line(\"\", t.done", "a read ask does not say so in the queue"],
  ["state.js", "if (r.ask.secret?.read === true) parts.push(READ_SAYS);", "if (r.ask.secret?.read !== true) parts.push(READ_SAYS);", "the card says it for the wrong ask"],
  ["main.js", "child(closeQuestion(r))", "child(`Close ${r.project}/${r.task}?`)", "the confirm line is the plain one"],
  ["state.js", "n((r) => r.attention === \"ask\" && r.ask?.kind !== \"secret\")", "n((r) => r.attention === \"ask\")", "the queue counts a secret as an ask"],
  ["state.js", "waits(r) || leftOf(r).length > 0", "waits(r)", "a value left does not reach the queue"],
  ["actions.js", "return spec?.tty ?", "return spec ?", "Save to vault is offered for a verb that is not a terminal's"],
  ["actions.js", "verb: \"vault-put\", params: {},", "verb: \"vault-put\", params: { value: \"x\" },", "Save to vault carries a parameter"],
  ["main.js", "const o = vaultOffer(this.verbs);", "const o = null;", "the header has no Save to vault"],
  ["main.js", "this.verbButton(VAULT, o, t, look, null, false, face)", "this.begin(VAULT, o, null, cx)", "Save to vault does not open the sheet"],
  ["state.js", "const rows = s.rows.filter((r) => !(", "const rows = s.rows.filter((r) => (", "the reader keeps the row with an unknown ask kind"],
];

const real = await failures(here, "real");
assert.deepEqual(real, [], `the checks fail on the mod itself:\n${real.join("\n")}`);
console.log("ok - Give and Look: the three rules and the reader hold on the mod's sources");

const dir = mkdtempSync(join(tmpdir(), "cockpit-secret-"));
try {
  let i = 0;
  for (const [file, from, to, what] of MUTANTS) {
    for (const f of FILES) copyFileSync(join(here, f), join(dir, f));
    const src = readFileSync(join(dir, file), "utf8");
    assert.equal(src.split(from).length - 1, 1, `mutant "${what}": its anchor is not in ${file} exactly once`);
    writeFileSync(join(dir, file), src.replace(from, () => to));
    const red = await failures(dir, `m${i++}`);
    assert.ok(red.length > 0, `mutant survived: ${what}`);
  }
} finally {
  rmSync(dir, { recursive: true, force: true });
}
console.log(`ok - ${MUTANTS.length} mutants of the mod, each turns a check red`);
