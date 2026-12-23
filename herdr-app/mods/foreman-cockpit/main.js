import { View, div, svg } from "gpui-kit";
import { h_flex, v_flex, Scrollbar, InputState, Input } from "gpui-base";
import { exec, focused, hc, home, layout, openOverlay, props, readTextFile, run, setShared, shared, terminals, theme } from "herdr";
import * as fs from "fs/promises";
import {
  attentionParts, brainerLane, classify, cut, dur, metaDetail, metaText, noProgressAfterMs, parseState, progressText,
  attentionQueue, ctxLevel, filterId, FILTERS, READ_SAYS, folderError, inTab, keeps, lastOf, leftOf, modelsByPane, onlyLeft, queueFold, queueGroups, queueTier, queueTitleParts, reviewLabel, shortShas, summaryText, scrub, statusText, subagentParts, tabOrg, terminalFor, waitWord, plural
} from "./state.js";
import { activeChild, LOOK_LAYOUTS, shownLook, SWITCH_ROW2, switchOf } from "./switcher.js";
import { ageText, lineOf, parseUsage, sortAccounts, stripOf } from "./usage.js";
import { action, alarm, kindOf, colorOf, lookOf, mark, RADIUS, SPACE, TEXT } from "./tokens.js";
import { binDirOf, cardOffers, closeQuestion, dispatch, forgettable, offers, queueOffers, snapshot, ttyArgv, vaultOffer, verbsStatus } from "./actions.js";
import { restoreOnStart } from "./restore.js";
import { closeDialog, DIALOG_HINT, runSheet, savedText } from "./dialog.js";

// The foreman cockpit as the herdr app draws it. The data is the file
// bin/cockpit-state writes for each brainer pane (contract: cockpit/schema.json;
// its reader is state.js); this mod only reads it, and draws hw's order and
// counts as they come, like the Claude Code cockpit does.
//
// The app has no brainer pane of its own, so it draws every brainer whose file is
// live in the folder its block names (`props.dir`: the work root's `.cockpit`) —
// one writer per brainer pane, and the pane id names its section: what waits on a
// brainer belongs to that brainer.
//
// One mod, two blocks: `props.switch` is the right column's switch, anything else the cockpit body.
// `props.look` (c, d, g) picks the grammar of its mockup. The window around them is the app's own
// mods (spaces, agents, tabs, pane, workspace-chrome, workspace-status), styled by the layout. The
// body (`props.dir`) publishes hw's counts as shared("foreman.cockpit") for the switch's live count.
//
// The queue's rows carry the buttons (actions.js): Reply and Rule; Done is on the lane list's reported row. Each runs the argv cockpit/verbs.txt gives
// (`props.verbs`, the file's path). The app's exec has no stdin, so the typed text is the one last argv word.
// Give and Look (a secret asked or given unasked, a value left for the person) are `tty=yes` verbs: the argv runs in ONE terminal
// that a dialog hosts, closing with it and ending it when a click beside or Escape closes the dialog (`sheet`, dialog.js), so a value is typed or read in the pty and never reaches this mod,
// `exec` or an argv. Look's `c` copies it (hw clears the clipboard after 30 s).

// The four attention states that need the brainer: their status text in its color, bold.
const LOUD = new Set(["challenge", "ask", "blocked", "report"]);
const QUEUE_MAX = 8;
const KEY = "mods/foreman-cockpit/key.svg";
const VAULT = { id: "vault" }; // Save to vault is on no row: this stands in for one, only for its button state
const runKey = (r) => JSON.stringify([r?.pane, r?.project, r?.task, r?.run, r?.task_n]);
const isRule = (o) => o.verb === "ruling" || o.verb === "challenge-reply";
const liveRun = (r, held) => held.some((x) => x.address === r.pane && x.state === "live" &&
  r.run && x.labels?.hw_run === r.run && x.labels.hw_project === r.project && x.labels.hw_task === r.task);
const beatAge = (g) => `last ${dur(g.age)} ago${g.state.unread ? " · read failed" : ""}`;
// The app's tooltip is a plain label as wide as its text, so a report on hover drew a bar across the window: only a short one
// (a model's id, an agent's type, a button's name) is a tooltip; a report and what waits wrap under the row.
// How long a row has held its state, the way the mockups' age column reads it: 0m, 7m, 2h, 3d.
const since = (r) => (r.attention === "working" ? r.dispatched_at : r.report?.at ?? r.attention_since ?? r.dispatched_at);
const ago = (ms) => dur(ms).replace(/^(\d+[hd])\d+[mh]$/, "$1");
const age = (r, now) => ago(now - since(r));
// A button inside a row whose own click focuses the pane: its press must not reach the row.
const press = (on) => (e, cx) => { cx.stop_propagation(); on(e, cx); };
// A terminal verb that names its value (Give, Look) is drawn as the value's block; Give a value names nothing yet: a plain button.
const named = (o) => o.tty && o.params.name !== undefined;
// The switch's live count: "3 brainers · 9 executors".
const liveText = (brainers, executors) => `${plural(brainers, "brainer")} · ${plural(executors, "executor")}`;

export default class Cockpit extends View {
  init(_props, cx) {
    this.states = [];
    this.models = Object.create(null);
    this.usage = [];
    this.error = null;
    this.open = new Set();
    this.folded = new Set();
    this.cockpitDir = null;
    this.reading = false;
    this.held = [];
    this.hovered = null; // the row under the pointer: its key shows
    this.opening = false; // a dialog's terminal is starting
    this.picked = null;
    this.published = "";
    this.invOf = new Map();
    this.verbs = null; // cockpit/verbs.txt as a table, or null (no buttons)
    this.bin = null; // the brain's bin/, beside the folder of props.verbs; every verb runs `<bin>/hw`, never a bare `hw`
    this.verbsProblem = null;
    this.acts = {}; // a queue row's button state by row id: { mode, verb, result, before, inv }
    this.inputs = new Map(); // the text field of a row being answered, by row id
    this.queue = shared("foreman.cockpit.queue") ?? null; // the queue block's fold: { folded, seen }, remembered by the app
    this.filter = filterId(shared("foreman.cockpit.filter")); // remembered by the app across restarts and windows
    const p = props();
    this.dialog = typeof p?.dialog === "string" ? p.dialog : null; // set only in a sheet's guard block (dialog.js)
    if (switchOf(p) || this.dialog !== null) return; // the switch and a dialog's guard read no state
    this.refresh(cx);
    // the app's start is the hook after a reboot and after a quit: brain restores the last brainers once per core holder (restore.js)
    cx.spawn(() => restoreOnStart(p?.verbs, home(), exec, console.log)); // its outcome goes to the app log
    // One read per beat, not one per write: eight writers beat every 5 s, and every
    // notify redraws the whole window. It is also what makes a dead writer's file
    // go stale (and its rows dim) without a write that never comes.
    cx.timer.every(5000, (cx) => this.refresh(cx));
  }

