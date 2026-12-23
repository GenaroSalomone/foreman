// The Cockpit's buttons (actions.js): the verb, the argv from cockpit/verbs.txt, the text as ONE argv word (the app's exec
// has no stdin), the confirmation `done` asks for, and what each outcome says. Run by setup/tests/1272.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { argvOf, binDirOf, dispatch, forgettable, offers, parseVerbs, queueOffers, settled, snapshot, textRefusal, verbsStatus } from "./actions.js";

const verbsText = readFileSync(new URL("../../../cockpit/verbs.txt", import.meta.url), "utf8");
const table = parseVerbs(verbsText);
assert.ok(table, "cockpit/verbs.txt parses");

// Records what the app's exec would be asked: the command, the argv, the options. Resolves like a real run.
const rec = (result = { code: 0, stdout: "", stderr: "" }) => {
  const calls = [];
  const exec = async (cmd, args, opts) => { calls.push({ cmd, args, opts }); if (result instanceof Error) throw result; return result; };
  return { calls, exec };
};
const item = async (name, f) => { await f(); console.log(`ok - ${name}`); };

const ask = { id: "p:t", project: "p", task: "t", pane: "w1:p2", run: "run-1", task_n: 1, attention: "ask", report: null, actions: { done: false, ruling: false },
  ask: { kind: "ask", seq: "1", state: "delivered", pending_reply: "/s/pending-reply-1" } };
const challenge = { ...ask, attention: "challenge", ask: { ...ask.ask, kind: "challenge" } };
const report = { ...ask, attention: "report", ask: null, report: { status: "done", state: "delivered", at: 5, summary: "x" }, actions: { done: true, ruling: false } };

await item("the table is read from verbs.txt: the verbs and their attributes", () => {
  for (const v of ["done", "ruling", "reply", "challenge-reply", "receipt", "preflight"]) assert.ok(table[v], v);
  assert.equal(table.done.confirm, true);
  assert.equal(table.reply.confirm, false);
  assert.equal(table.reply.text, true);
  assert.equal(table.done.text, false);
  assert.equal(parseVerbs("nonsense"), null);
  assert.equal(parseVerbs("# only a comment\n"), null);
  assert.equal(parseVerbs("ruling | hw ruling <pane> | confirm=no | stdin=text"), null, "a text verb must end in the lone `-`");
});

await item("rows offer exactly the verbs they can run: ask → Reply, challenge → Rule, report → Done", () => {
  const of = (r) => offers(r, table).map((o) => `${o.label}:${o.verb}`);
  assert.deepEqual(of(ask), ["Reply:reply"]);
  assert.deepEqual(of(challenge), ["Rule:challenge-reply"]);
  assert.deepEqual(of(report), ["Done:done", "Give a value:secret-give-any"]);
  assert.deepEqual(of({ ...ask, ask: { ...ask.ask, pending_reply: null } }), [], "no valid hold: no reply button");
  assert.deepEqual(of({ ...report, actions: { done: false, ruling: false } }), ["Give a value:secret-give-any"], "hw says done would be refused: no Done");
  assert.deepEqual(of({ ...ask, attention: "working", ask: null, actions: { done: false, ruling: true } }), ["Rule:ruling", "Give a value:secret-give-any"]);
  assert.deepEqual(offers(ask, null), [], "no table, no buttons");
  assert.deepEqual(offers(ask, { receipt: table.receipt }), [], "a verb the file does not list is not callable");
});

await item("Done lives on the lane list's reported row, never in the queue", () => {
  const und = { ...report, report: { ...report.report, state: "undelivered" } }; // an undelivered report is still in the queue
  for (const r of [report, und]) {
    assert.ok(offers(r, table).some((o) => o.verb === "done"), "the row still offers Done");
    assert.ok(!queueOffers(r, table).some((o) => o.verb === "done"), "the queue entry draws no Done");
  }
  assert.deepEqual(queueOffers(challenge, table).map((o) => o.verb), ["challenge-reply"], "the other verbs stay in the queue");
  const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
  assert.match(main, /offers\(r, this\.verbs\)\.find\(\(o\) => o\.verb === "done"\)/, "the lane list's row does not draw its Done");
});

