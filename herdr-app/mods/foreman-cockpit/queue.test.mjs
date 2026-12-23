// The attention queue, the context meter and the state filter (state.js). Run by setup/tests/1272.
import assert from "node:assert/strict";
import { attentionQueue, classify, ctxLevel, parseState, filterId, keeps, waitingQueue, heldSince, queueFold, queueGroups, queueTier, queueTitle, reviewLabel, shortShas, summaryText, waitWord } from "./state.js";

const row = (task, attention, extra = {}) => ({ task, attention, dispatched_at: 1000, attention_since: null, report: null, ...extra });

// Queue: only what waits on the person, oldest first, working/idle never in it.
const q = waitingQueue([row("w", "working"), row("b", "ask", { attention_since: 300 }), row("a", "report", { report: { at: 100, status: "done", summary: "" } }),
  row("c", "blocked", { attention_since: 200 }), row("i", "idle")]);
assert.deepEqual(q.map((r) => r.task), ["a", "c", "b"]);
// A tie never reorders by chance.
assert.deepEqual(waitingQueue([row("z", "ask", { attention_since: 5 }), row("y", "ask", { attention_since: 5 })]).map((r) => r.task), ["y", "z"]);
assert.equal(heldSince(row("w", "working")), 1000);
// Two levels: nine rows that stopped on the person, then a value left for them, newer than all of them but alone in its
// level — it goes last, never into the fold's «+N», and the oldest-first order inside a level still holds.
{
  const leftRow = row("v", "working", { dispatched_at: 1, left: [{ name: "k", what: "w", at: "t" }] });
  const stopped = [...Array(9)].map((_, i) => row(`s${i}`, "blocked", { attention_since: 100 + i }));
  const q2 = waitingQueue([leftRow, ...stopped]);
  assert.deepEqual(q2.map((r) => r.task), [...stopped.map((r) => r.task), "v"], "the value left is not after what stopped on the person");
  assert.deepEqual(q2.map(queueTier), [...Array(9).fill("stop"), "left"]);
  assert.deepEqual(waitingQueue([leftRow, ...q.slice().reverse()]).map((r) => r.task), ["a", "c", "b", "v"], "the order inside a level");
}
// Items wrapped by a caller's accessor.
assert.deepEqual(waitingQueue([{ r: row("x", "ask", { attention_since: 9 }) }, { r: row("y", "ask", { attention_since: 1 }) }], (i) => i.r).map((i) => i.r.task), ["y", "x"]);

// Durable lane attention is a stop in the same queue even without executors or a mux answer.
{
  const doc = JSON.parse(readFileSync(new URL("../../../cockpit/fixtures/fresh-reviews.json", import.meta.url), "utf8"));
  doc.rows = [];
  doc.lane = "fat";
  doc.herdr.ok = false;
  doc.escalations = { items: [{ id: "approved-reviews/linux", ref: "abcdef123456", at: doc.generated_at }], error: null };
  const state = parseState(JSON.stringify(doc));
  const group = { ...classify(state, doc.generated_at), state };
  const q = attentionQueue([group, group]);
  assert.deepEqual(q.map((r) => r.task), ["approved-reviews/linux"], "same lane attention appears only once");
  assert.equal(queueTier(q[0]), "stop");
  assert.equal(queueTitle(q), "1 escalated");
  assert.equal(queueGroups(q)[0].row, q[0]);
  assert.equal(q[0].pane, undefined);
  assert.equal(q[0].run, undefined);
  assert.deepEqual(attentionQueue([{ ...group, cls: "stale" }]), [], "a stale writer is not a current escalation snapshot");
  doc.escalations.items[0].at = "invalid";
  assert.equal(parseState(JSON.stringify(doc)), null);
}

// Reviews go under their build by `review_of` (the receipt), never by name: two reviews of x make one group of two where the
// first one stands; a row named like a review of x with no review_of stays loose; x's own row, when it waits, leads its group.
{
  const rev = (task, sha, at) => row(task, "challenge", { project: "setup", attention_since: at, review_of: { project: "setup", task: "x", sha } });
  const r1 = rev("x-review-abcdef1", "abcdef1234", 10);
  const r2 = rev("x-review-at-1234567", "1234567aaa", 30);
  const stem = row("x-review-9999999", "blocked", { project: "setup", attention_since: 20 });
  const items = queueGroups(waitingQueue([r2, stem, r1]));
  assert.deepEqual(items.map((i) => (i.row ? i.row.task : `${i.build.task}:${i.rows.map((r) => r.task).join(",")}`)),
    ["x:x-review-abcdef1,x-review-at-1234567", "x-review-9999999"]);
  assert.equal(items[0].reviews, 2);
  assert.deepEqual([reviewLabel(r1), reviewLabel(r2)], ["review abcdef1", "review-at 1234567"]);
  const build = row("x", "blocked", { project: "setup", attention_since: 50 });
  assert.deepEqual(queueGroups([r1, build]).map((i) => i.rows?.map((r) => r.task)), [["x", "x-review-abcdef1"]], "the build's own row leads");
  assert.deepEqual(queueGroups([r1, stem]).map((i) => i.row.task), ["x-review-abcdef1", "x-review-9999999"], "one review alone is no group");
}