  // The app calls this when the overlay this copy sits in goes (a click beside the dialog, Escape, or its terminal's own end): a sheet's
  // guard ends the terminal, so nothing is left waiting on a tty nobody sees. The panel's copies have no `dialog` and do nothing.
  async close() {
    if (this.dialog !== null) await closeDialog(hc, this.dialog);
  }

  refresh(cx) {
    if (this.reading) return;
    cx.spawn(async (cx) => {
      try {
        if (this.cockpitDir === null) this.cockpitDir = this.folder();
        await this.read();
      } catch (e) {
        this.error = folderError(e, home());
      }
      this.publish();
      cx.notify();
    });
  }

  // The folder the writers put their files in. The app cannot ask the writer, so
  // the block names it in props.dir.
  folder() {
    const dir = props()?.dir;
    if (typeof dir !== "string" || !dir) throw new Error("the layout must pass props.dir (the cockpit state folder)");
    return dir.startsWith("~/") ? `${home()}/${dir.slice(2)}` : dir;
  }

  // Every reader-readable state in the folder, one per brainer pane. A window
  // with no executors anywhere says so instead of drawing an empty section each.
  async read() {
    const dir = this.cockpitDir;
    if (dir === null) return;
    this.reading = true;
    try {
      try {
        const names = await fs.readdir(dir);
        const prev = new Map(this.states.map((s) => [s.file, s]));
        const states = [];
        for (const name of names) {
          if (!name.endsWith(".json")) continue;
          const state = parseState(await readTextFile(`${dir}/${name}`).catch(() => null));
          if (state !== null) states.push({ ...state, file: name, unread: false });
          else if (prev.has(name)) states.push({ ...prev.get(name), unread: true });
        }
        this.states = states;
        this.error = null;
      } catch (e) {
        this.states = this.states.map((s) => ({ ...s, unread: true }));
        this.error = folderError(e, home());
      }
      await this.readVerbs();
      this.settle();
      // The accounts' usage, written by bin/statusline-usage-tee; a missing folder is no line, never an error.
      const udir = `${home()}/.cache/hw/claude-usage`;
      const us = [];
      for (const name of await fs.readdir(udir).catch(() => [])) {
        if (!name.endsWith(".json")) continue;
        const u = parseUsage(await readTextFile(`${udir}/${name}`).catch(() => ""));
        if (u !== null) us.push(u);
      }
      this.usage = sortAccounts(us);
      // The helper serializes and throttles across every panel, including failed attempts.
      const chat = us.find((u) => u.account === "chatgpt");
      if (this.bin && !this.chatBusy && (!chat || Date.now() / 1000 - chat.writtenAt > 300)) {
        this.chatBusy = true;
        exec(`${this.bin}/codex-usage-tee`, [], { timeout: 15000 }).catch(() => null).finally(() => { this.chatBusy = false; });
      }
      // OpenCode Go's plan has no status line to tee: its file is refreshed here, at most every 5 min, never awaited
      const oc = us.find((u) => u.account === "opencode");
      if (this.bin && !this.ocBusy && (!oc || Date.now() / 1000 - oc.writtenAt > 300)) {
        this.ocBusy = true;
        exec(`${this.bin}/opencode-usage-tee`, [], { timeout: 15000 }).catch(() => null).finally(() => { this.ocBusy = false; });
      }
    } finally {
      this.reading = false;
    }
  }

  // The verb table the buttons run: `props.verbs`, the path of cockpit/verbs.txt. A block that names none has no buttons
  // (and says nothing); one that names a file that is not the contract says so, because its buttons would otherwise just be missing.
  async readVerbs() {
    const given = props()?.verbs;
    if (typeof given !== "string" || !given) { this.verbs = null; this.verbsProblem = null; return; }
    const path = given.startsWith("~/") ? `${home()}/${given.slice(2)}` : given;
    const { table, problem } = verbsStatus(path, await readTextFile(path).catch(() => null));
    this.verbs = table;
    this.verbsProblem = problem;
    this.bin = binDirOf(path); // where hw and channel-send are: exec's PATH (the login shell's) does not carry the brain's bin/
  }

  // A verb that ran waits here until a state read shows the change: its row stays, with its outcome, until then.
  settle() {
    const live = new Map(this.groups(Date.now()).filter((g) => g.cls === "fresh").map((g) => [g.state.invoker_pane, new Map(g.rows.map((r) => [r.id, r]))]));
    for (const [id, a] of Object.entries(this.acts)) {
      const rows = live.get(a.inv);
      if (rows === undefined) continue; // its brainer's file is not live: no row is "gone" then
      const row = rows.get(id);
      if (a.key !== runKey(row) || (a.mode !== "busy" && forgettable(a, row, this.verbs))) this.forget(id);
    }
  }

  forget(id) {
    delete this.acts[id];
    this.inputs.get(id)?.release();
    this.inputs.delete(id);
  }

  // A report that arrives after the fold reopens the block: compared on every read, written only when it changed.
  syncQueue(groups) {
    const ids = attentionQueue(groups).map((r) => r.id);
    const next = queueFold(this.queue, ids);
    if (!next.changed) return;
    this.queue = next.state;
    setShared("foreman.cockpit.queue", next.state);
  }

  // Set shared values only when changed: every setShared redraws every mod.
  publish() {
    const now = Date.now();
    const groups = this.groups(now);
    this.syncQueue(groups);
    // The sidebar scopes its own terminals by space, then joins by pane AND executor identity.
    this.models = modelsByPane(this.models, this.states.map((state) => ({ state, ...classify(state, now, state.unread) })));
    const models = JSON.stringify(this.models);
    if (models !== this.publishedModels) {
      this.publishedModels = models;
      setShared("foreman.cockpit.models", this.models);
    }
    const tabs = new Set([tabOrg(), ...Object.values(shared("foreman.spaces.lanes") ?? {})]);
    const counts = Object.fromEntries(Array.from(tabs, (tab) => {
      const live = this.groups(now, tab).filter((g) => g.cls === "fresh");
      return [tab, liveText(live.length, live.reduce((n, g) => n + g.state.totals.executors, 0))];
    }));
    const text = JSON.stringify(counts);
    if (text === this.published) return;
    this.published = text;
    setShared("foreman.cockpit", counts);
  }

  // One line of a row, clipped at the panel's width; `wrap`: the whole text, wrapped (a report, what waits).
  line(text, color, wrap = false, size = TEXT.label) {
    return div().w_full().min_w(0).when(!wrap, (e) => e.truncate()).text_size(size).text_color(color).child(text);
  }

  // A brainer's counts as one line, in hw's order: "6 working · 1 reported".
  counts(state) {
    const tt = state.totals;
    return [[tt.working, "working"], [tt.idle, "idle"], [tt.challenges, "challenge"], [tt.blocked, "blocked"],
      [tt.asks, "ask"], [tt.reports, "reported"]].filter(([n]) => n > 0).map(([n, l]) => `${n} ${l}`)
      .concat(tt.rulings_pending > 0 ? [`${tt.rulings_pending} ruling queued`] : [])
      .concat(state.rules.cut.running ? [`CUT running${state.rules.cut.holder === null ? "" : ` (${cut(state.rules.cut.holder, 30)})`}`] : [])
      .join(" · ");
  }