await item("Reply runs verbs.txt's argv, with the text as ONE last argv word and no stdin", async () => {
  const text = "use `rg` and $HOME;\nsecond line   (two  spaces)";
  const { calls, exec } = rec();
  const out = await dispatch(table, "reply", { pane: "w1:p2", pending_reply: "/s/pending-reply-1", route: "herdr" }, { text }, exec);
  assert.equal(out.state, "sent");
  assert.equal(calls.length, 1);
  assert.equal(calls[0].cmd, "channel-send");
  assert.deepEqual(calls[0].args, ["--report", "--reply-hold", "/s/pending-reply-1", "herdr", "w1:p2", "-", text]);
  assert.equal(calls[0].args.at(-1), text, "the whole text is one word, newlines and spaces intact");
  assert.ok(!("stdin" in calls[0].opts), "the app's exec takes no stdin");
  assert.equal(calls[0].args.filter((a) => a === text).length, 1);
  // the template really says `- -`: the endpoint stays, only the message slot is the text
  assert.deepEqual(table.reply.argv.slice(-2), ["-", "-"]);
});

await item("under the app's core (hc route) Reply and Rule name `hc` and the terminal, as the row's ask.route says", async () => {
  const hcAsk = { ...ask, pane: "t5", ask: { ...ask.ask, route: "hc" } };
  const hcChallenge = { ...hcAsk, attention: "challenge", ask: { ...hcAsk.ask, kind: "challenge" } };
  for (const [row, verb, flag] of [[hcAsk, "reply", "--report"], [hcChallenge, "challenge-reply", "--ruling"]]) {
    const [offer] = offers(row, table);
    assert.equal(offer.verb, verb);
    const r = rec();
    await dispatch(table, offer.verb, offer.params, { text: "go on" }, r.exec);
    assert.deepEqual([r.calls[0].cmd, ...r.calls[0].args], ["channel-send", flag, "--reply-hold", "/s/pending-reply-1", "hc", "t5", "-", "go on"]);
  }
  // a row from a writer older than the field has no route: it is the herdr route it always was
  const [old] = offers(ask, table);
  assert.equal(old.params.route, "herdr");
  assert.equal(offers({ ...ask, ask: { ...ask.ask, route: "elsewhere" } }, table)[0].params.route, "herdr", "only hc changes the word");
});