// The reader takes review_of absent, null or whole; a mistyped one is a dead file, like any field it reads.
{
  const doc = JSON.parse(readFileSync(new URL("../../../cockpit/fixtures/fresh-reviews.json", import.meta.url), "utf8"));
  assert.ok(parseState(JSON.stringify(doc)) !== null, "fresh-reviews.json is fresh");
  assert.equal(queueGroups(waitingQueue(parseState(JSON.stringify(doc)).rows)).filter((i) => i.rows).length, 1, "its two reviews are one group");
  doc.rows[0].review_of = { project: "demo", task: 7, sha: "abc" };
  assert.equal(parseState(JSON.stringify(doc)), null);
}

// Meter bands: quiet below 60, warning at 80, alarm at 90; unknown is no meter.
for (const [pct, want] of [[0, "quiet"], [59.9, "quiet"], [60, "mid"], [79.9, "mid"], [80, "warn"], [89.9, "warn"], [90, "alarm"], [100, "alarm"], [null, null], [undefined, null]]) {
  assert.equal(ctxLevel(pct), want, `ctxLevel(${pct})`);
}

// Filter: all keeps everything; needs you the four waiting states; working; done a finished report.
const rows = [row("w", "working"), row("i", "idle"), row("a", "ask"), row("c", "challenge"), row("b", "blocked"),
  row("r", "report", { report: { at: 1, status: "done", summary: "" } }), row("rb", "report", { report: { at: 1, status: "blocked", summary: "" } })];
const of = (f) => rows.filter((r) => keeps(f, r)).map((r) => r.task);
assert.deepEqual(of("all"), ["w", "i", "a", "c", "b", "r", "rb"]);
assert.deepEqual(of("needs"), ["a", "c", "b", "r", "rb"]);
assert.deepEqual(of("working"), ["w"]);
assert.deepEqual(of("done"), ["r"]);
assert.equal(filterId("nonsense"), "all");
assert.equal(filterId(undefined), "all");
// The queue block's fold: a report that arrives after the fold reopens it; the same ones keep it folded.
assert.deepEqual(queueFold(null, ["a", "b"]), { state: { folded: false, seen: ["a", "b"], expanded: false }, changed: true });
const folded = { folded: true, seen: ["a", "b"], expanded: false };
assert.deepEqual(queueFold(folded, ["b", "a"]), { state: folded, changed: false }, "same rows: still folded, nothing to write");
assert.deepEqual(queueFold(folded, ["a"]), { state: { folded: true, seen: ["a"], expanded: false }, changed: true }, "a row left: stays folded");
assert.equal(queueFold(folded, ["a", "b", "c"]).state.folded, false, "a new report reopens the block");
assert.equal(queueFold(folded, []).state.folded, true, "an empty queue keeps the fold");
assert.equal(queueFold(queueFold(folded, []).state, ["z"]).state.folded, false, "a report after an empty queue is still news");
for (const junk of [undefined, 3, "x", { seen: "no" }]) assert.equal(queueFold(junk, ["a"]).state.folded, false);
// «+N más»: unfolding the rows past the cut is kept across reads and news, and reset by a fold; the saved shape from before
// `expanded` still loads, as not expanded and folded as it was.
{
  const open = { folded: false, seen: ["a", "b"], expanded: true };
  assert.deepEqual(queueFold(open, ["b", "a"]), { state: open, changed: false }, "kept across reads");
  assert.equal(queueFold(open, ["a", "b", "c"]).state.expanded, true, "kept when news arrives");
  assert.equal(queueFold({ ...open, folded: true }, ["a", "b"]).state.expanded, false, "a fold resets it");
  assert.deepEqual(queueFold({ folded: true, seen: ["a"] }, ["a"]).state, { folded: true, seen: ["a"], expanded: false }, "the old shape loads");
}

// The summary line shows only when it says more than "Done".
const sum = (summary, status = "done") => summaryText(row("t", "report", { report: { at: 1, status, summary } }));
assert.equal(sum("Done"), null);
assert.equal(sum("done."), null);
assert.equal(sum("  "), null);
assert.equal(sum("shipped the fold", "blocked"), null);
assert.equal(sum("Done: merged 3 files"), "Done: merged 3 files");
assert.equal(sum("shipped the fold"), "shipped the fold");
assert.equal(summaryText(row("t", "ask")), null);