  // Click: focus the executor's terminal when the app's core holds it; else nothing (L29).
  clickable(el, r) {
    const target = terminalFor(r.pane, this.held);
    return el.when(target !== null, (e) => e.cursor_pointer().on_click(() => run("pane.focus", { terminal: target })));
  }

  // The context meter: a 36 px bar filling with use, quiet below 60 %, the warning color from 80 %, the alarm from 90 %;
  // the percent is written only once it warns. No window known (pct null): no meter, the meta line still says the tokens.
  meter(r, t, dim) {
    const lv = ctxLevel(r.ctx.pct);
    if (lv === null) return null;
    const color = dim || lv === "quiet" ? t.dim : lv === "mid" ? t.muted : lv === "warn" ? t.ansi3 ?? t.working : t.blocked;
    const w = Math.max(2, Math.round((36 * Math.min(100, r.ctx.pct)) / 100));
    return h_flex().id(`ctx-${r.id}`).flex_none().gap(5).items_center()
      .child(div().w(36).h(3).rounded(2).bg(t.hover).child(div().w(w).h(3).rounded(2).bg(color)))
      .when(lv === "warn" || lv === "alarm", (e) => e.child(div().text_size(TEXT.label).text_color(color).font_semibold().child(`${Math.round(r.ctx.pct)}%`)));
  }

  // What a row tells under its two lines, the same in every look, each on its own line and only when there is any: what else runs for
  // the task, the report's summary and the warning, which a summary never hides.
  facts(r, now, t, dim, thresholdMs, size) {
    const kind = dim ? "idle" : kindOf(r.attention);
    const loud = !dim && LOUD.has(r.attention);
    const lines = [];
    const progress = progressText(r, now);
    if (progress !== null) lines.push(this.line(progress, t.muted, false, size));
    const summary = summaryText(r);
    if (summary !== null) lines.push(this.line(cut(summary, 200), t.muted, true, size));
    const attention = attentionParts(r, now, thresholdMs).join(" · ");
    if (attention !== "") {
      lines.push(this.line(`⚠ ${cut(attention, 300)}`, dim ? t.muted : loud ? colorOf(kind, t) : t.ansi3 ?? t.working, true, size)
        .when(loud, (e) => e.font_semibold()));
    }
    return lines;
  }

  // One subagent: it has no click of its own, so a click reaches the task's row and focuses the owner's terminal. Its edges sit 8 px
  // outside the task's text, so the text lines up with the task's.
  subagent(r, x, i, now, t, dim, size) {
    const { title, side, hint } = subagentParts(x, now);
    const running = x.state === "running" && !dim;
    const sign = running ? svg("mods/workspace-chrome/spinner.svg").size(12).text_color(t.working).spin(900) : x.state === "done" ? "✓" : "○";
    return h_flex().id(`sub-${r.id}-${i}`).min_w(0).ml(26).mr(4).px(8).py(3).gap(8).items_center().rounded(5).text_size(size).tooltip(hint)
      .child(div().flex_none().w(12).flex().justify_center().text_color(t.dim).child(sign))
      .child(div().flex_1().min_w(0).truncate().text_color(running ? t.foreground : t.muted).child(title))
      .child(div().flex_none().text_color(t.dim).child(side));
  }

  // One task, the same in every look: two lines (the name and how long; the model, effort, context and commits, with the fold of its
  // finished subagents), then what else there is (`facts`), its running and stale subagents, the finished ones when unfolded, and
  // what its buttons opened. `Give a value` is the key that shows over the row's end while the pointer is on it.
  // C and D part the rows with a hairline; C marks a row that waits with a left bar; G marks the focused executor's.
  card(r, now, t, dim, thresholdMs, look) {
    const kind = dim ? "idle" : kindOf(r.attention);
    const loud = !dim && LOUD.has(r.attention);
    const color = colorOf(kind, t);
    const size = look.id === "c" ? TEXT.label : TEXT.body;
    const at = look.id === "g" ? terminalFor(r.pane, this.held) : null;
    const selected = at !== null && at === focused()?.terminal;
    const subs = r.subagents ?? [];
    const finished = subs.filter((x) => x.state === "done");
    const unfolded = this.open.has(r.id);
    const shown = [...subs.filter((x) => x.state !== "done"), ...(unfolded ? finished : [])];
    const { key, lines } = this.laneActions(r, t, look, dim);
    const text = (...kids) => v_flex().w_full().min_w(0).pl(34).pr(12).gap(3).line_height(1.45).children(kids);
    const fold = () => div().id(`subs-${r.id}`).flex_none().pl(5).rounded(4).text_color(t.muted).cursor_pointer()
      .hover((s) => s.bg(t.selected).text_color(t.foreground))
      .on_click(press((_e, cx) => {
        if (unfolded) this.open.delete(r.id);
        else this.open.add(r.id);
        cx.notify();
      }))
      .child(`${finished.length} done ${unfolded ? "▾" : "▸"}`);
    const facts = this.facts(r, now, t, dim, thresholdMs, size);
    const bar = look.id === "c" && loud;
    const keyed = key !== null && this.hovered === r.id;
    return this.clickable(v_flex().id(`row-${r.id}`).relative().w_full().min_w(0).flex_none().gap(3), r)
      .pt(look.id === "g" ? 6 : 9).pb(look.id === "g" ? 8 : 10)
      .when(look.id !== "g", (e) => e.border_b(1).border_color(t.border))
      .when(selected, (e) => e.bg(t.selected)).when(!selected, (e) => e.hover((s) => s.bg(t.hover)))
      .on_hover((on, cx) => {
        if (on) this.hovered = r.id;
        else if (this.hovered === r.id) this.hovered = null;
        if (key !== null) cx.notify(); // a row with no key has nothing to redraw
      })
      // its own element: an element takes one border color, and the row's is the hairline
      .when(bar, (e) => e.child(div().absolute().left(0).top(0).bottom(0).w(2).bg(color)))
      .child(h_flex().w_full().min_w(0).pl(12).pr(12).gap(8).items_center()
        .child(mark(look, kind, t, 12))
        .child(div().flex_1().min_w(0).truncate().text_size(look.id === "c" ? 12.5 : 13).font_weight(loud ? 600 : 500)
          .text_color(dim || kind === "idle" ? t.muted : t.foreground).child(r.task))
        .child(div().flex_none().text_size(size).text_color(dim ? t.muted : loud ? color : t.dim).when(loud, (e) => e.font_bold())
          .when(keyed, (e) => e.mr(28)).child(statusText(r, now)))) // the key sits at the end of this line: the status moves over, it is not covered
      .child(text(h_flex().w_full().min_w(0).gap(4).items_center().text_size(look.id === "c" ? 11 : size) // C's mono at 11: the line and the fold fit its 392 px
        .child(div().flex_1().min_w(0).text_color(t.muted).tooltip(metaDetail(r, now)).child(metaText(r))) // wraps: a narrow column cuts no fact
        .children([this.meter(r, t, dim), finished.length > 0 ? fold() : null].filter((x) => x !== null))))
      .when(facts.length > 0, (e) => e.child(text(...facts)))
      .children(shown.map((x, i) => this.subagent(r, x, i, now, t, dim, size)))
      .when(lines.length > 0, (e) => e.child(text(...lines)))
      .when(keyed, (e) => e.child(key()));
  }