await item("Rule uses a challenge hold or binds a queued ruling to the snapshot task", async () => {
  let r = rec();
  await dispatch(table, "challenge-reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, { text: "the prohibition stands" }, r.exec);
  assert.deepEqual([r.calls[0].cmd, ...r.calls[0].args], ["channel-send", "--ruling", "--reply-hold", "/h", "herdr", "w1:p2", "-", "the prohibition stands"]);
  r = rec();
  const rule = offers({ ...ask, attention: "blocked", ask: null, actions: { ruling: true } }, table).find((o) => o.verb === "ruling");
  await dispatch(table, "ruling", rule.params, { text: "stop and report" }, r.exec);
  assert.deepEqual([r.calls[0].cmd, ...r.calls[0].args], ["hw", "ruling", "w1:p2", "--expect-task", "run-1/1", "stop and report"]);
  const old = parseVerbs("done | hw done <project> <task> | confirm=yes | stdin=no\nruling | hw ruling <pane> - | confirm=no | stdin=text");
  assert.ok(old.done && !old.ruling, "an address-only table cannot run Rule");
});

await item("Done runs nothing until it is confirmed, then `hw done <project> <task>`", async () => {
  const r = rec();
  const no = await dispatch(table, "done", { project: "p", task: "t" }, {}, r.exec);
  assert.equal(no.state, "refused");
  assert.equal(r.calls.length, 0, "no confirmation, no process");
  assert.equal((await dispatch(table, "done", { project: "p", task: "t" }, { confirmed: false }, r.exec)).state, "refused");
  assert.equal(r.calls.length, 0);
  const yes = await dispatch(table, "done", { project: "p", task: "t" }, { confirmed: true }, r.exec);
  assert.equal(yes.state, "sent");
  assert.deepEqual([r.calls[0].cmd, ...r.calls[0].args], ["hw", "done", "p", "t"]);
  // a verb with no confirmation of its own is not blocked by it
  assert.equal((await dispatch(table, "receipt", { project: "p", task: "t" }, {}, r.exec)).state, "sent");
});

await item("an unlisted verb, a missing parameter or an empty text runs nothing", async () => {
  const r = rec();
  for (const [verb, params, opts] of [["merge", {}, {}], ["reply", { pane: "w1:p2" }, { text: "x" }], ["reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, { text: "  \n" }],
    ["reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, {}]]) {
    assert.equal((await dispatch(table, verb, params, opts, r.exec)).state, "refused", verb);
  }
  assert.equal(r.calls.length, 0);
});

await item("a text that would be read as a flag is refused with a message, never rewritten", async () => {
  const r = rec();
  const asRuling = await dispatch(table, "ruling", { pane: "w1:p2" }, { text: "--dry-run keep going" }, r.exec);
  assert.equal(asRuling.state, "refused");
  assert.match(asRuling.text, /begins with “-”/);
  assert.equal((await dispatch(table, "ruling", { pane: "w1:p2" }, { text: "-" }, r.exec)).state, "refused");
  assert.equal((await dispatch(table, "reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, { text: "-" }, r.exec)).state, "refused");
  assert.equal(r.calls.length, 0);
  // channel-send's message slot is positional: only a lone `-` is special there; hw's flag check is on the word's first character
  assert.equal(textRefusal(table.reply, "-x is the flag I meant"), null);
  assert.equal(textRefusal(table.ruling, " -x leading space is a word"), null);
  assert.equal(argvOf(table.ruling, { pane: "p", expected_task: "run-1/1" }, " -x").at(-1), " -x", "nothing is trimmed or rewritten");
});

await item("a non-zero exit is shown verbatim and is not success; a cut-off send is unknown", async () => {
  let r = rec({ code: 1, stdout: "", stderr: "line1\n--reply-hold REFUSED: stale hold\n" });
  let out = await dispatch(table, "reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, { text: "ok" }, r.exec);
  assert.equal(out.state, "failed");
  assert.ok(out.text.includes("line1\n--reply-hold REFUSED: stale hold"), out.text);
  r = rec({ code: 2, stdout: "", stderr: "" });
  out = await dispatch(table, "done", { project: "p", task: "t" }, { confirmed: true }, r.exec);
  assert.equal(out.state, "failed");
  assert.match(out.text, /exit 2/);
  r = rec({ code: 5, stdout: "", stderr: "ADMITTED, receiver unconfirmed" });
  out = await dispatch(table, "reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, { text: "ok" }, r.exec);
  assert.equal(out.state, "unknown");
  assert.ok(out.text.includes("ADMITTED, receiver unconfirmed"));
  assert.equal((await dispatch(table, "done", { project: "p", task: "t" }, { confirmed: true }, rec({ code: 5, stderr: "x" }).exec)).state, "failed", "exit 5 is channel-send's");
  for (const e of [new Error("process timed out after 600000 ms"), "killed by signal"]) {
    out = await dispatch(table, "reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, { text: "ok" }, rec(e instanceof Error ? e : new Error(e)).exec);
    assert.equal(out.state, "unknown", String(e));
  }
  out = await dispatch(table, "reply", { pane: "w1:p2", pending_reply: "/h", route: "herdr" }, { text: "ok" }, rec(new Error("spawn channel-send ENOENT")).exec);
  assert.equal(out.state, "failed");
});

await item("success clears a row only when the next state read shows the change", () => {
  const before = snapshot(ask);
  assert.equal(settled(before, ask), false, "the same ask, still unanswered: the row stays");
  assert.equal(settled(before, { ...ask, ask: { ...ask.ask, seq: "2" } }), true, "a new ask");
  assert.equal(settled(before, { ...ask, attention: "working", ask: null }), true);
  assert.equal(settled(before, undefined), true, "the row is gone");
  const rb = snapshot(report);
  assert.equal(settled(rb, report), false);
  assert.equal(settled(rb, undefined), true);
});

await item("no second copy of the verb table in the mod's code", () => {
  const code = ["actions.js", "main.js"].map((f) => readFileSync(new URL(f, import.meta.url), "utf8").replace(/^\s*\/\/.*$/gm, "")).join("\n");
  for (const needle of ["--reply-hold", "--ruling", "ruling <pane>", "<pending_reply>", "<project>"]) assert.ok(!code.includes(needle), needle);
});

await item("a queued ruling settles when the pending count moves; a state-file value that reads as an option is refused", async () => {
  const blocked = { ...ask, attention: "blocked", ask: null, rulings_pending: { count: 0 }, actions: { done: false, ruling: true } };
  const before = snapshot(blocked);
  assert.equal(settled(before, blocked), false);
  assert.equal(settled(before, { ...blocked, rulings_pending: { count: 1 } }), true, "hw ruling queued: the count is what changes");
  const r = rec();
  assert.equal((await dispatch(table, "done", { project: "p", task: "-x" }, { confirmed: true }, r.exec)).state, "refused");
  assert.equal((await dispatch(table, "ruling", { pane: "--dry-run" }, { text: "ok" }, r.exec)).state, "refused");
  assert.equal(r.calls.length, 0);
  assert.equal(parseVerbs("evil | rm -rf x | confirm=no | stdin=no"), null, "element 0 is hw or channel-send, as the contract says");
});

await item("a button state is forgotten when its row is gone (no throw), settled, or no longer offers its verb", () => {
  const compose = { mode: "compose", verb: "reply", before: snapshot(ask) };
  assert.equal(forgettable(compose, undefined, table), true, "a gone row with an open field: forgotten, not a TypeError");
  assert.equal(forgettable({ ...compose, mode: "confirm", verb: "done" }, undefined, table), true);
  assert.equal(forgettable(compose, ask, table), false, "the row still offers Reply: the field stays");
  assert.equal(forgettable(compose, { ...ask, attention: "blocked", ask: null }, table), true, "the verb is no longer offered");
  assert.equal(forgettable({ mode: "sent", before: snapshot(ask) }, ask, table), false);
  assert.equal(forgettable({ mode: "sent", before: snapshot(ask) }, { ...ask, ask: { ...ask.ask, seq: "2" } }, table), true);
  assert.equal(forgettable({ mode: "busy" }, ask, table), false, "a running verb is never dropped");
});

await item("the Dispatch control is gone: no table beside verbs.txt, no code, and verbs.txt holds its six plus the terminal verbs", () => {
  assert.deepEqual(Object.keys(table), ["done", "ruling", "reply", "challenge-reply", "receipt", "preflight", "secret-give", "secret-look", "secret-give-any", "vault-put"]);
  assert.equal(existsSync(new URL("../../../cockpit/dispatch-verbs.txt", import.meta.url)), false);
  const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
  assert.doesNotMatch(main, /dispatch-verbs|dispatchBlock|Dispatch…|dverbs/);
});

// ---- The app is a GUI process: its exec finds a bare `hw` only on the login shell's PATH, which has no brain/bin ----
// A real exec (node's execFile) under that PATH and a brain-shaped folder whose bin/ holds stand-ins for hw and channel-send.
const guiPath = "/usr/bin:/bin:/usr/sbin:/sbin";
const realExec = (cmd, args) => new Promise((resolve, reject) => {
  execFile(cmd, args, { env: { PATH: guiPath, HOME: tmpdir() } }, (err, stdout, stderr) => {
    if (err && err.code === "ENOENT") reject(new Error(`cannot run ${cmd}: No such file or directory (os error 2)`)); // the app's own words
    else resolve({ code: err ? err.code : 0, stdout, stderr });
  });
});

await item("the verbs find hw and channel-send by the brain's bin/, not by the PATH a GUI app gets", async () => {
  const brain = mkdtempSync(join(tmpdir(), "cockpit-bin-"));
  try {
    mkdirSync(join(brain, "bin"));
    mkdirSync(join(brain, "cockpit"));
    for (const b of ["hw", "channel-send"]) {
      writeFileSync(join(brain, "bin", b), `#!/bin/sh\nprintf '%s' "${b}:$*"\n`);
      chmodSync(join(brain, "bin", b), 0o755);
    }
    const verbsPath = join(brain, "cockpit", "verbs.txt");
    assert.equal(binDirOf(verbsPath), join(brain, "bin"), "bin/ is beside cockpit/");
    assert.equal(binDirOf("/x/verbs.txt"), null, "a path that is not cockpit/verbs.txt names no bin");
    assert.equal(binDirOf(undefined), null);
    const bin = binDirOf(verbsPath);
    // OLD: no bin → the bare name, which the GUI PATH does not hold.
    const old = await dispatch(table, "receipt", { project: "p", task: "t" }, {}, realExec);
    assert.equal(old.state, "failed");
    assert.match(old.text, /cannot run hw: No such file or directory/);
    // NEW: the same verb with the brain's bin/ runs hw, with the argv the table gives.
    const ok = await dispatch(table, "receipt", { project: "p", task: "t" }, { bin }, realExec);
    assert.equal(ok.state, "sent");
    assert.equal(ok.out, "hw:receipt p t");
    // Every verb of verbs.txt resolves: none dies with «cannot run».
    const params = { lane: "setup", task: "t", invoker: "t3", project: "p", pane: "w1:p2", pending_reply: "/h", route: "hc", argv: "x", expected_task: "run-1/1" };
    for (const verb of Object.keys(table).filter((v) => !table[v].tty)) { // a tty verb never reaches exec (secret.test.mjs)
      const r = await dispatch(table, verb, params, { text: "go on", confirmed: true, bin }, realExec);
      assert.equal(r.state, "sent", `${verb}: ${r.text}`);
      assert.match(r.out, new RegExp(`^${table[verb].argv[0]}:`), `${verb} ran ${table[verb].argv[0]}`);
    }
  } finally {
    rmSync(brain, { recursive: true, force: true });
  }
});

await item("the cockpit hands every verb the brain's bin/", () => {
  const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
  assert.match(main, /this\.bin = binDirOf\(path\)/, "bin/ comes from the path of props.verbs");
  assert.equal(main.match(/bin: this\.bin/g).length, 1, "the one place the buttons run a verb takes it");
});

await item("a read failure and a parse failure say different things; a good file says nothing", () => {
  const read = verbsStatus("/x/verbs.txt", null);
  const parse = verbsStatus("/x/verbs.txt", "done | hw done <project> <task> | confirm=maybe | stdin=no\n");
  const ok = verbsStatus("/x/verbs.txt", verbsText);
  assert.equal(read.table, null);
  assert.equal(parse.table, null);
  assert.match(read.problem, /could not read/);
  assert.match(parse.problem, /was read but/);
  assert.doesNotMatch(parse.problem, /could not read/);
  assert.doesNotMatch(read.problem, /was read but/);
  assert.equal(ok.problem, null);
  assert.ok(ok.table.done);
});

await item("main.js uses verbsStatus, with no message of its own for the two failures", () => {
  const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
  assert.match(main, /verbsStatus\(path, await readTextFile/);
  assert.doesNotMatch(main, /is missing or is not cockpit/);
});