console.log("ok - attention queue, context meter and state filter");

// The block draws it: its header is the clickable fold, kept by the app, checked on every read, and the summary line goes through summaryText.
import { readFileSync } from "node:fs";
const main = readFileSync(new URL("./main.js", import.meta.url), "utf8");
assert.match(main, /on_click\(toggle\)/, "the queue header does not fold");
assert.match(main, /setShared\("foreman\.cockpit\.queue"/, "the fold is not kept");
assert.match(main, /`\+\$\{rows\.length - shown\.length\} más`/, "the cut does not say «+N más»");
assert.match(main, /expanded: true/, "a click on «+N más» does not unfold the rows");
assert.match(main, /this\.syncQueue\(groups\)/, "a new report is not checked on each read");
assert.match(main, /= summaryText\(r\);/, "the summary line does not go through summaryText");

// A report the brainer already admitted (report.state "delivered") is not the person's to read: not in the queue, not in
// the title, not in "needs you"; undelivered reports, blocked, ask, secret and a value left for the person still are.
{
  const rep = (task, state) => row(task, "report", { report: { at: 1, status: "done", summary: "", state } });
  const rows2 = [rep("adm", "delivered"), rep("und", "undelivered"), row("blk", "blocked"), row("ch", "challenge"),
    row("sec", "ask", { ask: { kind: "secret" } }), row("lft", "working", { left: [{ name: "k", what: "w", at: "t" }] }),
    { ...rep("admleft", "delivered"), left: [{ name: "k", what: "w", at: "t" }] }];
  assert.deepEqual(waitingQueue(rows2).map((r) => r.task).sort(), ["admleft", "blk", "ch", "lft", "sec", "und"]);
  assert.equal(queueTitle(rows2), "1 report to read · 1 secret asked · 1 challenge to rule · 1 blocked · 2 left for you");
  assert.equal(queueTitle([rep("adm", "delivered")]), "");
  assert.equal(keeps("needs", rep("adm", "delivered")), false);
  assert.equal(keeps("done", rep("adm", "delivered")), true, "it stays in the lane list");
  assert.equal(waitWord(rows2[6]), "left");
}

// The queue's buttons are buttons: every one is tokens.js `action` (always bordered, in every look), never the quiet text
// `button` the filter tabs keep; and C's queue is no longer one fill in the signal color.
{
  const tokens = readFileSync(new URL("./tokens.js", import.meta.url), "utf8");
  const act = /export const action = [\s\S]*?\.child\(label\);/.exec(tokens)?.[0] ?? "";
  assert.match(act, /\)\.border_1\(\)/, "action is not bordered in every look");
  const queue = main.slice(main.indexOf("  callout(rows, now, t, look) {"), main.indexOf("  // The state filter:"));
  assert.ok(queue.length > 0, "main.js has no callout");
  assert.doesNotMatch(queue, /\bbutton\(/, "a queue button is the quiet text button");
  assert.match(queue, /\baction\(/, "the queue draws no action button");
  assert.doesNotMatch(queue, /\.bg\(t\.done\)/, "C's queue is still one fill in the signal color");
}

// A long commit id in a queue summary shows as its 7 first hex digits; shorter ids and words stay.
assert.equal(shortShas("en 9e5d5094e1ee80ad6c6f637dc046c6f7da993130. R1 the QA finding, 017a75f y abc"), "en 9e5d509. R1 the QA finding, 017a75f y abc");
// The queue's summary takes the row's full width: no button beside it (the buttons are their own line), and it goes through shortShas.
{
  const entry = main.slice(main.indexOf("  entry(r, now, t, look, nested = false) {"), main.indexOf("  // ---- the queue's buttons ----"));
  assert.match(entry, /cut\(shortShas\(detail\), 110\)/, "the queue summary does not shorten long ids");
  assert.doesNotMatch(entry, /items_start\(\)\.pl\(22\)/, "a button sits beside the summary again");
}

// A long queue is reachable by scroll: the callout is drawn inside the scrolling rows list, never as a fixed band above it
// (a fixed flex_none band taller than the pane pushed its last rows and their actions out of the only scrollport).
{
  const render = main.slice(main.indexOf('return v_flex().size_full().min_h(0).overflow_hidden().bg(t[look.dock])'));
  const rows = render.slice(render.indexOf('id("cockpit-rows")'));
  assert.match(rows, /this\.callout\(loud, now, t, look\)/, "the queue is not inside the scrolling rows");
  assert.doesNotMatch(render.slice(0, render.indexOf('id("cockpit-rows")')), /this\.callout\(/, "the queue is a fixed band above the scrollport again");
}