  // Scope before drawing and before offering a verb, including when the tab just changed.
  groups(now, tab = shared("foreman.spaces.tab")) {
    return inTab(this.states, shared("foreman.spaces.lanes"), tab)
      .map((state) => ({ state, ...classify(state, now, state.unread) }))
      .sort((a, b) => brainerLane(a.state).localeCompare(brainerLane(b.state)) || a.state.invoker_pane.localeCompare(b.state.invoker_pane));
  }

  // One brainer with executors: its lane and hw's counts, then its rows; the lane says which brainer,
  // so the pane id is not repeated. A click on the header folds it. Another brainer is another section, because an ask waits on that
  // brainer and nobody else.
  section(g, now, t, look) {
    const dim = g.cls === "stale";
    const kept = g.rows.filter((r) => keeps(this.filter, r));
    const thresholdMs = noProgressAfterMs(g.state);
    const lane = cut(brainerLane(g.state), 40);
    const color = dim ? t.muted : t.foreground;
    const counts = dim ? `stale · ${beatAge(g)}` : this.counts(g.state);
    const key = g.state.invoker_pane;
    const shut = this.folded.has(key);
    const rows = shut ? [] : kept.map((r) => this.card(r, now, t, dim, thresholdMs, look));
    const head = h_flex().id(`sec-${key}`).w_full().min_w(0).flex_none().px(12).gap(8).items_center().cursor_pointer().text_size(look.id === "c" ? 12.5 : 13)
      .when(look.id === "d", (e) => e.mt(6).py(7).bg(t.surface).border_t(1).border_b(1).border_color(t.border))
      .when(look.id !== "d", (e) => e.pt(9).pb(5))
      .when(look.id === "c", (e) => e.border_b(1).border_color(t.border))
      .on_click((_e, cx) => { if (shut) this.folded.delete(key); else this.folded.add(key); cx.notify(); })
      .child(div().flex_none().w(14).text_center().text_size(10).text_color(t.dim).child(shut ? "▸" : "▾"))
      .child(div().flex_none().font_weight(600).text_color(color).child(lane))
      .child(div().flex_1().min_w(0).truncate().text_right().text_size(look.id === "c" ? TEXT.label : TEXT.body).text_color(t.muted).child(counts));
    return v_flex().w_full().min_w(0).flex_none()
      .child(head)
      .children(rows);
  }

  // Cached limits, as one strip of three accounts a line: the name and its highest window, a thin bar, every window under it.
  // ChatGPT stays clickable even when its reading is unavailable.
  usageStrip(now, t) {
    const color = (lv) => (lv === "crit" ? t.blocked : lv === "warn" ? t.ansi3 ?? t.working : t.muted);
    const chat = this.usage.find((u) => u.account === "chatgpt");
    const accounts = [...this.usage.filter((u) => u.account !== "personal" && u.account !== "chatgpt"), chat ?? { account: "chatgpt", writtenAt: Math.floor(now / 1000), five: null, seven: null, thirty: null }];
    const cells = accounts.map((u) => {
      const l = lineOf(u, Math.floor(now / 1000));
      const { top, windows } = stripOf(l);
      const loud = l.level !== "ok" && !l.stale;
      const words = windows.map((w, i) => div().flex_none().text_color(l.stale || w.level === "ok" ? t.dim : color(w.level)).child(`${w.text}${i < windows.length - 1 || l.stale ? " ·" : ""}`));
      return v_flex().id(`usage-${l.account}`).flex_1().min_w(0).gap(4)
        .child(h_flex().w_full().min_w(0).gap(6).items_center().text_size(TEXT.body)
          .child(div().flex_1().min_w(0).truncate().text_color(l.stale ? t.dim : t.foreground).child(scrub(l.account)))
          .child(div().flex_none().font_weight(600).text_color(l.stale ? t.dim : loud ? color(l.level) : t.foreground).child(top === null ? "—" : `${top.pct}%`)))
        .child(h_flex().w_full().h(3).rounded(2).overflow_hidden().bg(t.border)
          .child(div().h(3).rounded(2).w(`${Math.min(100, top?.pct ?? 0)}%`).bg(l.stale ? t.dim : color(l.level))))
        .child(h_flex().w_full().min_w(0).flex_wrap().gap(4).text_size(11).children(words)
          .when(l.stale, (e) => e.child(div().flex_none().text_color(t.dim).child(`${ageText(l.ageS)} ago`))))
        .when(l.account === "chatgpt", (e) => e.cursor_pointer().on_click((_e, cx) => cx.open_url("https://chatgpt.com/settings/usage")));
    });
    const lines = [];
    for (let i = 0; i < cells.length; i += 3) {
      lines.push(h_flex().w_full().min_w(0).items_start().gap(14).children([0, 1, 2].map((k) => cells[i + k] ?? div().flex_1().min_w(0))));
    }
    return v_flex().id("usage").w_full().flex_none().px(14).py(8).gap(8).border_b(1).border_color(t.border).children(lines);
  }

  // The brainers with no executors: one line of their lanes, not a section each (eight idle brainers
  // filled the panel with eight headers and eight "No executors."). Same lane names, no new copy.
  idle(groups, t, look) {
    const names = groups.map((g) => cut(brainerLane(g.state), 24)).join(" · ");
    const dimmed = groups.every((g) => g.cls === "stale");
    const row = h_flex().w_full().min_w(0).flex_none();
    if (look.id === "d") {
      return row.h(34).mt(6).px(14).gap(8).bg(t.surface).border_t(1).border_b(1).border_color(t.border).text_size(12.5)
        .child(mark(look, "idle", t, 12))
        .child(div().flex_1().min_w(0).truncate().text_color(t.dim).child(names));
    }
    if (look.id === "g") {
      return row.h(26).mt(4).pl(4).pr(6).gap(6).text_size(12.5)
        .child(div().flex_none().w(12))
        .child(div().flex_1().min_w(0).truncate().text_color(t.dim).child(names));
    }
    return row.gap(10).pt(16).px(14).pb(6).border_b(1).border_color(t.border).text_size(TEXT.label)
      .child(div().flex_1().min_w(0).truncate().text_color(dimmed ? t.dim : t.muted).child(names));
  }

  // The queue of what needs the person, above everything, in two levels (`waitingQueue`): what stopped on them, oldest first,
  // then, after a hairline, what was left for them. A title with the counts, then one entry per waiting executor; a click on an
  // entry focuses that executor's pane (`pane.focus`, the app's own API). C: a surface band with a hairline below (no fill: its
  // `blocked` and `done` are one cyan, so a fill ranks nothing), D: the inbox card, G: the outlined callout.
  callout(rows, now, t, look) {
    if (rows.length === 0) return null;
    const folded = this.queue?.folded === true;
    const save = (patch, cx) => {
      this.queue = { seen: this.queue?.seen ?? [], folded, expanded: this.queue?.expanded === true, ...patch };
      setShared("foreman.cockpit.queue", this.queue);
      cx.notify();
    };
    const toggle = (_e, cx) => save({ folded: !folded, expanded: false }, cx);
    const head = (e) => e.id("queue-fold").cursor_pointer().on_click(toggle);
    const caret = folded ? "▸" : "▾";
    const shown = folded ? [] : this.queue?.expanded === true ? rows : rows.slice(0, QUEUE_MAX);
    const c = look.id === "c";
    const items = queueGroups(shown);
    const body = [];
    items.forEach((it, i) => {
      if (i > 0 && items[i - 1].tier !== it.tier) body.push(div().w_full().h(1).my(4).bg(t.border).when(c, (e) => e.mx(14)));
      body.push(it.row ? this.entry(it.row, now, t, look) : this.group(it, now, t, look));
    });
    // The rows past the cut, as a link: a click unfolds them, kept in the same shared fold state.
    const more = !folded && rows.length > shown.length
      ? [div().id("queue-more").pl(c ? 36 : 22).pt(4).text_size(TEXT.label).text_color(t.muted).cursor_pointer().hover((s) => s.text_color(t.foreground))
        .on_click((_e, cx) => save({ expanded: true }, cx)).child(`+${rows.length - shown.length} más`)]
      : [];
    // The counts; in C, what stopped on the person takes the signal color, the only place the band uses it besides marks and bars.
    const title = h_flex().flex_1().min_w(0).flex_wrap().gap(6).text_size(13).text_color(t.foreground)
      .children(queueTitleParts(rows).map((p, i) => div().flex_none().when(c && p.stop, (e) => e.text_color(t.blocked))
        .child(`${i === 0 ? `${caret} ` : "· "}${p.text}`)));
    if (c) {
      return v_flex().w_full().flex_none().pt(10).pb(8).bg(t.surface).border_b(1).border_color(t.border)
        .child(head(h_flex().px(14).pb(2).font_bold()).child(title))
        .children([...body, ...more]);
    }
    const kind = rows.some((r) => queueTier(r) === "stop") ? "blocked" : "waits";
    const box = look.id === "d"
      ? v_flex().mt(10).mx(12).mb(4).px(12).py(10).rounded(8).border_1().border_color(t.border).bg(t.raised)
      : v_flex().m(8).px(10).py(8).rounded(6).border_1().border_color(t.border).bg(t.background);
    return box.flex_none()
      .child(h_flex().gap(look.id === "d" ? 10 : 8).items_center().child(mark(look, kind, t, 12))
        .child(head(h_flex().flex_1().min_w(0).font_weight(look.id === "d" ? 600 : 500)).child(title)))
      .children([...body, ...more]);
  }

  // Reviews of one build (`queueGroups`): a dim `▾ <build> · <project> · N reviews` line, then its rows on an indent guide, each
  // review named by the SHA it judges.
  group(g, now, t, look) {
    const c = look.id === "c";
    return v_flex().w_full().min_w(0).flex_none().pt(6).when(c, (e) => e.px(14))
      .child(h_flex().w_full().min_w(0).gap(8).items_center().pb(2).text_size(TEXT.label).text_color(t.muted)
        .child(div().flex_none().w(14).text_center().text_size(10).text_color(t.muted).child("▾"))
        .child(div().flex_none().text_size(c ? 12.5 : 13).font_weight(500).text_color(t.foreground).child(g.build.task))
        .child(div().flex_1().min_w(0).truncate().child(`${g.build.project} · ${g.reviews} review${g.reviews === 1 ? "" : "s"}`)))
      .child(v_flex().w_full().min_w(0).ml(6).pl(8).border_l(1).border_color(t.border)
        .children(g.rows.map((r) => this.entry(r, now, t, look, true))));
  }

  // One queue entry. A secret asked or a row there only for a value left is its value block(s) (`valueRow`); any other row is two
  // lines: the mark, the task (600 when it stopped on the person), `project · waitWord` and the age (its kind's color, bold, when
  // stopped); then what waits, with the row's one button on its right. In C a row that stopped on the person carries a 2 px bar.
  entry(r, now, t, look, nested = false) {
    if (r.escalation) {
      return v_flex().id(`qrow-${r.id}`).w_full().min_w(0).gap(3).px(14).py(6)
        .child(h_flex().w_full().min_w(0).gap(8).items_center()
          .child(mark(look, "blocked", t, 12))
          .child(div().flex_1().min_w(0).font_bold().child(`${r.project} · ${r.task}`))
          .child(div().flex_none().text_size(TEXT.label).text_color(t.blocked).child(age(r, now))))
        .child(div().w_full().min_w(0).pl(22).text_size(TEXT.label).text_color(t.muted)
          .child(`${shortShas(r.escalation.ref)} · tope agotado: despacho vinculado o revocación con autoridad`));
    }
    const c = look.id === "c";
    const stop = queueTier(r) === "stop";
    const kind = kindOf(onlyLeft(r) ? "ask" : r.attention); // something left for the person waits on them whatever the executor does
    const color = colorOf(kind, t);
    const inv = this.invOf.get(r) ?? null; // read at draw time: the click's row object may be replaced by the next state read
    const offered = this.scopeReady() ? queueOffers(r, this.verbs).filter((o) => !isRule(o) || liveRun(r, this.held)) : [];
    const idle = (this.actFor(r)?.mode ?? "idle") === "idle";
    const values = offered.filter(named);
    const lines = [];
    if (values.length === 0 || !(onlyLeft(r) || r.ask?.kind === "secret")) {
      lines.push(this.clickable(h_flex().id(`q-${r.id}`).w_full().min_w(0).h(20).gap(8).items_center(), r)
        .child(mark(look, kind, t, 12))
        .child(div().flex_1().min_w(0).truncate().text_size(c ? 12.5 : 13).font_weight(stop ? 600 : 400).text_color(nested && !stop ? t.muted : t.foreground).child(nested && r.review_of ? reviewLabel(r) : r.task))
        .child(div().flex_none().text_size(TEXT.label).text_color(t.muted).child(nested ? waitWord(r) : `${r.project} · ${waitWord(r)}`))
        .child(div().flex_none().w(34).text_right().text_size(TEXT.label).text_color(stop ? color : t.dim).when(stop, (e) => e.font_bold()).child(age(r, now))));
      const detail = summaryText(r) ?? attentionParts(r, now, Infinity).join(" · ");
      const buttons = idle ? offered.filter((o) => !named(o)).map((o) => this.verbButton(r, o, t, look, inv)) : [];
      // The summary takes the row's whole width (a button beside it squeezed it to a few words); the buttons sit under it.
      if (detail !== "") lines.push(div().w_full().min_w(0).pl(22).text_size(TEXT.label).line_height(1.5).text_color(stop && kind === "blocked" ? t.foreground : t.muted).child(cut(shortShas(detail), 110)));
      if (buttons.length > 0) lines.push(h_flex().w_full().min_w(0).gap(8).pl(22).pt(2).children(buttons));
    }
    if (idle) for (const o of values) lines.push(this.valueRow(r, o, t, look, inv, now, stop));
    lines.push(...this.pending(r, offered, t, look, 22));
    const el = v_flex().id(`qrow-${r.id}`).w_full().min_w(0).flex_none().gap(3).py(nested ? 8 : 6).children(lines);
    if (!c) return el;
    return stop ? el.border_l(2).border_color(color).pl(nested ? 8 : 12).when(!nested, (e) => e.pr(14)) : nested ? el : el.px(14);
  }

  // ---- the queue's buttons ----

  // The text field of a row being answered; created in a handler (the app refuses it in render), kept until the row settles.
  inputFor(r, cx) {
    let input = this.inputs.get(r.id);
    if (input === undefined) {
      input = InputState.new({ placeholder: "Type the answer…" });
      input.on("change", (_e, cx2) => cx2.notify());
      this.inputs.set(r.id, input);
    }
    return input;
  }

  // A label was pressed: a text verb opens its field, one that asks (`done`) asks first. Nothing runs yet.
  begin(r, o, inv, cx) {
    if (this.acts[r.id] !== undefined && this.actFor(r) === undefined) this.forget(r.id);
    this.acts[r.id] = { mode: o.text ? "compose" : "confirm", verb: o.id, result: null, inv, key: runKey(r) };
    if (o.text) this.inputFor(r, cx).focus();
    cx.notify();
  }

  // Give / Look / Save to vault: the verb's argv in ONE terminal, hosted by a dialog (`runSheet`, dialog.js) that closes when the
  // terminal ends and ends the terminal when a click beside it, or Escape, closes the dialog. How it ended is said afterwards on the
  // row: cancelled, or the reason in words; a Save says what it saved.
  sheet(r, o, inv, cx) {
    if (this.opening) return; // a double click is one dialog
    const { argv, refused } = ttyArgv(this.verbs, o.verb, o.params, this.bin);
    const say = (result, cx2) => { this.acts[r.id] = { mode: "idle", verb: o.id, result, inv, key: runKey(r) }; cx2.notify(); };
    if (r.id === VAULT.id) this.forget(r.id); // the last Save's outcome is not this one's
    if (refused !== undefined) return say({ state: "failed", text: refused }, cx);
    const height = { "secret-look": 0.5, "vault-put": 0.4 }[o.verb] ?? 0.2;
    this.opening = true;
    const open = (spec) => { this.opening = false; return openOverlay(spec); };
    cx.spawn(async (cx2) => {
      const out = await runSheet({ hc, openOverlay: open, argv, label: o.label, height, saved: o.verb === "vault-put" ? savedText : null });
      this.opening = false;
      if (out.text !== "") say(out, cx2);
    });
  }

  scopeReady() { return shared("foreman.spaces.scopeReady") !== false; }

  // A click can outlive the frame that drew it (a heartbeat aged out, the tab changed or the address was reused).
  canAct(r, o) {
    return r === VAULT || (this.scopeReady() && (!isRule(o) || liveRun(r, terminals())) &&
      this.groups(Date.now()).some((g) => g.cls === "fresh" && g.rows.includes(r)));
  }

  actFor(r) {
    const a = this.acts[r.id];
    return a?.key === runKey(r) ? a : undefined;
  }

  // Send / Confirm: dispatch() runs the verb and decides what the outcome says; the row stays either way.
  go(r, o, cx) {
    const a = this.actFor(r);
    if (a === undefined || a.mode === "busy" || a.mode === "sent" || !this.canAct(r, o)) return;
    const text = o.text ? this.inputs.get(r.id)?.value() ?? "" : null;
    const confirmed = a.mode === "confirm"; // only the second press, the Confirm button, sets it
    const before = snapshot(r);
    this.acts[r.id] = { ...a, mode: "busy", result: { state: "busy", text: "Sending…" } };
    cx.notify();
    cx.spawn(async (cx) => {
      const out = this.canAct(r, o)
        ? await dispatch(this.verbs, o.verb, o.params, { text, confirmed, bin: this.bin }, exec)
        : { state: "refused", text: "Not sent: the row is no longer actionable." };
      const waits = out.state === "sent" || out.state === "unknown"; // unknown is never blind-retried: the row waits like a sent one
      if (this.acts[r.id]?.key === a.key) this.acts[r.id] = { ...a, mode: waits ? "sent" : o.text ? "compose" : "idle", verb: o.id, result: out, before };
      if (out.state === "sent") this.refresh(cx);
      cx.notify();
    });
  }

  cancel(r, cx) {
    this.forget(r.id);
    cx.notify();
  }

  // A secret asked or a value left, as one block: `🔑 <what it is>` and its one button, then, dim, `<name> · <project>/<task> ·
  // <age>`. A secret asked with `--read` says the agent will see it (it enters its transcript); the value itself is never here, only
  // its name.
  valueRow(r, o, t, look, inv, now, stop) {
    const left = leftOf(r).find((e) => e.name === o.params.name);
    const what = o.verb === "secret-give" ? o.params.why : left?.what ?? ""; // what the value is for, as the agent said it
    const at = Date.parse(left?.at ?? "");
    return v_flex().w_full().min_w(0).gap(1)
      .child(h_flex().w_full().min_w(0).gap(8).items_center()
        .child(div().flex_none().w(14).text_center().text_size(12).child("🔑"))
        .child(div().flex_1().min_w(0).truncate().text_size(look.id === "c" ? 12.5 : 13).font_weight(stop ? 600 : 400).text_color(t.foreground)
          .child(cut(what || o.params.name, 160)))
        .child(action(`act-${r.id}-${o.id}-${o.params.name}`, o.label, t, look).on_click((_e, cx) => { if (this.canAct(r, o)) this.sheet(r, o, inv, cx); })))
      .child(this.line(`${scrub(o.params.name)} · ${r.project}/${r.task} · ${Number.isFinite(at) ? ago(now - at) : age(r, now)}`, t.dim).pl(22))
      .when(o.params.multiline === true, (e) => e.child(this.line(READ_SAYS, t.done, true).pl(22).font_semibold()));
  }

  // What a pressed button opened, for a verb of `offered`: the field, the question, the wait, and the outcome of the last press.
  pending(r, offered, t, look, indent) {
    const a = this.actFor(r);
    const o = offered.find((x) => x.id === a?.verb);
    if (a === undefined || o === undefined) return [];
    const row = (...kids) => h_flex().w_full().min_w(0).gap(6).items_center().pl(indent).children(kids);
    const btn = (id, label, on) => action(id, label, t, look).on_click(press(on));
    const lines = [];
    if (a.mode === "compose") {
      lines.push(row(Input.new(this.inputFor(r)).flex_1().min_w(0).h(22).px(SPACE.sm).rounded(RADIUS).border_1().border_color(t.border).bg(t.background).text_color(t.foreground),
        btn(`act-${r.id}-send`, "Send", (_e, cx) => this.go(r, o, cx)),
        btn(`act-${r.id}-cancel`, "Cancel", (_e, cx) => this.cancel(r, cx))));
    }
    if (a.mode === "confirm") {
      lines.push(row(div().flex_1().min_w(0).truncate().text_size(TEXT.label).child(closeQuestion(r)),
        btn(`act-${r.id}-confirm`, `Confirm ${o.label.toLowerCase()}`, (_e, cx) => this.go(r, o, cx)),
        btn(`act-${r.id}-cancel`, "Cancel", (_e, cx) => this.cancel(r, cx))));
    }
    if (a.mode === "sent") {
      lines.push(row(div().flex_1().min_w(0).truncate().text_size(TEXT.label).child(a.result.state === "unknown" ? "Waiting; look in the pane before sending again." : "Waiting for the state to change."),
        btn(`act-${r.id}-dismiss`, "Dismiss", (_e, cx) => this.cancel(r, cx))));
    }
    if (a.result) {
      const bad = a.result.state === "failed" || a.result.state === "refused" || a.result.state === "unknown";
      lines.push(div().w_full().min_w(0).pl(indent).text_size(TEXT.label).text_color(bad ? t.blocked : a.result.state === "done" ? t.done : t.dim)
        .when(bad, (e) => e.font_semibold()).child(lastOf(a.result.text, 600)));
    }
    return lines;
  }

  // A lane-list row's own actions: `key`, what draws the icon of its terminal verb (Give a value; a queue entry carries its own as a button), and
  // the lines under it: the quiet Done of a `reported` row, then what a press opened. A dimmed row offers nothing.
  laneActions(r, t, look, dim) {
    if (dim || !this.scopeReady()) return { key: null, lines: [] };
    const done = r.attention === "report" ? offers(r, this.verbs).find((o) => o.verb === "done") : undefined;
    const [give] = cardOffers(r, this.verbs);
    const offered = [done, give].filter((o) => o !== undefined);
    const inv = this.invOf.get(r) ?? null;
    const idle = (this.actFor(r)?.mode ?? "idle") === "idle";
    return {
      key: idle && give !== undefined ? () => this.keyIcon(r, give, t, inv) : null,
      lines: [...(idle && done !== undefined ? [h_flex().child(this.verbButton(r, done, t, look, inv, true))] : []), ...this.pending(r, offered, t, look, 0)],
    };
  }

  // Give a value as a key at the end of the row's first line, the same place in every look.
  keyIcon(r, o, t, inv) {
    return div().id(`act-${r.id}-${o.id}`).absolute().right(8).top(6).w(26).h(24).rounded(5).flex().items_center().justify_center().cursor_pointer()
      .bg(t.hover).text_color(t.muted).hover((s) => s.bg(t.selected).text_color(t.foreground)).tooltip(o.label)
      .on_click(press((_e, cx) => { if (this.canAct(r, o)) this.sheet(r, o, inv, cx); }))
      .child(svg(KEY).size(14).flex_none().text_color(t.muted));
  }

  // One verb's button: a terminal verb opens its sheet, any other begins (its field or its question). `quiet`: the lane's Done.
  verbButton(r, o, t, look, inv, quiet = false, face = o.label) {
    return action(`act-${r.id}-${o.id}`, face, t, look, quiet).on_click(press((_e, cx) => {
      if (!this.canAct(r, o)) return;
      if (o.tty) this.sheet(r, o, inv, cx);
      else this.begin(r, o, inv, cx);
    }));
  }

  // The state filter (all / needs you / working / done, each with its count when it is not zero; the choice is the app's shared state, so
  // it survives a restart) and, at its right, Save to vault: the cockpit's own button, on no row and no task (`hw secret save` asks the
  // item and the value in the terminal). It stands in for a row (`VAULT`), so its outcome line and its busy state are any terminal verb's.
  filters(rows, t, look) {
    const o = vaultOffer(this.verbs);
    if (o === null && rows.length === 0) return null;
    const idle = (this.acts[VAULT.id]?.mode ?? "idle") === "idle";
    const size = look.id === "c" ? TEXT.label : TEXT.body;
    const chip = (f) => {
      const on = this.filter === f.id;
      const n = rows.filter((r) => keeps(f.id, r)).length;
      return h_flex().id(`filter-${f.id}`).flex_none().h(24).px(7).gap(4).items_center().rounded(5).cursor_pointer().text_size(size)
        .when(on, (e) => e.bg(t.selected).text_color(t.foreground))
        .when(!on, (e) => e.text_color(t.muted).hover((s) => s.bg(t.hover).text_color(t.foreground)))
        .on_click((_e, cx) => { this.filter = f.id; setShared("foreman.cockpit.filter", f.id); cx.notify(); })
        .child(f.label).when(n > 0, (e) => e.child(div().text_color(t.dim).child(String(n))));
    };
    const face = h_flex().gap(6).items_center().child(svg(KEY).size(13).flex_none().text_color(t.foreground)).child("Vault");
    return v_flex().id("cockpit-filter").w_full().min_w(0).flex_none().px(10).py(6).gap(3).border_b(1).border_color(t.border)
      .child(h_flex().w_full().min_w(0).flex_wrap().gap(2).items_center()
        .children(rows.length > 0 ? FILTERS.map(chip) : [])
        .child(div().flex_1())
        .children(o !== null && idle ? [this.verbButton(VAULT, o, t, look, null, false, face).tooltip(o.label)] : []))
      .children(o === null ? [] : this.pending(VAULT, [o], t, look, 4));
  }

  // The right column's switch: one label per stack child; the app's own `layout.select`. C: words in
  // a 46 px bar, the active one bold; D: Linear's pill tabs; G: Zed's tab bar. hw's live count beside them.
  tabs(sw, look) {
    const t = theme();
    const shown = this.picked ?? activeChild(layout(), sw.stack) ?? sw.items[0].child;
    const live = shared("foreman.cockpit")?.[tabOrg(shared("foreman.spaces.tab"))] ?? "no state";
    const pick = (i) => (_e, cx) => { this.picked = i.child; run("layout.select", { stack: sw.stack, child: i.child }); cx.notify(); };
    const label = (i) => {
      const on = i.child === shown;
      const el = div().id(`tab-${i.child}`).flex_shrink_1().min_w(0).flex().items_center().cursor_pointer().on_click(pick(i)).child(i.label);
      if (look.id === "c") return el.text_size(13).text_color(on ? t.foreground : t.muted).when(on, (e) => e.font_bold())
        .when(!on, (e) => e.hover((s) => s.text_color(t.foreground)));
      if (look.id === "d") return el.h(26).px(8).rounded(6).border_1().border_color(on ? t.border : t[look.dock]).text_size(12.5)
        .text_color(on ? t.foreground : t.muted).when(on, (e) => e.bg(t.raised)).when(!on, (e) => e.hover((s) => s.text_color(t.foreground)));
      return el.h_full().px(10).text_size(13).border_r(1).border_b(on ? 0 : 1).border_color(t.border)
        .text_color(on ? t.foreground : t.muted).when(!on, (e) => e.hover((s) => s.bg(t.hover)));
    };
    // Two rows, so nothing is ever squeezed out: the labels on the first (they share the width and may shrink, never clip a
    // neighbour), the live count and the look switcher on the second. One row held five labels, the count and C D G only
    // while the column was wide: in D at 392 px the switcher was cut to "C" and the count vanished.
    const row1 = look.id === "g"
      ? h_flex().w_full().flex_1().min_h(0).items_stretch().bg(t[look.dock]).children(sw.items.map(label))
      : h_flex().w_full().flex_1().min_h(0).items_center().px(look.id === "c" ? 14 : 8).gap(look.id === "c" ? 10 : 2).bg(t[look.dock]).children(sw.items.map(label));
    const row2 = h_flex().w_full().flex_none().h(SWITCH_ROW2).min_w(0).items_center().px(look.id === "c" ? 14 : 12).gap(8).bg(t[look.dock]).border_b(1).border_color(t.border)
      .child(div().flex_1().min_w(0).truncate().text_size(look.id === "d" ? 12 : TEXT.label).text_color(t.muted).child(live))
      .child(this.looks(t, look));
    return v_flex().size_full().min_w(0).overflow_hidden().child(row1).child(row2);
  }

  // A sheet's guard block: one dim line under the terminal saying how to leave it (its `close` ends the terminal).
  guard(t) {
    return h_flex().size_full().px(12).items_center().bg(t.raised).border_t(1).border_color(t.border)
      .text_size(TEXT.label).text_color(t.dim).child(DIALOG_HINT);
  }

  // The look switcher, C · D · G: each label shows its layout (`layout.switch {name}`), the shown one marked.
  // cmd-shift-l still cycles every layout (the app's own key).
  looks(t, look) {
    const shown = shownLook(shared("layout"));
    return h_flex().flex_none().items_center().gap(look.id === "c" ? 6 : 2).text_size(12)
      .children(LOOK_LAYOUTS.map((l) => {
        const on = l.name === shown;
        return div().id(`look-${l.name}`).flex_none().h(20).px(5).flex().items_center().cursor_pointer()
          .when(look.id !== "c", (e) => e.rounded(4))
          .when(on, (e) => (look.id === "c" ? e.bg(t.foreground).text_color(t.background) : e.bg(t.selected).text_color(t.foreground)).font_bold())
          .when(!on, (e) => e.text_color(t.muted).hover((s) => s.text_color(t.foreground)))
          .on_click(() => run("layout.switch", { name: l.name }))
          .child(l.label);
      }));
  }

  render() {
    const p = props();
    if (this.dialog !== null) return this.guard(theme());
    const look = lookOf(p);
    const sw = switchOf(p);
    if (sw) return this.tabs(sw, look);
    const t = theme();
    const now = Date.now();
    this.held = terminals(); // once per frame, not once per row
    const groups = this.groups(now);
    const drawn = groups.filter((g) => g.rows.length > 0);
    const fresh = groups.filter((g) => g.cls === "fresh");
    const empty = fresh.filter((g) => g.rows.length === 0);
    const unavailable = groups.filter((g) => g.cls !== "fresh" && g.rows.length === 0);
    this.invOf = new Map(fresh.flatMap((g) => g.rows.map((r) => [r, g.state.invoker_pane]))); // which brainer a queue row belongs to
    const attentionStates = groups.filter((g) => g.cls === "fresh" || g.cls === "herdr-down").map((g) => g.state);
    const escalationErrors = new Map(attentionStates.filter((s) => s?.escalations?.error).map((s) => [s.lane, s.escalations.error]));
    const loud = attentionQueue(groups);
    const nothing = FILTERS.find((f) => f.id === this.filter)?.none; // said when the filter keeps no row
    const clock = new Date(now).toTimeString().slice(0, 5);
    return v_flex().size_full().min_h(0).overflow_hidden().bg(t[look.dock]).text_color(t.foreground).text_size(TEXT.body)
      .when(this.error !== null, (e) => e.child(alarm(this.error, null, t).text_size(TEXT.label)))
      .when(groups.length === 0, (e) => e.child(alarm("NO STATE — no writer visible in this tab", null, t).text_size(TEXT.label)))
      .when(this.verbsProblem !== null, (e) => e.child(alarm(this.verbsProblem, null, t).text_size(TEXT.label)))
      .children([...escalationErrors].map(([lane, error]) => alarm(`${lane} · ${error}`, null, t).text_size(TEXT.label)))
      .children([this.usageStrip(now, t), this.filters(drawn.flatMap((g) => g.rows), t, look)].filter((x) => x !== null))
      .when(fresh.length > 0 && drawn.length === 0, (e) => e.child(div().px(14).py(SPACE.sm).text_size(TEXT.label).text_color(t.muted).child("no executors")))
      .child(
        div().flex_1().min_h(0).relative()
          .child(
            v_flex().id("cockpit-rows").absolute().inset_0().overflow_y_scroll()
              // The queue scrolls with the rows: a long queue (eight short rows with actions) in a fixed band left the last actions under overflow_hidden.
              .children([this.callout(loud, now, t, look),
                nothing === undefined || drawn.length === 0 || drawn.some((g) => g.rows.some((r) => keeps(this.filter, r))) ? null
                  : div().p(14).text_size(TEXT.body).text_color(t.muted).child(nothing),
                ...drawn.filter((g) => g.cls === "stale" || g.rows.some((r) => keeps(this.filter, r))).map((g) => this.section(g, now, t, look)),
                ...unavailable.map((g) => this.line(`${cut(brainerLane(g.state), 40)} · ${g.cls === "herdr-down" ? "Herdr unreachable" : g.cls === "stale" ? "stale" : "no state"} · ${g.why ?? beatAge(g)}`, t.muted).px(14)),
                empty.length > 0 ? this.idle(empty, t, look) : null].filter((x) => x !== null)),
          )
          .child(Scrollbar.vertical("cockpit-rows").absolute().inset_0()),
      )
      .when(look.id === "g", (e) => e.child(div().flex_none().h(26).px(10).flex().items_center().border_t(1).border_color(t.hover)
        .text_size(12).text_color(t.dim).child(`state ${clock} · every 5s`)));
  }
}
